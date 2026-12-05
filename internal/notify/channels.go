package notify

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"mime/quotedprintable"
	"net"
	"net/http"
	"net/smtp"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/httpx"
)

// Message is one notification, rendered for every channel.
type Message struct {
	Event    string            `json:"event"`
	Title    string            `json:"title"`
	Body     string            `json:"body"`
	Fields   map[string]string `json:"fields,omitempty"`
	Poster   string            `json:"poster,omitempty"` // TMDB poster path
	URL      string            `json:"url,omitempty"`    // where "open" goes
	Priority int               `json:"priority,omitempty"`
	At       time.Time         `json:"at"`
	// HTML is an email body (the digest); Body is used when empty.
	HTML string `json:"html,omitempty"`
	// Data is the event's own payload, for the webhook.
	Data any `json:"data,omitempty"`
	// Cards are titles with their posters under the message (the digest's
	// top arrivals): Discord draws each as a small card, with
	// BodyBesideCards as its text, which doesn't list them again.
	Cards           []Card `json:"cards,omitempty"`
	BodyBesideCards string `json:"bodyBesideCards,omitempty"`
}

// Sender delivers a message somewhere.
type Sender interface {
	Send(ctx context.Context, m Message) error
}

// Error is a delivery failure in plain words.
type Error struct{ Msg string }

func (e *Error) Error() string { return e.Msg }

func httpErr(service string, err error) error {
	var se *httpx.StatusError
	if errors.As(err, &se) {
		switch se.Code {
		case http.StatusUnauthorized, http.StatusForbidden:
			return &Error{Msg: service + " refused the token or webhook (HTTP " + strconv.Itoa(se.Code) + ")"}
		case http.StatusNotFound:
			return &Error{Msg: service + " doesn't know that webhook or topic (HTTP 404)"}
		case http.StatusTooManyRequests:
			return &Error{Msg: service + " is rate-limiting; retrying in " + se.Retry.Round(time.Second).String()}
		}
		return &Error{Msg: service + " answered HTTP " + strconv.Itoa(se.Code)}
	}
	// A Discord or webhook channel's address is its secret, and net/http's
	// error names it in full: say only the host (item 130, R6-3).
	var ue *url.Error
	if errors.As(err, &ue) {
		where := ""
		if u, perr := url.Parse(ue.URL); perr == nil && u.Host != "" {
			where = " at " + u.Host
		}
		return &Error{Msg: "couldn't reach " + lowerThe(service) + where + ": " + ue.Err.Error()}
	}
	return &Error{Msg: "couldn't reach " + lowerThe(service) + ": " + err.Error()}
}

// lowerThe turns "The webhook" into "the webhook" mid-sentence.
func lowerThe(service string) string {
	if rest, ok := strings.CutPrefix(service, "The "); ok {
		return "the " + rest
	}
	return service
}

func postJSON(ctx context.Context, hc *http.Client, u string, headers map[string]string, body any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := httpx.Do(hc, nil, "", req)
	if err != nil {
		return err
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	return resp.Body.Close()
}

// Colours for Discord embeds (status hues of the design tokens).
var eventColour = map[string]int{
	EvGrab: 0x6FD6C8, EvImport: 0x8FD99B, EvUpgrade: 0x8FD99B, EvFail: 0xFF7A6B, EvRequest: 0xE8B04B,
	EvApproved: 0x8FD99B, EvHealth: 0xFF9B54, EvStorm: 0xFF9B54, EvDigest: 0xE8B04B, EvTest: 0xE8B04B,
}

// Discord posts to a channel webhook.
type Discord struct {
	WebhookURL string
	HTTP       *http.Client
	ImageBase  string // TMDB image base for posters
}

// Send posts one embed.
func (d *Discord) Send(ctx context.Context, m Message) error {
	if !strings.HasPrefix(d.WebhookURL, "https://") && !strings.HasPrefix(d.WebhookURL, "http://") {
		return &Error{Msg: "no Discord webhook URL"}
	}
	desc := m.Body
	if len(m.Cards) > 0 && m.BodyBesideCards != "" {
		desc = m.BodyBesideCards
	}
	embed := map[string]any{"title": trim(m.Title, 256), "description": trim(desc, 4000), "color": eventColour[m.Event],
		"footer": map[string]any{"text": "StayArrwhile"}, "timestamp": m.At.UTC().Format(time.RFC3339)}
	if len(m.Fields) > 0 {
		var fs []map[string]any
		for _, k := range sortedKeys(m.Fields) {
			fs = append(fs, map[string]any{"name": k, "value": trim(m.Fields[k], 1000), "inline": true})
		}
		embed["fields"] = fs
	}
	if m.Poster != "" && d.ImageBase != "" {
		embed["thumbnail"] = map[string]any{"url": strings.TrimRight(d.ImageBase, "/") + "/w342" + m.Poster}
	}
	if m.URL != "" {
		embed["url"] = m.URL
	}
	embeds := []any{embed}
	// The digest's top arrivals, each a small card with its poster (a
	// webhook takes ten embeds at most).
	for _, c := range m.Cards {
		if len(embeds) >= 10 {
			break
		}
		card := map[string]any{"title": trim(c.Title, 256), "description": trim(c.Line, 300), "color": eventColour[m.Event]}
		if c.Poster != "" && d.ImageBase != "" {
			card["thumbnail"] = map[string]any{"url": strings.TrimRight(d.ImageBase, "/") + "/w185" + c.Poster}
		}
		if c.URL != "" {
			card["url"] = c.URL
		}
		embeds = append(embeds, card)
	}
	err := postJSON(ctx, d.HTTP, d.WebhookURL, nil, map[string]any{"username": "StayArrwhile", "embeds": embeds})
	if err != nil {
		return httpErr("Discord", err)
	}
	return nil
}

// Ntfy publishes to a topic (JSON publish to the server root).
type Ntfy struct {
	Server   string // e.g. https://ntfy.sh
	Topic    string
	Token    string
	Priority int // 1–5; 0 = default (3)
	HTTP     *http.Client
}

var ntfyTags = map[string][]string{
	EvGrab: {"arrow_down"}, EvImport: {"white_check_mark"}, EvUpgrade: {"arrow_up"}, EvFail: {"x"},
	EvRequest: {"raising_hand"}, EvApproved: {"thumbsup"}, EvHealth: {"warning"}, EvStorm: {"cloud_with_lightning"},
	EvDigest: {"newspaper"}, EvTest: {"bell"}, EvUserAvailable: {"tada"}, EvUserApproved: {"thumbsup"}, EvUserDeclined: {"no_entry_sign"},
}

// Send publishes the message.
func (n *Ntfy) Send(ctx context.Context, m Message) error {
	if n.Topic == "" {
		return &Error{Msg: "no ntfy topic"}
	}
	server := strings.TrimRight(n.Server, "/")
	if server == "" {
		server = "https://ntfy.sh"
	}
	prio := m.Priority
	if prio == 0 {
		prio = n.Priority
	}
	if prio == 0 {
		prio = 3
	}
	body := map[string]any{"topic": n.Topic, "title": trim(m.Title, 250), "message": trim(m.Body, 4000), "priority": prio, "tags": ntfyTags[m.Event]}
	if m.URL != "" {
		body["click"] = m.URL
	}
	h := map[string]string{}
	if n.Token != "" {
		h["Authorization"] = "Bearer " + n.Token
	}
	if err := postJSON(ctx, n.HTTP, server, h, body); err != nil {
		return httpErr("ntfy", err)
	}
	return nil
}

// Webhook POSTs the message as JSON.
type Webhook struct {
	URL        string
	HeaderName string
	HeaderVal  string
	HTTP       *http.Client
}

// Send posts {event, title, message, at, fields, data}.
func (w *Webhook) Send(ctx context.Context, m Message) error {
	if w.URL == "" {
		return &Error{Msg: "no webhook URL"}
	}
	h := map[string]string{}
	if w.HeaderName != "" {
		h[w.HeaderName] = w.HeaderVal
	}
	body := map[string]any{"event": m.Event, "title": m.Title, "message": m.Body, "at": m.At.UTC().Format(time.RFC3339),
		"fields": m.Fields, "url": m.URL, "source": "stayarrwhile"}
	if m.Data != nil {
		body["data"] = m.Data
	}
	if err := postJSON(ctx, w.HTTP, w.URL, h, body); err != nil {
		return httpErr("The webhook", err)
	}
	return nil
}

// Email sends through an SMTP server.
type Email struct {
	Host     string
	Port     int
	Security string // starttls | tls | none
	Username string
	Password string
	From     string
	To       []string
	// SkipVerify accepts a self-signed certificate (homelab mail servers).
	SkipVerify bool
	// RootCAs replaces the system roots (tests).
	RootCAs *x509.CertPool
	Timeout time.Duration
}

// Send delivers one email (text, plus HTML when the message has it).
func (e *Email) Send(ctx context.Context, m Message) error {
	if e.Host == "" {
		return &Error{Msg: "no mail server set"}
	}
	if len(e.To) == 0 {
		return &Error{Msg: "no recipient"}
	}
	port := e.Port
	if port == 0 {
		port = 587
	}
	addr := net.JoinHostPort(e.Host, strconv.Itoa(port))
	timeout := e.Timeout
	if timeout == 0 {
		timeout = 20 * time.Second
	}
	tlsCfg := &tls.Config{ServerName: e.Host, RootCAs: e.RootCAs, MinVersion: tls.VersionTLS12, InsecureSkipVerify: e.SkipVerify} //nolint:gosec // owner opt-in for self-signed homelab servers
	d := &net.Dialer{Timeout: timeout}
	var conn net.Conn
	var err error
	if e.Security == "tls" {
		conn, err = (&tls.Dialer{NetDialer: d, Config: tlsCfg}).DialContext(ctx, "tcp", addr)
	} else {
		conn, err = d.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return &Error{Msg: "couldn't reach the mail server at " + addr + ": " + err.Error()}
	}
	_ = conn.SetDeadline(time.Now().Add(timeout))
	c, err := smtp.NewClient(conn, e.Host)
	if err != nil {
		_ = conn.Close()
		return &Error{Msg: "the mail server didn't greet us: " + err.Error()}
	}
	defer func() { _ = c.Close() }()
	if err := c.Hello("stayarrwhile"); err != nil {
		return &Error{Msg: "the mail server refused HELLO: " + err.Error()}
	}
	if e.Security == "" || e.Security == "starttls" {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return &Error{Msg: "the mail server doesn't offer STARTTLS, so the password would travel in clear"}
		}
		if err := c.StartTLS(tlsCfg); err != nil {
			return &Error{Msg: "STARTTLS failed: " + err.Error()}
		}
	}
	if e.Username != "" {
		if err := c.Auth(smtp.PlainAuth("", e.Username, e.Password, e.Host)); err != nil {
			return &Error{Msg: "the mail server refused the username or password: " + err.Error()}
		}
	}
	if err := c.Mail(e.From); err != nil {
		return &Error{Msg: "the mail server refused the sender " + e.From + ": " + err.Error()}
	}
	for _, to := range e.To {
		if err := c.Rcpt(to); err != nil {
			return &Error{Msg: "the mail server refused the recipient " + to + ": " + err.Error()}
		}
	}
	w, err := c.Data()
	if err != nil {
		return &Error{Msg: "the mail server refused the message: " + err.Error()}
	}
	if _, err := w.Write(buildMail(e.From, e.To, m)); err != nil {
		return &Error{Msg: "sending the message failed: " + err.Error()}
	}
	if err := w.Close(); err != nil {
		return &Error{Msg: "the mail server didn't accept the message: " + err.Error()}
	}
	_ = c.Quit()
	return nil
}

func buildMail(from string, to []string, m Message) []byte {
	var b bytes.Buffer
	subj := "=?utf-8?B?" + base64.StdEncoding.EncodeToString([]byte(m.Title)) + "?="
	b.WriteString("From: StayArrwhile <" + from + ">\r\n")
	b.WriteString("To: " + strings.Join(to, ", ") + "\r\n")
	b.WriteString("Subject: " + subj + "\r\n")
	b.WriteString("Date: " + m.At.Format(time.RFC1123Z) + "\r\n")
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Message-ID: <" + strconv.FormatInt(m.At.UnixNano(), 36) + "@stayarrwhile>\r\n")
	text := m.Body
	if len(m.Fields) > 0 {
		text += "\n"
		for _, k := range sortedKeys(m.Fields) {
			text += "\n" + k + ": " + m.Fields[k]
		}
	}
	if m.URL != "" {
		text += "\n\n" + m.URL
	}
	if m.HTML == "" {
		b.WriteString("Content-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n")
		writeQP(&b, text)
		return b.Bytes()
	}
	boundary := "stayarr-" + strconv.FormatInt(m.At.UnixNano(), 36)
	b.WriteString("Content-Type: multipart/alternative; boundary=\"" + boundary + "\"\r\n\r\n")
	b.WriteString("--" + boundary + "\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n")
	writeQP(&b, text)
	b.WriteString("\r\n--" + boundary + "\r\nContent-Type: text/html; charset=utf-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n")
	writeQP(&b, m.HTML)
	b.WriteString("\r\n--" + boundary + "--\r\n")
	return b.Bytes()
}

func writeQP(b *bytes.Buffer, s string) {
	w := quotedprintable.NewWriter(b)
	_, _ = w.Write([]byte(strings.ReplaceAll(s, "\n", "\r\n")))
	_ = w.Close()
}

func trim(s string, n int) string {
	if len([]rune(s)) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}

func sortedKeys(m map[string]string) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	for i := 1; i < len(ks); i++ {
		for j := i; j > 0 && ks[j] < ks[j-1]; j-- {
			ks[j], ks[j-1] = ks[j-1], ks[j]
		}
	}
	return ks
}

func validURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

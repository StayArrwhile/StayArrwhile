// Package notify tells the owner and the household what happened: four
// channels (Discord webhook, ntfy, email over SMTP with STARTTLS, and a
// generic JSON webhook), an event × channel matrix, quiet hours that hold
// everything except chosen exceptions, a weekly digest, and per-user
// messages (request approved / available) by email, Jellyfin, Plex or ntfy.
//
// Every message goes through an outbox table, so held messages survive a
// restart and every delivery is on record.
package notify

import (
	"context"
	"crypto/x509"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/mediaserver"
	"github.com/stayarrwhile/stayarrwhile/internal/secrets"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
	"github.com/stayarrwhile/stayarrwhile/internal/users"
)

// Matrix events (D2Notifications rows).
const (
	EvGrab     = "grab"
	EvImport   = "imp"
	EvUpgrade  = "upg"
	EvFail     = "fail"
	EvRequest  = "rsub"
	EvApproved = "rapp"
	EvHealth   = "health"
	EvStorm    = "storm"
	EvDigest   = "digest"
	EvTest     = "test"
	// Per-user events.
	EvUserApproved  = "user_approved"
	EvUserAvailable = "user_available"
	EvUserDeclined  = "user_declined"
	EvUserUpgraded  = "user_upgraded"
)

// EventDef is a matrix row.
type EventDef struct {
	Key     string `json:"key"`
	Label   string `json:"label"`
	Example string `json:"example"`
	// Defaults per channel kind: discord, ntfy, email, webhook.
	defaults string
}

// Events are the matrix rows in order.
var Events = []EventDef{
	{EvGrab, "Grabbed", "Undertow S2E4 sent to qBittorrent", "0000"},
	{EvImport, "Imported", "Glass Harbour is ready to play", "1000"},
	{EvUpgrade, "Upgraded", "a file replaced by a better one", "1000"},
	{EvFail, "Failed / import blocked", "Low Orbit S1E6 blocked as a sample", "1110"},
	{EvRequest, "Request submitted", "Sam asked for Saltmarsh", "1100"},
	{EvApproved, "Request approved", "Ferryman approved", "0000"},
	{EvHealth, "Health warning", "Breakwater rate-limited", "1110"},
	{EvStorm, "Storm warning", "Halcyon Road: 4K unlikely day one", "1100"},
	{EvDigest, "Weekly digest", "summary of the week", "1010"},
}

// Kinds of channel, in matrix column order.
var Kinds = []string{"discord", "ntfy", "email", "webhook"}

func kindIndex(k string) int {
	for i, x := range Kinds {
		if x == k {
			return i
		}
	}
	return -1
}

// Settings is quiet hours and the digest.
type Settings struct {
	Quiet  Quiet  `json:"quiet"`
	Digest Digest `json:"digest"`
}

// Quiet hours, local time: from Start:StartMinute to End:EndMinute; the
// same start and end means none. The minutes (v0.4.1, item 101) let the
// owner pick half hours; settings saved before them read as whole hours.
type Quiet struct {
	Enabled     bool     `json:"enabled"`
	Start       int      `json:"start"`
	StartMinute int      `json:"startMinute"`
	End         int      `json:"end"`
	EndMinute   int      `json:"endMinute"`
	Exceptions  []string `json:"exceptions"`
}

// Digest is the weekly summary.
type Digest struct {
	Enabled bool `json:"enabled"`
	Day     int  `json:"day"` // 0 = Monday … 6 = Sunday
	Hour    int  `json:"hour"`
	New     bool `json:"new"`
	Next    bool `json:"next"`
	Want    bool `json:"want"`
	Sys     bool `json:"sys"`
	// LastSent is when the scheduled digest last went out.
	LastSent int64 `json:"lastSent"`
}

// DefaultSettings: quiet 23:00–07:00 except failures and health; digest
// Sunday 09:00 (fixtures).
func DefaultSettings() Settings {
	return Settings{
		Quiet:  Quiet{Enabled: true, Start: 23, End: 7, Exceptions: []string{EvFail, EvHealth}},
		Digest: Digest{Enabled: true, Day: 6, Hour: 9, New: true, Next: true, Want: true},
	}
}

const settingsKey = "notifications"

// Validate checks hours and exception names.
func (s Settings) Validate() error {
	bad := func(field, msg string) error {
		return &library.Problem{Status: 422, Title: "Check this setting", Detail: msg, Fix: "", Field: field}
	}
	if s.Quiet.Start < 0 || s.Quiet.Start > 23 || s.Quiet.End < 0 || s.Quiet.End > 23 {
		return bad("quiet", "Quiet hours start and end between 00 and 23.")
	}
	if s.Quiet.StartMinute < 0 || s.Quiet.StartMinute > 59 || s.Quiet.EndMinute < 0 || s.Quiet.EndMinute > 59 {
		return bad("quiet", "Quiet hours start and end on a minute between 00 and 59.")
	}
	if s.Digest.Day < 0 || s.Digest.Day > 6 || s.Digest.Hour < 0 || s.Digest.Hour > 23 {
		return bad("digest", "The digest goes out on a weekday at a whole hour.")
	}
	for _, e := range s.Quiet.Exceptions {
		if !isEvent(e) || e == EvDigest {
			return bad("quiet.exceptions", "Unknown exception "+e+".")
		}
	}
	return nil
}

func isEvent(k string) bool {
	for _, e := range Events {
		if e.Key == k {
			return true
		}
	}
	return false
}

// Service sends notifications.
type Service struct {
	DB       *db.DB
	Secrets  *secrets.Store
	Settings *settings.Store
	Clock    clock.Clock
	Bus      *events.Bus
	Log      *slog.Logger
	Users    *users.Service
	Media    *mediaserver.Service
	// HTTP is the SSRF-guarded client for webhooks and ntfy.
	HTTP *http.Client
	// Zone is the household's time zone (quiet hours, the digest).
	Zone *time.Location
	// ImageBase is the TMDB image base for Discord posters ("" = none).
	ImageBase string
	// PublicURL builds "open in StayArrwhile" links ("" = none).
	PublicURL func(ctx context.Context) string
	// Digest gathers the weekly digest's contents.
	DigestSource func(ctx context.Context) (DigestData, error)
	// RootCAs replaces system roots for SMTP (tests).
	RootCAs *x509.CertPool

	wake     chan struct{}
	healthMu sync.Mutex
	// deliverMu makes deliveries take turns; settingsMu does the same for
	// the settings' load-change-save.
	deliverMu  sync.Mutex
	settingsMu sync.Mutex
	// unroutedSlot is the digest slot last logged as routed nowhere (item 102).
	unroutedSlot atomic.Int64
	lastAlert    map[string]time.Time
}

func (s *Service) zone() *time.Location {
	if s.Zone != nil {
		return s.Zone
	}
	return time.Local
}

// Load returns the settings (defaults until saved).
func (s *Service) Load(ctx context.Context) (Settings, error) {
	st := DefaultSettings()
	err := s.Settings.LoadJSON(ctx, settingsKey, &st)
	if st.Quiet.Exceptions == nil {
		st.Quiet.Exceptions = []string{}
	}
	return st, err
}

// Save stores the settings (keeping the digest's last-sent time).
func (s *Service) Save(ctx context.Context, st Settings) (Settings, error) {
	if err := st.Validate(); err != nil {
		return st, err
	}
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	cur, _ := s.Load(ctx)
	st.Digest.LastSent = cur.Digest.LastSent
	if err := s.Settings.SaveJSON(ctx, settingsKey, st); err != nil {
		return st, fmt.Errorf("save notification settings: %w", err)
	}
	return st, nil
}

// --- channels ---

// ChannelInput creates or updates the channel of a kind. Secrets left
// empty keep their saved value.
type ChannelInput struct {
	Name     string            `json:"name"`
	Enabled  bool              `json:"enabled"`
	Settings map[string]any    `json:"settings"`
	Secrets  map[string]string `json:"secrets"`
}

// Channel is a channel as the API shows it.
type Channel struct {
	ID         int64             `json:"id"`
	Kind       string            `json:"kind"`
	Name       string            `json:"name"`
	Enabled    bool              `json:"enabled"`
	Settings   map[string]any    `json:"settings"`
	SecretsSet map[string]string `json:"secretsSet"` // field → ••••last4
	// State: live | setup (something missing) | off | error.
	State      string `json:"state"`
	StateText  string `json:"stateText"`
	Target     string `json:"target"`
	LastSentAt int64  `json:"lastSentAt"`
	LastError  string `json:"lastError"`
	Events     int    `json:"events"`
}

// secret fields per kind.
var secretFields = map[string][]string{
	"discord": {"webhookUrl"},
	"ntfy":    {"token"},
	"email":   {"password"},
	"webhook": {"url", "headerValue"},
}

var settingFields = map[string][]string{
	"discord": {"label"},
	"ntfy":    {"server", "topic", "priority"},
	"email":   {"host", "port", "security", "username", "from", "to", "skipVerify"},
	"webhook": {"headerName"},
}

func (s *Service) secretsOf(ctx context.Context, ch dbgen.NotifyChannel) map[string]string {
	out := map[string]string{}
	if ch.SecretRef == "" {
		return out
	}
	raw, err := s.Secrets.Get(ctx, ch.SecretRef)
	if err != nil {
		return out
	}
	_ = json.Unmarshal([]byte(raw), &out)
	return out
}

func settingsOf(ch dbgen.NotifyChannel) map[string]any {
	out := map[string]any{}
	_ = json.Unmarshal([]byte(ch.SettingsJson), &out)
	return out
}

func str(m map[string]any, k string) string {
	switch v := m[k].(type) {
	case string:
		return strings.TrimSpace(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(v)
	}
	return ""
}

func intOf(m map[string]any, k string) int {
	n, _ := strconv.Atoi(str(m, k))
	return n
}

func boolOf(m map[string]any, k string) bool { return str(m, k) == "true" }

func last4(v string) string {
	if len(v) <= 4 {
		return "••••"
	}
	return "••••" + v[len(v)-4:]
}

// state works out whether a channel can send.
func (s *Service) state(kind string, enabled bool, set map[string]any, sec map[string]string) (string, string, string) {
	if !enabled {
		return "off", "Off", map[string]string{"discord": "webhook", "ntfy": "topic", "email": "email", "webhook": "generic · POST JSON"}[kind]
	}
	switch kind {
	case "discord":
		label := or(str(set, "label"), "webhook")
		if sec["webhookUrl"] == "" {
			return "setup", "Needs a webhook URL", label
		}
		return "live", "Connected", label + " · webhook"
	case "ntfy":
		if str(set, "topic") == "" {
			return "setup", "Needs a topic", "no topic yet"
		}
		return "live", "Connected", "topic " + str(set, "topic")
	case "email":
		to := str(set, "to")
		if str(set, "host") == "" {
			return "setup", "Needs SMTP", or(to, "no recipient yet")
		}
		if to == "" || str(set, "from") == "" {
			return "setup", "Needs a sender and recipient", str(set, "host")
		}
		return "live", "Connected", to
	case "webhook":
		if sec["url"] == "" {
			return "setup", "Needs a URL", "POST · JSON · no URL yet"
		}
		return "live", "Connected", "POST · JSON"
	}
	return "off", "Off", ""
}

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func (s *Service) channelView(ctx context.Context, ch dbgen.NotifyChannel, routes []dbgen.NotifyRoute) Channel {
	set := settingsOf(ch)
	sec := s.secretsOf(ctx, ch)
	v := Channel{ID: ch.ID, Kind: ch.Kind, Name: ch.Name, Enabled: ch.Enabled != 0, Settings: set, SecretsSet: map[string]string{},
		LastSentAt: ch.LastSentAt, LastError: ch.LastError}
	for k, val := range sec {
		if val != "" {
			v.SecretsSet[k] = last4(val)
		}
	}
	v.State, v.StateText, v.Target = s.state(ch.Kind, ch.Enabled != 0, set, sec)
	if v.State == "live" && ch.LastError != "" && ch.LastSentAt == 0 {
		v.State, v.StateText = "error", "Last send failed"
	}
	for _, r := range routes {
		if r.ChannelID == ch.ID {
			v.Events++
		}
	}
	return v
}

// Channels lists the four channels (missing kinds appear as "off" stubs
// with id 0).
func (s *Service) Channels(ctx context.Context) ([]Channel, error) {
	rows, err := s.DB.Q.ListNotifyChannels(ctx)
	if err != nil {
		return nil, fmt.Errorf("list channels: %w", err)
	}
	routes, _ := s.DB.Q.ListNotifyRoutes(ctx)
	have := map[string]dbgen.NotifyChannel{}
	for _, r := range rows {
		have[r.Kind] = r
	}
	out := make([]Channel, 0, len(Kinds))
	for _, k := range Kinds {
		if r, ok := have[k]; ok {
			out = append(out, s.channelView(ctx, r, routes))
			continue
		}
		v := Channel{Kind: k, Name: titleOf(k), Settings: map[string]any{}, SecretsSet: map[string]string{}}
		v.State, v.StateText, v.Target = "off", "Not set up", map[string]string{"discord": "webhook", "ntfy": "topic", "email": "email", "webhook": "generic · POST JSON"}[k]
		out = append(out, v)
	}
	return out, nil
}

func titleOf(kind string) string {
	return map[string]string{"discord": "Discord", "ntfy": "ntfy", "email": "Email", "webhook": "Webhook"}[kind]
}

func fieldErr(field, msg string) error {
	return &library.Problem{Status: 422, Title: "Check this field", Detail: msg, Fix: "Correct it and try again.", Field: field}
}

// PutChannel creates or updates the channel of kind. A new channel gets
// the matrix defaults for its column.
func (s *Service) PutChannel(ctx context.Context, kind string, in ChannelInput) (Channel, error) {
	if kindIndex(kind) < 0 {
		return Channel{}, library.ErrNotFound
	}
	existing, err := s.DB.Q.GetNotifyChannelByKind(ctx, kind)
	isNew := errors.Is(err, sql.ErrNoRows)
	if err != nil && !isNew {
		return Channel{}, err
	}
	sec := map[string]string{}
	if !isNew {
		sec = s.secretsOf(ctx, existing)
	}
	for _, f := range secretFields[kind] {
		if v := strings.TrimSpace(in.Secrets[f]); v != "" {
			sec[f] = v
		}
	}
	set := map[string]any{}
	for _, f := range settingFields[kind] {
		if v, ok := in.Settings[f]; ok {
			set[f] = v
		}
	}
	if err := s.validateChannel(kind, set, sec); err != nil {
		return Channel{}, err
	}
	setJSON, _ := json.Marshal(set)
	secJSON, _ := json.Marshal(sec)
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = titleOf(kind)
	}
	main := sec[secretFields[kind][0]]
	now := s.Clock.Now().UnixMilli()
	ref := "notify:" + kind
	var id int64
	err = s.DB.Tx(ctx, func(q *dbgen.Queries) error {
		if err := s.Secrets.PutTx(ctx, q, ref, string(secJSON)); err != nil {
			return err
		}
		if isNew {
			ch, err := q.CreateNotifyChannel(ctx, dbgen.CreateNotifyChannelParams{Kind: kind, Name: name, SettingsJson: string(setJSON),
				SecretRef: ref, SecretLast4: last4(main), Enabled: b2i(in.Enabled), Now: now})
			if err != nil {
				return err
			}
			id = ch.ID
			ki := kindIndex(kind)
			for _, e := range Events {
				if e.defaults[ki] == '1' {
					if err := q.AddNotifyRoute(ctx, dbgen.AddNotifyRouteParams{Event: e.Key, ChannelID: id}); err != nil {
						return err
					}
				}
			}
			return nil
		}
		id = existing.ID
		return q.UpdateNotifyChannel(ctx, dbgen.UpdateNotifyChannelParams{ID: id, Name: name, SettingsJson: string(setJSON),
			SecretRef: ref, SecretLast4: last4(main), Enabled: b2i(in.Enabled), Now: now})
	})
	if err != nil {
		return Channel{}, fmt.Errorf("save channel: %w", err)
	}
	s.Log.Info("notification channel saved", "kind", kind, "enabled", in.Enabled)
	ch, _ := s.DB.Q.GetNotifyChannel(ctx, id)
	routes, _ := s.DB.Q.ListNotifyRoutes(ctx)
	return s.channelView(ctx, ch, routes), nil
}

func (s *Service) validateChannel(kind string, set map[string]any, sec map[string]string) error {
	switch kind {
	case "discord":
		if u := sec["webhookUrl"]; u != "" && !validURL(u) {
			return fieldErr("secrets.webhookUrl", "Paste the webhook URL from Discord: Server settings · Integrations · Webhooks.")
		}
	case "ntfy":
		if srv := str(set, "server"); srv != "" && !validURL(srv) {
			return fieldErr("settings.server", "Enter the ntfy server address, like https://ntfy.sh.")
		}
		if t := str(set, "topic"); t != "" && !topicRe(t) {
			return fieldErr("settings.topic", "Use letters, numbers, dashes and underscores for the topic.")
		}
		if p := intOf(set, "priority"); p < 0 || p > 5 {
			return fieldErr("settings.priority", "Priority is 1 (min) to 5 (max).")
		}
	case "email":
		if p := intOf(set, "port"); str(set, "port") != "" && (p < 1 || p > 65535) {
			return fieldErr("settings.port", "Use a port between 1 and 65535 (587 for STARTTLS, 465 for TLS).")
		}
		if sec := str(set, "security"); sec != "" && sec != "starttls" && sec != "tls" && sec != "none" {
			return fieldErr("settings.security", "Pick STARTTLS, TLS or none.")
		}
		for _, f := range []string{"from", "to"} {
			if v := str(set, f); v != "" {
				for _, a := range strings.Split(v, ",") {
					if _, err := mail.ParseAddress(strings.TrimSpace(a)); err != nil {
						return fieldErr("settings."+f, "Enter an email address like owner@home.lan.")
					}
				}
			}
		}
	case "webhook":
		if u := sec["url"]; u != "" && !validURL(u) {
			return fieldErr("secrets.url", "Enter the URL to POST to, starting with http:// or https://.")
		}
	}
	return nil
}

func topicRe(t string) bool {
	if len(t) == 0 || len(t) > 64 {
		return false
	}
	for _, r := range t {
		ok := r == '-' || r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
		if !ok {
			return false
		}
	}
	return true
}

func b2i(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// sender builds the channel's sender.
func (s *Service) sender(ctx context.Context, ch dbgen.NotifyChannel) (Sender, error) {
	set := settingsOf(ch)
	sec := s.secretsOf(ctx, ch)
	switch ch.Kind {
	case "discord":
		return &Discord{WebhookURL: sec["webhookUrl"], HTTP: s.HTTP, ImageBase: s.ImageBase}, nil
	case "ntfy":
		return &Ntfy{Server: str(set, "server"), Topic: str(set, "topic"), Token: sec["token"], Priority: intOf(set, "priority"), HTTP: s.HTTP}, nil
	case "email":
		return s.emailFor(set, sec, splitList(str(set, "to"))), nil
	case "webhook":
		return &Webhook{URL: sec["url"], HeaderName: str(set, "headerName"), HeaderVal: sec["headerValue"], HTTP: s.HTTP}, nil
	}
	return nil, fmt.Errorf("unknown channel %s", ch.Kind)
}

func (s *Service) emailFor(set map[string]any, sec map[string]string, to []string) *Email {
	return &Email{Host: str(set, "host"), Port: intOf(set, "port"), Security: or(str(set, "security"), "starttls"), Username: str(set, "username"),
		Password: sec["password"], From: str(set, "from"), To: to, SkipVerify: boolOf(set, "skipVerify"), RootCAs: s.RootCAs}
}

func splitList(v string) []string {
	var out []string
	for _, p := range strings.Split(v, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// --- the matrix ---

// Route is one switch of the matrix.
type Route struct {
	Event     string `json:"event"`
	ChannelID int64  `json:"channelId"`
}

// Routes lists the switched-on routes.
func (s *Service) Routes(ctx context.Context) ([]Route, error) {
	rows, err := s.DB.Q.ListNotifyRoutes(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Route, 0, len(rows))
	for _, r := range rows {
		out = append(out, Route{Event: r.Event, ChannelID: r.ChannelID})
	}
	return out, nil
}

// SetRoutes replaces the matrix.
func (s *Service) SetRoutes(ctx context.Context, routes []Route) ([]Route, error) {
	chans, err := s.DB.Q.ListNotifyChannels(ctx)
	if err != nil {
		return nil, err
	}
	ok := map[int64]bool{}
	for _, c := range chans {
		ok[c.ID] = true
	}
	for _, r := range routes {
		if !isEvent(r.Event) || !ok[r.ChannelID] {
			return nil, fieldErr("routes", "Unknown event or channel in the matrix.")
		}
	}
	err = s.DB.Tx(ctx, func(q *dbgen.Queries) error {
		if err := q.ClearNotifyRoutes(ctx); err != nil {
			return err
		}
		for _, r := range routes {
			if err := q.AddNotifyRoute(ctx, dbgen.AddNotifyRouteParams{Event: r.Event, ChannelID: r.ChannelID}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("save matrix: %w", err)
	}
	return s.Routes(ctx)
}

// ResetRoutes puts every existing channel's column back to the defaults.
func (s *Service) ResetRoutes(ctx context.Context) ([]Route, error) {
	chans, err := s.DB.Q.ListNotifyChannels(ctx)
	if err != nil {
		return nil, err
	}
	var routes []Route
	for _, c := range chans {
		ki := kindIndex(c.Kind)
		for _, e := range Events {
			if e.defaults[ki] == '1' {
				routes = append(routes, Route{Event: e.Key, ChannelID: c.ID})
			}
		}
	}
	return s.SetRoutes(ctx, routes)
}

// --- quiet hours ---

// InQuiet reports whether t falls in quiet hours, and when they end.
func (q Quiet) InQuiet(t time.Time) (bool, time.Time) {
	start, stop := q.Start*60+q.StartMinute, q.End*60+q.EndMinute
	if !q.Enabled || start == stop {
		return false, time.Time{}
	}
	m := t.Hour()*60 + t.Minute()
	in := false
	if start < stop {
		in = m >= start && m < stop
	} else {
		in = m >= start || m < stop
	}
	if !in {
		return false, time.Time{}
	}
	end := time.Date(t.Year(), t.Month(), t.Day(), q.End, q.EndMinute, 0, 0, t.Location())
	if !end.After(t) {
		end = end.AddDate(0, 0, 1)
	}
	return true, end
}

// Breaks reports whether event is an exception that breaks through.
func (q Quiet) Breaks(event string) bool {
	for _, e := range q.Exceptions {
		if e == event {
			return true
		}
	}
	return false
}

// releaseAt says when a message for event may go: now, or when quiet
// hours end.
func (s *Service) releaseAt(st Settings, event string) (time.Time, bool) {
	now := s.Clock.Now()
	if event == EvDigest || event == EvTest {
		return now, false
	}
	in, end := st.Quiet.InQuiet(now.In(s.zone()))
	if in && !st.Quiet.Breaks(event) {
		return end, true
	}
	return now, false
}

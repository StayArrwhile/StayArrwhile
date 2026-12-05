package testfakes

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Post is one JSON body a fake webhook received.
type Post struct {
	Path    string
	Headers http.Header
	Body    map[string]any
}

// Hooks fakes Discord webhooks, an ntfy server and a generic webhook: it
// records every JSON POST. Paths starting /api/webhooks/ answer like
// Discord (204); the root answers like ntfy (200 with a message id);
// anything else 200. FailNext makes the next N posts answer 500.
type Hooks struct {
	*httptest.Server
	mu       sync.Mutex
	posts    []Post
	FailNext int
	// NtfyToken, when set, must be sent as "Bearer <token>" to the ntfy root.
	NtfyToken string
	// OnPost, when set, runs as each request arrives, before it is answered
	// or recorded, so a test can hold a delivery there. Set it before the
	// first request.
	OnPost  func()
	arrived atomic.Int64
}

// WaitArrivals waits until n requests have arrived (answered or not) or d
// has passed, and reports whether they did.
func (h *Hooks) WaitArrivals(n int64, d time.Duration) bool {
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(2 * time.Millisecond) {
		if h.arrived.Load() >= n {
			return true
		}
	}
	return h.arrived.Load() >= n
}

// NewHooks starts the fake.
func NewHooks(addr ...string) *Hooks {
	h := &Hooks{}
	h.Server = newServer(http.HandlerFunc(h.serve), addr)
	return h
}

func (h *Hooks) serve(w http.ResponseWriter, r *http.Request) {
	h.arrived.Add(1)
	if h.OnPost != nil {
		h.OnPost()
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var body map[string]any
	b, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err := json.Unmarshal(b, &body); err != nil {
		http.Error(w, "not JSON", http.StatusBadRequest)
		return
	}
	if h.FailNext > 0 {
		h.FailNext--
		http.Error(w, "boom", http.StatusInternalServerError)
		return
	}
	if r.URL.Path == "/" && h.NtfyToken != "" && r.Header.Get("Authorization") != "Bearer "+h.NtfyToken {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"code":40101,"http":401,"error":"unauthorized"}`)) //nolint:misspell // ntfy's own words
		return
	}
	h.posts = append(h.posts, Post{Path: r.URL.Path, Headers: r.Header.Clone(), Body: body})
	switch {
	case strings.HasPrefix(r.URL.Path, "/api/webhooks/"):
		w.WriteHeader(http.StatusNoContent)
	case r.URL.Path == "/":
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"id":"fk%d","time":%d,"expires":%d,"event":"message","topic":%q,"message":%q}`,
			len(h.posts), time.Now().Unix(), time.Now().Add(12*time.Hour).Unix(), body["topic"], body["message"])
	default:
		w.WriteHeader(http.StatusOK)
	}
}

// Posts returns what was received on path ("" = everything).
func (h *Hooks) Posts(path string) []Post {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []Post
	for _, p := range h.posts {
		if path == "" || p.Path == path {
			out = append(out, p)
		}
	}
	return out
}

// Mail is one message the fake SMTP server accepted.
type Mail struct {
	From     string
	To       []string
	Data     string
	TLS      bool
	AuthUser string
}

// SMTP is a fake mail server with STARTTLS (a self-signed certificate)
// and AUTH PLAIN.
type SMTP struct {
	Addr     string
	Host     string
	Port     int
	Username string
	Password string
	// NoStartTLS leaves STARTTLS out of EHLO.
	NoStartTLS bool

	ln    net.Listener
	tls   *tls.Config
	pool  *x509.CertPool
	mu    sync.Mutex
	mails []Mail
	wg    sync.WaitGroup
}

// NewSMTP starts the fake on addr ("" = a random loopback port).
func NewSMTP(user, pass string, addr ...string) *SMTP {
	a := "127.0.0.1:0"
	if len(addr) > 0 && addr[0] != "" {
		a = addr[0]
	}
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", a)
	if err != nil {
		panic(fmt.Sprintf("testfakes: smtp listen on %s: %v", a, err))
	}
	cert, pool := selfSigned()
	s := &SMTP{Username: user, Password: pass, ln: ln, pool: pool,
		tls: &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}}
	tcp := ln.Addr().(*net.TCPAddr)
	s.Addr, s.Host, s.Port = ln.Addr().String(), "127.0.0.1", tcp.Port
	s.wg.Add(1)
	go s.accept()
	return s
}

// CertPool trusts the fake's certificate.
func (s *SMTP) CertPool() *x509.CertPool { return s.pool }

// Close stops the server.
func (s *SMTP) Close() {
	_ = s.ln.Close()
	s.wg.Wait()
}

// Mails returns the accepted messages.
func (s *SMTP) Mails() []Mail {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Mail(nil), s.mails...)
}

func (s *SMTP) accept() {
	defer s.wg.Done()
	for {
		c, err := s.ln.Accept()
		if err != nil {
			return
		}
		go s.session(c)
	}
}

func (s *SMTP) session(c net.Conn) {
	defer func() { _ = c.Close() }()
	_ = c.SetDeadline(time.Now().Add(30 * time.Second))
	rd := bufio.NewReader(c)
	w := func(line string) { _, _ = io.WriteString(c, line+"\r\n") }
	w("220 fake.home.lan ESMTP")
	secure, authed := false, ""
	var m Mail
	for {
		line, err := rd.ReadString('\n')
		if err != nil {
			return
		}
		cmd := strings.TrimRight(line, "\r\n")
		up := strings.ToUpper(cmd)
		switch {
		case strings.HasPrefix(up, "EHLO"), strings.HasPrefix(up, "HELO"):
			_, _ = io.WriteString(c, "250-fake.home.lan\r\n")
			if !secure && !s.NoStartTLS {
				_, _ = io.WriteString(c, "250-STARTTLS\r\n")
			}
			if secure || s.NoStartTLS {
				_, _ = io.WriteString(c, "250-AUTH PLAIN\r\n")
			}
			w("250 8BITMIME")
		case up == "STARTTLS":
			w("220 Ready to start TLS")
			tc := tls.Server(c, s.tls)
			if err := tc.HandshakeContext(context.Background()); err != nil {
				return
			}
			c, rd, secure = tc, bufio.NewReader(tc), true
		case strings.HasPrefix(up, "AUTH PLAIN"):
			arg := strings.TrimSpace(cmd[len("AUTH PLAIN"):])
			if arg == "" {
				w("334 ")
				l, _ := rd.ReadString('\n')
				arg = strings.TrimSpace(l)
			}
			raw, _ := base64.StdEncoding.DecodeString(arg)
			parts := strings.Split(string(raw), "\x00")
			if len(parts) == 3 && parts[1] == s.Username && parts[2] == s.Password {
				authed = parts[1]
				w("235 2.7.0 Authentication successful")
			} else {
				w("535 5.7.8 Authentication credentials invalid")
			}
		case strings.HasPrefix(up, "MAIL FROM:"):
			if s.Username != "" && authed == "" {
				w("530 5.7.0 Authentication required")
				continue
			}
			m = Mail{From: strings.Trim(cmd[len("MAIL FROM:"):], " <>"), TLS: secure, AuthUser: authed}
			w("250 OK")
		case strings.HasPrefix(up, "RCPT TO:"):
			m.To = append(m.To, strings.Trim(cmd[len("RCPT TO:"):], " <>"))
			w("250 OK")
		case up == "DATA":
			w("354 End data with <CR><LF>.<CR><LF>")
			var b strings.Builder
			for {
				l, err := rd.ReadString('\n')
				if err != nil {
					return
				}
				if l == ".\r\n" {
					break
				}
				b.WriteString(l)
			}
			m.Data = b.String()
			s.mu.Lock()
			s.mails = append(s.mails, m)
			s.mu.Unlock()
			w("250 OK queued")
		case up == "QUIT":
			w("221 Bye")
			return
		case up == "RSET", up == "NOOP":
			w("250 OK")
		default:
			w("502 Command not implemented")
		}
	}
}

func selfSigned() (tls.Certificate, *x509.CertPool) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "fake.home.lan"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
		DNSNames: []string{"localhost", "fake.home.lan"}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true, IsCA: true}
	der, _ := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	cert, _ := x509.ParseCertificate(der)
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: cert}, pool
}

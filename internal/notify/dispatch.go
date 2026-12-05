package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/db"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/mediaserver"
	"github.com/stayarrwhile/stayarrwhile/internal/users"
)

// Outbox targets.
const (
	TargetChannel  = "channel"
	TargetEmail    = "user_email"
	TargetJellyfin = "user_jellyfin"
	TargetPlex     = "user_plex"
	TargetNtfy     = "user_ntfy"
)

// Run routes bus events to the outbox and delivers due messages until
// ctx ends.
func (s *Service) Run(ctx context.Context) {
	if s.wake == nil {
		s.wake = make(chan struct{}, 1)
	}
	// Queued: a message is sent over HTTP before the next event is read, and
	// an event dropped meanwhile is a notification never sent (v0.2.3,
	// hardening E1).
	sub := s.Bus.SubscribeQueued(func(e events.Event) bool { return routable(e.Type) })
	defer sub.Close()
	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	s.Deliver(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case e, ok := <-sub.C:
			if !ok {
				return
			}
			s.Handle(ctx, e)
			s.Deliver(ctx)
		case <-s.wake:
			s.Deliver(ctx)
		case <-tick.C:
			if _, err := s.SendDigest(ctx, false); err != nil {
				s.Log.Warn("weekly digest", "err", err)
			}
			s.Deliver(ctx)
		}
	}
}

func routable(t string) bool {
	switch t {
	case "release.grabbed", "import.done", "upgrade.done", "download.failed", "import.blocked",
		"request.created", "request.decided", "request.available", "health.changed", "indexer.status", "storm.warning":
		return true
	}
	return false
}

// Wake asks the delivery loop to look at the outbox now.
func (s *Service) Wake() {
	if s.wake == nil {
		return
	}
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func asMap(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	b, err := json.Marshal(v)
	if err != nil {
		return map[string]any{}
	}
	out := map[string]any{}
	_ = json.Unmarshal(b, &out)
	return out
}

func get(m map[string]any, k string) string {
	switch v := m[k].(type) {
	case string:
		return v
	case float64:
		return fmt.Sprintf("%g", v)
	case int64:
		return fmt.Sprint(v)
	case int:
		return fmt.Sprint(v)
	case bool:
		return fmt.Sprint(v)
	case []string:
		// A series import's episodes ("S02E04", "S02E05"): they were
		// dropped, so the notice said only "Imported Undertow" (item 134,
		// R10-9).
		return strings.Join(v, ", ")
	case []any:
		var parts []string
		for _, x := range v {
			if str, ok := x.(string); ok {
				parts = append(parts, str)
			}
		}
		return strings.Join(parts, ", ")
	}
	return ""
}

func ids(m map[string]any, k string) []int64 {
	var out []int64
	switch v := m[k].(type) {
	case []int64:
		return v
	case []any:
		for _, x := range v {
			if f, ok := x.(float64); ok {
				out = append(out, int64(f))
			}
		}
	}
	return out
}

func (s *Service) link(ctx context.Context, p string) string {
	if s.PublicURL == nil {
		return ""
	}
	base := strings.TrimRight(s.PublicURL(ctx), "/")
	if base == "" {
		return ""
	}
	return base + p
}

// Handle turns one bus event into outbox rows: the owner's channels per
// the matrix, and the watchers' own channels for request events.
func (s *Service) Handle(ctx context.Context, e events.Event) {
	d := asMap(e.Data)
	now := s.Clock.Now()
	var ev string
	m := Message{At: now, Data: e.Data, Fields: map[string]string{}}
	switch e.Type {
	case "release.grabbed":
		ev = EvGrab
		m.Title = "Grabbed · " + or(get(d, "itemName"), get(d, "title"))
		m.Body = fmt.Sprintf("%s sent to %s.", get(d, "title"), or(get(d, "client"), "the download client"))
		m.Fields["Quality"], m.Fields["Indexer"] = get(d, "quality"), get(d, "indexer")
	case "import.done":
		ev = EvImport
		m.Title = get(d, "title") + " is ready to play"
		m.Body = "Imported " + get(d, "title")
		if eps := get(d, "episodes"); eps != "" {
			m.Body += " " + eps
		}
		if q := get(d, "quality"); q != "" {
			m.Fields["Quality"] = q
		}
		m.Body += "."
	case "upgrade.done":
		ev = EvUpgrade
		m.Title = get(d, "title") + " upgraded"
		m.Body = "A better file replaced the old one (" + get(d, "quality") + ")."
	case "download.failed":
		ev = EvFail
		m.Title = "Download failed · " + get(d, "title")
		m.Body = or(get(d, "reason"), "The download client reported a failure.") + " StayArrwhile will look for another release."
		m.Priority = 4
	case "import.blocked":
		ev = EvFail
		m.Title = "Import blocked · " + get(d, "title")
		b := asMap(d["blocked"])
		m.Body = or(get(b, "detail"), "It needs you in Activity.")
		m.URL = s.link(ctx, "/activity")
		m.Priority = 4
	case "request.created":
		ev = EvRequest
		by := get(asMap(d["extra"]), "by")
		m.Title = by + " asked for " + get(d, "title")
		m.Body = "A " + kindName(get(d, "kind")) + " request is waiting for your decision."
		if why := get(asMap(d["extra"]), "autoFailed"); why != "" {
			m.Body = "Auto-approve couldn't add it (" + strings.TrimSuffix(why, ".") + "), so it's waiting for your decision."
		} else if get(d, "status") != "pending" || get(asMap(d["extra"]), "auto") == "true" {
			m.Body = "Approved automatically and searching now."
		}
		m.URL = s.link(ctx, "/requests")
	case "request.decided":
		approved := get(asMap(d["extra"]), "approved") == "true"
		s.userEvent(ctx, d, map[bool]string{true: EvUserApproved, false: EvUserDeclined}[approved])
		if !approved {
			return
		}
		ev = EvApproved
		m.Title = get(d, "title") + " approved"
		m.Body = "Approved by " + get(asMap(d["extra"]), "by") + ". Searching now."
	case "request.available":
		s.userEvent(ctx, d, EvUserAvailable)
		return
	case "health.changed":
		ev = EvHealth
		kind := get(d, "kind")
		m.Title = "Health warning"
		switch kind {
		case "file_missing":
			m.Body = get(d, "title") + ": a file is missing from disk (" + get(d, "path") + ")."
			if n := get(d, "count"); n != "" && n != "1" {
				m.Body = n + " files are missing from disk, for example " + get(d, "title") + " (" + get(d, "path") + "). Check the share is mounted."
			}
		default:
			m.Body = or(get(d, "message"), "Something needs a look in System.")
		}
		if !s.debounce(ev + ":" + kind + ":" + get(d, "title")) {
			return
		}
		m.URL = s.link(ctx, "/system")
	case "indexer.status":
		if get(d, "failing") != "true" || get(d, "reason") == "" {
			return
		}
		ev = EvHealth
		m.Title = "Indexer trouble · " + get(d, "name")
		m.Body = get(d, "name") + ": " + strings.ReplaceAll(get(d, "reason"), "_", " ") + "."
		if msg := get(d, "message"); msg != "" {
			m.Body = get(d, "name") + ": " + msg
		}
		if !s.debounce(ev + ":ix:" + get(d, "name") + ":" + get(d, "reason")) {
			return
		}
		m.URL = s.link(ctx, "/indexers")
	case "storm.warning":
		ev = EvStorm
		m.Title = "Storm warning · " + or(get(d, "title"), get(d, "itemTitle"))
		m.Body = or(get(d, "headline"), get(d, "problem"))
		if m.Body == "" {
			m.Body = "Something in the Forecast needs a look."
		}
		m.URL = s.link(ctx, "/forecast")
	default:
		return
	}
	m.Event = ev
	s.route(ctx, m)
}

func kindName(k string) string {
	if k == "series" {
		return "series"
	}
	return "film"
}

// debounce allows one alert per key every 6 hours.
func (s *Service) debounce(key string) bool {
	s.healthMu.Lock()
	defer s.healthMu.Unlock()
	if s.lastAlert == nil {
		s.lastAlert = map[string]time.Time{}
	}
	now := s.Clock.Now()
	if t, ok := s.lastAlert[key]; ok && now.Sub(t) < 6*time.Hour {
		return false
	}
	s.lastAlert[key] = now
	return true
}

// route queues m for every channel the matrix sends its event to.
func (s *Service) route(ctx context.Context, m Message) int {
	st, _ := s.Load(ctx)
	routes, err := s.DB.Q.ListNotifyRoutes(ctx)
	if err != nil {
		return 0
	}
	n := 0
	for _, r := range routes {
		if r.Event != m.Event {
			continue
		}
		ch, err := s.DB.Q.GetNotifyChannel(ctx, r.ChannelID)
		if err != nil {
			continue
		}
		s.enqueue(ctx, st, m, &ch.ID, nil, TargetChannel)
		n++
	}
	return n
}

func (s *Service) enqueue(ctx context.Context, st Settings, m Message, channelID, userID *int64, target string) {
	release, held := s.releaseAt(st, m.Event)
	status := "queued"
	if held {
		status = "held"
	}
	payload, _ := json.Marshal(m)
	if _, err := s.DB.Q.EnqueueNotification(ctx, dbgen.EnqueueNotificationParams{Event: m.Event, ChannelID: channelID, UserID: userID,
		Target: target, Title: m.Title, Body: m.Body, PayloadJson: string(payload), Status: status, ReleaseAt: release.UnixMilli(),
		Now: s.Clock.Now().UnixMilli()}); err != nil {
		s.Log.Warn("queue notification", "event", m.Event, "err", err)
	}
}

// userEvent queues a request event for the requester and the "Me too"
// voters on the ways each of them chose.
func (s *Service) userEvent(ctx context.Context, d map[string]any, ev string) {
	if s.Users == nil {
		return
	}
	st, _ := s.Load(ctx)
	title := get(d, "title")
	note := get(d, "note")
	seen := map[int64]bool{}
	for _, uid := range ids(d, "watchers") {
		if seen[uid] {
			continue
		}
		seen[uid] = true
		u, err := s.Users.Get(ctx, uid)
		if err != nil || u.Suspended {
			continue
		}
		n := u.Notify
		want := map[string]bool{EvUserApproved: n.Approved, EvUserAvailable: n.Available, EvUserDeclined: n.Declined, EvUserUpgraded: n.Upgraded}[ev]
		if !want {
			continue
		}
		m := Message{Event: ev, At: s.Clock.Now(), Fields: map[string]string{}}
		switch ev {
		case EvUserApproved:
			m.Title = title + " was approved"
			m.Body = "Your request for " + title + " was approved. You'll be told again when it's ready to watch."
		case EvUserDeclined:
			m.Title = title + " was declined"
			m.Body = "Your request for " + title + " was declined."
			if note != "" {
				m.Body += " “" + note + "”"
			}
		case EvUserAvailable:
			m.Title = title + " is ready to watch"
			m.Body = title + " is in the library now. Enjoy!"
		case EvUserUpgraded:
			m.Title = title + " got better"
			m.Body = "A better copy of " + title + " replaced the old one."
		}
		if note != "" && ev == EvUserApproved {
			m.Body += " Note: “" + note + "”"
		}
		uidCopy := uid
		if n.Email && u.Email != "" {
			s.enqueue(ctx, st, m, nil, &uidCopy, TargetEmail)
		}
		if n.Jellyfin && s.Media != nil && s.Media.HasLink(ctx, uid, mediaserver.Jellyfin) {
			s.enqueue(ctx, st, m, nil, &uidCopy, TargetJellyfin)
		}
		if n.Plex && ev == EvUserAvailable && s.Media != nil && s.Media.HasLink(ctx, uid, mediaserver.Plex) {
			s.enqueue(ctx, st, m, nil, &uidCopy, TargetPlex)
		}
		if n.Ntfy && n.NtfyTopic != "" {
			s.enqueue(ctx, st, m, nil, &uidCopy, TargetNtfy)
		}
	}
}

// Deliver sends every due message (queued, or held past quiet hours).
//
// One delivery at a time: it runs from the delivery loop and from web
// requests (the test digest), and two at once would each list the same
// due messages and send them (v0.2.3, hardening N1).
func (s *Service) Deliver(ctx context.Context) int {
	s.deliverMu.Lock()
	defer s.deliverMu.Unlock()
	now := s.Clock.Now()
	due, err := s.DB.Q.DueNotifications(ctx, now.UnixMilli())
	if err != nil {
		return 0
	}
	n := 0
	for _, o := range due {
		var m Message
		_ = json.Unmarshal([]byte(o.PayloadJson), &m)
		if m.Title == "" {
			m.Title, m.Body = o.Title, o.Body
		}
		skipped, err := s.deliver(ctx, o, m)
		status, errText, release := "sent", "", int64(0)
		switch {
		case skipped != "":
			status, errText = "skipped", skipped
		case err != nil:
			errText = err.Error()
			if o.Attempts+1 >= 5 {
				status = "failed"
			} else {
				status = "queued"
				release = now.Add(time.Duration(1<<o.Attempts) * 30 * time.Second).UnixMilli()
			}
			s.Log.Warn("notification not delivered", "id", o.ID, "event", o.Event, "target", o.Target, "attempt", o.Attempts+1, "err", errText)
		default:
			n++
		}
		if status != "queued" {
			release = o.ReleaseAt
		}
		// A message that went out must be marked sent even if the database is
		// busy just now: left "queued", it would be sent again.
		if err := db.RetryBusy(ctx, 2*time.Minute, func() error {
			return s.DB.Q.FinishNotification(ctx, dbgen.FinishNotificationParams{Status: status, Error: errText, Now: now.UnixMilli(), ReleaseAt: release, ID: o.ID})
		}); err != nil && ctx.Err() == nil {
			s.Log.Warn("record a notification's outcome", "id", o.ID, "status", status, "err", err)
		}
		if o.ChannelID != nil {
			_ = s.DB.Q.SetNotifyChannelResult(ctx, dbgen.SetNotifyChannelResultParams{Now: now.UnixMilli(), Error: errOrEmpty(status, errText), ID: *o.ChannelID})
		}
	}
	return n
}

func errOrEmpty(status, e string) string {
	if status == "sent" || status == "skipped" {
		return ""
	}
	return e
}

// deliver sends one outbox row. skipped is a plain reason when it can't
// be sent at all (channel off, no SMTP).
func (s *Service) deliver(ctx context.Context, o dbgen.NotifyOutbox, m Message) (skipped string, err error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	switch o.Target {
	case TargetChannel:
		if o.ChannelID == nil {
			return "channel removed", nil
		}
		ch, err := s.DB.Q.GetNotifyChannel(ctx, *o.ChannelID)
		if err != nil {
			return "channel removed", nil
		}
		set, sec := settingsOf(ch), s.secretsOf(ctx, ch)
		if state, text, _ := s.state(ch.Kind, ch.Enabled != 0, set, sec); state != "live" {
			return text, nil
		}
		snd, err := s.sender(ctx, ch)
		if err != nil {
			return "", err
		}
		return "", snd.Send(ctx, m)
	case TargetEmail:
		if o.UserID == nil {
			return "no user", nil
		}
		u, err := s.Users.Get(ctx, *o.UserID)
		if err != nil || u.Email == "" {
			return "no email address", nil
		}
		ch, err := s.DB.Q.GetNotifyChannelByKind(ctx, "email")
		if err != nil {
			return "no mail server set", nil
		}
		set, sec := settingsOf(ch), s.secretsOf(ctx, ch)
		if str(set, "host") == "" || str(set, "from") == "" {
			return "no mail server set", nil
		}
		return "", s.emailFor(set, sec, []string{u.Email}).Send(ctx, m)
	case TargetJellyfin:
		if o.UserID == nil || s.Media == nil {
			return "no user", nil
		}
		n, err := s.Media.MessageUser(ctx, *o.UserID, m.Title, m.Body)
		if errors.Is(err, mediaserver.ErrNotLinked) {
			return "no Jellyfin account linked", nil
		}
		if err != nil {
			return "", err
		}
		if n == 0 {
			return "no Jellyfin app open right now", nil
		}
		return "", nil
	case TargetPlex:
		// Plex has no API for messaging a user. The path-scoped refresh
		// right after the import makes Plex announce the new title itself
		// ("New content" notifications in the person's Plex app).
		return "Plex announces new titles itself after the library refresh", nil
	case TargetNtfy:
		if o.UserID == nil {
			return "no user", nil
		}
		u, err := s.Users.Get(ctx, *o.UserID)
		if err != nil || u.Notify.NtfyTopic == "" {
			return "no ntfy topic", nil
		}
		server, token := "", ""
		if ch, err := s.DB.Q.GetNotifyChannelByKind(ctx, "ntfy"); err == nil {
			server, token = str(settingsOf(ch), "server"), s.secretsOf(ctx, ch)["token"]
		}
		return "", (&Ntfy{Server: server, Topic: u.Notify.NtfyTopic, Token: token, HTTP: s.HTTP}).Send(ctx, m)
	}
	return "unknown target", nil
}

// --- tests and the digest ---

// TestResult is one channel's test.
type TestResult struct {
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	OK      bool   `json:"ok"`
	Skipped string `json:"skipped,omitempty"`
	Error   string `json:"error,omitempty"`
}

// SendTest sends a test message to every channel straight away (quiet
// hours don't apply). kind "" means all channels.
func (s *Service) SendTest(ctx context.Context, kind string) ([]TestResult, error) {
	chans, err := s.DB.Q.ListNotifyChannels(ctx)
	if err != nil {
		return nil, err
	}
	now := s.Clock.Now()
	m := Message{Event: EvTest, At: now, Title: "StayArrwhile test", Body: "If you can read this, StayArrwhile can reach this channel. " +
		"Sent " + now.In(s.zone()).Format("Mon 2 Jan 15:04") + "."}
	out := []TestResult{}
	for _, ch := range chans {
		if kind != "" && ch.Kind != kind {
			continue
		}
		r := TestResult{Kind: ch.Kind, Name: ch.Name}
		set, sec := settingsOf(ch), s.secretsOf(ctx, ch)
		if state, text, _ := s.state(ch.Kind, ch.Enabled != 0, set, sec); state != "live" {
			r.Skipped = text
			out = append(out, r)
			continue
		}
		snd, err := s.sender(ctx, ch)
		if err == nil {
			err = snd.Send(ctx, m)
		}
		if err != nil {
			r.Error = err.Error()
		} else {
			r.OK = true
		}
		_ = s.DB.Q.SetNotifyChannelResult(ctx, dbgen.SetNotifyChannelResultParams{Now: now.UnixMilli(), Error: r.Error, ID: ch.ID})
		s.Log.Info("notification test", "kind", ch.Kind, "ok", r.OK)
		out = append(out, r)
	}
	return out, nil
}

// SendDigest queues the digest for every channel routed for it. test
// sends it now; otherwise only when it's due (once a week at the chosen
// day and hour).
func (s *Service) SendDigest(ctx context.Context, test bool) (int, error) {
	st, err := s.Load(ctx)
	if err != nil {
		return 0, err
	}
	if !test {
		if !st.Digest.Enabled || !s.digestDue(st) {
			return 0, nil
		}
		// Routed nowhere: nothing goes out, so nothing is recorded as sent,
		// and the System check and the Notifications page say so (field notes
		// item 102). Said once a slot in the log.
		if s.DigestRouted(ctx) == 0 {
			slot := s.NextDigest(st).AddDate(0, 0, -7).UnixMilli()
			if s.unroutedSlot.Swap(slot) != slot {
				s.Log.Info("weekly digest not sent: no channel gets it", "fix", "route the digest to a channel under Settings · Notifications")
			}
			return 0, nil
		}
	}
	r, err := s.RenderDigest(ctx)
	if err != nil {
		return 0, err
	}
	m := Message{Event: EvDigest, At: s.Clock.Now(), Title: r.Title, Body: r.Text, HTML: r.HTML, URL: s.link(ctx, "/"), Cards: r.Cards, BodyBesideCards: r.TextBesideCards}
	n := s.route(ctx, m)
	if !test {
		s.digestSent(ctx)
	}
	s.Deliver(ctx)
	return n, nil
}

// DigestRouted counts the channels the digest is routed to (field notes
// item 102: on but routed nowhere, it has never been sent).
func (s *Service) DigestRouted(ctx context.Context) int {
	routes, err := s.DB.Q.ListNotifyRoutes(ctx)
	if err != nil {
		return 0
	}
	n := 0
	for _, r := range routes {
		if r.Event != EvDigest {
			continue
		}
		if _, err := s.DB.Q.GetNotifyChannel(ctx, r.ChannelID); err == nil {
			n++
		}
	}
	return n
}

// NextDigest is when the digest goes out next.
func (s *Service) NextDigest(st Settings) time.Time {
	now := s.Clock.Now().In(s.zone())
	wd := (int(now.Weekday()) + 6) % 7
	ahead := (st.Digest.Day - wd + 7) % 7
	t := time.Date(now.Year(), now.Month(), now.Day()+ahead, st.Digest.Hour, 0, 0, 0, s.zone())
	if !t.After(now) {
		t = t.AddDate(0, 0, 7)
	}
	return t
}

// digestDue: the slot this week has passed and it hasn't been sent since.
func (s *Service) digestDue(st Settings) bool {
	next := s.NextDigest(st)
	last := next.AddDate(0, 0, -7)
	now := s.Clock.Now()
	return !now.Before(last) && now.Sub(last) < 24*time.Hour && st.Digest.LastSent < last.UnixMilli()
}

// Held counts messages waiting for quiet hours to end.
func (s *Service) Held(ctx context.Context) int {
	n, _ := s.DB.Q.CountHeldNotifications(ctx)
	return int(n)
}

// Delivery is one outbox row for the API.
type Delivery struct {
	ID        int64  `json:"id"`
	Event     string `json:"event"`
	Target    string `json:"target"`
	Channel   string `json:"channel"`
	User      string `json:"user"`
	Title     string `json:"title"`
	Status    string `json:"status"`
	Error     string `json:"error"`
	CreatedAt int64  `json:"createdAt"`
	SentAt    int64  `json:"sentAt"`
	ReleaseAt int64  `json:"releaseAt"`
}

// Recent lists the latest deliveries.
func (s *Service) Recent(ctx context.Context, limit int) ([]Delivery, error) {
	rows, err := s.DB.Q.ListNotifications(ctx, int64(limit))
	if err != nil {
		return nil, err
	}
	chans := map[int64]string{}
	if cs, err := s.DB.Q.ListNotifyChannels(ctx); err == nil {
		for _, c := range cs {
			chans[c.ID] = c.Name
		}
	}
	names := map[int64]string{}
	if us, err := s.DB.Q.ListUsers(ctx); err == nil {
		for _, u := range us {
			names[u.ID] = u.DisplayName
		}
	}
	out := make([]Delivery, 0, len(rows))
	for _, o := range rows {
		d := Delivery{ID: o.ID, Event: o.Event, Target: o.Target, Title: o.Title, Status: o.Status, Error: o.Error,
			CreatedAt: o.CreatedAt, SentAt: o.SentAt, ReleaseAt: o.ReleaseAt}
		if o.ChannelID != nil {
			d.Channel = chans[*o.ChannelID]
		}
		if o.UserID != nil {
			d.User = names[*o.UserID]
		}
		out = append(out, d)
	}
	return out, nil
}

// UserVia reports, for the user page, why each way can or can't reach a
// user (e.g. "▲ held · no SMTP yet").
func (s *Service) UserVia(ctx context.Context, u users.User) map[string]string {
	out := map[string]string{}
	ch, err := s.DB.Q.GetNotifyChannelByKind(ctx, "email")
	switch {
	case u.Email == "":
		out["email"] = "▲ no email address"
	case err != nil || str(settingsOf(ch), "host") == "":
		out["email"] = "▲ held · no SMTP yet"
	default:
		out["email"] = u.Email
	}
	if s.Media != nil && s.Media.HasLink(ctx, u.ID, mediaserver.Jellyfin) {
		out["jellyfin"] = "message in the app"
	} else {
		out["jellyfin"] = "▲ no Jellyfin account linked"
	}
	if s.Media != nil && s.Media.HasLink(ctx, u.ID, mediaserver.Plex) {
		out["plex"] = "Plex announces new titles itself"
	} else {
		out["plex"] = "▲ no Plex account linked"
	}
	if u.Notify.NtfyTopic != "" {
		out["ntfy"] = "topic " + u.Notify.NtfyTopic
	} else {
		out["ntfy"] = "push to the phone · needs a topic"
	}
	return out
}

// digestSent records when the scheduled digest went out, on the settings
// as they are now: the owner may have saved them while the digest was being
// built (v0.2.3, hardening N2).
func (s *Service) digestSent(ctx context.Context) {
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	st, err := s.Load(ctx)
	if err != nil {
		s.Log.Warn("record the digest as sent", "err", err)
		return
	}
	st.Digest.LastSent = s.Clock.Now().UnixMilli()
	if err := s.Settings.SaveJSON(ctx, settingsKey, st); err != nil {
		s.Log.Warn("record the digest as sent", "err", err)
	}
}

package subtitles

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
)

// ProviderFactory builds a provider from its settings. The opensubtitles
// package registers itself in the app (subtitles can't import it).
type ProviderFactory func(s *Service, cfg ProviderConfig) Provider

// ProviderConfig is a provider's settings with its secrets opened.
type ProviderConfig struct {
	Name     string
	Username string
	APIKey   string
	Password string
}

// Factories are the providers StayArrwhile can use, by name.
var Factories = map[string]ProviderFactory{}

// ProviderLabels are their display names.
var ProviderLabels = map[string]string{"opensubtitles": "OpenSubtitles.com"}

// ProviderView is a provider for the API (no secrets).
type ProviderView struct {
	Name           string `json:"name"`
	Label          string `json:"label"`
	Enabled        bool   `json:"enabled"`
	Configured     bool   `json:"configured"`
	Username       string `json:"username"`
	APIKeyLast4    string `json:"apiKeyLast4"`
	PasswordSet    bool   `json:"passwordSet"`
	Status         string `json:"status"` // unknown | ok | quota | login | error
	LastError      string `json:"lastError"`
	QuotaTotal     int    `json:"quotaTotal"`
	QuotaRemaining int    `json:"quotaRemaining"` // -1 = not known
	QuotaResetAt   int64  `json:"quotaResetAt"`
	Downloads      int    `json:"downloads"`
	CheckedAt      int64  `json:"checkedAt"`
}

type providerSettings struct {
	Username string `json:"username"`
}

func secretRef(name, what string) string { return "subtitles." + name + "." + what }

// ProviderInput changes a provider. Empty secrets keep the stored ones.
type ProviderInput struct {
	Enabled  bool
	Username string
	APIKey   string
	Password string
}

// Providers lists every known provider, configured or not.
func (s *Service) Providers(ctx context.Context) ([]ProviderView, error) {
	rows, err := s.DB.Q.ListSubtitleProviders(ctx)
	if err != nil {
		return nil, fmt.Errorf("list subtitle providers: %w", err)
	}
	byName := map[string]dbgen.SubtitleProvider{}
	for _, r := range rows {
		byName[r.Name] = r
	}
	out := []ProviderView{}
	for _, name := range []string{"opensubtitles"} {
		r, ok := byName[name]
		v := ProviderView{Name: name, Label: ProviderLabels[name], Status: "unknown", QuotaRemaining: -1}
		if ok {
			v = s.view(ctx, r)
		}
		out = append(out, v)
	}
	return out, nil
}

// Provider returns one provider's view.
func (s *Service) Provider(ctx context.Context, name string) (ProviderView, error) {
	vs, err := s.Providers(ctx)
	if err != nil {
		return ProviderView{}, err
	}
	for _, v := range vs {
		if v.Name == name {
			return v, nil
		}
	}
	return ProviderView{}, fmt.Errorf("unknown subtitle provider %q", name)
}

func (s *Service) view(ctx context.Context, r dbgen.SubtitleProvider) ProviderView {
	var ps providerSettings
	_ = json.Unmarshal([]byte(r.SettingsJson), &ps)
	pw, _ := s.Secrets.Get(ctx, secretRef(r.Name, "password"))
	key, _ := s.Secrets.Get(ctx, secretRef(r.Name, "apikey"))
	return ProviderView{Name: r.Name, Label: ProviderLabels[r.Name], Enabled: r.Enabled == 1, Configured: key != "" && ps.Username != "" && pw != "",
		Username: ps.Username, APIKeyLast4: r.SecretLast4, PasswordSet: pw != "", Status: r.Status, LastError: r.LastError,
		QuotaTotal: int(r.QuotaTotal), QuotaRemaining: int(r.QuotaRemaining), QuotaResetAt: r.QuotaResetAt, Downloads: int(r.Downloads),
		CheckedAt: r.CheckedAt}
}

// SaveProvider stores a provider's settings (secrets encrypted).
func (s *Service) SaveProvider(ctx context.Context, name string, in ProviderInput) (ProviderView, error) {
	if _, ok := ProviderLabels[name]; !ok {
		return ProviderView{}, fmt.Errorf("unknown subtitle provider %q", name)
	}
	prev, _ := s.DB.Q.GetSubtitleProvider(ctx, name)
	last4 := prev.SecretLast4
	if k := strings.TrimSpace(in.APIKey); k != "" {
		if err := s.Secrets.Put(ctx, secretRef(name, "apikey"), k); err != nil {
			return ProviderView{}, err
		}
		last4 = k
		if len(last4) > 4 {
			last4 = last4[len(last4)-4:]
		}
	}
	if in.Password != "" {
		if err := s.Secrets.Put(ctx, secretRef(name, "password"), in.Password); err != nil {
			return ProviderView{}, err
		}
	}
	sj, _ := json.Marshal(providerSettings{Username: strings.TrimSpace(in.Username)})
	if err := s.DB.Q.SaveSubtitleProvider(ctx, dbgen.SaveSubtitleProviderParams{Name: name, Enabled: b2i(in.Enabled),
		SettingsJson: string(sj), SecretRef: secretRef(name, ""), SecretLast4: last4, Priority: 1, Now: s.now().UnixMilli()}); err != nil {
		return ProviderView{}, fmt.Errorf("save subtitle provider: %w", err)
	}
	// New settings: forget the cached client and any sign-in error.
	s.mu.Lock()
	delete(s.clients, name)
	s.mu.Unlock()
	if prev.Status == "login" || prev.Status == "error" || prev.Status == "" {
		_ = s.DB.Q.SetSubtitleProviderStatus(ctx, dbgen.SetSubtitleProviderStatusParams{Name: name, Status: "unknown", Now: s.now().UnixMilli()})
	}
	if strings.TrimSpace(in.APIKey) != "" || in.Password != "" {
		// New credentials: searches stopped after repeated refusals go back
		// on the schedule (item 129, R5-4).
		if n, err := s.DB.Q.ResumeStoppedSubtitleSearches(ctx); err == nil && n > 0 {
			s.Log.Info("subtitle searches stopped after refusals are back on the schedule", "provider", name, "count", n)
		}
	}
	return s.Provider(ctx, name)
}

// DeleteProvider removes a provider and its secrets.
func (s *Service) DeleteProvider(ctx context.Context, name string) error {
	_ = s.Secrets.Delete(ctx, secretRef(name, "apikey"))
	_ = s.Secrets.Delete(ctx, secretRef(name, "password"))
	s.mu.Lock()
	delete(s.clients, name)
	s.mu.Unlock()
	return s.DB.Q.DeleteSubtitleProvider(ctx, name)
}

func (s *Service) client(ctx context.Context, r dbgen.SubtitleProvider) (Provider, bool) {
	f, ok := Factories[r.Name]
	if !ok {
		return nil, false
	}
	var ps providerSettings
	_ = json.Unmarshal([]byte(r.SettingsJson), &ps)
	key, _ := s.Secrets.Get(ctx, secretRef(r.Name, "apikey"))
	pw, _ := s.Secrets.Get(ctx, secretRef(r.Name, "password"))
	if key == "" {
		return nil, false
	}
	cacheKey := r.SettingsJson + "\x00" + key + "\x00" + pw
	s.mu.Lock()
	defer s.mu.Unlock()
	if c, ok := s.clients[r.Name]; ok && c.key == cacheKey {
		return c.p, true
	}
	p := f(s, ProviderConfig{Name: r.Name, Username: ps.Username, APIKey: key, Password: pw})
	if s.clients == nil {
		s.clients = map[string]cachedClient{}
	}
	s.clients[r.Name] = cachedClient{key: cacheKey, p: p}
	return p, true
}

// active provider: one that can be asked now.
type liveProvider struct {
	row dbgen.SubtitleProvider
	p   Provider
	// quota: downloads paused until this time (zero = not paused).
	quotaUntil time.Time
	// signedOut: its sign-in was refused in this run.
	signedOut bool
}

// live lists the enabled, configured providers in priority order. A
// provider whose quota is used up is still listed (searches are free) with
// quotaUntil set; one whose sign-in failed is retried after an hour.
func (s *Service) live(ctx context.Context) []*liveProvider {
	rows, err := s.DB.Q.ListSubtitleProviders(ctx)
	if err != nil {
		return nil
	}
	now := s.now()
	var out []*liveProvider
	for _, r := range rows {
		if r.Enabled != 1 {
			continue
		}
		// A refused account rests for an hour; with only an API key (no
		// account yet) searches still work. After the rest it starts again
		// with a fresh sign-in, not the cached client's old token and host
		// (field notes item 90).
		if r.Status == "login" && s.view(ctx, r).Configured {
			if now.Sub(time.UnixMilli(r.CheckedAt)) < time.Hour {
				continue
			}
			s.mu.Lock()
			delete(s.clients, r.Name)
			s.mu.Unlock()
		}
		p, ok := s.client(ctx, r)
		if !ok {
			continue
		}
		lp := &liveProvider{row: r, p: p}
		if r.Status == "quota" && r.QuotaResetAt > now.UnixMilli() {
			lp.quotaUntil = time.UnixMilli(r.QuotaResetAt)
		}
		out = append(out, lp)
	}
	return out
}

// Resting lists the enabled, configured providers resting after a refused
// sign-in, and when the first of them is tried again; all is true when
// every enabled, configured provider is resting, so nothing can be
// searched now (field notes item 90).
func (s *Service) Resting(ctx context.Context) (labels []string, until time.Time, all bool) {
	rows, err := s.DB.Q.ListSubtitleProviders(ctx)
	if err != nil {
		return nil, time.Time{}, false
	}
	now := s.now()
	configured := 0
	for _, r := range rows {
		if r.Enabled != 1 {
			continue
		}
		if key, _ := s.Secrets.Get(ctx, secretRef(r.Name, "apikey")); key == "" {
			continue // not set up: never searched, never resting
		}
		configured++
		at := time.UnixMilli(r.CheckedAt).Add(time.Hour)
		if r.Status == "login" && now.Before(at) && s.view(ctx, r).Configured {
			labels = append(labels, ProviderLabels[r.Name])
			if until.IsZero() || at.Before(until) {
				until = at
			}
		}
	}
	return labels, until, configured > 0 && len(labels) == configured
}

// TestProvider signs in and reads the quota, saving what it finds.
func (s *Service) TestProvider(ctx context.Context, name string) (ProviderView, error) {
	r, err := s.DB.Q.GetSubtitleProvider(ctx, name)
	if err != nil {
		return ProviderView{}, errors.New("save the provider's settings first")
	}
	p, ok := s.client(ctx, r)
	if !ok {
		return s.Provider(ctx, name)
	}
	q, err := p.Check(ctx)
	s.noteResult(ctx, r.Name, q, err)
	v, _ := s.Provider(ctx, name)
	return v, err
}

// noteResult records a provider call's outcome: quota, sign-in, errors.
func (s *Service) noteResult(ctx context.Context, name string, q Quota, err error) {
	now := s.now()
	prev, _ := s.DB.Q.GetSubtitleProvider(ctx, name)
	var qe *QuotaError
	switch {
	case errors.As(err, &qe):
		reset := qe.ResetAt
		if reset.IsZero() {
			reset = now.Add(24 * time.Hour)
		}
		_ = s.DB.Q.SetSubtitleProviderQuota(ctx, dbgen.SetSubtitleProviderQuotaParams{Name: name, QuotaTotal: int64(max(q.Total, int(prev.QuotaTotal))),
			QuotaRemaining: 0, QuotaResetAt: reset.UnixMilli(), Now: now.UnixMilli()})
		_ = s.DB.Q.SetSubtitleProviderStatus(ctx, dbgen.SetSubtitleProviderStatusParams{Name: name, Status: "quota", LastError: qe.Error(), Now: now.UnixMilli()})
		if prev.Status != "quota" || prev.QuotaResetAt != reset.UnixMilli() {
			s.quotaReached(ctx, name, reset)
		}
		return
	case errors.Is(err, ErrAuth):
		_ = s.DB.Q.SetSubtitleProviderStatus(ctx, dbgen.SetSubtitleProviderStatusParams{Name: name, Status: "login", LastError: err.Error(), Now: now.UnixMilli()})
		if prev.Status != "login" {
			s.Bus.Publish(events.HealthChanged, events.Admins, map[string]any{"kind": "subtitle_login", "title": ProviderLabels[name],
				"message": ProviderLabels[name] + ": " + err.Error() + ". Check it under Settings · Connections."})
		}
		return
	case err != nil:
		_ = s.DB.Q.SetSubtitleProviderStatus(ctx, dbgen.SetSubtitleProviderStatusParams{Name: name, Status: "error", LastError: err.Error(), Now: now.UnixMilli()})
		return
	}
	if q.Remaining >= 0 || q.Total > 0 {
		reset := prev.QuotaResetAt
		if !q.ResetAt.IsZero() {
			reset = q.ResetAt.UnixMilli()
		}
		_ = s.DB.Q.SetSubtitleProviderQuota(ctx, dbgen.SetSubtitleProviderQuotaParams{Name: name, QuotaTotal: int64(q.Total),
			QuotaRemaining: int64(q.Remaining), QuotaResetAt: reset, Now: now.UnixMilli()})
		if q.Remaining == 0 {
			if reset <= now.UnixMilli() {
				reset = now.Add(24 * time.Hour).UnixMilli()
				_ = s.DB.Q.SetSubtitleProviderQuota(ctx, dbgen.SetSubtitleProviderQuotaParams{Name: name, QuotaTotal: int64(q.Total),
					QuotaRemaining: 0, QuotaResetAt: reset, Now: now.UnixMilli()})
			}
			_ = s.DB.Q.SetSubtitleProviderStatus(ctx, dbgen.SetSubtitleProviderStatusParams{Name: name, Status: "quota",
				LastError: "download quota used up", Now: now.UnixMilli()})
			if prev.Status != "quota" {
				s.quotaReached(ctx, name, time.UnixMilli(reset))
			}
			return
		}
	}
	_ = s.DB.Q.SetSubtitleProviderStatus(ctx, dbgen.SetSubtitleProviderStatusParams{Name: name, Status: "ok", Now: now.UnixMilli()})
}

// quotaReached raises the health warning and queues the missing search
// for just after the reset.
func (s *Service) quotaReached(ctx context.Context, name string, reset time.Time) {
	label := ProviderLabels[name]
	s.Log.Warn("subtitle provider quota used up", "provider", name, "reset_at", reset.UTC())
	s.Bus.Publish(events.HealthChanged, events.Admins, map[string]any{"kind": "subtitle_quota", "title": label,
		"message": fmt.Sprintf("%s download quota used up: subtitle downloads resume at %s.", label, s.resumeAt(reset)), "resetAt": reset.UnixMilli()})
	if s.Jobs != nil {
		if _, _, err := s.Jobs.Enqueue(ctx, JobMissing, map[string]any{"after": "quota"}, jobs.EnqueueOptions{Trigger: jobs.TriggerSystem,
			RunAfter: reset.Add(time.Minute)}); err != nil && ctx.Err() == nil {
			s.Log.Debug("subtitle search after the quota reset not queued", "err", err)
		}
	}
}

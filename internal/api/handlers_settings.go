package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"sort"

	apigen "github.com/stayarrwhile/stayarrwhile/internal/api/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
)

func toAPIGeneral(g settings.General) apigen.GeneralSettings {
	var out apigen.GeneralSettings
	out.Server.InstanceName = g.Server.InstanceName
	out.Server.Bind = g.Server.Bind
	out.Server.Port = g.Server.Port
	out.Server.PublicUrl = g.Server.PublicURL
	out.Security.SignInMethods = apigen.GeneralSettingsSecuritySignInMethods(g.Security.SignInMethods)
	out.Security.RequireSignInOnLan = g.Security.RequireSignInOnLAN
	out.Security.TrustProxyHeaders = g.Security.TrustProxyHeaders
	proxies := append([]string{}, g.Security.TrustedProxies...)
	out.Security.TrustedProxies = &proxies
	out.Metadata.Language = g.Metadata.Language
	out.Metadata.CertificationCountry = g.Metadata.CertificationCountry
	out.Metadata.MusicBrainzUrl = g.Metadata.MusicBrainzURL
	out.Metadata.MusicBrainzContact = &g.Metadata.MusicBrainzContact
	out.Metadata.ArtworkCacheGb = g.Metadata.ArtworkCacheGB
	out.Interface.Accent = apigen.GeneralSettingsInterfaceAccent(g.Interface.Accent)
	out.Interface.Animate = g.Interface.Animate
	out.Interface.ViewerDefaultForMembers = g.Interface.ViewerDefaultForMembers
	out.Interface.Clock24 = g.Interface.Clock24
	out.Interface.PosterTint = g.Interface.PosterTint
	return out
}

func fromAPIGeneral(in apigen.GeneralSettings) settings.General {
	return settings.General{
		Server: settings.Server{InstanceName: in.Server.InstanceName, Bind: in.Server.Bind, Port: in.Server.Port, PublicURL: in.Server.PublicUrl},
		Security: settings.Security{
			SignInMethods: string(in.Security.SignInMethods), RequireSignInOnLAN: in.Security.RequireSignInOnLan,
			TrustProxyHeaders: in.Security.TrustProxyHeaders, TrustedProxies: strsOr(in.Security.TrustedProxies),
		},
		Metadata: settings.Metadata{
			Language: in.Metadata.Language, CertificationCountry: in.Metadata.CertificationCountry,
			MusicBrainzURL: in.Metadata.MusicBrainzUrl, ArtworkCacheGB: in.Metadata.ArtworkCacheGb,
			MusicBrainzContact: strOr(in.Metadata.MusicBrainzContact),
		},
		Interface: settings.Interface{
			Accent: string(in.Interface.Accent), Animate: in.Interface.Animate,
			ViewerDefaultForMembers: in.Interface.ViewerDefaultForMembers, Clock24: in.Interface.Clock24,
			PosterTint: in.Interface.PosterTint,
		},
	}
}

func strsOr(p *[]string) []string {
	if p == nil {
		return nil
	}
	return *p
}

func options(m map[string]string) []apigen.Option {
	out := make([]apigen.Option, 0, len(m))
	for v, l := range m {
		out = append(out, apigen.Option{Value: v, Label: l})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Label < out[j].Label })
	return out
}

// generalInEffect is General as it is in effect, which is how Settings
// shows it: a value an environment variable fixes is the environment's
// (overrides names those), and until General is first saved (saved false)
// the address and port are the ones StayArrwhile listens on.
func (s *Server) generalInEffect(g settings.General, saved bool) (settings.General, map[string]string) {
	overrides := map[string]string{}
	if env, ok := s.cfg.FromEnv["port"]; ok {
		overrides["server.port"] = env
		g.Server.Port = s.cfg.Port
	}
	if env, ok := s.cfg.FromEnv["bind"]; ok {
		overrides["server.bind"] = env
		g.Server.Bind = s.cfg.Bind
	}
	if env, ok := s.cfg.FromEnv["trusted_proxies"]; ok {
		overrides["security.trustedProxies"] = env
		g.Security.TrustedProxies = s.cfg.TrustedProxies
	}
	if !saved {
		g.Server.Port, g.Server.Bind = s.cfg.Port, s.cfg.Bind
	}
	return g, overrides
}

// generalSavedAt is when General was last saved, or 0 if it never was.
func (s *Server) generalSavedAt(ctx context.Context) (int64, error) {
	savedAt, err := s.DB.Q.GetSettingUpdatedAt(ctx, settings.KeyGeneral)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return savedAt, err
}

func (s *Server) generalResponse(r *http.Request) (apigen.GeneralSettingsResponse, error) {
	g, err := s.Settings.General(r.Context())
	if err != nil {
		return apigen.GeneralSettingsResponse{}, err
	}
	savedAt, err := s.generalSavedAt(r.Context())
	if err != nil {
		return apigen.GeneralSettingsResponse{}, err
	}
	g, overrides := s.generalInEffect(g, savedAt > 0)
	resp := apigen.GeneralSettingsResponse{
		Settings:        toAPIGeneral(g),
		Overrides:       overrides,
		RestartRequired: g.Server.Port != s.cfg.Port || g.Server.Bind != s.cfg.Bind,
		TimeZone:        s.tz(),
		SavedAt:         savedAt,
	}
	resp.Options.Languages = options(settings.Languages)
	resp.Options.Certifications = options(settings.Certifications)
	return resp, nil
}

// GetGeneralSettings implements GET /settings/general.
func (s *Server) GetGeneralSettings(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	resp, err := s.generalResponse(r)
	if err != nil {
		s.serverError(w, r, "load General settings", err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// PutGeneralSettings implements PUT /settings/general.
func (s *Server) PutGeneralSettings(w http.ResponseWriter, r *http.Request) {
	p, ok := requireAdmin(w, r)
	if !ok {
		return
	}
	var in apigen.GeneralSettings
	if !decode(w, r, &in) {
		return
	}
	g := fromAPIGeneral(in)
	// Values fixed by environment variables keep their stored value.
	if cur, err := s.Settings.General(r.Context()); err == nil {
		if _, ok := s.cfg.FromEnv["port"]; ok {
			g.Server.Port = cur.Server.Port
		}
		if _, ok := s.cfg.FromEnv["bind"]; ok {
			g.Server.Bind = cur.Server.Bind
		}
		// Left out (an older page or a script), the saved list stays.
		if _, ok := s.cfg.FromEnv["trusted_proxies"]; ok || in.Security.TrustedProxies == nil {
			g.Security.TrustedProxies = cur.Security.TrustedProxies
		}
	}
	// Security, the public address and where StayArrwhile listens are a
	// signed-in person's to change (keytrust.go).
	if p.Via == "apikey" && keyMayNotChangeTrust(w, p, s.generalTrustChanges(r.Context(), g), "Settings · General") {
		return
	}
	if err := s.Settings.SaveGeneral(r.Context(), g); err != nil {
		if !errorFor(w, err, s.loc()) {
			s.serverError(w, r, "save General settings", err)
		}
		return
	}
	s.log.Info("General settings saved")
	s.Bus.Publish(events.SettingsChanged, events.Everyone, map[string]string{"key": settings.KeyGeneral})
	resp, err := s.generalResponse(r)
	if err != nil {
		s.serverError(w, r, "load General settings", err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// GetApiKeyInfo implements GET /settings/apikey.
func (s *Server) GetApiKeyInfo(w http.ResponseWriter, r *http.Request) { //nolint:revive // name from openapi
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	info, err := s.Auth.DefaultAPIKeyInfo(r.Context())
	if err != nil {
		s.serverError(w, r, "load the API key", err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.ApiKeyInfo{Last4: info.Last4, CreatedAt: info.CreatedAt, LastUsedAt: info.LastUsedAt})
}

// RevealApiKey implements POST /settings/apikey/reveal.
func (s *Server) RevealApiKey(w http.ResponseWriter, r *http.Request) { //nolint:revive // name from openapi
	p, ok := requireAdmin(w, r)
	if !ok {
		return
	}
	key, err := s.Auth.RevealAPIKey(r.Context())
	if err != nil {
		s.serverError(w, r, "read the API key", err)
		return
	}
	s.log.Info("API key revealed", "by", p.Name, "ip", s.clientIP(r))
	writeJSON(w, http.StatusOK, apigen.ApiKeySecret{Key: key})
}

// RegenerateApiKey implements POST /settings/apikey/regenerate.
func (s *Server) RegenerateApiKey(w http.ResponseWriter, r *http.Request) { //nolint:revive // name from openapi
	p, ok := requireAdmin(w, r)
	if !ok {
		return
	}
	key, err := s.Auth.RegenerateAPIKey(r.Context())
	if err != nil {
		s.serverError(w, r, "regenerate the API key", err)
		return
	}
	s.log.Info("API key regenerated from the UI", "by", p.Name, "ip", s.clientIP(r))
	s.accessChanged()
	writeJSON(w, http.StatusOK, apigen.ApiKeySecret{Key: key})
}

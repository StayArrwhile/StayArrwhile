package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	apigen "github.com/stayarrwhile/stayarrwhile/internal/api/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/autopilot"
)

// The autopilot (v0.4.0: F8 stalled rescue, F13 self-healing Needs you,
// F15 VPN guard).

func (s *Server) autopilotReady(w http.ResponseWriter, r *http.Request) bool {
	if _, ok := requireAdmin(w, r); !ok {
		return false
	}
	if s.Autopilot == nil {
		problem(w, http.StatusServiceUnavailable, "Autopilot unavailable", "The autopilot isn't running in this build.", "Restart StayArrwhile.")
		return false
	}
	return true
}

// GetAutopilotSettings implements GET /autopilot/settings.
func (s *Server) GetAutopilotSettings(w http.ResponseWriter, r *http.Request) {
	if !s.autopilotReady(w, r) {
		return
	}
	writeJSON(w, http.StatusOK, s.Autopilot.Load(r.Context()))
}

// SaveAutopilotSettings implements PUT /autopilot/settings.
func (s *Server) SaveAutopilotSettings(w http.ResponseWriter, r *http.Request) {
	if !s.autopilotReady(w, r) {
		return
	}
	var in autopilot.Settings
	if !decode(w, r, &in) {
		return
	}
	st, err := s.Autopilot.Save(r.Context(), in)
	if err != nil {
		s.autopilotFail(w, r, "save the autopilot settings", err)
		return
	}
	// A new VPN setting applies now, not at the next look.
	if in.VPN.Mode != autopilot.Off {
		s.Autopilot.CheckVPN(r.Context())
	}
	writeJSON(w, http.StatusOK, st)
}

// GetAutopilotLog implements GET /autopilot/log.
func (s *Server) GetAutopilotLog(w http.ResponseWriter, r *http.Request, params apigen.GetAutopilotLogParams) {
	if !s.autopilotReady(w, r) {
		return
	}
	area, limit := "", 50
	if params.Area != nil {
		area = string(*params.Area)
	}
	if params.Limit != nil {
		limit = *params.Limit
	}
	es, err := s.Autopilot.Entries(r.Context(), area, limit)
	if err != nil {
		s.fail(w, r, "read the autopilot log", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": es})
}

// GetAutopilotCards implements GET /autopilot/cards.
func (s *Server) GetAutopilotCards(w http.ResponseWriter, r *http.Request) {
	if !s.autopilotReady(w, r) {
		return
	}
	cs, err := s.Autopilot.Cards(r.Context())
	if err != nil {
		s.fail(w, r, "read the autopilot's cards", err)
		return
	}
	pages := map[string]flightTitle{}
	for i := range cs {
		c := &cs[i]
		if c.ItemKind == "" {
			continue
		}
		k := c.ItemKind + ":" + strconv.FormatInt(c.ItemID, 10)
		t, ok := pages[k]
		if !ok {
			t = s.titleInfo(r.Context(), c.ItemKind, c.ItemID)
			pages[k] = t
		}
		c.PosterPath = t.poster
		if c.Href == "" {
			c.Href = t.href
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"cards": cs})
}

// ResolveAutopilotCard implements POST /autopilot/cards/{id}/resolve.
func (s *Server) ResolveAutopilotCard(w http.ResponseWriter, r *http.Request, id int64) {
	if !s.autopilotReady(w, r) {
		return
	}
	var in apigen.ResolveAutopilotCardJSONBody
	if !decode(w, r, &in) {
		return
	}
	if err := s.Autopilot.Resolve(r.Context(), id, in.Action); err != nil {
		s.autopilotFail(w, r, "act on the card", err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

// GetVPNStatus implements GET /autopilot/vpn.
func (s *Server) GetVPNStatus(w http.ResponseWriter, r *http.Request) {
	if !s.autopilotReady(w, r) {
		return
	}
	writeJSON(w, http.StatusOK, s.Autopilot.VPN())
}

// CheckVPN implements POST /autopilot/vpn.
func (s *Server) CheckVPN(w http.ResponseWriter, r *http.Request) {
	if !s.autopilotReady(w, r) {
		return
	}
	writeJSON(w, http.StatusOK, s.Autopilot.CheckVPN(r.Context()))
}

func (s *Server) autopilotFail(w http.ResponseWriter, r *http.Request, what string, err error) {
	var ve *autopilot.ValidationError
	switch {
	case errors.As(err, &ve):
		fieldsProblem(w, []apigen.FieldError{{Field: ve.Field, Message: ve.Message}})
	case errors.Is(err, autopilot.ErrNoCard):
		problem(w, http.StatusNotFound, "Already dealt with", "This card was dealt with already, here or in another tab.", "Refresh to see what still needs you.")
	case errors.Is(err, autopilot.ErrUnknownChoice):
		problem(w, http.StatusUnprocessableEntity, "Not on this card", "This card doesn't offer that.", "Refresh, then pick one of the card's buttons.")
	default:
		s.fail(w, r, what, err)
	}
}

// titleInfo is a library item's name, poster and page.
func (s *Server) titleInfo(ctx context.Context, kind string, id int64) flightTitle {
	switch kind {
	case "film":
		if f, err := s.DB.Q.GetFilm(ctx, id); err == nil {
			return flightTitle{f.Title, f.PosterPath, libraryTitleHref("film", f.ID, f.TmdbID), f.TmdbID}
		}
	case "series":
		if sr, err := s.DB.Q.GetSeries(ctx, id); err == nil {
			return flightTitle{sr.Title, sr.PosterPath, libraryTitleHref("series", sr.ID, sr.TmdbID), sr.TmdbID}
		}
	case "album":
		if al, err := s.DB.Q.GetAlbum(ctx, id); err == nil {
			return flightTitle{al.Title, "", "/music/" + strconv.FormatInt(al.ArtistID, 10) + "?album=" + strconv.FormatInt(al.ID, 10), 0}
		}
	}
	return flightTitle{}
}

// GetDiskStages implements GET /autopilot/disk (F18).
func (s *Server) GetDiskStages(w http.ResponseWriter, r *http.Request) {
	if !s.autopilotReady(w, r) {
		return
	}
	out, err := s.Autopilot.DiskStages(r.Context())
	if err != nil {
		s.fail(w, r, "read the disk stages", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

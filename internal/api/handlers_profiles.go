package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	apigen "github.com/stayarrwhile/stayarrwhile/internal/api/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/bulk"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// profileJSON is decision.Profile plus read-only usage, as the API shows it.
type profileJSON struct {
	decision.Profile
	FilmCount   int `json:"filmCount"`
	SeriesCount int `json:"seriesCount"`
	ArtistCount int `json:"artistCount"`
}

func (s *Server) profileOut(r *http.Request, p decision.Profile) profileJSON {
	n, _ := s.DB.Q.CountFilmsWithProfile(r.Context(), int64(p.ID))
	if p.FormatScores == nil {
		p.FormatScores = map[int]int{}
	}
	if p.RequiredFormats == nil {
		p.RequiredFormats = []int{}
	}
	a, _ := s.DB.Q.CountArtistsWithProfile(r.Context(), int64(p.ID))
	sr, _ := s.DB.Q.CountSeriesWithProfile(r.Context(), int64(p.ID))
	return profileJSON{Profile: p, FilmCount: int(n), SeriesCount: int(sr), ArtistCount: int(a)}
}

// ListQualities implements GET /qualities.
func (s *Server) ListQualities(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	writeJSON(w, http.StatusOK, quality.All)
}

// ListQualityDefinitions implements GET /quality-definitions.
func (s *Server) ListQualityDefinitions(w http.ResponseWriter, r *http.Request, params apigen.ListQualityDefinitionsParams) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	list := s.Profiles.DefinitionList
	if params.Kind != nil && *params.Kind == "tv" {
		list = s.Profiles.TVDefinitionList
	}
	if params.Kind != nil && *params.Kind == "music" {
		list = s.Profiles.MusicDefinitionList
	}
	defs, err := list(r.Context())
	if err != nil {
		s.fail(w, r, "read quality definitions", err)
		return
	}
	writeJSON(w, http.StatusOK, defs)
}

// UpdateQualityDefinitions implements PUT /quality-definitions.
func (s *Server) UpdateQualityDefinitions(w http.ResponseWriter, r *http.Request, params apigen.UpdateQualityDefinitionsParams) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in []decision.QualityDefinition
	if !decode(w, r, &in) {
		return
	}
	save := s.Profiles.SaveDefinition
	tv := params.Kind != nil && *params.Kind == "tv"
	music := params.Kind != nil && *params.Kind == "music"
	if tv {
		save = s.Profiles.SaveTVDefinition
	}
	if music {
		save = s.Profiles.SaveMusicDefinition
	}
	for _, d := range in {
		if err := save(r.Context(), d); err != nil {
			s.fail(w, r, "save quality definitions", err)
			return
		}
	}
	lp := apigen.ListQualityDefinitionsParams{}
	if tv || music {
		k := apigen.ListQualityDefinitionsParamsKind(map[bool]string{true: "tv", false: "music"}[tv])
		lp.Kind = &k
	}
	s.ListQualityDefinitions(w, r, lp)
}

// ListProfiles implements GET /profiles.
func (s *Server) ListProfiles(w http.ResponseWriter, r *http.Request, params apigen.ListProfilesParams) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	kind := "film"
	if params.Kind != nil {
		kind = string(*params.Kind)
	}
	var ps []decision.Profile
	if kind != "music" {
		list, err := s.Profiles.List(r.Context())
		if err != nil {
			s.fail(w, r, "read profiles", err)
			return
		}
		ps = list
	}
	// Music profiles (phase 8) are asked for apart, or with all.
	if kind != "film" {
		music, err := s.Profiles.MusicProfiles(r.Context())
		if err != nil {
			s.fail(w, r, "read profiles", err)
			return
		}
		ps = append(ps, music...)
	}
	out := make([]profileJSON, 0, len(ps))
	for _, p := range ps {
		out = append(out, s.profileOut(r, p))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) saveProfile(w http.ResponseWriter, r *http.Request, id int64, status int) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in profileJSON
	if !decode(w, r, &in) {
		return
	}
	in.ID = int(id)
	p, err := s.Profiles.Save(r.Context(), in.Profile)
	if err != nil {
		s.fail(w, r, "save the profile", err)
		return
	}
	writeJSON(w, status, s.profileOut(r, p))
}

// CreateProfile implements POST /profiles.
func (s *Server) CreateProfile(w http.ResponseWriter, r *http.Request) {
	s.saveProfile(w, r, 0, http.StatusCreated)
}

// UpdateProfile implements PUT /profiles/{id}.
func (s *Server) UpdateProfile(w http.ResponseWriter, r *http.Request, id int64) {
	s.saveProfile(w, r, id, http.StatusOK)
}

// GetProfile implements GET /profiles/{id}.
func (s *Server) GetProfile(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	p, err := s.Profiles.Get(r.Context(), id)
	if err != nil {
		s.fail(w, r, "read the profile", err)
		return
	}
	writeJSON(w, http.StatusOK, s.profileOut(r, p))
}

// DeleteProfile implements DELETE /profiles/{id}.
func (s *Server) DeleteProfile(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	if err := s.Profiles.Delete(r.Context(), id); err != nil {
		s.fail(w, r, "delete the profile", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func usageOut(u library.ProfileUse) apigen.ProfileUsage {
	return apigen.ProfileUsage{Id: u.ID, Name: u.Name, Kind: apigen.ProfileUsageKind(u.Kind), Films: u.Films, Series: u.Series,
		Artists: u.Artists, Requests: u.Requests, People: u.People, Defaults: u.Defaults, Last: u.Last, InUse: u.InUse(), Words: u.Words()}
}

// GetProfileUsage implements GET /profiles/{id}/usage (field notes item 95).
func (s *Server) GetProfileUsage(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	u, err := s.Profiles.Usage(r.Context(), id)
	if err != nil {
		s.fail(w, r, "read what uses the profile", err)
		return
	}
	writeJSON(w, http.StatusOK, usageOut(u))
}

// MoveProfile implements POST /profiles/{id}/move (item 95, F29's "Move titles…").
func (s *Server) MoveProfile(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in apigen.MoveProfileJSONRequestBody
	if !decode(w, r, &in) {
		return
	}
	// The titles first, as a bulk change (a History line each, one Activity
	// line); then what else holds the profile (F29).
	var moved [3]int64
	if s.Bulk != nil {
		if _, err := s.Profiles.Usage(r.Context(), id); err != nil {
			s.fail(w, r, "read the profile", err)
			return
		}
		for i, kind := range []string{bulk.Films, bulk.Series, bulk.Artists} {
			res, err := s.Bulk.Run(r.Context(), bulk.Request{Kind: kind, Filter: &library.PageQuery{ProfileID: id, Now: s.Clock.Now().UnixMilli()},
				Change: bulk.Change{Action: bulk.ActProfile, ProfileID: in.ToId}})
			var p *library.Problem
			switch {
			case errors.As(err, &p) && p.Title == "Nothing selected":
			case err != nil:
				s.fail(w, r, "move the profile's titles", err)
				return
			default:
				moved[i] = int64(res.Changes)
			}
		}
	}
	m, err := s.Profiles.MoveAll(r.Context(), id, in.ToId)
	if err != nil {
		s.fail(w, r, "move the profile's titles", err)
		return
	}
	m.Films += moved[0]
	m.Series += moved[1]
	m.Artists += moved[2]
	s.Log.Info("profile moved", "from", m.From.Name, "to", m.ToName, "films", m.Films, "series", m.Series, "artists", m.Artists,
		"requests", m.Requests, "people", m.People, "defaults", m.Defaults)
	writeJSON(w, http.StatusOK, apigen.ProfileMove{From: usageOut(m.From), ToId: m.ToID, ToName: m.ToName, Films: m.Films, Series: m.Series,
		Artists: m.Artists, Requests: m.Requests, People: m.People, Defaults: m.Defaults})
}

// preview scores a title with exactly the engine's code path.
func (s *Server) preview(w http.ResponseWriter, r *http.Request, p decision.Profile, title string) {
	title = strings.TrimSpace(title)
	if title == "" {
		problem(w, http.StatusUnprocessableEntity, "Type a release name", "The preview needs a release name to score.",
			"Paste a name such as Northlight.2024.2160p.UHD.BluRay.REMUX.HDR.HEVC-FGT.")
		return
	}
	dctx, err := s.Profiles.ContextFor(r.Context(), p, "manual")
	if err != nil {
		s.fail(w, r, "load custom formats", err)
		return
	}
	writeJSON(w, http.StatusOK, decision.MakePreview(dctx, title))
}

// PreviewProfile implements POST /profiles/preview (unsaved profile).
func (s *Server) PreviewProfile(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in struct {
		Title   string      `json:"title"`
		Profile profileJSON `json:"profile"`
	}
	if !decode(w, r, &in) {
		return
	}
	if err := library.ValidateProfile(in.Profile.Profile); err != nil {
		s.fail(w, r, "check the profile", err)
		return
	}
	s.preview(w, r, in.Profile.Profile, in.Title)
}

// PreviewSavedProfile implements POST /profiles/{id}/preview.
func (s *Server) PreviewSavedProfile(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in struct {
		Title string `json:"title"`
	}
	if !decode(w, r, &in) {
		return
	}
	p, err := s.Profiles.Get(r.Context(), id)
	if err != nil {
		s.fail(w, r, "read the profile", err)
		return
	}
	s.preview(w, r, p, in.Title)
}

// ListCustomFormats implements GET /custom-formats.
func (s *Server) ListCustomFormats(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	fs, err := s.Profiles.Formats(r.Context())
	if err != nil {
		s.fail(w, r, "read custom formats", err)
		return
	}
	writeJSON(w, http.StatusOK, fs)
}

func (s *Server) saveFormat(w http.ResponseWriter, r *http.Request, id int64, status int) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in decision.CustomFormat
	if !decode(w, r, &in) {
		return
	}
	in.ID = int(id)
	if in.Specs == nil {
		in.Specs = []decision.FormatSpec{}
	}
	cf, err := s.Profiles.SaveFormat(r.Context(), in)
	if err != nil {
		s.fail(w, r, "save the custom format", err)
		return
	}
	writeJSON(w, status, cf)
}

// CreateCustomFormat implements POST /custom-formats.
func (s *Server) CreateCustomFormat(w http.ResponseWriter, r *http.Request) {
	s.saveFormat(w, r, 0, http.StatusCreated)
}

// UpdateCustomFormat implements PUT /custom-formats/{id}.
func (s *Server) UpdateCustomFormat(w http.ResponseWriter, r *http.Request, id int64) {
	s.saveFormat(w, r, id, http.StatusOK)
}

// DeleteCustomFormat implements DELETE /custom-formats/{id}.
func (s *Server) DeleteCustomFormat(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	if err := s.Profiles.DeleteFormat(r.Context(), id); err != nil {
		s.fail(w, r, "delete the custom format", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ImportCustomFormats implements POST /custom-formats/import.
func (s *Server) ImportCustomFormats(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<20))
	if err != nil {
		problem(w, http.StatusBadRequest, "That request couldn't be read", err.Error(), "Send up to 4 MB of JSON.")
		return
	}
	if !json.Valid(body) {
		problem(w, http.StatusUnprocessableEntity, "Not JSON", "The text isn't valid JSON.", "Copy the JSON block from the TRaSH guide exactly.")
		return
	}
	fs, err := s.Profiles.ImportFormats(r.Context(), body)
	if err != nil {
		s.fail(w, r, "import custom formats", err)
		return
	}
	writeJSON(w, http.StatusOK, fs)
}

func delayOut(d decision.DelayProfile) apigen.DelayProfile {
	tags := d.Tags
	if tags == nil {
		tags = []int{}
	}
	return apigen.DelayProfile{
		Id: d.ID, Order: d.Order, PreferredProtocol: apigen.DelayProfilePreferredProtocol(d.PreferredProtocol),
		UsenetDelayMin: int(d.UsenetDelay / time.Minute), TorrentDelayMin: int(d.TorrentDelay / time.Minute),
		BypassIfHighestQuality: d.BypassIfHighestQuality, BypassIfScoreAbove: d.BypassIfScoreAbove, Tags: tags,
	}
}

func delayIn(in apigen.DelayProfile) decision.DelayProfile {
	return decision.DelayProfile{
		ID: in.Id, Order: in.Order, PreferredProtocol: decision.Protocol(in.PreferredProtocol),
		UsenetDelay: time.Duration(in.UsenetDelayMin) * time.Minute, TorrentDelay: time.Duration(in.TorrentDelayMin) * time.Minute,
		BypassIfHighestQuality: in.BypassIfHighestQuality, BypassIfScoreAbove: in.BypassIfScoreAbove, Tags: in.Tags,
	}
}

// ListDelayProfiles implements GET /delay-profiles.
func (s *Server) ListDelayProfiles(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	ds, err := s.Profiles.Delays(r.Context())
	if err != nil {
		s.fail(w, r, "read delay profiles", err)
		return
	}
	out := make([]apigen.DelayProfile, 0, len(ds))
	for _, d := range ds {
		out = append(out, delayOut(d))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) saveDelay(w http.ResponseWriter, r *http.Request, id int64, status int) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in apigen.DelayProfile
	if !decode(w, r, &in) {
		return
	}
	in.Id = int(id)
	d, err := s.Profiles.SaveDelay(r.Context(), delayIn(in))
	if err != nil {
		s.fail(w, r, "save the delay profile", err)
		return
	}
	writeJSON(w, status, delayOut(d))
}

// CreateDelayProfile implements POST /delay-profiles.
func (s *Server) CreateDelayProfile(w http.ResponseWriter, r *http.Request) {
	s.saveDelay(w, r, 0, http.StatusCreated)
}

// UpdateDelayProfile implements PUT /delay-profiles/{id}.
func (s *Server) UpdateDelayProfile(w http.ResponseWriter, r *http.Request, id int64) {
	s.saveDelay(w, r, id, http.StatusOK)
}

// DeleteDelayProfile implements DELETE /delay-profiles/{id}.
func (s *Server) DeleteDelayProfile(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	if err := s.Profiles.DeleteDelay(r.Context(), id); err != nil {
		s.fail(w, r, "delete the delay profile", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// GetProfileDefaults implements GET /profiles/defaults.
func (s *Server) GetProfileDefaults(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	st, err := s.Profiles.Defaults(r.Context())
	if err != nil {
		s.fail(w, r, "read default profiles", err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.ProfileDefaults{FilmProfileId: st.FilmProfileID, SeriesProfileId: st.SeriesProfileID})
}

// UpdateProfileDefaults implements PUT /profiles/defaults.
func (s *Server) UpdateProfileDefaults(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in apigen.ProfileDefaults
	if !decode(w, r, &in) {
		return
	}
	st, err := s.Profiles.SaveDefaults(r.Context(), in.FilmProfileId, in.SeriesProfileId)
	if err != nil {
		s.fail(w, r, "save default profiles", err)
		return
	}
	s.Log.Info("default profiles saved", "film_profile_id", st.FilmProfileID, "series_profile_id", st.SeriesProfileID)
	writeJSON(w, http.StatusOK, apigen.ProfileDefaults{FilmProfileId: st.FilmProfileID, SeriesProfileId: st.SeriesProfileID})
}

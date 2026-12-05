package api

import (
	"database/sql"
	"errors"
	"net/http"
	"time"

	apigen "github.com/stayarrwhile/stayarrwhile/internal/api/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/subtitles"
)

// Phase 7: subtitle profiles, providers, per-file state, manual search and
// the Activity stage. Every route is admin-only.

func toAPISubProfile(p subtitles.Profile) apigen.SubtitleProfile {
	return apigen.SubtitleProfile{Id: p.ID, Name: p.Name, Languages: p.Languages, Forced: apigen.SubtitleProfileForced(p.Forced),
		HearingImpaired: apigen.SubtitleProfileHearingImpaired(p.HearingImpaired), MinScore: p.MinScore}
}

func fromAPISubProfile(in apigen.SubtitleProfileInput) subtitles.Profile {
	return subtitles.Profile{Name: in.Name, Languages: in.Languages, Forced: string(in.Forced), HearingImpaired: string(in.HearingImpaired),
		MinScore: in.MinScore}
}

// subFail maps subtitle errors to plain-words problems.
func (s *Server) subFail(w http.ResponseWriter, r *http.Request, what string, err error) {
	var qe *subtitles.QuotaError
	switch {
	case errors.As(err, &qe):
		detail := qe.Error() + "."
		if !qe.ResetAt.IsZero() {
			detail = qe.Provider + "'s download quota is used up until " + s.at(qe.ResetAt.UnixMilli()) + "."
		}
		problem(w, http.StatusTooManyRequests, "Download quota used up", detail, "Try again after the reset; searches still work.")
	case subtitles.DownloadRefused(err):
		problem(w, http.StatusUnprocessableEntity, "Download refused", err.Error()+".",
			"Try another subtitle, or check the API key's allowed domains on the provider's site.")
	case errors.Is(err, subtitles.ErrAuth):
		problem(w, http.StatusUnprocessableEntity, "Sign-in refused", err.Error()+".", "Check the API key, username and password under Settings · Connections.")
	case errors.Is(err, subtitles.ErrNameTaken):
		fieldsProblem(w, []apigen.FieldError{{Field: "name", Message: err.Error()}})
	default:
		s.fail(w, r, what, err)
	}
}

func (s *Server) unprocessable(w http.ResponseWriter, err error) {
	problem(w, http.StatusUnprocessableEntity, "That can't be saved", err.Error()+".", "Change it and try again.")
}

// ListSubtitleProfiles implements GET /subtitles/profiles.
func (s *Server) ListSubtitleProfiles(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	ctx := r.Context()
	ps, err := s.Subtitles.ListProfiles(ctx)
	if err != nil {
		s.fail(w, r, "list subtitle profiles", err)
		return
	}
	st, _ := s.Subtitles.LoadSettings(ctx)
	out := apigen.SubtitleProfiles{Profiles: []apigen.SubtitleProfile{}, DefaultProfileId: st.DefaultProfileID,
		Languages: []apigen.SubtitleLanguage{}, QualityProfiles: []apigen.QualityProfileSubtitles{}}
	for _, p := range ps {
		out.Profiles = append(out.Profiles, toAPISubProfile(p))
	}
	for _, l := range subtitles.Languages() {
		out.Languages = append(out.Languages, apigen.SubtitleLanguage{Code: l.Code, Name: l.Name})
	}
	qps, err := s.DB.Q.ListQualityProfiles(ctx)
	if err != nil {
		s.fail(w, r, "list quality profiles", err)
		return
	}
	for _, q := range qps {
		mode, pid := s.Subtitles.QualityProfileMode(ctx, q.ID)
		out.QualityProfiles = append(out.QualityProfiles, apigen.QualityProfileSubtitles{Id: q.ID, Name: q.Name, Kind: q.Kind,
			Mode: apigen.QualityProfileSubtitlesMode(mode), ProfileId: pid})
	}
	writeJSON(w, http.StatusOK, out)
}

// CreateSubtitleProfile implements POST /subtitles/profiles.
func (s *Server) CreateSubtitleProfile(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in apigen.SubtitleProfileInput
	if !decode(w, r, &in) {
		return
	}
	p, err := s.Subtitles.CreateProfile(r.Context(), fromAPISubProfile(in))
	if err != nil {
		if errors.Is(err, subtitles.ErrNameTaken) {
			s.subFail(w, r, "save the subtitle profile", err)
			return
		}
		s.unprocessable(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, toAPISubProfile(p))
}

// UpdateSubtitleProfile implements PUT /subtitles/profiles/{id}.
func (s *Server) UpdateSubtitleProfile(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in apigen.SubtitleProfileInput
	if !decode(w, r, &in) {
		return
	}
	if _, err := s.Subtitles.GetProfile(r.Context(), id); err != nil {
		s.fail(w, r, "read the subtitle profile", err)
		return
	}
	p := fromAPISubProfile(in)
	p.ID = id
	p, err := s.Subtitles.UpdateProfile(r.Context(), p)
	if err != nil {
		if errors.Is(err, subtitles.ErrNameTaken) {
			s.subFail(w, r, "save the subtitle profile", err)
			return
		}
		s.unprocessable(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toAPISubProfile(p))
}

// DeleteSubtitleProfile implements DELETE /subtitles/profiles/{id}.
func (s *Server) DeleteSubtitleProfile(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	if err := s.Subtitles.DeleteProfile(r.Context(), id); err != nil {
		s.fail(w, r, "delete the subtitle profile", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// SetSubtitleAssignment implements PUT /subtitles/assignments.
func (s *Server) SetSubtitleAssignment(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in apigen.SetSubtitleAssignmentJSONBody
	if !decode(w, r, &in) {
		return
	}
	var pid int64
	if in.ProfileId != nil {
		pid = *in.ProfileId
	}
	if err := s.Subtitles.Assign(r.Context(), string(in.TargetKind), in.TargetId, string(in.Mode), pid); err != nil {
		s.unprocessable(w, err)
		return
	}
	s.Bus.Publish("subtitle.assigned", events.Admins, map[string]any{"targetKind": in.TargetKind, "targetId": in.TargetId})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) subtitleSettings(r *http.Request) (apigen.SubtitleSettings, error) {
	st, err := s.Subtitles.LoadSettings(r.Context())
	if err != nil {
		return apigen.SubtitleSettings{}, err
	}
	t := s.Subtitles.Tools(r.Context())
	out := apigen.SubtitleSettings{DefaultProfileId: st.DefaultProfileID, SearchOnImport: st.SearchOnImport, Sync: st.Sync,
		OffsetCheck: st.OffsetCheck, MaxOffsetS: st.MaxOffsetS, UpgradeDays: st.UpgradeDays, Embedded: st.Embedded}
	out.Tools.Ffprobe, out.Tools.FfprobeError, out.Tools.Sync, out.Tools.SyncError = t.FFprobe, t.FFprobeErr, t.Sync, t.SyncErr
	return out, nil
}

// GetSubtitleSettings implements GET /subtitles/settings.
func (s *Server) GetSubtitleSettings(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	out, err := s.subtitleSettings(r)
	if err != nil {
		s.fail(w, r, "read subtitle settings", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// SaveSubtitleSettings implements PUT /subtitles/settings.
func (s *Server) SaveSubtitleSettings(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in apigen.SubtitleSettingsInput
	if !decode(w, r, &in) {
		return
	}
	st, _ := s.Subtitles.LoadSettings(r.Context())
	st.DefaultProfileID, st.SearchOnImport, st.Sync, st.OffsetCheck = in.DefaultProfileId, in.SearchOnImport, in.Sync, in.OffsetCheck
	st.MaxOffsetS, st.UpgradeDays, st.Embedded = in.MaxOffsetS, in.UpgradeDays, in.Embedded
	if err := s.Subtitles.SaveSettings(r.Context(), st); err != nil {
		s.unprocessable(w, err)
		return
	}
	out, _ := s.subtitleSettings(r)
	writeJSON(w, http.StatusOK, out)
}

func toAPISubProvider(v subtitles.ProviderView) apigen.SubtitleProvider {
	return apigen.SubtitleProvider{Name: v.Name, Label: v.Label, Enabled: v.Enabled, Configured: v.Configured, Username: v.Username,
		ApiKeyLast4: v.APIKeyLast4, PasswordSet: v.PasswordSet, Status: apigen.SubtitleProviderStatus(v.Status), LastError: v.LastError,
		QuotaTotal: v.QuotaTotal, QuotaRemaining: v.QuotaRemaining, QuotaResetAt: v.QuotaResetAt, Downloads: v.Downloads, CheckedAt: v.CheckedAt}
}

// ListSubtitleProviders implements GET /subtitles/providers.
func (s *Server) ListSubtitleProviders(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	vs, err := s.Subtitles.Providers(r.Context())
	if err != nil {
		s.fail(w, r, "list subtitle providers", err)
		return
	}
	out := make([]apigen.SubtitleProvider, 0, len(vs))
	for _, v := range vs {
		out = append(out, toAPISubProvider(v))
	}
	writeJSON(w, http.StatusOK, out)
}

// SaveSubtitleProvider implements PUT /subtitles/providers/{name}.
func (s *Server) SaveSubtitleProvider(w http.ResponseWriter, r *http.Request, name string) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in apigen.SaveSubtitleProviderJSONBody
	if !decode(w, r, &in) {
		return
	}
	pi := subtitles.ProviderInput{Enabled: in.Enabled, Username: in.Username}
	if in.ApiKey != nil {
		pi.APIKey = *in.ApiKey
	}
	if in.Password != nil {
		pi.Password = *in.Password
	}
	v, err := s.Subtitles.SaveProvider(r.Context(), name, pi)
	if err != nil {
		s.unprocessable(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toAPISubProvider(v))
}

// DeleteSubtitleProvider implements DELETE /subtitles/providers/{name}.
func (s *Server) DeleteSubtitleProvider(w http.ResponseWriter, r *http.Request, name string) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	if err := s.Subtitles.DeleteProvider(r.Context(), name); err != nil {
		s.fail(w, r, "remove the subtitle provider", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// TestSubtitleProvider implements POST /subtitles/providers/{name}/test.
func (s *Server) TestSubtitleProvider(w http.ResponseWriter, r *http.Request, name string) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	v, err := s.Subtitles.TestProvider(r.Context(), name)
	if err != nil && v.Name == "" {
		s.unprocessable(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toAPISubProvider(v)) // status and lastError say how it went
}

func toAPITrack(t subtitles.TrackState) apigen.SubtitleTrack {
	return apigen.SubtitleTrack{Id: t.ID, Lang: t.Lang, LangName: t.LangName, Forced: t.Forced, Hi: t.HI, State: apigen.SubtitleTrackState(t.State),
		Source: t.Source, Wanted: t.Wanted, Provider: t.Provider, Score: t.Score, HashMatch: t.HashMatch, Sync: apigen.SubtitleTrackSync(orStr(t.Sync, "none")),
		OffsetMs: t.OffsetMs, Problem: t.Problem, Release: t.Release, Path: t.Path, Detail: t.Detail}
}

func orStr(a, b string) string {
	if a == "" {
		return b
	}
	return a
}

// GetItemSubtitles implements GET /subtitles/items/{kind}/{id}.
func (s *Server) GetItemSubtitles(w http.ResponseWriter, r *http.Request, kind string, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	st, err := s.Subtitles.ItemStates(r.Context(), kind, id)
	if err != nil {
		s.fail(w, r, "read the subtitles", err)
		return
	}
	out := apigen.ItemSubtitles{Files: []apigen.SubtitleFileState{}, Assignment: apigen.SubtitleAssignment{
		Mode: apigen.SubtitleAssignmentMode(st.Assignment.Mode), Source: apigen.SubtitleAssignmentSource(st.Assignment.Source),
		ProfileId: st.Assignment.ProfileID}}
	if st.Assignment.Profile != nil {
		p := toAPISubProfile(*st.Assignment.Profile)
		out.Assignment.Profile = &p
	}
	for _, f := range st.Files {
		fs := apigen.SubtitleFileState{MediaFileId: f.MediaFileID, Path: f.Path, Label: f.Label, ProbeError: f.ProbeError, Tracks: []apigen.SubtitleTrack{}}
		for _, t := range f.Tracks {
			fs.Tracks = append(fs.Tracks, toAPITrack(t))
		}
		out.Files = append(out.Files, fs)
	}
	writeJSON(w, http.StatusOK, out)
}

// SearchItemSubtitles implements POST /subtitles/items/{kind}/{id}/search.
func (s *Server) SearchItemSubtitles(w http.ResponseWriter, r *http.Request, kind string, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	v, err := s.Subtitles.SearchItem(r.Context(), kind, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			s.fail(w, r, "search for subtitles", err)
			return
		}
		s.unprocessable(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, toAPIJob(v))
}

func toAPICandidate(c subtitles.Candidate) apigen.SubtitleCandidate {
	m := c.Matched
	if m == nil {
		m = []string{}
	}
	return apigen.SubtitleCandidate{Provider: c.Provider, Id: c.ID, Lang: c.Lang, Release: c.Release, FileName: c.FileName, Hi: c.HI,
		Forced: c.Forced, HashMatch: c.HashMatch, Downloads: c.Downloads, Trusted: c.FromTrust, MachineTranslated: c.AI,
		Uploaded: c.Uploaded, Score: c.Score, Matched: m}
}

// ListSubtitleCandidates implements GET /subtitles/candidates.
func (s *Server) ListSubtitleCandidates(w http.ResponseWriter, r *http.Request, params apigen.ListSubtitleCandidatesParams) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	forced := params.Forced != nil && *params.Forced
	cs, p, err := s.Subtitles.Candidates(r.Context(), params.MediaFileId, params.Lang, forced)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			s.fail(w, r, "search for subtitles", err)
			return
		}
		s.subFailOr422(w, r, err)
		return
	}
	out := apigen.SubtitleCandidates{Candidates: []apigen.SubtitleCandidate{}, MinScore: p.MinScore}
	for _, c := range cs {
		out.Candidates = append(out.Candidates, toAPICandidate(c))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) subFailOr422(w http.ResponseWriter, r *http.Request, err error) {
	var qe *subtitles.QuotaError
	if errors.As(err, &qe) || errors.Is(err, subtitles.ErrAuth) {
		s.subFail(w, r, "subtitles", err)
		return
	}
	problem(w, http.StatusUnprocessableEntity, "No subtitles", err.Error()+".", "Check Settings · Connections, then try again.")
}

// DownloadSubtitle implements POST /subtitles/download.
func (s *Server) DownloadSubtitle(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in apigen.DownloadSubtitleJSONBody
	if !decode(w, r, &in) {
		return
	}
	c := in.Candidate
	t, err := s.Subtitles.DownloadCandidate(r.Context(), in.MediaFileId, subtitles.Candidate{Provider: c.Provider, ID: c.Id, Lang: c.Lang,
		Release: c.Release, FileName: c.FileName, HI: c.Hi, Forced: c.Forced, HashMatch: c.HashMatch, Downloads: c.Downloads,
		FromTrust: c.Trusted, AI: c.MachineTranslated, Uploaded: c.Uploaded})
	if err != nil {
		s.subFailOr422(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toAPITrack(t))
}

// GetSubtitleActivity implements GET /subtitles/activity.
func (s *Server) GetSubtitleActivity(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	now := s.Clock.Now().In(s.zone())
	midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	a, err := s.Subtitles.ActivityNow(r.Context(), midnight)
	if err != nil {
		s.fail(w, r, "read subtitle activity", err)
		return
	}
	out := apigen.SubtitleActivity{Queued: a.Queued, DoneToday: a.DoneToday, Problems: []apigen.SubtitleProblem{}}
	out.Active = make([]struct {
		MediaFileId int64  `json:"mediaFileId"`
		Step        string `json:"step"`
	}, 0, len(a.Active))
	for _, x := range a.Active {
		out.Active = append(out.Active, struct {
			MediaFileId int64  `json:"mediaFileId"`
			Step        string `json:"step"`
		}{x.MediaFileID, x.Step})
	}
	for _, p := range a.Problems {
		out.Problems = append(out.Problems, apigen.SubtitleProblem{Id: p.ID, MediaFileId: p.MediaFileID, ItemKind: apigen.SubtitleProblemItemKind(p.ItemKind),
			ItemId: p.ItemID, ItemTitle: p.ItemTitle, Lang: p.Lang, LangName: p.LangName, Path: p.Path, Problem: p.Problem, At: p.At,
			Kind: apigen.SubtitleProblemKind(p.Kind)})
	}
	q, err := s.Subtitles.Syncs(r.Context())
	if err != nil {
		s.fail(w, r, "read the subtitle syncs", err)
		return
	}
	out.Syncs = apigen.SubtitleSyncQueue{Queued: make([]apigen.SubtitleSyncItem, 0, len(q.Queued)), QueuedCount: q.QueuedCount, QueuedExpectedS: q.QueuedExpectedS}
	if q.Running != nil {
		run := toAPISync(*q.Running)
		out.Syncs.Running = &run
	}
	for _, x := range q.Queued {
		out.Syncs.Queued = append(out.Syncs.Queued, toAPISync(x))
	}
	writeJSON(w, http.StatusOK, out)
}

// toAPISync is one subtitle sync for Activity (field notes item 58).
func toAPISync(x subtitles.SyncItem) apigen.SubtitleSyncItem {
	it := apigen.SubtitleSyncItem{MediaFileId: x.MediaFileID, Title: x.Title, Lang: x.Lang, ExpectedS: x.ExpectedS}
	if x.JobID != 0 {
		id := x.JobID
		it.JobId = &id
	}
	if x.StartedAt != 0 {
		at := x.StartedAt
		it.StartedAt = &at
	}
	return it
}

// CancelSubtitleSyncs implements POST /subtitles/syncs/cancel.
func (s *Server) CancelSubtitleSyncs(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	n, err := s.Subtitles.CancelSyncs(r.Context())
	if err != nil {
		s.fail(w, r, "cancel the subtitle syncs", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"cancelled": n})
}

// ResolveSubtitle implements POST /subtitles/files/{id}/resolve.
func (s *Server) ResolveSubtitle(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in apigen.ResolveSubtitleJSONBody
	if !decode(w, r, &in) {
		return
	}
	if err := s.Subtitles.ResolveProblem(r.Context(), id, string(in.Action)); err != nil {
		s.unprocessable(w, err)
		return
	}
	s.Bus.Publish("subtitle.resolved", events.Admins, map[string]any{"id": id, "action": in.Action})
	w.WriteHeader(http.StatusAccepted)
}

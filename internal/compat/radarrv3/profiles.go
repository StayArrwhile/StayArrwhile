package radarrv3

import (
	"encoding/json"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// --- quality profiles ---

type rItem struct {
	ID      int             `json:"id,omitempty"`
	Name    string          `json:"name,omitempty"`
	Quality *map[string]any `json:"quality,omitempty"`
	Items   []rItem         `json:"items"`
	Allowed bool            `json:"allowed"`
}

type rFormatItem struct {
	Format int    `json:"format"`
	Name   string `json:"name"`
	Score  int    `json:"score"`
}

type rProfile struct {
	ID                    int           `json:"id"`
	Name                  string        `json:"name"`
	UpgradeAllowed        bool          `json:"upgradeAllowed"`
	Cutoff                int           `json:"cutoff"`
	Items                 []rItem       `json:"items"`
	MinFormatScore        int           `json:"minFormatScore"`
	CutoffFormatScore     int           `json:"cutoffFormatScore"`
	MinUpgradeFormatScore int           `json:"minUpgradeFormatScore"`
	FormatItems           []rFormatItem `json:"formatItems"`
	Language              any           `json:"language"`
}

func qItem(id int, allowed bool) rItem {
	q, _ := quality.ByID(id)
	qj := qualityJSON(q)
	return rItem{Quality: &qj, Items: []rItem{}, Allowed: allowed}
}

func profileToRadarr(p decision.Profile, formats []decision.CustomFormat) rProfile {
	out := rProfile{
		ID: p.ID, Name: p.Name, UpgradeAllowed: p.UpgradeAllowed, Cutoff: p.Cutoff, MinFormatScore: p.MinFormatScore,
		CutoffFormatScore: p.CutoffFormatScore, MinUpgradeFormatScore: max(p.MinUpgradeFormatScore, 1),
		Items: []rItem{}, FormatItems: []rFormatItem{},
	}
	for _, it := range p.Items {
		if it.ID != 0 {
			g := rItem{ID: it.ID, Name: it.Name, Items: []rItem{}, Allowed: it.Allowed}
			for _, q := range it.Qualities {
				g.Items = append(g.Items, qItem(q, it.Allowed))
			}
			out.Items = append(out.Items, g)
			continue
		}
		out.Items = append(out.Items, qItem(it.QualityID, it.Allowed))
	}
	for _, f := range formats {
		out.FormatItems = append(out.FormatItems, rFormatItem{Format: f.ID, Name: f.Name, Score: p.FormatScores[f.ID]})
	}
	switch strings.ToLower(p.Language) {
	case "any":
		out.Language = map[string]any{"id": -1, "name": "Any"}
	case "original", "":
		out.Language = map[string]any{"id": -2, "name": "Original"}
	default:
		out.Language = languageJSON(p.Language)
	}
	return out
}

func profileFromRadarr(in rProfile) decision.Profile {
	p := decision.Profile{
		ID: in.ID, Name: in.Name, UpgradeAllowed: in.UpgradeAllowed, Cutoff: in.Cutoff, MinFormatScore: in.MinFormatScore,
		CutoffFormatScore: in.CutoffFormatScore, MinUpgradeFormatScore: max(in.MinUpgradeFormatScore, 1),
		FormatScores: map[int]int{}, Language: parseLanguage(in.Language),
	}
	for _, it := range in.Items {
		if it.Quality != nil {
			id := intOf((*it.Quality)["id"])
			p.Items = append(p.Items, decision.ProfileItem{QualityID: id, Allowed: it.Allowed})
			continue
		}
		g := decision.ProfileItem{ID: it.ID, Name: it.Name, Allowed: it.Allowed}
		for _, sub := range it.Items {
			if sub.Quality != nil {
				g.Qualities = append(g.Qualities, intOf((*sub.Quality)["id"]))
			}
		}
		if g.ID == 0 {
			g.ID = 1000 + len(p.Items)
		}
		p.Items = append(p.Items, g)
	}
	for _, f := range in.FormatItems {
		if f.Score != 0 {
			p.FormatScores[f.Format] = f.Score
		}
	}
	return p
}

func intOf(v any) int {
	switch x := v.(type) {
	case float64:
		return int(x)
	case int:
		return x
	case string:
		n, _ := strconv.Atoi(x)
		return n
	}
	return 0
}

func (h *Handler) listProfiles(w http.ResponseWriter, r *http.Request) {
	ps, err := h.Profiles.List(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	fs, err := h.Profiles.VideoFormats(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := make([]rProfile, 0, len(ps))
	for _, p := range ps {
		out = append(out, profileToRadarr(p, fs))
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) getProfile(w http.ResponseWriter, r *http.Request) {
	id, _ := pathID(r)
	p, err := h.Profiles.Get(r.Context(), id)
	if err == nil && p.Kind == "music" {
		err = library.ErrNotFound // music profiles aren't Radarr's or Sonarr's
	}
	if err != nil {
		h.fail(w, r, err)
		return
	}
	fs, _ := h.Profiles.VideoFormats(r.Context())
	writeJSON(w, http.StatusOK, profileToRadarr(p, fs))
}

// profileSchema is the template a tool fills in to create a profile: the
// full default ladder with nothing allowed.
func (h *Handler) profileSchema(w http.ResponseWriter, r *http.Request) {
	fs, _ := h.Profiles.VideoFormats(r.Context())
	p := decision.Profile{Name: "", Cutoff: quality.Unknown.ID, Items: decision.DefaultLadder(), Language: "original", FormatScores: map[int]int{}}
	writeJSON(w, http.StatusOK, profileToRadarr(p, fs))
}

func (h *Handler) saveProfile(w http.ResponseWriter, r *http.Request) {
	id, ok := pathInt(r)
	if !ok && r.PathValue("id") != "" {
		writeErr(w, http.StatusBadRequest, badPathID)
		return
	}
	var in rProfile
	if !decode(w, r, &in) {
		return
	}
	if ok {
		in.ID = id
	} else {
		in.ID = 0
	}
	p := profileFromRadarr(in)
	if p.ID != 0 {
		// Radarr's shape has no minimum seeders: keep the profile's own (v0.2.1).
		if cur, err := h.Profiles.Get(r.Context(), int64(p.ID)); err == nil {
			p.MinSeeders = cur.MinSeeders
		}
	}
	saved, err := h.Profiles.Save(r.Context(), p)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	fs, _ := h.Profiles.VideoFormats(r.Context())
	status := http.StatusAccepted
	if !ok {
		status = http.StatusCreated
	}
	h.Log.Info("quality profile saved through the Radarr API", "profile_id", saved.ID, "name", saved.Name)
	writeJSON(w, status, profileToRadarr(saved, fs))
}

func (h *Handler) deleteProfile(w http.ResponseWriter, r *http.Request) {
	id, _ := pathID(r)
	if err := h.Profiles.Delete(r.Context(), id); err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{})
}

// --- quality definitions ---

func definitionJSON(d decision.QualityDefinition) map[string]any {
	q, _ := quality.ByID(d.QualityID)
	weight := 0
	for i, x := range quality.All {
		if x.ID == q.ID {
			weight = i + 1
		}
	}
	out := map[string]any{"id": d.QualityID, "quality": qualityJSON(q), "title": d.Title, "weight": weight,
		"minSize": d.MinSize, "preferredSize": d.PreferredSize, "maxSize": nil}
	if d.MaxSize > 0 {
		out["maxSize"] = d.MaxSize
	}
	return out
}

func (h *Handler) listDefinitions(w http.ResponseWriter, r *http.Request) {
	defs, err := h.Profiles.DefinitionList(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(defs))
	for _, d := range defs {
		out = append(out, definitionJSON(d))
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) getDefinition(w http.ResponseWriter, r *http.Request) {
	id, idOK := pathInt(r)
	defs, err := h.Profiles.Definitions(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	d, ok := defs[id]
	if !idOK || !ok {
		writeErr(w, http.StatusNotFound, "Quality definition not found")
		return
	}
	writeJSON(w, http.StatusOK, definitionJSON(d))
}

type rDefinition struct {
	ID            int            `json:"id"`
	Quality       map[string]any `json:"quality"`
	Title         string         `json:"title"`
	MinSize       float64        `json:"minSize"`
	PreferredSize *float64       `json:"preferredSize"`
	MaxSize       *float64       `json:"maxSize"`
}

func (h *Handler) applyDefinition(r *http.Request, in rDefinition) error {
	qid := in.ID
	if in.Quality != nil {
		qid = intOf(in.Quality["id"])
	}
	defs, err := h.Profiles.Definitions(r.Context())
	if err != nil {
		return err
	}
	d := defs[qid]
	d.QualityID = qid
	if in.Title != "" {
		d.Title = in.Title
	}
	d.MinSize = in.MinSize
	if in.PreferredSize != nil {
		d.PreferredSize = *in.PreferredSize
	}
	d.MaxSize = 0 // null or absent means "no limit"
	if in.MaxSize != nil {
		d.MaxSize = *in.MaxSize
	}
	return h.Profiles.SaveDefinition(r.Context(), d)
}

func (h *Handler) updateDefinition(w http.ResponseWriter, r *http.Request) {
	id, ok := pathInt(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, badPathID)
		return
	}
	var in rDefinition
	if !decode(w, r, &in) {
		return
	}
	in.ID = id
	if err := h.applyDefinition(r, in); err != nil {
		h.fail(w, r, err)
		return
	}
	h.getDefinition(w, r)
}

func (h *Handler) updateDefinitions(w http.ResponseWriter, r *http.Request) {
	var in []rDefinition
	if !decode(w, r, &in) {
		return
	}
	for _, d := range in {
		if err := h.applyDefinition(r, d); err != nil {
			h.fail(w, r, err)
			return
		}
	}
	h.Log.Info("quality definitions saved through the Radarr API", "count", len(in))
	h.listDefinitions(w, r)
}

// --- custom formats ---

var implementationNames = map[string]string{
	decision.SpecReleaseTitle: "Release Title", decision.SpecReleaseGroup: "Release Group", decision.SpecSource: "Source",
	decision.SpecResolution: "Resolution", decision.SpecQualityModifier: "Quality Modifier", decision.SpecLanguage: "Language",
	decision.SpecEdition: "Edition", decision.SpecIndexerFlag: "Indexer Flag", decision.SpecSize: "Size", decision.SpecYear: "Year",
	decision.SpecReleaseFlag: "Release Flag", // StayArrwhile's own (v0.4.5): what the parser reads, by name
}

func formatToRadarr(cf decision.CustomFormat) map[string]any {
	specs := []map[string]any{}
	for _, s := range cf.Specs {
		fields := []map[string]any{}
		for i, f := range s.RadarrFields() {
			f["order"] = i
			fields = append(fields, f)
		}
		specs = append(specs, map[string]any{
			"name": s.Name, "implementation": s.Implementation, "implementationName": implementationNames[s.Implementation],
			"infoLink": "", "negate": s.Negate, "required": s.Required, "fields": fields,
		})
	}
	return map[string]any{"id": cf.ID, "name": cf.Name, "includeCustomFormatWhenRenaming": cf.IncludeWhenRenaming, "specifications": specs}
}

func (h *Handler) listFormats(w http.ResponseWriter, r *http.Request) {
	fs, err := h.Profiles.VideoFormats(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	sort.Slice(fs, func(i, j int) bool { return fs[i].ID < fs[j].ID })
	out := make([]map[string]any, 0, len(fs))
	for _, f := range fs {
		out = append(out, formatToRadarr(f))
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) getFormat(w http.ResponseWriter, r *http.Request) {
	id, _ := pathID(r)
	f, err := h.Profiles.Format(r.Context(), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, formatToRadarr(f))
}

func (h *Handler) formatSchema(w http.ResponseWriter, _ *http.Request) {
	out := []map[string]any{}
	for _, impl := range decision.SpecImplementations {
		s := decision.FormatSpec{Implementation: impl}
		out = append(out, map[string]any{"implementation": impl, "implementationName": implementationNames[impl], "negate": false,
			"required": false, "fields": s.RadarrFields(), "infoLink": ""})
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) saveFormat(w http.ResponseWriter, r *http.Request) {
	id, ok := pathInt(r)
	if !ok && r.PathValue("id") != "" {
		writeErr(w, http.StatusBadRequest, badPathID)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<20))
	if err != nil || !json.Valid(body) {
		writeErr(w, http.StatusBadRequest, "The body isn't valid JSON")
		return
	}
	cf, err := decision.ParseFormatJSON(body)
	if err != nil {
		validationErr(w, "specifications", err.Error())
		return
	}
	if ok {
		cf.ID = id
	} else {
		cf.ID = 0
	}
	saved, err := h.Profiles.SaveFormat(r.Context(), cf)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	status := http.StatusAccepted
	if !ok {
		status = http.StatusCreated
	}
	h.Log.Info("custom format saved through the Radarr API", "format_id", saved.ID, "name", saved.Name)
	writeJSON(w, status, formatToRadarr(saved))
}

func (h *Handler) deleteFormat(w http.ResponseWriter, r *http.Request) {
	id, _ := pathID(r)
	if err := h.Profiles.DeleteFormat(r.Context(), id); err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{})
}

func (h *Handler) languages(w http.ResponseWriter, _ *http.Request) {
	out := []map[string]any{}
	for _, l := range decision.Languages() {
		out = append(out, map[string]any{"id": l.ID, "name": decision.LanguageTitle(l.Name), "nameLower": l.Name})
	}
	writeJSON(w, http.StatusOK, out)
}

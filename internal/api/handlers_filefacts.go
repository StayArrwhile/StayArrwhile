package api

import (
	"context"
	"encoding/json"
	"net/http"
	"path"
	"regexp"
	"strings"

	apigen "github.com/stayarrwhile/stayarrwhile/internal/api/gen"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/filefacts"
	"github.com/stayarrwhile/stayarrwhile/internal/mediainfo"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// v0.3.2, the file facts: "your copy" on the film and episode APIs, and the
// System screen's "Read file details" (its status, Pause and Resume).

// --- "Read file details" ---

func toAPIFileFacts(st filefacts.Status) apigen.FileFactsStatus {
	return apigen.FileFactsStatus{State: apigen.FileFactsStatusState(st.State), Paused: st.Paused, Total: st.Total, Read: st.Read,
		Failed: st.Failed, Pace: apigen.FileFactsStatusPace(st.Pace), PerMinute: st.PerMinute, Message: st.Message, JobId: st.JobID,
		Ffprobe: st.Ffprobe, FfprobeError: st.FfprobeError}
}

// GetFileFacts implements GET /system/file-facts.
func (s *Server) GetFileFacts(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	writeJSON(w, http.StatusOK, toAPIFileFacts(s.FileFacts.Status(r.Context())))
}

// PauseFileFacts implements POST /system/file-facts/pause.
func (s *Server) PauseFileFacts(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	if err := s.FileFacts.Pause(r.Context()); err != nil {
		s.serverError(w, r, "pause reading file details", err)
		return
	}
	writeJSON(w, http.StatusOK, toAPIFileFacts(s.FileFacts.Status(r.Context())))
}

// ResumeFileFacts implements POST /system/file-facts/resume.
func (s *Server) ResumeFileFacts(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	if err := s.FileFacts.Resume(r.Context()); err != nil {
		s.serverError(w, r, "resume reading file details", err)
		return
	}
	writeJSON(w, http.StatusOK, toAPIFileFacts(s.FileFacts.Status(r.Context())))
}

// --- "your copy" ---

// copyExtras is what "your copy" needs beyond the file's own row: the
// subtitles the subtitle tables know for it, and where files of its film
// or series came from.
type copyExtras struct {
	// subs are subtitle rows by media file.
	subs map[int64][]dbgen.SubtitleFile
	// grabs is the indexer of the newest grab of each release title.
	grabs map[string]string
	// arr is "Radarr" or "Sonarr" when the import brought the item over,
	// and arrAt when it did.
	arr   string
	arrAt int64
}

func (x *copyExtras) addGrab(title, indexer string) {
	if title == "" || indexer == "" {
		return
	}
	if x.grabs == nil {
		x.grabs = map[string]string{}
	}
	if _, seen := x.grabs[title]; !seen { // newest first
		x.grabs[title] = indexer
	}
}

// importedFrom is the indexer the file's release was grabbed from; or
// Radarr / Sonarr for a file their import linked; or "" when not known.
func (x copyExtras) importedFrom(mf dbgen.MediaFile) string {
	if ix := x.grabs[mf.SceneName]; ix != "" {
		return ix
	}
	// The import carries the old app's "date added"; a file that arrived
	// after the import wasn't brought over by it.
	if x.arr != "" && x.arrAt > 0 && mf.DateAdded <= x.arrAt {
		return x.arr
	}
	return ""
}

// itemCopyExtras loads the extras for the files of one film ("film") or
// one series ("episode"; itemID is the series): three reads, however many
// files.
func (s *Server) itemCopyExtras(ctx context.Context, kind string, itemID int64, onlyFile int64) copyExtras {
	x := copyExtras{subs: map[int64][]dbgen.SubtitleFile{}}
	switch kind {
	case "film":
		if rows, err := s.DB.Q.ListItemGrabs(ctx, dbgen.ListItemGrabsParams{ItemKind: "film", ItemID: itemID}); err == nil {
			for _, g := range rows {
				x.addGrab(g.SourceTitle, g.Indexer)
			}
		}
		if at, err := s.DB.Q.MigratedAt(ctx, dbgen.MigratedAtParams{App: "radarr", Kind: "film", TargetID: &itemID}); err == nil && at > 0 {
			x.arr, x.arrAt = "Radarr", at
		}
	case "episode":
		if rows, err := s.DB.Q.ListSeriesGrabs(ctx, itemID); err == nil {
			for _, g := range rows {
				x.addGrab(g.SourceTitle, g.Indexer)
			}
		}
		if at, err := s.DB.Q.MigratedAt(ctx, dbgen.MigratedAtParams{App: "sonarr", Kind: "series", TargetID: &itemID}); err == nil && at > 0 {
			x.arr, x.arrAt = "Sonarr", at
		}
	default:
		return x
	}
	if onlyFile > 0 || kind == "film" {
		id := onlyFile
		if rows, err := s.DB.Q.ListSubtitleFiles(ctx, id); err == nil {
			x.subs[id] = rows
		}
		return x
	}
	if rows, err := s.DB.Q.ListSeriesSubtitleFiles(ctx, itemID); err == nil {
		for _, r := range rows {
			x.subs[r.MediaFileID] = append(x.subs[r.MediaFileID], r)
		}
	}
	return x
}

// fileCopy is "your copy" of one library file (a film's, or one episode
// file): what it is in words, from the file itself when it has been read,
// from Radarr's or Sonarr's reading when the import brought one, and from
// the release name until then. nil for a file that isn't a film or
// episode file. For every episode of a series use episodeCopies, which
// reads once for the lot.
func (s *Server) fileCopy(ctx context.Context, mf dbgen.MediaFile, cutoffMet bool) *apigen.FileCopy {
	if mf.Kind != "film" && mf.Kind != "episode" {
		return nil
	}
	return copyOf(mf, cutoffMet, s.itemCopyExtras(ctx, mf.Kind, mf.ItemID, mf.ID))
}

// episodeCopies fills copy on every episode of one series that has a file,
// with three reads for the whole series.
func (s *Server) episodeCopies(ctx context.Context, seriesID int64, eps []apigen.Episode, files map[int64]dbgen.MediaFile) {
	need := false
	for i := range eps {
		need = need || eps[i].File != nil
	}
	if !need {
		return
	}
	x := s.itemCopyExtras(ctx, "episode", seriesID, 0)
	done := map[int64]*apigen.FileCopy{}
	for i := range eps {
		f := eps[i].File
		if f == nil {
			continue
		}
		mf, ok := files[f.Id]
		if !ok {
			continue
		}
		c, ok := done[mf.ID] // one file can hold several episodes
		if !ok {
			c = copyOf(mf, f.CutoffMet, x)
			done[mf.ID] = c
		}
		cp := *c
		eps[i].Copy = &cp
	}
}

func copyOf(mf dbgen.MediaFile, cutoffMet bool, x copyExtras) *apigen.FileCopy {
	q, _ := quality.ByID(int(mf.QualityID))
	facts := mediainfo.Decode(mf.MediainfoJson)
	c := &apigen.FileCopy{
		FileId: mf.ID, Quality: q.Name, Source: sourceWords(q), Size: mf.Size, ReleaseGroup: mf.ReleaseGroup, Score: mf.CfScore,
		CutoffMet: cutoffMet, FileName: path.Base(mf.Path), Folder: path.Dir(mf.Path), ImportedAt: mf.DateAdded,
		ImportedFrom: x.importedFrom(mf), ProbedAt: mf.ProbedAt, ProbeError: mf.ProbeError,
		Hdr: []string{}, AudioTracks: []apigen.CopyAudio{}, Languages: []string{}, Subtitles: []apigen.CopySubtitle{},
	}
	switch facts.Source() {
	case mediainfo.FromFile:
		c.FactsFrom = apigen.FileCopyFactsFromFile
		factsCopy(c, facts)
	case mediainfo.FromImport:
		c.FactsFrom = apigen.FileCopyFactsFromImport
		factsCopy(c, facts)
	default:
		c.FactsFrom = apigen.FileCopyFactsFromName
		nameCopy(c, mf)
	}
	alteredCopy(c, mf)
	// Subtitles inside the file (ffprobe's tracks, or the languages the old
	// app listed), then the files beside it the subtitle tables know.
	if facts.Read() || facts.From == mediainfo.FromImport {
		for _, t := range facts.Subtitles {
			c.Subtitles = append(c.Subtitles, apigen.CopySubtitle{Language: mediainfo.LanguageWords(t.Lang), Forced: t.Forced, Hi: t.HI,
				Format: mediainfo.SubtitleFormat(t.Codec), Where: apigen.CopySubtitleWhere("embedded")})
		}
	}
	for _, r := range x.subs[mf.ID] {
		if r.Source == "embedded" {
			continue
		}
		c.Subtitles = append(c.Subtitles, apigen.CopySubtitle{Language: mediainfo.LanguageWords(r.Lang), Forced: r.Forced != 0, Hi: r.Hi != 0,
			Format: mediainfo.SubtitleFormat(r.Codec), Where: apigen.CopySubtitleWhere("sidecar")})
	}
	return c
}

// alteredCopy says whether the release name (the scene name, else the
// file's name) says the picture was upscaled or its frames interpolated
// (v0.4.5): ffprobe can't tell, the name can. It reads the name as the
// file's score does (library.ScoreFile), without a full parse per episode.
func alteredCopy(c *apigen.FileCopy, mf dbgen.MediaFile) {
	name := strings.TrimSpace(mf.SceneName)
	if name == "" {
		name = strings.TrimSuffix(path.Base(mf.Path), path.Ext(mf.Path))
	}
	up, interp := parser.Altered(name, mf.Kind == "episode")
	if up {
		c.Upscaled = &up
	}
	if interp {
		c.Interpolated = &interp
	}
}

// factsCopy fills what the file (or the old app's reading of it) says.
func factsCopy(c *apigen.FileCopy, f mediainfo.Facts) {
	if v := f.Video; v != nil {
		c.Resolution, c.VideoCodec = v.Resolution(), v.Codec
		if v.HDR != nil {
			c.Hdr = v.HDR
		}
	}
	if m, ok := f.MainAudio(); ok {
		c.Audio = m.Words()
	}
	for _, a := range f.AudioTracks {
		c.AudioTracks = append(c.AudioTracks, apigen.CopyAudio{Format: a.Words(), Language: mediainfo.LanguageWords(a.Lang), Default: a.Default})
	}
	c.Languages = f.AudioLanguages()
	c.RuntimeS = int64(f.Duration + 0.5)
}

var (
	nameResolutionRe = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(2160|1440|1080|720|576|540|480|360)[pi](?:[^a-z0-9]|$)`)
	name4KRe         = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:4k|uhd)(?:[^a-z0-9]|$)`)
	// "7.1", "5.1", "2.0" standing alone in a name that names an audio codec.
	nameChannelsRe = regexp.MustCompile(`(?:^|[^0-9A-Za-z])([1257]\.[01])(?:[^0-9]|$)`)
)

// nameCopy fills what the release name (the scene name, else the file's
// name) says: resolution, codec, HDR and audio. What the name doesn't say
// stays empty; nothing is worked out from the quality alone.
func nameCopy(c *apigen.FileCopy, mf dbgen.MediaFile) {
	for _, name := range []string{mf.SceneName, strings.TrimSuffix(path.Base(mf.Path), path.Ext(mf.Path))} {
		if strings.TrimSpace(name) == "" {
			continue
		}
		var r parser.Release
		if mf.Kind == "episode" {
			r = parser.ParseEpisode(name)
		} else {
			r = parser.ParseFilm(name)
		}
		if c.Resolution == "" {
			if m := nameResolutionRe.FindStringSubmatch(name); m != nil {
				c.Resolution = m[1] + "p"
			} else if name4KRe.MatchString(name) {
				c.Resolution = "2160p"
			}
		}
		if c.VideoCodec == "" {
			c.VideoCodec = nameVideoCodec(r.VideoCodec)
		}
		if len(c.Hdr) == 0 {
			for _, h := range r.HDR {
				if h == "DV" {
					h = "Dolby Vision"
				}
				c.Hdr = append(c.Hdr, h)
			}
		}
		if c.Audio == "" && r.AudioCodec != "" {
			a := mediainfo.AudioTrack{Codec: r.AudioCodec, Layout: r.AudioChannels, Atmos: r.Atmos}
			if a.Layout == "" {
				// "TrueHD.Atmos.7.1": the channels sit after the Atmos tag.
				if m := nameChannelsRe.FindStringSubmatch(name); m != nil {
					a.Layout = m[1]
				}
			}
			if r.AudioCodec == "DTS-X" {
				a.Codec, a.DTSX = "DTS-HD MA", true
			}
			c.Audio = a.Words()
		}
	}
	// The languages the release was taken to be in when it was imported.
	var langs []string
	_ = json.Unmarshal([]byte(mf.LanguagesJson), &langs)
	for _, l := range langs {
		if code := mediainfo.Normalize(l); code != "" {
			c.Languages = append(c.Languages, mediainfo.LanguageName(code))
		}
	}
}

func nameVideoCodec(c string) string {
	switch c {
	case "av1":
		return "AV1"
	case "x265":
		return "HEVC"
	case "x264":
		return "H.264"
	case "vc1":
		return "VC-1"
	case "mpeg2":
		return "MPEG-2"
	case "xvid":
		return "XviD"
	case "divx":
		return "DivX"
	case "vp9":
		return "VP9"
	}
	return ""
}

// sourceWords is where a release came from, in words, from the quality it
// counts as ("" when unknown).
func sourceWords(q quality.Quality) string {
	switch q.Modifier {
	case quality.ModRemux:
		if q.Source == quality.SourceDVD {
			return "DVD remux"
		}
		return "Blu-ray remux"
	case quality.ModBRDisk:
		return "Blu-ray disc"
	case quality.ModRawHD:
		return "Raw HD"
	case quality.ModScreener:
		return "DVD screener"
	case quality.ModRegional:
		return "Regional DVD"
	}
	switch q.Source {
	case quality.SourceBluray:
		return "Blu-ray"
	case quality.SourceWebDL:
		return "WEB-DL"
	case quality.SourceWebRip:
		return "WEBRip"
	case quality.SourceTV:
		if q.Resolution > 0 && q.Resolution < 720 {
			return "SDTV"
		}
		return "HDTV"
	case quality.SourceDVD:
		return "DVD"
	case quality.SourceCam:
		return "Cam"
	case quality.SourceTelesync:
		return "Telesync"
	case quality.SourceTelecine:
		return "Telecine"
	case quality.SourceWorkprint:
		return "Workprint"
	}
	return ""
}

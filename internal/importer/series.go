package importer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/mediainfo"
	"github.com/stayarrwhile/stayarrwhile/internal/naming"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
)

// extraFolders hold bonus material, never episodes.
var extraFolders = []string{"extras", "featurettes", "behind the scenes", "deleted scenes", "interviews", "trailers",
	"bonus", "shorts", "specials features", "other", "scenes"}

func inExtrasFolder(root, p string) bool {
	r, err := filepath.Rel(root, filepath.Dir(p))
	if err != nil || r == "." {
		return false
	}
	for _, part := range strings.Split(filepath.ToSlash(r), "/") {
		if slices.Contains(extraFolders, strings.ToLower(part)) {
			return true
		}
	}
	return false
}

// episodeFile is one video in a series download, mapped to episodes.
type episodeFile struct {
	video   FileInfo
	parsed  parser.Release
	eps     []dbgen.Episode
	quality parser.QualityResult
	score   int
	note    string // why it was skipped
	// read is what the audio check read from it (item 174), kept for it.
	read *mediainfo.Facts
	// keep: it doesn't fit its profile, and goes in on a person's say.
	keep []decision.Misfit
	// over: the file that didn't fit, which this replace's copy goes over.
	over *replaceOver
}

// SeriesPattern picks the naming pattern for a series type.
func SeriesPattern(mm settings.MediaManagement, seriesType string) string {
	switch seriesType {
	case "daily":
		return mm.DailyPattern
	case "anime":
		return mm.AnimePattern
	}
	return mm.SeriesPattern
}

// EpisodeNaming describes an episode file for the renamer.
func EpisodeNaming(sr dbgen.Series, eps []dbgen.Episode, q quality.Quality, rev quality.Revision, p parser.Release, formats []string) naming.Episode {
	e := naming.Episode{SeriesTitle: sr.Title, Year: int(sr.Year), Quality: q.Name, Proper: rev.Version > 1,
		ReleaseGroup: p.ReleaseGroup, VideoCodec: p.VideoCodec, AudioCodec: p.AudioCodec, HDR: strings.Join(p.HDR, " "),
		Formats: formats, TVDbID: int(sr.TvdbID), TMDbID: int(sr.TmdbID), IMDbID: sr.ImdbID}
	for i, ep := range eps {
		if i == 0 {
			e.Season = int(ep.SeasonNumber)
			e.AirDate = ep.AirDate
		}
		e.Episodes = append(e.Episodes, int(ep.EpisodeNumber))
		e.Titles = append(e.Titles, ep.Title)
		if ep.AbsoluteNumber > 0 {
			e.Absolute = append(e.Absolute, int(ep.AbsoluteNumber))
		}
	}
	return e
}

// importSeries imports every episode file in a series download: single
// episodes, multi-episode files and season packs (split into episodes).
// Samples and extras are ignored.
func (im *Importer) importSeries(ctx context.Context, d dbgen.Download, o Options) error {
	if im.Series == nil {
		return fmt.Errorf("series import isn't wired")
	}
	sr, err := im.Series.Get(ctx, d.ItemID)
	if err != nil {
		return &Blocked{Code: "path_missing", Title: "Series no longer in the library", Detail: "The series this download was for has been removed.",
			Choices: []Choice{{Action: "remove", Label: "Remove download", Primary: true}}}
	}
	mm, err := im.Settings.MediaManagement(ctx)
	if err != nil {
		return err
	}
	src := im.Downloads.LocalPath(ctx, d.ClientID, d.OutputPath)
	if src == "" {
		return &Blocked{Code: "path_missing", Title: "No download path", Detail: "The client didn't say where it saved the files.",
			Choices: []Choice{{Action: "retry", Label: "Try again", Primary: true}, {Action: "blocklist_search", Label: "Block and search again"}}}
	}
	sampleBytes := int64(mm.SampleSizeMB) << 20
	if sr.Runtime > 0 && sr.Runtime < 30 {
		sampleBytes /= 3 // short episodes have small files
	}
	vids, all, err := im.videoFiles(src, sampleBytes)
	if err != nil {
		return im.folderMissing(ctx, d, src)
	}
	files := make([]FileInfo, 0, len(all))
	for _, f := range all {
		files = append(files, FileInfo{Name: rel(src, f.Name), Size: f.Size, Sample: f.Sample})
	}
	var main []FileInfo
	for _, v := range vids {
		if !v.Sample && !inExtrasFolder(src, v.Name) {
			main = append(main, v)
		}
	}
	if len(vids) == 0 {
		return &Blocked{Code: "no_video", Title: "Import blocked: no video file",
			Detail: "The download finished but contains no video file StayArrwhile recognises.", Files: files,
			Choices: []Choice{{Action: "blocklist_search", Label: "Block and search again", Primary: true}, {Action: "inspect", Label: "Inspect files"}}}
	}
	if len(main) == 0 {
		biggest := vids[0]
		for _, v := range vids {
			if v.Size > biggest.Size {
				biggest = v
			}
		}
		return &Blocked{Code: "sample_only", Title: "Import blocked: sample only",
			Detail: fmt.Sprintf("The only video is %s, a %s sample or extra. The episodes aren't in this download.",
				filepath.Base(biggest.Name), decision.FormatBytes(biggest.Size)),
			Files:   files,
			Choices: []Choice{{Action: "blocklist_search", Label: "Block and search again", Primary: true}, {Action: "inspect", Label: "Inspect files"}}}
	}
	sort.Slice(main, func(i, j int) bool { return main[i].Name < main[j].Name })

	expected := downloads.DownloadEpisodes(d)
	var grabbed decision.Decision
	_ = json.Unmarshal([]byte(d.ReleaseJson), &grabbed)
	dctx, err := im.Profiles.SeriesContext(ctx, sr.ProfileID, sr.ID, "auto")
	if err != nil {
		return err
	}
	releaseParsed := library.ParseFor(d.Title)

	// Map every video to episodes: its own name first; a lone video with
	// an obfuscated name takes the release title.
	var mapped []*episodeFile
	var skipped []string
	for _, v := range main {
		base := strings.TrimSuffix(filepath.Base(v.Name), filepath.Ext(v.Name))
		p := library.ParseFor(base)
		eps, unmapped, err := im.Series.Resolve(ctx, sr, p)
		if err != nil {
			return err
		}
		if len(eps) == 0 && len(main) == 1 {
			p = releaseParsed
			eps, unmapped, err = im.Series.Resolve(ctx, sr, p)
			if err != nil {
				return err
			}
		}
		if len(eps) == 0 {
			why := "no episode numbering in the name"
			if unmapped != "" {
				why = fmt.Sprintf("%s has no %s", sr.Title, unmapped)
			}
			skipped = append(skipped, fmt.Sprintf("%s (%s)", filepath.Base(v.Name), why))
			continue
		}
		// A pack's file names its own episodes; files for episodes the
		// grab didn't cover are left alone (unless a person answered that
		// this download is the series anyway).
		if len(expected) > 0 && !o.settled(CodeNameMismatch) {
			var keep []dbgen.Episode
			for _, e := range eps {
				if slices.Contains(expected, e.ID) {
					keep = append(keep, e)
				}
			}
			if len(keep) == 0 {
				skipped = append(skipped, fmt.Sprintf("%s (%s isn't part of this download)", filepath.Base(v.Name),
					decision.EpisodeLabel(int(eps[0].SeasonNumber), nil, episodeNums(eps), false)))
				continue
			}
			eps = keep
		}
		if !o.settled(CodeNameMismatch) && !seriesIDMatch(grabbed.Candidate, sr) && p.Title != "" && !decision.SeriesTitleMatches(p.Title, sr.Title, int(sr.Year), library.AltTitleNames(sr)) &&
			!decision.SeriesTitleMatches(releaseParsed.Title, sr.Title, int(sr.Year), library.AltTitleNames(sr)) {
			return &Blocked{Code: CodeNameMismatch, Title: "Import blocked: doesn't look like this series",
				Detail: fmt.Sprintf("%s reads as %q, not %s.", filepath.Base(v.Name), p.Title, sr.Title), Files: files,
				Choices: []Choice{{Action: "import_anyway", Label: "Import anyway", Primary: true}, {Action: "blocklist_search", Label: "Block and search again"},
					{Action: "inspect", Label: "Inspect files"}}}
		}
		ef := &episodeFile{video: v, parsed: p, eps: eps}
		ef.quality = p.Quality
		if fromFile := parser.ParseFileQuality(filepath.Base(v.Name), true); fromFile.Named() { // a title word isn't a proper
			ef.quality = fromFile
		}
		ef.quality = fileQuality(ef.quality, grabbed) // audit R1-4, Q-2
		ef.score = int(d.CfScore)
		if grabbed.Candidate.Title == "" {
			_, ef.score, _ = decision.FitScore(dctx, decision.FormatInput{Title: d.Title, Parsed: p,
				Quality: ef.quality.Quality, Languages: decision.ResolveLanguages(p.Languages, sr.OriginalLanguage), OriginalLanguage: sr.OriginalLanguage, Size: v.Size})
		}
		mapped = append(mapped, ef)
	}
	// Two files for one episode: keep the larger (the other is usually a
	// sample that escaped the size check, or a duplicate).
	mapped = dedupeEpisodeFiles(mapped, &skipped)
	if len(mapped) == 0 {
		return &Blocked{Code: "name_mismatch", Title: "Import blocked: no episodes recognised",
			Detail: fmt.Sprintf("None of the %d videos could be matched to episodes of %s: %s.", len(main), sr.Title, strings.Join(skipped, "; ")),
			Files:  files,
			Choices: []Choice{{Action: "blocklist_search", Label: "Block and search again", Primary: true},
				{Action: "inspect", Label: "Inspect files"}}}
	}

	// Upgrade check per file, against what's on disk now; then whether it
	// fits the profile (fit.go), a pack held to the size it was taken at as
	// a whole.
	var whole int64
	for _, v := range main {
		whole += v.Size
	}
	var todo []*episodeFile
	var unfit []string
	var mappedEps []dbgen.Episode
	for _, ef := range mapped {
		mappedEps = append(mappedEps, ef.eps...)
	}
	overs := im.seriesOvers(ctx, grabbed, mappedEps) // a replace's, over files that don't fit (fitreplace.go)
	kept := 0
	for _, ef := range mapped {
		existing, err := im.Series.ExistingFor(ctx, dctx.Profile, ef.eps)
		if err != nil {
			return err
		}
		// Nothing is an upgrade over a file a person keeps (existing.Kept):
		// only Replace anyway on its own card takes a copy over it.
		if allOver(ef.eps, overs) {
			ef.over = firstOver(ef.eps, overs)
		} else if existing != nil && (!existing.Kept || !o.settled(CodeKeptFile)) {
			guessed := !sourceNamed(true, filepath.Base(ef.video.Name), d.Title, grabbed.Candidate.Title)
			if !decision.IsUpgradeOf(dctx.Profile, existing, ef.quality.Quality.ID, guessed, ef.score, ef.quality.Revision, releaseGroup(grabbed, ef.parsed),
				sr.SeriesType == "anime", dctx.Settings.PropersAndRepacks) && (existing.Kept || !o.settled(CodeNotUpgrade)) {
				if existing.Kept {
					ef.note = "you keep the file this was to replace"
					skipped = append(skipped, fmt.Sprintf("%s (%s)", filepath.Base(ef.video.Name), ef.note))
					kept++
					continue
				}
				have, _ := quality.ByID(existing.QualityID)
				ef.note = fmt.Sprintf("you have %s already", have.Name)
				if why := decision.RevisionWhyNot(existing, ef.quality.Revision, ef.score, releaseGroup(grabbed, ef.parsed), sr.SeriesType == "anime", dctx.Settings.PropersAndRepacks); why != "" {
					ef.note += "; this is " + why
				}
				skipped = append(skipped, fmt.Sprintf("%s (not an upgrade: %s)", filepath.Base(ef.video.Name), ef.note))
				continue
			}
		}
		item := decision.Item{Kind: "episode", ID: sr.ID, RuntimeMin: library.EpisodesRuntime(sr.Runtime, ef.eps),
			OriginalLanguage: sr.OriginalLanguage, EpisodeIDs: episodeIDs(ef.eps)}
		keep, hold := im.judge(ctx, dctx, item, grabFacts(item, d.Title, grabbed, ef.parsed.Languages, ef.quality.Quality, ef.video), ef.video.Name, grabbed, o, whole)
		if hold {
			ef.note = misfitWords(keep)
			skipped = append(skipped, fmt.Sprintf("%s (doesn't fit %s: %s)", filepath.Base(ef.video.Name), dctx.Profile.Name, ef.note))
			unfit = append(unfit, fmt.Sprintf("%s: %s", filepath.Base(ef.video.Name), ef.note))
			continue
		}
		ef.keep = keep
		todo = append(todo, ef)
	}
	if len(todo) == 0 && len(unfit) > 0 {
		return doesntFit(dctx.Profile.Name, grabbed.Replace, unfit, files)
	}
	if len(todo) == 0 && kept > 0 {
		return keptHold(files)
	}
	if len(todo) == 0 {
		return &Blocked{Code: "not_upgrade", Title: "Import blocked: not an upgrade any more",
			Detail: fmt.Sprintf("Every episode in this download already has an equal or better file: %s.", strings.Join(skipped, "; ")), Files: files,
			Choices: []Choice{{Action: "remove", Label: "Remove download", Primary: true}, {Action: "import_anyway", Label: "Replace anyway"}}}
	}
	// The audio's languages (item 174), from the first file: a pack's
	// files are one release, dubbed or not alike.
	srItem := decision.Item{Kind: "episode", Title: sr.Title, OriginalLanguage: sr.OriginalLanguage,
		SpokenLanguages: library.SpokenLanguages(sr.SpokenLanguagesJson)}
	var held *Blocked
	if todo[0].read, held = im.audioCheck(ctx, dctx.Profile, srItem, todo[0].video.Name, d.Title, o.settled(CodeWrongAudio)); held != nil {
		held.Files = files
		return held
	}

	// Free-space floor for everything being placed.
	var need int64
	for _, ef := range todo {
		need += ef.video.Size
	}
	floor := int64(mm.FreeSpaceFloorGB) << 30
	if im.FreeSpace != nil && floor > 0 {
		probe := filepath.Dir(filepath.FromSlash(sr.Path))
		if free, err := im.FreeSpace(probe); err == nil && free-need < floor {
			return &Blocked{Code: "disk_full", Title: "Import paused: disk nearly full",
				Detail: fmt.Sprintf("Importing %s would leave %s free on %s; the floor is %s.", decision.FormatBytes(need),
					decision.FormatBytes(max(free-need, 0)), probe, decision.FormatBytes(floor)),
				Choices: []Choice{{Action: "retry", Label: "Try again", Primary: true}, {Action: "remove", Label: "Remove download"}}}
		}
	}

	var cfNames []string
	for _, m := range grabbed.Formats {
		for _, f := range dctx.Formats {
			if f.ID == m.ID && f.IncludeWhenRenaming {
				cfNames = append(cfNames, f.Name)
			}
		}
	}
	pattern := SeriesPattern(mm, sr.SeriesType)
	opts := naming.PathOptions{Colon: mm.ColonReplacement, Dots: mm.EpisodeDots}
	folder := filepath.FromSlash(sr.Path)
	type placed struct {
		ef       *episodeFile
		dest     string
		method   string
		extras   int
		recycled []string
		replaced []dbgen.MediaFile
	}
	var done []placed
	var total int64
	for _, ef := range todo {
		total += ef.video.Size
	}
	// Files are about to move, and a move can't stop halfway: from here the
	// import runs to the end and is recorded even when its job is cancelled
	// (Shutdown, Restart), so the library never holds files it doesn't know
	// about (audit R3-2). A job already cancelled places nothing.
	if err := ctx.Err(); err != nil {
		return err
	}
	ctx = context.WithoutCancel(ctx)
	m := im.meter(ctx, d, total, len(todo))
	defer m.end()
	// A failure part-way stops the loop; the episodes already placed are
	// recorded before it is returned (below).
	var stop error
	replacing, goneOld := map[int64]bool{}, map[int64]bool{}
	for _, ef := range todo {
		for _, e := range ef.eps {
			replacing[e.ID] = true
		}
	}
	for i, ef := range todo {
		ext := strings.ToLower(filepath.Ext(ef.video.Name))
		var relPath string
		if mm.RenameEpisodes {
			relPath = naming.EpisodePath(pattern, EpisodeNaming(sr, ef.eps, ef.quality.Quality, ef.quality.Revision, ef.parsed, cfNames),
				mm.MultiEpisodeStyle, sr.SeasonFolder != 0, opts) + ext
		} else {
			relPath = filepath.Base(ef.video.Name)
			if sr.SeasonFolder != 0 {
				relPath = filepath.ToSlash(filepath.Join(seasonFolderName(ef.eps[0].SeasonNumber), relPath))
			}
		}
		dest := filepath.Join(folder, filepath.FromSlash(relPath))
		if err := os.MkdirAll(filepath.Dir(dest), im.folderMode(mm)); err != nil {
			stop = &Blocked{Code: "transfer_failed", Title: "Can't create the season folder", Detail: err.Error(),
				Choices: []Choice{{Action: "retry", Label: "Try again", Primary: true}}}
			break
		}
		p := placed{ef: ef, dest: dest, recycled: []string{}}
		// Old files go to the recycle bin when every episode they hold is
		// being replaced by this import (by this file or another of it); a
		// multi-episode file still serving an episode the import leaves stays.
		// Judged against this file alone, an old E01-E02 file replaced by
		// separate E01 and E02 files was never recycled (audit R3-4). They
		// move only once the new file is ready, with the first new file.
		var replace []string
		for _, old := range im.oldFiles(ctx, ef.eps) {
			if goneOld[old.ID] {
				continue
			}
			holders, _ := im.DB.Q.ListEpisodesByFile(ctx, &old.ID)
			still := false
			for _, h := range holders {
				if !replacing[h.ID] {
					still = true
				}
			}
			if still {
				continue
			}
			goneOld[old.ID] = true
			replace = append(replace, filepath.FromSlash(old.Path))
			replace = append(replace, oldSidecars(filepath.FromSlash(old.Path))...)
			p.replaced = append(p.replaced, old)
		}
		// A renumbered episode keeps its file under its old name (item 150):
		// this episode, now on that number, may be named the same. That file
		// is this import's to replace only when every episode it holds is in
		// the import (a season pack replacing the renumbered one too).
		theirs := func(id int64) bool {
			if goneOld[id] {
				return true
			}
			holders, err := im.DB.Q.ListEpisodesByFile(ctx, &id)
			if err != nil || len(holders) == 0 {
				return false
			}
			for _, h := range holders {
				if !replacing[h.ID] {
					return false
				}
			}
			return true
		}
		if b := im.nameTaken(ctx, dest, theirs, im.episodesOf(ctx), seriesNameHint(mm)); b != nil {
			stop = b
			break
		}
		// That old file at the destination goes with this file, now, and is
		// gone for the rest of the import (item 182.2): left for its own
		// episode's step (E05, holding S01E04.mkv after a renumbering), it was
		// this new E04 file by then, and went to the bin with its subtitles.
		if mf, err := im.DB.Q.GetMediaFileByPath(ctx, filepath.ToSlash(dest)); err == nil && !goneOld[mf.ID] && theirs(mf.ID) {
			goneOld[mf.ID] = true
			replace = append(replace, oldSidecars(dest)...)
			p.replaced = append(p.replaced, mf)
		}
		if !o.DeleteOld {
			if b := im.binProblem(ctx, d, &mm, folder, append(replace, dest)...); b != nil {
				stop = b
				break
			}
		}
		m.file(ef.video.Name, i+1)
		st, err := im.stage(ef.video.Name, dest, d.Protocol, mm, m.copied)
		if err != nil {
			stop = transferBlocked(err)
			break
		}
		recycled, err := im.commit(st, dest, folder, replace, mm, o.DeleteOld)
		if err != nil {
			var b *Blocked
			if !errors.As(err, &b) {
				b = transferBlocked(err)
			}
			stop = b
			break
		}
		p.recycled = recycled
		p.method = st.method
		m.placed(ef.video.Size, st.method)
		im.applyPermissions(mm, dest, filepath.Dir(dest))
		// A download of this one episode brings its extras; a pack (even
		// with one episode taken from it) only the files named after the
		// episode, not the other episodes' subtitles (audit R3-1).
		if mm.ImportExtras && len(todo) == 1 && len(main) == 1 {
			p.extras = im.importExtras(src, ef.video.Name, dest, d.Protocol, mm)
		} else if mm.ImportExtras {
			p.extras = im.importSidecars(ef.video.Name, dest, d.Protocol, mm)
		}
		done = append(done, p)
	}

	now := im.Clock.Now().UnixMilli()
	var labels []string
	var newFiles []int64
	known := map[int64]*mediainfo.Facts{}
	// record writes the placed episodes' file records, links and history.
	record := func(qtx *dbgen.Queries) error {
		for _, p := range done {
			for _, old := range p.replaced {
				if err := qtx.DeleteMediaFile(ctx, old.ID); err != nil {
					return fmt.Errorf("remove old file record: %w", err)
				}
			}
			if existing, err := qtx.GetMediaFileByPath(ctx, filepath.ToSlash(p.dest)); err == nil {
				if err := qtx.DeleteMediaFile(ctx, existing.ID); err != nil {
					return fmt.Errorf("remove the file record at the destination: %w", err)
				}
			}
			// Checked, not assumed (as for films): a placed file gone before
			// its record crashed the import.
			st, err := os.Stat(p.dest)
			if err != nil {
				return fmt.Errorf("check placed file: %w", err)
			}
			langs, _ := json.Marshal(fileLanguages(srItem, d.Title, grabbed, p.ef.parsed.Languages))
			q := p.ef.quality
			mf, err := qtx.CreateMediaFile(ctx, dbgen.CreateMediaFileParams{
				Kind: "episode", ItemID: sr.ID, Path: filepath.ToSlash(p.dest), Size: st.Size(), QualityID: int64(q.Quality.ID),
				RevisionVersion: int64(max(q.Revision.Version, 1)), RevisionReal: int64(q.Revision.Real), IsRepack: b2i(q.Revision.IsRepack),
				CfScore: int64(p.ef.score), ReleaseGroup: releaseGroup(grabbed, p.ef.parsed), SceneName: d.Title, LanguagesJson: string(langs),
				MediainfoJson: "{}", DateAdded: now,
			})
			if err != nil {
				return fmt.Errorf("record imported file: %w", err)
			}
			newFiles = append(newFiles, mf.ID)
			if err := fitRecords(ctx, qtx, mf.ID, "episode", p.ef.eps[0].ID, p.ef.keep, p.ef.over, now); err != nil {
				return err
			}
			if p.ef.read != nil {
				known[mf.ID] = p.ef.read
			}
			event := "imported"
			if len(p.replaced) > 0 || hadFile(p.ef.eps) {
				event = "upgraded"
			}
			for _, e := range p.ef.eps {
				if err := qtx.SetEpisodeFile(ctx, dbgen.SetEpisodeFileParams{ID: e.ID, FileID: &mf.ID}); err != nil {
					return fmt.Errorf("link file to episode: %w", err)
				}
				data, _ := json.Marshal(map[string]any{
					"path": filepath.ToSlash(p.dest), "method": p.method, "size": st.Size(), "score": p.ef.score, "extras": p.extras,
					"recycled": p.recycled, "label": decision.EpisodeLabel(int(e.SeasonNumber), nil, []int{int(e.EpisodeNumber)}, false),
					"episodes": len(p.ef.eps),
				})
				if _, err := qtx.AddHistory(ctx, dbgen.AddHistoryParams{
					At: now, ItemKind: "episode", ItemID: e.ID, SeriesID: sr.ID, Event: event, SourceTitle: d.Title,
					QualityID: int64(q.Quality.ID), DataJson: string(data), DownloadID: &d.ID,
				}); err != nil {
					return fmt.Errorf("write history: %w", err)
				}
			}
			labels = append(labels, decision.EpisodeLabel(int(p.ef.eps[0].SeasonNumber), nil, episodeNums(p.ef.eps), false))
		}
		return nil
	}
	// Stopped part-way: the episodes already placed are in the library (a
	// usenet pack's are gone from the download folder), still linked to old
	// files that were recycled, so they are recorded now; unrecorded they
	// were orphaned and searched again (audit R3-3). The download isn't
	// marked imported: what's left is retried or decided in Needs you.
	if stop != nil {
		if len(done) > 0 {
			if err := im.DB.Tx(ctx, record); err != nil {
				im.Log.Error("record the episodes an interrupted import placed", "download_id", d.ID, "files", len(done), "err", err)
			} else {
				im.Log.Warn("episode import stopped part-way; the episodes it placed are recorded", "download_id", d.ID, "files", len(done), "of", len(todo))
			}
		}
		return stop
	}
	tx, err := im.DB.SQL.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	qtx := im.DB.Q.WithTx(tx)
	if err := record(qtx); err != nil {
		return err
	}
	if len(skipped) > 0 {
		data, _ := json.Marshal(map[string]any{"skipped": skipped})
		if _, err := qtx.AddHistory(ctx, dbgen.AddHistoryParams{
			At: now, ItemKind: "series", ItemID: sr.ID, SeriesID: sr.ID, Event: "ignored", SourceTitle: d.Title,
			QualityID: d.QualityID, DataJson: string(data), DownloadID: &d.ID,
		}); err != nil {
			return fmt.Errorf("write history: %w", err)
		}
	}
	if err := markImported(ctx, qtx, d.ID, now); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit import: %w", err)
	}
	// Their details are read off the import's path (v0.3.2).
	for id, read := range known {
		im.known(ctx, id, read)
	}
	im.afterFiles(ctx, newFiles...)
	im.Log.Info("episodes imported", "series_id", sr.ID, "title", sr.Title, "files", len(done), "episodes", strings.Join(labels, ", "),
		"skipped", len(skipped))
	paths := make([]string, 0, len(done))
	for _, p := range done {
		paths = append(paths, filepath.ToSlash(p.dest))
	}
	im.Bus.Publish(EventDone, events.Everyone, map[string]any{
		"downloadId": d.ID, "itemKind": "series", "itemId": sr.ID, "title": sr.Title, "episodes": labels,
		"path": filepath.ToSlash(done[0].dest), "method": done[0].method, "files": len(done), "skipped": skipped, "paths": paths,
	})
	// "Remove after import": now if the client is done with it, else once
	// seeding stops (the poller looks again).
	it, found, err := im.Downloads.ClientItem(ctx, d)
	im.Downloads.AfterImport(ctx, d, err == nil && found && it.SeedingDone)
	return nil
}

func seasonFolderName(n int64) string {
	if n == 0 {
		return "Specials"
	}
	return fmt.Sprintf("Season %02d", n)
}

func episodeNums(eps []dbgen.Episode) []int {
	out := make([]int, 0, len(eps))
	for _, e := range eps {
		out = append(out, int(e.EpisodeNumber))
	}
	return out
}

// seriesIDMatch reports whether the grab matched the series by the
// indexer's TVDB, TMDB or IMDb id, which the grab trusts over the name: the
// import's name check then doesn't block it (audit R3-6).
func seriesIDMatch(c decision.Candidate, sr dbgen.Series) bool {
	return (c.TVDbID != 0 && int64(c.TVDbID) == sr.TvdbID) || (c.TMDbID != 0 && int64(c.TMDbID) == sr.TmdbID) ||
		(c.IMDbID != "" && strings.EqualFold(c.IMDbID, sr.ImdbID))
}

func hadFile(eps []dbgen.Episode) bool {
	for _, e := range eps {
		if e.FileID != nil {
			return true
		}
	}
	return false
}

// oldFiles lists the distinct files the episodes have now.
func (im *Importer) oldFiles(ctx context.Context, eps []dbgen.Episode) []dbgen.MediaFile {
	seen := map[int64]bool{}
	var out []dbgen.MediaFile
	for _, e := range eps {
		if e.FileID == nil || seen[*e.FileID] {
			continue
		}
		seen[*e.FileID] = true
		if mf, err := im.DB.Q.GetMediaFile(ctx, *e.FileID); err == nil {
			out = append(out, mf)
		}
	}
	return out
}

// dedupeEpisodeFiles keeps one file per episode (the largest).
func dedupeEpisodeFiles(in []*episodeFile, skipped *[]string) []*episodeFile {
	sort.SliceStable(in, func(i, j int) bool { return in[i].video.Size > in[j].video.Size })
	taken := map[int64]bool{}
	var out []*episodeFile
	for _, ef := range in {
		clash := false
		for _, e := range ef.eps {
			if taken[e.ID] {
				clash = true
			}
		}
		if clash {
			*skipped = append(*skipped, fmt.Sprintf("%s (another file has the same episode)", filepath.Base(ef.video.Name)))
			continue
		}
		for _, e := range ef.eps {
			taken[e.ID] = true
		}
		out = append(out, ef)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i].eps[0], out[j].eps[0]
		if a.SeasonNumber != b.SeasonNumber {
			return a.SeasonNumber < b.SeasonNumber
		}
		return a.EpisodeNumber < b.EpisodeNumber
	})
	return out
}

// importSidecars brings subtitles named after one video of a pack.
func (im *Importer) importSidecars(video, dest, protocol string, mm settings.MediaManagement) int {
	want := map[string]bool{}
	for _, e := range strings.Split(mm.ExtraExtensions, ",") {
		if e = strings.ToLower(strings.TrimSpace(e)); e != "" {
			want["."+strings.TrimPrefix(e, ".")] = true
		}
	}
	dir := filepath.Dir(video)
	videoBase := strings.TrimSuffix(filepath.Base(video), filepath.Ext(video))
	destBase := strings.TrimSuffix(dest, filepath.Ext(dest))
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	n := 0
	for _, de := range entries {
		name := de.Name()
		ext := strings.ToLower(filepath.Ext(name))
		if de.IsDir() || !want[ext] || !strings.HasPrefix(name, videoBase) {
			continue
		}
		suffix := strings.TrimPrefix(strings.TrimSuffix(name, filepath.Ext(name)), videoBase)
		to := destBase + suffix + ext
		if _, err := os.Lstat(to); err == nil {
			continue
		}
		if err := im.transfer(filepath.Join(dir, name), to, protocolForExtra(protocol), mm); err == nil {
			n++
		}
	}
	return n
}

// Package importer turns finished downloads into library files: it finds
// the video, checks it is what was grabbed, links or copies it into place
// under the naming template, recycles the file it replaces (never
// overwriting), sets permissions and records history.
package importer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/audio"
	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/itemlock"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/mediainfo"
	"github.com/stayarrwhile/stayarrwhile/internal/naming"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
	"github.com/stayarrwhile/stayarrwhile/internal/subtitles"
)

// Events.
const (
	EventDone    = "import.done"
	EventUpgrade = "upgrade.done"
	EventBlocked = "import.blocked"
)

// Choice is a way out of a blocked import.
type Choice struct {
	// Action is blocklist_search | inspect | import_anyway | retry | remove |
	// replace_delete (import, deleting the old file instead of recycling it) |
	// settings (a link to Href).
	Action  string `json:"action"`
	Label   string `json:"label"`
	Primary bool   `json:"primary,omitempty"`
	// Href is where a "settings" choice leads.
	Href string `json:"href,omitempty"`
	// Confirm, when set, is asked before the choice runs.
	Confirm string `json:"confirm,omitempty"`
}

// FileInfo is a file seen in a download.
type FileInfo struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	Sample bool   `json:"sample,omitempty"`
}

// Blocked describes an import that needs a person (the "Needs you" card).
type Blocked struct {
	Code    string     `json:"code"` // sample_only | no_video | name_mismatch | not_upgrade | disk_full | path_missing | recycle_failed | transfer_failed | name_taken
	Title   string     `json:"title"`
	Detail  string     `json:"detail"`
	Files   []FileInfo `json:"files,omitempty"`
	Choices []Choice   `json:"choices"`
	At      int64      `json:"at"`
	// Match compares files and tracks for a doubtful album import (phase 8).
	Match *AlbumMatch `json:"match,omitempty"`
}

func (b *Blocked) Error() string { return b.Title + ": " + b.Detail }

// Importer imports finished downloads.
type Importer struct {
	DB       *db.DB
	Clock    clock.Clock
	Settings *settings.Store
	Films    *library.Films
	Series   *library.Series
	Music    *library.Music // phase 8
	Profiles *library.Profiles
	// Audio reads music files' tags and streams (nil = the native reader).
	Audio audio.Reader
	// Probe reads a video's streams (ffprobe), for its audio's languages
	// before it is placed (item 174); nil skips that check. KnownFacts is
	// told what it read, once the file is placed and recorded.
	Probe      func(ctx context.Context, path string) (mediainfo.Facts, error)
	KnownFacts func(ctx context.Context, mediaFileID int64, facts mediainfo.Facts)
	Downloads  *downloads.Service
	Bus        *events.Bus
	Log        *slog.Logger

	// Link hardlinks (tests replace it to simulate cross-device errors).
	Link func(oldname, newname string) error
	// Rename moves within a filesystem.
	Rename func(oldpath, newpath string) error
	// Copy copies and verifies a file, reporting the bytes written so far.
	Copy func(src, dst string, progress func(int64)) error
	// AfterFiles is told the film and episode files an import has just
	// recorded (media file ids), once it has committed. It must not block:
	// reading their details is queued, off the import's path (v0.3.2).
	AfterFiles func(ctx context.Context, mediaFileIDs []int64)
	// FreeSpace reports free bytes for the filesystem holding path.
	FreeSpace func(path string) (int64, error)

	// v0.4.0, the autopilot (F13). All optional.
	//
	// AfterBlocked is told each import that was held up, once recorded, so
	// a cause it knows can be retried by itself.
	AfterBlocked func(ctx context.Context, d dbgen.Download, b *Blocked)
	// AfterImported is told each download that was imported.
	AfterImported func(ctx context.Context, d dbgen.Download)
	// RecycleFallback names a safe recycle bin to use when the one set in
	// Media management can't be created (bin, for the title folder being
	// replaced), or "" to hold the import up as before.
	RecycleFallback func(ctx context.Context, d dbgen.Download, bin, folder string, err error) string

	// active counts the imports placing files now.
	active atomic.Int32
	// staging holds the staged files of the imports placing files now.
	staging liveStaged
	// Items makes imports for one film, series or album take turns, with
	// searches and moves too when the app gives them one (item 157 D-9).
	// nil: the importer's own.
	Items *itemlock.Locks
	own   itemlock.Locks
}

func (im *Importer) items() *itemlock.Locks {
	if im.Items != nil {
		return im.Items
	}
	return &im.own
}

// Active reports whether an import is placing files now. "Read file
// details" waits while one is, so it doesn't compete for the disk (v0.3.2).
func (im *Importer) Active() bool { return im.active.Load() > 0 }

func (im *Importer) afterFiles(ctx context.Context, ids ...int64) {
	if im.AfterFiles != nil && len(ids) > 0 {
		im.AfterFiles(context.WithoutCancel(ctx), ids)
	}
}

// Options for one import.
type Options struct {
	// Force skips the name and upgrade checks (a person said "import anyway").
	Force bool
	// DeleteOld deletes the files being replaced instead of recycling them
	// (a person chose "Replace without keeping the old file").
	DeleteOld bool
}

func (im *Importer) defaults() {
	if im.Link == nil {
		im.Link = os.Link
	}
	if im.Rename == nil {
		im.Rename = os.Rename
	}
	if im.Copy == nil {
		im.Copy = copyVerified
	}
}

// Import imports download id. A *Blocked error means it needs a person;
// the download is marked "blocked" with the choices.
func (im *Importer) Import(ctx context.Context, id int64, o Options) error {
	im.defaults()
	d, err := im.DB.Q.GetDownload(ctx, id)
	if err != nil {
		return fmt.Errorf("load download %d: %w", id, err)
	}
	if d.Status == "imported" {
		return nil
	}
	if d.ItemKind != "film" && d.ItemKind != "series" && d.ItemKind != "album" {
		return fmt.Errorf("download %d is for %s, which StayArrwhile doesn't import", id, d.ItemKind)
	}
	// Ask the client where the files are now: it may have moved them since
	// the download finished or was blocked (field notes item 13).
	d, ready := im.Downloads.Refresh(ctx, d)
	if !ready {
		return nil // back in the queue; the poller imports it when the client is done
	}
	now := im.Clock.Now().UnixMilli()
	// Claim it: only one import job, and not one a person removed meanwhile
	// (field notes item 28).
	if ok, err := im.Downloads.ClaimImport(ctx, d); err != nil {
		return err
	} else if !ok {
		im.Log.Info("download changed before the import could start; leaving it", "download_id", d.ID)
		return nil
	}
	im.active.Add(1)
	err = im.run(ctx, d, o)
	im.active.Add(-1)
	// The outcome is recorded even when the job was cancelled, so a
	// download is never left "importing" with nothing importing it. Each
	// write applies only if the download is still importing: a person may
	// have removed it while the files were being placed, and that stands
	// (v0.2.3, hardening D4).
	bg := context.WithoutCancel(ctx)
	var b *Blocked
	switch {
	case errors.As(err, &b):
		b.At = now
		withExits(b)
		bj, _ := json.Marshal(b)
		still, err := im.Downloads.ImportOutcome(bg, d.ID, "blocked", b.Title, string(bj))
		if err != nil {
			return fmt.Errorf("mark import blocked: %w", err)
		}
		if !still {
			im.Log.Info("import blocked, but the download changed meanwhile; leaving it", "download_id", d.ID, "code", b.Code)
			return nil
		}
		data, _ := json.Marshal(b)
		for _, h := range im.Downloads.Targets(bg, d.ItemKind, d.ItemID, downloads.DownloadEpisodes(d)) {
			_, _ = im.DB.Q.AddHistory(bg, dbgen.AddHistoryParams{
				At: now, ItemKind: h.Kind, ItemID: h.ID, SeriesID: h.SeriesID, ArtistID: h.ArtistID, Event: "blocked", SourceTitle: d.Title, QualityID: d.QualityID,
				DataJson: string(data), DownloadID: &d.ID,
			})
		}
		im.Log.Warn("import blocked", "download_id", d.ID, "title", d.Title, "code", b.Code, "detail", b.Detail)
		im.Bus.Publish(EventBlocked, events.Admins, map[string]any{"downloadId": d.ID, "title": d.Title, "blocked": b})
		if im.AfterBlocked != nil {
			im.AfterBlocked(bg, d, b)
		}
		return nil
	case err != nil:
		if _, werr := im.Downloads.ImportOutcome(bg, d.ID, "completed", err.Error(), ""); werr != nil {
			im.Log.Warn("record failed import", "download_id", d.ID, "err", werr)
		}
		return err
	}
	if im.AfterImported != nil {
		im.AfterImported(bg, d)
	}
	return nil
}

// withExits gives every Needs you card a way out (item 113): Remove
// download, and for a download whose files can't be had (gone from the
// client and the folder, a transfer that failed) Remove and search again,
// which blocklists that release. A blocked download offered only Try again
// and Inspect, and held every release of its title for good.
func withExits(b *Blocked) {
	has := func(a string) bool {
		for _, c := range b.Choices {
			if c.Action == a {
				return true
			}
		}
		return false
	}
	if (b.Code == "path_missing" || b.Code == "transfer_failed") && !has("blocklist_search") {
		b.Choices = append(b.Choices, Choice{Action: "blocklist_search", Label: "Remove and search again"})
	}
	if !has("remove") {
		b.Choices = append(b.Choices, Choice{Action: "remove", Label: "Remove download"})
	}
}

// folderMissing is the card for a download whose folder StayArrwhile can't
// see. When the client no longer lists the download either, its files are
// gone, and a remote path mapping won't bring them back (item 113).
func (im *Importer) folderMissing(ctx context.Context, d dbgen.Download, src string) *Blocked {
	b := &Blocked{Code: "path_missing", Title: "Download folder not found",
		Detail:  fmt.Sprintf("StayArrwhile can't see %s. If the client runs elsewhere, add a remote path mapping.", src),
		Choices: []Choice{{Action: "retry", Label: "Try again", Primary: true}, {Action: "inspect", Label: "Inspect"}}}
	if im.Downloads == nil {
		return b
	}
	if _, found, err := im.Downloads.ClientItem(ctx, d); err == nil && !found {
		b.Title = "Download gone from the client"
		b.Detail = fmt.Sprintf("The client no longer has this download, and StayArrwhile can't find its files at %s. Remove it, or remove it and search again.", src)
		b.Choices = []Choice{{Action: "blocklist_search", Label: "Remove and search again", Primary: true}, {Action: "remove", Label: "Remove download"}}
	}
	return b
}

// run places one claimed download's files. A crash inside becomes an
// error, so the download goes back to completed instead of staying
// "importing" for good.
func (im *Importer) run(ctx context.Context, d dbgen.Download, o Options) (err error) {
	defer func() {
		if r := recover(); r != nil {
			im.Log.Error("import crashed", "download_id", d.ID, "panic", fmt.Sprint(r), "stack", string(debug.Stack()))
			err = fmt.Errorf("the import crashed: %v", r)
		}
	}()
	// One import at a time per film, series or album. Each reads the file it
	// would replace and judges the upgrade before it places and records its
	// own, so two at once both read "no file", neither replaced the other,
	// and the last to commit won whatever its quality, the other file left
	// unlinked in the folder (audit R2-7). Taking turns, the second sees the
	// first's file. A series' downloads carry the series id.
	defer im.items().Lock(d.ItemKind, d.ItemID)()
	switch d.ItemKind {
	case "series":
		return im.importSeries(ctx, d, o)
	case "album":
		return im.importAlbum(ctx, d, o)
	default:
		return im.importFilm(ctx, d, o)
	}
}

var sampleName = parser.SampleRe()

func (im *Importer) videoFiles(root string, sampleBytes int64) (vids []FileInfo, all []FileInfo, err error) {
	st, err := os.Stat(root)
	if err != nil {
		return nil, nil, err
	}
	add := func(p string, size int64) {
		ext := strings.ToLower(filepath.Ext(p))
		fi := FileInfo{Name: p, Size: size}
		if parser.IsVideoExtension(ext) && ext != ".nfo" {
			base := filepath.Base(p)
			fi.Sample = sampleName.MatchString(strings.TrimSuffix(base, filepath.Ext(base))) ||
				strings.EqualFold(filepath.Base(filepath.Dir(p)), "sample") || (sampleBytes > 0 && size < sampleBytes)
			vids = append(vids, fi)
		}
		all = append(all, fi)
	}
	if !st.IsDir() {
		add(root, st.Size())
		return vids, all, nil
	}
	err = filepath.WalkDir(root, func(p string, de fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if de.IsDir() {
			return nil
		}
		info, err := de.Info()
		if err != nil {
			return err
		}
		add(p, info.Size())
		return nil
	})
	return vids, all, err
}

func rel(root, p string) string {
	if r, err := filepath.Rel(root, p); err == nil && r != "." {
		return filepath.ToSlash(r)
	}
	return filepath.Base(p)
}

func (im *Importer) importFilm(ctx context.Context, d dbgen.Download, o Options) error {
	film, err := im.Films.Get(ctx, d.ItemID)
	if err != nil {
		return &Blocked{Code: "path_missing", Title: "Film no longer in the library", Detail: "The film this download was for has been removed.",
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
	if film.Runtime > 0 && film.Runtime < 30 {
		sampleBytes /= 3 // short films have small files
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
		if !v.Sample {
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
			Detail: fmt.Sprintf("The only video is %s, a %s sample. The full film isn't in this download.",
				filepath.Base(biggest.Name), decision.FormatBytes(biggest.Size)),
			Files:   files,
			Choices: []Choice{{Action: "blocklist_search", Label: "Block and search again", Primary: true}, {Action: "inspect", Label: "Inspect files"}}}
	}
	sort.Slice(main, func(i, j int) bool { return main[i].Size > main[j].Size })
	video := main[0]

	// Re-parse: the file name, or the release title when the file name is
	// obfuscated.
	fileTitle := strings.TrimSuffix(filepath.Base(video.Name), filepath.Ext(video.Name))
	parsed := parser.ParseFilm(fileTitle)
	if parsed.Title == "" || parser.CleanTitle(parsed.Title) != film.CleanTitle && !matchesAlt(film, parsed.Title) {
		parsed = parser.ParseFilm(d.Title)
	}
	item, err := im.Films.Item(ctx, film)
	if err != nil {
		return err
	}
	var grabbed decision.Decision
	_ = json.Unmarshal([]byte(d.ReleaseJson), &grabbed)
	// A release the grab matched by the indexer's TMDB or IMDb id is this
	// film whatever its name says, as the grab judged it (a festival year,
	// a title TMDB doesn't list); the name check blocked it (audit R3-6).
	c := grabbed.Candidate
	idMatch := (c.TMDbID != 0 && int64(c.TMDbID) == film.TmdbID) || (c.IMDbID != "" && strings.EqualFold(c.IMDbID, film.ImdbID))
	if !o.Force && !idMatch {
		ok := parser.CleanTitle(parsed.Title) == film.CleanTitle || matchesAlt(film, parsed.Title)
		if ok && parsed.Year != 0 && film.Year != 0 && int64(parsed.Year) != film.Year {
			ok = false
		}
		if !ok {
			return &Blocked{Code: "name_mismatch", Title: "Import blocked: doesn't look like this film",
				Detail: fmt.Sprintf("%s reads as %q (%d), not %s (%d).", filepath.Base(video.Name), parsed.Title, parsed.Year, film.Title, film.Year),
				Files:  files,
				Choices: []Choice{{Action: "import_anyway", Label: "Import anyway", Primary: true}, {Action: "blocklist_search", Label: "Block and search again"},
					{Action: "inspect", Label: "Inspect files"}}}
		}
		// Neither the file nor the release names a year: the same question
		// a grab asks, for one grabbed before it was asked (item 149). One
		// the owner grabbed with Override, though it couldn't tell which
		// film, is the film they chose it for: asked and answered.
		if parsed.Year == 0 && parser.ParseFilm(d.Title).Year == 0 && !grabbed.Has(decision.CodeAmbiguousItem) {
			if why := decision.YearlessAmbiguity(item, parsed.Title); why != "" {
				return &Blocked{Code: "name_mismatch", Title: "Import blocked: can't tell which film this is",
					Detail: fmt.Sprintf("%s. If it's %s (%d), import it anyway.", why, film.Title, film.Year),
					Files:  files,
					Choices: []Choice{{Action: "import_anyway", Label: "Import anyway", Primary: true}, {Action: "blocklist_search", Label: "Block and search again"},
						{Action: "inspect", Label: "Inspect files"}}}
			}
		}
	}

	// Quality comes from the grabbed release when the file name says less,
	// or only guesses its source (audit R1-4, Q-2).
	q := parsed.Quality
	if fromFile := parser.ParseQuality(filepath.Base(video.Name)); fromFile.Named() {
		q = fromFile
	}
	q = parser.FileQuality(q, grabbedQuality(grabbed))
	dctx, err := im.Profiles.ItemContext(ctx, film.ProfileID, "film", film.ID, "auto")
	if err != nil {
		return err
	}
	score := int(d.CfScore)
	if grabbed.Candidate.Title == "" {
		_, score = decision.ScoreFormats(dctx.Formats, dctx.Profile, decision.FormatInput{Title: d.Title, Parsed: parsed, Quality: q.Quality,
			Languages: decision.ResolveLanguages(parsed.Languages, film.OriginalLanguage), OriginalLanguage: film.OriginalLanguage, Size: video.Size})
	}
	if item.Existing != nil && !o.Force {
		rank, _ := dctx.Profile.Rank(q.Quality.ID)
		if !decision.IsUpgrade(dctx.Profile, item.Existing, rank, score, q.Revision, dctx.Settings.PropersAndRepacks) {
			have, _ := quality.ByID(item.Existing.QualityID)
			return &Blocked{Code: "not_upgrade", Title: "Import blocked: not an upgrade any more",
				Detail:  fmt.Sprintf("You now have %s (score %d); this is %s (score %d).", have.Name, item.Existing.CFScore, q.Quality.Name, score),
				Files:   files,
				Choices: []Choice{{Action: "remove", Label: "Remove download", Primary: true}, {Action: "import_anyway", Label: "Replace anyway"}}}
		}
	}
	read, held := im.audioCheck(ctx, dctx.Profile, item, video.Name, d.Title, o.Force)
	if held != nil {
		held.Files = files
		return held
	}

	// Free-space floor.
	floor := int64(mm.FreeSpaceFloorGB) << 30
	if im.FreeSpace != nil && floor > 0 {
		probe := filepath.Dir(filepath.FromSlash(film.Path))
		if free, err := im.FreeSpace(probe); err == nil && free-video.Size < floor {
			return &Blocked{Code: "disk_full", Title: "Import paused: disk nearly full",
				Detail: fmt.Sprintf("Importing %s would leave %s free on %s; the floor is %s.", decision.FormatBytes(video.Size),
					decision.FormatBytes(max(free-video.Size, 0)), probe, decision.FormatBytes(floor)),
				Choices: []Choice{{Action: "retry", Label: "Try again", Primary: true}, {Action: "remove", Label: "Remove download"}}}
		}
	}

	// Destination name from the template.
	var cfNames []string
	for _, m := range grabbed.Formats {
		for _, f := range dctx.Formats {
			if f.ID == m.ID && f.IncludeWhenRenaming {
				cfNames = append(cfNames, f.Name)
			}
		}
	}
	vals := naming.FilmValues(naming.Film{
		Title: film.Title, Year: int(film.Year), Quality: q.Quality.Name, Proper: q.Revision.Version > 1,
		Edition: parsed.Edition, ReleaseGroup: parsed.ReleaseGroup, VideoCodec: parsed.VideoCodec, AudioCodec: parsed.AudioCodec,
		HDR: strings.Join(parsed.HDR, " "), Formats: cfNames, IMDbID: film.ImdbID, TMDbID: int(film.TmdbID),
	})
	opts := naming.PathOptions{Colon: mm.ColonReplacement, Dots: mm.FilmDots}
	ext := strings.ToLower(filepath.Ext(video.Name))
	name := fileTitle + ext
	if mm.RenameFilms {
		name = naming.FilmFile(mm.FilmPattern, vals, opts) + ext
	}
	folder := filepath.FromSlash(film.Path)
	dest := filepath.Join(folder, name)
	if err := os.MkdirAll(folder, im.folderMode(mm)); err != nil {
		return &Blocked{Code: "transfer_failed", Title: "Can't create the film folder", Detail: err.Error(),
			Choices: []Choice{{Action: "retry", Label: "Try again", Primary: true}}}
	}

	// The file being replaced, with its subtitles (they fit the old release,
	// not this one), goes to the recycle bin, but only once the new file is
	// ready beside it, so the film is never missing during a long copy.
	var oldFile *dbgen.MediaFile
	if film.FileID != nil {
		if mf, err := im.DB.Q.GetMediaFile(ctx, *film.FileID); err == nil {
			oldFile = &mf
		}
	}
	var replace []string
	if oldFile != nil {
		replace = append(replace, filepath.FromSlash(oldFile.Path))
		replace = append(replace, oldSidecars(filepath.FromSlash(oldFile.Path))...)
	}
	if b := im.nameTaken(ctx, dest, func(id int64) bool { return oldFile != nil && id == oldFile.ID }, nil,
		"Change the film pattern in Settings · Files and naming so the names differ, then try again."); b != nil {
		return b
	}
	if !o.DeleteOld {
		if b := im.binProblem(ctx, d, &mm, folder, append(replace, dest)...); b != nil {
			return b
		}
	}
	// Files are about to move, and a move can't stop halfway: from here the
	// import runs to the end and is recorded even when its job is cancelled
	// (Shutdown, Restart), so the library never holds files it doesn't know
	// about (audit R3-2). A job already cancelled places nothing.
	if err := ctx.Err(); err != nil {
		return err
	}
	ctx = context.WithoutCancel(ctx)
	m := im.meter(ctx, d, video.Size, 1)
	defer m.end()
	m.file(video.Name, 1)
	st, err := im.stage(video.Name, dest, d.Protocol, mm, m.copied)
	if err != nil {
		return transferBlocked(err)
	}
	recycled, err := im.commit(st, dest, folder, replace, mm, o.DeleteOld)
	if err != nil {
		var b *Blocked
		if errors.As(err, &b) {
			return b
		}
		return transferBlocked(err)
	}
	method := st.method
	m.placed(video.Size, method)
	im.applyPermissions(mm, dest, folder)
	extras := 0
	if mm.ImportExtras {
		extras = im.importExtras(src, video.Name, dest, d.Protocol, mm)
	}

	langs, _ := json.Marshal(parsed.Languages)
	tx, err := im.DB.SQL.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	qtx := im.DB.Q.WithTx(tx)
	if oldFile != nil {
		if err := qtx.DeleteMediaFile(ctx, oldFile.ID); err != nil {
			return fmt.Errorf("remove old file record: %w", err)
		}
	}
	if existing, err := qtx.GetMediaFileByPath(ctx, filepath.ToSlash(dest)); err == nil {
		if err := qtx.DeleteMediaFile(ctx, existing.ID); err != nil {
			return fmt.Errorf("remove the file record at the destination: %w", err)
		}
	}
	// The placed file is checked, not assumed: a placed file gone before
	// its record (a pack's later step recycled one, item 182.2) crashed the
	// import, which was then retried every 30 seconds for good.
	fi, err := os.Stat(dest)
	if err != nil {
		return fmt.Errorf("check placed file: %w", err)
	}
	mf, err := qtx.CreateMediaFile(ctx, dbgen.CreateMediaFileParams{
		Kind: "film", ItemID: film.ID, Path: filepath.ToSlash(dest), Size: fi.Size(), QualityID: int64(q.Quality.ID),
		RevisionVersion: int64(q.Revision.Version), RevisionReal: int64(q.Revision.Real), IsRepack: b2i(q.Revision.IsRepack),
		CfScore: int64(score), ReleaseGroup: parsed.ReleaseGroup, SceneName: d.Title, Edition: parsed.Edition,
		LanguagesJson: string(langs), MediainfoJson: "{}", DateAdded: im.Clock.Now().UnixMilli(),
	})
	if err != nil {
		return fmt.Errorf("record imported file: %w", err)
	}
	if err := qtx.SetFilmFile(ctx, dbgen.SetFilmFileParams{ID: film.ID, FileID: &mf.ID}); err != nil {
		return fmt.Errorf("link file to film: %w", err)
	}
	event := "imported"
	if oldFile != nil {
		event = "upgraded"
	}
	data, _ := json.Marshal(map[string]any{
		"path": filepath.ToSlash(dest), "method": method, "size": fi.Size(), "score": score, "extras": extras,
		"recycled": recycled, "replaced": oldPath(oldFile),
	})
	if _, err := qtx.AddHistory(ctx, dbgen.AddHistoryParams{
		At: im.Clock.Now().UnixMilli(), ItemKind: "film", ItemID: film.ID, Event: event, SourceTitle: d.Title,
		QualityID: int64(q.Quality.ID), DataJson: string(data), DownloadID: &d.ID,
	}); err != nil {
		return fmt.Errorf("write history: %w", err)
	}
	if err := markImported(ctx, qtx, d.ID, im.Clock.Now().UnixMilli()); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit import: %w", err)
	}
	// Its details are read off the import's path; a missing or failing
	// ffprobe changes nothing here (v0.3.2).
	im.known(ctx, mf.ID, read)
	im.afterFiles(ctx, mf.ID)
	im.Log.Info("film imported", "film_id", film.ID, "title", film.Title, "path", filepath.ToSlash(dest), "method", method,
		"quality", q.Quality.Name, "upgrade", oldFile != nil)
	ev := EventDone
	if oldFile != nil {
		ev = EventUpgrade
	}
	im.Bus.Publish(ev, events.Everyone, map[string]any{
		"downloadId": d.ID, "itemKind": "film", "itemId": film.ID, "title": film.Title, "quality": q.Quality.Name,
		"path": filepath.ToSlash(dest), "method": method,
	})
	// "Remove after import": now if the client is done with it, else once
	// seeding stops (the poller looks again).
	it, found, err := im.Downloads.ClientItem(ctx, d)
	im.Downloads.AfterImport(ctx, d, err == nil && found && it.SeedingDone)
	return nil
}

// oldSidecars lists the subtitle files named after a library file being
// replaced ("Film (2024) [WEBDL-1080p].en.srt").
func oldSidecars(video string) []string {
	cars, err := subtitles.ScanSidecars(video)
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(cars))
	for _, c := range cars {
		out = append(out, c.Path)
		// A VobSub subtitle is an .idx and a .sub; the scan names only the
		// .idx, and the .sub left behind was paired with the new release's
		// .idx (audit R3-8).
		if strings.EqualFold(filepath.Ext(c.Path), ".idx") {
			sub := strings.TrimSuffix(c.Path, filepath.Ext(c.Path)) + ".sub"
			if _, err := os.Lstat(sub); err == nil {
				out = append(out, sub)
			}
		}
	}
	return out
}

func oldPath(mf *dbgen.MediaFile) string {
	if mf == nil {
		return ""
	}
	return mf.Path
}

func matchesAlt(film dbgen.Film, title string) bool {
	var alts []string
	_ = json.Unmarshal([]byte(film.AltTitlesJson), &alts)
	ct := parser.CleanTitle(title)
	for _, a := range alts {
		if parser.CleanTitle(a) == ct {
			return true
		}
	}
	return false
}

// transfer places src at dest atomically (extras: subtitles, artwork). The
// destination must be free.
func (im *Importer) transfer(src, dest, protocol string, mm settings.MediaManagement) error {
	st, err := im.stage(src, dest, protocol, mm, nil)
	if err != nil {
		return err
	}
	_, err = im.commit(st, dest, "", nil, mm, false)
	return err
}

// staged is a file linked, moved or copied next to its destination under
// a temporary name, not yet in place.
type staged struct {
	src, tmp, method string
}

// partialSuffix ends a staged file's name. It has no leading dot: some NAS
// shares hide or refuse dot-files (field notes item 12), and media servers
// skip the unknown extension.
const partialSuffix = ".partial"

// tmpName is "<dest name>.stayarr-<token>.partial" next to dest, or a short
// name when that would be too long for the filesystem.
func tmpName(dest string) string {
	token := strconv.FormatInt(time.Now().UnixNano(), 36)
	name := filepath.Base(dest) + ".stayarr-" + token + partialSuffix
	if len(name) > 240 {
		name = "stayarr-import-" + token + partialSuffix
	}
	return filepath.Join(filepath.Dir(dest), name)
}

// isPartial reports whether a file name is one of the importer's staged
// files (v0.1.2 used ".stayarr-import-<token><ext>").
func isPartial(name string) bool {
	return (strings.HasSuffix(name, partialSuffix) && (strings.Contains(name, ".stayarr-") || strings.HasPrefix(name, "stayarr-import-"))) ||
		strings.HasPrefix(name, ".stayarr-import-")
}

// cleanPartials removes staged files an interrupted import left in dir:
// only the importer's own names, never one an import is working on now,
// and only once nothing has written to them for an hour (a copy in
// progress keeps its file fresh).
func (im *Importer) cleanPartials(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-time.Hour)
	for _, e := range entries {
		if e.IsDir() || !isPartial(e.Name()) {
			continue
		}
		p := filepath.Join(dir, e.Name())
		if im.staging.has(p) {
			continue
		}
		if info, err := e.Info(); err == nil && info.ModTime().Before(cutoff) {
			if os.Remove(p) == nil { //nolint:gosec // our own staged file, by name
				im.Log.Info("removed a staged file left by an interrupted import", "path", filepath.ToSlash(p))
			}
		}
	}
}

// stage puts src next to dest under a temporary name. Torrents are
// hardlinked when allowed (they keep seeding from the same bytes) and
// copied otherwise; usenet downloads are moved. A cross-device link or
// move falls back to a verified copy. progress, when set, hears the bytes
// copied so far.
func (im *Importer) stage(src, dest, protocol string, mm settings.MediaManagement, progress func(int64)) (_ *staged, err error) {
	im.cleanPartials(filepath.Dir(dest))
	st := &staged{src: src, tmp: tmpName(dest), method: "copy"}
	// Live until commit puts it in place or abort undoes it.
	im.staging.add(st.tmp)
	defer func() {
		if err != nil {
			im.staging.done(st.tmp)
		}
	}()
	copyTo := func() error {
		if err := im.Copy(src, st.tmp, progress); err != nil {
			_ = os.Remove(st.tmp)
			if vanished(src) {
				return errVanished
			}
			return err
		}
		return nil
	}
	switch {
	case protocol == "torrent" && mm.Hardlinks:
		if err := im.Link(src, st.tmp); err == nil {
			st.method = "hardlink"
		} else if vanished(src) {
			return nil, errVanished
		} else {
			im.Log.Info("hardlink not possible, copying instead", "from", src, "reason", err)
			if err := copyTo(); err != nil {
				return nil, err
			}
		}
	case protocol == "usenet":
		if err := im.Rename(src, st.tmp); err == nil {
			st.method = "move"
		} else if vanished(src) {
			return nil, errVanished
		} else {
			im.Log.Info("move across filesystems, copying instead", "from", src, "reason", err)
			if err := copyTo(); err != nil {
				return nil, err
			}
			st.method = "copy+delete"
		}
	default:
		if err := copyTo(); err != nil {
			return nil, err
		}
	}
	return st, nil
}

// errVanished says a download's file went while it was being imported
// (item 113: the client's share limit removed it): not "hardlink not
// possible, copying instead", then a copy that fails the same way.
var errVanished = errors.New("the file disappeared from the download folder while it was being imported")

func vanished(src string) bool {
	_, err := os.Stat(src)
	return errors.Is(err, os.ErrNotExist)
}

// abort undoes a stage: a moved usenet file goes back where it was; a link
// or copy is removed. The download itself is never deleted here. A move
// that can't go back is the only copy, so it is renamed off the staged
// name, which cleanPartials would take after an hour (audit R3-9).
func (im *Importer) abort(st *staged) {
	defer im.staging.done(st.tmp)
	if st.method == "move" {
		if err := im.Rename(st.tmp, st.src); err != nil {
			kept := strings.TrimSuffix(st.tmp, partialSuffix)
			if rerr := im.Rename(st.tmp, kept); rerr != nil {
				kept = st.tmp
			}
			im.Log.Error("couldn't put a moved download back; it is kept beside the library file", "kept", filepath.ToSlash(kept),
				"download", filepath.ToSlash(st.src), "err", err)
		}
		return
	}
	_ = os.Remove(st.tmp)
}

// commit moves aside what dest replaces (old library files and their
// sidecars, and anything already at dest), then renames the staged file
// into place. Old files go to the recycle bin, or, when deleteOld (a person
// chose "Replace without keeping the old file"), are deleted once the new
// file is in place. If anything fails, the old files are put back and the
// stage is undone, so the library keeps the title. It returns where the
// old files went.
func (im *Importer) commit(st *staged, dest, folder string, replace []string, mm settings.MediaManagement, deleteOld bool) ([]string, error) {
	type aside struct{ from, to string }
	var moved []aside
	putBack := func() {
		for i := len(moved) - 1; i >= 0; i-- {
			m := moved[i]
			if err := im.Rename(m.to, m.from); err != nil {
				if cerr := copyVerified(m.to, m.from, nil); cerr != nil {
					im.Log.Error("couldn't put an old file back", "file", filepath.ToSlash(m.from), "kept", filepath.ToSlash(m.to), "err", cerr)
					continue
				}
				_ = os.Remove(m.to)
			}
		}
	}
	fail := func(err error) ([]string, error) {
		putBack()
		im.abort(st)
		return nil, err
	}
	seen := map[string]bool{}
	recycled := []string{}
	for _, p := range append(append([]string{}, replace...), dest) {
		if seen[p] {
			continue
		}
		seen[p] = true
		if _, err := os.Lstat(p); err != nil {
			continue // nothing there
		}
		if deleteOld {
			// Renamed aside in its own folder (so it can be put back), and
			// deleted for good once the new file is in place.
			to := p + ".stayarr-old-" + strconv.FormatInt(time.Now().UnixNano(), 36)
			if err := im.Rename(p, to); err != nil {
				return fail(recycleBlocked(p, err, false))
			}
			moved = append(moved, aside{p, to})
			continue
		}
		to, err := im.recycle(mm, folder, p)
		if err != nil {
			return fail(recycleBlocked(p, err, true))
		}
		moved = append(moved, aside{p, filepath.FromSlash(to)})
		recycled = append(recycled, to)
	}
	if _, err := os.Lstat(dest); err == nil {
		return fail(fmt.Errorf("%s appeared while importing; not overwriting it", filepath.Base(dest)))
	}
	if err := im.Rename(st.tmp, dest); err != nil {
		return fail(fmt.Errorf("move into place: %w", err))
	}
	im.staging.done(st.tmp)
	if deleteOld {
		for _, m := range moved {
			if err := os.Remove(m.to); err != nil { //nolint:gosec // the replaced file, renamed aside above
				im.Log.Warn("couldn't delete the replaced file", "path", filepath.ToSlash(m.to), "err", err)
			}
		}
		im.Log.Info("replaced without keeping the old files", "dest", filepath.ToSlash(dest), "deleted", len(moved))
	}
	if st.method == "copy+delete" {
		_ = os.Remove(st.src)
	}
	return recycled, nil
}

// binProblem checks the recycle bin can take files from folder before a
// slow copy starts: it creates the bin's folder for this item. It returns
// a "Needs you" card, or nil.
func (im *Importer) binProblem(ctx context.Context, d dbgen.Download, mm *settings.MediaManagement, folder string, olds ...string) *Blocked {
	needed := false
	for _, p := range olds {
		if _, err := os.Lstat(p); err == nil {
			needed = true
			break
		}
	}
	if !needed {
		return nil
	}
	bin := filepath.FromSlash(mm.RecycleBin)
	if bin == "" {
		return recycleBlocked(olds[0], errors.New("no recycle bin is set in Media management"), true)
	}
	err := os.MkdirAll(filepath.Join(bin, filepath.Base(folder)), 0o750)
	if err == nil {
		return nil
	}
	// v0.4.0 (F13): the autopilot may name a safe bin instead, and tells
	// the owner; this import then recycles there.
	if im.RecycleFallback != nil {
		if alt := im.RecycleFallback(ctx, d, mm.RecycleBin, folder, err); alt != "" {
			if aerr := os.MkdirAll(filepath.Join(filepath.FromSlash(alt), filepath.Base(folder)), 0o750); aerr == nil {
				im.Log.Warn("recycle bin couldn't be created; using a fallback", "download_id", d.ID, "bin", mm.RecycleBin, "fallback", alt, "err", err)
				mm.RecycleBin = alt
				return nil
			}
		}
	}
	return recycleBlocked(olds[0], fmt.Errorf("couldn't create the recycle bin %s: %w", mm.RecycleBin, err), true)
}

// meter reports an import's progress across its files.
type meter struct {
	im          *Importer
	ctx         context.Context
	id          int64
	p           downloads.ImportProgress
	base        int64
	lastReport  time.Time
	reportEvery time.Duration
}

func (im *Importer) meter(ctx context.Context, d dbgen.Download, total int64, files int) *meter {
	m := &meter{im: im, ctx: ctx, id: d.ID, p: downloads.ImportProgress{Total: total, Files: files, Method: "copy"}, reportEvery: 250 * time.Millisecond}
	im.Downloads.ReportImport(ctx, d.ID, m.p, false)
	return m
}

// file starts the next file (1-based no).
func (m *meter) file(name string, no int) {
	m.p.File, m.p.FileNo = filepath.Base(name), no
	m.base = m.p.Bytes
	m.im.Downloads.ReportImport(m.ctx, m.id, m.p, false)
}

// copied is the progress callback for one file's copy.
func (m *meter) copied(n int64) {
	m.p.Bytes = m.base + n
	if time.Since(m.lastReport) >= m.reportEvery {
		m.lastReport = time.Now()
		m.im.Downloads.ReportImport(m.ctx, m.id, m.p, false)
	}
}

// placed records a file in place (its whole size counts).
func (m *meter) placed(size int64, method string) {
	m.p.Bytes = m.base + size
	m.p.Method = method
	m.im.Downloads.ReportImport(m.ctx, m.id, m.p, false)
}

func (m *meter) end() { m.im.Downloads.ReportImport(m.ctx, m.id, m.p, true) }

// copyVerified copies src to dst, syncs it and checks the size matches.
// progress, when set, hears the bytes written so far.
func copyVerified(src, dst string, progress func(int64)) error {
	in, err := os.Open(src) //nolint:gosec // src is a download path the client reported
	if err != nil {
		return fmt.Errorf("open download: %w", err)
	}
	defer func() { _ = in.Close() }()
	st, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644) //nolint:gosec // media files must be readable by Jellyfin and Plex
	if err != nil {
		return fmt.Errorf("create file: %w", err)
	}
	var w io.Writer = out
	if progress != nil {
		w = &countingWriter{w: out, report: progress}
	}
	n, err := io.CopyBuffer(w, in, make([]byte, 1<<20))
	if serr := out.Sync(); err == nil {
		err = serr
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(dst)
		return fmt.Errorf("copy: %w", err)
	}
	got, err := os.Stat(dst)
	if err != nil || n != st.Size() || got.Size() != st.Size() {
		_ = os.Remove(dst)
		return fmt.Errorf("copy incomplete: wrote %d of %d bytes", n, st.Size())
	}
	return nil
}

// countingWriter tells report how many bytes have been written.
type countingWriter struct {
	w      io.Writer
	n      int64
	report func(int64)
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	c.report(c.n)
	return n, err
}

// recycle moves p into the recycle bin, keeping the film folder name, and
// returns where it went. Names never collide: a timestamp is added.
func (im *Importer) recycle(mm settings.MediaManagement, folder, p string) (string, error) {
	bin := filepath.FromSlash(mm.RecycleBin)
	if bin == "" {
		return "", errors.New("no recycle bin is set in Media management")
	}
	dir := filepath.Join(bin, filepath.Base(folder))
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", err
	}
	to := filepath.Join(dir, filepath.Base(p))
	if _, err := os.Lstat(to); err == nil {
		ext := filepath.Ext(to)
		to = strings.TrimSuffix(to, ext) + "." + im.Clock.Now().Format("20060102-150405") + ext
	}
	if err := im.Rename(p, to); err != nil {
		// Recycle bin on another filesystem: copy, verify, then delete.
		if cerr := copyVerified(p, to, nil); cerr != nil {
			return "", cerr
		}
		if err := os.Remove(p); err != nil {
			return "", err
		}
	}
	now := im.Clock.Now()
	_ = os.Chtimes(to, now, now) // retention counts from recycling
	return filepath.ToSlash(to), nil
}

func (im *Importer) importExtras(srcRoot, video, dest, protocol string, mm settings.MediaManagement) int {
	want := map[string]bool{}
	for _, e := range strings.Split(mm.ExtraExtensions, ",") {
		if e = strings.ToLower(strings.TrimSpace(e)); e != "" {
			want["."+strings.TrimPrefix(e, ".")] = true
		}
	}
	// A download's folder holds its extras. A single-file download has no
	// folder of its own (its siblings are other downloads), so only files
	// named after the video are its own (audit R3-1).
	dir, ownOnly := filepath.Dir(video), true
	if st, err := os.Stat(srcRoot); err == nil && st.IsDir() {
		dir, ownOnly = srcRoot, false
	}
	videoBase := strings.TrimSuffix(filepath.Base(video), filepath.Ext(video))
	destBase := strings.TrimSuffix(dest, filepath.Ext(dest))
	n := 0
	_ = filepath.WalkDir(dir, func(p string, de fs.DirEntry, err error) error {
		if err != nil || de.IsDir() {
			return nil //nolint:nilerr // best effort
		}
		ext := strings.ToLower(filepath.Ext(p))
		if !want[ext] {
			return nil
		}
		base := filepath.Base(p)
		suffix := strings.TrimSuffix(base, filepath.Ext(base))
		if ownOnly && (filepath.Dir(p) != dir || !strings.HasPrefix(suffix, videoBase)) {
			return nil
		}
		// "Film.2024.1080p.en.forced.srt" keeps ".en.forced".
		lang := ""
		if strings.HasPrefix(suffix, videoBase) {
			lang = strings.TrimPrefix(suffix, videoBase)
		} else if code, tags := parser.SubtitleLanguage(base); code != "" {
			lang = "." + strings.Join(append([]string{code}, tags...), ".")
		}
		to := destBase + lang + ext
		if _, err := os.Lstat(to); err == nil {
			return nil
		}
		if err := im.transfer(p, to, protocolForExtra(protocol), mm); err == nil {
			n++
		}
		return nil
	})
	return n
}

func protocolForExtra(p string) string {
	if p == "usenet" {
		return "usenet"
	}
	return "torrent"
}

func (im *Importer) folderMode(mm settings.MediaManagement) os.FileMode {
	if mm.SetPermissions {
		if m, err := strconv.ParseUint(mm.FolderMode, 8, 32); err == nil {
			return os.FileMode(m)
		}
	}
	return 0o755
}

func (im *Importer) applyPermissions(mm settings.MediaManagement, file, folder string) {
	if !mm.SetPermissions {
		return
	}
	if m, err := strconv.ParseUint(mm.FileMode, 8, 32); err == nil {
		if err := os.Chmod(file, os.FileMode(m)); err != nil {
			im.Log.Warn("chmod", "path", file, "err", err)
		}
	}
	if m, err := strconv.ParseUint(mm.FolderMode, 8, 32); err == nil {
		_ = os.Chmod(folder, os.FileMode(m))
	}
	if mm.Group != "" {
		if err := chownGroup(file, mm.Group); err != nil {
			im.Log.Warn("chown", "path", file, "group", mm.Group, "err", err)
		}
		_ = chownGroup(folder, mm.Group)
	}
}

// LockItem takes the lock an import holds for a film, series or album
// ("film", "series", "album"), and returns the function that ends it:
// moving a title's folder holds it so no import lands half-way (item 104).
func (im *Importer) LockItem(kind string, id int64) func() { return im.items().Lock(kind, id) }

// Recycle moves a library file to the recycle bin (deleting a film with
// its files). It never deletes outright.
func (im *Importer) Recycle(ctx context.Context, folder, p string) (string, error) {
	im.defaults()
	mm, err := im.Settings.MediaManagement(ctx)
	if err != nil {
		return "", err
	}
	if _, err := os.Lstat(p); err != nil {
		return "", err
	}
	return im.recycle(mm, folder, p)
}

// markImported ends a claimed import inside its transaction. It applies
// only if the download is still importing: when a person removed it while
// the files were being placed, the files and their rows stay (they are in
// the library now) and the download stays removed (v0.2.3, hardening D4).
func markImported(ctx context.Context, q *dbgen.Queries, id, now int64) error {
	if _, err := q.SetDownloadStatusFrom(ctx, dbgen.SetDownloadStatusFromParams{ID: id, Status: "imported", Now: now, FinishedAt: now, FromStatus: "importing"}); err != nil {
		return fmt.Errorf("mark the download imported: %w", err)
	}
	return nil
}

// grabbedQuality is the grabbed release's quality, as the decision judged
// it (Unknown when nothing was grabbed: an import by hand).
func grabbedQuality(d decision.Decision) parser.QualityResult {
	return parser.QualityResult{Quality: d.Quality, Revision: d.Revision}
}

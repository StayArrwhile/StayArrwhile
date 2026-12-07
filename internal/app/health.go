package app

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/backup"
	"github.com/stayarrwhile/stayarrwhile/internal/health"
	"github.com/stayarrwhile/stayarrwhile/internal/httpx"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
	"github.com/stayarrwhile/stayarrwhile/internal/system"
)

// The health checks on the System screen (phase 9), in the order the
// reference screen draws them: media servers, download clients, root
// folders, metadata sources, indexers (phase 5), subtitles (phase 7),
// backups and updates. Problems sort to the top.

// recycleWarnBytes is the recycle bin size that earns a warning.
const recycleWarnBytes = 100 << 30

// probed holds what the probes found last.
type probed struct {
	mu      sync.Mutex
	folders []folderState
	recycle recycleState
}

type folderState struct {
	ID       int64
	Kind     string
	Check    system.FolderCheck
	Hardlink bool
	LinkErr  string
}

type recycleState struct {
	Known bool
	Path  string
	Bytes int64
	Files int
	// Problem says why files can't be moved into the bin ("" = they can).
	Problem string
}

func (a *App) buildHealth() {
	a.Health = &health.Registry{Bus: a.Bus, Log: a.Log, Now: a.Clock.Now}
	a.probed = &probed{}
	a.Health.AddProbe(a.probeFolders)
	a.Health.AddProbe(a.probeRecycle)
	a.Health.AddProbe(a.Downloads.ProbeClients)
	a.Health.AddProbe(a.probeMediaServers)
	a.Health.Provide(a.restoredCheck)
	a.Health.Provide(a.mediaServerChecks)
	a.Health.Provide(a.clientChecks)
	a.Health.Provide(a.folderChecks)
	a.Health.Provide(a.recycleChecks)
	a.Health.Provide(a.leftoverClockChecks)
	a.Health.Provide(a.prowlarrChecks)
	a.Health.Provide(a.metadataChecks)
	a.Health.Provide(a.indexerChecks)
	a.Health.Provide(a.vpnChecks)
	a.Health.Provide(a.subtitleChecks)
	a.Health.Provide(a.digestCheck)
	a.Health.Provide(a.ffprobeCheck)
	a.Health.Provide(a.backupChecks)
	a.Health.Provide(a.offsiteChecks)
	a.Health.Provide(a.updateChecks)
	a.Health.Provide(a.memoryChecks)
	a.Health.Register(a.Jobs)
}

func (a *App) hhmm(ms int64) string {
	return time.UnixMilli(ms).In(a.zone()).Format("15:04")
}

func (a *App) zone() *time.Location {
	if a.opts.Zone != nil {
		return a.opts.Zone
	}
	return time.Local
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

func (a *App) restoredCheck(context.Context) []health.Check {
	if a.Restored == nil {
		return nil
	}
	m := a.Restored
	return []health.Check{{ID: "restored", Kind: "backup", Title: "Restored from a backup",
		Detail: fmt.Sprintf("This start brought back the %s backup taken %s (%s, %d rows).", m.Kind,
			time.UnixMilli(m.TakenAt).In(a.zone()).Format("Mon 2 Jan 15:04"), firstNonEmpty(m.Version, "unknown version"), m.Rows()),
		State: "● Restored", Tone: health.OK}}
}

// --- media servers ---

func (a *App) probeMediaServers(ctx context.Context) {
	if a.Media == nil {
		return
	}
	list, err := a.Media.List(ctx)
	if err != nil {
		return
	}
	for _, s := range list {
		if s.Enabled {
			a.Media.Ping(ctx, s.ID)
		}
	}
}

var serverWord = map[string]string{"jellyfin": "Jellyfin", "plex": "Plex", "emby": "Emby"}

func (a *App) mediaServerChecks(ctx context.Context) []health.Check {
	if a.Media == nil {
		return nil
	}
	list, err := a.Media.List(ctx)
	if err != nil {
		return nil
	}
	var out []health.Check
	for _, s := range list {
		if !s.Enabled {
			continue
		}
		mapped := 0
		var unmapped, crossed []string
		for _, l := range s.Libraries {
			switch {
			case l.RootFolderID != nil:
				mapped++
				if l.Warning != "" {
					crossed = append(crossed, l.Title)
				}
			case l.Kind != "other":
				unmapped = append(unmapped, l.Title)
			}
		}
		c := health.Check{ID: fmt.Sprintf("mediaserver-%d", s.ID), Kind: "mediaserver",
			Title: serverWord[s.Kind] + " · " + s.Name, Fix: "Open connections", Href: "/settings/connections"}
		switch s.Status.State {
		case "ok":
			c.Tone, c.Fix, c.Href = health.OK, "", ""
			c.State = fmt.Sprintf("● Reachable · %d ms", s.Status.LatencyMs)
			c.Detail = "Reachable, " + plural(mapped, "library", "libraries") + " mapped"
			if s.WatchlistSync && s.Kind == "plex" && s.LastRefreshAt > 0 {
				c.Detail += " · last refresh " + a.hhmm(s.LastRefreshAt)
			}
			switch {
			case mapped == 0:
				c.Tone, c.State = health.Warn, "▲ Nothing mapped"
				c.Detail = "Reachable, but no library is mapped to a root folder, so imports can't tell it to look."
				c.Fix, c.Href = "Map libraries", "/settings/connections"
			case len(crossed) > 0:
				// Field-notes item 21: a library mapped to the wrong root folder.
				c.Tone, c.State = health.Warn, "▲ Check the mapping"
				c.Detail = "Reachable, but " + strings.Join(crossed, ", ") + " " + map[bool]string{true: "is", false: "are"}[len(crossed) == 1] +
					" mapped to a root folder that doesn't match " + map[bool]string{true: "its folder", false: "their folders"}[len(crossed) == 1] + "."
				c.Fix, c.Href = "Check the mapping", "/settings/connections"
			case len(unmapped) > 0:
				// A library added on the server since is read with the checks;
				// leaving one unmapped may be deliberate, so it is said, not warned.
				c.Detail += " · not mapped: " + strings.Join(unmapped, ", ")
			}
		case "error":
			c.Tone, c.State = health.Error, "✕ Unreachable"
			c.Detail = firstNonEmpty(strings.TrimSuffix(s.Status.Error, "."), "It didn't answer") + ". Imports won't refresh it until it answers."
		default:
			c.Tone, c.State = health.Warn, "▲ Not checked"
			c.Detail = "Not checked since it was added. Run the checks, or test it under Connections."
		}
		out = append(out, c)
	}
	return out
}

// --- download clients ---

func (a *App) clientChecks(ctx context.Context) []health.Check {
	clients, err := a.Downloads.Clients(ctx)
	if err != nil {
		return nil
	}
	states := a.Downloads.ClientStates()
	var on, ok []string
	var out []health.Check
	for _, c := range clients {
		if !c.Enabled {
			continue
		}
		on = append(on, c.Name)
		st, seen := states[c.ID]
		switch {
		case !seen:
			ok = append(ok, c.Name) // not asked yet; the next probe asks
		case st.OK:
			ok = append(ok, c.Name)
			// A setting that will cost downloads (item 113: a share limit
			// that removes finished torrents before they are imported).
			for i, w := range st.Warnings {
				out = append(out, health.Check{ID: fmt.Sprintf("client-%d-warning-%d", c.ID, i), Kind: "client", Tone: health.Warn,
					Title: c.Name + " removes torrents by itself", Detail: w, State: "▲ Check its share limit",
					Fix: "Open connections", Href: "/settings/connections"})
			}
		default:
			out = append(out, health.Check{ID: fmt.Sprintf("client-%d", c.ID), Kind: "client", Tone: health.Error,
				Title:  "Download client " + c.Name + " isn't answering",
				Detail: firstNonEmpty(strings.TrimSuffix(st.Error, "."), "It didn't answer") + ". Grabs that need it wait until it answers.",
				State:  "✕ Not answering since " + a.hhmm(st.At.UnixMilli()), Fix: "Open connections", Href: "/settings/connections"})
		}
	}
	if len(on) == 0 {
		return append(out, health.Check{ID: "clients", Kind: "clients", Title: "Download clients", Tone: health.Warn,
			Detail: "None set up yet: grabs have nowhere to go.", State: "▲ None set up", Fix: "Add a client", Href: "/settings/connections"})
	}
	tone, sym := health.OK, "●"
	if len(ok) < len(on) {
		tone, sym = health.Warn, "▲"
	}
	detail := "None reachable right now"
	if len(ok) > 0 {
		detail = strings.Join(ok, " and ") + " reachable"
	}
	return append(out, health.Check{ID: "clients", Kind: "clients", Title: "Download clients", Tone: tone, Detail: detail,
		State: fmt.Sprintf("%s %d of %d answering", sym, len(ok), len(on))})
}

// --- root folders and free space ---

func (a *App) probeFolders(ctx context.Context) {
	roots, err := a.DB.Q.ListRootFolders(ctx)
	if err != nil {
		return
	}
	var out []folderState
	for _, r := range roots {
		if ctx.Err() != nil {
			return
		}
		// Reads only; the write and hard-link test runs when it is due
		// (start-up, a save, a failure, a new mount): field notes item 61.
		fs := folderState{ID: r.ID, Kind: r.Kind, Check: a.Folders.Check(r.Path)}
		if fs.Check.Writable {
			fs.Hardlink, fs.LinkErr = a.Folders.Hardlink(r.Path)
		}
		out = append(out, fs)
	}
	// Kept for the health checks, free space read as grabs read it, and a
	// root folder that crossed the free-space floor is logged (floorlog.go).
	a.keepProbed(ctx, out)
}

func (a *App) folderChecks(ctx context.Context) []health.Check {
	roots, _ := a.DB.Q.ListRootFolders(ctx)
	if len(roots) == 0 {
		return []health.Check{{ID: "roots", Kind: "roots", Title: "Root folders", Tone: health.Warn,
			Detail: "None set up yet: imports have nowhere to go.", State: "▲ None set up", Fix: "Add a root folder", Href: "/settings/media"}}
	}
	a.probed.mu.Lock()
	folders := append([]folderState{}, a.probed.folders...)
	a.probed.mu.Unlock()
	// Root folders added or removed since the last probe are checked now
	// (a quick stat and write test each), not at the next 5-minute run.
	same := len(folders) == len(roots)
	for i := 0; same && i < len(roots); i++ {
		same = folders[i].ID == roots[i].ID && folders[i].Check.Path == roots[i].Path
	}
	if !same {
		a.probeFolders(ctx)
		a.probed.mu.Lock()
		folders = append([]folderState{}, a.probed.folders...)
		a.probed.mu.Unlock()
	}
	mm, _ := a.Settings.MediaManagement(ctx)
	floor := int64(mm.FreeSpaceFloorGB) << 30
	var out []health.Check
	var paths []string
	good, links := 0, true
	for _, f := range folders {
		paths = append(paths, f.Check.Path)
		c := health.Check{ID: fmt.Sprintf("root-%d", f.ID), Kind: "root", Fix: "Open media management", Href: "/settings/media"}
		switch {
		case f.Check.Problem != "":
			c.Tone, c.State = health.Error, "✕ "+map[bool]string{true: "Read-only", false: "Missing"}[f.Check.Exists]
			c.Title = "Root folder " + f.Check.Path
			c.Detail = f.Check.Problem
		case floor > 0 && f.Check.TotalBytes > 0 && f.Check.FreeBytes < floor:
			c.Tone, c.State = health.Warn, "▲ Low · "+tb(f.Check.FreeBytes)+" free"
			c.Title = "Root folder " + f.Check.Path + " is below the free-space floor"
			c.Detail = fmt.Sprintf("%s free, under the %d GB floor: grabs for it are refused until there's room. Free some space or lower the floor.",
				tb(f.Check.FreeBytes), mm.FreeSpaceFloorGB)
		default:
			good++
			if !f.Hardlink {
				links = false
			}
			continue
		}
		out = append(out, c)
	}
	detail := strings.Join(paths, ", ") + " writable"
	if good < len(folders) {
		detail = fmt.Sprintf("%d of %d writable with room", good, len(folders))
	}
	tone, sym := health.OK, "●"
	if mm.Hardlinks && good > 0 {
		if links {
			detail += " · hardlinks OK"
		} else {
			detail += " · hardlinks not supported in one or more, so imports copy"
			tone, sym = health.Warn, "▲"
		}
	}
	if good < len(folders) {
		tone, sym = health.Warn, "▲"
	}
	return append(out, health.Check{ID: "roots", Kind: "roots", Title: "Root folders", Tone: tone, Detail: detail,
		State: fmt.Sprintf("%s %d of %d ready", sym, good, len(folders)), Fix: map[bool]string{true: "", false: "Open media management"}[tone == health.OK],
		Href: map[bool]string{true: "", false: "/settings/media"}[tone == health.OK]})
}

func tb(b int64) string {
	switch {
	case b >= 1<<40:
		return fmt.Sprintf("%.1f TB", float64(b)/(1<<40))
	case b >= 1<<30:
		return fmt.Sprintf("%.0f GB", float64(b)/(1<<30))
	default:
		return fmt.Sprintf("%.0f MB", float64(b)/(1<<20))
	}
}

// --- recycle bin ---

func (a *App) probeRecycle(ctx context.Context) {
	mm, err := a.Settings.MediaManagement(ctx)
	if err != nil || mm.RecycleBin == "" {
		return
	}
	dir := filepath.FromSlash(mm.RecycleBin)
	st := recycleState{Path: mm.RecycleBin, Problem: a.Folders.Recycle(mm.RecycleBin)}
	err = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || ctx.Err() != nil {
			return filepath.SkipAll
		}
		if !d.IsDir() {
			if info, err := d.Info(); err == nil {
				st.Bytes += info.Size()
				st.Files++
			}
		}
		return nil
	})
	if _, serr := os.Stat(dir); serr == nil && err == nil && ctx.Err() == nil {
		st.Known = true
	}
	a.probed.mu.Lock()
	a.probed.recycle = st
	a.probed.mu.Unlock()
}

// leftoverClockChecks says when a leftover in a download folder is dated
// far ahead of this computer's clock (item 154): a share whose clock runs
// ahead would keep its imported leftovers for good, each waiting to be
// quiet for half an hour from a time still to come. From the last look.
func (a *App) leftoverClockChecks(_ context.Context) []health.Check {
	ahead := a.Downloads.LeftoversAhead()
	if len(ahead) == 0 {
		return nil
	}
	return []health.Check{{ID: "leftovers-clock", Kind: "leftovers", Title: "Download folder clock", Tone: health.Warn, State: "ahead",
		Detail: fmt.Sprintf("%s in the download folder dated more than a day ahead of this computer's clock (%s, say) won't be removed on their own.",
			plural(len(ahead), "thing", "things"), ahead[0].Name),
		Fix:  "Set the clock of the share (or of this computer) right; Remove on the row in Activity deletes one now.",
		Href: "/activity#leftovers"}}
}

func (a *App) recycleChecks(ctx context.Context) []health.Check {
	a.probed.mu.Lock()
	r := a.probed.recycle
	a.probed.mu.Unlock()
	if r.Problem != "" {
		return []health.Check{{ID: "recycle", Kind: "recycle", Title: "The recycle bin can't be used",
			Detail: r.Problem + " Upgrades stop in Needs you until it is fixed, because StayArrwhile never overwrites a file.",
			State:  "✕ Can't write", Tone: health.Error, Fix: "Change the recycle bin", Href: "/settings/media#recycle-bin"}}
	}
	if !r.Known || r.Bytes < recycleWarnBytes {
		return nil
	}
	mm, _ := a.Settings.MediaManagement(ctx)
	detail := fmt.Sprintf("%s in %s, above the 100 GB warning level.", tb(r.Bytes), r.Path)
	if mm.RecycleDays > 0 {
		detail += fmt.Sprintf(" Files older than %d days are removed by the hourly housekeeping.", mm.RecycleDays)
	}
	// Field notes item 61: a NAS with its own bin keeps every delete again.
	detail += " On a NAS with its own bin, whatever is removed from here is kept a second time there: exclude this folder from the NAS bin, or keep files here for fewer days."
	return []health.Check{{ID: "recycle", Kind: "recycle", Title: "Recycle bin holds " + tb(r.Bytes), Detail: detail,
		State: "▲ Holds " + tb(r.Bytes), Tone: health.Warn, Fix: "Review bin", Href: "/settings/media"}}
}

// --- metadata sources ---

func (a *App) metadataChecks(ctx context.Context) []health.Check {
	key, _ := a.Secrets.Get(ctx, TMDBKeyRef)
	films, _ := a.DB.Q.CountFilms(ctx)
	series, _ := a.DB.Q.CountSeries(ctx)
	artists, _ := a.DB.Q.CountArtists(ctx)
	var out []health.Check
	var reachable, sources []string
	var tmdbView httpx.OutcomeView
	if a.TMDB.Outcome != nil {
		tmdbView = a.TMDB.Outcome.View()
	}
	switch {
	case strings.TrimSpace(key) == "":
		tone := health.Warn
		if films+series > 0 {
			tone = health.Error
		}
		out = append(out, health.Check{ID: "tmdb", Kind: "metadata", Tone: tone, Title: "TMDB key missing",
			Detail: "Films and series can't be added or refreshed without your TMDB API key.", State: map[string]string{health.Warn: "▲ No key", health.Error: "✕ No key"}[tone],
			Fix: "Add the key", Href: "/settings/general"})
	case tmdbView.Failing():
		out = append(out, health.Check{ID: "tmdb", Kind: "metadata", Tone: health.Warn, Title: "TMDB didn't answer",
			Detail: strings.TrimSuffix(tmdbView.LastErr, ".") + ". Refreshes retry on their next run.", State: "▲ Failing since " + a.hhmm(tmdbView.ErrAt.UnixMilli()),
			Fix: "Check the key", Href: "/settings/general"})
	default:
		sources = append(sources, "TMDB")
		reachable = append(reachable, "TMDB")
	}
	if artists > 0 && a.MusicBrainz != nil {
		mb := a.MusicBrainz.Outcome.View()
		if mb.Failing() {
			out = append(out, health.Check{ID: "musicbrainz", Kind: "metadata", Tone: health.Warn, Title: "MusicBrainz didn't answer",
				Detail: strings.TrimSuffix(mb.LastErr, ".") + ". Music refreshes retry on their next run (one request a second).",
				State:  "▲ Failing since " + a.hhmm(mb.ErrAt.UnixMilli()), Fix: "Open general settings", Href: "/settings/general"})
		} else {
			sources = append(sources, "MusicBrainz")
			reachable = append(reachable, "MusicBrainz")
		}
		if c, ok := a.musicBehind(ctx, artists); ok {
			out = append(out, c)
		}
	}
	total := 0
	if strings.TrimSpace(key) != "" {
		total++
	}
	if artists > 0 {
		total++
	}
	if total == 0 {
		return out // the key row says what to do
	}
	tone, sym := health.OK, "●"
	if len(reachable) < total {
		tone, sym = health.Warn, "▲"
	}
	detail := "Not answering right now"
	if len(reachable) > 0 {
		detail = strings.Join(reachable, " and ") + " reachable"
		if tmdbView.Calls == 0 && strings.TrimSpace(key) != "" {
			detail = strings.Join(sources, " and ") + " set up · no lookups yet since this start"
		}
	}
	return append(out, health.Check{ID: "metadata", Kind: "metadata", Title: "Metadata sources", Tone: tone, Detail: detail,
		State: fmt.Sprintf("%s %d of %d reachable", sym, len(reachable), total)})
}

// musicBehind is the line for artists whose metadata hasn't been refreshed
// for more than two of the refresh's turns (and three days at least): item
// 114's music library went a week without a refresh, and nothing said so.
func (a *App) musicBehind(ctx context.Context, artists int64) (health.Check, bool) {
	every := 24 * time.Hour
	if sc, err := a.DB.Q.GetSchedule(ctx, "refresh_metadata"); err == nil && sc.IntervalS > 0 {
		every = time.Duration(sc.IntervalS) * time.Second
	}
	limit := max(3*24*time.Hour, 2*every+24*time.Hour)
	now := a.Clock.Now()
	b, err := a.DB.Q.ArtistsBehind(ctx, now.Add(-limit).UnixMilli())
	if err != nil || b.Behind == 0 {
		return health.Check{}, false
	}
	when := "never refreshed"
	if b.Oldest > 0 {
		days := int(now.Sub(time.UnixMilli(b.Oldest)) / (24 * time.Hour))
		when = fmt.Sprintf("last refreshed %d days ago", days)
	}
	return health.Check{ID: "music-refresh", Kind: "metadata", Tone: health.Warn,
		Title: "Music metadata " + when,
		Detail: fmt.Sprintf("%d of %d artists haven't been refreshed from MusicBrainz lately, so new albums and track changes are missing. "+
			"Each night's refresh tries again, and an artist MusicBrainz is too busy for is tried again later the same day.", b.Behind, artists),
		State: "▲ " + strings.ToUpper(when[:1]) + when[1:], Fix: "Open the schedules", Href: "/settings/general"}, true
}

// memoryChecks says when the container ran out of memory (item 123): the
// kernel stopped StayArrwhile, or a tool it runs (ffmpeg, alass), and
// memory.events counted it. A full memory gauge alone is the page cache,
// which the system takes back whenever it needs the room, so it says
// nothing.
func (a *App) memoryChecks(context.Context) []health.Check {
	u := system.ReadUsage()
	if a.opts.CgroupDir != "" {
		u = system.ReadUsageFrom(a.opts.CgroupDir)
	}
	if u.OOMKills == 0 {
		return nil
	}
	times := "once"
	if u.OOMKills > 1 {
		times = fmt.Sprintf("%d times", u.OOMKills)
	}
	limit := ""
	if u.MemoryLimitBytes > 0 {
		limit = fmt.Sprintf(" of %d MB", u.MemoryLimitBytes>>20)
	}
	return []health.Check{{ID: "memory-oom", Kind: "system", Tone: health.Error, Title: "The container ran out of memory",
		Detail: fmt.Sprintf("Since it started, the container ran out of its memory limit%s %s, and the system stopped StayArrwhile or a tool it was running (ffmpeg, alass) to make room. "+
			"Raise mem_limit in docker-compose.yml (1g is plenty), then restart the container.", limit, times),
		State: "✕ Out of memory " + times, Fix: "Open System", Href: "/system"}}
}

// --- indexers (phase 5) ---

func (a *App) indexerChecks(ctx context.Context) []health.Check {
	ixs, err := a.Indexers.List(ctx)
	if err != nil {
		return nil
	}
	var problems []health.Check
	var healthy, disabled []string
	answering := 0 // item 165: indexers.Answering, as Home and the web count
	// What each kind of title can be searched with: an indexer covers films,
	// series or music when it has their categories (item 118).
	type cover struct{ on, ok int }
	covers := map[string]*cover{"films": {}, "series": {}, "music": {}}
	inRange := func(cats []int, lo int) bool {
		for _, c := range cats {
			if c >= lo && c < lo+1000 {
				return true
			}
		}
		return false
	}
	coverOf := func(ix indexers.Indexer) []string {
		var k []string
		if inRange(ix.Categories, 2000) {
			k = append(k, "films")
		}
		if inRange(ix.TVCategories, 5000) {
			k = append(k, "series")
		}
		if inRange(ix.MusicCategories, 3000) {
			k = append(k, "music")
		}
		return k
	}
	for _, ix := range ixs {
		if !ix.Enabled {
			disabled = append(disabled, ix.Name)
			continue
		}
		asked := indexers.Answering(ix.Status.State, ix.Status.Reason)
		if asked {
			answering++
		}
		if ix.EnableSearch {
			for _, k := range coverOf(ix) {
				covers[k].on++
				if asked {
					covers[k].ok++
				}
			}
		}
		st := ix.Status
		hc := health.Check{ID: fmt.Sprintf("indexer-%d", ix.ID), Kind: "indexer", Tone: health.Warn, Fix: "Open indexers", Href: "/indexers"}
		switch st.State {
		case indexers.StateBackoff:
			// Item 60: say when it comes back, and offer Try now beside the link.
			// v0.3.3: one word for it everywhere, "Resting until", with the reason.
			hc.RetryIndexerID, hc.Resting = ix.ID, true
			if st.Reason == indexers.ReasonRateLimited {
				hc.Title = "Indexer " + ix.Name + " is resting: it asked to slow down"
				hc.Detail = "Too many requests. Searches skip it until " + a.hhmm(st.DisabledUntil) + "."
				hc.State = "▲ Resting until " + a.hhmm(st.DisabledUntil)
			} else {
				hc.Title = "Indexer " + ix.Name + " is resting after errors"
				hc.Detail = firstNonEmpty(strings.TrimSuffix(st.LastError, "."), "It failed") + ". Searches skip it until " + a.hhmm(st.DisabledUntil) + "."
				if time.Duration(st.DisabledUntil-a.Clock.Now().UnixMilli())*time.Millisecond > indexers.RestTryEvery {
					hc.Detail += " It's tested every 30 minutes meanwhile, and comes back at the first success."
				}
				hc.State = "▲ Resting until " + a.hhmm(st.DisabledUntil)
			}
		case indexers.StateNeedsYou:
			hc.Tone = health.Error
			hc.Title = "Indexer " + ix.Name + " needs you to sign in"
			hc.Detail = firstNonEmpty(strings.TrimSuffix(st.LastError, "."), "Its sign-in stopped working") + "."
			hc.State = "✕ Sign-in refused"
			if st.Reason == indexers.ReasonCaptcha {
				hc.State = "✕ Captcha"
			}
		case indexers.StateFailing:
			hc.Title = "Indexer " + ix.Name + " failed its last call"
			hc.Detail = firstNonEmpty(strings.TrimSuffix(st.LastError, "."), "It didn't answer") + "."
			if st.Failures > 0 && st.Failures < indexers.FailuresBeforeRest {
				hc.Detail += fmt.Sprintf(" Searches still ask it; %d failures in a row rest it for a few minutes.", indexers.FailuresBeforeRest)
			}
			hc.State = "▲ Failing"
		case indexers.StateLimited:
			hc.Resting = true
			hc.Title = "Indexer " + ix.Name + " is resting: it used its hourly query limit"
			hc.Detail = fmt.Sprintf("%d queries an hour are allowed. Searches resume at %s.", ix.QueryLimit, a.hhmm(st.LimitResetAt))
			hc.State = "▲ Resting until " + a.hhmm(st.LimitResetAt)
		default:
			healthy = append(healthy, ix.Name)
			continue
		}
		problems = append(problems, hc)
	}
	out := problems
	if len(ixs) == 0 {
		out = append(out, health.Check{ID: "indexers", Kind: "indexers", Title: "Indexers", Detail: "None set up yet: searches have nowhere to look.",
			State: "▲ None set up", Tone: health.Warn, Fix: "Add an indexer", Href: "/indexers"})
	} else {
		detail := "None healthy right now"
		if len(healthy) > 0 {
			detail = strings.Join(healthy, ", ") + " healthy"
		}
		if len(disabled) > 0 {
			detail += " · " + strings.Join(disabled, ", ") + " switched off by you"
		}
		// Green only while at least half answer and every kind of title
		// still has one: "● 1 of 5 answering" was green while four rested
		// (item 118). Answering is indexers.Answering, over the switched-on
		// ones (item 165).
		var blind []string
		for _, k := range []string{"films", "series", "music"} {
			if c := covers[k]; c.on > 0 && c.ok == 0 {
				blind = append(blind, k)
			}
		}
		if len(blind) > 0 {
			detail += " · nothing can search for " + strings.Join(blind, " or ") + " right now"
		}
		tone, sym := health.OK, "●"
		enabled := len(ixs) - len(disabled)
		if answering == 0 || answering*2 < enabled || len(blind) > 0 {
			tone, sym = health.Warn, "▲"
		}
		out = append(out, health.Check{ID: "indexers", Kind: "indexers", Title: "Indexers", Detail: detail,
			State: fmt.Sprintf("%s %d of %d answering", sym, answering, enabled), Tone: tone})
	}
	fsv, err := a.Indexers.FlareSolverrStatus(ctx)
	if err == nil && (fsv.Configured || len(fsv.UsedBy) > 0) {
		hc := health.Check{ID: "flaresolverr", Kind: "flaresolverr", Title: "FlareSolverr", Tone: health.OK}
		switch {
		case !fsv.Configured:
			hc.Tone, hc.State = health.Warn, "▲ Not set up"
			hc.Detail = strings.Join(fsv.UsedBy, ", ") + " use FlareSolverr, but its address isn't set."
			hc.Fix, hc.Href = "Set it up", "/settings/indexers"
		case fsv.Stats.Unreachable != "" && fsv.Stats.LastErrorAt.After(fsv.Stats.LastAt):
			// v0.2.5: say what is affected and what to do, in plain words.
			hc.Tone, hc.State = health.Warn, "▲ Not answering"
			hc.Detail = fmt.Sprintf("FlareSolverr isn't answering at %s (%s). Affects %s: their sites are still read directly, "+
				"but a page behind a browser check can't be searched until it answers. Start FlareSolverr, or check its address.",
				fsv.URL, fsv.Stats.Unreachable, andList(fsv.UsedBy))
			hc.Fix, hc.Href = "Check its address", "/settings/indexers"
		case fsv.Stats.LastError != "" && fsv.Stats.LastErrorAt.After(fsv.Stats.LastAt):
			hc.Tone, hc.State = health.Warn, "▲ Last solve failed"
			hc.Detail = fsv.Stats.LastError + "."
			hc.Fix, hc.Href = "Open indexers", "/indexers"
		default:
			hc.State = "● Ready"
			hc.Detail = "At " + fsv.URL
			if len(fsv.UsedBy) > 0 {
				hc.Detail += " · used by " + strings.Join(fsv.UsedBy, ", ")
			}
			if fsv.Stats.Solves > 0 {
				hc.State = fmt.Sprintf("● Ready · %.1f s a solve", float64(fsv.Stats.AvgMs)/1000)
			}
		}
		// v0.4.0, item 67: StayArrwhile's own queue in front of it.
		if q := fsv.Stats.Queued; fsv.Configured && (q > 0 || fsv.Stats.Solving > 0) {
			hc.Detail += fmt.Sprintf(" · %d solving, %d waiting their turn (%d at a time)", fsv.Stats.Solving, q, max(fsv.Slots, 1))
		}
		out = append(out, hc)
	}
	return out
}

// --- the weekly digest (v0.4.1) ---

// digestCheck warns when the weekly digest is on and a channel is set up,
// but no channel gets the digest: it isn't sent at all (field notes item
// 102). Nothing shows when it's off, routed somewhere, or no channel is
// set up yet (Notifications says that already).
func (a *App) digestCheck(ctx context.Context) []health.Check {
	if a.Notify == nil {
		return nil
	}
	st, err := a.Notify.Load(ctx)
	if err != nil || !st.Digest.Enabled || a.Notify.DigestRouted(ctx) > 0 {
		return nil
	}
	if chans, err := a.DB.Q.ListNotifyChannels(ctx); err != nil || len(chans) == 0 {
		return nil
	}
	return []health.Check{{ID: "digest", Kind: "notifications", Tone: health.Warn, State: "▲ Not sent", Title: "Weekly digest",
		Detail: "The weekly digest is on, but no channel gets it, so it isn't sent. Pick a channel for it, or turn the digest off.",
		Fix:    "Pick a channel", Href: "/settings/notifications#weekly-digest"}}
}

// --- subtitles (phase 7) ---

func (a *App) subtitleChecks(ctx context.Context) []health.Check {
	if a.Subtitles == nil {
		return nil
	}
	var out []health.Check
	for _, c := range a.Subtitles.Health(ctx) {
		out = append(out, health.Check{ID: c.ID, Kind: c.Kind, Title: c.Title, Detail: c.Detail, State: c.State, Tone: c.Tone, Fix: c.Fix, Href: c.Href})
	}
	return out
}

// --- ffprobe (v0.3.2) ---

// ffprobeCheck is the one Health line for a missing ffprobe. It reads file
// details ("your copy") and the subtitles inside video files, so the line
// says what each loses, and only for the uses this install has: files in
// the library, a subtitle profile in use.
func (a *App) ffprobeCheck(ctx context.Context) []health.Check {
	if a.FileFacts == nil {
		return nil
	}
	_, problem := a.FileFacts.Tool(ctx)
	if problem == "" {
		return nil
	}
	var lost []string
	if st := a.FileFacts.Status(ctx); st.Total > 0 {
		lost = append(lost, "file details (resolution, HDR, audio) can't be read from your files, so they come from release names")
	}
	if a.Subtitles != nil && a.Subtitles.NeedsFFprobe(ctx) {
		lost = append(lost, "subtitles inside video files can't be seen, so StayArrwhile may download ones a file already has")
	}
	if len(lost) == 0 {
		return nil
	}
	return []health.Check{{ID: "ffprobe", Kind: "tools", Tone: health.Warn, State: "▲ Missing", Title: "ffprobe isn't available",
		Detail: problem + ": " + strings.Join(lost, ", and ") +
			". The Docker image includes ffprobe; anywhere else, install FFmpeg, or set STAYARR_FFPROBE to where ffprobe is, and restart.",
		Fix: "Open media management", Href: "/settings/media"}}
}

// --- backups ---

func (a *App) backupChecks(ctx context.Context) []health.Check {
	list, err := a.Backups.List(ctx)
	if err != nil {
		return []health.Check{{ID: "backups", Kind: "backups", Title: "Backups", Tone: health.Error,
			Detail: "The backup folder can't be read: " + err.Error(), State: "✕ Unreadable", Fix: "Open system", Href: "/system"}}
	}
	sc, _ := a.Scheduler.Get(ctx, "backup")
	now := a.Clock.Now()
	var last *backup.Info
	for i := range list {
		if list[i].Kind == backup.KindScheduled || list[i].Kind == backup.KindManual {
			last = &list[i]
			break
		}
	}
	jobs, _ := a.Jobs.List(ctx, "failed", 5)
	sort.Slice(jobs, func(i, j int) bool { return jobs[i].FinishedAt > jobs[j].FinishedAt })
	for _, j := range jobs {
		if j.Kind == "backup" && (last == nil || j.FinishedAt > last.TakenAt) {
			return []health.Check{{ID: "backups", Kind: "backups", Title: "The last backup failed", Tone: health.Error,
				Detail: firstNonEmpty(strings.TrimSuffix(j.Message, "."), "It stopped with an error") + ". Free some space in the config folder, then back up now.",
				State:  "✕ Failed " + a.hhmm(j.FinishedAt), Fix: "Open system", Href: "/system#bak-h"}}
		}
	}
	keep, _ := a.Settings.System(ctx)
	switch {
	case last == nil && sc.Enabled:
		return []health.Check{{ID: "backups", Kind: "backups", Title: "Backups", Tone: health.OK,
			Detail: fmt.Sprintf("No scheduled backup yet · the first runs %s · keep %d", time.UnixMilli(sc.NextRun).In(a.zone()).Format("Mon 15:04"), keep.BackupKeep),
			State:  "○ Scheduled"}}
	case last == nil || (!sc.Enabled && now.Sub(time.UnixMilli(last.TakenAt)) > 7*24*time.Hour):
		return []health.Check{{ID: "backups", Kind: "backups", Title: "No recent backup", Tone: health.Warn,
			Detail: "Scheduled backups are off and there's no backup from the last week.", State: "▲ Off",
			Fix: "Change schedule", Href: "/settings/general"}}
	case sc.Enabled && now.Sub(time.UnixMilli(last.TakenAt)) > 3*time.Duration(sc.IntervalS)*time.Second:
		return []health.Check{{ID: "backups", Kind: "backups", Title: "Backups are overdue", Tone: health.Warn,
			Detail: "The newest is from " + time.UnixMilli(last.TakenAt).In(a.zone()).Format("Mon 2 Jan 15:04") + ". Back up now, then check the schedule.",
			State:  "▲ Overdue", Fix: "Open system", Href: "/system#bak-h"}}
	}
	return []health.Check{{ID: "backups", Kind: "backups", Title: "Backups", Tone: health.OK,
		Detail: fmt.Sprintf("Last %s · %s · %d kept", time.UnixMilli(last.TakenAt).In(a.zone()).Format("Mon 15:04"), formatSize(last.Size), len(list)),
		State:  "● Backed up " + time.UnixMilli(last.TakenAt).In(a.zone()).Format("Mon 15:04")}}
}

func formatSize(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	default:
		return fmt.Sprintf("%.0f KB", float64(n)/(1<<10))
	}
}

// --- updates ---

func (a *App) updateChecks(ctx context.Context) []health.Check {
	st, _ := a.Settings.System(ctx)
	if !st.UpdateCheck {
		return []health.Check{{ID: "updates", Kind: "updates", Title: "Updates", Tone: health.OK,
			Detail: "The update check is off · " + a.opts.Version + " · nothing is checked or downloaded", State: "○ Off",
			Fix: "Turn on", Href: "/settings/general"}}
	}
	r := a.Updates.Last()
	switch {
	case !r.Enabled:
		return []health.Check{{ID: "updates", Kind: "updates", Title: "Updates", Tone: health.OK,
			Detail: "On · the daily check hasn't run yet · " + a.opts.Version, State: "○ Not checked yet"}}
	case r.Problem != "":
		return []health.Check{{ID: "updates", Kind: "updates", Title: "The update check failed", Tone: health.Warn,
			Detail: strings.TrimSuffix(r.Problem, ".") + ".", State: "▲ Check failed " + a.hhmm(r.CheckedAt), Fix: "Check the address", Href: "/settings/general"}}
	case r.Newer:
		c := health.Check{ID: "updates", Kind: "updates", Title: "StayArrwhile " + r.Latest + " is out", Tone: health.Warn,
			Detail: "You're on " + r.Current + ". Pull the new image and recreate the container; a backup is taken automatically when the version changes.",
			State:  "▲ " + r.Latest + " is out"}
		if r.URL != "" {
			c.Fix, c.Href = "Release notes", r.URL
		}
		return []health.Check{c}
	}
	return []health.Check{{ID: "updates", Kind: "updates", Title: "Updates", Tone: health.OK,
		Detail: "You're on " + r.Current + ", the latest release", State: "● Latest · checked " + time.UnixMilli(r.CheckedAt).In(a.zone()).Format("Mon 15:04")}}
}

func firstNonEmpty(xs ...string) string {
	for _, x := range xs {
		if strings.TrimSpace(x) != "" {
			return x
		}
	}
	return ""
}

// offsiteChecks says how the off-site copies are doing (F21): a warning
// when the last copy failed, with what went wrong and where to fix it.
func (a *App) offsiteChecks(ctx context.Context) []health.Check {
	v, err := a.Settings.System(ctx)
	if err != nil || v.OffsiteMode != settings.OffsiteAutomatic {
		return nil
	}
	last, ok := a.Backups.OffsiteStatus(ctx)
	switch {
	case !ok || last.Dir != v.OffsiteDir:
		return []health.Check{{ID: "backups-offsite", Kind: "backups", Title: "Off-site backup copies", Tone: health.OK,
			Detail: "The next scheduled backup is copied to " + v.OffsiteDir + fmt.Sprintf(" · keep %d", v.OffsiteKeep), State: "○ Waiting"}}
	case !last.OK:
		return []health.Check{{ID: "backups-offsite", Kind: "backups", Title: "The off-site backup copy failed", Tone: health.Warn,
			Detail: firstNonEmpty(strings.TrimSuffix(last.Error, "."), "It stopped with an error") +
				". The backup itself is safe in the config folder. Check the share is mounted and writable, then back up now.",
			State: "▲ Failed " + a.hhmm(last.At), Fix: "Open system", Href: "/system#bak-h"}}
	}
	return []health.Check{{ID: "backups-offsite", Kind: "backups", Title: "Off-site backup copies", Tone: health.OK,
		Detail: "Last copied " + time.UnixMilli(last.At).In(a.zone()).Format("Mon 15:04") + " to " + last.Dir + fmt.Sprintf(" · keep %d", v.OffsiteKeep),
		State:  "● Copied " + time.UnixMilli(last.At).In(a.zone()).Format("Mon 15:04")}}
}

// andList joins names as "A", "A and B", "A, B and C".
func andList(names []string) string {
	switch len(names) {
	case 0:
		return "no indexer"
	case 1:
		return names[0]
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

package db_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// Items 172 and 175, "a database error thrown away" (v0.4.4). A write
// whose error is dropped fails silently under load and nothing tries it
// again (168's Seerr marks: a carried user was never marked, and was
// carried again); a read loop that never checks rows.Err() stops early
// without a word (175: a short Bazarr profile map). The linter's
// sqlclosecheck only looks at packages that import database/sql
// themselves, so these tests read the code: every package, production and
// tests alike.

// root is the repository, from internal/db.
const root = "../.."

// goFiles are the hand-written Go files: not generated code, not the web
// app's dependencies.
func goFiles(t *testing.T, fset *token.FileSet, tests bool) map[string]*ast.File {
	t.Helper()
	out := map[string]*ast.File{}
	for _, dir := range []string{"cmd", "internal", "tools"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if d.Name() == "gen" || d.Name() == "node_modules" || d.Name() == "testdata" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(p, ".go") || (!tests && strings.HasSuffix(p, "_test.go")) {
				return nil
			}
			f, err := parser.ParseFile(fset, p, nil, parser.ParseComments|parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(root, p)
			out[filepath.ToSlash(rel)] = f
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return out
}

// queryMethods are sqlc's methods on Queries, from the generated code.
func queryMethods(t *testing.T) map[string]bool {
	t.Helper()
	re := regexp.MustCompile(`(?m)^func \(q \*Queries\) ([A-Z]\w*)\(`)
	out := map[string]bool{}
	files, _ := filepath.Glob(filepath.Join(root, "internal", "db", "gen", "*.go"))
	for _, f := range files {
		b, err := os.ReadFile(f) //nolint:gosec // the repository's own files
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range re.FindAllSubmatch(b, -1) {
			out[string(m[1])] = true
		}
	}
	if len(out) < 100 {
		t.Fatalf("found %d sqlc methods; the generated code moved?", len(out))
	}
	return out
}

// storeWrite is a call whose error says whether the database took a write:
// a sqlc query, the settings store's Save methods, or a raw Exec.
func storeWrite(sqlc map[string]bool, c *ast.CallExpr) (string, bool) {
	sel, ok := c.Fun.(*ast.SelectorExpr)
	if !ok {
		return "", false
	}
	name := sel.Sel.Name
	switch {
	case sqlc[name]:
		return name, true
	case name == "Exec" || name == "ExecContext":
		return name, true
	case strings.HasPrefix(name, "Save") && (name == "SaveJSON" || name == "SaveGeneral" || name == "SaveMediaManagement" || name == "SaveSystem"):
		return name, true
	}
	return "", false
}

// funcName is a declaration's name as the keys use it: Name or
// (*Type).Name.
func funcName(d *ast.FuncDecl) string {
	if d.Recv == nil || len(d.Recv.List) == 0 {
		return d.Name.Name
	}
	switch r := d.Recv.List[0].Type.(type) {
	case *ast.StarExpr:
		if id, ok := r.X.(*ast.Ident); ok {
			return "(*" + id.Name + ")." + d.Name.Name
		}
	case *ast.Ident:
		return r.Name + "." + d.Name.Name
	}
	return d.Name.Name
}

// TestNoStoreErrorIsDropped is item 172: every write to the database whose
// error is thrown away (`_ = q.SetX(...)`) is either checked, or placed in
// droppable with why losing it is harmless. A new one fails the build
// until it is one or the other; an entry whose drop is gone fails too.
func TestNoStoreErrorIsDropped(t *testing.T) {
	sqlc := queryMethods(t)
	seen := map[string]bool{}
	var found []string
	for path, f := range goFiles(t, token.NewFileSet(), false) {
		for _, decl := range f.Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				as, ok := n.(*ast.AssignStmt)
				if !ok || len(as.Rhs) != 1 {
					return true
				}
				for _, l := range as.Lhs {
					if id, ok := l.(*ast.Ident); !ok || id.Name != "_" {
						return true
					}
				}
				call, ok := as.Rhs[0].(*ast.CallExpr)
				if !ok {
					return true
				}
				if m, ok := storeWrite(sqlc, call); ok {
					key := path + ":" + funcName(fd) + ":" + m
					seen[key] = true
					if _, ok := droppable[key]; !ok {
						found = append(found, key)
					}
				}
				return true
			})
		}
	}
	sort.Strings(found)
	for _, k := range found {
		t.Errorf("%s drops a database write's error: check it (fail the step, or retry, with a plain log line), or add it to droppable with why losing it is harmless", k)
	}
	for k := range droppable {
		if !seen[k] {
			t.Errorf("droppable lists %s, which no longer drops an error: take it out", k)
		}
	}
}

// TestEveryQueryLoopIsClosedAndChecked is item 175: a hand-written query
// (QueryContext or Query) defers its rows' Close and checks rows.Err()
// after the loop, in production and in tests, so a read that fails
// part-way is said rather than taken for the end.
func TestEveryQueryLoopIsClosedAndChecked(t *testing.T) {
	var bad []string
	fset := token.NewFileSet()
	for path, f := range goFiles(t, fset, true) {
		ast.Inspect(f, func(n ast.Node) bool {
			var body *ast.BlockStmt
			switch fn := n.(type) {
			case *ast.FuncDecl:
				body = fn.Body
			case *ast.FuncLit:
				body = fn.Body
			default:
				return true
			}
			if body == nil {
				return true
			}
			for _, q := range queriesIn(body) {
				rows := q.name
				closed, checked := false, false
				ast.Inspect(body, func(m ast.Node) bool {
					switch x := m.(type) {
					case *ast.DeferStmt:
						// defer rows.Close(), or defer func() { _ = rows.Close() }()
						ast.Inspect(x, func(d ast.Node) bool {
							if c, ok := d.(*ast.CallExpr); ok && isCall(c, rows, "Close") {
								closed = true
							}
							return true
						})
					case *ast.CallExpr:
						if isCall(x, rows, "Err") {
							checked = true
						}
					}
					return true
				})
				if !closed || !checked {
					what := []string{}
					if !closed {
						what = append(what, "no deferred "+rows+".Close()")
					}
					if !checked {
						what = append(what, "no "+rows+".Err() check")
					}
					bad = append(bad, fmt.Sprintf("%s:%d: a query into %s has %s", path, fset.Position(q.at).Line, rows, strings.Join(what, " and ")))
				}
			}
			return true
		})
	}
	sort.Strings(bad)
	for _, b := range bad {
		t.Error(b)
	}
}

// queriesIn are the names a function body's own hand-written queries put
// their rows in (`rows, err := x.QueryContext(...)`), not counting nested
// function literals, which are checked on their own.
type query struct {
	name string
	at   token.Pos
}

func queriesIn(body *ast.BlockStmt) []query {
	var out []query
	ast.Inspect(body, func(n ast.Node) bool {
		if _, ok := n.(*ast.FuncLit); ok {
			return false
		}
		as, ok := n.(*ast.AssignStmt)
		if !ok || len(as.Lhs) != 2 || len(as.Rhs) != 1 {
			return true
		}
		call, ok := as.Rhs[0].(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || (sel.Sel.Name != "QueryContext" && sel.Sel.Name != "Query") {
			return true
		}
		if id, ok := as.Lhs[0].(*ast.Ident); ok && id.Name != "_" {
			out = append(out, query{id.Name, as.Pos()})
		}
		return true
	})
	return out
}

// isCall says whether c is name.method().
func isCall(c *ast.CallExpr, name, method string) bool {
	sel, ok := c.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != method {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	return ok && id.Name == name
}

// droppable are the database writes whose error may be thrown away, each
// with why losing it is harmless. Keys are file:function:method.
var droppable = map[string]string{
	// When a title was last searched: lost, it is searched a little sooner.
	"internal/acquire/acquire.go:(*Service).Auto:SetFilmSearched":                   searched,
	"internal/acquire/acquire.go:(*Service).Manual:SetFilmSearched":                 searched,
	"internal/acquire/music.go:(*Service).autoAlbum:SetAlbumSearched":               searched,
	"internal/acquire/music.go:(*Service).ManualAlbum:SetAlbumSearched":             searched,
	"internal/acquire/music.go:(*Service).ReleaseDaySearch:SetAlbumReleaseSearched": searched,
	"internal/acquire/music.go:(*Service).SearchArtist:SetArtistSearched":           searched,
	"internal/acquire/series.go:(*Service).AutoSeries:SetEpisodeSearched":           searched,
	"internal/acquire/series.go:(*Service).AutoSeries:SetSeriesSearched":            searched,
	"internal/acquire/series.go:(*Service).ManualSeries:SetSeriesSearched":          searched,
	"internal/acquire/series.go:(*Service).searchEpisodes:SetEpisodeSearched":       searched,
	"internal/acquire/seriesjobs.go:(*Jobs).upgradeSeries:SetEpisodeSearched":       searched,
	"internal/bulk/jobs.go:(*Service).recheck:ResetFilmLastSearch":                  "asks for a film to be searched sooner: lost, it is searched at its usual time",
	"internal/subtitles/pipeline.go:(*Service).recordSearch:RecordSubtitleSearch":   searched,

	// A held release for a title that is gone or no longer monitored: every
	// pass over held releases checks that again first, so it is never
	// grabbed, and clearing it is tried again.
	"internal/acquire/acquire.go:(*Service).dropUnmonitored:ClearPendingForItem":      heldRelease,
	"internal/acquire/acquire.go:(*Service).processPending:ClearPendingForItem":       heldRelease,
	"internal/acquire/music.go:(*Service).processPendingAlbum:ClearPendingForItem":    heldRelease,
	"internal/acquire/series.go:(*Service).processPendingEpisode:ClearPendingForItem": heldRelease,
	"internal/library/series.go:(*Series).Delete:ClearPendingForItem":                 heldRelease,
	"internal/downloads/service.go:(*Service).Grab:ClearPendingForItem":               "a held release for a title just grabbed: judged again when its wait ends, it is refused while this one is queued, or taken only as an upgrade, as it would have been",

	// Last seen, last used: shown, not acted on.
	"internal/auth/auth.go:(*Service).FromAPIKey:TouchAPIKey":     lastSeen,
	"internal/auth/auth.go:(*Service).FromSession:TouchUserSeen":  lastSeen,
	"internal/auth/auth.go:(*Service).newSession:TouchUserSeen":   lastSeen,
	"internal/users/users.go:(*Service).Touch:TouchUserSeen":      lastSeen,
	"internal/auth/auth.go:(*Service).SignInUser:ClearIPFailures": "an address's failed sign-ins before a good one: they age out by themselves",

	// Caches and markers that are looked up again when missing.
	"internal/app/films.go:(*dbCache).Put:PutCache":                        "a cache of a provider's answer: missing, it is asked again",
	"internal/api/handlers_music.go:(*Server).GetAlbumCover:SetAlbumCover": "the album has no cover: unrecorded, the Cover Art Archive is asked again",
	"internal/library/music.go:(*Music).FetchCovers:SetAlbumCover":         "whether a cover was fetched: unrecorded, it is fetched again",
	"internal/app/collections.go:(*App).filmCollections:SetFilmCollection": "TMDB no longer has the film: unrecorded, it is looked up again",
	"internal/app/rescore.go:(*App).rescoreFiles:SaveJSON":                 "the one-time rescore ran: unrecorded, it runs again, which changes nothing",
	"internal/autopilot/heal.go:(*Service).RecycleFallback:SaveJSON":       "a fallback recycle bin offered: unrecorded, it is offered again",
	"internal/mediaserver/service.go:(*Service).PlayLinks:PutServerItem":   "where a title is on the media server: unrecorded, it is found again",
	"internal/found/found.go:(*Service).suggest:SetFoundMatch":             "a suggested match for a folder: unrecorded, the next look suggests it again",
	"internal/library/series.go:(*Series).Refresh:SetSeriesZone":           "the series' time zone, from its country: unset, the next refresh sets it",
	"internal/library/music.go:(*Music).RefreshWith:UpdateAlbumMetadata":   "an album's title and dates from MusicBrainz: unsaved, the next refresh saves them",

	// Status and notes on a screen, written again on the next check.
	"internal/mediaserver/service.go:(*Service).ConnectJellyfin:SetMediaServerCheck":           status,
	"internal/mediaserver/service.go:(*Service).ConnectPlex:SetMediaServerCheck":               status,
	"internal/mediaserver/service.go:(*Service).Ping:SetMediaServerCheck":                      status,
	"internal/mediaserver/service.go:(*Service).Test:SetMediaServerCheck":                      status,
	"internal/mediaserver/service.go:(*Service).RefreshFiles:SetMediaServerRefresh":            status,
	"internal/notify/dispatch.go:(*Service).Deliver:SetNotifyChannelResult":                    status,
	"internal/notify/dispatch.go:(*Service).SendTest:SetNotifyChannelResult":                   status,
	"internal/indexers/health.go:(*Service).recordCall:AddIndexerStat":                         "one call's timing for the indexer's stats: one fewer in the average",
	"internal/indexers/health.go:(*Service).recordCall:SetIndexerStatusReason":                 status,
	"internal/indexers/search.go:(*Service).RSS:UpsertIndexerStatus":                           "the newest release an RSS sync saw: the next sync looks at the same releases again, and what was grabbed is queued already",
	"internal/subtitles/providers.go:(*Service).SaveProvider:SetSubtitleProviderStatus":        status,
	"internal/subtitles/providers.go:(*Service).noteResult:SetSubtitleProviderQuota":           "a provider's quota as it last said: its next answer says it again",
	"internal/subtitles/providers.go:(*Service).noteResult:SetSubtitleProviderStatus":          "a provider's state as it last answered: its next answer says it again",
	"internal/subtitles/pipeline.go:(*Service).downloadAndPlace:CountSubtitleProviderDownload": "a count of today's downloads for the screen: the provider keeps its own",
	"internal/subtitles/state.go:(*Service).jobResync:SetSubtitleSync":                         "the subtitle's sync state on its screen: the file is right either way, and the next resync records it",
	"internal/downloads/service.go:(*Service).cleanUp:SetDownloadCleanup":                      "what became of a download after its import, as a note: the download itself is done",
	"internal/downloads/service.go:(*Service).setCleanup:SetDownloadCleanup":                   "what became of a download after its import, as a note: the download itself is done",
	"internal/downloads/service.go:(*Service).setCleanup:SetHistoryCleanup":                    "the same note on History's lines",
	"internal/migrate/service.go:(*Service).runJob:SaveMigrateProgress":                        "the import's progress, saved every quarter second: the next one saves it",
	"internal/autopilot/heal.go:(*Service).Imported:SetDownloadHeal":                           "an import's tries, after it imported: nothing books another",
	"internal/autopilot/stalled.go:(*Service).resolveStalled:SetDownloadRescue":                "the card's state, just before the download is removed by the rescue",
	"internal/autopilot/stalled.go:(*Service).resolveStalled:SetDownloadStall":                 "when it stalled: unreset, the download is asked about again sooner",
	"internal/forecast/storm.go:(*Service).Evaluate:ClearStormWarning":                         "a warning whose problem is gone: the next evaluation clears it",
	"internal/forecast/storm.go:(*Service).Evaluate:DeleteOldStormWarnings":                    "tidying warnings older than a week: the next evaluation does",

	// History lines: the record of what happened; the thing itself is done.
	"internal/downloads/service.go:(*Service).failWith:AddHistory": history,
	"internal/importer/importer.go:(*Importer).Import:AddHistory":  history,
	"internal/found/found.go:(*Service).history:AddHistory":        history,
	"internal/subtitles/history.go:(*Service).history:AddHistory":  history,

	// Guard marks for torrents the VPN guard paused: a mark left only makes
	// the guard resume a torrent that is running already.
	"internal/autopilot/vpn.go:(*Service).resumeAll:DeleteVPNPaused":         vpnMark,
	"internal/downloads/service.go:(*Service).PauseTorrent:DeleteVPNPaused":  vpnMark,
	"internal/downloads/service.go:(*Service).PauseTorrents:DeleteVPNPaused": vpnMark,

	// Subtitle rows for files no longer there: every refresh removes them.
	"internal/subtitles/service.go:(*Service).refresh:DeleteSubtitleFile":            goneFile,
	"internal/subtitles/service.go:(*Service).syncEmbedded:DeleteSubtitleFile":       "an embedded track the file no longer has: the next refresh removes it",
	"internal/subtitles/state.go:(*Service).ResolveProblem:DeleteSubtitleFile":       goneFile,
	"internal/subtitles/pipeline.go:(*Service).downloadAndPlace:ClearSubtitleSearch": "the last search's result for a subtitle now placed: the subtitle is what is shown",
}

const (
	searched    = "when it was last searched: lost, it is searched again a little sooner"
	heldRelease = "a held release for a title gone or no longer monitored: each pass checks that first, so it is never grabbed, and clears it again"
	lastSeen    = "when it was last seen or used: shown, never acted on"
	status      = "a status or note on a screen: the next check writes it again"
	history     = "a line in History, the record of what happened: the thing itself is done and recorded on its own row"
	vpnMark     = "the VPN guard's mark on a torrent: left, it only resumes a torrent that is running already"
	goneFile    = "a subtitle row whose file is gone: every refresh removes such rows"
)

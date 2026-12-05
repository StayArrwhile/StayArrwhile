package itemlock_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// F35 stage 2, item 6, over the review's lessons (items 156–160): every
// path that writes a title's files takes the app's one turn per title
// (App.Items), shared by searches, imports, moves, subtitles and removals.
// Two locks for one title let a search grab a film again while its import
// committed (D-9); a subtitle written during a move stayed in the old
// folder (M-2); a title removed during its copy left the copy behind (M-3).
//
// The test finds every function outside tests and generated code that
// writes a title's file records (its files, its subtitles, its folder),
// and each must be placed in the table below: it takes the turn itself,
// or it is reached only through functions that do (each of them a row
// too), or it says why it needs none. A new writer fails the test until
// it is placed; a writer whose turn goes missing fails it too.

// The queries that write a title's file records.
var writes = regexp.MustCompile(`^(SetFilmFile|SetEpisodeFile|SetEpisodesFile|SetTrackFile|CreateMediaFile|DeleteMediaFile|UpsertSubtitleFile|DeleteSubtitleFile|MoveMediaFilePaths|MoveSubtitleFilePaths|SetFilmFolder|SetSeriesFolder|SetArtistFolder|ClearTrackFile|ClearFilmFile|ClearEpisodeFile)$`)

// Raw SQL that writes the same tables.
var rawWrites = regexp.MustCompile(`(?i)(INSERT INTO|UPDATE|DELETE FROM)\s+(media_files|subtitle_files)\b`)

// rule places a function: lock is a call its own body makes to take the
// turn; through lists the only functions that may call it (found by the
// calls pattern, in its own package when it's unexported), each a row of
// its own; safe says why it needs no turn.
type rule struct {
	lock    string
	through []string
	calls   string
	safe    string
}

const (
	setupSafe = "the *arr importer: runs once, at setup, before any search, import or move can"
)

var placed = map[string]rule{
	// Searches, grabs and imports (item 157 D-9).
	"importer.(Importer).run":          {lock: "items().Lock("},
	"importer.(Importer).importFilm":   {through: []string{"importer.(Importer).run"}, calls: `\.importFilm\(`},
	"importer.(Importer).importSeries": {through: []string{"importer.(Importer).run"}, calls: `\.importSeries\(`},
	"importer.(Importer).importAlbum":  {through: []string{"importer.(Importer).run"}, calls: `\.importAlbum\(`},
	// The disk scan: its transaction re-checks against an import (R2-6),
	// and the turn against a move, which renames a folder before it
	// records the new path.
	"acquire.(Jobs).dropMissing":            {through: []string{"acquire.(Jobs).dropMissingFilmFile", "acquire.(Jobs).dropMissingEpisodeFile"}, calls: `\.dropMissing\(`},
	"acquire.(Jobs).dropMissingEpisodeFile": {lock: "items().TryLock("},
	"acquire.(Jobs).dropMissingFilmFile":    {lock: "items().TryLock("},

	// Moves (item 104; M-1, M-2).
	"bulk.(mover).one":       {lock: "lockTitle("},
	"bulk.(mover).across":    {through: []string{"bulk.(mover).one"}, calls: `\.across\(`},
	"bulk.(Service).repoint": {through: []string{"bulk.(mover).one", "bulk.(mover).across"}, calls: `\.repoint\(`},

	// Removals (M-3).
	"api.(Server).DeleteFilm":         {lock: "Removing("},
	"api.(Server).DeleteSeries":       {lock: "Removing("},
	"api.(Server).DeleteArtist":       {lock: "Removing("},
	"radarrv3.(Handler).deleteMovie":  {lock: "Removing("},
	"sonarrv3.(Handler).deleteSeries": {lock: "Removing("},
	"bulk.(Service).remove":           {lock: "Do.Removing("},
	"app.(App).buildBulk":             {safe: "builds Do.DeleteFilm, DeleteSeries and DeleteArtist, which only bulk.(Service).remove calls, after Do.Removing"},
	"requests.(Service).Undo":         {lock: "Removing"},
	"found.(Service).undoFilm":        {safe: "takes out a film Found on disk added a moment before, whose file couldn't follow; nothing else has its id yet"},
	"library.(Films).Delete":          {through: []string{"api.(Server).DeleteFilm", "radarrv3.(Handler).deleteMovie", "app.(App).buildBulk", "requests.(Service).Undo", "found.(Service).undoFilm"}, calls: `\.Films\.Delete\b`},
	"library.(Series).Delete":         {through: []string{"api.(Server).DeleteSeries", "sonarrv3.(Handler).deleteSeries", "app.(App).buildBulk", "requests.(Service).Undo"}, calls: `\.Series\.Delete\b`},
	"library.(Music).Delete":          {through: []string{"api.(Server).DeleteArtist", "app.(App).buildBulk"}, calls: `\.Music\.Delete\b`},

	// Subtitles (M-2).
	"subtitles.(Service).place":          {lock: "titleTurn("},
	"subtitles.(Service).ResolveProblem": {lock: "titleTurn("},
	"subtitles.(Service).refresh":        {lock: "Items.TryLock("},
	"subtitles.(Service).syncEmbedded":   {safe: "embedded tracks' rows: no path, keyed by the file's own record and stream, which a move leaves as they are"},

	// Music's track links (core's D-9 neighbour note).
	"library.(Music).RefreshWith":         {lock: "albumTurn("},
	"library.(Music).refreshCompilations": {lock: "albumTurn("},
	"library.(Music).FitToFiles":          {lock: "albumTurn("},
	"library.(Music).ChooseRelease":       {lock: "albumTurn("},
	"library.(Music).saveReleases":        {through: []string{"library.(Music).RefreshWith", "library.(Music).refreshCompilations"}, calls: `\.saveReleases\(`},
	"library.(Music).adoptFiles":          {through: []string{"library.(Music).RefreshWith", "library.(Music).refreshCompilations", "library.(Music).FitToFiles"}, calls: `\.adoptFiles\(`},
	"library.dropStaleTracks":             {through: []string{"library.(Music).saveReleases"}, calls: `\bdropStaleTracks\(`},
	"library.relinkFiles":                 {through: []string{"library.(Music).saveReleases", "library.(Music).UseRelease"}, calls: `\brelinkFiles\(`},
	"library.(Music).UseRelease":          {through: []string{"library.(Music).ChooseRelease", "library.(Music).FitToFiles", "importer.(Importer).importAlbum"}, calls: `\.UseRelease\(`},

	// Found on disk (core's 6ef29cd, D-9's class).
	"found.(Service).linkFilm":         {lock: "s.turn("},
	"found.(Service).linkEpisodes":     {lock: "s.turn("},
	"found.(Service).recordAlbumFiles": {lock: "s.turn("},

	// The music inbox: filing an album, and undoing it, in the album's turn.
	"inbox.(Service).file":   {lock: "s.turn("},
	"inbox.(Service).record": {through: []string{"inbox.(Service).file"}, calls: `\.record\(`},
	"inbox.(Service).Undo":   {lock: "s.turn("},

	// Before anything runs.
	"migrate.(Service).consumeOneArtist": {safe: setupSafe},
	"migrate.(Service).consumeOneSeries": {safe: setupSafe},
	"migrate.(execution).linkFile":       {safe: setupSafe},
	"fixtures.DemoFilms":                 {safe: "the demo library, seeded before the app serves anything"},
}

// fn is one function in the source: where it is, whether it writes, and
// the turns it takes.
type fn struct {
	name, pkg, file string
	short           string // its own name, without package or receiver
	method          bool
	from, to        int // lines
	body            string
	writes          bool
	turns           []turnCall
}

// turnCall is a call that takes a title's turn.
type turnCall struct {
	what     string
	line     int
	inLoop   bool
	released bool // its loop calls unlock() in the same pass
}

// takesTurn matches a call that takes a title's turn: the lock's own
// methods on the app's Items, and the helpers built on them.
func takesTurn(pkg string, c *ast.CallExpr) (string, bool) {
	// "turn" is acquire's helper, and Undo's in requests; other packages'
	// turns (MusicBrainz's pacing, the file-facts reader) aren't a title's.
	titleTurnPkg := pkg == "acquire" || pkg == "requests" || pkg == "found"
	switch f := c.Fun.(type) {
	case *ast.Ident:
		switch f.Name {
		case "titleTurn", "albumTurn", "removingTurn", "lockTitle":
			return f.Name, true
		case "turn":
			return f.Name, titleTurnPkg
		}
	case *ast.SelectorExpr:
		switch f.Sel.Name {
		case "titleTurn", "albumTurn", "removingTurn", "lockTitle", "Removing", "LockItem":
			return f.Sel.Name, true
		case "turn":
			return f.Sel.Name, titleTurnPkg
		case "Lock", "LockWithin", "TryLock":
			if x, ok := f.X.(*ast.SelectorExpr); ok && x.Sel.Name == "Items" {
				return "Items." + f.Sel.Name, true
			}
			if x, ok := f.X.(*ast.CallExpr); ok {
				if s, ok := x.Fun.(*ast.SelectorExpr); ok && s.Sel.Name == "items" {
					return "items()." + f.Sel.Name, true
				}
			}
		}
	}
	return "", false
}

// inspectTurns fills x.turns and x.calls from a function body.
func inspectTurns(fset *token.FileSet, body *ast.BlockStmt, x *fn) {
	var walk func(n ast.Node, loop ast.Node)
	walk = func(n ast.Node, loop ast.Node) {
		ast.Inspect(n, func(m ast.Node) bool {
			switch c := m.(type) {
			case *ast.ForStmt:
				if m != n {
					walk(c.Body, c)
					return false
				}
			case *ast.RangeStmt:
				if m != n {
					walk(c.Body, c)
					return false
				}
			case *ast.CallExpr:
				if what, ok := takesTurn(x.pkg, c); ok {
					tc := turnCall{what: what, line: fset.Position(c.Pos()).Line, inLoop: loop != nil}
					if loop != nil {
						ast.Inspect(loop, func(u ast.Node) bool {
							if uc, ok := u.(*ast.CallExpr); ok {
								if id, ok := uc.Fun.(*ast.Ident); ok && id.Name == "unlock" && len(uc.Args) == 0 {
									tc.released = true
								}
							}
							return true
						})
					}
					x.turns = append(x.turns, tc)
				}
			}
			return true
		})
	}
	walk(body, nil)
}

// source parses every non-test, non-generated Go file under internal/.
func source(t *testing.T) []fn {
	t.Helper()
	fset := token.NewFileSet()
	var out []fn
	err := filepath.WalkDir(filepath.Join(".."), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return err
		}
		slash := filepath.ToSlash(p)
		if strings.Contains(slash, "/gen/") || strings.Contains(slash, "/testfakes/") {
			return nil
		}
		src, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		f, err := parser.ParseFile(fset, p, src, 0)
		if err != nil {
			return err
		}
		for _, decl := range f.Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			name := f.Name.Name + "." + fd.Name.Name
			if fd.Recv != nil && len(fd.Recv.List) == 1 {
				typ := fd.Recv.List[0].Type
				if st, ok := typ.(*ast.StarExpr); ok {
					typ = st.X
				}
				if id, ok := typ.(*ast.Ident); ok {
					name = f.Name.Name + ".(" + id.Name + ")." + fd.Name.Name
				}
			}
			x := fn{name: name, pkg: f.Name.Name, file: slash, short: fd.Name.Name, method: fd.Recv != nil,
				from: fset.Position(fd.Pos()).Line, to: fset.Position(fd.End()).Line,
				body: string(src[fset.Position(fd.Body.Pos()).Offset:fset.Position(fd.Body.End()).Offset])}
			inspectTurns(fset, fd.Body, &x)
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				switch c := n.(type) {
				case *ast.CallExpr:
					if sel, ok := c.Fun.(*ast.SelectorExpr); ok && writes.MatchString(sel.Sel.Name) {
						x.writes = true
					}
				case *ast.BasicLit:
					if c.Kind == token.STRING && rawWrites.MatchString(c.Value) {
						x.writes = true
					}
				}
				return !x.writes
			})
			out = append(out, x)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestEveryWriterTakesTheTitlesTurn(t *testing.T) {
	fns := source(t)
	byName := map[string]fn{}
	for _, f := range fns {
		byName[f.name] = f
	}
	writers := 0
	for _, f := range fns {
		if !f.writes {
			continue
		}
		writers++
		if _, ok := placed[f.name]; !ok {
			t.Errorf("%s (%s) writes a title's file records but isn't placed: take the title's turn (App.Items), or add it to the table with why it needs none", f.name, f.file)
		}
	}
	if writers < 20 {
		t.Fatalf("found only %d writers: the scan is broken", writers)
	}
	names := make([]string, 0, len(placed))
	for name := range placed {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		r := placed[name]
		f, ok := byName[name]
		if !ok {
			t.Errorf("the table places %s, which isn't in the source any more", name)
			continue
		}
		switch {
		case r.lock != "":
			if !strings.Contains(f.body, r.lock) {
				t.Errorf("%s no longer calls %s: it writes a title's files without its turn", name, r.lock)
			}
		case len(r.through) > 0:
			for _, via := range r.through {
				if _, ok := placed[via]; !ok {
					t.Errorf("%s is reached through %s, which isn't placed itself", name, via)
				}
			}
			re := regexp.MustCompile(r.calls)
			exported := strings.ToUpper(name[strings.LastIndex(name, ".")+1:][:1]) == name[strings.LastIndex(name, ".")+1:][:1]
			for _, caller := range fns {
				if caller.name == name || (!exported && caller.pkg != f.pkg) || !re.MatchString(caller.body) {
					continue
				}
				if !slices.Contains(r.through, caller.name) {
					t.Errorf("%s calls %s, which writes a title's files, outside the title's turn: take it there, or reach it through %v", caller.name, name, r.through)
				}
			}
		case r.safe == "":
			t.Errorf("%s has an empty row", name)
		}
	}
}

// TestTurnsInALoopAreOrdered: turns wait without end (a move holds one
// for hours), so a path that takes more than one title's turn takes them
// in id order, as moves do, or one at a time, releasing each before the
// next; otherwise two such paths can wait on each other for good. A turn
// taken in a loop: the function sorts the ids first, or the loop gives
// each turn back (unlock()) before the next. A turn taken while another is
// held, through any path, is the order check's (order.go), which the app's
// tests switch on (internal/app's TestMain).
func TestTurnsInALoopAreOrdered(t *testing.T) {
	loops := 0
	for _, f := range source(t) {
		for _, tc := range f.turns {
			if !tc.inLoop {
				continue
			}
			loops++
			if !tc.released && !strings.Contains(f.body, "sort.Slice(") && !strings.Contains(f.body, "slices.Sort(") {
				t.Errorf("%s:%d takes turns in a loop (%s) without sorting the ids first or giving each back before the next", f.file, tc.line, tc.what)
			}
		}
	}
	// A move's artist, a removal's albums, a music refresh.
	if loops < 3 {
		t.Fatalf("found %d turns taken in loops: the scan is broken", loops)
	}
}

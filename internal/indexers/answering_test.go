package indexers

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Item 165, over item 118's class (stability rule 8): every place that says
// how many indexers answer uses one definition. The table in
// testdata/indexers/answering.json places every state and reason the server
// can produce; the web's online() test reads the same table.

type answeringRow struct {
	State     string `json:"state"`
	Reason    string `json:"reason"`
	Answering bool   `json:"answering"`
	Standing  string `json:"standing"`
}

func answeringTable(t *testing.T) []answeringRow {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "indexers", "answering.json"))
	if err != nil {
		t.Fatal(err)
	}
	var d struct{ Rows []answeringRow }
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	return d.Rows
}

// packageConsts are the string constants of this package named prefix…,
// read from its source, so a new state or reason is found without anyone
// listing it.
func packageConsts(t *testing.T, prefix string) []string {
	t.Helper()
	fset := token.NewFileSet()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		af, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(af, func(n ast.Node) bool {
			vs, ok := n.(*ast.ValueSpec)
			if !ok {
				return true
			}
			for i, name := range vs.Names {
				if !strings.HasPrefix(name.Name, prefix) || i >= len(vs.Values) {
					continue
				}
				if lit, ok := vs.Values[i].(*ast.BasicLit); ok && lit.Kind == token.STRING {
					v, _ := strconv.Unquote(lit.Value)
					out = append(out, v)
				}
			}
			return true
		})
	}
	slices.Sort(out)
	return out
}

func TestEveryStateIsPlaced(t *testing.T) {
	states := packageConsts(t, "State")
	reasons := append([]string{""}, packageConsts(t, "Reason")...)
	if len(states) < 7 || len(reasons) < 7 {
		t.Fatalf("read %v and %v from the source", states, reasons)
	}
	rows := answeringTable(t)
	byKey := map[[2]string]answeringRow{}
	for _, r := range rows {
		if !slices.Contains(states, r.State) || !slices.Contains(reasons, r.Reason) {
			t.Errorf("the table has a state or reason the server can't produce: %+v", r)
		}
		byKey[[2]string{r.State, r.Reason}] = r
	}
	standing := map[Standing]string{StandingUp: "up", StandingResting: "resting", StandingWaiting: "waiting", StandingOff: "off"}
	for _, s := range states {
		for _, r := range reasons {
			row, ok := byKey[[2]string{s, r}]
			if !ok {
				t.Errorf("state %q with reason %q isn't placed in testdata/indexers/answering.json", s, r)
				continue
			}
			if got := Answering(s, r); got != row.Answering {
				t.Errorf("Answering(%q, %q) = %v, the table says %v", s, r, got, row.Answering)
			}
			if got := standing[StandingOf(true, s, r)]; got != row.Standing {
				t.Errorf("StandingOf(on, %q, %q) = %s, the table says %s", s, r, got, row.Standing)
			}
			if StandingOf(false, s, r) != StandingOff {
				t.Errorf("a switched-off indexer in %q counts as on", s)
			}
		}
	}
}

// The API's enums are the same states and reasons.
func TestTheAPIKnowsEveryState(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "api", "openapi.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	spec := string(b)
	i := strings.Index(spec, "\n    IndexerStatus:")
	if i < 0 {
		t.Fatal("no IndexerStatus in openapi.yaml")
	}
	block := spec[i : i+800]
	enum := func(field string) []string {
		m := regexp.MustCompile(`\n\s+` + field + `:(?:[^\n]*\n){0,4}?[^\n]*?enum: \[([^\]]*)\]`).FindStringSubmatch(block)
		if m == nil {
			t.Fatalf("no %s enum", field)
		}
		var out []string
		for _, v := range strings.Split(m[1], ",") {
			out = append(out, strings.Trim(strings.TrimSpace(v), `"`))
		}
		slices.Sort(out)
		return out
	}
	if got, want := enum("state"), packageConsts(t, "State"); !slices.Equal(got, want) {
		t.Errorf("openapi.yaml's states %v, the server's %v", got, want)
	}
	reasons := append([]string{""}, packageConsts(t, "Reason")...)
	slices.Sort(reasons)
	if got := enum("reason"); !slices.Equal(got, reasons) {
		t.Errorf("openapi.yaml's reasons %v, the server's %v", got, reasons)
	}
}

// Nobody decides for themselves: a state is set through its constant here,
// and no code outside this package compares an indexer's state with a
// literal state word (the summary, the digest and System health each did).
func TestNoOneElseDecidesWhatAnswers(t *testing.T) {
	words := `"(healthy|slow|failing|backoff|needs_you|limited|disabled)"`
	set := regexp.MustCompile(`\.State(,[^=\n]*)?\s*=\s*` + words + `|State:\s*` + words)
	compare := regexp.MustCompile(`Status\.State\s*[!=]=\s*` + words + `|case\s+` + words + `\s*[,:]`)
	root := filepath.Join("..")
	var found []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return err
		}
		if strings.Contains(filepath.ToSlash(p), "/gen/") {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		inHere := filepath.Dir(p) == "."
		for n, line := range strings.Split(string(b), "\n") {
			if inHere && set.MatchString(line) {
				found = append(found, p+":"+strconv.Itoa(n+1)+" sets a state with a literal: "+strings.TrimSpace(line))
			}
			if !inHere && compare.MatchString(line) && strings.Contains(strings.ToLower(string(b)), "indexer") {
				found = append(found, p+":"+strconv.Itoa(n+1)+" decides from a literal state: "+strings.TrimSpace(line))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(found) > 0 {
		t.Errorf("use indexers.Answering, StandingOf or Count, and the State constants:\n%s", strings.Join(found, "\n"))
	}
}

func TestCountAddsUp(t *testing.T) {
	var ixs []Indexer
	for i, r := range answeringTable(t) {
		ixs = append(ixs, Indexer{Enabled: i%5 != 0, Status: Status{State: r.State, Reason: r.Reason}})
	}
	c := Count(ixs)
	on := 0
	for _, ix := range ixs {
		if ix.Enabled && ix.Status.State != StateDisabled {
			on++
		}
	}
	if c.On() != on || c.On()+c.Off != len(ixs) || c.Up == 0 || c.Resting == 0 || c.Waiting == 0 {
		t.Fatalf("tally %+v (on %d) for %d indexers, %d switched on", c, c.On(), len(ixs), on)
	}
}

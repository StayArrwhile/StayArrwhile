package backup

import (
	"context"
	"sort"
	"strings"
	"testing"
)

// Field notes item 139: backups of one kind taken in the same second are
// named …-manual.zip, …-manual-2.zip, …-manual-3.zip. Pruning sorted the
// names as strings, and '-' sorts before '.', so with keep 1 it deleted the
// backup it had just written and kept the oldest; the off-site copy of the
// new one then failed.
func TestPruneKeepsTheNewestOfOneSecond(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	w.svc.Keep = func(context.Context) int { return 1 }
	var last Info
	for i := 0; i < 4; i++ { // the fake clock stands still: one second
		b, _, err := w.svc.Take(ctx, KindManual, "")
		if err != nil {
			t.Fatal(err)
		}
		last = b
	}
	list, err := w.svc.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Name != last.Name {
		var got []string
		for _, b := range list {
			got = append(got, b.Name)
		}
		t.Fatalf("kept %v, want the one just written, %s", got, last.Name)
	}
}

func TestBackupNamesOrderOldestFirst(t *testing.T) {
	names := []string{
		"stayarrwhile-20261202-082040-manual-10.zip",
		"stayarrwhile-20261202-082040-manual-2.zip",
		"stayarrwhile-20261202-082041-manual.zip",
		"stayarrwhile-20261202-082040-manual.zip",
		"stayarrwhile-20261201-082040-manual-3.zip",
	}
	sort.Slice(names, func(i, j int) bool { return olderName(names[i], names[j]) })
	want := "stayarrwhile-20261201-082040-manual-3.zip stayarrwhile-20261202-082040-manual.zip stayarrwhile-20261202-082040-manual-2.zip " +
		"stayarrwhile-20261202-082040-manual-10.zip stayarrwhile-20261202-082041-manual.zip"
	if got := strings.Join(names, " "); got != want {
		t.Fatalf("order\n%s\nwant\n%s", got, want)
	}
}

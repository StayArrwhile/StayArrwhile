package app_test

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/app"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers/cardigann"
)

// The indexer definitions from Prowlarr/Indexers ship as their own files,
// beside the program, and are read from their folder at start. Without the
// folder, StayArrwhile says so in plain words, with what to do, in the log
// and on Settings · Indexers; its own definitions (built in) still load.
func TestMissingIndexerDefinitionsSaySo(t *testing.T) {
	t.Parallel()
	gone := filepath.Join(t.TempDir(), "indexer-definitions")
	h := bootWith(t, t.TempDir(), func(o *app.Options) { o.IndexerDefinitions = gone })
	c := h.client()
	createOwner(t, c)
	var list struct {
		Definitions []struct{ ID, Source string }
		Problems    []struct{ File, Problem string }
	}
	expect(t, c.do("POST", "/api/v1/indexers/definitions/reload", nil, &list), http.StatusOK)
	if len(list.Problems) != 1 || list.Problems[0].File != gone || list.Problems[0].Problem != cardigann.MissingWords(gone) {
		t.Fatalf("problems %+v, want the missing folder in plain words", list.Problems)
	}
	if len(list.Definitions) != 1 || list.Definitions[0].ID != "ext-to" {
		t.Errorf("definitions %+v, want StayArrwhile's own one (ext-to)", list.Definitions)
	}
	if logs := h.logs.String(); !strings.Contains(logs, `"level":"ERROR","msg":"the indexer definitions that come with StayArrwhile are missing"`) {
		t.Errorf("the missing folder isn't an error in the log:\n%s", filterLogs(h.logs))
	}
}

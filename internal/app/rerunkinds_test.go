package app_test

import (
	"testing"
)

// Item 159 A-2's class: every job that re-evaluates what has changed is a
// Rerun job (jobs.Kind.Rerun), so a change asked for while it runs is read
// by it, and one asked for while it finishes queues another run
// (jobs.TestAChangeWhileAJobFinishesRunsItAgain). A new job of this sort
// goes on this list.
func TestEveryJobThatReevaluatesOnChangeIsARerunJob(t *testing.T) {
	h := boot(t, t.TempDir())
	want := map[string]bool{
		"rescore_files":  true, // the files' scores, on a format or profile change (A-2)
		"storm_warnings": true, // the forecast's warnings, on a title or indexer change (A-2's neighbour)
		// A title's search, asked for again (a person's Search, the add's
		// search, an import that failed) while one is finishing: the request
		// joined it and never searched (item 168's
		// TestSearchDecidesOnTheFileAsItIsNow).
		"film_search": true, "series_search": true, "season_search": true, "episode_search": true,
		"album_search": true, "artist_search": true,
		// An import asked for while one for the download runs (Import anyway
		// pressed as its card comes up): it joined the run that raised the card,
		// which had read the download already, and was lost
		// (TestAnAnswerGivenWhileItsImportFinishesIsntLost).
		"import": true,
	}
	for _, k := range h.app.Jobs.Kinds() {
		if want[k.Name] != k.Rerun {
			t.Errorf("%s: Rerun is %v, want %v", k.Name, k.Rerun, want[k.Name])
		}
		delete(want, k.Name)
	}
	for name := range want {
		t.Errorf("no job kind %s", name)
	}
}

package downloads

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
)

// A person's answer on a held import's card belongs to the download: every
// status change on the way to its next try keeps it (Try again and the
// autopilot's retry, the import's claim, a restart mid-import, a failed
// try), and the queue shows a card only for a held download. The release
// review found the answers dropped by the autopilot's retry and a restart,
// so a card a person had answered came back.
func TestADownloadKeepsItsAnswersUntilItIsImported(t *testing.T) {
	ctx := context.Background()
	s, _, _ := statusWorld(t, "blocked")
	q := jobs.New(s.DB, s.Bus, s.Clock, s.Log, nil)
	q.Register(jobs.Kind{Name: "import", Pool: "import", Handler: func(context.Context, *jobs.Run) error { return nil }})
	s.Jobs = q
	card := `{"code":"recycle_failed","title":"Import paused: couldn't move the old file aside","answered":["doesnt_fit"],` +
		`"choices":[{"action":"retry"},{"action":"replace_delete"},{"action":"remove"}]}`
	if _, err := s.DB.SQL.ExecContext(ctx, `UPDATE downloads SET blocked_json = ? WHERE id = 1`, card); err != nil {
		t.Fatal(err)
	}
	answers := func(step string, want ...string) {
		t.Helper()
		d, err := s.DB.Q.GetDownload(ctx, 1)
		if err != nil {
			t.Fatal(err)
		}
		if got := Answered(d); !slices.Equal(got, want) {
			t.Errorf("%s: the download's answers are %v, want %v", step, got, want)
		}
		if d.Status != "blocked" && s.item(d, nil).Blocked != nil {
			t.Errorf("%s: a %s download shows a card: %s", step, d.Status, d.BlockedJson)
		}
	}
	// The autopilot's retry (no answer of its own).
	if ok, err := s.RetryImport(ctx, 1, ""); err != nil || !ok {
		t.Fatalf("retry: %v %v", ok, err)
	}
	answers("the autopilot's retry", "doesnt_fit")
	read, _ := s.DB.Q.GetDownload(ctx, 1)
	if ok, err := s.ClaimImport(ctx, read); err != nil || !ok {
		t.Fatalf("claim: %v %v", ok, err)
	}
	answers("the import's claim", "doesnt_fit")
	if n, err := s.ResumeImports(ctx); err != nil || n != 1 {
		t.Fatalf("resume: %d %v", n, err)
	}
	answers("a restart mid-import", "doesnt_fit")
	read, _ = s.DB.Q.GetDownload(ctx, 1)
	_, _ = s.ClaimImport(ctx, read)
	if _, err := s.ImportOutcome(ctx, 1, "blocked", "", card); err != nil {
		t.Fatal(err)
	}
	// A button the card doesn't offer (one pressed on the doesn't-fit card it
	// was before) answers nothing, and leaves the download held.
	if ok, err := s.RetryImport(ctx, 1, "import_anyway"); !errors.Is(err, ErrNotOffered) || ok || statusOf(t, s) != "blocked" {
		t.Fatalf("Import anyway on the recycle card: %v %v, status %s; want ErrNotOffered, still held", ok, err, statusOf(t, s))
	}
	answers("a button the card doesn't offer", "doesnt_fit")
	// Replace without keeping the old file answers the recycle card.
	if ok, err := s.RetryImport(ctx, 1, "replace_delete"); err != nil || !ok {
		t.Fatalf("answer: %v %v", ok, err)
	}
	answers("Replace without keeping the old file", "doesnt_fit", "recycle_failed")
	read, _ = s.DB.Q.GetDownload(ctx, 1)
	_, _ = s.ClaimImport(ctx, read)
	if _, err := s.ImportOutcome(ctx, 1, "completed", "the client didn't answer", Answers(Answered(read))); err != nil {
		t.Fatal(err)
	}
	answers("a try that failed", "doesnt_fit", "recycle_failed")
	// Answering the same card twice records it once.
	if got := WithAnswer([]string{"doesnt_fit"}, "doesnt_fit"); !slices.Equal(got, []string{"doesnt_fit"}) {
		t.Errorf("answered twice: %v", got)
	}
}

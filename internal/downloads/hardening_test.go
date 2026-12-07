package downloads

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/downloads/client"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
)

// hookClient is a download client that runs a hook when it is asked to
// remove a download, so a test can put another actor's step exactly there.
type hookClient struct {
	mu       sync.Mutex
	removes  int
	onRemove func()
}

func (c *hookClient) Test(context.Context) (string, error)                 { return "fake", nil }
func (c *hookClient) Add(context.Context, client.Add) (string, error)      { return "abc", nil }
func (c *hookClient) Items(context.Context, string) ([]client.Item, error) { return nil, nil }
func (c *hookClient) SetPaused(context.Context, string, bool) error        { return nil }
func (c *hookClient) Remove(context.Context, string, bool) error {
	c.mu.Lock()
	c.removes++
	hook := c.onRemove
	c.onRemove = nil // once
	c.mu.Unlock()
	if hook != nil {
		hook()
	}
	return nil
}

func (c *hookClient) removed() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.removes
}

func historyEvents(t *testing.T, s *Service, event string) int {
	t.Helper()
	var n int
	if err := s.DB.SQL.QueryRow("SELECT COUNT(*) FROM history WHERE event = ?", event).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestRemoveMarksTheDownloadBeforeTheClientForgetsIt (v0.2.3, hardening D2):
// Remove used to delete the torrent in the client first and mark the
// download removed afterwards. A poll in between saw an active download
// missing from the client, marked it failed, wrote that to history and
// searched again: a new grab for something the person had just removed.
func TestRemoveMarksTheDownloadBeforeTheClientForgetsIt(t *testing.T) {
	ctx := context.Background()
	s, cfg, read := statusWorld(t, "downloading")
	fc := &hookClient{}
	s.clients[cfg.ID] = fc
	fc.onRemove = func() {
		// The torrent is gone from the client; the poll that was already
		// under way now finds the download missing there.
		s.track(ctx, cfg, read, client.Item{}, false)
	}
	if err := s.Remove(ctx, read.ID, true, false, false); err != nil {
		t.Fatal(err)
	}
	if got := statusOf(t, s); got != "removed" {
		t.Errorf("status = %s, want removed", got)
	}
	if n := historyEvents(t, s, "failed"); n != 0 {
		t.Errorf("a download the person removed was also recorded as failed (%d history rows)", n)
	}
}

// TestOneImportAtATime (v0.2.3, hardening D3): the claim was a
// compare-and-set from whatever status the job read, so a second import job
// that read the row while the first was importing "claimed" it too
// (importing to importing), and a job that started after a Remove imported
// a removed download. Only a completed or blocked download can be claimed.
func TestOneImportAtATime(t *testing.T) {
	ctx := context.Background()
	s, _, read := statusWorld(t, "completed")
	if ok, err := s.ClaimImport(ctx, read); err != nil || !ok {
		t.Fatalf("first claim: %v %v", ok, err)
	}
	// A second job (Try again, or the album retry after a refresh) reads the
	// row now, while the first is importing.
	second, err := s.DB.Q.GetDownload(ctx, read.ID)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := s.ClaimImport(ctx, second); err != nil || ok {
		t.Errorf("a second job claimed a download that is being imported: %v %v", ok, err)
	}
	for _, status := range []string{"removed", "failed", "imported", "downloading", "queued", "paused"} {
		s, _, read := statusWorld(t, status)
		if ok, err := s.ClaimImport(ctx, read); err != nil || ok {
			t.Errorf("claimed a %s download for import: %v %v", status, ok, err)
		}
		if got := statusOf(t, s); got != status {
			t.Errorf("a refused claim changed %s to %s", status, got)
		}
	}
	// Blocked can be claimed: Try again.
	s, _, read = statusWorld(t, "blocked")
	if ok, err := s.ClaimImport(ctx, read); err != nil || !ok {
		t.Errorf("a blocked download couldn't be claimed: %v %v", ok, err)
	}
}

// TestRemoveAfterImportRunsOnce (v0.2.3, hardening D7): the import job
// (AfterImport) and the poller (cleanUp) could both decide to remove the
// same imported download from the client.
func TestRemoveAfterImportRunsOnce(t *testing.T) {
	ctx := context.Background()
	s, cfg, read := statusWorld(t, "imported")
	if _, err := s.DB.SQL.ExecContext(ctx, "UPDATE download_clients SET remove_completed = 1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.SQL.ExecContext(ctx, "UPDATE downloads SET cleanup = 'waiting', output_path = '/downloads/x'"); err != nil {
		t.Fatal(err)
	}
	cfg.RemoveCompleted = 1
	waiting, err := s.DB.Q.GetDownload(ctx, read.ID)
	if err != nil {
		t.Fatal(err)
	}
	fc := &hookClient{}
	s.clients[cfg.ID] = fc
	polled := make(chan struct{})
	fc.onRemove = func() {
		// While the import job is removing it, a poll that listed it as
		// waiting gets to it too.
		go func() {
			defer close(polled)
			s.cleanUp(ctx, cfg, waiting, client.Item{ID: "abc", SeedingDone: true, OutputPath: "/downloads/x"}, true, 0)
		}()
	}
	s.AfterImport(ctx, waiting, true)
	<-polled
	if n := fc.removed(); n != 1 {
		t.Errorf("the client was asked to remove the download %d times, want 1", n)
	}
	d, _ := s.DB.Q.GetDownload(ctx, read.ID)
	if d.Cleanup != "removed" {
		t.Errorf("cleanup = %q, want removed", d.Cleanup)
	}
}

// TestRetryImportOnlyWhenWaiting (v0.2.3, hardening D5): Try again, Import
// anyway and Replace checked the status, then wrote "completed" whatever it
// had become. Pressed while an import had just started, that reset a
// download that was importing and queued a second import beside the first.
func TestRetryImportOnlyWhenWaiting(t *testing.T) {
	ctx := context.Background()
	for status, want := range map[string]bool{"blocked": true, "completed": true, "importing": false, "removed": false, "imported": false, "downloading": false} {
		s, _, _ := statusWorld(t, status)
		ok, err := s.RetryImport(ctx, 1, false)
		if err != nil || ok != want {
			t.Errorf("retry a %s download: %v %v, want %v", status, ok, err, want)
		}
		after := status
		if want {
			after = "completed"
		}
		if got := statusOf(t, s); got != after {
			t.Errorf("retry on %s left %s, want %s", status, got, after)
		}
	}
}

// TestImportOutcomeKeepsARemove (v0.2.3, hardening D4): an import that ends
// blocked or failed wrote that status whatever the download had become, so
// a Remove pressed while the files were being placed was undone.
func TestImportOutcomeKeepsARemove(t *testing.T) {
	ctx := context.Background()
	s, _, read := statusWorld(t, "completed")
	if ok, _ := s.ClaimImport(ctx, read); !ok {
		t.Fatal("claim")
	}
	if err := s.Remove(ctx, 1, false, false, false); err != nil {
		t.Fatal(err)
	}
	for _, outcome := range []string{"blocked", "completed"} {
		if ok, err := s.ImportOutcome(ctx, 1, outcome, "No video file was found", `{"code":"no_video"}`); err != nil || ok {
			t.Errorf("outcome %s applied to a removed download: %v %v", outcome, ok, err)
		}
		if got := statusOf(t, s); got != "removed" {
			t.Errorf("after outcome %s: status %s, want removed kept", outcome, got)
		}
	}
	// Still importing: the outcome applies.
	s, _, read = statusWorld(t, "completed")
	_, _ = s.ClaimImport(ctx, read)
	if ok, err := s.ImportOutcome(ctx, 1, "blocked", "No video file was found", `{"code":"no_video"}`); err != nil || !ok || statusOf(t, s) != "blocked" {
		t.Errorf("an ordinary block wasn't recorded: %v %v %s", ok, err, statusOf(t, s))
	}
}

// TestInterruptedImportsResume (v0.2.3, hardening D3): a download left
// "importing" by a shutdown goes back to completed at start, with its
// import queued, because an import job no longer claims "importing".
func TestInterruptedImportsResume(t *testing.T) {
	ctx := context.Background()
	s, _, _ := statusWorld(t, "importing")
	q := jobs.New(s.DB, s.Bus, s.Clock, s.Log, nil)
	q.Register(jobs.Kind{Name: "import", Pool: "import", Handler: func(context.Context, *jobs.Run) error { return nil }})
	s.Jobs = q
	n, err := s.ResumeImports(ctx)
	if err != nil || n != 1 {
		t.Fatalf("resume: %d %v", n, err)
	}
	if got := statusOf(t, s); got != "completed" {
		t.Errorf("status = %s, want completed", got)
	}
	active, err := q.Active(ctx)
	if err != nil || len(active) != 1 || active[0].Kind != "import" {
		t.Errorf("queued jobs = %+v %v, want one import", active, err)
	}
	if n, _ := s.ResumeImports(ctx); n != 0 {
		t.Errorf("a second resume found %d", n)
	}
}

// TestImportOutcomeWaitsOutABusyDatabase (v0.2.3, hardening J3): only a
// completed or blocked download can be claimed for import, so an outcome
// that couldn't be saved because the database was busy would leave the
// download "importing" until the next restart. The write waits it out.
func TestImportOutcomeWaitsOutABusyDatabase(t *testing.T) {
	if testing.Short() {
		t.Skip("holds the write lock past the 5 s busy timeout")
	}
	ctx := context.Background()
	s, _, read := statusWorld(t, "completed")
	if ok, _ := s.ClaimImport(ctx, read); !ok {
		t.Fatal("claim")
	}
	conn, err := s.DB.SQL.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	freed := make(chan struct{})
	go func() {
		defer close(freed)
		time.Sleep(6 * time.Second) // longer than the 5 s busy timeout
		_, _ = conn.ExecContext(ctx, "COMMIT")
	}()
	ok, err := s.ImportOutcome(ctx, 1, "blocked", "No video file was found", `{"code":"no_video"}`)
	<-freed
	if err != nil || !ok {
		t.Fatalf("the outcome wasn't recorded once the database was free: %v %v", ok, err)
	}
	if got := statusOf(t, s); got != "blocked" {
		t.Errorf("status = %s, want blocked", got)
	}
}

package downloads

import (
	"context"
	"fmt"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/db"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
)

// ImportProgress is how far an import has got placing a download's files:
// a copy across filesystems can take minutes (field notes item 12).
type ImportProgress struct {
	Bytes    int64  `json:"bytes"`
	Total    int64  `json:"total"`
	SpeedBps int64  `json:"speedBps"`
	EtaS     int64  `json:"etaS"`
	Method   string `json:"method"` // copy | hardlink | move
	File     string `json:"file"`
	Files    int    `json:"files"`
	FileNo   int    `json:"fileNo"`
}

type importRun struct {
	p         ImportProgress
	started   time.Time
	published time.Time
}

// ReportImport records an import's progress and, at most once a second
// (and when it starts or ends), publishes the queue so Activity and the
// item's page update. done ends it.
func (s *Service) ReportImport(ctx context.Context, id int64, p ImportProgress, done bool) {
	now := s.Clock.Now()
	s.mu.Lock()
	if s.imports == nil {
		s.imports = map[int64]*importRun{}
	}
	run := s.imports[id]
	first := run == nil
	if first {
		run = &importRun{started: now}
		s.imports[id] = run
	}
	if el := now.Sub(run.started).Seconds(); el >= 1 && p.Bytes > 0 {
		p.SpeedBps = int64(float64(p.Bytes) / el)
		if p.SpeedBps > 0 && p.Total > p.Bytes {
			p.EtaS = (p.Total - p.Bytes) / p.SpeedBps
		}
	}
	run.p = p
	publish := first || done || now.Sub(run.published) >= time.Second
	if publish {
		run.published = now
	}
	if done {
		delete(s.imports, id)
	}
	s.mu.Unlock()
	if publish {
		s.publishQueue(ctx)
	}
}

func (s *Service) importProgress(id int64) (ImportProgress, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if run, ok := s.imports[id]; ok {
		return run.p, true
	}
	return ImportProgress{}, false
}

// ClaimImport marks a download as being imported, if its status is still
// the one read (d.Status). false means another import job, a person or a
// poll changed it first; the caller leaves it alone (field notes item 28).
//
// Only a completed or blocked download can be claimed (v0.2.3, hardening
// D3): a job that reads "importing" has met another job's claim, and one
// that reads removed, failed or downloading has nothing to import. An
// import cut short by a restart is put back to completed by ResumeImports.
// The download keeps its answers (answers.go).
func (s *Service) ClaimImport(ctx context.Context, d dbgen.Download) (bool, error) {
	if d.Status != "completed" && d.Status != "blocked" {
		return false, nil
	}
	answers, _ := carried(d, "")
	n, err := s.DB.Q.SetDownloadStatusFrom(ctx, dbgen.SetDownloadStatusFromParams{ID: d.ID, Status: "importing",
		BlockedJson: answers, Now: s.Clock.Now().UnixMilli(), FromStatus: d.Status})
	if err != nil {
		return false, fmt.Errorf("claim the download for import: %w", err)
	}
	return n == 1, nil
}

// ImportOutcome records how a claimed import ended when it didn't import:
// blocked (it needs a person; blockedJSON holds the choices) or completed
// (it failed and may be tried again; errText says why). It applies only if
// the download is still importing: a person may have removed it while the
// files were being placed, and that stands (v0.2.3, hardening D4). false
// means the status had changed and nothing was written.
func (s *Service) ImportOutcome(ctx context.Context, id int64, status, errText, blockedJSON string) (bool, error) {
	// A busy database must not leave the download "importing" with nothing
	// importing it (only a completed or blocked download can be claimed
	// again): wait it out.
	var n int64
	err := db.RetryBusy(ctx, importOutcomeWait, func() (err error) {
		n, err = s.DB.Q.SetDownloadStatusFrom(ctx, dbgen.SetDownloadStatusFromParams{ID: id, Status: status, Error: errText,
			BlockedJson: blockedJSON, Now: s.Clock.Now().UnixMilli(), FromStatus: "importing"})
		return err
	})
	if err != nil {
		return false, fmt.Errorf("record the import's outcome: %w", err)
	}
	return n == 1, nil
}

// importOutcomeWait is how long an import's outcome waits for a busy
// database. Past it, the download stays "importing" until the next start
// (ResumeImports).
const importOutcomeWait = 10 * time.Minute

// RetryImport puts a blocked (or failed-and-waiting) download back to
// completed so an import job can claim it: Try again, Import anyway and
// Replace. action is the button a person pressed on the card it is held on
// to answer it (import_anyway, replace_delete; "" for a try that answers
// nothing: Try again, the autopilot's): the card's code joins the answers the
// download carries (answers.go), and ErrNotOffered, with nothing changed,
// when the card on record has no such button. false means it isn't
// waiting to be imported any more (it is being imported right now, or was
// removed), so no second import must be queued (v0.2.3, hardening D5).
func (s *Service) RetryImport(ctx context.Context, id int64, action string) (bool, error) {
	d, err := s.DB.Q.GetDownload(ctx, id)
	if err != nil {
		return false, err
	}
	if d.Status != "blocked" && d.Status != "completed" {
		return false, nil
	}
	answers, err := carried(d, action)
	if err != nil {
		return false, err
	}
	n, err := s.DB.Q.SetDownloadStatusFrom(ctx, dbgen.SetDownloadStatusFromParams{ID: id, Status: "completed",
		BlockedJson: answers, Now: s.Clock.Now().UnixMilli(), FromStatus: d.Status})
	if err != nil {
		return false, fmt.Errorf("queue the import again: %w", err)
	}
	return n == 1, nil
}

// ResumeImports runs once at start, before the job workers: a download
// still marked importing was being imported when the app stopped. It goes
// back to completed and its import is queued again (the interrupted job is
// re-queued as well; whichever starts first claims it), with the answers it
// carries. It returns how many it found.
func (s *Service) ResumeImports(ctx context.Context) (int, error) {
	rows, err := s.DB.Q.ListActiveDownloads(ctx)
	if err != nil {
		return 0, fmt.Errorf("list downloads: %w", err)
	}
	n := 0
	for _, d := range rows {
		if d.Status != "importing" {
			continue
		}
		answers, _ := carried(d, "")
		changed, err := s.DB.Q.SetDownloadStatusFrom(ctx, dbgen.SetDownloadStatusFromParams{ID: d.ID, Status: "completed",
			BlockedJson: answers, Now: s.Clock.Now().UnixMilli(), FromStatus: "importing"})
		if err != nil {
			return n, fmt.Errorf("resume import of download %d: %w", d.ID, err)
		}
		if changed == 0 {
			continue
		}
		n++
		s.Log.Info("import interrupted by a restart; queued again", "download_id", d.ID, "title", d.Title)
		if s.Jobs != nil {
			if _, _, err := s.Jobs.Enqueue(ctx, "import", map[string]any{"downloadId": d.ID}, jobs.EnqueueOptions{Trigger: jobs.TriggerSystem, Priority: 5}); err != nil {
				s.Log.Warn("queue import", "download_id", d.ID, "err", err)
			}
		}
	}
	return n, nil
}

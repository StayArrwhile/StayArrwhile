package acquire

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db/dbtest"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
)

// TestDiskScanLeavesAnUpgradeImportedMeanwhile is audit R2-6 (field notes
// item 126): the disk scan read a film's file record, found the file gone
// (an upgrade import had just recycled it), and cleared the film's link,
// after the import had linked the new file in the meantime; the film read
// as missing and was downloaded again. With media_files ids reused, the
// new record could even have the old one's id. The scan now checks again
// inside one transaction and leaves an upgrade alone.
func TestDiskScanLeavesAnUpgradeImportedMeanwhile(t *testing.T) {
	ctx := context.Background()
	d := dbtest.Open(t)
	j := &Jobs{S: &Service{DB: d, Clock: clock.NewFake(time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}}
	folder := t.TempDir()
	oldPath := filepath.ToSlash(filepath.Join(folder, "Northlight (2024) [WEBDL-1080p].mkv"))
	newPath := filepath.ToSlash(filepath.Join(folder, "Northlight (2024) [Bluray-1080p].mkv"))
	if err := os.WriteFile(filepath.FromSlash(newPath), []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := d.SQL.ExecContext(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO quality_profiles (id, name, cutoff, items_json, created_at, updated_at) VALUES (1, 'Any', 1, '[]', 1, 1)`)
	exec(`INSERT INTO films (id, tmdb_id, title, sort_title, clean_title, profile_id, path, added_at) VALUES (1, 812001, 'Northlight', 'Northlight', 'northlight', 1, ?, 1)`, filepath.ToSlash(folder))
	exec(`INSERT INTO series (id, tmdb_id, title, sort_title, clean_title, profile_id, path, added_at) VALUES (1, 200, 'Undertow', 'Undertow', 'undertow', 1, ?, 1)`, filepath.ToSlash(folder))
	exec(`INSERT INTO episodes (id, series_id, season_number, episode_number) VALUES (1, 1, 1, 1)`)
	mk := func(kind, path string, item int64) dbgen.MediaFile {
		t.Helper()
		mf, err := d.Q.CreateMediaFile(ctx, dbgen.CreateMediaFileParams{Kind: kind, ItemID: item, Path: path, Size: 3, QualityID: 3, LanguagesJson: "[]", MediainfoJson: "{}", DateAdded: 1})
		if err != nil {
			t.Fatal(err)
		}
		return mf
	}
	// What the scan read: the old record, its file gone.
	old := mk("film", oldPath, 1)
	if err := d.Q.SetFilmFile(ctx, dbgen.SetFilmFileParams{ID: 1, FileID: &old.ID}); err != nil {
		t.Fatal(err)
	}
	// The import commits before the scan writes: the old record goes and
	// the new one (here with the old one's id) is linked.
	exec(`DELETE FROM media_files WHERE id = ?`, old.ID)
	nf := mk("film", newPath, 1)
	if nf.ID != old.ID {
		t.Logf("the new record didn't reuse the old id (%d, %d); the path check still has to hold", nf.ID, old.ID)
	}
	if err := d.Q.SetFilmFile(ctx, dbgen.SetFilmFileParams{ID: 1, FileID: &nf.ID}); err != nil {
		t.Fatal(err)
	}
	f, _ := d.Q.GetFilm(ctx, 1)
	dropped, err := j.dropMissingFilmFile(ctx, f, old)
	if err != nil {
		t.Fatal(err)
	}
	f, _ = d.Q.GetFilm(ctx, 1)
	if _, err := d.Q.GetMediaFile(ctx, nf.ID); dropped || f.FileID == nil || *f.FileID != nf.ID || err != nil {
		t.Fatalf("the scan undid the upgrade: dropped %v, film file %v, new record err %v", dropped, f.FileID, err)
	}

	// Episodes: the same, the new record linked meanwhile.
	oldEp := mk("episode", filepath.ToSlash(filepath.Join(folder, "Undertow - S01E01 [WEBDL-1080p].mkv")), 1)
	exec(`UPDATE episodes SET file_id = ? WHERE id = 1`, oldEp.ID)
	exec(`DELETE FROM media_files WHERE id = ?`, oldEp.ID)
	newEp := mk("episode", filepath.ToSlash(filepath.Join(folder, "Undertow - S01E01 [Bluray-1080p].mkv")), 1)
	exec(`UPDATE episodes SET file_id = ? WHERE id = 1`, newEp.ID)
	sr, _ := d.Q.GetSeries(ctx, 1)
	if dropped, err := j.dropMissingEpisodeFile(ctx, sr, oldEp); err != nil || dropped {
		t.Fatalf("the scan undid the episode's upgrade: dropped %v, err %v", dropped, err)
	}
	var link *int64
	if err := d.SQL.QueryRowContext(ctx, `SELECT file_id FROM episodes WHERE id = 1`).Scan(&link); err != nil || link == nil || *link != newEp.ID {
		t.Fatalf("episode file = %v (%v), want %d", link, err, newEp.ID)
	}

	// A file really gone is still forgotten, and the film is wanted again.
	if err := os.Remove(filepath.FromSlash(newPath)); err != nil {
		t.Fatal(err)
	}
	f, _ = d.Q.GetFilm(ctx, 1)
	nf, _ = d.Q.GetMediaFile(ctx, *f.FileID)
	if dropped, err := j.dropMissingFilmFile(ctx, f, nf); err != nil || !dropped {
		t.Fatalf("a missing file wasn't forgotten: dropped %v, err %v", dropped, err)
	}
	if f, _ = d.Q.GetFilm(ctx, 1); f.FileID != nil {
		t.Fatalf("the film still links a missing file: %v", *f.FileID)
	}
}

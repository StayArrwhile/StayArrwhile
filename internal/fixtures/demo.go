package fixtures

import (
	"context"
	"fmt"
	"strings"

	"github.com/stayarrwhile/stayarrwhile/internal/db"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
)

// DemoFilms inserts n invented films (a third with files) for performance
// checks of the Films grid. Development and e2e only.
func DemoFilms(ctx context.Context, d *db.DB, n int, now int64) error {
	tx, err := d.SQL.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var root int64
	var rootPath string
	if err := tx.QueryRowContext(ctx, "SELECT id, path FROM root_folders WHERE kind = 'film' LIMIT 1").Scan(&root, &rootPath); err != nil {
		return fmt.Errorf("demo films need a film root folder (finish setup first): %w", err)
	}
	var profile int64
	if err := tx.QueryRowContext(ctx, "SELECT id FROM quality_profiles ORDER BY id LIMIT 1").Scan(&profile); err != nil {
		return fmt.Errorf("no quality profile: %w", err)
	}
	words := []string{"Harbour", "Copper", "Kestrel", "Glass", "Quiet", "Moon", "Wren", "Fathom", "North", "Light", "Signal", "Tide", "Static", "Road", "Season", "Thunder"}
	for i := 0; i < n; i++ {
		title := fmt.Sprintf("%s %s %d", words[i%len(words)], words[(i/len(words))%len(words)], i)
		res, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO films (tmdb_id, title, sort_title, clean_title, year, profile_id, root_folder_id,
			path, added_at, available_at, runtime, rating, monitored) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 0, 100, 6.5, 1)`,
			5_000_000+i, title, strings.ToLower(title), parser.CleanTitle(title), 1990+i%36, profile, root,
			strings.TrimRight(rootPath, "/")+"/demo/"+title, now-int64(i)*1000)
		if err != nil {
			return fmt.Errorf("insert demo film: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 0 || i%3 != 0 {
			continue
		}
		id, _ := res.LastInsertId()
		fr, err := tx.ExecContext(ctx, `INSERT INTO media_files (kind, item_id, path, size, quality_id, date_added) VALUES ('film', ?, ?, ?, 7, ?)`,
			id, strings.TrimRight(rootPath, "/")+"/demo/"+title+"/film.mkv", int64(8+i%20)<<30, now)
		if err != nil {
			return fmt.Errorf("insert demo file: %w", err)
		}
		fid, _ := fr.LastInsertId()
		if _, err := tx.ExecContext(ctx, "UPDATE films SET file_id = ? WHERE id = ?", fid, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

package library

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/stayarrwhile/stayarrwhile/internal/db"
)

// forgetSQL deletes the rows that name a removed title by (kind, id), so
// nothing of it lingers to be read as another title's (field notes item
// 136, audit D1-1; migration 00022 stops ids being reused). Each statement
// takes the kind and a JSON list of ids.
//
// Kept on purpose:
//   - history and the autopilot log: they are the record of what happened;
//   - downloads still in flight (queued to blocked) and imported ones still
//     waiting for "Remove after import": the importer says "no longer in the
//     library" for the first, and the clean-up still owes the client the
//     second;
//   - migrate_items: the import's ledger of what it has brought over, so a
//     second import doesn't bring a removed title back;
//   - requests: the requests service answers item.deleted itself.
var forgetSQL = []string{
	`DELETE FROM downloads WHERE item_kind = ?1 AND item_id IN (SELECT value FROM json_each(?2))
		AND status IN ('imported', 'failed', 'removed') AND cleanup <> 'waiting'`,
	`DELETE FROM blocklist WHERE item_kind = ?1 AND item_id IN (SELECT value FROM json_each(?2))`,
	`DELETE FROM pending_releases WHERE item_kind = ?1 AND item_id IN (SELECT value FROM json_each(?2))`,
	`DELETE FROM profile_overrides WHERE item_kind = ?1 AND item_id IN (SELECT value FROM json_each(?2))`,
	`DELETE FROM media_server_items WHERE item_kind = ?1 AND item_id IN (SELECT value FROM json_each(?2))`,
	`DELETE FROM storm_warnings WHERE item_kind = ?1 AND item_id IN (SELECT value FROM json_each(?2))`,
	`DELETE FROM autopilot_cards WHERE item_kind = ?1 AND item_id IN (SELECT value FROM json_each(?2))`,
	`DELETE FROM item_tags WHERE item_kind = ?1 AND item_id IN (SELECT value FROM json_each(?2))`,
	`DELETE FROM subtitle_assignments WHERE target_kind = ?1 AND target_id IN (SELECT value FROM json_each(?2))`,
}

// titleRows is one kind of a removed title's rows: the title itself
// ("film", [id]) or what goes with it ("episode", its episodes' ids).
type titleRows struct {
	Kind string
	IDs  []int64
}

// forgetTitle deletes, in one transaction, every row forgetSQL covers for
// each kind and its ids.
func forgetTitle(ctx context.Context, d *db.DB, rows ...titleRows) error {
	tx, err := d.SQL.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, r := range rows {
		if len(r.IDs) == 0 {
			continue
		}
		ids, err := json.Marshal(r.IDs)
		if err != nil {
			return fmt.Errorf("list %s ids: %w", r.Kind, err)
		}
		for _, q := range forgetSQL {
			if _, err := tx.ExecContext(ctx, q, r.Kind, string(ids)); err != nil {
				return fmt.Errorf("forget the removed %s's rows: %w", r.Kind, err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

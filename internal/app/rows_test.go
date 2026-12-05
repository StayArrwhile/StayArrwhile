package app_test

import (
	"context"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/db"
)

// int64s runs a query of one integer column and checks every error on the
// way (item 175): a read that fails part-way fails the test, rather than
// handing back a shorter list.
func int64s(t *testing.T, d *db.DB, query string, args ...any) []int64 {
	t.Helper()
	rows, err := d.SQL.QueryContext(context.Background(), query, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []int64
	for rows.Next() {
		var v int64
		if err := rows.Scan(&v); err != nil {
			t.Fatal(err)
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

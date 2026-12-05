package backup

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math"
	"sort"
	"time"
)

// Table is one table's row count and checksum.
type Table struct {
	Name   string `json:"name"`
	Rows   int64  `json:"rows"`
	SHA256 string `json:"sha256"`
}

// Queryer is what Checksums needs (a *sql.DB or *sql.Conn).
type Queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// Checksums counts and hashes every row of every table, in rowid order.
// Two databases with the same tables, rows and values give the same list,
// so it proves a restore brought back exactly what was backed up.
func Checksums(ctx context.Context, q Queryer) ([]Table, error) {
	names, err := queryStrings(ctx, q, "SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name")
	if err != nil {
		return nil, fmt.Errorf("list tables: %w", err)
	}
	sort.Strings(names)
	out := make([]Table, 0, len(names))
	for _, n := range names {
		t, err := tableChecksum(ctx, q, n)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

func tableChecksum(ctx context.Context, q Queryer, name string) (Table, error) {
	// Table names come from sqlite_master, not from a request.
	rows, err := q.QueryContext(ctx, fmt.Sprintf(`SELECT * FROM "%s" ORDER BY rowid`, name)) //nolint:gosec // see above
	if err != nil {
		return Table{}, fmt.Errorf("read %s: %w", name, err)
	}
	defer func() { _ = rows.Close() }()
	cols, err := rows.Columns()
	if err != nil {
		return Table{}, fmt.Errorf("read %s: %w", name, err)
	}
	h := sha256.New()
	vals := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	var n int64
	var buf [8]byte
	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			return Table{}, fmt.Errorf("read %s: %w", name, err)
		}
		n++
		for _, v := range vals {
			switch x := v.(type) {
			case nil:
				h.Write([]byte{0})
			case int64:
				h.Write([]byte{1})
				binary.BigEndian.PutUint64(buf[:], uint64(x)) //nolint:gosec // bit pattern only
				h.Write(buf[:])
			case float64:
				h.Write([]byte{2})
				binary.BigEndian.PutUint64(buf[:], math.Float64bits(x))
				h.Write(buf[:])
			case string:
				writeBytes(h, 3, []byte(x), &buf)
			case []byte:
				writeBytes(h, 4, x, &buf)
			case bool:
				if x {
					h.Write([]byte{5, 1})
				} else {
					h.Write([]byte{5, 0})
				}
			case time.Time:
				writeBytes(h, 6, []byte(x.UTC().Format(time.RFC3339Nano)), &buf)
			default:
				writeBytes(h, 7, []byte(fmt.Sprint(x)), &buf)
			}
		}
	}
	if err := rows.Err(); err != nil {
		return Table{}, fmt.Errorf("read %s: %w", name, err)
	}
	return Table{Name: name, Rows: n, SHA256: hex.EncodeToString(h.Sum(nil))}, nil
}

func writeBytes(h interface{ Write([]byte) (int, error) }, tag byte, b []byte, buf *[8]byte) {
	_, _ = h.Write([]byte{tag})
	binary.BigEndian.PutUint64(buf[:], uint64(len(b)))
	_, _ = h.Write(buf[:])
	_, _ = h.Write(b)
}

// Diff lists the tables whose rows or checksums differ, in plain words.
func Diff(want, got []Table) []string {
	g := map[string]Table{}
	for _, t := range got {
		g[t.Name] = t
	}
	var out []string
	seen := map[string]bool{}
	for _, w := range want {
		seen[w.Name] = true
		t, ok := g[w.Name]
		switch {
		case !ok:
			out = append(out, w.Name+": missing")
		case t.Rows != w.Rows:
			out = append(out, fmt.Sprintf("%s: %d rows, expected %d", w.Name, t.Rows, w.Rows))
		case t.SHA256 != w.SHA256:
			out = append(out, w.Name+": same row count, different contents")
		}
	}
	for _, t := range got {
		if !seen[t.Name] {
			out = append(out, t.Name+": not in the backup")
		}
	}
	return out
}

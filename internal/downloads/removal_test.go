package downloads

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
	"testing"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads/client"
)

// The removals of a download still in the queue (Rescue, Refuse, a
// person's Remove), and of one whose removal is owed. In a test database,
// with a fake client.

// downClient is a listClient whose Remove fails while down.
type downClient struct {
	*listClient
	down bool
}

func (c *downClient) Remove(ctx context.Context, id string, withFiles bool) error {
	if c.down {
		return &url.Error{Op: "Post", URL: "http://192.0.2.7:8080/api/v2/torrents/delete",
			Err: &net.OpError{Op: "dial", Net: "tcp", Err: &os.SyscallError{Syscall: "connect", Err: errors.New("connection refused")}}}
	}
	return c.listClient.Remove(ctx, id, withFiles)
}

// removalWorld is statusWorld with download 1 ("abc") in status, at a
// path, and a fake client listing it.
func removalWorld(t *testing.T, status string) (*Service, *downClient) {
	t.Helper()
	s, _, _ := statusWorld(t, status)
	if _, err := s.DB.SQL.Exec(`UPDATE downloads SET output_path = '/downloads/stayarr-films/Northlight.2024.1080p'`); err != nil {
		t.Fatal(err)
	}
	fc := &downClient{listClient: &listClient{items: []client.Item{{ID: "abc", OutputPath: "/downloads/stayarr-films/Northlight.2024.1080p", State: client.Downloading}}}}
	s.clients[1] = fc
	return s, fc
}

func row(t *testing.T, s *Service) dbgen.Download {
	t.Helper()
	d, err := s.DB.Q.GetDownload(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// A poll may change a download's status (downloading to paused) between
// its caller's read and the removal. Rescue failed only from the status it
// was handed, so a stalled card's Rescue now answered and did nothing; it
// reads the row afresh now, as Refuse does. Exact: Rescue is handed the
// row as read before the poll's write.
func TestRescueWorksWhenThePollChangedItsStatus(t *testing.T) {
	for _, c := range []struct{ read, now string }{{"downloading", "paused"}, {"queued", "downloading"}, {"paused", "downloading"}} {
		s, fc := removalWorld(t, c.read)
		stale := row(t, s)
		if _, err := s.DB.SQL.Exec(`UPDATE downloads SET status = ?`, c.now); err != nil {
			t.Fatal(err)
		}
		done, err := s.Rescue(context.Background(), stale, "Rescued as stuck: No seeders for 1 h")
		if !done || err != nil || strings.Join(fc.removed, ",") != "abc+files" || row(t, s).Status != "failed" {
			t.Fatalf("read as %s, now %s: rescued %v, err %v, removed %v, status %s", c.read, c.now, done, err, fc.removed, row(t, s).Status)
		}
	}
}

// A download that keeps changing in its client between each read and its
// write is still in the queue, and Rescue and Refuse say so: an error, and
// nothing removed.
func TestRescueAndRefuseSayWhenItKeptChanging(t *testing.T) {
	ctx := context.Background()
	for _, which := range []string{"Rescue", "Refuse"} {
		s, fc := removalWorld(t, "downloading")
		flip := map[string]string{"downloading": "paused", "paused": "downloading"}
		beforeFail = func(d dbgen.Download) {
			if _, err := s.DB.SQL.Exec(`UPDATE downloads SET status = ?`, flip[d.Status]); err != nil {
				t.Error(err)
			}
		}
		var done bool
		var err error
		if which == "Rescue" {
			done, err = s.Rescue(ctx, row(t, s), "Rescued as stuck")
		} else {
			done, err = s.Refuse(ctx, row(t, s), "Refused at its real size", false)
		}
		beforeFail = nil
		if done || !errors.Is(err, ErrKeptChanging) || len(fc.removed) != 0 || !isActive(row(t, s).Status) {
			t.Fatalf("%s: done %v, err %v, removed %v, status %s", which, done, err, fc.removed, row(t, s).Status)
		}
	}
}

// A grab by hand of a release already in the queue marks the download as
// the owner's choice, so the size check asks rather than removes. A mark
// landing after the size check looked (chosenNow) was lost, and Automatic
// removed the download with its data. A refusal the owner didn't ask for
// now fails the download only while its release isn't chosen, whenever the
// mark lands: before Refuse reads the row, or between its read and its
// write. The owner's own Remove and search again still removes it.
func TestAnAutomaticRefusalNeverTakesAReleaseChosenByHand(t *testing.T) {
	ctx := context.Background()
	mark := func(t *testing.T, s *Service) {
		if _, err := s.DB.Q.MarkDownloadChosen(ctx, dbgen.MarkDownloadChosenParams{ID: 1, Now: 2}); err != nil {
			t.Error(err)
		}
	}
	for _, when := range []string{"before its read", "between its read and its write"} {
		s, fc := removalWorld(t, "downloading")
		stale := row(t, s) // as the size check read it, before the mark
		if when == "before its read" {
			mark(t, s)
		} else {
			beforeFail = func(dbgen.Download) { mark(t, s) }
		}
		done, err := s.Refuse(ctx, stale, "Refused at its real size", false)
		beforeFail = nil
		if done || !errors.Is(err, ErrChosen) || len(fc.removed) != 0 || row(t, s).Status != "downloading" {
			t.Fatalf("marked %s: done %v, err %v, removed %v, status %s", when, done, err, fc.removed, row(t, s).Status)
		}
		if n := count(t, s, `SELECT count(*) FROM blocklist`); n != 0 {
			t.Fatalf("marked %s: blocklisted %d", when, n)
		}
	}
	s, fc := removalWorld(t, "downloading")
	mark(t, s)
	if done, err := s.Refuse(ctx, row(t, s), "Refused at its real size by you", true); !done || err != nil || len(fc.removed) != 1 {
		t.Fatalf("the owner's own removal: done %v, err %v, removed %v", done, err, fc.removed)
	}
}

func count(t *testing.T, s *Service, q string) int {
	t.Helper()
	var n int
	if err := s.DB.SQL.QueryRow(q).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// A person's Remove of a download whose removal is owed (by the API, or on
// a stale page while its client is down) marked it removed, and it was
// then taken for an imported download waiting to be removed: with "Remove
// after import" off the marker was cleared and the torrent stayed. It stays
// owed now, and a later poll removes it with its data; a Remove the client
// does make closes it; "remove from the queue only" leaves it to them.
func TestAPersonsRemoveOfAnOwedDownloadKeepsItOwed(t *testing.T) {
	ctx := context.Background()
	owed := func(t *testing.T) (*Service, *downClient, dbgen.DownloadClient) {
		s, fc := removalWorld(t, "failed")
		if _, err := s.DB.SQL.Exec(`UPDATE downloads SET cleanup = 'waiting', cleanup_note = 'Still in qBittorrent'`); err != nil {
			t.Fatal(err)
		}
		if _, err := s.DB.SQL.Exec(`UPDATE download_clients SET remove_completed = 0`); err != nil {
			t.Fatal(err)
		}
		cfg, err := s.DB.Q.GetDownloadClient(ctx, 1)
		if err != nil {
			t.Fatal(err)
		}
		return s, fc, cfg
	}
	t.Run("its client is down", func(t *testing.T) {
		s, fc, cfg := owed(t)
		fc.down = true
		if err := s.Remove(ctx, 1, true, false, false); err != nil {
			t.Fatalf("Remove: %v", err)
		}
		if d := row(t, s); d.Status != "removed" || !RemovalOwed(d) {
			t.Fatalf("after the Remove the client didn't make: status %s, clean-up %q (%q)", d.Status, d.Cleanup, d.CleanupNote)
		}
		fc.down = false
		s.cleanUp(ctx, cfg, row(t, s), fc.items[0], true, 0)
		if d := row(t, s); strings.Join(fc.removed, ",") != "abc+files" || d.Cleanup != "removed" || !strings.Contains(d.CleanupNote, "with its data") {
			t.Fatalf("the next poll: removed %v, clean-up %q (%q)", fc.removed, d.Cleanup, d.CleanupNote)
		}
	})
	t.Run("its client answers", func(t *testing.T) {
		s, fc, _ := owed(t)
		if err := s.Remove(ctx, 1, true, false, false); err != nil {
			t.Fatalf("Remove: %v", err)
		}
		if d := row(t, s); strings.Join(fc.removed, ",") != "abc+files" || RemovalOwed(d) || d.CleanupNote != "Removed from qBittorrent with its data" {
			t.Fatalf("removed %v, clean-up %q (%q)", fc.removed, d.Cleanup, d.CleanupNote)
		}
	})
	t.Run("from the queue only", func(t *testing.T) {
		s, fc, cfg := owed(t)
		if err := s.Remove(ctx, 1, false, false, false); err != nil {
			t.Fatalf("Remove: %v", err)
		}
		s.cleanUp(ctx, cfg, row(t, s), fc.items[0], true, 0)
		if d := row(t, s); len(fc.removed) != 0 || d.Cleanup != "kept" {
			t.Fatalf("removed %v, clean-up %q (%q): want it left in the client", fc.removed, d.Cleanup, d.CleanupNote)
		}
	})
}

// A person's Remove the client didn't make was only written to the log:
// the download went on in the client, and the autopilot's Block and search
// again said "Removed with its data". It is owed now, RemoveOwing says so
// in plain words (no address), and a later poll removes it.
func TestARemoveTheClientDidntMakeIsOwed(t *testing.T) {
	ctx := context.Background()
	s, fc := removalWorld(t, "blocked")
	fc.down = true
	err := s.RemoveOwing(ctx, 1, true, true, false)
	var nr *NotRemoved
	if !errors.As(err, &nr) || strings.Contains(err.Error(), "192.0.2.7") || strings.Contains(err.Error(), "http") ||
		!strings.Contains(err.Error(), "qBittorrent didn't remove it: it couldn't be reached") {
		t.Fatalf("RemoveOwing = %v", err)
	}
	d := row(t, s)
	if !RemovalOwed(d) || strings.Contains(d.CleanupNote, "http") || count(t, s, `SELECT count(*) FROM blocklist`) != 1 {
		t.Fatalf("status %s, clean-up %q (%q)", d.Status, d.Cleanup, d.CleanupNote)
	}
	fc.down = false
	cfg, _ := s.DB.Q.GetDownloadClient(ctx, 1)
	s.cleanUp(ctx, cfg, d, fc.items[0], true, 0)
	if strings.Join(fc.removed, ",") != "abc+files" || RemovalOwed(row(t, s)) {
		t.Fatalf("the next poll: removed %v, still owed %v", fc.removed, RemovalOwed(row(t, s)))
	}
}

// The class: no removal of a download takes files something else still
// uses. The same release grabbed again by hand (another hash, the same
// folder) or a cross-seed in the client uses the files, and the client
// deleting them "with the data" took them from under it. Every path that
// asks a client to remove a download with its data keeps the files then
// and says so: Rescue and Refuse, the owed removal's retry, a person's
// Remove (and the autopilot's Block and search again), and the clean-up
// after an import (which already did). A control: with nothing else using
// them, each path removes the data.
func TestNoRemovalTakesFilesSomethingElseUses(t *testing.T) {
	ctx := context.Background()
	const dir = "/downloads/stayarr-films/Northlight.2024.1080p"
	paths := []struct {
		name, status, cleanup string
		run                   func(t *testing.T, s *Service, fc *downClient)
	}{
		{"Rescue", "downloading", "", func(t *testing.T, s *Service, fc *downClient) {
			if done, err := s.Rescue(ctx, row(t, s), "Rescued as stuck"); !done || err != nil {
				t.Fatalf("rescue: %v %v", done, err)
			}
		}},
		{"Refuse", "downloading", "", func(t *testing.T, s *Service, fc *downClient) {
			if done, err := s.Refuse(ctx, row(t, s), "Refused at its real size", false); !done || err != nil {
				t.Fatalf("refuse: %v %v", done, err)
			}
		}},
		{"the owed removal's retry", "failed", "waiting", func(t *testing.T, s *Service, fc *downClient) {
			cfg, _ := s.DB.Q.GetDownloadClient(ctx, 1)
			s.cleanUp(ctx, cfg, row(t, s), fc.items[0], true, 0)
		}},
		{"a person's Remove", "downloading", "", func(t *testing.T, s *Service, fc *downClient) {
			if err := s.Remove(ctx, 1, true, false, false); err != nil {
				t.Fatal(err)
			}
		}},
		{"the clean-up after an import", "imported", "waiting", func(t *testing.T, s *Service, fc *downClient) {
			if _, err := s.DB.SQL.Exec(`UPDATE download_clients SET remove_completed = 1`); err != nil {
				t.Fatal(err)
			}
			cfg, _ := s.DB.Q.GetDownloadClient(ctx, 1)
			it := fc.items[0]
			it.SeedingDone = true
			s.cleanUp(ctx, cfg, row(t, s), it, true, 0)
		}},
	}
	users := []struct {
		name string
		set  func(t *testing.T, s *Service, fc *downClient)
	}{
		{"nothing else (the control)", func(*testing.T, *Service, *downClient) {}},
		{"the same release grabbed again by hand", func(t *testing.T, s *Service, fc *downClient) {
			if _, err := s.DB.SQL.Exec(`INSERT INTO downloads (id, client_id, download_id, protocol, item_kind, item_id, title, status, output_path, grabbed_at, updated_at)
				VALUES (2, 1, 'def', 'torrent', 'film', 1, 'Northlight.2024.1080p', 'downloading', ?, 2, 2)`, dir); err != nil {
				t.Fatal(err)
			}
		}},
		{"a cross-seed in the client", func(t *testing.T, s *Service, fc *downClient) {
			fc.items = append(fc.items, client.Item{ID: "xseed", Title: "Northlight 2024 1080p", OutputPath: dir, State: client.Completed})
		}},
	}
	for _, p := range paths {
		for _, u := range users {
			t.Run(p.name+"/"+u.name, func(t *testing.T) {
				s, fc := removalWorld(t, p.status)
				if _, err := s.DB.SQL.Exec(`UPDATE downloads SET cleanup = ? WHERE id = 1`, p.cleanup); err != nil {
					t.Fatal(err)
				}
				if p.status == "imported" {
					// Its import's files are in the library, so it may go.
					lib := t.TempDir() + "/Northlight (2024).mkv"
					file(t, lib, 10)
					id := int64(1)
					if _, err := s.DB.Q.AddHistory(ctx, dbgen.AddHistoryParams{At: 2, ItemKind: "film", ItemID: 1, Event: "imported",
						SourceTitle: "Northlight.2024.1080p", DataJson: fmt.Sprintf(`{"path":%q}`, lib), DownloadID: &id}); err != nil {
						t.Fatal(err)
					}
				}
				u.set(t, s, fc)
				p.run(t, s, fc)
				want := "abc"
				if strings.HasPrefix(u.name, "nothing else") {
					want = "abc+files"
				}
				if got := strings.Join(fc.removed, ","); got != want {
					t.Fatalf("the client was asked to remove %q, want %q", got, want)
				}
				if d := row(t, s); want == "abc" && !strings.Contains(d.CleanupNote, "files were kept") {
					t.Fatalf("its note doesn't say the files were kept: %q", d.CleanupNote)
				}
			})
		}
	}
}

// What a card or a note says of a client's error has no address in it.
func TestPlainErrLeavesTheAddressOut(t *testing.T) {
	for _, c := range []struct {
		err  error
		want string
	}{
		{&url.Error{Op: "Post", URL: "http://192.0.2.7:8080/api/v2/torrents/delete", Err: &net.OpError{Op: "dial", Net: "tcp",
			Err: &os.SyscallError{Syscall: "connect", Err: errors.New("connection refused")}}}, "it couldn't be reached: connection refused"},
		{&url.Error{Op: "Post", URL: "http://192.0.2.7:8080/api", Err: context.DeadlineExceeded}, "it didn't answer in time"},
		{fmt.Errorf("qBittorrent %w", &url.Error{Op: "Get", URL: "http://192.0.2.7/x", Err: errors.New("EOF")}), "EOF"},
		{errors.New("connection refused."), "connection refused"},
	} {
		if got := plainErr(c.err); got != c.want {
			t.Errorf("plainErr(%v) = %q, want %q", c.err, got, c.want)
		}
	}
}

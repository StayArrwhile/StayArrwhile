package downloads

import (
	"strings"
	"testing"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads/client"
)

// TestMovingNoteWhileCompleted is field notes item 27: qBittorrent reports
// a finished torrent as complete ("stalledUP") before it starts moving the
// files out of its incomplete folder. The first poll marks the download
// completed and queues the import; until the import job looks at the
// client (late, under load), every poll saw a completed download and
// Activity said nothing while the client was moving the files. The note
// now shows for a completed download too.
func TestMovingNoteWhileCompleted(t *testing.T) {
	s := &Service{}
	names := map[int64]string{1: "qBittorrent"}
	for _, status := range []string{"queued", "downloading", "completed"} {
		q := s.item(dbgen.Download{ID: 7, ClientID: 1, Status: status, ClientState: string(client.Moving)}, names)
		if !strings.Contains(q.Note, "qBittorrent is moving the finished files") {
			t.Errorf("%s while the client moves the files: note %q", status, q.Note)
		}
	}
	for _, c := range []struct{ status, state string }{
		{"completed", string(client.Completed)}, {"importing", string(client.Moving)}, {"downloading", string(client.Downloading)},
	} {
		if q := s.item(dbgen.Download{ID: 7, ClientID: 1, Status: c.status, ClientState: c.state}, names); q.Note != "" {
			t.Errorf("%s/%s: unexpected note %q", c.status, c.state, q.Note)
		}
	}
}

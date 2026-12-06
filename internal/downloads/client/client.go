// Package client defines the download-client interface shared by the
// qBittorrent and SABnzbd implementations.
package client

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// State of an item in a client, normalised.
type State string

// States.
const (
	Queued      State = "queued"
	Downloading State = "downloading"
	Paused      State = "paused"
	Completed   State = "completed" // finished downloading (may still seed)
	Failed      State = "failed"
	Warning     State = "warning" // stalled, missing files, …
	// Moving means the data is complete but the client is still moving the
	// files to their final folder (qBittorrent's "Keep incomplete torrents
	// in"), so they mustn't be imported yet.
	Moving State = "moving"
)

// Item is one download as the client reports it.
type Item struct {
	ID         string        `json:"id"`
	Title      string        `json:"title"`
	Category   string        `json:"category"`
	Size       int64         `json:"size"`
	Left       int64         `json:"left"`
	Progress   float64       `json:"progress"` // 0–1
	SpeedBps   int64         `json:"speedBps"`
	ETA        time.Duration `json:"eta"`
	State      State         `json:"state"`
	Message    string        `json:"message"`
	OutputPath string        `json:"outputPath"`
	Seeders    int           `json:"seeders"`
	// SeedingDone means the client has stopped seeding (ratio or time goal
	// reached) so the download can be removed.
	SeedingDone bool `json:"seedingDone"`
	// Metadata means a magnet is still fetching its metadata from peers
	// (qBittorrent's metaDL): nothing can download until it has it.
	Metadata bool `json:"metadata"`
	// Private means the client says the torrent is private (a private
	// tracker's): v0.4.0's stalled rescue can leave those alone.
	Private bool `json:"private"`
	// Fault means the client reports a problem with the download itself
	// (missing files, a disk error), not a lack of peers: no other release
	// would fix it, so the stalled rescue leaves it alone.
	Fault bool `json:"fault"`
}

// Add is a request to start a download.
type Add struct {
	Title    string
	URL      string // magnet or http(s) link
	Data     []byte // .torrent or .nzb contents, when fetched already
	FileName string
	Category string
}

// Client is a download client.
type Client interface {
	// Test checks the connection and returns the client's version.
	Test(ctx context.Context) (string, error)
	// Add starts a download and returns the client's id for it.
	Add(ctx context.Context, a Add) (string, error)
	// Items lists downloads in a category.
	Items(ctx context.Context, category string) ([]Item, error)
	// Remove removes a download, optionally deleting its data.
	Remove(ctx context.Context, id string, deleteData bool) error
	// SetPaused pauses or resumes a download.
	SetPaused(ctx context.Context, id string, paused bool) error
}

// Binding is the network interface a client is bound to (qBittorrent's
// Advanced · Network interface), as the client itself sees it: whether it
// is still there and its addresses. Interface "" means it isn't bound to
// one, so the VPN guard can't tell from it (v0.4.0, F15).
type Binding struct {
	Interface string
	Present   bool
	Addresses []string
}

// Bound is a client that can say what it is bound to.
type Bound interface {
	Binding(ctx context.Context) (Binding, error)
}

// Folder is a folder a client saves downloads into, named the way the
// client names it.
type Folder struct {
	Path string
	// Role is save (finished downloads), incomplete (downloads in progress,
	// moved to the save folder when done) or category (one category's own
	// folder).
	Role     string
	Category string
}

// Folders is implemented by clients that can say where they save, so
// Settings · Connections can check StayArrwhile sees those folders and
// suggest remote path mappings (field notes item 10).
type Folders interface {
	SaveFolders(ctx context.Context) ([]Folder, error)
}

// EveryFolder is implemented by clients that can list every folder they
// save into, each category's included, so Left in the download folder
// never takes one of them for a download's own folder and deletes it.
type EveryFolder interface {
	DownloadFolders(ctx context.Context) ([]Folder, error)
}

// InClient means the client already has this download, in another
// category, so StayArrwhile (which follows only its own category) can't
// take it on. Adding it again can never work (field notes item 59).
type InClient struct {
	ID       string // the client's id for it (a torrent's info hash)
	Name     string
	Category string // "" when it has none
}

func (e *InClient) Error() string {
	if e.Category == "" {
		return "it's already there, with no category"
	}
	return fmt.Sprintf("it's already there, in the category %q", e.Category)
}

// ErrRefused means the client refused a download for good: retrying the
// same release can't help.
var ErrRefused = errors.New("refused the release")

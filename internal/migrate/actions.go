package migrate

import (
	"encoding/json"

	"github.com/stayarrwhile/stayarrwhile/internal/decision"
)

// Ledger outcomes (migrate_items.outcome).
const (
	OutcomeImported = "imported"
	OutcomeMerged   = "merged"
	OutcomeCarried  = "carried"
	OutcomeSkipped  = "skipped"
	OutcomeFailed   = "failed"
)

// Planned film outcomes.
const (
	OutcomeImport  = "import"  // create the film (with its file when one is on disk)
	OutcomeMerge   = "merge"   // already in StayArrwhile: record, change nothing
	OutcomeSkip    = "skip"    // left behind (reason)
	OutcomeAlready = "already" // done by an earlier run
)

// Actions is the work a run does, in order.
type Actions struct {
	Tags        []string
	Formats     []FormatAction
	Definitions []DefinitionAction
	Profiles    []ProfileAction
	Delays      []DelayAction
	Naming      *NamingAction
	Indexers    []IndexerAction
	Clients     []ClientAction
	Mappings    []MappingAction
	Films       []*FilmAction
	Carry       []CarryAction

	userNames []string
}

// FormatAction imports one custom format (Radarr's) or records that a
// Sonarr format of the same name maps onto it (SameAs).
type FormatAction struct {
	Source     string
	App        Kind
	SourceID   int
	Name       string
	Raw        json.RawMessage
	ExistingID int64
	SameAs     string // lower-case name of the format it shares
}

// DefinitionAction sets one quality's size limits.
type DefinitionAction struct {
	QualityID           int
	Title               string
	Min, Max, Preferred float64
}

// ProfileSource is one old profile that becomes (part of) a target.
type ProfileSource struct {
	Source   string
	App      Kind
	SourceID int
	Name     string
}

// ProfileAction creates, replaces or reuses one StayArrwhile profile.
type ProfileAction struct {
	Target     string
	Kind       string // film | tv
	Profile    decision.Profile
	Scores     map[string]int // custom format name (lower case) → score
	Sources    []ProfileSource
	ExistingID int64
	Replace    bool // overwrite an unused StayArrwhile profile of the same name
}

// DelayAction imports one Radarr delay profile.
type DelayAction struct {
	Source   string
	SourceID int
	Default  bool
	Delay    arrDelay
	Tags     []string
}

// NamingAction applies the old apps' naming patterns.
type NamingAction struct {
	FilmPattern   string
	SeriesPattern string
	RenameFilms   *bool
	Colon         string
}

// IndexerAction imports one indexer.
type IndexerAction struct {
	Source        string
	App           Kind
	SourceID      int
	Name          string
	Kind          string // newznab | torznab
	URL, APIPath  string
	KeyRef        string // secret ref holding the indexer's key
	KeyFromSource bool   // use the Prowlarr API key (feeds through Prowlarr)
	Via           string // direct | prowlarr
	Proxy         string // FlareSolverr (or other proxy) it uses
	Priority      int
	Protocol      string
	Enabled       bool
	MinSeeders    int
	Tags          []string
	Merge         bool // an indexer with this name or URL already exists
}

// ClientAction imports one download client.
type ClientAction struct {
	Source          string
	App             Kind
	SourceID        int
	Name            string
	Kind            string
	Host            string
	Port            int
	UseSSL          bool
	URLBase         string
	Username        string
	SecretRef       string
	Priority        int
	Enabled         bool
	RemoveCompleted bool
	Merge           bool
}

// MappingAction imports one remote path mapping.
type MappingAction struct {
	Host, Remote, Local string
}

// FilmAction brings one Radarr film over.
type FilmAction struct {
	Source     string
	SourceID   int
	Movie      rMovie
	Outcome    string
	Reason     string
	Path       string // film folder as StayArrwhile sees it
	FilePath   string // file as StayArrwhile sees it ("" = no file)
	HasFile    bool   // the file is on disk
	Profile    string // target profile name
	Tags       []string
	ExistingID int64

	root *rootMap
}

// CarryAction keeps one item whole for a later phase.
type CarryAction struct {
	Source   string
	App      Kind
	Kind     string
	SourceID string
	Title    string
	Phase    int
	Payload  json.RawMessage
	Done     bool // an earlier run already stored it
}

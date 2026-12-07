package downloads

import (
	"encoding/json"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
)

// Release is a download's stored release (downloads.release_json): the
// engine's decision on it as grabbed, or as judged again since at its real
// size, and whether the owner chose it.
type Release struct {
	decision.Decision
	// OwnerChose says a person grabbed it by hand (whatever the engine said
	// of it) or kept it downloading on the size check's card. The size check
	// never removes such a download by itself: it asks. Nothing clears it.
	OwnerChose bool `json:"ownerChose,omitempty"`
}

// ReleaseOf reads a download's stored release.
func ReleaseOf(d dbgen.Download) Release {
	var r Release
	_ = json.Unmarshal([]byte(d.ReleaseJson), &r)
	return r
}

// JSON is the release as a download keeps it.
func (r Release) JSON() string {
	b, _ := json.Marshal(r)
	return string(b)
}

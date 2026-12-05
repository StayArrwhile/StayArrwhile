package cardigann

import (
	"os"
	"strings"
)

// Unverified are StayArrwhile's own definitions written from a site's
// documented structure but not yet checked against the live site with an
// account (own/NOTICE.md says what a check needs). Each stays out of the
// list, so nobody adds it, unless STAYARR_PREVIEW_INDEXERS names it
// ("rutracker", or "all"). Once someone has checked it, it leaves this set.
var Unverified = map[string]bool{"rutracker": true}

// PreviewEnv names the setting that shows unverified definitions.
const PreviewEnv = "STAYARR_PREVIEW_INDEXERS"

// previewed says whether an unverified definition is shown here.
func previewed(id string) bool {
	for _, v := range strings.Split(os.Getenv(PreviewEnv), ",") {
		if v = strings.ToLower(strings.TrimSpace(v)); v == "all" || v == id {
			return true
		}
	}
	return false
}

package testfakes

import (
	"net/http"
	"strings"
)

// createCategory is qBittorrent's createCategoryAction, called with the
// fake's lock held.
func (q *QBit) createCategory(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	c := r.Form.Get("category")
	// A name qBittorrent won't take (a backslash, a slash at either end or
	// two together) is a 409 Conflict, "Incorrect category name".
	if c == "" || strings.Contains(c, `\`) || strings.HasPrefix(c, "/") || strings.HasSuffix(c, "/") || strings.Contains(c, "//") {
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte("Incorrect category name"))
		return
	}
	// A category that's there already is a 409 Conflict too, "Unable to
	// create category": the first two grabs on a new install can both try.
	if q.cats[c] {
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte("Unable to create category"))
		return
	}
	q.cats[c] = true
}

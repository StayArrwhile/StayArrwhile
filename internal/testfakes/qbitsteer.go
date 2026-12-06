package testfakes

// How the e2e suite and the README pictures steer the qBittorrent fake
// (v0.4.0), over POST /_fake/… on the fake itself.

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

// steer answers POST /_fake/…, with q.mu held:
//   - /_fake/stick?name=…&state=stalledDL&seeds=0 holds a torrent, and
//     /_fake/unstick?name=… lets it go;
//   - /_fake/interfaces?bound=wg0&up=wg0,eth0 sets what it is bound to and
//     the interfaces it sees (each with one address);
//   - /_fake/forget?name=… drops a torrent and keeps its files, as
//     qBittorrent's share limit does when it removes one by itself, and
//     /_fake/remember?name=… brings it back.
func (q *QBit) steer(w http.ResponseWriter, r *http.Request) {
	v := r.URL.Query()
	switch r.URL.Path {
	case "/_fake/forget":
		if !q.forget(v.Get("name")) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
	case "/_fake/remember":
		q.remember(v.Get("name"))
	case "/_fake/stick":
		if q.stuck == nil {
			q.stuck = map[string]Stuck{}
		}
		seeds, _ := strconv.Atoi(v.Get("seeds"))
		speed, _ := strconv.ParseInt(v.Get("speed"), 10, 64)
		q.stuck[v.Get("name")] = Stuck{State: v.Get("state"), Seeds: seeds, Speed: speed}
	case "/_fake/unstick":
		delete(q.stuck, v.Get("name"))
	case "/_fake/interfaces":
		q.Interface = v.Get("bound")
		q.Interfaces = map[string][]string{}
		for i, n := range strings.Split(v.Get("up"), ",") {
			if n != "" {
				q.Interfaces[n] = []string{fmt.Sprintf("10.64.0.%d", i+2)}
			}
		}
	default:
		w.WriteHeader(http.StatusNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// forget drops the torrent called name from the list and keeps its files,
// and reports whether there was one.
func (q *QBit) forget(name string) bool {
	keep := q.jobs[:0]
	found := false
	for _, j := range q.jobs {
		if j.name == name {
			q.forgotten = append(q.forgotten, j)
			found = true
			continue
		}
		keep = append(keep, j)
	}
	q.jobs = keep
	return found
}

// remember lists a forgotten torrent called name again.
func (q *QBit) remember(name string) {
	keep := q.forgotten[:0]
	for _, j := range q.forgotten {
		if j.name == name {
			q.jobs = append(q.jobs, j)
			continue
		}
		keep = append(keep, j)
	}
	q.forgotten = keep
}

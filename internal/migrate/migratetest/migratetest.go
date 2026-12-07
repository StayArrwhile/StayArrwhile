// Package migratetest serves the importer's contract fixtures
// (testdata/migrate/<app>/<version>) as fake *arr apps, for tests and the
// e2e fakes. It never talks to a real app.
package migratetest

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Dir returns testdata/migrate in the repository.
func Dir() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..", "..", "testdata", "migrate")
}

// Primary is the design fixture stack (docs/design/fixtures.md).
var Primary = map[string]string{
	"radarr": "radarr/v5", "sonarr": "sonarr/v4", "lidarr": "lidarr/v2",
	"prowlarr": "prowlarr/v1", "bazarr": "bazarr/v1", "seerr": "seerr/v2",
}

// Older is a stack of the oldest supported versions.
var Older = map[string]string{
	"radarr": "radarr/v3", "sonarr": "sonarr/v3", "lidarr": "lidarr/v1",
	"prowlarr": "prowlarr/v1-legacy", "seerr": "seerr/overseerr-1",
}

// Owner is the shape of the owner's real stack: Radarr 6, Sonarr 4,
// Prowlarr 2 and Seerr 3, with no Lidarr or Bazarr.
var Owner = map[string]string{"radarr": "radarr/v6", "sonarr": "sonarr/v4", "prowlarr": "prowlarr/v2", "seerr": "seerr/v3"}

// Mixed covers the remaining versions.
var Mixed = map[string]string{"radarr": "radarr/v4", "seerr": "seerr/jellyseerr-2"}

var prefixes = map[string]string{
	"radarr": "/api/v3/", "sonarr": "/api/v3/", "lidarr": "/api/v1/", "prowlarr": "/api/v1/", "bazarr": "/api/", "seerr": "/api/v1/",
}

// Recorder counts requests by method across fake apps.
type Recorder struct {
	mu      sync.Mutex
	methods map[string]int
	paths   []string
}

// NewRecorder returns an empty recorder.
func NewRecorder() *Recorder { return &Recorder{methods: map[string]int{}} }

func (r *Recorder) add(method, path string) {
	r.mu.Lock()
	r.methods[method]++
	r.paths = append(r.paths, method+" "+path)
	r.mu.Unlock()
}

// Methods returns request counts by method.
func (r *Recorder) Methods() map[string]int {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := map[string]int{}
	for k, v := range r.methods {
		out[k] = v
	}
	return out
}

// NonGET lists every request that wasn't a GET.
func (r *Recorder) NonGET() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []string
	for _, p := range r.paths {
		if !strings.HasPrefix(p, "GET ") {
			out = append(out, p)
		}
	}
	return out
}

// Handler serves one app from fixtures dir (e.g. Dir()/radarr/v5),
// requiring apiKey in the app's header.
func Handler(app, dir, apiKey string, rec *Recorder) http.Handler {
	prefix := prefixes[app]
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rec != nil {
			rec.add(r.Method, r.URL.Path)
		}
		if r.Method != http.MethodGet {
			// A real app would change something here. The importer must
			// never get this far; tests check the recorder.
			http.Error(w, "fake *arr: only GET is served", http.StatusMethodNotAllowed)
			return
		}
		if !strings.HasPrefix(r.URL.Path, prefix) {
			http.NotFound(w, r)
			return
		}
		key := strings.TrimPrefix(r.URL.Path, prefix)
		public := app == "seerr" && key == "status"
		got := r.Header.Get("X-Api-Key")
		if app == "bazarr" {
			got = r.Header.Get("X-API-KEY")
		}
		if !public && got != apiKey {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"Unauthorized"}`)) //nolint:misspell // the apps' own spelling
			return
		}
		file := filepath.Join(dir, strings.ReplaceAll(key, "/", "_")+".json")
		for _, p := range []string{"seriesId", "artistId", "movieId"} {
			if v := r.URL.Query().Get(p); v != "" {
				file = filepath.Join(dir, key, v+".json")
			}
		}
		b, err := os.ReadFile(file) //nolint:gosec // test fixtures
		if err != nil {
			http.NotFound(w, r)
			return
		}
		if app == "seerr" && (key == "user" || key == "request") {
			b = page(b, r)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(b) //nolint:gosec // serves test fixtures as JSON
	})
}

// page wraps a stored array as one Seerr page (take/skip).
func page(b []byte, r *http.Request) []byte {
	var all []json.RawMessage
	_ = json.Unmarshal(b, &all)
	take, _ := strconv.Atoi(r.URL.Query().Get("take"))
	skip, _ := strconv.Atoi(r.URL.Query().Get("skip"))
	if take <= 0 {
		take = 10
	}
	end := min(skip+take, len(all))
	results := []json.RawMessage{}
	if skip < len(all) {
		results = all[skip:end]
	}
	out, _ := json.Marshal(map[string]any{
		"pageInfo": map[string]int{"pages": (len(all) + take - 1) / take, "pageSize": take, "results": len(all), "page": skip/take + 1},
		"results":  results,
	})
	return out
}

// Disk lists the files that stand in for the owner's disk in one fixture
// set (all but the films whose files are gone).
func Disk(dir string) ([]string, error) {
	b, err := os.ReadFile(filepath.Join(dir, "disk.txt")) //nolint:gosec // test fixtures
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out, nil
}

// MakeDisk creates every disk file of a stack under base, mapping
// "/media/..." to base/"...". Each file holds a few unique bytes.
func MakeDisk(base string, stack map[string]string) (int, error) {
	return MakeDiskFrom(Dir(), base, stack)
}

// MakeDiskFrom is MakeDisk reading fixtures from dir.
func MakeDiskFrom(dir, base string, stack map[string]string) (int, error) {
	n := 0
	apps := make([]string, 0, len(stack))
	for a := range stack {
		apps = append(apps, a)
	}
	sort.Strings(apps)
	for _, app := range apps {
		files, err := Disk(filepath.Join(dir, stack[app]))
		if err != nil {
			return n, err
		}
		for _, f := range files {
			p := filepath.Join(base, filepath.FromSlash(strings.TrimPrefix(f, "/media/")))
			if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
				return n, err
			}
			if err := os.WriteFile(p, []byte(fmt.Sprintf("fixture %s\n", f)), 0o600); err != nil {
				return n, err
			}
			n++
		}
	}
	return n, nil
}

// Key is the API key every fake app expects for kind.
func Key(app string) string { return "fixture-" + app + "-key-0000000000000000" }

// DiskFS is a Stat-only file system holding a stack's disk files at their
// original /media/... paths (and the folders above them).
type DiskFS struct {
	files map[string]bool
	dirs  map[string]bool
}

// NewDiskFS builds a DiskFS for a stack.
func NewDiskFS(stack map[string]string) (*DiskFS, error) {
	d := &DiskFS{files: map[string]bool{}, dirs: map[string]bool{"/media": true}}
	for _, dir := range stack {
		files, err := Disk(filepath.Join(Dir(), dir))
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			d.files[f] = true
			for p := path.Dir(f); p != "/" && p != "."; p = path.Dir(p) {
				d.dirs[p] = true
			}
		}
	}
	// Root folders exist even when empty.
	for _, r := range []string{"/media/films", "/media/tv", "/media/music"} {
		d.dirs[r] = true
	}
	return d, nil
}

// Stat implements migrate.FS.
func (d *DiskFS) Stat(name string) (fs.FileInfo, error) {
	switch {
	case d.files[name]:
		return info{name: path.Base(name)}, nil
	case d.dirs[name]:
		return info{name: path.Base(name), dir: true}, nil
	}
	return nil, &fs.PathError{Op: "stat", Path: name, Err: fs.ErrNotExist}
}

type info struct {
	name string
	dir  bool
}

func (i info) Name() string { return i.name }
func (i info) Size() int64  { return 8 }
func (i info) Mode() fs.FileMode {
	if i.dir {
		return fs.ModeDir | 0o755
	}
	return 0o644
}
func (i info) ModTime() time.Time { return time.Date(2026, 11, 20, 10, 58, 0, 0, time.UTC) }
func (i info) IsDir() bool        { return i.dir }
func (i info) Sys() any           { return nil }

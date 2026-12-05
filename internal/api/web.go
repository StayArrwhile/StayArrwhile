package api

import (
	"bytes"
	"errors"
	"html"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"
)

const notBuilt = `<!doctype html><html lang="en"><meta charset="utf-8"><title>StayArrwhile</title>
<body style="background:#0A0F0E;color:#ECE7DA;font-family:system-ui;padding:32px">
<h1>The web app isn't built into this binary</h1>
<p>Run <code>make build</code> for a release binary, or <code>make dev</code> and open the Vite address for development.</p>
<p>The API is running at <code>/api/v1</code>.</p></body></html>`

// webHandler serves the embedded single-page app. Unknown paths get
// index.html so client-side routes work on reload. With no owner yet, every
// page redirects to /setup.
func init() {
	// The PWA manifest (web/public/manifest.webmanifest); not in Go's
	// built-in table, and distroless images have no /etc/mime.types.
	_ = mime.AddExtensionType(".webmanifest", "application/manifest+json")
}

func (s *Server) webHandler() http.Handler {
	var index []byte
	if s.Web != nil {
		if b, err := fs.ReadFile(s.Web, "index.html"); err == nil {
			// Tell the app its URL base; assets are referenced relatively.
			base := s.cfg.URLBase + "/"
			tag := `<base href="` + html.EscapeString(base) + `"><meta name="stayarr-base" content="` + html.EscapeString(s.cfg.URLBase) + `">`
			index = bytes.Replace(b, []byte("<!--stayarr-base-->"), []byte(tag), 1)
		}
	}
	files := http.FileServerFS(s.Web)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		rel := strings.TrimPrefix(r.URL.Path, s.cfg.URLBase)
		rel = strings.TrimPrefix(path.Clean("/"+rel), "/")

		if s.Web != nil && rel != "" && rel != "index.html" {
			if st, err := fs.Stat(s.Web, rel); err == nil && !st.IsDir() {
				if strings.HasPrefix(rel, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				} else {
					w.Header().Set("Cache-Control", "no-cache")
				}
				r2 := r.Clone(r.Context())
				r2.URL.Path = "/" + rel
				files.ServeHTTP(w, r2)
				return
			} else if !errors.Is(err, fs.ErrNotExist) && err != nil {
				s.log.Warn("web asset stat failed", "path", rel, "err", err)
			}
			if path.Ext(rel) != "" {
				http.NotFound(w, r)
				return
			}
		}

		// Page routes.
		if need, err := s.Auth.NeedsOwner(r.Context()); err == nil && need && rel != "setup" {
			http.Redirect(w, r, s.cfg.URLBase+"/setup", http.StatusFound)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if index == nil {
			_, _ = w.Write([]byte(notBuilt))
			return
		}
		http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(index))
	})
}

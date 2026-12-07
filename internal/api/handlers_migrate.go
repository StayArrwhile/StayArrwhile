package api

import (
	"errors"
	"fmt"
	"net/http"

	apigen "github.com/stayarrwhile/stayarrwhile/internal/api/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/migrate"
)

// migrateError writes a plain-words problem for importer errors.
func (s *Server) migrateError(w http.ResponseWriter, r *http.Request, what string, err error) {
	var p *migrate.Problem
	var fe *migrate.FieldError
	switch {
	case errors.Is(err, migrate.ErrNotFound):
		problem(w, http.StatusNotFound, "No import yet", "There's no scan of your *arr apps to show.",
			"Enter where your apps run, then press Scan.")
	case errors.As(err, &p):
		problem(w, p.Status, p.Title, p.Detail, p.Fix)
	case errors.As(err, &fe):
		fieldsProblem(w, []apigen.FieldError{{Field: fe.Field, Message: fe.Msg}})
	default:
		s.serverError(w, r, what, err)
	}
}

// GetMigrateSources implements GET /migrate/sources.
func (s *Server) GetMigrateSources(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	src, err := s.Migrate.Sources(r.Context())
	if err != nil {
		s.migrateError(w, r, "read the import sources", err)
		return
	}
	writeJSON(w, http.StatusOK, src)
}

// importFix is where a signed-in person imports: saving the apps, scanning,
// deciding and starting are a person's (keytrust.go), as an import brings
// people in.
const importFix = "Sign in as the owner or an admin, then import in System · Import from *arr."

// SaveMigrateSources implements PUT /migrate/sources.
func (s *Server) SaveMigrateSources(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdminPerson(w, r, keyPersonDetail, importFix); !ok {
		return
	}
	var in apigen.MigrateSourcesInput
	if !decode(w, r, &in) {
		return
	}
	apps := make([]migrate.SourceInput, 0, len(in.Apps))
	for _, a := range in.Apps {
		k := migrate.Kind(a.Kind)
		if !k.Valid() {
			fieldsProblem(w, []apigen.FieldError{{Field: "apps", Message: fmt.Sprintf("%q isn't one of the six apps.", a.Kind)}})
			return
		}
		apps = append(apps, migrate.SourceInput{Kind: k, URL: a.Url, Enabled: a.Enabled, APIKey: a.ApiKey})
	}
	src, err := s.Migrate.SaveSources(r.Context(), in.Host, apps)
	if err != nil {
		s.migrateError(w, r, "save the import sources", err)
		return
	}
	writeJSON(w, http.StatusOK, src)
}

// ProbeMigrateSources implements POST /migrate/probe.
func (s *Server) ProbeMigrateSources(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	out, err := s.Migrate.Probe(r.Context())
	if err != nil {
		s.migrateError(w, r, "check your *arr apps", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// StartMigrateScan implements POST /migrate/scan.
func (s *Server) StartMigrateScan(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdminPerson(w, r, keyPersonDetail, importFix); !ok {
		return
	}
	run, _, err := s.Migrate.Scan(r.Context())
	if err != nil {
		s.migrateError(w, r, "start the scan", err)
		return
	}
	v, err := s.Migrate.Get(r.Context(), run.ID)
	if err != nil {
		s.migrateError(w, r, "read the scan", err)
		return
	}
	writeJSON(w, http.StatusAccepted, v)
}

// GetLatestMigrateRun implements GET /migrate/latest.
func (s *Server) GetLatestMigrateRun(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	v, err := s.Migrate.Latest(r.Context())
	if err != nil {
		s.migrateError(w, r, "read the import", err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// GetMigrateRun implements GET /migrate/runs/{id}.
func (s *Server) GetMigrateRun(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	v, err := s.Migrate.Get(r.Context(), id)
	if err != nil {
		s.migrateError(w, r, "read the import", err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func decisionsFrom(in apigen.MigrateDecisions) migrate.Decisions {
	return migrate.Decisions{Conflicts: in.Conflicts, Roots: in.Roots}
}

// DecideMigrateRun implements PUT /migrate/runs/{id}/decisions.
func (s *Server) DecideMigrateRun(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdminPerson(w, r, keyPersonDetail, importFix); !ok {
		return
	}
	var in apigen.MigrateDecisions
	if !decode(w, r, &in) {
		return
	}
	plan, err := s.Migrate.Decide(r.Context(), id, decisionsFrom(in))
	if err != nil {
		s.migrateError(w, r, "save your decisions", err)
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

// StartMigrateRun implements POST /migrate/runs/{id}/start.
func (s *Server) StartMigrateRun(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdminPerson(w, r, keyPersonDetail, importFix); !ok {
		return
	}
	var in apigen.MigrateDecisions
	if !decode(w, r, &in) {
		return
	}
	v, err := s.Migrate.Start(r.Context(), id, decisionsFrom(in))
	if err != nil {
		s.migrateError(w, r, "start the import", err)
		return
	}
	writeJSON(w, http.StatusAccepted, v)
}

// GetMigrateReport implements GET /migrate/runs/{id}/report.
func (s *Server) GetMigrateReport(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	b, err := s.Migrate.ReportJSON(r.Context(), id)
	if err != nil {
		s.migrateError(w, r, "build the report", err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="stayarrwhile-import-%d.json"`, id))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(b)
}

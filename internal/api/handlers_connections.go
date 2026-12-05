package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	apigen "github.com/stayarrwhile/stayarrwhile/internal/api/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers"
)

// ListIndexers implements GET /indexers.
func (s *Server) ListIndexers(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	ixs, err := s.Indexers.List(r.Context())
	if err != nil {
		s.fail(w, r, "list indexers", err)
		return
	}
	writeJSON(w, http.StatusOK, ixs)
}

// CreateIndexer implements POST /indexers.
func (s *Server) CreateIndexer(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in indexers.Input
	if !decode(w, r, &in) {
		return
	}
	ix, err := s.Indexers.Create(r.Context(), in)
	if err != nil {
		s.fail(w, r, "add the indexer", err)
		return
	}
	writeJSON(w, http.StatusCreated, ix)
}

// UpdateIndexer implements PUT /indexers/{id}.
func (s *Server) UpdateIndexer(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in indexers.Input
	if !decode(w, r, &in) {
		return
	}
	ix, err := s.Indexers.Update(r.Context(), id, in)
	if err != nil {
		s.fail(w, r, "save the indexer", err)
		return
	}
	writeJSON(w, http.StatusOK, ix)
}

// DeleteIndexer implements DELETE /indexers/{id}.
func (s *Server) DeleteIndexer(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	if err := s.Indexers.Delete(r.Context(), id); err != nil {
		s.fail(w, r, "remove the indexer", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ListClients implements GET /clients.
func (s *Server) ListClients(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	cs, err := s.Downloads.Clients(r.Context())
	if err != nil {
		s.fail(w, r, "list download clients", err)
		return
	}
	writeJSON(w, http.StatusOK, cs)
}

// CreateClient implements POST /clients.
func (s *Server) CreateClient(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in downloads.ClientInput
	if !decode(w, r, &in) {
		return
	}
	c, err := s.Downloads.CreateClient(r.Context(), in)
	var tf *downloads.TestFailed
	if errors.As(err, &tf) {
		testFailed(w, in.Kind, tf.Err)
		return
	}
	if err != nil {
		s.fail(w, r, "add the download client", err)
		return
	}
	writeJSON(w, http.StatusCreated, c)
}

// TestClientInput implements POST /clients/test.
func (s *Server) TestClientInput(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in struct {
		downloads.ClientInput
		ID int64 `json:"id"`
	}
	if !decode(w, r, &in) {
		return
	}
	v, warnings, err := s.Downloads.TestInput(r.Context(), in.ClientInput, in.ID)
	if err != nil {
		var fe *downloads.FieldError
		if asField(err, &fe) {
			s.fail(w, r, "", err)
			return
		}
		testFailed(w, in.Kind, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.ClientTest{Version: v, Warnings: orEmpty(warnings)})
}

// UpdateClient implements PUT /clients/{id}.
func (s *Server) UpdateClient(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in downloads.ClientInput
	if !decode(w, r, &in) {
		return
	}
	c, err := s.Downloads.UpdateClient(r.Context(), id, in)
	if err != nil {
		s.fail(w, r, "save the download client", err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

// DeleteClient implements DELETE /clients/{id}.
func (s *Server) DeleteClient(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	// A client's downloads go with it: removing one while it has downloads
	// on their way, or waiting to import, forgot them, and their titles
	// were searched and grabbed again (field notes item 137, W1-2).
	var active int
	var name string
	if err := s.DB.SQL.QueryRowContext(r.Context(), `SELECT count(*), coalesce((SELECT name FROM download_clients WHERE id = ?1), '')
		FROM downloads WHERE client_id = ?1 AND status IN ('queued', 'downloading', 'paused', 'completed', 'importing', 'blocked')`, id).Scan(&active, &name); err != nil {
		s.fail(w, r, "check the download client", err)
		return
	}
	if active > 0 {
		what := "1 download"
		if active > 1 {
			what = strconv.Itoa(active) + " downloads"
		}
		problem(w, http.StatusConflict, "Client in use",
			name+" has "+what+" on its way or waiting to import. Removing it would forget them, and their titles would be searched and grabbed again.",
			"Let them finish, or remove them in Activity, then remove the client. To stop using it meanwhile, switch it off.")
		return
	}
	if err := s.Downloads.DeleteClient(r.Context(), id); err != nil {
		s.fail(w, r, "remove the download client", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// TestClient implements POST /clients/{id}/test.
func (s *Server) TestClient(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	v, warnings, err := s.Downloads.TestClient(r.Context(), id)
	if err != nil {
		problem(w, http.StatusBadGateway, "The client didn't answer", err.Error()+".", "Check the host, port and password or API key, then test again.")
		return
	}
	writeJSON(w, http.StatusOK, apigen.ClientTest{Version: v, Warnings: orEmpty(warnings)})
}

// GetClientFolders implements GET /clients/{id}/folders.
func (s *Server) GetClientFolders(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	if _, err := s.DB.Q.GetDownloadClient(r.Context(), id); err != nil {
		s.fail(w, r, "read the client", err)
		return
	}
	rows, err := s.Downloads.Folders(r.Context(), id)
	if err != nil {
		problem(w, http.StatusBadGateway, "The client didn't say where it saves", err.Error()+".", "Check it is running, then open Settings · Connections again.")
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

// ListRemotePathMappings implements GET /remote-path-mappings.
func (s *Server) ListRemotePathMappings(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	ms, err := s.Downloads.Mappings(r.Context())
	if err != nil {
		s.fail(w, r, "list path mappings", err)
		return
	}
	writeJSON(w, http.StatusOK, ms)
}

func (s *Server) saveMapping(w http.ResponseWriter, r *http.Request, id int64, status int) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in downloads.Mapping
	if !decode(w, r, &in) {
		return
	}
	in.ID = id
	m, err := s.Downloads.SaveMapping(r.Context(), in)
	if err != nil {
		s.fail(w, r, "save the path mapping", err)
		return
	}
	writeJSON(w, status, m)
}

// CreateRemotePathMapping implements POST /remote-path-mappings.
func (s *Server) CreateRemotePathMapping(w http.ResponseWriter, r *http.Request) {
	s.saveMapping(w, r, 0, http.StatusCreated)
}

// UpdateRemotePathMapping implements PUT /remote-path-mappings/{id}.
func (s *Server) UpdateRemotePathMapping(w http.ResponseWriter, r *http.Request, id int64) {
	s.saveMapping(w, r, id, http.StatusOK)
}

// DeleteRemotePathMapping implements DELETE /remote-path-mappings/{id}.
func (s *Server) DeleteRemotePathMapping(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	if err := s.Downloads.DeleteMapping(r.Context(), id); err != nil {
		s.fail(w, r, "remove the path mapping", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func asField(err error, fe **downloads.FieldError) bool {
	return errors.As(err, fe)
}

// testFailed reports a failed connection test as its own problem, with the
// client's own words (field notes item 8), rather than as an error on the
// Host field at the top of a long form.
func testFailed(w http.ResponseWriter, kind string, err error) {
	msg := err.Error()
	// A sentence starts with a capital, but "qBittorrent" keeps its own.
	if len(msg) > 1 && (msg[1] < 'A' || msg[1] > 'Z') {
		msg = strings.ToUpper(msg[:1]) + msg[1:]
	}
	if !strings.HasSuffix(msg, ".") {
		msg += "."
	}
	fix := "Check the host, port, user name and password, then try again. Nothing was saved."
	if kind == "sabnzbd" {
		fix = "Check the host, port and API key, then try again. Nothing was saved."
	}
	problem(w, http.StatusUnprocessableEntity, "The connection test failed", msg, fix)
}

// orEmpty is a list for JSON: [] rather than null.
func orEmpty(xs []string) []string {
	if xs == nil {
		return []string{}
	}
	return xs
}

package downloads

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads/client"
	"github.com/stayarrwhile/stayarrwhile/internal/pathmatch"
)

// --- Remote path mappings ---

// Mapping is one remote path mapping.
type Mapping struct {
	ID         int64  `json:"id"`
	Host       string `json:"host"`
	RemotePath string `json:"remotePath"`
	LocalPath  string `json:"localPath"`
}

// Mappings lists remote path mappings.
func (s *Service) Mappings(ctx context.Context) ([]Mapping, error) {
	rows, err := s.DB.Q.ListRemotePathMappings(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Mapping, 0, len(rows))
	for _, r := range rows {
		out = append(out, Mapping{ID: r.ID, Host: r.Host, RemotePath: r.RemotePath, LocalPath: r.LocalPath})
	}
	return out, nil
}

// SaveMapping creates (ID 0) or updates a mapping.
func (s *Service) SaveMapping(ctx context.Context, m Mapping) (Mapping, error) {
	m.Host = strings.TrimSpace(m.Host)
	m.RemotePath = strings.TrimSpace(m.RemotePath)
	m.LocalPath = strings.TrimSpace(m.LocalPath)
	if m.Host == "" {
		return m, &FieldError{"host", "Enter the download client's host, as in its connection."}
	}
	if m.RemotePath == "" || m.LocalPath == "" {
		return m, &FieldError{"remotePath", "Enter both the path the client reports and where StayArrwhile sees it."}
	}
	if m.ID == 0 {
		r, err := s.DB.Q.CreateRemotePathMapping(ctx, dbgen.CreateRemotePathMappingParams{Host: m.Host, RemotePath: m.RemotePath, LocalPath: m.LocalPath})
		if err != nil {
			if strings.Contains(err.Error(), "UNIQUE") {
				return m, &FieldError{"remotePath", "This host already maps that remote path."}
			}
			return m, err
		}
		m.ID = r.ID
		return m, nil
	}
	return m, s.DB.Q.UpdateRemotePathMapping(ctx, dbgen.UpdateRemotePathMappingParams{ID: m.ID, Host: m.Host, RemotePath: m.RemotePath, LocalPath: m.LocalPath})
}

// DeleteMapping removes a mapping.
func (s *Service) DeleteMapping(ctx context.Context, id int64) error {
	return s.DB.Q.DeleteRemotePathMapping(ctx, id)
}

// LocalPath translates a client-reported path through the mappings for the
// client's host. Paths are compared with "/" separators.
func (s *Service) LocalPath(ctx context.Context, clientID int64, remote string) string {
	cfg, err := s.DB.Q.GetDownloadClient(ctx, clientID)
	if err != nil {
		return remote
	}
	rows, err := s.DB.Q.ListRemotePathMappings(ctx)
	if err != nil {
		return remote
	}
	return MapPath(rows, cfg.Host, remote)
}

// MapPath applies the longest matching mapping for host. Windows paths
// match without regard to case (field notes item 10), others with it.
func MapPath(rows []dbgen.RemotePathMapping, host, remote string) string {
	best := -1
	out := remote
	for _, r := range rows {
		if !strings.EqualFold(r.Host, host) {
			continue
		}
		root := pathmatch.Norm(r.RemotePath)
		if rest, ok := pathmatch.Within(remote, root); ok && len(root) > best {
			best = len(root)
			out = pathmatch.Join(r.LocalPath, rest)
		}
	}
	return out
}

// FolderRow is one folder a client saves into, checked against what
// StayArrwhile sees (field notes item 10).
type FolderRow struct {
	RemotePath string `json:"remotePath"`
	Role       string `json:"role"` // save | incomplete | category
	Category   string `json:"category,omitempty"`
	// LocalPath is where StayArrwhile sees (or would see) the folder.
	LocalPath string `json:"localPath,omitempty"`
	// Status: mapped (a mapping covers it and the folder is there), visible
	// (the same path works here), suggested (StayArrwhile knows where it is
	// mounted: add this mapping), mapping_broken (a mapping points
	// somewhere StayArrwhile can't see) or unseen (not visible at all).
	Status  string `json:"status"`
	Message string `json:"message"`
}

// Folders asks a client where it saves and checks each folder: whether a
// mapping covers it, whether StayArrwhile sees it as is, or which mapping
// would make it visible (from where the installer mounted the client's
// folder). Clients that can't say return no rows.
func (s *Service) Folders(ctx context.Context, id int64) ([]FolderRow, error) {
	cfg, err := s.DB.Q.GetDownloadClient(ctx, id)
	if err != nil {
		return nil, err
	}
	fc, ok := s.client(ctx, cfg).(client.Folders)
	if !ok {
		return []FolderRow{}, nil
	}
	folders, err := fc.SaveFolders(ctx)
	if err != nil {
		return nil, fmt.Errorf("%s didn't say where it saves: %w", cfg.Name, err)
	}
	maps, err := s.DB.Q.ListRemotePathMappings(ctx)
	if err != nil {
		return nil, err
	}
	seen := func(p string) bool {
		st, err := os.Stat(filepath.FromSlash(p))
		return err == nil && st.IsDir()
	}
	out := make([]FolderRow, 0, len(folders))
	for _, f := range folders {
		row := FolderRow{RemotePath: f.Path, Role: f.Role, Category: f.Category}
		mapped := MapPath(maps, cfg.Host, f.Path)
		local, known := pathmatch.Translate(s.HostPaths, f.Path)
		switch {
		case mapped != f.Path && seen(mapped):
			row.Status, row.LocalPath = "mapped", mapped
			row.Message = "StayArrwhile sees this folder at " + mapped + "."
		case mapped != f.Path:
			row.Status, row.LocalPath = "mapping_broken", mapped
			row.Message = "A mapping sends this folder to " + mapped + ", which StayArrwhile can't see."
			if known && local != mapped {
				row.Message += " It is mounted at " + local + ": change the mapping to that."
				row.LocalPath = local
			}
		case seen(f.Path):
			row.Status, row.LocalPath = "visible", f.Path
			row.Message = "StayArrwhile sees this folder at the same path; no mapping is needed."
		case known:
			row.Status, row.LocalPath = "suggested", local
			row.Message = "This folder is mounted at " + local + ". Add a mapping so imports find it."
		default:
			row.Status = "unseen"
			row.Message = "StayArrwhile can't see this folder, so it can't import from it. Mount it into the container (the Windows installer asks for the download folder) and add a remote path mapping."
		}
		out = append(out, row)
	}
	return out, nil
}

// GetDownload returns a download row.
func (s *Service) GetDownload(ctx context.Context, id int64) (dbgen.Download, error) {
	d, err := s.DB.Q.GetDownload(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return d, err
	}
	return d, err
}

// refreshPath stores where the client keeps a download's files now.
func (s *Service) refreshPath(ctx context.Context, d dbgen.Download, it client.Item) dbgen.Download {
	if it.OutputPath == "" || (it.OutputPath == d.OutputPath && string(it.State) == d.ClientState) {
		return d
	}
	if err := s.DB.Q.RefreshDownloadPath(ctx, dbgen.RefreshDownloadPathParams{
		ID: d.ID, OutputPath: it.OutputPath, ClientState: string(it.State), Now: s.Clock.Now().UnixMilli(),
	}); err != nil {
		s.Log.Warn("refresh download path", "download_id", d.ID, "err", err)
		return d
	}
	if it.OutputPath != d.OutputPath {
		s.Log.Info("download moved in the client", "download_id", d.ID, "title", d.Title, "from", d.OutputPath, "to", it.OutputPath)
	}
	d.OutputPath, d.ClientState = it.OutputPath, string(it.State)
	return d
}

// Refresh asks the client where a finished download's files are now,
// before an import (Try again included) reads them. ready is false when
// the client says the download isn't finished yet (its files are still
// being moved, say): the download goes back to the queue, and the poller
// queues the import again once the client is done. A client that can't be
// reached, or no longer lists the download, leaves the stored path.
func (s *Service) Refresh(ctx context.Context, d dbgen.Download) (out dbgen.Download, ready bool) {
	it, found, err := s.ClientItem(ctx, d)
	if err != nil {
		s.Log.Info("client unreachable before import; using the stored path", "download_id", d.ID, "err", err)
		return d, true
	}
	if !found {
		return d, true
	}
	d = s.refreshPath(ctx, d, it)
	if it.State == client.Completed {
		return d, true
	}
	cfg, err := s.DB.Q.GetDownloadClient(ctx, d.ClientID)
	if err != nil {
		return d, true
	}
	s.Log.Info("download not finished in the client yet; import waits", "download_id", d.ID, "title", d.Title, "client_state", it.State)
	back := d
	back.Status = "downloading" // so track records the client's state and queues the import when it is done
	s.trackFrom(ctx, cfg, back, it, true, d.Status)
	s.Wake()
	return d, false
}

// ClientItem fetches the client's current view of a download.
func (s *Service) ClientItem(ctx context.Context, d dbgen.Download) (client.Item, bool, error) {
	cfg, err := s.DB.Q.GetDownloadClient(ctx, d.ClientID)
	if err != nil {
		return client.Item{}, false, err
	}
	cat := CategoryFor(cfg, d.ItemKind)
	items, err := s.client(ctx, cfg).Items(ctx, cat)
	if err != nil {
		return client.Item{}, false, err
	}
	for _, it := range items {
		if strings.EqualFold(it.ID, d.DownloadID) {
			return it, true, nil
		}
	}
	// Not in its category now: the category may have changed since the
	// grab (audit R2-5).
	byID := map[string]client.Item{}
	if err := s.findElsewhere(ctx, cfg, byID, []dbgen.Download{d}); err != nil {
		return client.Item{}, false, err
	}
	it, ok := byID[strings.ToLower(d.DownloadID)]
	return it, ok, nil
}

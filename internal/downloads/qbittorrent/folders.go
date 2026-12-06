package qbittorrent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/stayarrwhile/stayarrwhile/internal/downloads/client"
	"github.com/stayarrwhile/stayarrwhile/internal/pathmatch"
)

// Where qBittorrent saves. The preferences are save_path,
// temp_path_enabled and temp_path (src/webui/api/appcontroller.cpp,
// preferencesAction); the categories are {"name": {"name", "savePath"}}
// (torrentscontroller.cpp, categoriesAction).

type savePrefs struct {
	SavePath        string `json:"save_path"`
	TempPathEnabled bool   `json:"temp_path_enabled"`
	TempPath        string `json:"temp_path"`
}

func (c *Client) prefs(ctx context.Context) (savePrefs, error) {
	var p savePrefs
	b, err := c.do(ctx, http.MethodGet, "/api/v2/app/preferences", nil)
	if err != nil {
		return p, err
	}
	if err := json.Unmarshal(b, &p); err != nil {
		return p, fmt.Errorf("qBittorrent sent unexpected preferences: %w", err)
	}
	return p, nil
}

// categories maps each category to its folder as qBittorrent has it
// ("" or relative: under the save folder).
func (c *Client) categories(ctx context.Context) (map[string]string, error) {
	b, err := c.do(ctx, http.MethodGet, "/api/v2/torrents/categories", nil)
	if err != nil {
		return nil, err
	}
	var cats map[string]struct {
		Name     string `json:"name"`
		SavePath string `json:"savePath"`
	}
	if err := json.Unmarshal(b, &cats); err != nil {
		return nil, fmt.Errorf("qBittorrent sent unexpected categories: %w", err)
	}
	out := make(map[string]string, len(cats))
	for n, cat := range cats {
		out[n] = cat.SavePath
	}
	return out, nil
}

func sortedNames(m map[string]string) []string {
	names := make([]string, 0, len(m))
	for n := range m {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// absolute reports whether a path qBittorrent reports is a whole path.
func absolute(p string) bool {
	return strings.HasPrefix(p, "/") || pathmatch.IsWindows(pathmatch.Norm(p))
}

// under puts a category's relative folder (or its name) under root.
func under(root, rel string) string {
	return pathmatch.Join(pathmatch.Norm(root), "/"+strings.Trim(pathmatch.Norm(rel), "/"))
}

// DownloadFolders lists every folder qBittorrent saves torrents into
// (client.EveryFolder): the save folder, the folder for unfinished ones,
// and every category's, an empty or relative one under the save folder
// (and under the unfinished folder), as qBittorrent puts them. Left in the
// download folder never deletes one of them as a download's own. Unlike
// SaveFolders, a list without the categories is an error: it isn't every
// folder.
func (c *Client) DownloadFolders(ctx context.Context) ([]client.Folder, error) {
	prefs, err := c.prefs(ctx)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(prefs.SavePath) == "" {
		return nil, errors.New("qBittorrent didn't say where it saves")
	}
	cats, err := c.categories(ctx)
	if err != nil {
		return nil, fmt.Errorf("qBittorrent didn't list its categories: %w", err)
	}
	out := []client.Folder{{Path: prefs.SavePath, Role: "save"}}
	temp := ""
	if prefs.TempPathEnabled && strings.TrimSpace(prefs.TempPath) != "" {
		temp = prefs.TempPath
		out = append(out, client.Folder{Path: temp, Role: "incomplete"})
	}
	for _, n := range sortedNames(cats) {
		p := strings.TrimSpace(cats[n])
		switch {
		case p == "":
			p = under(prefs.SavePath, n)
		case !absolute(p):
			p = under(prefs.SavePath, p)
		}
		out = append(out, client.Folder{Path: p, Role: "category", Category: n})
		if temp != "" {
			out = append(out, client.Folder{Path: under(temp, n), Role: "incomplete", Category: n})
		}
	}
	return out, nil
}

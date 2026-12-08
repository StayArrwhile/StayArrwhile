// Package sabnzbd drives SABnzbd through its JSON API.
package sabnzbd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/downloads/client"
	"github.com/stayarrwhile/stayarrwhile/internal/httpx"
)

// Client is a SABnzbd connection.
type Client struct {
	BaseURL string // http://host:port[/sabnzbd]
	APIKey  string
	HTTP    *http.Client
}

var _ client.Client = (*Client)(nil)

func (c *Client) get(ctx context.Context, params url.Values, dst any) error {
	params.Set("apikey", c.APIKey)
	params.Set("output", "json")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(c.BaseURL, "/")+"/api?"+params.Encode(), nil)
	if err != nil {
		return err
	}
	return c.send(req, dst)
}

func (c *Client) send(req *http.Request, dst any) error {
	resp, err := httpx.Do(c.HTTP, nil, "", req)
	if err != nil {
		return errors.New("SABnzbd " + strings.ReplaceAll(err.Error(), c.APIKey, "••••"))
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return err
	}
	var e struct {
		Status *bool  `json:"status"`
		Error  string `json:"error"`
	}
	if json.Unmarshal(body, &e) == nil && e.Error != "" {
		if strings.Contains(strings.ToLower(e.Error), "api key") {
			return errors.New("SABnzbd rejected the API key")
		}
		return errors.New("SABnzbd: " + e.Error)
	}
	if strings.HasPrefix(strings.TrimSpace(string(body)), "error") {
		return errors.New("SABnzbd: " + strings.TrimSpace(string(body)))
	}
	if dst == nil {
		return nil
	}
	if err := json.Unmarshal(body, dst); err != nil {
		return fmt.Errorf("SABnzbd sent an unexpected answer: %w", err)
	}
	return nil
}

// Test reads the version (and checks the API key with a queue call).
func (c *Client) Test(ctx context.Context) (string, error) {
	var v struct {
		Version string `json:"version"`
	}
	if err := c.get(ctx, url.Values{"mode": {"version"}}, &v); err != nil {
		return "", err
	}
	var q map[string]any
	if err := c.get(ctx, url.Values{"mode": {"queue"}, "limit": {"1"}}, &q); err != nil {
		return "", err
	}
	return v.Version, nil
}

// Categories lists SABnzbd's categories (Config › Categories), as it
// reports them: lower case, "*" the default.
func (c *Client) Categories(ctx context.Context) ([]string, error) {
	var out struct {
		Categories []string `json:"categories"`
	}
	if err := c.get(ctx, url.Values{"mode": {"get_cats"}}, &out); err != nil {
		return nil, err
	}
	return out.Categories, nil
}

// MissingCategories says which of cats SABnzbd doesn't have. It files a
// download in a category it doesn't know under its default one, where
// StayArrwhile never finds it: failed as gone and grabbed again, over and
// over (audit C1-1).
func (c *Client) MissingCategories(ctx context.Context, cats []string) ([]string, error) {
	have, err := c.Categories(ctx)
	if err != nil {
		return nil, err
	}
	var missing []string
	for _, want := range cats {
		want = strings.TrimSpace(want)
		if want == "" {
			continue
		}
		found := false
		for _, h := range have {
			found = found || strings.EqualFold(h, want)
		}
		if !found && !slicesContainFold(missing, want) {
			missing = append(missing, want)
		}
	}
	return missing, nil
}

func slicesContainFold(list []string, s string) bool {
	for _, x := range list {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}

// CategoryProblem says, in plain words, that SABnzbd lacks categories.
func CategoryProblem(missing []string) string {
	return fmt.Sprintf("SABnzbd has no category %s, so it would put downloads in its default one, where StayArrwhile can't follow them. "+
		"Add it in SABnzbd › Config › Categories, or use one SABnzbd has in Settings › Connections.", strings.Join(quoteAll(missing), " or "))
}

func quoteAll(xs []string) []string {
	out := make([]string, len(xs))
	for i, x := range xs {
		out[i] = strconv.Quote(x)
	}
	return out
}

// Add uploads an NZB (or asks SABnzbd to fetch the URL) into a category.
func (c *Client) Add(ctx context.Context, a client.Add) (string, error) {
	var out struct {
		Status bool     `json:"status"`
		IDs    []string `json:"nzo_ids"`
	}
	// A category SABnzbd doesn't have would lose the download (audit C1-1).
	// A SABnzbd that can't list its categories is trusted.
	if missing, err := c.MissingCategories(ctx, []string{a.Category}); err == nil && len(missing) > 0 {
		return "", fmt.Errorf("%w: %s", client.ErrRefused, CategoryProblem(missing))
	}
	if len(a.Data) > 0 {
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		name := a.FileName
		if name == "" {
			name = a.Title + ".nzb"
		}
		fw, err := w.CreateFormFile("name", name)
		if err != nil {
			return "", err
		}
		_, _ = fw.Write(a.Data)
		_ = w.Close()
		q := url.Values{"mode": {"addfile"}, "cat": {a.Category}, "nzbname": {a.Title}, "apikey": {c.APIKey}, "output": {"json"}}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.BaseURL, "/")+"/api?"+q.Encode(), &buf)
		if err != nil {
			return "", err
		}
		req.Header.Set("Content-Type", w.FormDataContentType())
		if err := c.send(req, &out); err != nil {
			return "", err
		}
	} else {
		// Never a link for SABnzbd to fetch itself: that fetch could reach
		// this machine or the local network, past the guard every fetch
		// StayArrwhile makes keeps (fetchguard). The grab fetches the NZB.
		return "", errors.New("SABnzbd needs the NZB file itself, and it isn't given links to fetch")
	}
	if !out.Status || len(out.IDs) == 0 {
		return "", errors.New("SABnzbd didn't accept the NZB")
	}
	return out.IDs[0], nil
}

type queueResp struct {
	Queue struct {
		Paused bool   `json:"paused"`
		KBPS   string `json:"kbpersec"`
		Slots  []struct {
			ID         string `json:"nzo_id"`
			Filename   string `json:"filename"`
			Cat        string `json:"cat"`
			MB         string `json:"mb"`
			MBLeft     string `json:"mbleft"`
			Percentage string `json:"percentage"`
			Status     string `json:"status"`
			TimeLeft   string `json:"timeleft"`
		} `json:"slots"`
	} `json:"queue"`
}

type historyResp struct {
	History struct {
		Slots []struct {
			ID          string `json:"nzo_id"`
			Name        string `json:"name"`
			Category    string `json:"category"`
			Status      string `json:"status"`
			Storage     string `json:"storage"`
			FailMessage string `json:"fail_message"`
			Bytes       int64  `json:"bytes"`
		} `json:"slots"`
	} `json:"history"`
}

func mb(s string) int64 {
	f, _ := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return int64(f * (1 << 20))
}

func parseTimeLeft(s string) time.Duration {
	parts := strings.Split(s, ":")
	if len(parts) < 3 {
		return 0
	}
	var total time.Duration
	// "1:02:03:04" (days) or "02:03:04".
	mult := []time.Duration{time.Second, time.Minute, time.Hour, 24 * time.Hour}
	for i := 0; i < len(parts) && i < 4; i++ {
		n, _ := strconv.Atoi(parts[len(parts)-1-i])
		total += time.Duration(n) * mult[i]
	}
	return total
}

// Items lists queue and history entries in a category.
func (c *Client) Items(ctx context.Context, category string) ([]client.Item, error) {
	var q queueResp
	if err := c.get(ctx, url.Values{"mode": {"queue"}, "limit": {"500"}}, &q); err != nil {
		return nil, err
	}
	kbps, _ := strconv.ParseFloat(q.Queue.KBPS, 64)
	var out []client.Item
	active := 0
	for _, s := range q.Queue.Slots {
		// SABnzbd reports categories in lower case (audit C1-1).
		if category != "" && !strings.EqualFold(s.Cat, category) {
			continue
		}
		size, left := mb(s.MB), mb(s.MBLeft)
		pct, _ := strconv.ParseFloat(s.Percentage, 64)
		it := client.Item{ID: s.ID, Title: s.Filename, Category: s.Cat, Size: size, Left: left, Progress: pct / 100, ETA: parseTimeLeft(s.TimeLeft)}
		switch strings.ToLower(s.Status) {
		case "paused":
			it.State = client.Paused
		case "queued", "grabbing", "propagating", "fetching":
			it.State = client.Queued
		default:
			it.State = client.Downloading
			active++
		}
		if q.Queue.Paused {
			it.State = client.Paused
		}
		out = append(out, it)
	}
	// SABnzbd reports one overall speed; share it between active slots.
	if active > 0 {
		per := int64(kbps * 1024 / float64(active))
		for i := range out {
			if out[i].State == client.Downloading {
				out[i].SpeedBps = per
			}
		}
	}
	var h historyResp
	hq := url.Values{"mode": {"history"}, "limit": {"200"}}
	if category != "" {
		hq.Set("category", strings.ToLower(category))
	}
	if err := c.get(ctx, hq, &h); err != nil {
		return nil, err
	}
	for _, s := range h.History.Slots {
		if category != "" && !strings.EqualFold(s.Category, category) {
			continue
		}
		it := client.Item{ID: s.ID, Title: s.Name, Category: s.Category, Size: s.Bytes, OutputPath: s.Storage, Progress: 1}
		switch s.Status {
		case "Completed":
			it.State, it.SeedingDone = client.Completed, true
		case "Failed":
			it.State, it.Message, it.Progress = client.Failed, s.FailMessage, 0
		default: // Verifying, Repairing, Extracting, Moving, Running
			it.State, it.Message, it.Progress = client.Downloading, s.Status, 0.99
		}
		out = append(out, it)
	}
	return out, nil
}

// Remove deletes from the queue or history.
func (c *Client) Remove(ctx context.Context, id string, deleteData bool) error {
	del := "0"
	if deleteData {
		del = "1"
	}
	if err := c.get(ctx, url.Values{"mode": {"queue"}, "name": {"delete"}, "value": {id}, "del_files": {del}}, nil); err != nil {
		return err
	}
	return c.get(ctx, url.Values{"mode": {"history"}, "name": {"delete"}, "value": {id}, "del_files": {del}}, nil)
}

// SetPaused pauses or resumes one queue entry.
func (c *Client) SetPaused(ctx context.Context, id string, paused bool) error {
	name := "resume"
	if paused {
		name = "pause"
	}
	return c.get(ctx, url.Values{"mode": {"queue"}, "name": {name}, "value": {id}}, nil)
}

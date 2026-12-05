package migrate

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// AppSnapshot is everything read from one app: its probe and the raw API
// responses, keyed by path without the /api/vN prefix ("movie",
// "config/naming", "episode/12" for one series' episodes).
type AppSnapshot struct {
	Probe
	Source string                     `json:"source"`
	Data   map[string]json.RawMessage `json:"data,omitempty"`
}

// Has reports whether the app answered and was read.
func (a *AppSnapshot) Has() bool { return a != nil && a.Status == StatusConnected }

// Decode unmarshals one stored response into out. A missing key leaves out
// untouched and returns false.
func (a *AppSnapshot) Decode(key string, out any) bool {
	if a == nil || a.Data == nil {
		return false
	}
	raw, ok := a.Data[key]
	if !ok {
		return false
	}
	return json.Unmarshal(raw, out) == nil
}

// Snapshot is one scan of the whole stack.
type Snapshot struct {
	TakenAt int64          `json:"takenAt"`
	Apps    []*AppSnapshot `json:"apps"`
}

// App returns the snapshot of one app (nil if it wasn't part of the scan).
func (s *Snapshot) App(k Kind) *AppSnapshot {
	for _, a := range s.Apps {
		if a.Kind == k {
			return a
		}
	}
	return nil
}

// Encode gzips the snapshot for storage.
func (s *Snapshot) Encode() ([]byte, error) {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if err := json.NewEncoder(zw).Encode(s); err != nil {
		return nil, fmt.Errorf("encode snapshot: %w", err)
	}
	if err := zw.Close(); err != nil {
		return nil, fmt.Errorf("compress snapshot: %w", err)
	}
	return buf.Bytes(), nil
}

// DecodeSnapshot reverses Encode.
func DecodeSnapshot(b []byte) (*Snapshot, error) {
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("open snapshot: %w", err)
	}
	var s Snapshot
	if err := json.NewDecoder(io.LimitReader(zr, 2<<30)).Decode(&s); err != nil {
		return nil, fmt.Errorf("decode snapshot: %w", err)
	}
	return &s, nil
}

// SecretSink stores a secret value read from an old app (an indexer's API
// key, a download client's password) under ref, encrypted.
type SecretSink func(ctx context.Context, ref, value string) error

// ProgressFunc reports scan progress in plain words.
type ProgressFunc func(frac float64, msg string)

type endpoint struct {
	path     string // under the app's API prefix
	optional bool   // a 404 here is fine (older or newer versions)
}

var fetchLists = map[Kind]struct {
	prefix string
	eps    []endpoint
}{
	Radarr: {"/api/v3/", []endpoint{
		{"movie", false}, {"qualityprofile", false}, {"customformat", false}, {"rootfolder", false}, {"tag", false},
		{"qualitydefinition", true}, {"delayprofile", true}, {"config/naming", true}, {"downloadclient", true},
		{"remotepathmapping", true}, {"indexer", true},
	}},
	Sonarr: {"/api/v3/", []endpoint{
		{"series", false}, {"qualityprofile", false}, {"customformat", true}, {"rootfolder", false}, {"tag", false},
		{"qualitydefinition", true}, {"delayprofile", true}, {"config/naming", true}, {"downloadclient", true},
		{"remotepathmapping", true}, {"indexer", true}, {"languageprofile", true},
	}},
	Lidarr: {"/api/v1/", []endpoint{
		{"artist", false}, {"qualityprofile", false}, {"metadataprofile", false}, {"rootfolder", false}, {"tag", false},
		{"customformat", true}, {"delayprofile", true}, {"config/naming", true}, {"downloadclient", true},
		{"remotepathmapping", true}, {"indexer", true},
	}},
	Prowlarr: {"/api/v1/", []endpoint{{"indexer", false}, {"tag", false}, {"indexerproxy", true}}},
	Bazarr: {"/api/", []endpoint{
		{"system/languages/profiles", false}, {"system/languages", true},
	}},
	Seerr: {"/api/v1/", []endpoint{{"settings/main", false}}},
}

// Fetch probes each endpoint and reads everything the plan needs. Secret
// values found in the responses are handed to sink and replaced by
// "secret:<ref>" before the snapshot is returned, so the snapshot itself
// never holds a plaintext secret. refPrefix namespaces those refs (one per
// scan). An app that doesn't answer is recorded with its status; it is not
// an error.
func (c *Client) Fetch(ctx context.Context, eps []Endpoint, refPrefix string, sink SecretSink, progress ProgressFunc) (*Snapshot, error) {
	if progress == nil {
		progress = func(float64, string) {}
	}
	snap := &Snapshot{}
	for i, e := range eps {
		base := float64(i) / float64(len(eps))
		step := 1 / float64(len(eps))
		progress(base, "Checking "+e.Kind.Name())
		a := &AppSnapshot{Probe: c.ProbeApp(ctx, e), Source: e.Source()}
		if e.URL == "" {
			a.Source = ""
		}
		snap.Apps = append(snap.Apps, a)
		if a.Status != StatusConnected {
			continue
		}
		if err := c.fetchApp(ctx, e, a, func(f float64, msg string) { progress(base+step*f, msg) }); err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, ErrNotReadOnly) {
				return nil, err
			}
			var ae *AppError
			if errors.As(err, &ae) {
				a.Status, a.Problem = ae.Status, ae.Msg
			} else {
				a.Status, a.Problem = StatusError, err.Error()
			}
			a.Data = nil
			continue
		}
		if err := scrubApp(ctx, a, refPrefix, sink); err != nil {
			return nil, err
		}
	}
	progress(1, "Read every app")
	return snap, nil
}

func (c *Client) fetchApp(ctx context.Context, e Endpoint, a *AppSnapshot, progress ProgressFunc) error {
	list := fetchLists[e.Kind]
	a.Data = map[string]json.RawMessage{}
	get := func(ep endpoint, query url.Values, key string) error {
		raw, err := c.getJSON(ctx, e, list.prefix+ep.path, query, nil)
		if err != nil {
			var ae *AppError
			if ep.optional && errors.As(err, &ae) && ae.Status == StatusWrongApp {
				return nil // this version doesn't have it
			}
			return err
		}
		a.Data[key] = raw
		return nil
	}
	for i, ep := range list.eps {
		progress(0.3*float64(i)/float64(len(list.eps)), fmt.Sprintf("%s · %s", e.Kind.Name(), ep.path))
		if err := get(ep, nil, ep.path); err != nil {
			return err
		}
	}
	switch e.Kind {
	case Radarr:
		// Older builds may leave movieFile out of /movie; fetch those files.
		var movies []struct {
			ID        int             `json:"id"`
			HasFile   bool            `json:"hasFile"`
			MovieFile json.RawMessage `json:"movieFile"`
		}
		_ = json.Unmarshal(a.Data["movie"], &movies)
		for _, m := range movies {
			if m.HasFile && (len(m.MovieFile) == 0 || string(m.MovieFile) == "null") {
				if err := get(endpoint{"moviefile", true}, url.Values{"movieId": {strconv.Itoa(m.ID)}}, "moviefile/"+strconv.Itoa(m.ID)); err != nil {
					return err
				}
			}
		}
	case Sonarr:
		var series []struct {
			ID    int    `json:"id"`
			Title string `json:"title"`
		}
		_ = json.Unmarshal(a.Data["series"], &series)
		for i, s := range series {
			progress(0.3+0.7*float64(i)/float64(max(len(series), 1)), fmt.Sprintf("Sonarr · %s (%d of %d)", s.Title, i+1, len(series)))
			id := strconv.Itoa(s.ID)
			if err := get(endpoint{"episode", false}, url.Values{"seriesId": {id}}, "episode/"+id); err != nil {
				return err
			}
			if err := get(endpoint{"episodefile", false}, url.Values{"seriesId": {id}}, "episodefile/"+id); err != nil {
				return err
			}
		}
	case Lidarr:
		var artists []struct {
			ID   int    `json:"id"`
			Name string `json:"artistName"`
		}
		_ = json.Unmarshal(a.Data["artist"], &artists)
		for i, ar := range artists {
			progress(0.3+0.7*float64(i)/float64(max(len(artists), 1)), fmt.Sprintf("Lidarr · %s (%d of %d)", ar.Name, i+1, len(artists)))
			id := strconv.Itoa(ar.ID)
			if err := get(endpoint{"album", false}, url.Values{"artistId": {id}}, "album/"+id); err != nil {
				return err
			}
			if err := get(endpoint{"trackfile", false}, url.Values{"artistId": {id}}, "trackfile/"+id); err != nil {
				return err
			}
		}
	case Bazarr:
		// Which films and series use which language profile.
		for _, k := range []string{"series", "movies"} {
			if err := get(endpoint{k, true}, url.Values{"start": {"0"}, "length": {"-1"}}, k); err != nil {
				return err
			}
		}
	case Seerr:
		for _, k := range []string{"user", "request"} {
			progress(0.5, "Seerr · "+k+"s")
			raw, err := c.seerrPages(ctx, e, k)
			if err != nil {
				return err
			}
			a.Data[k] = raw
		}
		var users []struct {
			ID int `json:"id"`
		}
		_ = json.Unmarshal(a.Data["user"], &users)
		for _, u := range users {
			id := strconv.Itoa(u.ID)
			if err := get(endpoint{"user/" + id + "/quota", true}, nil, "user/"+id+"/quota"); err != nil {
				return err
			}
		}
	}
	progress(1, e.Kind.Name()+" read")
	return nil
}

// seerrPages reads every page of /user or /request and returns one array.
func (c *Client) seerrPages(ctx context.Context, e Endpoint, what string) (json.RawMessage, error) {
	const take = 100
	all := []json.RawMessage{}
	for skip := 0; ; skip += take {
		q := url.Values{"take": {strconv.Itoa(take)}, "skip": {strconv.Itoa(skip)}}
		if what == "request" {
			q.Set("filter", "all")
			q.Set("sort", "added")
		}
		var page struct {
			PageInfo struct {
				Results int `json:"results"`
			} `json:"pageInfo"`
			Results []json.RawMessage `json:"results"`
		}
		if _, err := c.getJSON(ctx, e, "/api/v1/"+what, q, &page); err != nil {
			return nil, err
		}
		all = append(all, page.Results...)
		if len(page.Results) < take || len(all) >= page.PageInfo.Results || skip > 100000 {
			break
		}
	}
	b, err := json.Marshal(all)
	if err != nil {
		return nil, fmt.Errorf("encode seerr %ss: %w", what, err)
	}
	return b, nil
}

// --- secrets ---

// Masked is how current Servarr builds return a password or API key.
const Masked = "********"

// SecretPrefix marks a value moved into the secrets store.
const SecretPrefix = "secret:"

var secretName = regexp.MustCompile(`(?i)^(api_?key|password|pass_?key|cookie|token|secret|auth_?key|rss_?key|pid|session.*|.*password|.*passkey|.*apikey|.*token)$`)

// isSecretField reports fields that hold credentials.
func isSecretField(name, privacy string) bool {
	switch strings.ToLower(privacy) {
	case "password", "apikey":
		return true
	}
	return secretName.MatchString(name)
}

// scrubApp moves every secret value out of the provider lists (indexers,
// download clients, indexer proxies) and drops Seerr's own API key from
// its settings.
func scrubApp(ctx context.Context, a *AppSnapshot, prefix string, sink SecretSink) error {
	for _, key := range []string{"indexer", "downloadclient", "indexerproxy"} {
		raw, ok := a.Data[key]
		if !ok {
			continue
		}
		var items []map[string]any
		if err := json.Unmarshal(raw, &items); err != nil {
			continue
		}
		for _, it := range items {
			id := fmt.Sprint(it["id"])
			fields, _ := it["fields"].([]any)
			for _, f := range fields {
				fm, _ := f.(map[string]any)
				name, _ := fm["name"].(string)
				privacy, _ := fm["privacy"].(string)
				val, isStr := fm["value"].(string)
				if !isStr || val == "" || val == Masked || !isSecretField(name, privacy) {
					continue
				}
				ref := fmt.Sprintf("%s.%s.%s.%s.%s", prefix, a.Kind, key, id, name)
				if err := sink(ctx, ref, val); err != nil {
					return fmt.Errorf("store %s secret: %w", a.Kind.Name(), err)
				}
				fm["value"] = SecretPrefix + ref
			}
		}
		b, err := json.Marshal(items)
		if err != nil {
			return fmt.Errorf("re-encode %s: %w", key, err)
		}
		a.Data[key] = b
	}
	if raw, ok := a.Data["settings/main"]; ok {
		var m map[string]any
		if json.Unmarshal(raw, &m) == nil {
			delete(m, "apiKey")
			b, _ := json.Marshal(m)
			a.Data["settings/main"] = b
		}
	}
	return nil
}

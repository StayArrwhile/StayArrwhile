package migrate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// Kind is one of the six apps StayArrwhile replaces.
type Kind string

// The apps, in the order the screens list them.
const (
	Radarr   Kind = "radarr"
	Sonarr   Kind = "sonarr"
	Lidarr   Kind = "lidarr"
	Prowlarr Kind = "prowlarr"
	Bazarr   Kind = "bazarr"
	Seerr    Kind = "seerr"
)

// Kinds lists every app in display order.
var Kinds = []Kind{Radarr, Sonarr, Lidarr, Prowlarr, Bazarr, Seerr}

type appInfo struct {
	name, becomes string
	port          int
	statusPath    string
	// supported major versions (inclusive); newer ones get a warning.
	minMajor, maxMajor int
}

var apps = map[Kind]appInfo{
	Radarr:   {"Radarr", "Films", 7878, "/api/v3/system/status", 3, 6},
	Sonarr:   {"Sonarr", "Series", 8989, "/api/v3/system/status", 3, 4},
	Lidarr:   {"Lidarr", "Music", 8686, "/api/v1/system/status", 1, 2},
	Prowlarr: {"Prowlarr", "Indexers", 9696, "/api/v1/system/status", 1, 2},
	Bazarr:   {"Bazarr", "Subtitles", 6767, "/api/system/status", 1, 1},
	Seerr:    {"Seerr", "Requests", 5055, "/api/v1/status", 1, 3},
}

// Name is the app's display name.
func (k Kind) Name() string { return apps[k].name }

// Becomes is the StayArrwhile module that replaces the app.
func (k Kind) Becomes() string { return apps[k].becomes }

// DefaultPort is the app's default port.
func (k Kind) DefaultPort() int { return apps[k].port }

// Valid reports whether k is one of the six apps.
func (k Kind) Valid() bool { _, ok := apps[k]; return ok }

// Endpoint is one app to read from. APIKey is plaintext in memory only.
type Endpoint struct {
	Kind   Kind
	URL    string // scheme://host:port[/urlbase], no trailing slash
	APIKey string
}

// Source is the stable identity of an app in the ledger: its kind and
// normalised URL. Items keep this identity across scans, so importing again
// never brings the same item over twice.
func (e Endpoint) Source() string { return string(e.Kind) + "@" + NormaliseURL(e.URL) }

// NormaliseURL lower-cases scheme and host, adds http:// when missing and
// drops a trailing slash. It returns "" for something that isn't a URL.
func NormaliseURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	u.Scheme = strings.ToLower(u.Scheme)
	u.Host = strings.ToLower(u.Host)
	u.RawQuery, u.Fragment, u.User = "", "", nil
	return strings.TrimRight(u.String(), "/")
}

// DefaultURL is http://host:port for an app on host.
func DefaultURL(k Kind, host string) string {
	host = strings.TrimSpace(host)
	if host == "" {
		return ""
	}
	if n := NormaliseURL(host); n != "" && strings.Contains(strings.TrimPrefix(n, "http://"), ":") {
		// The owner pasted a host with a port or a full URL; keep the host only.
		if u, err := url.Parse(n); err == nil {
			host = u.Hostname()
		}
	}
	return "http://" + host + ":" + strconv.Itoa(k.DefaultPort())
}

// Status values for a probed app.
const (
	StatusConnected = "connected" // answered with the right API and the key works
	StatusNeedsKey  = "needs-key" // answered but the key is missing or refused
	StatusNotFound  = "not-found" // nothing answered: the owner probably doesn't run it
	StatusWrongApp  = "wrong-app" // something else answered at that address
	StatusError     = "error"     // answered, but something is wrong (version, shape)
	StatusSkipped   = "skipped"   // the owner left this app out
)

// Probe is what a status check found.
type Probe struct {
	Kind    Kind   `json:"kind"`
	URL     string `json:"url"`
	Status  string `json:"status"`
	Version string `json:"version,omitempty"`
	// Flavour names the actual product where one API serves several
	// (Overseerr, Jellyseerr or Seerr).
	Flavour string `json:"flavour,omitempty"`
	Problem string `json:"problem,omitempty"`
	Warning string `json:"warning,omitempty"`
}

// Major returns the major version number (0 if unknown).
func (p Probe) Major() int {
	v := strings.TrimPrefix(p.Version, "v")
	if i := strings.IndexByte(v, '.'); i >= 0 {
		v = v[:i]
	}
	n, _ := strconv.Atoi(v)
	return n
}

// ProbeApp checks one app's status endpoint.
func (c *Client) ProbeApp(ctx context.Context, e Endpoint) Probe {
	p := Probe{Kind: e.Kind, URL: e.URL}
	if e.URL == "" {
		p.Status = StatusSkipped
		return p
	}
	info := apps[e.Kind]
	var raw map[string]json.RawMessage
	_, err := c.getJSON(ctx, e, info.statusPath, nil, &raw)
	if err != nil {
		var ae *AppError
		if errors.As(err, &ae) {
			p.Status, p.Problem = ae.Status, ae.Msg
		} else {
			p.Status, p.Problem = StatusError, err.Error()
		}
		return p
	}
	str := func(m map[string]json.RawMessage, k string) string {
		var s string
		_ = json.Unmarshal(m[k], &s)
		return s
	}
	switch e.Kind {
	case Bazarr:
		var data map[string]json.RawMessage
		_ = json.Unmarshal(raw["data"], &data)
		p.Version = str(data, "bazarr_version")
		if p.Version == "" {
			p.Status, p.Problem = StatusWrongApp, fmt.Sprintf("Something answered at %s, but it isn't Bazarr.", e.URL)
			return p
		}
	case Seerr:
		p.Version = str(raw, "version")
		if p.Version == "" || raw["commitTag"] == nil {
			p.Status, p.Problem = StatusWrongApp, fmt.Sprintf("Something answered at %s, but it isn't Seerr, Overseerr or Jellyseerr.", e.URL)
			return p
		}
		// /status is public; prove the key works and learn which fork this is.
		var main map[string]json.RawMessage
		if _, err := c.getJSON(ctx, e, "/api/v1/settings/main", nil, &main); err != nil {
			var ae *AppError
			if errors.As(err, &ae) {
				p.Status, p.Problem = ae.Status, ae.Msg
			} else {
				p.Status, p.Problem = StatusError, err.Error()
			}
			return p
		}
		p.Flavour = seerrFlavour(main)
	default:
		appName := str(raw, "appName")
		p.Version = str(raw, "version")
		if appName == "" || p.Version == "" {
			p.Status, p.Problem = StatusWrongApp, fmt.Sprintf("Something answered at %s, but not with %s's API.", e.URL, e.Kind.Name())
			return p
		}
		if !strings.EqualFold(appName, e.Kind.Name()) {
			p.Status, p.Problem = StatusWrongApp, fmt.Sprintf("That address is %s, not %s. Put it in the %s row instead.", appName, e.Kind.Name(), appName)
			return p
		}
	}
	major := p.Major()
	switch {
	case major < info.minMajor:
		p.Status = StatusError
		p.Problem = fmt.Sprintf("%s %s is older than StayArrwhile can read (it needs v%d or later). Update %s, then scan again.", e.Kind.Name(), p.Version, info.minMajor, e.Kind.Name())
		return p
	case major > info.maxMajor:
		p.Warning = fmt.Sprintf("%s v%d is newer than the versions StayArrwhile was tested with (up to v%d). Check the dry run carefully.", e.Kind.Name(), major, info.maxMajor)
	}
	p.Status = StatusConnected
	return p
}

// seerrFlavour tells Overseerr, Jellyseerr and Seerr apart, for display
// only (they share one API). The application title wins when it is one of
// the three; otherwise Jellyseerr's lineage adds mediaServerType.
func seerrFlavour(main map[string]json.RawMessage) string {
	var title string
	_ = json.Unmarshal(main["applicationTitle"], &title)
	for _, f := range []string{"Seerr", "Jellyseerr", "Overseerr"} {
		if strings.EqualFold(strings.TrimSpace(title), f) {
			return f
		}
	}
	if _, ok := main["mediaServerType"]; ok {
		return "Jellyseerr"
	}
	return "Overseerr"
}

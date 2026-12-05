package migrate

import (
	"context"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// ProwlarrFeed is an indexer that reads through Prowlarr's own per-indexer
// feed (http://prowlarr:9696/<id>/api). The import falls back to it when
// Prowlarr hides the site's API key or password (field notes item 9), so
// it works only while Prowlarr runs.
type ProwlarrFeed struct {
	ProwlarrURL string
	ProwlarrID  int
	// From the latest scan of Prowlarr, when it has this indexer.
	Name           string
	Definition     string // Prowlarr's definitionName (a Cardigann id, or a usenet preset)
	Implementation string // Cardigann, Newznab, Torznab, …
	BaseURL        string // the site's own address (Newznab and Torznab)
	APIPath        string
	Protocol       string
}

var feedPath = regexp.MustCompile(`^(.*)/(\d+)/?$`)

// ProwlarrFeeds finds which of the given indexer addresses (id → URL) are
// Prowlarr feeds: the saved Prowlarr address followed by /<id>, or, with no
// address saved, any /<id> on Prowlarr's default port 9696.
func (s *Service) ProwlarrFeeds(ctx context.Context, urls map[int64]string) map[int64]ProwlarrFeed {
	prowl := ""
	if src, err := s.Sources(ctx); err == nil {
		for _, a := range src.Apps {
			if a.Kind == Prowlarr {
				prowl = strings.TrimRight(a.URL, "/")
			}
		}
	}
	out := map[int64]ProwlarrFeed{}
	for id, raw := range urls {
		m := feedPath.FindStringSubmatch(strings.TrimSpace(raw))
		if m == nil {
			continue
		}
		base := strings.TrimRight(m[1], "/")
		pid, _ := strconv.Atoi(m[2])
		match := prowl != "" && strings.EqualFold(base, prowl)
		if !match {
			if u, err := url.Parse(base); err == nil && u.Port() == strconv.Itoa(Prowlarr.DefaultPort()) {
				match = true
			}
		}
		if match {
			out[id] = ProwlarrFeed{ProwlarrURL: base, ProwlarrID: pid}
		}
	}
	if len(out) == 0 {
		return out
	}
	// Details from the newest scan: what each one is, and the site's address.
	run, err := s.DB.Q.LatestMigrateRun(ctx)
	if err != nil || len(run.Snapshot) == 0 {
		return out
	}
	snap, err := DecodeSnapshot(run.Snapshot)
	if err != nil {
		return out
	}
	var list []arrProvider
	snap.App(Prowlarr).Decode("indexer", &list)
	byID := map[int]arrProvider{}
	for _, ix := range list {
		byID[ix.ID] = ix
	}
	for id, f := range out {
		ix, ok := byID[f.ProwlarrID]
		if !ok {
			continue
		}
		f.Name, f.Definition, f.Implementation, f.Protocol = strings.TrimSpace(ix.Name), ix.DefinitionName, ix.Implementation, ix.Protocol
		f.BaseURL, f.APIPath = strings.TrimRight(ix.str("baseUrl"), "/"), apiPath(ix.str("apiPath"))
		out[id] = f
	}
	return out
}

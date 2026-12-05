package app

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/stayarrwhile/stayarrwhile/internal/health"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers"
)

// prowlarrRoutes marks the indexers that read through Prowlarr's feed and
// says what to add instead (field notes item 9). Newznab and Torznab sites
// come back with their own address; Cardigann sites with the bundled
// definition of the same id, when there is one. The key or sign-in is left
// for the owner: Prowlarr never shows it.
func (a *App) prowlarrRoutes(ctx context.Context, list []indexers.Indexer) map[int64]indexers.ProwlarrRoute {
	urls := map[int64]string{}
	for _, ix := range list {
		if ix.Kind == "newznab" || ix.Kind == "torznab" {
			urls[ix.ID] = ix.URL
		}
	}
	feeds := a.Migrate.ProwlarrFeeds(ctx, urls)
	out := make(map[int64]indexers.ProwlarrRoute, len(feeds))
	names := map[int64]string{}
	for _, ix := range list {
		names[ix.ID] = ix.Name
	}
	for id, f := range feeds {
		r := indexers.ProwlarrRoute{ProwlarrURL: f.ProwlarrURL, ProwlarrID: f.ProwlarrID}
		name := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(names[id]), "(Prowlarr)"))
		if name == "" {
			name = f.Name
		}
		switch impl := strings.ToLower(f.Implementation); {
		case (impl == "newznab" || impl == "torznab") && f.BaseURL != "":
			r.Replace = &indexers.Replacement{Name: name, Kind: impl, URL: f.BaseURL, APIPath: f.APIPath}
		case f.Definition != "":
			if lib := a.Indexers.Definitions(); lib != nil {
				if def, ok := lib.Get(strings.ToLower(f.Definition)); ok {
					r.Replace = &indexers.Replacement{Name: name, Kind: "cardigann", DefinitionID: def.ID}
					if len(def.Links) > 0 {
						r.Replace.URL = def.Links[0]
					}
				}
			}
		}
		out[id] = r
	}
	return out
}

// prowlarrChecks warns while any indexer still depends on Prowlarr.
func (a *App) prowlarrChecks(ctx context.Context) []health.Check {
	list, err := a.Indexers.List(ctx)
	if err != nil {
		return nil
	}
	var names []string
	prowl := ""
	for _, ix := range list {
		if ix.ThroughProwlarr != nil && ix.Enabled {
			names = append(names, ix.Name)
			prowl = ix.ThroughProwlarr.ProwlarrURL
		}
	}
	if len(names) == 0 {
		return nil
	}
	what := fmt.Sprintf("%d indexers read", len(names))
	if len(names) == 1 {
		what = "1 indexer reads"
	}
	detail := fmt.Sprintf("%s through Prowlarr (%s): %s. They stop working whenever Prowlarr stops. "+
		"Replace each with a direct connection on the Indexers page, with the site's own API key or sign-in.",
		what, prowl, strings.Join(names, ", "))
	// FlareSolverr is its own service; only one set to Prowlarr's own address
	// would stop with it.
	if fs := a.Indexers.Options(ctx).FlareSolverr.URL; fs != "" {
		if fu, err := url.Parse(fs); err == nil {
			if pu, err := url.Parse(prowl); err == nil && strings.EqualFold(fu.Host, pu.Host) {
				detail += " FlareSolverr is set to Prowlarr's own address (" + fs + "); point it at FlareSolverr itself, usually port 8191."
			}
		}
	}
	return []health.Check{{ID: "indexers-prowlarr", Kind: "indexers", Title: what + " through Prowlarr", Detail: detail,
		State: "◐ Through Prowlarr", Tone: health.Warn, Fix: "Replace them", Href: "/indexers"}}
}

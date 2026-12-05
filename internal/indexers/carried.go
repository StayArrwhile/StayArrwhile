package indexers

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
)

// carriedProxy is a Prowlarr indexer proxy as phase 3 carried it.
type carriedProxy struct {
	Name           string `json:"name"`
	Implementation string `json:"implementation"`
	Fields         []struct {
		Name  string `json:"name"`
		Value any    `json:"value"`
	} `json:"fields"`
}

func (p carriedProxy) field(name string) string {
	for _, f := range p.Fields {
		if strings.EqualFold(f.Name, name) && f.Value != nil {
			return strings.TrimSpace(fmt.Sprint(f.Value))
		}
	}
	return ""
}

// ConsumeCarried turns the indexer proxies an import carried (phase 3)
// into settings: a FlareSolverr proxy becomes the FlareSolverr address
// (unless one is already set). Other proxy kinds are recorded as left
// behind. Idempotent: consumed rows are skipped next time.
func (s *Service) ConsumeCarried(ctx context.Context) (notes []string, err error) {
	items, err := s.DB.Q.ListCarriedItems(ctx, "indexer_proxy")
	if err != nil {
		return nil, fmt.Errorf("list carried proxies: %w", err)
	}
	for _, it := range items {
		var p carriedProxy
		reason := ""
		if err := json.Unmarshal([]byte(it.PayloadJson), &p); err != nil {
			reason = "skipped: the carried record couldn't be read"
		} else if strings.EqualFold(p.Implementation, "FlareSolverr") {
			o := s.Options(ctx)
			host := strings.TrimRight(p.field("host"), "/")
			switch {
			case host == "":
				reason = "skipped: it had no address"
			case o.FlareSolverr.URL != "":
				reason = "skipped: FlareSolverr was already set to " + o.FlareSolverr.URL
			default:
				o.FlareSolverr.URL = host
				if t, err := strconv.Atoi(p.field("requestTimeout")); err == nil && t >= 10 && t <= 300 {
					o.FlareSolverr.TimeoutS = t
				}
				if _, err := s.SaveOptions(ctx, o); err != nil {
					reason = "skipped: " + plain(err)
				} else {
					reason = "FlareSolverr set to " + host + " under Settings · Indexers"
					notes = append(notes, "FlareSolverr from Prowlarr is set up at "+host+": turn it on for the indexers that need it.")
				}
			}
		} else {
			reason = "left behind: StayArrwhile doesn't route indexers through " + p.Implementation + " proxies"
		}
		if err := s.DB.Q.ConsumeCarriedItem(ctx, dbgen.ConsumeCarriedItemParams{Now: s.Clock.Now().UnixMilli(), Reason: reason,
			Source: it.Source, Kind: it.Kind, SourceID: it.SourceID}); err != nil {
			return notes, err
		}
		s.Log.Info("carried indexer proxy consumed", "name", it.Title, "outcome", reason)
	}
	return notes, nil
}

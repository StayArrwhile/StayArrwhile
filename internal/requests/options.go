package requests

import (
	"context"
	"encoding/json"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/users"
)

// "Add with…" (field notes item 56, v0.3.2). One click still adds with the
// defaults; the arrow beside it opens a dialog that picks how the title is
// got. Those choices ride on the request, so approving it later (or at
// once, for an account that is approved automatically) adds it that way.

// Options are how a title is to be got. A nil field takes its default:
// followed, future seasons followed, searched for at once, the kind's
// default folder.
type Options struct {
	RootFolderID  int64 `json:"rootFolderId,omitempty"`
	Monitored     *bool `json:"monitored,omitempty"`
	FutureSeasons *bool `json:"futureSeasons,omitempty"`
	// FutureOnly: a series followed only from here on (what hasn't aired).
	FutureOnly *bool `json:"futureOnly,omitempty"`
	SearchNow  *bool `json:"searchNow,omitempty"`
}

// set reports whether anything other than the defaults was chosen.
func (o Options) set() bool {
	return o.RootFolderID != 0 || o.Monitored != nil || o.FutureSeasons != nil || o.FutureOnly != nil || o.SearchNow != nil
}

func on(b *bool) bool { return b == nil || *b }

// Merge lays chosen options over these (Approve with… over the request's).
func (o Options) Merge(over Options) Options {
	if over.RootFolderID != 0 {
		o.RootFolderID = over.RootFolderID
	}
	if over.Monitored != nil {
		o.Monitored = over.Monitored
	}
	if over.FutureSeasons != nil {
		o.FutureSeasons = over.FutureSeasons
	}
	if over.FutureOnly != nil {
		o.FutureOnly = over.FutureOnly
	}
	if over.SearchNow != nil {
		o.SearchNow = over.SearchNow
	}
	return o
}

// optionsOf reads a request's options.
func optionsOf(r dbgen.Request) Options {
	var o Options
	_ = json.Unmarshal([]byte(r.OptionsJson), &o)
	return o
}

func (o Options) json() string {
	b, _ := json.Marshal(o)
	return string(b)
}

// checkFolder makes sure a chosen folder exists and is of the kind.
func (s *Service) checkFolder(ctx context.Context, kind string, id int64) error {
	if id == 0 {
		return nil
	}
	want := map[string]string{"film": "film", "series": "tv"}[kind]
	rf, err := s.DB.Q.GetRootFolder(ctx, id)
	if err != nil || rf.Kind != want {
		return &library.Problem{Status: 422, Title: "Unknown folder", Detail: "That folder isn't one of the library's folders for " + kindWord(kind, 2) + ".",
			Fix: "Pick a folder from the list.", Field: "rootFolderId"}
	}
	return nil
}

// Choice is what someone last chose in the dialog for a kind.
type Choice struct {
	ProfileID     int64 `json:"profileId,omitempty"`
	RootFolderID  int64 `json:"rootFolderId,omitempty"`
	Monitored     *bool `json:"monitored,omitempty"`
	FutureSeasons *bool `json:"futureSeasons,omitempty"`
	SearchNow     *bool `json:"searchNow,omitempty"`
}

// LastChoice is the actor's last choice for a kind (nil = never chose).
// A profile or folder that has gone since is left out.
func (s *Service) LastChoice(ctx context.Context, actor users.User, kind string) *Choice {
	raw, err := s.DB.Q.GetAddChoice(ctx, dbgen.GetAddChoiceParams{UserID: actor.ID, Kind: kind})
	if err != nil {
		return nil
	}
	var c Choice
	if json.Unmarshal([]byte(raw), &c) != nil {
		return nil
	}
	if c.ProfileID != 0 {
		if _, err := s.DB.Q.GetQualityProfile(ctx, c.ProfileID); err != nil || !actor.AllowsProfile(c.ProfileID) {
			c.ProfileID = 0
		}
	}
	if c.RootFolderID != 0 && s.checkFolder(ctx, kind, c.RootFolderID) != nil {
		c.RootFolderID = 0
	}
	return &c
}

func (s *Service) remember(ctx context.Context, actor users.User, kind string, pid int64, o Options) {
	b, _ := json.Marshal(Choice{ProfileID: pid, RootFolderID: o.RootFolderID, Monitored: o.Monitored, FutureSeasons: o.FutureSeasons, SearchNow: o.SearchNow})
	if err := s.DB.Q.PutAddChoice(ctx, dbgen.PutAddChoiceParams{UserID: actor.ID, Kind: kind, ChoiceJson: string(b), Now: s.Clock.Now().UnixMilli()}); err != nil {
		s.Log.Warn("last add choice not saved", "user_id", actor.ID, "err", err)
	}
}

// OneClickProfile is the profile a one-click add or ask uses for the actor
// (0 = none allowed): the kind's default when they may use it, else their
// first allowed profile.
func (s *Service) OneClickProfile(ctx context.Context, actor users.User, kind string) int64 {
	if def := s.defaultProfile(ctx, kind); def != 0 && (actor.IsAdmin() || (len(actor.AllowedProfiles) > 0 && actor.AllowsProfile(def))) {
		return def
	}
	return actor.DefaultProfile()
}

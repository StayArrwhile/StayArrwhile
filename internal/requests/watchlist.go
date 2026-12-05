package requests

import (
	"context"
	"errors"
	"fmt"
	"strings"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/mediaserver"
	"github.com/stayarrwhile/stayarrwhile/internal/mediaserver/plex"
	"github.com/stayarrwhile/stayarrwhile/internal/users"
)

// Watchlist outcomes.
const (
	OutcomeRequested  = "requested"
	OutcomeVoted      = "voted"
	OutcomeInLibrary  = "in_library"
	OutcomeQuota      = "quota"
	OutcomeNotAllowed = "not_allowed"
	OutcomeNoMatch    = "no_match"
	// OutcomeRetry: the title couldn't be looked up or added just now
	// (TMDB isn't set up or isn't answering); the next sync tries again.
	OutcomeRetry = "retry"
)

// SyncResult is one sync of every linked Plex watchlist.
type SyncResult struct {
	Users     int `json:"users"`
	Seen      int `json:"seen"`
	Requested int `json:"requested"`
	Voted     int `json:"voted"`
	Quota     int `json:"quota"`
	Retry     int `json:"retry"`
	Skipped   int `json:"skipped"`
	Failed    int `json:"failed"`
}

// SyncWatchlists turns new titles on linked users' Plex watchlists into
// requests, through the same rules as asking by hand: permissions, the
// certification limit, allowed profiles, quotas and auto-approve. Titles
// held back by a full quota are tried again on the next sync.
func (s *Service) SyncWatchlists(ctx context.Context, media *mediaserver.Service, progress func(float64, string)) (SyncResult, error) {
	var res SyncResult
	links, err := media.WatchlistLinks(ctx)
	if err != nil {
		return res, err
	}
	for i, l := range links {
		if progress != nil {
			progress(float64(i)/float64(len(links)+1), "Plex watchlist · "+l.Name)
		}
		res.Users++
		items, err := media.Watchlist(ctx, l.UserID, l.ServerID)
		now := s.Clock.Now().UnixMilli()
		if err != nil {
			res.Failed++
			note := "▲ " + err.Error()
			if errors.Is(err, plex.ErrUnauthorized) {
				note = "▲ plex.tv refused the sign-in; link Plex again"
			}
			if err := s.DB.Q.SetLinkSynced(ctx, dbgen.SetLinkSyncedParams{Now: now, Note: note, UserID: l.UserID, ServerID: l.ServerID}); err != nil {
				s.Log.Warn("the watchlist's note wasn't saved", "user_id", l.UserID, "err", err)
			}
			s.Log.Warn("watchlist sync failed", "user_id", l.UserID, "server_id", l.ServerID, "err", err)
			continue
		}
		actor, err := s.Users.Get(ctx, l.UserID)
		if err != nil {
			continue
		}
		made, retry, why := 0, 0, ""
		for _, it := range items {
			res.Seen++
			outcome, reqID, reason := s.syncItem(ctx, actor, l.ServerID, it)
			switch outcome {
			case OutcomeRequested:
				res.Requested++
				made++
			case OutcomeVoted:
				res.Voted++
			case OutcomeQuota:
				res.Quota++
			case OutcomeRetry:
				res.Retry++
				retry++
				if why == "" {
					why = reason
				}
			case "":
				continue
			default:
				res.Skipped++
			}
			_ = reqID
		}
		note := fmt.Sprintf("%d on the watchlist · %d new requests", len(items), made)
		if retry > 0 {
			note += fmt.Sprintf(" · %d to try again: %s", retry, why)
		}
		if err := s.DB.Q.SetLinkSynced(ctx, dbgen.SetLinkSyncedParams{Now: now, Note: note, UserID: l.UserID, ServerID: l.ServerID}); err != nil {
			s.Log.Warn("the watchlist's note wasn't saved", "user_id", l.UserID, "err", err)
		}
	}
	if res.Requested > 0 || res.Voted > 0 {
		s.Log.Info("watchlist sync", "users", res.Users, "seen", res.Seen, "requested", res.Requested, "voted", res.Voted, "quota", res.Quota, "retry", res.Retry)
	}
	return res, nil
}

// syncItem handles one watchlist title; "" means it was seen before and
// left alone. For OutcomeRetry it also says why, in plain words.
func (s *Service) syncItem(ctx context.Context, actor users.User, serverID int64, it plex.WatchItem) (string, int64, string) {
	guid := it.GUID
	if guid == "" {
		guid = "ratingKey:" + it.RatingKey
	}
	kind := "film"
	if it.Type == "show" {
		kind = "series"
	} else if it.Type != "movie" {
		return "", 0, ""
	}
	now := s.Clock.Now().UnixMilli()
	prev, err := s.DB.Q.GetWatchlistItem(ctx, dbgen.GetWatchlistItemParams{UserID: actor.ID, Guid: guid})
	if err == nil && prev.Outcome != OutcomeQuota && prev.Outcome != OutcomeRetry {
		if err := s.DB.Q.PutWatchlistItem(ctx, dbgen.PutWatchlistItemParams{UserID: actor.ID, ServerID: serverID, Guid: guid, Kind: kind,
			TmdbID: prev.TmdbID, Title: prev.Title, Year: prev.Year, Outcome: prev.Outcome, Now: now}); err != nil {
			s.Log.Warn("a watchlist item's last sighting wasn't saved", "user_id", actor.ID, "err", err)
		}
		return "", 0, ""
	}
	tmdbID := it.TMDbID()
	outcome, why := OutcomeNoMatch, ""
	var reqID *int64
	if tmdbID != 0 {
		res, err := s.Create(ctx, actor, NewRequest{Kind: kind, TMDbID: tmdbID, Source: "watchlist"})
		var qe *QuotaError
		var lp *library.Problem
		switch {
		case err == nil && res.Merged:
			outcome, reqID = OutcomeVoted, &res.Request.ID
		case err == nil:
			outcome, reqID = OutcomeRequested, &res.Request.ID
		case errors.As(err, &qe):
			outcome = OutcomeQuota
		case errors.As(err, &lp) && lp.Status == 409:
			outcome = OutcomeInLibrary
		case errors.As(err, &lp) && lp.Status == 404:
			outcome = OutcomeNoMatch
		case errors.As(err, &lp) && lp.Status >= 500:
			// TMDB isn't set up or isn't answering: not the title's fault.
			outcome, why = OutcomeRetry, lp.Title
		case errors.As(err, &lp):
			outcome = OutcomeNotAllowed
		default:
			s.Log.Warn("watchlist item", "user_id", actor.ID, "title", it.Title, "err", err)
			outcome, why = OutcomeRetry, "couldn't be added just now"
		}
	}
	if err := s.DB.Q.PutWatchlistItem(ctx, dbgen.PutWatchlistItemParams{UserID: actor.ID, ServerID: serverID, Guid: guid, Kind: kind,
		TmdbID: int64(tmdbID), Title: strings.TrimSpace(it.Title), Year: int64(it.Year), Outcome: outcome, RequestID: reqID, Now: now}); err != nil {
		// Item 172: unrecorded, it is looked at again next sync (a request
		// already made is found, not made twice).
		s.Log.Warn("a watchlist item wasn't recorded; the next sync looks at it again", "user_id", actor.ID, "title", it.Title, "err", err)
	}
	if reqID != nil {
		return outcome, *reqID, why
	}
	return outcome, 0, why
}

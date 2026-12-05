package api

import (
	"strconv"

	apigen "github.com/stayarrwhile/stayarrwhile/internal/api/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads"
	"github.com/stayarrwhile/stayarrwhile/internal/requests"
)

// v0.3.3 (F25 phase 3): one shape for a title in flight. The harbour board,
// the queue, Requests, the household's Home and a title's page all read a
// Flight, so a download looks and reads the same wherever it is. Its state
// comes from the downloads package (harbour.go), its words from the page's
// one FlightCard.

// flightTitle is what a flight needs to know about its title.
type flightTitle struct {
	title, poster, href string
	tmdbID              int64
}

// flightOf is a download as a Flight. Owners and admins get the client, the
// indexer, the score, the release's name, the download's id and the owner's
// reason; anyone else gets plain words that name neither the indexer nor
// the client (as householdCopy does for a file, v0.3.2).
func flightOf(q downloads.QueueItem, admin bool, t flightTitle) apigen.Flight {
	f := apigen.Flight{
		State: apigen.FlightState(q.State), Kind: flightKind(q.ItemKind), Id: q.ItemID,
		Title: t.title, Href: t.href,
	}
	if f.State == "" {
		f.State = apigen.FlightStateInflight
	}
	set := func(dst **string, v string) {
		if v != "" {
			*dst = &v
		}
	}
	set(&f.PosterPath, t.poster)
	set(&f.Label, q.Label)
	set(&f.Quality, q.Quality)
	if t.tmdbID > 0 {
		id := t.tmdbID
		f.TmdbId = &id
	}
	size, left := q.Size, q.SizeLeft
	f.Size, f.SizeLeft = &size, &left
	switch f.State {
	case apigen.FlightStateInflight, apigen.FlightStateDelayed:
		p, eta, speed := float32(q.Progress), q.EtaS, q.SpeedBps
		f.Progress, f.EtaS, f.SpeedBps = &p, &eta, &speed
	case apigen.FlightStateTaxiing:
		if q.Import != nil && q.Import.Total > 0 {
			p, eta, speed := float32(q.Import.Bytes)/float32(q.Import.Total), q.Import.EtaS, q.Import.SpeedBps
			f.Progress, f.EtaS, f.SpeedBps = &p, &eta, &speed
		}
	}
	if q.Status == "paused" {
		on := true
		f.Paused = &on
	}
	if admin {
		id, score := q.ID, q.Score
		f.QueueId, f.Score = &id, &score
		set(&f.Client, q.Client)
		set(&f.Indexer, q.Indexer)
		set(&f.Release, q.Title)
		set(&f.Reason, q.Reason)
		return f
	}
	set(&f.Reason, householdReason(q))
	return f
}

// householdReason is a flight's reason for the household: what is
// happening, never which indexer or client, or a path.
func householdReason(q downloads.QueueItem) string {
	switch q.State {
	case downloads.StateDelayed:
		return "Held up · being looked at"
	case downloads.StateWaiting:
		if q.Status == "failed" {
			return "Looking for another copy"
		}
		return "Waiting for its turn"
	case downloads.StateLost:
		return "No longer on its way"
	}
	if q.Status == "paused" {
		return "Paused"
	}
	if q.Note != "" {
		return "Nearly here: the files are being moved"
	}
	return ""
}

// queueByTitle is the first active download of each title ("film:12").
func queueByTitle(queue []downloads.QueueItem) map[string]downloads.QueueItem {
	out := make(map[string]downloads.QueueItem, len(queue))
	for _, q := range queue {
		k := q.ItemKind + ":" + strconv.FormatInt(q.ItemID, 10)
		if _, ok := out[k]; !ok {
			out[k] = q
		}
	}
	return out
}

// requestFlight is a request where it stands, as a Flight: waiting for a
// yes or for a release, at sea (its download, as on the board), docked or
// lost. A declined request isn't in flight (nil). byTitle is the queue
// (queueByTitle); href is the title's page, or "" when the viewer can't
// open it.
func requestFlight(v requests.View, byTitle map[string]downloads.QueueItem, admin bool, href string) *apigen.Flight {
	t := flightTitle{title: v.Title, poster: v.PosterPath, href: href, tmdbID: v.TMDbID}
	var f apigen.Flight
	reason := v.Next
	switch v.Status {
	case requests.Declined:
		return nil
	case requests.Approved, requests.Searching:
		if v.ItemID != nil {
			if q, ok := byTitle[v.Kind+":"+strconv.FormatInt(*v.ItemID, 10)]; ok {
				f = flightOf(q, admin, t)
				break
			}
		}
		f = apigen.Flight{State: apigen.FlightStateWaiting, Kind: flightKind(v.Kind), Title: v.Title, Href: href}
	case requests.Available:
		f = apigen.Flight{State: apigen.FlightStateLanded, Kind: flightKind(v.Kind), Title: v.Title, Href: href}
		at := v.AvailableAt
		if at == 0 {
			at = v.DecidedAt
		}
		f.At, reason = &at, ""
	case requests.Failed:
		// Couldn't be added: nothing tries again until someone asks anew.
		f = apigen.Flight{State: apigen.FlightStateLost, Kind: flightKind(v.Kind), Title: v.Title, Href: href}
	default: // pending
		f = apigen.Flight{State: apigen.FlightStateWaiting, Kind: flightKind(v.Kind), Title: v.Title, Href: href}
	}
	if v.ItemID != nil {
		f.Id = *v.ItemID
	}
	if f.PosterPath == nil && v.PosterPath != "" {
		p := v.PosterPath
		f.PosterPath = &p
	}
	if f.TmdbId == nil && v.TMDbID > 0 {
		id := v.TMDbID
		f.TmdbId = &id
	}
	if f.Reason == nil && reason != "" {
		f.Reason = &reason
	}
	step, rid := v.Step, v.ID
	if f.QueueId != nil || f.Progress != nil {
		step = max(step, 3) // found: it is on its way
	}
	f.Step, f.RequestId = &step, &rid
	if admin && v.User.Name != "" {
		name := v.User.Name
		f.ForName = &name
	}
	return &f
}

// libraryTitleHref is a library title's one page: by its TMDB id, or by
// the library's id (which redirects there) when it has none.
func libraryTitleHref(kind string, id, tmdbID int64) string {
	if tmdbID > 0 {
		return titleHref(kind, tmdbID)
	}
	if kind == "series" {
		return "/series/" + strconv.FormatInt(id, 10)
	}
	return "/films/" + strconv.FormatInt(id, 10)
}

func flightKind(itemKind string) apigen.FlightKind {
	switch itemKind {
	case "series", "episode":
		return apigen.FlightKindSeries
	case "album":
		return apigen.FlightKindAlbum
	}
	return apigen.FlightKindFilm
}

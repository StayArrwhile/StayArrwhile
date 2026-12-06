package api

import (
	apigen "github.com/stayarrwhile/stayarrwhile/internal/api/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads"
)

// What the household is told about a library file (v0.3.2, the design
// reviewer's ruling 3 on "Your copy"): the watching facts only. Where the
// file is, what it is called, its release group, its score and where it
// came from are the owner's and admins'. They are left out of the answer
// here, on the server, not hidden by the page: a path shows how the server
// is laid out, and friends get accounts later.

// householdCopy keeps the watching facts of a copy (quality, source,
// resolution, codec, HDR, audio, languages, subtitles, size, length) and
// empties the rest.
func householdCopy(c *apigen.FileCopy) {
	if c == nil {
		return
	}
	c.FileName, c.Folder, c.ReleaseGroup, c.ImportedFrom, c.ProbeError = "", "", "", "", ""
	c.Score, c.ImportedAt = 0, 0
}

// householdDownload is a download as the household sees it on a title's
// page: how far it has got and when it lands, in the same plain words as a
// flight (flightOf). The release's name, the indexer, the client, the
// score, its errors and a held-up import's files and choices are the
// owner's and admins' (item 131, R7-4).
func householdDownload(q *apigen.QueueItem) *apigen.QueueItem {
	if q == nil {
		return nil
	}
	h := apigen.QueueItem{
		State: q.State, Status: q.Status, Progress: q.Progress, EtaS: q.EtaS, Size: q.Size, SizeLeft: q.SizeLeft,
		SpeedBps: q.SpeedBps, ItemId: q.ItemId, ItemKind: q.ItemKind, ItemTitle: q.ItemTitle, Label: q.Label,
		EpisodeIds: q.EpisodeIds, Quality: q.Quality, Href: q.Href, PosterPath: q.PosterPath, TmdbId: q.TmdbId,
		GrabbedAt: q.GrabbedAt, FinishedAt: q.FinishedAt, UpdatedAt: q.UpdatedAt,
	}
	if q.Import != nil {
		h.Import = &apigen.ImportProgress{Bytes: q.Import.Bytes, Total: q.Import.Total, EtaS: q.Import.EtaS,
			SpeedBps: q.Import.SpeedBps, FileNo: q.Import.FileNo, Files: q.Import.Files}
	}
	note := ""
	if q.Note != nil {
		note = *q.Note
	}
	if r := householdReason(downloads.QueueItem{State: string(q.State), Status: string(q.Status), Note: note}); r != "" {
		h.Reason = &r
	}
	return &h
}

// householdFilm is a film's detail for someone who isn't an owner or admin.
func householdFilm(d *apigen.FilmDetail) {
	d.Download = householdDownload(d.Download)
	householdCopy(d.Copy)
	// Where it is, and where it is moving to, are the owner's and admins'
	// (item 159 A-4: movingTo named the destination root folder).
	d.Path, d.MovingTo = "", nil
	if d.File != nil {
		f := *d.File
		f.Path, f.SceneName, f.ReleaseGroup, f.CfScore = "", "", "", 0
		// Why a file doesn't fit names its score, formats and profile, and so
		// does what it replaced and why.
		f.Fit, f.Replaced = nil, nil
		d.File = &f
	}
}

// householdEpisodes is a series' episodes for someone who isn't an owner
// or admin.
func householdEpisodes(eps []apigen.Episode) {
	for i := range eps {
		eps[i].Download = householdDownload(eps[i].Download)
		householdCopy(eps[i].Copy)
		if eps[i].File != nil {
			f := *eps[i].File
			f.Path, f.Score = "", 0
			f.Fit, f.Replaced = nil, nil
			eps[i].File = &f
		}
	}
}

// householdSeries is a series' detail for someone who isn't an owner or
// admin.
func householdSeries(d *apigen.SeriesDetail) {
	// Where it is on disk, and where it is moving to, are the owner's and
	// admins' (v0.3.2; item 159 A-4).
	d.Path, d.MovingTo = "", nil
	d.MisfitEpisodes = 0
	for i := range d.Queue {
		d.Queue[i] = *householdDownload(&d.Queue[i])
	}
	if d.Next != nil {
		next := []apigen.Episode{*d.Next}
		householdEpisodes(next)
		d.Next = &next[0]
	}
}

// householdSeriesList is the Series grid for someone who isn't an owner or
// admin: whether a title's files fit its profile is the owner's and
// admins' business, as the profiles are.
func householdSeriesList(l *apigen.SeriesList) {
	l.Misfits = 0
	for i := range l.Items {
		l.Items[i].MisfitEpisodes = 0
	}
}

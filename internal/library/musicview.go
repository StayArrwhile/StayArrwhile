package library

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"strings"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// The artist page's data (D2Artist): album states in words with their
// symbol, track rows with formats, coverage and facts. The API serves
// these as they are (openapi.yaml: ArtistDetail, AlbumDetail).

// TrackInfo is what the importer stores about a track file
// (media_files.mediainfo_json).
type TrackInfo struct {
	Codec      string `json:"codec"`
	DurationMs int64  `json:"durationMs"`
	SampleRate int    `json:"sampleRate,omitempty"`
	BitDepth   int    `json:"bitDepth,omitempty"`
	BitRate    int64  `json:"bitRate,omitempty"`
	Reader     string `json:"reader,omitempty"`
	Confidence int    `json:"confidence,omitempty"`
}

// ReadTrackInfo decodes a track file's mediainfo.
func ReadTrackInfo(mf dbgen.MediaFile) TrackInfo {
	var t TrackInfo
	_ = json.Unmarshal([]byte(mf.MediainfoJson), &t)
	return t
}

// FileFormat names a track file's format: "FLAC 24/96", "MP3 320".
func FileFormat(mf dbgen.MediaFile) string {
	q, _ := quality.ByID(int(mf.QualityID))
	ti := ReadTrackInfo(mf)
	return decision.MusicFormatLabel(q, ti.BitDepth, ti.SampleRate)
}

// AlbumCard is one album in the artist's grid.
type AlbumCard struct {
	ID           int64    `json:"id"`
	MBID         string   `json:"mbid"`
	Title        string   `json:"title"`
	Year         int      `json:"year"`
	ReleaseDate  string   `json:"releaseDate"`
	ReleaseAt    int64    `json:"releaseAt"`
	Type         string   `json:"type"` // album | ep | single | broadcast | other
	Secondary    []string `json:"secondary"`
	Monitored    bool     `json:"monitored"`
	State        string   `json:"state"` // ondisk | cutoff | partial | missing | unreleased | downloading | blocked | unmonitored
	Tag          string   `json:"tag"`
	Tone         string   `json:"tone"` // ok | warn | teal | muted | error | brass
	Status       string   `json:"status"`
	Format       string   `json:"format"`
	Tracks       int      `json:"tracks"`
	TrackFiles   int      `json:"trackFiles"`
	Size         int64    `json:"size"`
	DurationMs   int64    `json:"durationMs"`
	Cover        bool     `json:"cover"`
	Progress     float64  `json:"progress,omitempty"`
	DownloadID   int64    `json:"downloadId,omitempty"`
	LastSearchAt int64    `json:"lastSearchAt"`
}

// ArtistStat is one hero readout.
type ArtistStat struct {
	K    string `json:"k"`
	V    string `json:"v"`
	Tone string `json:"tone,omitempty"`
}

// ArtistDetail is the artist page.
type ArtistDetail struct {
	ID                int64        `json:"id"`
	MBID              string       `json:"mbid"`
	Name              string       `json:"name"`
	SortName          string       `json:"sortName"`
	Disambiguation    string       `json:"disambiguation"`
	Overview          string       `json:"overview"`
	Genres            []string     `json:"genres"`
	Monitored         bool         `json:"monitored"`
	MonitorNew        string       `json:"monitorNew"`
	ProfileID         int64        `json:"profileId"`
	ProfileName       string       `json:"profileName"`
	MetadataProfileID int64        `json:"metadataProfileId"`
	MetadataProfile   string       `json:"metadataProfile"`
	AllowDiscography  bool         `json:"allowDiscography"`
	Path              string       `json:"path"`
	Summary           string       `json:"summary"`
	Stats             []ArtistStat `json:"stats"`
	AlbumsOnDisk      int          `json:"albumsOnDisk"`
	AlbumCount        int          `json:"albumCount"`
	TracksOnDisk      int          `json:"tracksOnDisk"`
	TracksReleased    int          `json:"tracksReleased"`
	CoverageNote      string       `json:"coverageNote"`
	MissingCount      int          `json:"missingCount"`
	MonitoredCount    int          `json:"monitoredCount"`
	Albums            []AlbumCard  `json:"albums"`
	RefreshedAt       int64        `json:"refreshedAt"`
	// Refreshing: releases and tracks haven't been fetched yet.
	Refreshing bool `json:"refreshing"`
	// Fetching is how far a running refresh has got (albums page by page,
	// then track lists and covers), for the artist page (v0.1.3).
	Fetching *FetchState `json:"fetching,omitempty"`
	// Waiting is a refresh waiting to try again after MusicBrainz was busy
	// or unreachable (field notes item 22). The API fills it in.
	Waiting *RefreshWait `json:"waiting,omitempty"`
}

// RefreshWait says when a refresh waiting to retry runs next.
type RefreshWait struct {
	RetryInS int64  `json:"retryInS"`
	Busy     bool   `json:"busy"`
	Message  string `json:"message"`
}

// TrackRow is one row of the track list.
type TrackRow struct {
	ID         int64  `json:"id"`
	Disc       int    `json:"disc"`
	Number     int    `json:"number"`
	Title      string `json:"title"`
	DurationMs int64  `json:"durationMs"`
	Format     string `json:"format"`
	Size       int64  `json:"size"`
	State      string `json:"state"` // ondisk | cutoff | missing | unreleased | downloading | unmonitored
	Status     string `json:"status"`
	Tone       string `json:"tone"`
	Path       string `json:"path,omitempty"`
}

// ReleaseOption is an edition the owner can pick.
type ReleaseOption struct {
	ID       int64  `json:"id"`
	Label    string `json:"label"`
	Tracks   int    `json:"tracks"`
	Selected bool   `json:"selected"`
}

// AlbumFact is one row of the selected album's facts.
type AlbumFact struct {
	K string `json:"k"`
	V string `json:"v"`
}

// AlbumDetail is the selected album: its tracks and panel.
type AlbumDetail struct {
	AlbumCard
	ArtistID      int64           `json:"artistId"`
	ArtistName    string          `json:"artistName"`
	Meta          string          `json:"meta"`
	Headline      string          `json:"headline"`
	Body          string          `json:"body"`
	Primary       string          `json:"primary"` // the main action's words
	PrimaryAction string          `json:"primaryAction"`
	Facts         []AlbumFact     `json:"facts"`
	TrackRows     []TrackRow      `json:"trackRows"`
	Releases      []ReleaseOption `json:"releases"`
	ReleaseLocked bool            `json:"releaseLocked"`
}

type albumStat struct {
	tracks, onDisk int
	duration, size int64
}

func dayWord(at int64, zone *time.Location) string {
	return strings.ToUpper(time.UnixMilli(at).In(zone).Format("Mon 2 Jan"))
}

func (m *Music) card(ctx context.Context, ar dbgen.Artist, al dbgen.Album, st albumStat, prof decision.Profile) AlbumCard {
	c := AlbumCard{ID: al.ID, MBID: al.Mbid, Title: al.Title, Year: int(al.Year), ReleaseDate: al.ReleaseDate, ReleaseAt: al.ReleaseAt,
		Type: al.PrimaryType, Secondary: SecondaryTypes(al), Monitored: al.Monitored != 0 && ar.Monitored != 0, Tracks: st.tracks,
		TrackFiles: st.onDisk, Size: st.size, DurationMs: st.duration, Cover: al.CoverState == "cached", LastSearchAt: al.LastSearchAt}
	now := m.Clock.Now().UnixMilli()
	tracks, _ := m.SelectedTracks(ctx, al)
	var fileIDs []int64
	for _, t := range tracks {
		if t.FileID != nil {
			fileIDs = append(fileIDs, *t.FileID)
		}
	}
	if len(fileIDs) > 0 {
		if e := m.existingFor(ctx, fileIDs); e != nil {
			if mf, err := m.DB.Q.GetMediaFile(ctx, fileIDs[0]); err == nil {
				c.Format = FileFormat(mf)
			}
			if c.Format == "" {
				q, _ := quality.ByID(e.QualityID)
				c.Format = q.Name
			}
			cutoff := decision.CutoffMet(prof, e)
			switch {
			case st.onDisk < st.tracks:
				c.State, c.Tone, c.Tag = "partial", "warn", fmt.Sprintf("▲ %d OF %d", st.onDisk, st.tracks)
				c.Status = fmt.Sprintf("%d of %d tracks · %s", st.onDisk, st.tracks, decision.FormatBytes(st.size))
			case !cutoff && prof.UpgradeAllowed:
				c.State, c.Tone, c.Tag = "cutoff", "warn", "▲ "+strings.ToUpper(c.Format)+" · CUTOFF"
				c.Status = fmt.Sprintf("%d tracks · %s · wants %s", st.tracks, decision.FormatBytes(st.size), prof.CutoffName())
			default:
				c.State, c.Tone, c.Tag = "ondisk", "ok", "● "+c.Format
				c.Status = fmt.Sprintf("%d tracks · %s", st.tracks, decision.FormatBytes(st.size))
			}
		}
	}
	if c.State == "" {
		switch {
		case al.ReleaseAt > now:
			c.State, c.Tone, c.Tag = "unreleased", "muted", "○ "+dayWord(al.ReleaseAt, m.zone())
			c.Status = fmt.Sprintf("%d tracks announced", st.tracks)
			if c.Monitored {
				c.Status += " · auto-grab"
			}
		case !c.Monitored:
			c.State, c.Tone, c.Tag = "unmonitored", "muted", "○ NOT MONITORED"
			c.Status = fmt.Sprintf("%d tracks · not searched", st.tracks)
		default:
			c.State, c.Tone, c.Tag = "missing", "warn", "▲ MISSING"
			c.Status = fmt.Sprintf("0 of %d", st.tracks)
			if al.LastSearchAt > 0 {
				c.Status += " · searched " + agoShort(m.Clock.Now(), time.UnixMilli(al.LastSearchAt))
			} else {
				c.Status += " · searched on schedule"
			}
		}
	}
	if d, err := m.DB.Q.ActiveDownloadForItem(ctx, dbgen.ActiveDownloadForItemParams{ItemKind: "album", ItemID: al.ID}); err == nil {
		c.DownloadID = d.ID
		c.Progress = d.Progress
		if d.Status == "blocked" {
			c.State, c.Tone, c.Tag = "blocked", "error", "✕ NEEDS YOU"
			c.Status = d.Error
		} else {
			c.State, c.Tone = "downloading", "teal"
			c.Tag = fmt.Sprintf("◐ %d%%", int(d.Progress*100+0.5))
			q, _ := quality.ByID(int(d.QualityID))
			c.Status = fmt.Sprintf("%s · %s", decision.MusicFormatLabel(q, 0, 0), d.Status)
			if d.Status == "downloading" && d.EtaS > 0 {
				c.Status = fmt.Sprintf("%s · eta %02d:%02d", decision.MusicFormatLabel(q, 0, 0), d.EtaS/3600, (d.EtaS%3600)/60)
			}
		}
	}
	return c
}

// WantedTop is Wanted for a page that shows only the first few (Music as
// rows, v0.3.0): the albums with a download, then the first limit still
// to find, and how many there are of each. A card costs several queries
// and Wanted builds one for every wanted album, artist by artist; this
// finds them all with one query and builds a card only for the albums it
// returns, so it stays quick on a library with thousands of albums wanted.
func (m *Music) WantedTop(ctx context.Context, limit int) (list []WantedAlbum, atSea, wanted int, err error) {
	ids, err := m.DB.Q.WantedAlbumIDs(ctx, m.Clock.Now().UnixMilli())
	if err != nil {
		return nil, 0, 0, err
	}
	// Albums with a download (the newest for each), as a card would find.
	active, _ := m.DB.Q.ListActiveDownloads(ctx)
	status := map[int64]string{}
	for _, d := range active {
		if d.ItemKind == "album" {
			status[d.ItemID] = d.Status
		}
	}
	type artist struct {
		row  dbgen.Artist
		st   map[int64]albumStat
		prof decision.Profile
		ok   bool
	}
	artists := map[int64]*artist{}
	card := func(albumID, artistID int64) (WantedAlbum, bool) {
		ar := artists[artistID]
		if ar == nil {
			ar = &artist{}
			artists[artistID] = ar
			if row, err := m.DB.Q.GetArtist(ctx, artistID); err == nil {
				ar.row, ar.ok = row, true
				ar.st = m.stats(ctx, artistID)
				ar.prof, _ = m.Profiles.Get(ctx, row.ProfileID)
			}
		}
		al, err := m.DB.Q.GetAlbum(ctx, albumID)
		if !ar.ok || err != nil {
			return WantedAlbum{}, false
		}
		return WantedAlbum{AlbumCard: m.card(ctx, ar.row, al, ar.st[al.ID], ar.prof), ArtistID: ar.row.ID, ArtistName: ar.row.Name}, true
	}
	var moving, rest []WantedAlbum
	for _, id := range ids {
		ds, has := status[id.AlbumID]
		downloading := has && ds != "blocked"
		if downloading {
			atSea++
		} else {
			wanted++
		}
		if (downloading && len(moving) >= limit) || (!downloading && len(rest) >= limit) {
			continue
		}
		w, ok := card(id.AlbumID, id.ArtistID)
		if !ok {
			continue
		}
		if downloading {
			moving = append(moving, w)
		} else {
			rest = append(rest, w)
		}
	}
	return append(moving, rest...), atSea, wanted, nil
}

func agoShort(now, t time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", max(int(d.Minutes()), 1))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	}
	return fmt.Sprintf("%dd ago", int(d.Hours()/24))
}

func (m *Music) stats(ctx context.Context, artistID int64) map[int64]albumStat {
	rows, _ := m.DB.Q.AlbumStats(ctx, artistID)
	out := map[int64]albumStat{}
	for _, r := range rows {
		out[r.AlbumID] = albumStat{tracks: int(r.Tracks), onDisk: int(r.OnDisk), duration: r.DurationMs, size: r.Size}
	}
	return out
}

// Detail builds the artist page.
func (m *Music) Detail(ctx context.Context, id int64) (ArtistDetail, error) {
	ar, err := m.Artist(ctx, id)
	if err != nil {
		return ArtistDetail{}, err
	}
	prof, _ := m.Profiles.Get(ctx, ar.ProfileID)
	meta, _ := m.Profiles.MetadataProfile(ctx, ar.MetadataProfileID)
	d := ArtistDetail{ID: ar.ID, MBID: ar.Mbid, Name: ar.Name, SortName: ar.SortName, Disambiguation: ar.Disambiguation, Overview: ar.Overview,
		Genres: []string{}, Monitored: ar.Monitored != 0, MonitorNew: ar.MonitorNew, ProfileID: ar.ProfileID, ProfileName: prof.Name,
		MetadataProfileID: ar.MetadataProfileID, MetadataProfile: meta.Name, AllowDiscography: ar.AllowDiscography != 0, Path: ar.Path,
		Albums: []AlbumCard{}, RefreshedAt: ar.RefreshedAt}
	_ = json.Unmarshal([]byte(ar.GenresJson), &d.Genres)
	albums, err := m.DB.Q.ListAlbumsForArtist(ctx, id)
	if err != nil {
		return d, err
	}
	st := m.stats(ctx, id)
	now := m.Clock.Now().UnixMilli()
	var size int64
	var next *dbgen.Album
	missing, cutoff, arriving := 0, 0, 0
	for i, al := range albums {
		c := m.card(ctx, ar, al, st[al.ID], prof)
		d.Albums = append(d.Albums, c)
		size += c.Size
		d.TracksOnDisk += c.TrackFiles
		if al.ReleaseAt == 0 || al.ReleaseAt <= now {
			d.TracksReleased += c.Tracks
		}
		if c.Monitored {
			d.MonitoredCount++
		}
		if al.SelectedReleaseID == nil {
			d.Refreshing = true
		}
		switch c.State {
		case "ondisk":
			d.AlbumsOnDisk++
		case "cutoff":
			d.AlbumsOnDisk++
			cutoff++
		case "missing", "partial", "blocked":
			missing++
		case "unreleased":
			arriving++
			if next == nil || al.ReleaseAt < next.ReleaseAt {
				next = &albums[i]
			}
		}
		if c.State == "downloading" && c.TrackFiles > 0 {
			d.AlbumsOnDisk++
		}
	}
	d.AlbumCount = len(albums)
	d.MissingCount = missing
	var notes []string
	if missing > 0 {
		notes = append(notes, fmt.Sprintf("%d missing", missing))
	}
	if cutoff > 0 {
		notes = append(notes, fmt.Sprintf("%d below cutoff", cutoff))
	}
	if next != nil {
		notes = append(notes, fmt.Sprintf("%d arriving %s", arriving, time.UnixMilli(next.ReleaseAt).In(m.zone()).Format("Mon 2")))
	}
	d.CoverageNote = fmt.Sprintf("%d of %d released tracks on disk.", d.TracksOnDisk, d.TracksReleased)
	if len(notes) > 0 {
		d.CoverageNote += "\n" + strings.Join(notes, " · ")
	}
	d.Summary = summarise(len(albums), d.AlbumsOnDisk, next, ar.Monitored != 0, m.zone())
	if m.Gone(ctx, ar) {
		d.Summary = GoneNote + " " + d.Summary
	}
	nextWord := "—"
	if next != nil {
		nextWord = time.UnixMilli(next.ReleaseAt).In(m.zone()).Format("Mon 2 Jan")
	}
	tracks := 0
	for _, c := range d.Albums {
		tracks += c.TrackFiles
	}
	d.Stats = []ArtistStat{
		{K: "albums", V: fmt.Sprintf("%d of %d on disk", d.AlbumsOnDisk, len(albums)), Tone: "teal"},
		{K: "tracks", V: fmt.Sprintf("%d files", tracks)},
		{K: "on disk", V: decision.FormatBytes(size), Tone: "teal"},
		{K: "profile", V: prof.Name},
		{K: "metadata", V: "MusicBrainz"},
		{K: "next", V: nextWord, Tone: "brass"},
	}
	if st, ok := m.Fetching(id); ok {
		d.Fetching, d.Refreshing = &st, true
	}
	return d, nil
}

var numberWords = []string{"No", "One", "Two", "Three", "Four", "Five", "Six", "Seven", "Eight", "Nine", "Ten", "Eleven", "Twelve"}

func countWord(n int, capital bool) string {
	if n < len(numberWords) {
		w := numberWords[n]
		if !capital {
			w = strings.ToLower(w)
		}
		return w
	}
	return fmt.Sprint(n)
}

func summarise(total, onDisk int, next *dbgen.Album, monitored bool, zone *time.Location) string {
	// v0.3.3: "here", as the page's pill says; nought is "none here yet"
	// (it read "no on disk").
	here := countWord(onDisk, false) + " here."
	if onDisk == 0 {
		here = "none here yet."
	}
	s := fmt.Sprintf("%s %s, %s", countWord(total, true), map[bool]string{true: "album", false: "albums"}[total == 1], here)
	if next != nil {
		when := time.UnixMilli(next.ReleaseAt).In(zone).Format("Monday 2 January")
		s += fmt.Sprintf(" “%s” is out %s", next.Title, when)
		if monitored && next.Monitored != 0 {
			s += " and will be grabbed automatically."
		} else {
			s += "."
		}
	}
	return s
}

// AlbumView builds one album's track list and panel.
func (m *Music) AlbumView(ctx context.Context, albumID int64) (AlbumDetail, error) {
	al, err := m.Album(ctx, albumID)
	if err != nil {
		return AlbumDetail{}, err
	}
	ar, err := m.Artist(ctx, al.ArtistID)
	if err != nil {
		return AlbumDetail{}, err
	}
	prof, _ := m.Profiles.Get(ctx, ar.ProfileID)
	st := m.stats(ctx, ar.ID)[al.ID]
	c := m.card(ctx, ar, al, st, prof)
	v := AlbumDetail{AlbumCard: c, ArtistID: ar.ID, ArtistName: ar.Name, TrackRows: []TrackRow{}, Releases: []ReleaseOption{}, Facts: []AlbumFact{},
		ReleaseLocked: al.ReleaseLocked != 0}
	tracks, _ := m.SelectedTracks(ctx, al)
	discs := map[int64]bool{}
	for _, t := range tracks {
		discs[t.Disc] = true
	}
	for _, t := range tracks {
		row := TrackRow{ID: t.ID, Disc: int(t.Disc), Number: int(t.Number), Title: t.Title, DurationMs: t.DurationMs, Format: "—"}
		if t.FileID != nil {
			if mf, err := m.DB.Q.GetMediaFile(ctx, *t.FileID); err == nil {
				row.Format, row.Size, row.Path = FileFormat(mf), mf.Size, mf.Path
				e := &decision.ExistingFile{QualityID: int(mf.QualityID), CFScore: int(mf.CfScore)}
				if decision.CutoffMet(prof, e) || !prof.UpgradeAllowed {
					row.State, row.Status, row.Tone = "ondisk", "● On disk", "ok"
				} else {
					row.State, row.Status, row.Tone = "cutoff", "▲ Upgrade wanted", "warn"
				}
			}
		}
		if row.State == "" {
			switch c.State {
			case "unreleased":
				row.State, row.Status, row.Tone = "unreleased", "○ Unreleased", "muted"
			case "downloading":
				row.State, row.Status, row.Tone = "downloading", "◐ Downloading", "teal"
			case "unmonitored":
				row.State, row.Status, row.Tone = "unmonitored", "○ Not monitored", "muted"
			default:
				row.State, row.Status, row.Tone = "missing", "▲ Missing", "warn"
			}
		}
		v.TrackRows = append(v.TrackRows, row)
	}
	rels, _ := m.DB.Q.ListAlbumReleases(ctx, al.ID)
	var sel *dbgen.AlbumRelease
	for i, r := range rels {
		selected := al.SelectedReleaseID != nil && *al.SelectedReleaseID == r.ID
		if selected {
			sel = &rels[i]
		}
		v.Releases = append(v.Releases, ReleaseOption{ID: r.ID, Label: ReleaseLabel(r), Tracks: int(r.TrackCount), Selected: selected})
	}
	meta := []string{}
	if al.Year > 0 {
		meta = append(meta, fmt.Sprint(al.Year))
	}
	meta = append(meta, fmt.Sprintf("%d tracks", len(tracks)), clockLen(st.duration))
	if c.Format != "" {
		meta = append(meta, c.Format)
	}
	v.Meta = strings.Join(meta, " · ")
	released := fmt.Sprint(al.Year)
	if al.ReleaseAt > m.Clock.Now().UnixMilli() {
		released = time.UnixMilli(al.ReleaseAt).In(m.zone()).Format("Mon 2 Jan 2006")
	}
	format := c.Format
	if format == "" {
		format = "wants " + prof.CutoffName()
	}
	size := "—"
	if st.size > 0 {
		size = decision.FormatBytes(st.size)
	}
	edition := "—"
	if sel != nil {
		edition = ReleaseLabel(*sel)
	}
	folder := path.Join(ar.Path, fmt.Sprintf("%s (%d)", al.Title, al.Year))
	if mfs, _ := m.DB.Q.ListTrackFilesForAlbum(ctx, al.ID); len(mfs) > 0 {
		folder = path.Dir(mfs[0].Path)
	}
	v.Facts = []AlbumFact{
		{K: "released", V: released},
		{K: "files", V: fmt.Sprintf("%d of %d", st.onDisk, st.tracks)},
		{K: "format", V: format},
		{K: "size", V: size},
		{K: "edition", V: edition},
		{K: "path", V: folder},
	}
	switch c.State {
	case "ondisk":
		v.Headline, v.Body = "● On disk · cutoff met", fmt.Sprintf("All %d tracks imported and matched to MusicBrainz. Nothing to do.", st.tracks)
		v.Primary, v.PrimaryAction = "Search again", "search"
	case "cutoff":
		v.Headline = "▲ Below cutoff"
		v.Body = fmt.Sprintf("On disk as %s. The %s profile wants %s, so StayArrwhile keeps searching for an upgrade.", c.Format, prof.Name, prof.CutoffName())
		v.Primary, v.PrimaryAction = "Search for "+prof.CutoffName(), "search"
	case "partial":
		v.Headline = fmt.Sprintf("▲ %d of %d tracks", st.onDisk, st.tracks)
		v.Body = "Some tracks are missing. A complete release is searched for on schedule."
		v.Primary, v.PrimaryAction = "Search now", "search"
	case "unreleased":
		v.Headline = "○ Releases " + time.UnixMilli(al.ReleaseAt).In(m.zone()).Format("Mon 2 Jan")
		if c.Monitored {
			v.Body = fmt.Sprintf("Monitored. It is searched for on release day and grabbed as soon as a %s release appears.", prof.CutoffName())
		} else {
			v.Body = "Not monitored, so nothing is searched for on release day."
		}
		v.Primary, v.PrimaryAction = "Search early", "search"
	case "downloading":
		v.Headline = fmt.Sprintf("◐ Downloading · %d%%", int(c.Progress*100+0.5))
		v.Body = "The release is in the download queue; tracks are matched and imported when it finishes."
		v.Primary, v.PrimaryAction = "Open activity", "activity"
	case "blocked":
		v.Headline = "✕ Import needs you"
		v.Body = c.Status + ". Open Activity to compare the tracks and decide."
		v.Primary, v.PrimaryAction = "Open activity", "activity"
	case "unmonitored":
		v.Headline = "○ Not monitored"
		v.Body = "StayArrwhile won't search for this album until you monitor it."
		v.Primary, v.PrimaryAction = "Search now", "search"
	default:
		v.Headline = "▲ Missing · wanted"
		if al.LastSearchAt > 0 {
			v.Body = "No acceptable release found yet. It is searched again on the Missing search schedule."
		} else {
			v.Body = "Not searched yet. It is searched on the Missing search schedule, or now."
		}
		v.Primary, v.PrimaryAction = "Search now", "search"
	}
	return v, nil
}

// ReleaseLabel names an edition: "2022 · GB · CD · 8 tracks".
func ReleaseLabel(r dbgen.AlbumRelease) string {
	parts := []string{}
	if r.Date != "" {
		parts = append(parts, r.Date[:min(4, len(r.Date))])
	}
	if r.Country != "" {
		parts = append(parts, map[string]string{"XW": "worldwide", "XE": "Europe"}[r.Country])
		if parts[len(parts)-1] == "" {
			parts[len(parts)-1] = r.Country
		}
	}
	if r.Formats != "" {
		parts = append(parts, r.Formats)
	}
	parts = append(parts, fmt.Sprintf("%d tracks", r.TrackCount))
	if r.Disambiguation != "" {
		parts = append(parts, r.Disambiguation)
	}
	return strings.Join(parts, " · ")
}

func clockLen(ms int64) string {
	s := ms / 1000
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, (s%3600)/60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// ArtistRow is one artist in the Music grid.
type ArtistRow struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	SortName   string `json:"sortName"`
	Monitored  bool   `json:"monitored"`
	Albums     int    `json:"albums"`
	OnDisk     int    `json:"onDisk"`
	Tracks     int    `json:"tracks"`
	TrackFiles int    `json:"trackFiles"`
	CoverAlbum int64  `json:"coverAlbumId"` // an album whose cover stands for the artist (0 = none)
	Tag        string `json:"tag"`
	Tone       string `json:"tone"`
	Status     string `json:"status"`
}

// List builds the Music grid.
func (m *Music) List(ctx context.Context) ([]ArtistRow, error) {
	rows, err := m.DB.Q.ListArtists(ctx)
	if err != nil {
		return nil, err
	}
	sts, _ := m.DB.Q.ArtistStats(ctx)
	byID := map[int64]dbgen.ArtistStatsRow{}
	for _, s := range sts {
		byID[s.ArtistID] = s
	}
	// The newest album with a cached cover, per artist (later rows win).
	covers := map[int64]int64{}
	if cs, err := m.DB.Q.ListCachedCoverAlbums(ctx); err == nil {
		for _, c := range cs {
			covers[c.ArtistID] = c.ID
		}
	}
	out := make([]ArtistRow, 0, len(rows))
	for _, a := range rows {
		s := byID[a.ID]
		r := ArtistRow{ID: a.ID, Name: a.Name, SortName: a.SortName, Monitored: a.Monitored != 0, Albums: int(s.Albums),
			OnDisk: int(s.AlbumsWithFiles), Tracks: int(s.Tracks), TrackFiles: int(s.TrackFiles), CoverAlbum: covers[a.ID]}
		// The poster badge vocabulary (item 107): the same words as every
		// other poster; how much is here is in the status line under it.
		switch {
		case r.Tracks > 0 && r.TrackFiles == r.Tracks:
			r.Tag, r.Tone = "● HERE", "ok"
		case r.TrackFiles > 0:
			r.Tag, r.Tone = "◐ PARTLY HERE", "teal"
		case !r.Monitored:
			r.Tag, r.Tone = "○ NOT FOLLOWED", "muted"
		default:
			r.Tag, r.Tone = "▲ WANTED", "warn"
		}
		r.Status = fmt.Sprintf("%d of %d albums on disk · %d of %d tracks", r.OnDisk, r.Albums, r.TrackFiles, r.Tracks)
		out = append(out, r)
	}
	return out, nil
}

// WantedAlbum is one album in Music's "Missing albums" grid (v0.1.4,
// field-notes item 18): the album's card, its artist and the edition it
// wants.
type WantedAlbum struct {
	AlbumCard
	ArtistID   int64  `json:"artistId"`
	ArtistName string `json:"artistName"`
	// Edition is the release it wants: "2025 · worldwide · Digital Media · 12 tracks".
	Edition string `json:"edition"`
}

// Wanted lists every monitored, released album that isn't fully on disk:
// missing, partly there, downloading or blocked, by artist then year.
func (m *Music) Wanted(ctx context.Context) ([]WantedAlbum, error) {
	artists, err := m.DB.Q.ListArtists(ctx)
	if err != nil {
		return nil, err
	}
	out := []WantedAlbum{}
	for _, ar := range artists {
		if ar.Monitored == 0 {
			continue
		}
		albums, err := m.DB.Q.ListAlbumsForArtist(ctx, ar.ID)
		if err != nil {
			return nil, err
		}
		prof, _ := m.Profiles.Get(ctx, ar.ProfileID)
		st := m.stats(ctx, ar.ID)
		now := m.Clock.Now().UnixMilli()
		for _, al := range albums {
			// Cheap checks first: a card costs a few queries, and most
			// albums in a big library are on disk.
			if s := st[al.ID]; al.Monitored == 0 || al.ReleaseAt > now || (s.tracks > 0 && s.onDisk >= s.tracks) {
				continue
			}
			c := m.card(ctx, ar, al, st[al.ID], prof)
			switch c.State {
			case "missing", "partial", "downloading", "blocked":
			default:
				continue
			}
			w := WantedAlbum{AlbumCard: c, ArtistID: ar.ID, ArtistName: ar.Name}
			if al.SelectedReleaseID != nil {
				if rel, err := m.DB.Q.GetAlbumRelease(ctx, *al.SelectedReleaseID); err == nil {
					w.Edition = ReleaseLabel(rel)
				}
			}
			out = append(out, w)
		}
	}
	return out, nil
}

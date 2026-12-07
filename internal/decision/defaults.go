package decision

import (
	"strings"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// DefaultDefinitions returns factory size limits (MB per minute).
func DefaultDefinitions() []QualityDefinition {
	lim := func(q quality.Quality, minS, pref, maxS float64) QualityDefinition {
		return QualityDefinition{QualityID: q.ID, Title: q.Name, MinSize: minS, PreferredSize: pref, MaxSize: maxS}
	}
	return []QualityDefinition{
		lim(quality.Unknown, 0, 95, 100), lim(quality.Workprint, 0, 95, 100), lim(quality.Cam, 0, 95, 100),
		lim(quality.Telesync, 0, 95, 100), lim(quality.Telecine, 0, 95, 100), lim(quality.Regional, 0, 95, 100),
		lim(quality.DVDSCR, 0, 95, 100), lim(quality.SDTV, 0, 95, 100), lim(quality.DVD, 0, 95, 100),
		lim(quality.DVDR, 0, 95, 100), lim(quality.WEBDL480p, 0, 95, 100), lim(quality.WEBRip480p, 0, 95, 100),
		lim(quality.Bluray480p, 0, 95, 100), lim(quality.Bluray576p, 0, 95, 100),
		lim(quality.HDTV720p, 17.1, 95, 400), lim(quality.WEBDL720p, 12.5, 95, 400), lim(quality.WEBRip720p, 12.5, 95, 400),
		lim(quality.Bluray720p, 25.7, 95, 400),
		lim(quality.HDTV1080p, 33.8, 95, 400), lim(quality.WEBDL1080p, 12.5, 95, 400), lim(quality.WEBRip1080p, 12.5, 95, 400),
		lim(quality.Bluray1080p, 50.8, 95, 400), lim(quality.Remux1080p, 136.8, 300, 0),
		lim(quality.HDTV2160p, 85, 350, 1000), lim(quality.WEBDL2160p, 34.5, 350, 1000), lim(quality.WEBRip2160p, 34.5, 350, 1000),
		lim(quality.Bluray2160p, 102, 350, 1000), lim(quality.Remux2160p, 187.4, 600, 0),
		lim(quality.BRDisk, 103, 600, 0), lim(quality.RawHD, 4, 95, 0),
	}
}

// Group IDs for the default ladder (Radarr numbers groups from 1000).
const (
	GroupWEB480p  = 1000
	GroupWEB720p  = 1001
	GroupWEB1080p = 1002
	GroupWEB2160p = 1003
)

// DefaultLadder returns every quality in rank order, with WEB-DL and WEBRip
// grouped per resolution, all disallowed.
func DefaultLadder() []ProfileItem {
	single := func(q quality.Quality) ProfileItem { return ProfileItem{QualityID: q.ID} }
	group := func(id int, name string, qs ...quality.Quality) ProfileItem {
		ids := make([]int, len(qs))
		for i, q := range qs {
			ids[i] = q.ID
		}
		return ProfileItem{ID: id, Name: name, Qualities: ids}
	}
	return []ProfileItem{
		single(quality.Unknown), single(quality.Workprint), single(quality.Cam), single(quality.Telesync),
		single(quality.Telecine), single(quality.Regional), single(quality.DVDSCR), single(quality.SDTV),
		single(quality.DVD), single(quality.DVDR),
		group(GroupWEB480p, "WEB 480p", quality.WEBDL480p, quality.WEBRip480p),
		single(quality.Bluray480p), single(quality.Bluray576p),
		single(quality.HDTV720p), group(GroupWEB720p, "WEB 720p", quality.WEBDL720p, quality.WEBRip720p), single(quality.Bluray720p),
		single(quality.HDTV1080p), group(GroupWEB1080p, "WEB 1080p", quality.WEBDL1080p, quality.WEBRip1080p), single(quality.Bluray1080p),
		single(quality.Remux1080p),
		single(quality.HDTV2160p), group(GroupWEB2160p, "WEB 2160p", quality.WEBDL2160p, quality.WEBRip2160p), single(quality.Bluray2160p),
		single(quality.Remux2160p),
		single(quality.BRDisk), single(quality.RawHD),
	}
}

// Allow returns the ladder with the named qualities/groups allowed.
func Allow(ladder []ProfileItem, ids ...int) []ProfileItem {
	out := make([]ProfileItem, len(ladder))
	copy(out, ladder)
	for i := range out {
		for _, id := range ids {
			if (out[i].ID != 0 && out[i].ID == id) || (out[i].ID == 0 && out[i].QualityID == id) {
				out[i].Allowed = true
			}
		}
	}
	return out
}

// FactoryProfilesV1 are the film profiles installs before v0.2.1 were
// seeded with. They are frozen: the v0.2.1 upgrade compares the owner's
// profiles with them to tell factory settings from the owner's edits.
func FactoryProfilesV1() []Profile {
	l := DefaultLadder()
	return []Profile{
		{
			Name: "HD-1080p", UpgradeAllowed: true, Cutoff: quality.Bluray1080p.ID, Language: "original",
			Items:        Allow(l, quality.HDTV1080p.ID, GroupWEB1080p, quality.Bluray1080p.ID),
			FormatScores: map[int]int{},
		},
		{
			Name: "UHD-2160p", UpgradeAllowed: true, Cutoff: quality.Bluray2160p.ID, Language: "original",
			Items:        Allow(l, GroupWEB2160p, quality.Bluray2160p.ID, quality.Remux2160p.ID),
			FormatScores: map[int]int{},
		},
		{
			Name: "Any", UpgradeAllowed: true, Cutoff: quality.Bluray1080p.ID, Language: "any",
			Items: Allow(l, quality.SDTV.ID, quality.DVD.ID, GroupWEB480p, quality.Bluray480p.ID, quality.Bluray576p.ID,
				quality.HDTV720p.ID, GroupWEB720p, quality.Bluray720p.ID, quality.HDTV1080p.ID, GroupWEB1080p,
				quality.Bluray1080p.ID, quality.Remux1080p.ID, quality.HDTV2160p.ID, GroupWEB2160p,
				quality.Bluray2160p.ID, quality.Remux2160p.ID),
			FormatScores: map[int]int{},
		},
	}
}

// Default film and series profile names (v0.2.1). Series profiles are
// ordinary profiles (kind film) whose names start with "TV" or "Anime".
const (
	ProfileHD1080p       = "HD-1080p"
	ProfileHDSpaceSaver  = "HD Space Saver"
	ProfileUHD2160p      = "UHD-2160p"
	ProfileBestQuality   = "Best Quality"
	ProfileAny           = "Any"
	ProfileTVHD1080p     = "TV HD-1080p"
	ProfileTVSpaceSaver  = "TV Space Saver"
	ProfileTVUHD2160p    = "TV UHD-2160p"
	ProfileAnime1080p    = "Anime 1080p"
	DefaultFilmProfile   = ProfileHD1080p
	DefaultSeriesProfile = ProfileTVHD1080p
)

// Default video custom format names, as the TRaSH guides name them.
const (
	FormatX265HD   = "x265 (HD)"
	FormatHDR      = "HDR"
	FormatDV       = "DV"
	FormatOver10GB = "Size: over 10 GB"
	// FormatUpscaled is a release upscaled from a lower resolution (v0.4.5).
	// Every default profile scores it ScoreUpscaled, below the minimum of 0,
	// so none grabs one, as TRaSH's guides do.
	FormatUpscaled = "Upscaled"
	ScoreUpscaled  = -10000
	// FormatInterpolated is a film whose frames were made up to raise its
	// frame rate (v0.4.5). Every default film profile scores it
	// ScoreInterpolated; the series profiles don't (live TV is 50 or 60 fps).
	FormatInterpolated = "Interpolated"
	ScoreInterpolated  = -10000
	// MinSeedersFilm is the default profiles' minimum for films and series.
	MinSeedersFilm  = 20
	minSeedersAny   = 5
	minSeedersAnime = 10
)

// DefaultVideoFormats are the film and series custom formats the default
// profiles score. An install that already has a format of the same name
// (say from a TRaSH import) keeps its own.
func DefaultVideoFormats() []CustomFormat {
	title := func(name, re string) FormatSpec {
		return FormatSpec{Name: name, Implementation: SpecReleaseTitle, Value: re}
	}
	return []CustomFormat{
		{Name: FormatX265HD, Specs: []FormatSpec{
			func() FormatSpec { s := title("x265", `[xh][ ._-]?265|\bHEVC(\b|\d)`); s.Required = true; return s }(),
			{Name: "Not 2160p", Implementation: SpecResolution, Value: "2160", Negate: true, Required: true},
		}},
		{Name: FormatHDR, Specs: []FormatSpec{
			title("HDR", `\bHDR(\b|\d)`), title("HDR10+", `\bHDR10(\+|P(lus)?\b)`), title("PQ", `\bPQ\b`), title("HLG", `\bHLG(\b|\d)`),
		}},
		{Name: FormatDV, Specs: []FormatSpec{title("DV", `\b(dv|dovi|dolby[ .]?v(ision)?)\b`)}},
		{Name: FormatOver10GB, Specs: []FormatSpec{{Name: "Over 10 GB", Implementation: SpecSize, Min: 10}}},
		// v0.4.5: what the parser reads, by reference (SpecReleaseFlag).
		{Name: FormatUpscaled, Specs: []FormatSpec{{Name: "Upscaled", Implementation: SpecReleaseFlag, Value: FlagUpscaled}}},
		{Name: FormatInterpolated, Specs: []FormatSpec{{Name: "Interpolated", Implementation: SpecReleaseFlag, Value: FlagInterpolated}}},
	}
}

// SeriesProfileName reports whether a default profile's name is a series
// one (v0.2.1): series profiles are ordinary profiles whose names start
// with "TV" or "Anime". For the default set only: an owner's "TV Movies"
// may well be a film profile.
func SeriesProfileName(name string) bool {
	return strings.HasPrefix(name, "TV ") || strings.HasPrefix(name, "Anime")
}

// DefaultProfiles are the film and series profiles a new install starts
// with (v0.2.1). Scores name formats from DefaultVideoFormats; they are
// resolved to ids when the profiles are seeded.
func DefaultProfiles() (profiles []Profile, scores map[string]map[string]int) {
	l := DefaultLadder()
	film := func(name string, cutoff, minSeeders int, lang string, allow ...int) Profile {
		return Profile{Name: name, Kind: "film", UpgradeAllowed: true, Cutoff: cutoff, Language: lang,
			Items: Allow(l, allow...), MinSeeders: minSeeders, FormatScores: map[int]int{}}
	}
	profiles = []Profile{
		// Films.
		film(ProfileHD1080p, quality.Bluray1080p.ID, MinSeedersFilm, "original", GroupWEB1080p, quality.Bluray1080p.ID),
		film(ProfileHDSpaceSaver, GroupWEB1080p, MinSeedersFilm, "original",
			GroupWEB720p, quality.Bluray720p.ID, GroupWEB1080p, quality.Bluray1080p.ID),
		film(ProfileUHD2160p, quality.Bluray2160p.ID, MinSeedersFilm, "original", GroupWEB2160p, quality.Bluray2160p.ID),
		film(ProfileBestQuality, quality.Remux2160p.ID, MinSeedersFilm, "original",
			quality.Remux1080p.ID, quality.Bluray2160p.ID, quality.Remux2160p.ID),
		film(ProfileAny, quality.Bluray1080p.ID, minSeedersAny, "any",
			quality.SDTV.ID, quality.DVD.ID, GroupWEB480p, quality.Bluray480p.ID, quality.Bluray576p.ID,
			quality.HDTV720p.ID, GroupWEB720p, quality.Bluray720p.ID, quality.HDTV1080p.ID, GroupWEB1080p,
			quality.Bluray1080p.ID, quality.Remux1080p.ID, quality.HDTV2160p.ID, GroupWEB2160p,
			quality.Bluray2160p.ID, quality.Remux2160p.ID),
		// Series.
		film(ProfileTVHD1080p, GroupWEB1080p, MinSeedersFilm, "original", GroupWEB1080p),
		film(ProfileTVSpaceSaver, GroupWEB1080p, MinSeedersFilm, "original", GroupWEB720p, GroupWEB1080p),
		film(ProfileTVUHD2160p, GroupWEB2160p, MinSeedersFilm, "original", GroupWEB2160p),
		// Fansub groups (SubsPlease, Erai-raws) name no source, so their
		// releases read as HDTV-1080p; TRaSH's anime profile allows it too.
		film(ProfileAnime1080p, quality.Bluray1080p.ID, minSeedersAnime, "any", quality.HDTV1080p.ID, GroupWEB1080p, quality.Bluray1080p.ID),
	}
	scores = map[string]map[string]int{
		ProfileHDSpaceSaver: {FormatX265HD: 100, FormatOver10GB: -10000},
		ProfileUHD2160p:     {FormatHDR: 100, FormatDV: 50},
		ProfileBestQuality:  {FormatHDR: 100, FormatDV: 50},
		ProfileTVSpaceSaver: {FormatX265HD: 100},
		ProfileTVUHD2160p:   {FormatHDR: 100},
	}
	// Every profile refuses upscales, and every film profile frame
	// interpolation (v0.4.5; migration 00041 gives an existing install's
	// profiles the same).
	for _, p := range profiles {
		if scores[p.Name] == nil {
			scores[p.Name] = map[string]int{}
		}
		scores[p.Name][FormatUpscaled] = ScoreUpscaled
		if !SeriesProfileName(p.Name) {
			scores[p.Name][FormatInterpolated] = ScoreInterpolated
		}
	}
	return profiles, scores
}

// DefaultDelayProfile is the untagged default: no delay, prefer usenet.
func DefaultDelayProfile() DelayProfile {
	return DelayProfile{Order: 2147483647, PreferredProtocol: Usenet, UsenetDelay: 0, TorrentDelay: 0, BypassIfHighestQuality: true}
}

// DefaultTVDefinitions returns Sonarr's factory size limits for episodes
// (MB per minute; max 0 means no limit).
func DefaultTVDefinitions() []QualityDefinition {
	lim := func(q quality.Quality, minS, pref, maxS float64) QualityDefinition {
		return QualityDefinition{QualityID: q.ID, Title: q.Name, MinSize: minS, PreferredSize: pref, MaxSize: maxS}
	}
	return []QualityDefinition{
		lim(quality.Unknown, 1, 95, 199.9), lim(quality.SDTV, 2, 95, 100), lim(quality.WEBRip480p, 2, 95, 100),
		lim(quality.WEBDL480p, 2, 95, 100), lim(quality.DVD, 2, 95, 100), lim(quality.Bluray480p, 2, 95, 100),
		lim(quality.Bluray576p, 2, 95, 100),
		lim(quality.HDTV720p, 3, 95, 125), lim(quality.HDTV1080p, 4, 95, 125), lim(quality.RawHD, 4, 95, 0),
		lim(quality.WEBRip720p, 3, 95, 130), lim(quality.WEBDL720p, 3, 95, 130), lim(quality.Bluray720p, 4, 95, 130),
		lim(quality.WEBRip1080p, 4, 95, 130), lim(quality.WEBDL1080p, 4, 95, 130), lim(quality.Bluray1080p, 4, 95, 155),
		lim(quality.Remux1080p, 35, 95, 0),
		lim(quality.HDTV2160p, 35, 95, 0), lim(quality.WEBRip2160p, 35, 95, 0), lim(quality.WEBDL2160p, 35, 95, 0),
		lim(quality.Bluray2160p, 35, 95, 0), lim(quality.Remux2160p, 35, 95, 0),
	}
}

// Minutes is a helper for delay profiles.
func Minutes(n int) time.Duration { return time.Duration(n) * time.Minute }

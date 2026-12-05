package migrate

import (
	"encoding/json"
	"strings"
)

// The fields StayArrwhile reads from each app's responses. Unknown fields
// are ignored; everything is kept raw in the snapshot as well, so carried
// items keep every field for the phase that imports them.

type arrQualityModel struct {
	Quality struct {
		ID         int    `json:"id"`
		Name       string `json:"name"`
		Source     any    `json:"source"`
		Resolution int    `json:"resolution"`
	} `json:"quality"`
	Revision struct {
		Version  int  `json:"version"`
		Real     int  `json:"real"`
		IsRepack bool `json:"isRepack"`
	} `json:"revision"`
}

type arrLanguage struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type arrImage struct {
	CoverType string `json:"coverType"`
	URL       string `json:"url"`
	RemoteURL string `json:"remoteUrl"`
}

type arrTag struct {
	ID    int    `json:"id"`
	Label string `json:"label"`
}

type arrRoot struct {
	ID         int    `json:"id"`
	Path       string `json:"path"`
	Accessible bool   `json:"accessible"`
}

type rMovieFile struct {
	ID                int             `json:"id"`
	MovieID           int             `json:"movieId"`
	RelativePath      string          `json:"relativePath"`
	Path              string          `json:"path"`
	Size              int64           `json:"size"`
	DateAdded         string          `json:"dateAdded"`
	SceneName         string          `json:"sceneName"`
	ReleaseGroup      string          `json:"releaseGroup"`
	Edition           string          `json:"edition"`
	Languages         []arrLanguage   `json:"languages"`
	Quality           arrQualityModel `json:"quality"`
	CustomFormatScore int             `json:"customFormatScore"`
	MediaInfo         json.RawMessage `json:"mediaInfo"`
}

type rMovie struct {
	ID                  int                      `json:"id"`
	Title               string                   `json:"title"`
	OriginalTitle       string                   `json:"originalTitle"`
	OriginalLanguage    *arrLanguage             `json:"originalLanguage"`
	AlternateTitles     []struct{ Title string } `json:"alternateTitles"`
	Year                int                      `json:"year"`
	TmdbID              int                      `json:"tmdbId"`
	ImdbID              string                   `json:"imdbId"`
	Overview            string                   `json:"overview"`
	Path                string                   `json:"path"`
	RootFolderPath      string                   `json:"rootFolderPath"`
	QualityProfileID    int                      `json:"qualityProfileId"`
	Monitored           bool                     `json:"monitored"`
	HasFile             bool                     `json:"hasFile"`
	Status              string                   `json:"status"`
	MinimumAvailability string                   `json:"minimumAvailability"`
	Runtime             int                      `json:"runtime"`
	Studio              string                   `json:"studio"`
	Certification       string                   `json:"certification"`
	Genres              []string                 `json:"genres"`
	Tags                []int                    `json:"tags"`
	Added               string                   `json:"added"`
	InCinemas           string                   `json:"inCinemas"`
	PhysicalRelease     string                   `json:"physicalRelease"`
	DigitalRelease      string                   `json:"digitalRelease"`
	Images              []arrImage               `json:"images"`
	Popularity          float64                  `json:"popularity"`
	Ratings             struct {
		Tmdb struct {
			Value float64 `json:"value"`
		} `json:"tmdb"`
		Value float64 `json:"value"` // Radarr v3 had a flat rating
	} `json:"ratings"`
	MovieFile *rMovieFile `json:"movieFile"`
}

type sSeries struct {
	ID               int    `json:"id"`
	Title            string `json:"title"`
	Year             int    `json:"year"`
	TvdbID           int    `json:"tvdbId"`
	TmdbID           int    `json:"tmdbId"`
	Path             string `json:"path"`
	RootFolderPath   string `json:"rootFolderPath"`
	QualityProfileID int    `json:"qualityProfileId"`
	Monitored        bool   `json:"monitored"`
	SeriesType       string `json:"seriesType"`
	Tags             []int  `json:"tags"`
}

type sEpisodeFile struct {
	ID           int             `json:"id"`
	SeriesID     int             `json:"seriesId"`
	SeasonNumber int             `json:"seasonNumber"`
	Path         string          `json:"path"`
	RelativePath string          `json:"relativePath"`
	Size         int64           `json:"size"`
	Quality      arrQualityModel `json:"quality"`
}

type lArtist struct {
	ID                int    `json:"id"`
	ArtistName        string `json:"artistName"`
	ForeignArtistID   string `json:"foreignArtistId"`
	Path              string `json:"path"`
	RootFolderPath    string `json:"rootFolderPath"`
	QualityProfileID  int    `json:"qualityProfileId"`
	MetadataProfileID int    `json:"metadataProfileId"`
	Monitored         bool   `json:"monitored"`
	Tags              []int  `json:"tags"`
}

type lTrackFile struct {
	ID      int    `json:"id"`
	AlbumID int    `json:"albumId"`
	Path    string `json:"path"`
	Size    int64  `json:"size"`
}

type lTypeItem struct {
	AlbumType struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	} `json:"albumType"`
	Allowed bool `json:"allowed"`
}

type lMetadataProfile struct {
	ID                  int         `json:"id"`
	Name                string      `json:"name"`
	PrimaryAlbumTypes   []lTypeItem `json:"primaryAlbumTypes"`
	SecondaryAlbumTypes []lTypeItem `json:"secondaryAlbumTypes"`
}

// arrProfileItem is one rung of a quality profile ladder (a quality or a group).
type arrProfileItem struct {
	ID      int    `json:"id"`
	Name    string `json:"name"`
	Quality *struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	} `json:"quality"`
	Items   []arrProfileItem `json:"items"`
	Allowed bool             `json:"allowed"`
}

type arrProfile struct {
	ID                    int              `json:"id"`
	Name                  string           `json:"name"`
	UpgradeAllowed        bool             `json:"upgradeAllowed"`
	Cutoff                int              `json:"cutoff"`
	Items                 []arrProfileItem `json:"items"`
	MinFormatScore        int              `json:"minFormatScore"`
	CutoffFormatScore     int              `json:"cutoffFormatScore"`
	MinUpgradeFormatScore int              `json:"minUpgradeFormatScore"`
	FormatItems           []struct {
		Format int    `json:"format"`
		Name   string `json:"name"`
		Score  int    `json:"score"`
	} `json:"formatItems"`
	Language json.RawMessage `json:"language"`
}

type arrFormat struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type arrDefinition struct {
	Quality struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	} `json:"quality"`
	Title         string   `json:"title"`
	MinSize       *float64 `json:"minSize"`
	MaxSize       *float64 `json:"maxSize"`
	PreferredSize *float64 `json:"preferredSize"`
}

type arrDelay struct {
	ID                             int    `json:"id"`
	EnableUsenet                   bool   `json:"enableUsenet"`
	EnableTorrent                  bool   `json:"enableTorrent"`
	PreferredProtocol              string `json:"preferredProtocol"`
	UsenetDelay                    int    `json:"usenetDelay"`
	TorrentDelay                   int    `json:"torrentDelay"`
	BypassIfHighestQuality         bool   `json:"bypassIfHighestQuality"`
	BypassIfAboveCustomFormatScore bool   `json:"bypassIfAboveCustomFormatScore"`
	MinimumCustomFormatScore       int    `json:"minimumCustomFormatScore"`
	Order                          int    `json:"order"`
	Tags                           []int  `json:"tags"`
}

type arrField struct {
	Name    string `json:"name"`
	Value   any    `json:"value"`
	Privacy string `json:"privacy"`
}

// arrProvider is an indexer, download client or indexer proxy.
type arrProvider struct {
	ID                    int        `json:"id"`
	Name                  string     `json:"name"`
	Implementation        string     `json:"implementation"`
	DefinitionName        string     `json:"definitionName"`
	Protocol              string     `json:"protocol"`
	Enable                *bool      `json:"enable"`
	EnableRss             *bool      `json:"enableRss"`
	EnableAutomaticSearch *bool      `json:"enableAutomaticSearch"`
	Priority              int        `json:"priority"`
	RemoveCompleted       *bool      `json:"removeCompletedDownloads"`
	Tags                  []int      `json:"tags"`
	Fields                []arrField `json:"fields"`
}

func (p arrProvider) field(name string) any {
	for _, f := range p.Fields {
		if strings.EqualFold(f.Name, name) {
			return f.Value
		}
	}
	return nil
}

func (p arrProvider) str(name string) string {
	switch v := p.field(name).(type) {
	case string:
		return v
	case float64:
		return strings.TrimSuffix(strings.TrimRight(strings.TrimRight(jsonNum(v), "0"), "."), ".")
	}
	return ""
}

func (p arrProvider) num(name string) int {
	switch v := p.field(name).(type) {
	case float64:
		return int(v)
	case string:
		n := 0
		for _, c := range v {
			if c < '0' || c > '9' {
				return n
			}
			n = n*10 + int(c-'0')
		}
		return n
	}
	return 0
}

func (p arrProvider) flag(name string) bool {
	b, _ := p.field(name).(bool)
	return b
}

func jsonNum(f float64) string {
	b, _ := json.Marshal(f)
	return string(b)
}

// enabled reads an optional on/off flag; missing means on.
func enabled(b *bool) bool {
	if b == nil {
		return true
	}
	return *b
}

type arrRemotePath struct {
	Host       string `json:"host"`
	RemotePath string `json:"remotePath"`
	LocalPath  string `json:"localPath"`
}

type rNaming struct {
	RenameMovies           *bool  `json:"renameMovies"`
	ColonReplacementFormat any    `json:"colonReplacementFormat"`
	StandardMovieFormat    string `json:"standardMovieFormat"`
	MovieFolderFormat      string `json:"movieFolderFormat"`
}

type sNaming struct {
	StandardEpisodeFormat string `json:"standardEpisodeFormat"`
	SeriesFolderFormat    string `json:"seriesFolderFormat"`
	SeasonFolderFormat    string `json:"seasonFolderFormat"`
}

type bProfile struct {
	ProfileID int    `json:"profileId"`
	Name      string `json:"name"`
	Items     []struct {
		Language string `json:"language"`
		Forced   any    `json:"forced"`
		HI       any    `json:"hi"`
	} `json:"items"`
}

type bLanguage struct {
	Name  string `json:"name"`
	Code2 string `json:"code2"`
}

type bAssigned struct {
	ProfileID *int `json:"profileId"`
}

type seerrUser struct {
	ID               int    `json:"id"`
	Email            string `json:"email"`
	Username         string `json:"username"`
	PlexUsername     string `json:"plexUsername"`
	JellyfinUsername string `json:"jellyfinUsername"`
	DisplayName      string `json:"displayName"`
	UserType         int    `json:"userType"`
	Permissions      int64  `json:"permissions"`
	RequestCount     int    `json:"requestCount"`
}

func (u seerrUser) Name() string {
	for _, s := range []string{u.DisplayName, u.Username, u.JellyfinUsername, u.PlexUsername} {
		if strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	if i := strings.IndexByte(u.Email, '@'); i > 0 {
		return u.Email[:i]
	}
	return "User " + jsonNum(float64(u.ID))
}

// SignIn says how the user signs in to Seerr (and will to StayArrwhile).
func (u seerrUser) SignIn() string {
	switch u.UserType {
	case 1:
		return "plex"
	case 3:
		return "jellyfin"
	case 4:
		return "emby"
	}
	return "local"
}

type seerrRequest struct {
	ID     int    `json:"id"`
	Status int    `json:"status"`
	Type   string `json:"type"`
	Media  struct {
		TmdbID int `json:"tmdbId"`
		TvdbID int `json:"tvdbId"`
	} `json:"media"`
	RequestedBy *struct {
		ID int `json:"id"`
	} `json:"requestedBy"`
}

// Seerr permission bits (server/lib/permissions.ts).
const seerrAdmin = 2

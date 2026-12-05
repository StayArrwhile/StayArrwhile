package tmdb

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// What a title's page needs beyond the library's own facts (v0.3.2, F24):
// crew beside the cast, the trailer's key, logo art, a film's collection
// and a person with their titles. Each is one cached call, made only when
// someone opens that page; nothing here runs for the whole library.

// How long they are kept.
const (
	TTLExtras     = 7 * 24 * time.Hour
	TTLCollection = 7 * 24 * time.Hour
	TTLPerson     = 7 * 24 * time.Hour
)

// CollectionRef is the collection a film belongs to, as its details name it.
type CollectionRef struct {
	ID           int    `json:"id"`
	Name         string `json:"name"`
	PosterPath   string `json:"poster_path"`
	BackdropPath string `json:"backdrop_path"`
}

// CrewMember is one person behind the camera.
type CrewMember struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	Job         string `json:"job"`
	Department  string `json:"department"`
	ProfilePath string `json:"profile_path"`
}

// Video is a trailer or clip TMDB lists (it hosts none itself).
type Video struct {
	Key      string `json:"key"`
	Site     string `json:"site"` // YouTube | Vimeo
	Type     string `json:"type"` // Trailer | Teaser | Featurette | Clip…
	Official bool   `json:"official"`
	Language string `json:"iso_639_1"`
}

// Logo is a title's logo art.
type Logo struct {
	FilePath    string  `json:"file_path"`
	Language    string  `json:"iso_639_1"`
	VoteAverage float64 `json:"vote_average"`
	AspectRatio float64 `json:"aspect_ratio"`
}

// Creator is who a series is "created by".
type Creator struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	ProfilePath string `json:"profile_path"`
}

// Extras are a title's cast and crew, videos and logo art.
type Extras struct {
	Credits struct {
		Cast []CastMember `json:"cast"`
		Crew []CrewMember `json:"crew"`
	} `json:"credits"`
	Videos struct {
		Results []Video `json:"results"`
	} `json:"videos"`
	Images struct {
		Logos []Logo `json:"logos"`
	} `json:"images"`
	// CreatedBy is a series' creators (empty for a film).
	CreatedBy []Creator `json:"created_by"`
}

// lang2 is the two-letter language of the metadata language ("en-GB" → "en").
func (c *Client) lang2(ctx context.Context) string {
	l := "en"
	if c.Language != nil {
		if v := c.Language(ctx); len(v) >= 2 {
			l = strings.ToLower(v[:2])
		}
	}
	return l
}

// Extras fetches a movie's or tv title's credits, videos and logo art in
// one call. Videos and logos are asked for in the interface language only
// (and language-less ones), so a title never shows another language's logo.
func (c *Client) Extras(ctx context.Context, media string, id int) (Extras, error) {
	if media != "movie" && media != "tv" {
		return Extras{}, fmt.Errorf("extras: unknown media %q", media)
	}
	l := c.lang2(ctx)
	q := url.Values{
		"append_to_response":     {"credits,videos,images"},
		"include_image_language": {l + ",null"},
		"include_video_language": {l + ",null"},
	}
	var out Extras
	if err := c.get(ctx, "/"+media+"/"+strconv.Itoa(id), q, TTLExtras, &out); err != nil {
		return Extras{}, err
	}
	return out, nil
}

// Trailer picks the trailer to link to: an official YouTube trailer in the
// interface language first, then any YouTube trailer. "" when there is none
// (teasers and featurettes aren't trailers).
func (e Extras) Trailer(lang string) string {
	best, score := "", -1
	for _, v := range e.Videos.Results {
		if v.Site != "YouTube" || v.Type != "Trailer" || v.Key == "" {
			continue
		}
		s := 0
		if v.Official {
			s += 2
		}
		if v.Language == lang {
			s++
		}
		if s > score {
			best, score = v.Key, s
		}
	}
	return best
}

// Logo picks the logo art in lang: PNG only (an SVG can't be checked or
// cached like the other artwork), the best voted first. "" when there is none.
func (e Extras) Logo(lang string) string {
	logos := make([]Logo, 0, len(e.Images.Logos))
	for _, l := range e.Images.Logos {
		if l.Language == lang && strings.HasSuffix(strings.ToLower(l.FilePath), ".png") {
			logos = append(logos, l)
		}
	}
	if len(logos) == 0 {
		return ""
	}
	sort.SliceStable(logos, func(i, j int) bool { return logos[i].VoteAverage > logos[j].VoteAverage })
	return logos[0].FilePath
}

// Collection is a film collection with its films.
type Collection struct {
	ID           int        `json:"id"`
	Name         string     `json:"name"`
	Overview     string     `json:"overview"`
	PosterPath   string     `json:"poster_path"`
	BackdropPath string     `json:"backdrop_path"`
	Parts        []ListItem `json:"parts"`
}

// Collection fetches a film collection.
func (c *Client) Collection(ctx context.Context, id int) (Collection, error) {
	var out Collection
	if err := c.get(ctx, "/collection/"+strconv.Itoa(id), nil, TTLCollection, &out); err != nil {
		return Collection{}, err
	}
	// In release order; films without a date last.
	sort.SliceStable(out.Parts, func(i, j int) bool {
		a, b := out.Parts[i].ReleaseDate, out.Parts[j].ReleaseDate
		if (a == "") != (b == "") {
			return b == ""
		}
		return a < b
	})
	return out, nil
}

// PersonCredit is one title a person worked on.
type PersonCredit struct {
	ListItem
	Character    string `json:"character"`
	Job          string `json:"job"`
	EpisodeCount int    `json:"episode_count"`
}

// Person is a person with every film and series they are credited on.
type Person struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	Biography   string `json:"biography"`
	Birthday    string `json:"birthday"`
	Deathday    string `json:"deathday"`
	KnownFor    string `json:"known_for_department"`
	ProfilePath string `json:"profile_path"`
	Combined    struct {
		Cast []PersonCredit `json:"cast"`
		Crew []PersonCredit `json:"crew"`
	} `json:"combined_credits"`
}

// Person fetches a person and their combined credits.
func (c *Client) Person(ctx context.Context, id int) (Person, error) {
	var out Person
	q := url.Values{"append_to_response": {"combined_credits"}}
	if err := c.get(ctx, "/person/"+strconv.Itoa(id), q, TTLPerson, &out); err != nil {
		return Person{}, err
	}
	return out, nil
}

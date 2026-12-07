// Package settings holds owner-editable settings as typed JSON documents in
// the settings table, with defaults and validation.
package settings

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"sync"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/proxytrust"
)

// Keys of the settings documents.
const (
	KeyGeneral         = "general"
	KeyMediaManagement = "media_management"
	KeySetup           = "setup"
)

// General is the General settings screen.
type General struct {
	Server    Server    `json:"server"`
	Security  Security  `json:"security"`
	Metadata  Metadata  `json:"metadata"`
	Interface Interface `json:"interface"`
}

// Server settings. Bind and port also exist in config; env wins at startup.
type Server struct {
	InstanceName string `json:"instanceName"`
	Bind         string `json:"bind"`
	Port         int    `json:"port"`
	PublicURL    string `json:"publicUrl"`
}

// Security settings.
type Security struct {
	SignInMethods      string `json:"signInMethods"` // local | local+media | jellyfin | plex
	RequireSignInOnLAN bool   `json:"requireSignInOnLan"`
	TrustProxyHeaders  bool   `json:"trustProxyHeaders"`
	// TrustedProxies are the proxies beyond loopback (addresses or ranges)
	// whose forwarded headers are believed when TrustProxyHeaders is on.
	// Empty: loopback only.
	TrustedProxies []string `json:"trustedProxies,omitempty"`
}

// Metadata settings.
type Metadata struct {
	Language             string `json:"language"`
	CertificationCountry string `json:"certificationCountry"`
	MusicBrainzURL       string `json:"musicBrainzUrl"`
	// MusicBrainzContact is added to the User-Agent MusicBrainz sees (an
	// email or URL); empty sends the project page (phase 8).
	MusicBrainzContact string `json:"musicBrainzContact"`
	ArtworkCacheGB     int    `json:"artworkCacheGb"`
}

// Interface settings.
type Interface struct {
	Accent                  string `json:"accent"` // brass | teal | signal | mint
	Animate                 bool   `json:"animate"`
	ViewerDefaultForMembers bool   `json:"viewerDefaultForMembers"`
	Clock24                 bool   `json:"clock24"`
	// PosterTint: the Overview's accent follows the latest arrival's poster
	// (F3, v0.2.2), clamped to the palette's contrast. On by default.
	PosterTint bool `json:"posterTint"`
}

// MediaManagement is Settings · Media management (the setup wizard writes
// the first five fields).
type MediaManagement struct {
	SeriesPattern string `json:"seriesPattern"`
	FilmPattern   string `json:"filmPattern"`
	Hardlinks     bool   `json:"hardlinks"`
	RecycleBin    string `json:"recycleBin"`
	RecycleDays   int    `json:"recycleDays"`

	// Phase 2: films import and decisions.
	RenameFilms       bool   `json:"renameFilms"`
	FilmDots          bool   `json:"filmDots"`
	ColonReplacement  string `json:"colonReplacement"` // dash | spaceDash | delete
	FreeSpaceFloorGB  int    `json:"freeSpaceFloorGb"`
	SetPermissions    bool   `json:"setPermissions"`
	FileMode          string `json:"fileMode"`   // octal, e.g. "644"
	FolderMode        string `json:"folderMode"` // octal, e.g. "755"
	Group             string `json:"group"`      // chown group ("" leaves it)
	ImportExtras      bool   `json:"importExtras"`
	ExtraExtensions   string `json:"extraExtensions"`
	SampleSizeMB      int    `json:"sampleSizeMb"`
	PropersAndRepacks string `json:"propersAndRepacks"` // preferAndUpgrade | doNotUpgrade | doNotPrefer
	RetentionDays     int    `json:"retentionDays"`
	MinSeeders        int    `json:"minSeeders"`
	BlockHardSubs     bool   `json:"blockHardSubs"`

	// Phase 4: series import. SeriesPattern names standard episodes; daily
	// and anime series have their own, with the same folder parts.
	RenameEpisodes    bool   `json:"renameEpisodes"`
	DailyPattern      string `json:"dailyPattern"`
	AnimePattern      string `json:"animePattern"`
	MultiEpisodeStyle string `json:"multiEpisodeStyle"` // naming.MultiStyles
	EpisodeDots       bool   `json:"episodeDots"`

	// Phase 8: music. MusicPattern names track files from the root folder
	// (the first segment is the artist folder); empty means the default.
	MusicPattern string `json:"musicPattern"`

	// v0.4.1 (item 97): files and folders in a root folder that no title owns.
	// off: not looked for; ask (the default): listed under Found on disk with
	// a suggested match; automatic: sure matches are added too (files are
	// never moved by themselves).
	FoundOnDisk string `json:"foundOnDisk"`

	// The music inbox (#93): unsorted music dropped into a music root's
	// _inbox, sorted into Artist/Album folders. off (the default; "" reads
	// as off): not read; ask: identified and planned, filed when the owner
	// says; automatic: sure albums filed by themselves, the rest in Needs
	// you.
	MusicInbox string `json:"musicInbox"`
}

// FoundOnDisk modes.
var FoundOnDiskModes = []string{"off", "ask", "automatic"}

// DefaultMusicPattern is the phase 8 track template.
const DefaultMusicPattern = "{Artist}/{Album} ({Year})/{track:00} - {Title}"

// TrackPattern returns the music pattern, or the default when unset.
func (m MediaManagement) TrackPattern() string {
	if strings.TrimSpace(m.MusicPattern) == "" {
		return DefaultMusicPattern
	}
	return m.MusicPattern
}

// Setup records first-run wizard progress.
type Setup struct {
	// Steps lists completed wizard step numbers (1–6).
	Steps         []int  `json:"steps"`
	Completed     bool   `json:"completed"`
	LibraryChoice string `json:"libraryChoice"` // "" | empty | import | later
}

// Options for selects, shared with the API so the UI never offers a value
// the server rejects.
var (
	SignInMethods = []string{"local+media", "local", "jellyfin", "plex"}
	Accents       = []string{"brass", "teal", "signal", "mint"}
	Languages     = map[string]string{
		"en-GB": "English (United Kingdom)", "en-US": "English (United States)", "cy-GB": "Welsh",
		"fr-FR": "French", "de-DE": "German", "es-ES": "Spanish", "it-IT": "Italian",
		"nl-NL": "Dutch", "sv-SE": "Swedish", "da-DK": "Danish", "nb-NO": "Norwegian", "ja-JP": "Japanese",
	}
	Certifications = map[string]string{
		"GB": "United Kingdom (BBFC)", "US": "United States (MPA)", "IE": "Ireland (IFCO)",
		"DE": "Germany (FSK)", "FR": "France (CNC)", "NL": "Netherlands (Kijkwijzer)", "AU": "Australia (ACB)",
	}
)

// DefaultGeneral returns the factory General settings.
func DefaultGeneral() General {
	return General{
		Server:    Server{InstanceName: "StayArrwhile", Bind: "0.0.0.0", Port: 6262},
		Security:  Security{SignInMethods: "local", RequireSignInOnLAN: true, TrustProxyHeaders: false},
		Metadata:  Metadata{Language: "en-GB", CertificationCountry: "GB", MusicBrainzURL: "https://musicbrainz.org", ArtworkCacheGB: 2},
		Interface: Interface{Accent: "brass", Animate: true, ViewerDefaultForMembers: false, Clock24: true, PosterTint: true},
	}
}

// DefaultMediaManagement returns the factory media settings (fixture paths).
func DefaultMediaManagement() MediaManagement {
	return MediaManagement{
		SeriesPattern:     "{Series Title} ({Year})/Season {season:00}/{Series Title} - S{season:00}E{episode:00} - {Episode Title} [{Quality Full}]",
		FilmPattern:       "{Movie Title} ({Release Year})/{Movie Title} ({Release Year}) [{Quality Full}]",
		Hardlinks:         true,
		RecycleBin:        "/media/_recycle", // no leading dot: NAS shares often refuse those (field notes 11)
		RecycleDays:       7,
		RenameFilms:       true,
		ColonReplacement:  "spaceDash",
		FreeSpaceFloorGB:  100,
		SetPermissions:    false,
		FileMode:          "644",
		FolderMode:        "755",
		ImportExtras:      true,
		ExtraExtensions:   "srt,ass,ssa,sub,idx,nfo",
		SampleSizeMB:      300,
		PropersAndRepacks: "preferAndUpgrade",
		FoundOnDisk:       "ask",
		MusicInbox:        "off",
		MinSeeders:        1,
		BlockHardSubs:     true,
		RenameEpisodes:    true,
		DailyPattern:      "{Series Title} ({Year})/Season {season:00}/{Series Title} - {Air-Date} - {Episode Title} [{Quality Full}]",
		AnimePattern:      "{Series Title} ({Year})/Season {season:00}/{Series Title} - S{season:00}E{episode:00} - {absolute:000} - {Episode Title} [{Quality Full}]",
		MultiEpisodeStyle: "prefixedRange",
		MusicPattern:      DefaultMusicPattern,
	}
}

// MultiEpisodeStyles are the accepted multi-episode naming styles (the
// naming package renders them).
var MultiEpisodeStyles = []string{"prefixedRange", "extend", "duplicate", "repeat", "scene", "range"}

// FieldError describes one invalid field in plain words.
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// ValidationError lists every invalid field.
type ValidationError struct{ Fields []FieldError }

func (v *ValidationError) Error() string {
	parts := make([]string, len(v.Fields))
	for i, f := range v.Fields {
		parts[i] = f.Field + ": " + f.Message
	}
	return "invalid settings: " + strings.Join(parts, "; ")
}

type checker struct{ errs []FieldError }

func (c *checker) add(field, msg string) { c.errs = append(c.errs, FieldError{field, msg}) }
func (c *checker) err() error {
	if len(c.errs) == 0 {
		return nil
	}
	return &ValidationError{Fields: c.errs}
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// Validate checks General settings.
func (g General) Validate() error {
	c := &checker{}
	if n := strings.TrimSpace(g.Server.InstanceName); n == "" || len(n) > 60 {
		c.add("server.instanceName", "Give the instance a name of 1 to 60 characters.")
	}
	if g.Server.Port < 1 || g.Server.Port > 65535 {
		c.add("server.port", "Use a port between 1 and 65535.")
	}
	if g.Server.Bind == "" {
		c.add("server.bind", "Enter an address to listen on, such as 0.0.0.0.")
	}
	if g.Server.PublicURL != "" {
		u, err := url.Parse(g.Server.PublicURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			c.add("server.publicUrl", "Use a full address starting with http:// or https://, or leave it empty.")
		}
	}
	if !contains(SignInMethods, g.Security.SignInMethods) {
		c.add("security.signInMethods", "Pick one of the listed sign-in methods.")
	}
	if _, err := proxytrust.Parse(g.Security.TrustedProxies); err != nil {
		msg := err.Error()
		c.add("security.trustedProxies", strings.ToUpper(msg[:1])+msg[1:]+".")
	}
	if _, ok := Languages[g.Metadata.Language]; !ok {
		c.add("metadata.language", "Pick one of the listed languages.")
	}
	if _, ok := Certifications[g.Metadata.CertificationCountry]; !ok {
		c.add("metadata.certificationCountry", "Pick one of the listed countries.")
	}
	if u, err := url.Parse(g.Metadata.MusicBrainzURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		c.add("metadata.musicBrainzUrl", "Use a full address, e.g. https://musicbrainz.org or your local mirror.")
	}
	if len(g.Metadata.MusicBrainzContact) > 200 || strings.ContainsAny(g.Metadata.MusicBrainzContact, "()\r\n") {
		c.add("metadata.musicBrainzContact", "Use an email address or a web address, without brackets.")
	}
	if g.Metadata.ArtworkCacheGB < 1 || g.Metadata.ArtworkCacheGB > 200 {
		c.add("metadata.artworkCacheGb", "Keep between 1 and 200 GB of artwork.")
	}
	if !contains(Accents, g.Interface.Accent) {
		c.add("interface.accent", "Pick one of the listed accents.")
	}
	return c.err()
}

// Validate checks media management settings.
func (m MediaManagement) Validate() error {
	c := &checker{}
	for field, p := range map[string]string{"seriesPattern": m.SeriesPattern, "filmPattern": m.FilmPattern, "dailyPattern": m.DailyPattern, "animePattern": m.AnimePattern, "musicPattern": m.TrackPattern()} {
		if msg := PatternProblem(p); msg != "" {
			c.add(field, msg)
		}
	}
	if m.FoundOnDisk != "" && !slices.Contains(FoundOnDiskModes, m.FoundOnDisk) { // "" reads as ask
		c.add("foundOnDisk", "Pick off, ask or automatic.")
	}
	if m.MusicInbox != "" && !slices.Contains(FoundOnDiskModes, m.MusicInbox) { // "" reads as off
		c.add("musicInbox", "Pick off, ask or automatic.")
	}
	if !isAbsPath(m.RecycleBin) {
		c.add("recycleBin", "Use an absolute path, such as /media/_recycle.")
	}
	if m.RecycleDays < 0 || m.RecycleDays > 365 {
		c.add("recycleDays", "Keep files between 0 and 365 days.")
	}
	switch m.ColonReplacement {
	case "dash", "spaceDash", "delete":
	default:
		c.add("colonReplacement", "Pick how colons in titles are replaced.")
	}
	if m.FreeSpaceFloorGB < 0 || m.FreeSpaceFloorGB > 100000 {
		c.add("freeSpaceFloorGb", "Use a floor between 0 and 100000 GB.")
	}
	for field, v := range map[string]string{"fileMode": m.FileMode, "folderMode": m.FolderMode} {
		if !validMode(v) {
			c.add(field, "Use three octal digits, such as 644 or 755.")
		}
	}
	if m.SampleSizeMB < 0 || m.SampleSizeMB > 10000 {
		c.add("sampleSizeMb", "Use a sample size between 0 and 10000 MB.")
	}
	switch m.PropersAndRepacks {
	case "preferAndUpgrade", "doNotUpgrade", "doNotPrefer":
	default:
		c.add("propersAndRepacks", "Pick how propers and repacks are treated.")
	}
	if !contains(MultiEpisodeStyles, m.MultiEpisodeStyle) {
		c.add("multiEpisodeStyle", "Pick how files with several episodes are named.")
	}
	if m.RetentionDays < 0 || m.RetentionDays > 20000 {
		c.add("retentionDays", "Use a retention between 0 (unlimited) and 20000 days.")
	}
	if m.MinSeeders < 0 || m.MinSeeders > 1000 {
		c.add("minSeeders", "Use between 0 and 1000 seeders.")
	}
	return c.err()
}

// PatternProblem describes what is wrong with a naming pattern in plain
// words, or returns "" when its braces balance and it is not empty.
// Token-level checks arrive with the renamer in phase 2.
func PatternProblem(p string) string {
	if strings.TrimSpace(p) == "" {
		return "The pattern can't be empty."
	}
	depth := 0
	for _, r := range p {
		switch r {
		case '{':
			depth++
			if depth > 1 {
				return "A token starts inside another token. Close each { with } first."
			}
		case '}':
			depth--
			if depth < 0 {
				return "There is a } without a matching {."
			}
		}
	}
	if depth != 0 {
		return "A { is never closed with }."
	}
	return ""
}

// Store reads and writes settings documents, with an in-memory cache.
type Store struct {
	db    *db.DB
	clock clock.Clock
	// RecycleDefault, when set, is the recycle bin until one is saved: the
	// media folder's _recycle (set once at start-up).
	RecycleDefault string
	// FoundDefault, when set, is Found on disk's mode until one is saved (a
	// dev server's STAYARR_FOUND_ON_DISK).
	FoundDefault string

	mu    sync.RWMutex
	cache map[string]json.RawMessage
	subs  []func(key string)
}

// New returns a settings store.
func New(d *db.DB, c clock.Clock) *Store {
	return &Store{db: d, clock: c, cache: map[string]json.RawMessage{}}
}

// OnChange registers fn to run after any key is saved.
func (s *Store) OnChange(fn func(key string)) {
	s.mu.Lock()
	s.subs = append(s.subs, fn)
	s.mu.Unlock()
}

func (s *Store) load(ctx context.Context, key string, dst any) error {
	s.mu.RLock()
	raw, ok := s.cache[key]
	s.mu.RUnlock()
	if !ok {
		v, err := s.db.Q.GetSetting(ctx, key)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("load setting %s: %w", key, err)
		}
		raw = json.RawMessage(v)
		s.mu.Lock()
		s.cache[key] = raw
		s.mu.Unlock()
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return fmt.Errorf("decode setting %s: %w", key, err)
	}
	return nil
}

func (s *Store) save(ctx context.Context, q *dbgen.Queries, key string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("encode setting %s: %w", key, err)
	}
	if q == nil {
		q = s.db.Q
	}
	if err := q.PutSetting(ctx, dbgen.PutSettingParams{Key: key, ValueJson: string(b), Now: s.clock.Now().UnixMilli()}); err != nil {
		return fmt.Errorf("save setting %s: %w", key, err)
	}
	s.mu.Lock()
	s.cache[key] = b
	subs := append([]func(string){}, s.subs...)
	s.mu.Unlock()
	for _, fn := range subs {
		fn(key)
	}
	return nil
}

// LoadJSON reads any other settings key into dst (left as is when unset).
func (s *Store) LoadJSON(ctx context.Context, key string, dst any) error {
	return s.load(ctx, key, dst)
}

// SaveJSON stores v under key. Callers validate first.
func (s *Store) SaveJSON(ctx context.Context, key string, v any) error {
	return s.save(ctx, nil, key, v)
}

// General returns the General settings (defaults filled in).
func (s *Store) General(ctx context.Context) (General, error) {
	g := DefaultGeneral()
	err := s.load(ctx, KeyGeneral, &g)
	return g, err
}

// Tidied is g as SaveGeneral stores it: the name and addresses trimmed,
// and the trusted proxies tidied.
func (g General) Tidied() General {
	g.Server.InstanceName = strings.TrimSpace(g.Server.InstanceName)
	g.Server.Bind = strings.TrimSpace(g.Server.Bind)
	g.Server.PublicURL = strings.TrimRight(strings.TrimSpace(g.Server.PublicURL), "/")
	g.Security.TrustedProxies = proxytrust.Tidy(g.Security.TrustedProxies)
	return g
}

// SaveGeneral validates and stores g, tidied.
func (s *Store) SaveGeneral(ctx context.Context, g General) error {
	g = g.Tidied()
	if err := g.Validate(); err != nil {
		return err
	}
	return s.save(ctx, nil, KeyGeneral, g)
}

// MediaManagement returns the media settings (defaults filled in).
func (s *Store) MediaManagement(ctx context.Context) (MediaManagement, error) {
	m := DefaultMediaManagement()
	if s.RecycleDefault != "" {
		m.RecycleBin = s.RecycleDefault
	}
	if s.FoundDefault != "" {
		m.FoundOnDisk = s.FoundDefault
	}
	err := s.load(ctx, KeyMediaManagement, &m)
	if m.MusicInbox == "" {
		m.MusicInbox = "off" // saved empty before it had a default: the API's choices have no ""
	}
	return m, err
}

// SaveMediaManagement validates and stores m, optionally inside a transaction.
func (s *Store) SaveMediaManagement(ctx context.Context, q *dbgen.Queries, m MediaManagement) error {
	if err := m.Validate(); err != nil {
		return err
	}
	return s.save(ctx, q, KeyMediaManagement, m)
}

// Setup returns the wizard state.
func (s *Store) Setup(ctx context.Context) (Setup, error) {
	st := Setup{Steps: []int{}}
	err := s.load(ctx, KeySetup, &st)
	return st, err
}

// MarkSetupStep records that step n is complete.
func (s *Store) MarkSetupStep(ctx context.Context, n int) (Setup, error) {
	st, err := s.Setup(ctx)
	if err != nil {
		return st, err
	}
	for _, x := range st.Steps {
		if x == n {
			return st, nil
		}
	}
	st.Steps = append(st.Steps, n)
	return st, s.save(ctx, nil, KeySetup, st)
}

// CompleteSetup marks the wizard finished.
func (s *Store) CompleteSetup(ctx context.Context, libraryChoice string) (Setup, error) {
	st, err := s.Setup(ctx)
	if err != nil {
		return st, err
	}
	st.Completed = true
	st.LibraryChoice = libraryChoice
	if !contains(intsToStrings(st.Steps), "6") {
		st.Steps = append(st.Steps, 6)
	}
	return st, s.save(ctx, nil, KeySetup, st)
}

func intsToStrings(xs []int) []string {
	out := make([]string, len(xs))
	for i, x := range xs {
		out[i] = fmt.Sprint(x)
	}
	return out
}

// isAbsPath accepts Unix paths and, for development on Windows, "C:\…".
func isAbsPath(p string) bool {
	return strings.HasPrefix(p, "/") || (len(p) > 2 && p[1] == ':')
}

func validMode(s string) bool {
	if len(s) != 3 {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '7' {
			return false
		}
	}
	return true
}

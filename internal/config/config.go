// Package config loads StayArrwhile's process configuration.
//
// Precedence (highest first): environment variables, /config/config.yaml,
// built-in defaults. Settings that the owner edits in the UI live in the
// database (internal/settings); this package only holds what the process
// needs before the database is open.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/stayarrwhile/stayarrwhile/internal/pathmatch"
	"github.com/stayarrwhile/stayarrwhile/internal/proxytrust"
)

// Config is the resolved process configuration.
type Config struct {
	Port      int    `yaml:"port"`
	Bind      string `yaml:"bind"`
	URLBase   string `yaml:"url_base"`
	LogLevel  string `yaml:"log_level"`
	LogFormat string `yaml:"log_format"` // json | text
	MediaDir  string `yaml:"media_dir"`
	// MediaSource names the folder mounted at MediaDir the way other
	// machines see it, "|"-separated when it has several names, e.g.
	// "//nas/share/Media|M:/Media" (the Windows
	// installer sets it). Paths from the *arr apps and download clients that
	// start with one are translated to MediaDir (field notes items 1, 10).
	MediaSource string `yaml:"media_source"`
	// DownloadsDir is where a download client's folder is mounted, and
	// DownloadsSource that folder's name on the client's machine.
	DownloadsDir    string `yaml:"downloads_dir"`
	DownloadsSource string `yaml:"downloads_source"`

	// TMDBURL and TMDBImageURL override TMDB's API and image hosts (a
	// mirror, or the dev fakes). Empty means TMDB itself.
	TMDBURL      string `yaml:"tmdb_url"`
	TMDBImageURL string `yaml:"tmdb_image_url"`
	// PlexTVURL, PlexDiscoverURL, PlexAuthURL and PlexWebURL override
	// plex.tv, the watchlist provider, the PIN approval page and the Plex
	// web app (the dev fakes). Empty means Plex itself.
	PlexTVURL       string `yaml:"plex_tv_url"`
	PlexDiscoverURL string `yaml:"plex_discover_url"`
	PlexAuthURL     string `yaml:"plex_auth_url"`
	PlexWebURL      string `yaml:"plex_web_url"`
	// OpenSubtitlesURL overrides the OpenSubtitles.com API root (the dev
	// fakes). Empty means OpenSubtitles itself.
	OpenSubtitlesURL string `yaml:"opensubtitles_url"`
	// MusicBrainzURL and CoverArtURL override MusicBrainz and the Cover Art
	// Archive (the dev fakes); General settings can name a mirror instead.
	MusicBrainzURL string `yaml:"musicbrainz_url"`
	CoverArtURL    string `yaml:"coverart_url"`
	// FFprobePath, FFmpegPath and AlassPath name the tools (empty: on PATH,
	// as the Docker image has them). ffmpeg takes a film's audio for a
	// subtitle sync (v0.3.1).
	FFprobePath string `yaml:"ffprobe_path"`
	FFmpegPath  string `yaml:"ffmpeg_path"`
	AlassPath   string `yaml:"alass_path"`
	// IndexerDefinitions is the folder of indexer definitions that ships
	// beside the program, under its own licence (the Docker image sets it).
	// Empty: indexer-definitions next to the program, else in the working
	// folder (a checkout, as in development and the tests).
	IndexerDefinitions string `yaml:"indexer_definitions"`

	// ConfigDir holds config.yaml, the database, secret.key, logs and backups.
	ConfigDir string `yaml:"-"`
	// Dev enables developer conveniences (text logs, permissive CORS for Vite).
	Dev bool `yaml:"-"`
	// FoundOnDisk (dev only, STAYARR_FOUND_ON_DISK) is Found on disk's mode
	// until one is saved: the e2e servers start it off, as their fixture
	// library leaves folders no title owns (v0.4.1, item 97).
	FoundOnDisk string `yaml:"-"`
	// MusicInbox (STAYARR_MUSIC_INBOX=1) switches the music inbox on while
	// it is being built.
	MusicInbox bool `yaml:"-"`
	// TrustedProxies (STAYARR_TRUSTED_PROXIES, commas or spaces between
	// entries) are the proxies beyond loopback whose forwarded headers are
	// believed when "Trust reverse-proxy headers" is on. Set, it replaces
	// the list in Settings · General.
	TrustedProxies []string `yaml:"-"`
	// FakeNow, when set (dev only), starts the clock at this instant.
	FakeNow time.Time `yaml:"-"`
	// TimeZone is the IANA name used for schedules and shown in the UI
	// (from TZ, else /etc/localtime, else UTC).
	TimeZone string `yaml:"-"`
	// Location is TimeZone loaded.
	Location *time.Location `yaml:"-"`

	// FromEnv lists the keys that were set by environment variables, so the
	// UI can say "set by STAYARR_PORT" instead of offering an edit that
	// would be ignored.
	FromEnv map[string]string `yaml:"-"`
}

// Defaults returns the built-in configuration.
func Defaults() Config {
	return Config{
		Port:         6262,
		Bind:         "0.0.0.0",
		URLBase:      "",
		LogLevel:     "info",
		LogFormat:    "json",
		MediaDir:     "/media",
		DownloadsDir: "/downloads",
		ConfigDir:    "/config",
		TimeZone:     "UTC",
		Location:     time.UTC,
		FromEnv:      map[string]string{},
	}
}

// Load resolves configuration from defaults, the YAML file and env.
// getenv is injected for tests; pass os.Getenv in production.
func Load(getenv func(string) string) (Config, error) {
	c := Defaults()
	if v := getenv("STAYARR_CONFIG"); v != "" {
		c.ConfigDir = v
	}
	abs, err := filepath.Abs(c.ConfigDir)
	if err != nil {
		return c, fmt.Errorf("resolve config dir: %w", err)
	}
	c.ConfigDir = abs

	if err := c.loadFile(filepath.Join(c.ConfigDir, "config.yaml")); err != nil {
		return c, err
	}

	str := func(env, key string, dst *string) {
		if v := getenv(env); v != "" {
			*dst = v
			c.FromEnv[key] = env
		}
	}
	str("STAYARR_BIND", "bind", &c.Bind)
	str("STAYARR_URL_BASE", "url_base", &c.URLBase)
	str("STAYARR_LOG_LEVEL", "log_level", &c.LogLevel)
	str("STAYARR_LOG_FORMAT", "log_format", &c.LogFormat)
	str("STAYARR_MEDIA", "media_dir", &c.MediaDir)
	str("STAYARR_MEDIA_SOURCE", "media_source", &c.MediaSource)
	str("STAYARR_DOWNLOADS", "downloads_dir", &c.DownloadsDir)
	str("STAYARR_DOWNLOADS_SOURCE", "downloads_source", &c.DownloadsSource)
	str("STAYARR_TMDB_URL", "tmdb_url", &c.TMDBURL)
	str("STAYARR_TMDB_IMAGE_URL", "tmdb_image_url", &c.TMDBImageURL)
	str("STAYARR_PLEX_TV_URL", "plex_tv_url", &c.PlexTVURL)
	str("STAYARR_PLEX_DISCOVER_URL", "plex_discover_url", &c.PlexDiscoverURL)
	str("STAYARR_PLEX_AUTH_URL", "plex_auth_url", &c.PlexAuthURL)
	str("STAYARR_PLEX_WEB_URL", "plex_web_url", &c.PlexWebURL)
	str("STAYARR_OPENSUBTITLES_URL", "opensubtitles_url", &c.OpenSubtitlesURL)
	str("STAYARR_MUSICBRAINZ_URL", "musicbrainz_url", &c.MusicBrainzURL)
	str("STAYARR_COVERART_URL", "coverart_url", &c.CoverArtURL)
	str("STAYARR_FFPROBE", "ffprobe_path", &c.FFprobePath)
	str("STAYARR_ALASS", "alass_path", &c.AlassPath)
	str("STAYARR_FFMPEG", "ffmpeg_path", &c.FFmpegPath)
	str("STAYARR_INDEXER_DEFINITIONS", "indexer_definitions", &c.IndexerDefinitions)
	if v := getenv("STAYARR_PORT"); v != "" {
		p, err := strconv.Atoi(v)
		if err != nil {
			return c, fmt.Errorf("STAYARR_PORT must be a number, got %q", v)
		}
		c.Port = p
		c.FromEnv["port"] = "STAYARR_PORT"
	}
	if v := getenv("STAYARR_TRUSTED_PROXIES"); strings.TrimSpace(v) != "" {
		list := proxytrust.Split(v)
		if _, err := proxytrust.Parse(list); err != nil {
			return c, fmt.Errorf("STAYARR_TRUSTED_PROXIES: %w", err)
		}
		c.TrustedProxies = proxytrust.Tidy(list)
		c.FromEnv["trusted_proxies"] = "STAYARR_TRUSTED_PROXIES"
	}
	if v := getenv("STAYARR_DEV"); v == "1" || strings.EqualFold(v, "true") {
		c.Dev = true
		if getenv("STAYARR_LOG_FORMAT") == "" {
			c.LogFormat = "text"
		}
	}
	if v := getenv("STAYARR_MUSIC_INBOX"); v == "1" || strings.EqualFold(v, "true") {
		c.MusicInbox = true
	}
	if v := getenv("STAYARR_FOUND_ON_DISK"); v != "" {
		if !c.Dev {
			return c, errors.New("STAYARR_FOUND_ON_DISK is only allowed together with STAYARR_DEV=1")
		}
		if v != "off" && v != "ask" && v != "automatic" {
			return c, errors.New("STAYARR_FOUND_ON_DISK must be off, ask or automatic")
		}
		c.FoundOnDisk = v
	}
	if v := getenv("STAYARR_FAKE_NOW"); v != "" {
		if !c.Dev {
			return c, errors.New("STAYARR_FAKE_NOW is only allowed together with STAYARR_DEV=1")
		}
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			return c, fmt.Errorf("STAYARR_FAKE_NOW must be RFC 3339, e.g. 2026-11-20T10:58:00Z: %w", err)
		}
		c.FakeNow = t
	}
	c.TimeZone, c.Location, err = resolveTimeZone(getenv("TZ"), "/etc/localtime")
	if err != nil {
		return c, err
	}
	return c, c.normalise()
}

// resolveTimeZone finds an IANA zone name. Go reports the local zone as
// "Local", which browsers can't use, so we look for the real name.
func resolveTimeZone(tz, localtime string) (string, *time.Location, error) {
	if tz != "" {
		loc, err := time.LoadLocation(tz)
		if err != nil {
			return "", nil, fmt.Errorf("TZ=%q isn't a known time zone; use a name like Europe/London", tz)
		}
		return tz, loc, nil
	}
	if target, err := os.Readlink(localtime); err == nil {
		if _, name, ok := strings.Cut(filepath.ToSlash(target), "zoneinfo/"); ok {
			if loc, err := time.LoadLocation(name); err == nil {
				return name, loc, nil
			}
		}
	}
	return "UTC", time.UTC, nil
}

// ApplyTimeZone makes c.Location the process-wide local time zone, so
// schedules anchored to "03:00" mean 03:00 in the owner's zone on every OS.
// Call once at startup.
func ApplyTimeZone(c Config) {
	if c.Location != nil {
		time.Local = c.Location
	}
}

func (c *Config) loadFile(path string) error {
	b, err := os.ReadFile(path) //nolint:gosec // path comes from STAYARR_CONFIG, set by the owner
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	if err := yaml.Unmarshal(b, c); err != nil {
		return fmt.Errorf("parse %s: %w", path, err)
	}
	return nil
}

func (c *Config) normalise() error {
	if c.Port < 1 || c.Port > 65535 {
		return fmt.Errorf("port must be between 1 and 65535, got %d", c.Port)
	}
	c.URLBase = strings.TrimRight(strings.TrimSpace(c.URLBase), "/")
	if c.URLBase != "" && !strings.HasPrefix(c.URLBase, "/") {
		c.URLBase = "/" + c.URLBase
	}
	if strings.ContainsAny(c.URLBase, "?#\\ ") {
		return fmt.Errorf("url base %q may only contain a path", c.URLBase)
	}
	if _, err := ParseLevel(c.LogLevel); err != nil {
		return err
	}
	if c.LogFormat != "json" && c.LogFormat != "text" {
		return fmt.Errorf("log format must be json or text, got %q", c.LogFormat)
	}
	if c.MediaDir != "" && !filepath.IsAbs(c.MediaDir) && !strings.HasPrefix(c.MediaDir, "/") {
		abs, err := filepath.Abs(c.MediaDir)
		if err != nil {
			return fmt.Errorf("resolve media dir: %w", err)
		}
		c.MediaDir = abs
	}
	return nil
}

// Addr is the listen address.
func (c Config) Addr() string { return fmt.Sprintf("%s:%d", c.Bind, c.Port) }

// DBPath is the SQLite database file.
func (c Config) DBPath() string { return filepath.Join(c.ConfigDir, "stayarrwhile.db") }

// SecretKeyPath is the AES key used to encrypt secrets at rest.
func (c Config) SecretKeyPath() string { return filepath.Join(c.ConfigDir, "secret.key") }

// LogDir holds the rolling log file.
func (c Config) LogDir() string { return filepath.Join(c.ConfigDir, "logs") }

// ParseLevel maps a level name to slog.Level.
func ParseLevel(s string) (slog.Level, error) {
	switch strings.ToLower(s) {
	case "debug":
		return slog.LevelDebug, nil
	case "info", "":
		return slog.LevelInfo, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	}
	return 0, fmt.Errorf("log level must be debug, info, warn or error, got %q", s)
}

// HostPaths are the names other machines use for the folders StayArrwhile
// sees: the media share (MediaSource) and the download client's folder
// (DownloadsSource). Paths that start with one translate to MediaDir or
// DownloadsDir.
func (c Config) HostPaths() []pathmatch.Alias {
	return append(pathmatch.Aliases(c.MediaSource, filepath.ToSlash(c.MediaDir)), pathmatch.Aliases(c.DownloadsSource, filepath.ToSlash(c.DownloadsDir))...)
}

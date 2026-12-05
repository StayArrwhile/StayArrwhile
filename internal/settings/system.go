package settings

import (
	"context"
	"net/url"
	"path/filepath"
	"strings"
)

// KeySystem is the System screen's settings document (phase 9).
const KeySystem = "system"

// System holds backup retention and the opt-in update check.
type System struct {
	// BackupKeep is how many scheduled backups are kept (and, separately,
	// how many manual ones).
	BackupKeep int `json:"backupKeep"`
	// UpdateCheck turns the release check on. It is off until the owner
	// turns it on and gives a releases address; StayArrwhile never updates
	// itself.
	UpdateCheck bool   `json:"updateCheck"`
	UpdateURL   string `json:"updateUrl"`
	// Off-site copies (F21, v0.2.2): after each scheduled or manual backup a copy goes
	// to OffsiteDir (a NAS share, say), keeping the newest OffsiteKeep.
	// OffsiteMode is off or automatic.
	OffsiteMode string `json:"offsiteMode"`
	OffsiteDir  string `json:"offsiteDir"`
	OffsiteKeep int    `json:"offsiteKeep"`
	// BackgroundWork is gentle or normal (field notes item 58). Gentle reads
	// a film's audio for a subtitle sync at a steady pace rather than at full
	// speed, and pauses disk scans as long as they read, so Plex and the NAS
	// keep most of their time. Subtitle syncs always run one at a time at low
	// priority.
	BackgroundWork string `json:"backgroundWork"`
}

// Background work modes.
const (
	BackgroundGentle = "gentle"
	BackgroundNormal = "normal"
)

// Off-site copy modes.
const (
	OffsiteOff       = "off"
	OffsiteAutomatic = "automatic"
)

// DefaultSystem returns the factory System settings: keep 14, no update
// check and no releases address.
func DefaultSystem() System {
	return System{BackupKeep: 14, OffsiteMode: OffsiteOff, OffsiteKeep: 14, BackgroundWork: BackgroundGentle}
}

// Validate checks System settings.
func (s System) Validate() error {
	c := &checker{}
	if s.BackupKeep < 1 || s.BackupKeep > 90 {
		c.add("backupKeep", "Keep between 1 and 90 backups.")
	}
	if s.UpdateURL != "" {
		u, err := url.Parse(s.UpdateURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			c.add("updateUrl", "Use a full address starting with https://, or leave it empty.")
		}
	}
	switch s.OffsiteMode {
	case OffsiteOff, OffsiteAutomatic:
	default:
		c.add("offsiteMode", "Choose Off or Automatic.")
	}
	switch s.BackgroundWork {
	case BackgroundGentle, BackgroundNormal:
	default:
		c.add("backgroundWork", "Choose Gentle or Normal.")
	}
	if s.OffsiteKeep < 1 || s.OffsiteKeep > 90 {
		c.add("offsiteKeep", "Keep between 1 and 90 copies.")
	}
	if s.OffsiteMode == OffsiteAutomatic && s.OffsiteDir == "" {
		c.add("offsiteDir", "Enter the folder to copy backups to, for example /media/_backups/stayarrwhile.")
	}
	if s.OffsiteDir != "" && !strings.HasPrefix(filepath.ToSlash(s.OffsiteDir), "/") && !filepath.IsAbs(s.OffsiteDir) {
		c.add("offsiteDir", "Use a full path as StayArrwhile sees it, starting with /, for example /media/_backups/stayarrwhile.")
	}
	for _, part := range strings.Split(filepath.ToSlash(s.OffsiteDir), "/") {
		if strings.HasPrefix(part, ".") {
			c.add("offsiteDir", "Use a folder whose name doesn't start with a dot: NAS shares often hide or refuse those.")
			break
		}
	}
	if s.UpdateCheck && s.UpdateURL == "" {
		c.add("updateUrl", "Enter the releases address to check, or leave the update check off.")
	}
	return c.err()
}

// System returns the System settings (defaults filled in).
func (s *Store) System(ctx context.Context) (System, error) {
	v := DefaultSystem()
	err := s.load(ctx, KeySystem, &v)
	return v, err
}

// SaveSystem validates and stores v.
func (s *Store) SaveSystem(ctx context.Context, v System) error {
	v.UpdateURL = strings.TrimSpace(v.UpdateURL)
	v.OffsiteDir = strings.TrimRight(strings.TrimSpace(v.OffsiteDir), "/\\")
	if v.OffsiteMode == "" {
		v.OffsiteMode = OffsiteOff
	}
	if v.OffsiteKeep == 0 {
		v.OffsiteKeep = DefaultSystem().OffsiteKeep
	}
	if v.BackgroundWork == "" {
		v.BackgroundWork = BackgroundGentle
	}
	if err := v.Validate(); err != nil {
		return err
	}
	return s.save(ctx, nil, KeySystem, v)
}

// Gentle reports whether background work should go gently (the default,
// and what a read error falls back to).
func (s *Store) Gentle(ctx context.Context) bool {
	v, err := s.System(ctx)
	return err != nil || v.BackgroundWork != BackgroundNormal
}

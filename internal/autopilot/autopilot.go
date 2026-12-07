// Package autopilot keeps downloads moving and safe by itself (v0.4.0): it
// rescues stalled torrents (F8), heals held-up imports and subtitle
// refusals it knows the cause of (F13), and pauses torrents while the VPN
// is down (F15). One engine does all three: every step it takes or offers
// is written to its log with the reason (Activity shows it), and whatever
// it can't fix becomes a Needs you card that says what was tried.
//
// Every part has Off, Ask me (or Warn only) and Automatic, and the manual
// path stays: a person can still remove, retry or pause by hand.
package autopilot

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/acquire"
	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
)

// Modes. The VPN guard's are Off, Warn and Auto.
const (
	Off  = "off"
	Ask  = "ask"
	Warn = "warn"
	Auto = "auto"
)

// Areas of the log and of cards.
const (
	AreaStalled   = "stalled"
	AreaImports   = "imports"
	AreaSubtitles = "subtitles"
	AreaVPN       = "vpn"
	AreaLeftovers = "leftovers"
	AreaFallback  = "fallback" // Lower the bar (F16)
	AreaDisk      = "disk"     // Save disk space (F18)
	AreaSize      = "size"     // Sizes the indexer got wrong (#184)
	// AreaNotice is a one-time notice a migration leaves for the owner
	// (v0.4.5: the Upscaled and Interpolated formats, migration 00041): any
	// choice closes it.
	AreaNotice = "notice"
)

// Actions in the log.
const (
	ActRescued   = "rescued"   // removed with its data, blocklisted, searched again
	ActAsked     = "asked"     // a Needs you card asks the owner
	ActKept      = "kept"      // the owner said keep waiting
	ActGaveUp    = "gave_up"   // tried enough; a card says what was tried
	ActRecovered = "recovered" // it picked up by itself
	ActRetried   = "retried"   // a held-up import was tried again
	ActHealed    = "healed"    // a retried import went through
	ActPaused    = "paused"    // the VPN guard paused torrents
	ActResumed   = "resumed"   // the VPN guard resumed them
	ActWarned    = "warned"    // a warning only (Warn only, or a refusal)
	ActStopped   = "stopped"   // it stopped trying something that can't work
	ActResolved  = "resolved"  // a card was dealt with
	ActCleaned   = "cleaned"   // files left in a download folder were deleted
	ActLowered   = "lowered"   // a title takes its profile's fallback now (F16)
	ActRaised    = "raised"    // a title's fallback was turned off (F16)
	ActSaving    = "saving"    // a root folder prefers smaller releases or pauses upgrades (F18)
	ActEased     = "eased"     // a root folder has room again (F18)
)

// Outcomes in the log.
const (
	Done    = "done"
	Failed  = "failed"
	Waiting = "waiting"
)

// EventChanged tells Activity and Home that the log or the cards changed.
const EventChanged = "autopilot.changed"

// SettingsKey is where the settings live.
const SettingsKey = "autopilot"

// Settings is Settings · Autopilot.
type Settings struct {
	Stalled Stalled `json:"stalled"`
	Imports Imports `json:"imports"`
	VPN     VPN     `json:"vpn"`
	// Leftovers is "Left in the download folder" (item 124).
	Leftovers Leftovers `json:"leftovers"`
	// Fallback is "Lower the bar" (F16).
	Fallback Fallback `json:"fallback"`
	// Disk is "Save disk space" (F18).
	Disk Disk `json:"disk"`
	// Size is "Sizes the indexer got wrong" (#184, realsize.go).
	Size Size `json:"size"`
	// Fit is "Files that don't fit" their profile (fit.go).
	Fit FitSettings `json:"fit"`
}

// Fallback lowers the bar for a title that has waited its profile's
// fallback days with nothing the profile takes (F16). Ask me asks once per
// profile, naming the titles; Automatic turns the fallback on for each,
// writes it to the log and searches. The title page turns it on or off by
// hand whatever the mode.
type Fallback struct {
	Mode string `json:"mode"` // off | ask | auto
}

// Disk saves disk space as a root folder fills up (F18), before the
// free-space floor stops grabs there: below SmallerBelowGB free it prefers
// smaller releases, below UpgradesBelowGB it pauses upgrades (0: three and
// two times the floor). The storm warnings' disk forecast starts the first
// stage early. PauseUpgrades pauses upgrades everywhere, whatever the mode
// (the manual path).
type Disk struct {
	Mode            string `json:"mode"` // off | ask | auto
	SmallerBelowGB  int    `json:"smallerBelowGb"`
	UpgradesBelowGB int    `json:"upgradesBelowGb"`
	PauseUpgrades   bool   `json:"pauseUpgrades"`
}

// Leftovers looks for files and folders left in the download folders that
// no download in the client matches. Ask me lists them on Activity, with
// Remove and Remove all imported; Automatic also deletes the imported ones
// (the library has its own copy). Partial and unknown ones are never
// deleted automatically.
type Leftovers struct {
	Mode string `json:"mode"` // off | ask | auto
}

// Stalled is the stalled-download rescue (F8). A rule with 0 minutes (or
// a speed floor of 0) is off.
type Stalled struct {
	Mode string `json:"mode"` // off | ask | auto
	// NoSeedersMin: no seeders at all for this long.
	NoSeedersMin int `json:"noSeedersMin"`
	// MetadataMin: a magnet still fetching its metadata for this long.
	MetadataMin int `json:"metadataMin"`
	// SlowKBps and SlowMin: below the speed floor for this long.
	SlowKBps int `json:"slowKBps"`
	SlowMin  int `json:"slowMin"`
	// GraceMin: a new download's clocks start this long after the grab.
	GraceMin int `json:"graceMin"`
	// SkipPrivate leaves private trackers' torrents alone (they often
	// count ratio, and a removed torrent there can't be got back).
	SkipPrivate bool `json:"skipPrivate"`
	// MaxTries: rescues of one title in 30 days before it gives up and
	// asks.
	MaxTries int `json:"maxTries"`
}

// Imports is the self-healing of held-up imports (F13).
type Imports struct {
	Mode string `json:"mode"` // off | ask | auto
	// MaxTries: retries of one held-up import before it is left to the
	// owner, with what was tried.
	MaxTries int `json:"maxTries"`
}

// VPN is the VPN guard (F15).
type VPN struct {
	Mode string `json:"mode"` // off | warn | auto
	// Interface: a network interface StayArrwhile sees that must be up
	// (wg0, tun0), when the client shares StayArrwhile's network ("" = not
	// checked).
	Interface string `json:"interface"`
	// ClientInterface checks the interface the download client is bound
	// to (qBittorrent's Advanced · Network interface) is still there and
	// has an address. Nothing outside the box is asked.
	ClientInterface bool `json:"clientInterface"`
	// IPCheckURL is an address the owner typed that answers with the
	// public IP address as plain text (off when ""). It is the only outside
	// service the guard calls, and only when set. HomeIP is the address
	// without the VPN: seeing it means the VPN is down.
	IPCheckURL string `json:"ipCheckUrl"`
	HomeIP     string `json:"homeIp"`
	// CheckS is how often it looks, in seconds.
	CheckS int `json:"checkS"`
}

// Defaults are hands-off with limits (owner, 25 Nov: "the more hands off
// the better", with a manual option): the rescue and the healing are
// Automatic, private torrents are left alone and three tries is the most.
// The VPN guard is Off until the owner says how to tell.
func Defaults() Settings {
	return Settings{
		Stalled: Stalled{Mode: Auto, NoSeedersMin: 60, MetadataMin: 30, SlowKBps: 20, SlowMin: 120, GraceMin: 15, SkipPrivate: true, MaxTries: 3},
		Imports: Imports{Mode: Auto, MaxTries: 3},
		VPN:     VPN{Mode: Off, ClientInterface: true, CheckS: 30},
		// Only imported ones, whose every file is in the library, go.
		Leftovers: Leftovers{Mode: Auto},
		Fallback:  Fallback{Mode: Auto},
		Disk:      Disk{Mode: Auto},
		// The owner's own profile refuses what it stops.
		Size: Size{Mode: Auto},
		Fit:  FitSettings{Mode: Ask},
	}
}

// ValidationError is one field in plain words.
type ValidationError struct{ Field, Message string }

func (e *ValidationError) Error() string { return e.Field + ": " + e.Message }

// Validate checks the settings.
func (st Settings) Validate() error {
	in := func(v string, ok ...string) bool {
		for _, o := range ok {
			if v == o {
				return true
			}
		}
		return false
	}
	s := st.Stalled
	switch {
	case !in(s.Mode, Off, Ask, Auto):
		return &ValidationError{"stalled.mode", "Pick Off, Ask me or Automatic."}
	case s.NoSeedersMin < 0 || s.NoSeedersMin > 10080, s.MetadataMin < 0 || s.MetadataMin > 10080, s.SlowMin < 0 || s.SlowMin > 10080:
		return &ValidationError{"stalled.noSeedersMin", "Give each rule 0 (off) to 10,080 minutes (a week)."}
	case s.NoSeedersMin > 0 && s.NoSeedersMin < 5, s.MetadataMin > 0 && s.MetadataMin < 5, s.SlowMin > 0 && s.SlowMin < 5:
		return &ValidationError{"stalled.noSeedersMin", "Give each rule at least 5 minutes: torrents often take a few to find peers."}
	case s.SlowKBps < 0 || s.SlowKBps > 100000:
		return &ValidationError{"stalled.slowKBps", "Use a speed floor of 0 (off) to 100,000 KB/s."}
	case s.GraceMin < 0 || s.GraceMin > 1440:
		return &ValidationError{"stalled.graceMin", "Give new downloads 0 to 1,440 minutes of grace."}
	case s.MaxTries < 1 || s.MaxTries > 10:
		return &ValidationError{"stalled.maxTries", "Allow 1 to 10 rescues before it asks you."}
	}
	if !in(st.Imports.Mode, Off, Ask, Auto) {
		return &ValidationError{"imports.mode", "Pick Off, Ask me or Automatic."}
	}
	if st.Imports.MaxTries < 1 || st.Imports.MaxTries > 10 {
		return &ValidationError{"imports.maxTries", "Allow 1 to 10 tries before it asks you."}
	}
	if !in(st.Leftovers.Mode, Off, Ask, Auto) {
		return &ValidationError{"leftovers.mode", "Pick Off, Ask me or Automatic."}
	}
	if !in(st.Fit.Mode, Off, Ask) {
		return &ValidationError{"fit.mode", "Pick Off or Ask me: replacing files by itself comes in a later release."}
	}
	if !in(st.Fallback.Mode, Off, Ask, Auto) {
		return &ValidationError{"fallback.mode", "Pick Off, Ask me or Automatic."}
	}
	if !in(st.Size.Mode, Off, Ask, Auto) {
		return &ValidationError{"size.mode", "Pick Off, Ask me or Automatic."}
	}
	dk := st.Disk
	switch {
	case !in(dk.Mode, Off, Ask, Auto):
		return &ValidationError{"disk.mode", "Pick Off, Ask me or Automatic."}
	case dk.SmallerBelowGB < 0 || dk.SmallerBelowGB > 1000000:
		return &ValidationError{"disk.smallerBelowGb", "Use 0 (three times the floor) to 1,000,000 GB."}
	case dk.UpgradesBelowGB < 0 || dk.UpgradesBelowGB > 1000000:
		return &ValidationError{"disk.upgradesBelowGb", "Use 0 (twice the floor) to 1,000,000 GB."}
	case dk.SmallerBelowGB > 0 && dk.UpgradesBelowGB > 0 && dk.SmallerBelowGB < dk.UpgradesBelowGB:
		return &ValidationError{"disk.smallerBelowGb", "Start preferring smaller releases at more free space than the pause on upgrades: it's the first step."}
	}
	v := st.VPN
	switch {
	case !in(v.Mode, Off, Warn, Auto):
		return &ValidationError{"vpn.mode", "Pick Off, Warn only or Pause automatically."}
	case strings.ContainsAny(v.Interface, " /\\"):
		return &ValidationError{"vpn.interface", "Enter just the interface's name, e.g. wg0 or tun0."}
	case v.CheckS < 10 || v.CheckS > 3600:
		return &ValidationError{"vpn.checkS", "Look every 10 to 3,600 seconds."}
	}
	if v.IPCheckURL != "" {
		if !strings.HasPrefix(v.IPCheckURL, "http://") && !strings.HasPrefix(v.IPCheckURL, "https://") {
			return &ValidationError{"vpn.ipCheckUrl", "Use the full address, starting http:// or https://."}
		}
		if strings.TrimSpace(v.HomeIP) == "" {
			return &ValidationError{"vpn.homeIp", "Enter your home address without the VPN, so a match means the VPN is down."}
		}
	}
	if v.Mode != Off && v.Interface == "" && !v.ClientInterface && v.IPCheckURL == "" {
		return &ValidationError{"vpn.interface", "Choose at least one way to tell the VPN is up: an interface, the client's interface or an address check."}
	}
	return nil
}

// Service is the autopilot.
type Service struct {
	DB        *db.DB
	Settings  *settings.Store
	Clock     clock.Clock
	Bus       *events.Bus
	Log       *slog.Logger
	Downloads *downloads.Service
	// ItemTitle names a library item for cards ("Northlight (2024)"); nil
	// uses the release name.
	ItemTitle func(ctx context.Context, kind string, id int64) string
	// Retry puts a held-up import back in the import queue, as Try again
	// does (F13).
	Retry func(ctx context.Context, downloadID int64) error
	// ResumeSubtitles puts subtitle searches stopped after repeated
	// refusals back on the schedule (item 68), returning how many.
	ResumeSubtitles func(ctx context.Context) (int64, error)
	// HTTP calls the owner's address check (the VPN guard); nil makes one.
	HTTP *http.Client
	// Interfaces lists the network interfaces StayArrwhile sees, with
	// whether each is up and has an address (tests replace it).
	Interfaces func() ([]NetInterface, error)
	// Profiles and Search serve Lower the bar (F16): the titles that have
	// waited, their fallback, and a search for one (kind film, series or
	// album).
	Profiles *library.Profiles
	Search   func(ctx context.Context, kind string, id int64) error
	// FreeSpace serves Save disk space (F18): free bytes at a path.
	FreeSpace func(path string) (int64, error)
	// RealSize judges a download's release again at the size its client
	// reports (acquire.Service.AtRealSize; nil: sizes aren't judged again).
	RealSize func(ctx context.Context, d dbgen.Download, size int64) (acquire.RealSize, bool, error)
	// KeepRealSize records the owner's "Keep downloading" with a download's
	// release (acquire.Service.KeepAtRealSize; nil: not recorded).
	KeepRealSize func(ctx context.Context, d dbgen.Download) (decision.Decision, bool, error)

	// Tick is how often Run looks (15 s; tests shorten it).
	Tick time.Duration

	mu      sync.Mutex
	vpn     VPNStatus
	vpnLast time.Time
	// leftNext is when the leftovers are looked at next (Automatic).
	leftNext time.Time
	// fallbackNext and diskNext: when Lower the bar and Save disk space look
	// next.
	fallbackNext, diskNext, fitNext time.Time
}

// Load returns the settings, defaults filled in.
func (s *Service) Load(ctx context.Context) Settings {
	st := Defaults()
	if s.Settings != nil {
		if err := s.Settings.LoadJSON(ctx, SettingsKey, &st); err != nil {
			s.Log.Warn("read the autopilot settings; using the defaults", "err", err)
			return Defaults()
		}
	}
	return st
}

// Save checks and stores the settings.
func (s *Service) Save(ctx context.Context, st Settings) (Settings, error) {
	st.VPN.Interface = strings.TrimSpace(st.VPN.Interface)
	st.VPN.IPCheckURL = strings.TrimRight(strings.TrimSpace(st.VPN.IPCheckURL), "/")
	st.VPN.HomeIP = strings.TrimSpace(st.VPN.HomeIP)
	if st.Leftovers.Mode == "" {
		st.Leftovers = s.Load(ctx).Leftovers // a save from before v0.4.3
	}
	if st.Fallback.Mode == "" {
		st.Fallback = s.Load(ctx).Fallback
	}
	if st.Fit.Mode == "" {
		st.Fit = s.Load(ctx).Fit
	}
	if st.Disk.Mode == "" {
		st.Disk = s.Load(ctx).Disk
	}
	if st.Size.Mode == "" {
		st.Size = s.Load(ctx).Size // a save from before v0.4.5
	}
	if err := st.Validate(); err != nil {
		return st, err
	}
	if s.Settings == nil {
		return st, errors.New("settings aren't available")
	}
	if err := s.Settings.SaveJSON(ctx, SettingsKey, st); err != nil {
		return st, err
	}
	s.Log.Info("autopilot settings saved", "stalled", st.Stalled.Mode, "imports", st.Imports.Mode, "vpn", st.VPN.Mode)
	s.changed()
	return st, nil
}

func (s *Service) changed() {
	if s.Bus != nil {
		s.Bus.Publish(EventChanged, events.Admins, map[string]any{})
	}
}

// Entry is one line of the log.
type Entry struct {
	ID         int64  `json:"id"`
	At         int64  `json:"at"`
	Area       string `json:"area"`
	ItemKind   string `json:"itemKind"`
	ItemID     int64  `json:"itemId"`
	DownloadID *int64 `json:"downloadId,omitempty"`
	Title      string `json:"title"`
	Action     string `json:"action"`
	Outcome    string `json:"outcome"`
	Reason     string `json:"reason"`
	Detail     string `json:"detail"`
}

func entryOf(r dbgen.AutopilotLog) Entry {
	return Entry{ID: r.ID, At: r.At, Area: r.Area, ItemKind: r.ItemKind, ItemID: r.ItemID, DownloadID: r.DownloadID, Title: r.Title,
		Action: r.Action, Outcome: r.Outcome, Reason: r.Reason, Detail: r.Detail}
}

// Entries lists the log, newest first ("" area = all).
func (s *Service) Entries(ctx context.Context, area string, limit int) ([]Entry, error) {
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	rows, err := s.DB.Q.ListAutopilotLog(ctx, dbgen.ListAutopilotLogParams{Area: area, Lim: int64(limit)})
	if err != nil {
		return nil, fmt.Errorf("read the autopilot log: %w", err)
	}
	out := make([]Entry, 0, len(rows))
	for _, r := range rows {
		out = append(out, entryOf(r))
	}
	return out, nil
}

// note writes a step to the log and the server log.
func (s *Service) note(ctx context.Context, e Entry) {
	if e.Outcome == "" {
		e.Outcome = Done
	}
	if _, err := s.DB.Q.AddAutopilotLog(ctx, dbgen.AddAutopilotLogParams{
		At: s.Clock.Now().UnixMilli(), Area: e.Area, ItemKind: e.ItemKind, ItemID: e.ItemID, DownloadID: e.DownloadID,
		Title: e.Title, Action: e.Action, Outcome: e.Outcome, Reason: e.Reason, Detail: e.Detail,
	}); err != nil {
		s.Log.Warn("write the autopilot log", "err", err)
	}
	s.Log.Info("autopilot "+e.Action, "area", e.Area, "item_kind", e.ItemKind, "item_id", e.ItemID, "title", e.Title,
		"outcome", e.Outcome, "reason", e.Reason)
	s.changed()
}

// Choice is a button on a card.
type Choice struct {
	Action  string `json:"action"`
	Label   string `json:"label"`
	Primary bool   `json:"primary,omitempty"`
}

// Card is a Needs you card the autopilot raised: what is wrong, what was
// tried and the next step.
type Card struct {
	ID         int64  `json:"id"`
	Key        string `json:"key"`
	Area       string `json:"area"`
	ItemKind   string `json:"itemKind"`
	ItemID     int64  `json:"itemId"`
	DownloadID *int64 `json:"downloadId,omitempty"`
	Title      string `json:"title"`
	Detail     string `json:"detail"`
	NextStep   string `json:"nextStep"`
	Href       string `json:"href"`
	// PosterPath is the title's poster (the API fills it in).
	PosterPath string   `json:"posterPath,omitempty"`
	Tried      []string `json:"tried"`
	Choices    []Choice `json:"choices"`
	CreatedAt  int64    `json:"createdAt"`
	UpdatedAt  int64    `json:"updatedAt"`
}

func cardOf(r dbgen.AutopilotCard) Card {
	c := Card{ID: r.ID, Key: r.CardKey, Area: r.Area, ItemKind: r.ItemKind, ItemID: r.ItemID, DownloadID: r.DownloadID,
		Title: r.Title, Detail: r.Detail, NextStep: r.NextStep, Href: r.Href, Tried: []string{}, Choices: []Choice{},
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
	_ = json.Unmarshal([]byte(r.TriedJson), &c.Tried)
	_ = json.Unmarshal([]byte(r.ChoicesJson), &c.Choices)
	return c
}

// Cards lists the open cards, oldest first.
func (s *Service) Cards(ctx context.Context) ([]Card, error) {
	rows, err := s.DB.Q.ListAutopilotCards(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the autopilot's cards: %w", err)
	}
	out := make([]Card, 0, len(rows))
	for _, r := range rows {
		out = append(out, cardOf(r))
	}
	return out, nil
}

// raise opens a card, or brings an open one with the same key up to date.
func (s *Service) raise(ctx context.Context, c Card) {
	if c.Tried == nil {
		c.Tried = []string{}
	}
	if c.Choices == nil {
		c.Choices = []Choice{}
	}
	tried, _ := json.Marshal(c.Tried)
	choices, _ := json.Marshal(c.Choices)
	if _, err := s.DB.Q.UpsertAutopilotCard(ctx, dbgen.UpsertAutopilotCardParams{
		CardKey: c.Key, Area: c.Area, ItemKind: c.ItemKind, ItemID: c.ItemID, DownloadID: c.DownloadID, Title: c.Title,
		Detail: c.Detail, NextStep: c.NextStep, Href: c.Href, TriedJson: string(tried), ChoicesJson: string(choices),
		Now: s.Clock.Now().UnixMilli(),
	}); err != nil {
		s.Log.Warn("raise an autopilot card", "key", c.Key, "err", err)
		return
	}
	s.changed()
}

// drop closes the card with key (if open); it reports whether one was.
func (s *Service) drop(ctx context.Context, key string) bool {
	n, err := s.DB.Q.DeleteAutopilotCardByKey(ctx, key)
	if err != nil {
		s.Log.Warn("close an autopilot card", "key", key, "err", err)
		return false
	}
	if n > 0 {
		s.changed()
	}
	return n > 0
}

// ErrUnknownChoice is a button the card doesn't have.
var ErrUnknownChoice = errors.New("that card doesn't offer this")

// ErrNoCard is a card that is gone (dealt with already).
var ErrNoCard = errors.New("this card was dealt with already")

// Resolve acts on a card's button.
func (s *Service) Resolve(ctx context.Context, id int64, action string) error {
	r, err := s.DB.Q.GetAutopilotCard(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNoCard
	}
	if err != nil {
		return fmt.Errorf("read the card: %w", err)
	}
	c := cardOf(r)
	ok := false
	for _, ch := range c.Choices {
		ok = ok || ch.Action == action
	}
	if !ok {
		return ErrUnknownChoice
	}
	if strings.HasPrefix(c.Key, unremovedPrefix) {
		return s.resolveUnremoved(ctx, c, action)
	}
	switch c.Area {
	case AreaStalled:
		err = s.resolveStalled(ctx, c, action)
	case AreaImports:
		s.resolveImport(ctx, c, action)
	case AreaSubtitles:
		err = s.resolveSubtitles(ctx, c, action)
	case AreaVPN:
		s.resolveVPN(ctx, c, action)
	case AreaLeftovers, AreaNotice:
		s.drop(ctx, c.Key)
	case AreaFallback:
		err = s.resolveFallback(ctx, c, action)
	case AreaFit:
		err = s.resolveFit(ctx, c, action)
	case AreaDisk:
		err = s.resolveDisk(ctx, c, action)
	case AreaSize:
		err = s.resolveSize(ctx, c, action)
	default:
		err = ErrUnknownChoice
	}
	if err != nil {
		return err
	}
	return nil
}

// titleOf names a download's item for people.
func (s *Service) titleOf(ctx context.Context, d dbgen.Download) string {
	if s.ItemTitle != nil {
		if t := s.ItemTitle(ctx, d.ItemKind, d.ItemID); t != "" {
			return t
		}
	}
	return d.Title
}

// Prune drops log lines older than keep (the housekeeping job).
func (s *Service) Prune(ctx context.Context, keep time.Duration) (int64, error) {
	return s.DB.Q.PruneAutopilotLog(ctx, s.Clock.Now().Add(-keep).UnixMilli())
}

// minutes says a duration the way the cards do: "40 min", "1 h 5 min".
func minutes(d time.Duration) string {
	m := int(d.Round(time.Minute) / time.Minute)
	if m < 1 {
		return "under a minute"
	}
	if m < 60 {
		return fmt.Sprintf("%d min", m)
	}
	if m%60 == 0 {
		return fmt.Sprintf("%d h", m/60)
	}
	return fmt.Sprintf("%d h %d min", m/60, m%60)
}

func idp(v int64) *int64 { return &v }

// Run does the autopilot's timed work until ctx ends: the held-up imports
// due another try, the VPN guard's look (every VPN.CheckS) and the cards
// about downloads that have gone.
func (s *Service) Run(ctx context.Context) {
	every := s.Tick
	if every <= 0 {
		every = 15 * time.Second
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		s.HealDue(ctx)
		s.vpnTick(ctx)
		// Cards about downloads that left the queue (the poll stops when
		// nothing is in it).
		s.tidyStalled(ctx)
		s.tidySize(ctx)
		s.tidyUnremoved(ctx)
		s.leftoversTick(ctx)
		s.fallbackTick(ctx)
		s.diskTick(ctx)
		s.fitTick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

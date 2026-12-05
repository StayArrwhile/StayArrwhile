// Package fixtures loads the design fixture data (testdata/fixtures) into a
// development database so screens can be compared with the reference
// mockups like for like. Only tables that exist in the current phase are
// seeded; the rest of the file is used by web stories.
package fixtures

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/stayarrwhile/stayarrwhile/internal/auth"
	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
)

// File is the subset of fixtures.json the seeder uses.
type File struct {
	Users []struct {
		Username    string `json:"username"`
		DisplayName string `json:"displayName"`
		Email       string `json:"email"`
		Role        string `json:"role"`
		AuthSource  string `json:"authSource"`
	} `json:"users"`
	RootFolders []struct {
		Kind string `json:"kind"`
		Path string `json:"path"`
	} `json:"rootFolders"`
	MediaManagement settings.MediaManagement `json:"mediaManagement"`
	General         settings.General         `json:"general"`
}

// Load reads a fixture file.
func Load(path string) (File, error) {
	// Defaults first, so fields the fixture file doesn't mention keep them.
	f := File{MediaManagement: settings.DefaultMediaManagement(), General: settings.DefaultGeneral()}
	b, err := os.ReadFile(path) //nolint:gosec // dev-only fixture path from the command line
	if err != nil {
		return f, fmt.Errorf("read fixtures: %w", err)
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return f, fmt.Errorf("parse fixtures: %w", err)
	}
	return f, nil
}

// Deps are the services the seeder writes through.
type Deps struct {
	DB       *db.DB
	Auth     *auth.Service
	Settings *settings.Store
	Clock    clock.Clock
}

// Seed loads f. It is idempotent: existing users and settings are kept.
// The owner is only created when ownerPassword is given and no owner exists.
func Seed(ctx context.Context, d Deps, f File, ownerPassword string) (string, error) {
	var report []string
	now := d.Clock.Now().UnixMilli()

	for _, u := range f.Users {
		_, err := d.DB.Q.GetUserByUsername(ctx, u.Username)
		if err == nil {
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return "", fmt.Errorf("check user %s: %w", u.Username, err)
		}
		if u.Role == auth.RoleOwner {
			if ownerPassword == "" {
				report = append(report, "owner not created (set SEED_OWNER_PASSWORD, or use the setup wizard)")
				continue
			}
			if _, err := d.Auth.CreateOwner(ctx, auth.NewOwner{DisplayName: u.DisplayName, Username: u.Username, Email: u.Email, Password: ownerPassword}); err != nil {
				if errors.Is(err, auth.ErrOwnerExists) {
					continue
				}
				return "", fmt.Errorf("create owner: %w", err)
			}
			if _, err := d.Settings.MarkSetupStep(ctx, 1); err != nil {
				return "", err
			}
			report = append(report, "owner "+u.Username)
			continue
		}
		// Household members sign in through Jellyfin/Plex (phase 6), so they
		// get no local password.
		if _, err := d.DB.Q.CreateUser(ctx, dbgen.CreateUserParams{
			Username: u.Username, DisplayName: u.DisplayName, Email: u.Email, Role: u.Role, AuthSource: u.AuthSource, Now: now,
		}); err != nil {
			return "", fmt.Errorf("create user %s: %w", u.Username, err)
		}
		report = append(report, "user "+u.Username)
	}

	existing, err := d.DB.Q.ListRootFolders(ctx)
	if err != nil {
		return "", fmt.Errorf("list root folders: %w", err)
	}
	if len(existing) == 0 {
		for _, rf := range f.RootFolders {
			if _, err := d.DB.Q.CreateRootFolder(ctx, dbgen.CreateRootFolderParams{Path: rf.Path, Kind: rf.Kind, Now: now}); err != nil {
				return "", fmt.Errorf("create root folder %s: %w", rf.Path, err)
			}
		}
		report = append(report, fmt.Sprintf("%d root folders", len(f.RootFolders)))
	}

	if _, err := d.DB.Q.GetSetting(ctx, settings.KeyMediaManagement); errors.Is(err, sql.ErrNoRows) {
		if err := d.Settings.SaveMediaManagement(ctx, nil, f.MediaManagement); err != nil {
			return "", fmt.Errorf("media settings: %w", err)
		}
		report = append(report, "naming")
	}
	if _, err := d.DB.Q.GetSetting(ctx, settings.KeyGeneral); errors.Is(err, sql.ErrNoRows) {
		if err := d.Settings.SaveGeneral(ctx, f.General); err != nil {
			return "", fmt.Errorf("general settings: %w", err)
		}
		report = append(report, "general settings")
	}
	if len(report) == 0 {
		return "seed: nothing to do (already seeded)", nil
	}
	return "seeded: " + strings.Join(report, ", "), nil
}

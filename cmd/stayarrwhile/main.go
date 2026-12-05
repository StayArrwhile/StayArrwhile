// Command stayarrwhile runs StayArrwhile: one process serving the API, the
// web app, the job runner and the scheduler.
//
//	stayarrwhile                 serve (default)
//	stayarrwhile healthcheck     exit 0 if the local server answers (Docker HEALTHCHECK)
//	stayarrwhile seed [flags]    load design fixtures into the database (development)
//	stayarrwhile fakes [flags]   serve fake TMDB, indexers, clients and OpenSubtitles (development, e2e)
//	stayarrwhile check-tools     run ffprobe and the subtitle sync tool on generated media (Docker smoke)
//	stayarrwhile music-dryrun    read a music folder and report how its albums would match (writes nothing there)
//	stayarrwhile soak [flags]    drive a fresh install against the fakes for days and sample it (phase 9 soak)
//	stayarrwhile soak-report     judge a soak's samples
//	stayarrwhile reset-owner     give the owner a new password, from the box itself (v0.4.1)
//	stayarrwhile version
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // TZ works in minimal images

	"github.com/stayarrwhile/stayarrwhile/internal/app"
	"github.com/stayarrwhile/stayarrwhile/internal/config"
	"github.com/stayarrwhile/stayarrwhile/internal/fixtures"
	"github.com/stayarrwhile/stayarrwhile/internal/subtitles"
	"github.com/stayarrwhile/stayarrwhile/internal/webui"
)

// Set by -ldflags at build time.
var (
	version = "dev"
	commit  = "none"
)

func main() {
	fakeTool() // exits when run as the dev fake ffprobe or alass
	cmd := "serve"
	args := os.Args[1:]
	if len(args) > 0 && args[0] != "" && args[0][0] != '-' {
		cmd, args = args[0], args[1:]
	}
	var err error
	switch cmd {
	case "serve":
		err = serve()
	case "healthcheck":
		err = healthcheck()
	case "seed":
		err = seed(args)
	case "fakes":
		err = fakes(args)
	case "check-tools":
		err = checkTools()
	case "music-dryrun":
		err = musicDryRun(args)
	case "soak":
		err = soak(args)
	case "soak-report":
		err = soakReport(args)
	case "reset-owner":
		err = resetOwner(args)
	case "version":
		fmt.Printf("stayarrwhile %s (%s)\n", version, commit)
	default:
		err = fmt.Errorf("unknown command %q (use serve, healthcheck, seed, fakes, check-tools, music-dryrun, soak, soak-report, reset-owner or version)", cmd)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "stayarrwhile:", err)
		os.Exit(1)
	}
}

func build(ctx context.Context) (*app.App, error) {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return nil, fmt.Errorf("configuration: %w", err)
	}
	config.ApplyTimeZone(cfg)
	return app.Build(ctx, cfg, app.Options{Version: version, Commit: commit, Web: webui.FS()})
}

// serve runs until a signal arrives. A restart (after a restore, or from
// the System screen) stops every service, closes the database and builds
// the app again in this process, so it works the same in Docker and
// elsewhere.
func serve() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	for {
		a, err := build(ctx)
		if err != nil {
			return err
		}
		err = a.Serve(ctx)
		a.Close()
		if !errors.Is(err, app.ErrRestart) || ctx.Err() != nil {
			return err
		}
	}
}

func healthcheck() error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d%s/api/v1/health", cfg.Port, cfg.URLBase), nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("health returned %s", resp.Status)
	}
	return nil
}

func seed(args []string) error {
	fset := flag.NewFlagSet("seed", flag.ContinueOnError)
	path := fset.String("fixtures", "testdata/fixtures/fixtures.json", "fixture file")
	ownerPass := fset.String("owner-password", os.Getenv("SEED_OWNER_PASSWORD"),
		"create the owner H with this password if no owner exists (or set SEED_OWNER_PASSWORD)")
	demo := fset.Int("demo-films", 0, "also insert this many invented films (Films grid performance checks)")
	if err := fset.Parse(args); err != nil {
		return err
	}
	ctx := context.Background()
	a, err := build(ctx)
	if err != nil {
		return err
	}
	defer a.Close()
	f, err := fixtures.Load(*path)
	if err != nil {
		return err
	}
	rep, err := fixtures.Seed(ctx, fixtures.Deps{DB: a.DB, Auth: a.Auth, Settings: a.Settings, Clock: a.Clock}, f, *ownerPass)
	if err != nil {
		return err
	}
	fmt.Println(rep)
	if *demo > 0 {
		if err := fixtures.DemoFilms(ctx, a.DB, *demo, a.Clock.Now().UnixMilli()); err != nil {
			return err
		}
		fmt.Printf("inserted %d demo films\n", *demo)
	}
	return nil
}

// checkTools proves ffprobe and alass work here: it syncs a generated test
// subtitle against generated audio (no library file is touched) and prints
// the result as JSON.
func checkTools() error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	res := subtitles.SelfCheck(ctx, subtitles.FFprobe{Path: os.Getenv("STAYARR_FFPROBE")}, subtitles.Alass{Path: os.Getenv("STAYARR_ALASS")})
	b, _ := json.MarshalIndent(res, "", "  ")
	fmt.Println(string(b))
	if !res.OK {
		return fmt.Errorf("%w: %s", subtitles.ErrSelfCheck, res.Problem)
	}
	return nil
}

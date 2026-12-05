package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/migrate/migratetest"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// fakes serves fake TMDB, Newznab/Torznab indexers, qBittorrent and SABnzbd
// on fixed loopback ports, for development and the Playwright e2e suite
// (MusicBrainz and the Cover Art Archive on 7727 and 7728),
// plus the importer's fixture *arr stack (Radarr, Sonarr, Lidarr, Prowlarr,
// Bazarr and Seerr from testdata/migrate) on ports 7710–7715.
// Nothing here talks to a real service.
func fakes(args []string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return runFakes(ctx, args, os.Stdout)
}

// runFakes serves the fakes until ctx ends, and writes their addresses to
// out once every one is up.
//
// TMDB on 7701 starts last: e2e's global setup (web/e2e/global-setup.ts)
// counts a lane's fakes up once 7701 answers, so by then the fixture files
// and fake tools are written and every other fake listens. Before v0.4.4
// 7701 came first, and with the build PC busy the setup spec reached
// Jellyfin on 7720 while the 1,662 fixture files were still being written.
func runFakes(ctx context.Context, args []string, out io.Writer) error {
	fset := flag.NewFlagSet("fakes", flag.ContinueOnError)
	dir := fset.String("downloads", ".dev/media/downloads", "folder the fake clients write finished downloads into")
	host := fset.String("host", "127.0.0.1", "address to listen on")
	step := fset.Float64("step", 0.05, "download progress per client poll (0–1); e2e uses 0.5")
	arrDir := fset.String("arr-fixtures", "testdata/migrate", "the importer's contract fixtures")
	arrDisk := fset.String("arr-disk", "", "create the fixture library's files here (the /media of the fake *arr apps)")
	arrSkip := fset.String("arr-skip", "", "fake *arr apps to leave out, comma-separated (e.g. lidarr,bazarr)")
	tools := fset.String("tools", "", "install fake ffprobe, ffmpeg and alass here (run the server with STAYARR_FAKE_TOOLS=1 and STAYARR_FFPROBE / STAYARR_FFMPEG / STAYARR_ALASS pointing at them)")
	now := fset.String("now", "", "date releases from this instant (RFC 3339), moving with the wall clock; matches STAYARR_FAKE_NOW")
	if err := fset.Parse(args); err != nil {
		return err
	}
	abs, err := filepath.Abs(*dir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(abs, 0o750); err != nil {
		return err
	}
	at := func(port int) string { return fmt.Sprintf("%s:%d", *host, port) }
	// A loopback address (127.0.0.1, or a parallel e2e lane's 127.0.0.2 …)
	// serves a server on this machine; any other (0.0.0.0) serves one in
	// Docker, which reaches the fakes as host.docker.internal.
	forDocker := !isLoopback(*host)
	releases := []testfakes.Release{
		{Title: "Northlight.2024.2160p.UHD.BluRay.REMUX.HDR.HEVC.TrueHD.Atmos.7.1-FraMeSToR", Size: 58 << 30, Age: 30 * time.Hour, Seeders: 40, TMDbID: 812001},
		{Title: "Northlight.2024.2160p.WEB-DL.DDP5.1.Atmos.DV.HDR.H.265-FLUX", Size: 18 << 30, Age: 72 * time.Hour, Seeders: 212, TMDbID: 812001},
		{Title: "Northlight.2024.1080p.BluRay.x264-SPARKS", Size: 12 << 30, Age: 720 * time.Hour, Seeders: 310, TMDbID: 812001},
		{Title: "Northlight.2024.GERMAN.2160p.WEB.H265-NEBEL", Size: 16 << 30, Age: 96 * time.Hour, Seeders: 22, TMDbID: 812001},
		{Title: "Northlight.2024.2160p.WEB-DL.HC.KORSUB.H265-xRIP", Size: 9 << 30, Age: 120 * time.Hour, Seeders: 41, TMDbID: 812001},
		{Title: "Northlight.2024.720p.WEBRip.x264-SKIFF", Size: 2 << 30, Age: 984 * time.Hour, Seeders: 3, TMDbID: 812001},
		{Title: "Glass.Harbour.2025.1080p.BluRay.x264-FLUX", Size: 11 << 30, Age: 50 * time.Hour, Seeders: 90, TMDbID: 812002},
		{Title: "Kestrel.2024.2160p.BluRay.REMUX.HEVC.DTS-HD.MA.7.1-FGT", Size: 58 << 30, Age: 200 * time.Hour, Seeders: 30, TMDbID: 812003},
		{Title: "Wren.2025.1080p.WEB-DL.DDP5.1.H.264-NTb", Size: 6 << 30, Age: 80 * time.Hour, Seeders: 15, TMDbID: 812007,
			Files: []testfakes.TorrentFile{{Path: "Sample/wren.sample.mkv", Size: 48 << 20}}},
		// v0.3.3: Tinplate Coble's only release is a sample too, so its import is
		// always held up (testfakes.HeldUpID; e2e/v033-home.spec.ts).
		{Title: "Tinplate.Coble.2024.1080p.WEB-DL.DDP5.1.H.264-QUAY", Size: 4 << 30, Age: 40 * time.Hour, Seeders: 60, TMDbID: testfakes.HeldUpID,
			Files: []testfakes.TorrentFile{{Path: "Sample/tinplate.coble.sample.mkv", Size: 40 << 20}}},
		// v0.4.5: Cormorant Tally's one release imports, and the leftovers'
		// browser test then has the client forget it, leaving its folder
		// (testfakes.LeftoverID; e2e/v045-leftovers.spec.ts).
		{Title: "Cormorant.Tally.2025.1080p.WEB-DL.DDP5.1.H.264-QUAY", Size: 3 << 30, Age: 30 * time.Hour, Seeders: 70, TMDbID: testfakes.LeftoverID,
			Files: []testfakes.TorrentFile{{Path: "Cormorant.Tally.2025.1080p.WEB-DL.DDP5.1.H.264-QUAY.mkv", Size: 2 << 30}}},
		// Series (phase 4): the fixture forecast's episodes and packs.
		{Title: "Undertow.S02E04.Harbour.Lights.1080p.WEB-DL.DDP5.1.H.264-NTb", Size: 2300 << 20, Age: 7 * 24 * time.Hour, Seeders: 140, TVDbID: 401001},
		{Title: "Undertow.S02E04.720p.HDTV.x264-FGT", Size: 900 << 20, Age: 7 * 24 * time.Hour, Seeders: 30},
		{Title: "Undertow.S01.1080p.BluRay.x264-GROUP", Size: 6 * 3700 << 20, Age: 300 * 24 * time.Hour, Seeders: 50, Files: undertowPack()},
		{Title: "Paper.Planets.S01E06-E08.720p.HDTV.x264-FGT", Size: 2100 << 20, Age: 2 * time.Hour, Seeders: 60},
		{Title: "The.Evening.Tide.2026.11.19.Gale.Warning.1080p.WEB.h264-GRP", Size: 1200 << 20, Age: 20 * time.Hour, Seeders: 30},
		{Title: "[SubsPlease] Kite Runner Hana - 19 (1080p) [ABCD1234].mkv", Size: 1400 << 20, Age: 10 * 24 * time.Hour, Seeders: 300},
	}
	// Music (phase 8): albums in audio categories, with synthetic FLAC files.
	releases = append(releases, testfakes.AlbumReleases()...)
	// The files first: they are the slow part.
	if *arrDisk != "" {
		stack := map[string]string{}
		for k, v := range migratetest.Primary {
			stack[k] = v
		}
		n, err := migratetest.MakeDiskFrom(*arrDir, *arrDisk, stack)
		if err != nil {
			return fmt.Errorf("fixture disk: %w", err)
		}
		fmt.Fprintf(os.Stderr, "wrote %d fixture files under %s\n", n, *arrDisk)
	}
	if *tools != "" {
		if err := installFakeTools(*tools); err != nil {
			return err
		}
	}
	img := testfakes.Images(at(7702))
	tor := testfakes.NewIndexer(true, "fake-torznab-key", releases, at(7703))
	nzb := testfakes.NewIndexer(false, "fake-newznab-key", releases[:3], at(7704))
	if *now != "" {
		start, err := time.Parse(time.RFC3339, *now)
		if err != nil {
			return fmt.Errorf("--now: %w", err)
		}
		delta := time.Until(start)
		clock := func() time.Time { return time.Now().Add(delta) }
		tor.Now, nzb.Now = clock, clock
	}
	// Phase 5: the indexer manager's reference scene (D2Indexers). Gull is a
	// second Newznab indexer; Lighthouse sits behind a browser challenge
	// that the fake FlareSolverr solves; Breakwater answers searches with
	// 429 until 14:20 on the fixture clock; Pier is a Cardigann site that
	// signs in with a cookie (testdata/cardigann/definitions/pier.yml).
	clock := time.Now
	if *now != "" {
		start, _ := time.Parse(time.RFC3339, *now)
		delta := time.Until(start)
		clock = func() time.Time { return time.Now().Add(delta) }
	}
	gull := testfakes.NewIndexer(false, "fake-gull-key", releases[6:9], at(7718))
	gull.Now = clock
	lhIndexer := testfakes.NewIndexer(true, "fake-lighthouse-key", releases, "127.0.0.1:0")
	lhIndexer.Now = clock
	challenge := &testfakes.Challenge{Next: lhIndexer.Handler(), Clearance: "cf-clearance-fake", UserAgent: "Mozilla/5.0 (FakeBrowser) FlareSolverr"}
	lighthouse, err := listenFake(ctx, at(7708), challenge)
	if err != nil {
		return err
	}
	defer func() { _ = lighthouse.Close() }()
	flare := testfakes.NewFlareSolverr(at(7707))
	flare.Delay = 1400 * time.Millisecond
	flare.Protect("http://"+at(7708), challenge)
	if forDocker {
		// Servers in Docker reach the fakes by another name: protect that too.
		flare.Protect("http://host.docker.internal:7708", challenge)
	}
	breakwater := testfakes.NewIndexer(true, "fake-breakwater-key", releases[:6], at(7709))
	breakwater.Now = clock
	breakwater.FailSearchWith = http.StatusTooManyRequests
	breakwater.RetryAfter = func() time.Duration {
		// Until 14:20 on the fixture day (half a minute to spare for clock skew).
		return time.Date(2026, 11, 20, 14, 20, 30, 0, time.UTC).Sub(clock())
	}
	defer func() {
		for _, c := range []interface{ Close() }{gull, lhIndexer, flare, breakwater} {
			c.Close()
		}
	}()
	pier, err := listenFake(ctx, at(7717), pierSite(*arrDir))
	if err != nil {
		return err
	}
	defer func() { _ = pier.Close() }()

	qbit := testfakes.NewQBit("admin", "fake-qbit-pass", abs, at(7705))
	qbit.Step = *step
	qbit.Content = tor.ContentFor
	// Phase 8: MusicBrainz on 7727 (one request a second, or 503) and the
	// Cover Art Archive on 7728, with the invented catalogue.
	mb := testfakes.NewMusicBrainz(at(7727))
	caa := testfakes.NewCoverArt(at(7728))
	defer func() {
		mb.Close()
		caa.Close()
	}()
	sab := testfakes.NewSAB("fake-sab-key", filepath.Join(abs, "complete"), at(7706))
	sab.Step = *step * 2
	defer func() {
		for _, c := range []interface{ Close() }{img, tor, nzb, qbit, sab} {
			c.Close()
		}
	}()
	arr := map[string]map[string]string{}
	for i, kind := range []string{"radarr", "sonarr", "lidarr", "prowlarr", "bazarr", "seerr"} {
		if strings.Contains(","+*arrSkip+",", ","+kind+",") {
			continue
		}
		addr := at(7710 + i)
		srv, err := listenFake(ctx, addr, migratetest.Handler(kind, filepath.Join(*arrDir, migratetest.Primary[kind]), migratetest.Key(kind), nil))
		if err != nil {
			return err
		}
		defer func() { _ = srv.Close() }()
		arr[kind] = map[string]string{"url": "http://" + addr, "apiKey": migratetest.Key(kind)}
	}
	// Phase 6: Jellyfin on 7720, plex.tv (and its approval page and
	// watchlist) on 7721 with a Plex Media Server on 7722, SMTP with
	// STARTTLS on 7725, and Discord / ntfy / webhook receivers on 7726.
	jf := testfakes.NewJellyfin("fake-jellyfin-key-0000000000000000", at(7720))
	plexFake := testfakes.NewPlex(at(7721), at(7722))
	if forDocker {
		plexFake.ConnectionHost = "host.docker.internal"
	}
	// A title on Sam's watchlist, for the watchlist sync.
	plexFake.AddToWatchlist(plexFake.Account("sam-plex").Token, testfakes.PlexItem{RatingKey: "w-salt", Type: "movie", Title: "Saltmarsh", Year: 2026, TMDbID: 812010})
	smtp := testfakes.NewSMTP("stayarr@home.lan", "fake-smtp-pass", at(7725))
	// Phase 7: OpenSubtitles.com on 7723 (account harbourh / fake-os-pass).
	osFake := testfakes.NewOpenSubtitles("fake-opensubtitles-key", map[string]string{"harbourh": "fake-os-pass"}, fakeSubtitles(), at(7723))
	osFake.Now = clock // the quota resets on the fixture clock
	hooks := testfakes.NewHooks(at(7726))
	defer func() {
		jf.Close()
		plexFake.Close()
		osFake.Close()
		smtp.Close()
		hooks.Close()
	}()
	// Last, so the fakes are up once it answers (see runFakes).
	tmdb := testfakes.NewTMDB("fake-tmdb-key-0000000000000000", at(7701))
	defer tmdb.Close()
	info := map[string]any{
		"STAYARR_TMDB_URL": tmdb.URL + "/3", "STAYARR_TMDB_IMAGE_URL": img.URL, "tmdbKey": tmdb.Key,
		"torznab":             map[string]string{"url": tor.URL, "apiKey": tor.APIKey},
		"newznab":             map[string]string{"url": nzb.URL, "apiKey": nzb.APIKey},
		"gull":                map[string]string{"url": gull.URL, "apiKey": gull.APIKey},
		"lighthouse":          map[string]string{"url": "http://" + at(7708), "apiKey": lhIndexer.APIKey},
		"breakwater":          map[string]string{"url": breakwater.URL, "apiKey": breakwater.APIKey},
		"flaresolverr":        flare.URL,
		"pier":                "http://" + at(7717),
		"qbittorrent":         map[string]any{"host": *host, "port": 7705, "username": "admin", "password": "fake-qbit-pass"},
		"sabnzbd":             map[string]any{"host": *host, "port": 7706, "apiKey": "fake-sab-key"},
		"downloads":           abs,
		"arr":                 arr,
		"jellyfin":            map[string]string{"url": jf.URL, "apiKey": jf.APIKey},
		"STAYARR_PLEX_TV_URL": plexFake.TV.URL, "STAYARR_PLEX_DISCOVER_URL": plexFake.TV.URL, "STAYARR_PLEX_AUTH_URL": plexFake.TV.URL + "/auth",
		"smtp":                      map[string]any{"host": *host, "port": 7725, "username": "stayarr@home.lan", "password": "fake-smtp-pass"},
		"hooks":                     hooks.URL,
		"STAYARR_OPENSUBTITLES_URL": osFake.BaseURL(),
		"opensubtitles":             map[string]string{"apiKey": osFake.Key, "username": "harbourh", "password": "fake-os-pass"},
		"STAYARR_MUSICBRAINZ_URL":   mb.URL, "STAYARR_COVERART_URL": caa.URL,
	}
	b, _ := json.MarshalIndent(info, "", "  ")
	_, _ = fmt.Fprintln(out, string(b))
	<-ctx.Done()
	return nil
}

// listenFake listens on addr before it returns, so a fake is up (or the run
// fails, rather than going on without it) before the next one starts.
func listenFake(ctx context.Context, addr string, h http.Handler) (*http.Server, error) {
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("listen on %s: %w", addr, err)
	}
	srv := &http.Server{Addr: addr, Handler: h, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	return srv, nil
}

// fakeSubtitles are the fake OpenSubtitles.com catalogue: English (and
// some Welsh) for the fixture films and Undertow's episodes.
func fakeSubtitles() []testfakes.OSSub {
	subs := []testfakes.OSSub{
		{FileID: 9001, Language: "en", Release: "Northlight.2024.2160p.WEB-DL.DDP5.1.Atmos.DV.HDR.H.265-FLUX", TMDbID: 812001, Count: 820, Trusted: true},
		{FileID: 9002, Language: "en", Release: "Northlight.2024.1080p.BluRay.x264-SPARKS", TMDbID: 812001, Count: 1400},
		{FileID: 9003, Language: "cy", Release: "Northlight.2024.WEB", TMDbID: 812001, Count: 12},
		{FileID: 9004, Language: "en", Release: "Glass.Harbour.2025.1080p.BluRay.x264-FLUX", TMDbID: 812002, Count: 300},
		{FileID: 9005, Language: "en", Release: "Kestrel.2024.2160p.BluRay.REMUX.HEVC-FGT", TMDbID: 812003, Count: 90},
		{FileID: 9006, Language: "en", Release: "Undertow.S02E04.Harbour.Lights.1080p.WEB-DL.DDP5.1.H.264-NTb", ParentTMDbID: 91001, Season: 2, Episode: 4, Count: 640},
		{FileID: 9007, Language: "cy", Release: "Undertow.S02E04.1080p.WEB", ParentTMDbID: 91001, Season: 2, Episode: 4, Count: 20},
	}
	for e := 1; e <= 6; e++ {
		subs = append(subs, testfakes.OSSub{FileID: int64(9100 + e), Language: "en", Release: fmt.Sprintf("Undertow.S01E%02d.1080p.BluRay.x264-GROUP", e),
			ParentTMDbID: 91001, Season: 1, Episode: e, Count: 500})
		// The fixture Sonarr's Undertow (TMDB 700001, imported by the e2e suite).
		subs = append(subs, testfakes.OSSub{FileID: int64(9200 + e), Language: "en", Release: fmt.Sprintf("Undertow.S01E%02d.1080p.WEB-DL.DDP5.1.H.264-NTb", e),
			ParentTMDbID: 700001, Season: 1, Episode: e, Count: 300})
	}
	// The fixture Radarr's films (TMDB 8000xx).
	subs = append(subs,
		testfakes.OSSub{FileID: 9301, Language: "en", Release: "Little.Thunder.2017.1080p.WEB-DL.DDP5.1.H.264-NTb", TMDbID: 800130, Count: 210},
		testfakes.OSSub{FileID: 9302, Language: "en", Release: "Little.Thunder.2017.720p.HDTV.x264-FGT", TMDbID: 800130, Count: 900},
		testfakes.OSSub{FileID: 9303, Language: "en", Release: "Halcyon.Road.2010.1080p.BluRay.x264-CtrlHD", TMDbID: 800117, Count: 75},
		testfakes.OSSub{FileID: 9304, Language: "en", Release: "Ferryman.1995.1080p.BluRay.x264-ZQ", TMDbID: 800156, Count: 40},
	)
	return subs
}

// undertowPack is the files of the fake Undertow season 1 pack: six
// episodes, a sample and an extra.
func undertowPack() []testfakes.TorrentFile {
	var out []testfakes.TorrentFile
	for i := 1; i <= 6; i++ {
		out = append(out, testfakes.TorrentFile{Path: fmt.Sprintf("Undertow.S01E%02d.1080p.BluRay.x264-GROUP.mkv", i), Size: 3 << 20})
	}
	return append(out,
		testfakes.TorrentFile{Path: "Sample/undertow.s01e01.sample.mkv", Size: 200 << 10},
		testfakes.TorrentFile{Path: "Extras/Undertow.S01.Behind.the.Breakwater.1080p.BluRay.x264-GROUP.mkv", Size: 3 << 20})
}

// pierSite is the Pier fixture site (Cardigann, cookie sign-in): pages
// from testdata/cardigann/fixtures/pier, for the cookie "uid=7; pass=abc123".
func pierSite(arrDir string) http.Handler {
	dir := filepath.Join(filepath.Dir(filepath.Clean(arrDir)), "cardigann", "fixtures", "pier")
	page := func(w http.ResponseWriter, name string) {
		b, err := os.ReadFile(filepath.Join(dir, name)) //nolint:gosec // fixed fixture names
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(b)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, _ := r.Cookie("uid")
		p, _ := r.Cookie("pass")
		ok := u != nil && p != nil && u.Value == "7" && p.Value == "abc123"
		switch {
		case r.URL.Path == "/signin.php":
			page(w, "signin.html")
		case !ok:
			http.Redirect(w, r, "/signin.php", http.StatusFound)
		case r.URL.Path == "/my.php":
			page(w, "my.html")
		case r.URL.Path == "/browse.php":
			page(w, "browse.html")
		case r.URL.Path == "/download.php":
			data, _ := testfakes.MakeTorrent("Glass.Harbour.2025.1080p.BluRay.x264-FLUX", []testfakes.TorrentFile{{Path: "Glass.Harbour.2025.1080p.BluRay.x264-FLUX.mkv", Size: 2 << 20}})
			w.Header().Set("Content-Type", "application/x-bittorrent")
			_, _ = w.Write(data)
		default:
			http.NotFound(w, r)
		}
	})
}

// isLoopback reports whether host is a loopback address or name.
func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

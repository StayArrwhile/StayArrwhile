package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// TestTheFakesAreUpOnceTMDBAnswers covers every fake e2e's global setup
// waits for (v0.4.4): it counts a lane's fakes up once TMDB on 7701
// answers, so by then every other fake must listen and the fixture files
// and fake tools must be written. Before, the setup spec once reached
// Jellyfin on 7720 while the fixture files were still being written.
func TestTheFakesAreUpOnceTMDBAnswers(t *testing.T) {
	// Not 127.0.0.1–6 (the e2e lanes and make dev), so a run beside them is fine.
	const host = "127.0.0.250"
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- runFakes(ctx, []string{
			"--host", host,
			"--downloads", filepath.Join(dir, "downloads"),
			"--arr-fixtures", filepath.Join("..", "..", "testdata", "migrate"),
			"--arr-disk", filepath.Join(dir, "media"),
			"--tools", filepath.Join(dir, "tools"),
		}, io.Discard)
	}()
	stopped := false
	t.Cleanup(func() {
		cancel()
		if !stopped {
			<-done
		}
	})

	up := func(port int) bool {
		c, err := net.DialTimeout("tcp", fmt.Sprintf("%s:%d", host, port), 200*time.Millisecond)
		if err != nil {
			return false
		}
		_ = c.Close()
		return true
	}
	deadline := time.Now().Add(2 * time.Minute)
	for !up(7701) {
		select {
		case err := <-done:
			stopped = true
			t.Fatalf("the fakes stopped before TMDB answered: %v", err)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("TMDB on 7701 never answered")
		}
		time.Sleep(20 * time.Millisecond)
	}

	// Every port the e2e server and specs use (web/e2e/global-setup.ts, the specs).
	ports := []int{7702, 7703, 7704, 7705, 7706, 7707, 7708, 7709,
		7710, 7711, 7712, 7713, 7714, 7715, // Radarr, Sonarr, Lidarr, Prowlarr, Bazarr, Seerr
		7717, 7718, 7720, 7721, 7722, 7723, 7725, 7726, 7727, 7728}
	for _, p := range ports {
		if !up(p) {
			t.Errorf("TMDB answered before the fake on %d listened", p)
		}
	}
	if n := countFiles(t, filepath.Join(dir, "media")); n == 0 {
		t.Error("TMDB answered before the fixture files were written")
	}
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	for _, name := range []string{"ffprobe", "ffmpeg", "alass"} {
		if _, err := os.Stat(filepath.Join(dir, "tools", name+ext)); err != nil {
			t.Errorf("TMDB answered before the fake %s was installed: %v", name, err)
		}
	}
}

func countFiles(t *testing.T, dir string) int {
	t.Helper()
	n := 0
	_ = filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return nil
	})
	return n
}

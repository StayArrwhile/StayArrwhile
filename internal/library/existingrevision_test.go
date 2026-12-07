package library

import (
	"testing"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
)

// TestAFileRecordedAsAProperFromATitleWord: a file recorded before v0.4.5
// read its name whole, so a word of its title made it a proper ("The
// Proper Film", an episode called "A Proper Send Off"). The engine reads
// such a release as version 1 now, and an older revision never replaces a
// proper, so no copy of the file's quality could replace it. Its revision
// is read again from the release it came from, as the engine reads it,
// when the recorded one is what that name read whole gave; a real proper,
// a revision raised from elsewhere (the grab, Radarr) or a release name
// that says less (a season pack) is kept.
func TestAFileRecordedAsAProperFromATitleWord(t *testing.T) {
	for _, c := range []struct {
		name    string
		mf      dbgen.MediaFile
		version int
		repack  bool
	}{
		{"a film's title word", dbgen.MediaFile{Kind: "film", RevisionVersion: 2, SceneName: "The.Proper.Film.2024.1080p.WEB-DL.DDP5.1.H.264-GRP"}, 1, false},
		{"a film's title word, REAL", dbgen.MediaFile{Kind: "film", RevisionVersion: 1, RevisionReal: 1, SceneName: "REAL.STEEL.2011.1080p.BluRay.x264-GRP"}, 1, false},
		{"a film's title word, a repack", dbgen.MediaFile{Kind: "film", RevisionVersion: 2, IsRepack: 1, SceneName: "Repack.Island.2020.1080p.WEB-DL.DDP5.1.H.264-GRP"}, 1, false},
		{"an episode's title word", dbgen.MediaFile{Kind: "episode", RevisionVersion: 2, SceneName: "Undertow.S01E02.A.Proper.Send.Off.1080p.WEB-DL.DDP5.1.H.264-GRP"}, 1, false},
		{"a series' title word", dbgen.MediaFile{Kind: "episode", RevisionVersion: 2, SceneName: "Proper.Manors.S01E02.1080p.WEB-DL.DDP5.1.H.264-GRP"}, 1, false},
		{"a real proper", dbgen.MediaFile{Kind: "film", RevisionVersion: 2, SceneName: "The.Proper.Film.2024.PROPER.1080p.WEB-DL.DDP5.1.H.264-GRP"}, 2, false},
		{"a real repack after an episode's title", dbgen.MediaFile{Kind: "episode", RevisionVersion: 2, IsRepack: 1, SceneName: "Undertow.S01E02.A.Proper.Send.Off.REPACK.1080p.WEB-DL.DDP5.1.H.264-GRP"}, 2, true},
		{"raised from elsewhere", dbgen.MediaFile{Kind: "film", RevisionVersion: 3, SceneName: "The.Proper.Film.2024.1080p.WEB-DL.DDP5.1.H.264-GRP"}, 3, false},
		{"a season pack's name says less", dbgen.MediaFile{Kind: "episode", RevisionVersion: 2, SceneName: "Undertow.S01.1080p.WEB-DL.DDP5.1.H.264-GRP"}, 2, false},
		{"no release name", dbgen.MediaFile{Kind: "film", RevisionVersion: 2, Path: "/films/The Proper Film (2024)/The Proper Film (2024).mkv"}, 2, false},
		{"version 1", dbgen.MediaFile{Kind: "film", RevisionVersion: 1, SceneName: "The.Proper.Film.2024.1080p.WEB-DL.DDP5.1.H.264-GRP"}, 1, false},
	} {
		got := ExistingFromRow(c.mf).Revision
		if got.Version != c.version || got.IsRepack != c.repack || (c.mf.RevisionReal > 0 && got.Real != 0) {
			t.Errorf("%s: revision %+v, want version %d (repack %v)", c.name, got, c.version, c.repack)
		}
	}
}

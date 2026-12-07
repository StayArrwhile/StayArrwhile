package parser

import "testing"

// TestParseFileQuality: a file's quality as it is recorded is its name's,
// with the revision the engine reads in a release of that name. A word of
// the title isn't a proper or a repack (the release review found the
// import read the file's name whole, so "The Proper Film" was recorded as
// a proper and no copy of its quality could replace it); a tag after the
// title still is. Folder names are read the same way, as Found on disk
// takes a folder's quality when the file's name says less.
func TestParseFileQuality(t *testing.T) {
	for _, c := range []struct {
		name    string
		episode bool
		version int
		repack  bool
	}{
		{"The.Proper.Film.2024.1080p.WEB-DL.H.264-GRP.mkv", false, 1, false},
		{"The.Proper.Film.2024.PROPER.1080p.WEB-DL.H.264-GRP.mkv", false, 2, false},
		{"The Proper Film (2024) [WEBDL-1080p].mkv", false, 1, false},
		{"The Proper Film (2024) [WEBDL-1080p Proper].mkv", false, 2, false},
		{"Repack.Island.2020.1080p.BluRay.x264-GRP", false, 1, false},
		{"Northlight.2024.REPACK.1080p.BluRay.x264-GRP.mkv", false, 2, true},
		{"Northlight.2024.1080p.BluRay.x264-GRP.mkv", false, 1, false},
		{"Undertow.S01E02.A.Proper.Send.Off.1080p.WEB-DL.DDP5.1.H.264-GRP.mkv", true, 1, false},
		{"Undertow - S01E02 - A Proper Send Off [WEBDL-1080p].mkv", true, 1, false},
		{"Undertow.S01E02.A.Proper.Send.Off.REPACK.1080p.WEB-DL.DDP5.1.H.264-GRP.mkv", true, 2, true},
		{"Proper.Manors.S01.1080p.WEB-DL.DDP5.1.H.264-GRP", true, 1, false},
		{"Undertow.S01E02.PROPER.1080p.WEB-DL.DDP5.1.H.264-GRP.mkv", true, 2, false},
		{"Undertow - S02E03 - A Proper English Breakfast [WEBDL-1080p].mkv", true, 1, false},
		{"Undertow.S02E03.Proper.Internal.Affairs.1080p.WEB.h264-GRP.mkv", true, 1, false},
		{"Undertow.S02E03.Proper.Bluray.x264-GRP.mkv", true, 2, false},
		{"Undertow.S02E03.Pilot.Repack.Internal.Bluray.x264-GRP.mkv", true, 2, true},
	} {
		got := ParseFileQuality(c.name, c.episode)
		whole := ParseQuality(c.name)
		if c.episode {
			whole = ParseEpisodeQuality(c.name)
		}
		if got.Revision.Version != c.version || got.Revision.IsRepack != c.repack {
			t.Errorf("%s: revision %+v, want version %d (repack %v)", c.name, got.Revision, c.version, c.repack)
		}
		if got.Quality != whole.Quality || got.FromExtension != whole.FromExtension || got.SourceGuessed != whole.SourceGuessed {
			t.Errorf("%s: quality %+v, want its name's %+v", c.name, got, whole)
		}
	}
	// A name that says less takes its folder's quality, revision and all.
	q := FileQuality(ParseFileQuality("tpf.mkv", false), ParseFileQuality("The.Proper.Film.2024.1080p.BluRay.x264-GRP", false))
	if q.Quality.Name != "Bluray-1080p" || q.Revision.Version != 1 {
		t.Errorf("from the folder: %s version %d, want Bluray-1080p version 1", q.Quality.Name, q.Revision.Version)
	}
}

package downloads

import (
	"testing"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
)

func TestMapPath(t *testing.T) {
	rows := []dbgen.RemotePathMapping{
		{Host: "192.0.2.20", RemotePath: "/downloads", LocalPath: "/media/downloads"},
		{Host: "192.0.2.20", RemotePath: "/downloads/complete/films", LocalPath: "/mnt/films-done"},
		{Host: "other", RemotePath: "/downloads", LocalPath: "/nope"},
	}
	cases := []struct{ host, in, want string }{
		{"192.0.2.20", "/downloads/Northlight", "/media/downloads/Northlight"},
		{"192.0.2.20", "/downloads/complete/films/Kestrel", "/mnt/films-done/Kestrel"},
		{"192.0.2.20", `\downloads\x`, "/media/downloads/x"},
		{"192.0.2.20", "/downloadsx/y", "/downloadsx/y"},
		{"10.0.0.1", "/downloads/a", "/downloads/a"},
	}
	for _, c := range cases {
		if got := MapPath(rows, c.host, c.in); got != c.want {
			t.Errorf("MapPath(%s, %s) = %s, want %s", c.host, c.in, got, c.want)
		}
	}
}

// Field notes item 10: Windows paths compare without regard to case, so a
// mapping typed as C:\Users\you\… matches what qBittorrent reports as
// c:\users\you\…, and the other way round. Linux paths stay
// case-sensitive. These are the owner's three mappings.
func TestMapPathWindowsIgnoresCase(t *testing.T) {
	rows := []dbgen.RemotePathMapping{
		{Host: "192.0.2.50", RemotePath: `C:\Users\you\Downloads\TORRENTS\COMPLETE`, LocalPath: "/downloads"},
		{Host: "192.0.2.50", RemotePath: `M:\Media\Downloads`, LocalPath: "/media/Downloads"},
		{Host: "192.0.2.50", RemotePath: `C:\Users\you\Downloads\TORRENTS\INCOMPLETE`, LocalPath: "/media/Downloads"},
		{Host: "192.0.2.50", RemotePath: "/srv/Torrents", LocalPath: "/data"},
	}
	cases := []struct{ in, want string }{
		{`C:\Users\you\Downloads\TORRENTS\COMPLETE\stayarr-music\Fearless`, "/downloads/stayarr-music/Fearless"},
		{`c:\users\you\downloads\torrents\complete\stayarr-films\Film`, "/downloads/stayarr-films/Film"},
		{`m:\media\downloads\stayarr-films\The Odyssey`, "/media/Downloads/stayarr-films/The Odyssey"},
		{`C:/Users/you/Downloads/TORRENTS/INCOMPLETE/stayarr-music/Fearless`, "/media/Downloads/stayarr-music/Fearless"},
		{"/srv/torrents/x", "/srv/torrents/x"}, // Linux: case matters
		{"/srv/Torrents/x", "/data/x"},
	}
	for _, c := range cases {
		if got := MapPath(rows, "192.0.2.50", c.in); got != c.want {
			t.Errorf("MapPath(%s) = %s, want %s", c.in, got, c.want)
		}
	}
}

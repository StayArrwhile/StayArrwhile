package pathmatch

import "testing"

func TestWithin(t *testing.T) {
	cases := []struct {
		p, root, rest string
		ok            bool
	}{
		{`C:\Users\you\Downloads\x`, `c:\users\you\downloads`, "/x", true},
		{`//nas/share/Media/Movies`, `//nas/share/media`, "/Movies", true},
		{"/srv/Torrents/x", "/srv/torrents", "", false},
		{"/data/incoming/x", "/data/inc", "", false},
		{"/downloads", "/downloads/", "", true},
		{"C:/x", "C:/", "x", true},
		{"/x", "/", "x", true},
		{"/a", "", "", false},
	}
	for _, c := range cases {
		rest, ok := Within(c.p, c.root)
		if ok != c.ok || rest != c.rest {
			t.Errorf("Within(%q, %q) = %q, %v; want %q, %v", c.p, c.root, rest, ok, c.rest, c.ok)
		}
	}
}

// The owner's layout (field notes items 1 and 10): the share under its
// network and drive-letter names, and qBittorrent's folder on C:.
func TestTranslate(t *testing.T) {
	al := append(Aliases("//nas/share/Media|M:/Media", "/media"),
		Aliases(`C:\Users\you\Downloads\TORRENTS\COMPLETE`, "/downloads")...)
	cases := []struct {
		in, want string
		ok       bool
	}{
		{`\\nas\share\Media\Movies`, "/media/Movies", true},
		{"//nas/share/Media/TV", "/media/TV", true},
		{`m:\media\Downloads`, "/media/Downloads", true},
		{`C:\Users\you\Downloads\TORRENTS\COMPLETE\stayarr-music`, "/downloads/stayarr-music", true},
		{`C:\Users\you\Downloads\TORRENTS\INCOMPLETE`, "", false},
		{"/media/Movies", "", false},
	}
	for _, c := range cases {
		got, ok := Translate(al, c.in)
		if got != c.want || ok != c.ok {
			t.Errorf("Translate(%q) = %q, %v; want %q, %v", c.in, got, ok, c.want, c.ok)
		}
	}
}

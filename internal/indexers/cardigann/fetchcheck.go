package cardigann

import (
	"bytes"
	"fmt"
	"strings"
)

// notATorrent says, in plain words, when what a release's link answered
// isn't the torrent: a web page (a sign-in that expired) or nothing at
// all. Either is refused, so the grab never hands the link itself to the
// download client to fetch.
func (e *Engine) notATorrent(contentType string, b []byte) error {
	switch {
	case strings.Contains(strings.ToLower(contentType), "text/html") || bytes.HasPrefix(bytes.TrimSpace(bytes.ToLower(b)), []byte("<!doctype html")):
		return fmt.Errorf("%s sent a web page instead of the torrent; its sign-in may have expired", e.Name)
	case len(bytes.TrimSpace(b)) == 0:
		return fmt.Errorf("%s answered with nothing instead of the torrent", e.Name)
	}
	return nil
}

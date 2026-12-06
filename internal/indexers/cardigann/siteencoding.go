package cardigann

import (
	"fmt"
	"net/url"
	"strings"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/htmlindex"
)

// A site's own character set (a definition's encoding, such as
// windows-1251). Its pages are read in it, and what StayArrwhile sends it
// (search words, sign-in fields, a path's words) is written in it, as the
// site's own forms send them. Words sent as UTF-8 to a windows-1251 site
// arrived as nonsense, so a Cyrillic artist's name found nothing.

// siteEncoding is the definition's character set; nil for UTF-8, or one
// Go doesn't know.
func (e *Engine) siteEncoding() encoding.Encoding {
	name := strings.TrimSpace(e.Def.Encoding)
	if name == "" || strings.EqualFold(name, "utf-8") || strings.EqualFold(name, "utf8") {
		return nil
	}
	enc, err := htmlindex.Get(name)
	if err != nil {
		return nil
	}
	return enc
}

// fromSite reads a page from the site's character set.
func (e *Engine) fromSite(b []byte) []byte {
	if enc := e.siteEncoding(); enc != nil {
		if d, err := enc.NewDecoder().Bytes(b); err == nil {
			return d
		}
	}
	return b
}

// toSite writes s in the site's character set, as a browser fills in the
// site's own form: a character the set doesn't have goes as "&#NNNN;".
func (e *Engine) toSite(s string) string {
	enc := e.siteEncoding()
	if enc == nil {
		return s
	}
	if out, err := enc.NewEncoder().String(s); err == nil {
		return out
	}
	var b strings.Builder
	for _, r := range s {
		out, err := enc.NewEncoder().String(string(r))
		if err != nil {
			fmt.Fprintf(&b, "&#%d;", r)
			continue
		}
		b.WriteString(out)
	}
	return b.String()
}

// encodeValues is url.Values.Encode in the site's character set.
func (e *Engine) encodeValues(v url.Values) string {
	if e.siteEncoding() == nil {
		return v.Encode()
	}
	out := make(url.Values, len(v))
	for k, vs := range v {
		for _, x := range vs {
			out.Add(e.toSite(k), e.toSite(x))
		}
	}
	return out.Encode()
}

// queryEscape is url.QueryEscape in the site's character set.
func (e *Engine) queryEscape(s string) string { return url.QueryEscape(e.toSite(s)) }

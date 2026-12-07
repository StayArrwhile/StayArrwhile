package cardigann

import (
	"context"
	"fmt"
	"net/url"
	"strings"
)

// submitLogin sends the sign-in form only to one of the indexer's own
// hosts (ownHost). A form's action comes from the site's own page, so a
// page that names another host is refused, in plain words, and the
// sign-in details go nowhere.
func (e *Engine) submitLogin(ctx context.Context, method, submit string, form url.Values, headers map[string]StringList, vars map[string]any) (*page, error) {
	if !e.ownHost(submit) {
		host := submit
		if u, err := url.Parse(submit); err == nil && u.Host != "" {
			host = u.Host
		}
		return nil, &LoginError{Reason: "failed", Msg: fmt.Sprintf("%s's sign-in form would send your sign-in details to %s, which isn't the indexer's own address, "+
			"so they weren't sent; if the site has moved, set its new address as the indexer's address", e.Name, host)}
	}
	return e.request(ctx, method, submit, form, headers, vars)
}

// ownHost reports whether rawURL is on one of the indexer's own hosts: its
// address (the one set up, or its definition's), the definition's sites,
// and the hosts the definition itself signs in at. Hosts are matched by
// name (sameHost), whatever the scheme or port.
func (e *Engine) ownHost(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil || u.Hostname() == "" {
		return false
	}
	own := append([]string{e.BaseURL}, e.Def.Links...)
	own = append(own, e.Def.LegacyLinks...) // a site's older addresses count as its own
	if l := e.Def.Login; l != nil {
		own = append(own, e.loginURL(l.Path), e.loginURL(l.SubmitPath))
	}
	for _, o := range own {
		if ou, err := url.Parse(strings.TrimSpace(o)); err == nil && sameHost(ou.Hostname(), u.Hostname()) {
			return true
		}
	}
	return false
}

// sameHost reports whether two host names are one, ignoring case and a
// leading "www." on either (www.site.tld is site.tld); nothing wider, so
// another subdomain or a look-alike is another host.
func sameHost(a, b string) bool {
	key := func(h string) string { return strings.TrimPrefix(strings.ToLower(h), "www.") }
	ka := key(a)
	return ka != "" && ka == key(b)
}

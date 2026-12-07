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
// username and password go nowhere.
func (e *Engine) submitLogin(ctx context.Context, method, submit string, form url.Values, headers map[string]StringList, vars map[string]any) (*page, error) {
	if !e.ownHost(submit) {
		host := submit
		if u, err := url.Parse(submit); err == nil && u.Host != "" {
			host = u.Host
		}
		return nil, &LoginError{Reason: "failed", Msg: fmt.Sprintf("%s's sign-in form would send your username and password to %s, which isn't the indexer's own address, "+
			"so they weren't sent; check the indexer's address, or the site may have changed", e.Name, host)}
	}
	return e.request(ctx, method, submit, form, headers, vars)
}

// ownHost reports whether rawURL is on one of the indexer's own hosts: its
// address (the one set up, or its definition's), the definition's sites,
// and the hosts the definition itself signs in at.
func (e *Engine) ownHost(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil || u.Hostname() == "" {
		return false
	}
	own := append([]string{e.BaseURL}, e.Def.Links...)
	own = append(own, e.Def.LegacyLinks...)
	if l := e.Def.Login; l != nil {
		own = append(own, e.loginURL(l.Path), e.loginURL(l.SubmitPath))
	}
	for _, o := range own {
		if ou, err := url.Parse(strings.TrimSpace(o)); err == nil && ou.Hostname() != "" && strings.EqualFold(ou.Hostname(), u.Hostname()) {
			return true
		}
	}
	return false
}

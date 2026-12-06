package cardigann

import "strings"

// SiteError is a search page that says what went wrong instead of listing
// results (a definition's search error block).
type SiteError struct{ Msg string }

func (e *SiteError) Error() string { return "the site said: " + e.Msg }

// RateLimited says whether the site said it was asked too often. That
// rests the indexer at once, as a 429 does, instead of after three failed
// searches in a row, which kept asking a site that had said to stop.
func (e *SiteError) RateLimited() bool {
	m := strings.ToLower(e.Msg)
	for _, w := range []string{"too many requests", "rate limit", "slow down", "слишком много запросов"} {
		if strings.Contains(m, w) {
			return true
		}
	}
	return false
}

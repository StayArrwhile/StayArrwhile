package users

import "strings"

// Certification ladders per country (TMDB release-date certifications for
// films, content ratings for TV), each mapped to the youngest age it
// suits. A kids account with limit L sees a title only when the title's
// age is at most L's. Titles without a known certification are hidden
// from kids: unrated is not the same as suitable.
var ladders = map[string][]struct {
	Cert string
	Age  int
}{
	"GB": {{"U", 0}, {"PG", 8}, {"12A", 12}, {"12", 12}, {"15", 15}, {"18", 18}, {"R18", 19}},
	"US": {{"G", 0}, {"TV-Y", 0}, {"TV-G", 0}, {"TV-Y7", 7}, {"PG", 8}, {"TV-PG", 8}, {"PG-13", 13}, {"TV-14", 14}, {"R", 17}, {"TV-MA", 17}, {"NC-17", 18}},
	"IE": {{"G", 0}, {"PG", 8}, {"12A", 12}, {"12", 12}, {"15A", 15}, {"15", 15}, {"16", 16}, {"18", 18}},
	"DE": {{"0", 0}, {"6", 6}, {"12", 12}, {"16", 16}, {"18", 18}},
	"FR": {{"U", 0}, {"TP", 0}, {"10", 10}, {"12", 12}, {"16", 16}, {"18", 18}},
	"NL": {{"AL", 0}, {"6", 6}, {"9", 9}, {"12", 12}, {"14", 14}, {"16", 16}, {"18", 18}},
	"AU": {{"G", 0}, {"PG", 8}, {"M", 15}, {"MA15+", 15}, {"R18+", 18}, {"X18+", 19}},
}

// Certifications lists a country's ladder, youngest first (for the
// limit select).
func Certifications(country string) []string {
	l, ok := ladders[strings.ToUpper(country)]
	if !ok {
		l = ladders["GB"]
	}
	out := make([]string, 0, len(l))
	for _, c := range l {
		if strings.HasPrefix(c.Cert, "TV-") {
			continue
		}
		out = append(out, c.Cert)
	}
	return out
}

// DefaultKidsLimit is PG (or the country's equivalent).
func DefaultKidsLimit(country string) string {
	switch strings.ToUpper(country) {
	case "DE", "NL":
		return "6"
	case "FR":
		return "10"
	}
	return "PG"
}

// CertAge returns the youngest age a certification suits, looking in the
// country's ladder first and then in the US one (TMDB falls back to US
// ratings for series).
func CertAge(country, cert string) (int, bool) {
	cert = strings.ToUpper(strings.TrimSpace(cert))
	if cert == "" || cert == "NR" || cert == "UNRATED" {
		return 0, false
	}
	for _, c := range []string{strings.ToUpper(country), "US", "GB"} {
		for _, e := range ladders[c] {
			if strings.ToUpper(e.Cert) == cert {
				return e.Age, true
			}
		}
	}
	return 0, false
}

// CertAllowed reports whether a title certified titleCert may be shown to
// an account limited to limit ("" = no limit).
func CertAllowed(country, limit, titleCert string) bool {
	if strings.TrimSpace(limit) == "" {
		return true
	}
	max, ok := CertAge(country, limit)
	if !ok {
		return false
	}
	age, ok := CertAge(country, titleCert)
	return ok && age <= max
}

// Filter is what a viewer may see.
type Filter struct {
	Country string
	Limit   string // "" = everything
}

// Allows reports whether the filter shows a title.
func (f Filter) Allows(cert string) bool { return CertAllowed(f.Country, f.Limit, cert) }

// Unlimited reports a filter that shows everything.
func (f Filter) Unlimited() bool { return strings.TrimSpace(f.Limit) == "" }

// AllowedCerts lists every certification string (from all ladders) that
// a limit lets through, for SQL filters.
func AllowedCerts(country, limit string) []string {
	max, ok := CertAge(country, limit)
	if !ok {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, l := range ladders {
		for _, e := range l {
			c := strings.ToUpper(e.Cert)
			if seen[c] {
				continue
			}
			seen[c] = true
			if age, ok := CertAge(country, c); ok && age <= max {
				out = append(out, c)
			}
		}
	}
	return out
}

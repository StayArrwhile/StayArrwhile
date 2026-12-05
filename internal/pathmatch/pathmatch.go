// Package pathmatch compares paths reported by other machines (a download
// client on Windows, an old *arr app) with the folders StayArrwhile sees.
// Paths are compared with "/" separators; Windows paths (a drive letter or
// a //server/share) compare without regard to case, as Windows does, and
// other paths with it.
package pathmatch

import "strings"

// Norm turns backslashes into slashes and drops trailing slashes (but
// keeps "/" and "C:/").
func Norm(p string) string {
	p = strings.ReplaceAll(strings.TrimSpace(p), `\`, "/")
	for len(p) > 1 && strings.HasSuffix(p, "/") && (len(p) != 3 || p[1] != ':') {
		p = p[:len(p)-1]
	}
	return p
}

// IsWindows reports whether a normalised path is a Windows path: "C:/…"
// or "//server/share/…".
func IsWindows(p string) bool {
	if len(p) >= 2 && p[1] == ':' {
		c := p[0] | 0x20
		return c >= 'a' && c <= 'z'
	}
	return strings.HasPrefix(p, "//")
}

// Within reports whether p is root or inside it, and returns the rest of p
// after root ("" or "/…"). Both are normalised first.
func Within(p, root string) (rest string, ok bool) {
	p, root = Norm(p), Norm(root)
	if root == "" || len(p) < len(root) {
		return "", false
	}
	head := p[:len(root)]
	if IsWindows(root) {
		if !strings.EqualFold(head, root) {
			return "", false
		}
	} else if head != root {
		return "", false
	}
	rest = p[len(root):]
	if rest != "" && !strings.HasPrefix(rest, "/") && !strings.HasSuffix(root, "/") {
		return "", false // a sibling with the same prefix: /data/inc vs /data/incoming
	}
	return rest, true
}

// Same reports whether two paths name the same folder.
func Same(a, b string) bool {
	rest, ok := Within(a, b)
	return ok && rest == ""
}

// Join puts the rest of a path (from Within) under local.
func Join(local, rest string) string {
	l := strings.TrimRight(local, `/\`)
	if rest != "" && !strings.HasPrefix(rest, "/") {
		rest = "/" + rest
	}
	if l+rest == "" {
		return "/"
	}
	return l + rest
}

// Alias is a folder StayArrwhile sees at Local that other machines call
// Host (the media share mounted at /media is //nas/share/Media on the
// network and P:\Media on the Windows PC).
type Alias struct{ Host, Local string }

// Aliases parses "|"-separated host names for one local folder.
func Aliases(sources, local string) []Alias {
	var out []Alias
	if strings.TrimSpace(local) == "" {
		return nil
	}
	for _, s := range strings.Split(sources, "|") {
		if s = Norm(s); s != "" {
			out = append(out, Alias{Host: s, Local: local})
		}
	}
	return out
}

// Translate turns a path another machine reported into the folder
// StayArrwhile sees, by the longest matching alias.
func Translate(aliases []Alias, p string) (string, bool) {
	best, out := -1, ""
	for _, a := range aliases {
		if rest, ok := Within(p, a.Host); ok && len(a.Host) > best {
			best, out = len(a.Host), Join(a.Local, rest)
		}
	}
	return out, best >= 0
}

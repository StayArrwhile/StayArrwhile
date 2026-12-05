package cardigann

import (
	"encoding/json"
	"strconv"
	"strings"
)

// jsonGet reads a dotted path ("data.movies", "torrents[0].hash") from a
// decoded JSON value. A path starting with ".." reads from parent (the row
// a nested row came from). "$" or "" is the value itself.
func jsonGet(v any, path string, parent any) any {
	path = strings.TrimSpace(path)
	if strings.HasPrefix(path, "..") {
		return jsonGet(parent, strings.TrimPrefix(path, ".."), nil)
	}
	path = strings.TrimPrefix(strings.TrimPrefix(path, "$"), ".")
	if path == "" {
		return v
	}
	cur := v
	for _, seg := range splitPath(path) {
		if cur == nil {
			return nil
		}
		name, idx := seg, -1
		if i := strings.IndexByte(seg, '['); i >= 0 && strings.HasSuffix(seg, "]") {
			name = seg[:i]
			if n, err := strconv.Atoi(seg[i+1 : len(seg)-1]); err == nil {
				idx = n
			}
		}
		if name != "" {
			m, ok := cur.(map[string]any)
			if !ok {
				return nil
			}
			cur = m[name]
		}
		if idx >= 0 {
			arr, ok := cur.([]any)
			if !ok || idx >= len(arr) {
				return nil
			}
			cur = arr[idx]
		}
	}
	return cur
}

func splitPath(p string) []string {
	var out []string
	for _, s := range strings.Split(p, ".") {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// jsonString renders a JSON scalar as text (numbers without exponents).
func jsonString(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case float64:
		if x == float64(int64(x)) {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		if x {
			return "True"
		}
		return "False"
	case json.Number:
		return x.String()
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// jsonRows reads the rows array at path; an object's values count as rows.
func jsonRows(root any, path string) []any {
	v := jsonGet(root, path, nil)
	switch x := v.(type) {
	case []any:
		return x
	case map[string]any:
		out := make([]any, 0, len(x))
		for _, e := range x {
			out = append(out, e)
		}
		return out
	}
	return nil
}

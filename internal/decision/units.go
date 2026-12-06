package decision

import "fmt"

// ShownBytes writes a size the way the web app shows it beside a title
// (web/src/lib/format.ts formatBytes): decimal units, as disks are sold, one
// decimal ("42.4 GB"). Words a person reads next to a size on a page use it,
// so both say the same number. FormatBytes still counts in binary units for
// the engine's older reasons; making them one changes only these two.
func ShownBytes(n int64) string {
	if n <= 0 {
		return "0 B"
	}
	units := []string{"B", "KB", "MB", "GB", "TB", "PB"}
	div, i := int64(1), 0
	for i < len(units)-1 && n/div >= 1000 {
		div *= 1000
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%d B", n)
	}
	return fmt.Sprintf("%.1f %s", float64(n)/float64(div), units[i])
}

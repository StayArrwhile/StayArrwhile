package library

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	// Air times are computed in each network's zone, so the zone database
	// ships inside the binary (the image has none).
	_ "time/tzdata"
)

// LoadZone returns the named zone, or UTC when it's empty or unknown.
func LoadZone(tz string) *time.Location {
	if tz == "" {
		return time.UTC
	}
	if l, err := time.LoadLocation(tz); err == nil {
		return l
	}
	return time.UTC
}

// ValidZone reports whether tz is "" or a known IANA zone.
func ValidZone(tz string) bool {
	if tz == "" {
		return true
	}
	_, err := time.LoadLocation(tz)
	return err == nil
}

// ParseAirTime reads "21:00" (or "9:05"); ok is false for "" or junk.
func ParseAirTime(s string) (h, m int, ok bool) {
	hs, ms, found := strings.Cut(strings.TrimSpace(s), ":")
	if !found {
		return 0, 0, false
	}
	h, err1 := strconv.Atoi(hs)
	m, err2 := strconv.Atoi(ms)
	if err1 != nil || err2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, 0, false
	}
	return h, m, true
}

// NormalAirTime returns "HH:MM" or "" for an unknown time; an invalid
// value is an error in plain words.
func NormalAirTime(s string) (string, error) {
	if strings.TrimSpace(s) == "" {
		return "", nil
	}
	h, m, ok := ParseAirTime(s)
	if !ok {
		return "", fmt.Errorf("use a 24-hour time such as 21:00")
	}
	return fmt.Sprintf("%02d:%02d", h, m), nil
}

// AirUTC is the moment an episode airs (unix ms): its local date at the
// series' air time in the series' zone. An unknown air time counts as the
// start of that day. 0 means the date isn't announced.
func AirUTC(date, airTime, tz string) int64 {
	d, err := time.Parse("2006-01-02", date)
	if err != nil {
		return 0
	}
	h, m, _ := ParseAirTime(airTime)
	return time.Date(d.Year(), d.Month(), d.Day(), h, m, 0, 0, LoadZone(tz)).UnixMilli()
}

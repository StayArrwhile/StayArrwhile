package forecast

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// ICalOptions choose the feed's window.
type ICalOptions struct {
	PastDays    int  // default 7
	FutureDays  int  // default 28
	Unmonitored bool // reserved: the feed lists monitored releases only
	// Host names the instance in UIDs ("stayarrwhile" by default).
	Host string
	Name string // calendar name
}

// ICal renders the Forecast's releases as an RFC 5545 calendar: one VEVENT
// per episode or film release, CRLF line endings, lines folded at 75
// octets and text escaped.
func (s *Service) ICal(ctx context.Context, o ICalOptions) ([]byte, error) {
	if o.PastDays <= 0 {
		o.PastDays = 7
	}
	if o.FutureDays <= 0 {
		o.FutureDays = 28
	}
	if o.Host == "" {
		o.Host = "stayarrwhile"
	}
	if o.Name == "" {
		o.Name = "StayArrwhile Forecast"
	}
	today := s.Today()
	items, err := s.Items(ctx, today.AddDate(0, 0, -o.PastDays), today.AddDate(0, 0, o.FutureDays+1))
	if err != nil {
		return nil, err
	}
	stamp := s.Clock.Now().UTC().Format("20060102T150405Z")
	var b bytes.Buffer
	w := func(line string) { writeFolded(&b, line) }
	w("BEGIN:VCALENDAR")
	w("VERSION:2.0")
	w("PRODID:-//StayArrwhile//Forecast//EN")
	w("CALSCALE:GREGORIAN")
	w("METHOD:PUBLISH")
	w("X-WR-CALNAME:" + escapeText(o.Name))
	w("X-WR-TIMEZONE:" + s.zone().String())
	w("X-PUBLISHED-TTL:PT1H")
	w("REFRESH-INTERVAL;VALUE=DURATION:PT1H")
	for _, it := range items {
		w("BEGIN:VEVENT")
		uid := fmt.Sprintf("film-%d-%s@%s", it.ItemID, strings.ReplaceAll(it.Time, " ", "-"), o.Host)
		if it.Kind == "episode" {
			uid = fmt.Sprintf("episode-%d@%s", it.EpisodeID, o.Host)
		}
		w("UID:" + uid)
		w("DTSTAMP:" + stamp)
		start := time.UnixMilli(it.At)
		if it.AllDay {
			d := start.In(s.zone())
			w("DTSTART;VALUE=DATE:" + d.Format("20060102"))
			w("DTEND;VALUE=DATE:" + d.AddDate(0, 0, 1).Format("20060102"))
		} else {
			mins := it.runtime
			if mins <= 0 {
				mins = 60
			}
			w("DTSTART:" + start.UTC().Format("20060102T150405Z"))
			w("DTEND:" + start.Add(time.Duration(mins)*time.Minute).UTC().Format("20060102T150405Z"))
		}
		summary := it.Title
		if it.Kind == "episode" {
			summary = fmt.Sprintf("%s - %dx%02d", it.Title, it.seasonNo, it.epNo)
			if t := strings.TrimPrefix(it.Subtitle, fmt.Sprintf("S%dE%d", it.seasonNo, it.epNo)); t != "" {
				summary += strings.ReplaceAll(t, " · ", " - ")
			}
		} else {
			summary += " (" + it.Time + " release)"
		}
		w("SUMMARY:" + escapeText(summary))
		desc := strings.TrimSpace(it.overview)
		status := strings.TrimSpace(strings.TrimLeft(it.Tag, "●◐○▲◷✓✕ "))
		if status != "" {
			if desc != "" {
				desc += "\n\n"
			}
			desc += "Status: " + status
		}
		if desc != "" {
			w("DESCRIPTION:" + escapeText(desc))
		}
		if it.network != "" {
			w("LOCATION:" + escapeText(it.network))
		}
		cat := "Series"
		if it.Kind == "film" {
			cat = "Films"
		}
		w("CATEGORIES:" + cat)
		if it.State == "ondisk" {
			w("STATUS:CONFIRMED")
		} else {
			w("STATUS:TENTATIVE")
		}
		w("TRANSP:TRANSPARENT")
		w("END:VEVENT")
	}
	w("END:VCALENDAR")
	return b.Bytes(), nil
}

// escapeText escapes a TEXT value (RFC 5545 §3.3.11).
func escapeText(s string) string {
	r := strings.NewReplacer(`\`, `\\`, ";", `\;`, ",", `\,`, "\r\n", `\n`, "\n", `\n`, "\r", `\n`)
	return r.Replace(s)
}

// writeFolded writes one content line, folded so no line exceeds 75
// octets (RFC 5545 §3.1), never splitting a UTF-8 character.
func writeFolded(b *bytes.Buffer, line string) {
	const limit = 75
	first := true
	for len(line) > 0 {
		max := limit
		if !first {
			max = limit - 1 // the leading space counts
		}
		if len(line) <= max {
			if !first {
				b.WriteByte(' ')
			}
			b.WriteString(line)
			break
		}
		cut := max
		for cut > 0 && !utf8.RuneStart(line[cut]) {
			cut--
		}
		if !first {
			b.WriteByte(' ')
		}
		b.WriteString(line[:cut])
		b.WriteString("\r\n")
		line = line[cut:]
		first = false
	}
	b.WriteString("\r\n")
}

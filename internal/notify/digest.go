package notify

import (
	"context"
	"fmt"
	"html"
	"sort"
	"strconv"
	"strings"
	"time"
)

// The weekly digest (field notes item 102). Counts first, then the week's
// arrivals with their posters, a series' episodes together, in plain
// quality words, under the week's dates. It is built so the weekly
// autopilot report (F19) can reuse it: DigestData is the week, the render
// is its words.

// DigestData is what the digest summarises (supplied by the app).
type DigestData struct {
	// Arrived is the week's arrivals, newest first, one a title: a series'
	// episodes are one entry. ArrivedTotal counts them all (Arrived may list
	// fewer); Upgraded counts the titles that replaced a copy.
	Arrived      []DigestTitle
	ArrivedTotal int
	Upgraded     int
	// Rescued counts what the autopilot put right by itself this week: a
	// stuck download rescued, a held-up import that went through.
	Rescued int
	// NeedsYou counts what waits for a person now (Home's Needs you).
	NeedsYou int
	// Next is the coming week, a series' episodes on one day together:
	// "Thu 26 · Pride and Prejudice · S1E1–6 · 05:00".
	Next []string
	// Want lists the first few wanted titles; WantTotal counts them all.
	Want      []string
	WantTotal int
	Sys       []string // "1.8 TB free of 4 TB on /media", "Indexers 4 of 5 healthy"
}

// DigestTitle is one arrival.
type DigestTitle struct {
	Title string
	Kind  string // film, series
	Year  int
	// Episodes is a series' episodes this week, together: "S1E1–6", "S2E1, E3".
	Episodes string
	// Quality is in plain words: "1080p web", "4K Blu-ray".
	Quality  string
	Upgraded bool
	Poster   string // TMDB poster path
	Path     string // where it opens in StayArrwhile: "/title/film/812001"
}

// facts are what the arrival is, after its name: its episodes, then its
// quality ("now 4K web" for an upgrade).
func (t DigestTitle) facts() []string {
	var parts []string
	if t.Episodes != "" {
		parts = append(parts, t.Episodes)
	}
	switch {
	case t.Quality != "" && t.Upgraded:
		parts = append(parts, "now "+t.Quality)
	case t.Quality != "":
		parts = append(parts, t.Quality)
	case t.Upgraded:
		parts = append(parts, "upgraded")
	}
	return parts
}

// Line is the arrival in words: "Glass Harbour (2025) · 1080p Blu-ray",
// "Pride and Prejudice · S1E1–6 · 1080p web", "Northlight (2024) · now 4K web".
func (t DigestTitle) Line() string {
	name := t.Title
	if t.Kind == "film" && t.Year > 0 {
		name += " (" + strconv.Itoa(t.Year) + ")"
	}
	return strings.Join(append([]string{name}, t.facts()...), " · ")
}

// Detail is the arrival without its name, under a card that shows it:
// "2025 · 1080p Blu-ray", "S1E1–6 · 1080p web".
func (t DigestTitle) Detail() string {
	var parts []string
	if t.Kind == "film" && t.Year > 0 {
		parts = append(parts, strconv.Itoa(t.Year))
	}
	return strings.Join(append(parts, t.facts()...), " · ")
}

// SeasonEpisode is one episode, for EpisodeRange.
type SeasonEpisode struct{ Season, Episode int }

// EpisodeRange says a series' episodes together: "S1E1–6", "S1E1–3, E5",
// "S1E9, S2E1–2".
func EpisodeRange(eps []SeasonEpisode) string {
	if len(eps) == 0 {
		return ""
	}
	sorted := append([]SeasonEpisode(nil), eps...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].Season != sorted[j].Season {
			return sorted[i].Season < sorted[j].Season
		}
		return sorted[i].Episode < sorted[j].Episode
	})
	var out []string
	for i := 0; i < len(sorted); {
		s, first := sorted[i].Season, sorted[i].Episode
		last := first
		j := i + 1
		for ; j < len(sorted) && sorted[j].Season == s && sorted[j].Episode <= last+1; j++ {
			last = max(last, sorted[j].Episode)
		}
		run := "E" + strconv.Itoa(first)
		if last > first {
			run += "–" + strconv.Itoa(last)
		}
		if i == 0 || sorted[i-1].Season != s {
			run = "S" + strconv.Itoa(s) + run
		}
		out = append(out, run)
		i = j
	}
	return strings.Join(out, ", ")
}

// weekWords is the week a digest covers, ending today: "22–28 Nov", or
// "29 Nov – 5 Dec" across two months.
func weekWords(to time.Time) string {
	from := to.AddDate(0, 0, -6)
	if from.Month() == to.Month() {
		return fmt.Sprintf("%d–%d %s", from.Day(), to.Day(), to.Format("Jan"))
	}
	return from.Format("2 Jan") + " – " + to.Format("2 Jan")
}

// countsLine is the week in one line: "35 arrived · 6 upgraded · 2 rescued
// · 1 needs you"; a count of nothing is left out, and a quiet week says so.
func countsLine(d DigestData) string {
	var parts []string
	if d.ArrivedTotal > 0 {
		parts = append(parts, fmt.Sprintf("%d arrived", d.ArrivedTotal))
	}
	if d.Upgraded > 0 {
		parts = append(parts, fmt.Sprintf("%d upgraded", d.Upgraded))
	}
	if d.Rescued > 0 {
		parts = append(parts, fmt.Sprintf("%d rescued", d.Rescued))
	}
	if d.NeedsYou > 0 {
		parts = append(parts, fmt.Sprintf("%d needs you", d.NeedsYou))
	}
	if len(parts) == 0 {
		return "A quiet week: nothing arrived and nothing needs you."
	}
	return strings.Join(parts, " · ")
}

// moreWords says what the digest doesn't list, counted against what it
// does, arrivals and upgrades apart, so the counts add up: "and 29 more",
// "and 30 more arrivals, 5 more upgrades", "and 5 more upgrades".
func moreWords(d DigestData, shown []DigestTitle) string {
	arrivals, upgrades := 0, 0
	for _, t := range d.Arrived {
		if t.Upgraded {
			upgrades++
		} else {
			arrivals++
		}
	}
	shownUp := 0
	for _, t := range shown {
		if t.Upgraded {
			shownUp++
		}
	}
	moreArr := max(d.ArrivedTotal, arrivals) - (len(shown) - shownUp)
	moreUp := max(d.Upgraded, upgrades) - shownUp
	switch {
	case moreArr > 0 && moreUp > 0:
		return fmt.Sprintf("and %d more %s, %d more %s", moreArr, plural(moreArr, "arrival", "arrivals"), moreUp, plural(moreUp, "upgrade", "upgrades"))
	case moreArr > 0:
		return fmt.Sprintf("and %d more", moreArr)
	case moreUp > 0:
		return fmt.Sprintf("and %d more %s", moreUp, plural(moreUp, "upgrade", "upgrades"))
	}
	return ""
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// digestTop is how many arrivals the digest shows with their posters.
const digestTop = 6

// Rendered is the digest as sent.
type Rendered struct {
	Title string `json:"title"`
	Text  string `json:"text"`
	// TextBesideCards is Text for a channel that draws Cards (Discord): the
	// arrivals are the cards, so the text doesn't list them again.
	TextBesideCards string   `json:"-"`
	HTML            string   `json:"html"`
	Sections        []string `json:"sections"`
	// Cards are the top arrivals with posters, for Discord (one small card
	// each under the digest).
	Cards []Card `json:"-"`
}

// Card is a title with its poster, shown under a message (Discord).
type Card struct {
	Title, Line, Poster, URL string
}

// The digest email's look (F28): flat ink, a serif heading, brass links.
// Email can't read the app's CSS, so the tokens are written out here.
const (
	inkBg     = "#0A0F0E"
	inkText   = "#ECE7DA"
	inkText2  = "#B9C2B8"
	inkMuted  = "#8C9A90"
	inkLine   = "#26332D"
	inkBrass  = "#E8B04B"
	inkSans   = "-apple-system,'Segoe UI',Helvetica,Arial,sans-serif"
	inkSerif  = "Fraunces,Georgia,'Times New Roman',serif"
	posterW   = 88
	posterH   = 132
	posterGap = 10
)

// RenderDigest builds the weekly digest from the chosen parts.
func (s *Service) RenderDigest(ctx context.Context) (Rendered, error) {
	st, _ := s.Load(ctx)
	var d DigestData
	if s.DigestSource != nil {
		var err error
		if d, err = s.DigestSource(ctx); err != nil {
			return Rendered{}, err
		}
	}
	now := s.Clock.Now().In(s.zone())
	r := Rendered{Title: "Your week in StayArrwhile · " + weekWords(now)}
	counts := countsLine(d)
	var text, body strings.Builder
	text.WriteString(counts + "\n\n")

	esc := html.EscapeString
	h2 := func(title string) string {
		return `<h2 style="font:600 16px/1.3 ` + inkSans + `;color:` + inkText + `;margin:28px 0 8px">` + esc(title) + `</h2>`
	}
	list := func(lines []string) {
		body.WriteString(`<ul style="margin:0;padding-left:18px;color:` + inkText2 + `">`)
		for _, l := range lines {
			text.WriteString("  • " + l + "\n")
			body.WriteString(`<li style="font:14px/1.6 ` + inkSans + `">` + esc(l) + `</li>`)
		}
		body.WriteString("</ul>")
		text.WriteString("\n")
	}
	part := func(on bool, title string, lines []string, empty string) {
		if !on {
			return
		}
		r.Sections = append(r.Sections, title)
		text.WriteString(title + "\n")
		body.WriteString(h2(title))
		if len(lines) == 0 {
			lines = []string{empty}
		}
		list(lines)
	}

	newFrom, newTo, newBrief := 0, 0, ""
	if st.Digest.New {
		r.Sections = append(r.Sections, "New this week")
		newFrom = text.Len()
		text.WriteString("New this week\n")
		body.WriteString(h2("New this week"))
		if len(d.Arrived) == 0 {
			list([]string{"Nothing new this week."})
		} else {
			top := d.Arrived[:min(len(d.Arrived), digestTop)]
			// The posters in a row that wraps on a phone (inline blocks,
			// which mail apps draw; a table row would run off the screen).
			if s.ImageBase != "" {
				body.WriteString(`<div style="font-size:0;line-height:0">`)
				for _, t := range top {
					if t.Poster == "" {
						continue
					}
					img := `<img src="` + esc(strings.TrimRight(s.ImageBase, "/")+"/w185"+t.Poster) + `" width="` + strconv.Itoa(posterW) +
						`" height="` + strconv.Itoa(posterH) + `" alt="` + esc(t.Title) + `" style="display:block;border:0;border-radius:6px">`
					if u := s.link(ctx, t.Path); u != "" && t.Path != "" {
						img = `<a href="` + esc(u) + `">` + img + `</a>`
					}
					body.WriteString(`<div style="display:inline-block;vertical-align:top;margin:0 ` + strconv.Itoa(posterGap) + `px ` +
						strconv.Itoa(posterGap) + `px 0">` + img + `</div>`)
				}
				body.WriteString(`</div>`)
			}
			var lines []string
			for _, t := range top {
				lines = append(lines, t.Line())
				r.Cards = append(r.Cards, Card{Title: t.Title, Line: t.Detail(), Poster: t.Poster, URL: s.link(ctx, t.Path)})
			}
			list(lines)
			newBrief = "New this week: the " + strconv.Itoa(len(top)) + " below"
			if words := moreWords(d, top); words != "" {
				text.WriteString("  " + words)
				newBrief += ", " + words
				u := s.link(ctx, "/activity")
				if u != "" {
					text.WriteString(": " + u)
					newBrief += ": " + u
					words = `<a href="` + esc(u) + `" style="color:` + inkBrass + `">` + esc(words) + `</a>`
				} else {
					words = esc(words)
				}
				text.WriteString("\n\n")
				body.WriteString(`<p style="margin:6px 0 0;font:14px/1.6 ` + inkSans + `;color:` + inkText2 + `">` + words + `</p>`)
			}
		}
	}
	newTo = text.Len()
	part(st.Digest.Next, "Coming this week", d.Next, "Nothing due this week.")
	want := d.Want
	if d.WantTotal > len(want) {
		want = append(append([]string(nil), want...), fmt.Sprintf("and %d more", d.WantTotal-len(d.Want)))
	}
	part(st.Digest.Want, fmt.Sprintf("Still wanted (%d)", d.WantTotal), want, "Nothing missing.")
	part(st.Digest.Sys, "Disk and health", d.Sys, "All healthy.")
	if len(r.Sections) == 0 {
		text.WriteString("Every part of the digest is switched off.\n")
	}
	r.Text = strings.TrimSpace(text.String())
	r.TextBesideCards = r.Text
	if newBrief != "" {
		all := text.String()
		r.TextBesideCards = strings.TrimSpace(all[:newFrom] + newBrief + "\n\n" + all[newTo:])
	}

	// The lockup: the app's own sofa when the owner gave its address, then
	// the name, "arr" in brass italic (F28).
	var lockup strings.Builder
	if u := s.link(ctx, "/icons/icon-192.png"); u != "" {
		lockup.WriteString(`<img src="` + esc(u) + `" width="28" height="28" alt="" style="vertical-align:middle;border:0;margin-right:8px">`)
	}
	lockup.WriteString(`<span style="font:600 17px ` + inkSerif + `;color:` + inkText + `;vertical-align:middle">stay<i style="color:` +
		inkBrass + `">arr</i>while</span>`)
	r.HTML = `<div style="background:` + inkBg + `;color:` + inkText + `;padding:28px 24px 32px;font:15px/1.5 ` + inkSans + `">` +
		`<div style="max-width:600px;margin:0 auto">` +
		`<div style="padding-bottom:16px;border-bottom:1px solid ` + inkLine + `">` + lockup.String() + `</div>` +
		`<h1 style="font:600 26px/1.25 ` + inkSerif + `;color:` + inkText + `;margin:20px 0 6px">Your week · ` + esc(weekWords(now)) + `</h1>` +
		`<p style="margin:0;font:15px/1.5 ` + inkSans + `;color:` + inkText2 + `">` + esc(counts) + `</p>` +
		body.String() +
		`<p style="margin:32px 0 0;font:12px/1.5 ` + inkSans + `;color:` + inkMuted + `">Sent by StayArrwhile. Change what the digest says, or when, under Notifications.</p>` +
		`</div></div>`
	return r, nil
}

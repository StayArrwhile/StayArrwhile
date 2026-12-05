package autopilot

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/stayarrwhile/stayarrwhile/internal/subtitles"
)

// subtitlesKey is the one card for searches a provider keeps refusing.
const subtitlesKey = "subtitles:refused"

// SubtitleRefused is told a subtitle search a provider refused twice in a
// row with the same words (subtitles.Service.Refused; field notes item 68).
// Unless the healing is Off, it takes it over: the search stops being
// retried every few hours, and one card names every title it stopped, with
// the provider's words and the next step.
func (s *Service) SubtitleRefused(ctx context.Context, r subtitles.FileRef, lang, detail string) bool {
	if s.Load(ctx).Imports.Mode == Off {
		return false
	}
	line := fmt.Sprintf("%s · %s: refused twice in a row", r.Label(), subtitles.LanguageName(lang))
	tried := []string{}
	if old, err := s.DB.Q.GetAutopilotCardByKey(ctx, subtitlesKey); err == nil {
		_ = json.Unmarshal([]byte(old.TriedJson), &tried)
	}
	known := false
	for _, t := range tried {
		known = known || t == line
	}
	if !known {
		tried = append(tried, line)
		if len(tried) > 12 {
			tried = tried[len(tried)-12:]
		}
	}
	n := len(tried)
	s.raise(ctx, Card{Key: subtitlesKey, Area: AreaSubtitles,
		Title: plural(n, "A subtitle search keeps being refused", "Subtitle searches keep being refused"),
		Detail: strings.TrimSuffix(detail, ".") + fmt.Sprintf(". %s no longer searched every few hours, so the refusals stop piling up.",
			plural(n, "That title is", "Those titles are")),
		NextStep: "Check the API key on opensubtitles.com (your API consumers: its allowed domains), then test it under Connections · Subtitle providers and choose Try again. A search by hand on the title still works.",
		Href:     "/settings/connections#subtitle-providers",
		Tried:    tried,
		Choices:  []Choice{{Action: "retry", Label: "Try again", Primary: true}, {Action: "open", Label: "Open Connections"}}})
	if !known {
		kind, id := "film", r.FilmID
		if r.Kind == "episode" {
			kind, id = "series", r.SeriesID
		}
		s.note(ctx, Entry{Area: AreaSubtitles, ItemKind: kind, ItemID: id, Title: r.Label(), Action: ActStopped, Outcome: Waiting,
			Reason: "Refused twice in a row (" + strings.TrimSuffix(detail, ".") + "): no longer searched on a schedule until you try again.",
			Detail: subtitles.LanguageName(lang)})
	}
	return true
}

// resolveSubtitles acts on the refused-searches card: Try again puts the
// stopped searches back on the schedule and searches now; Open is a link.
func (s *Service) resolveSubtitles(ctx context.Context, c Card, action string) error {
	if action != "retry" {
		return nil
	}
	if s.ResumeSubtitles == nil {
		s.drop(ctx, c.Key)
		return nil
	}
	n, err := s.ResumeSubtitles(ctx)
	if err != nil {
		return err
	}
	s.drop(ctx, c.Key)
	s.note(ctx, Entry{Area: AreaSubtitles, Title: c.Title, Action: ActResolved,
		Reason: fmt.Sprintf("You chose Try again: %d %s back on the schedule, searching now.", n, plural(int(n), "search is", "searches are"))})
	return nil
}

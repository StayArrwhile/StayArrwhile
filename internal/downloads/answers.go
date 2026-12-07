package downloads

import (
	"encoding/json"
	"errors"
	"slices"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
)

// A person's answers on a held import's cards (Import anyway, Replace
// anyway, Replace without keeping the old file) belong to the download, not
// to one try of its import: Try again, the autopilot's own retry and an
// import queued again after a restart all carry them. They are kept in
// blocked_json: in the card while it is held, and alone while it is tried
// again (the queue shows a card only for a held download).

// Answered are the cards a person answered for d, by code, in order.
func Answered(d dbgen.Download) []string {
	var b struct {
		Answered []string `json:"answered"`
	}
	_ = json.Unmarshal([]byte(d.BlockedJson), &b)
	return b.Answered
}

// Answers is the blocked_json a download carries while it isn't held: its
// answers alone ("" when there are none).
func Answers(answered []string) string {
	if len(answered) == 0 {
		return ""
	}
	j, _ := json.Marshal(map[string][]string{"answered": answered})
	return string(j)
}

// WithAnswer is answered with code added once (none when code is "").
func WithAnswer(answered []string, code string) []string {
	if code == "" || slices.Contains(answered, code) {
		return answered
	}
	return append(slices.Clip(answered), code)
}

// ErrNotOffered is a button that isn't one of the choices of the card the
// download is held on now: the card changed since it was shown (another
// device answered it, or a try since raised another card). Nothing is
// answered: a button pressed on one card never answers another.
var ErrNotOffered = errors.New("that isn't one of the choices on the download's card")

// carried is the blocked_json d carries into its next try: its answers,
// and, when a person pressed one of its card's buttons (action), that
// card's code. ErrNotOffered when the card on record doesn't offer action.
func carried(d dbgen.Download, action string) (string, error) {
	answered := Answered(d)
	if action != "" {
		var b card
		_ = json.Unmarshal([]byte(d.BlockedJson), &b)
		if d.Status != "blocked" || b.Code == "" || !b.offers(action) {
			return "", ErrNotOffered
		}
		answered = WithAnswer(answered, b.Code)
	}
	return Answers(answered), nil
}

// card is a held download's card, as carried reads it.
type card struct {
	Code    string   `json:"code"`
	Choices []choice `json:"choices"`
}

type choice struct {
	Action string `json:"action"`
}

// offers reports whether the card has a button for action.
func (c card) offers(action string) bool {
	return slices.ContainsFunc(c.Choices, func(ch choice) bool { return ch.Action == action })
}

package downloads

import (
	"encoding/json"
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

// carried is the blocked_json d carries into its next try: the card's
// answers, and the card's own code when a person answered it (answer).
func carried(d dbgen.Download, answer bool) string {
	answered := Answered(d)
	if answer && d.Status == "blocked" {
		var b struct{ Code string }
		_ = json.Unmarshal([]byte(d.BlockedJson), &b)
		answered = WithAnswer(answered, b.Code)
	}
	return Answers(answered)
}

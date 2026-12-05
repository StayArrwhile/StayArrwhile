package subtitles

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Query is what a provider searches for: one library file and the
// languages still wanted for it.
type Query struct {
	Kind       string // film | episode
	Title      string // film or series title
	Year       int
	TMDbID     int64 // the film's, or the series'
	IMDbID     string
	Season     int
	Episode    int
	Languages  []string // ISO 639-1
	Hash       string   // MovieHash ("" if the file couldn't be read)
	Size       int64
	Release    string // the file's scene name, for scoring
	FileName   string
	HI         string // include | exclude | only
	ForcedOnly bool   // search forced (foreign parts) subtitles
}

// Candidate is a subtitle a provider offers.
type Candidate struct {
	Provider  string `json:"provider"`
	ID        string `json:"id"` // the provider's file id (what Download takes)
	Lang      string `json:"lang"`
	Release   string `json:"release"`
	FileName  string `json:"fileName"`
	HI        bool   `json:"hi"`
	Forced    bool   `json:"forced"`
	HashMatch bool   `json:"hashMatch"`
	Downloads int    `json:"downloads"`
	FromTrust bool   `json:"trusted"`
	AI        bool   `json:"machineTranslated"`
	Uploaded  int64  `json:"uploaded"`
	// Filled by Score.
	Score   int      `json:"score"`
	Matched []string `json:"matched"`
}

// Quota is a provider's download allowance.
type Quota struct {
	Total, Remaining int
	ResetAt          time.Time
}

// Provider is a subtitle source. OpenSubtitles.com is the first; others
// (Podnapisi, or sites described by Cardigann-like definitions such as
// Addic7ed) implement the same three calls.
type Provider interface {
	Name() string
	// Search lists candidates for q. Searching doesn't use the quota.
	Search(ctx context.Context, q Query) ([]Candidate, error)
	// Download fetches one candidate's subtitle bytes and reports the
	// quota left afterwards (Remaining -1 if the provider doesn't say).
	Download(ctx context.Context, c Candidate) ([]byte, Quota, error)
	// Check signs in and reports the quota.
	Check(ctx context.Context) (Quota, error)
}

// QuotaError means the provider's download allowance is used up until
// ResetAt.
type QuotaError struct {
	Provider string
	ResetAt  time.Time
	Message  string
}

func (e *QuotaError) Error() string {
	if e.ResetAt.IsZero() {
		return fmt.Sprintf("%s download quota used up", e.Provider)
	}
	return fmt.Sprintf("%s download quota used up until %s", e.Provider, e.ResetAt.UTC().Format("2006-01-02 15:04 UTC"))
}

// ErrAuth means the provider refused the API key or sign-in.
var ErrAuth = errors.New("sign-in refused")

// AuthError wraps ErrAuth with the provider's words. Call names the request
// that was refused ("sign-in", "search", "download", …; empty means the
// account): a refused search or download is that title's, a refused sign-in
// is the whole account's (field notes item 129, R5-2 and R5-4).
type AuthError struct {
	Message string
	Call    string
}

func (e *AuthError) Error() string { return e.Message }
func (e *AuthError) Unwrap() error { return ErrAuth }

// titleRefused reports whether err is a refusal of one title's search or
// download, rather than of the account's sign-in.
func titleRefused(err error) bool {
	var ae *AuthError
	return errors.As(err, &ae) && (ae.Call == "search" || ae.Call == "download")
}

// DownloadRefused reports whether err is a refusal of one subtitle's
// download: that title's, which doesn't rest the provider.
func DownloadRefused(err error) bool {
	var ae *AuthError
	return errors.As(err, &ae) && ae.Call == "download"
}

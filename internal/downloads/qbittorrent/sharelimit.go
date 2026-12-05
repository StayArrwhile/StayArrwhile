package qbittorrent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// Share-limit actions, as qBittorrent's preferences report max_ratio_act
// (ShareLimitAction in 5.x, MaxRatioAction before; the numbers are the
// same).
const (
	actStop        = 0
	actRemove      = 1
	actSuperSeed   = 2
	actRemoveFiles = 3
)

// ShareLimitRemoval says, in plain words, when qBittorrent removes finished
// torrents by itself, or "" when it doesn't. With "Remove torrent" (or
// "Remove torrent and its files") as the action of a ratio or seeding-time
// limit, a torrent can go before StayArrwhile imports it: the owner's
// Pluribus S01E09 lost its files 1.5 minutes after it finished (field
// notes item 113). StayArrwhile removes torrents itself after importing
// them, so "Stop torrent" is the action to use.
func (c *Client) ShareLimitRemoval(ctx context.Context) (string, error) {
	b, err := c.do(ctx, http.MethodGet, "/api/v2/app/preferences", nil)
	if err != nil {
		return "", err
	}
	var p struct {
		RatioEnabled    bool    `json:"max_ratio_enabled"`
		Ratio           float64 `json:"max_ratio"`
		SeedingEnabled  bool    `json:"max_seeding_time_enabled"`
		SeedingMin      int     `json:"max_seeding_time"`
		InactiveEnabled bool    `json:"max_inactive_seeding_time_enabled"`
		InactiveMin     int     `json:"max_inactive_seeding_time"`
		Action          int     `json:"max_ratio_act"`
	}
	if err := json.Unmarshal(b, &p); err != nil {
		return "", fmt.Errorf("qBittorrent sent unexpected preferences: %w", err)
	}
	if p.Action != actRemove && p.Action != actRemoveFiles {
		return "", nil
	}
	var when []string
	if p.SeedingEnabled {
		when = append(when, "after "+minutes(p.SeedingMin)+" of seeding")
	}
	if p.InactiveEnabled {
		when = append(when, "after "+minutes(p.InactiveMin)+" without seeding")
	}
	if p.RatioEnabled {
		when = append(when, fmt.Sprintf("at a ratio of %g", p.Ratio))
	}
	if len(when) == 0 {
		return "", nil
	}
	what := "finished torrents"
	if p.Action == actRemoveFiles {
		what = "finished torrents and their files"
	}
	return fmt.Sprintf("qBittorrent removes %s %s, which can be before StayArrwhile imports them. "+
		"Set the share limit's action to Stop torrent in qBittorrent's Options › BitTorrent: StayArrwhile removes each torrent itself once it is imported and has stopped seeding.",
		what, strings.Join(when, " or ")), nil
}

func minutes(m int) string {
	switch {
	case m == 1:
		return "1 minute"
	case m < 120:
		return fmt.Sprintf("%d minutes", m)
	case m%60 == 0:
		return fmt.Sprintf("%d hours", m/60)
	}
	return fmt.Sprintf("%d h %d min", m/60, m%60)
}

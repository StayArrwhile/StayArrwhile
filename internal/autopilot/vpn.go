package autopilot

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads"
	"github.com/stayarrwhile/stayarrwhile/internal/httpx"
)

// The VPN guard (F15): if the VPN drops, torrents would carry on over the
// owner's own connection. It looks without asking anything outside the
// box: a network interface StayArrwhile sees, and the interface the
// download client is bound to. Only if the owner types in an address does
// it also ask that address for the public IP (off by default, and named
// on the privacy page). Warn only says so; Pause automatically pauses
// every torrent while the VPN is down and resumes exactly those once it is
// back.

// NetInterface is a network interface StayArrwhile sees.
type NetInterface struct {
	Name    string
	Up      bool
	HasAddr bool
}

// VPNCheck is one way of telling, and what it saw.
type VPNCheck struct {
	Name   string `json:"name"`
	State  string `json:"state"` // up | down | unknown
	Detail string `json:"detail"`
}

// VPNStatus is what the VPN guard last saw.
type VPNStatus struct {
	State     string     `json:"state"` // off | up | down | unknown
	Down      bool       `json:"down"`
	Paused    int        `json:"paused"`
	Reason    string     `json:"reason"`
	CheckedAt int64      `json:"checkedAt"`
	Checks    []VPNCheck `json:"checks"`
}

const (
	vpnUp      = "up"
	vpnDown    = "down"
	vpnUnknown = "unknown"
)

// VPN returns what the guard last saw.
func (s *Service) VPN() VPNStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.vpn
	if v.State == "" {
		v.State = Off
	}
	if v.Checks == nil {
		v.Checks = []VPNCheck{}
	}
	return v
}

// vpnTick looks at the VPN when a look is due (Run, every tick).
func (s *Service) vpnTick(ctx context.Context) {
	st := s.Load(ctx).VPN
	if st.Mode == Off {
		s.vpnOff(ctx)
		return
	}
	s.mu.Lock()
	due := s.vpnLast.IsZero() || s.Clock.Now().Sub(s.vpnLast) >= time.Duration(st.CheckS)*time.Second
	s.mu.Unlock()
	if due {
		s.CheckVPN(ctx)
	}
}

// vpnOff records the guard as off; torrents it paused stay paused until
// the owner says (a card), since the VPN may still be down.
func (s *Service) vpnOff(ctx context.Context) {
	s.mu.Lock()
	was := s.vpn.State
	s.vpn = VPNStatus{State: Off, Checks: []VPNCheck{}, CheckedAt: s.Clock.Now().UnixMilli()}
	s.mu.Unlock()
	if was == Off || was == "" {
		return
	}
	s.changed()
	if n, _ := s.DB.Q.CountVPNPaused(ctx); n > 0 {
		s.raise(ctx, Card{Key: "vpn:paused", Area: AreaVPN, Title: fmt.Sprintf("%d %s paused by the VPN guard", n, plural(int(n), "torrent is", "torrents are")),
			Detail:   "The VPN guard was switched off while it had torrents paused. They stay paused until you say: the VPN may still be down.",
			NextStep: "Resume them once the VPN is up, or turn the guard back on and it resumes them itself.",
			Href:     "/settings/autopilot#vpn",
			Choices:  []Choice{{Action: "resume", Label: "Resume them", Primary: true}, {Action: "open", Label: "Open the VPN guard"}}})
	}
}

// CheckVPN looks now and acts as the guard's mode says.
func (s *Service) CheckVPN(ctx context.Context) VPNStatus {
	st := s.Load(ctx).VPN
	now := s.Clock.Now()
	s.mu.Lock()
	s.vpnLast = now
	prev := s.vpn
	s.mu.Unlock()
	if st.Mode == Off {
		s.vpnOff(ctx)
		return s.VPN()
	}
	checks := s.vpnChecks(ctx, st)
	state, reason := vpnState(checks)
	v := VPNStatus{State: state, Down: state == vpnDown, Reason: reason, CheckedAt: now.UnixMilli(), Checks: checks}
	// Down first, so a grab in the meantime is paused as it arrives.
	s.mu.Lock()
	s.vpn.Down = v.Down
	s.mu.Unlock()
	switch {
	case v.Down && st.Mode == Auto:
		s.pauseAll(ctx, reason, prev.State != vpnDown)
	case v.Down && prev.State != vpnDown:
		s.note(ctx, Entry{Area: AreaVPN, Title: "VPN guard", Action: ActWarned, Outcome: Waiting,
			Reason: "The VPN is down: " + reason + ". Torrents are still running (Warn only)."})
	case state == vpnUp:
		s.resumeAll(ctx)
	}
	n, _ := s.DB.Q.CountVPNPaused(ctx)
	v.Paused = int(n)
	if v.Down && st.Mode == Auto {
		v.Reason = reason + ". Torrents are paused until it is back."
	} else if v.Down {
		v.Reason = reason + ". Torrents are still running: the guard is on Warn only."
	}
	s.mu.Lock()
	s.vpn = v
	s.mu.Unlock()
	if prev.State != v.State || prev.Paused != v.Paused {
		s.Log.Info("vpn guard", "state", v.State, "paused", v.Paused, "reason", reason)
		s.changed()
	}
	return v
}

// vpnState: down if any check says so, up if one says up and none down.
func vpnState(checks []VPNCheck) (string, string) {
	up := ""
	for _, c := range checks {
		if c.State == vpnDown {
			return vpnDown, c.Detail
		}
		if c.State == vpnUp && up == "" {
			up = c.Detail
		}
	}
	if up != "" {
		return vpnUp, up
	}
	if len(checks) == 0 {
		return vpnUnknown, "No way to tell is set up"
	}
	return vpnUnknown, checks[0].Detail
}

// vpnChecks runs the ways of telling the owner chose.
func (s *Service) vpnChecks(ctx context.Context, st VPN) []VPNCheck {
	var out []VPNCheck
	if st.Interface != "" {
		out = append(out, s.checkInterface(st.Interface))
	}
	if st.ClientInterface && s.Downloads != nil {
		for _, b := range s.Downloads.Bindings(ctx) {
			c := VPNCheck{Name: b.Client + "'s network interface", State: vpnUnknown}
			switch {
			case !b.Supported:
				c.Detail = b.Client + " can't say which interface it uses"
			case b.Err != nil:
				c.Detail = b.Client + " didn't answer: " + b.Err.Error()
			case b.Binding.Interface == "":
				c.Detail = b.Client + " isn't bound to an interface (Advanced · Network interface is \"Any\"), so it can't tell"
			case !b.Binding.Present:
				c.State, c.Detail = vpnDown, b.Client+"'s interface "+b.Binding.Interface+" is gone"
			case len(b.Binding.Addresses) == 0:
				c.State, c.Detail = vpnDown, b.Client+"'s interface "+b.Binding.Interface+" has no address"
			default:
				c.State, c.Detail = vpnUp, b.Client+" is on "+b.Binding.Interface+" ("+strings.Join(b.Binding.Addresses, ", ")+")"
			}
			out = append(out, c)
		}
	}
	if st.IPCheckURL != "" {
		out = append(out, s.checkPublicIP(ctx, st.IPCheckURL, st.HomeIP))
	}
	return out
}

// checkInterface looks at an interface on this box.
func (s *Service) checkInterface(name string) VPNCheck {
	c := VPNCheck{Name: "Interface " + name, State: vpnUnknown}
	list := s.Interfaces
	if list == nil {
		list = systemInterfaces
	}
	ifs, err := list()
	if err != nil {
		c.Detail = "The network interfaces couldn't be read: " + err.Error()
		return c
	}
	for _, i := range ifs {
		if i.Name != name {
			continue
		}
		switch {
		case !i.Up:
			c.State, c.Detail = vpnDown, "Interface "+name+" is down"
		case !i.HasAddr:
			c.State, c.Detail = vpnDown, "Interface "+name+" has no address"
		default:
			c.State, c.Detail = vpnUp, "Interface "+name+" is up"
		}
		return c
	}
	c.State, c.Detail = vpnDown, "Interface "+name+" is gone"
	return c
}

func systemInterfaces() ([]NetInterface, error) {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	out := make([]NetInterface, 0, len(ifs))
	for _, i := range ifs {
		addrs, _ := i.Addrs()
		out = append(out, NetInterface{Name: i.Name, Up: i.Flags&net.FlagUp != 0, HasAddr: len(addrs) > 0})
	}
	return out, nil
}

// checkPublicIP asks the owner's own address check for the public IP
// (the one outside call, and only when the owner set it).
func (s *Service) checkPublicIP(ctx context.Context, u, home string) VPNCheck {
	c := VPNCheck{Name: "Address check", State: vpnUnknown}
	hc := s.HTTP
	if hc == nil {
		hc = httpx.NewClient(10*time.Second, true)
	}
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, u, nil)
	if err != nil {
		c.Detail = "The address check isn't a usable address"
		return c
	}
	resp, err := httpx.Do(hc, nil, "", req)
	if err != nil {
		c.Detail = "The address check didn't answer"
		return c
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	ip := parseIP(b)
	if ip == nil {
		c.Detail = "The address check didn't answer with an IP address"
		return c
	}
	// The addresses themselves stay out of the words (and so out of the
	// log): whether it is the home one is all the guard needs.
	if h := net.ParseIP(strings.TrimSpace(home)); h != nil && h.Equal(ip) {
		c.State, c.Detail = vpnDown, "The address check sees your home address"
		return c
	}
	c.State, c.Detail = vpnUp, "The address check sees an address that isn't your home one"
	return c
}

// parseIP reads an IP from plain text or a JSON {"ip": "…"}.
func parseIP(b []byte) net.IP {
	t := strings.TrimSpace(string(b))
	if ip := net.ParseIP(t); ip != nil {
		return ip
	}
	var j struct {
		IP string `json:"ip"`
	}
	if json.Unmarshal(b, &j) == nil {
		return net.ParseIP(strings.TrimSpace(j.IP))
	}
	return nil
}

// pauseAll pauses every running torrent and remembers them.
func (s *Service) pauseAll(ctx context.Context, reason string, first bool) {
	paused, failed := s.Downloads.PauseTorrents(ctx) // records each in vpn_paused
	if first || len(paused) > 0 || len(failed) > 0 {
		e := Entry{Area: AreaVPN, Title: "VPN guard", Action: ActPaused, Outcome: Waiting,
			Reason: fmt.Sprintf("The VPN is down: %s. %d %s paused.", reason, len(paused), plural(len(paused), "torrent", "torrents"))}
		if len(failed) > 0 {
			e.Outcome, e.Detail = Failed, strings.Join(failed, "; ")
		}
		s.note(ctx, e)
	}
}

// resumeAll resumes the torrents the guard paused.
func (s *Service) resumeAll(ctx context.Context) {
	rows, err := s.DB.Q.ListVPNPaused(ctx)
	if err != nil || len(rows) == 0 {
		return
	}
	var failed []string
	for _, r := range rows {
		if err := s.Downloads.ResumeTorrent(ctx, downloads.TorrentRef{ClientID: r.ClientID, Hash: r.Hash, Title: r.Title}); err != nil {
			failed = append(failed, err.Error())
			continue
		}
		_ = s.DB.Q.DeleteVPNPaused(ctx, dbgen.DeleteVPNPausedParams{ClientID: r.ClientID, Hash: r.Hash})
	}
	e := Entry{Area: AreaVPN, Title: "VPN guard", Action: ActResumed,
		Reason: fmt.Sprintf("The VPN is back: %d %s resumed.", len(rows)-len(failed), plural(len(rows)-len(failed), "torrent", "torrents"))}
	if len(failed) > 0 {
		e.Outcome, e.Detail = Failed, strings.Join(failed, "; ")
	}
	s.note(ctx, e)
	s.drop(ctx, "vpn:paused")
}

// AfterAdd pauses a new grab while the VPN is down (downloads.AfterAdd).
func (s *Service) AfterAdd(ctx context.Context, cfg dbgen.DownloadClient, id, title string) {
	if v := s.VPN(); !v.Down || s.Load(ctx).VPN.Mode != Auto || cfg.Kind != "qbittorrent" {
		return
	}
	if err := s.Downloads.PauseTorrent(ctx, cfg, id, title); err != nil { // records it in vpn_paused
		s.Log.Warn("pause a new grab while the VPN is down", "title", title, "err", err)
		return
	}
	s.note(ctx, Entry{Area: AreaVPN, Title: title, Action: ActPaused, Outcome: Waiting,
		Reason: "Grabbed while the VPN is down, so it was paused at once; it starts when the VPN is back."})
}

// resolveVPN acts on the guard's card: Resume them (the guard was switched
// off with torrents paused).
func (s *Service) resolveVPN(ctx context.Context, c Card, action string) {
	if action == "resume" {
		s.resumeAll(ctx)
		s.drop(ctx, c.Key)
	}
}

package system

import (
	"context"
	"os"
	"runtime"
	"runtime/metrics"
	"strconv"
	"strings"
	"sync"
	"time"
)

// CPU is one CPU reading.
type CPU struct {
	Percent float64   // of the cores this process may use, 0–100
	Cores   float64   // cgroup quota in cores, else the machine's cores
	Peak    float64   // highest minute in the last 24 h
	PeakAt  time.Time // when that was
	Known   bool      // false until two readings exist
}

// Sampler keeps CPU readings: the latest (every Every) and the peak of each
// minute for the last 24 hours. It reads cgroup v2 numbers in Docker and the
// Go runtime's CPU estimate elsewhere.
type Sampler struct {
	Every time.Duration // default 10 s
	Now   func() time.Time

	mu       sync.Mutex
	lastUsec int64
	lastAt   time.Time
	current  float64
	known    bool
	minutes  [1440]minute
}

type minute struct {
	at  time.Time
	max float64
}

// NewSampler returns a sampler using the wall clock.
func NewSampler() *Sampler { return &Sampler{Every: 10 * time.Second, Now: time.Now} }

// Run samples until ctx ends.
func (s *Sampler) Run(ctx context.Context) {
	s.sample()
	t := time.NewTicker(s.Every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.sample()
		}
	}
}

func (s *Sampler) sample() {
	usec := cpuUsec()
	now := s.Now()
	cores := Cores()
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.lastAt.IsZero() && now.After(s.lastAt) && usec >= s.lastUsec {
		wall := float64(now.Sub(s.lastAt).Microseconds())
		pct := float64(usec-s.lastUsec) / (wall * cores) * 100
		pct = min(max(pct, 0), 100)
		s.current, s.known = pct, true
		slot := &s.minutes[(now.Unix()/60)%int64(len(s.minutes))]
		if !slot.at.Truncate(time.Minute).Equal(now.Truncate(time.Minute)) {
			*slot = minute{at: now, max: pct}
		} else if pct > slot.max {
			slot.max, slot.at = pct, now
		}
	}
	s.lastUsec, s.lastAt = usec, now
}

// Read returns the latest reading and the 24-hour peak.
func (s *Sampler) Read() CPU {
	now := s.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	c := CPU{Percent: s.current, Cores: Cores(), Known: s.known}
	for _, m := range s.minutes {
		if m.at.IsZero() || now.Sub(m.at) > 24*time.Hour {
			continue
		}
		if m.max > c.Peak {
			c.Peak, c.PeakAt = m.max, m.at
		}
	}
	return c
}

// cpuUsec is the CPU time this process (or its container) has used.
func cpuUsec() int64 {
	if b, err := os.ReadFile("/sys/fs/cgroup/cpu.stat"); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			if v, ok := strings.CutPrefix(line, "usage_usec "); ok {
				if n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil {
					return n
				}
			}
		}
	}
	// The Go runtime's estimate: available CPU time minus idle time.
	samples := []metrics.Sample{{Name: "/cpu/classes/total:cpu-seconds"}, {Name: "/cpu/classes/idle:cpu-seconds"}}
	metrics.Read(samples)
	if samples[0].Value.Kind() != metrics.KindFloat64 || samples[1].Value.Kind() != metrics.KindFloat64 {
		return 0
	}
	return int64((samples[0].Value.Float64() - samples[1].Value.Float64()) * 1e6)
}

// Cores is the CPU this process may use: the cgroup quota, else the cores
// the Go runtime sees.
func Cores() float64 {
	if b, err := os.ReadFile("/sys/fs/cgroup/cpu.max"); err == nil {
		f := strings.Fields(string(b))
		if len(f) == 2 && f[0] != "max" {
			q, err1 := strconv.ParseFloat(f[0], 64)
			p, err2 := strconv.ParseFloat(f[1], 64)
			if err1 == nil && err2 == nil && p > 0 && q > 0 {
				return q / p
			}
		}
	}
	return float64(runtime.NumCPU())
}

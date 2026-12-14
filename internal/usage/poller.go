package usage

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// ManualGap is the least time between two reads of one provider when the
// user presses refresh. The timer never reads faster than the interval.
const ManualGap = time.Minute

// BackingOff is implemented by a provider that must not be read before a
// time, for example after a 429.
type BackingOff interface {
	NotBefore() time.Time
}

// Stateful is implemented by a provider with state worth keeping across
// restarts, for example its back-off.
type Stateful interface {
	SaveState() json.RawMessage
	LoadState(json.RawMessage)
}

type schedule struct {
	LastAttempt time.Time `json:"lastAttempt"`
	Next        time.Time `json:"next"`
}

type cacheEntry struct {
	Report   *Report         `json:"report,omitempty"`
	Schedule schedule        `json:"schedule"`
	State    json.RawMessage `json:"state,omitempty"`
}

type cacheFile struct {
	Version   int                   `json:"version"`
	Providers map[string]cacheEntry `json:"providers"`
}

// Poller reads every provider on its own schedule. The last reports and the
// schedule are kept in a cache file, so a restart neither loses the numbers
// nor reads the services again early.
type Poller struct {
	providers []Provider
	interval  func() time.Duration
	onUpdate  func(Snapshot)
	cachePath string

	mu         sync.Mutex
	reports    map[string]Report
	sched      map[string]*schedule
	refreshing map[string]bool
	kick       chan struct{}
}

// NewPoller makes a poller. An empty cachePath keeps nothing on disk.
func NewPoller(providers []Provider, interval func() time.Duration, cachePath string, onUpdate func(Snapshot)) *Poller {
	p := &Poller{
		providers:  providers,
		interval:   interval,
		onUpdate:   onUpdate,
		cachePath:  cachePath,
		reports:    map[string]Report{},
		sched:      map[string]*schedule{},
		refreshing: map[string]bool{},
		kick:       make(chan struct{}, 1),
	}
	now := time.Now()
	for _, pr := range providers {
		p.sched[pr.ID()] = &schedule{Next: now}
	}
	p.load()
	return p
}

// DefaultCachePath is ~/.cache/usage-stats/state.json.
func DefaultCachePath() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "usage-stats", "state.json")
}

// Run reads providers as they fall due, until ctx ends.
func (p *Poller) Run(ctx context.Context) {
	for {
		if due := p.due(time.Now()); len(due) > 0 {
			p.fetch(ctx, due)
			continue
		}
		p.emit()
		timer := time.NewTimer(p.untilNext(time.Now()))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		case <-p.kick:
			timer.Stop()
		}
	}
}

// Refresh reads now every provider that may be read: not backing off and
// not read in the last ManualGap. It returns the ids it skipped.
func (p *Poller) Refresh() []string {
	now := time.Now()
	var skipped []string
	p.mu.Lock()
	for _, pr := range p.providers {
		s := p.sched[pr.ID()]
		if now.Sub(s.LastAttempt) < ManualGap || now.Before(notBefore(pr)) {
			skipped = append(skipped, pr.ID())
			continue
		}
		s.Next = now
	}
	p.mu.Unlock()
	p.wake()
	return skipped
}

// Reschedule applies a changed interval to the next reads.
func (p *Poller) Reschedule() {
	p.mu.Lock()
	for _, pr := range p.providers {
		s := p.sched[pr.ID()]
		s.Next = p.nextAfter(pr, s.LastAttempt)
		if r, ok := p.reports[pr.ID()]; ok {
			r.NextAt = s.Next
			p.reports[pr.ID()] = r
		}
	}
	p.mu.Unlock()
	p.wake()
}

func (p *Poller) Snapshot() Snapshot {
	p.mu.Lock()
	defer p.mu.Unlock()
	s := Snapshot{}
	for _, pr := range p.providers {
		id := pr.ID()
		if r, ok := p.reports[id]; ok {
			s.Reports = append(s.Reports, r)
		}
		if p.refreshing[id] {
			s.Refreshing = true
		}
		if next := p.sched[id].Next; s.NextRefresh.IsZero() || next.Before(s.NextRefresh) {
			s.NextRefresh = next
		}
	}
	return s
}

func (p *Poller) wake() {
	select {
	case p.kick <- struct{}{}:
	default:
	}
}

func notBefore(pr Provider) time.Time {
	if b, ok := pr.(BackingOff); ok {
		return b.NotBefore()
	}
	return time.Time{}
}

// nextAfter is the next read after an attempt at last: one interval later,
// or when the provider's back-off ends.
func (p *Poller) nextAfter(pr Provider, last time.Time) time.Time {
	next := last.Add(p.interval())
	if nb := notBefore(pr); nb.After(next) {
		next = nb
	}
	return next
}

func (p *Poller) due(now time.Time) []Provider {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []Provider
	for _, pr := range p.providers {
		if !p.sched[pr.ID()].Next.After(now) {
			out = append(out, pr)
		}
	}
	return out
}

func (p *Poller) untilNext(now time.Time) time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	wait := time.Hour
	for _, s := range p.sched {
		wait = min(wait, s.Next.Sub(now))
	}
	return max(wait, time.Second)
}

func (p *Poller) fetch(ctx context.Context, due []Provider) {
	p.mu.Lock()
	for _, pr := range due {
		p.refreshing[pr.ID()] = true
	}
	p.mu.Unlock()
	p.emit()

	var wg sync.WaitGroup
	results := make([]Report, len(due))
	for i, pr := range due {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i] = pr.Fetch(ctx)
		}()
	}
	wg.Wait()

	now := time.Now()
	p.mu.Lock()
	for i, pr := range due {
		r := results[i]
		prev, had := p.reports[r.ID]
		// A failed read keeps the last good numbers on screen, marked by the
		// status and message (see Report.Stale).
		if r.Status != StatusOK && had && len(r.Limits) == 0 {
			r.Limits = prev.Limits
			r.Resets = prev.Resets
			r.Balances = prev.Balances
			if r.Plan == "" {
				r.Plan = prev.Plan
			}
			r.UpdatedAt = prev.UpdatedAt
		}
		r.setLevels()
		s := p.sched[pr.ID()]
		s.LastAttempt = now
		s.Next = p.nextAfter(pr, now)
		r.NextAt = s.Next
		p.reports[r.ID] = r
		p.refreshing[pr.ID()] = false
	}
	p.mu.Unlock()
	p.save()
}

func (p *Poller) emit() {
	if p.onUpdate != nil {
		p.onUpdate(p.Snapshot())
	}
}

func (p *Poller) load() {
	if p.cachePath == "" {
		return
	}
	raw, err := os.ReadFile(p.cachePath)
	if err != nil {
		return
	}
	var c cacheFile
	if json.Unmarshal(raw, &c) != nil || c.Version != 1 {
		return
	}
	now := time.Now()
	for _, pr := range p.providers {
		e, ok := c.Providers[pr.ID()]
		if !ok {
			continue
		}
		if st, ok := pr.(Stateful); ok && len(e.State) > 0 {
			st.LoadState(e.State)
		}
		s := p.sched[pr.ID()]
		s.LastAttempt = e.Schedule.LastAttempt
		// Never later than the interval allows (it may have been shortened),
		// never earlier than the back-off.
		s.Next = p.nextAfter(pr, s.LastAttempt)
		if s.Next.Before(now) {
			s.Next = now
		}
		if e.Report != nil {
			r := *e.Report
			r.setLevels()
			r.NextAt = s.Next
			p.reports[pr.ID()] = r
		}
	}
}

func (p *Poller) save() {
	if p.cachePath == "" {
		return
	}
	p.mu.Lock()
	c := cacheFile{Version: 1, Providers: map[string]cacheEntry{}}
	for _, pr := range p.providers {
		e := cacheEntry{Schedule: *p.sched[pr.ID()]}
		if r, ok := p.reports[pr.ID()]; ok {
			e.Report = &r
		}
		if st, ok := pr.(Stateful); ok {
			e.State = st.SaveState()
		}
		c.Providers[pr.ID()] = e
	}
	p.mu.Unlock()
	raw, err := json.Marshal(c)
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(p.cachePath), 0o700); err != nil {
		return
	}
	tmp := p.cachePath + ".tmp"
	if os.WriteFile(tmp, raw, 0o600) == nil {
		_ = os.Rename(tmp, p.cachePath)
	}
}

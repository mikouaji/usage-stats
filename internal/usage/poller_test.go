package usage

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"
)

type countingProvider struct {
	id string

	mu        sync.Mutex
	calls     int
	notBefore time.Time
}

func (c *countingProvider) ID() string { return c.id }

func (c *countingProvider) Fetch(context.Context) Report {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls++
	return Report{ID: c.id, Name: c.id, Status: StatusOK, UpdatedAt: time.Now()}
}

func (c *countingProvider) NotBefore() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.notBefore
}

func (c *countingProvider) SaveState() json.RawMessage {
	raw, _ := json.Marshal(c.NotBefore())
	return raw
}

func (c *countingProvider) LoadState(raw json.RawMessage) {
	c.mu.Lock()
	defer c.mu.Unlock()
	_ = json.Unmarshal(raw, &c.notBefore)
}

func (c *countingProvider) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls
}

func threeMinutes() time.Duration { return 3 * time.Minute }

func TestRefreshDoesNotForceAReadDuringBackoffOrRightAfterARead(t *testing.T) {
	waiting := &countingProvider{id: "claude", notBefore: time.Now().Add(10 * time.Minute)}
	fresh := &countingProvider{id: "opencode"}
	p := NewPoller([]Provider{waiting, fresh}, threeMinutes, "", nil)

	// First read: the back-off moves claude's next read to its end.
	p.fetch(context.Background(), p.due(time.Now()))
	if fresh.count() != 1 {
		t.Fatalf("opencode read %d times", fresh.count())
	}
	if next := p.Snapshot().Reports[0].NextAt; next.Before(waiting.NotBefore()) {
		t.Errorf("claude next read %v is before its back-off ends %v", next, waiting.NotBefore())
	}

	skipped := p.Refresh()
	if !slices.Contains(skipped, "claude") || !slices.Contains(skipped, "opencode") {
		t.Errorf("refresh skipped %v, want both (back-off, read a moment ago)", skipped)
	}
	if due := p.due(time.Now()); len(due) != 0 {
		t.Errorf("refresh made %d providers due", len(due))
	}

	// A minute later opencode may be read again; claude still waits.
	p.sched["opencode"].LastAttempt = time.Now().Add(-ManualGap)
	if skipped := p.Refresh(); !slices.Equal(skipped, []string{"claude"}) {
		t.Errorf("refresh skipped %v, want [claude]", skipped)
	}
}

func TestRestartKeepsScheduleReportsAndBackoff(t *testing.T) {
	cache := filepath.Join(t.TempDir(), "state.json")
	backoff := time.Now().Add(20 * time.Minute).Truncate(time.Second)
	first := &countingProvider{id: "claude", notBefore: backoff}
	p := NewPoller([]Provider{first}, threeMinutes, cache, nil)
	p.fetch(context.Background(), p.due(time.Now()))

	// The app restarts.
	again := &countingProvider{id: "claude"}
	p2 := NewPoller([]Provider{again}, threeMinutes, cache, nil)
	if !again.NotBefore().Equal(backoff) {
		t.Errorf("back-off after restart %v, want %v", again.NotBefore(), backoff)
	}
	if due := p2.due(time.Now()); len(due) != 0 {
		t.Errorf("restart made %d providers due right away", len(due))
	}
	if r := p2.Snapshot().Reports; len(r) != 1 || r[0].ID != "claude" {
		t.Errorf("reports after restart %+v", r)
	}
}

func TestRestartAfterTheIntervalReadsAtOnce(t *testing.T) {
	cache := filepath.Join(t.TempDir(), "state.json")
	p := NewPoller([]Provider{&countingProvider{id: "opencode"}}, threeMinutes, cache, nil)
	p.fetch(context.Background(), p.due(time.Now()))
	// Make the saved read 10 minutes old. Save keeps a newer entry already on
	// disk, so start from an empty cache.
	p.sched["opencode"].LastAttempt = time.Now().Add(-10 * time.Minute)
	if err := os.Remove(cache); err != nil {
		t.Fatal(err)
	}
	p.save()

	p2 := NewPoller([]Provider{&countingProvider{id: "opencode"}}, threeMinutes, cache, nil)
	if due := p2.due(time.Now()); len(due) != 1 {
		t.Errorf("due %d, want 1", len(due))
	}
}

type flakyProvider struct {
	fail         bool
	unconfigured bool
}

func (f *flakyProvider) ID() string { return "claude" }

func (f *flakyProvider) Fetch(context.Context) Report {
	if f.unconfigured {
		return Report{ID: "claude", Status: StatusUnconfigured, Message: "Sign in", UpdatedAt: time.Now()}
	}
	if f.fail {
		return Report{ID: "claude", Name: "Claude Code", Status: StatusError, Message: "Rate limited", UpdatedAt: time.Now()}
	}
	p := 41.0
	return Report{ID: "claude", Name: "Claude Code", Plan: "Pro", Status: StatusOK,
		Meter:     DefaultMeter(),
		Limits:    []Limit{{ID: "session", Window: WindowFiveHour, Percent: &p}},
		Resets:    &Resets{Eligible: true},
		UpdatedAt: time.Now().Add(-5 * time.Minute)}
}

func TestFailedReadKeepsPreviousValuesAndTheirTime(t *testing.T) {
	f := &flakyProvider{}
	p := NewPoller([]Provider{f}, threeMinutes, "", nil)
	p.fetch(context.Background(), []Provider{f})
	good := p.Snapshot().Reports[0]

	f.fail = true
	p.fetch(context.Background(), []Provider{f})
	r := p.Snapshot().Reports[0]
	if r.Status != StatusError || r.Message != "Rate limited" {
		t.Fatalf("status %q message %q", r.Status, r.Message)
	}
	if len(r.Limits) != 1 || *r.Limits[0].Percent != 41 || r.Resets == nil || r.Plan != "Pro" {
		t.Errorf("previous values lost: %+v", r)
	}
	if !r.UpdatedAt.Equal(good.UpdatedAt) {
		t.Errorf("updatedAt %v, want the previous read's %v", r.UpdatedAt, good.UpdatedAt)
	}

	// A second failure in a row still has them.
	p.fetch(context.Background(), []Provider{f})
	if r := p.Snapshot().Reports[0]; len(r.Limits) != 1 {
		t.Errorf("lost after a second failure: %+v", r)
	}
}

func TestMeterLevel(t *testing.T) {
	m := DefaultMeter()
	for p, want := range map[float64]string{0: LevelNormal, 74.9: LevelNormal, 75: LevelWarning, 90: LevelCritical, 120: LevelCritical} {
		if got := m.Level(p); got != want {
			t.Errorf("Level(%v) = %q, want %q", p, got, want)
		}
	}
}

func TestUnconfiguredReadKeepsPreviousValues(t *testing.T) {
	f := &flakyProvider{}
	p := NewPoller([]Provider{f}, threeMinutes, "", nil)
	p.fetch(context.Background(), []Provider{f})
	if lvl := p.Snapshot().Reports[0].Limits[0].Level; lvl != LevelNormal {
		t.Errorf("level %q after fetch, want normal", lvl)
	}
	f.unconfigured = true
	p.fetch(context.Background(), []Provider{f})
	r := p.Snapshot().Reports[0]
	if len(r.Limits) != 1 || !r.Stale() {
		t.Errorf("report %+v", r)
	}
}

func TestTwoProcessesShareReadsThroughTheCache(t *testing.T) {
	cache := filepath.Join(t.TempDir(), "state.json")
	app := &countingProvider{id: "claude"}
	cli := &countingProvider{id: "claude"}
	appPoller := NewPoller([]Provider{app}, threeMinutes, cache, nil)
	cliPoller := NewPoller([]Provider{cli}, threeMinutes, cache, nil)

	// The CLI reads first.
	cliPoller.Collect(context.Background(), time.Minute, false)
	if cli.count() != 1 {
		t.Fatalf("cli read %d times", cli.count())
	}
	// The app picks that read up and does not read the service itself.
	appPoller.mergeFromDisk()
	if due := appPoller.due(time.Now()); len(due) != 0 {
		t.Errorf("app would read again right after the CLI")
	}
	if len(appPoller.Snapshot().Reports) != 1 {
		t.Errorf("app did not take over the CLI's report")
	}
	// A second CLI run within maxAge reads nothing new.
	cliPoller.Collect(context.Background(), time.Minute, false)
	if cli.count() != 1 {
		t.Errorf("second CLI run read again")
	}
}

func TestCollectRespectsBackoff(t *testing.T) {
	waiting := &countingProvider{id: "claude", notBefore: time.Now().Add(10 * time.Minute)}
	p := NewPoller([]Provider{waiting}, threeMinutes, "", nil)
	p.Collect(context.Background(), time.Minute, false)
	if waiting.count() != 0 {
		t.Errorf("read %d times during back-off", waiting.count())
	}
	p.Collect(context.Background(), time.Minute, true)
	if waiting.count() != 0 {
		t.Errorf("cached-only mode read the service")
	}
}

func TestLimitNextReset(t *testing.T) {
	now := time.Date(2030, 1, 10, 12, 0, 0, 0, time.UTC)
	at := func(d time.Duration) *time.Time { v := now.Add(d); return &v }
	week := Limit{Window: WindowWeekly, WindowSeconds: 7 * 86400, ResetsAt: at(-time.Hour)}
	if got := week.NextReset(now); !got.Equal(now.Add(7*24*time.Hour - time.Hour)) {
		t.Errorf("weekly rolled to %v", got)
	}
	month := Limit{Window: WindowMonthly, WindowSeconds: 31 * 86400, ResetsAt: at(-time.Hour)}
	if got := month.NextReset(now); !got.Equal(now.Add(-time.Hour).AddDate(0, 1, 0)) {
		t.Errorf("monthly rolled to %v", got)
	}
	five := Limit{Window: WindowFiveHour, WindowSeconds: 5 * 3600, ResetsAt: at(-time.Hour)}
	if got := five.NextReset(now); !got.Equal(*five.ResetsAt) {
		t.Errorf("5-hour moved to %v", got)
	}
}

// slowProvider takes a while to read, like a real request.
type slowProvider struct {
	countingProvider
}

func (s *slowProvider) Fetch(ctx context.Context) Report {
	time.Sleep(200 * time.Millisecond)
	return s.countingProvider.Fetch(ctx)
}

func TestParallelRunsReadTheServiceOnce(t *testing.T) {
	cache := filepath.Join(t.TempDir(), "state.json")
	var (
		wg    sync.WaitGroup
		mu    sync.Mutex
		total int
	)
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			pr := &slowProvider{countingProvider{id: "claude"}}
			NewPoller([]Provider{pr}, threeMinutes, cache, nil).Collect(context.Background(), time.Minute, false)
			mu.Lock()
			total += pr.count()
			mu.Unlock()
		}()
	}
	wg.Wait()
	if total != 1 {
		t.Errorf("4 parallel runs read the service %d times, want 1", total)
	}
}

func TestNotInstalledIsLeftOutOnceChecked(t *testing.T) {
	present := &countingProvider{id: "claude"}
	missing := Fake{Provider: "opencode", NotInstalled: true}
	p := NewPoller([]Provider{present, missing}, threeMinutes, "", nil)
	if p.Snapshot().Checked {
		t.Error("checked before any read")
	}
	p.fetch(context.Background(), p.due(time.Now()))
	s := p.Snapshot()
	if !s.Checked || len(s.Reports) != 1 || s.Reports[0].ID != "claude" {
		t.Errorf("snapshot %+v", s)
	}
}

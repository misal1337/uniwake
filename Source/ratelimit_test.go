package main

import (
	"context"
	"testing"
	"time"
)

func TestConsoleOf(t *testing.T) {
	if got := consoleOf("/v1/connector/consoles/ABC:123/proxy/network/api/s/default/rest/user"); got != "ABC:123" {
		t.Fatalf("got %q", got)
	}
	if got := consoleOf("/v1/hosts"); got != "" {
		t.Fatalf("not proxied, got %q", got)
	}
}

func TestPollPlan(t *testing.T) {
	// 12 sites × 4 requests a minute = 48: fits.
	if f := pollPlan(12, 0); f != 1 {
		t.Fatalf("12 sites: %v", f)
	}
	// 24 sites = 96 a minute: every check twice as far apart.
	if f := pollPlan(24, 0); f != 2 {
		t.Fatalf("24 sites: %v", f)
	}
	// One site right after a wake (30) + 4 others (16) = 46: fits.
	if f := pollPlan(4, 1); f != 1 {
		t.Fatalf("4+1 sites: %v", f)
	}
	// Whatever the mix, the planned rate after stretching is the budget.
	for n := 0; n < 200; n += 7 {
		for fast := 0; fast < 5; fast++ {
			rate := float64(n*4+fast*30) / pollPlan(n, fast)
			if rate > pollBudget+0.001 {
				t.Fatalf("%d+%d sites: %v a minute", n, fast, rate)
			}
		}
	}
}

func TestLimiterCap(t *testing.T) {
	l := &consoleLimiter{hits: map[string][]time.Time{}, pause: map[string]time.Time{}, limited: map[string]time.Time{}}
	ctx := context.Background()
	for i := 0; i < hardCap; i++ {
		if err := l.wait(ctx, "c1"); err != nil {
			t.Fatal(err)
		}
	}
	// The next one must wait for the window to clear.
	short, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	if err := l.wait(short, "c1"); err == nil {
		t.Fatal("request over the cap went through")
	}
	// Another console is unaffected.
	if err := l.wait(ctx, "c2"); err != nil {
		t.Fatal(err)
	}
	// After a 429 the console is paused, and noted.
	l.tooMany("c2")
	short2, cancel2 := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel2()
	if err := l.wait(short2, "c2"); err == nil {
		t.Fatal("request during the pause went through")
	}
	if !l.recentlyLimited("c2") || l.recentlyLimited("c1") {
		t.Fatal("recentlyLimited is wrong")
	}
}

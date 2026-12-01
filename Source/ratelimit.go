package main

// UniFi Site Manager allows 100 requests a minute to each console through its cloud connector,
// counted for everything that uses the account's keys (other copies of Uniwake on other devices,
// scripts, Home Assistant …). This copy keeps itself well under that:
//   - a hard cap of hardCap requests per console in any 60 s, enforced on every request (Add
//     devices on a console with many sites waits instead of bursting);
//   - automatic checks planned to use at most pollBudget a minute per console (refreshLoop
//     stretches its intervals when a console has many watched sites);
//   - after a 429 from UniFi, no requests to that console for a minute.

import (
	"context"
	"strings"
	"sync"
	"time"
)

const (
	consoleLimit = 100 // UniFi's limit per console per minute
	hardCap      = 80  // this copy, any 60 s window
	pollBudget   = 48  // this copy's automatic checks, per minute
)

type consoleLimiter struct {
	mu      sync.Mutex
	hits    map[string][]time.Time
	pause   map[string]time.Time // after a 429
	limited map[string]time.Time // when UniFi last answered 429
}

var limiter = &consoleLimiter{hits: map[string][]time.Time{}, pause: map[string]time.Time{}, limited: map[string]time.Time{}}

// consoleOf returns the console a request goes to ("" for requests that aren't proxied).
func consoleOf(path string) string {
	const p = "/v1/connector/consoles/"
	if !strings.HasPrefix(path, p) {
		return ""
	}
	rest := path[len(p):]
	if i := strings.IndexByte(rest, '/'); i >= 0 {
		rest = rest[:i]
	}
	return rest
}

// wait blocks until a request to the console fits under the cap, then counts it.
func (l *consoleLimiter) wait(ctx context.Context, console string) error {
	if console == "" {
		return nil
	}
	for {
		l.mu.Lock()
		now := time.Now()
		h := l.hits[console]
		for len(h) > 0 && now.Sub(h[0]) >= time.Minute {
			h = h[1:]
		}
		l.hits[console] = h
		var until time.Time
		if p := l.pause[console]; now.Before(p) {
			until = p
		} else if len(h) >= hardCap {
			until = h[0].Add(time.Minute)
		} else {
			l.hits[console] = append(h, now)
			l.mu.Unlock()
			return nil
		}
		l.mu.Unlock()
		t := time.NewTimer(time.Until(until) + 50*time.Millisecond)
		select {
		case <-ctx.Done():
			t.Stop()
			return ctx.Err()
		case <-t.C:
		}
	}
}

// tooMany notes a 429 from UniFi for the console: it is left alone for a minute.
func (l *consoleLimiter) tooMany(console string) {
	if console == "" {
		return
	}
	l.mu.Lock()
	l.pause[console] = time.Now().Add(time.Minute)
	l.limited[console] = time.Now()
	l.mu.Unlock()
}

// recentlyLimited says whether UniFi answered 429 for the console in the last 10 minutes.
func (l *consoleLimiter) recentlyLimited(console string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	t, ok := l.limited[console]
	return ok && time.Since(t) < 10*time.Minute
}

// pollPlan returns how much to stretch the check intervals for a console watched at `normal` sites
// (every 30 s) and `fast` sites (every 4 s, right after a wake). Each check is 2 requests, so a site
// costs 4 requests a minute normally and 30 right after a wake. 1 means no stretching.
func pollPlan(normal, fast int) float64 {
	rate := float64(normal*4 + fast*30)
	if rate <= pollBudget {
		return 1
	}
	return rate / pollBudget
}

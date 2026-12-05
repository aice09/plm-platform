package http

import (
	"testing"
	"time"
)

func TestRateLimiterRefusesOnceTheBurstIsSpent(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	l := NewRateLimiter(1, 2) // one token a second, burst of two
	l.now = func() time.Time { return now }

	for i := range 2 {
		if ok, _ := l.Allow("sub:alice"); !ok {
			t.Fatalf("request %d within the burst was refused", i+1)
		}
	}
	ok, wait := l.Allow("sub:alice")
	if ok {
		t.Fatal("third request inside the burst window was allowed")
	}
	if wait != time.Second {
		t.Fatalf("wait until next token: want 1s, got %v", wait)
	}
	if ok, _ := l.Allow("sub:bob"); !ok {
		t.Fatal("another subject shares the bucket of alice")
	}
	now = now.Add(time.Second)
	if ok, _ := l.Allow("sub:alice"); !ok {
		t.Fatal("alice was not refilled after a second")
	}
}

func TestRateLimiterDisabledAllowsEverything(t *testing.T) {
	l := NewRateLimiter(0, 10)
	if l != nil {
		t.Fatal("a zero rate must return a nil limiter")
	}
	for range 100 {
		if ok, _ := l.Allow("ip:1.2.3.4"); !ok {
			t.Fatal("a disabled limiter refused a request")
		}
	}
}

func TestRateLimiterForgetsBucketsThatAreFull(t *testing.T) {
	t0 := time.Unix(1_700_000_000, 0)
	now := t0
	l := NewRateLimiter(1, 2) // one token a second, burst of two
	l.now = func() time.Time { return now }
	l.Allow("ip:idle") // at t0: 1 token left, full again after one second
	now = t0.Add(time.Second)
	l.Allow("ip:busy")
	l.Allow("ip:busy") // at t0+1s: empty
	now = t0.Add(1500 * time.Millisecond)
	l.swept = time.Time{} // the sweep runs at most once a minute; make this one due
	l.sweep(now)
	if _, ok := l.buckets["ip:idle"]; ok {
		t.Fatal("a bucket that has refilled to full was kept")
	}
	if _, ok := l.buckets["ip:busy"]; !ok {
		t.Fatal("a bucket that is still refilling was dropped")
	}
}

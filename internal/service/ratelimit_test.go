package service

import (
	"fmt"
	"testing"
	"time"
)

func TestKeyedRateLimiterLimitAndLRUEviction(t *testing.T) {
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	rl := NewKeyedRateLimiter(2, 2, 3, 5*time.Minute)
	rl.SetClock(func() time.Time { return now })

	// Burst of 2 allowed, 3rd denied.
	if ok, _ := rl.Allow("ip-1"); !ok {
		t.Fatal("first request should be allowed")
	}
	if ok, _ := rl.Allow("ip-1"); !ok {
		t.Fatal("second request should be allowed")
	}
	if ok, retry := rl.Allow("ip-1"); ok || retry < time.Second {
		t.Fatalf("third request should be denied with retry>=1s, got ok=%v retry=%v", ok, retry)
	}

	// Verify true O(1) LRU ordering: insert ip-2 and ip-3 (fills maxKeys=3),
	// touch ip-1 so ip-2 becomes LRU, then insert ip-4 -> ip-2 must be evicted while ip-1 stays!
	now = now.Add(time.Second)
	rl.Allow("ip-2")
	now = now.Add(time.Second)
	rl.Allow("ip-3")
	now = now.Add(time.Second)
	// Touch ip-1 (denied because bucket empty, but promoted to MRU)
	if ok, _ := rl.Allow("ip-1"); ok {
		t.Fatal("ip-1 should still be rate limited")
	}
	now = now.Add(time.Second)
	rl.Allow("ip-4")
	if rl.Len() != 3 {
		t.Fatalf("expected len=3, got %d", rl.Len())
	}
	// ip-1 was kept in LRU, so it must STILL be denied!
	if ok, _ := rl.Allow("ip-1"); ok {
		t.Fatal("expected touched ip-1 to remain tracked (not evicted)")
	}

	// Fill further beyond maxKeys=3 and ensure map size stays bounded.
	for i := 5; i <= 10; i++ {
		now = now.Add(time.Second)
		rl.Allow(fmt.Sprintf("ip-%d", i))
		if rl.Len() > 3 {
			t.Fatalf("limiter exceeded maxKeys=3: len=%d", rl.Len())
		}
	}

	// Advance past idleTTL and verify idle entries are evicted from tail.
	now = now.Add(10 * time.Minute)
	rl.Allow("fresh-ip")
	if rl.Len() != 1 {
		t.Fatalf("expected idle entries to be evicted leaving 1 key, got %d", rl.Len())
	}
}

func TestEmailOTPLimiterCooldownAndHourlyCap(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	l := NewEmailOTPLimiter(60*time.Second, 5, 100)
	l.SetClock(func() time.Time { return now })

	// 1st send succeeds; immediate 2nd blocked by 60s cooldown.
	if ok, _ := l.Allow("victim@example.com"); !ok {
		t.Fatal("1st OTP send should be allowed")
	}
	if ok, retry := l.Allow("victim@example.com"); ok || retry < 59*time.Second {
		t.Fatalf("2nd immediate send should hit 60s cooldown, got ok=%v retry=%v", ok, retry)
	}

	// Advance 61s each for sends #2..#5 -> all allowed.
	for i := 2; i <= 5; i++ {
		now = now.Add(61 * time.Second)
		if ok, retry := l.Allow("victim@example.com"); !ok {
			t.Fatalf("send #%d should be allowed after cooldown, got retry=%v", i, retry)
		}
	}

	// Advance 61s -> 6th send within 1 hour MUST be rejected by hourly cap!
	now = now.Add(61 * time.Second)
	if ok, retry := l.Allow("victim@example.com"); ok || retry < 50*time.Minute {
		t.Fatalf("6th send within hour should hit 5/hr cap, got ok=%v retry=%v", ok, retry)
	}

	// Advance past 1 hour from first send -> allowed again.
	now = now.Add(time.Hour)
	if ok, _ := l.Allow("victim@example.com"); !ok {
		t.Fatal("send should be allowed after sliding 1-hour window clears")
	}
}

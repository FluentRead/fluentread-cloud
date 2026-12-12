package service

import (
	"container/list"
	"math"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

type limiterEntry struct {
	key      string
	limiter  *rate.Limiter
	lastSeen time.Time
}

// KeyedRateLimiter enforces per-key token-bucket rate limits with O(1) LRU eviction and idle TTL.
type KeyedRateLimiter struct {
	mu      sync.Mutex
	entries map[string]*list.Element
	lru     *list.List // front = most recently used, back = least recently used
	limit   rate.Limit
	burst   int
	maxKeys int
	idleTTL time.Duration
	now     func() time.Time
}

// NewKeyedRateLimiter creates a keyed limiter for requestsPerMinute with O(1) LRU eviction.
func NewKeyedRateLimiter(requestsPerMinute int, burst int, maxKeys int, idleTTL time.Duration) *KeyedRateLimiter {
	if requestsPerMinute <= 0 {
		requestsPerMinute = 1
	}
	if burst <= 0 {
		burst = defaultBurstForRPM(requestsPerMinute)
	}
	if maxKeys <= 0 {
		maxKeys = 10000
	}
	if idleTTL <= 0 {
		idleTTL = 15 * time.Minute
	}
	return &KeyedRateLimiter{
		entries: make(map[string]*list.Element),
		lru:     list.New(),
		limit:   rate.Limit(float64(requestsPerMinute) / 60.0),
		burst:   burst,
		maxKeys: maxKeys,
		idleTTL: idleTTL,
		now:     time.Now,
	}
}

// SetClock overrides the clock for deterministic testing.
func (rl *KeyedRateLimiter) SetClock(fn func() time.Time) {
	if fn == nil {
		return
	}
	rl.mu.Lock()
	defer rl.mu.Unlock()
	rl.now = fn
}

func defaultBurstForRPM(rpm int) int {
	if rpm <= 10 {
		return rpm
	}
	if rpm >= 100 {
		return rpm
	}
	return 10
}

// Allow checks whether key may perform one request. If denied, retryAfter indicates how long to wait.
func (rl *KeyedRateLimiter) Allow(key string) (allowed bool, retryAfter time.Duration) {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := rl.now()
	rl.evictExpiredTailLocked(now)

	elem, ok := rl.entries[key]
	var entry *limiterEntry
	if !ok {
		if len(rl.entries) >= rl.maxKeys {
			rl.evictOldestLocked()
		}
		entry = &limiterEntry{
			key:      key,
			limiter:  rate.NewLimiter(rl.limit, rl.burst),
			lastSeen: now,
		}
		elem = rl.lru.PushFront(entry)
		rl.entries[key] = elem
	} else {
		entry = elem.Value.(*limiterEntry)
		entry.lastSeen = now
		rl.lru.MoveToFront(elem)
	}

	r := entry.limiter.ReserveN(now, 1)
	if !r.OK() {
		return false, time.Second
	}
	delay := r.DelayFrom(now)
	if delay > 0 {
		r.CancelAt(now)
		sec := int(math.Ceil(delay.Seconds()))
		if sec < 1 {
			sec = 1
		}
		return false, time.Duration(sec) * time.Second
	}
	return true, 0
}

// Len returns the number of currently tracked keys (useful for observability/tests).
func (rl *KeyedRateLimiter) Len() int {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	return len(rl.entries)
}

func (rl *KeyedRateLimiter) evictExpiredTailLocked(now time.Time) {
	cutoff := now.Add(-rl.idleTTL)
	for {
		back := rl.lru.Back()
		if back == nil {
			return
		}
		entry := back.Value.(*limiterEntry)
		if !entry.lastSeen.Before(cutoff) {
			return
		}
		rl.lru.Remove(back)
		delete(rl.entries, entry.key)
	}
}

func (rl *KeyedRateLimiter) evictOldestLocked() {
	back := rl.lru.Back()
	if back == nil {
		return
	}
	entry := back.Value.(*limiterEntry)
	rl.lru.Remove(back)
	delete(rl.entries, entry.key)
}

type emailOTPEntry struct {
	key        string
	timestamps []time.Time
	lastSeen   time.Time
}

// EmailOTPLimiter enforces a per-email cooldown (e.g. 1/60s) and a sliding hourly cap (e.g. 5/hr)
// with O(1) LRU eviction to prevent email bombing and unbounded memory growth.
type EmailOTPLimiter struct {
	mu         sync.Mutex
	entries    map[string]*list.Element
	lru        *list.List
	cooldown   time.Duration
	maxPerHour int
	window     time.Duration
	maxKeys    int
	now        func() time.Time
}

func NewEmailOTPLimiter(cooldown time.Duration, maxPerHour int, maxKeys int) *EmailOTPLimiter {
	if cooldown < 0 {
		cooldown = 0
	}
	if maxPerHour <= 0 {
		maxPerHour = 5
	}
	if maxKeys <= 0 {
		maxKeys = 10000
	}
	return &EmailOTPLimiter{
		entries:    make(map[string]*list.Element),
		lru:        list.New(),
		cooldown:   cooldown,
		maxPerHour: maxPerHour,
		window:     time.Hour,
		maxKeys:    maxKeys,
		now:        time.Now,
	}
}

func (l *EmailOTPLimiter) SetClock(fn func() time.Time) {
	if fn == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.now = fn
}

// Check inspects whether key would be allowed without consuming a quota slot.
func (l *EmailOTPLimiter) Check(key string) (allowed bool, retryAfter time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	cutoff := now.Add(-l.window)
	l.evictExpiredTailLocked(cutoff)

	elem, ok := l.entries[key]
	if !ok {
		return true, 0
	}
	entry := elem.Value.(*emailOTPEntry)
	kept := entry.timestamps[:0]
	for _, ts := range entry.timestamps {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	entry.timestamps = kept

	if l.cooldown > 0 && len(entry.timestamps) > 0 {
		lastSent := entry.timestamps[len(entry.timestamps)-1]
		elapsed := now.Sub(lastSent)
		if elapsed < l.cooldown {
			return false, roundUpSeconds(l.cooldown - elapsed)
		}
	}
	if len(entry.timestamps) >= l.maxPerHour {
		oldest := entry.timestamps[0]
		wait := oldest.Add(l.window).Sub(now)
		return false, roundUpSeconds(wait)
	}
	return true, 0
}

// Allow checks whether key may send an OTP and records the send atomically if allowed.
func (l *EmailOTPLimiter) Allow(key string) (allowed bool, retryAfter time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	cutoff := now.Add(-l.window)
	l.evictExpiredTailLocked(cutoff)

	elem, ok := l.entries[key]
	var entry *emailOTPEntry
	if !ok {
		if len(l.entries) >= l.maxKeys {
			if back := l.lru.Back(); back != nil {
				old := back.Value.(*emailOTPEntry)
				l.lru.Remove(back)
				delete(l.entries, old.key)
			}
		}
		entry = &emailOTPEntry{
			key:      key,
			lastSeen: now,
		}
		elem = l.lru.PushFront(entry)
		l.entries[key] = elem
	} else {
		entry = elem.Value.(*emailOTPEntry)
		l.lru.MoveToFront(elem)
	}

	// Prune timestamps outside the 1-hour sliding window.
	kept := entry.timestamps[:0]
	for _, ts := range entry.timestamps {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	entry.timestamps = kept
	entry.lastSeen = now

	// 1. Check per-email cooldown (e.g. 1 / 60s).
	if l.cooldown > 0 && len(entry.timestamps) > 0 {
		lastSent := entry.timestamps[len(entry.timestamps)-1]
		elapsed := now.Sub(lastSent)
		if elapsed < l.cooldown {
			return false, roundUpSeconds(l.cooldown - elapsed)
		}
	}

	// 2. Check hourly cap (e.g. max 5 / hr).
	if len(entry.timestamps) >= l.maxPerHour {
		oldest := entry.timestamps[0]
		wait := oldest.Add(l.window).Sub(now)
		return false, roundUpSeconds(wait)
	}

	entry.timestamps = append(entry.timestamps, now)
	return true, 0
}

func (l *EmailOTPLimiter) evictExpiredTailLocked(cutoff time.Time) {
	for {
		back := l.lru.Back()
		if back == nil {
			return
		}
		entry := back.Value.(*emailOTPEntry)
		if !entry.lastSeen.Before(cutoff) {
			return
		}
		l.lru.Remove(back)
		delete(l.entries, entry.key)
	}
}

func roundUpSeconds(d time.Duration) time.Duration {
	sec := int(math.Ceil(d.Seconds()))
	if sec < 1 {
		sec = 1
	}
	return time.Duration(sec) * time.Second
}

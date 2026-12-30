package engine

import (
	"context"
	"sync"
	"time"
)

// Limiter is a token bucket. A rate of 0 means no limit. It can also hold a
// data cap: at most quota bytes in each window.
type Limiter struct {
	mu     sync.Mutex
	rate   int64
	tokens float64
	last   time.Time

	quota     int64
	window    time.Duration
	used      int64
	windowEnd time.Time
}

func (l *Limiter) SetRate(bytesPerSec int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.rate != bytesPerSec {
		l.rate, l.tokens, l.last = bytesPerSec, 0, time.Now()
	}
}

func (l *Limiter) SetQuota(bytes int64, window time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.quota != bytes || l.window != window {
		l.quota, l.window, l.used, l.windowEnd = bytes, window, 0, time.Now().Add(window)
	}
}

// Wait takes n bytes from the bucket. It may leave the bucket in debt, so a
// large read is paid for by the reads after it.
func (l *Limiter) Wait(ctx context.Context, n int) error {
	for {
		l.mu.Lock()
		now := time.Now()
		var d time.Duration
		if l.quota > 0 && now.After(l.windowEnd) {
			l.used, l.windowEnd = 0, now.Add(l.window)
		}
		if l.quota > 0 && l.used >= l.quota {
			d = min(l.windowEnd.Sub(now), time.Second)
		} else if l.rate > 0 {
			l.tokens = min(l.tokens+now.Sub(l.last).Seconds()*float64(l.rate), float64(l.rate)/4)
			l.last = now
			if l.tokens < 0 {
				d = min(time.Duration(-l.tokens/float64(l.rate)*float64(time.Second))+time.Millisecond, time.Second)
			}
		}
		if d <= 0 {
			if l.rate > 0 {
				l.tokens -= float64(n)
			}
			l.used += int64(n)
			l.mu.Unlock()
			return ctx.Err()
		}
		l.mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(d):
		}
	}
}

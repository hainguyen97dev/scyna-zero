package resilience

import (
	"math/rand"
	"time"
)

type RetryConfig struct {
	Max     int           // maximum number of retries (excluding the first attempt)
	Backoff time.Duration // base backoff, doubles each attempt (0 = no wait)

	// MaxBackoff caps the backoff ceiling (prevents overflow on large attempt counts). 0 = no cap.
	MaxBackoff time.Duration
	// Jitter adds random noise (0.5x..1x) to avoid thundering herd.
	Jitter bool
	// Retryable decides whether an error is worth retrying. nil = retry ALL errors
	// (legacy behavior). Return false -> stop immediately, no retry (e.g. validation error, breaker-open).
	Retryable func(error) bool

	sleep func(time.Duration)
	rng   func() float64
}

func Retry(cfg RetryConfig, fn func() error) error {
	sleep := cfg.sleep
	if sleep == nil {
		sleep = time.Sleep
	}
	rng := cfg.rng
	if rng == nil {
		rng = rand.Float64
	}

	var err error
	for attempt := 0; ; attempt++ {
		if err = fn(); err == nil {
			return nil
		}
		if cfg.Retryable != nil && !cfg.Retryable(err) {
			return err
		}
		if attempt >= cfg.Max {
			return err
		}
		if cfg.Backoff > 0 {
			sleep(backoffFor(cfg, attempt, rng))
		}
	}
}

// backoffFor computes exponential backoff with ceiling + optional jitter, guarding against bit-shift overflow (review #10).
func backoffFor(cfg RetryConfig, attempt int, rng func() float64) time.Duration {
	shift := attempt
	if shift > 30 { // guard against int64 overflow on large shifts
		shift = 30
	}
	d := cfg.Backoff << uint(shift)
	if cfg.MaxBackoff > 0 && d > cfg.MaxBackoff {
		d = cfg.MaxBackoff
	}
	if cfg.Jitter {
		d = time.Duration(float64(d) * (0.5 + 0.5*rng()))
	}
	return d
}

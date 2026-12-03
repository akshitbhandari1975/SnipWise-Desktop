package httpapi

import (
	"math"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// authLimiter is a per-client token bucket in front of the unauthenticated
// auth routes, so a public deployment cannot be used to guess passwords or
// hammer Google token verification. It is in-memory: one API instance is the
// beta topology, and a restart only forgives in-flight attempts.
type authLimiter struct {
	mu      sync.Mutex
	buckets map[string]*tokenBucket
	perSec  float64
	burst   float64
	header  string // trusted proxy header carrying the client IP, if any
	now     func() time.Time
}

type tokenBucket struct {
	tokens float64
	last   time.Time
}

// newAuthLimiter allows burst attempts at once, refilled at perMinute.
func newAuthLimiter(burst int, perMinute float64) *authLimiter {
	return &authLimiter{buckets: make(map[string]*tokenBucket), perSec: perMinute / 60, burst: float64(burst), now: time.Now}
}

// clientKey uses the socket peer unless the operator named a proxy header
// that the deployment's edge always overwrites (for example Fly-Client-IP).
// X-Forwarded-For is never trusted by default; see httpapi.New.
func (l *authLimiter) clientKey(r *http.Request) string {
	if l.header != "" {
		if value := r.Header.Get(l.header); value != "" && net.ParseIP(value) != nil {
			return value
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (l *authLimiter) allow(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	b, ok := l.buckets[key]
	if !ok {
		if len(l.buckets) > 50_000 {
			l.pruneLocked(now)
		}
		b = &tokenBucket{tokens: l.burst, last: now}
		l.buckets[key] = b
	}
	b.tokens = math.Min(l.burst, b.tokens+now.Sub(b.last).Seconds()*l.perSec)
	b.last = now
	if b.tokens >= 1 {
		b.tokens--
		return true, 0
	}
	wait := time.Duration((1 - b.tokens) / l.perSec * float64(time.Second))
	return false, wait
}

// pruneLocked drops buckets that have refilled completely; they carry no state.
func (l *authLimiter) pruneLocked(now time.Time) {
	for key, b := range l.buckets {
		if b.tokens+now.Sub(b.last).Seconds()*l.perSec >= l.burst {
			delete(l.buckets, key)
		}
	}
}

func (l *authLimiter) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := l.clientKey(r)
		// The owner-run local API (and its tests) only ever sees this machine.
		if ip := net.ParseIP(key); l.header == "" && ip != nil && ip.IsLoopback() {
			next.ServeHTTP(w, r)
			return
		}
		if ok, wait := l.allow(key); !ok {
			w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
			http.Error(w, "too many attempts; try again shortly", http.StatusTooManyRequests)
			return
		}
		next.ServeHTTP(w, r)
	})
}

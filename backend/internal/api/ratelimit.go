package api

import (
	"math"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

const (
	defaultRateLimitMaxClients = 10000
	defaultRateLimitIdleTTL    = 10 * time.Minute
)

type PublicRateLimitConfig struct {
	PerMinute      int
	Burst          int
	MaxClients     int
	IdleTTL        time.Duration
	TrustedProxies []netip.Prefix
}

type clientLimit struct {
	limiter  *rate.Limiter
	lastSeen time.Time
}

type PublicRateLimiter struct {
	perMinute  int
	burst      int
	maxClients int
	idleTTL    time.Duration
	trusted    []netip.Prefix
	now        func() time.Time
	mu         sync.Mutex
	clients    map[string]*clientLimit
	lastClean  time.Time
}

func NewPublicRateLimiter(cfg PublicRateLimitConfig) *PublicRateLimiter {
	return newPublicRateLimiter(cfg, time.Now)
}

func newPublicRateLimiter(cfg PublicRateLimitConfig, now func() time.Time) *PublicRateLimiter {
	if cfg.MaxClients <= 0 {
		cfg.MaxClients = defaultRateLimitMaxClients
	}
	if cfg.IdleTTL <= 0 {
		cfg.IdleTTL = defaultRateLimitIdleTTL
	}
	return &PublicRateLimiter{
		perMinute:  cfg.PerMinute,
		burst:      cfg.Burst,
		maxClients: cfg.MaxClients,
		idleTTL:    cfg.IdleTTL,
		trusted:    cfg.TrustedProxies,
		now:        now,
		clients:    make(map[string]*clientLimit),
	}
}

// Middleware limits only public business API paths; health probes and admin routes stay unthrottled here.
func (l *PublicRateLimiter) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/v1/") || strings.HasPrefix(r.URL.Path, "/api/v1/admin/") {
			next.ServeHTTP(w, r)
			return
		}
		allowed, wait := l.allow(l.clientKey(r))
		if !allowed {
			writeRateLimited(w, wait)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeRateLimited(w http.ResponseWriter, wait time.Duration) {
	seconds := int(math.Ceil(wait.Seconds()))
	if seconds < 1 {
		seconds = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(seconds))
	WriteError(w, RateLimited)
}

func (l *PublicRateLimiter) clientKey(r *http.Request) string {
	remoteText := strings.TrimSpace(r.RemoteAddr)
	host, _, err := net.SplitHostPort(remoteText)
	if err != nil {
		host = remoteText
	}
	remote, err := netip.ParseAddr(host)
	if err != nil {
		return remoteText
	}
	remote = remote.Unmap()
	if !l.isTrusted(remote) {
		return remote.String()
	}
	if forwarded := r.Header.Get("X-Forwarded-For"); forwarded != "" {
		addrs := make([]netip.Addr, 0)
		for _, part := range strings.Split(forwarded, ",") {
			if addr, err := netip.ParseAddr(strings.TrimSpace(part)); err == nil {
				addrs = append(addrs, addr.Unmap())
			}
		}
		for i := len(addrs) - 1; i >= 0; i-- {
			if !l.isTrusted(addrs[i]) {
				return addrs[i].String()
			}
		}
		if len(addrs) > 0 {
			return addrs[0].String()
		}
	}
	if realIP := strings.TrimSpace(r.Header.Get("X-Real-IP")); realIP != "" {
		if addr, err := netip.ParseAddr(realIP); err == nil {
			return addr.Unmap().String()
		}
	}
	return remote.String()
}

func (l *PublicRateLimiter) isTrusted(addr netip.Addr) bool {
	for _, prefix := range l.trusted {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

func (l *PublicRateLimiter) allow(key string) (bool, time.Duration) {
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	l.cleanupIfDue(now)
	entry, exists := l.clients[key]
	if !exists {
		if len(l.clients) >= l.maxClients {
			l.cleanup(now)
			if len(l.clients) >= l.maxClients {
				l.evictOldest()
			}
		}
		entry = &clientLimit{limiter: rate.NewLimiter(rate.Limit(float64(l.perMinute)/60), l.burst)}
		l.clients[key] = entry
	}
	entry.lastSeen = now
	if entry.limiter.AllowN(now, 1) {
		return true, 0
	}
	tokens := entry.limiter.TokensAt(now)
	wait := time.Duration((1 - tokens) / (float64(l.perMinute) / 60) * float64(time.Second))
	if wait < time.Second {
		wait = time.Second
	}
	return false, wait
}

func (l *PublicRateLimiter) cleanupIfDue(now time.Time) {
	if l.lastClean.IsZero() {
		l.lastClean = now
		return
	}
	if now.Sub(l.lastClean) < l.idleTTL {
		return
	}
	l.cleanup(now)
	l.lastClean = now
}

func (l *PublicRateLimiter) cleanup(now time.Time) {
	for key, entry := range l.clients {
		if now.Sub(entry.lastSeen) >= l.idleTTL {
			delete(l.clients, key)
		}
	}
}

func (l *PublicRateLimiter) evictOldest() {
	oldestKey := ""
	var oldestTime time.Time
	for key, entry := range l.clients {
		if oldestKey == "" || entry.lastSeen.Before(oldestTime) {
			oldestKey, oldestTime = key, entry.lastSeen
		}
	}
	if oldestKey != "" {
		delete(l.clients, oldestKey)
	}
}

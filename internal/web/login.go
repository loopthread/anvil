package web

import (
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	// loginFailureLimit is how many failed logins one client may make before it
	// is locked out for loginLockout. The web UI has a single shared token, so
	// an unthrottled login endpoint is a brute-force oracle.
	loginFailureLimit = 10
	loginLockout      = 5 * time.Minute
	// maxLoginClients bounds the limiter's memory: an exposed server can see
	// many source addresses.
	maxLoginClients = 1024
)

// loginLimiter tracks failed logins per client address.
type loginLimiter struct {
	mu      sync.Mutex
	clients map[string]*loginAttempt
}

type loginAttempt struct {
	failures int
	last     time.Time
	blocked  time.Time
}

func newLoginLimiter() *loginLimiter {
	return &loginLimiter{clients: map[string]*loginAttempt{}}
}

// blockedFor reports how long a client must wait before trying again, or 0.
func (l *loginLimiter) blockedFor(key string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	a, ok := l.clients[key]
	if !ok || a.blocked.IsZero() {
		return 0
	}
	if wait := time.Until(a.blocked); wait > 0 {
		return wait
	}
	// The lockout has passed: start the client over.
	delete(l.clients, key)
	return 0
}

// fail records a failed attempt and locks the client out at the limit.
func (l *loginLimiter) fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	a, ok := l.clients[key]
	if !ok {
		if len(l.clients) >= maxLoginClients {
			l.purgeLocked(now)
		}
		a = &loginAttempt{}
		l.clients[key] = a
	}
	a.failures++
	a.last = now
	if a.failures >= loginFailureLimit {
		a.failures = 0
		a.blocked = now.Add(loginLockout)
		log.Printf("web: too many failed logins from %s; locked for %s", key, loginLockout)
	}
}

// reset forgets a client's failures after a successful login.
func (l *loginLimiter) reset(key string) {
	l.mu.Lock()
	delete(l.clients, key)
	l.mu.Unlock()
}

// purgeLocked drops clients that are long past their lockout, then the least
// recently seen ones, so the map stays bounded. Forgetting a client only makes
// guessing marginally cheaper; it never admits a locked-out one.
func (l *loginLimiter) purgeLocked(now time.Time) {
	for key, a := range l.clients {
		if now.Sub(a.last) > 2*loginLockout {
			delete(l.clients, key)
		}
	}
	for len(l.clients) >= maxLoginClients {
		oldestKey := ""
		var oldest time.Time
		for key, a := range l.clients {
			if oldestKey == "" || a.last.Before(oldest) {
				oldestKey, oldest = key, a.last
			}
		}
		if oldestKey == "" {
			return
		}
		delete(l.clients, oldestKey)
	}
}

// clientKey identifies the caller for rate limiting.
func clientKey(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// requestIsHTTPS reports whether the browser reached the server over TLS,
// either directly or through a reverse proxy. Anvil itself serves plain HTTP,
// so the session cookie is only marked Secure when it really is TLS.
func requestIsHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	proto, _, _ := strings.Cut(r.Header.Get("X-Forwarded-Proto"), ",")
	return strings.EqualFold(strings.TrimSpace(proto), "https")
}

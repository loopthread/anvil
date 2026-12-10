package web

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func login(t *testing.T, h http.Handler, token, remote string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(`{"token":"`+token+`"}`))
	if remote != "" {
		req.RemoteAddr = remote
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestLoginRateLimit(t *testing.T) {
	s := testServer(t)
	h := s.Handler()
	const client = "10.0.0.9:5000"

	for i := 0; i < loginFailureLimit; i++ {
		if rec := login(t, h, "wrong", client); rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d = %d, want 401", i+1, rec.Code)
		}
	}
	rec := login(t, h, "wrong", client)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("locked client = %d, want 429", rec.Code)
	}
	if rec.Header().Get("Retry-After") == "" {
		t.Fatal("a locked-out response should carry Retry-After")
	}

	// The right token must not get through while the client is locked out.
	if rec := login(t, h, "secret", client); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("locked client with the correct token = %d, want 429", rec.Code)
	}
	// Other clients are unaffected.
	if rec := login(t, h, "secret", "10.0.0.10:5000"); rec.Code != http.StatusNoContent {
		t.Fatalf("another client = %d, want 204", rec.Code)
	}
}

func TestLoginSuccessResetsFailures(t *testing.T) {
	s := testServer(t)
	h := s.Handler()
	const client = "10.0.0.9:5000"

	for i := 0; i < loginFailureLimit-1; i++ {
		login(t, h, "wrong", client)
	}
	if rec := login(t, h, "secret", client); rec.Code != http.StatusNoContent {
		t.Fatalf("login just below the limit = %d, want 204", rec.Code)
	}
	// The history is cleared, so the client gets a full new allowance.
	for i := 0; i < loginFailureLimit-1; i++ {
		if rec := login(t, h, "wrong", client); rec.Code != http.StatusUnauthorized {
			t.Fatalf("after reset, attempt %d = %d, want 401", i+1, rec.Code)
		}
	}
}

func TestLoginLockoutExpires(t *testing.T) {
	l := newLoginLimiter()
	for i := 0; i < loginFailureLimit; i++ {
		l.fail("client")
	}
	if wait := l.blockedFor("client"); wait <= 0 {
		t.Fatal("client should be locked out")
	}
	// Simulate the lockout having passed.
	l.clients["client"].blocked = time.Now().Add(-time.Second)
	if wait := l.blockedFor("client"); wait != 0 {
		t.Fatalf("expired lockout still reports a wait of %s", wait)
	}
}

func TestLoginLimiterStaysBounded(t *testing.T) {
	l := newLoginLimiter()
	for i := 0; i < maxLoginClients+50; i++ {
		l.fail(fmt.Sprintf("10.1.%d.%d", i/256, i%256))
	}
	if got := len(l.clients); got > maxLoginClients {
		t.Fatalf("limiter tracked %d clients, want at most %d", got, maxLoginClients)
	}
}

// The session cookie must only be marked Secure when the browser really used
// TLS; Anvil itself serves plain HTTP, where a Secure cookie would never be
// sent back and the login would silently fail.
func TestLoginCookieSecureOnlyOverTLS(t *testing.T) {
	s := testServer(t)
	h := s.Handler()

	post := func(mutate func(*http.Request)) *http.Cookie {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(`{"token":"secret"}`))
		if mutate != nil {
			mutate(req)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusNoContent {
			t.Fatalf("login status = %d", rec.Code)
		}
		cookies := rec.Result().Cookies()
		if len(cookies) == 0 {
			t.Fatal("login set no cookie")
		}
		return cookies[0]
	}

	if c := post(nil); c.Secure {
		t.Fatal("a plain HTTP login must not set a Secure cookie")
	}
	if c := post(func(r *http.Request) { r.Header.Set("X-Forwarded-Proto", "http") }); c.Secure {
		t.Fatal("X-Forwarded-Proto: http must not set a Secure cookie")
	}
	if c := post(func(r *http.Request) { r.Header.Set("X-Forwarded-Proto", "https") }); !c.Secure {
		t.Fatal("a TLS-terminating proxy should yield a Secure cookie")
	}
}

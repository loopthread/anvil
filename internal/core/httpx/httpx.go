// Package httpx provides the HTTP clients shared by Anvil's network calls so
// every request has connection timeouts and a recognizable User-Agent.
package httpx

import (
	"context"
	"io"
	"net"
	"net/http"
	"time"
)

// UserAgent identifies Anvil to the APIs it talks to.
const UserAgent = "anvil/0.1 (+https://github.com/loopthread/anvil)"

// API is used for short JSON requests; it bounds the whole exchange so a
// stalled server cannot hang an operation forever.
var API = &http.Client{Timeout: 60 * time.Second, Transport: newTransport()}

// Download is used for large file transfers. There is no overall deadline
// (the caller's context cancels), but connection setup and response headers
// are bounded.
var Download = &http.Client{Transport: newTransport()}

func newTransport() http.RoundTripper {
	base, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return http.DefaultTransport
	}
	tr := base.Clone()
	tr.DialContext = (&net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	tr.TLSHandshakeTimeout = 15 * time.Second
	tr.ResponseHeaderTimeout = 60 * time.Second
	tr.IdleConnTimeout = 90 * time.Second
	return tr
}

// NewRequest builds a request with ctx and Anvil's User-Agent.
func NewRequest(ctx context.Context, method, url string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", UserAgent)
	return req, nil
}

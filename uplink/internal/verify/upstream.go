package verify

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net/http"
	"strconv"
	"sync/atomic"
	"time"
)

// Kind is all that is kept of a failed website request, because network error text
// carries addresses.
type Kind string

const (
	KindConnect Kind = "connect"
	KindTimeout Kind = "timeout"
	KindStatus  Kind = "status"
	KindInvalid Kind = "invalid"
	KindRefused Kind = "refused"
	KindCapped  Kind = "capped"
)

// Answer limits sit far above the largest valid answer; a larger one is refused whole.
const (
	playerLimit = 64 << 10
	listLimit   = 1 << 20
)

const (
	pingAfter   = 5 * time.Second
	pingTimeout = 5 * time.Second
)

type Answer struct {
	Status      int
	ContentType string
	Body        []byte
}

// Upstream reaches only the configured website and follows no redirect. After a missed
// deadline it drops its idle connections, so later checks do not queue behind a stalled route.
type Upstream struct {
	base   string
	client *http.Client
	clock  func() time.Time
	offset atomic.Int64
}

func NewUpstream(website string, transport http.RoundTripper, clock func() time.Time) *Upstream {
	return &Upstream{
		base:  website,
		clock: clock,
		client: &http.Client{
			Transport: transport,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

// Transport ignores proxy settings, so traffic goes nowhere but the website, and pings idle
// HTTP/2 connections, so a route that stalls without failing is dropped.
func Transport() *http.Transport { return newTransport(nil) }

func newTransport(roots *x509.CertPool) *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil
	if roots != nil {
		t.TLSClientConfig = &tls.Config{RootCAs: roots}
	}
	t.HTTP2 = &http.HTTP2Config{SendPingTimeout: pingAfter, PingTimeout: pingTimeout}
	return t
}

// Now is the host clock corrected by the offset from the website's last Date header, so a
// drifting host still signs inside the website's window without any time-sync change.
func (u *Upstream) Now() time.Time {
	return u.clock().Add(time.Duration(u.offset.Load()) * time.Second)
}

func (u *Upstream) newRequest(ctx context.Context, s ServerConfig, method, endpoint, query string, body []byte, ts int64) *http.Request {
	target := u.base + "/" + endpoint
	if query != "" {
		target += "?" + query
	}
	var rdr io.Reader
	if body != nil {
		rdr = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, rdr)
	if err != nil {
		panic(err)
	}
	hash := contentSHA(body)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("X-LL-Server", s.Name)
	req.Header.Set("X-LL-Timestamp", strconv.FormatInt(ts, 10))
	req.Header.Set("X-LL-Content-SHA256", hash)
	req.Header.Set("X-LL-Signature", Sign(s.Key, s.Name, method, req.URL.RequestURI(), ts, hash))
	return req
}

func (u *Upstream) do(req *http.Request, limit int64) (Answer, Kind) {
	resp, err := u.client.Do(req)
	if err != nil {
		return Answer{}, u.failure(req.Context(), err)
	}
	defer resp.Body.Close()
	if t, err := http.ParseTime(resp.Header.Get("Date")); err == nil {
		u.offset.Store(t.Unix() - u.clock().Unix())
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return Answer{}, u.failure(req.Context(), err)
	}
	if int64(len(data)) > limit {
		if resp.StatusCode == http.StatusOK {
			return Answer{}, KindInvalid
		}
		return Answer{}, KindStatus
	}
	return Answer{Status: resp.StatusCode, ContentType: resp.Header.Get("Content-Type"), Body: data}, ""
}

func (u *Upstream) failure(ctx context.Context, err error) Kind {
	var timeout interface{ Timeout() bool }
	if ctx.Err() != nil || (errors.As(err, &timeout) && timeout.Timeout()) {
		u.client.CloseIdleConnections()
		return KindTimeout
	}
	return KindConnect
}

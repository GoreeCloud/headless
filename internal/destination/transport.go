// SPDX-License-Identifier: Apache-2.0
package destination

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"
	"unicode/utf8"
)

const maxResponseBytes = 64 << 10
const fetchDeadline = 10 * time.Second

// No production caller or default resolver is installed. A future caller must
// qualify resolver custody and independent egress controls before using fetch.
type lookupFunc func(context.Context, string) ([]string, error)
type pinnedRequest func(*http.Request, netip.Addr) (*http.Response, error)
type fetchResult struct {
	Body []byte
	Hops int
}

// dialPinned verifies the kernel-reported TCP peer before any TLS or HTTP data.
// Only a numeric address is passed to the dialer. No DNS fallback.
func dialPinned(ctx context.Context, pin netip.AddrPort) (net.Conn, error) {
	if !pin.Addr().Is4() || pin.Port() == 0 {
		return nil, errors.New("invalid pin")
	}
	dialer := net.Dialer{Timeout: 3 * time.Second, KeepAlive: -1}
	c, e := dialer.DialContext(ctx, "tcp4", pin.String())
	if e != nil {
		return nil, errors.New("connection failed")
	}
	if e = verifyPeer(c, pin); e != nil {
		c.Close()
		return nil, e
	}
	return c, nil
}
func verifyPeer(c net.Conn, pin netip.AddrPort) error {
	remote, ok := c.RemoteAddr().(*net.TCPAddr)
	if !ok || remote.AddrPort().Addr().Unmap() != pin.Addr() || remote.AddrPort().Port() != pin.Port() {
		return errors.New("actual peer pin mismatch")
	}
	return nil
}

// This lower-level helper permits a test-owned loopback pin and test CA only
// when directly invoked by package tests. fetch always screens the address
// and uses port 443 and the system trust store.
func newPinnedTransport(host string, pin netip.AddrPort, roots *x509.CertPool) *http.Transport {
	return &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			if network != "tcp" || address != net.JoinHostPort(host, "443") {
				return nil, errors.New("unexpected dial target")
			}
			return dialPinned(ctx, pin)
		},
		TLSClientConfig:        &tls.Config{ServerName: host, RootCAs: roots, MinVersion: tls.VersionTLS12, NextProtos: []string{"http/1.1"}},
		TLSNextProto:           map[string]func(string, *tls.Conn) http.RoundTripper{},
		TLSHandshakeTimeout:    3 * time.Second,
		ResponseHeaderTimeout:  3 * time.Second,
		MaxResponseHeaderBytes: 16 << 10,
		DisableCompression:     true, DisableKeepAlives: true,
		MaxConnsPerHost: 1,
	}
}
func fetch(ctx context.Context, p Policy, start string, lookup lookupFunc) (fetchResult, error) {
	return fetchWith(ctx, p, start, lookup, func(req *http.Request, pin netip.Addr) (*http.Response, error) {
		// Defense in depth before creating a transport.
		if _, ok := publicIPv4(pin.String()); !ok {
			return nil, errors.New("address denied")
		}
		tr := newPinnedTransport(req.URL.Host, netip.AddrPortFrom(pin, 443), nil)
		defer tr.CloseIdleConnections()
		return tr.RoundTrip(req)
	})
}
func fetchWith(ctx context.Context, p Policy, start string, lookup lookupFunc, request pinnedRequest) (fetchResult, error) {
	var out fetchResult
	if ValidatePolicy(p) != nil || lookup == nil || request == nil {
		return out, errors.New("invalid fetch policy")
	}
	ctx, cancel := context.WithTimeout(ctx, fetchDeadline)
	defer cancel()
	allowed := map[string]bool{}
	for _, v := range p.Destinations {
		allowed[v] = true
	}
	seen := map[string]bool{}
	initial, e := parseTarget(start)
	if e != nil {
		return out, errors.New("invalid destination")
	}
	current := start
	for i := 0; i < MaxHops; i++ {
		if ctx.Err() != nil {
			return out, errors.New("fetch deadline or cancellation")
		}
		t, e := parseTarget(current)
		if e != nil || !allowed[current] || t.host != initial.host || seen[current] {
			return out, errors.New("destination denied")
		}
		seen[current] = true
		// Fully qualified DNS name prevents resolver search-suffix expansion.
		answers, e := lookup(ctx, t.host+".")
		if e != nil {
			return out, errors.New("resolution failed")
		}
		pin, reason := selectPin(answers)
		if reason != "" {
			return out, errors.New(reason)
		}
		if ctx.Err() != nil {
			return out, errors.New("fetch deadline or cancellation")
		}
		req, e := http.NewRequestWithContext(ctx, http.MethodGet, current, nil)
		if e != nil {
			return out, errors.New("invalid request")
		}
		req.Header.Set("Accept", "text/plain")
		req.Header.Set("Accept-Encoding", "identity")
		req.Header.Set("User-Agent", "GoreeCloud-Headless-Preview/1")
		resp, e := request(req, pin)
		if e != nil {
			return out, errors.New("HTTPS request failed")
		}
		if resp == nil || resp.Body == nil {
			return out, errors.New("invalid response")
		}
		out.Hops = i + 1
		if resp.StatusCode == 301 || resp.StatusCode == 302 || resp.StatusCode == 303 || resp.StatusCode == 307 || resp.StatusCode == 308 {
			locations := resp.Header.Values("Location")
			resp.Body.Close()
			if len(locations) != 1 || i+1 >= MaxHops {
				return out, errors.New("redirect denied")
			}
			// Absolute canonical destinations only. No implicit URL resolution.
			current = locations[0]
			continue
		}
		body, e := readPlainResponse(resp)
		if e != nil {
			return out, e
		}
		if ctx.Err() != nil {
			return out, errors.New("fetch deadline or cancellation")
		}
		out.Body = body
		return out, nil
	}
	return out, errors.New("redirect limit")
}
func readPlainResponse(resp *http.Response) ([]byte, error) {
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.ContentLength > maxResponseBytes || resp.Uncompressed || len(resp.Header.Values("Content-Encoding")) != 0 {
		return nil, errors.New("response denied")
	}
	types := resp.Header.Values("Content-Type")
	if len(types) != 1 {
		return nil, errors.New("content type denied")
	}
	typ, params, e := mime.ParseMediaType(types[0])
	if e != nil || typ != "text/plain" || len(params) > 1 || (len(params) == 1 && !strings.EqualFold(params["charset"], "utf-8")) {
		return nil, errors.New("content type denied")
	}
	b, e := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if e != nil || len(b) > maxResponseBytes || !utf8.Valid(b) {
		return nil, errors.New("response size or encoding denied")
	}
	return b, nil
}

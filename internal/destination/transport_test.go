// SPDX-License-Identifier: Apache-2.0
package destination

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestPinnedTLSLoopback(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Method != "GET" || r.URL.Path != "/report" || r.TLS == nil || r.TLS.Version < tls.VersionTLS12 || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			t.Error("unexpected request")
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		io.WriteString(w, "synthetic verified text")
	}))
	defer server.Close()
	cert := server.Certificate()
	if len(cert.DNSNames) == 0 {
		t.Fatal("test certificate requires DNS name")
	}
	host := cert.DNSNames[0]
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	pin := server.Listener.Addr().(*net.TCPAddr).AddrPort()
	pin = netip.AddrPortFrom(pin.Addr().Unmap(), pin.Port())
	if _, ok := publicIPv4(pin.Addr().String()); ok {
		t.Fatal("test pin admitted by production policy")
	}
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	request := func(name string, ca *x509.CertPool) (*http.Response, error) {
		tr := newPinnedTransport(name, pin, ca)
		defer tr.CloseIdleConnections()
		ctx, cancel := context.WithTimeout(context.Background(), time.Second*5)
		t.Cleanup(cancel)
		req, e := http.NewRequestWithContext(ctx, "GET", "https://"+name+"/report", nil)
		if e != nil {
			t.Fatal(e)
		}
		return tr.RoundTrip(req)
	}
	r, e := request(host, roots)
	if e != nil {
		t.Fatal(e)
	}
	body, e := readPlainResponse(r)
	if e != nil || string(body) != "synthetic verified text" {
		t.Fatal(string(body), e)
	}
	if _, e = request("wrong.example.invalid", roots); e == nil {
		t.Fatal("wrong TLS hostname accepted")
	}
	if _, e = request(host, x509.NewCertPool()); e == nil {
		t.Fatal("untrusted certificate accepted")
	}
	if hits.Load() != 1 {
		t.Fatal("failed TLS reached HTTP handler", hits.Load())
	}
	// Verify real TCP peer and port; no application bytes sent.
	c, e := dialPinned(context.Background(), pin)
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	wrong := netip.AddrPortFrom(netip.MustParseAddr("1.1.1.1"), pin.Port())
	if verifyPeer(c, wrong) == nil {
		t.Fatal("wrong observed IP accepted")
	}
	wrong = netip.AddrPortFrom(pin.Addr(), 0)
	if verifyPeer(c, wrong) == nil {
		t.Fatal("wrong observed port accepted")
	}
}

func fakeResponse(status int, body string, headers http.Header) *http.Response {
	if headers == nil {
		headers = make(http.Header)
	}
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: headers, ContentLength: -1}
}
func TestFetchPolicy(t *testing.T) {
	p := Policy{1, []string{a, b, c}}
	plain := http.Header{"Content-Type": []string{"text/plain; charset=UTF-8"}}
	calls := 0
	lookup := func(ctx context.Context, host string) ([]string, error) {
		if host != "example.com." {
			t.Fatal("unexpected DNS name", host)
		}
		return []string{"8.8.8.8", "1.1.1.1"}, nil
	}
	request := func(req *http.Request, pin netip.Addr) (*http.Response, error) {
		calls++
		if pin.String() != "1.1.1.1" || req.Method != "GET" || req.Body != nil || req.Header.Get("Accept-Encoding") != "identity" || req.Header.Get("Authorization") != "" || req.Header.Get("Cookie") != "" || req.Header.Get("Referer") != "" {
			t.Fatal("unexpected request")
		}
		if req.URL.String() == a {
			return fakeResponse(302, "", http.Header{"Location": []string{b}}), nil
		}
		if req.URL.String() != b {
			t.Fatal("unexpected redirect", req.URL)
		}
		return fakeResponse(200, "safe text", plain), nil
	}
	result, e := fetchWith(context.Background(), p, a, lookup, request)
	if e != nil || string(result.Body) != "safe text" || result.Hops != 2 || calls != 2 {
		t.Fatal(result, e, calls)
	}
	for _, location := range []string{c, "/report", "http://example.com/report", "https://example.com/other", "https://example.com/%2e", a} {
		t.Run(location, func(t *testing.T) {
			calls := 0
			_, e := fetchWith(context.Background(), p, a, lookup, func(req *http.Request, pin netip.Addr) (*http.Response, error) {
				calls++
				return fakeResponse(302, "", http.Header{"Location": []string{location}}), nil
			})
			if e == nil || calls != 1 {
				t.Fatal("redirect not denied before second dial", calls, e)
			}
		})
	}
	// A second DNS result containing a private address must be refused before
	// the next connection, including when the first connection was valid.
	lookups := 0
	calls = 0
	_, e = fetchWith(context.Background(), p, a, func(context.Context, string) ([]string, error) {
		lookups++
		if lookups == 1 {
			return []string{"1.1.1.1"}, nil
		}
		return []string{"1.1.1.1", "169.254.169.254"}, nil
	}, request)
	if e == nil || calls != 1 || lookups != 2 {
		t.Fatal("redirect DNS not denied", e, calls, lookups)
	}
	// Actual fetch's public policy denies local addresses before socket creation.
	_, e = fetch(context.Background(), p, a, func(context.Context, string) ([]string, error) { return []string{"127.0.0.1"}, nil })
	if e == nil || e.Error() != "address_denied" {
		t.Fatal(e)
	}
	_, e = fetchWith(context.Background(), p, a, func(context.Context, string) ([]string, error) { return nil, errors.New("private diagnostic") }, request)
	if e == nil || strings.Contains(e.Error(), "private diagnostic") {
		t.Fatal("unsanitized resolver error", e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	calls = 0
	_, e = fetchWith(ctx, p, a, lookup, request)
	if e == nil || calls != 0 {
		t.Fatal("cancelled request reached transport")
	}
}
func TestResponseLimits(t *testing.T) {
	plain := http.Header{"Content-Type": []string{"text/plain"}}
	for _, tc := range []struct {
		name string
		r    *http.Response
	}{
		{"oversized chunked", fakeResponse(200, strings.Repeat("x", maxResponseBytes+1), plain)},
		{"oversized declared", &http.Response{StatusCode: 200, ContentLength: maxResponseBytes + 1, Body: io.NopCloser(strings.NewReader("")), Header: plain}},
		{"html", fakeResponse(200, "<script>", http.Header{"Content-Type": []string{"text/html"}})},
		{"compressed", fakeResponse(200, "data", http.Header{"Content-Type": []string{"text/plain"}, "Content-Encoding": []string{"gzip"}})},
		{"charset", fakeResponse(200, "x", http.Header{"Content-Type": []string{"text/plain; charset=latin1"}})},
		{"unknown parameter", fakeResponse(200, "x", http.Header{"Content-Type": []string{"text/plain; other=x"}})},
		{"invalid UTF8", fakeResponse(200, string([]byte{0xff}), plain)},
		{"multiple content types", fakeResponse(200, "x", http.Header{"Content-Type": []string{"text/plain", "text/html"}})},
		{"auth challenge", fakeResponse(401, "secret", plain)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, e := readPlainResponse(tc.r); e == nil {
				t.Fatal("invalid response accepted")
			}
		})
	}
	if b, e := readPlainResponse(fakeResponse(200, strings.Repeat("x", maxResponseBytes), plain)); e != nil || len(b) != maxResponseBytes {
		t.Fatal("exact limit rejected", e)
	}
}

func TestPinnedResponseBoundary(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		switch r.URL.Path {
		case "/headers":
			w.Header().Set("X-Large", strings.Repeat("a", 32<<10))
			io.WriteString(w, "no")
		case "/body":
			w.WriteHeader(200)
			w.(http.Flusher).Flush()
			io.WriteString(w, strings.Repeat("x", maxResponseBytes+1))
		case "/slow":
			w.WriteHeader(200)
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		default:
			t.Error("unexpected path")
		}
	}))
	defer srv.Close()
	cert := srv.Certificate()
	host := cert.DNSNames[0]
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	pin := srv.Listener.Addr().(*net.TCPAddr).AddrPort()
	pin = netip.AddrPortFrom(pin.Addr().Unmap(), pin.Port())
	for _, path := range []string{"/headers", "/body", "/slow"} {
		t.Run(path, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
			defer cancel()
			tr := newPinnedTransport(host, pin, roots)
			defer tr.CloseIdleConnections()
			req, e := http.NewRequestWithContext(ctx, "GET", "https://"+host+path, nil)
			if e != nil {
				t.Fatal(e)
			}
			resp, e := tr.RoundTrip(req)
			if path == "/headers" {
				if e == nil {
					resp.Body.Close()
					t.Fatal("oversized headers accepted")
				}
				return
			}
			if e != nil {
				t.Fatal(e)
			}
			if _, e = readPlainResponse(resp); e == nil {
				t.Fatal("invalid or stalled body accepted")
			}
		})
	}
}

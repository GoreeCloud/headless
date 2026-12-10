// SPDX-License-Identifier: Apache-2.0
package destination

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func answerA(q []byte, ips ...[4]byte) []byte {
	b := append([]byte(nil), q...)
	binary.BigEndian.PutUint16(b[2:], 0x8180)
	binary.BigEndian.PutUint16(b[6:], uint16(len(ips)))
	for _, a := range ips {
		b = append(b, 0xc0, 0x0c, 0, 1, 0, 1, 0, 0, 0, 30, 0, 4)
		b = append(b, a[:]...)
	}
	return b
}

func TestDNSResponseProfile(t *testing.T) {
	q, e := dnsQuery("example.com.", 42)
	if e != nil {
		t.Fatal(e)
	}
	good := answerA(q, [4]byte{8, 8, 8, 8}, [4]byte{1, 1, 1, 1})
	answers, e := parseAResponse(q, good)
	if e != nil || strings.Join(answers, ",") != "8.8.8.8,1.1.1.1" {
		t.Fatal(answers, e)
	}
	for _, name := range []string{"example.com", "127.0.0.1.", "foo.internal.", "EXAMPLE.com.", "example.com..", "example.com/.", "example.com/path.", "example.com/path/other."} {
		if _, e = dnsQuery(name, 1); e == nil {
			t.Fatal("invalid question accepted", name)
		}
	}
	for _, tc := range []struct {
		name   string
		mutate func([]byte) []byte
	}{
		{"wrong ID", func(b []byte) []byte { b[1] ^= 1; return b }},
		{"wrong question", func(b []byte) []byte { b[13] ^= 1; return b }},
		{"truncated flag", func(b []byte) []byte { b[2] |= 2; return b }},
		{"NXDOMAIN", func(b []byte) []byte { b[3] |= 3; return b }},
		{"no recursion", func(b []byte) []byte { b[3] &^= 0x80; return b }},
		{"unexpected authority", func(b []byte) []byte { b[9] = 1; return b }},
		{"unexpected additional", func(b []byte) []byte { b[11] = 1; return b }},
		{"compression cycle", func(b []byte) []byte { b[len(q)+1] = byte(len(q)); return b }},
		{"alias", func(b []byte) []byte { b[len(q)+3] = 5; return b }},
		{"AAAA", func(b []byte) []byte { b[len(q)+3] = 28; return b }},
		{"wrong class", func(b []byte) []byte { b[len(q)+5] = 3; return b }},
		{"bad RDLENGTH", func(b []byte) []byte { b[len(q)+11] = 5; return b }},
		{"short packet", func(b []byte) []byte { return b[:len(b)-1] }},
		{"trailing bytes", func(b []byte) []byte { return append(b, 0) }},
		{"private mixed answer", func(b []byte) []byte { return answerA(q, [4]byte{1, 1, 1, 1}, [4]byte{127, 0, 0, 1}) }},
		{"metadata", func(b []byte) []byte { return answerA(q, [4]byte{169, 254, 169, 254}) }},
		{"duplicate", func(b []byte) []byte { return answerA(q, [4]byte{1, 1, 1, 1}, [4]byte{1, 1, 1, 1}) }},
		{"no answer", func(b []byte) []byte { return answerA(q) }},
		{"too many", func(b []byte) []byte { return answerA(q, make([][4]byte, 9)...) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := tc.mutate(bytes.Clone(good))
			if _, e := parseAResponse(q, b); e == nil {
				t.Fatal("invalid DNS response accepted")
			}
		})
	}
}
func FuzzDNSResponse(f *testing.F) {
	q, _ := dnsQuery("example.com.", 42)
	f.Add(answerA(q, [4]byte{1, 1, 1, 1}))
	f.Add([]byte{0, 1, 2})
	f.Fuzz(func(t *testing.T, b []byte) {
		if len(b) > dnsMaxMessage+1 {
			return
		}
		if a, e := parseAResponse(q, b); e == nil {
			if _, reason := selectPin(a); reason != "" {
				t.Fatal("invalid answer escaped")
			}
		}
	})
}
func dnsTestServer(t *testing.T, respond func([]byte, net.Conn)) resolverEndpoint {
	t.Helper()
	pub, priv, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	const name = "resolver.example.com"
	template := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{name}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, e := x509.CreateCertificate(rand.Reader, template, template, pub, priv)
	if e != nil {
		t.Fatal(e)
	}
	cert, e := x509.ParseCertificate(der)
	if e != nil {
		t.Fatal(e)
	}
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	l, e := tls.Listen("tcp4", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: priv}}, MinVersion: tls.VersionTLS12})
	if e != nil {
		t.Fatal(e)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		c, e := l.Accept()
		if e != nil {
			return
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(2 * time.Second))
		var h [2]byte
		if _, e = io.ReadFull(c, h[:]); e != nil {
			return
		}
		n := int(binary.BigEndian.Uint16(h[:]))
		if n < 12 || n > dnsMaxMessage {
			return
		}
		q := make([]byte, n)
		if _, e = io.ReadFull(c, q); e != nil {
			return
		}
		respond(q, c)
	}()
	t.Cleanup(func() { l.Close(); <-done })
	return resolverEndpoint{Address: l.Addr().(*net.TCPAddr).AddrPort(), Hostname: name, Roots: roots}
}
func writeDNS(c net.Conn, b []byte) {
	frame := binary.BigEndian.AppendUint16(nil, uint16(len(b)))
	c.Write(append(frame, b...))
}
func TestDNSOverTLSAndFetch(t *testing.T) {
	endpoint := dnsTestServer(t, func(q []byte, c net.Conn) {
		expected, _ := dnsQuery("example.com.", binary.BigEndian.Uint16(q))
		if !bytes.Equal(q, expected) {
			t.Error("unexpected question")
			return
		}
		writeDNS(c, answerA(q, [4]byte{8, 8, 8, 8}, [4]byte{1, 1, 1, 1}))
	})
	if _, e := newResolver(endpoint); e == nil {
		t.Fatal("production resolver accepted loopback ephemeral endpoint")
	}
	// Explicitly test only: real TLS resolution, then simulated public pinned
	// transport. No actual connection to the synthetic public answer.
	lookup := func(ctx context.Context, host string) ([]string, error) { return resolveA(ctx, endpoint, host) }
	r, e := fetchWith(context.Background(), Policy{1, []string{a}}, a, lookup, func(req *http.Request, pin netip.Addr) (*http.Response, error) {
		if pin.String() != "1.1.1.1" {
			t.Fatal("wrong DNS pin")
		}
		return fakeResponse(200, "fixture", http.Header{"Content-Type": []string{"text/plain"}}), nil
	})
	if e != nil || string(r.Body) != "fixture" || r.Hops != 1 {
		t.Fatal(r, e)
	}
}
func TestDNSTLSRefusals(t *testing.T) {
	for _, kind := range []string{"wrong hostname", "wrong trust", "oversize frame", "partial frame", "mixed answer", "cancelled read"} {
		t.Run(kind, func(t *testing.T) {
			ready := make(chan struct{})
			endpoint := dnsTestServer(t, func(q []byte, c net.Conn) {
				close(ready)
				switch kind {
				case "oversize frame":
					c.Write([]byte{0x10, 0x01})
				case "partial frame":
					c.Write([]byte{0, 40, 0})
				case "mixed answer":
					writeDNS(c, answerA(q, [4]byte{1, 1, 1, 1}, [4]byte{10, 0, 0, 1}))
				case "cancelled read":
					c.Read(make([]byte, 1))
				default:
					t.Error("untrusted TLS reached DNS query")
				}
			})
			if kind == "wrong hostname" {
				endpoint.Hostname = "wrong.example.com"
			}
			if kind == "wrong trust" {
				endpoint.Roots = x509.NewCertPool()
			}
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			if kind == "cancelled read" {
				go func() {
					select {
					case <-ready:
						cancel()
					case <-ctx.Done():
					}
				}()
			}
			if _, e := resolveA(ctx, endpoint, "example.com."); e == nil {
				t.Fatal("invalid DNS exchange accepted")
			}
		})
	}
}
func TestResolverEnrollment(t *testing.T) {
	roots := x509.NewCertPool()
	for _, ip := range []string{"10.0.0.2:853", "1.1.1.1:853"} {
		if _, e := newResolver(resolverEndpoint{netip.MustParseAddrPort(ip), "resolver.example.com", roots}); e != nil {
			t.Fatal(e)
		}
	}
	for _, ip := range []string{"127.0.0.1:853", "169.254.1.1:853", "0.0.0.0:853", "224.0.0.1:853", "255.255.255.255:853", "[::1]:853", "1.1.1.1:53", "100.64.0.1:853"} {
		if _, e := newResolver(resolverEndpoint{netip.MustParseAddrPort(ip), "resolver.example.com", roots}); e == nil {
			t.Fatal("invalid endpoint enrolled", ip)
		}
	}
	if _, e := newResolver(resolverEndpoint{netip.MustParseAddrPort("10.0.0.2:853"), "resolver.example.com", nil}); e == nil {
		t.Fatal("implicit trust accepted")
	}
}

func TestDNSHostCannotContainURLPath(t *testing.T) {
	roots := x509.NewCertPool()
	for _, host := range []string{"resolver.example.com/path", "resolver.example.com/a/b", "resolver.example.com/", "resolver.example.com?x"} {
		if _, err := newResolver(resolverEndpoint{netip.MustParseAddrPort("10.0.0.2:853"), host, roots}); err == nil {
			t.Fatal("accepted non-host resolver identity")
		}
	}
	if !canonicalDNSHost("resolver.example.com") {
		t.Fatal("rejected valid hostname")
	}
}

// SPDX-License-Identifier: Apache-2.0
package destination

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"errors"
	"io"
	"net/netip"
	"strings"
	"time"
)

const dnsMaxMessage = 4096
const dnsDeadline = 3 * time.Second

// An explicitly enrolled resolver is a distinct trusted infrastructure endpoint,
// not a website destination. No default resolver or endpoint discovery exists.
// The caller must independently authorize the endpoint and trust roots.
type resolverEndpoint struct {
	Address  netip.AddrPort
	Hostname string
	Roots    *x509.CertPool
}

func validateResolver(e resolverEndpoint) error {
	if !e.Address.Addr().Is4() || e.Address.Port() != 853 || e.Roots == nil {
		return errors.New("explicit IPv4 DNS TLS endpoint and trust required")
	}
	// The resolver is an infrastructure host, not an arbitrary website; require
	// canonical ASCII DNS certificate identity, not an IP or wildcard.
	if !canonicalDNSHost(e.Hostname) {
		return errors.New("invalid DNS certificate identity")
	}
	a := e.Address.Addr()
	if _, ok := publicIPv4(a.String()); !ok && !a.IsPrivate() {
		return errors.New("invalid resolver address")
	}
	return nil
}
func newResolver(e resolverEndpoint) (lookupFunc, error) {
	if err := validateResolver(e); err != nil {
		return nil, err
	}
	// Clone explicit CA set before capturing the immutable enrollment.
	e.Roots = e.Roots.Clone()
	return func(ctx context.Context, host string) ([]string, error) { return resolveA(ctx, e, host) }, nil
}

// Reuse the destination grammar, but accept only the exact hostname.
func canonicalDNSHost(host string) bool {
	t, err := parseTarget("https://" + host + "/")
	return err == nil && t.host == host && t.path == "/"
}
func dnsQuery(host string, id uint16) ([]byte, error) {
	if !strings.HasSuffix(host, ".") {
		return nil, errors.New("absolute DNS name required")
	}
	if !canonicalDNSHost(strings.TrimSuffix(host, ".")) {
		return nil, errors.New("invalid DNS name")
	}
	q := make([]byte, 12)
	binary.BigEndian.PutUint16(q, id)
	binary.BigEndian.PutUint16(q[2:], 0x0100) // RD
	binary.BigEndian.PutUint16(q[4:], 1)
	for _, l := range strings.Split(strings.TrimSuffix(host, "."), ".") {
		q = append(q, byte(len(l)))
		q = append(q, l...)
	}
	q = append(q, 0, 0, 1, 0, 1) // root, A, IN
	return q, nil
}

// Deliberately narrow wire profile: one exact echoed question, one to eight
// A/IN answers for that same owner, no aliases or authority/additional data.
// Accept only a literal owner or the exact pointer to the original QNAME.
// Do not follow arbitrary DNS compression pointers.
func parseAResponse(q, b []byte) ([]string, error) {
	bad := errors.New("DNS response denied")
	if len(q) < 17 || len(b) < len(q) || len(b) > dnsMaxMessage || !bytes.Equal(q[:2], b[:2]) || !bytes.Equal(q[12:], b[12:len(q)]) {
		return nil, bad
	}
	flags := binary.BigEndian.Uint16(b[2:])
	// QR, RD, RA required; optional AA and AD. Reject TC, opcode, rcode, CD/Z.
	if flags&0x8180 != 0x8180 || flags & ^uint16(0x85a0) != 0 || binary.BigEndian.Uint16(b[4:]) != 1 || binary.BigEndian.Uint32(b[8:12]) != 0 {
		return nil, bad
	}
	n := int(binary.BigEndian.Uint16(b[6:]))
	if n < 1 || n > MaxAnswers {
		return nil, bad
	}
	pos := len(q)
	owner := q[12 : len(q)-4]
	out := make([]string, 0, n)
	for i := 0; i < n; i++ {
		if pos+2 > len(b) {
			return nil, bad
		}
		switch {
		case b[pos] == 0xc0 && b[pos+1] == 0x0c:
			pos += 2
		case len(b)-pos >= len(owner) && bytes.Equal(b[pos:pos+len(owner)], owner):
			pos += len(owner)
		default:
			return nil, bad
		}
		if len(b)-pos < 14 || binary.BigEndian.Uint16(b[pos:]) != 1 || binary.BigEndian.Uint16(b[pos+2:]) != 1 || binary.BigEndian.Uint16(b[pos+8:]) != 4 {
			return nil, bad
		}
		var a [4]byte
		copy(a[:], b[pos+10:pos+14])
		pos += 14
		out = append(out, netip.AddrFrom4(a).String())
	}
	if pos != len(b) {
		return nil, bad
	}
	if _, reason := selectPin(out); reason != "" {
		return nil, errors.New(reason)
	}
	return out, nil
}

// Lower-level function used by test-owned TLS endpoints on ephemeral ports.
// The enrolled resolver constructor enforces production endpoint constraints.
func resolveA(ctx context.Context, e resolverEndpoint, host string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, dnsDeadline)
	defer cancel()
	var id [2]byte
	if _, err := rand.Read(id[:]); err != nil {
		return nil, errors.New("DNS query ID unavailable")
	}
	q, err := dnsQuery(host, binary.BigEndian.Uint16(id[:]))
	if err != nil {
		return nil, err
	}
	c, err := dialPinned(ctx, e.Address)
	if err != nil {
		return nil, errors.New("DNS connection failed")
	}
	defer c.Close()
	// Close the connection on cancellation, even during frame read/write.
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	deadline, _ := ctx.Deadline()
	if err = c.SetDeadline(deadline); err != nil {
		return nil, errors.New("DNS deadline unavailable")
	}
	tc := tls.Client(c, &tls.Config{ServerName: e.Hostname, RootCAs: e.Roots, MinVersion: tls.VersionTLS12})
	if err = tc.HandshakeContext(ctx); err != nil {
		return nil, errors.New("DNS TLS authentication failed")
	}
	frame := binary.BigEndian.AppendUint16(nil, uint16(len(q)))
	frame = append(frame, q...)
	if n, err := tc.Write(frame); err != nil || n != len(frame) {
		return nil, errors.New("DNS query write failed")
	}
	var prefix [2]byte
	if _, err = io.ReadFull(tc, prefix[:]); err != nil {
		return nil, errors.New("DNS frame unavailable")
	}
	n := int(binary.BigEndian.Uint16(prefix[:]))
	if n < 12 || n > dnsMaxMessage {
		return nil, errors.New("DNS frame size denied")
	}
	b := make([]byte, n)
	if _, err = io.ReadFull(tc, b); err != nil {
		return nil, errors.New("DNS frame incomplete")
	}
	if ctx.Err() != nil {
		return nil, errors.New("DNS deadline or cancellation")
	}
	return parseAResponse(q, b)
}

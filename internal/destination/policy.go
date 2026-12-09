// SPDX-License-Identifier: Apache-2.0
// Package destination contains the offline policy and an internal restricted
// transport foundation. Browser network access is not enabled.
package destination

import (
	"errors"
	"net/netip"
	"net/url"
	"regexp"
	"sort"
	"strings"
)

const MaxHops = 4
const MaxDestinations = 16
const MaxAnswers = 8

var label = regexp.MustCompile("^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$")
var tld = regexp.MustCompile("^[a-z]{2,63}$")
var pathRE = regexp.MustCompile("^/[A-Za-z0-9._~/-]*$")
var blockedSuffixes = []string{"localhost", "local", "internal", "home", "lan", "test", "invalid", "example", "onion", "arpa", "corp"}
var deniedPrefixes = func() []netip.Prefix {
	// Conservative exclusions, including all IANA special-use ranges, even
	// globally reachable special-purpose anycast assignments. IPv6 is denied.
	raw := []string{"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12", "192.0.0.0/24", "192.0.2.0/24", "192.31.196.0/24", "192.52.193.0/24", "192.88.99.0/24", "192.168.0.0/16", "192.175.48.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "224.0.0.0/4", "240.0.0.0/4"}
	out := make([]netip.Prefix, 0, len(raw))
	for _, s := range raw {
		out = append(out, netip.MustParsePrefix(s))
	}
	return out
}()

type Policy struct {
	Version      int      `json:"version"`
	Destinations []string `json:"destinations"`
}
type Hop struct {
	URL     string   `json:"url"`
	Answers []string `json:"answers"`
	Peer    string   `json:"peer"`
}
type Scenario struct {
	Version int   `json:"version"`
	Hops    []Hop `json:"hops"`
}
type Decision struct {
	Status         string `json:"status"`
	Reason         string `json:"reason,omitempty"`
	Hop            int    `json:"hop"`
	Checked        int    `json:"checked"`
	Scope          string `json:"scope"`
	NetworkEnabled bool   `json:"networkEnabled"`
}
type target struct{ host, path string }

func parseTarget(raw string) (target, error) {
	var t target
	if len(raw) > 2048 || !strings.HasPrefix(raw, "https://") || strings.ContainsAny(strings.TrimPrefix(raw, "https://"), "%?#\\@:\r\n\t ") {
		return t, errors.New("noncanonical URL")
	}
	u, e := url.Parse(raw)
	if e != nil || u.Scheme != "https" || u.User != nil || u.Opaque != "" || u.Host == "" || u.RawPath != "" || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery || u.Host != u.Hostname() {
		return t, errors.New("invalid URL")
	}
	host := u.Host
	if len(host) > 253 || host != strings.ToLower(host) || strings.HasSuffix(host, ".") {
		return t, errors.New("invalid host")
	}
	labels := strings.Split(host, ".")
	if len(labels) < 2 || !tld.MatchString(labels[len(labels)-1]) {
		return t, errors.New("invalid public DNS name")
	}
	for _, s := range labels {
		if !label.MatchString(s) || strings.HasPrefix(s, "xn--") {
			return t, errors.New("ambiguous DNS name")
		}
	}
	for _, s := range blockedSuffixes {
		if host == s || strings.HasSuffix(host, "."+s) {
			return t, errors.New("reserved DNS name")
		}
	}
	if !pathRE.MatchString(u.Path) || strings.Contains(u.Path, "//") {
		return t, errors.New("invalid path")
	}
	for _, s := range strings.Split(u.Path, "/") {
		if s == "." || s == ".." {
			return t, errors.New("dot segment")
		}
	}
	if raw != "https://"+host+u.Path {
		return t, errors.New("noncanonical URL")
	}
	return target{host, u.Path}, nil
}
func publicIPv4(raw string) (netip.Addr, bool) {
	a, e := netip.ParseAddr(raw)
	if e != nil || !a.Is4() || a.String() != raw || !a.IsGlobalUnicast() {
		return netip.Addr{}, false
	}
	for _, p := range deniedPrefixes {
		if p.Contains(a) {
			return netip.Addr{}, false
		}
	}
	return a, true
}
func ValidatePolicy(p Policy) error {
	if p.Version != 1 || p.Destinations == nil || len(p.Destinations) > MaxDestinations {
		return errors.New("invalid policy")
	}
	seen := map[string]bool{}
	for _, v := range p.Destinations {
		if _, e := parseTarget(v); e != nil || seen[v] {
			return errors.New("invalid or duplicate policy destination")
		}
		seen[v] = true
	}
	return nil
}

// Evaluate uses supplied synthetic observations only. The deterministic pin is
// the smallest validated address. Every answer must pass, not just the pin.
// A future transport must actually dial the pin, validate the socket peer and
// preserve the original hostname for certificate validation. This evaluator itself does not dial.
func Evaluate(p Policy, s Scenario) Decision {
	d := Decision{Status: "denied", Scope: "offline-policy-simulation", Hop: 0}
	deny := func(reason string) Decision { d.Reason = reason; return d }
	if ValidatePolicy(p) != nil {
		return deny("invalid_policy")
	}
	if s.Version != 1 || len(s.Hops) < 1 || len(s.Hops) > MaxHops {
		return deny("invalid_hop_count")
	}
	allowed := map[string]bool{}
	for _, v := range p.Destinations {
		allowed[v] = true
	}
	seen := map[string]bool{}
	var origin string
	for i, h := range s.Hops {
		d.Hop = i + 1
		t, e := parseTarget(h.URL)
		if e != nil {
			return deny("invalid_url")
		}
		if !allowed[h.URL] {
			return deny("destination_not_allowed")
		}
		if i == 0 {
			origin = t.host
		} else if t.host != origin {
			return deny("cross_origin_redirect")
		}
		if seen[h.URL] {
			return deny("redirect_loop")
		}
		seen[h.URL] = true
		pin, reason := selectPin(h.Answers)
		if reason != "" {
			return deny(reason)
		}
		peer, ok := publicIPv4(h.Peer)
		if !ok || peer != pin {
			return deny("peer_pin_mismatch")
		}
		d.Checked++
	}
	d.Status = "simulation_passed"
	d.Reason = ""
	return d
}

func selectPin(answers []string) (netip.Addr, string) {
	if len(answers) < 1 || len(answers) > MaxAnswers {
		return netip.Addr{}, "invalid_dns_answer_count"
	}
	addresses := make([]netip.Addr, 0, len(answers))
	unique := map[netip.Addr]bool{}
	for _, raw := range answers {
		a, ok := publicIPv4(raw)
		if !ok {
			return netip.Addr{}, "address_denied"
		}
		if unique[a] {
			return netip.Addr{}, "duplicate_dns_answer"
		}
		unique[a] = true
		addresses = append(addresses, a)
	}
	sort.Slice(addresses, func(i, j int) bool { return addresses[i].Less(addresses[j]) })
	return addresses[0], ""
}

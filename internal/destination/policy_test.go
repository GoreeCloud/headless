// SPDX-License-Identifier: Apache-2.0
package destination

import (
	"strings"
	"testing"
)

const a = "https://example.com/"
const b = "https://example.com/report"
const c = "https://example.org/"

func validHop(v string) Hop {
	return Hop{URL: v, Answers: []string{"8.8.8.8", "1.1.1.1"}, Peer: "1.1.1.1"}
}
func TestPolicyEvaluation(t *testing.T) {
	p := Policy{1, []string{a, b, c}}
	good := Scenario{1, []Hop{validHop(a), validHop(b)}}
	d := Evaluate(p, good)
	if d.Status != "simulation_passed" || d.Checked != 2 || d.NetworkEnabled {
		t.Fatal(d)
	}
	for _, tc := range []struct {
		name   string
		p      Policy
		s      Scenario
		reason string
	}{
		{"empty allowlist", Policy{1, []string{}}, good, "destination_not_allowed"},
		{"missing policy", Policy{1, nil}, good, "invalid_policy"},
		{"duplicate policy", Policy{1, []string{a, a}}, good, "invalid_policy"},
		{"unknown path", p, Scenario{1, []Hop{validHop("https://example.com/other")}}, "destination_not_allowed"},
		{"cross origin", p, Scenario{1, []Hop{validHop(a), validHop(c)}}, "cross_origin_redirect"},
		{"redirect loop", p, Scenario{1, []Hop{validHop(a), validHop(b), validHop(a)}}, "redirect_loop"},
		{"redirect count", p, Scenario{1, []Hop{validHop(a), validHop(b), validHop(a), validHop(b), validHop(a)}}, "invalid_hop_count"},
		{"no DNS", p, Scenario{1, []Hop{{URL: a, Peer: "1.1.1.1"}}}, "invalid_dns_answer_count"},
		{"mixed DNS", p, Scenario{1, []Hop{{URL: a, Answers: []string{"1.1.1.1", "127.0.0.1"}, Peer: "1.1.1.1"}}}, "address_denied"},
		{"duplicate DNS", p, Scenario{1, []Hop{{URL: a, Answers: []string{"1.1.1.1", "1.1.1.1"}, Peer: "1.1.1.1"}}}, "duplicate_dns_answer"},
		{"rebinding peer", p, Scenario{1, []Hop{{URL: a, Answers: []string{"1.1.1.1"}, Peer: "127.0.0.1"}}}, "peer_pin_mismatch"},
		{"different public peer", p, Scenario{1, []Hop{{URL: a, Answers: []string{"1.1.1.1"}, Peer: "8.8.8.8"}}}, "peer_pin_mismatch"},
		{"other answer not pin", p, Scenario{1, []Hop{{URL: a, Answers: []string{"1.1.1.1", "8.8.8.8"}, Peer: "8.8.8.8"}}}, "peer_pin_mismatch"},
		{"redirect rebinding", p, Scenario{1, []Hop{validHop(a), {URL: b, Answers: []string{"169.254.169.254"}, Peer: "169.254.169.254"}}}, "address_denied"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := Evaluate(tc.p, tc.s)
			if r.Status != "denied" || r.Reason != tc.reason || r.NetworkEnabled {
				t.Fatal(r)
			}
		})
	}
}
func TestStrictURL(t *testing.T) {
	for _, s := range []string{"http://example.com/", "file:///etc/passwd", "javascript:alert(1)", "https://example.com", "https://EXAMPLE.com/", "https://example.com./", "https://example.com:443/", "https://example.com:8443/", "https://user@example.com/", "https://example.com@evil.com/", "https://example.com\\@evil.com/", "https://example.com/%2e%2e/", "https://example.com/../", "https://example.com/./", "https://example.com//a", "https://example.com/?x=1", "https://example.com/#x", "https://example.com/\n", "https://example.com/ ", "https://127.0.0.1/", "https://2130706433/", "https://0177.0.0.1/", "https://0x7f000001/", "https://[::1]/", "https://localhost/", "https://foo.local/", "https://foo.internal/", "https://xn--bcher-kva.com/", "https://bücher.com/", "https://" + strings.Repeat("a", 64) + ".com/", "https://example.com/" + strings.Repeat("a", 2048)} {
		if _, e := parseTarget(s); e == nil {
			t.Errorf("accepted %q", s)
		}
	}
	for _, s := range []string{a, b, "https://sub.example.com/A-1_2.~"} {
		if _, e := parseTarget(s); e != nil {
			t.Fatal(s, e)
		}
	}
}
func TestAddressExclusions(t *testing.T) {
	for _, s := range []string{"0.0.0.0", "0.1.2.3", "10.0.0.1", "100.64.0.1", "127.1.2.3", "169.254.169.254", "172.31.255.255", "192.0.0.9", "192.0.2.1", "192.31.196.1", "192.52.193.1", "192.88.99.1", "192.168.0.1", "192.175.48.1", "198.19.1.1", "198.51.100.1", "203.0.113.1", "224.0.0.1", "240.0.0.1", "255.255.255.255", "::1", "::ffff:1.1.1.1", "2001:4860:4860::8888", "fe80::1%eth0", "01.1.1.1", "127.1", "0x7f000001"} {
		if _, ok := publicIPv4(s); ok {
			t.Errorf("accepted %s", s)
		}
	}
	for _, s := range []string{"1.1.1.1", "8.8.8.8", "100.63.255.255", "100.128.0.0", "172.32.0.0"} {
		if _, ok := publicIPv4(s); !ok {
			t.Errorf("denied %s", s)
		}
	}
}
func FuzzTarget(f *testing.F) {
	for _, s := range []string{a, "https://127.0.0.1/", "https://example.com/%2e", "https://example.com:443/"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if v, e := parseTarget(s); e == nil {
			if s != "https://"+v.host+v.path || ValidatePolicy(Policy{1, []string{s}}) != nil {
				t.Fatal("noncanonical accepted")
			}
		}
	})
}

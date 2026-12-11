// SPDX-License-Identifier: Apache-2.0
package main

import (
	"strings"
	"testing"
)

func TestStrictWorkerReceipt(t *testing.T) {
	const base = `{"engine":"chromium","playwright":"1.65.2"`
	for _, raw := range []string{
		base + `,"sandboxRequired":true}`,
		base + `,"fixtureState":{"before":false,"after":true},"preferences":{"theme":"light","locale":"en-US","dark":false},"trace":[{"stage":"browser_launched","elapsedMs":0}]}`,
		base + `,"document":{"inputSha256":"a","textSha256":"b","paragraphs":1,"scriptDisabled":true,"networkDenied":true}}`,
	} {
		var r result
		if e := decodeWorkerReceipt([]byte(raw), &r); e != nil || r.Engine != "chromium" {
			t.Fatalf("valid evidence rejected: %v", e)
		}
	}
	invalid := []string{
		`null`, `[]`, `{}`, `{"Engine":"chromium","playwright":"1.65.2"}`,
		base + `,"engine":"chromium"}`, base + `,"Engine":"chromium"}`,
		base + `,"\u0065ngine":"chromium"}`, base + `,"unknown":true}`,
		base + `,"fixtureState":{"after":true}}`,
		base + `,"fixtureState":{"before":null,"after":true}}`,
		base + `,"fixtureState":{"before":true,"before":false,"after":true}}`,
		base + `,"preferences":{"theme":"light","locale":"en-US","Dark":false}}`,
		base + `,"preferences":{"theme":"light","locale":"en-US"}}`,
		base + `,"trace":[{"stage":"browser_launched"}]}`,
		base + `,"trace":[{"stage":"browser_launched","elapsedMs":null}]}`,
		base + `,"trace":[{"stage":"browser_launched","elapsedMs":1.5}]}`,
		base + `,"trace":[{"stage":"browser_launched","elapsedMs":9223372036854775808}]}`,
		base + `,"trace":null}`, base + `,"isolation":null}`,
		base + `,"isolation":{"profile":"x","network":"loopback-only"}}`,
		base + `,"document":{"inputSha256":"a","textSha256":"b","paragraphs":1,"scriptDisabled":true,"networkDenied":true,"extra":1}}`,
		base + `,"trace":[` + strings.Repeat(`{"stage":"x","elapsedMs":0},`, 200) + `{"stage":"x","elapsedMs":0}]}`,
		base + `} {}`, base + `,"title":"` + string([]byte{0xff}) + `"}`,
		base + `,"artifact":"` + strings.Repeat("A", maxOutput) + `"}`,
	}
	for i, raw := range invalid {
		r := result{Engine: "unchanged"}
		if e := decodeWorkerReceipt([]byte(raw), &r); e == nil || r.Engine != "unchanged" {
			t.Fatalf("invalid fixture %d admitted or destination changed", i)
		}
	}
}

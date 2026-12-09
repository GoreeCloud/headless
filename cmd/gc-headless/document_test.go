// SPDX-License-Identifier: Apache-2.0
package main

import (
	"strings"
	"testing"
)

func TestDocumentInput(t *testing.T) {
	good := `{"version":1,"title":"a","paragraphs":["<script>literal</script>"]}`
	if d, e := decodeDocument([]byte(good)); e != nil || documentText(d) != "a\n<script>literal</script>" {
		t.Fatal(e)
	}
	for _, s := range []string{`{"version":1,"title":"a","title":"b","paragraphs":["x"]}`, `{"Version":1,"title":"a","paragraphs":["x"]}`, good + "{}", `{"version":1,"title":"a","paragraphs":["\uD800"]}`, `{"version":1,"title":"a","paragraphs":["\u0000"]}`, strings.Repeat(" ", documentMax+1)} {
		if _, e := decodeDocument([]byte(s)); e == nil {
			t.Fatal("invalid document accepted")
		}
	}
}

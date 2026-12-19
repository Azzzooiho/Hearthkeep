// SPDX-License-Identifier: AGPL-3.0-or-later

package textenc

import (
	"bytes"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	text := []byte("{\"name\": \"Café 🏁\"}\n")
	for _, enc := range []Encoding{UTF8, UTF8BOM, UTF16LE, UTF16LENo, UTF16BE} {
		b := Encode(enc, text)
		got, out, err := Detect(b)
		if err != nil || got != enc || !bytes.Equal(out, text) {
			t.Errorf("%s: detected %s, %q, %v", enc, got, out, err)
		}
	}
}

func TestOddUTF16IsAnError(t *testing.T) {
	if _, _, err := Detect([]byte{0xFF, 0xFE, 'a'}); err == nil {
		t.Fatal("no error")
	}
}

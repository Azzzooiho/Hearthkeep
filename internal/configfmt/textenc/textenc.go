// SPDX-License-Identifier: AGPL-3.0-or-later

// Package textenc detects and writes the text encodings game config files
// use: UTF-8 (with or without a byte order mark) and UTF-16, which Assetto
// Corsa Competizione uses for its cfg/*.json files.
package textenc

import (
	"bytes"
	"encoding/binary"
	"errors"
	"unicode/utf16"
	"unicode/utf8"
)

// Encoding names how a file's bytes are stored.
type Encoding string

// Encodings the panel reads and writes.
const (
	UTF8      Encoding = "utf8"
	UTF8BOM   Encoding = "utf8bom"
	UTF16LE   Encoding = "utf16le" // with a byte order mark
	UTF16LENo Encoding = "utf16le-nobom"
	UTF16BE   Encoding = "utf16be" // with a byte order mark
)

// Detect reports the encoding of data and returns it decoded to UTF-8.
func Detect(data []byte) (Encoding, []byte, error) {
	switch {
	case bytes.HasPrefix(data, []byte{0xFF, 0xFE}):
		s, err := decode16(data[2:], binary.LittleEndian)
		return UTF16LE, s, err
	case bytes.HasPrefix(data, []byte{0xFE, 0xFF}):
		s, err := decode16(data[2:], binary.BigEndian)
		return UTF16BE, s, err
	case bytes.HasPrefix(data, []byte{0xEF, 0xBB, 0xBF}):
		return UTF8BOM, data[3:], nil
	case len(data) >= 2 && len(data)%2 == 0 && data[1] == 0 && data[0] != 0:
		// "{\0" or " \0": UTF-16 LE without a BOM.
		s, err := decode16(data, binary.LittleEndian)
		return UTF16LENo, s, err
	}
	return UTF8, data, nil
}

func decode16(b []byte, order binary.ByteOrder) ([]byte, error) {
	if len(b)%2 != 0 {
		return nil, errors.New("odd number of bytes in a UTF-16 file")
	}
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = order.Uint16(b[2*i:])
	}
	return []byte(string(utf16.Decode(u))), nil
}

// Encode stores UTF-8 text in enc.
func Encode(enc Encoding, text []byte) []byte {
	switch enc {
	case UTF8BOM:
		return append([]byte{0xEF, 0xBB, 0xBF}, text...)
	case UTF16LE, UTF16LENo, UTF16BE:
		var order binary.AppendByteOrder = binary.LittleEndian
		var out []byte
		switch enc {
		case UTF16LE:
			out = []byte{0xFF, 0xFE}
		case UTF16BE:
			order = binary.BigEndian
			out = []byte{0xFE, 0xFF}
		}
		for _, r := range string(text) {
			if r == utf8.RuneError {
				r = '\uFFFD'
			}
			for _, u := range utf16.Encode([]rune{r}) {
				out = order.AppendUint16(out, u)
			}
		}
		return out
	}
	return text
}

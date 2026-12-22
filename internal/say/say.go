// SPDX-License-Identifier: AGPL-3.0-or-later

// Package say holds errors meant for people. The English text stays in the
// code and in the API; its code lets the web page use its own words, from
// web/src/locales/<language>/server.json.
package say

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Error is an error with a code for its text and the values in it.
type Error struct {
	Code   string
	Values []string
	err    error
}

func (e *Error) Error() string { return e.err.Error() }

// Unwrap gives the errors that were wrapped with %w.
func (e *Error) Unwrap() error { return e.err }

// New is errors.New for a text people read.
func New(text string) error {
	return &Error{Code: Code(text), err: errors.New(text)}
}

// Errorf is fmt.Errorf for a text people read. A leading "%w: " is the kind
// of error; it is not part of the text or the values.
func Errorf(format string, args ...any) error {
	err := fmt.Errorf(format, args...)
	if strings.HasPrefix(format, kind) && len(args) > 0 {
		format, args = format[len(kind):], args[1:]
	}
	e := &Error{Code: Code(format), err: err}
	for i, verb := range verbs.FindAllString(strings.ReplaceAll(format, "%%", ""), -1) {
		if i >= len(args) {
			break
		}
		if v := verb[len(verb)-1]; v == 'w' || v == 'q' {
			verb = "%v" // the page adds its own quotes
		}
		e.Values = append(e.Values, fmt.Sprintf(verb, args[i]))
	}
	return e
}

const kind = "%w: "

var (
	verbs = regexp.MustCompile(`%[-+#0]*[0-9]*(?:\.[0-9]+)?[a-zA-Z]`)
	words = regexp.MustCompile(`[A-Za-z0-9]+`)
)

// Code makes the code of a text from its first words.
func Code(format string) string {
	format = strings.TrimPrefix(format, kind)
	format = strings.ReplaceAll(format, "%%", " ")
	format = strings.NewReplacer("'", "", "’", "").Replace(verbs.ReplaceAllString(format, " "))
	var b strings.Builder
	for i, w := range words.FindAllString(format, 8) {
		w = strings.ToLower(w)
		if i > 0 {
			w = strings.ToUpper(w[:1]) + w[1:]
		}
		b.WriteString(w)
	}
	return b.String()
}

// Template is the text with {{0}}, {{1}}… in place of its values, as the
// translation files write it.
func Template(format string) string {
	format = strings.TrimPrefix(format, kind)
	n := -1
	out := verbs.ReplaceAllStringFunc(strings.ReplaceAll(format, "%%", "\x00"), func(v string) string {
		n++
		s := fmt.Sprintf("{{v%d}}", n)
		if strings.HasSuffix(v, "q") {
			return "“" + s + "”"
		}
		return s
	})
	return strings.ReplaceAll(out, "\x00", "%")
}

// Find gives the text meant for people in a chain of errors: the outermost.
func Find(err error) (*Error, bool) {
	var e *Error
	ok := errors.As(err, &e)
	return e, ok
}

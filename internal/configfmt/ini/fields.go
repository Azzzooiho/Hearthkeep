// SPDX-License-Identifier: AGPL-3.0-or-later

package ini

import "strings"

// Unreal Engine games can pack many values into one entry:
//
//	OptionSettings=(ExpRate=1.000000,ServerName="My server",Platforms=(Steam,Xbox))
//
// A path that ends in a name in parentheses addresses one of them:
// "SECTION.OptionSettings(ExpRate)". Written with quotes, as in
// OptionSettings("ServerName"), the value is text and is always stored in
// double quotes. The format has no escapes, so quotes and line breaks are
// left out of values.

// splitField splits "PATH(Field)" or `PATH("Field")`.
func splitField(path string) (entry, field string, quoted, ok bool) {
	if !strings.HasSuffix(path, ")") {
		return "", "", false, false
	}
	entry, field, ok = strings.Cut(path[:len(path)-1], "(")
	if !ok || entry == "" {
		return "", "", false, false
	}
	if len(field) > 2 && field[0] == '"' && field[len(field)-1] == '"' {
		field, quoted = field[1:len(field)-1], true
	}
	return entry, field, quoted, field != ""
}

// splitFields splits "(a=1,b=(x,y),c="d,e")" at its outer commas. ok is
// false when the value is not a complete list.
func splitFields(v string) (parts []string, ok bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil, true
	}
	if len(v) < 2 || v[0] != '(' || v[len(v)-1] != ')' {
		return nil, false
	}
	v = v[1 : len(v)-1]
	depth, inQuotes, start := 0, false, 0
	for i := 0; i < len(v); i++ {
		switch c := v[i]; {
		case c == '"':
			inQuotes = !inQuotes
		case inQuotes:
		case c == '(':
			depth++
		case c == ')':
			if depth--; depth < 0 {
				return nil, false
			}
		case c == ',' && depth == 0:
			parts = append(parts, v[start:i])
			start = i + 1
		}
	}
	if depth != 0 || inQuotes {
		return nil, false
	}
	if strings.TrimSpace(v[start:]) != "" {
		parts = append(parts, v[start:])
	}
	return parts, true
}

// Unpack splits a line like "OptionSettings=(A=1,B=2)" into its key and
// fields. ok is false for any other line.
func Unpack(line string) (key string, fields []string, ok bool) {
	key, v, found := strings.Cut(line, "=")
	if v = strings.TrimSpace(v); !found || !strings.HasPrefix(v, "(") {
		return "", nil, false
	}
	fields, ok = splitFields(v)
	return strings.TrimSpace(key), fields, ok
}

func getField(v, field string) (string, bool) {
	parts, _ := splitFields(v)
	for i := len(parts) - 1; i >= 0; i-- {
		k, val, ok := strings.Cut(parts[i], "=")
		if !ok || !same(strings.TrimSpace(k), field) {
			continue
		}
		val = strings.TrimSpace(val)
		if len(val) >= 2 && val[0] == '"' && val[len(val)-1] == '"' {
			val = val[1 : len(val)-1]
		}
		return val, true
	}
	return "", false
}

// setField returns v with one field changed. A value that is not a
// complete list is damaged (the game ignores it too) and is started anew.
func setField(v, field, value string, quoted bool) string {
	clean := strings.NewReplacer(`"`, "", "\r", "", "\n", " ")
	value = clean.Replace(value)
	if quoted {
		value = `"` + value + `"`
	} else {
		// Unquoted, these would end the value and start another field.
		value = strings.NewReplacer(",", "", "(", "", ")", "").Replace(value)
	}
	parts, _ := splitFields(v)
	found := false
	out := parts[:0]
	for _, p := range parts {
		if k, _, ok := strings.Cut(p, "="); ok && same(strings.TrimSpace(k), field) {
			if found {
				continue
			}
			found = true
			p = strings.TrimSpace(k) + "=" + value
		}
		out = append(out, p)
	}
	if !found {
		out = append(out, field+"="+value)
	}
	return "(" + strings.Join(out, ",") + ")"
}

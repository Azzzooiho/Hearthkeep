// SPDX-License-Identifier: AGPL-3.0-or-later

package templates

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"text/template"
)

// SecretSet is the value of a "secret" setting that is filled in. The
// real value is kept with the server's encrypted secrets, and is only
// available to templates, as .Secrets.<key>.
const SecretSet = "••••••••" //nolint:gosec // not a password

// Normalize converts a value from JSON or YAML into the setting's Go type
// (string, int64 or bool) and validates it.
func (s *Setting) Normalize(v any) (any, error) {
	switch s.Type {
	case "string", "text", "enum":
		var str string
		switch x := v.(type) {
		case nil:
			str = ""
		case string:
			str = x
		case int, int64, float64, bool, json.Number:
			str = fmt.Sprint(x)
		default:
			return nil, fmt.Errorf("expected text, got %T", v)
		}
		if s.Type != "text" && strings.ContainsAny(str, "\r\n") {
			return nil, errors.New("must be a single line")
		}
		if len(str) > 32*1024 {
			return nil, errors.New("too long")
		}
		if s.Type == "enum" && !slices.ContainsFunc(s.Options, func(o Option) bool { return o.Value == str }) {
			return nil, fmt.Errorf("%q is not one of the choices", str)
		}
		if s.Pattern != "" {
			if ok, _ := regexp.MatchString(s.Pattern, str); !ok {
				return nil, fmt.Errorf("%q is not valid here", str)
			}
		}
		return str, nil
	case "int":
		var n int64
		switch x := v.(type) {
		case int:
			n = int64(x)
		case int64:
			n = x
		case float64:
			if x != math.Trunc(x) || math.Abs(x) > 1<<53 {
				return nil, errors.New("must be a whole number")
			}
			n = int64(x)
		case json.Number:
			i, err := x.Int64()
			if err != nil {
				return nil, errors.New("must be a whole number")
			}
			n = i
		case string:
			i, err := strconv.ParseInt(strings.TrimSpace(x), 10, 64)
			if err != nil {
				return nil, errors.New("must be a whole number")
			}
			n = i
		default:
			return nil, fmt.Errorf("expected a number, got %T", v)
		}
		if s.Min != nil && n < *s.Min {
			return nil, fmt.Errorf("must be at least %d", *s.Min)
		}
		if s.Max != nil && n > *s.Max {
			return nil, fmt.Errorf("must be at most %d", *s.Max)
		}
		return n, nil
	case "bool":
		switch x := v.(type) {
		case bool:
			return x, nil
		case string:
			b, err := strconv.ParseBool(strings.TrimSpace(x))
			if err != nil {
				return nil, errors.New("must be true or false")
			}
			return b, nil
		default:
			return nil, fmt.Errorf("expected true or false, got %T", v)
		}
	case "float":
		var f float64
		switch x := v.(type) {
		case float64:
			f = x
		case int:
			f = float64(x)
		case int64:
			f = float64(x)
		case json.Number:
			n, err := x.Float64()
			if err != nil {
				return nil, errors.New("must be a number")
			}
			f = n
		case string:
			n, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
			if err != nil {
				return nil, errors.New("must be a number")
			}
			f = n
		default:
			return nil, fmt.Errorf("expected a number, got %T", v)
		}
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, errors.New("must be a number")
		}
		if s.Min != nil && f < float64(*s.Min) {
			return nil, fmt.Errorf("must be at least %d", *s.Min)
		}
		if s.Max != nil && f > float64(*s.Max) {
			return nil, fmt.Errorf("must be at most %d", *s.Max)
		}
		return f, nil
	case "multiselect":
		var picked []string
		switch x := v.(type) {
		case nil:
		case []string:
			picked = x
		case []any:
			for _, e := range x {
				str, ok := e.(string)
				if !ok {
					return nil, fmt.Errorf("expected a list of choices, got %T", e)
				}
				picked = append(picked, str)
			}
		case string:
			for p := range strings.SplitSeq(x, ",") {
				if p = strings.TrimSpace(p); p != "" {
					picked = append(picked, p)
				}
			}
		default:
			return nil, fmt.Errorf("expected a list of choices, got %T", v)
		}
		for _, p := range picked {
			if !slices.ContainsFunc(s.Options, func(o Option) bool { return o.Value == p }) {
				return nil, fmt.Errorf("%q is not one of the choices", p)
			}
		}
		// Keep the options' order and drop repeats.
		out := []string{}
		for _, o := range s.Options {
			if slices.Contains(picked, o.Value) {
				out = append(out, o.Value)
			}
		}
		if s.Min != nil && int64(len(out)) < *s.Min {
			return nil, fmt.Errorf("choose at least %d", *s.Min)
		}
		return out, nil
	case "secret":
		str, ok := v.(string)
		if v != nil && !ok {
			return nil, fmt.Errorf("expected text, got %T", v)
		}
		if str = strings.TrimSpace(str); str == "" || str == SecretSet {
			return str, nil
		}
		if len(str) > 1024 || strings.ContainsAny(str, "\r\n") || strings.Contains(str, SecretSet[:len("•")]) {
			return nil, errors.New("clear the field, then paste the whole value")
		}
		if s.Pattern != "" {
			// The message must not repeat the value.
			if ok, _ := regexp.MatchString(s.Pattern, str); !ok {
				return nil, errors.New("this does not look right; copy the whole value again")
			}
		}
		return str, nil
	case "steamAccount":
		// The ID of a Steam account saved in the panel, or "" for anonymous.
		var str string
		switch x := v.(type) {
		case nil:
		case string:
			str = strings.TrimSpace(x)
		case int, int64, float64, json.Number:
			str = fmt.Sprint(x)
		default:
			return nil, fmt.Errorf("expected a Steam account, got %T", v)
		}
		if str != "" {
			if n, err := strconv.ParseInt(str, 10, 64); err != nil || n <= 0 {
				return nil, errors.New("not a Steam account")
			}
		}
		return str, nil
	}
	return nil, fmt.Errorf("unknown type %q", s.Type)
}

// Format renders a normalized value as text for a config file.
func Format(v any) string {
	switch x := v.(type) {
	case bool:
		return strconv.FormatBool(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case []string:
		return strings.Join(x, ",")
	case nil:
		return ""
	default:
		return fmt.Sprint(x)
	}
}

// Values are an instance's settings, by key.
type Values map[string]any

// WithDefaults returns stored values checked against the template, with
// defaults for missing keys. Values for keys the template no longer has
// are dropped; invalid stored values fall back to the default.
func (t *Template) WithDefaults(stored Values) Values {
	out := Values{}
	for i := range t.Settings {
		s := &t.Settings[i]
		out[s.Key] = s.Default
		if v, ok := stored[s.Key]; ok {
			if n, err := s.Normalize(v); err == nil {
				out[s.Key] = n
			}
		}
	}
	return out
}

// FieldError is a validation error for one setting.
type FieldError struct {
	Key string
	Err error
}

func (e *FieldError) Error() string { return e.Key + ": " + e.Err.Error() }

// Apply validates changes and merges them into current values.
func (t *Template) Apply(current Values, changes map[string]any) (Values, error) {
	out := Values{}
	for k, v := range current {
		out[k] = v
	}
	var errs []error
	for k, v := range changes {
		s := t.SettingByKey(k)
		if s == nil {
			errs = append(errs, &FieldError{Key: k, Err: errors.New("unknown setting")})
			continue
		}
		n, err := s.Normalize(v)
		if err != nil {
			errs = append(errs, &FieldError{Key: k, Err: err})
			continue
		}
		out[k] = n
	}
	return out, errors.Join(errs...)
}

// Visible reports whether a setting's conditions hold.
func (s *Setting) Visible(v Values) bool {
	for k, allowed := range s.When {
		if !slices.Contains(allowed, Format(v[k])) {
			return false
		}
	}
	return true
}

// Context is what template expressions can use.
type Context struct {
	Instance InstanceInfo
	Settings Values
	Ports    map[string]int
	Secrets  map[string]string
	// Install holds what the installer found, e.g. java, launch, version.
	Install map[string]string
	// Addresses are this machine's IP addresses that players can reach: at
	// home, on the internet, on Tailscale (start.command only).
	Addresses []string
	// Message is the text of a broadcast (lifecycle.broadcast only).
	Message string
	// Player is who an action is about (players.actions only).
	Player PlayerInfo
	// Join describes how to connect (join.guides only).
	Join JoinInfo
}

// PlayerInfo identifies a player in a command.
type PlayerInfo struct{ Name, ID string }

// JoinInfo is what a join guide can use.
type JoinInfo struct {
	// Address is what players type; Host and Port are its parts.
	Address, Host string
	Port          int
	// Password says that the server asks for one.
	Password bool
}

// InstanceInfo identifies the instance.
type InstanceInfo struct {
	ID   string
	Name string
}

var funcs = template.FuncMap{
	// quote makes a value one word when the command is split.
	"quote": func(v any) string { return ShellQuote(Format(v)) },
	"default": func(def, v any) any {
		if Format(v) == "" {
			return def
		}
		return v
	},
	"join": func(sep string, v any) string {
		switch x := v.(type) {
		case []string:
			return strings.Join(x, sep)
		case []any:
			parts := make([]string, len(x))
			for i, e := range x {
				parts[i] = Format(e)
			}
			return strings.Join(parts, sep)
		}
		return Format(v)
	},
	"lower": strings.ToLower,
	// underscores is for consoles that take only one word (Palworld).
	"underscores": func(v any) string { return strings.Join(strings.Fields(Format(v)), "_") },
}

// Render evaluates a template expression.
func Render(expr string, ctx *Context) (string, error) {
	tpl, err := template.New("").Funcs(funcs).Option("missingkey=error").Parse(expr)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	if err := tpl.Execute(&b, ctx); err != nil {
		return "", err
	}
	return b.String(), nil
}

// MemoryLimitBytes computes the container memory limit, or 0 for none.
func (t *Template) MemoryLimitBytes(v Values) int64 {
	m := t.Runtime.Memory
	if m.Setting == "" {
		return 0
	}
	mib, _ := v[m.Setting].(int64)
	if mib <= 0 {
		return 0
	}
	total := mib + mib*int64(m.OverheadPercent)/100 + int64(m.OverheadMiB)
	return total << 20
}

// SplitWords splits a command line like a POSIX shell would, honouring
// single quotes, double quotes and backslashes, without expanding anything.
func SplitWords(s string) ([]string, error) {
	var words []string
	var cur strings.Builder
	inWord := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case ' ', '\t', '\n', '\r':
			if inWord {
				words = append(words, cur.String())
				cur.Reset()
				inWord = false
			}
		case '\\':
			if i+1 < len(s) && s[i+1] == '\n' {
				i++ // line continuation
				continue
			}
			inWord = true
			if i+1 < len(s) {
				i++
				cur.WriteByte(s[i])
			}
		case '\'':
			inWord = true
			j := strings.IndexByte(s[i+1:], '\'')
			if j < 0 {
				return nil, errors.New("unclosed single quote")
			}
			cur.WriteString(s[i+1 : i+1+j])
			i += j + 1
		case '"':
			inWord = true
			i++
			for ; i < len(s) && s[i] != '"'; i++ {
				if s[i] == '\\' && i+1 < len(s) && strings.ContainsRune(`"\$`+"`", rune(s[i+1])) {
					i++
				}
				cur.WriteByte(s[i])
			}
			if i >= len(s) {
				return nil, errors.New("unclosed double quote")
			}
		default:
			inWord = true
			cur.WriteByte(c)
		}
	}
	if inWord {
		words = append(words, cur.String())
	}
	return words, nil
}

// ShellQuote quotes a string so SplitWords returns it as one word.
func ShellQuote(s string) string {
	if s == "" {
		return "''"
	}
	if !strings.ContainsAny(s, " \t\r\n'\"\\$`") {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

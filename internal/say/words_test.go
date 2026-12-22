// SPDX-License-Identifier: AGPL-3.0-or-later

package say_test

import (
	"bytes"
	"encoding/json"
	"flag"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/azzzooiho/hearthkeep/internal/say"
)

var update = flag.Bool("update", false, "add new messages to the English translation file and remove unused ones")

const file = "../../web/src/locales/en/server.json"

var (
	value = regexp.MustCompile(`\{\{v\d+\}\}`)
	fails = regexp.MustCompile(`^(Error\d+\w+|NewError)$`)
)

// messages finds every text for people in the source: code to English.
func messages(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir("..", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") || strings.Contains(p, "/gen/") {
			return err
		}
		src, err := parser.ParseFile(token.NewFileSet(), p, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(src, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			pkg, _ := sel.X.(*ast.Ident)
			if pkg == nil || (pkg.Name != "say" && (pkg.Name != "huma" || !fails.MatchString(sel.Sel.Name))) {
				return true
			}
			for _, a := range call.Args[:min(2, len(call.Args))] {
				lit, ok := a.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					continue
				}
				text, _ := strconv.Unquote(lit.Value)
				code, english := say.Code(text), say.Template(text)
				if old, ok := out[code]; ok && !strings.EqualFold(old, english) {
					t.Errorf("%s: two texts have the code %s:\n  %s\n  %s\nChange the first words of one.", p, code, old, english)
				}
				out[code] = english
				break
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestEveryMessageHasWords(t *testing.T) {
	found := messages(t)
	words := map[string]string{}
	raw, err := os.ReadFile(file)
	if err == nil {
		err = json.Unmarshal(raw, &words)
	}
	if err != nil && !*update {
		t.Fatal(err)
	}
	if *update {
		for code, english := range found {
			if _, ok := words[code]; !ok {
				r, n := utf8.DecodeRuneInString(english)
				words[code] = string(unicode.ToUpper(r)) + english[n:]
			}
		}
		for code := range words {
			if _, ok := found[code]; !ok {
				delete(words, code)
			}
		}
		var b bytes.Buffer
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		if err := enc.Encode(words); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, b.Bytes(), 0o644); err != nil { //nolint:gosec // a source file
			t.Fatal(err)
		}
	}
	for code, english := range found {
		w, ok := words[code]
		if !ok {
			t.Errorf("no words for %s (%s); run go test ./internal/say -update", code, english)
			continue
		}
		have := value.FindAllString(english, -1)
		for _, v := range value.FindAllString(w, -1) {
			if !slices.Contains(have, v) {
				t.Errorf("%s uses %s, which the message does not have", code, v)
			}
		}
	}
	for code := range words {
		if _, ok := found[code]; !ok {
			t.Errorf("%s is not used any more; run go test ./internal/say -update", code)
		}
	}
}

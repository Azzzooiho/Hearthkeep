// SPDX-License-Identifier: AGPL-3.0-or-later

package templates

import (
	"regexp"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/azzzooiho/hearthkeep/internal/say"
)

// CommonProblems are faults any game can have. The lines come from the
// Linux error texts (errno(3)), and the Windows ones for games under Wine.
var CommonProblems = []Problem{
	{
		Pattern: `(?i)address already in use|only one usage of each socket address|port is already allocated`,
		Title:   "Another program already uses this server's port",
		Fix:     "Stop the other server or program that uses the port, or give this server another port on the Network tab.",
	},
	{
		Pattern: `(?i)no space left on device|there is not enough space on the disk|disk quota exceeded`,
		Title:   "The disk is full",
		Fix:     "Delete old backups or files you no longer need, or make the VM's disk bigger. Then start the server again.",
	},
	{
		Pattern: `java\.lang\.OutOfMemoryError|std::bad_alloc|(?i:cannot allocate memory)`,
		Title:   "The server ran out of memory",
		Fix:     "Give the server more memory in Settings, or remove some mods or plugins.",
	},
	{
		Pattern: `(?i)wine(64)?: (command )?not found|exec: "?(wine|proton|xvfb-run)\S*: executable file not found|wine: could not load`,
		Title:   "Wine, the program that runs Windows games on Linux, is missing or broken",
		Fix:     "Press Update on this server: it prepares the game's environment again.",
	},
	{
		Pattern: `(?i)permission denied|java\.nio\.file\.AccessDeniedException`,
		Title:   "The server may not read or change one of its files",
		Fix:     "This happens when files were copied in as another user. Upload them through the Files tab or SFTP instead.",
	},
}

// OutOfMemory is shown when the system stopped a server for using more
// memory than its limit.
var OutOfMemory = Problem{Title: CommonProblems[2].Title, Fix: CommonProblems[2].Fix}

func (p Problem) validate() error {
	if p.Pattern == "" || p.Title == "" || p.Fix == "" {
		return say.New("needs a pattern, a title and a fix")
	}
	re, err := regexp.Compile(p.Pattern)
	if err != nil {
		return err
	}
	for _, m := range placeholderRe.FindAllStringSubmatch(p.Title+p.Fix, -1) {
		if re.SubexpIndex(m[1]) < 0 {
			return say.Errorf("{%s} is not a named group of the pattern", m[1])
		}
	}
	return nil
}

var (
	placeholderRe = regexp.MustCompile(`\{([a-z]+)\}`)
	problemCache  sync.Map // pattern -> *regexp.Regexp
)

func problemRe(pattern string) *regexp.Regexp {
	if v, ok := problemCache.Load(pattern); ok {
		return v.(*regexp.Regexp)
	}
	re := regexp.MustCompile(pattern) // validated when the template loaded
	problemCache.Store(pattern, re)
	return re
}

// Match explains one console line, if it shows this problem.
func (p Problem) Match(line string) (title, fix string, ok bool) {
	re := problemRe(p.Pattern)
	m := re.FindStringSubmatch(line)
	if m == nil {
		return "", "", false
	}
	fill := func(s string) string {
		return placeholderRe.ReplaceAllStringFunc(s, func(k string) string {
			return printable(m[re.SubexpIndex(k[1:len(k)-1])], 80)
		})
	}
	return fill(p.Title), fill(p.Fix), true
}

// printable cuts text from a log down to something fit for a sentence.
func printable(s string, limit int) string {
	s = strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, strings.TrimSpace(s))
	if utf8.RuneCountInString(s) > limit {
		s = string([]rune(s)[:limit]) + "…"
	}
	return s
}

// Explain finds what stopped a server in its last console lines: the
// game's own problems first, then the common ones. The first problem in
// the list that appears anywhere wins.
func (t *Template) Explain(lines []string) (title, fix string, ok bool) {
	for _, list := range [][]Problem{t.Problems, CommonProblems} {
		for _, p := range list {
			if p.Minor {
				continue
			}
			for i := len(lines) - 1; i >= 0; i-- {
				if title, fix, ok := p.Match(lines[i]); ok {
					return title, fix, true
				}
			}
		}
	}
	return "", "", false
}

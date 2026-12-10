package match

import (
	"cmp"
	"slices"
	"strings"
	"unicode"

	"github.com/UnfamousThomas/hop/internal/config"
)

type Matcher struct {
	canon func(string) string
}

func New(canon func(string) string) *Matcher {
	if canon == nil {
		canon = strings.ToLower
	}
	return &Matcher{canon: canon}
}

func Split(s string) []string {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	add := func(w string) {
		if w != "" && !seen[w] {
			seen[w] = true
			out = append(out, w)
		}
	}
	add(s)
	for _, part := range strings.FieldsFunc(s, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		add(part)
		var cur []rune
		for i, r := range []rune(part) {
			if i > 0 && unicode.IsDigit(r) != unicode.IsDigit(cur[len(cur)-1]) {
				add(string(cur))
				cur = nil
			}
			cur = append(cur, r)
		}
		add(string(cur))
	}
	return out
}

func (m *Matcher) Words(raw []string) []string {
	var out []string
	for _, w := range raw {
		w = strings.ToLower(strings.TrimSpace(w))
		if w == "" {
			continue
		}
		if c := m.canon(w); c != w {
			out = append(out, c)
			continue
		}
		parts := strings.FieldsFunc(w, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r)
		})
		if len(parts) == 0 {
			continue
		}
		for _, p := range parts {
			out = append(out, m.canon(p))
		}
	}
	return out
}

type token struct {
	text     string
	fromName bool
}

func (m *Matcher) tokens(t config.Target) []token {
	seen := map[string]bool{}
	var out []token
	add := func(s string, fromName bool) {
		for _, tok := range Split(s) {
			c := m.canon(tok)
			if !seen[c] {
				seen[c] = true
				out = append(out, token{c, fromName})
			}
		}
	}
	add(t.Name, true)
	add(t.Type, false)
	for _, v := range t.Tags {
		add(v, false)
	}
	for _, w := range t.Words {
		add(w, false)
	}
	return out
}

type Result struct {
	Target config.Target
	Score  int
}

func score(word string, tokens []token) int {
	best := 0
	for _, tok := range tokens {
		s := 0
		switch {
		case tok.text == word:
			s = 100
		case len(word) >= 2 && strings.HasPrefix(tok.text, word):
			s = 60
		case len(word) >= 3 && strings.Contains(tok.text, word):
			s = 30
		}
		if s > 0 && tok.fromName {
			s += 5
		}
		best = max(best, s)
	}
	return best
}

func (m *Matcher) Filter(targets []config.Target, raw []string, recency func(name string) int) []Result {
	words := m.Words(raw)
	var out []Result
	for _, t := range targets {
		tokens := m.tokens(t)
		total := 0
		ok := true
		for _, w := range words {
			s := score(w, tokens)
			if s == 0 {
				ok = false
				break
			}
			total += s
		}
		if ok {
			out = append(out, Result{Target: t, Score: total})
		}
	}
	slices.SortStableFunc(out, func(a, b Result) int {
		if c := cmp.Compare(b.Score, a.Score); c != 0 {
			return c
		}
		if recency != nil {
			if c := cmp.Compare(recency(b.Target.Name), recency(a.Target.Name)); c != 0 {
				return c
			}
		}
		return cmp.Compare(a.Target.Name, b.Target.Name)
	})
	return out
}

func (m *Matcher) Suggest(targets []config.Target, used []string) []string {
	matches := m.Filter(targets, used, nil)
	usedSet := map[string]bool{}
	for _, w := range m.Words(used) {
		usedSet[w] = true
	}
	seen := map[string]bool{}
	var out []string
	for _, r := range matches {
		add := func(s string) {
			for _, part := range Split(s) {
				c := m.canon(part)
				if !usedSet[c] && !seen[c] {
					seen[c] = true
					out = append(out, c)
				}
			}
		}
		add(r.Target.Type)
		for _, v := range r.Target.Tags {
			add(v)
		}
		for _, w := range r.Target.Words {
			add(w)
		}
	}
	slices.Sort(out)
	return out
}

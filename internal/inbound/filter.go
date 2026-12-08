package inbound

import (
	"slices"
	"strings"

	"github.com/libre-bots/hub/internal/inbound/render"
	"github.com/libre-bots/hub/internal/tools/relay"
)

// passes reports whether a connection's filters deliver the event.
func passes(f relay.Filters, event string, facts render.Facts) bool {
	i := slices.IndexFunc(f.Events, func(e relay.EventFilter) bool { return e.Event == event })
	if i < 0 || facts.Tag {
		return false
	}
	rule := f.Events[i]
	switch {
	case facts.Action != "" && len(rule.Actions) > 0 && !slices.Contains(rule.Actions, facts.Action):
		return false
	case facts.Concludes && len(rule.Conclusions) > 0 && !slices.Contains(rule.Conclusions, facts.Conclusion):
		return false
	case len(f.Branches) == 0 && event == "push" && facts.Branch != facts.DefaultBranch:
		return false
	case len(f.Branches) > 0 && facts.Branch != "" && !matchesAny(f.Branches, facts.Branch, false):
		return false
	case len(f.Repositories) > 0 && facts.Repository != "" && !matchesAny(f.Repositories, facts.Repository, true):
		return false
	case len(f.Labels) > 0 && facts.Labelled && !slices.ContainsFunc(facts.Labels, func(l string) bool { return matchesAny(f.Labels, l, true) }):
		return false
	case facts.Sender != "" && matchesAny(f.IgnoredUsers, facts.Sender, true):
		return false
	}
	return true
}

func matchesAny(patterns []string, s string, foldCase bool) bool {
	if foldCase {
		s = strings.ToLower(s)
	}
	for _, p := range patterns {
		if foldCase {
			p = strings.ToLower(p)
		}
		if match([]rune(p), []rune(s)) {
			return true
		}
	}
	return false
}

// match reports whether s matches the whole pattern, where * stands for any run of characters and ? for one.
func match(pattern, s []rune) bool {
	p, i, star, mark := 0, 0, -1, 0
	for i < len(s) {
		switch {
		case p < len(pattern) && pattern[p] == '*':
			star, mark = p, i
			p++
		case p < len(pattern) && (pattern[p] == '?' || pattern[p] == s[i]):
			p++
			i++
		case star >= 0:
			mark++
			p, i = star+1, mark
		default:
			return false
		}
	}
	for p < len(pattern) && pattern[p] == '*' {
		p++
	}
	return p == len(pattern)
}

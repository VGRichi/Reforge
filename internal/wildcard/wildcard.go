// Package wildcard matches names against wildcards like '*.dll', ignoring case.
package wildcard

import "strings"

// Match reports whether name matches pattern, where * matches any run of characters (including path
// separators), ? one character, and [abc] or [a-z] one of a set. A name always matches itself, also with
// brackets in it, like "Tool [Beta]".
func Match(pattern, name string) bool {
	return strings.EqualFold(pattern, name) || match([]rune(strings.ToLower(pattern)), []rune(strings.ToLower(name)))
}

// MatchPath is Match with / and \ treated as the same character, so 'bin\*' matches "bin/x.dll".
func MatchPath(pattern, path string) bool {
	return Match(strings.ReplaceAll(pattern, `\`, "/"), strings.ReplaceAll(path, `\`, "/"))
}

// match goes through name once, going back only to the last * on a mismatch: everything else matches
// one character, so an earlier * never needs to take more. Trying every split at every * instead takes
// exponential time on patterns like '*a*a*a*b'.
func match(p, s []rune) bool {
	pi, si := 0, 0
	star, mark := -1, 0 // the last * seen, and where in s it started matching
	for si < len(s) {
		if pi < len(p) && p[pi] == '*' {
			star, mark = pi, si
			pi++
			continue
		}
		if pi < len(p) {
			if n := one(p[pi:], s[si]); n > 0 {
				pi, si = pi+n, si+1
				continue
			}
		}
		if star < 0 {
			return false
		}
		mark++ // let the last * take one more character
		pi, si = star+1, mark
	}
	for pi < len(p) && p[pi] == '*' {
		pi++
	}
	return pi == len(p)
}

// one reports how much of the pattern matches the character c: 1 for a character or ?, the whole set
// for [abc], or 0 for no match.
func one(p []rune, c rune) int {
	switch p[0] {
	case '?':
		return 1
	case '[':
		if end := indexRune(p, ']'); end > 1 { // a set; '[' without a closing ']' is a plain character
			if inSet(p[1:end], c) {
				return end + 1
			}
			return 0
		}
	}
	if p[0] == c {
		return 1
	}
	return 0
}

func inSet(set []rune, c rune) bool {
	for i := 0; i < len(set); i++ {
		if i+2 < len(set) && set[i+1] == '-' {
			if c >= set[i] && c <= set[i+2] {
				return true
			}
			i += 2
		} else if set[i] == c {
			return true
		}
	}
	return false
}

func indexRune(s []rune, r rune) int {
	for i, c := range s {
		if c == r {
			return i
		}
	}
	return -1
}

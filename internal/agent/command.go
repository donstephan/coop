package agent

import (
	"strings"
	"unicode"
)

// SimpleCommand splits s into words when it is one plain command and
// nothing else. It is an allowlist: a word outside quotes holds only ASCII
// letters, digits and _@%+=:,./-; single quotes hold anything but a control
// character; double quotes also refuse $, `, \ and !. The first word is
// bare and holds no / or =, so a path or a VAR=value prefix never reads as a
// command name. Anything else, including an unclosed quote, is not simple:
// the caller approves a command on its name, and that only means something
// when no shell syntax can run a second one.
func SimpleCommand(s string) ([]string, bool) {
	var words []string
	var cur strings.Builder
	inWord := false
	rs := []rune(s)
	flush := func() {
		if inWord {
			words = append(words, cur.String())
			cur.Reset()
			inWord = false
		}
	}
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case r == ' ':
			flush()
		case r == '\'' || r == '"':
			if len(words) == 0 {
				return nil, false // the command name is never quoted
			}
			inWord = true
			closed := false
			for i++; i < len(rs); i++ {
				c := rs[i]
				if c == r {
					closed = true
					break
				}
				if unicode.IsControl(c) {
					return nil, false
				}
				if r == '"' && strings.ContainsRune("$`\\!", c) {
					return nil, false
				}
				cur.WriteRune(c)
			}
			if !closed {
				return nil, false
			}
		case bareRune(r):
			if len(words) == 0 && (r == '/' || r == '=') {
				return nil, false
			}
			inWord = true
			cur.WriteRune(r)
		default:
			return nil, false
		}
	}
	flush()
	if len(words) == 0 {
		return nil, false
	}
	return words, true
}

func bareRune(r rune) bool {
	switch {
	case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		return true
	}
	return strings.ContainsRune("_@%+=:,./-", r)
}

// Granted reports whether some grant's space-separated words are a prefix
// of words, the way a Bash(<grant> *) rule matches.
func Granted(words, grants []string) bool {
	for _, g := range grants {
		gw := strings.Fields(g)
		if len(gw) == 0 || len(gw) > len(words) {
			continue
		}
		match := true
		for i, w := range gw {
			if words[i] != w {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

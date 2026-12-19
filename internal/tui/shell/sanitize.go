package shell

import (
	"strings"
	"unicode"
)

// sanitize removes terminal control sequences from text the shell draws,
// so a page or a backend cannot put one on the screen: an OSC title change,
// a cursor move, an erase. The colour styling the renderer itself emits
// (SGR, ESC [ ... m) is kept; every other escape and control character is
// dropped. It runs at the render boundary, so a future caller cannot bring
// escape injection back by handing over an unchecked string.
func sanitize(s string) string {
	if !strings.ContainsFunc(s, func(r rune) bool { return r == '\x1b' || !unicode.IsPrint(r) }) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '\x1b' {
			// CSI: ESC [ parameters… final. Keep it only when it is SGR.
			if i+1 < len(s) && s[i+1] == '[' {
				j := i + 2
				for j < len(s) && (s[j] < 0x40 || s[j] > 0x7e) {
					j++
				}
				if j < len(s) {
					if s[j] == 'm' {
						b.WriteString(s[i : j+1])
					}
					i = j
					continue
				}
			}
			// Any other escape (OSC, one-character, intermediate) is dropped
			// whole so its payload cannot be shown as text.
			i++
			if i < len(s) {
				if s[i] == ']' || s[i] == 'P' || s[i] == 'X' || s[i] == '^' || s[i] == '_' {
					for i++; i < len(s); i++ {
						if s[i] == 0x07 {
							break
						}
						if s[i] == '\x1b' && i+1 < len(s) && s[i+1] == '\\' {
							i++
							break
						}
					}
				} else if s[i] >= 0x20 && s[i] <= 0x2f {
					for i++; i < len(s) && s[i] >= 0x20 && s[i] <= 0x2f; i++ {
					}
				}
			}
			continue
		}
		if c < 0x20 || c == 0x7f {
			continue // control characters, newline included
		}
		r, size := decodeRune(s[i:])
		if unicode.IsPrint(r) {
			b.WriteString(s[i : i+size])
		}
		i += size - 1
	}
	return b.String()
}

// decodeRune reads the UTF-8 rune at the start of s, or returns RuneError
// with one byte consumed when the input is malformed.
func decodeRune(s string) (rune, int) {
	for _, r := range s {
		return r, len(string(r))
	}
	return unicode.ReplacementChar, 1
}

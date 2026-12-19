package shell

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// sanitize removes terminal control sequences from text the shell draws,
// so a page or a backend cannot put one on the screen: an OSC title change,
// a cursor move, an erase. The colour styling the renderer itself emits
// (SGR, ESC [ parameters m) is kept; every other escape and control
// character is dropped. It runs at the render boundary, so a future caller
// cannot bring escape injection back by handing over an unchecked string.
func sanitize(s string) string {
	if utf8.ValidString(s) && !strings.ContainsFunc(s, func(r rune) bool {
		return r == '\x1b' || !unicode.IsPrint(r)
	}) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == '\x1b':
			i = dropEscape(s, i, &b)
		case c < 0x20 || c == 0x7f:
			i++ // a C0 control or DEL
		default:
			r, size := utf8.DecodeRuneInString(s[i:])
			switch {
			case r == utf8.RuneError && size == 1:
				i++ // a byte that is not part of any UTF-8 rune
			case r >= 0x80 && r <= 0x9f:
				i += size // a C1 control
			case unicode.IsPrint(r):
				b.WriteString(s[i : i+size])
				i += size
			default:
				i += size
			}
		}
	}
	return b.String()
}

// dropEscape handles the escape sequence beginning at s[i] and returns the
// index after it. Only a well-formed SGR sequence (ESC [ [0-9;:]... m) is
// written to b: the renderer's own colour styling. Every other sequence is
// dropped whole, so its payload never appears as text.
func dropEscape(s string, i int, b *strings.Builder) int {
	if i+1 < len(s) && s[i+1] == '[' {
		// CSI: parameter bytes 0x30-0x3f, then one final byte 0x40-0x7e.
		// Any other byte ends the attempt: the whole sequence is dropped.
		j := i + 2
		ok := true
		for j < len(s) && !(s[j] >= 0x40 && s[j] <= 0x7e) {
			if s[j] < 0x30 || s[j] > 0x3f {
				ok = false
			}
			j++
		}
		if j >= len(s) {
			return len(s) // unterminated: drop the rest
		}
		// ESC [ m (no parameters) is a plain SGR reset and is kept too.
		if ok && s[j] == 'm' {
			b.WriteString(s[i : j+1])
		}
		return j + 1
	}
	i++
	if i >= len(s) {
		return i
	}
	switch {
	case s[i] == ']' || s[i] == 'P' || s[i] == 'X' || s[i] == '^' || s[i] == '_':
		// OSC, DCS, SOS, PM, APC: run to BEL or ST (ESC \).
		for i++; i < len(s); i++ {
			if s[i] == 0x07 {
				return i + 1
			}
			if s[i] == '\x1b' && i+1 < len(s) && s[i+1] == '\\' {
				return i + 2
			}
		}
		return len(s)
	case s[i] >= 0x20 && s[i] <= 0x2f:
		// An intermediate byte: ESC ( B and friends take a final byte too.
		for i++; i < len(s) && s[i] >= 0x20 && s[i] <= 0x2f; i++ {
		}
		if i < len(s) {
			return i + 1
		}
		return i
	default:
		return i + 1 // a two-character escape such as ESC 7
	}
}

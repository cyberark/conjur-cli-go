package output

import (
	"io"
	"strings"
	"unicode/utf8"
)

// sanitizeText removes characters that a terminal interprets rather than
// displays — C0 controls (ESC, BEL, CR, backspace, ...) other than '\n' and
// '\t', DEL, C1 controls (U+0080–U+009F, e.g. the 8-bit CSI), and the bidi
// override/isolate characters used to visually reorder text. Values reach
// the human-readable renderers straight from the server, so without this
// anyone able to write a resource's name, description, or annotations
// could plant escape sequences that execute on another operator's terminal
// when that resource is listed or described. With ESC dropped, the rest of
// a sequence (e.g. "[2J") is left behind as inert visible text.
//
// Structured formats (json, yaml) need no such filtering: their encoders
// already escape control characters.
func sanitizeText(s string) string {
	clean := true
	for _, r := range s {
		if isUnsafeRune(r) {
			clean = false
			break
		}
	}
	if clean {
		return s
	}
	return strings.Map(func(r rune) rune {
		if isUnsafeRune(r) {
			return -1
		}
		return r
	}, s)
}

func isUnsafeRune(r rune) bool {
	switch {
	case r == '\n' || r == '\t':
		return false
	case r < 0x20, r == 0x7f, r >= 0x80 && r <= 0x9f:
		return true
	case r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069:
		return true
	}
	return false
}

// sanitizingWriter filters everything written through it with sanitizeText.
// It reports the caller's original byte count so wrappers like
// tabwriter.Flush don't see a short write, and holds back a trailing
// incomplete UTF-8 sequence until the next Write so a multi-byte character
// split across writes isn't mangled.
type sanitizingWriter struct {
	w     io.Writer
	carry *[]byte
}

func safeWriter(w io.Writer) io.Writer {
	return sanitizingWriter{w: w, carry: new([]byte)}
}

func (s sanitizingWriter) Write(p []byte) (int, error) {
	buf := append(*s.carry, p...)
	end := len(buf)
	for i := 1; i < utf8.UTFMax && i <= len(buf); i++ {
		if utf8.RuneStart(buf[len(buf)-i]) {
			if !utf8.FullRune(buf[len(buf)-i:]) {
				end = len(buf) - i
			}
			break
		}
	}
	*s.carry = append([]byte(nil), buf[end:]...)
	if _, err := io.WriteString(s.w, sanitizeText(string(buf[:end]))); err != nil {
		return 0, err
	}
	return len(p), nil
}

// sanitizeValue recursively sanitizes every string (map keys included) in a
// JSON-shaped value, for views that render values without going through a
// writer (the interactive bubbletea models).
func sanitizeValue(v any) any {
	switch val := v.(type) {
	case string:
		return sanitizeText(val)
	case []any:
		for i, item := range val {
			val[i] = sanitizeValue(item)
		}
		return val
	case map[string]any:
		out := make(map[string]any, len(val))
		for k, item := range val {
			out[sanitizeText(k)] = sanitizeValue(item)
		}
		return out
	default:
		return v
	}
}

package files

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

const maxFileNameRunes = 200

// CleanFileName cleans an uploaded or updated file name instead of rejecting it.
// Honest Hebrew and Arabic names can include directional marks such as U+200F;
// this strips folder prefixes, control characters, and directional/format marks
// while preserving the remaining text and keeping the upload.
func CleanFileName(raw string) string {
	// Strip any Unix or Windows directory prefix.
	if i := strings.LastIndexAny(raw, "/\\"); i >= 0 {
		raw = raw[i+1:]
	}
	var b strings.Builder
	b.Grow(len(raw))
	for _, r := range raw {
		if unicode.IsControl(r) || isBidiOrFormat(r) || r == '/' || r == '\\' {
			continue
		}
		b.WriteRune(r)
	}
	clean := strings.TrimSpace(b.String())
	clean = strings.TrimLeft(clean, ".")
	clean = strings.TrimSpace(clean)
	if clean == "" {
		return "file"
	}
	if utf8.RuneCountInString(clean) > maxFileNameRunes {
		clean = truncateRunes(clean, maxFileNameRunes)
	}
	return clean
}

// isBidiOrFormat reports whether r is a Unicode bidirectional control mark or BOM.
func isBidiOrFormat(r rune) bool {
	switch {
	case r == '\u061c', r == '\u200e', r == '\u200f', r == '\ufeff':
		return true
	case r >= '\u202a' && r <= '\u202e':
		return true
	case r >= '\u2066' && r <= '\u2069':
		return true
	default:
		return false
	}
}

func truncateRunes(s string, limit int) string {
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	// Preserve a short file extension if present.
	dot := -1
	for i := len(runes) - 1; i > 0 && len(runes)-i <= 16; i-- {
		if runes[i] == '.' {
			dot = i
			break
		}
	}
	if dot > 0 && limit > len(runes)-dot {
		ext := runes[dot:]
		stem := strings.TrimSpace(string(runes[:limit-len(ext)]))
		if stem != "" {
			return stem + string(ext)
		}
	}
	return strings.TrimSpace(string(runes[:limit]))
}

// contentDisposition formats a hardened attachment Content-Disposition header
// with an ASCII fallback filename and an RFC 5987 UTF-8 filename* parameter.
func contentDisposition(name string) string {
	clean := CleanFileName(name)
	var ascii strings.Builder
	for _, r := range clean {
		switch {
		case r >= 0x20 && r <= 0x7e && r != '"' && r != '\\' && r != ';':
			ascii.WriteRune(r)
		default:
			ascii.WriteByte('_')
		}
	}
	fallback := strings.TrimSpace(ascii.String())
	if fallback == "" || strings.Trim(fallback, "_.") == "" {
		fallback = "file"
	}
	return fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`, fallback, encodeRFC5987(clean))
}

func encodeRFC5987(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if isAttrChar(c) {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func isAttrChar(c byte) bool {
	if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
		return true
	}
	switch c {
	case '!', '#', '$', '&', '+', '-', '.', '^', '_', '`', '|', '~':
		return true
	default:
		return false
	}
}

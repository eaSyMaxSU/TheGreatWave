package scan

import (
	"errors"
	"math"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/eaSyMaxSU/TheGreatWave/internal/errs"
)

const (
	dots8 uint64 = 0x2e2e2e2e2e2e2e2e
	lo8   uint64 = 0x0101010101010101
	hi8   uint64 = 0x8080808080808080
	hash8 uint64 = 0x2323232323232323 // '#'
	sq8   uint64 = 0x2727272727272727 // '\''
	dq8   uint64 = 0x2222222222222222 // '"'
)

// ReadU64LE reads 8 bytes from s starting at i as a little-endian uint64
// without allocating a temporary slice. Caller must ensure i+8 <= len(s).
func ReadU64LE(s string, i int) uint64 {
	_ = s[i+7]
	return uint64(s[i]) |
		uint64(s[i+1])<<8 |
		uint64(s[i+2])<<16 |
		uint64(s[i+3])<<24 |
		uint64(s[i+4])<<32 |
		uint64(s[i+5])<<40 |
		uint64(s[i+6])<<48 |
		uint64(s[i+7])<<56
}

// Is8Digits reports whether the 8 bytes of word are all ASCII digits '0'..'9'.
func Is8Digits(word uint64) bool {
	return (word&0xf0f0f0f0f0f0f0f0) == 0x3030303030303030 &&
		((word+0x4646464646464646)&0x8080808080808080) == 0
}

// Is8Dots reports whether all 8 bytes of word are '.'.
func Is8Dots(word uint64) bool {
	return word == dots8
}

// StripBOM strips a leading UTF-8 BOM if present, returning the normalized
// string and the byte offset base (0 or 3).
func StripBOM(source string) (string, int) {
	if strings.HasPrefix(source, "\ufeff") {
		return source[3:], 3
	}
	return source, 0
}

// ForEachLineInclusive iterates over s line-by-line (including trailing '\n'),
// matching Rust's str::split_inclusive('\n') semantics.
func ForEachLineInclusive(s string, fn func(raw string, offset int) *errs.Error) *errs.Error {
	offset := 0
	for offset < len(s) {
		idx := strings.IndexByte(s[offset:], '\n')
		var raw string
		if idx >= 0 {
			raw = s[offset : offset+idx+1]
		} else {
			raw = s[offset:]
		}
		if err := fn(raw, offset); err != nil {
			return err
		}
		offset += len(raw)
	}
	return nil
}

func trimLeftSpace(s string) string {
	i := 0
	for i < len(s) {
		b := s[i]
		if b < 0x80 {
			if b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f' || b == '\v' {
				i++
				continue
			}
			return s[i:]
		}
		r, w := utf8.DecodeRuneInString(s[i:])
		if !unicode.IsSpace(r) {
			return s[i:]
		}
		i += w
	}
	return ""
}

// FirstCodeLine returns the first non-empty, non-comment line in source for
// diagram-type dispatch (@gtl, @hls, @asm, or default wave).
func FirstCodeLine(source string) (string, bool) {
	offset := 0
	for offset < len(source) {
		idx := strings.IndexByte(source[offset:], '\n')
		var raw string
		if idx >= 0 {
			raw = source[offset : offset+idx+1]
		} else {
			raw = source[offset:]
		}
		at := offset
		offset += len(raw)
		trimmed := trimLeftSpace(raw)
		if len(trimmed) == 0 || trimmed[0] == '#' {
			continue
		}
		// Only diagram headers (@gtl, @hls, @asm) start with '@'. Avoid scanning
		// a huge wave line just to confirm it does not begin with '@'.
		if trimmed[0] != '@' {
			return trimmed, true
		}
		code, _, _, err := SplitComment(raw, at)
		if err != nil {
			return "", false
		}
		line := strings.TrimSpace(code)
		if len(line) > 0 {
			return line, true
		}
	}
	return "", false
}

// SplitComment splits a line at the first '#' outside single or double quotes.
func SplitComment(s string, at int) (code string, comment string, hasComment bool, err *errs.Error) {
	n := len(s)
	i := 0
	found := -1
	for i+8 <= n {
		word := ReadU64LE(s, i)
		x1 := word ^ hash8
		x2 := word ^ sq8
		x3 := word ^ dq8
		if (((x1-lo8)&^x1)|((x2-lo8)&^x2)|((x3-lo8)&^x3))&hi8 == 0 {
			i += 8
			continue
		}
		end := i + 8
		for i < end {
			b := s[i]
			if b == '#' {
				found = i
				i = n
				break
			}
			if b == '\'' || b == '"' {
				found, err = scanCommentQuoted(s, i, at)
				if err != nil {
					return "", "", false, err
				}
				i = n
				break
			}
			i++
		}
	}
	for i < n {
		b := s[i]
		if b == '#' {
			found = i
			break
		}
		if b == '\'' || b == '"' {
			found, err = scanCommentQuoted(s, i, at)
			if err != nil {
				return "", "", false, err
			}
			break
		}
		i++
	}
	if found < 0 {
		return s, "", false, nil
	}
	body := strings.TrimRight(s[found+1:], "\n\r")
	body = strings.TrimSpace(body)
	return s[:found], body, true, nil
}

func scanCommentQuoted(s string, start int, at int) (int, *errs.Error) {
	n := len(s)
	quote := s[start]
	escaped := false
	i := start + 1
	for i < n {
		c := s[i]
		if escaped {
			escaped = false
		} else if quote != 0 {
			if c == '\\' {
				escaped = true
			} else if c == quote {
				quote = 0
			}
		} else if c == '#' {
			return i, nil
		} else if c == '\'' || c == '"' {
			quote = c
		}
		i++
	}
	if quote != 0 {
		off := at
		if n > 0 {
			off = at + n - 1
		}
		return -1, errs.New(off, "unterminated quoted string")
	}
	return -1, nil
}

// RawLine is a non-empty logical line collected with its leading and trailing comments.
type RawLine struct {
	Indent      int
	Text        string
	At          int
	Leading     []string
	Trailing    string
	HasTrailing bool
}

// RawLines collects chart lines, attaching comments to the next construct.
// A final trailing comment block with no following construct produces a RawLine
// with empty Text.
func RawLines(source string) ([]RawLine, *errs.Error) {
	lines := make([]RawLine, 0, strings.Count(source, "\n")+1)
	var pending []string
	offset := 0
	for offset < len(source) {
		idx := strings.IndexByte(source[offset:], '\n')
		var raw string
		if idx >= 0 {
			raw = source[offset : offset+idx+1]
		} else {
			raw = source[offset:]
		}
		at := offset
		offset += len(raw)

		code, comment, hasComment, err := SplitComment(raw, at)
		if err != nil {
			return nil, err
		}
		trimmed := strings.TrimSpace(code)
		if len(trimmed) == 0 {
			if hasComment {
				pending = append(pending, comment)
			}
			continue
		}
		indent := 0
		for indent < len(code) && (code[indent] == ' ' || code[indent] == '\t') {
			indent++
		}
		trimmedStart := trimLeftSpace(code)
		start := len(code) - len(trimmedStart)
		lines = append(lines, RawLine{
			Indent:      indent,
			Text:        trimmed,
			At:          at + start,
			Leading:     pending,
			Trailing:    comment,
			HasTrailing: hasComment,
		})
		pending = nil
	}
	if len(pending) > 0 {
		lines = append(lines, RawLine{
			Indent:  0,
			Text:    "",
			At:      offset,
			Leading: pending,
		})
	}
	return lines, nil
}

// Token is a whitespace-separated token parsed by Tokens, distinguishing
// quoted strings from unquoted tokens.
type Token struct {
	Text   string
	Quoted bool
}

func isASCIIWhitespace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f'
}

// Text unwraps a single quoted string or returns s unchanged if unquoted.
func Text(s string, at int) (string, *errs.Error) {
	if len(s) > 0 && (s[0] == '\'' || s[0] == '"') {
		tok, next, err := scanQuotedToken(s, 0, at)
		if err != nil {
			return "", err
		}
		// Skip any trailing whitespace; another token means more than one quoted string.
		for next < len(s) {
			b := s[next]
			if b < 0x80 {
				if isASCIIWhitespace(b) {
					next++
					continue
				}
				return "", errs.New(at, "expected one quoted string")
			}
			r, w := utf8.DecodeRuneInString(s[next:])
			if unicode.IsSpace(r) {
				next += w
				continue
			}
			return "", errs.New(at, "expected one quoted string")
		}
		return tok, nil
	}
	return s, nil
}

func scanQuotedToken(s string, start int, at int) (string, int, *errs.Error) {
	n := len(s)
	quote := s[start]
	i := start + 1
	var value strings.Builder
	hasEscape := false
	closed := false
	segStart := i
	var tokText string
	for i < n {
		c := s[i]
		if c == quote {
			if hasEscape {
				if segStart < i {
					value.WriteString(s[segStart:i])
				}
				tokText = value.String()
			} else {
				tokText = s[segStart:i]
			}
			i++
			closed = true
			break
		}
		if c == '\\' {
			hasEscape = true
			if segStart < i {
				value.WriteString(s[segStart:i])
			}
			i++
			if i >= n {
				return "", i, errs.New(at+i, "unfinished escape")
			}
			escaped, w := utf8.DecodeRuneInString(s[i:])
			i += w
			switch escaped {
			case 'u':
				r, err := unicodeEscape(s, &i, at)
				if err != nil {
					return "", i, err
				}
				value.WriteRune(r)
			case 'n':
				value.WriteByte('\n')
			case 'r':
				value.WriteByte('\r')
			case 't':
				value.WriteByte('\t')
			case '\\':
				value.WriteByte('\\')
			case '\'':
				value.WriteByte('\'')
			case '"':
				value.WriteByte('"')
			default:
				return "", i, errs.New(at+i, "unsupported escape; use n, r, t, a quote, or a backslash")
			}
			segStart = i
		} else {
			i++
		}
	}
	if !closed {
		return "", i, errs.New(at+i, "unterminated quoted string")
	}
	if i < n {
		next := s[i]
		var isWS bool
		if next < 0x80 {
			isWS = isASCIIWhitespace(next)
		} else {
			r, _ := utf8.DecodeRuneInString(s[i:])
			isWS = unicode.IsSpace(r)
		}
		if !isWS {
			return "", i, errs.New(at+i, "quoted labels must be separated by whitespace")
		}
	}
	return tokText, i, nil
}

// Tokens splits s into whitespace-delimited tokens, unescaping quoted strings.
func Tokens(s string, at int) ([]Token, *errs.Error) {
	n := len(s)
	if n == 0 {
		return nil, nil
	}
	result := make([]Token, 0, 6)
	i := 0
	for i < n {
		b := s[i]
		if b < 0x80 {
			if isASCIIWhitespace(b) {
				i++
				continue
			}
			if b != '\'' && b != '"' {
				start := i
				i++
				for i < n {
					nb := s[i]
					if nb < 0x80 {
						if isASCIIWhitespace(nb) {
							break
						}
						i++
					} else {
						c, w := utf8.DecodeRuneInString(s[i:])
						if unicode.IsSpace(c) {
							break
						}
						i += w
					}
				}
				result = append(result, Token{Text: s[start:i], Quoted: false})
				continue
			}
		} else {
			c, w := utf8.DecodeRuneInString(s[i:])
			if unicode.IsSpace(c) {
				i += w
				continue
			}
			start := i
			i += w
			for i < n {
				nb := s[i]
				if nb < 0x80 {
					if isASCIIWhitespace(nb) {
						break
					}
					i++
				} else {
					nc, nw := utf8.DecodeRuneInString(s[i:])
					if unicode.IsSpace(nc) {
						break
					}
					i += nw
				}
			}
			result = append(result, Token{Text: s[start:i], Quoted: false})
			continue
		}

		tokText, next, err := scanQuotedToken(s, i, at)
		if err != nil {
			return nil, err
		}
		i = next
		result = append(result, Token{Text: tokText, Quoted: true})
	}
	return result, nil
}

func parseHex4(s string, i *int, at int) (uint32, *errs.Error) {
	if *i+4 > len(s) {
		return 0, errs.New(at+*i, "Unicode escapes need four hex digits")
	}
	var val uint32
	for k := 0; k < 4; k++ {
		c := s[*i+k]
		var nibble uint32
		switch {
		case c >= '0' && c <= '9':
			nibble = uint32(c - '0')
		case c >= 'a' && c <= 'f':
			nibble = uint32(c-'a') + 10
		case c >= 'A' && c <= 'F':
			nibble = uint32(c-'A') + 10
		default:
			return 0, errs.New(at+*i, "Unicode escapes need four hex digits")
		}
		val = (val << 4) | nibble
	}
	*i += 4
	return val, nil
}

func unicodeEscape(s string, i *int, at int) (rune, *errs.Error) {
	code, err := parseHex4(s, i, at)
	if err != nil {
		return 0, err
	}
	if code >= 0xd800 && code <= 0xdbff {
		if !strings.HasPrefix(s[*i:], `\u`) {
			return 0, errs.New(at+*i, "high surrogate needs a low surrogate")
		}
		*i += 2
		low, err := parseHex4(s, i, at)
		if err != nil {
			return 0, err
		}
		if low < 0xdc00 || low > 0xdfff {
			return 0, errs.New(at+*i, "invalid low surrogate")
		}
		code = 0x10000 + ((code - 0xd800) << 10) + low - 0xdc00
	}
	r := rune(code)
	if !utf8.ValidRune(r) {
		return 0, errs.New(at+*i, "invalid Unicode scalar")
	}
	return r, nil
}

// Number parses a finite float64 in [lo, hi], matching Rust's f64::from_str syntax.
func Number(s string, at int, lo, hi float64) (float64, *errs.Error) {
	if len(s) == 0 {
		return 0, errs.New(at, formatNumberRangeErr(lo, hi))
	}
	// Reject Go-specific float syntax (underscores, hex floats) that Rust's parse::<f64> rejects.
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '_' || c == 'x' || c == 'X' {
			return 0, errs.New(at, formatNumberRangeErr(lo, hi))
		}
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil && !(errors.Is(err, strconv.ErrRange) && v == 0) {
		return 0, errs.New(at, formatNumberRangeErr(lo, hi))
	}
	if math.IsNaN(v) || math.IsInf(v, 0) || v < lo || v > hi {
		return 0, errs.New(at, formatNumberRangeErr(lo, hi))
	}
	return v, nil
}

func formatNumberRangeErr(lo, hi float64) string {
	return "expected a finite number between " + strconv.FormatFloat(lo, 'f', -1, 64) +
		" and " + strconv.FormatFloat(hi, 'f', -1, 64)
}

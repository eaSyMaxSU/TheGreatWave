// Package svgw provides zero-allocation SVG byte-buffer formatting,
// XML/HTML escaping, indentation pretty-printing, and deterministic scope ID hashing.
package svgw

import (
	"bytes"
	"encoding/binary"
	"math"
	"strconv"
	"unicode/utf8"
)

const decDigitsLUT = "0001020304050607080910111213141516171819" +
	"2021222324252627282930313233343536373839" +
	"4041424344454647484950515253545556575859" +
	"6061626364656667686970717273747576777879" +
	"8081828384858687888990919293949596979899"

// AppendI64 appends the base-10 signed representation of n to buf.
func AppendI64(buf []byte, n int64) []byte {
	var u uint64
	if n < 0 {
		buf = append(buf, '-')
		u = uint64(-n)
	} else {
		u = uint64(n)
	}
	return AppendU64(buf, u)
}

// AppendU64 appends the base-10 unsigned representation of n to buf.
func AppendU64(buf []byte, n uint64) []byte {
	if n < 10 {
		return append(buf, '0'+byte(n))
	}
	if n < 100 {
		d := int(n) * 2
		return append(buf, decDigitsLUT[d], decDigitsLUT[d+1])
	}
	if n < 10_000 {
		hi := int(n / 100)
		lo := int(n%100) * 2
		if hi < 10 {
			return append(buf, '0'+byte(hi), decDigitsLUT[lo], decDigitsLUT[lo+1])
		}
		h := hi * 2
		return append(buf, decDigitsLUT[h], decDigitsLUT[h+1], decDigitsLUT[lo], decDigitsLUT[lo+1])
	}
	if n < 1_000_000 {
		q := n / 100
		lo := int(n%100) * 2
		hi := int(q / 100)
		mid := int(q%100) * 2
		if hi < 10 {
			return append(buf, '0'+byte(hi), decDigitsLUT[mid], decDigitsLUT[mid+1], decDigitsLUT[lo], decDigitsLUT[lo+1])
		}
		h := hi * 2
		return append(buf, decDigitsLUT[h], decDigitsLUT[h+1], decDigitsLUT[mid], decDigitsLUT[mid+1], decDigitsLUT[lo], decDigitsLUT[lo+1])
	}
	var tmp [20]byte
	i := len(tmp)
	for n >= 100 {
		d := int(n%100) * 2
		n /= 100
		i -= 2
		tmp[i] = decDigitsLUT[d]
		tmp[i+1] = decDigitsLUT[d+1]
	}
	if n < 10 {
		i--
		tmp[i] = '0' + byte(n)
	} else {
		d := int(n) * 2
		i -= 2
		tmp[i] = decDigitsLUT[d]
		tmp[i+1] = decDigitsLUT[d+1]
	}
	return append(buf, tmp[i:]...)
}

// AppendF64 appends a finite coordinate with millipixel precision and no negative zero.
func AppendF64(buf []byte, n float64) []byte {
	if n >= -9e12 && n <= 9e12 {
		if iv := int64(n); float64(iv) == n {
			return AppendI64(buf, iv)
		}
	}
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return append(buf, '0')
	}
	neg := n < 0.0
	v := n
	if neg {
		v = -n
	}
	scaledF := math.Round(v * 1000.0)
	if scaledF >= 0x1p64 {
		// Keep large finite coordinates rather than clamping to an integer sentinel.
		return strconv.AppendFloat(buf, n, 'f', -1, 64)
	}
	scaled := uint64(scaledF)
	if neg && scaled != 0 {
		buf = append(buf, '-')
	}
	buf = AppendU64(buf, scaled/1000)
	frac := int(scaled % 1000)
	if frac != 0 {
		hi := frac / 10
		lo := frac % 10
		d := hi * 2
		if lo != 0 {
			buf = append(buf, '.', decDigitsLUT[d], decDigitsLUT[d+1], '0'+byte(lo))
		} else if decDigitsLUT[d+1] != '0' {
			buf = append(buf, '.', decDigitsLUT[d], decDigitsLUT[d+1])
		} else {
			buf = append(buf, '.', decDigitsLUT[d])
		}
	}
	return buf
}

// escClass: 0 = safe ASCII byte, 1 = needs XML escape, 2 = non-ASCII byte (validate UTF-8 and replace U+FFFE/U+FFFF).
var escClass = func() [256]byte {
	var t [256]byte
	for i := 0; i < 0x20; i++ {
		t[i] = 1
	}
	t['&'] = 1
	t['<'] = 1
	t['>'] = 1
	t['"'] = 1
	t['\''] = 1
	for i := 0x80; i < 256; i++ {
		t[i] = 2
	}
	return t
}()

const replacementUTF8 = "\xef\xbf\xbd"

// AppendEsc appends s to buf with XML 1.0 escaping and invalid-character replacement.
func AppendEsc(buf []byte, s string) []byte {
	n := len(s)
	start := 0
	i := 0
	for i < n {
		b := s[i]
		cls := escClass[b]
		if cls == 0 {
			i++
			continue
		}
		if cls == 2 {
			r, w := utf8.DecodeRuneInString(s[i:])
			if (r == utf8.RuneError && w == 1) || r == 0xfffe || r == 0xffff {
				if start < i {
					buf = append(buf, s[start:i]...)
				}
				buf = append(buf, replacementUTF8...)
				i += w
				start = i
			} else {
				i += w
			}
			continue
		}
		var escaped string
		switch b {
		case '&':
			escaped = "&amp;"
		case '<':
			escaped = "&lt;"
		case '>':
			escaped = "&gt;"
		case '"':
			escaped = "&quot;"
		case '\'':
			escaped = "&apos;"
		case '\t':
			escaped = "&#9;"
		case '\n':
			escaped = "&#10;"
		case '\r':
			escaped = "&#13;"
		default:
			// XML 1.0 forbids other ASCII control bytes, even as numeric references.
			escaped = replacementUTF8
		}
		if start < i {
			buf = append(buf, s[start:i]...)
		}
		buf = append(buf, escaped...)
		i++
		start = i
	}
	if start < n {
		buf = append(buf, s[start:]...)
	}
	return buf
}

var (
	commentOpen  = []byte("<!--")
	commentClose = []byte("-->")
	cdataOpen    = []byte("<![CDATA[")
	cdataClose   = []byte("]]>")
)

func tagEnd(src []byte, start int) int {
	n := len(src)
	if start+1 < n && src[start+1] == '!' {
		if bytes.HasPrefix(src[start:], commentOpen) {
			if idx := bytes.Index(src[start+4:], commentClose); idx >= 0 {
				return start + 4 + idx + 3
			}
			return n
		}
		if bytes.HasPrefix(src[start:], cdataOpen) {
			if idx := bytes.Index(src[start+9:], cdataClose); idx >= 0 {
				return start + 9 + idx + 3
			}
			return n
		}
	}
	var quote byte
	for i := start + 1; i < n; i++ {
		b := src[i]
		if quote != 0 {
			if b == quote {
				quote = 0
			}
		} else if b == '>' {
			return i + 1
		} else if b == '"' || b == '\'' {
			quote = b
		}
	}
	return n
}

var spaces64 = [64]byte{
	' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ',
	' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ',
	' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ',
	' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ',
	' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ',
	' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ',
	' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ',
	' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ',
}

func isASCIIWhitespace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f'
}

func isPreservedTextTag(name []byte) bool {
	switch string(name) {
	case "text", "tspan", "textPath", "style", "title", "desc":
		return true
	default:
		return false
	}
}

// Prettify formats compact SVG/XML bytes with ind spaces per nesting level,
// preserving whitespace inside text-like elements.
func Prettify(src []byte, ind uint8) []byte {
	out := make([]byte, 0, len(src)+len(src)/4+1)
	depth := 0
	textDepth := -1
	i := 0
	n := len(src)
	indentStep := int(ind)
	for i < n {
		if src[i] == '<' {
			var next byte
			if i+1 < n {
				next = src[i+1]
			}
			closing := next == '/'
			special := next == '!' || next == '?'
			if closing && depth > 0 {
				depth--
			}
			if len(out) > 0 && textDepth < 0 {
				out = append(out, '\n')
				rem := depth * indentStep
				for rem >= len(spaces64) {
					out = append(out, spaces64[:]...)
					rem -= len(spaces64)
				}
				if rem > 0 {
					out = append(out, spaces64[:rem]...)
				}
			}
			start := i
			i = tagEnd(src, start)
			selfClose := i >= 2 && src[i-2] == '/'
			out = append(out, src[start:i]...)
			if closing && textDepth == depth {
				textDepth = -1
			}
			if !closing && !selfClose && !special {
				if textDepth < 0 {
					nameStart := start + 1
					nameEnd := nameStart
					for nameEnd < i {
						c := src[nameEnd]
						if isASCIIWhitespace(c) || c == '>' || c == '/' {
							break
						}
						nameEnd++
					}
					if isPreservedTextTag(src[nameStart:nameEnd]) {
						textDepth = depth
					}
				}
				depth++
			}
		} else {
			start := i
			if idx := bytes.IndexByte(src[i+1:], '<'); idx >= 0 {
				i = i + 1 + idx
			} else {
				i = n
			}
			out = append(out, src[start:i]...)
		}
	}
	return append(out, '\n')
}

const (
	scopePrime uint64 = 0x100000001b3
)

// ScopeHasher computes the deterministic 64-bit document namespace hash used to
// scope SVG paint server and clipPath IDs.
type ScopeHasher struct {
	lanes    [4]uint64
	tail     [32]byte
	tailLen  int
	totalLen uint64
}

// NewScopeHasher returns a ScopeHasher initialized to the reference seeds.
func NewScopeHasher() ScopeHasher {
	return ScopeHasher{
		lanes: [4]uint64{
			0xcbf29ce484222325,
			0x9e3779b97f4a7c15,
			0x517cc1b727220a95,
			0x6eed0e9da4d94a4f,
		},
	}
}

func mixScopeBlock(lanes *[4]uint64, block []byte) {
	lanes[0] = (lanes[0] ^ binary.LittleEndian.Uint64(block[0:8])) * scopePrime
	lanes[1] = (lanes[1] ^ binary.LittleEndian.Uint64(block[8:16])) * scopePrime
	lanes[2] = (lanes[2] ^ binary.LittleEndian.Uint64(block[16:24])) * scopePrime
	lanes[3] = (lanes[3] ^ binary.LittleEndian.Uint64(block[24:32])) * scopePrime
}

// Update feeds bytes into the scope hasher using explicit little-endian 64-bit words.
func (h *ScopeHasher) Update(p []byte) {
	h.totalLen += uint64(len(p))
	if h.tailLen > 0 {
		need := 32 - h.tailLen
		if len(p) < need {
			copy(h.tail[h.tailLen:], p)
			h.tailLen += len(p)
			return
		}
		copy(h.tail[h.tailLen:32], p[:need])
		mixScopeBlock(&h.lanes, h.tail[:])
		h.tailLen = 0
		p = p[need:]
	}
	l0, l1, l2, l3 := h.lanes[0], h.lanes[1], h.lanes[2], h.lanes[3]
	for len(p) >= 32 {
		_ = p[31]
		l0 = (l0 ^ binary.LittleEndian.Uint64(p[0:8])) * scopePrime
		l1 = (l1 ^ binary.LittleEndian.Uint64(p[8:16])) * scopePrime
		l2 = (l2 ^ binary.LittleEndian.Uint64(p[16:24])) * scopePrime
		l3 = (l3 ^ binary.LittleEndian.Uint64(p[24:32])) * scopePrime
		p = p[32:]
	}
	h.lanes = [4]uint64{l0, l1, l2, l3}
	if len(p) > 0 {
		copy(h.tail[:], p)
		h.tailLen = len(p)
	}
}

// Finish returns the 21-byte "tgw-<16-hex>-" prefix.
func (h ScopeHasher) Finish() [21]byte {
	hash := h.totalLen
	for _, state := range h.lanes {
		hash = (hash ^ state) * scopePrime
	}
	for _, b := range h.tail[:h.tailLen] {
		hash = (hash ^ uint64(b)) * scopePrime
	}
	hash ^= hash >> 32

	const hexDigits = "0123456789abcdef"
	prefix := [21]byte{'t', 'g', 'w', '-', 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, '-'}
	v := hash
	for i := 19; i >= 4; i-- {
		prefix[i] = hexDigits[v&0xf]
		v >>= 4
	}
	return prefix
}

// ScopeFixedIDs hashes out and inserts the resulting "tgw-<hash>-" prefix at
// each ascending byte offset in offsets.
func ScopeFixedIDs(out []byte, offsets []int) []byte {
	if len(offsets) == 0 {
		return out
	}
	hasher := NewScopeHasher()
	hasher.Update(out)
	prefix := hasher.Finish()
	oldLen := len(out)
	plen := len(prefix)
	need := len(offsets) * plen
	if cap(out) < oldLen+need {
		grown := make([]byte, oldLen+need, oldLen+need+oldLen/4)
		copy(grown, out)
		out = grown
	} else {
		out = out[:oldLen+need]
	}
	end := oldLen
	for index := len(offsets) - 1; index >= 0; index-- {
		start := offsets[index]
		shift := (index + 1) * plen
		copy(out[start+shift:end+shift], out[start:end])
		copy(out[start+index*plen:start+shift], prefix[:])
		end = start
	}
	return out
}

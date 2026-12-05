const DEC_DIGITS_LUT: &[u8; 200] = b"0001020304050607080910111213141516171819\
2021222324252627282930313233343536373839\
4041424344454647484950515253545556575859\
6061626364656667686970717273747576777879\
8081828384858687888990919293949596979899";

#[inline]
pub(crate) fn push_i64(buf: &mut Vec<u8>, n: i64) {
    if n < 0 {
        buf.push(b'-');
    }
    push_u64(buf, n.unsigned_abs());
}

#[inline]
pub(crate) fn push_u64(buf: &mut Vec<u8>, mut n: u64) {
    if n < 10 {
        buf.push(b'0' + n as u8);
        return;
    }
    if n < 100 {
        let d = (n as usize) * 2;
        buf.extend_from_slice(&DEC_DIGITS_LUT[d..d + 2]);
        return;
    }
    if n < 10_000 {
        let hi = (n / 100) as usize;
        let lo = (n % 100) as usize * 2;
        if hi < 10 {
            buf.extend_from_slice(&[b'0' + hi as u8, DEC_DIGITS_LUT[lo], DEC_DIGITS_LUT[lo + 1]]);
        } else {
            let h = hi * 2;
            buf.extend_from_slice(&[
                DEC_DIGITS_LUT[h],
                DEC_DIGITS_LUT[h + 1],
                DEC_DIGITS_LUT[lo],
                DEC_DIGITS_LUT[lo + 1],
            ]);
        }
        return;
    }
    let mut tmp = [0u8; 20];
    let mut i = tmp.len();
    while n >= 100 {
        let d = (n % 100) as usize * 2;
        n /= 100;
        i -= 2;
        tmp[i] = DEC_DIGITS_LUT[d];
        tmp[i + 1] = DEC_DIGITS_LUT[d + 1];
    }
    if n < 10 {
        i -= 1;
        tmp[i] = b'0' + n as u8;
    } else {
        let d = n as usize * 2;
        i -= 2;
        tmp[i] = DEC_DIGITS_LUT[d];
        tmp[i + 1] = DEC_DIGITS_LUT[d + 1];
    }
    buf.extend_from_slice(&tmp[i..]);
}

/// Append a finite coordinate with millipixel precision and no negative zero.
#[inline]
pub(crate) fn push_f64(buf: &mut Vec<u8>, n: f64) {
    if !n.is_finite() {
        buf.push(b'0');
        return;
    }
    let neg = n < 0.0;
    let v = if neg { -n } else { n };
    let scaled = (v * 1000.0).round();
    if scaled >= u64::MAX as f64 {
        // Keep the value rather than silently replacing large coordinates with
        // an integer sentinel. At this magnitude f64 has no fractional digits.
        buf.extend_from_slice(n.to_string().as_bytes());
        return;
    }
    let scaled = scaled as u64;
    if neg && scaled != 0 {
        buf.push(b'-');
    }
    push_u64(buf, scaled / 1000);
    let frac = (scaled % 1000) as usize;
    if frac != 0 {
        let hi = frac / 10;
        let lo = frac % 10;
        let d = hi * 2;
        if lo != 0 {
            buf.extend_from_slice(&[
                b'.',
                DEC_DIGITS_LUT[d],
                DEC_DIGITS_LUT[d + 1],
                b'0' + lo as u8,
            ]);
        } else if DEC_DIGITS_LUT[d + 1] != b'0' {
            buf.extend_from_slice(&[b'.', DEC_DIGITS_LUT[d], DEC_DIGITS_LUT[d + 1]]);
        } else {
            buf.extend_from_slice(&[b'.', DEC_DIGITS_LUT[d]]);
        }
    }
}

// 0 = safe byte, 1 = needs XML escape, 2 = 0xEF lead byte (check for U+FFFE/U+FFFF).
const ESC_CLASS: [u8; 256] = {
    let mut t = [0u8; 256];
    let mut i = 0;
    while i < 0x20 {
        t[i] = 1;
        i += 1;
    }
    t[b'&' as usize] = 1;
    t[b'<' as usize] = 1;
    t[b'>' as usize] = 1;
    t[b'"' as usize] = 1;
    t[b'\'' as usize] = 1;
    t[0xef] = 2;
    t
};

#[inline]
pub(crate) fn push_esc(buf: &mut Vec<u8>, s: &str) {
    let bytes = s.as_bytes();
    let len = bytes.len();
    let mut start = 0;
    let mut i = 0;
    while i < len {
        let b = bytes[i];
        let cls = ESC_CLASS[b as usize];
        if cls == 0 {
            i += 1;
            continue;
        }
        if cls == 2 {
            // U+FFFE = EF BF BE, U+FFFF = EF BF BF
            if i + 2 < len && bytes[i + 1] == 0xbf && (bytes[i + 2] == 0xbe || bytes[i + 2] == 0xbf)
            {
                if start < i {
                    buf.extend_from_slice(&bytes[start..i]);
                }
                buf.extend_from_slice(b"\xef\xbf\xbd");
                i += 3;
                start = i;
            } else {
                i += 1;
            }
            continue;
        }
        let escaped: &[u8] = match b {
            b'&' => b"&amp;",
            b'<' => b"&lt;",
            b'>' => b"&gt;",
            b'"' => b"&quot;",
            b'\'' => b"&apos;",
            b'\t' => b"&#9;",
            b'\n' => b"&#10;",
            b'\r' => b"&#13;",
            // XML 1.0 forbids other ASCII control bytes, even as numeric references.
            _ => b"\xef\xbf\xbd",
        };
        if start < i {
            buf.extend_from_slice(&bytes[start..i]);
        }
        buf.extend_from_slice(escaped);
        i += 1;
        start = i;
    }
    if start < len {
        buf.extend_from_slice(&bytes[start..]);
    }
}

#[inline]
fn tag_end(src: &[u8], start: usize) -> usize {
    let len = src.len();
    if start + 1 < len && src[start + 1] == b'!' {
        if src[start..].starts_with(b"<!--") {
            return src[start + 4..]
                .windows(3)
                .position(|s| s == b"-->")
                .map_or(len, |i| start + 4 + i + 3);
        }
        if src[start..].starts_with(b"<![CDATA[") {
            return src[start + 9..]
                .windows(3)
                .position(|s| s == b"]]>")
                .map_or(len, |i| start + 9 + i + 3);
        }
    }
    let mut quote = 0u8;
    let mut i = start + 1;
    while i < len {
        let byte = src[i];
        if quote != 0 {
            if byte == quote {
                quote = 0;
            }
        } else if byte == b'>' {
            return i + 1;
        } else if byte == b'"' || byte == b'\'' {
            quote = byte;
        }
        i += 1;
    }
    len
}

const SPACES: [u8; 64] = [b' '; 64];

pub(crate) fn prettify(src: &[u8], ind: u8) -> Vec<u8> {
    let mut out = Vec::with_capacity(src.len() + src.len() / 4);
    let mut depth = 0usize;
    let mut text_depth = None;
    let mut i = 0;
    let len = src.len();
    let ind = ind as usize;
    while i < len {
        if src[i] == b'<' {
            let next = if i + 1 < len { src[i + 1] } else { 0 };
            let closing = next == b'/';
            let special = next == b'!' || next == b'?';
            if closing {
                depth = depth.saturating_sub(1);
            }
            if !out.is_empty() && text_depth.is_none() {
                out.push(b'\n');
                let mut n = depth * ind;
                while n >= SPACES.len() {
                    out.extend_from_slice(&SPACES);
                    n -= SPACES.len();
                }
                if n > 0 {
                    out.extend_from_slice(&SPACES[..n]);
                }
            }
            let start = i;
            i = tag_end(src, start);
            let self_close = i >= 2 && src[i - 2] == b'/';
            out.extend_from_slice(&src[start..i]);
            if closing && text_depth == Some(depth) {
                text_depth = None;
            }
            if !closing && !self_close && !special {
                if text_depth.is_none() {
                    let name_start = start + 1;
                    let mut name_end = name_start;
                    while name_end < i {
                        let c = src[name_end];
                        if c.is_ascii_whitespace() || c == b'>' || c == b'/' {
                            break;
                        }
                        name_end += 1;
                    }
                    if matches!(
                        &src[name_start..name_end],
                        b"text" | b"tspan" | b"textPath" | b"style" | b"title" | b"desc"
                    ) {
                        text_depth = Some(depth);
                    }
                }
                depth += 1;
            }
        } else {
            let start = i;
            i += 1;
            while i < len && src[i] != b'<' {
                i += 1;
            }
            out.extend_from_slice(&src[start..i]);
        }
    }
    out.push(b'\n');
    out
}

pub(crate) fn prettify_in_place(out: &mut Vec<u8>, ind: u8) {
    *out = prettify(out, ind);
}

#[cfg(test)]
mod tests {
    use super::{prettify, push_esc, push_f64, push_i64};

    #[test]
    fn integer_writer_handles_the_full_signed_range() {
        for n in [i64::MIN, i64::MIN + 1, -1, 0, 1, i64::MAX] {
            let mut out = Vec::new();
            push_i64(&mut out, n);
            assert_eq!(String::from_utf8(out).unwrap(), n.to_string());
        }
    }

    #[test]
    fn coordinates_keep_subpixel_precision_and_large_finite_values() {
        for (value, expected) in [
            (0.0, "0"),
            (-0.0001, "0"),
            (0.005, "0.005"),
            (-0.125, "-0.125"),
            (10.01, "10.01"),
            (0.9999, "1"),
            (f64::INFINITY, "0"),
            (f64::NAN, "0"),
        ] {
            let mut out = Vec::new();
            push_f64(&mut out, value);
            assert_eq!(out, expected.as_bytes());
        }
        let mut out = Vec::new();
        push_f64(&mut out, 1e100);
        assert_eq!(
            std::str::from_utf8(&out).unwrap().parse::<f64>().unwrap(),
            1e100
        );
    }

    #[test]
    fn escaping_produces_valid_xml_and_preserves_valid_unicode() {
        let mut out = Vec::new();
        push_esc(&mut out, "<>&\"'\0\u{8}\u{fffe}\u{ffff}\n\r\t 时钟 🌊");
        assert_eq!(
            String::from_utf8(out).unwrap(),
            "&lt;&gt;&amp;&quot;&apos;����&#10;&#13;&#9; 时钟 🌊"
        );
    }

    #[test]
    fn pretty_printing_preserves_svg_text_and_mixed_content() {
        let source = br#"<svg><g><text xml:space="preserve"> A <tspan>B</tspan> C </text><text>next</text></g><style>text{fill:red}</style></svg>"#;
        let pretty = String::from_utf8(prettify(source, 2)).unwrap();
        assert_eq!(pretty, "<svg>\n  <g>\n    <text xml:space=\"preserve\"> A <tspan>B</tspan> C </text>\n    <text>next</text>\n  </g>\n  <style>text{fill:red}</style>\n</svg>\n");
    }

    #[test]
    fn pretty_printing_handles_quotes_comments_and_declarations() {
        let source = br#"<?xml version="1.0"?><svg><!-- > --><path data-label="a>b"/><text><![CDATA[a>b]]></text></svg>"#;
        let pretty = String::from_utf8(prettify(source, 2)).unwrap();
        assert_eq!(pretty, "<?xml version=\"1.0\"?>\n<svg>\n  <!-- > -->\n  <path data-label=\"a>b\"/>\n  <text><![CDATA[a>b]]></text>\n</svg>\n");
    }
}

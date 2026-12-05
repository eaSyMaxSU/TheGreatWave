//! The line-oriented .tgw syntax parses directly into the render model.
use crate::scan::{parse_edge, Body, Doc, Group, Lane, Remark, Tick};
use crate::Error;
use std::borrow::Cow;

const WAVE_SYMBOLS: &str = "p n P N h l H L 0 1 x d u z = 2-9 . | < >";

struct OpenGroup {
    x: i64,
    start: usize,
    name: Option<String>,
    offset: usize,
    leading: Vec<String>,
    trailing: Option<String>,
}

pub(crate) fn parse(source: &str) -> Result<Doc, Error> {
    let mut doc = Doc::default();
    let mut groups: Vec<OpenGroup> = Vec::new();
    let mut pending = Vec::new();
    let mut offset = 0;
    let mut empty = false;
    for raw in source.split_inclusive('\n') {
        let line_offset = offset;
        offset += raw.len();
        let (code, comment) = split_comment(raw, line_offset)?;
        let trimmed_start = code.len() - code.trim_start().len();
        let line = code.trim();
        if line.is_empty() {
            if let Some(body) = comment {
                pending.push(body);
            }
            continue;
        }
        let at = line_offset + trimmed_start;
        let remark = Remark {
            leading: std::mem::take(&mut pending),
            trailing: comment,
        };
        let error = |text: &str| err(at, text);
        if line.starts_with("//") || line.starts_with("/*") {
            return Err(error("a .tgw comment starts with #"));
        }
        if let Some(directive) = line.strip_prefix('@') {
            let (key, value) = directive
                .split_once(char::is_whitespace)
                .unwrap_or((directive, ""));
            let value = value.trim();
            let value_at = byte_at(line, at, value);
            match key {
                "wvf" => {
                    if !value.is_empty() {
                        return Err(error("@wvf takes no arguments"));
                    }
                    if doc.notes.wvf.is_some() {
                        return Err(error("duplicate @wvf"));
                    }
                    doc.notes.wvf = Some(remark);
                }
                "empty" => {
                    if !value.is_empty() {
                        return Err(error("@empty takes no arguments"));
                    }
                    empty = true;
                    doc.notes.empty = remark;
                }
                "title" => {
                    doc.head.text = Some(text(value, value_at)?);
                    doc.notes.title = remark;
                }
                "footer" => {
                    doc.foot.text = Some(text(value, value_at)?);
                    doc.notes.footer = remark;
                }
                "tick" => {
                    doc.head.tick = tick(value, value_at)?;
                    doc.notes.tick = remark;
                }
                "tock" => {
                    doc.head.tock = tick(value, value_at)?;
                    doc.notes.tock = remark;
                }
                "foot-tick" => {
                    doc.foot.tick = tick(value, value_at)?;
                    doc.notes.foot_tick = remark;
                }
                "foot-tock" => {
                    doc.foot.tock = tick(value, value_at)?;
                    doc.notes.foot_tock = remark;
                }
                "every" => {
                    doc.head.every = number(value, value_at, -f64::MAX, f64::MAX)?;
                    doc.notes.every = remark;
                }
                "foot-every" => {
                    doc.foot.every = number(value, value_at, -f64::MAX, f64::MAX)?;
                    doc.notes.foot_every = remark;
                }
                "scale" => {
                    let n = number(value, value_at, 1.0, 100.0)?;
                    if n.fract() != 0.0 {
                        return Err(err(value_at, "@scale must be an integer from 1 to 100"));
                    }
                    doc.hscale = n as i32;
                    doc.notes.scale = remark;
                }
                "bounds" => {
                    let parts = tokens(value, value_at)?;
                    if parts.len() != 2 {
                        return Err(err(
                            value_at,
                            "@bounds needs two cycle numbers: @bounds 0 10",
                        ));
                    }
                    let lo = number(&parts[0], value_at, -1e15, 1e15)?;
                    let hi = number(&parts[1], value_at, -1e15, 1e15)?;
                    if lo >= hi || lo.fract() != 0.0 || hi.fract() != 0.0 {
                        return Err(err(
                            value_at,
                            "@bounds needs increasing integer cycle numbers",
                        ));
                    }
                    doc.xmin = lo as i64 * 2;
                    doc.xmax_cfg = hi as i64 * 2;
                    doc.notes.bounds = remark;
                }
                "grid" => {
                    doc.marks = match value {
                        "on" => true,
                        "off" => false,
                        _ => return Err(err(value_at, "@grid must be on or off")),
                    };
                    doc.notes.grid = remark;
                }
                "arc-font" => {
                    doc.arc_font = number(value, value_at, 0.0, 1e6)?;
                    if doc.arc_font == 0.0 {
                        return Err(err(value_at, "@arc-font must be positive"));
                    }
                    doc.notes.arc_font = remark;
                }
                "gaps" => {
                    doc.gaps = Some(text(value, value_at)?);
                    doc.notes.gaps = remark;
                }
                "edge" => {
                    let mut edge = parse_edge(&text(value, value_at)?, value_at)?;
                    edge.leading = remark.leading;
                    edge.trailing = remark.trailing;
                    doc.edges.push(edge);
                }
                "group" => {
                    if groups.len() >= 64 {
                        return Err(error("group nesting exceeds 64 levels"));
                    }
                    let name = if value.is_empty() {
                        None
                    } else {
                        Some(text(value, value_at)?)
                    };
                    let x =
                        groups.last().map_or(10, |g| g.x) + if name.is_some() { 25 } else { 10 };
                    groups.push(OpenGroup {
                        x,
                        start: doc.lanes.len(),
                        name,
                        offset: at,
                        leading: remark.leading,
                        trailing: remark.trailing,
                    });
                }
                "end" => {
                    if !value.is_empty() {
                        return Err(error("@end takes no arguments"));
                    }
                    let group = groups
                        .pop()
                        .ok_or_else(|| error("@end has no matching @group"))?;
                    doc.groups.push(Group {
                        x: group.x,
                        y: group.start as i64,
                        height: (doc.lanes.len() - group.start) as i64,
                        name: group.name,
                        leading: group.leading,
                        trailing: group.trailing,
                        end_leading: remark.leading,
                        end_trailing: remark.trailing,
                    });
                }
                _ => return Err(error(&format!("unknown directive @{key}"))),
            }
            continue;
        }
        let indent = groups.last().map_or(10, |g| g.x);
        if line == "---" {
            let mut spacer = lane(" ".into(), Body::None, indent);
            spacer.leading = remark.leading;
            spacer.trailing = remark.trailing;
            doc.lanes.push(spacer);
            continue;
        }
        let colon = find_outside_colon(line)
            .ok_or_else(|| error("expected name: waveform (or an @directive)"))?;
        let name = text(line[..colon].trim(), at)?;
        let after_colon = colon + 1;
        let after = &line[after_colon..];
        let body_pad = after.len() - after.trim_start().len();
        let body = after.trim();
        let (first_part, rest_parts) = match find_outside_arrow_or_semi(body) {
            (arrow, Some(semi)) => ((&body[..semi], arrow), Some(&body[semi + 1..])),
            (arrow, None) => ((body, arrow), None),
        };
        let (part0, arrow_pos) = first_part;
        let part0_trim_start = part0.len() - part0.trim_start().len();
        let part0_trimmed = part0.trim();
        let (wave_raw, data) = if let Some(pos) = arrow_pos {
            let rel = pos.saturating_sub(part0_trim_start);
            (&part0_trimmed[..rel], Some(&part0_trimmed[rel + 2..]))
        } else {
            (part0_trimmed, None)
        };
        let wave_pad = wave_raw.len() - wave_raw.trim_start().len();
        let wave = wave_raw.trim();
        let wave_at = at + after_colon + body_pad + part0_trim_start + wave_pad;
        let body = if let Some(path) = wave.strip_prefix("path ") {
            Body::Path(text(path.trim(), wave_at)?)
        } else if wave.is_empty() {
            Body::None
        } else {
            let quoted = wave.starts_with(['\'', '"']);
            if quoted {
                let mut compact = text(wave, wave_at)?;
                let spaced = validate_wave_bytes(compact.as_bytes(), &compact, wave_at, true)?;
                if spaced {
                    compact.retain(|c| !c.is_ascii_whitespace());
                }
                Body::Wave(compact)
            } else {
                let bytes = wave.as_bytes();
                let spaced = validate_wave_bytes(bytes, wave, wave_at, false)?;
                let compact = if spaced {
                    let mut out = Vec::with_capacity(bytes.len());
                    for &b in bytes {
                        if !b.is_ascii_whitespace() {
                            out.push(b);
                        }
                    }
                    String::from_utf8(out).expect("validated ASCII wave")
                } else {
                    wave.to_string()
                };
                Body::Wave(compact)
            }
        };
        let mut lane = lane(
            if name.is_empty() { " ".into() } else { name },
            body,
            indent,
        );
        if let Some(data) = data {
            lane.data = tokens(data.trim(), at)?
                .into_iter()
                .map(Cow::into_owned)
                .collect();
        }
        let mut seen = 0_u8;
        if let Some(rest) = rest_parts {
            for option in split_outside_semi(rest) {
                let option = option.trim();
                let option_at = byte_at(line, at, option);
                let Some((key, value)) = option.split_once('=') else {
                    return Err(err(option_at, "lane options use ; key=value"));
                };
                let key = key.trim();
                let value = value.trim();
                let key_at = byte_at(line, at, key);
                let value_at = byte_at(line, at, value);
                let bit = match key {
                    "period" => 1,
                    "phase" => 2,
                    "node" => 4,
                    "over" => 8,
                    "under" => 16,
                    _ => return Err(err(key_at, &format!("unknown lane option {key:?}"))),
                };
                if seen & bit != 0 {
                    return Err(err(key_at, &format!("duplicate lane option {key:?}")));
                }
                seen |= bit;
                match key {
                    "period" => {
                        lane.period = number(value, value_at, 0.0, 1e15)?;
                        if lane.period == 0.0 {
                            return Err(err(value_at, "period must be positive"));
                        }
                    }
                    "phase" => lane.phase = number(value, value_at, -1e15, 1e15)?,
                    "node" => {
                        lane.node = Some(text(value, value_at)?);
                        lane.node_at = value_at;
                    }
                    "over" => lane.over = Some(text(value, value_at)?),
                    "under" => lane.under = Some(text(value, value_at)?),
                    _ => unreachable!(),
                }
            }
        }
        lane.leading = remark.leading;
        lane.trailing = remark.trailing;
        doc.lanes.push(lane);
    }
    doc.notes.end = pending;
    if let Some(group) = groups.last() {
        return Err(err(group.offset, "@group is missing @end"));
    }
    if doc.lanes.is_empty() && !empty {
        return Err(err(0, "at least one signal lane is required"));
    }
    if empty && !doc.lanes.is_empty() {
        return Err(err(0, "@empty cannot be combined with signal lanes"));
    }
    let dx = doc.xmin as f64 / 2.0;
    for cap in [&mut doc.head, &mut doc.foot] {
        for tick in [&mut cap.tick, &mut cap.tock] {
            if let Tick::Series {
                offset, step, dp, ..
            } = tick
            {
                if (*step - 1.0).abs() < 1e-9 && *dp == 0 {
                    *offset += dx;
                }
            }
        }
    }
    Ok(doc)
}

fn lane(name: String, body: Body, indent: i64) -> Lane {
    Lane {
        name,
        body,
        data: Vec::new(),
        period: 1.0,
        phase: 0.0,
        node: None,
        node_at: 0,
        over: None,
        under: None,
        indent,
        leading: Vec::new(),
        trailing: None,
    }
}

fn byte_at(outer: &str, outer_at: usize, inner: &str) -> usize {
    let start = outer.as_ptr() as usize;
    let inner_at = inner.as_ptr() as usize;
    let end = start + outer.len();
    if (start..end).contains(&inner_at) || inner_at == end {
        outer_at + inner_at - start
    } else {
        outer_at
    }
}
fn err(offset: usize, message: &str) -> Error {
    Error {
        offset,
        message: message.into(),
    }
}
fn number(s: &str, at: usize, lo: f64, hi: f64) -> Result<f64, Error> {
    s.parse::<f64>()
        .ok()
        .filter(|n| n.is_finite() && *n >= lo && *n <= hi)
        .ok_or_else(|| {
            err(
                at,
                &format!("expected a finite number between {lo} and {hi}"),
            )
        })
}

fn tick(s: &str, at: usize) -> Result<Tick, Error> {
    if s == "off" {
        return Ok(Tick::Off);
    }
    let parts = tokens(s, at)?;
    if parts.is_empty() {
        return Err(err(at, "tick needs a start [step], quoted labels, or off"));
    }
    if s.starts_with(['\'', '"']) {
        return Ok(Tick::Labels(
            parts.into_iter().map(Cow::into_owned).collect(),
        ));
    }
    if parts.len() > 2 {
        return Err(err(
            at,
            "tick needs start [step]; quote values for explicit labels",
        ));
    }
    let offset = number(&parts[0], at, -f64::MAX, f64::MAX)?;
    let step = if let Some(s) = parts.get(1) {
        number(s, at, -f64::MAX, f64::MAX)?
    } else {
        1.0
    };
    let precision = |s: &str| {
        let (m, e) = s.split_once(['e', 'E']).unwrap_or((s, "0"));
        (m.split_once('.').map_or(0, |(_, s)| s.len()) as i64)
            .saturating_sub(e.parse::<i64>().unwrap_or(0))
            .clamp(0, 15) as usize
    };
    let dp = precision(parts.get(1).unwrap_or(&parts[0]));
    Ok(Tick::Series {
        offset,
        step,
        dp,
        fixed: parts.len() == 2 || dp > 0,
    })
}

pub(crate) struct Raw<'a> {
    pub indent: usize,
    pub text: &'a str,
    pub at: usize,
    pub leading: Vec<String>,
    pub trailing: Option<String>,
}

/// Collect chart lines, attaching comments to the next construct. A final
/// empty line carries comments that have no following construct.
pub(crate) fn raw_lines(source: &str) -> Result<Vec<Raw<'_>>, Error> {
    let mut lines = Vec::new();
    let mut pending = Vec::new();
    let mut offset = 0;
    for raw in source.split_inclusive('\n') {
        let at = offset;
        offset += raw.len();
        let (code, comment) = split_comment(raw, at)?;
        let trimmed = code.trim();
        if trimmed.is_empty() {
            if let Some(body) = comment {
                pending.push(body);
            }
            continue;
        }
        let indent = code
            .bytes()
            .take_while(|&b| b == b' ' || b == b'\t')
            .count();
        let start = code.len() - code.trim_start().len();
        lines.push(Raw {
            indent,
            text: trimmed,
            at: at + start,
            leading: std::mem::take(&mut pending),
            trailing: comment,
        });
    }
    if !pending.is_empty() {
        lines.push(Raw {
            indent: 0,
            text: "",
            at: offset,
            leading: pending,
            trailing: None,
        });
    }
    Ok(lines)
}

// 0 = invalid, 1 = valid wave symbol, 2 = ASCII whitespace.
const WAVE_CLASS: [u8; 256] = {
    let mut t = [0u8; 256];
    let syms = b"pnPNhlHL0123456789xduz=.|<>";
    let mut i = 0;
    while i < syms.len() {
        t[syms[i] as usize] = 1;
        i += 1;
    }
    t[b' ' as usize] = 2;
    t[b'\t' as usize] = 2;
    t[b'\n' as usize] = 2;
    t[b'\r' as usize] = 2;
    t[0x0c] = 2;
    t
};

const DOTS_8: u64 = u64::from_ne_bytes([b'.'; 8]);

#[inline]
fn is_8_digits(word: u64) -> bool {
    (word & 0xf0f0_f0f0_f0f0_f0f0) == 0x3030_3030_3030_3030
        && (word.wrapping_add(0x4646_4646_4646_4646) & 0x8080_8080_8080_8080) == 0
}

#[inline]
fn validate_wave_bytes(
    bytes: &[u8],
    full: &str,
    wave_at: usize,
    quoted: bool,
) -> Result<bool, Error> {
    let mut spaced = false;
    let mut i = 0;
    let len = bytes.len();
    while i + 8 <= len {
        let word = u64::from_ne_bytes([
            bytes[i],
            bytes[i + 1],
            bytes[i + 2],
            bytes[i + 3],
            bytes[i + 4],
            bytes[i + 5],
            bytes[i + 6],
            bytes[i + 7],
        ]);
        if word == DOTS_8 || is_8_digits(word) {
            i += 8;
            continue;
        }
        let end = i + 8;
        while i < end {
            let cls = WAVE_CLASS[bytes[i] as usize];
            if cls == 1 {
                i += 1;
            } else if cls == 2 {
                spaced = true;
                i += 1;
            } else {
                return Err(wave_sym_err(full, i, wave_at, quoted));
            }
        }
    }
    while i < len {
        let cls = WAVE_CLASS[bytes[i] as usize];
        if cls == 1 {
            i += 1;
        } else if cls == 2 {
            spaced = true;
            i += 1;
        } else {
            return Err(wave_sym_err(full, i, wave_at, quoted));
        }
    }
    Ok(spaced)
}

#[cold]
fn wave_sym_err(full: &str, i: usize, wave_at: usize, quoted: bool) -> Error {
    let c = full[i..].chars().next().unwrap();
    let offset = if quoted { wave_at } else { wave_at + i };
    err(
        offset,
        &format!("unknown wave symbol {c:?}; expected {WAVE_SYMBOLS}"),
    )
}

pub(crate) fn first_code_line(source: &str) -> Option<&str> {
    let mut offset = 0;
    for raw in source.split_inclusive('\n') {
        let at = offset;
        offset += raw.len();
        let trimmed = raw.trim_start();
        if trimmed.is_empty() || trimmed.starts_with('#') {
            continue;
        }
        // Only diagram headers (@gtl, @hls, @asm) start with '@'. Avoid scanning
        // a huge wave line just to confirm it does not begin with '@'.
        if !trimmed.starts_with('@') {
            return Some(trimmed);
        }
        let (code, _) = split_comment(raw, at).ok()?;
        let line = code.trim();
        if !line.is_empty() {
            return Some(line);
        }
    }
    None
}

// All separators/comments are recognized outside quoted strings only.
pub(crate) fn split_comment(s: &str, at: usize) -> Result<(&str, Option<String>), Error> {
    let bytes = s.as_bytes();
    let len = bytes.len();
    let mut i = 0;
    let mut found = None;
    while i + 8 <= len {
        let word = u64::from_ne_bytes([
            bytes[i],
            bytes[i + 1],
            bytes[i + 2],
            bytes[i + 3],
            bytes[i + 4],
            bytes[i + 5],
            bytes[i + 6],
            bytes[i + 7],
        ]);
        if word == DOTS_8 || is_8_digits(word) {
            i += 8;
            continue;
        }
        let end = i + 8;
        while i < end {
            let b = bytes[i];
            if b == b'#' {
                found = Some(i);
                i = len;
                break;
            }
            if b == b'\'' || b == b'"' {
                found = scan_comment_quoted(bytes, i, at)?;
                i = len;
                break;
            }
            i += 1;
        }
    }
    while i < len {
        let b = bytes[i];
        if b == b'#' {
            found = Some(i);
            break;
        }
        if b == b'\'' || b == b'"' {
            found = scan_comment_quoted(bytes, i, at)?;
            break;
        }
        i += 1;
    }
    let Some(index) = found else {
        return Ok((s, None));
    };
    let body = s[index + 1..]
        .trim_end_matches(['\n', '\r'])
        .trim()
        .to_string();
    Ok((&s[..index], Some(body)))
}

#[cold]
fn scan_comment_quoted(bytes: &[u8], start: usize, at: usize) -> Result<Option<usize>, Error> {
    let len = bytes.len();
    let mut quote = bytes[start];
    let mut escaped = false;
    let mut i = start + 1;
    while i < len {
        let c = bytes[i];
        if escaped {
            escaped = false;
        } else if quote != 0 {
            if c == b'\\' {
                escaped = true;
            } else if c == quote {
                quote = 0;
            }
        } else if c == b'#' {
            return Ok(Some(i));
        } else if c == b'\'' || c == b'"' {
            quote = c;
        }
        i += 1;
    }
    if quote != 0 {
        return Err(err(
            at + len.saturating_sub(1),
            "unterminated quoted string",
        ));
    }
    Ok(None)
}

#[inline]
fn find_outside_colon(s: &str) -> Option<usize> {
    let bytes = s.as_bytes();
    let mut brackets = 0_u32;
    let mut quote = 0_u8;
    let mut escaped = false;
    for (i, &b) in bytes.iter().enumerate() {
        if escaped {
            escaped = false;
            continue;
        }
        if quote != 0 {
            if b == b'\\' {
                escaped = true;
            } else if b == quote {
                quote = 0;
            }
        } else if b == b':' && brackets == 0 {
            return Some(i);
        } else if b == b'\'' || b == b'"' {
            quote = b;
        } else if b == b'[' {
            brackets = brackets.saturating_add(1);
        } else if b == b']' {
            brackets = brackets.saturating_sub(1);
        }
    }
    None
}

#[inline]
fn find_outside_semi(s: &str) -> Option<usize> {
    let bytes = s.as_bytes();
    let len = bytes.len();
    let mut quote = 0_u8;
    let mut escaped = false;
    let mut i = 0;
    while i < len {
        if quote == 0 && i + 8 <= len {
            let word = u64::from_ne_bytes([
                bytes[i],
                bytes[i + 1],
                bytes[i + 2],
                bytes[i + 3],
                bytes[i + 4],
                bytes[i + 5],
                bytes[i + 6],
                bytes[i + 7],
            ]);
            if word == DOTS_8 || is_8_digits(word) {
                i += 8;
                continue;
            }
        }
        let b = bytes[i];
        if escaped {
            escaped = false;
        } else if quote != 0 {
            if b == b'\\' {
                escaped = true;
            } else if b == quote {
                quote = 0;
            }
        } else if b == b';' {
            return Some(i);
        } else if b == b'\'' || b == b'"' {
            quote = b;
        }
        i += 1;
    }
    None
}

#[inline]
fn find_outside_arrow_or_semi(s: &str) -> (Option<usize>, Option<usize>) {
    let bytes = s.as_bytes();
    let len = bytes.len();
    let mut quote = 0_u8;
    let mut escaped = false;
    let mut arrow = None;
    let mut i = 0;
    while i < len {
        if quote == 0 && i + 8 <= len {
            let word = u64::from_ne_bytes([
                bytes[i],
                bytes[i + 1],
                bytes[i + 2],
                bytes[i + 3],
                bytes[i + 4],
                bytes[i + 5],
                bytes[i + 6],
                bytes[i + 7],
            ]);
            if word == DOTS_8 || is_8_digits(word) {
                i += 8;
                continue;
            }
        }
        let b = bytes[i];
        if escaped {
            escaped = false;
        } else if quote != 0 {
            if b == b'\\' {
                escaped = true;
            } else if b == quote {
                quote = 0;
            }
        } else if b == b';' {
            return (arrow, Some(i));
        } else if arrow.is_none() && b == b'=' && i + 1 < len && bytes[i + 1] == b'>' {
            arrow = Some(i);
            i += 1;
        } else if b == b'\'' || b == b'"' {
            quote = b;
        }
        i += 1;
    }
    (arrow, None)
}

fn split_outside_semi(s: &str) -> impl Iterator<Item = &str> {
    let mut rest = Some(s);
    std::iter::from_fn(move || {
        let current = rest?;
        if let Some(i) = find_outside_semi(current) {
            rest = Some(&current[i + 1..]);
            Some(&current[..i])
        } else {
            rest = None;
            Some(current)
        }
    })
}
pub(crate) fn text(s: &str, at: usize) -> Result<String, Error> {
    if s.starts_with(['\'', '"']) {
        let parts = tokens(s, at)?;
        if parts.len() != 1 {
            return Err(err(at, "expected one quoted string"));
        }
        Ok(parts.into_iter().next().unwrap().into_owned())
    } else {
        Ok(s.to_string())
    }
}
/// Unquoted tokens are borrowed; quoted tokens are owned, even without escapes.
/// HLS and GTL use this distinction to keep quoted integers as names.
pub(crate) fn tokens(s: &str, at: usize) -> Result<Vec<Cow<'_, str>>, Error> {
    let mut result = Vec::new();
    let bytes = s.as_bytes();
    let len = bytes.len();
    let mut i = 0;
    while i < len {
        let b = bytes[i];
        if b < 0x80 {
            if b.is_ascii_whitespace() {
                i += 1;
                continue;
            }
            if b != b'\'' && b != b'"' {
                let start = i;
                i += 1;
                while i < len {
                    let nb = bytes[i];
                    if nb < 0x80 {
                        if nb.is_ascii_whitespace() {
                            break;
                        }
                        i += 1;
                    } else {
                        let c = s[i..].chars().next().unwrap();
                        if c.is_whitespace() {
                            break;
                        }
                        i += c.len_utf8();
                    }
                }
                result.push(Cow::Borrowed(&s[start..i]));
                continue;
            }
        } else {
            let c = s[i..].chars().next().unwrap();
            if c.is_whitespace() {
                i += c.len_utf8();
                continue;
            }
            let start = i;
            i += c.len_utf8();
            while i < len {
                let nb = bytes[i];
                if nb < 0x80 {
                    if nb.is_ascii_whitespace() {
                        break;
                    }
                    i += 1;
                } else {
                    let nc = s[i..].chars().next().unwrap();
                    if nc.is_whitespace() {
                        break;
                    }
                    i += nc.len_utf8();
                }
            }
            result.push(Cow::Borrowed(&s[start..i]));
            continue;
        }
        let quote = b;
        i += 1;
        let mut value = String::new();
        let mut closed = false;
        let mut seg_start = i;
        while i < len {
            let c = bytes[i];
            if c == quote {
                if seg_start < i {
                    value.push_str(&s[seg_start..i]);
                }
                i += 1;
                closed = true;
                break;
            }
            if c == b'\\' {
                if seg_start < i {
                    value.push_str(&s[seg_start..i]);
                }
                i += 1;
                let escaped = s[i..]
                    .chars()
                    .next()
                    .ok_or_else(|| err(at + i, "unfinished escape"))?;
                i += escaped.len_utf8();
                value.push(match escaped {
                    'u' => unicode_escape(s, &mut i, at)?,
                    'n' => '\n',
                    'r' => '\r',
                    't' => '\t',
                    '\\' => '\\',
                    '\'' => '\'',
                    '"' => '"',
                    _ => {
                        return Err(err(
                            at + i,
                            "unsupported escape; use n, r, t, a quote, or a backslash",
                        ))
                    }
                });
                seg_start = i;
            } else {
                i += 1;
            }
        }
        if !closed {
            return Err(err(at + i, "unterminated quoted string"));
        }
        if i < len {
            let next = bytes[i];
            let is_ws = if next < 0x80 {
                next.is_ascii_whitespace()
            } else {
                s[i..].chars().next().unwrap().is_whitespace()
            };
            if !is_ws {
                return Err(err(at + i, "quoted labels must be separated by whitespace"));
            }
        }
        result.push(Cow::Owned(value));
    }
    Ok(result)
}

fn unicode_escape(s: &str, i: &mut usize, at: usize) -> Result<char, Error> {
    fn hex(s: &str, i: &mut usize, at: usize) -> Result<u32, Error> {
        let digits = s
            .as_bytes()
            .get(*i..*i + 4)
            .filter(|digits| digits.iter().all(u8::is_ascii_hexdigit))
            .ok_or_else(|| err(at + *i, "Unicode escapes need four hex digits"))?;
        let value = u32::from_str_radix(std::str::from_utf8(digits).unwrap(), 16).unwrap();
        *i += 4;
        Ok(value)
    }
    let mut code = hex(s, i, at)?;
    if (0xd800..=0xdbff).contains(&code) {
        if !s[*i..].starts_with("\\u") {
            return Err(err(at + *i, "high surrogate needs a low surrogate"));
        }
        *i += 2;
        let low = hex(s, i, at)?;
        if !(0xdc00..=0xdfff).contains(&low) {
            return Err(err(at + *i, "invalid low surrogate"));
        }
        code = 0x10000 + ((code - 0xd800) << 10) + low - 0xdc00;
    }
    char::from_u32(code).ok_or_else(|| err(at + *i, "invalid Unicode scalar"))
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn native_lanes_options_groups_and_comments() {
        let d = parse("# protocol\n@title Transfer\n@tick 0\n@scale 2\n@group Master\n  clk: P... ; period=2\n  data [7:0]: x3.4 => head \"hello #world; =>\" ; phase=.25 ; node=..a.\n@end\n---\n@edge a->b delay\n").unwrap();
        assert_eq!(d.lanes.len(), 3);
        assert_eq!(d.lanes[1].name, "data [7:0]");
        assert_eq!(d.lanes[1].data, ["head", "hello #world; =>"]);
        assert_eq!(d.lanes[1].phase, 0.25);
        assert_eq!(d.groups[0].height, 2);
    }
    #[test]
    fn quotes_paths_and_tick_labels() {
        let d = parse("@tick \"0\" \"1\" \"two words\"\n\"时钟: 🌊\": 0. 1.\nanalog: path M0,0 C1,0 1,1 2,1\n").unwrap();
        assert!(matches!(&d.head.tick, Tick::Labels(v) if v.len()==3));
        assert!(matches!(&d.lanes[0].body, Body::Wave(w) if w == "0.1."));
        assert!(matches!(&d.lanes[1].body, Body::Path(d) if d.ends_with("2,1")));
    }
    #[test]
    fn helpful_errors_and_bounded_nesting() {
        for input in [
            "",
            "clk p...",
            "clk: abc",
            "@end\nclk:p",
            "@group Missing\nclk:p",
            "@nope x\nclk:p",
            "clk:p;period=0",
            "clk:p;phase=NaN",
            "clk:p;phase=1;phase=2",
            "clk:p;typo=2",
            "@scale 1.5\nclk:p",
            "@bounds 2 1\nclk:p",
            "data: 2 => \"oops",
            "data: 2 => \"a\"b",
        ] {
            assert!(parse(input).is_err(), "{input}");
        }
        let source = "clk: p?\n";
        let error = parse(source).unwrap_err();
        assert_eq!(error.offset, source.find('?').unwrap(), "{}", error.message);
        let source = "clk: p...\ndata: x.?.\n";
        let error = parse(source).unwrap_err();
        assert_eq!(error.offset, source.find('?').unwrap(), "{}", error.message);
        assert!(parse(&format!(
            "{}clk:p\n{}",
            "@group nested\n".repeat(65),
            "@end\n".repeat(65)
        ))
        .is_err());
        let source = "clk: p ; period=0\n";
        let error = parse(source).unwrap_err();
        assert_eq!(error.offset, source.find('0').unwrap(), "{}", error.message);
        let source = "clk: p ; typo=2\n";
        let error = parse(source).unwrap_err();
        assert_eq!(
            error.offset,
            source.find("typo").unwrap(),
            "{}",
            error.message
        );
        let source = "clk: p?\n";
        let error = parse(source).unwrap_err();
        assert!(
            error
                .message
                .contains("expected p n P N h l H L 0 1 x d u z = 2-9 . | < >"),
            "{}",
            error.message
        );
    }

    #[test]
    fn comments_round_trip_and_edges_must_land() {
        let marked = "@wvf\nclk: p...\n";
        let plain = "clk: p...\n";
        assert_eq!(
            crate::render(marked).unwrap(),
            crate::render(plain).unwrap()
        );
        let canonical = crate::to_tgw(plain).unwrap();
        assert!(canonical.starts_with("@wvf\n"), "{canonical}");
        assert_eq!(crate::to_tgw(marked).unwrap(), canonical);
        let extra = crate::render("@wvf extra\n").unwrap_err();
        assert!(
            extra.message.contains("takes no arguments"),
            "{}",
            extra.message
        );
        let duplicate = crate::render("@wvf\n@wvf\n").unwrap_err();
        assert!(
            duplicate.message.contains("duplicate @wvf"),
            "{}",
            duplicate.message
        );

        let source = "# protocol\n@title Transfer\nclk: p... # clock\n# done\n";
        let converted = crate::to_tgw(source).unwrap();
        assert!(converted.contains("# protocol"), "{converted}");
        assert!(converted.contains("# clock"), "{converted}");
        assert!(converted.contains("# done"), "{converted}");
        assert_eq!(
            crate::render(source).unwrap(),
            crate::render(&converted).unwrap()
        );

        let missing = crate::render("clk: p ; node=.a.\n@edge a~>z\n").unwrap_err();
        assert!(missing.message.contains("z"), "{}", missing.message);
        assert!(
            missing.message.contains("nodes are a"),
            "{}",
            missing.message
        );
        let unknown = crate::render("clk: p ; node=.a.b\n@edge a-bad-b\n").unwrap_err();
        assert!(unknown.message.contains("a-bad-b"), "{}", unknown.message);
        assert!(
            unknown.message.contains("expected a name"),
            "{}",
            unknown.message
        );

        let named = "clk: p..... ; node=..[setup]..[hold]\nrequest: 0.1..0 ; node=.[req]....\n@edge setup~>hold \"tSU\"\n@edge req->setup\n";
        let svg = crate::render(named).unwrap();
        assert!(svg.contains(">setup<"), "{svg}");
        assert!(svg.contains(">hold<"), "{svg}");
        assert!(svg.contains(">tSU<"), "{svg}");
        assert!(svg.contains(">req<"), "{svg}");
        assert!(svg.contains("width=\"340\""), "{svg}");
        let again = crate::to_tgw(named).unwrap();
        assert!(again.contains("[setup]"), "{again}");
        assert!(again.contains("tSU"), "{again}");
        assert_eq!(crate::render(&again).unwrap(), svg);

        let hint = crate::render("// AXI read\nclk: p\n").unwrap_err();
        assert!(
            hint.message.contains("a .tgw comment starts with #"),
            "{}",
            hint.message
        );
        let open = crate::render("clk: p ; node=.[setup\n").unwrap_err();
        assert!(open.message.contains("unclosed"), "{}", open.message);
    }
}

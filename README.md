# The Great Wave

`tgw` turns a text file into a compact SVG. The CLI and embeddable Go library use only the Go standard library. The optional [local MCP server](#mcp-for-agents) returns the picture and a report of what the diagram describes in one call. All three use the same `.tgw` language and renderer.

| First directive | Picture | SVG root class | Example |
| --- | --- | --- | --- |
| `@wvf` | Timing diagram | `class="tgw"` | `examples/transfer.tgw` |
| `@asm` | Algorithmic state machine chart | `class="tgw asm"` | `examples/asm.tgw` |
| `@hls` | High-level synthesis schedule | `class="tgw hls"` | `examples/hls.tgw` |
| `@gtl` | Gate-level netlist | `class="tgw gtl"` | `examples/gtl.tgw` |

Use timing diagrams to explain signal relationships, ASM charts to describe controller behavior, HLS schedules to show when arithmetic runs, and gate netlists to show combinational connections. The input is UTF-8 text and the output is SVG: keep the source in version control, review changes as text, and embed the rendered picture in documentation. tgw draws the description you supply; it does not simulate a circuit, choose an HLS schedule, or synthesize RTL.

## Contents

- [Download and run](#download-and-run)
- [Quick start](#quick-start)
- [MCP for agents](#mcp-for-agents) and [checking a diagram](#checking-a-diagram)
- [Input format](#input-format) and [writing a file](#writing-a-file)
- [Render](#render), [command-line reference](#command-line-reference), and [convert](#convert)
- Language reference: [timing diagrams](#timing-diagrams), [ASM charts](#asm-charts), [HLS schedules](#hls-schedules), and [gate netlists](#gate-netlists)
- [Example cookbook](#example-cookbook)
- [Picture](#picture), [performance](#performance), and [library integration](#library)
- [Builds](#builds), [platforms](#platforms), and [troubleshooting](#troubleshooting)
- [Checks](#checks) and [license](#license)

## Download and run

Download the matching archive from [GitHub Releases](https://github.com/eaSyMaxSU/TheGreatWave/releases/latest). Each v1.1.0 archive contains standalone `tgw` and `tgw-mcp` executables, examples, this README and licenses. Extract the archive and put the executables you need on `PATH`. Neither needs a Go toolchain, GUI libraries or a source checkout.

| Platform | Archive | Minimum requirements |
| --- | --- | --- |
| Linux x86_64 | `tgw-v1.1.0-linux-amd64.tar.gz` | Linux kernel 3.2+, x86-64 (`GOAMD64=v1`), static binary |
| Linux ARM64 / Raspberry Pi (64-bit) | `tgw-v1.1.0-linux-arm64.tar.gz` | Linux kernel 3.2+, ARMv8.0-A (`GOARM64=v8.0`), static binary (Pi 3/4/5/Zero 2 W 64-bit) |
| Linux ARMv7 / Raspberry Pi (32-bit) | `tgw-v1.1.0-linux-armv7.tar.gz` | Linux kernel 3.2+, ARMv7 hard-float (`GOARM=7`), static binary (Pi 2/3/4/Zero 2 W 32-bit) |
| Windows x86_64 | `tgw-v1.1.0-windows-amd64.zip` | Windows 10 / Server 2016+, x86-64 (`GOAMD64=v1`) |
| Windows ARM64 | `tgw-v1.1.0-windows-arm64.zip` | Windows 10 / 11 ARM64 (`GOARM64=v8.0`) |
| macOS Intel (x86_64) | `tgw-v1.1.0-darwin-amd64.tar.gz` | macOS 12 Monterey+, x86-64 (`GOAMD64=v1`) |
| macOS Apple Silicon (ARM64) | `tgw-v1.1.0-darwin-arm64.tar.gz` | macOS 12 Monterey+, ARM64 (`GOARM64=v8.0`) |

Or install directly with Go (Go 1.27.4 or newer, zero external module dependencies):

```sh
CGO_ENABLED=0 go install github.com/eaSyMaxSU/TheGreatWave/cmd/tgw@v1.1.0
```

From an extracted release directory, on macOS, Linux, or Raspberry Pi:

```sh
./tgw examples/transfer.tgw -o transfer.svg
./tgw examples/asm.tgw -o asm.svg
./tgw examples/hls.tgw -o hls.svg
./tgw examples/gtl.tgw -o gtl.svg
./tgw examples/transfer.tgw --convert
```

On Windows PowerShell, replace `./tgw` with `.\tgw.exe`. The executable does not need the bundled examples or documentation beside it.

Releases include `SHA256SUMS` covering all seven archives. Verify with `sha256sum -c SHA256SUMS --ignore-missing` on Linux, `shasum -a 256 ARCHIVE` on macOS, or `Get-FileHash ARCHIVE -Algorithm SHA256` on Windows (compare the result with `SHA256SUMS`). Downloads are **unsigned**, and the macOS binaries are not notarized. macOS may require approval in System Settings → Privacy & Security after the first launch. If a trusted, checksum-verified download remains quarantined, remove quarantine only from that executable with `xattr -d com.apple.quarantine ./tgw`. Windows may show SmartScreen; approve only the verified file, without disabling system-wide protection.

## Quick start

After installing the executable on `PATH`, save this as `handshake.tgw`:

```text
@wvf
@title Request and acknowledge
@tick 0

clk:   P.......
req:   01...0..
ack:   0..1..0.
data:  x.3...x. => "valid data"
```

Render it, then open `handshake.svg` in a browser or image viewer:

```sh
tgw handshake.tgw -o handshake.svg
```

To build from source on desktop or directly on a Raspberry Pi (pure Go, zero external dependencies, no Rust or C compiler needed):

```sh
git clone https://github.com/eaSyMaxSU/TheGreatWave.git
cd TheGreatWave
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o tgw ./cmd/tgw
./tgw examples/transfer.tgw -o transfer.svg
```

Install [Go](https://go.dev/dl/) 1.27.4 or newer first (see `go.mod`). Commands below assume `tgw` is on `PATH`; use `./tgw` or `.\tgw.exe` as appropriate for your installation.

## MCP for agents

Point your MCP client at `tgw-mcp` from the archive, using an absolute executable path if the client cannot find it on `PATH`. To install from a checkout, run `CGO_ENABLED=0 go -C mcp install ./cmd/tgw-mcp` at the repository root. Only this separate module uses the [official Go SDK](https://github.com/modelcontextprotocol/go-sdk).

```json
{"mcpServers":{"tgw":{"command":"tgw-mcp"}}}
```

The client starts a local process and communicates over stdio. There is no HTTP listener, file access tool or network dependency. `tools/list` publishes the input and output schemas. Pass the complete diagram in `source`, the only required field. Unknown options are rejected.

| Tool | CLI equivalent | Result |
| --- | --- | --- |
| `tgw_render` | `tgw -` | Report plus SVG. Optional `theme`: `light` (default) or `dark`. Optional `delivery`: `link` (default) or `inline`. |
| `tgw_check` | `tgw --check --json` | Full render validation and report, without saving a picture. |
| `tgw_format` | `tgw --convert` | Canonical `.tgw` in `source` and text, preserving comments. Only checks parsing. |

For “select `a` when `sel=0`, otherwise `b`”, call `tgw_render` directly:

```json
{"source":"@gtl\nmux sel a b -> y\n"}
```

Check `structuredContent.facts.gates[0]` for `select: sel`, `data0: a`, `data1: b` and `output: y`. Swapping the data inputs produces another valid picture of the same size. The report exposes that difference, but only the caller knows which circuit was intended.

For a link, pass `structuredContent.uri` (also in the `resource_link` block) to `resources/read` on the **same server process**. Decode `contents[0].blob` from base64 as `image/svg+xml`. Keep large images out of model context by sending them straight to the viewer. A link expires after five minutes or earlier if evicted. Render again if unavailable. Tools-only clients can request `"delivery":"inline"` and read the complete SVG from the last text block.

The server allows two concurrent operations, 1 MiB per incoming JSON-RPC line, 128 KiB of source and 32,768 work units (one per non-dot byte plus 32 per newline). A long clock hold is cheap. SVG is limited to 4 MiB, inline SVG to 32 KiB and formatted text to 64 KiB. Oversized results fail rather than return partial diagrams. At most 32 SVGs totaling 16 MiB are retained in memory. Use the CLI for larger jobs.

### Checking a diagram

`tgw --check` prints dimensions, compact light SVG size and readability warnings. `--check --json` writes the same versioned report as MCP to stdout, including facts. Checks run the writer because some errors, such as a reference to a missing node, only occur during emission. A successful `tgw_render` already includes this check.

```sh
tgw --check --json examples/gtl.tgw
tgw --theme dark examples/transfer.tgw -o transfer-dark.svg
```

Report version 1 contains `kind`, pixel `width` and `height`, SVG `bytes` (excluding any CLI newline), `facts` and optional `warnings`. Ignore unfamiliar optional fields. Look for `facts.omitted` before inferring that something is absent: summaries allow 32 records and a 4 KiB text budget. The source remains authoritative.

| Kind | What to compare with the request |
| --- | --- |
| `wvf` | `window` in cycles (end exclusive), lane symbols, period, phase, bus data, node masks and named edges. The lane facts describe the source even when the SVG is cropped. |
| `asm` | State outputs and each exit's ordered tests, conditional outputs and target. An unconditional exit has no tests. |
| `hls` | Left and right operands, start, latency and first readable cycle (`start + latency`). |
| `gtl` | Gate outputs, ordered inputs or named mux pins, and which outputs have no readers (`liveOut`). Operand tokens retain quoting to distinguish names from constants. |

Bus labels below 80% of their estimated natural width trigger a warning. For `bus: x34 => address payload`, `@scale 2` fits both labels. The report suggests the smallest fitting wider scale up to 2400 px when it can preserve the time grid. For cropped, shifted or very wide traces, keep the original and add a labeled detail view. Reports never rewrite the source.

On diagram errors the CLI exits 1 and `--check --json` writes `{ "version": 1, "error": ... }` to stdout. MCP returns the same diagnostic envelope with `isError: true` and a short text explanation. Use the stable `code`, not the wording. `byte` is zero-based; `line` and Unicode `column` start at 1. For example, `node=.a..` with `@edge a->b setup` yields `wave.undefined_node`. Change the mask to `.a.b` only if `b` belongs at cycle 3.

These are four **separate** source inputs, also shown by `tgw --help` and MCP initialization:

```text
@wvf
clk: p... ; node=.a.b
ack: 0.1.
@edge a->b setup

@asm
idle:
  ? start
    0 idle
    1 (req=1) run
run:
  > idle

@hls
0:
  * a b -> p !2
2:
  + p c -> y

@gtl
mux sel a b -> y
```

## Input format

The first non-comment directive chooses the picture. `#` is a comment. `//` is not. A file is one picture: do not mix `@wvf`, `@asm`, `@hls`, and `@gtl`. The text describes the picture. It does not store coordinates, wire routes, or operator counts. A timing diagram that omits `@wvf` still renders, and `--convert` writes `@wvf` at the top.

```text
@wvf
@title Bus transfer
@tick 0

clk:         P.....|...
data [7:0]:  x.345x|=.x => head body tail "read data"
request:     0.1..0|1.0
---
acknowledge: 1.....|01.
```

![Bus transfer](examples/transfer.svg)

## Writing a file

1. Pick the row in the table above. Put `@wvf`, `@asm`, `@hls`, or `@gtl` on the first non-comment line, alone.
2. Copy the matching example, then replace the names. `@title` and `@footer` work in all four.
3. Check it: `tgw FILE` prints SVG, and `tgw FILE --convert` prints the canonical text. A bad file exits with `path:line:col: message` and a byte offset inside the message from the library.
4. Leave layout to the renderer. Indentation matters only inside `@asm` and `@hls`. A gate netlist ignores indent.

Quotes are the same in all four. A token that contains a space, `#`, a quote, or a backslash is written `"like this"`. Escapes are `\n`, `\r`, `\t`, `\\`, `\"`, `\'`, and `\uXXXX`. Unicode can also be written directly.

## Render

```sh
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o tgw ./cmd/tgw
./tgw examples/transfer.tgw -o transfer.svg
./tgw examples/asm.tgw -o asm.svg
./tgw examples/hls.tgw -o hls.svg
./tgw examples/gtl.tgw -o gtl.svg
./tgw < examples/transfer.tgw > transfer.svg
```

`-i` selects the input. `-o` selects the output. Omit the input, or pass `-`, to read stdin. Omit `-o`, or pass `-`, to write stdout. `--indent 2` pretty-prints the SVG. `tgw --help` lists every flag.

A render refuses to replace the diagram with the SVG. The same path, a symlink, and a hard link are all the same file. On Windows, a different case of the name is the same file too.

### Command-line reference

| Argument or option | Meaning |
| --- | --- |
| `INPUT` | One `.tgw` input file; omit it or use `-` for stdin. |
| `-i PATH`, `--input PATH` | Alternative to positional `INPUT`; do not supply both. |
| `-o PATH`, `--output PATH` | Write to a file; omit it or use `-` for stdout. |
| `--convert` | Write canonical `.tgw` text instead of SVG. |
| `--check` | Validate through SVG emission and report to stdout. Incompatible with `--convert`, `--output`, `--theme` and `--indent`. |
| `--json` | With `--check`, return a versioned report or diagram error as JSON. |
| `--theme NAME` | Render with `light` (default) or `dark`. Only for SVG output. |
| `-t N`, `--indent N` | SVG indentation in spaces, from 0 to 255; 0 is compact. |
| `-h`, `--help` | Print usage and language summary. |
| `-v`, `--version` | Print the package version. |
| `--` | End option parsing, for example `tgw -- -diagram.tgw`. |

Options with values also accept `--input=diagram.tgw`, `--output=diagram.svg`, and `--indent=2`. Quote paths containing spaces. Output directories must already exist. Success exits 0. Errors exit 1 and write to stderr, except for diagram errors with `--check --json`. Option and I/O errors always go to stderr.

```sh
# Explicit input and formatted SVG output.
tgw --input examples/asm.tgw --output asm.svg --indent 2

# A small diagram supplied through a Unix shell pipeline.
printf '@wvf\nclk: p...\nready: 01..\n' | tgw - -o ready.svg

# Render all bundled .tgw examples into a separate directory (POSIX shell).
mkdir -p rendered
for source in examples/*.tgw; do
  name="${source##*/}"
  tgw "$source" -o "rendered/${name%.tgw}.svg" || exit 1
done
```

## Convert

```sh
./tgw examples/transfer.tgw --convert
./tgw examples/asm.tgw --convert
./tgw examples/hls.tgw --convert
./tgw examples/gtl.tgw --convert
```

`--convert` reprints a timing diagram starting with `@wvf` and aligned columns, an ASM chart at a 2-space indent, an HLS schedule with every cycle header filled in, and a gate netlist as `@gtl` followed by one gate per line. Supported data is kept. A `#` comment stays with the construct it precedes, including an end-of-line note.

To review a formatted version without modifying the original:

```sh
tgw handshake.tgw --convert -o handshake.formatted.tgw
diff -u handshake.tgw handshake.formatted.tgw
tgw handshake.formatted.tgw -o handshake.formatted.svg
```

Conversion is formatting, not translation between diagram types or import from WaveDrom JSON. Do not use `tgw handshake.tgw --convert > handshake.tgw`: the shell truncates the input before tgw can read it. Write to a separate file, review it, and then replace the source if desired.

## Timing diagrams

A file whose first directive is `@wvf` is a timing diagram. `@wvf` takes no arguments. One signal per line, `name: wave`. Names may contain spaces and ranges, as in `data [7:0]`. A blank line is ignored. `---` inserts an empty lane. Indentation does not matter. Do not start the file with `@asm`, `@hls`, or `@gtl`.

Labels come after `=>`, separated by spaces. Quote a label that contains a space, `#`, `;`, a quote, or `=>`.

```text
@wvf
@group Master
  clk:     p....... ; period=2
  address: x3.x4..x => 0x10 0x20 ; phase=0.25
  @group Control
    write: 01.0.... ; node=.a.b....
    read:  0...1..0
  @end
@end

@edge a<->b write pulse
```

A node is one letter in the mask: `.` skips a cycle, and `[setup]` names that one cycle with a word. An uppercase letter is drawn without a label. `@edge setup~>hold "tSU"` connects two names. A missing name or an unknown connector is an error, and the message lists the nodes or the connectors.

`@group Name` and `@end` nest, up to 64 deep. `@group` with no name draws an unlabeled bracket. `@end` closes the nearest group. It is not used in an ASM chart, an HLS schedule, or a gate netlist.

| Option | Effect |
| --- | --- |
| `period=2` | Make each symbol that many cycles long. Must be positive. |
| `phase=0.25` | Shift the signal earlier by a quarter cycle. Negative values start it later. |
| `node=.a.B.[setup].` | Name positions on the wave. One letter is one cycle. `[setup]` is one cycle with a word. `.` skips a cycle. An uppercase letter has no label. |
| `over=1..0` | A colored bar above the lane. `1`–`9` choose the color, `.` continues, `0` ends. |
| `under=2..0` | The same bar below the lane. |

The wave symbols are `p n P N h l H L 0 1 x d u z = 2-9`.

| Symbols | Meaning |
| --- | --- |
| `p` `n` | Clock, rising or falling. |
| `P` `N` | The same clocks, with an arrow on the edge. |
| `h` `l` `H` `L` `0` `1` | High and low levels. Consecutive `0`s or consecutive `1`s stay flat. `H` and `L` carry an arrow. |
| `x` | Unknown. |
| `d` `u` | Weak low and weak high, drawn dashed. |
| `z` | High impedance, a line at mid level. |
| `=` `2`–`9` | A data bus. The digit selects the color. |
| `.` | Repeat the previous symbol. |
| `\|` | A gap in the trace. |
| `<...>` | Draw the enclosed symbols at half duration. |

Spaces inside a wave are ignored. A clock is at least two half-cycles. A level is at least one. A fractional period still lands on that half-cycle grid, and nodes, bars, and edges follow it.

| Directive | Example |
| --- | --- |
| Title and footer | `@title Bus transfer`, `@footer Figure 1` |
| Tick on each cycle | `@tick 0` |
| Tick between cycles | `@tock 0` |
| Start and step | `@tick 0 0.5` |
| Named ticks | `@tick "idle" "request" "reply"` |
| Footer ticks | `@foot-tick 0`, `@foot-tock 9` |
| Keep every Nth label | `@every 2`, `@foot-every 2` |
| Cycle width | `@scale 2`, an integer from 1 to 100 |
| Drawn range | `@bounds 2 6`, end exclusive |
| Grid | `@grid on`, `@grid off` |
| Edge label size | `@arc-font 12` |
| Gaps along the whole diagram | `@gaps . . 1 . \|` |
| An edge between nodes | `@edge a~>b propagation delay`, `@edge setup~>hold "tSU"` |
| A diagram with no lanes | `@empty` |

Any tick directive accepts `off`. For a numeric series, the first number is the start and the optional second is the step, which also sets the decimal places. A series with step 1 follows `@bounds`. Any other series keeps the start you wrote. Labels are thinned when they would collide, and a series stops at 10,000 labels.

An analog trace is an SVG path. X is in cycles. Y runs from 0 at the low rail to 1 at the high rail. Curves, arcs, relative commands, and exponents are accepted. `period`, `phase`, and `@scale` apply. The stroke stays one pixel wide after scaling.

```text
analog: path M0,0 L1,0 C1.5,0 1.5,1 2,1 H3 A0.5,0.5 0 0 1 4,1 L5,0
```

Register and assign diagrams are not supported.

When generating a timing diagram: start with `@wvf`, then one `name: wave` line per signal, labels only after `=>`, node names only in `node=` or `@edge`, and a `#` comment rather than `//`.

## ASM charts

A file whose first directive is `@asm` is an algorithmic state machine chart. Indentation matters only in this file. `#` comments, `@title`, and `@footer` work as they do on a timing diagram. `@end` is not used. `--convert` reprints the chart at a 2-space indent.

`examples/asm.tgw`:

```text
@asm
@title Bus handshake

idle:
  req=0
  ack=0
  ? start
    0 idle
    1 (req=1) wait

wait:
  ack=1
  ? done
    0 ? hold
      0 wait
      1 idle
    1 idle
```

![Bus handshake ASM chart](examples/asm.svg)

`name:` at column 0 opens a state. The name is a bare token, or a quoted string when it contains a space or `:`. Lines under the state, in order:

1. Moore outputs, one line each, such as `req=0`. These come before any exit. A state box holds at most 32 lines.
2. One exit. `> next` links straight to `next`. `? condition` is a decision and replaces that one exit. A state with no exit is terminal.

A decision has exits `0` and `1`, in either order, at the same indent, one step deeper than the `?` line. `0` continues down. `1` leaves to the right. Each exit is a state name or a nested `?`:

```text
? start
  0 idle
  1 (req=1) wait
```

`1 (req=1) wait` draws a conditional-output box on that exit, then links to `wait`. The parentheses are required around the condition output. A nested decision takes the place of the state name:

```text
0 ? hold
  0 wait
  1 idle
```

Blocks stack in source order. A state is a card with its name in a coloured header and its outputs below. A decision is an amber diamond with `0` and `1` beside its exits. A conditional output is a teal pill. A link into the state directly below is a straight arrow. Any other link runs in a side channel: forward on the right, back on the left. Exits from one state to the same target share one drop column and one channel, and a dot marks where they join. Wires are rounded and end in an arrowhead on the target's entry. The text does not carry coordinates, column numbers, or arrow routes.

Caps: 256 states, 32 lines in one state box, 32 nested decisions. A second exit on a state (`> a` and `> b`, or `>` plus `?`) is an error. A decision that lacks `0` or `1`, repeats one of them, or indents the two exits differently is an error. An unknown target lists the state names. A directive after the first state is an error (`directives belong before the states`).

When generating a chart: start with `@asm`, put every state name at column 0, indent outputs and the exit, indent `0` and `1` one level under `?`, and give every decision both exits. Two spaces per level is the canonical indent.

## HLS schedules

A file whose first directive is `@hls` is a high-level synthesis schedule. Time runs down. A horizontal rule is a clock edge, and the band under that rule is one cycle. Cycle `0` is the top. Operators in one band run in the same cycle. Indentation matters only in this file. `#` comments, `@title`, and `@footer` work as they do on a timing diagram. `@end` and `@asm` are not used.

`examples/hls.tgw`:

```text
@hls
@title Scaled sum of products

0:
  + a b -> s0
  + c d -> s1
  * e f -> p
1:
  * s0 s1 -> m
2:
  + m p -> t
3:
  / t n -> y !3
```

![Scaled sum of products HLS schedule](examples/hls.svg)

Cycle `0` uses two adders and one multiplier. Cycle `1` multiplies `s0` and `s1`; `p` is carried through that cycle because nothing reads it yet. Cycle `2` adds `m` and `p`. Cycle `3` starts a divider that stays busy for three cycles, so cycles 3, 4, and 5 each count one divider, and `y` is ready at the end of cycle 5. No operator reads a value written in the same cycle.

A cycle header is `N:` at column 0. Numbers start at 0, increase, and have no leading zeros. A missing number is still drawn, as an empty band whose usage is `+0 ×0 ÷0`. An operator is indented under the cycle it starts in. Canonical indent is two spaces.

| Line | Unit |
| --- | --- |
| `+ a b -> s0` | Adder. |
| `- raw pivot -> delta` | Subtractor. Draws `raw − pivot` and counts toward the same resource as addition. |
| `* e f -> p` | Multiplier. |
| `/ t n -> y` | Divider. |

The two operands are names or integer constants, including negatives (`-2`). The name after `->` is the result. `!N` keeps that unit busy for N cycles, this cycle and the next N−1, and the usage count of each of those cycles includes it. Its card spans those bands, with a dashed line at each clock edge it crosses and `N cycles` in its corner. Omit `!N` when the unit lasts one cycle. `!1` is accepted and `--convert` drops it. `--convert` writes `!N` only when N is not 1, and it prints every cycle header from 0 through the last busy cycle, including gaps and the empty tail of a multi-cycle unit.

A name that is not yet a result is a primary input (`a`, `b`, `n` in the example). A result becomes readable at cycle `start + N`. Using it earlier, or using a result as its own operand, is an error: `result "s0" is not ready until cycle K; results are ...`. Defining the same result twice is `duplicate result "s0"`. An unquoted operand that is `+`, `-`, `*`, `/`, `->`, or starts with `!` is an unknown operand, and the message lists the results defined so far.

Each band has its cycle number in the left gutter and a usage column on the right: `+a`, `×m`, and `÷d` count busy adders, multipliers, and dividers, including units started in earlier cycles. If the schedule contains subtraction, the first count is labeled `±` and includes both adds and subtracts. A nonzero count is a pill in that unit's colour; a zero is greyed out. The usage is computed. Do not write it in the file.

A card is coloured by its unit: blue for addition and subtraction, violet for multiplication, orange for division. It shows the operation glyph, the expression (`a + b`, `raw − pivot`, `s0 × s1`, `t ÷ n`), and `→` the result.

A wire runs from the producer to the operand's port: the left operand enters a third of the way across the consumer, the right operand two thirds. Each result has its own horizontal track. A value read more than one cycle later drops through a lane beside the consumer. If a multi-cycle card hides a wire, the renderer tries another column order and keeps it only if fewer wires are blocked. Cycles and operand order stay fixed. The report warns about any remaining obstruction.

A small square marks each clock edge a wire crosses: one register per cycle the value is held. A dot marks where one result branches to several readers. A result that never appears again is a live-out: an arrow under its card ends in a pill with its name.

Caps: 64 cycles, 32 operators started in one cycle, 256 operators in the file. A latency that would pass cycle 63 is an error. Cycle numbers that do not increase are an error. A cycle header that is indented is `a cycle header starts at column 0`. An operator before any cycle is `an operator belongs to a cycle`. `@hls` takes no arguments. A directive after the first cycle is `directives belong before the cycles`.

When generating a schedule: one short line per operator, both operands, a fresh result name, and `!N` only for a unit that stays busy. Order the cycle headers from 0 upward. Do not chain two operators in the same cycle. Do not store coordinates or the usage counts.

Quoted names and constants:

```text
@hls
0:
  + "go on" b -> "out put"
1:
  * s -2 -> p
```

An unquoted integer is a constant. A quoted integer is a name, so `"1"` is not the constant `1`.

## Gate netlists

A file whose first directive is `@gtl` is a gate-level netlist. Signals run left to right. Each gate is its distinctive-shape symbol (`AND`, `OR`, `XOR`, a `NOT` triangle, a `MUX` trapezoid) with its function written inside. `NOT`, `NAND`, `NOR`, and `XNOR` end in an inversion bubble. Inputs land on the left, top to bottom in source order; a mux takes its data inputs on the left, marked `0` and `1`, and its select from below. The output leaves on the right. A name that no gate writes is a primary input: a teal pill on a short stub. An integer tie-off is a grey pill. A result that no gate reads is a live-out: a red pill on the right. Every other result is named in small text on its wire. A gate slides down its column to line its input up with the gate that drives it, so a chain is one straight line. A later gate reads an earlier result through a rounded orthogonal wire with its own track in the gap between columns. A wire that skips columns runs straight across when its row is clear, and otherwise steps to the nearest free row. A dot marks where one net branches. Indentation does not change the picture. `#` comments, `@title`, and `@footer` work as they do on a timing diagram. `@end`, `@asm`, `@hls`, and `@wvf` are not used.

`examples/gtl.tgw`:

```text
@gtl
@title Select and invert

xor a b -> d
not d -> nd
mux nd a b -> y
```

![Select and invert gate netlist](examples/gtl.svg)

`xor` and `not` form a chain. `mux` takes the select first (`nd`), then the two data inputs (`a`, `b`). `y` is the live-out. `a` and `b` are primary inputs.

Each gate line is `kind inputs -> output`. The kind decides how many inputs are legal. The parser asks the kind, so the line is not fixed at two operands. The owned model stores `inputs` and `outputs` as lists. Every kind has one output today. A later kind with more ports is a new kind and a new count, not a new placer.

| Kind | Inputs | Output |
| --- | --- | --- |
| `and`, `or`, `xor` | two | one |
| `nand`, `nor`, `xnor` | two, and an inversion bubble on the output | one |
| `not` | one, and an inversion bubble on the output | one |
| `mux` | select, then two data inputs | one |

`not a -> y`. `mux s a b -> y`. `and a b -> y`. Operands are names or integer tie-offs (`0`, `1`, `-1`). A quoted integer stays a name, so `"1"` is not the constant `1`. Quotes and escapes match timing labels.

A result used before it is defined, including a loop or a gate that reads its own output, is an error, and the message lists the results defined so far. Defining the same result twice is `duplicate result "y"`. An unknown kind lists `and, or, not, nand, nor, xor, xnor, mux`. The wrong number of inputs names the count that kind takes.

`--convert` reprints `@gtl`, then the title and footer, then one gate per line in source order. Extra indent is dropped.

Caps: 256 gates, logic depth 64, and 8 inputs or 8 outputs on one gate. Depth is one forward walk: a gate's column is one past the deepest gate that drives it, and primary inputs are not gates. `@gtl` takes no arguments. A directive after the first gate is `directives belong before the gates`.

When generating a netlist: one short line per gate, the kind's inputs in port order, and a fresh result name. Do not store coordinates or wire routes.

## Example cookbook

Each example below is a complete input file. Save a block as `recipe.tgw` and run `tgw recipe.tgw -o recipe.svg`. Use `tgw recipe.tgw --convert` to inspect its canonical form. The [bundled examples](examples/) also include ready-rendered SVGs; [test fixtures](tests/fixtures/) contain more syntax and layout edge cases.

### Annotate a setup interval

Node masks attach named positions to signals. Bracketed names occupy one position, just like a single-letter name. Here `setup` is at cycle 2 on `data`, and `sample` is at cycle 3 on `clk`:

```text
@wvf
@title Data setup before sampling
@tick 0

clk:  0..1.0.. ; node=...[sample]....
data: x.3...x. => payload ; node=..[setup].....

@edge setup~>sample "tSU"
```

The edge is an annotation between the supplied positions, not a measured timing constraint or a setup-time check.

### Group lanes and highlight activity

Groups organize the name column; `over` and `under` mark intervals independently of the waveform. Close every group with `@end`.

```text
@wvf
@title Write transaction
@tick 0

@group Master
  clk:     P.......
  address: x3...x.. => 0x20
  write:   01..0... ; over=.1..0...
@end
@group Slave
  ready:   0..1.0.. ; under=...2.0..
@end
```

### Zoom into part of a trace

`@bounds 2 6` draws cycles 2 through 5, not cycle 6. `@scale` changes cycle width; it does not change the signal data. Fractional numeric ticks can express time units instead of cycle indices.

```text
@wvf
@title Detail of a transfer
@bounds 2 6
@scale 2
@tick 0 0.5
@footer Time in microseconds

clk:  P.......
data: x.3.4.x. => command reply
busy: 01...0..
```

Because the tick step is 0.5 rather than 1, the numeric series retains the explicit start value. See the timing reference for the interaction between ticks and bounds.

### Mix digital and analog lanes

SVG path coordinates use cycles horizontally and normalized low/high rail values vertically. This trace rises, holds, and falls alongside a digital enable:

```text
@wvf
@title Analog response
@tick 0

enable: 01...0..
voltage: path M0,0 L1,0 C1.5,0 1.5,1 2,1 H4 L5,0 H8
```

The path is supplied geometry, not the result of an analog simulation.

### Build a controller with a terminal state

`> state` is an unconditional transition. A state with no exit is terminal. This controller stays in `idle` until `start`, drives a conditional output on entry to `run`, then stops at `done`:

```text
@asm
@title One-shot controller

idle:
  busy=0
  ? start
    0 idle
    1 (load=1) run
run:
  busy=1
  > done
done:
  busy=0
  valid=1
```

### Schedule a multi-cycle result and an idle cycle

The multiplier starts at cycle 0 and is busy in cycles 0 and 1. Its result is readable from cycle 2; the consumer below waits until cycle 3. Omitted cycle headers still appear in the drawing and in canonical output.

```text
@hls
@title Multiply, hold, and offset

0:
  * a b -> product !2
3:
  + product -2 -> adjusted
```

Moving the addition to cycle 1 is an error, not a way to express forwarding. Operator lifetimes and value availability are checked, but scheduling is your responsibility.

### Draw a mux with an enable condition

Mux port order is **select, data 0, data 1**. This netlist combines enable signals and chooses between the two data inputs:

```text
@gtl
@title Enabled data selection

and enable valid -> select
mux select data0 data1 -> chosen
not chosen -> inverted
```

The gates must be in producer-before-consumer order. This is a combinational netlist; feedback and sequential storage are not supported gate kinds.

### Use tie-offs and quoted names

An unquoted integer is a constant; a quoted integer is a signal name. This example uses the named signal `"1"` and the constant `1` in the same gate:

```text
@gtl
@title Names versus constants

and "1" 1 -> "masked value"
xor "masked value" 0 -> result
```

Use quotes for multi-word names rather than trying to align the tokens with spaces. Alignment is cosmetic in netlists, but indentation defines structure in ASM and HLS files.

## Picture

Bus transitions cross at the same point, and a label is centered on the visible part of its value. A gap clears the trace underneath it. Each SVG has a title, a description, and paint ids that belong to that document only. There is no global stylesheet, so several diagrams can sit on one page.

A long clock is one shared pattern. A long hold is one stroke. `@bounds` drops geometry outside the window, including annotations, instead of emitting it and hiding it. `RenderInto` reuses the caller's buffer. Text is measured against a conservative sans-serif, so a label's exact width can differ slightly by platform.

ASM boxes, HLS cards, and every pill sit on a pixel grid. Text plus padding is snapped outward to 4px. A border is a filled rounded rectangle with its fill inset by 1px, so a 1px edge stays on whole pixels. HLS cycle rules are 1px filled rectangles. A wire in a chart, a schedule, or a netlist is a 2px stroke centred on whole-pixel coordinates, so each straight run covers exactly two pixel rows or columns at any whole-number scale; only its rounded corners, gate outlines, diamonds, bubbles, dots, and text are antialiased. Both palettes include a `tgw.Dark` (`scheme.Dark`) counterpart for dark-mode SVG exports. The root transform is `translate(8,8)`.

## Performance

### CLI and MCP latency

Run `GOMAXPROCS=1 python3 scripts/bench-agent.py` with both v1.1.0 binaries on `PATH` (or pass `--cli` and `--server`). The Python 3.9+ harness checks CLI/MCP report and image agreement, a one-edit repair and a reversed mux. These fixed inputs test the interface, not a model's ability to generate source. The script prints p50/p95 times, response sizes and, on Linux, peak server RSS.

On Linux amd64 with Go 1.27.4, one warm-up and 100 samples per input, these were p95 times in milliseconds. The CLI starts a process for each SVG. MCP starts once per workload. Total includes fetching and decoding the image in the client, measured per request rather than by adding percentiles.

| Workload | Fresh CLI | Warm tool | Fetch | MCP total | Tool reply bytes (median) |
| --- | ---: | ---: | ---: | ---: | ---: |
| Transfer | 1.80 | 0.90 | 0.65 | 1.58 | 710 |
| ASM | 1.91 | 1.01 | 0.68 | 1.64 | 862 |
| HLS | 1.84 | 0.87 | 0.67 | 1.61 | 925 |
| Gates | 1.76 | 0.74 | 0.54 | 1.22 | 589 |
| 1,000 bus values | 3.50 | 1.93 | 5.56 | 7.03 | 1,481 |

For the 359,042-byte bus SVG, fetching the image costs more than rendering it. Use the report alone to check a draft, `@bounds` to show a detail, or the CLI to export a large SVG directly. The historical Rust comparisons below cover the original Go release.

`tgw` v1.0.0 is written in pure Go (`CGO_ENABLED=0`, zero external dependencies, zero `unsafe`) with byte-for-byte SVG and `--convert` output identical to the Rust v0.3.0 reference (`222aeec`).

Measured on the same machine (**Intel Core Ultra 5 250K Plus, Windows amd64**), single-threaded (`GOMAXPROCS=1` for Go, release `opt-level=3`/`lto=fat`/`strip=symbols` on `rustc 1.98.0` for Rust, `go1.27.4` for Go), verifying byte-for-byte SVG and `--convert` parity outside the timed region:

- **Stripped binary size (Windows amd64):** Go v1.0.0 `2,847,744 B` (~2.72 MiB) vs. Rust v0.3.0 `872,960 B` (~852.5 KiB) — Go is **3.26× larger** due to the embedded Go runtime and GC.
- **Hot-buffer `memcpy` calibration (359,042-byte `bus_1k` SVG, 101 batches):** Go `copy(dst, src)` median **4.74 µs** (p95 5.00 µs, 0 allocs/op) vs. Rust `copy_from_slice` median **5.66 µs** (p95 7.11 µs). Because emitting 359 KB of SVG is bounded by memory bandwidth, a suite-wide 100× speedup over Rust v0.3.0 is not physically achievable; instead, Go v1.0.0 matches or outperforms Rust v0.3.0 across all one-shot and `--convert` workloads and renders every retained `Diagram` with **0 allocs/op, 0 B/op**.
- **Fresh-process CLI-to-file latency & RSS:** On Windows amd64, Go adds ~1.8–2.1 ms of runtime startup (`15.3–16.4 ms` vs. Rust `13.3–15.1 ms`, **0.86×–0.92×**) and higher process working set (~16.7 MiB vs. ~8.2 MiB). For high-volume rendering, embed the `tgw` Go package in-process.

### Rust v0.3.0 vs. Go v1.0.0 (same host, single-threaded, ratio = Rust / Go, >1× means Go faster)

**One-shot (warmed caller-owned output buffer) and retained `Diagram` (reused storage):**

| Workload | SVG bytes | Rust one-shot | Go one-shot (warm) | Ratio | Go allocs (warm) | Go one-shot (fresh) | Rust retained | Go retained | Retained ratio | Go retained allocs |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| `clock 10,000 cycles` | 2,075 | 8.3 µs | **2.39 µs** | **3.47×** | 5 (2,032 B) | 2.76 µs | 0.8 µs | **0.46 µs** | **1.74×** | 0 (0 B) |
| `held 10,000 cycles` | 1,652 | 8.1 µs | **2.81 µs** | **2.88×** | 5 (2,032 B) | 3.12 µs | 0.7 µs | **0.43 µs** | **1.63×** | 0 (0 B) |
| `bus 1,000 values` | 359,042 | 212.6 µs | **180.12 µs** | **1.18×** | 6 (42,992 B) | 244.26 µs | 129.7 µs | 139.17 µs | 0.93× | 0 (0 B) |
| `bus 10,000 values, 20 visible` | 7,891 | 74.1 µs | **8.58 µs** | **8.64×** | 7 (3,200 B) | 9.79 µs | 2.6 µs | 2.74 µs | 0.95× | 0 (0 B) |
| `clock 100,000 cycles` | 2,085 | 82.7 µs | **19.57 µs** | **4.22×** | 5 (2,032 B) | 19.95 µs | 0.72 µs | **0.62 µs** | **1.16×** | 0 (0 B) |
| `clock 100,000 cycles, node=A` | 2,085 | 478.5 µs | **19.69 µs** | **24.30×** | 8 (2,136 B) | 20.35 µs | 0.76 µs | **0.63 µs** | **1.21×** | 0 (0 B) |
| `ASM` example | 5,830 | 8.9 µs | **8.88 µs** | **1.00×** | 52 (12,304 B) | 9.30 µs | 1.7 µs | 2.35 µs | 0.72× | 0 (0 B) |
| `HLS` example | 12,791 | 8.5 µs | 8.58 µs | 0.99× | 59 (9,496 B) | 10.37 µs | 3.1 µs | 4.18 µs | 0.74× | 0 (0 B) |
| `gate netlist` example | 4,318 | 5.0 µs | **3.89 µs** | **1.29×** | 33 (5,352 B) | 4.70 µs | 0.9 µs | 1.38 µs | 0.65× | 0 (0 B) |

**Canonical formatting (`--convert` / `tgw.ToTGW`):**

| Workload | Output bytes | Rust v0.3.0 | Go v1.0.0 | Ratio | Go allocs |
| --- | ---: | ---: | ---: | ---: | ---: |
| `clock 10,000 cycles` | 10,012 | 10.43 µs | **2.75 µs** | **3.79×** | 5 (11,936 B) |
| `held 10,000 cycles` | 10,013 | 13.65 µs | **2.74 µs** | **4.98×** | 5 (11,936 B) |
| `bus 1,000 values` | 1,012 | 1.88 µs | **0.71 µs** | **2.65×** | 5 (2,848 B) |
| `bus 10,000 values, 20 visible` | 10,030 | 14.71 µs | **3.96 µs** | **3.71×** | 6 (12,080 B) |
| `clock 100,000 cycles` | 100,012 | 136.92 µs | **24.27 µs** | **5.64×** | 5 (108,192 B) |
| `clock 100,000 cycles, node=A` | 100,021 | 138.05 µs | **24.32 µs** | **5.68×** | 5 (108,192 B) |
| `ASM` example | 163 | 2.45 µs | **1.78 µs** | **1.38×** | 12 (4,096 B) |
| `HLS` example | 139 | 2.36 µs | **1.98 µs** | **1.19×** | 17 (5,520 B) |
| `gate netlist` example | 72 | 1.51 µs | **0.98 µs** | **1.54×** | 14 (2,288 B) |

*Note on regressions:* Go is slower than Rust v0.3.0 on retained `ASM`/`HLS`/`GTL` emit (`0.65×–0.74×`), retained `bus_1k`/`bus_10k_vis20` (`0.93×–0.95×`), fresh-process CLI startup (`0.86×–0.92×`), binary size (`3.26×` larger), and process RSS (~2×). The largest wins are on sparse-node long clocks (`clock_100k_nodeA` **24.30×**, computing only requested node origins instead of all 100k symbols), cropped dense buses (`bus_10k_vis20` **8.64×**, fast-skipping offscreen spans), and `--convert` (**1.19×–5.68×**).

Reproduce local Go timing, allocations, and optional Rust byte-parity checks with:

```sh
# Pure Go benchmark harness (no Rust required)
go run ./examples/long_wave -mode=all

# Go testing benchmarks with allocation counts
GOMAXPROCS=1 go test -run='^$' -bench='Benchmark(OneShotWarmBuf|OneShotFreshBuf|Retained|Convert|MemcpyCalibration359k)' -benchmem .

# Optional: compare directly against the Rust v0.3.0 reference (commit 222aeec)
cargo build --locked --release
go run ./examples/long_wave -mode=all -rust-bin ./target/release/tgw -require-rust
cargo run --locked --release --example long_wave
```

## Library

Use the Go library (`github.com/eaSyMaxSU/TheGreatWave`) for in-process SVG rendering, or the [CLI from another language or an AI agent](#use-from-other-languages-and-ai-agents). Both use the same pure-Go parser, layout, and SVG writers for all four diagram types; callers supply the description, not coordinates or wire routes.

The library provides one-shot rendering and a reusable `*tgw.Diagram`. Parsed models, layout geometry, and drawing primitives live under `internal/`. The CLI and MCP server share the [report contract](#checking-a-diagram). Rendering without a report does not collect facts.

```go
svg, err := tgw.Render("@wvf\nclk: P...\ndata: x3.4 => ready done")
var buf []byte
err = tgw.RenderInto("@wvf\nclk: p...", &buf)
canonical, err := tgw.ToTGW("clk: p...")
```

| Function / Type | Signature / Value | Use |
| --- | --- | --- |
| `tgw.Render` | `func(source string) (string, error)` | One compact, light SVG. |
| `tgw.RenderInto` | `func(source string, out *[]byte) error` | The same SVG in a reusable `[]byte`. |
| `tgw.RenderOpts` | `func(source string, out *[]byte, indent uint8) error` | Light SVG with `uint8` indentation; 0 is compact. |
| `tgw.RenderThemed` | `func(source string, out *[]byte, indent uint8, s *Scheme) error` | SVG with a `*tgw.Scheme`, including `&tgw.Light` and `&tgw.Dark`. |
| `tgw.ToTGW` | `func(source string) (string, error)` | Canonical source, not SVG or a translation to another diagram type. |
| `tgw.Parse` | `func(source string) (*Diagram, error)` | Owned parsed diagram with lazily cached, palette-independent layout. |
| `tgw.Check` | `func(source string) (Report, error)` | Validate through SVG emission. Call `d.Check()` for an already parsed diagram. |
| `d.RenderWithReport` | `func(out *[]byte, indent uint8, s *Scheme) (Report, error)` | Produce both the SVG and report for this palette and indentation in one render. |
| `tgw.Diagnose` | `func(source string, err error) Diagnostic` | Translate the original error into a code, byte offset, line, column, message and repair hint. |
| `tgw.TextWidth` | `func(s string, size float64) float64` | Estimated advance width matching layout metrics. |
| `tgw.Light`, `tgw.Dark` | `tgw.Scheme` (`scheme.Scheme`) | Built-in light and dark palettes. |
| `tgw.Version`, `tgw.ReportVersion` | `"1.1.0"`, `1` | Renderer release and independent JSON report version. |

`Render`, `RenderInto`, and `ToTGW` accept all four pictures. `RenderOpts` indents the SVG. `RenderThemed` takes `&tgw.Light`, `&tgw.Dark`, or a custom `*tgw.Scheme`. `Render` and `RenderOpts` always write the default light palette. On error (including invalid UTF-8 or a delayed wave layout error after a successful `Parse`), `*out` is cleared to an empty slice. Invalid paths, excessive nesting, non-finite timing, and out-of-range geometry return `*tgw.Error` with a byte `Offset` and `Message`.

> **Migrating from Rust v0.3.0:** `v1.0.0` is a standalone Go module, not a drop-in Rust crate. Every capability of `src/lib.rs` (`render`, `render_into`, `render_opts`, `render_themed`, `to_tgw`, `Diagram::parse`, `scheme::LIGHT`/`DARK`, `text_width`, structured `Error`) maps directly to `package tgw` with byte-identical SVG output. Rust applications that need the original crate can pin tag `v0.3.0` (commit `222aeec`) in `Cargo.toml`.

### Add the library to a Go application

```sh
go get github.com/eaSyMaxSU/TheGreatWave@v1.1.0
```

The module requires Go 1.27.4 or newer, has zero external dependencies, and builds with `CGO_ENABLED=0`.

This complete program reads a source file, writes an SVG, and writes a separately named canonical source file:

```go
package main

import (
	"log"
	"os"

	tgw "github.com/eaSyMaxSU/TheGreatWave"
)

func main() {
	raw, err := os.ReadFile("handshake.tgw")
	if err != nil {
		log.Fatal(err)
	}
	source := string(raw)

	svg, err := tgw.Render(source)
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile("handshake.svg", []byte(svg), 0o644); err != nil {
		log.Fatal(err)
	}

	canonical, err := tgw.ToTGW(source)
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile("handshake.formatted.tgw", []byte(canonical), 0o644); err != nil {
		log.Fatal(err)
	}
}
```

### Render any of the four diagram types

No per-diagram API or manual layout is needed. This example reuses one output buffer and writes four standalone SVGs:

```go
diagrams := []struct{ path, source string }{
	{"timing.svg", "@wvf\nclk: P...\ndata: x3.x => payload\n"},
	{"controller.svg", "@asm\nidle:\n  ? start\n    0 idle\n    1 done\ndone:\n  valid=1\n"},
	{"schedule.svg", "@hls\n0:\n  + a b -> sum\n1:\n  * sum c -> result\n"},
	{"gates.svg", "@gtl\nand enable valid -> select\nmux select a b -> y\n"},
}
var svg []byte
for _, item := range diagrams {
	if err := tgw.RenderInto(item.source, &svg); err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(item.path, svg, 0o644); err != nil {
		log.Fatal(err)
	}
}
```

Display the output with `<img src="timing.svg" alt="Clock and payload timing">`, or open it directly in a browser. Preserve the `viewBox` when resizing SVGs. Text remains text and uses the reader's available fonts, so check the target font environment when exact typography matters.

### Reuse a buffer and choose a palette

All buffer-writing APIs clear `*out` before rendering; they replace its contents rather than append another document. Reuse the backing slice when rendering several diagrams:

```go
source := "@gtl\nxor a b -> result\n"
var svg []byte

if err := tgw.RenderInto(source, &svg); err != nil { // Compact, light SVG.
	log.Fatal(err)
}
if err := tgw.RenderOpts(source, &svg, 2); err != nil { // Indented, light SVG.
	log.Fatal(err)
}
if err := tgw.RenderThemed(source, &svg, 0, &tgw.Dark); err != nil {
	log.Fatal(err)
}
```

The CLI writes light SVGs. Use `RenderThemed` in an application when you need a dark SVG export or a custom palette.

### Parse once and reuse layout

Retain a `*tgw.Diagram` when rendering the same source repeatedly or in several palettes. The first render computes layout once (via `sync.Once`); subsequent renders reuse it with zero allocations into a warmed caller buffer. A `*tgw.Diagram` owns its data, is safe for concurrent goroutines using separate destination buffers, and does not retain caller buffers.

```go
diagram, err := tgw.Parse("@gtl\nxor a b -> result\n")
if err != nil {
	log.Fatal(err)
}
var svg []byte
if err := diagram.RenderInto(&svg); err != nil {
	log.Fatal(err)
}
if err := diagram.RenderThemed(&svg, 0, &tgw.Dark); err != nil {
	log.Fatal(err)
}
if err := diagram.RenderOpts(&svg, 2); err != nil { // Reuse layout for indented light SVG.
	log.Fatal(err)
}
canonical := diagram.ToTGW()
_ = canonical
```

Create a new `*tgw.Diagram` when source changes. Parsing does not validate every timing geometry constraint; check the render result too. Both parse and render errors use byte offsets into the original source, including a leading UTF-8 BOM. A failed render clears `*out`.

### Handle diagnostics

Library errors return `*tgw.Error` exposing `Offset` (a byte offset into the input, not a rune index) and `Message`. This matters for UTF-8 names: do not treat a byte offset as a column number without accounting for the preceding text.

```go
source := "@gtl\nnot a b -> y\n" // NOT takes only one input.
svg, err := tgw.Render(source)
if err != nil {
	var terr *tgw.Error
	if errors.As(err, &terr) {
		fmt.Fprintf(os.Stderr, "byte %d: %s\n", terr.Offset, terr.Message)
	}
	os.Exit(1)
}
fmt.Println(svg)
```

Use the CLI when you want ready-made `path:line:column` diagnostics. Embed the library when your application needs the SVG string, custom diagnostics, or direct control over the output buffer and palette.

### Use from other languages and AI agents

Use [MCP](#mcp-for-agents) for a persistent local tool with structured results, or `tgw --check --json` for a report in a shell pipeline.

The portable integration is a subprocess: send UTF-8 `.tgw` text on stdin and read SVG from stdout. Pass arguments as an array rather than interpolating generated text into a shell command. For example, with `tgw` on `PATH`:

```python
import subprocess

source = "@gtl\nand enable valid -> select\nmux select a b -> y\n"
result = subprocess.run(
    ["tgw", "-"],
    input=source,
    text=True,
    encoding="utf-8",
    capture_output=True,
    timeout=10,
    check=False,
)
if result.returncode != 0:
    raise RuntimeError(result.stderr.strip())
svg = result.stdout
```

For agent tool calls:

1. Choose `@wvf`, `@asm`, `@hls`, or `@gtl` and generate only that diagram's source. Use the language sections above for syntax and limits; do not invent layout directives.
2. Render once. Treat exit status 1 as a failed render, and use stderr to correct the source before retrying. Do not treat partial or empty stdout as a successful SVG.
3. Optionally use `--convert` to save canonical source alongside the SVG. Conversion is not a replacement for rendering: some timing geometry is validated during rendering.

Rendering and formatting APIs do no file I/O and start no background goroutines. They are synchronous, so keep heavy renders off latency-sensitive request handlers or apply caller budgets. Services accepting generated or untrusted input should impose input-size, concurrency, and execution limits; the diagram-specific caps are not a general resource budget. Use the built-in palettes unless custom paint values come from trusted application code.

### Performance and maintenance

Use `*tgw.Diagram` to reuse parsing and layout, retain the `[]byte` output buffer to reuse its allocation (0 allocs/op on retained renders), and keep indentation at 0 unless people need to read the SVG markup. The source-taking convenience functions still parse and lay out each call. Retaining a diagram uses memory for its model and layout until garbage-collected; cache final SVG bytes instead when no further renders are needed.

Long repeated clocks and held levels have compact output, and `@bounds` limits visible timing geometry. Cropping does not make reading and parsing the input free. Measure both runtime and SVG size with the benchmark harness:

```sh
go run ./examples/long_wave -mode=all
```

This harness compares one-shot warm/fresh rendering, retained layouts, and `--convert` for timing, ASM, HLS, and gate diagrams. When changing shared rendering code, run the checks in [Checks](#checks). Preserve the same SVG behavior across CLI and library callers, and use the fixture tests plus browser inspection for readability; performance measurements alone cannot detect crossed wires or clipped labels.

## Builds

`tgw` is a pure Go module with zero external dependencies, zero `unsafe`, and `CGO_ENABLED=0` static/self-contained builds.

```sh
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o tgw ./cmd/tgw
```

`go.mod` pins Go `1.27.4`. Conservative ISA settings (`GOAMD64=v1`, `GOARM64=v8.0`, `GOARM=7`) are used for all release binaries so they run on baseline CPUs without requiring newer instruction-set extensions.

Cross-compile for another OS/architecture by setting `GOOS`, `GOARCH`, and the corresponding ISA variable:

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 GOAMD64=v1 go build -trimpath -ldflags="-s -w" -o tgw ./cmd/tgw
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 GOARM64=v8.0 go build -trimpath -ldflags="-s -w" -o tgw ./cmd/tgw
CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build -trimpath -ldflags="-s -w" -o tgw ./cmd/tgw
```

For a manual release, match the tag to `tgw.Version` and run [Checks](#checks). Build both `./cmd/tgw` and, from `mcp/`, `./cmd/tgw-mcp` for the seven targets with `CGO_ENABLED=0` and `-trimpath -ldflags="-s -w"`. Include both binaries, `README.md`, `LICENSE`, third-party notices and `examples/*.tgw` in each archive. Smoke-test extracted binaries, generate `SHA256SUMS` and upload the archives and checksums to GitHub Releases.

## Platforms

See [Download and run](#download-and-run) for the archive names and [Go's minimum requirements](https://go.dev/wiki/MinimumRequirements) for OS and CPU support. Release notes distinguish native runs, emulation and cross-compilation. A successful build alone does not establish runtime compatibility or performance. CRLF sources render the same picture as LF.

## Troubleshooting

| Symptom | What to check |
| --- | --- |
| `tgw` is not found | Put the executable on `PATH`, or use its explicit path (`./tgw` on Unix, `.\tgw.exe` in PowerShell). |
| The command waits without producing output | With no input file, tgw reads stdin until EOF. Supply a file or pipe input to it. |
| Writing the SVG fails | Create the output directory first and check permissions. The output path must not refer to the source diagram itself. |
| A `#` unexpectedly removes part of a label | Quote text containing `#`. Use `#` for comments, not `//`. |
| An ASM decision is rejected | Include exactly one `0` and one `1` exit at the same indent, one level below the decision. |
| An HLS result is not ready | A result from cycle `C` with latency `N` can first be read in cycle `C + N`, never in the cycle that starts its producer. |
| A netlist reports a forward reference | Put each producer before its consumers; loops and self-references are rejected. Check mux input order too. |

When reporting a problem, include `tgw --version`, your OS/architecture, the exact command, the complete diagnostic, and the smallest `.tgw` file that reproduces it.

## Checks

Primary pure-Go checks (no Rust required):

```sh
CGO_ENABLED=0 go vet ./...
GOOS=linux GOARCH=arm GOARM=7 go vet ./...
CGO_ENABLED=0 go test -count=1 ./...
CGO_ENABLED=1 go test -race -count=1 ./...   # on platforms with a C compiler
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o tgw ./cmd/tgw
go -C mcp vet ./...
go -C mcp test -count=1 ./...  # includes a real stdio client and resource reads
go -C mcp test -race ./...
```

To extend the language, keep each kind's parser, formatter, layout, writer and report collector together. Add optional semantic fields in `internal/report`, dispatch from `Diagram`, add a runnable input in `internal/guide` and cover the result in the shared contract tests. New diagram kinds use the same three tools and CLI operations.

Fuzzing (both malformed inputs and structured grammar-valid variations):

```sh
go test -fuzz=FuzzDiagram -fuzztime=10s .
go test -fuzz=FuzzGrammarValid -fuzztime=10s .
```

### Reproducing the Rust v0.3.0 reference (`222aeec`)

The Rust v0.3.0 source (`src/`, `Cargo.toml`, `Cargo.lock`, `tests/*.rs`, `examples/long_wave.rs`) is kept intact in this repository so differential parity and Rust-vs-Go benchmark comparisons remain reproducible (or check out tag `v0.3.0` / commit `222aeec` directly):

```sh
cargo test --locked
cargo build --locked --release
go test -v -run "TestDifferentialAgainstRustReference|TestBenchmarkWorkloadsParity" .
```

`tests/fixtures` holds all 71 `.tgw` fixtures and 19 SVG snapshots (plus the 4 examples in `examples/`). The original timing diagrams must render the same picture under CRLF and leading UTF-8 BOM. Further snapshots cover the wave alphabet, fractional ticks, period and phase, markup, Unicode, a cropped bus, SVG paths, an empty diagram, and nested groups. `tests/fixtures/asm/`, `tests/fixtures/hls/`, and `tests/fixtures/gtl/` hold one edge case per file, plus `tests/fixtures/asm.tgw`, `tests/fixtures/hls.tgw`, and `tests/fixtures/gtl.tgw`.

Browser QA is optional and uses a Playwright install that is not part of the Go build; pass freshly generated Go SVGs as extra arguments:

```sh
node scripts/visual-check.cjs /tmp/tgw-visual
```

Set `PLAYWRIGHT_MODULE` and `BROWSER_EXECUTABLE` when they are not on the default paths. The script checks references and text bounds, then saves 1× and 2× screenshots. `report.json` lists overlapping glyphs and labels compressed below 80% of their browser-measured width. Set `TGW_VISUAL_STRICT=1` to fail on these warnings too. Pass additional light and dark SVGs with distinct filenames after the output directory.

## License

The Great Wave is released under the MIT License. Copyright (c) 2026 eaSyMaxSU.

Wave rules, lane semantics, and the default bus palette originate in [WaveDrom](https://wavedrom.com/) by Aliaksei Chapyzhenka (Copyright 2011–2026), which is MIT licensed ([source](https://github.com/wavedrom/wavedrom)). SVG arc geometry follows the [SVG 2 arc implementation notes](https://www.w3.org/TR/SVG2/implnote.html#ArcImplementationNotes).

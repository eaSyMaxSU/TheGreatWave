package tgw_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/eaSyMaxSU/TheGreatWave"
)

type benchWorkload struct {
	name     string
	source   string
	snapshot string // optional checked-in SVG path under examples/
}

var (
	benchSinkByte  byte
	benchSinkLen   int
	benchSinkStr   string
	benchSinkBytes []byte
)

func benchmarkWorkloads(tb testing.TB) []benchWorkload {
	tb.Helper()

	clock10k := "p" + strings.Repeat(".", 9_999)
	held10k := "1" + strings.Repeat(".", 9_999)
	clock100k := "p" + strings.Repeat(".", 99_999)

	var busB strings.Builder
	busB.Grow(10_000)
	for i := 0; i < 10_000; i++ {
		busB.WriteByte(byte('2' + (i % 8)))
	}
	bus := busB.String()

	readEx := func(name string) string {
		data, err := os.ReadFile(filepath.Join("examples", name))
		if err != nil {
			tb.Fatalf("read examples/%s: %v", name, err)
		}
		return string(data)
	}

	return []benchWorkload{
		{name: "clock_10k", source: "clk: " + clock10k},
		{name: "held_10k", source: "held: " + held10k},
		{name: "bus_1k", source: "bus: " + bus[:1_000]},
		{name: "bus_10k_vis20", source: "@bounds 4990 5010\nbus: " + bus},
		{name: "clock_100k", source: "clk: " + clock100k},
		{name: "clock_100k_nodeA", source: "clk: " + clock100k + " ; node=A"},
		{name: "asm", source: readEx("asm.tgw"), snapshot: filepath.Join("examples", "asm.svg")},
		{name: "hls", source: readEx("hls.tgw"), snapshot: filepath.Join("examples", "hls.svg")},
		{name: "gtl", source: readEx("gtl.tgw"), snapshot: filepath.Join("examples", "gtl.svg")},
	}
}

func findRustReferenceBin() string {
	if env := os.Getenv("TGW_RUST_BIN"); env != "" {
		return env
	}
	name := "tgw"
	if runtime.GOOS == "windows" {
		name = "tgw.exe"
	}
	cand := filepath.Join("target", "release", name)
	if st, err := os.Stat(cand); err == nil && !st.IsDir() {
		return cand
	}
	return ""
}

func runCLIWithStdin(bin, input string, args ...string) ([]byte, error) {
	cmd := exec.Command(bin, args...)
	cmd.Stdin = strings.NewReader(input)
	return cmd.Output()
}

// TestBenchmarkWorkloadsParity verifies all benchmark workloads outside any
// timed region: internal API consistency, checked-in snapshots, handoff §2
// 100k clock node invariance, and byte-for-byte Rust parity when the pinned
// Rust reference binary is present (or TGW_RUST_BIN is set).
func TestBenchmarkWorkloadsParity(t *testing.T) {
	wls := benchmarkWorkloads(t)
	rustBin := findRustReferenceBin()
	requireRust := os.Getenv("TGW_RUST_BIN") != ""

	var clock100kSVG []byte
	for _, wl := range wls {
		t.Run(wl.name, func(t *testing.T) {
			oneShotStr, err := tgw.Render(wl.source)
			if err != nil {
				t.Fatalf("Render: %v", err)
			}
			var warmBuf []byte
			if err := tgw.RenderInto(wl.source, &warmBuf); err != nil {
				t.Fatalf("RenderInto (cold): %v", err)
			}
			if err := tgw.RenderInto(wl.source, &warmBuf); err != nil {
				t.Fatalf("RenderInto (warm): %v", err)
			}
			if string(warmBuf) != oneShotStr {
				t.Fatalf("RenderInto != Render (%d vs %d bytes)", len(warmBuf), len(oneShotStr))
			}

			d, err := tgw.Parse(wl.source)
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			var retainedBuf []byte
			if err := d.RenderInto(&retainedBuf); err != nil {
				t.Fatalf("Diagram.RenderInto (1): %v", err)
			}
			if err := d.RenderInto(&retainedBuf); err != nil {
				t.Fatalf("Diagram.RenderInto (2): %v", err)
			}
			if !bytes.Equal(retainedBuf, warmBuf) {
				t.Fatalf("Diagram.RenderInto != RenderInto")
			}

			conv, err := tgw.ToTGW(wl.source)
			if err != nil {
				t.Fatalf("ToTGW: %v", err)
			}
			afterConv, err := tgw.Render(conv)
			if err != nil {
				t.Fatalf("Render(ToTGW): %v", err)
			}
			if afterConv != oneShotStr {
				t.Fatalf("Render(ToTGW) != Render")
			}

			if wl.snapshot != "" {
				snap, err := os.ReadFile(wl.snapshot)
				if err != nil {
					t.Fatalf("read snapshot %s: %v", wl.snapshot, err)
				}
				if !bytes.Equal(warmBuf, bytes.TrimSuffix(snap, []byte("\n"))) && !bytes.Equal(warmBuf, snap) {
					t.Fatalf("output differs from checked-in snapshot %s (%d vs %d bytes)", wl.snapshot, len(warmBuf), len(snap))
				}
			}

			if wl.name == "bus_1k" && len(warmBuf) != 359_042 {
				t.Fatalf("bus_1k SVG bytes = %d, want 359042", len(warmBuf))
			}
			if wl.name == "clock_100k" {
				clock100kSVG = append([]byte(nil), warmBuf...)
				if len(warmBuf) != 2_085 {
					t.Fatalf("clock_100k SVG bytes = %d, want 2085", len(warmBuf))
				}
			}
			if wl.name == "clock_100k_nodeA" {
				if !bytes.Equal(warmBuf, clock100kSVG) {
					t.Fatalf("clock_100k_nodeA SVG differs from clock_100k")
				}
				if len(warmBuf) != 2_085 {
					t.Fatalf("clock_100k_nodeA SVG bytes = %d, want 2085", len(warmBuf))
				}
			}

			if rustBin != "" {
				rustSVG, err := runCLIWithStdin(rustBin, wl.source)
				if err != nil {
					if requireRust {
						t.Fatalf("run rust bin %s: %v", rustBin, err)
					}
					t.Skipf("rust reference bin %s failed: %v", rustBin, err)
				}
				// CLI writes a trailing newline to stdout; strip a single trailing '\n'.
				rustSVGTrim := bytes.TrimSuffix(rustSVG, []byte("\n"))
				if !bytes.Equal(warmBuf, rustSVGTrim) {
					t.Fatalf("Go SVG (%d bytes) != Rust reference SVG (%d bytes)", len(warmBuf), len(rustSVGTrim))
				}
				rustConv, err := runCLIWithStdin(rustBin, wl.source, "--convert")
				if err != nil {
					t.Fatalf("run rust --convert: %v", err)
				}
				if string(rustConv) != conv {
					t.Fatalf("Go ToTGW (%d bytes) != Rust --convert (%d bytes)", len(conv), len(rustConv))
				}
			}
		})
	}
}

func touchBuf(b []byte) {
	if len(b) > 0 {
		benchSinkByte ^= b[0] ^ b[len(b)-1]
	}
	benchSinkLen += len(b)
}

// BenchmarkOneShotWarmBuf scores one-shot source -> complete caller-owned SVG
// into a warmed caller-owned buffer (exact buffer-policy match to examples/long_wave.rs).
func BenchmarkOneShotWarmBuf(b *testing.B) {
	for _, wl := range benchmarkWorkloads(b) {
		b.Run(wl.name, func(b *testing.B) {
			src := wl.source
			var out []byte
			if err := tgw.RenderInto(src, &out); err != nil {
				b.Fatal(err)
			}
			expectedLen := len(out)
			expectedHash := append([]byte(nil), out...)

			b.ReportAllocs()
			b.SetBytes(int64(expectedLen))
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if err := tgw.RenderInto(src, &out); err != nil {
					b.Fatal(err)
				}
				touchBuf(out)
			}
			b.StopTimer()
			if !bytes.Equal(out, expectedHash) {
				b.Fatalf("output changed during benchmark (%d vs %d bytes)", len(out), len(expectedHash))
			}
			b.ReportMetric(float64(expectedLen), "svg-bytes")
		})
	}
}

// BenchmarkOneShotFreshBuf scores one-shot source -> newly allocated caller-owned
// SVG string per render (tgw.Render), without reusing the destination buffer.
func BenchmarkOneShotFreshBuf(b *testing.B) {
	for _, wl := range benchmarkWorkloads(b) {
		b.Run(wl.name, func(b *testing.B) {
			src := wl.source
			expected, err := tgw.Render(src)
			if err != nil {
				b.Fatal(err)
			}

			b.ReportAllocs()
			b.SetBytes(int64(len(expected)))
			b.ResetTimer()
			var got string
			for i := 0; i < b.N; i++ {
				got, err = tgw.Render(src)
				if err != nil {
					b.Fatal(err)
				}
				benchSinkStr = got
			}
			b.StopTimer()
			if got != expected {
				b.Fatalf("output changed during benchmark (%d vs %d bytes)", len(got), len(expected))
			}
			b.ReportMetric(float64(len(expected)), "svg-bytes")
		})
	}
}

// BenchmarkRetained scores retained Diagram -> fresh output in reused caller-owned storage.
func BenchmarkRetained(b *testing.B) {
	for _, wl := range benchmarkWorkloads(b) {
		b.Run(wl.name, func(b *testing.B) {
			d, err := tgw.Parse(wl.source)
			if err != nil {
				b.Fatal(err)
			}
			var out []byte
			if err := d.RenderInto(&out); err != nil {
				b.Fatal(err)
			}
			expected := append([]byte(nil), out...)

			b.ReportAllocs()
			b.SetBytes(int64(len(expected)))
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if err := d.RenderInto(&out); err != nil {
					b.Fatal(err)
				}
				touchBuf(out)
			}
			b.StopTimer()
			if !bytes.Equal(out, expected) {
				b.Fatalf("output changed during benchmark")
			}
			b.ReportMetric(float64(len(expected)), "svg-bytes")
		})
	}
}

// BenchmarkConvert scores canonical .tgw formatting (tgw.ToTGW, library side of --convert).
func BenchmarkConvert(b *testing.B) {
	for _, wl := range benchmarkWorkloads(b) {
		b.Run(wl.name, func(b *testing.B) {
			src := wl.source
			expected, err := tgw.ToTGW(src)
			if err != nil {
				b.Fatal(err)
			}

			b.ReportAllocs()
			b.SetBytes(int64(len(expected)))
			b.ResetTimer()
			var got string
			for i := 0; i < b.N; i++ {
				got, err = tgw.ToTGW(src)
				if err != nil {
					b.Fatal(err)
				}
				benchSinkStr = got
			}
			b.StopTimer()
			if got != expected {
				b.Fatalf("convert output changed during benchmark")
			}
			b.ReportMetric(float64(len(expected)), "tgw-bytes")
		})
	}
}

// BenchmarkMemcpyCalibration359k measures the physical hot-buffer copy floor
// on this host for the exact 359,042-byte bus_1k SVG (Handoff §1 calibration).
func BenchmarkMemcpyCalibration359k(b *testing.B) {
	var busB strings.Builder
	busB.Grow(1_000)
	for i := 0; i < 1_000; i++ {
		busB.WriteByte(byte('2' + (i % 8)))
	}
	var src []byte
	if err := tgw.RenderInto("bus: "+busB.String(), &src); err != nil {
		b.Fatal(err)
	}
	if len(src) != 359_042 {
		b.Fatalf("bus_1k SVG bytes = %d, want 359042", len(src))
	}
	dst := make([]byte, len(src))
	copy(dst, src) // warm cache lines

	b.ReportAllocs()
	b.SetBytes(int64(len(src)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		n := copy(dst, src)
		benchSinkByte ^= dst[0] ^ dst[n-1]
	}
	b.StopTimer()
	if !bytes.Equal(dst, src) {
		b.Fatalf("memcpy verification failed")
	}
	benchSinkBytes = dst
	b.ReportMetric(float64(len(src)), "svg-bytes")
}

// BenchmarkCLIToFile measures fresh-process CLI file-to-file rendering using a
// compiled cmd/tgw executable (or TGW_GO_BIN if set), verifying SVG byte parity
// outside the timed region.
func BenchmarkCLIToFile(b *testing.B) {
	tmp := b.TempDir()
	goBin := os.Getenv("TGW_GO_BIN")
	if goBin == "" {
		name := "tgw-go"
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		goBin = filepath.Join(tmp, name)
		buildCmd := exec.Command("go", "build", "-ldflags=-s -w", "-o", goBin, "./cmd/tgw")
		if out, err := buildCmd.CombinedOutput(); err != nil {
			b.Fatalf("build ./cmd/tgw: %v\n%s", err, out)
		}
	}

	selected := map[string]bool{
		"clock_10k":        true,
		"bus_1k":           true,
		"bus_10k_vis20":    true,
		"clock_100k_nodeA": true,
		"asm":              true,
		"hls":              true,
		"gtl":              true,
	}

	for _, wl := range benchmarkWorkloads(b) {
		if !selected[wl.name] {
			continue
		}
		b.Run(wl.name, func(b *testing.B) {
			inPath := filepath.Join(tmp, wl.name+".tgw")
			outPath := filepath.Join(tmp, wl.name+".svg")
			if err := os.WriteFile(inPath, []byte(wl.source), 0o644); err != nil {
				b.Fatal(err)
			}
			expected, err := tgw.Render(wl.source)
			if err != nil {
				b.Fatal(err)
			}

			// Warm up & verify outside timed region.
			if out, err := exec.Command(goBin, inPath, "-o", outPath).CombinedOutput(); err != nil {
				b.Fatalf("cli warmup failed: %v\n%s", err, out)
			}
			got, err := os.ReadFile(outPath)
			if err != nil {
				b.Fatal(err)
			}
			gotTrim := bytes.TrimSuffix(got, []byte("\n"))
			if string(gotTrim) != expected {
				b.Fatalf("CLI SVG (%d bytes) != library Render (%d bytes)", len(gotTrim), len(expected))
			}

			b.SetBytes(int64(len(expected)))
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if err := exec.Command(goBin, inPath, "-o", outPath).Run(); err != nil {
					b.Fatal(err)
				}
			}
			b.StopTimer()
			b.ReportMetric(float64(len(expected)), "svg-bytes")
		})
	}
}

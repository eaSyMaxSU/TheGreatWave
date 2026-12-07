package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/eaSyMaxSU/TheGreatWave"
)

type workload struct {
	id       string
	name     string
	source   string
	snapshot string // optional filename under examples/
}

type sampleResult struct {
	Engine     string  `json:"engine"`
	Mode       string  `json:"mode"`
	WorkloadID string  `json:"workload_id"`
	Name       string  `json:"name"`
	Bytes      int     `json:"bytes"`
	MedianUS   float64 `json:"median_us"`
	P95US      float64 `json:"p95_us"`
	AllocsPer  float64 `json:"allocs_per_op"`
	BytesPer   float64 `json:"bytes_per_op"`
	Samples    int     `json:"samples"`
	Batch      int     `json:"batch"`
}

var (
	sinkByte  byte
	sinkLen   int
	sinkStr   string
	sinkBytes []byte
)

func locateExamplesDir() string {
	for _, dir := range []string{"examples", ".", filepath.Join("..", "..", "examples")} {
		if st, err := os.Stat(filepath.Join(dir, "asm.tgw")); err == nil && !st.IsDir() {
			return dir
		}
	}
	fmt.Fprintln(os.Stderr, "failed to locate examples/ directory")
	os.Exit(1)
	return ""
}

func readExample(dir, name string) string {
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to read %s: %v\n", filepath.Join(dir, name), err)
		os.Exit(1)
	}
	return string(data)
}

func findRustBin(explicit string) string {
	if explicit != "" {
		return explicit
	}
	if env := os.Getenv("TGW_RUST_BIN"); env != "" {
		return env
	}
	name := "tgw"
	if runtime.GOOS == "windows" {
		name = "tgw.exe"
	}
	for _, cand := range []string{
		filepath.Join("target", "release", name),
		filepath.Join("..", "..", "target", "release", name),
	} {
		if st, err := os.Stat(cand); err == nil && !st.IsDir() {
			return cand
		}
	}
	return ""
}

func buildWorkloads(exDir string) []workload {
	clock10k := "p" + strings.Repeat(".", 9_999)
	held10k := "1" + strings.Repeat(".", 9_999)
	clock100k := "p" + strings.Repeat(".", 99_999)

	var busB strings.Builder
	busB.Grow(10_000)
	for i := 0; i < 10_000; i++ {
		busB.WriteByte(byte('2' + (i % 8)))
	}
	bus := busB.String()

	return []workload{
		{id: "clock_10k", name: "clock 10,000 cycles", source: "clk: " + clock10k},
		{id: "held_10k", name: "held 10,000 cycles", source: "held: " + held10k},
		{id: "bus_1k", name: "bus 1,000 values", source: "bus: " + bus[:1_000]},
		{id: "bus_10k_vis20", name: "bus 10,000 values, 20 visible", source: "@bounds 4990 5010\nbus: " + bus},
		{id: "clock_100k", name: "clock 100,000 cycles", source: "clk: " + clock100k},
		{id: "clock_100k_nodeA", name: "clock 100,000 cycles, node=A", source: "clk: " + clock100k + " ; node=A"},
		{id: "asm", name: "ASM", source: readExample(exDir, "asm.tgw"), snapshot: "asm.svg"},
		{id: "hls", name: "HLS", source: readExample(exDir, "hls.tgw"), snapshot: "hls.svg"},
		{id: "gtl", name: "gate netlist", source: readExample(exDir, "gtl.tgw"), snapshot: "gtl.svg"},
	}
}

// detectClockGranularity measures the smallest observable nonzero time.Since delta.
// On Windows, Go's time.Now() uses the OS interrupt clock (~500 us granularity),
// so single-call timing produces 0.0 us for sub-millisecond renders. Adaptive
// batching ensures each timed batch spans well above the clock tick.
func detectClockGranularity() time.Duration {
	var minDelta time.Duration
	for i := 0; i < 20; i++ {
		t0 := time.Now()
		for {
			d := time.Since(t0)
			if d > 0 {
				if minDelta == 0 || d < minDelta {
					minDelta = d
				}
				break
			}
		}
	}
	return minDelta
}

func runCLIStdin(bin, input string, args ...string) ([]byte, error) {
	cmd := exec.Command(bin, args...)
	cmd.Stdin = strings.NewReader(input)
	return cmd.Output()
}

func verifyWorkloads(wls []workload, exDir, rustBin string, requireRust bool) (map[string][]byte, bool) {
	expectedSVGs := make(map[string][]byte, len(wls))
	rustChecked := false

	for _, wl := range wls {
		oneShotStr, err := tgw.Render(wl.source)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s Render failed: %v\n", wl.id, err)
			os.Exit(1)
		}
		var warmBuf []byte
		if err := tgw.RenderInto(wl.source, &warmBuf); err != nil {
			fmt.Fprintf(os.Stderr, "%s RenderInto (1) failed: %v\n", wl.id, err)
			os.Exit(1)
		}
		if err := tgw.RenderInto(wl.source, &warmBuf); err != nil {
			fmt.Fprintf(os.Stderr, "%s RenderInto (2) failed: %v\n", wl.id, err)
			os.Exit(1)
		}
		if string(warmBuf) != oneShotStr {
			fmt.Fprintf(os.Stderr, "%s RenderInto != Render\n", wl.id)
			os.Exit(1)
		}

		d, err := tgw.Parse(wl.source)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s Parse failed: %v\n", wl.id, err)
			os.Exit(1)
		}
		var retainedBuf []byte
		if err := d.RenderInto(&retainedBuf); err != nil {
			fmt.Fprintf(os.Stderr, "%s Diagram.RenderInto failed: %v\n", wl.id, err)
			os.Exit(1)
		}
		if !bytes.Equal(retainedBuf, warmBuf) {
			fmt.Fprintf(os.Stderr, "%s Diagram.RenderInto != RenderInto\n", wl.id)
			os.Exit(1)
		}

		conv, err := tgw.ToTGW(wl.source)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s ToTGW failed: %v\n", wl.id, err)
			os.Exit(1)
		}
		afterConv, err := tgw.Render(conv)
		if err != nil || afterConv != oneShotStr {
			fmt.Fprintf(os.Stderr, "%s Render(ToTGW) parity mismatch: err=%v\n", wl.id, err)
			os.Exit(1)
		}

		if wl.snapshot != "" {
			snap, err := os.ReadFile(filepath.Join(exDir, wl.snapshot))
			if err != nil {
				fmt.Fprintf(os.Stderr, "read snapshot %s: %v\n", wl.snapshot, err)
				os.Exit(1)
			}
			if !bytes.Equal(warmBuf, bytes.TrimSuffix(snap, []byte("\n"))) && !bytes.Equal(warmBuf, snap) {
				fmt.Fprintf(os.Stderr, "%s output differs from snapshot %s\n", wl.id, wl.snapshot)
				os.Exit(1)
			}
		}

		if rustBin != "" {
			rustOut, err := runCLIStdin(rustBin, wl.source)
			if err != nil {
				if requireRust {
					fmt.Fprintf(os.Stderr, "%s rust bin %s failed: %v\n", wl.id, rustBin, err)
					os.Exit(1)
				}
			} else {
				rustTrim := bytes.TrimSuffix(rustOut, []byte("\n"))
				if !bytes.Equal(warmBuf, rustTrim) {
					fmt.Fprintf(os.Stderr, "%s Go SVG (%d B) != Rust SVG (%d B)\n", wl.id, len(warmBuf), len(rustTrim))
					os.Exit(1)
				}
				rustConv, err := runCLIStdin(rustBin, wl.source, "--convert")
				if err != nil {
					fmt.Fprintf(os.Stderr, "%s rust --convert failed: %v\n", wl.id, err)
					os.Exit(1)
				}
				if string(rustConv) != conv {
					fmt.Fprintf(os.Stderr, "%s Go ToTGW (%d B) != Rust --convert (%d B)\n", wl.id, len(conv), len(rustConv))
					os.Exit(1)
				}
				rustChecked = true
			}
		}

		expectedSVGs[wl.id] = append([]byte(nil), warmBuf...)
	}

	if a, okA := expectedSVGs["clock_100k"]; okA {
		if b, okB := expectedSVGs["clock_100k_nodeA"]; okB {
			if !bytes.Equal(a, b) {
				fmt.Fprintln(os.Stderr, "clock_100k_nodeA SVG differs from clock_100k")
				os.Exit(1)
			}
			if len(a) != 2_085 {
				fmt.Fprintf(os.Stderr, "clock_100k SVG bytes = %d, want 2085\n", len(a))
				os.Exit(1)
			}
		}
	}
	if bus1k, ok := expectedSVGs["bus_1k"]; ok && len(bus1k) != 359_042 {
		fmt.Fprintf(os.Stderr, "bus_1k SVG bytes = %d, want 359042\n", len(bus1k))
		os.Exit(1)
	}

	return expectedSVGs, rustChecked
}

func chooseBatch(minBatchDur time.Duration, minBatch int, fn func() int) int {
	// Warm up before calibrating batch size.
	for i := 0; i < 10; i++ {
		n := fn()
		sinkLen += n
	}

	batch := max(1, minBatch)
	for {
		t0 := time.Now()
		for i := 0; i < batch; i++ {
			n := fn()
			sinkLen += n
		}
		elapsed := time.Since(t0)
		if elapsed >= minBatchDur {
			return batch
		}
		if elapsed <= 0 {
			batch *= 4
		} else {
			scale := int((minBatchDur + elapsed - 1) / elapsed)
			if scale < 2 {
				scale = 2
			}
			if scale > 8 {
				scale = 8
			}
			batch *= scale
		}
		if batch > 1_000_000 {
			return batch
		}
	}
}

func measureAllocs(fn func() int) (allocsPerOp, bytesPerOp float64) {
	// Warm up once, then collect exact MemStats delta with GC quieted.
	sinkLen += fn()
	runtime.GC()
	const runs = 100
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	for i := 0; i < runs; i++ {
		sinkLen += fn()
	}
	runtime.ReadMemStats(&after)
	allocsPerOp = float64(after.Mallocs-before.Mallocs) / float64(runs)
	bytesPerOp = float64(after.TotalAlloc-before.TotalAlloc) / float64(runs)
	return allocsPerOp, bytesPerOp
}

func measureRow(
	mode, id, name string,
	outBytes int,
	samplesCount int,
	minBatchDur time.Duration,
	minBatch int,
	measureAlloc bool,
	fn func() int,
) sampleResult {
	batch := chooseBatch(minBatchDur, minBatch, fn)
	perOpUS := make([]float64, samplesCount)
	for s := 0; s < samplesCount; s++ {
		t0 := time.Now()
		for i := 0; i < batch; i++ {
			n := fn()
			sinkLen += n
		}
		elapsed := time.Since(t0)
		perOpUS[s] = float64(elapsed.Nanoseconds()) / 1000.0 / float64(batch)
	}
	slices.Sort(perOpUS)
	median := perOpUS[len(perOpUS)/2]
	p95 := perOpUS[(len(perOpUS)-1)*95/100]

	var allocsPer, bytesPer float64
	if measureAlloc {
		allocsPer, bytesPer = measureAllocs(fn)
	}
	return sampleResult{
		Engine:     "go",
		Mode:       mode,
		WorkloadID: id,
		Name:       name,
		Bytes:      outBytes,
		MedianUS:   median,
		P95US:      p95,
		AllocsPer:  allocsPer,
		BytesPer:   bytesPer,
		Samples:    samplesCount,
		Batch:      batch,
	}
}

func readLinuxVmHWMKB() (int64, bool) {
	data, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return 0, false
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "VmHWM:") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				if v, err := strconv.ParseInt(fields[1], 10, 64); err == nil {
					return v, true
				}
			}
		}
	}
	return 0, false
}

func printRow(r sampleResult, asJSON bool) {
	if asJSON {
		enc, _ := json.Marshal(r)
		fmt.Println(string(enc))
		return
	}
	fmt.Printf(
		"%-18s | %-30s | %7d B | median %8.2f us | p95 %8.2f us | %5.1f allocs/op | %8.0f B/op | (%d x %d)\n",
		r.Mode,
		r.Name,
		r.Bytes,
		r.MedianUS,
		r.P95US,
		r.AllocsPer,
		r.BytesPer,
		r.Samples,
		r.Batch,
	)
}

func main() {
	modeFlag := flag.String("mode", "all", "benchmark mode: all, core, oneshot, fresh, retained, convert, calibration, cli")
	filterFlag := flag.String("filter", "", "optional substring filter on workload id or name")
	samplesFlag := flag.Int("samples", 31, "number of timed batches per workload row")
	batchMSFlag := flag.Int("batch-ms", 10, "minimum target duration per batch in ms")
	procsFlag := flag.Int("procs", 1, "GOMAXPROCS (1 matches single-threaded Rust)")
	rustBinFlag := flag.String("rust-bin", "", "path to Rust reference tgw binary for byte-equivalence verification")
	goBinFlag := flag.String("go-bin", "", "path to compiled Go tgw CLI binary for fresh-process cli mode")
	requireRustFlag := flag.Bool("require-rust", false, "fail if Rust reference binary is unavailable")
	jsonFlag := flag.Bool("json", false, "emit JSON lines instead of formatted table")
	flag.Parse()

	if *procsFlag > 0 {
		runtime.GOMAXPROCS(*procsFlag)
	}

	tick := detectClockGranularity()
	minBatchDur := time.Duration(*batchMSFlag) * time.Millisecond
	// Ensure each batch is at least 20x the measured OS timer granularity
	// so quantization error stays below 5% even on Windows' ~500 us clock.
	if minFromTick := tick * 20; minFromTick > minBatchDur && minFromTick <= 25*time.Millisecond {
		minBatchDur = minFromTick
	}

	exDir := locateExamplesDir()
	allWorkloads := buildWorkloads(exDir)
	rustBin := findRustBin(*rustBinFlag)
	if *requireRustFlag && rustBin == "" {
		fmt.Fprintln(os.Stderr, "-require-rust set but Rust reference binary not found")
		os.Exit(1)
	}

	expectedSVGs, rustVerified := verifyWorkloads(allWorkloads, exDir, rustBin, *requireRustFlag)

	wantMode := func(m string) bool {
		switch *modeFlag {
		case "all":
			return m != "cli"
		case "core":
			return m == "oneshot-warm" || m == "retained" || m == "calibration"
		case "oneshot":
			return m == "oneshot-warm" || m == "oneshot-fresh"
		case "fresh":
			return m == "oneshot-fresh"
		case "retained":
			return m == "retained"
		case "convert":
			return m == "convert"
		case "calibration":
			return m == "calibration"
		case "cli":
			return m == "cli"
		default:
			fmt.Fprintf(os.Stderr, "unknown -mode %q\n", *modeFlag)
			os.Exit(2)
			return false
		}
	}

	var wls []workload
	filter := strings.ToLower(*filterFlag)
	for _, wl := range allWorkloads {
		if filter == "" || strings.Contains(strings.ToLower(wl.id), filter) || strings.Contains(strings.ToLower(wl.name), filter) {
			wls = append(wls, wl)
		}
	}

	if !*jsonFlag {
		fmt.Printf(
			"Go tgw benchmark harness (%s, %s/%s, GOMAXPROCS=%d, timer tick ~%d us, batch >= %v, rust-parity=%v)\n",
			runtime.Version(),
			runtime.GOOS,
			runtime.GOARCH,
			runtime.GOMAXPROCS(0),
			tick.Microseconds(),
			minBatchDur,
			rustVerified,
		)
	}

	// 1. Machine memcpy calibration floor (359,042-byte bus_1k SVG, Handoff §1).
	if wantMode("calibration") {
		src := expectedSVGs["bus_1k"]
		dst := make([]byte, len(src))
		copy(dst, src)
		calSamples := max(*samplesFlag, 101)
		res := measureRow(
			"calibration",
			"memcpy_359k",
			"memcpy 359,042B hot buffers",
			len(src),
			calSamples,
			minBatchDur,
			64,
			true,
			func() int {
				n := copy(dst, src)
				sinkByte ^= dst[0] ^ dst[n-1]
				return n
			},
		)
		if !bytes.Equal(dst, src) {
			fmt.Fprintln(os.Stderr, "memcpy calibration verification failed")
			os.Exit(1)
		}
		sinkBytes = dst
		printRow(res, *jsonFlag)
	}

	// 2. Library modes: one-shot (warm buf), one-shot (fresh buf), retained, convert.
	for _, wl := range wls {
		src := wl.source
		expSVG := expectedSVGs[wl.id]

		if wantMode("oneshot-warm") {
			var buf []byte
			if err := tgw.RenderInto(src, &buf); err != nil {
				panic(err)
			}
			res := measureRow(
				"oneshot-warm",
				wl.id,
				wl.name,
				len(expSVG),
				*samplesFlag,
				minBatchDur,
				1,
				true,
				func() int {
					if err := tgw.RenderInto(src, &buf); err != nil {
						panic(err)
					}
					if len(buf) > 0 {
						sinkByte ^= buf[0] ^ buf[len(buf)-1]
					}
					return len(buf)
				},
			)
			if !bytes.Equal(buf, expSVG) {
				fmt.Fprintf(os.Stderr, "%s oneshot-warm post-check mismatch\n", wl.id)
				os.Exit(1)
			}
			printRow(res, *jsonFlag)
		}

		if wantMode("oneshot-fresh") {
			var got string
			res := measureRow(
				"oneshot-fresh",
				wl.id,
				wl.name,
				len(expSVG),
				*samplesFlag,
				minBatchDur,
				1,
				true,
				func() int {
					var err error
					got, err = tgw.Render(src)
					if err != nil {
						panic(err)
					}
					sinkStr = got
					return len(got)
				},
			)
			if got != string(expSVG) {
				fmt.Fprintf(os.Stderr, "%s oneshot-fresh post-check mismatch\n", wl.id)
				os.Exit(1)
			}
			printRow(res, *jsonFlag)
		}

		if wantMode("retained") {
			diagram, err := tgw.Parse(src)
			if err != nil {
				panic(err)
			}
			var buf []byte
			if err := diagram.RenderInto(&buf); err != nil {
				panic(err)
			}
			res := measureRow(
				"retained",
				wl.id,
				wl.name,
				len(expSVG),
				*samplesFlag,
				minBatchDur,
				1,
				true,
				func() int {
					if err := diagram.RenderInto(&buf); err != nil {
						panic(err)
					}
					if len(buf) > 0 {
						sinkByte ^= buf[0] ^ buf[len(buf)-1]
					}
					return len(buf)
				},
			)
			if !bytes.Equal(buf, expSVG) {
				fmt.Fprintf(os.Stderr, "%s retained post-check mismatch\n", wl.id)
				os.Exit(1)
			}
			printRow(res, *jsonFlag)
		}

		if wantMode("convert") {
			expConv, err := tgw.ToTGW(src)
			if err != nil {
				panic(err)
			}
			var got string
			res := measureRow(
				"convert",
				wl.id,
				wl.name,
				len(expConv),
				*samplesFlag,
				minBatchDur,
				1,
				true,
				func() int {
					var err error
					got, err = tgw.ToTGW(src)
					if err != nil {
						panic(err)
					}
					sinkStr = got
					return len(got)
				},
			)
			if got != expConv {
				fmt.Fprintf(os.Stderr, "%s convert post-check mismatch\n", wl.id)
				os.Exit(1)
			}
			printRow(res, *jsonFlag)
		}
	}

	// 3. Fresh-process CLI-to-file mode (opt-in via -mode=cli).
	if wantMode("cli") {
		tmpDir, err := os.MkdirTemp("", "tgw-cli-bench-*")
		if err != nil {
			fmt.Fprintf(os.Stderr, "mkdirtemp: %v\n", err)
			os.Exit(1)
		}
		defer os.RemoveAll(tmpDir)

		goBin := *goBinFlag
		if goBin == "" {
			name := "tgw-go"
			if runtime.GOOS == "windows" {
				name += ".exe"
			}
			goBin = filepath.Join(tmpDir, name)
			cmd := exec.Command("go", "build", "-ldflags=-s -w", "-o", goBin, "./cmd/tgw")
			if out, err := cmd.CombinedOutput(); err != nil {
				fmt.Fprintf(os.Stderr, "build ./cmd/tgw: %v\n%s\n", err, out)
				os.Exit(1)
			}
		}

		cliSamples := max(15, *samplesFlag)
		for _, wl := range wls {
			inPath := filepath.Join(tmpDir, wl.id+".tgw")
			outPath := filepath.Join(tmpDir, wl.id+".svg")
			if err := os.WriteFile(inPath, []byte(wl.source), 0o644); err != nil {
				fmt.Fprintf(os.Stderr, "write %s: %v\n", inPath, err)
				os.Exit(1)
			}
			if out, err := exec.Command(goBin, inPath, "-o", outPath).CombinedOutput(); err != nil {
				fmt.Fprintf(os.Stderr, "cli warmup %s: %v\n%s\n", wl.id, err, out)
				os.Exit(1)
			}
			got, err := os.ReadFile(outPath)
			if err != nil {
				fmt.Fprintf(os.Stderr, "read %s: %v\n", outPath, err)
				os.Exit(1)
			}
			if !bytes.Equal(bytes.TrimSuffix(got, []byte("\n")), expectedSVGs[wl.id]) {
				fmt.Fprintf(os.Stderr, "cli output mismatch for %s\n", wl.id)
				os.Exit(1)
			}

			res := measureRow(
				"cli-to-file",
				wl.id,
				wl.name,
				len(expectedSVGs[wl.id]),
				cliSamples,
				minBatchDur,
				1,
				false,
				func() int {
					if err := exec.Command(goBin, inPath, "-o", outPath).Run(); err != nil {
						panic(err)
					}
					return len(expectedSVGs[wl.id])
				},
			)
			printRow(res, *jsonFlag)
		}
	}

	if !*jsonFlag {
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		if vmHWM, ok := readLinuxVmHWMKB(); ok {
			fmt.Printf("Memory: Go runtime Sys=%.2f MiB, HeapInuse=%.2f MiB, VmHWM=%.2f MiB\n",
				float64(ms.Sys)/(1024*1024),
				float64(ms.HeapInuse)/(1024*1024),
				float64(vmHWM)/1024.0,
			)
		} else {
			fmt.Printf("Memory: Go runtime Sys=%.2f MiB, HeapInuse=%.2f MiB (use OS harness for process PeakWorkingSet64)\n",
				float64(ms.Sys)/(1024*1024),
				float64(ms.HeapInuse)/(1024*1024),
			)
		}
	}
}

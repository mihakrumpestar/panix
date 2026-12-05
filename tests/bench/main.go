// Package main implements a benchmark comparison tool that discovers, runs,
// and renders Go benchmark results with multi-variant comparison.
//
// # Naming Convention
//
//	Benchmark_<Variant>__<Feature>    — variant of a benchmark
//	Benchmark__<Feature>              — unnamed/baseline variant
//
// The __ separator splits variant from feature name. All benchmarks sharing
// the same feature name are grouped for comparison, regardless of variant count.
//
// # Sorting
//
// Variant columns are sorted by overall performance. For each feature, every
// variant's time is divided by the fastest time for that feature, producing a
// ratio (1.0 = fastest). The sum of ratios across all features is the
// totalRatio (lower is better). Columns are ordered by ascending totalRatio,
// so the best overall variant appears first.
//
// The header shows the overall multiplier relative to the best variant:
//
//	VariantName +0.15×    — 15% worse cumulative performance than best
//
// # Output Format
//
// One table per package. Each cell shows time, bytes/allocs in parens, and
// ratio vs the leftmost (best overall) variant as base:
//
//	668 ns (0 B, 0)           — base variant, no ratio shown
//	685 ns (0 B, 0) +1.03×    — 1.03× slower than base
//	550 ns (0 B, 0) −1.21×    — 1.21× faster than base (reciprocal)
//
// "-" means no benchmark exists for that variant/feature pair.
//
// # Usage
//
//	go run ./tests/bench/ [flags] [packages...]
//	  -benchtime duration   per benchmark (default 1s)
package main

import (
	"bufio"
	"bytes"
	"context"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/pkg/errors"
)

var benchLineRe = regexp.MustCompile(`^Benchmark(\S+?)-\d+\s+\d+\s+([\d.]+)\s+ns/op(?:\s+([\d.]+)\s+B/op\s+(\d+)\s+allocs/op)?`)
var metaLineRe = regexp.MustCompile(`^(goos|goarch|pkg|cpu|benchtime|timestamp):\s+(.+?)\s*$`)

type bench struct {
	name, pkg string
	ns        float64
	bytes     float64
	allocs    int
}

type env struct{ goos, goarch, cpu, benchtime, timestamp string }

// packageFeatures indexes benchmarks by feature, then by variant.
type packageFeatures map[string]map[string]bench

// parseName extracts (feature, variant) from a benchmark name.
// "Foo__Bar" → (feature="Bar", variant="Foo")
// "__Bar"    → (feature="Bar", variant="")
// "NoDunder" → (feature="NoDunder", variant="")
//
// Sub-benchmark paths are stripped: "BufTypes/ByteSliceSlice__WriteLine"
// becomes variant="ByteSliceSlice", feature="WriteLine".
func parseName(name string) (string, string) {
	if idx := strings.LastIndex(name, "/"); idx >= 0 {
		name = name[idx+1:]
	}

	before, after, ok := strings.Cut(name, "__")
	if !ok {
		return name, ""
	}

	if before == "" {
		return after, ""
	}

	return after, before
}

// displayVariant returns the human-readable name for a variant.
func displayVariant(v string) string {
	if v == "" {
		return "Ours"
	}

	return strings.TrimPrefix(v, "_")
}

func abbrevPkg(pkg string) string {
	return "./" + strings.TrimPrefix(pkg, "github.com/mihakrumpestar/panix/")
}

func parse(data []byte) ([]bench, env, bool) {
	var (
		benchmarks []bench
		envInfo    env
		curPkg     string
	)

	has := false

	setMeta := map[string]func(string){
		"goos":      func(v string) { envInfo.goos = v },
		"goarch":    func(v string) { envInfo.goarch = v },
		"cpu":       func(v string) { envInfo.cpu = v },
		"pkg":       func(v string) { curPkg = v },
		"benchtime": func(v string) { envInfo.benchtime = v },
		"timestamp": func(v string) { envInfo.timestamp = v },
	}

	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if match := metaLineRe.FindStringSubmatch(line); match != nil {
			if fn, ok := setMeta[match[1]]; ok {
				fn(match[2])
			}

			continue
		}

		if match := benchLineRe.FindStringSubmatch(line); match != nil {
			has = true
			ns, _ := strconv.ParseFloat(match[2], 64)
			b, _ := strconv.ParseFloat(match[3], 64)
			a, _ := strconv.Atoi(match[4])
			benchmarks = append(benchmarks, bench{match[1], curPkg, ns, b, a})
		}
	}

	if envInfo.timestamp == "" {
		envInfo.timestamp = time.Now().UTC().Format(time.RFC3339)
	}

	return benchmarks, envInfo, has
}

func groupVariants(benchmarks []bench) map[string]packageFeatures {
	groups := map[string]packageFeatures{}
	for _, bch := range benchmarks {
		features := groups[bch.pkg]
		if features == nil {
			features = packageFeatures{}
			groups[bch.pkg] = features
		}

		feature, variant := parseName(bch.name)

		variants := features[feature]
		if variants == nil {
			variants = map[string]bench{}
			features[feature] = variants
		}

		variants[variant] = bch
	}

	return groups
}

//nolint:mnd
func fmtNs(nanos float64) string {
	switch {
	case nanos < 1:
		return fmt.Sprintf("%.2f ns", nanos)
	case nanos < 999.5:
		return fmt.Sprintf("%.0f ns", nanos)
	case nanos < 1e6:
		return fmt.Sprintf("%.1f µs", nanos/1e3)
	case nanos < 1e9:
		return fmt.Sprintf("%.1f ms", nanos/1e6)
	default:
		return fmt.Sprintf("%.2f s", nanos/1e9)
	}
}

//nolint:mnd
func fmtBytes(bytes float64) string {
	switch {
	case bytes < 1024:
		return fmt.Sprintf("%.0f B", bytes)
	case bytes < 1024*1024:
		return fmt.Sprintf("%.1f KB", bytes/1024)
	default:
		return fmt.Sprintf("%.1f MB", bytes/(1024*1024))
	}
}

//nolint:mnd
func fmtVsBase(baseNs, ns float64) string {
	if baseNs == 0 || ns == 0 {
		return ""
	}

	ratio := ns / baseNs
	switch {
	case ratio < 0.001:
		return fmt.Sprintf("−%.0f×", 1/ratio)
	case ratio < 0.995:
		return fmt.Sprintf("−%.2f×", 1/ratio)
	case ratio < 1.005:
		return ""
	case ratio < 10:
		return fmt.Sprintf("+%.2f×", ratio)
	case ratio < 100:
		return fmt.Sprintf("+%.1f×", ratio)
	default:
		return fmt.Sprintf("+%.0f×", ratio)
	}
}

// ─── Comparison constants ───────────────────────────────────────────────────

const maxDurationNs = 1e18

const (
	nearEqualRatio  = 1.005
	slowRatio       = 10
	muchSlowerRatio = 100
)

//nolint:cyclop,gocognit,gocyclo,funlen,maintidx // table formatting is inherently branchy
func printMultiVariantTable(writer io.Writer, pkg string, groups packageFeatures) {
	if len(groups) == 0 {
		return
	}

	features := slices.Sorted(maps.Keys(groups))

	// Score each variant: totalRatio = sum of (variant_ns / fastest_ns)
	// across features (lower is better).
	scores := map[string]float64{}

	for _, feature := range features {
		variants := groups[feature]
		fastestNs := maxDurationNs

		for _, bch := range variants {
			if bch.ns < fastestNs {
				fastestNs = bch.ns
			}
		}

		if fastestNs == 0 {
			fastestNs = 1
		}

		for variant, bch := range variants {
			scores[variant] += bch.ns / fastestNs
		}
	}

	allVariants := make([]string, 0, len(scores))
	for variant := range scores {
		allVariants = append(allVariants, variant)
	}

	sort.Slice(allVariants, func(i, j int) bool {
		return scores[allVariants[i]] < scores[allVariants[j]]
	})

	bestRatio := scores[allVariants[0]]
	if bestRatio == 0 {
		bestRatio = 1
	}

	cols := 1 + len(allVariants)
	hdr := make([]string, cols)
	widths := make([]int, cols)
	hdr[0] = "Feature"
	widths[0] = len(hdr[0])

	for idx, variant := range allVariants {
		name := displayVariant(variant)

		ratio := scores[variant] / bestRatio
		switch {
		case ratio < nearEqualRatio:
		case ratio < slowRatio:
			name += fmt.Sprintf(" +%.2f×", ratio-1)
		case ratio < muchSlowerRatio:
			name += fmt.Sprintf(" +%.1f×", ratio-1)
		default:
			name += fmt.Sprintf(" +%.0f×", ratio-1)
		}

		hdr[idx+1] = name
		widths[idx+1] = len(name)
	}

	rows := make([][]string, 0, len(features))
	for _, feature := range features {
		variants := groups[feature]
		baseNs := variants[allVariants[0]].ns

		cells := make([]string, cols)
		cells[0] = feature
		widths[0] = max(widths[0], len(feature))

		for idx, variant := range allVariants {
			cell := "-"
			if bch, ok := variants[variant]; ok {
				cell = fmt.Sprintf("%s (%s, %d)", fmtNs(bch.ns), fmtBytes(bch.bytes), bch.allocs)

				if vs := fmtVsBase(baseNs, bch.ns); vs != "" {
					cell += " " + vs
				}
			}

			cells[idx+1] = cell
			widths[idx+1] = max(widths[idx+1], len(cell))
		}

		rows = append(rows, cells)
	}

	printRow := func(row []string) {
		parts := make([]string, len(row))

		parts[0] = fmt.Sprintf("%-*s", widths[0], row[0])
		for i, cell := range row[1:] {
			parts[i+1] = fmt.Sprintf("%*s", widths[i+1], cell)
		}

		_, _ = fmt.Fprintln(writer, "  "+strings.Join(parts, " │ "))
	}

	_, _ = fmt.Fprintf(writer, "\n  %s\n\n", abbrevPkg(pkg))

	printRow(hdr)

	sep := make([]string, cols)
	for idx, width := range widths {
		sep[idx] = strings.Repeat("─", width)
	}

	_, _ = fmt.Fprintln(writer, "  "+strings.Join(sep, "─┼─"))

	for _, row := range rows {
		printRow(row)
	}
}

func printFooter(writer io.Writer, envInfo env) {
	sysParts := []string{"goos: " + envInfo.goos, "goarch: " + envInfo.goarch}
	if envInfo.cpu != "" {
		sysParts = append(sysParts, "cpu: "+envInfo.cpu)
	}

	_, _ = fmt.Fprintf(writer, "\n  %s\n", strings.Join(sysParts, "  "))

	if envInfo.benchtime != "" {
		_, _ = fmt.Fprintf(writer, "  benchtime: %s\n", envInfo.benchtime)
	}

	if envInfo.timestamp != "" {
		t, parseErr := time.Parse(time.RFC3339, envInfo.timestamp)

		ts := envInfo.timestamp
		if parseErr == nil {
			ts = t.Format("2006-01-02 15:04:05")
		}

		_, _ = fmt.Fprintf(writer, "  ran: %s\n", ts)
	}
}

func runBenchmarks(ctx context.Context, pkgs []string, benchtime string) []byte {
	results := make([][]byte, len(pkgs))

	for idx, pkg := range pkgs {
		cmd := exec.CommandContext(ctx, "go", "test", "-bench=.", "-benchmem", "-count=1", "-run=^$", "-benchtime="+benchtime, pkg) //nolint:gosec

		var buf bytes.Buffer

		cmd.Stdout = &buf
		_ = cmd.Run()

		results[idx] = buf.Bytes()
	}

	var combined bytes.Buffer
	fmt.Fprintf(&combined, "benchtime: %s\ntimestamp: %s\n", benchtime, time.Now().UTC().Format(time.RFC3339))

	for _, data := range results {
		combined.Write(data)
	}

	return combined.Bytes()
}

func resolvePkgs(ctx context.Context, patterns []string) ([]string, error) {
	if len(patterns) == 0 {
		patterns = []string{"./..."}
	}

	args := append([]string{"list"}, patterns...)

	out, err := exec.CommandContext(ctx, "go", args...).Output() //nolint:gosec
	if err != nil {
		return nil, errors.Wrap(err, "go list")
	}

	var pkgs []string

	for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
		if line != "" {
			pkgs = append(pkgs, line)
		}
	}

	return pkgs, nil
}

func run() error {
	benchtime := flag.String("benchtime", "1s", "benchmark duration per function")
	outFile := flag.String("out", "tests/bench/results.txt", "output file path (empty to skip file)")

	flag.Parse()

	pkgs, err := resolvePkgs(context.Background(), flag.Args())
	if err != nil {
		return err
	}

	data := runBenchmarks(context.Background(), pkgs, *benchtime)

	benchmarks, envInfo, has := parse(data)
	if !has {
		fmt.Println("No benchmarks found")

		return nil
	}

	groups := groupVariants(benchmarks)

	// Write to both stdout and file
	var writers = []io.Writer{os.Stdout}

	if *outFile != "" {
		//nolint:gosec,mnd // G301: standard directory permissions
		mkdirErr := os.MkdirAll(strings.TrimSuffix(*outFile, "/"+filepath.Base(*outFile)), 0o755)
		if mkdirErr != nil {
			return errors.Wrap(mkdirErr, "create output dir")
		}

		var file *os.File

		file, err = os.Create(*outFile)
		if err != nil {
			return errors.Wrap(err, "create output file")
		}

		defer func() { _ = file.Close() }()

		writers = append(writers, file)
	}

	writer := io.MultiWriter(writers...)

	for _, pkg := range slices.Sorted(maps.Keys(groups)) {
		printMultiVariantTable(writer, pkg, groups[pkg])
	}

	printFooter(writer, envInfo)

	return nil
}

func main() {
	err := run()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

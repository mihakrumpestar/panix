package badge

import (
	"encoding/json/v2"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"

	"github.com/boyter/scc/v3/processor"
	"github.com/narqo/go-badge"
	"github.com/pkg/errors"
)

type langCode struct {
	Code int64  `json:"Code"`
	Name string `json:"Name"`
}

func LocBadge() error {
	workDir, err := os.Getwd()
	if err != nil {
		return errors.Wrap(err, "get working directory")
	}

	tmp, err := os.CreateTemp("", "scc-*.json")
	if err != nil {
		return errors.Wrap(err, "create temp file")
	}

	defer os.Remove(tmp.Name()) //nolint:errcheck
	defer tmp.Close()           //nolint:errcheck

	scanSCC(filepath.Join(workDir, ".."), tmp)

	_, err = tmp.Seek(0, io.SeekStart)
	if err != nil {
		return errors.Wrap(err, "read scc output")
	}

	out, err := io.ReadAll(tmp)
	if err != nil {
		return errors.Wrap(err, "read scc output")
	}

	var langs []langCode

	err = json.Unmarshal(out, &langs)
	if err != nil {
		return errors.Wrap(err, "unmarshal scc output")
	}

	var total int64

	for _, lang := range langs {
		switch lang.Name {
		case "Go", "Nix":
			total += lang.Code
		}
	}

	file, err := os.Create(filepath.Join(workDir, "loc.svg")) //nolint:gosec
	if err != nil {
		return errors.Wrap(err, "create loc.svg")
	}
	defer file.Close() //nolint:errcheck

	return errors.Wrap(badge.Render("loc", humanInt(total), badge.Color("#5277C3"), file), "render badge")
}

func scanSCC(root string, output *os.File) {
	stdout := os.Stdout
	paths, format, fileOutput := processor.DirFilePaths, processor.Format, processor.FileOutput

	defer func() {
		os.Stdout = stdout
		processor.DirFilePaths, processor.Format, processor.FileOutput = paths, format, fileOutput
	}()

	processor.DirFilePaths, processor.Format, processor.FileOutput = []string{root}, "json", ""

	// With the default logging settings, SCC writes only JSON to stdout.
	os.Stdout = output

	processor.Process()
}

func humanInt(num int64) string {
	switch {
	case num >= 1_000_000: //nolint:mnd
		return fmt.Sprintf("%.1fM", float64(num)/1e6) //nolint:mnd
	case num >= 1_000: //nolint:mnd
		return fmt.Sprintf("%.1fK", float64(num)/1e3) //nolint:mnd
	default:
		return strconv.FormatInt(num, 10)
	}
}

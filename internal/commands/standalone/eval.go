package commands_standalone

import (
	"os"
	"path/filepath"

	"github.com/alecthomas/kong"
	"github.com/mihakrumpestar/panix/internal/config"
	"github.com/mihakrumpestar/panix/internal/config/filepermissions"
	"github.com/mihakrumpestar/panix/internal/config/flags"
	"github.com/mihakrumpestar/panix/internal/config/tree/fleet"
	"github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/pkg/jsonx"
	"github.com/pkg/errors"
)

type ConfigCmd struct {
	Eval ConfigEvalCmd `cmd:"" help:"Validate the project config and output the resolved JSON"`
}

type ConfigEvalCmd struct {
	OutputFlag

	flags.ConfigFlags
	flags.EvalFlags
	flags.Logging
	flags.Tui     `embed:"" prefix:"tui."`
	flags.Runtime `embed:"" prefix:"runtime."`
}

func (c *ConfigEvalCmd) Run(ctx *kong.Context) error {
	conf, err := config.LoadConfig(flags.NewArgs(ctx, c.Config, 0), true)
	if err != nil {
		return errors.Wrap(err, "evaluation failed")
	}

	report := struct {
		Flags       flags.Flags                   `json:"flags"`
		Fleet       *fleet.Fleet                  `json:"fleet"`
		OutputTypes installable.CustomOutputTypes `json:"output_types,omitempty"`
	}{
		Flags:       conf.Flags,
		Fleet:       conf.Fleet,
		OutputTypes: conf.OutputTypes,
	}

	return writeEvalReport(c.Output, report)
}

func writeEvalReport(path string, report any) error {
	if path == "-" {
		return errors.Wrap(jsonx.Encode(report, os.Stdout), "failed to write eval report")
	}

	err := os.MkdirAll(filepath.Dir(path), filepermissions.DefaultDirPermissions)
	if err != nil {
		return errors.Wrap(err, "failed to create eval output directory")
	}

	//nolint:gosec // The user selects the eval output path.
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, filepermissions.PrivateFilePermissions)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return errors.Errorf("eval output %q already exists; choose a new file", path)
		}

		return errors.Wrap(err, "failed to create eval output")
	}

	err = jsonx.Encode(report, file)
	closeErr := file.Close()

	if err != nil {
		return errors.Wrap(err, "failed to write eval report")
	}

	return errors.Wrap(closeErr, "failed to close eval output")
}

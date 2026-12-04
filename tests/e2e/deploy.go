package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/pkg/errors"
)

const (
	panixDeploySubcommand  = "deploy"
	panixSecretsSubcommand = "secrets"
)

type panixConfig struct {
	path  string
	phase deployPhase
}

type panixFixtureInputs struct {
	Phase                   deployPhase `json:"phase"`
	Scope                   testScope   `json:"scope"`
	E2EDir                  string      `json:"e2eDir"`
	KeyPath                 string      `json:"keyPath"`
	KexecInstallerPath      string      `json:"kexecInstallerPath"`
	NixInstallerPath        string      `json:"nixInstallerPath"`
	ISOHardwareConfigPath   string      `json:"isoHardwareConfigPath"`
	KexecHardwareConfigPath string      `json:"kexecHardwareConfigPath"`
}

//go:embed testdata/panix.nix
var panixFixture []byte

// withPanixConfig stages the module and its inputs together because restricted
// eval can read files in the config directory but cannot read environment vars.
func withPanixConfig(inputs panixFixtureInputs, run func(panixConfig) error) error {
	dir, err := os.MkdirTemp("", "panix-e2e-config-")
	if err != nil {
		return errors.Wrap(err, "create e2e config directory")
	}

	defer func() { _ = os.RemoveAll(dir) }()

	data, err := json.Marshal(struct {
		panixFixtureInputs

		Ports map[string]int `json:"ports"`
	}{panixFixtureInputs: inputs, Ports: fixturePorts()})
	if err != nil {
		return errors.Wrap(err, "encode e2e fixture inputs")
	}

	err = os.WriteFile(filepath.Join(dir, "fixture-input.json"), data, filePerm)
	if err != nil {
		return errors.Wrap(err, "write e2e fixture inputs")
	}

	path := filepath.Join(dir, "panix.nix")

	err = os.WriteFile(path, panixFixture, filePerm)
	if err != nil {
		return errors.Wrap(err, "stage e2e config module")
	}

	return run(panixConfig{path: path, phase: inputs.Phase})
}

func runPanixCommandWithArgs(subcommand string, config panixConfig, extraArgs []string) error {
	return runPanixCommandWithOutput(subcommand, config, extraArgs, os.Stdout, os.Stderr)
}

func runPanixDeployToLog(config panixConfig, extraArgs []string, outputPath string) error {
	output, err := os.OpenFile(outputPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, filePerm) //nolint:gosec // harness-owned diagnostic log
	if err != nil {
		return errors.Wrap(err, "open deploy output log")
	}

	defer closeWithoutErrCheck(output)

	return runPanixCommandWithOutput(panixDeploySubcommand, config, extraArgs, output, output)
}

func runPanixCommandWithOutput(subcommand string, config panixConfig, extraArgs []string, stdout, stderr io.Writer) error {
	stopSequentialMgr()

	root := findProjectRoot()
	bin, cmdArgs := panixExecArgs(root)
	panixLogPath := filepath.Join(logDirPath, "panix-"+string(config.phase)+".log")

	cmdArgs = append(cmdArgs,
		subcommand, "-c", config.path,
		"--exit-on-complete",
		"--log", "--log-file", panixLogPath,
	)
	cmdArgs = append(cmdArgs, extraArgs...)

	cmd := exec.CommandContext(context.Background(), bin, cmdArgs...) //nolint:gosec
	cmd.Dir = root

	cmd.Stdin = os.Stdin
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	return errors.Wrap(cmd.Run(), "run panix")
}

func panixExecArgs(root string) (string, []string) {
	if bin := os.Getenv("PANIX_BIN"); bin != "" {
		return bin, nil
	}

	return "go", []string{"run", root + "/cmd/panix"}
}

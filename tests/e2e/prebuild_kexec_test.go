package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const prebuildNixStub = `#!/bin/sh
printf '%s\n' call "$@" >> "$NIX_CALLS"
for arg do
	if [ "$arg" = --out-link ]; then
		printf '%s\n' 'prebuild stdout'
		exit "$NIX_PREBUILD_STATUS"
	fi
done
printf '%s\n' /nix/store/offline-output
`

func TestKexecPrebuild(t *testing.T) {
	t.Parallel()

	const build = "path:/fixture with spaces/testflakes#nixosConfigurations.test-vm-kexec.config.system.build."

	for _, tt := range []struct {
		name        string
		target      string
		warms       bool
		prebuildErr int
	}{
		{name: "before disko", target: build + "diskoScript", warms: true},
		{name: "system build stays offline", target: build + "toplevel"},
		{name: "failed warmup stops disko", target: build + "diskoScript", warms: true, prebuildErr: 19},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			callsFile := filepath.Join(dir, "calls")
			root := filepath.Join(dir, "closure root")
			require.NoError(t, os.WriteFile(filepath.Join(dir, "nix"), []byte(prebuildNixStub), 0o700)) //nolint:gosec // test executable

			flags := []string{"--no-link", "--print-out-paths", "--option", "eval-cache", "false", "--offline", tt.target}
			args := append([]string{filepath.Join("testdata", "prebuild-kexec.sh"), root}, flags...)
			cmd := exec.CommandContext(t.Context(), "sh", args...) //nolint:gosec // test argv

			cmd.Env = append(os.Environ(),
				"PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"),
				"NIX_CALLS="+callsFile,
				"NIX_PREBUILD_STATUS="+strconv.Itoa(tt.prebuildErr),
			)

			output, err := cmd.Output()

			var want []string
			if tt.warms {
				want = []string{
					"call", "build", "--extra-experimental-features", "nix-command flakes",
					"--option", "eval-cache", "false", "--option", "substitute", "true",
					"--out-link", root, build + "toplevel", build + "diskoScript",
				}
			}

			if tt.prebuildErr == 0 {
				require.NoError(t, err)
				assert.Equal(t, "/nix/store/offline-output\n", string(output))

				want = append(append(want, "call", "build"), flags...)
			} else {
				var exitErr *exec.ExitError

				require.ErrorAs(t, err, &exitErr)
				assert.Equal(t, tt.prebuildErr, exitErr.ExitCode())
				assert.Empty(t, output)
			}

			calls, err := os.ReadFile(callsFile) //nolint:gosec // test-owned argv log
			require.NoError(t, err)
			assert.Equal(t, strings.Join(want, "\n")+"\n", string(calls))
		})
	}
}

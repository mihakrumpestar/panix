package main

import (
	"context"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHarnessCLIProcess(t *testing.T) {
	t.Parallel()

	if os.Getenv("PANIX_E2E_TEST_ENTRYPOINT") != "1" {
		return
	}

	args := flag.Args()
	flag.CommandLine = flag.NewFlagSet("panix-e2e", flag.ExitOnError)

	os.Args = append(os.Args[:1:1], args...)

	main()
}

func TestHarnessRejectsInvalidSelectorsBeforeStartup(t *testing.T) {
	t.Parallel()

	bin, err := os.Executable()
	require.NoError(t, err)

	for _, tt := range []struct {
		name string
		args []string
		want string
	}{
		{
			name: "empty remote deploy",
			args: []string{"--test=remote", "--phase=deploy", "--deploy-type=home"},
			want: "--deploy-type=home requires --test=local or --test=both",
		},
		{
			name: "remote all phases never deploy packages",
			args: []string{"--test=remote", "--deploy-type=packages"},
			want: "--deploy-type=packages requires --test=local or --test=both",
		},
		{
			name: "bootstrap cannot deploy packages",
			args: []string{"--phase=bootstrap", "--deploy-type=packages"},
			want: "--phase=bootstrap supports only --deploy-type=all or --deploy-type=nixos",
		},
		{
			name: "local NixOS needs bootstrap",
			args: []string{"--test=local", "--phase=deploy", "--deploy-type=nixos"},
			want: "--phase=deploy cannot deploy NixOS to fresh guests; use --phase=all",
		},
		{
			name: "deploy all includes NixOS",
			args: []string{"--phase=deploy"},
			want: "--phase=deploy cannot deploy NixOS to fresh guests; use --phase=all",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assertInvalidSelectors(t, bin, tt.args, tt.want)
		})
	}
}

func assertInvalidSelectors(t *testing.T, bin string, selectors []string, diagnostic string) {
	t.Helper()

	// A regression must not launch any real tools or touch the checkout.
	dir := t.TempDir()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	args := append([]string{"-test.run=^TestHarnessCLIProcess$", "--"}, selectors...)
	cmd := exec.CommandContext(ctx, bin, args...) //nolint:gosec // re-exec test binary
	cmd.Dir = dir
	cmd.Env = []string{"PATH=" + dir, "PANIX_E2E_TEST_ENTRYPOINT=1"}

	output, cmdErr := cmd.CombinedOutput()

	var exitErr *exec.ExitError

	require.ErrorAs(t, cmdErr, &exitErr)
	assert.Equal(t, 1, exitErr.ExitCode(), string(output))
	assert.Contains(t, string(output), diagnostic)
	assert.NotContains(t, string(output), "start nix cache server")

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Empty(t, entries, "invalid selectors must not write logs, cache, or a badge")
}

//nolint:paralleltest // Scenario flags and the working directory are process-wide.
func TestScenarioOnlyWritesFullRunBadge(t *testing.T) {
	oldScope, oldPhase, oldType := testScopeFlag, phaseFlag, deployTypeFlag

	t.Cleanup(func() { testScopeFlag, phaseFlag, deployTypeFlag = oldScope, oldPhase, oldType })

	for _, tt := range []struct {
		name  string
		scope testScope
		phase deployPhase
		typ   deployType
		full  bool
	}{
		{"full", testScopeBoth, phaseAll, deployAll, true},
		{"local only", testScopeLocal, phaseAll, deployAll, false},
		{"bootstrap only", testScopeBoth, phaseBootstrap, deployAll, false},
		{"NixOS only", testScopeBoth, phaseAll, deployNixos, false},
		{"deploy home", testScopeBoth, phaseDeploy, deployHome, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			testScopeFlag, phaseFlag, deployTypeFlag = tt.scope, tt.phase, tt.typ

			for _, outcome := range []struct {
				status string
				err    error
			}{
				{"passing", nil},
				{"failing", os.ErrInvalid},
			} {
				t.Run(outcome.status, func(t *testing.T) {
					assertScenarioBadge(t, outcome.status, outcome.err, tt.full)
				})
			}
		})
	}
}

func assertScenarioBadge(t *testing.T, status string, runErr error, full bool) {
	t.Helper()

	dir := t.TempDir()
	t.Chdir(dir)

	const previous = "<svg>existing overall badge</svg>"

	path := filepath.Join(dir, "gen", "e2e.svg")
	require.NoError(t, os.Mkdir(filepath.Dir(path), dirPerm))
	require.NoError(t, os.WriteFile(path, []byte(previous), filePerm))

	called := false
	err := runScenario(func() error {
		called = true

		return runErr
	})

	assert.True(t, called, "supported selectors should run")
	require.ErrorIs(t, err, runErr)

	badge, err := os.ReadFile(path) //nolint:gosec // test-owned badge
	require.NoError(t, err)

	if full {
		assert.Contains(t, string(badge), status+" | ")
	} else {
		assert.Equal(t, previous, string(badge))
	}
}

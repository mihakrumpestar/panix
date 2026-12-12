package flags

import (
	"bytes"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/alecthomas/kong"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mihakrumpestar/panix/internal/phase"
	"github.com/mihakrumpestar/panix/pkg/jsonx"
)

func TestOnlyInvocationFlagsHaveParserDefaults(t *testing.T) {
	t.Parallel()

	var cli Flags

	parser := kong.Must(&cli)

	_, err := parser.Parse(nil)
	require.NoError(t, err)

	assert.Equal(t, "panix.nix", cli.Config)
	assert.Equal(t, -1, cli.Generation)
	assert.Empty(t, cli.OutLinksDir)
	assert.Zero(t, cli.Timeout)
	assert.Empty(t, cli.Tui)
	assert.Empty(t, cli.Snapshot)
	assert.Empty(t, cli.Runtime)
	assert.Empty(t, cli.Logging)
}

//nolint:paralleltest // Kong reads the process environment
func TestNewArgsInvocationFlags(t *testing.T) {
	clearPanixEnv(t)

	tests := []struct {
		name       string
		args       []string
		withEnv    bool
		wantConfig string
		wantGen    int
	}{
		{
			name: "rollback defaults", args: []string{"rollback"},
			wantConfig: "panix.nix", wantGen: -1,
		},
		{
			name: "rollback env", args: []string{"rollback"}, withEnv: true,
			wantConfig: "env.nix", wantGen: 12,
		},
		{
			name: "rollback CLI beats env", args: []string{"rollback", "-csite.nix", "--gen=3", "--gen=0"}, withEnv: true,
			wantConfig: "site.nix", wantGen: 0,
		},
		{
			name: "build ignores rollback env", args: []string{"build"}, withEnv: true,
			wantConfig: "env.nix", wantGen: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.withEnv {
				t.Setenv("PANIX_CONFIG", "env.nix")
				t.Setenv("PANIX_GEN", "12")
			}

			var cli struct {
				Build    WorkflowFlags `cmd:""`
				Rollback struct {
					RollbackFlags
					WorkflowFlags
				} `cmd:""`
			}

			parser := kong.Must(&cli, kong.DefaultEnvars(EnvPrefix))
			ctx, err := parser.Parse(tt.args)
			require.NoError(t, err)

			args := NewArgs(ctx)

			assert.Equal(t, tt.wantConfig, args.Config)
			assert.Equal(t, tt.wantGen, args.Generation)
			assert.Empty(t, args.overrides, "invocation flags are not workflow overrides")
		})
	}
}

//nolint:paralleltest // Kong reads the process environment.
func TestNewArgsTagOverridePresence(t *testing.T) {
	clearPanixEnv(t)

	tests := []struct {
		name string
		args []string
		env  *string
		want []string
	}{
		{name: "absent", args: []string{"build"}},
		{name: "empty environment value", args: []string{"build"}, env: new(""), want: []string{}},
		{name: "empty CLI value beats environment", args: []string{"build", "--tags="}, env: new("env"), want: []string{}},
		{
			name: "repeated CLI flags beat environment", args: []string{"build", "-tstage,canary", "--tags=local"},
			env: new("env,shared"), want: []string{"stage", "canary", "local"},
		},
		{name: "command without tags ignores environment", args: []string{"replay"}, env: new("env")},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.env != nil {
				t.Setenv("PANIX_TAGS", *tt.env)
			}

			var cli struct {
				Build  WorkflowFlags `cmd:""`
				Replay struct{}      `cmd:""`
			}

			parser := kong.Must(&cli, kong.DefaultEnvars(EnvPrefix))
			ctx, err := parser.Parse(tt.args)
			require.NoError(t, err)

			args := NewArgs(ctx)
			assert.Equal(t, tt.want, args.TagOverride)
			assert.NotContains(t, args.overrides, "tags")
		})
	}
}

func TestResolveProjectFlags(t *testing.T) {
	t.Parallel()

	saved := decodeProjectFlags(t, `{
		"timeout": "1m15.25s",
		"tags": ["saved"],
		"skipPhases": ["build"],
		"activationMode": {"allTypes": "", "perType": {"nixosConfigurations": "test"}},
		"validate": {"flakes": true},
		"logging": {"progressInterval": "0s"},
		"runtime": {
			"disconnectTimeout": "5m",
			"reconnectTimeout": "10m",
			"sshReachabilityTimeout": "2s",
			"flakeValidationTimeout": "60s"
		},
		"snapshot": {"dir": "./snapshots"},
		"outLinksDir": "./builds",
		"tui": {"themesFile": "custom-themes.nix"},
		"profile": {"cpu": "./run.cpu"}
	}`)

	var cli Flags

	parser := kong.Must(&cli)
	ctx, err := parser.Parse([]string{"-csite.nix", "--gen=0"})
	require.NoError(t, err)

	args := NewArgs(ctx)
	effective := resolveFlags(t, saved, args)

	assert.Equal(t, "site.nix", args.Config)
	assert.Equal(t, "site.nix", effective.Config)
	assert.Zero(t, effective.Generation)
	assert.Equal(t, 75*time.Second+250*time.Millisecond, effective.Timeout.Duration())
	assert.Equal(t, []string{"saved"}, effective.Tags)
	assert.Equal(t, []phase.Phase{phase.Build}, effective.SkipPhases)
	assert.Equal(t, "test", effective.ActivationMode.Get("nixosConfigurations"))
	assert.True(t, effective.Validate.Flakes)
	require.NotNil(t, effective.Logging.ProgressInterval)
	assert.Zero(t, *effective.Logging.ProgressInterval)
	assert.Equal(t, 5*time.Minute, effective.Runtime.DisconnectTimeout.Duration())
	assert.Equal(t, 10*time.Minute, effective.Runtime.ReconnectTimeout.Duration())
	assert.Equal(t, 2*time.Second, effective.Runtime.SSHReachabilityTimeout.Duration())
	assert.Equal(t, time.Minute, effective.Runtime.FlakeValidationTimeout.Duration())
	assert.Equal(t, "./snapshots", effective.Snapshot.Dir)
	assert.Equal(t, "./builds", effective.OutLinksDir)
	assert.Equal(t, "custom-themes.nix", effective.Tui.ThemesFile)
	assert.Equal(t, "./run.cpu", effective.Profile.CPU)
}

//nolint:paralleltest // Kong reads the process environment
func TestResolveCLIAndEnvOverrides(t *testing.T) {
	clearPanixEnv(t)
	t.Setenv("PANIX_CONFIG", "env.nix")
	t.Setenv("PANIX_DRY_RUN", "true")
	t.Setenv("PANIX_RUNTIME_MAX_CONCURRENCY", "5")
	t.Setenv("PANIX_RUNTIME_SSH_REACHABILITY_TIMEOUT", "125ms")
	t.Setenv("PANIX_TAGS", "env,shared")
	t.Setenv("PANIX_SKIP_PHASES", "bootstrap")
	t.Setenv("PANIX_TIMEOUT", "1m")
	t.Setenv("PANIX_LOGGING_PROGRESS_INTERVAL", "3s")
	t.Setenv("PANIX_TUI_THEME", "")
	t.Setenv("PANIX_SNAPSHOT_ON_EXIT", "false")
	t.Setenv("PANIX_LOG_FILE", "env.log")
	t.Setenv("PANIX_OUTPUT_MODE", "json")

	saved := decodeProjectFlags(t, `{
		"dryRun": true,
		"runtime": {"maxConcurrency": 4, "sshReachabilityTimeout": "2s"},
		"tags": ["saved", "deprecated"],
		"skipPhases": ["build"],
		"timeout": "2h",
		"activationMode": {"perType": {"homeConfigurations": "switch"}},
		"tui": {"theme": "saved", "themesFile": "custom-themes.nix"},
		"snapshot": {"onExit": true},
		"logging": {"logFile": "saved.log", "progressInterval": "10s"},
		"output": "console"
	}`)

	var cli struct {
		Build WorkflowFlags `cmd:""`
	}

	parser := kong.Must(&cli, kong.DefaultEnvars(EnvPrefix))
	ctx, err := parser.Parse([]string{
		"build", "--dry-run=false", "--runtime.max-concurrency=0", "-tstage,canary", "--tags=local", "--skip-phases=",
		"--timeout=0s", "--logging.progress-interval=0s", "--activation-mode=nixosConfigurations=test",
		"--tui.themes-file=", "-dl",
	})
	require.NoError(t, err)

	effective := resolveFlags(t, saved, NewArgs(ctx))

	assert.Equal(t, "env.nix", effective.Config)
	assert.False(t, effective.DryRun)
	assert.Zero(t, effective.Runtime.MaxConcurrency)
	assert.Equal(t, 125*time.Millisecond, effective.Runtime.SSHReachabilityTimeout.Duration())
	assert.Equal(t, []string{"saved", "deprecated"}, effective.Tags, "Go does not reapply the override")
	assert.Empty(t, effective.SkipPhases)
	assert.Zero(t, effective.Timeout)
	require.NotNil(t, effective.Logging.ProgressInterval)
	assert.Zero(t, *effective.Logging.ProgressInterval)
	assert.Equal(t, "test", effective.ActivationMode.Get("nixosConfigurations"))
	assert.Empty(t, effective.ActivationMode.Get("homeConfigurations"))
	assert.Empty(t, effective.Tui.Theme)
	assert.Empty(t, effective.Tui.ThemesFile)
	assert.False(t, effective.Snapshot.OnExit)
	assert.Equal(t, "env.log", effective.Logging.LogFile)
	assert.Equal(t, OutputModeJSON, effective.Output)
	assert.True(t, effective.Logging.Debug)
	assert.True(t, effective.Logging.Log)
}

//nolint:paralleltest // Kong reads the process environment
func TestResolveEvalKeepsProjectOptionsOutsideCommandScope(t *testing.T) {
	clearPanixEnv(t)
	t.Setenv("PANIX_DRY_RUN", "false")
	t.Setenv("PANIX_OUTPUT_MODE", "json")
	t.Setenv("PANIX_GEN", "12")
	t.Setenv("PANIX_SNAPSHOT_ON_EXIT", "false")
	t.Setenv("PANIX_TAGS", "env-a,env-b")
	t.Setenv("PANIX_TIMEOUT", "30s")

	saved := decodeProjectFlags(t, `{
		"dryRun": true,
		"output": "console",
		"snapshot": {"onExit": true},
		"tags": ["saved"],
		"timeout": "2h",
		"validate": {"flakes": true}
	}`)

	var cli struct {
		Deploy   WorkflowFlags `cmd:""`
		Rollback Flags         `cmd:""`
		Eval     struct {
			ConfigFlags
			EvalFlags
			Logging
			Tui     `embed:"" prefix:"tui."`
			Runtime `embed:"" prefix:"runtime."`

			OutputFile string `name:"output" short:"o"`
		} `cmd:""`
	}

	parser := kong.Must(&cli, kong.DefaultEnvars(EnvPrefix))
	ctx, err := parser.Parse([]string{"eval", "-o", "out.json", "--validate.flakes=false"})
	require.NoError(t, err)

	args := NewArgs(ctx)
	effective := resolveFlags(t, saved, args)

	assert.Equal(t, "panix.nix", effective.Config)
	assert.Zero(t, effective.Generation)
	assert.True(t, effective.DryRun)
	assert.Equal(t, OutputModeConsole, effective.Output)
	assert.True(t, effective.Snapshot.OnExit)
	assert.Equal(t, []string{"env-a", "env-b"}, args.TagOverride)
	assert.Equal(t, []string{"saved"}, effective.Tags)
	assert.Equal(t, 30*time.Second, effective.Timeout.Duration())
	assert.False(t, effective.Validate.Flakes)
}

func TestProjectFlagsRejectsInvalidEvaluatorValues(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		data string
	}{
		{"invalid duration syntax", `{"timeout":"1 day"}`},
		{"fractional nanoseconds", `{"runtime":{"disconnectTimeout":1.5}}`},
		{"nanosecond overflow", `{"timeout":9223372036854775808}`},
		{"unknown logging field", `{"logging":{"typo":true}}`},
		{"unknown runtime field", `{"runtime":{"typo":"1s"}}`},
		{"invocation config file", `{"config":"other.nix"}`},
		{"invocation generation", `{"rollbackGeneration":4}`},
		{"old flag spelling", `{"skip_phases":["build"]}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var saved WorkflowOptions

			require.Error(t, jsonx.Decode([]byte(tt.data), &saved))
		})
	}
}

func TestSnapshotFlagsRoundTrip(t *testing.T) {
	t.Parallel()

	var effective Flags

	err := jsonx.Decode([]byte(`{
		"config": "panix.nix",
		"rollbackGeneration": -2,
		"timeout": 30000000000,
		"activationMode": {"allTypes": "", "perType": {"nixosConfigurations": "test"}},
		"logging": {"progressInterval": 0},
		"runtime": {"sshReachabilityTimeout": 2000000000}
	}`), &effective)
	require.NoError(t, err)

	assert.Equal(t, "panix.nix", effective.Config)
	assert.Equal(t, -2, effective.Generation)
	assert.Equal(t, 30*time.Second, effective.Timeout.Duration())
	assert.Equal(t, "test", effective.ActivationMode.Get("nixosConfigurations"))
	require.NotNil(t, effective.Logging.ProgressInterval)
	assert.Zero(t, *effective.Logging.ProgressInterval)
	assert.Equal(t, 2*time.Second, effective.Runtime.SSHReachabilityTimeout.Duration())

	var encoded bytes.Buffer

	require.NoError(t, jsonx.Encode(effective, &encoded))
	assert.Contains(t, encoded.String(), `"timeout": 30000000000`)
	assert.Contains(t, encoded.String(), `"progressInterval": 0`)
	assert.Contains(t, encoded.String(), `"sshReachabilityTimeout": 2000000000`)

	require.NoError(t, jsonx.Decode([]byte(`{
		"timeout": null,
		"logging": {"progressInterval": null},
		"runtime": {"reconnectTimeout": "10m"}
	}`), &effective))
	assert.Zero(t, effective.Timeout.Duration())
	assert.Equal(t, 10*time.Minute, effective.Runtime.ReconnectTimeout.Duration())
	assert.Nil(t, effective.Logging.ProgressInterval)

	encoded.Reset()
	require.NoError(t, jsonx.Encode(effective, &encoded))
	assert.NotContains(t, encoded.String(), `"timeout"`)
	assert.NotContains(t, encoded.String(), `"dryRun"`)
	assert.NotContains(t, encoded.String(), `"progressInterval"`)
}

func resolveFlags(t *testing.T, saved WorkflowOptions, args Args) Flags {
	t.Helper()

	effective, err := Resolve(saved, args)
	require.NoError(t, err)

	return effective
}

func decodeProjectFlags(t *testing.T, data string) WorkflowOptions {
	t.Helper()

	var saved WorkflowOptions

	err := jsonx.Decode([]byte(data), &saved)
	require.NoError(t, err)

	return saved
}

func clearPanixEnv(t *testing.T) {
	t.Helper()

	for _, variable := range os.Environ() {
		name, _, _ := strings.Cut(variable, "=")
		if strings.HasPrefix(name, EnvPrefix+"_") {
			t.Setenv(name, "")
			require.NoError(t, os.Unsetenv(name))
		}
	}
}

package flags

import (
	"strings"
	"testing"

	"github.com/alecthomas/kong"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mihakrumpestar/panix/internal/phase"
)

func TestDefaultIfNoTTY(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		output     OutputMode
		wantOutput OutputMode
		wantExit   bool
	}{
		{"sets console when no tty and empty output", "", OutputModeConsole, true},
		{"preserves explicit tui output", OutputModeTui, OutputModeTui, false},
		{"preserves explicit console output", OutputModeConsole, OutputModeConsole, true},
		{"preserves explicit json output", OutputModeJSON, OutputModeJSON, true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			flags := &Flags{}
			flags.Output = test.output

			flags.DefaultIfNoTTY()

			assertion := assert.New(t)
			assertion.Equal(test.wantOutput, flags.Output)
			assertion.Equal(test.wantExit, flags.ExitOnComplete)
		})
	}
}

func TestOutputModeString(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		mode OutputMode
		want string
	}{
		{"tui", OutputModeTui, "tui"},
		{"console", OutputModeConsole, "console"},
		{"json", OutputModeJSON, "json"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assertion := assert.New(t)
			assertion.Equal(tt.want, string(tt.mode))
		})
	}
}

func TestWorkflowFlagsActivationMode(t *testing.T) {
	t.Parallel()

	for _, mode := range []string{"switch", "boot", "test", "check", "dry-activate"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()

			var cli WorkflowFlags

			parser := kong.Must(&cli)

			_, err := parser.Parse([]string{"--activation-mode", mode})
			require.NoError(t, err)

			assert.Equal(t, mode, cli.ActivationMode.Get("nixosConfigurations"))
			assert.Equal(t, mode, cli.ActivationMode.Get("homeConfigurations"))
		})
	}
}

func TestSkipPhasesInWorkflowFlags(t *testing.T) {
	t.Parallel()

	flags := &Flags{
		WorkflowOptions: WorkflowOptions{
			EvalFlags: EvalFlags{SkipPhases: []phase.Phase{phase.Inspect, phase.Build}},
		},
	}

	assertion := assert.New(t)
	assertion.Len(flags.SkipPhases, 2)
	assertion.Equal(phase.Inspect, flags.SkipPhases[0])
	assertion.Equal(phase.Build, flags.SkipPhases[1])
}

// These CLI and environment names are public; use Kong's own model without a
// custom namer or reflection-based name generator.
func TestKongFlagNames(t *testing.T) {
	t.Parallel()

	var cli Flags

	parser := kong.Must(&cli, kong.NoDefaultHelp(), kong.DefaultEnvars(EnvPrefix))
	got := map[string]string{}

	for _, flag := range parser.Model.Flags {
		require.Len(t, flag.Envs, 1, "%s", flag.Name)
		assert.True(t, strings.HasPrefix(flag.Envs[0], "PANIX_"), "%s", flag.Name)

		got[flag.Name] = flag.Envs[0]
	}

	assert.Subset(t, got, map[string]string{
		"config":                           "PANIX_CONFIG",
		"gen":                              "PANIX_GEN",
		"log-file":                         "PANIX_LOG_FILE",
		"logging.progress-interval":        "PANIX_LOGGING_PROGRESS_INTERVAL",
		"output-mode":                      "PANIX_OUTPUT_MODE",
		"profile.cpu":                      "PANIX_PROFILE_CPU",
		"runtime.ssh-reachability-timeout": "PANIX_RUNTIME_SSH_REACHABILITY_TIMEOUT",
		"tui.themes-file":                  "PANIX_TUI_THEMES_FILE",
	})
	assert.NotContains(t, got, "output", "eval uses --output for its result file")
}

// TestKongOutputEmptyWithoutFlag guards against reintroducing a kong default
// tag on Output: DefaultIfNoTTY relies on an empty Output to auto-select
// console mode when no TTY is present.
func TestKongOutputEmptyWithoutFlag(t *testing.T) {
	t.Parallel()

	var cli struct {
		WorkflowFlags
	}

	parser := kong.Must(&cli)

	_, err := parser.Parse(nil)
	require.NoError(t, err)

	assertion := assert.New(t)
	assertion.Empty(cli.Output, "kong must not default Output when --output-mode is not passed")
}

//nolint:paralleltest // t.Setenv is not parallel-safe
func TestTuiFlagSources(t *testing.T) {
	clearPanixEnv(t)

	tests := []struct {
		name     string
		envName  string
		envValue string
		args     []string
		want     Tui
	}{
		{name: "parser defaults absent"},
		{name: "cli sets theme", args: []string{"--tui.theme=rose-pine"}, want: Tui{Theme: "rose-pine"}},
		{name: "env sets theme", envName: "PANIX_TUI_THEME", envValue: "rose-pine-dawn", want: Tui{Theme: "rose-pine-dawn"}},
		{
			name: "cli theme beats env", envName: "PANIX_TUI_THEME", envValue: "rose-pine-dawn",
			args: []string{"--tui.theme=panix"}, want: Tui{Theme: "panix"},
		},
		{
			name: "cli sets themes file", args: []string{"--tui.themes-file=custom-themes.yml"},
			want: Tui{ThemesFile: "custom-themes.yml"},
		},
		{
			name: "env sets themes file", envName: "PANIX_TUI_THEMES_FILE", envValue: "custom-themes.yml",
			want: Tui{ThemesFile: "custom-themes.yml"},
		},
		{
			name: "cli themes file beats env", envName: "PANIX_TUI_THEMES_FILE", envValue: "env-themes.yml",
			args: []string{"--tui.themes-file=cli-themes.yml"}, want: Tui{ThemesFile: "cli-themes.yml"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.envName != "" {
				t.Setenv(tt.envName, tt.envValue)
			}

			var cli struct {
				WorkflowFlags
			}

			parser := kong.Must(&cli, kong.DefaultEnvars(EnvPrefix))

			_, err := parser.Parse(tt.args)
			require.NoError(t, err)

			assert.Equal(t, tt.want, cli.Tui)
		})
	}
}

func TestResolveProjectTuiThemeSettings(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		data      string
		wantTheme string
		wantFile  string
	}{
		{"theme and file set", `{"tui":{"theme":"rose-pine","themes_file":"custom-themes.yml"}}`, "rose-pine", "custom-themes.yml"},
		{"theme omitted", `{"tui":{"themes_file":"custom-themes.yml"}}`, "", "custom-themes.yml"},
		{"file omitted", `{"tui":{"theme":"panix"}}`, "panix", ""},
		{"empty values", `{"tui":{"theme":"","themes_file":""}}`, "", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := resolveFlags(t, decodeProjectFlags(t, tt.data), Args{})

			assert.Equal(t, tt.wantTheme, got.Tui.Theme)
			assert.Equal(t, tt.wantFile, got.Tui.ThemesFile)
		})
	}
}

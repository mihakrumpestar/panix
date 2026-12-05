package main

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConfigEvalThemeFilePrecedence(t *testing.T) {
	t.Parallel()

	root := nixTestProjectWithThemes(t)
	env := []string{"PANIX_TUI_THEME=from-env", "PANIX_TUI_THEMES_FILE=env.nix"}
	tests := []struct {
		name string
		env  []string
		args []string
		want string
	}{
		{name: "saved path relative to invocation directory", want: "from-project"},
		{name: "env overrides saved path and name", env: env, want: "from-env"},
		{
			name: "CLI overrides env path and name",
			env:  env,
			args: []string{"--tui.themes-file=cli.nix", "--tui.theme=from-cli"},
			want: "from-cli",
		},
		{
			name: "empty explicit path restores local discovery",
			env:  env,
			args: []string{"--tui.themes-file=", "--tui.theme=from-local"},
			want: "from-local",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			args := append([]string{"config", "eval", "-c", "policy/project.nix"}, test.args...)
			stdout, stderr, err := runCLI(t, root, test.env, args...)
			require.NoError(t, err, "%s\n%s", stdout, stderr)
			assert.Contains(t, string(stdout), `"theme": `+strconv.Quote(test.want))
		})
	}
}

func nixTestProjectWithThemes(t *testing.T) string {
	t.Helper()

	root := nixTestProject(t)
	policy := filepath.Join(root, "policy")
	require.NoError(t, os.Mkdir(policy, 0o700))

	for _, file := range []string{"panix.nix", "common.nix"} {
		require.NoError(t, os.Rename(filepath.Join(root, file), filepath.Join(policy, file)))
	}

	require.NoError(t, os.WriteFile(filepath.Join(policy, "project.nix"), []byte(`{
  imports = [ ./panix.nix ];
  flags.tui = { theme = "from-project"; themes_file = "saved.nix"; };
}`), 0o600))

	for file, name := range map[string]string{
		"saved.nix":        "from-project",
		"env.nix":          "from-env",
		"cli.nix":          "from-cli",
		"panix-themes.nix": "from-local",
	} {
		value := "{ themes." + name + " = { }; }\n"
		require.NoError(t, os.WriteFile(filepath.Join(root, file), []byte(value), 0o600))
	}

	return root
}

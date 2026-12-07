package nix

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNixConfigJSONPreservesEmptyBaseFlags(t *testing.T) {
	t.Parallel()

	const emptyFlags = `{
	  "experimental_features": [],
	  "build_default_flags": [],
	  "copy_default_flags": [],
	  "nixos_install_default_flags": [],
	  "profile_add_default_flags": [],
	  "nix_env_list_generations_default_flags": [],
	  "nix_env_set_default_flags": []
	}`

	for _, tt := range []struct {
		name  string
		input string
		want  string
	}{
		{name: "explicit empty stays empty", input: emptyFlags, want: emptyFlags},
		{name: "absent stays absent", input: `{}`, want: `{}`},
		{name: "null flags and empty wrappers omitted", input: `{"build_default_flags":null,"build_command":[]}`, want: `{}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var cfg NixConfig

			require.NoError(t, json.Unmarshal([]byte(tt.input), &cfg))
			output, err := json.Marshal(cfg)
			require.NoError(t, err)
			assert.JSONEq(t, tt.want, string(output))
		})
	}
}

func TestCommandEnvOverlaysInstallableEnv(t *testing.T) {
	t.Parallel()

	cfg := NixConfig{
		Env:             map[string]string{"NIX_BUILD_CORES": "4", "NIX_SSL_CERT_FILE": "/global"},
		BuildEnv:        map[string]string{"NIX_BUILD_CORES": "8"},
		CopyEnv:         map[string]string{"NIX_CONFIG": "max-jobs = 2"},
		NixosInstallEnv: map[string]string{"NIX_CONFIG": "max-jobs = 1"},
		ProfileAddEnv:   map[string]string{},
	}

	assert.Equal(t, []string{"NIX_BUILD_CORES=8", "NIX_SSL_CERT_FILE=/global"}, cfg.GetBuildEnv())
	assert.Equal(t, []string{"NIX_BUILD_CORES=4", "NIX_CONFIG=max-jobs = 2", "NIX_SSL_CERT_FILE=/global"}, cfg.GetCopyEnv())
	assert.Equal(t, []string{"NIX_BUILD_CORES=4", "NIX_CONFIG=max-jobs = 1", "NIX_SSL_CERT_FILE=/global"}, cfg.GetNixosInstallEnv())
	assert.Equal(t, []string{"NIX_BUILD_CORES=4", "NIX_SSL_CERT_FILE=/global"}, cfg.GetProfileAddEnv())
	assert.Equal(t, "4", cfg.Env["NIX_BUILD_CORES"], "a command's override must not mutate common env")
}

func TestCommandEnvWithoutGlobalEnv(t *testing.T) {
	t.Parallel()

	cfg := NixConfig{BuildEnv: map[string]string{"NIX_BUILD_CORES": "8"}}

	assert.Equal(t, []string{"NIX_BUILD_CORES=8"}, cfg.GetBuildEnv())
	assert.Nil(t, cfg.GetCopyEnv())
	assert.Nil(t, cfg.GetNixosInstallEnv())
	assert.Nil(t, cfg.GetProfileAddEnv())
}

package nix

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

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

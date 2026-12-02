package nix

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestInitMaterializesBuiltInDefaults(t *testing.T) {
	t.Parallel()

	var cfg NixConfig
	cfg.Init()

	assert.Equal(t, []string{"--extra-experimental-features", "nix-command flakes"}, cfg.ExperimentalFeatures)
	assert.Equal(t, []string{"nix", "build"}, cfg.BuildCommand)
	assert.Equal(t, []string{"--no-link", "--print-out-paths", "--keep-going"}, cfg.BuildDefaultFlags)
	assert.Equal(t, []string{"nix", "copy"}, cfg.CopyCommand)
	assert.Equal(t, []string{"--to", "$PANIX_STORE_URL", "--no-check-sigs"}, cfg.CopyDefaultFlags)
	assert.Equal(t, []string{"nixos-install"}, cfg.NixosInstallCommand)
	assert.Equal(t, []string{"--no-root-passwd", "--no-channel-copy", "--system", "$PANIX_CLOSURE", "--root", "/mnt"}, cfg.NixosInstallDefaultFlags)
	assert.Equal(t, []string{"nix-env"}, cfg.NixEnvCommand)
	assert.Equal(t, []string{"--profile", "$PANIX_PROFILE_PATH", "--list-generations"}, cfg.NixEnvListGenerationsDefaultFlags)
	assert.Equal(t, []string{"--profile", "$PANIX_PROFILE_PATH", "--set", "$PANIX_CLOSURE"}, cfg.NixEnvSetDefaultFlags)
	assert.Equal(t, []string{"$PANIX_CLOSURE"}, cfg.ProfileAddDefaultFlags)
	assert.Nil(t, cfg.ProfileAddCommand, "Nix and Lix use different profile commands; resolve this default at runtime")
}

func TestInitKeepsExplicitCommandsAndFlags(t *testing.T) {
	t.Parallel()

	cfg := NixConfig{
		BuildCommand:         []string{"nom", "build"},
		BuildDefaultFlags:    []string{"--print-out-paths"},
		CopyCommand:          []string{},
		CopyDefaultFlags:     []string{},
		ExperimentalFeatures: []string{},
		ExtraFlags:           []string{"--fallback"},
	}

	cfg.Init()

	assert.Equal(t, []string{"nom", "build"}, cfg.BuildCommand)
	assert.Equal(t, []string{"--print-out-paths"}, cfg.BuildDefaultFlags)
	assert.Equal(t, []string{}, cfg.CopyCommand, "validation, not defaulting, handles an explicitly empty command")
	assert.Equal(t, []string{}, cfg.CopyDefaultFlags, "an explicitly empty flag list requests no flags")
	assert.Equal(t, []string{}, cfg.ExperimentalFeatures)
	assert.Equal(t, []string{"--fallback"}, cfg.ExtraFlags)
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
	cfg.Init()

	assert.Equal(t, []string{"NIX_BUILD_CORES=8", "NIX_SSL_CERT_FILE=/global"}, cfg.GetBuildEnv())
	assert.Equal(t, []string{"NIX_BUILD_CORES=4", "NIX_CONFIG=max-jobs = 2", "NIX_SSL_CERT_FILE=/global"}, cfg.GetCopyEnv())
	assert.Equal(t, []string{"NIX_BUILD_CORES=4", "NIX_CONFIG=max-jobs = 1", "NIX_SSL_CERT_FILE=/global"}, cfg.GetNixosInstallEnv())
	assert.Equal(t, []string{"NIX_BUILD_CORES=4", "NIX_SSL_CERT_FILE=/global"}, cfg.GetProfileAddEnv())
	assert.Equal(t, "4", cfg.Env["NIX_BUILD_CORES"], "a command's override must not mutate common env")
}

func TestCommandEnvWithoutGlobalEnv(t *testing.T) {
	t.Parallel()

	cfg := NixConfig{BuildEnv: map[string]string{"NIX_BUILD_CORES": "8"}}
	cfg.Init()

	assert.Equal(t, []string{"NIX_BUILD_CORES=8"}, cfg.GetBuildEnv())
	assert.Nil(t, cfg.GetCopyEnv())
	assert.Nil(t, cfg.GetNixosInstallEnv())
	assert.Nil(t, cfg.GetProfileAddEnv())
}

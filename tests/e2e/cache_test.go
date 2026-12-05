package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

//nolint:paralleltest // t.Chdir and the harness path variables are process-wide.
func TestInitDirsScopesHardwareConfigPaths(t *testing.T) {
	checkout := t.TempDir()
	t.Chdir(checkout)

	oldCache, oldLog := cacheDirPath, logDirPath
	oldISO, oldKexec := e2eHardwareConfigPath, e2eKexecHardwareConfigPath

	t.Cleanup(func() {
		cacheDirPath, logDirPath = oldCache, oldLog
		e2eHardwareConfigPath, e2eKexecHardwareConfigPath = oldISO, oldKexec
	})

	err := initDirs()
	require.NoError(t, err)

	e2eDir := filepath.Join(checkout, "tests", "e2e")
	assert.Equal(t, filepath.Join(e2eDir, ".cache", "e2e-hardware-config.nix"), e2eHardwareConfigPath)
	assert.Equal(t, filepath.Join(e2eDir, "testflakes", "hardware-configuration.nix"), e2eKexecHardwareConfigPath)
}

func TestInstallerMediaLookup(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name  string
		find  func(string) string
		files []string
		want  string
	}{
		{
			name: "ISO directory", find: findISOFile,
			files: []string{"output/iso/ignored.txt", "output/iso/second.iso", "output/iso/first.iso", "output/iso/0.iso/nested"},
			want:  "output/iso/first.iso",
		},
		{
			name: "ISO file output", find: findISOFile,
			files: []string{"output"},
			want:  "output",
		},
		{
			name: "no root ISO search", find: findISOFile,
			files: []string{"output/installer.iso"},
		},
		{
			name: "root gzip takes precedence", find: findTarballFile,
			files: []string{"output/installer.tar.gz", "output/tarball/installer.tar.xz"},
			want:  "output/installer.tar.gz",
		},
		{
			name: "nested xz", find: findTarballFile,
			files: []string{"output/ignored.tar.xz", "output/tarball/installer.tar.xz"},
			want:  "output/tarball/installer.tar.xz",
		},
		{
			name: "nested gzip", find: findTarballFile,
			files: []string{"output/tarball/installer.tar.gz"},
			want:  "output/tarball/installer.tar.gz",
		},
		{
			name: "no root xz search", find: findTarballFile,
			files: []string{"output/installer.tar.xz"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			for _, name := range tt.files {
				path := filepath.Join(dir, name)
				require.NoError(t, os.MkdirAll(filepath.Dir(path), dirPerm))
				require.NoError(t, os.WriteFile(path, nil, filePerm))
			}

			got := tt.find(filepath.Join(dir, "output"))
			if tt.want == "" {
				assert.Empty(t, got)
			} else {
				assert.Equal(t, filepath.Join(dir, tt.want), got)
			}
		})
	}
}

func useTestLogDir(t *testing.T, dir string) {
	t.Helper()

	oldLogDir := logDirPath
	logDirPath = dir

	t.Cleanup(func() { logDirPath = oldLogDir })
}

func stubCheckDepsTools(t *testing.T) {
	t.Helper()

	const script = `#!/bin/sh
case "$*" in
  'config show post-build-hook') printf '%s\n' "$TEST_POST_BUILD_HOOK" ;;
  'store info --json')
    [ -n "$TEST_STORE_INFO" ] || exit 1
    printf '%s\n' "$TEST_STORE_INFO"
    ;;
  *) exit 1 ;;
esac
`

	binDir := t.TempDir()
	t.Setenv("PATH", binDir)

	err := os.WriteFile(filepath.Join(binDir, "nix"), []byte(script), 0o700) //nolint:gosec // test-owned executable
	require.NoError(t, err)

	for _, dep := range []string{"qemu-system-x86_64", "qemu-img", "curl", "age", "age-keygen", "sops"} {
		err = os.Symlink("nix", filepath.Join(binDir, dep))
		require.NoError(t, err)
	}
}

//nolint:paralleltest // PATH and NIX_CONFIG are process-wide.
func TestCheckDepsPostBuildHook(t *testing.T) {
	const (
		config = "max-jobs = 2\nkeep-outputs = true"
		hook   = "/fake/cache-upload"
	)

	stubCheckDepsTools(t)

	for _, tt := range []struct {
		name           string
		hook           string
		storeInfo      string
		expectedConfig string
		wantErr        string
	}{
		{
			name:           "active hook on trusted store",
			hook:           hook,
			storeInfo:      `{"trusted":true}`,
			expectedConfig: config + "\npost-build-hook =\n",
		},
		{
			name:           "no hook",
			expectedConfig: config,
		},
		{
			name:           "active hook on untrusted store",
			hook:           hook,
			storeInfo:      `{"trusted":false}`,
			expectedConfig: config,
			wantErr:        "run e2e tests on a store without a post-build hook",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("NIX_CONFIG", config)
			t.Setenv("TEST_POST_BUILD_HOOK", tt.hook)
			t.Setenv("TEST_STORE_INFO", tt.storeInfo)

			checkErr := checkDeps()
			if tt.wantErr == "" {
				require.NoError(t, checkErr)
			} else {
				require.ErrorContains(t, checkErr, tt.wantErr)
				assert.NotContains(t, checkErr.Error(), hook)
			}

			assert.Equal(t, tt.expectedConfig, os.Getenv("NIX_CONFIG"))
		})
	}
}

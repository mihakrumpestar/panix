package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// stagedHardwareConfigRelPath mirrors the repo-relative location of the
// generated kexec hardware config, the file panix force-stages with
// intent-to-add because the testflakes flake imports it.
const stagedHardwareConfigRelPath = "tests/e2e/testflakes/hardware-configuration.nix"

// runTestGit runs git in dir and fails the test on error.
func runTestGit(t *testing.T, dir string, args ...string) string {
	t.Helper()

	cmdArgs := append([]string{"-C", dir}, args...)

	out, err := exec.CommandContext(t.Context(), "git", cmdArgs...).CombinedOutput() //nolint:gosec // git is fixed, args are test-controlled
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, out)
	}

	return string(out)
}

func commitFixture(t *testing.T, dir string) {
	t.Helper()

	runTestGit(t, dir, "-c", "user.name=panix-e2e", "-c", "user.email=panix-e2e@example.invalid",
		"-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null", "commit", "-q", "-m", "fixture")
}

// newIgnoredHardwareConfigRepo returns a scratch repository and its ignored
// hardware config. The initial commit supplies HEAD for git restore --staged.
func newIgnoredHardwareConfigRepo(t *testing.T) (string, string) {
	t.Helper()

	dir := t.TempDir()
	path := filepath.Join(dir, stagedHardwareConfigRelPath)

	runTestGit(t, dir, "-c", "init.defaultBranch=main", "init", "-q")

	err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(stagedHardwareConfigRelPath+"\n"), filePerm)
	if err != nil {
		t.Fatalf("write .gitignore: %v", err)
	}

	runTestGit(t, dir, "add", ".gitignore")
	commitFixture(t, dir)

	err = os.MkdirAll(filepath.Dir(path), dirPerm)
	if err != nil {
		t.Fatalf("create fixture directory: %v", err)
	}

	err = os.WriteFile(path, []byte("{}\n"), filePerm)
	if err != nil {
		t.Fatalf("write fixture config: %v", err)
	}

	return dir, path
}

func TestCleanupGeneratedHardwareConfig(t *testing.T) {
	t.Parallel()

	dir, path := newIgnoredHardwareConfigRepo(t)
	relPath := stagedHardwareConfigRelPath

	runTestGit(t, dir, "add", "-fN", "--", relPath)
	require.Contains(t, runTestGit(t, dir, "ls-files"), relPath, "expected an intent-to-add entry before cleanup")

	// Run twice to prove the second cleanup is harmless.
	for range 2 {
		cleanupGeneratedHardwareConfig(dir, path)
		assert.NotContains(t, runTestGit(t, dir, "ls-files"), relPath, "intent-to-add entry should be removed")
		assert.Empty(t, runTestGit(t, dir, "status", "--porcelain"), "checkout should be clean after cleanup")

		_, err := os.Lstat(path)
		assert.ErrorIs(t, err, os.ErrNotExist, "generated config should be removed")
	}
}

func TestCleanupPreservesFullyStagedHardwareConfig(t *testing.T) {
	t.Parallel()

	dir, path := newIgnoredHardwareConfigRepo(t)
	runTestGit(t, dir, "add", "-f", "--", stagedHardwareConfigRelPath)
	indexEntry := runTestGit(t, dir, "ls-files", "--stage", "--", stagedHardwareConfigRelPath)

	cleanupGeneratedHardwareConfig(dir, path)
	assert.FileExists(t, path, "cleanup must not remove fully staged hardware config")
	assert.Equal(t, indexEntry, runTestGit(t, dir, "ls-files", "--stage", "--", stagedHardwareConfigRelPath))
}

func TestBootstrapRequiresUnusedHardwareConfigPaths(t *testing.T) {
	t.Parallel()

	dir, path := newIgnoredHardwareConfigRepo(t)
	require.ErrorContains(t, requireUnusedHardwareConfigs(dir, path), "already exists")

	runTestGit(t, dir, "add", "-f", "--", stagedHardwareConfigRelPath)
	require.NoError(t, os.Remove(path))
	require.ErrorContains(t, requireUnusedHardwareConfigs(dir, path), "already in the Git index")

	runTestGit(t, dir, "restore", "--staged", "--", stagedHardwareConfigRelPath)
	require.NoError(t, requireUnusedHardwareConfigs(dir, path), "bootstrap should accept an unused path")
}

func TestBootstrapPreservesStagedRemovalOfHardwareConfig(t *testing.T) {
	t.Parallel()

	dir, path := newIgnoredHardwareConfigRepo(t)
	runTestGit(t, dir, "add", "-f", "--", stagedHardwareConfigRelPath)
	commitFixture(t, dir)
	runTestGit(t, dir, "rm", "--", stagedHardwareConfigRelPath)
	indexStatus := runTestGit(t, dir, "status", "--porcelain")

	require.ErrorContains(t, requireUnusedHardwareConfigs(dir, path), "or HEAD")
	assert.Equal(t, indexStatus, runTestGit(t, dir, "status", "--porcelain"))
}

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/narqo/go-badge"
	"github.com/pkg/errors"
)

const (
	cacheDirName       = ".cache"
	logDirName         = "log"
	dirPerm            = 0o750
	filePerm           = 0o600
	pubFilePerm        = 0o644
	requiredSSHKeyPerm = 0o600
)

var errKVM = errors.New("KVM not available (/dev/kvm missing)")

var errNoISO = errors.New("no .iso found in build output")

var errUnsafePostBuildHook = errors.New(
	"Nix post-build-hook is active; use a trusted Nix user or run e2e tests on a store without a post-build hook",
)

var (
	cacheDirPath string
	logDirPath   string
)

func initDirs() error {
	root := findProjectRoot()
	cacheDirPath = filepath.Join(root, "tests", "e2e", cacheDirName)
	logDirPath = filepath.Join(root, "tests", "e2e", logDirName)
	e2eHardwareConfigPath = filepath.Join(cacheDirPath, "e2e-hardware-config.nix")
	e2eKexecHardwareConfigPath = filepath.Join(root, "tests", "e2e", "testflakes", "hardware-configuration.nix")

	err := os.MkdirAll(cacheDirPath, dirPerm)
	if err != nil {
		return errors.Wrap(err, "create cache dir")
	}

	_ = os.RemoveAll(logDirPath)

	return errors.Wrap(os.MkdirAll(logDirPath, dirPerm), "create log dir")
}

func findProjectRoot() string {
	dir, err := os.Getwd()
	if err != nil {
		panic(err)
	}

	return dir
}

func checkKVM() error {
	_, err := os.Stat("/dev/kvm")
	if err != nil {
		return errKVM
	}

	return nil
}

// checkDeps verifies the harness tools and checks for a Nix post-build hook.
func checkDeps() error {
	deps := []string{"qemu-system-x86_64", "qemu-img", "nix", "curl", "age", "age-keygen", "sops"}

	for _, dep := range deps {
		_, err := exec.LookPath(dep)
		if err != nil {
			return errors.Errorf("dependency %q not found: run the e2e tests inside the devbox shell (devbox run -- go run ./tests/e2e/)", dep)
		}
	}

	return disableNixPostBuildHook()
}

func disableNixPostBuildHook() error {
	// Probe errors are deliberately generic: Nix output can include private
	// configuration values and paths.
	hook, err := exec.CommandContext(context.Background(), "nix", "config", "show", "post-build-hook").Output()
	if err != nil {
		return errors.New("cannot check Nix post-build-hook; ensure `nix config show post-build-hook` succeeds before running e2e tests")
	}

	if strings.TrimSpace(string(hook)) == "" {
		return nil
	}

	info, err := exec.CommandContext(context.Background(), "nix", "store", "info", "--json").Output()
	if err != nil {
		return errors.Wrap(errUnsafePostBuildHook, "could not check trust with `nix store info --json`")
	}

	var storeInfo struct {
		Trusted bool `json:"trusted"`
	}

	err = json.Unmarshal(info, &storeInfo)
	if err != nil || !storeInfo.Trusted {
		return errors.Wrap(errUnsafePostBuildHook, "`nix store info --json` did not confirm trust")
	}

	// Set this on the harness process so both Nix and Panix inherit it.
	err = os.Setenv("NIX_CONFIG", os.Getenv("NIX_CONFIG")+"\npost-build-hook =\n")
	if err != nil {
		return errors.Wrap(errUnsafePostBuildHook, "could not set the test process override")
	}

	return nil
}

func closeWithoutErrCheck(closer io.Closer) {
	_ = closer.Close()
}

// ensureSSHKeys returns the path to the committed test-only SSH key pair in
// testflakes/ssh.key. It is static and committed so nix builds (which read
// ssh.pub via builtins.readFile) work without a prior test run.
func ensureSSHKeys() (string, error) {
	keyPath := filepath.Join(findProjectRoot(), "tests", "e2e", "testflakes", "ssh.key")

	info, err := os.Stat(keyPath)
	if err != nil {
		return "", errors.Wrap(err, "test SSH key not found in testflakes/ssh.key: ensure the key pair is committed")
	}

	// SSH refuses private keys readable by others, so panix's ssh command would
	// fail even though waitForSSH (Go SSH library) passes. Enforce 0600 here so
	// that failure is caught early with a clear message.
	if info.Mode().Perm() != requiredSSHKeyPerm {
		return "", errors.Errorf("test SSH key %s has permissions %o, expected 0600, run: chmod 600 %s", keyPath, info.Mode().Perm(), keyPath)
	}

	return keyPath, nil
}

// nixBuild builds a flake attribute from testflakes and returns the store path.
func nixBuild(attr string) (string, error) {
	testflakesDir := filepath.Join(findProjectRoot(), "tests", "e2e", "testflakes")

	out, err := exec.CommandContext(context.Background(), "nix", "build", //nolint:gosec
		"--print-out-paths", "--no-link",
		"path:"+testflakesDir+"#"+attr,
	).Output()
	if err != nil {
		exitErr := &exec.ExitError{}
		if errors.As(err, &exitErr) {
			return "", errors.Wrapf(err, "nix build %s: %s", attr, string(exitErr.Stderr))
		}

		return "", errors.Wrapf(err, "nix build %s", attr)
	}

	return strings.TrimSpace(string(out)), nil
}

func buildInstallerISO() (string, error) {
	storePath, err := nixBuild("installer-iso")
	if err != nil {
		return "", err
	}

	isoPath := findISOFile(storePath)
	if isoPath == "" {
		return "", errNoISO
	}

	return isoPath, nil
}

func buildKexecInstaller() (string, error) {
	storePath, err := nixBuild("kexec-installer")
	if err != nil {
		return "", err
	}

	kexecPath := findTarballFile(storePath)
	if kexecPath == "" {
		return "", errors.Errorf("no tarball found in kexec build output: %s", storePath)
	}

	return kexecPath, nil
}

func findTarballFile(storePath string) string {
	// kexecInstallerTarball places .tar.gz at the store root
	entries, err := os.ReadDir(storePath)
	if err == nil {
		for _, entry := range entries {
			if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".tar.gz") {
				return filepath.Join(storePath, entry.Name())
			}
		}
	}

	// kexecTarball (new format) places .tar.xz in tarball/ subdirectory
	candidate := filepath.Join(storePath, "tarball")

	entries, err = os.ReadDir(candidate)
	if err == nil {
		for _, entry := range entries {
			if !entry.IsDir() && (strings.HasSuffix(entry.Name(), ".tar.xz") || strings.HasSuffix(entry.Name(), ".tar.gz")) {
				return filepath.Join(candidate, entry.Name())
			}
		}
	}

	return ""
}

const (
	cacheServerWaitTimeout = 10 * time.Second
	cacheServerPollDelay   = 20 * time.Millisecond
)

func startNixCacheServer() (*exec.Cmd, error) {
	cfgPath := filepath.Join(findProjectRoot(), "tests", "e2e", "harmonia.toml")

	cmd := exec.CommandContext(context.Background(), "harmonia-cache")

	cmd.Env = append(os.Environ(), "CONFIG_FILE="+cfgPath)

	err := cmd.Start()
	if err != nil {
		return nil, errors.Wrap(err, "start nix cache server")
	}

	dialer := &net.Dialer{Timeout: time.Second}

	deadline := time.Now().Add(cacheServerWaitTimeout)
	for time.Now().Before(deadline) {
		conn, dialErr := dialer.DialContext(context.Background(), "tcp", "127.0.0.1:5000")
		if dialErr == nil {
			closeWithoutErrCheck(conn)

			return cmd, nil
		}

		time.Sleep(cacheServerPollDelay)
	}

	_ = cmd.Process.Kill()
	_ = cmd.Wait()

	return nil, errors.New("nix cache server did not start within 10s")
}

func preBuildClosure(name, flakeAttrPath string) error {
	_, err := nixBuild(flakeAttrPath)
	if err != nil {
		return errors.Wrapf(err, "pre-build %s", name)
	}

	return nil
}

func findISOFile(storePath string) string {
	candidate := filepath.Join(storePath, "iso")

	entries, err := os.ReadDir(candidate)
	if err == nil {
		for _, entry := range entries {
			if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".iso") {
				return filepath.Join(candidate, entry.Name())
			}
		}
	}

	info, statErr := os.Stat(storePath)
	if statErr == nil && !info.IsDir() {
		return storePath
	}

	return ""
}

func writeBadgeSVG(passed bool) error {
	genDir := filepath.Join(findProjectRoot(), "gen")

	err := os.MkdirAll(genDir, dirPerm)
	if err != nil {
		return errors.Wrap(err, "create gen dir")
	}

	status := "passing"
	color := badge.Color("#4c1")

	if !passed {
		status = "failing"
		color = badge.Color("#e05d44")
	}

	msg := fmt.Sprintf("%s | %s", status, time.Now().Format("2006-01-02"))

	file, err := os.Create(filepath.Join(genDir, "e2e.svg")) //nolint:gosec
	if err != nil {
		return errors.Wrap(err, "create badge svg")
	}

	defer closeWithoutErrCheck(file)

	return errors.Wrap(badge.Render("e2e", msg, color, file), "render badge")
}

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/pkg/errors"
	"golang.org/x/crypto/ssh"
)

const (
	sshWaitTimeout           = 2 * time.Minute
	sshPollInterval          = 500 * time.Millisecond
	sshHandshakeTimeout      = 5 * time.Second
	sshRunTimeout            = 30 * time.Second
	systemManagerVerifyParts = 3
	markerContent            = "panix-e2e-test-pass"
	systemProfile            = "/nix/var/nix/profiles/system"
	probeSeparator           = "---\n"
	probeSectionBreak        = "; echo '---'; "
)

var errSSHTimeout = errors.New("SSH wait timed out")

func sshAddr(port int) string { return fmt.Sprintf("127.0.0.1:%d", port) }

func sshConfig(keyPath string) (*ssh.ClientConfig, error) {
	keyContent, err := os.ReadFile(keyPath) //nolint:gosec
	if err != nil {
		return nil, errors.Wrap(err, "read SSH key")
	}

	signer, err := ssh.ParsePrivateKey(keyContent)
	if err != nil {
		return nil, errors.Wrap(err, "parse SSH key")
	}

	return &ssh.ClientConfig{
		User:            "root",
		Auth:            []ssh.AuthMethod{ssh.PublicKeys(signer)},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(), //nolint:gosec // intentional for e2e tests
		Timeout:         sshHandshakeTimeout,
	}, nil
}

func waitForSSH(port int, keyPath string) error {
	config, err := sshConfig(keyPath)
	if err != nil {
		return err
	}

	addr := sshAddr(port)
	deadline := time.Now().Add(sshWaitTimeout)

	for time.Now().Before(deadline) {
		conn, dialErr := ssh.Dial("tcp", addr, config)
		if dialErr == nil {
			closeWithoutErrCheck(conn)

			return nil
		}

		time.Sleep(sshPollInterval)
	}

	return errors.Wrapf(errSSHTimeout, "SSH not available at %s after %v", addr, sshWaitTimeout)
}

func sshRun(port int, keyPath string, command string) (string, error) {
	config, err := sshConfig(keyPath)
	if err != nil {
		return "", err
	}

	config.Timeout = sshRunTimeout

	addr := sshAddr(port)

	conn, err := ssh.Dial("tcp", addr, config)
	if err != nil {
		return "", errors.Wrapf(err, "SSH dial %s", addr)
	}

	defer closeWithoutErrCheck(conn)

	session, err := conn.NewSession()
	if err != nil {
		return "", errors.Wrap(err, "SSH session")
	}

	defer closeWithoutErrCheck(session)

	var stdout bytes.Buffer

	session.Stdout = &stdout

	err = session.Run(command)
	if err != nil {
		return "", errors.Wrap(err, "SSH run")
	}

	return stdout.String(), nil
}

// guestChecks schedules the SSH observations together with their progress labels.
type guestChecks struct {
	*parallelGroup

	keyPath string
}

func newGuestChecks(keyPath string) guestChecks {
	return guestChecks{parallelGroup: newParallelGroup(), keyPath: keyPath}
}

type guestCheck func(port int, keyPath string) error

func (c guestChecks) on(role guestRole, action string, check guestCheck) {
	c.named(role, action+" on "+role.spec().label, check)
}

func (c guestChecks) named(role guestRole, label string, check guestCheck) {
	c.Go(label, func() error { return check(role.spec().port, c.keyPath) })
}

func (c guestChecks) onRoles(roles []guestRole, action string, check guestCheck) {
	for _, role := range roles {
		c.on(role, action, check)
	}
}

func (c guestChecks) onLocalMarker(action, command string) {
	c.onRoles([]guestRole{isoVM, debianNixVM}, action, func(port int, keyPath string) error {
		return verifySSHMarker(port, keyPath, action, command, markerContent)
	})
}

func scopedISOGuests() []guestRole {
	return testScopeFlag.guestRoles([]guestRole{isoVM}, []guestRole{remoteISOVM})
}

func verifySSHOutput(port int, keyPath, action, command string, verify func(string) error) error {
	output, err := sshRun(port, keyPath, command)
	if err == nil {
		err = verify(output)
	}

	return errors.Wrapf(err, "%s on %s", action, sshAddr(port))
}

func verifySSHMarker(port int, keyPath, action, command, marker string) error {
	return verifySSHOutput(port, keyPath, action, command, func(output string) error {
		if !strings.Contains(output, marker) {
			return errors.Errorf("marker %q not found in %q", marker, strings.TrimSpace(output))
		}

		return nil
	})
}

// readSystemProfileClosure resolves the store path the system profile points to.
func readSystemProfileClosure(keyPath string) (string, error) {
	output, err := sshRun(nixosISOPort, keyPath, "readlink -f "+systemProfile)
	if err != nil {
		return "", errors.Wrap(err, "read system profile closure")
	}

	return strings.TrimSpace(output), nil
}

func readSystemProfileGeneration(keyPath string) (uint, error) {
	output, err := sshRun(nixosISOPort, keyPath, "nix-env --profile "+systemProfile+" --list-generations")
	if err != nil {
		return 0, errors.Wrap(err, "list system generations")
	}

	return parseCurrentGeneration(output)
}

// parseCurrentGeneration reads the number from the "(current)" line.
func parseCurrentGeneration(output string) (uint, error) {
	for line := range strings.SplitSeq(output, "\n") {
		if !strings.Contains(line, "(current)") {
			continue
		}

		fields := strings.Fields(line)
		if len(fields) == 0 {
			break
		}

		generation, err := strconv.ParseUint(fields[0], 10, 64)
		if err != nil {
			return 0, errors.Wrapf(err, "parse generation number %q", fields[0])
		}

		return uint(generation), nil
	}

	return 0, errors.New("no current generation found")
}

func verifyAll(keyPath string) error {
	checks := newGuestChecks(keyPath)
	checks.onRoles(testScopeFlag.guestRoles(
		[]guestRole{isoVM, kexecVM}, []guestRole{remoteISOVM, remoteKexecVM},
	), "Verify NixOS", verifyNixOSInstallation)
	checks.onRoles(scopedISOGuests(), "Verify secrets", verifySecrets)

	if testScopeFlag.local() {
		checks.bootstrapArtifacts()
	}

	return checks.Wait()
}

const systemMarkerProbe = "cat /etc/panix-test-marker" + probeSectionBreak + "cat /etc/os-release"

func verifyNixOSInstallation(port int, keyPath string) error {
	return verifySSHOutput(port, keyPath, "verify NixOS", systemMarkerProbe, func(output string) error {
		marker, osRelease, ok := strings.Cut(output, probeSeparator)
		if !ok {
			return errors.New("unexpected system marker probe output")
		}

		err := verifySystemMarker(marker, osRelease, "nixos")
		if err != nil {
			return err
		}

		if strings.Contains(osRelease, "VARIANT_ID=installer") {
			return errors.New("still running the installer")
		}

		return nil
	})
}

func verifySystemMarker(marker, osRelease, wantOS string) error {
	switch {
	case !strings.Contains(marker, markerContent):
		return errors.Errorf("system marker not found: %q", strings.TrimSpace(marker))
	case !strings.Contains(osRelease, "ID="+wantOS):
		return errors.Errorf("expected %s, got /etc/os-release: %s", wantOS, osRelease)
	}

	return nil
}

func verifyHomeManager(keyPath string) error {
	checks := newGuestChecks(keyPath)
	checks.onLocalMarker("Verify home-manager (root)", "cat /root/.panix-home-test-marker")
	// Run as alice so the tilde resolves to her home directory.
	checks.onLocalMarker("Verify home-manager (alice)", "su -l alice -c 'cat ~/.panix-home-test-marker'")

	return checks.Wait()
}

// The kexec flake imports its generated file, so a successful bootstrap
// already proves generation happened before the disko build.
func (c guestChecks) bootstrapArtifacts() {
	c.on(kexecVM, "Verify shell-string bootstrap hook", func(port int, keyPath string) error {
		return verifySSHMarker(port, keyPath, "verify bootstrap hook",
			"test -e /tmp/e2e-hook-ran && echo hook-ok || echo hook-missing", "hook-ok")
	})
	c.Go("Verify hardware config generation ran on both VMs", verifyHardwareConfigGenerationLog)

	for _, config := range []struct {
		role guestRole
		path string
	}{
		{isoVM, e2eHardwareConfigPath},
		{kexecVM, e2eKexecHardwareConfigPath},
	} {
		c.on(config.role, "Verify hardware config written locally, not on the target", func(port int, keyPath string) error {
			return verifyHardwareConfigLocalWrite(port, keyPath, config.path)
		})
	}
}

const (
	hardwareConfigLogDescription = "generate config"

	isoVMHardwareConfigXPath   = "test/nixosConfigurations/test-vm/nixos-iso-vm"
	kexecVMHardwareConfigXPath = "test/nixosConfigurations/test-vm-kexec/kexec-vm"

	nixosGenerateConfigArg     = "nixos-generate-config"
	nixosShowHardwareConfigArg = "--show-hardware-config"
	nixosNoFilesystemsArg      = "--no-filesystems"
)

func verifyHardwareConfigGenerationLogContent(log string) error {
	completed := completedHardwareConfigCommands(log)

	// The executioner single-quotes each inert remote word; the command log
	// joins those words after the SSH target without adding its own quoting.
	const stockArgv = "'" + nixosGenerateConfigArg + "' '" + nixosShowHardwareConfigArg + "' '" + nixosNoFilesystemsArg + "'"

	for _, xpath := range []string{isoVMHardwareConfigXPath, kexecVMHardwareConfigXPath} {
		command, ok := completed[xpath]
		if !ok {
			return errors.Errorf("hardware config generation not proven for xpath %q: no successful command_end", xpath)
		}

		_, remoteArgv, ok := strings.Cut(command, " 127.0.0.1 ")
		if !ok || !strings.HasPrefix(command, "ssh ") || remoteArgv != stockArgv {
			return errors.Errorf("hardware config generation for xpath %q: expected exact stock argv %s", xpath, stockArgv)
		}
	}

	return nil
}

func completedHardwareConfigCommands(log string) map[string]string {
	completed := make(map[string]string)

	for line := range strings.SplitSeq(log, "\n") {
		var entry struct {
			XPath       string `json:"xpath"`
			Description string `json:"description"`
			Event       string `json:"event"`
			Status      string `json:"status"`
			Command     string `json:"command"`
		}

		err := json.Unmarshal([]byte(line), &entry)
		if err != nil {
			continue
		}

		if entry.Description == hardwareConfigLogDescription && entry.Event == "command_end" && entry.Status == "success" {
			completed[entry.XPath] = entry.Command
		}
	}

	return completed
}

// verifyHardwareConfigGenerationLog reads the bootstrap log as the execution
// evidence on the targets: the generated configs themselves are local files.
func verifyHardwareConfigGenerationLog() error {
	matches, _ := filepath.Glob(filepath.Join(logDirPath, "panix-bootstrap.*.log"))
	if len(matches) == 0 {
		return errors.Errorf("no bootstrap log found in %s", logDirPath)
	}

	logPath := matches[len(matches)-1]

	content, err := os.ReadFile(logPath) //nolint:gosec // repo-local test log
	if err != nil {
		return errors.Wrapf(err, "read bootstrap log %s", logPath)
	}

	return errors.Wrapf(verifyHardwareConfigGenerationLogContent(string(content)), "verify bootstrap log %s", logPath)
}

// verifyHardwareConfigLocalWrite checks the generated config was written on
// the runner and not on the target.
func verifyHardwareConfigLocalWrite(port int, keyPath, path string) error {
	content, err := os.ReadFile(path) //nolint:gosec // repo-local test path
	if err != nil {
		return errors.Wrapf(err, "hardware config must be written locally to %s", path)
	}

	trimmed := strings.TrimSpace(string(content))
	if !strings.Contains(trimmed, "modulesPath") || !strings.Contains(trimmed, "config,") ||
		!strings.HasSuffix(trimmed, "}") {
		return errors.Errorf("local hardware config %s is not plausible nixos-generate-config output: %q", path, trimmed)
	}

	return verifySSHMarker(port, keyPath, "verify hardware config absence at "+path,
		"test -e '"+path+"' && echo target-has-config || echo target-clean", "target-clean")
}

func verifyPackages(keyPath string) error {
	checks := newGuestChecks(keyPath)
	// Debian needs a login shell to find profile binaries via /etc/profile.d/nix.sh.
	checks.onLocalMarker("Verify package", "su -l root -c 'panix-package-marker'")

	return checks.Wait()
}

func verifyMaidPackages(keyPath string) error {
	checks := newGuestChecks(keyPath)
	// The activation script creates this symlink into the store.
	checks.onLocalMarker("Verify maid package", "cat /root/.panix-maid-test-marker")

	return checks.Wait()
}

func verifySystemManager(port int, keyPath string) error {
	// An absent hello leaves an empty section, so the verifier can report it separately.
	const command = systemMarkerProbe + probeSectionBreak + "/run/system-manager/sw/bin/hello --version || true"

	return verifySSHOutput(port, keyPath, "verify system-manager", command, func(output string) error {
		parts := strings.SplitN(output, probeSeparator, systemManagerVerifyParts)
		if len(parts) != systemManagerVerifyParts {
			return errors.Errorf("unexpected verify output: expected %d sections, got %d", systemManagerVerifyParts, len(parts))
		}

		err := verifySystemMarker(parts[0], parts[1], "debian")
		if err != nil {
			return err
		}

		if !strings.Contains(parts[2], "hello") {
			return errors.Errorf("hello package not found via system-manager: %q", strings.TrimSpace(parts[2]))
		}

		return nil
	})
}

func verifySystemManagers(keyPath string) error {
	checks := newGuestChecks(keyPath)
	checks.on(debianNixVM, "Verify system-manager", verifySystemManager)

	return checks.Wait()
}

const (
	nixBinPresentMarker = "nixbin-present"
	nixBinAbsentMarker  = "nixbin-absent"
	nixDirPresentMarker = "nixdir-present"
	nixDirAbsentMarker  = "nixdir-absent"
	nixBinOKMarker      = "nixbin-ok"
	nixBinMissingMarker = "nixbin-missing"
	nixStorePathPrefix  = "/nix/store/"
)

// The target must start with neither a Nix binary nor a /nix tree.
func verifyNixAbsentOutput(output string) error {
	if strings.Contains(output, nixBinPresentMarker) || strings.Contains(output, nixDirPresentMarker) {
		return errors.Errorf("target must start without Nix for the bootstrap scenario, got: %q", output)
	}

	if !strings.Contains(output, nixBinAbsentMarker) || !strings.Contains(output, nixDirAbsentMarker) {
		return errors.Errorf("unexpected nix absence probe output (want %q and %q): %q",
			nixBinAbsentMarker, nixDirAbsentMarker, output)
	}

	return nil
}

func verifyNixAbsent(port int, keyPath string) error {
	const command = "su -l root -c 'command -v nix >/dev/null 2>&1 && echo " +
		nixBinPresentMarker + " || echo " + nixBinAbsentMarker + "'; test -e /nix && echo " +
		nixDirPresentMarker + " || echo " + nixDirAbsentMarker

	return verifySSHOutput(port, keyPath, "verify nix absence", command, verifyNixAbsentOutput)
}

// The installed Nix must run and the transferred system closure must resolve.
func verifyNixInstalledOutput(output string) error {
	versionSection, helloSection, ok := strings.Cut(output, probeSeparator)
	if !ok {
		return errors.Errorf("unexpected nix-install bootstrap output: %q", output)
	}

	if !strings.Contains(versionSection, nixBinOKMarker) {
		return errors.Errorf("nix --version failed after the nix-install bootstrap (want %q): %q",
			nixBinOKMarker, strings.TrimSpace(versionSection))
	}

	helloPath := strings.TrimSpace(helloSection)
	if !strings.HasPrefix(helloPath, nixStorePathPrefix) {
		return errors.Errorf("system-manager closure does not resolve under %s: %q", nixStorePathPrefix, helloPath)
	}

	return nil
}

func verifyNixInstalled(port int, keyPath string) error {
	const command = "su -l root -c 'nix --version >/dev/null 2>&1 && echo " +
		nixBinOKMarker + " || echo " + nixBinMissingMarker + "'" + probeSectionBreak +
		"readlink -f /run/system-manager/sw/bin/hello 2>/dev/null || true"

	return verifySSHOutput(port, keyPath, "verify nix-install bootstrap", command, verifyNixInstalledOutput)
}

const (
	nixinstallSecretRemotePath      = "/etc/panix-e2e-secret-nixinstall" //nolint:gosec // remote path, not a credential
	bootstrappingRootPath           = "/mnt"
	secretLandingPlainMissingMarker = "secret-plain-missing"
	secretLandingMntPresentMarker   = "secret-mnt-present" //nolint:gosec // marker name, not a credential
	secretLandingMntAbsentMarker    = "secret-mnt-absent"  //nolint:gosec // marker name, not a credential
)

func verifySecretLandingOutput(output, wantContent string) error {
	// Only the final separator comes from the probe, not the raw cat bytes.
	separator := strings.LastIndex(output, probeSeparator)
	if separator < 0 {
		return errors.New("unexpected secret landing probe output: missing separator")
	}

	switch strings.TrimSpace(output[separator+len(probeSeparator):]) {
	case secretLandingMntAbsentMarker:
	case secretLandingMntPresentMarker:
		return errors.Errorf("secret must not land under the bootstrapping root %s: %s", bootstrappingRootPath, secretLandingMntPresentMarker)
	default:
		return errors.Errorf("unexpected secret landing probe output (want %q)", secretLandingMntAbsentMarker)
	}

	switch output[:separator] {
	case secretLandingPlainMissingMarker + "\n":
		return errors.Errorf("secret missing at %s on the live root: %s", nixinstallSecretRemotePath, secretLandingPlainMissingMarker)
	case wantContent:
		return nil
	default:
		return errors.Errorf("secret %s content mismatch on the live root", nixinstallSecretRemotePath)
	}
}

// Nix-install writes the secret on the live root, with no /mnt redirect.
func verifySecretLanding(port int, keyPath string) error {
	const command = "cat -- " + nixinstallSecretRemotePath + " 2>/dev/null || echo " + secretLandingPlainMissingMarker +
		probeSectionBreak + "test -e " + bootstrappingRootPath + nixinstallSecretRemotePath +
		" && echo " + secretLandingMntPresentMarker + " || echo " + secretLandingMntAbsentMarker

	wantContent, err := readSecretFixture("secret-nixinstall-fixture.txt")
	if err != nil {
		return err
	}

	return verifySSHOutput(port, keyPath, "verify secret landing", command,
		func(output string) error { return verifySecretLandingOutput(output, wantContent) })
}

func verifySystemManagerNixInstall(keyPath string) error {
	checks := newGuestChecks(keyPath)
	checks.on(debianNonixVM, "Verify system-manager", verifySystemManager)
	checks.on(debianNonixVM, "Verify Nix bootstrapped", verifyNixInstalled)
	checks.on(debianNonixVM, "Verify secret landing", verifySecretLanding)

	return checks.Wait()
}

const (
	// The ISO fixtures persist here after installation and reboot.
	//nolint:gosec // destination path, not a credential
	secretsRemoteRoot = "/var/lib/panix-e2e"

	secretStatFieldCount = 3

	tamperedSecretName = "command"
	tamperedSecretMode = "0644"
)

type e2eSecretExpectation struct {
	name, content, mode string
	fromFixture         bool
	commandSource       bool // conditional writes apply only to command sources, not rsync
}

var isoSecretExpectations = [...]e2eSecretExpectation{
	{name: "local-path", mode: "640", fromFixture: true},
	{name: tamperedSecretName, mode: "600", content: e2eCommandSecretContent, commandSource: true},
	{name: "command-local-path", mode: "600", fromFixture: true, commandSource: true},
	{name: "age", mode: "600", content: e2eAgePlainContent, commandSource: true},
	{name: "sops", mode: "600", content: e2eSopsPlainContent, commandSource: true},
}

// Read the same fixture bytes the deploy transfers.
func readSecretFixture(name string) (string, error) {
	fixturePath := filepath.Join(findProjectRoot(), "tests", "e2e", "testflakes", name)

	fixture, err := os.ReadFile(fixturePath) //nolint:gosec // repo-local fixture
	if err != nil {
		return "", errors.Wrapf(err, "read secret fixture %s", fixturePath)
	}

	return string(fixture), nil
}

func verifySecrets(port int, keyPath string) error {
	fixtureContent, err := readSecretFixture("secret-fixture.txt")
	if err != nil {
		return err
	}

	for _, expected := range isoSecretExpectations {
		if expected.fromFixture {
			expected.content = fixtureContent
		}

		err = verifySecret(port, keyPath, expected)
		if err != nil {
			return err
		}
	}

	return nil
}

func verifySecret(port int, keyPath string, expected e2eSecretExpectation) error {
	path := filepath.Join(secretsRemoteRoot, expected.name)
	command := "stat -c '%a' -- " + path + probeSectionBreak + "cat -- " + path

	return verifySSHOutput(port, keyPath, "verify secret "+expected.name, command, func(output string) error {
		mode, content, ok := strings.Cut(output, probeSeparator)
		if !ok {
			return errors.New("unexpected secret verify output: missing separator")
		}

		mode = strings.TrimSpace(mode)
		if mode != expected.mode {
			return errors.Errorf("mode %q, want %q", mode, expected.mode)
		}

		if content != expected.content {
			return errors.New("content mismatch")
		}

		return nil
	})
}

type secretStat struct {
	inode, mtime, mode, hash string
}

func readSecretStat(port int, keyPath, path string) (secretStat, error) {
	output, err := sshRun(port, keyPath, "stat -c '%i %Y %a' -- "+path+"; sha256sum -- "+path)
	if err != nil {
		return secretStat{}, errors.Wrapf(err, "read secret stat %s", path)
	}

	lines := strings.Split(strings.TrimRight(output, "\n"), "\n")
	if len(lines) != 2 {
		return secretStat{}, errors.Errorf("unexpected stat output for %s: expected two lines, got %d", path, len(lines))
	}

	fields := strings.Fields(lines[0])
	if len(fields) != secretStatFieldCount {
		return secretStat{}, errors.Errorf("unexpected stat fields for %s: expected %d, got %d", path, secretStatFieldCount, len(fields))
	}

	return secretStat{inode: fields[0], mtime: fields[1], mode: fields[2], hash: strings.TrimSpace(lines[1])}, nil
}

// verifySecretsConditionalSkip proves the sha256 conditional write end to end:
// unchanged command secrets must retain their inode, mtime, content and mode.
// The mode-tampered secret may be rewritten, but its content must stay the same.
func verifySecretsConditionalSkip(config panixConfig, keyPath string) error {
	printPhasef("Phase: Secrets conditional skip")

	const tamperedPath = secretsRemoteRoot + "/" + tamperedSecretName

	roles := scopedISOGuests()
	before := make(map[guestRole]map[string]secretStat, len(roles))

	for _, role := range roles {
		target := role.spec()

		stats, err := readCommandSecretStats(target, keyPath)
		if err != nil {
			return err
		}

		before[role] = stats

		_, err = sshRun(target.port, keyPath, "chmod "+tamperedSecretMode+" -- "+tamperedPath)
		if err != nil {
			return errors.Wrapf(err, "tamper with %s on %s", tamperedPath, target.label)
		}

		fmt.Printf("  %s: broke %s to mode %s before the rerun\n", target.label, tamperedPath, tamperedSecretMode)
	}

	err := runPanixStepWithArgs(panixSecretsSubcommand, "Run panix secrets (skip proof)", config,
		[]string{"--tags", knownGoodNixOSTags},
	)
	if err != nil {
		return err
	}

	for _, role := range roles {
		target := role.spec()

		err = verifyCommandSecretsUnchanged(target, keyPath, before[role])
		if err != nil {
			return err
		}

		fmt.Printf("  %s: command-sourced secrets skipped; tampered mode repaired (inode may change)\n", target.label)
	}

	return nil
}

func readCommandSecretStats(target guestSpec, keyPath string) (map[string]secretStat, error) {
	stats := make(map[string]secretStat)

	for _, expected := range isoSecretExpectations {
		if !expected.commandSource {
			continue
		}

		stat, err := readSecretStat(target.port, keyPath, filepath.Join(secretsRemoteRoot, expected.name))
		if err != nil {
			return nil, errors.Wrapf(err, "capture secret state on %s", target.label)
		}

		stats[expected.name] = stat
	}

	return stats, nil
}

func verifyCommandSecretsUnchanged(target guestSpec, keyPath string, before map[string]secretStat) error {
	after, err := readCommandSecretStats(target, keyPath)
	if err != nil {
		return err
	}

	for _, expected := range isoSecretExpectations {
		if !expected.commandSource {
			continue
		}

		beforeStat, afterStat := before[expected.name], after[expected.name]
		label := "secret " + expected.name + " on " + target.label
		mustSkip := expected.name != tamperedSecretName

		switch {
		case mustSkip && afterStat.inode != beforeStat.inode:
			return errors.Errorf("%s inode changed: %s -> %s", label, beforeStat.inode, afterStat.inode)
		case mustSkip && afterStat.mtime != beforeStat.mtime:
			return errors.Errorf("%s mtime changed: %s -> %s (write was not skipped)", label, beforeStat.mtime, afterStat.mtime)
		case afterStat.hash != beforeStat.hash:
			return errors.Errorf("%s content changed", label)
		case afterStat.mode != expected.mode:
			return errors.Errorf("%s has mode %s, want %s after probe enforcement", label, afterStat.mode, expected.mode)
		}
	}

	return nil
}

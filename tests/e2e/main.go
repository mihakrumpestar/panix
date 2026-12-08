package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/pkg/errors"
)

type testScope string

const (
	testScopeLocal  testScope = "local"
	testScopeRemote testScope = "remote"
	testScopeBoth   testScope = "both"
)

type deployPhase string

const (
	phaseAll       deployPhase = "all"
	phaseBootstrap deployPhase = "bootstrap"
	phaseDeploy    deployPhase = "deploy"
)

type deployType string

const (
	deployAll           deployType = "all"
	deployNixos         deployType = "nixos"
	deployHome          deployType = "home"
	deployPackages      deployType = "packages"
	deployMaid          deployType = "maidConfigurations"
	deploySystemConfigs deployType = "systemConfigs"
)

var errInvalidTestScope = errors.New("invalid test scope, must be local, remote, or both")
var errInvalidPhase = errors.New("invalid phase, must be: all, bootstrap, or deploy")
var errInvalidDeployType = errors.New("invalid deploy-type, must be: all, nixos, home, packages, maidConfigurations, or systemConfigs")

var (
	testScopeFlag  testScope
	phaseFlag      deployPhase
	deployTypeFlag deployType
)

func parseFlags() {
	choiceFlag(&testScopeFlag, "test", "test scope: local, remote, both (default: both)",
		errInvalidTestScope, testScopeBoth, testScopeLocal, testScopeRemote)
	choiceFlag(&phaseFlag, "phase", "deploy phase to run: all, bootstrap, deploy (default: all)",
		errInvalidPhase, phaseAll, phaseBootstrap, phaseDeploy)
	choiceFlag(&deployTypeFlag, "deploy-type",
		"which output types to deploy: all, nixos, home, packages, maidConfigurations, systemConfigs (default: all)",
		errInvalidDeployType, deployAll, deployNixos, deployHome, deployPackages, deployMaid, deploySystemConfigs)

	flag.Parse()
}

func choiceFlag[T ~string](dest *T, name, usage string, invalid error, choices ...T) {
	*dest = choices[0]

	flag.Func(name, usage, func(value string) error {
		for _, choice := range choices {
			if T(value) == choice {
				*dest = choice

				return nil
			}
		}

		return errors.Wrapf(invalid, "%q", value)
	})
}

func (s testScope) local() bool  { return s == testScopeBoth || s == testScopeLocal }
func (s testScope) remote() bool { return s == testScopeBoth || s == testScopeRemote }

func (t deployType) includes(scenario deployType) bool { return t == deployAll || t == scenario }

func validateScenario() error {
	switch {
	case phaseFlag == phaseBootstrap && !deployTypeFlag.includes(deployNixos):
		return errors.New("--phase=bootstrap supports only --deploy-type=all or --deploy-type=nixos")
	case !testScopeFlag.local() && !deployTypeFlag.includes(deployNixos):
		return errors.Errorf("--deploy-type=%s requires --test=local or --test=both", deployTypeFlag)
	case phaseFlag == phaseDeploy && deployTypeFlag.includes(deployNixos):
		// Deploy-only still creates fresh disks, not the guests bootstrapped by
		// an earlier run. The local kexec fixture also needs generated hardware.
		return errors.New("--phase=deploy cannot deploy NixOS to fresh guests; use --phase=all")
	}

	return nil
}

func fullScenario() bool {
	return testScopeFlag == testScopeBoth && phaseFlag == phaseAll && deployTypeFlag == deployAll
}

// e2eHardwareConfigPath supplies the ISO VM's hardware_config.path in
// panix.nix. Set by initDirs inside this checkout's cache, not on the target.
var e2eHardwareConfigPath string

// e2eKexecHardwareConfigPath supplies the kexec VM's hardware_config.path
// in panix.nix and lives inside the testflakes source tree: the flake imports
// it, and flakes cannot import absolute paths outside their source. Set by initDirs.
var e2eKexecHardwareConfigPath string

// Secret fixture contents. Single source of truth: generateSecretFixtures
// writes or encrypts exactly these bytes and ssh.go asserts them on the
// targets.
const (
	e2eCommandSecretContent = "panix-e2e-command-secret\n" //nolint:gosec // test fixture, not a credential
	e2eAgePlainContent      = "panix-e2e-age-secret\n"
	e2eSopsPlainContent     = "panix-e2e-sops-secret: panix-e2e-sops-value\n"
)

func main() {
	parseFlags()

	testStart = time.Now()

	err := runScenario(run)
	if err != nil {
		failAndExit(err)
	}

	if fullScenario() {
		printFinalf("All tests passed!")
	} else {
		printFinalf("Selected tests passed!")
	}
}

func runScenario(runHarness func() error) error {
	err := validateScenario()
	if err != nil {
		return err
	}

	err = runHarness()
	if fullScenario() {
		_ = writeBadgeSVG(err == nil)
	}

	return err
}

func gitHardwareConfig(repoRoot, path, operation string, args ...string) ([]byte, error) {
	rel, err := filepath.Rel(repoRoot, path)
	if err != nil || !filepath.IsLocal(rel) || rel == "." {
		return nil, errors.Errorf("hardware config path %q is outside the checkout", path)
	}

	command := append([]string{"-C", repoRoot, "--literal-pathspecs", operation}, args...)
	output, err := exec.CommandContext(context.Background(), "git", append(command, "--", rel)...).Output() //nolint:gosec // args are test-controlled

	return output, errors.Wrapf(err, "git %s", operation)
}

// Bootstrap must generate these files from scratch, without taking ownership of
// an existing file or index entry from another run or the user.
func requireUnusedHardwareConfigs(repoRoot string, paths ...string) error {
	for _, path := range paths {
		_, err := os.Lstat(path)
		if err == nil {
			return errors.Errorf("hardware config path already exists: %s", path)
		}

		if !errors.Is(err, os.ErrNotExist) {
			return errors.Wrapf(err, "check hardware config path %s", path)
		}

		indexed, err := gitHardwareConfig(repoRoot, path, "ls-files", "--with-tree=HEAD", "-z")
		if err != nil {
			return errors.Wrapf(err, "check Git index and HEAD for hardware config %s", path)
		}

		if len(indexed) != 0 {
			return errors.Errorf("hardware config path is already in the Git index or HEAD: %s", path)
		}
	}

	return nil
}

// Only the intent-to-add entry generated by Panix can be unstaged. If someone
// fully staged the file during the run, leave both the file and index alone.
func cleanupGeneratedHardwareConfig(repoRoot, path string) {
	indexed, err := gitHardwareConfig(repoRoot, path, "ls-files", "-z")
	if err != nil {
		return
	}

	if len(indexed) != 0 {
		var status []byte

		status, err = gitHardwareConfig(repoRoot, path, "status", "--porcelain=v1", "--untracked-files=no")
		if err != nil || !strings.HasPrefix(string(status), " A ") {
			return
		}

		_, err = gitHardwareConfig(repoRoot, path, "restore", "--staged", "--quiet")
		if err != nil {
			return
		}
	}

	_ = os.Remove(path)
}

// cleanupGeneratedHardwareConfigs removes the hardware configs a run generated
// so a finished run leaves no files and no git status residue behind.
func cleanupGeneratedHardwareConfigs() {
	root := findProjectRoot()
	cleanupGeneratedHardwareConfig(root, e2eHardwareConfigPath)
	cleanupGeneratedHardwareConfig(root, e2eKexecHardwareConfigPath)
}

func run() error {
	cacheServer, err := startNixCacheServer()
	if err != nil {
		return err
	}

	defer killAndReap(cacheServer)

	err = runChecks()
	if err != nil {
		return err
	}

	generatesHardwareConfigs := testScopeFlag.local() && phaseFlag != phaseDeploy
	if generatesHardwareConfigs {
		err = requireUnusedHardwareConfigs(findProjectRoot(), e2eHardwareConfigPath, e2eKexecHardwareConfigPath)
		if err != nil {
			return err
		}
	}

	res, err := phase0Setup()
	if err != nil {
		return err
	}

	vms := &testVMs{}
	defer vms.kill()

	err = startTestVMs(vms, res)
	if err != nil {
		return err
	}

	if generatesHardwareConfigs {
		defer cleanupGeneratedHardwareConfigs()
	}

	return runDeployPhases(res)
}

func runDeployPhases(res *testResources) error {
	inputs := panixFixtureInputs{
		Scope:                   testScopeFlag,
		E2EDir:                  e2eDir(),
		KeyPath:                 res.keyPath,
		KexecInstallerPath:      res.kexecInstallerPath,
		NixInstallerPath:        res.nixInstallerPath,
		ISOHardwareConfigPath:   e2eHardwareConfigPath,
		KexecHardwareConfigPath: e2eKexecHardwareConfigPath,
	}

	phases := []struct {
		phase deployPhase
		run   func(panixConfig, string) error
	}{
		{phaseBootstrap, runBootstrapPhase},
		{phaseDeploy, runDeployPhase},
	}

	for _, step := range phases {
		if phaseFlag != phaseAll && phaseFlag != step.phase {
			continue
		}

		inputs.Phase = step.phase

		err := withPanixConfig(inputs, func(config panixConfig) error {
			return step.run(config, res.keyPath)
		})
		if err != nil {
			return err
		}
	}

	return nil
}

func runBootstrapPhase(config panixConfig, keyPath string) error {
	printPhasef("Phase: Bootstrap deploy")

	err := runPanixStepWithArgs(panixDeploySubcommand, "Run panix deploy", config, nil)
	if err != nil {
		return err
	}

	return verifyAll(keyPath)
}

func runDeployPhase(config panixConfig, keyPath string) error {
	if deployTypeFlag.includes(deployNixos) {
		err := runDeployNixOS(config, keyPath)
		if err != nil {
			return err
		}
	}

	// The remaining fixtures' tags exist only when the scope includes local.
	if !testScopeFlag.local() {
		return nil
	}

	for _, step := range []struct {
		typ         deployType
		label, tags string
		verify      func(string) error
	}{
		{deployHome, "home-manager", "homeConfigurations", verifyHomeManager},
		{deployPackages, "packages", "packages", verifyPackages},
		{deployMaid, "maid", "maidConfigurations", verifyMaidPackages},
		// Use the attribute tag: the other systemConfigs output tests nix-install.
		{deploySystemConfigs, "system-manager", "test-system-manager", verifySystemManagers},
	} {
		if !deployTypeFlag.includes(step.typ) {
			continue
		}

		printPhasef("Phase: Deploy " + step.label)

		err := runTaggedDeploy(config, step.label, step.tags)
		if err != nil {
			return err
		}

		err = step.verify(keyPath)
		if err != nil {
			return err
		}
	}

	if deployTypeFlag.includes(deploySystemConfigs) {
		return runDeploySystemManagerNixInstall(config, keyPath)
	}

	return nil
}

// Use attribute tags rather than the type tag: test-vm-failing is deployed
// only by the auto-rollback test.
const knownGoodNixOSTags = "test-vm,test-vm-kexec,test-vm-remote"

func runDeployNixOS(config panixConfig, keyPath string) error {
	printPhasef("Phase: Deploy NixOS")

	err := runTaggedDeploy(config, "nixos", knownGoodNixOSTags)
	if err != nil {
		return err
	}

	err = verifyAll(keyPath)
	if err != nil {
		return err
	}

	err = verifySecretsConditionalSkip(config, keyPath)
	if err != nil {
		return err
	}

	// Auto-rollback needs the fresh known-good generation from this deploy.
	if testScopeFlag.local() {
		return runDeployAutoRollback(config, keyPath)
	}

	return nil
}

// runDeployAutoRollback deploys the always-failing test-vm-failing config
// (auto_rollback = true) after the regular NixOS deploy has left a known-good
// generation, expecting activation to fail and the previous closure restored.
func runDeployAutoRollback(config panixConfig, keyPath string) error {
	printPhasef("Phase: Deploy NixOS with auto-rollback")

	closureBefore, err := readSystemProfileClosure(keyPath)
	if err != nil {
		return errors.Wrap(err, "read system closure before failing deploy")
	}

	genBefore, err := readSystemProfileGeneration(keyPath)
	if err != nil {
		return errors.Wrap(err, "read system generation before failing deploy")
	}

	fmt.Printf("  before: closure=%s generation=%d\n", closureBefore, genBefore)

	outputPath := filepath.Join(logDirPath, "panix-auto-rollback-output.log")

	err = runPanixDeployToLog(config, []string{"--tags", "test-vm-failing"}, outputPath)
	if err == nil {
		return errors.Errorf("expected auto-rollback deploy to fail; see %s", outputPath)
	}

	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() <= 0 {
		return errors.Wrapf(err, "unexpected auto-rollback command failure; see %s", outputPath)
	}

	closureAfter, err := readSystemProfileClosure(keyPath)
	if err != nil {
		return errors.Wrapf(err, "read system closure after rollback; see %s", outputPath)
	}

	genAfter, err := readSystemProfileGeneration(keyPath)
	if err != nil {
		return errors.Wrapf(err, "read system generation after rollback; see %s", outputPath)
	}

	fmt.Printf("  after: closure=%s generation=%d\n", closureAfter, genAfter)

	// Same closure as before (rollback restored it) but a higher generation
	// (activation ran and mutated the profile before failing, rather than
	// failing at build).
	if closureAfter != closureBefore {
		return errors.Errorf("expected rollback to restore closure %s, got %s; see %s", closureBefore, closureAfter, outputPath)
	}

	if genAfter <= genBefore {
		return errors.Errorf("expected generation to advance (activation ran), before=%d after=%d; see %s", genBefore, genAfter, outputPath)
	}

	fmt.Printf("  ✓ Rollback verified after intentional activation failure (details: %s)\n", outputPath)

	return nil
}

func runTaggedDeploy(config panixConfig, label, tags string) error {
	return runPanixStepWithArgs(panixDeploySubcommand, "Run panix deploy ("+label+")", config, []string{"--tags", tags})
}

// runDeploySystemManagerNixInstall brackets this separate deploy with the
// Nix-less premise and proof of installation, activation and live-root secrets.
// The air-gapped guest receives the prebuilt installer over SSH, with the
// installer's diagnostics check-in disabled.
func runDeploySystemManagerNixInstall(config panixConfig, keyPath string) error {
	printPhasef("Phase: Deploy system-manager (nix-install bootstrap)")

	err := verifyNixAbsent(debianNonixVM.spec().port, keyPath)
	if err != nil {
		return err
	}

	err = runTaggedDeploy(config, "system-manager nix-install bootstrap", "test-system-manager-nixinstall")
	if err != nil {
		return err
	}

	return verifySystemManagerNixInstall(keyPath)
}

func runChecks() error {
	for _, check := range []func() error{checkKVM, checkDeps, initDirs} {
		err := check()
		if err != nil {
			return err
		}
	}

	return nil
}

type testResources struct {
	keyPath            string
	installerISOPath   string
	kexecInstallerPath string
	nixInstallerPath   string
	debianImagePath    string
	debianNixImagePath string
	guestMedia         [guestCount]guestMedia
}

func phase0Setup() (*testResources, error) {
	printPhasef("Phase 0: Setup - prepare artifacts")

	res := &testResources{}

	err := simpleStep("Resolve SSH keys", storePath(&res.keyPath, ensureSSHKeys))
	if err != nil {
		return nil, err
	}

	err = simpleStep("Bake Debian image (rsync pre-install)", storePath(&res.debianImagePath, bakeDebianImage))
	if err != nil {
		return nil, err
	}

	if testScopeFlag.local() {
		err = simpleStep("Bake Debian image (nix pre-install)", storePath(&res.debianNixImagePath, bakeDebianNixImage))
		if err != nil {
			return nil, err
		}
	}

	err = buildNixArtifacts(res)
	if err != nil {
		return nil, err
	}

	err = simpleStep("Generate secret fixtures", generateSecretFixtures)
	if err != nil {
		return nil, err
	}

	err = createDisks(res)
	if err != nil {
		return nil, err
	}

	return res, nil
}

// generateSecretFixtures creates the age identity plus the plaintext,
// age-encrypted and sops-encrypted fixtures in the gitignored .cache dir: no
// key material or ciphertext is ever committed. The plaintext local_path
// fixture (testflakes/secret-fixture.txt) is committed separately. age,
// age-keygen and sops come from the devbox environment on PATH.
func generateSecretFixtures() error {
	ageKeyPath := filepath.Join(cacheDirPath, "age.key")
	ageSecretPath := filepath.Join(cacheDirPath, "secret.age")
	sopsSecretPath := filepath.Join(cacheDirPath, "secret.sops.yaml")

	agePlainPath := filepath.Join(cacheDirPath, "secret-plain.txt")
	sopsPlainPath := filepath.Join(cacheDirPath, "secret-plain.yaml")

	for _, file := range []struct{ path, content string }{
		{agePlainPath, e2eAgePlainContent},
		{sopsPlainPath, e2eSopsPlainContent},
	} {
		err := os.WriteFile(file.path, []byte(file.content), filePerm)
		if err != nil {
			return errors.Wrapf(err, "write plaintext fixture %s", file.path)
		}
	}

	// Regenerate the identity each run; the fixture plaintext stays fixed.
	_ = os.Remove(ageKeyPath)

	err := runFixtureCommand("age-keygen", "age-keygen", "-o", ageKeyPath)
	if err != nil {
		return err
	}

	keyOutput, err := exec.CommandContext(context.Background(), "age-keygen", "-y", ageKeyPath).Output() //nolint:gosec // test-controlled args
	if err != nil {
		return errors.Wrap(err, "age-keygen -y")
	}

	recipient := strings.TrimSpace(string(keyOutput))

	err = runFixtureCommand("age encrypt", "age", "-e", "-r", recipient, "-o", ageSecretPath, agePlainPath)
	if err != nil {
		return err
	}

	encrypted, err := exec.CommandContext(context.Background(), "sops", //nolint:gosec // test-controlled fixture generation
		"--encrypt", "--age", recipient, "--input-type", "yaml", "--output-type", "yaml", sopsPlainPath).Output()
	if err != nil {
		return errors.Wrap(err, "sops encrypt")
	}

	return errors.Wrap(os.WriteFile(sopsSecretPath, encrypted, filePerm), "write sops fixture")
}

// runFixtureCommand runs a fixture tool, folding combined output into the
// error so a failure names the tool and its diagnostics.
func runFixtureCommand(name string, args ...string) error {
	//nolint:gosec // test-controlled fixture tooling
	output, err := exec.CommandContext(context.Background(), args[0], args[1:]...).CombinedOutput()
	if err != nil {
		return errors.Wrapf(err, "%s: %s", name, strings.TrimSpace(string(output)))
	}

	return nil
}

// storePath adapts a path-producing task for the sequential and parallel steps.
func storePath(target *string, task func() (string, error)) func() error {
	return func() error {
		path, err := task()
		*target = path

		return err
	}
}

func scheduleClosureBuild(group *parallelGroup, label, name, attr string) {
	group.Go(label, func() error { return preBuildClosure(name, attr) })
}

func buildNixArtifacts(res *testResources) error {
	parGroup := newParallelGroup()

	parGroup.Go("Build kexec installer", storePath(&res.kexecInstallerPath, buildKexecInstaller))
	parGroup.Go("Build NixOS installer ISO", storePath(&res.installerISOPath, buildInstallerISO))
	scheduleClosureBuild(parGroup, "Pre-build test-vm closure", "test-vm",
		"nixosConfigurations.test-vm.config.system.build.toplevel")
	// The local kexec fixture prebuilds after Bootstrap generates the hardware
	// config it imports. That file does not exist yet.

	if testScopeFlag.local() {
		// The nix-install scenario is local-only; this output is the binary itself.
		parGroup.Go("Build nix-installer", storePath(&res.nixInstallerPath, func() (string, error) {
			return nixBuild("nix-installer")
		}))
		scheduleClosureBuild(parGroup, "Pre-build test-vm-failing closure", "test-vm-failing",
			"nixosConfigurations.test-vm-failing.config.system.build.toplevel")
		scheduleClosureBuild(parGroup, "Pre-build home-manager closure", "home-manager",
			"homeConfigurations.test-home.activationPackage")
		scheduleClosureBuild(parGroup, "Pre-build home-manager (alice) closure", "home-manager-alice",
			"homeConfigurations.test-home-alice.activationPackage")
		scheduleClosureBuild(parGroup, "Pre-build test-package closure", "test-package", "test-package")
		scheduleClosureBuild(parGroup, "Pre-build maid closure", "maid", "maidConfigurations.test-maid")
		scheduleClosureBuild(parGroup, "Pre-build system-manager closure", "system-manager",
			"systemConfigs.test-system-manager")
		scheduleClosureBuild(parGroup, "Pre-build system-manager nix-install closure", "system-manager nixinstall",
			"systemConfigs.test-system-manager-nixinstall")
	}

	if testScopeFlag.remote() {
		scheduleClosureBuild(parGroup, "Pre-build test-vm-remote closure", "test-vm-remote",
			"nixosConfigurations.test-vm-remote.config.system.build.toplevel")
		scheduleClosureBuild(parGroup, "Pre-build test-vm-remote disko script", "test-vm-remote disko",
			"nixosConfigurations.test-vm-remote.config.system.build.diskoScript")
	}

	return parGroup.Wait()
}

func simpleStep(name string, fn func() error) error {
	step := startStep("%s", name)

	err := fn()
	if err != nil {
		step.Fail(err)

		return err
	}

	step.Done()

	return nil
}

func runPanixStepWithArgs(subcommand, name string, config panixConfig, extraArgs []string) error {
	start := time.Now()

	stopSequentialMgr()
	fmt.Printf("  → %s\n", name)

	err := runPanixCommandWithArgs(subcommand, config, extraArgs)
	printStepResult(name, start, err)

	if err != nil {
		fmt.Printf("    see logs in: %s/panix-%s.*.log\n", logDirPath, config.phase)
	}

	return err
}

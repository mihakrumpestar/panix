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
	flag.Func("test", "test scope: local, remote, both (default: both)", func(val string) error {
		switch testScope(val) {
		case testScopeLocal, testScopeRemote, testScopeBoth:
			testScopeFlag = testScope(val)

			return nil
		default:
			return errors.Wrapf(errInvalidTestScope, "%q", val)
		}
	})

	flag.Func("phase", "deploy phase to run: all, bootstrap, deploy (default: all)", func(val string) error {
		switch deployPhase(val) {
		case phaseAll, phaseBootstrap, phaseDeploy:
			phaseFlag = deployPhase(val)

			return nil
		default:
			return errors.Wrapf(errInvalidPhase, "%q", val)
		}
	})

	flag.Func("deploy-type", "which output types to deploy: all, nixos, home, packages, maidConfigurations, systemConfigs (default: all)",
		func(val string) error {
			switch deployType(val) {
			case deployAll, deployNixos, deployHome, deployPackages, deployMaid, deploySystemConfigs:
				deployTypeFlag = deployType(val)

				return nil
			default:
				return errors.Wrapf(errInvalidDeployType, "%q", val)
			}
		})

	flag.Parse()

	if testScopeFlag == "" {
		testScopeFlag = testScopeBoth
	}

	if phaseFlag == "" {
		phaseFlag = phaseAll
	}

	if deployTypeFlag == "" {
		deployTypeFlag = deployAll
	}
}

func (s testScope) local() bool  { return s == testScopeBoth || s == testScopeLocal }
func (s testScope) remote() bool { return s == testScopeBoth || s == testScopeRemote }

func (t deployType) includes(scenario deployType) bool { return t == deployAll || t == scenario }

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

	err := run()
	if err != nil {
		_ = writeBadgeSVG(false)

		failAndExit(err)
	}
}

// cleanupGeneratedHardwareConfig drops the intent-to-add index entry panix
// created for a generated config (only when the path lives inside the repo)
// and removes the file. Best effort: it must never mask the test result.
func cleanupGeneratedHardwareConfig(repoRoot, path string) {
	rel, err := filepath.Rel(repoRoot, path)
	if err == nil && filepath.IsLocal(rel) {
		_ = exec.CommandContext(context.Background(), "git", "-C", repoRoot, //nolint:gosec // args are test-controlled paths, not user input
			"restore", "--staged", "--quiet", "--", rel).Run()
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
	testStart = time.Now()

	cacheServer, err := startNixCacheServer()
	if err != nil {
		return err
	}

	defer func() {
		if cacheServer != nil && cacheServer.Process != nil {
			_ = cacheServer.Process.Kill()
			_ = cacheServer.Wait()
		}
	}()

	err = runChecks()
	if err != nil {
		return err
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

	defer cleanupGeneratedHardwareConfigs()

	err = runDeployPhases(res)
	if err != nil {
		return err
	}

	printFinalf("All tests passed!")

	_ = writeBadgeSVG(true)

	return nil
}

func runDeployPhases(res *testResources) error {
	inputs := panixFixtureInputs{
		Scope:                   testScopeFlag,
		E2EDir:                  filepath.Join(findProjectRoot(), "tests", "e2e"),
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

	// Hardware configs are written LOCALLY during this phase: drop stale files
	// so an earlier run cannot satisfy the kexec flake import or verification.
	_ = os.Remove(e2eHardwareConfigPath)
	_ = os.Remove(e2eKexecHardwareConfigPath)

	err := runPanixDeployStep("Run panix deploy", config, nil)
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
	return runPanixDeployStep("Run panix deploy ("+label+")", config, []string{"--tags", tags})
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
	err := checkKVM()
	if err != nil {
		return err
	}

	err = checkDeps()
	if err != nil {
		return err
	}

	return initDirs()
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

	parGroup := newParallelGroup()
	parGroup.Go("Resolve SSH keys", storePath(&res.keyPath, ensureSSHKeys))

	err := parGroup.Wait()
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

	err := os.WriteFile(agePlainPath, []byte(e2eAgePlainContent), filePerm)
	if err != nil {
		return errors.Wrap(err, "write age plaintext fixture")
	}

	err = os.WriteFile(sopsPlainPath, []byte(e2eSopsPlainContent), filePerm)
	if err != nil {
		return errors.Wrap(err, "write sops plaintext fixture")
	}

	// Regenerate the identity every run so the fixtures are deterministic.
	_ = os.Remove(ageKeyPath)

	err = runFixtureCommand("age-keygen", "age-keygen", "-o", ageKeyPath)
	if err != nil {
		return err
	}

	recipient, err := fixtureCommandOutput("age-keygen -y", "age-keygen", "-y", ageKeyPath)
	if err != nil {
		return err
	}

	err = runFixtureCommand("age encrypt", "age", "-e", "-r", recipient, "-o", ageSecretPath, agePlainPath)
	if err != nil {
		return err
	}

	encrypted, err := exec.CommandContext(context.Background(), "sops", //nolint:gosec // test-controlled fixture generation
		"--encrypt", "--age", recipient, "--input-type", "yaml", "--output-type", "yaml", sopsPlainPath).Output()
	if err != nil {
		return errors.Wrap(err, "sops encrypt")
	}

	err = os.WriteFile(sopsSecretPath, encrypted, filePerm)
	if err != nil {
		return errors.Wrap(err, "write sops fixture")
	}

	return nil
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

// fixtureCommandOutput runs a fixture tool and returns its trimmed stdout.
func fixtureCommandOutput(name string, args ...string) (string, error) {
	//nolint:gosec // test-controlled fixture tooling
	output, err := exec.CommandContext(context.Background(), args[0], args[1:]...).Output()
	if err != nil {
		return "", errors.Wrap(err, name)
	}

	return strings.TrimSpace(string(output)), nil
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
	// test-vm-kexec is intentionally NOT pre-built: it imports the hardware
	// config generated during Bootstrap, which does not exist yet.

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

func runPanixDeployStep(name string, config panixConfig, extraArgs []string) error {
	return runPanixStepWithArgs(panixDeploySubcommand, name, config, extraArgs)
}

func runPanixStepWithArgs(subcommand, name string, config panixConfig, extraArgs []string) error {
	start := time.Now()

	fmt.Printf("  → %s\n", name)

	err := runPanixCommandWithArgs(subcommand, config, extraArgs)
	elapsed := formatElapsed(time.Since(start))

	if err != nil {
		fmt.Printf("  ✗ %s  FAILED (%s): %s\n", name, elapsed, err)
		fmt.Printf("    see logs in: %s/panix-%s.*.log\n", logDirPath, config.phase)

		return err
	}

	fmt.Printf("  ✓ %s  %s\n", name, elapsed)

	return nil
}

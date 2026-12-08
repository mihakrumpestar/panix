package activate

import (
	"context"
	"fmt"
	"os/exec"
	"slices"
	"strconv"
	"strings"

	"github.com/mihakrumpestar/panix/internal/config/flags"
	"github.com/mihakrumpestar/panix/internal/config/nix"
	"github.com/mihakrumpestar/panix/internal/config/tree/fleet"
	"github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/mihakrumpestar/panix/internal/executioner"
	"github.com/mihakrumpestar/panix/internal/logs/command"
	"github.com/mihakrumpestar/panix/internal/runtimevars"
	"github.com/mihakrumpestar/panix/internal/workflow/phasehandler"
	"github.com/mihakrumpestar/panix/internal/workflow/phaseops"
	"github.com/mihakrumpestar/panix/nix/config"
	"github.com/mihakrumpestar/panix/pkg/argv"
	"github.com/mihakrumpestar/panix/pkg/shellquote"
	"github.com/pkg/errors"
)

type Handler struct {
	ActivationMode flags.ActivationMode
}

func (h Handler) RunPhase(exc *executioner.Executioner, fleetLeaf *fleet.FleetLeaf) error {
	metaBuild := fleetLeaf.Installable.MetaBuild
	if metaBuild == nil || metaBuild.Closure == "" {
		return errors.New("activation requires the build phase to have produced a closure")
	}

	machine := fleetLeaf.Machine
	systemClosure := metaBuild.Closure

	// Missing inspect data can neither confirm an existing installation nor
	// authorize installing to /mnt. Validate the target before installing.
	metaInspect := machine.MetaInspect.Load()
	shouldBootstrap := !isConfirmedBootstrapped(metaInspect) || machine.Bootstrap.ForceBootstrap

	if fleetLeaf.Installable.Preset.BootstrapsNixOS() && shouldBootstrap {
		err := validateNixOSInstallTarget(metaInspect)
		if err != nil {
			return err
		}

		return executeBootstrap(exc, machine, &fleetLeaf.Installable.Nix, systemClosure)
	}

	// Inspect validated the su -l precondition on its own connection, but
	// the bootstrap reboot can switch the active SSH since then: re-probe
	// rootness and re-validate before any wrapped command runs.
	if fleetLeaf.Installable.User != "" {
		err := phaseops.RefreshSuperuser(exc, machine)
		if err != nil {
			return err //nolint:wrapcheck // error is pre-annotated with its own context
		}

		err = phaseops.ValidateTargetUser(fleetLeaf.Installable, machine)
		if err != nil {
			return err //nolint:wrapcheck // error names installable, target user, and executing user
		}
	}

	return executeActivation(exc, h.ActivationMode, fleetLeaf, systemClosure, &fleetLeaf.Installable.Nix)
}

func isConfirmedBootstrapped(metaInspect *machine.MetaInspect) bool {
	return metaInspect != nil && metaInspect.Inspected && metaInspect.Bootstrapped
}

// validateNixOSInstallTarget fails closed before the destructive
// nixos-install --root /mnt path: inspect must have succeeded, and a host that
// still requires kexec is not a NixOS installer yet (bootstrap was skipped).
func validateNixOSInstallTarget(metaInspect *machine.MetaInspect) error {
	if metaInspect == nil || !metaInspect.Inspected {
		// nixos-install --root /mnt followed by a reboot is destructive on
		// a live host; require a successful inspect before any install.
		return errors.New("inspect phase did not run; refusing to install to /mnt")
	}

	if metaInspect.RequiresKexec {
		// A non-NixOS host must first kexec into the NixOS installer (and
		// run disko); nixos-install cannot target the live host's /mnt.
		return errors.New("target is not a NixOS installer (requires kexec); refusing to install to /mnt")
	}

	return nil
}

func executeActivation(
	exc *executioner.Executioner,
	activationMode flags.ActivationMode,
	fleetLeaf *fleet.FleetLeaf,
	closure string,
	nixCfg *nix.NixConfig,
) error {
	preset := &fleetLeaf.Installable.Preset

	mode := preset.ActivationDefaultMode
	if fleetLeaf.Installable.ActivationMode != "" {
		mode = fleetLeaf.Installable.ActivationMode
	}

	override := activationMode.Get(fleetLeaf.Installable.Type.String())
	if override != "" {
		mode = override
	}

	// Pre hooks gate the activation: a failure skips it and fails the
	// machine without rollback, the system is untouched.
	preErr := exc.ExecuteHooks(
		fleetLeaf.Machine.ActivationHooks.Pre,
		"pre activation hook",
		activationHookEnv(fleetLeaf, hookPhasePre, mode, closure),
	)
	if preErr != nil {
		return errors.Wrap(preErr, "pre activation hooks failed")
	}

	activationErr := phaseops.Activate(exc, fleetLeaf.Machine, *preset, closure, mode, fleetLeaf.Installable.User, nixCfg)
	// A non-mutating activation needs neither follow-up hooks nor rollback.
	if slices.Contains(preset.NonMutatingModes, mode) {
		return activationErr //nolint:wrapcheck // error already reports the failing step
	}

	if activationErr == nil {
		// A hook failure must not roll back a successful activation.
		postErr := exc.ExecuteHooks(
			fleetLeaf.Machine.ActivationHooks.Post,
			"post activation hook",
			activationHookEnv(fleetLeaf, hookPhasePost, mode, closure),
		)

		return errors.Wrap(postErr, "post activation hooks failed")
	}

	// Rollback needs a profile and a live context. A package preflight
	// failure stopped before Panix could change the profile.
	if !fleetLeaf.Machine.AutoRollback || preset.ProfilePath == "" ||
		errors.Is(activationErr, context.Canceled) || errors.Is(activationErr, phaseops.ErrPackageActivationPreflight) {
		return activationErr //nolint:wrapcheck // error already reports the failing step
	}

	return autoRollbackToPreviousGeneration(exc, fleetLeaf, *preset, nixCfg, activationErr)
}

// Hook phases exported to hooks as PANIX_HOOK_PHASE.
const (
	hookPhasePre  = "pre"
	hookPhasePost = "post"
)

// activationHookEnv builds the environment exported to every activation hook
// invocation. Values unavailable on this path (no inspect data, no profile)
// export as empty strings.
func activationHookEnv(fleetLeaf *fleet.FleetLeaf, hookPhase, mode, closure string) []string {
	var prevGeneration string

	mi := fleetLeaf.Machine.MetaInspect.Load()
	if mi != nil && mi.Generations != nil {
		prevGeneration = strconv.FormatUint(uint64(mi.Generations.Current), 10)
	}

	return []string{
		"PANIX_HOOK_PHASE=" + hookPhase,
		"PANIX_CLOSURE=" + closure,
		"PANIX_PROFILE_PATH=" + fleetLeaf.Installable.Preset.ProfilePath,
		"PANIX_PREV_GENERATION=" + prevGeneration,
		"PANIX_ACTIVATION_MODE=" + mode,
		"PANIX_INSTALLABLE=" + fleetLeaf.Installable.Name.String(),
		"PANIX_MACHINE=" + fleetLeaf.Machine.Name.String(),
	}
}

func autoRollbackToPreviousGeneration(
	exc *executioner.Executioner,
	fleetLeaf *fleet.FleetLeaf,
	preset installable.Preset,
	nixCfg *nix.NixConfig,
	originalErr error,
) error {
	metaInspect := fleetLeaf.Machine.MetaInspect.Load()
	if metaInspect == nil || metaInspect.Generations == nil || len(metaInspect.Generations.Available) == 0 {
		return originalErr
	}

	// metaInspect.Generations.Current is the pre-activation generation captured
	// during Inspect. It must NOT be refreshed after the failed activation,
	// otherwise the rollback would target the broken generation just activated.
	targetGen := metaInspect.Generations.Current

	// Announce the rollback in the command log: the following steps belong
	// to the pre-deploy generation, not a fresh deploy.
	logErr := exc.ExecFn(
		"auto rollback",
		"activation failed, rolling back to previous generation",
		"auto rollback failed",
		func(log *command.CommandLog) error {
			log.Output.Write(fmt.Appendf(nil, "activation failed: rolling back to generation %d", targetGen))

			return nil
		},
	)
	if logErr != nil {
		return errors.Wrapf(originalErr, "auto-rollback failed: %v", logErr)
	}

	resolveErr, rollbackErr := phaseops.ActivateGeneration(
		exc, fleetLeaf.Machine, preset, fleetLeaf.Installable.User, targetGen, nixCfg)
	if resolveErr != nil {
		return errors.Wrapf(originalErr, "auto-rollback failed to resolve generation: %v", resolveErr)
	}

	if rollbackErr != nil {
		return errors.Wrapf(originalErr, "auto-rollback failed: %v", rollbackErr)
	}

	return errors.Wrap(originalErr, "auto-rollback succeeded")
}

func executeBootstrap(exc *executioner.Executioner, machine *machine.Machine, nixCfg *nix.NixConfig, systemClosure string) error {
	// nixos-install writes to /mnt and installs the bootloader, so it must
	// run elevated, with the env(1) argv inside the sudo wrapper to survive
	// env_reset. The binary must be resolved before elevation.
	installArgv, installLabel, err := nixosInstallArgv(exc, nixCfg, systemClosure)
	if err != nil {
		return err
	}

	err = exc.Exec(
		"nixos-install",
		"installing NixOS",
		installLabel+" failed",
		argv.Argv(machine.MaybeSudo(), installArgv),
		executioner.Trim(),
	)
	if err != nil {
		return errors.Wrap(err, installLabel+" failed")
	}

	err = exc.ExecuteHooks(machine.Bootstrap.PostBootstrapInstallHooks, "post bootstrap install hook", nil)
	if err != nil {
		return errors.Wrap(err, "post bootstrap install hooks failed")
	}

	if machine.Bootstrap.DisableAutomaticReboot {
		return runProvisionedHooks(exc, machine)
	}

	err = verifyInstalledSystem(exc, machine, installedSystemProfile, systemClosure)
	if err != nil {
		return err
	}

	// A failed reboot command or SSH wait does not prove that the target is
	// still the installer. Once reboot is attempted, never reinstall on retry.
	err = performReboot(exc, machine)
	if err == nil {
		err = runProvisionedHooks(exc, machine)
	}

	err = errors.Wrap(err, "automatic reboot was attempted; refusing to repeat NixOS installation")

	return phasehandler.NoRetry(err) //nolint:wrapcheck // cause is wrapped above
}

func runProvisionedHooks(exc *executioner.Executioner, machine *machine.Machine) error {
	err := exc.ExecuteHooks(machine.Bootstrap.PostBootstrapProvisionedHooks, "post bootstrap provisioned hook", nil)

	return errors.Wrap(err, "post bootstrap provisioned hooks failed")
}

// installedSystemProfile is the profile nixos-install writes under --root /mnt
// (nixos-install runs `nix-env --profile <root>/nix/var/nix/profiles/system
// --set <system>`).
const installedSystemProfile = "/mnt/nix/var/nix/profiles/system"

// verifyInstalledSystem resolves the installed system profile and requires it to
// be the closure that was built.
//
// nixos-install is judged by exit status, so an overridden command that exits 0
// without installing would otherwise reach the irreversible reboot with no system
// on disk. readlink -f is not overridable, so this checks the install's effect
// rather than the tool's claim: without -f it returns only the generation link
// name (system-1-link), not the closure.
func verifyInstalledSystem(exc *executioner.Executioner, machine *machine.Machine, profilePath, systemClosure string) error {
	err := exc.Exec(
		"verify installed system",
		"verifying the installed system profile",
		"installed system profile does not resolve to the built closure",
		argv.Argv(machine.MaybeSudo(), []string{"readlink", "-f", profilePath}),
		executioner.Trim(),
		executioner.OnSuccess(func(log *command.CommandLog) error {
			return requireInstalledClosure(profilePath, string(log.Output.LastLine()), systemClosure)
		}),
		executioner.OnDryRun(func() {}),
	)

	return err //nolint:wrapcheck // error is pre-annotated with statusIfFailed
}

// requireInstalledClosure compares the profile readback with the built closure,
// so an installer that exited 0 without installing fails before the reboot.
func requireInstalledClosure(profilePath, installed, systemClosure string) error {
	if installed != systemClosure {
		return errors.Errorf(
			"%s resolves to %q, not the built closure %q: refusing to reboot, the install did not take effect",
			profilePath, installed, systemClosure,
		)
	}

	return nil
}

// nixosInstallArgv builds the un-elevated nixos-install argv and the label the
// step reports: the configured command with its executable resolved using the
// effective installer PATH, the env(1) prefix, the default flags (which carry
// the system closure and the target root), then the extra flags.
func nixosInstallArgv(
	exc *executioner.Executioner,
	nixCfg *nix.NixConfig,
	systemClosure string,
) ([]string, string, error) {
	command := nixCfg.NixosInstallCommand
	if len(command) == 0 {
		command = nixconfig.StockNixosInstallCommand()
	}

	flags, err := phaseops.ExpandFlags("nixos_install_default_flags", nixCfg.NixosInstallDefaultFlags,
		runtimevars.Vars{runtimevars.Closure: systemClosure})
	if err != nil {
		return nil, "", err //nolint:wrapcheck // error already names the field
	}

	// Without the closure the built-in installer installs whatever it finds in the
	// target's /etc/nixos instead of the system that was built, and the mistake
	// would only surface after the disk was written. Extra flags count too, so a
	// user can move the operand there. Any prefix element is checked, because a
	// wrapper such as ["env", "X=1", "nixos-install"] still runs the installer.
	if phaseops.CommandInvokes(command, "nixos-install") &&
		!slices.Contains(slices.Concat(flags, nixCfg.NixosInstallFlags), systemClosure) {
		return nil, "", errors.New(
			"nixos_install_default_flags dropped the built closure: the built-in nixos-install needs $PANIX_CLOSURE",
		)
	}

	installEnv := nixCfg.GetNixosInstallEnv()

	var pathAssignment string

	if index := slices.IndexFunc(installEnv, func(entry string) bool { return strings.HasPrefix(entry, "PATH=") }); index >= 0 {
		pathAssignment = installEnv[index]
	}

	resolved, err := resolveCommandPath(exc, command[0], pathAssignment)
	if err != nil {
		return nil, "", err
	}

	installArgv := argv.Argv(command, flags, nixCfg.NixosInstallFlags)
	installArgv[0] = resolved

	return executioner.WithEnv(installEnv, installArgv), strings.Join(command, " "), nil
}

// isSSHDisconnect reports ssh's connection-lost exit status (255), which a
// command that takes the host down returns instead of a remote exit code.
func isSSHDisconnect(err error) bool {
	const sshConnectionLostStatus = 255

	var exitErr *exec.ExitError

	return errors.As(err, &exitErr) && exitErr.ExitCode() == sshConnectionLostStatus
}

// resolveCommandPath resolves commands un-elevated, because sudo's
// secure_path excludes the nix profile directories where installer
// commands live on non-NixOS hosts; absolute paths pass through unchanged.
// An empty pathAssignment means inherit PATH; "PATH=" explicitly empties it.
func resolveCommandPath(exc *executioner.Executioner, cmdName, pathAssignment string) (string, error) {
	if strings.HasPrefix(cmdName, "/") {
		return cmdName, nil
	}

	lookupScript := "command -v -- " + shellquote.Quote(cmdName)

	lookupArgv := []string{"sh", "-c", lookupScript}
	if pathAssignment != "" {
		// Start sh on the target's ordinary PATH, then set PATH for the lookup.
		lookupArgv = []string{"sh", "-c", `PATH="${1#PATH=}"; ` + lookupScript, "--", pathAssignment}
	}

	var resolved string

	err := exc.Exec(
		"resolve "+cmdName,
		fmt.Sprintf("resolving %s path", cmdName),
		"failed to resolve "+cmdName,
		lookupArgv,
		phaseops.CaptureResult(&resolved, cmdName, func(log *command.CommandLog) (string, error) {
			path := strings.TrimSpace(log.Output.String())
			if path == "" {
				return "", errors.Errorf("%s not found on PATH on the target", cmdName)
			}

			return path, nil
		}),
		executioner.OnFailure(func(_ *command.CommandLog, err error) error {
			// command -v exits 1 when the command is missing.
			return errors.Errorf("%s not found on PATH on the target (command -v failed: %v)", cmdName, err)
		}),
	)

	return resolved, errors.Wrapf(err, "%s resolution failed", cmdName)
}

// Helpers

func performReboot(exc *executioner.Executioner, machineI *machine.Machine) error {
	// Elevated: reboot needs root (a no-op wrapper when the SSH user is
	// already root, e.g. inside the kexec installer).
	err := exc.Exec(
		"reboot",
		"rebooting",
		"reboot failed",
		argv.Argv(machineI.MaybeSudo(), []string{"reboot"}),
		executioner.OnFailure(func(_ *command.CommandLog, err error) error {
			// The host can go down before ssh delivers reboot's exit status,
			// which surfaces as ssh's connection-lost status (255). That is the
			// expected outcome here, not a failed reboot. A local machine has no
			// ssh wrapper, so its status is authoritative.
			if !machineI.GetActiveSSH().IsLocal() && isSSHDisconnect(err) {
				return nil
			}

			return err
		}),
	)
	if err != nil {
		return errors.Wrap(err, "reboot failed")
	}

	if len(machineI.Bootstrap.PostBootstrapProvisionedHooks) == 0 {
		return nil
	}

	return phaseops.ReconnectAfterReboot( //nolint:wrapcheck // already reports which wait failed
		exc, machineI, machine.SSHTypeRegular,
		"waiting for machine to reboot", "waiting for machine to come back online", "machine did not reconnect after reboot",
	)
}

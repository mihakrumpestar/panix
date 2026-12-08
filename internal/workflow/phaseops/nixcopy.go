package phaseops

import (
	"slices"
	"strings"

	"github.com/mihakrumpestar/panix/internal/config/tree/fleet"
	"github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/mihakrumpestar/panix/internal/executioner"
	"github.com/mihakrumpestar/panix/internal/runtimevars"
	"github.com/mihakrumpestar/panix/nix/config"
	"github.com/mihakrumpestar/panix/pkg/argv"
	"github.com/mihakrumpestar/panix/pkg/ssh"
	"github.com/pkg/errors"
	"github.com/rs/zerolog/log"
)

// CanSkipClosureCopy is true only when no transfer is needed. Bad routing is
// not a skip: CopyClosure will report the error when the phase runs.
func CanSkipClosureCopy(fleetLeaf *fleet.FleetLeaf, built installable.MetaBuild, transferClosure bool) bool {
	_, args, err := planClosureCopy(fleetLeaf, built, transferClosure)

	return err == nil && args == nil
}

func CopyClosure(
	exc *executioner.Executioner,
	fleetLeaf *fleet.FleetLeaf,
	built installable.MetaBuild,
	transferClosure bool,
) error {
	activeSSH, args, err := planClosureCopy(fleetLeaf, built, transferClosure)
	if err != nil {
		return err
	}

	if args == nil {
		return nil
	}

	env, err := prepareNixCopyEnv(fleetLeaf.Installable, activeSSH, args, built)
	if err != nil {
		return err
	}

	err = exc.Exec("nix copy",
		"copying closure",
		"closure copy failed",
		executioner.WithEnv(env.args, args),
		executioner.DisableAutoSSHCommand(),
		executioner.LocalEnv(env.private...),
		executioner.Trim(),
	)
	if err != nil {
		return errors.Wrap(err, "transfer failed")
	}

	name := fleetLeaf.Machine.Name.String()
	log.Info().
		Str("machine", name).
		Strs("transferred", []string{built.Closure}).
		Msgf("Transferred %s to %s", built.Closure, name)

	return nil
}

func prepareNixCopyEnv(out *installable.Installable, activeSSH *ssh.SSHClient, args []string, built installable.MetaBuild) (nixPhaseEnv, error) {
	env, err := nixSSHPhaseEnv(out.Nix.GetCopyEnv(), activeSSH)
	if err != nil {
		return nixPhaseEnv{}, errors.Wrapf(err, "%s: copy environment", out.Xpath)
	}

	if !nixconfig.IsStockNixCopyCommand(out.Nix.CopyCommand) {
		return env, nil
	}

	if built.StoreURL != "" {
		err = checkSharedSSHPolicy(built.SSHPolicy, env.sshPolicy)
		if err != nil {
			return nixPhaseEnv{}, errors.Wrapf(err, "%s: built-in remote-to-remote copy", out.Xpath)
		}
	}

	err = env.pinManagedNix(args, activeSSH)
	if err != nil {
		return nixPhaseEnv{}, errors.Wrapf(err, "%s: copy environment", out.Xpath)
	}

	return env, nil
}

// Nix applies the same global options and environment to both stores. Reusing
// the destination's policy for an incompatible source could reach a different
// machine or connect with different trust settings.
func checkSharedSSHPolicy(source, dest *installable.NixSSHPolicy) error {
	switch {
	case source == nil:
		return errors.New("remote build result has no recorded SSH policy; rerun the build phase or use a custom nix.copy_command")
	case source.ConfigFile != dest.ConfigFile:
		return errors.New("build and copy use different SSH config files; use one config with separate Host entries or a custom nix.copy_command")
	case source.Options != dest.Options:
		return errors.New("build and copy use different global SSH options; use matching options and separate Host entries or a custom nix.copy_command")
	case source.Home != dest.Home || source.SSHAuthSock != dest.SSHAuthSock:
		return errors.New("build and copy use a different transport environment (HOME or SSH_AUTH_SOCK); match them or use a custom nix.copy_command")
	default:
		return nil
	}
}

// planClosureCopy uses the recorded source and one snapshot of the target's
// active connection. A nil command with no error means the copy is redundant.
func planClosureCopy(
	fleetLeaf *fleet.FleetLeaf,
	built installable.MetaBuild,
	transferClosure bool,
) (*ssh.SSHClient, []string, error) {
	if built.Closure == "" {
		return nil, nil, errors.New("copy requires a built closure")
	}

	machineI := fleetLeaf.Machine
	out := fleetLeaf.Installable
	activeSSH := machineI.GetActiveSSH()

	if activeSSH.IsLocal() {
		if out.BuildOn != "" || built.StoreURL != "" {
			return nil, nil, errors.Errorf(
				"%s: cannot copy a remote build to peer %q with an active local SSH connection; "+
					"omit build_on or split local and remote targets into separate installables",
				out.Xpath, machineI.Name,
			)
		}

		return nil, nil, nil
	}

	if out.BuildOn != "" && built.StoreURL == "" {
		return nil, nil, errors.Errorf("%s: build_on %q is missing its build result's source store; rerun the build phase",
			out.Xpath, out.BuildOn)
	}

	toURL := nixCopyDestination(activeSSH, machineI, out, transferClosure)
	args, err := nixCopyArgs(out, built, toURL)

	return &activeSSH, args, err
}

func nixCopyDestination(activeSSH ssh.SSHClient, machineI *machine.Machine, out *installable.Installable, transferClosure bool) string {
	// Only redirect to /mnt while NixOS-bootstrapping (the target is the
	// installer and /mnt is the future root). All other bootstrap modes copy
	// to the live system's /nix/store. Same predicate as the bootstrapping
	// root transfers (Machine.MaybeBootstrappingPath).
	if transferClosure && machineI.NixOSBootstrappingInProgress(out.Preset.BootstrapsNixOS()) {
		return activeSSH.NixStoreURLWithParams("remote-store=local?root=/mnt")
	}

	return activeSSH.NixStoreURL()
}

func nixCopyArgs(out *installable.Installable, built installable.MetaBuild, toURL string) ([]string, error) {
	nixCfg := &out.Nix

	flags, err := ExpandFlags("copy_default_flags", nixCfg.CopyDefaultFlags, runtimevars.Vars{runtimevars.StoreURL: toURL})
	if err != nil {
		return nil, err
	}

	var fromArgs []string

	if built.StoreURL != "" {
		fromArgs = []string{"--from", built.StoreURL}
	}

	closure := []string{built.Closure}

	if !nixconfig.IsStockNixCopyCommand(nixCfg.CopyCommand) {
		return argv.Argv(nixCfg.CopyCommand, nixCfg.ExperimentalFeatures, fromArgs, flags, nixCfg.ExtraFlags, nixCfg.CopyFlags, closure), nil
	}

	allFlags := argv.Argv(nixCfg.ExperimentalFeatures, flags, nixCfg.ExtraFlags, nixCfg.CopyFlags)
	toIndex := copyDestinationFlagIndex(allFlags, toURL)

	if toIndex < 0 {
		return nil, errors.Errorf("built-in nix copy requires exactly one --to %q; "+
			"use --to $PANIX_STORE_URL in copy_default_flags and remove other --to flags", toURL)
	}

	if built.StoreURL != "" && slices.ContainsFunc(allFlags, func(arg string) bool {
		return arg == "--from" || strings.HasPrefix(arg, "--from=")
	}) {
		return nil, errors.Errorf("built-in nix copy uses --from %q from the build result; remove configured --from flags", built.StoreURL)
	}

	// Emit the checked route immediately after "nix copy" so neither option
	// can be consumed as the value of an earlier configurable flag.
	return argv.Argv(
		nixCfg.CopyCommand,
		fromArgs,
		allFlags[toIndex:toIndex+2],
		allFlags[:toIndex],
		allFlags[toIndex+2:],
		closure,
	), nil
}

// copyDestinationFlagIndex requires one explicit "--to URL" pair before any
// end-of-options marker. Reject other occurrences rather than rely on precedence.
func copyDestinationFlagIndex(flags []string, toURL string) int {
	optionsEnd := slices.Index(flags, "--")
	if optionsEnd == -1 {
		optionsEnd = len(flags)
	}

	toIndex := -1

	for index, arg := range flags {
		if arg != "--to" && !strings.HasPrefix(arg, "--to=") {
			continue
		}

		if toIndex != -1 || arg != "--to" || index+1 >= optionsEnd || flags[index+1] != toURL {
			return -1
		}

		toIndex = index
	}

	return toIndex
}

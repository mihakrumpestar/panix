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

	// Nix applies NIX_SSHOPTS to both endpoints of a copy. Keep the target's
	// options, including its host-key policy, even when --from is remote.
	env, err := nixSSHPhaseEnv(fleetLeaf.Installable.Nix.GetCopyEnv(), &activeSSH)
	if err != nil {
		return errors.Wrapf(err, "%s: copy environment", fleetLeaf.Installable.Xpath)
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

// planClosureCopy uses the recorded source and one snapshot of the target's
// active connection. A nil command with no error means the copy is redundant.
func planClosureCopy(
	fleetLeaf *fleet.FleetLeaf,
	built installable.MetaBuild,
	transferClosure bool,
) (ssh.SSHClient, []string, error) {
	if built.Closure == "" {
		return ssh.SSHClient{}, nil, errors.New("copy requires a built closure")
	}

	machineI := fleetLeaf.Machine
	out := fleetLeaf.Installable
	activeSSH := machineI.GetActiveSSH()

	if activeSSH.IsLocal() {
		if out.BuildOn != "" || built.StoreURL != "" {
			return ssh.SSHClient{}, nil, errors.Errorf(
				"%s: cannot copy a remote build to peer %q with an active local SSH connection; "+
					"omit build_on or split local and remote targets into separate installables",
				out.Xpath, machineI.Name,
			)
		}

		return activeSSH, nil, nil
	}

	toURL, err := nixCopyDestination(activeSSH, machineI, out, built, transferClosure)
	if err != nil {
		return ssh.SSHClient{}, nil, err
	}

	args, err := nixCopyArgs(out, built, toURL)
	if err != nil {
		return ssh.SSHClient{}, nil, err
	}

	return activeSSH, args, nil
}

func nixCopyDestination(activeSSH ssh.SSHClient, machineI *machine.Machine, out *installable.Installable,
	built installable.MetaBuild, transferClosure bool,
) (string, error) {
	if out.BuildOn != "" && built.StoreURL == "" {
		return "", errors.Errorf("%s: build_on %q is missing its build result's source store; rerun the build phase",
			out.Xpath, out.BuildOn)
	}

	if nixconfig.IsStockNixCopyCommand(out.Nix.CopyCommand) && built.StoreURL != "" && built.SSHConfigFile != activeSSH.ConfigFile() {
		return "", errors.Errorf(
			"%s: both remote stores in nix copy must use the same SSH config file; put both hosts in one SSH config", out.Xpath)
	}

	var storeURLParams []string

	// Only redirect to /mnt while NixOS-bootstrapping (the target is the
	// installer and /mnt is the future root). All other bootstrap modes copy
	// to the live system's /nix/store. Same predicate as the bootstrapping
	// root transfers (Machine.MaybeBootstrappingPath).
	if transferClosure && machineI.NixOSBootstrappingInProgress(out.Preset.BootstrapsNixOS()) {
		storeURLParams = append(storeURLParams, "remote-store=local?root=/mnt")
	}

	return activeSSH.NixStoreURLWithParams(storeURLParams...), nil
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

	// Only a validated stock route can be skipped.
	if built.StoreURL == toURL {
		return nil, nil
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

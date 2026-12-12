package inspect

import (
	"os/exec"
	"slices"
	"strconv"
	"strings"

	"github.com/mihakrumpestar/panix/internal/config/nix"
	"github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/mihakrumpestar/panix/internal/executioner"
	"github.com/mihakrumpestar/panix/internal/logs/command"
	"github.com/mihakrumpestar/panix/internal/runtimevars"
	"github.com/mihakrumpestar/panix/internal/workflow/phaseops"
	"github.com/mihakrumpestar/panix/nix/config"
	"github.com/mihakrumpestar/panix/pkg/argv"
	"github.com/mihakrumpestar/panix/pkg/osrelease"
	"github.com/mihakrumpestar/panix/pkg/stringbyte"
	"github.com/pkg/errors"
	"github.com/rs/zerolog/log"
)

var (
	ErrOSOutputEmpty           = errors.New("OS output was empty")
	ErrArchitectureOutputEmpty = errors.New("architecture output was empty")
	ErrMacOSVersionEmpty       = errors.New("macOS version output was empty")
	ErrPlatformUnsupported     = errors.New("platform unsupported, kexec supports limited platforms")
)

const dryRunSystemInfo = "DRY_RUN"

// inspectResult writes parsed metadata while the command is still running, so
// the command's completion update sees the new fields.
func inspectResult[T any](
	mach *machine.Machine,
	dryRun T,
	parse func(string) (T, error),
	store func(*machine.MetaInspect, T),
) executioner.ExecOption {
	return phaseops.OnResult(dryRun, func(log *command.CommandLog) (T, error) {
		return parse(log.Output.String())
	}, func(result T) {
		mach.MetaInspect.Update(func(mi *machine.MetaInspect) { store(mi, result) })
	})
}

func requiredText(prefix string, missing error) func(string) (string, error) {
	return func(output string) (string, error) {
		value := strings.TrimSpace(output)
		if value == "" {
			return "", missing
		}

		return prefix + value, nil
	}
}

func checkSSHReachability(exc *executioner.Executioner, machineI *machine.Machine) error {
	err := exc.ExecFn(
		"SSH reachability check",
		"checking SSH reachability",
		"SSH unreachable",
		func(_ *command.CommandLog) error {
			if machineI.Bootstrap.SSH.IsInitialized() {
				bootstrapSSHReachable := machineI.Bootstrap.SSH.ReachabilityCheck(exc.SSHReachabilityTimeout())
				if !bootstrapSSHReachable {
					return errors.New("bootstrap SSH is configured but unreachable")
				}

				err := machineI.Bootstrap.SSH.KnownHostsFile.Create()
				if err != nil {
					return errors.Wrap(err, "failed to create temp known_hosts file")
				}

				machineI.State.Update(func(s *machine.State) { s.ActiveSSH = machine.SSHTypeBootstrap })
			} else {
				regularSSHReachable := machineI.SSH.ReachabilityCheck(exc.SSHReachabilityTimeout())

				if !regularSSHReachable {
					return errors.New("regular SSH is unreachable")
				}

				machineI.State.Update(func(s *machine.State) { s.ActiveSSH = machine.SSHTypeRegular })
			}

			machineI.MetaInspect.Update(func(mi *machine.MetaInspect) {
				mi.Reachable = true
			})

			return nil
		},
	)
	if err != nil {
		return errors.Wrap(err, "reachability check failed")
	}

	return nil
}

func checkSSHConnection(exc *executioner.Executioner, machineI *machine.Machine) error {
	err := exc.Exec(
		"SSH connect",
		"connecting via SSH",
		"SSH auth failed",
		[]string{"echo", "OK"},
		executioner.OnFailure(func(log *command.CommandLog, err error) error {
			return errors.Wrap(err, log.Output.String())
		}),
		inspectResult(machineI, true, func(string) (bool, error) { return true, nil },
			func(mi *machine.MetaInspect, connectable bool) { mi.SSHConnectable = connectable }),
	)

	return errors.Wrap(err, "SSH connect failed")
}

func detectArchitecture(exc *executioner.Executioner, machineI *machine.Machine) error {
	err := exc.Exec(
		"architecture",
		"detecting architecture",
		"uname failed",
		[]string{"uname", "-m"},
		inspectResult(machineI, dryRunSystemInfo, requiredText("", ErrArchitectureOutputEmpty),
			func(mi *machine.MetaInspect, arch string) { mi.Architecture = stringbyte.StringByte(arch) }),
	)

	return errors.Wrap(err, "architecture detection failed")
}

func detectOS(exc *executioner.Executioner, machineI *machine.Machine) error {
	err := exc.Exec(
		"OS family",
		"detecting OS family",
		"OS detection failed",
		[]string{"uname", "-s"},
		inspectResult(machineI, dryRunSystemInfo, requiredText("", ErrOSOutputEmpty),
			func(mi *machine.MetaInspect, family string) { mi.OS = stringbyte.StringByte(family) }),
	)

	return errors.Wrap(err, "OS detection failed")
}

// isDarwinHost reports whether the inspect phase detected a macOS host (the
// uname -s output stored by detectOS). Unknown state is not Darwin.
func isDarwinHost(machineI *machine.Machine) bool {
	mi := machineI.MetaInspect.Load()

	return mi != nil && mi.OS.String() == "Darwin"
}

func detectBootstrapStatus(exc *executioner.Executioner, machineI *machine.Machine) error {
	err := exc.Exec(
		"bootstrap detection",
		"detecting bootstrap status",
		"bootstrap detection failed",
		[]string{"cat", "/etc/os-release"},
		executioner.OnFailure(func(log *command.CommandLog, err error) error {
			return errors.Wrap(err, log.Output.String())
		}),
		executioner.OnSuccess(func(log *command.CommandLog) error {
			return classifyBootstrapStatus(log.Output.String(), machineI)
		}),
		executioner.OnDryRun(func() {
			machineI.MetaInspect.Update(func(mi *machine.MetaInspect) {
				mi.Bootstrapped = false
				mi.RequiresKexec = true
				mi.OSVersion = stringbyte.StringByte(dryRunSystemInfo)
			})
		}),
	)
	if err != nil {
		return errors.Wrap(err, "bootstrap detection failed")
	}

	return nil
}

// checkNixForInstall probes nix availability for the nix-install bootstrap
// mode. A missing nix is expected: the bootstrap phase installs it, unless
// bootstrap.disableNixInstall opts out, which makes it a hard error.
func checkNixForInstall(exc *executioner.Executioner, machineI *machine.Machine) error {
	err := phaseops.ProbeNixAvailable(exc, machineI)
	if !errors.Is(err, phaseops.ErrNixMissing) {
		return errors.Wrap(err, "check nix before installation")
	}

	if machineI.Bootstrap.DisableNixInstall {
		return errors.Wrap(err, "nix is missing on the target and \"bootstrap.disableNixInstall\" prevents installing it; "+
			"unset \"bootstrap.disableNixInstall\" to let panix install nix automatically, or install nix manually")
	}

	return nil
}

// detectSystemInfo skips Date: readGenerations populates it from the active
// generation.
func detectSystemInfo(exc *executioner.Executioner, machineI *machine.Machine) error {
	err := detectOSVersion(exc, machineI)
	if err != nil {
		return err
	}

	return detectKernel(exc, machineI)
}

// detectOSVersion branches on the OS family detected by detectOS: macOS
// reports its version via sw_vers, everything else parses /etc/os-release.
func detectOSVersion(exc *executioner.Executioner, machineI *machine.Machine) error {
	var (
		args   []string
		result executioner.ExecOption
	)

	if isDarwinHost(machineI) {
		args = []string{"sw_vers", "-productVersion"}
		result = inspectResult(machineI, dryRunSystemInfo, requiredText("macOS ", ErrMacOSVersionEmpty),
			func(mi *machine.MetaInspect, version string) { mi.OSVersion = stringbyte.StringByte(version) })
	} else {
		args = []string{"cat", "/etc/os-release"}
		result = inspectResult(machineI, map[string]string{"VERSION": dryRunSystemInfo},
			func(output string) (map[string]string, error) {
				osr, err := osrelease.ReadString(output)

				return osr, errors.Wrap(err, "error parsing /etc/os-release")
			},
			func(meta *machine.MetaInspect, osr map[string]string) {
				version, ok := osr["VERSION"]
				if !ok {
					version, ok = osr["PRETTY_NAME"]
				}

				if ok {
					meta.OSVersion = stringbyte.StringByte(version)
				}
			})
	}

	err := exc.Exec(
		"system info",
		"detecting system info",
		"system info detection failed",
		args,
		result,
	)

	return errors.Wrap(err, "system info detection failed")
}

func detectKernel(exc *executioner.Executioner, machineI *machine.Machine) error {
	err := exc.Exec(
		"kernel version",
		"detecting kernel version",
		"kernel detection failed",
		[]string{"uname", "-r"},
		phaseops.OnResult(dryRunSystemInfo, func(log *command.CommandLog) (string, error) {
			return strings.TrimSpace(log.Output.String()), nil
		}, func(kernel string) {
			if kernel != "" {
				machineI.MetaInspect.Update(func(mi *machine.MetaInspect) {
					mi.Kernel = stringbyte.StringByte(kernel)
				})
			}
		}),
	)

	return errors.Wrap(err, "kernel detection failed")
}

func classifyBootstrapStatus(output string, machineI *machine.Machine) error {
	osr, err := osrelease.ReadString(output)
	if err != nil {
		return errors.Wrap(err, "error parsing /etc/os-release")
	}

	nixos := osr["ID"] == "nixos"
	installed := nixos && osr["VARIANT_ID"] != "installer"
	forced := installed && machineI.Bootstrap.ForceBootstrap
	requiresKexec := !nixos || (forced && machineI.Bootstrap.ForceBootstrapKexec)
	machineI.MetaInspect.Update(func(mi *machine.MetaInspect) {
		mi.Bootstrapped = installed && !forced
		mi.OSVersion = stringbyte.StringByte(osr["VERSION"])
		// Installer and ordinary NixOS detection leave the existing flag alone.
		if !nixos || forced {
			mi.RequiresKexec = requiresKexec
		}
	})

	if !requiresKexec {
		return nil
	}

	err = machineI.Bootstrap.Kexec.Image.IfDefaultImageIsArchSupported(machineI.MetaInspect.Load().Architecture.String())

	return errors.Wrap(err, "kexec arch validation failed")
}

// handleUnbootstrapped generates the hardware config during Inspect, via
// phaseops so Bootstrap runs the same step after kexec.
func handleUnbootstrapped(exc *executioner.Executioner, machineI *machine.Machine) error {
	if machineI.HardwareConfig.Path == "" {
		return nil
	}

	// The generator normally exists only on NixOS: skip before kexec boots
	// the installer; Bootstrap generates it afterwards.
	mi := machineI.MetaInspect.Load()
	if mi != nil && mi.RequiresKexec {
		log.Info().
			Str("xpath", machineI.Xpath.String()).
			Str("hardware_config_path", machineI.HardwareConfig.Path).
			Msg("skipping hardware config generation before kexec (the generator is unavailable on the current OS)")

		return nil
	}

	return phaseops.GenerateHardwareConfig(exc, machineI) //nolint:wrapcheck // error is pre-annotated with its own context
}

const (
	generationAbsenceMarker = "panix:generation-prerequisite-absent"
	exitCommandNotFound     = 127
)

const missingNixEnvScript = `
if ! command -v nix-env >/dev/null && ! command -v nix >/dev/null; then
    printf '%s\n' '` + generationAbsenceMarker + `'
fi`

// Probe only after a failed listing. Normalize after any login-shell
// expansion, and report absence only below a searchable existing directory.
// In particular, a dangling symlink is not a missing directory.
const missingProfileParentScript = `
profile=$1
case "$profile" in
    /*) ;;
    *) cwd=$(pwd -P) || exit 0; profile=$cwd/$profile ;;
esac
rest=$profile/
profile=
while [ -n "$rest" ]; do
    part=${rest%%/*}
    rest=${rest#*/}
    case "$part" in
        ''|.) ;;
        ..) profile=${profile%/*} ;;
        *) profile=$profile/$part ;;
    esac
done
dir=${profile%/*}
dir=${dir:-/}
parent=$dir
while [ ! -e "$dir" ] && [ ! -L "$dir" ]; do
    [ "$dir" != / ] || exit 0
    dir=${dir%/*}
    dir=${dir:-/}
done
if [ "$dir" != "$parent" ] && [ -d "$dir" ] && [ -x "$dir" ]; then
    printf '%s\n' '` + generationAbsenceMarker + `'
fi`

// generationsArgv builds the privilege-wrapped generation listing command. The
// env prefix stays inline (not WithEnv) so it sits inside the wrap regardless of
// which user runs nix-env; NIX_PAGER=cat is required because panix runs on a PTY
// and nix's pager would block forever (#14).
func generationsArgv(
	machineI *machine.Machine,
	preset installable.Preset,
	profilePath string,
	targetUser string,
	nixCfg *nix.NixConfig,
) ([]string, error) {
	const field = "nixEnvListGenerationsDefaultFlags"

	flags, err := phaseops.ExpandFlags(field, nixCfg.NixEnvListGenerationsDefaultFlags, runtimevars.Vars{runtimevars.Profile: profilePath})
	if err != nil {
		return nil, err //nolint:wrapcheck // error already names the field
	}

	// A built-in nix-env without the profile reads the default profile. Require
	// the listing operation too: -G means switch-generation, not list.
	if phaseops.CommandInvokes(nixCfg.NixEnvCommand, "nix-env") {
		err = phaseops.RequireExpandedOperand(field, "$PANIX_PROFILE_PATH", flags, profilePath)
		if err != nil {
			return nil, err //nolint:wrapcheck // error already names the field
		}

		if !slices.Contains(flags, "--list-generations") {
			return nil, errors.New("nixEnvListGenerationsDefaultFlags dropped --list-generations: " +
				"the built-in nix-env then exits without a generation list, which disables auto-rollback")
		}
	}

	args := argv.Argv([]string{"env", "NIX_PAGER=cat"}, nixCfg.NixEnvCommand, flags)

	return phaseops.WrapAsTargetUser(machineI, preset, targetUser, args), nil
}

// readGenerations works for any profile path (system, home-manager,
// system-manager, ...).
func readGenerations(
	exc *executioner.Executioner,
	machineI *machine.Machine,
	preset installable.Preset,
	profilePath string,
	targetUser string,
	nixCfg *nix.NixConfig,
) error {
	profilePath, err := phaseops.ResolveProfilePath(machineI, preset, targetUser, profilePath)
	if err != nil {
		return errors.Wrap(err, "failed to resolve generation profile")
	}

	args, err := generationsArgv(machineI, preset, profilePath, targetUser, nixCfg)
	if err != nil {
		return err
	}

	type generationResult struct {
		data *machine.Generations
		date string
	}

	dryRun := generationResult{data: &machine.Generations{Current: 1, Available: []uint{1}}}
	err = exc.Exec(
		"list generations",
		"listing generations",
		"failed to list generations",
		args,
		inspectResult(machineI, dryRun, func(output string) (generationResult, error) {
			genData, date := parseNixEnvGenerations(output)

			// Exit 0 with non-empty but unparseable output means the configured
			// command is not a nix-env --list-generations drop-in. Silently
			// storing nil would disable auto-rollback for the rest of the run.
			// Empty output stays legitimate: it is a fresh profile.
			if genData == nil && strings.TrimSpace(output) != "" {
				return generationResult{}, errors.Errorf(
					"%s exited 0 but printed no parseable generations, so auto-rollback would be disabled: %s",
					strings.Join(nixCfg.NixEnvCommand, " "), strconv.Quote(output),
				)
			}

			return generationResult{data: genData, date: date}, nil
		}, func(mi *machine.MetaInspect, result generationResult) {
			mi.Generations = result.data
			if result.date != "" {
				mi.Date = stringbyte.StringByte(result.date)
			}
		}),
		onGenerationListFailure(exc, machineI, preset, targetUser, profilePath, nixCfg),
	)

	return errors.Wrap(err, "failed to list generations")
}

func onGenerationListFailure(
	exc *executioner.Executioner,
	mach *machine.Machine,
	preset installable.Preset,
	targetUser, profilePath string,
	nixCfg *nix.NixConfig,
) executioner.ExecOption {
	stock := nixconfig.IsStockGenerationList(nixCfg.NixEnvCommand, nixCfg.NixEnvListGenerationsDefaultFlags)
	invokesNixEnv := phaseops.CommandInvokes(nixCfg.NixEnvCommand, "nix-env")

	return executioner.OnFailure(func(log *command.CommandLog, failure error) error {
		var exitErr *exec.ExitError
		if !invokesNixEnv || !errors.As(failure, &exitErr) {
			return failure
		}

		code := exitErr.ExitCode()
		if code != 1 && code != exitCommandNotFound {
			return failure
		}

		// With custom argv we cannot know which profile nix-env actually read.
		// Preserve the legacy exit-code handling only for those nix-env calls.
		if !stock {
			return nil
		}

		if errors.Is(failure, executioner.ErrWaitAndReadError) {
			return failure
		}

		absent, probeErr := probeGenerationAbsence(exc, mach, preset, targetUser, profilePath, code)
		if probeErr != nil {
			return errors.Wrapf(failure, "could not confirm missing generation prerequisite: %v", probeErr)
		}

		if !absent {
			return failure
		}

		// Do not retain the expected Nix diagnostic in the completed log.
		log.Output.Reset()
		mach.MetaInspect.Update(func(mi *machine.MetaInspect) { mi.Generations = nil })

		return nil
	})
}

func probeGenerationAbsence(
	exc *executioner.Executioner,
	mach *machine.Machine,
	preset installable.Preset,
	targetUser, profilePath string,
	exitCode int,
) (bool, error) {
	args := []string{"sh", "-c", missingProfileParentScript, "panix-check-profile", profilePath}
	if exitCode == exitCommandNotFound {
		args = []string{"sh", "-c", missingNixEnvScript}
	}

	var absent bool

	err := exc.Exec(
		"check generation prerequisites",
		"checking for a fresh profile or Nix-less target",
		"generation prerequisite check failed",
		phaseops.WrapAsTargetUser(mach, preset, targetUser, args),
		phaseops.CaptureResult(&absent, false, func(log *command.CommandLog) (bool, error) {
			return strings.TrimSpace(log.Output.String()) == generationAbsenceMarker, nil
		}),
	)

	return absent, errors.Wrap(err, "check generation prerequisites")
}

// parseNixEnvGenerations expects one generation per line, current marked:
//
//	1   2026-08-01 15:00:44
//	2   2026-08-01 15:10:22   (current)
func parseNixEnvGenerations(output string) (*machine.Generations, string) {
	lines := strings.Split(output, "\n")

	generations := &machine.Generations{}

	var currentDate string

	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		fields := strings.Fields(line)
		if len(fields) < 1 {
			continue
		}

		genNum, err := strconv.ParseUint(fields[0], 10, 0)
		if err != nil {
			continue
		}

		generations.Available = append(generations.Available, uint(genNum))

		isCurrent := strings.Contains(line, "(current)")
		if isCurrent {
			generations.Current = uint(genNum)

			if len(fields) >= 3 { //nolint:mnd
				currentDate = fields[1] + " " + fields[2]
			}
		}
	}

	if len(generations.Available) == 0 {
		return nil, "" // no generations yet, not an error
	}

	if generations.Current == 0 && len(generations.Available) > 0 {
		generations.Current = generations.Available[len(generations.Available)-1]
	}

	return generations, currentDate
}

func validateSSHMachineState(exc *executioner.Executioner, machineI *machine.Machine) error {
	mi := machineI.MetaInspect.Load()
	isBootstrapped := mi != nil && mi.Bootstrapped

	err := exc.ExecFn(
		"validate SSH config upon detected machine state",
		"validating SSH config",
		"SSH config invalid for detected machine state",
		func(_ *command.CommandLog) error {
			if machineI.Bootstrap.SSH.IsInitialized() && isBootstrapped && !machineI.Bootstrap.ForceBootstrap {
				return errors.New("bootstrap SSH is configured but machine is already bootstrapped, set \"bootstrap.forceBootstrap\" to re-bootstrap, or remove bootstrap SSH configuration") //nolint:lll
			}

			if !isBootstrapped && !machineI.Bootstrap.SSH.IsInitialized() && !machineI.Bootstrap.ForceBootstrap {
				return errors.New("bootstrapping requires bootstrap SSH to be configured (or set \"bootstrap.forceBootstrap\" to re-bootstrap with regular SSH)")
			}

			return nil
		},
	)
	if err != nil {
		return errors.Wrap(err, "SSH config validation failed upon detected machine state")
	}

	return nil
}

func validateSecretsPaths(exc *executioner.Executioner, machineI *machine.Machine) error {
	mi := machineI.MetaInspect.Load()
	isBootstrapped := mi != nil && mi.Bootstrapped

	if isBootstrapped {
		return nil
	}

	err := exc.ExecFn(
		"bootstrap secrets paths",
		"validating bootstrap secrets paths",
		"missing bootstrap secrets paths",
		func(_ *command.CommandLog) error {
			return errors.Wrap(machineI.ValidateBootstrapSecretsPaths(), "bootstrap secrets path validation failed")
		},
	)
	if err != nil {
		return errors.Wrap(err, "bootstrap secrets paths validation failed")
	}

	return nil
}

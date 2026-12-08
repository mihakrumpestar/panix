package phaseops

import (
	"fmt"
	"slices"
	"strings"

	"github.com/mihakrumpestar/panix/internal/config/nix"
	"github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/mihakrumpestar/panix/internal/executioner"
	"github.com/mihakrumpestar/panix/internal/logs/command"
	"github.com/mihakrumpestar/panix/internal/runtimevars"
	"github.com/mihakrumpestar/panix/pkg/argv"
	"github.com/mihakrumpestar/panix/pkg/nixver"
	"github.com/mihakrumpestar/panix/pkg/shellquote"
	"github.com/mihakrumpestar/panix/pkg/tui/style"
	"github.com/pkg/errors"
)

// ErrPackageActivationPreflight marks failures before any profile change.
var ErrPackageActivationPreflight = errors.New("package activation preflight failed")

// SetProfile sets the profile to closure, wrapped as the installable's target
// user via WrapAsTargetUser.
func SetProfile(
	exc *executioner.Executioner,
	mach *machine.Machine,
	preset installable.Preset,
	profilePath string,
	closure string,
	targetUser string,
	nixCfg *nix.NixConfig,
) error {
	const field = "nix_env_set_default_flags"

	profilePath, err := ResolveProfilePath(mach, preset, targetUser, profilePath)
	if err != nil {
		return err
	}

	flags, err := ExpandFlags(field, nixCfg.NixEnvSetDefaultFlags, runtimevars.Vars{
		runtimevars.Profile: profilePath,
		runtimevars.Closure: closure,
	})
	if err != nil {
		return err
	}

	// Without the profile, nix-env --set rewrites the default profile; without
	// the closure it sets the profile to nothing. Both succeed silently, so the
	// built-in command refuses the list instead.
	if CommandInvokes(nixCfg.NixEnvCommand, "nix-env") {
		err = RequireExpandedOperand(field, "$PANIX_PROFILE_PATH", flags, profilePath)
		if err != nil {
			return err
		}

		err = RequireExpandedOperand(field, "$PANIX_CLOSURE", flags, closure)
		if err != nil {
			return err
		}
	}

	cmd := argv.Argv(nixCfg.NixEnvCommand, flags)

	return exc.Exec( //nolint:wrapcheck // error is pre-annotated with statusIfFailed
		"set profile",
		"setting profile: "+profilePath,
		"failed to set profile",
		WrapAsTargetUser(mach, preset, targetUser, cmd),
		executioner.Trim(),
	)
}

// Activate runs the activation for the given preset's output type, wrapping
// every command it issues as the installable's target user via
// WrapAsTargetUser.
func Activate(
	exc *executioner.Executioner,
	mach *machine.Machine,
	preset installable.Preset,
	closure string,
	mode string,
	targetUser string,
	nixCfg *nix.NixConfig,
) error {
	status, statusIfFailed := "activating", "activation failed"

	var args []string

	if preset.ActivationPath == "" {
		var err error

		args, err = packageActivationArgv(exc, mach, preset, closure, targetUser, nixCfg)
		if err != nil {
			return fmt.Errorf("%w: %w", ErrPackageActivationPreflight, err) //nolint:forbidigo // Preserve the original cause and the preflight sentinel.
		}

		status, statusIfFailed = "installing package", "package installation failed"
	} else {
		args = []string{closure + "/" + preset.ActivationPath}
		if len(preset.ActivationModes) > 0 {
			args = append(args, mode)
		}
	}

	// Resolve and validate package argv before changing the profile. NixOS
	// test mode instead activates the closure without committing to the profile.
	if preset.ProfilePath != "" && preset.SetProfile != nil && *preset.SetProfile &&
		!slices.Contains(preset.ProfileSkipModes, mode) {
		err := SetProfile(exc, mach, preset, preset.ProfilePath, closure, targetUser, nixCfg)
		if err != nil {
			return err
		}
	}

	return exc.Exec( //nolint:wrapcheck // error is pre-annotated with statusIfFailed
		"activate", status, statusIfFailed,
		WrapAsTargetUser(mach, preset, targetUser, args),
		executioner.Trim(),
	)
}

func packageActivationArgv(
	exc *executioner.Executioner,
	mach *machine.Machine,
	preset installable.Preset,
	closure string,
	targetUser string,
	nixCfg *nix.NixConfig,
) ([]string, error) {
	const field = "profile_add_default_flags"

	flags, err := ExpandFlags(field, nixCfg.ProfileAddDefaultFlags, runtimevars.Vars{runtimevars.Closure: closure})
	if err != nil {
		return nil, err
	}

	env, command := nixCfg.GetProfileAddEnv(), nixCfg.ProfileAddCommand
	if len(command) == 0 {
		// Without the closure the built-in command installs the working
		// directory's default package. Refuse before probing the target.
		err = RequireExpandedOperand(field, "$PANIX_CLOSURE", flags, closure)
		if err != nil {
			return nil, err
		}

		probe := executioner.WithEnv(env, []string{"nix", "--version"})

		subcommand, probeErr := probeProfileInstallSubcommand(exc, WrapAsTargetUser(mach, preset, targetUser, probe))
		if probeErr != nil {
			return nil, probeErr
		}

		command = []string{"nix", "profile", subcommand}
	}

	// Prefix the env before wrapping privileges so it survives sudo's env_reset.
	return executioner.WithEnv(env, argv.Argv(command, nixCfg.ExperimentalFeatures, flags)), nil
}

func probeProfileInstallSubcommand(exc *executioner.Executioner, probe []string) (string, error) {
	var subcommand string

	err := exc.Exec(
		"probe profile nix version",
		"detecting target nix version",
		"target nix version probe failed",
		probe,
		CaptureResult(&subcommand, "<add-or-install>", func(log *command.CommandLog) (string, error) {
			verb := nixver.ProfileInstallSubcommand(string(style.StripANSI(log.Output.Bytes())))
			if verb == "" {
				return "", errors.New("unrecognized output from nix --version")
			}

			return verb, nil
		}),
	)

	return subcommand, errors.Wrap(err, "cannot select package install command; set nix.profile_add_command to override")
}

// asUser is the quoting core of WrapAsTargetUser: it wraps a command as
// `su -l <user> -c "<command>"`. su instead of sudo because sudo may not be in
// PATH on NixOS (it is at /run/wrappers/bin/sudo); su is universally available.
//
// The -c string is a shell program: each argument is single-quoted
// (pkg/shellquote) to parse as one literal word, except ~, which stays bare for
// the login shell to expand to the target user's home. XDG_RUNTIME_DIR is
// prepended because su -l does not set it (pam_systemd does only for real login
// sessions) and tools such as systemd-tmpfiles --user and sd-switch need it for
// the user D-Bus socket at /run/user/<uid>/bus.
//
// The string is a single argv element, so su -c parses the identical string on
// local and remote machines.
func asUser(user string, command []string) []string {
	if user == "" {
		return command
	}

	quoted := make([]string, len(command))
	for i, arg := range command {
		quoted[i] = shellquote.QuoteWord(arg)
	}

	inner := xdgRuntimeDirPrefix + strings.Join(quoted, " ")

	return []string{"su", "-l", user, "-c", inner}
}

// NormalizedTargetUser maps a configured target user to the user the command
// runs as: system-level "root" becomes the no-user sudo path (sudo is how panix
// reaches root, and su -l root would prompt), user-level "root" stays a
// legitimate login-shell target.
func NormalizedTargetUser(preset installable.Preset, targetUser string) string {
	if preset.IsSystemLevelValue() && targetUser == "root" {
		return ""
	}

	return targetUser
}

// WrapAsTargetUser is the single public wrap for commands that run on a target
// machine: it applies the preset's privilege model and returns the argv to run.
//
//   - user-level: the SSH user, or the target user via `su -l <user> -c "<cmd>"`;
//     never elevated.
//   - system-level: elevated for whoever ends up running the command. The SSH
//     user gets MaybeSudo prefixed directly; a target user gets MaybeSudoFor
//     inside the su shell (su -l needs a root SSH user; a non-root target user
//     needs passwordless sudo; a root target user needs no inner elevation). The
//     XDG_RUNTIME_DIR prefix applies to the su login shell and may not survive
//     sudo's env_reset.
//
// Inspect validates the su -l precondition before any deploy phase runs.
func WrapAsTargetUser(mach *machine.Machine, preset installable.Preset, targetUser string, cmd []string) []string {
	targetUser = NormalizedTargetUser(preset, targetUser)

	switch {
	case !preset.IsSystemLevelValue():
		return asUser(targetUser, cmd)
	case targetUser == "":
		return append(mach.MaybeSudo(), cmd...)
	default:
		return asUser(targetUser, append(mach.MaybeSudoFor(targetUser), cmd...))
	}
}

// xdgRuntimeDirPrefix is the XDG_RUNTIME_DIR assignment asUser prepends;
// $(id -u) expands in the su login shell.
const xdgRuntimeDirPrefix = `XDG_RUNTIME_DIR=/run/user/$(id -u) `

package phaseops

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/mihakrumpestar/panix/internal/config/filepermissions"
	"github.com/mihakrumpestar/panix/internal/config/nix"
	"github.com/mihakrumpestar/panix/internal/config/tree/fleet"
	"github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/internal/executioner"
	"github.com/mihakrumpestar/panix/internal/logs/command"
	"github.com/mihakrumpestar/panix/pkg/argv"
	"github.com/mihakrumpestar/panix/pkg/ssh"
	"github.com/mihakrumpestar/panix/pkg/tui/style"
	"github.com/pkg/errors"
	"github.com/rs/zerolog/log"
	"github.com/stoewer/go-strcase"
)

// ErrNoBuildOutputs reports a build whose last output line was not a store path.
// The message names the contract because an overridden build command is the
// usual cause and the flag validator was deliberately not added.
var ErrNoBuildOutputs = errors.New(
	"invalid build output: no outputs (the build command must print the store path as its last line, " +
		"which the built-in --print-out-paths does)",
)

// BuildInstallable returns the printed store path and the store it was built
// in. A non-empty outLink also requests a symlink and GC root.
func BuildInstallable(
	exc *executioner.Executioner,
	fleetLeaf *fleet.FleetLeaf,
	installables []string,
	whatIsBuilding string,
	outLink string,
) (installable.MetaBuild, error) {
	out := fleetLeaf.Installable

	buildSSH, storeURL, err := nixBuildTarget(fleetLeaf)
	if err != nil {
		return installable.MetaBuild{}, err
	}

	args := nixBuildCommand(out, installables, outLink, storeURL)
	if storeURL != "" && isBuiltInNixCommand(out.Nix.BuildCommand, "build") && hasConflictingBuildStore(args, storeURL) {
		return installable.MetaBuild{}, errors.Errorf("%s: build_on %q requires --store %q; remove conflicting store flags",
			out.Xpath, out.BuildOn, storeURL)
	}

	env, err := nixBuildEnv(out, buildSSH)
	if err != nil {
		return installable.MetaBuild{}, err
	}

	var storePath string

	commandWithArgs := executioner.WithEnv(env, args)

	err = exc.Exec(
		"build "+whatIsBuilding,
		"building "+whatIsBuilding,
		whatIsBuilding+" build failed",
		commandWithArgs,
		executioner.DisableAutoSSHCommand(),
		executioner.Trim(),
		executioner.OnSuccess(func(log *command.CommandLog) error {
			storePath = string(style.StripANSI(log.Output.LastLine()))

			if !isStorePath(storePath) {
				return errors.Wrapf(ErrNoBuildOutputs, "%s/%s: %s", fleetLeaf.Flake.Name, out.Name, strconv.Quote(storePath))
			}

			return nil
		}),
		executioner.OnDryRun(func() {
			storePath = strcase.SnakeCase(whatIsBuilding) + "_BUILD_OUTPUT_PATH_PLACEHOLDER"
		}),
	)
	if err != nil {
		return installable.MetaBuild{}, errors.Wrap(err, "failed to execute build phase")
	}

	log.Info().
		Str("flake", fleetLeaf.Flake.Name.String()).
		Str("installable", out.Name.String()).
		Str("closure", storePath).
		Str("build_on", out.BuildOn).
		Msgf("Built %s/%s -> %s", fleetLeaf.Flake.Name, out.Name, storePath)

	return installable.MetaBuild{Closure: storePath, StoreURL: storeURL}, nil
}

// nixBuildTarget pairs the build's SSH options with its store URL. The leaf's
// active SSH connection is only needed when building locally.
func nixBuildTarget(fleetLeaf *fleet.FleetLeaf) (ssh.SSHClient, string, error) {
	builderSSH, err := remoteBuilderSSH(fleetLeaf.Installable)
	if err != nil {
		return ssh.SSHClient{}, "", err
	}

	if builderSSH == nil {
		return fleetLeaf.Machine.GetActiveSSH(), "", nil
	}

	return *builderSSH, builderSSH.NixStoreURL(), nil
}

// remoteBuilderSSH returns the named builder's active connection, which can
// change during bootstrap. A nil connection means the build is local.
func remoteBuilderSSH(out *installable.Installable) (*ssh.SSHClient, error) {
	builder, err := out.RemoteBuilder()
	if err != nil || builder == nil {
		return nil, errors.Wrap(err, "resolve remote builder")
	}

	active := builder.GetActiveSSH()
	if active.IsLocal() {
		return nil, errors.Errorf("%s: build_on %q requires a non-local active SSH connection", out.Xpath, out.BuildOn)
	}

	return &active, nil
}

func nixBuildCommand(installable *installable.Installable, installables []string, outLink, storeURL string) []string {
	nixCfg := &installable.Nix

	flags := nixCfg.ExperimentalFeatures

	if storeURL != "" {
		remoteFlags := []string{"--eval-store", "auto", "--store", storeURL, "--option", "builders", ""}
		if isBuiltInNixCommand(nixCfg.BuildCommand, "build") {
			// Keep the assigned store ahead of configurable flag values.
			flags = slices.Concat(remoteFlags, flags)
		} else {
			flags = slices.Concat(flags, remoteFlags)
		}
	}

	return argv.Argv(
		nixCfg.BuildCommand,
		flags,
		combineBuildFlags(nixCfg, outLink),
		nixCfg.ExtraFlags,
		nixCfg.BuildFlags,
		installables,
	)
}

func hasConflictingBuildStore(args []string, storeURL string) bool {
	for index, arg := range args {
		if value, attached := strings.CutPrefix(arg, "--store="); attached && value != storeURL {
			return true
		}

		if arg == "--option" && index+1 < len(args) && args[index+1] == "store" {
			// --option store <url> sets the same Nix setting as --store.
			arg = "--store"
			index++
		}

		if arg == "--store" && (index+1 >= len(args) || args[index+1] != storeURL) {
			return true
		}
	}

	return false
}

func isBuiltInNixCommand(prefix []string, subcommand string) bool {
	return slices.Equal(prefix, []string{"nix", subcommand})
}

// isStorePath reports whether s is a full store path, not merely a string that
// starts like one: a build command must print the path as its last line, and a
// banner, progress line or truncated capture would otherwise pass.
func isStorePath(s string) bool {
	return storePathPattern.MatchString(s)
}

var storePathPattern = regexp.MustCompile(`^/nix/store/[0-9a-df-np-sv-z]{32}-.+$`)

// combineBuildFlags returns the 'nix build' base flags, swapping --no-link for
// '--out-link <path>' when an outlink is requested. The configured slice is
// never modified: the returned slice is either that slice itself or a fresh one.
func combineBuildFlags(cfg *nix.NixConfig, outLink string) []string {
	flags := cfg.BuildDefaultFlags

	if outLink == "" {
		return flags
	}

	filtered := make([]string, 0, len(flags)+2)

	for _, flag := range flags {
		if flag == "--no-link" {
			continue
		}

		filtered = append(filtered, flag)
	}

	return append(filtered, "--out-link", outLink)
}

func nixBuildEnv(installable *installable.Installable, buildSSH ssh.SSHClient) ([]string, error) {
	evalCacheEnv, err := nixEvalCacheEnv(installable.Xpath.String())
	if err != nil {
		return nil, err
	}

	// User env first so panix-internal vars (XDG_CACHE_HOME, NIX_SSHOPTS)
	// take precedence on key conflicts.
	return slices.Concat(installable.Nix.GetBuildEnv(), evalCacheEnv, buildSSH.MaybeNixSSHOpts()), nil
}

// nixEvalCacheEnv isolates the eval cache per configuration to avoid SQLite busy warnings
// when building multiple configurations in parallel.
func nixEvalCacheEnv(xpath string) ([]string, error) {
	userCacheDir, err := os.UserCacheDir()
	if err != nil {
		return nil, errors.Wrap(err, "failed to get user cache dir")
	}

	evalCacheDir := filepath.Join(userCacheDir, "panix", xpath)

	err = os.MkdirAll(evalCacheDir, filepermissions.DefaultDirPermissions)
	if err != nil {
		return nil, errors.Wrap(err, "failed to create eval cache dir")
	}

	return []string{"XDG_CACHE_HOME=" + evalCacheDir}, nil
}

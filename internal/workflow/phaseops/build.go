package phaseops

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/mihakrumpestar/panix/internal/config/filepermissions"
	"github.com/mihakrumpestar/panix/internal/config/nix"
	"github.com/mihakrumpestar/panix/internal/config/tree/fleet"
	"github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/internal/executioner"
	"github.com/mihakrumpestar/panix/internal/logs/command"
	"github.com/mihakrumpestar/panix/nix/config"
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

	buildSSH, err := remoteBuilderSSH(out)
	if err != nil {
		return installable.MetaBuild{}, err
	}

	var built installable.MetaBuild

	if buildSSH != nil {
		built.StoreURL = buildSSH.NixStoreURL()
	}

	args := nixBuildCommand(out, installables, outLink, built.StoreURL)

	env, err := prepareNixBuildEnv(out, buildSSH, args, &built)
	if err != nil {
		return installable.MetaBuild{}, err
	}

	dryRunPath := strcase.SnakeCase(whatIsBuilding) + "_BUILD_OUTPUT_PATH_PLACEHOLDER"

	err = exc.Exec("build "+whatIsBuilding,
		"building "+whatIsBuilding,
		whatIsBuilding+" build failed",
		executioner.WithEnv(env.args, args),
		executioner.DisableAutoSSHCommand(),
		executioner.LocalEnv(env.private...),
		executioner.Trim(),
		CaptureResult(&built.Closure, dryRunPath, func(log *command.CommandLog) (string, error) {
			path := string(style.StripANSI(log.Output.LastLine()))

			if !isStorePath(path) {
				return "", errors.Wrapf(ErrNoBuildOutputs, "%s/%s: %s", fleetLeaf.Flake.Name, out.Name, strconv.Quote(path))
			}

			return path, nil
		}),
	)
	if err != nil {
		return installable.MetaBuild{}, errors.Wrap(err, "failed to execute build phase")
	}

	log.Info().
		Str("flake", fleetLeaf.Flake.Name.String()).
		Str("installable", out.Name.String()).
		Str("closure", built.Closure).
		Str("build_on", out.BuildOn).
		Msgf("Built %s/%s -> %s", fleetLeaf.Flake.Name, out.Name, built.Closure)

	return built, nil
}

// prepareNixBuildEnv validates the stock route and records its transport policy
// before applying Panix's build-only cache override.
func prepareNixBuildEnv(out *installable.Installable, buildSSH *ssh.SSHClient, args []string, built *installable.MetaBuild) (nixPhaseEnv, error) {
	managedStock := buildSSH != nil && nixconfig.IsStockNixBuildCommand(out.Nix.BuildCommand)
	if managedStock && hasConflictingBuildStore(args, built.StoreURL) {
		return nixPhaseEnv{}, errors.Errorf("%s: build_on %q requires --store %q; remove conflicting store flags",
			out.Xpath, out.BuildOn, built.StoreURL)
	}

	env, err := nixSSHPhaseEnv(out.Nix.GetBuildEnv(), buildSSH)
	if err != nil {
		return nixPhaseEnv{}, errors.Wrapf(err, "%s: build environment", out.Xpath)
	}

	built.SSHPolicy = env.sshPolicy

	if managedStock {
		err = env.pinManagedNix(args, buildSSH)
		if err != nil {
			return nixPhaseEnv{}, errors.Wrapf(err, "%s: build environment", out.Xpath)
		}
	}

	cacheEnv, err := nixBuildCacheEnv(out)
	if err != nil {
		return nixPhaseEnv{}, err
	}

	if managedStock {
		env.private = append(env.private, cacheEnv)
	} else {
		env.args = append(env.args, cacheEnv)
	}

	return env, nil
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

	var stockStore, customStore []string

	if storeURL != "" {
		remoteFlags := []string{"--eval-store", "auto", "--store", storeURL, "--option", "builders", ""}
		if nixconfig.IsStockNixBuildCommand(nixCfg.BuildCommand) {
			// Keep the assigned store ahead of configurable flag values.
			stockStore = remoteFlags
		} else {
			customStore = remoteFlags
		}
	}

	return argv.Argv(
		nixCfg.BuildCommand,
		stockStore,
		nixCfg.ExperimentalFeatures,
		customStore,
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

func nixBuildCacheEnv(installable *installable.Installable) (string, error) {
	// Isolate each installable's eval cache to avoid SQLite busy warnings
	// during parallel builds, even if the installable sets XDG_CACHE_HOME.
	userCacheDir, err := os.UserCacheDir()
	if err != nil {
		return "", errors.Wrap(err, "failed to get user cache dir")
	}

	evalCacheDir := filepath.Join(userCacheDir, "panix", installable.Xpath.String())

	err = os.MkdirAll(evalCacheDir, filepermissions.DefaultDirPermissions)
	if err != nil {
		return "", errors.Wrap(err, "failed to create eval cache dir")
	}

	return "XDG_CACHE_HOME=" + evalCacheDir, nil
}

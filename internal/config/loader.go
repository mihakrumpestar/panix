package config

import (
	"os"
	"time"

	"github.com/mihakrumpestar/panix/gen"
	"github.com/mihakrumpestar/panix/internal/config/flags"
	"github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/internal/config/validate"
	"github.com/mihakrumpestar/panix/internal/logger"
	"github.com/mihakrumpestar/panix/internal/phase"
	"github.com/mihakrumpestar/panix/pkg/nixver"
	"github.com/mihakrumpestar/panix/pkg/ssh"
	"github.com/pkg/errors"
	"github.com/rs/zerolog/log"
)

var errEmptySelection = errors.New("failed to filter config: no flakes in fleet after filtering")

// LoadConfig evaluates the project module and selects the fleet with Nix,
// applies remaining invocation overrides, then initializes the selected fleet.
// Config eval requests full validation and keeps stdout free for its JSON result.
func LoadConfig(args flags.Args, fullValidation bool) (*Config, error) {
	conf, err := loadProjectConfig(args)
	if err != nil {
		return nil, err
	}

	err = phase.ValidateSkipPhases(conf.Flags.SkipPhases)
	if err != nil {
		return nil, errors.Wrap(err, "invalid configuration")
	}

	if fullValidation {
		conf.Flags.Validate.Flakes = true
		conf.Flags.Validate.BootstrapSecrets = true
	}

	err = conf.initRunOptions(fullValidation)
	if err != nil {
		return nil, err
	}

	err = conf.initSelectedFleet()
	if err != nil {
		return nil, err
	}

	err = conf.initNixAndSSH()
	if err != nil {
		return nil, err
	}

	err = validate.Deployment(conf.Fleet, conf.OutputTypes, &conf.Flags)
	if err != nil {
		return nil, errors.Wrap(err, "invalid configuration")
	}

	// The fleet contains secret sources and commands. Debug logging only
	// includes the effective run flags.
	log.Debug().Interface("flags", conf.Flags).Msg("resolved run flags")
	conf.Snapshot.StartTime = time.Now()
	conf.Snapshot.PanixVersion = gen.Version()

	return conf, nil
}

// LoadEvalTargets returns unique closure references in fleet order without
// building runtime state or running deployment validation.
func LoadEvalTargets(args flags.Args) ([]string, time.Duration, error) {
	conf, err := loadProjectConfig(args)
	if err != nil {
		return nil, 0, err
	}

	if len(conf.Fleet.Flakes) == 0 {
		return nil, 0, errEmptySelection
	}

	seen := make(map[string]struct{})

	var refs []string

	for _, flakeEntry := range conf.Fleet.Flakes {
		url := flakeEntry.Value.ResolvedURL()
		for typeKey, output := range flakeEntry.Value.AllInstallables() {
			typ := installable.FlakeOutputType(typeKey)

			typeErr := validate.OutputType(typ, conf.OutputTypes)
			if typeErr != nil {
				return nil, 0, errors.Wrapf(typeErr, "%s/%s/%s", flakeEntry.Key, typeKey, output.Key)
			}

			preset := typ.ResolvePreset(conf.OutputTypes)

			ref := url + "#" + installable.ResolveFlakeInstallable(typ, installable.AttributeName(output.Key), preset)
			if _, ok := seen[ref]; !ok {
				seen[ref] = struct{}{}
				refs = append(refs, ref)
			}
		}
	}

	return refs, conf.Flags.Timeout.Duration(), nil
}

func loadProjectConfig(args flags.Args) (*Config, error) {
	project, err := evaluateProject(args.Config, args.TagOverride)
	if err != nil {
		return nil, err
	}

	resolved, err := flags.Resolve(project.Flags, args)
	if err != nil {
		return nil, errors.Wrap(err, "resolve workflow flags")
	}

	return &Config{
		Flags:       resolved,
		Fleet:       project.Fleet,
		OutputTypes: project.OutputTypes,
	}, nil
}

func (c *Config) initRunOptions(eval bool) error {
	err := c.resolveTheme()
	if err != nil {
		return err
	}

	if c.Flags.LocalMachineHostname == "" {
		hostname, hostnameErr := os.Hostname()
		if hostnameErr != nil {
			return errors.Wrap(hostnameErr, "failed to get hostname")
		}

		c.Flags.LocalMachineHostname = hostname
	}

	c.Flags.DefaultIfNoTTY()

	if eval {
		return errors.Wrap(logger.InitEvalLogging(c.Flags.Logging), "failed to initialize logging")
	}

	return errors.Wrap(logger.InitLogging(c.Flags.Logging, c.Flags.Output), "failed to initialize logging")
}

func (c *Config) initSelectedFleet() error {
	// Report no match here, after run options for deployment and config eval.
	if len(c.Fleet.Flakes) == 0 {
		return errEmptySelection
	}

	c.Fleet.Init()

	for _, flakeEntry := range c.Fleet.Flakes {
		flake := flakeEntry.Value
		flake.Init(flakeEntry.Key, &c.Fleet.Attributes)

		for typeKey, entry := range flake.AllInstallables() {
			output := entry.Value
			output.Init(installable.FlakeOutputType(typeKey), entry.Key, &flake.Attributes, c.OutputTypes)

			for _, machineEntry := range output.Machines {
				machineEntry.Value.Init(machineEntry.Key, &output.Attributes)
			}
		}
	}

	return nil
}

func (c *Config) initNixAndSSH() error {
	info, err := nixver.Detect()
	if err != nil {
		return errors.Wrap(err, "failed to detect nix implementation")
	}

	c.Nix = info
	log.Info().Str("nix", info.GetRaw()).Msg("detected nix implementation")

	ambientSSHOpts := os.Getenv(ssh.NixSSHOptsEnv)
	for leaf := range c.Fleet.AllMachines() {
		nixSSHOpts, configured := leaf.Installable.Nix.Env[ssh.NixSSHOptsEnv]
		if !configured {
			nixSSHOpts = ambientSSHOpts
		}

		err = leaf.Machine.InitSSH(c.Flags.LocalMachineHostname, *info, nixSSHOpts)
		if err != nil {
			return errors.Wrap(err, "failed to initialize machine SSH")
		}
	}

	return nil
}

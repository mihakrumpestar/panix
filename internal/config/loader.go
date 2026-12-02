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
	"github.com/pkg/errors"
	"github.com/rs/zerolog/log"
)

// LoadConfig evaluates the project module, applies invocation overrides and
// resolves the selected fleet. Config eval requests full validation and keeps
// stdout free for its JSON result.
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

	err = conf.initAndFilterFleet()
	if err != nil {
		return nil, err
	}

	conf.Nix, err = nixver.Detect()
	if err != nil {
		return nil, errors.Wrap(err, "failed to detect nix implementation")
	}

	log.Info().Str("nix", conf.Nix.GetRaw()).Msg("detected nix implementation")

	for _, leaf := range conf.Fleet.AllMachines() {
		err = leaf.Machine.InitSSH(conf.Flags.LocalMachineHostname, *conf.Nix)
		if err != nil {
			return nil, errors.Wrap(err, "failed to initialize machine SSH")
		}
	}

	err = validate.ValidateStructTags(conf, conf.Fleet, conf.OutputTypes, conf.Flags.ValidateFlags, conf.Flags.Runtime.FlakeValidationTimeout.Duration())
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

// LoadEvalTargets selects the unique closure references in fleet order without
// running deployment validation or initializing deployment connections.
func LoadEvalTargets(args flags.Args) ([]string, time.Duration, error) {
	conf, err := loadProjectConfig(args)
	if err != nil {
		return nil, 0, err
	}

	err = conf.initAndFilterFleet()
	if err != nil {
		return nil, 0, err
	}

	seen := make(map[string]struct{})

	var refs []string

	for _, leaf := range conf.Fleet.AllMachines() {
		ref := leaf.Installable.ClosureRef(leaf.Flake.URL)
		if _, ok := seen[ref]; !ok {
			seen[ref] = struct{}{}
			refs = append(refs, ref)
		}
	}

	return refs, conf.Flags.Timeout.Duration(), nil
}

func loadProjectConfig(args flags.Args) (*Config, error) {
	project, err := evaluateProject(args.Config)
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

func (c *Config) initAndFilterFleet() error {
	c.initFleet()

	return errors.Wrap(c.Fleet.Filter(c.Flags), "failed to filter config")
}

func (c *Config) initFleet() {
	c.Fleet.Init()

	for _, flakePair := range c.Fleet.Flakes.Pairs() {
		flake := flakePair.Value
		flake.Init(flakePair.Key, &c.Fleet.Attributes)

		for _, typePair := range flake.Installables.Pairs() {
			for _, installablePair := range typePair.Value.Pairs() {
				output := installablePair.Value
				output.Init(installable.FlakeOutputType(typePair.Key), installablePair.Key, &flake.Attributes, c.OutputTypes)

				for _, machinePair := range output.Machines.Pairs() {
					machinePair.Value.Init(machinePair.Key, &output.Attributes)
				}
			}
		}
	}
}

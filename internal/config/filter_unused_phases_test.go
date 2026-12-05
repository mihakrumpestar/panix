package config

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/mihakrumpestar/panix/internal/config/attributes"
	"github.com/mihakrumpestar/panix/internal/config/tree/flake"
	"github.com/mihakrumpestar/panix/internal/config/tree/fleet"
	"github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/mihakrumpestar/panix/internal/phase"
	"github.com/mihakrumpestar/panix/internal/testutil"
)

type phaseMachine struct {
	secretCount       int
	bootstrapSSH      bool
	forceBootstrap    bool
	disableNixInstall bool
	postBootstrapHook bool
}

// buildPhaseFleet creates one installable per flake, including empty groups.
func buildPhaseFleet(mode installable.BootstrapMode, groups ...[]phaseMachine) *fleet.Fleet {
	faker := testutil.NewFaker()
	flakes := make([]*flake.Flake, len(groups))

	for groupIndex, group := range groups {
		machines := make([]*machine.Machine, len(group))
		for machineIndex, input := range group {
			mach := faker.MachineWithSecrets(input.secretCount)
			mach.Bootstrap.ForceBootstrap = input.forceBootstrap
			mach.Bootstrap.AllowDestructiveActions = input.forceBootstrap
			mach.Bootstrap.DisableNixInstall = input.disableNixInstall

			if input.bootstrapSSH {
				mach.Bootstrap.SSH = faker.SSHClient()
			}

			if input.postBootstrapHook {
				mach.Bootstrap.PostBootstrapHooks = []attributes.HookCommand{"echo hook-ran"}
			}

			machines[machineIndex] = mach
		}

		inst := faker.Installable(machines...)
		inst.Preset.Bootstrap = mode
		flakes[groupIndex] = faker.Flake(inst)
	}

	return faker.Fleet(flakes...)
}

//nolint:funlen
func TestHasRequiredPhases(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		fleet *fleet.Fleet
		want  optionalPhases
	}{
		{
			name:  "no secrets no bootstrap",
			fleet: buildPhaseFleet(installable.BootstrapNixOS, []phaseMachine{{}, {}}),
			want:  optionalPhases{},
		},
		{
			name:  "machine with secrets",
			fleet: buildPhaseFleet(installable.BootstrapNixOS, []phaseMachine{{}, {secretCount: 2}}),
			want:  optionalPhases{Secrets: true},
		},
		{
			name:  "machine with bootstrap ssh",
			fleet: buildPhaseFleet(installable.BootstrapNixOS, []phaseMachine{{}, {bootstrapSSH: true}}),
			want:  optionalPhases{Bootstrap: true},
		},
		{
			name:  "machine with force bootstrap",
			fleet: buildPhaseFleet(installable.BootstrapNixOS, []phaseMachine{{forceBootstrap: true}}),
			want:  optionalPhases{Bootstrap: true},
		},
		{
			name:  "both secrets and bootstrap",
			fleet: buildPhaseFleet(installable.BootstrapNixOS, []phaseMachine{{secretCount: 1}, {bootstrapSSH: true}}),
			want:  optionalPhases{Secrets: true, Bootstrap: true},
		},
		{
			name: "secrets in different flake",
			fleet: buildPhaseFleet(
				installable.BootstrapNixOS,
				[]phaseMachine{{secretCount: 1}},
				[]phaseMachine{{bootstrapSSH: true}},
			),
			want: optionalPhases{Secrets: true, Bootstrap: true},
		},
		{
			name:  "empty fleet",
			fleet: buildPhaseFleet(installable.BootstrapNixOS, []phaseMachine{}),
			want:  optionalPhases{},
		},
		{
			name:  "nix-install preset without any bootstrap config",
			fleet: buildPhaseFleet(installable.BootstrapNixInstall, []phaseMachine{{}}),
			want:  optionalPhases{Bootstrap: true},
		},
		{
			name:  "nix-install preset with disable_nix_install",
			fleet: buildPhaseFleet(installable.BootstrapNixInstall, []phaseMachine{{disableNixInstall: true}}),
			want:  optionalPhases{},
		},
		{
			name: "post_bootstrap_hooks with disable_nix_install",
			fleet: buildPhaseFleet(
				installable.BootstrapNixInstall,
				[]phaseMachine{{disableNixInstall: true, postBootstrapHook: true}},
			),
			want: optionalPhases{},
		},
		{
			name:  "bootstrap-none type with hooks and force_bootstrap",
			fleet: buildPhaseFleet(installable.BootstrapNone, []phaseMachine{{forceBootstrap: true, postBootstrapHook: true}}),
			want:  optionalPhases{},
		},
		{
			name:  "nixos preset without any bootstrap config",
			fleet: buildPhaseFleet(installable.BootstrapNixOS, []phaseMachine{{}}),
			want:  optionalPhases{},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			assertion := assert.New(t)
			result := hasRequiredPhases(test.fleet)
			assertion.Equal(test.want.Secrets, result.Secrets)
			assertion.Equal(test.want.Bootstrap, result.Bootstrap)
		})
	}
}

//nolint:funlen
func TestFilterOutUnusedPhases(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		fleet       *fleet.Fleet
		inputPhases []phase.Phase
		wantPhases  []phase.Phase
	}{
		{
			name:        "removes secrets when no secrets",
			fleet:       buildPhaseFleet(installable.BootstrapNixOS, []phaseMachine{{}}),
			inputPhases: []phase.Phase{phase.Inspect, phase.Bootstrap, phase.Build, phase.Secrets, phase.Activate},
			wantPhases:  []phase.Phase{phase.Inspect, phase.Build, phase.Activate},
		},
		{
			name:        "removes bootstrap when no bootstrap",
			fleet:       buildPhaseFleet(installable.BootstrapNixOS, []phaseMachine{{}}),
			inputPhases: []phase.Phase{phase.Inspect, phase.Bootstrap, phase.Build, phase.Activate},
			wantPhases:  []phase.Phase{phase.Inspect, phase.Build, phase.Activate},
		},
		{
			name:        "removes both unused phases",
			fleet:       buildPhaseFleet(installable.BootstrapNixOS, []phaseMachine{{}}),
			inputPhases: []phase.Phase{phase.Inspect, phase.Bootstrap, phase.Build, phase.Secrets, phase.Activate},
			wantPhases:  []phase.Phase{phase.Inspect, phase.Build, phase.Activate},
		},
		{
			name:        "keeps secrets when machine has secrets",
			fleet:       buildPhaseFleet(installable.BootstrapNixOS, []phaseMachine{{secretCount: 1}}),
			inputPhases: []phase.Phase{phase.Inspect, phase.Bootstrap, phase.Build, phase.Secrets, phase.Activate},
			wantPhases:  []phase.Phase{phase.Inspect, phase.Build, phase.Secrets, phase.Activate},
		},
		{
			name:        "keeps bootstrap when machine has bootstrap",
			fleet:       buildPhaseFleet(installable.BootstrapNixOS, []phaseMachine{{bootstrapSSH: true}}),
			inputPhases: []phase.Phase{phase.Inspect, phase.Bootstrap, phase.Build, phase.Activate},
			wantPhases:  []phase.Phase{phase.Inspect, phase.Bootstrap, phase.Build, phase.Activate},
		},
		{
			name:        "keeps all phases when both needed",
			fleet:       buildPhaseFleet(installable.BootstrapNixOS, []phaseMachine{{secretCount: 1}, {bootstrapSSH: true}}),
			inputPhases: []phase.Phase{phase.Inspect, phase.Bootstrap, phase.Build, phase.Secrets, phase.Activate},
			wantPhases:  []phase.Phase{phase.Inspect, phase.Bootstrap, phase.Build, phase.Secrets, phase.Activate},
		},
		{
			name:        "does not remove phases not in list",
			fleet:       buildPhaseFleet(installable.BootstrapNixOS, []phaseMachine{{}}),
			inputPhases: []phase.Phase{phase.Inspect, phase.Build, phase.Activate},
			wantPhases:  []phase.Phase{phase.Inspect, phase.Build, phase.Activate},
		},
		{
			name:        "keeps bootstrap for nix-install preset without any bootstrap config",
			fleet:       buildPhaseFleet(installable.BootstrapNixInstall, []phaseMachine{{}}),
			inputPhases: []phase.Phase{phase.Inspect, phase.Bootstrap, phase.Build, phase.Activate},
			wantPhases:  []phase.Phase{phase.Inspect, phase.Bootstrap, phase.Build, phase.Activate},
		},
		{
			name:        "drops bootstrap for nix-install preset with disable_nix_install",
			fleet:       buildPhaseFleet(installable.BootstrapNixInstall, []phaseMachine{{disableNixInstall: true}}),
			inputPhases: []phase.Phase{phase.Inspect, phase.Bootstrap, phase.Build, phase.Activate},
			wantPhases:  []phase.Phase{phase.Inspect, phase.Build, phase.Activate},
		},
		{
			name: "drops bootstrap for post_bootstrap_hooks with disable_nix_install",
			fleet: buildPhaseFleet(
				installable.BootstrapNixInstall,
				[]phaseMachine{{disableNixInstall: true, postBootstrapHook: true}},
			),
			inputPhases: []phase.Phase{phase.Inspect, phase.Bootstrap, phase.Build, phase.Activate},
			wantPhases:  []phase.Phase{phase.Inspect, phase.Build, phase.Activate},
		},
		{
			name:        "drops bootstrap for bootstrap-none type with hooks and force_bootstrap",
			fleet:       buildPhaseFleet(installable.BootstrapNone, []phaseMachine{{forceBootstrap: true, postBootstrapHook: true}}),
			inputPhases: []phase.Phase{phase.Inspect, phase.Bootstrap, phase.Build, phase.Activate},
			wantPhases:  []phase.Phase{phase.Inspect, phase.Build, phase.Activate},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			assertion := assert.New(t)

			c := &Config{
				Fleet:  test.fleet,
				Phases: test.inputPhases,
			}
			c.FilterOutUnusedPhases()
			assertion.Equal(test.wantPhases, c.Phases)
		})
	}
}

package inspect

import (
	"testing"

	"github.com/mihakrumpestar/panix/internal/config/tree/fleet"
	"github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/internal/phase"
	"github.com/mihakrumpestar/panix/internal/testutil"
	"github.com/mihakrumpestar/panix/pkg/nixver"
	"github.com/mihakrumpestar/panix/pkg/ssh"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// runBootstrapModeInspect dispatch routing: the NixOS mode inspects the
// installer state (bootstrap detection over /etc/os-release), the nix-install
// mode and every other output type run the nix availability probe. The dry-run
// command record pins routing and the NixAvailable refresh.
func TestRunBootstrapModeInspect_Dispatch(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name             string
		mode             installable.BootstrapMode
		wantCommands     []string
		wantNixAvailable bool
	}{
		{
			name:         "nixos: routes to the bootstrap installer inspect",
			mode:         installable.BootstrapNixOS,
			wantCommands: []string{"cat /etc/os-release"},
		},
		{
			name:             "nix-install: nix present proceeds",
			mode:             installable.BootstrapNixInstall,
			wantCommands:     []string{"exec nix --version"},
			wantNixAvailable: true,
		},
		{
			name:             "none: nix present proceeds",
			mode:             installable.BootstrapNone,
			wantCommands:     []string{"exec nix --version"},
			wantNixAvailable: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			mach := newSkipTestMachine(t, false, "")

			// Bootstrap SSH satisfies the unbootstrapped SSH-state check of
			// the NixOS path (irrelevant for the other modes).
			bootstrapClient := &ssh.SSHClient{Hostname: "10.0.0.9", Port: 22, Username: "bootstrap-admin"}
			require.NoError(t, bootstrapClient.Init("bootstrap-host", "", nixver.Info{}))
			mach.Bootstrap.SSH = *bootstrapClient

			leaf := &fleet.FleetLeaf{
				Installable: &installable.Installable{Preset: installable.Preset{Bootstrap: tt.mode}},
				Machine:     mach,
			}

			exc, phaseLog := testutil.NewDryRunExecutioner(t, mach, phase.Inspect)

			require.NoError(t, runBootstrapModeInspect(exc, leaf))

			lines := nonEmptyCommandLines(t, phaseLog)
			require.Len(t, lines, len(tt.wantCommands))

			for index, want := range tt.wantCommands {
				assert.Contains(t, lines[index], want)
			}

			assert.Equal(t, tt.wantNixAvailable, mach.MetaInspect.Load().NixAvailable)
		})
	}
}

// A successful inspect marks the metadata as populated, which is the signal
// Activate requires before it may install to /mnt.
func TestRunPhase_MarksInspectPopulated(t *testing.T) {
	t.Parallel()

	mach := newSkipTestMachine(t, false, "")
	bootstrapClient := &ssh.SSHClient{Hostname: "10.0.0.9", Port: 22, Username: "bootstrap-admin"}
	require.NoError(t, bootstrapClient.Init("bootstrap-host", "", nixver.Info{}))
	mach.Bootstrap.SSH = *bootstrapClient

	leaf := &fleet.FleetLeaf{
		Installable: &installable.Installable{Preset: installable.Preset{Bootstrap: installable.BootstrapNixOS}},
		Machine:     mach,
	}

	exc, _ := testutil.NewDryRunExecutioner(t, mach, phase.Inspect)

	require.NoError(t, Handler{}.RunPhase(exc, leaf))
	require.NotNil(t, mach.MetaInspect.Load())
	assert.True(t, mach.MetaInspect.Load().Inspected, "successful inspect must set the populated signal")
	assert.False(t, mach.MetaInspect.Load().Bootstrapped, "dry-run installer is unbootstrapped")
}

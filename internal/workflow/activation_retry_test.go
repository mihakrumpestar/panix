package workflow

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mihakrumpestar/panix/internal/config"
	"github.com/mihakrumpestar/panix/internal/config/attributes"
	"github.com/mihakrumpestar/panix/internal/config/flags"
	"github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/mihakrumpestar/panix/internal/executioner"
	"github.com/mihakrumpestar/panix/internal/phase"
	"github.com/mihakrumpestar/panix/pkg/nixver"
	"github.com/mihakrumpestar/panix/pkg/shellquote"
	"github.com/mihakrumpestar/panix/pkg/ssh"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const activationRetryStub = `set -eu
dir=${0%/*}
case "$1" in
    */nixos-install|reboot|install-hook|provisioned)
        printf '%s\n' "${1##*/}" >> "$dir/trace" ;;
    readlink)
        printf '%s\n' /built-system ;;
    *) exit 2 ;;
esac
if [ "$1" = "$fail_once" ] && [ ! -f "$dir/failed" ]; then
    : > "$dir/failed"
    exit 1
fi
`

func TestWorkflowActivationRebootRetry(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		failOnce     string
		probes       []bool
		bootstrapSSH bool
		wantSSH      machine.SSHType
		wantTrace    string
		wantFailure  string
		wantCause    error
	}{
		{
			name: "provisioned hook fails", failOnce: "provisioned", probes: []bool{false, true, false, true}, bootstrapSSH: true,
			wantSSH: machine.SSHTypeRegular, wantTrace: "nixos-install\nreboot\nprovisioned\n",
			wantFailure: "post bootstrap provisioned hooks failed",
		},
		{
			name: "disconnect not observed", probes: []bool{true, false, true}, bootstrapSSH: true,
			wantSSH: machine.SSHTypeBootstrap, wantTrace: "nixos-install\nreboot\n",
			wantFailure: "wait for disconnect failed", wantCause: executioner.ErrHostDisconnectTimeout,
		},
		{
			name: "reconnect not observed without bootstrap SSH", probes: []bool{false, false, false, true},
			wantSSH: machine.SSHTypeRegular, wantTrace: "nixos-install\nreboot\n",
			wantFailure: "wait for reconnect failed", wantCause: executioner.ErrHostReconnectTimeout,
		},
		{
			name: "reboot command returns an error", failOnce: "reboot",
			wantSSH: machine.SSHTypeRegular, wantTrace: "nixos-install\nreboot\n", wantFailure: "reboot failed",
		},
		{
			name: "post install hook fails before reboot", failOnce: "install-hook",
			wantSSH: machine.SSHTypeRegular, wantTrace: "nixos-install\ninstall-hook\nnixos-install\ninstall-hook\nreboot\n",
		},
	}

	for _, tt := range tests {
		// Write executable fixtures before the parallel subtests spawn commands.
		conf, mach, tracePath := activationRetryFixture(t, tt.failOnce, tt.probes, tt.bootstrapSSH)
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			runErr := startWorkflowAndAttemptRetry(t, conf)
			// #nosec G304 -- the trace is under a test-owned t.TempDir() path.
			trace, err := os.ReadFile(tracePath)
			require.NoError(t, err)
			assert.Equal(t, tt.wantTrace, string(trace))
			assert.Equal(t, tt.wantSSH, mach.State.Load().ActiveSSH)
			checkActivationRetryResult(t, mach, runErr, tt.wantFailure, tt.wantCause)
		})
	}
}

func checkActivationRetryResult(t *testing.T, mach *machine.Machine, runErr error, wantFailure string, wantCause error) {
	t.Helper()

	if wantFailure == "" {
		require.NoError(t, runErr)

		return
	}

	require.EqualError(t, runErr, "workflow completed with 1 machine(s) failed")

	phaseLog, ok := mach.Logs.PhaseLogs.Get(phase.Activate)
	require.True(t, ok)

	phaseErr := phaseLog.TimeAndState.Load().EndError.Err()
	require.ErrorContains(t, phaseErr, "refusing to repeat NixOS installation")
	require.ErrorContains(t, phaseErr, wantFailure)

	if wantCause != nil {
		require.ErrorIs(t, phaseErr, wantCause)
	}
}

func activationRetryFixture(t *testing.T, failOnce string, probes []bool, bootstrapSSH bool) (*config.Config, *machine.Machine, string) {
	t.Helper()

	dir := t.TempDir()
	stub := filepath.Join(dir, "stub")
	script := "#!/bin/sh\nfail_once=" + shellquote.Quote(failOnce) + "\n" + activationRetryStub
	//nolint:gosec // This fixture records commands; it never runs the original argv.
	require.NoError(t, os.WriteFile(stub, []byte(script), 0o700))

	conf := makeWorkflowTestConfig(1, 1)
	conf.Phases = []phase.Phase{phase.Activate}
	conf.Flags.Timeout = flags.Duration(time.Second)
	conf.Flags.DisconnectTimeout = flags.Duration(time.Second)
	conf.Flags.ReconnectTimeout = flags.Duration(time.Second)

	inst := conf.Fleet.Flakes[0].Value.Installables[0].Value[0].Value
	inst.MetaBuild = &installable.MetaBuild{Closure: "/built-system"}
	inst.Nix.NixosInstallCommand = []string{"/stub/nixos-install"}

	mach := inst.Machines[0].Value
	mach.SudoProgram = attributes.SudoProgram(stub)
	mach.MetaInspect.Store(&machine.MetaInspect{Inspected: true})
	mach.SSH = ssh.SSHClient{Hostname: "127.0.0.1"}
	require.NoError(t, mach.SSH.Init(mach.SSH.Hostname, mach.SSH.Hostname, nixver.Info{}, ""))

	if len(probes) > 0 {
		mach.SSH.Port = activationRetryProbePort(t, probes)
		mach.Bootstrap.PostBootstrapProvisionedHooks = []attributes.HookCommand{
			attributes.HookCommand(shellquote.Quote(stub) + " provisioned"),
		}
	}

	if failOnce == "install-hook" {
		mach.Bootstrap.PostBootstrapInstallHooks = []attributes.HookCommand{
			attributes.HookCommand(shellquote.Quote(stub) + " install-hook"),
		}
	}

	activeSSH := machine.SSHTypeRegular

	if bootstrapSSH {
		mach.Bootstrap.SSH = mach.SSH
		activeSSH = machine.SSHTypeBootstrap
	}

	mach.State.Store(&machine.State{ActiveSSH: activeSSH})

	return conf, mach, filepath.Join(dir, "trace")
}

func startWorkflowAndAttemptRetry(t *testing.T, conf *config.Config) error {
	t.Helper()

	const runTimeout = 5 * time.Second

	ctx, cancel := context.WithTimeout(t.Context(), runTimeout)
	defer cancel()

	workflowInst, err := NewWorkflow(ctx, conf)
	require.NoError(t, err)

	done := make(chan error, 1)
	go func() { done <- workflowInst.StartWorkflow() }()

	const interval = 10 * time.Millisecond

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case runErr := <-done:
			workflowInst.Retry()
			require.NoError(t, ctx.Err(), "the workflow did not finish in time")

			return runErr
		case <-ticker.C:
			workflowInst.Retry()
		}
	}
}

// Only the reachability probe connects. A byte stands in for a server banner;
// when absent the endpoint is considered offline by the probe.
func activationRetryProbePort(t *testing.T, reachable []bool) uint16 {
	t.Helper()

	var listenerConf net.ListenConfig

	listener, err := listenerConf.Listen(t.Context(), "tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })

	go func() {
		for probeIndex := 0; ; probeIndex++ {
			conn, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}

			if probeIndex < len(reachable) && reachable[probeIndex] {
				_, _ = conn.Write([]byte("S"))
			}

			_ = conn.Close()
		}
	}()

	addr, ok := listener.Addr().(*net.TCPAddr)
	require.True(t, ok)

	return addr.AddrPort().Port()
}

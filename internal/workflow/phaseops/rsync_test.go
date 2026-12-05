package phaseops

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/mihakrumpestar/panix/internal/config/attributes"
	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/mihakrumpestar/panix/internal/testutil"
	"github.com/mihakrumpestar/panix/pkg/nixver"
	"github.com/mihakrumpestar/panix/pkg/ssh"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newLocalTransferMachine builds a LOCAL machine with a controlled runtime
// IsRoot: the local transport records the bare command line, so the
// elevation form (plain prefix vs --rsync-path) is directly visible.
func newLocalTransferMachine(t *testing.T, isRoot bool) *machine.Machine {
	t.Helper()

	mach := testutil.NewMachine()
	client := &ssh.SSHClient{Hostname: "local-test"}
	require.NoError(t, client.Init("local-test", "local-test", nixver.Info{}))

	mach.SSH = *client
	mach.MetaInspect.Store(&machine.MetaInspect{IsRoot: isRoot})

	return mach
}

// newRemoteTransferMachine builds a remote (SSH) machine: the recorded
// command line shows the remote form, including --rsync-path.
func newRemoteTransferMachine(t *testing.T, isRoot bool) *machine.Machine {
	t.Helper()

	mach := testutil.NewMachine()
	mach.SSH = ssh.SSHClient{Hostname: "10.0.0.1", Port: 22, Username: "deploy"}
	mach.MetaInspect.Store(&machine.MetaInspect{IsRoot: isRoot})

	return mach
}

// The fake executables see actual argv, including a spaced operand and each
// serialized -e and --rsync-path value as one argument.
//
//nolint:paralleltest // The tests share a temporary SSH cache and each isolates PATH.
func TestTransferFile_Argv(t *testing.T) {
	const (
		sourcePath = "/tmp/src key"
		remotePath = "/var/secrets/key"
	)

	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	transport := "-e=ssh -l deploy -p 22 -o ControlMaster=auto -o ControlPath=" +
		filepath.Join(cache, "panix", "ssh", "%C") + " -o ControlPersist=60 -o StrictHostKeyChecking=accept-new"

	for _, tt := range transferArgvCases {
		t.Run(tt.name, func(t *testing.T) {
			file := attributes.TransferSource{LocalPath: sourcePath, RemotePath: remotePath}
			if tt.withOwner {
				file.UID, file.GID = new(uint(1000)), new(uint(100))
			}

			if tt.privateMode {
				file.Permissions = 0o600
			}

			mach := newLocalTransferMachine(t, tt.root)
			if tt.remote {
				mach = newRemoteTransferMachine(t, tt.root)
			}

			if tt.command != nil {
				mach.RsyncCommand = tt.command
			}

			bin := t.TempDir()
			t.Setenv("PATH", bin) // Neither a real sudo nor an SSH client can run.
			recorded := recordPhaseTestCommand(t, bin, tt.executable, "")
			sudo := recordPhaseTestCommand(t, bin, "sudo", `exec "$@"`+"\n")
			exc, _ := realExecutionerFor(t, mach)

			require.NoError(t, TransferFile(exc, mach, file, "secret", tt.bootstraps))

			want := tt.expectedArgs(sourcePath, transport)
			assert.Equal(t, want, readStubArgv(t, recorded))

			if tt.wantSudo {
				assert.Equal(t, append([]string{tt.executable}, want...), readStubArgv(t, sudo))
			} else {
				assert.NoFileExists(t, sudo, "the local command must not be elevated")
			}
		})
	}
}

type transferArgvCase struct {
	name                               string
	root, remote                       bool
	command                            []string
	bootstraps, withOwner, privateMode bool
	executable                         string
	prefix                             []string
	receiver, mode, owner              string
	destination                        string
	wantSudo                           bool
}

func (tt transferArgvCase) expectedArgs(sourcePath, transport string) []string {
	want := slices.Concat(tt.prefix, []string{"-rcEx", "--mkpath", "--perms"})
	if tt.receiver != "" {
		want = append(want, tt.receiver)
	}

	want = append(want, tt.mode)
	if tt.owner != "" {
		want = append(want, tt.owner)
	}

	want = append(want, sourcePath)
	if tt.remote {
		want = append(want, transport)
	}

	return append(want, tt.destination)
}

var transferArgvCases = []transferArgvCase{
	{
		name: "remote non-root uses receiving sudo", remote: true, executable: "rsync",
		receiver: "--rsync-path=sudo rsync", mode: "--chmod=D700,F700", destination: "10.0.0.1:/var/secrets/key",
	},
	{
		name: "remote root stock command needs no receiving override", root: true, remote: true, executable: "rsync",
		mode: "--chmod=D700,F700", destination: "10.0.0.1:/var/secrets/key",
	},
	{
		name: "local non-root uses whole-command sudo", executable: "rsync", wantSudo: true,
		mode: "--chmod=D700,F700", destination: "/var/secrets/key",
	},
	{
		name: "local root uses bare rsync", root: true, executable: "rsync",
		mode: "--chmod=D700,F700", destination: "/var/secrets/key",
	},
	{
		name: "local private file still uses traversable directories", root: true, privateMode: true, executable: "rsync",
		mode: "--chmod=D700,F600", destination: "/var/secrets/key",
	},
	{
		name: "local uid and gid", root: true, withOwner: true, executable: "rsync",
		mode: "--chmod=D700,F700", owner: "--chown=1000:100", destination: "/var/secrets/key",
	},
	{
		name: "local non-root wrapper", command: []string{"rsync-wrapper", "--quiet"},
		executable: "rsync-wrapper", prefix: []string{"--quiet"}, wantSudo: true,
		mode: "--chmod=D700,F700", destination: "/var/secrets/key",
	},
	{
		name: "remote non-root uses the same wrapper on both sides", remote: true,
		command: []string{"rsync-wrapper", "--quiet"}, executable: "rsync-wrapper", prefix: []string{"--quiet"},
		receiver: "--rsync-path=sudo rsync-wrapper --quiet", mode: "--chmod=D700,F700", destination: "10.0.0.1:/var/secrets/key",
	},
	{
		name: "remote root still passes custom prefix to receiver", remote: true, root: true,
		command: []string{"rsync", "--quiet"}, executable: "rsync", prefix: []string{"--quiet"},
		receiver: "--rsync-path=rsync --quiet", mode: "--chmod=D700,F700", destination: "10.0.0.1:/var/secrets/key",
	},
	{
		name: "local root wrapper has no receiving side", root: true, command: []string{"rsync-wrapper"},
		executable: "rsync-wrapper", mode: "--chmod=D700,F700", destination: "/var/secrets/key",
	},
	{
		name: "NixOS bootstrap writes into future root", remote: true, root: true, bootstraps: true,
		executable: "rsync", mode: "--chmod=D700,F700", destination: "10.0.0.1:/mnt/var/secrets/key",
	},
}

// TestRsyncChmodFlag pins the file/directory split: files keep the configured
// mode while directories stay traversable, including for a 0600 secret.
func TestRsyncChmodFlag(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		perms attributes.FileMode
		want  string
	}{
		{name: "0600 files keep private files and traversable directories", perms: 0o600, want: "D700,F600"},
		{name: "0640 adds group traverse when group can read", perms: 0o640, want: "D750,F640"},
		{name: "0644 adds group and other traverse", perms: 0o644, want: "D755,F644"},
		{name: "zero uses the default 0700 file mode", perms: 0, want: "D700,F700"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, rsyncChmodFlag(tt.perms))
		})
	}
}

// TestRemoteRsyncPath pins the --rsync-path rendering: shell-inert words pass
// through untouched so the common form is unchanged, while a configured prefix
// containing whitespace is quoted so the remote rsync's own tokenizer cannot
// split it into extra arguments.
func TestRemoteRsyncPath(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		maybeSudo []string
		rsyncCmd  []string
		want      string
	}{
		{
			name:      "default form is unchanged",
			maybeSudo: []string{"sudo"},
			rsyncCmd:  []string{"rsync"},
			want:      "sudo rsync",
		},
		{
			name:      "prefix with whitespace stays one word",
			maybeSudo: []string{"sudo"},
			rsyncCmd:  []string{"rsync --fake-super", "rsync"},
			want:      "sudo 'rsync --fake-super' rsync",
		},
		{
			name:      "quote in a word cannot break out",
			maybeSudo: []string{"sudo"},
			rsyncCmd:  []string{"rsync'; rm -rf /; echo '"},
			want:      `sudo 'rsync'\''; rm -rf /; echo '\'''`,
		},
		{
			name:      "no elevation still renders",
			maybeSudo: nil,
			rsyncCmd:  []string{"/run/current-system/sw/bin/rsync"},
			want:      "/run/current-system/sw/bin/rsync",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, remoteRsyncPath(tt.maybeSudo, tt.rsyncCmd))
		})
	}
}

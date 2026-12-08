package phaseops

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/mihakrumpestar/panix/internal/config/attributes"
	"github.com/stretchr/testify/require"
)

func TestRsyncCommandArgs_PreservesSSHArgv(t *testing.T) {
	rsync, err := exec.LookPath("rsync")
	if err != nil {
		t.Skipf("rsync unavailable: %v", err)
	}

	rsync, err = filepath.Abs(rsync)
	require.NoError(t, err)

	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CACHE_HOME", dir)
	t.Setenv("NIX_SSHOPTS", "")

	recorded := recordPhaseTestCommand(t, dir, "ssh", "exit 1\n")
	config := filepath.Join(dir, `ssh 'alternate' "config"`)
	proxy := `ProxyCommand=ssh -W %h:%p 'jump' C:\keys`

	mach := newRemoteTransferMachine(t, true)
	mach.SSH.Hostname = "rsync-ssh.invalid"
	mach.SSH.ExtraFlags = []string{"-F", config, "-o", proxy, "-o", ""}
	mach.RsyncCommand = []string{rsync}

	source := attributes.TransferSource{
		LocalPath:  filepath.Join(dir, "source"),
		RemotePath: filepath.Join(dir, "destination"),
	}
	require.NoError(t, os.WriteFile(source.LocalPath, []byte("fixture\n"), 0o600))

	args := rsyncCommandArgs(mach, mach.SSH, source, false)
	cmd := exec.CommandContext(t.Context(), args[0], args[1:]...) //nolint:gosec // test-controlled rsync and arguments
	// Only the stub SSH is executable via PATH, even if -e is omitted.
	cmd.Env = []string{"PATH=" + dir, "HOME=" + dir, "RSYNC_RSH=ssh"}
	output, err := cmd.CombinedOutput()
	require.Error(t, err, "the stub does not run an rsync receiver")
	t.Logf("rsync %v: %s", err, output)

	got := readStubArgv(t, recorded)
	t.Logf("SSH argv: %q", got)

	want := []string{"-l", "deploy", "-p", "22", "-F", config, "-o", proxy, "-o", ""}
	require.GreaterOrEqual(t, len(got), len(want))
	require.Equal(t, want, got[:len(want)])
}

package main

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUserNetdevBindsSSHToLoopback(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "user,id=net0,hostfwd=tcp:127.0.0.1:10022-:22", userNetdev(nixosISOPort, netOpen))
	assert.Equal(t, "user,id=net0,hostfwd=tcp:127.0.0.1:10028-:22,restrict=on", userNetdev(debianNonixVMPort, netAirGapped))
}

func startCleanupChild(t *testing.T, ctx context.Context) (*exec.Cmd, io.WriteCloser) {
	t.Helper()

	// cat stays alive until its stdin is closed or it is killed.
	cmd := exec.CommandContext(ctx, "cat")

	stdin, err := cmd.StdinPipe()
	require.NoError(t, err)

	err = cmd.Start()
	require.NoError(t, err)

	t.Cleanup(func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	})

	return cmd, stdin
}

func assertChildKilled(t *testing.T, child *exec.Cmd) {
	t.Helper()

	state := child.ProcessState
	require.NotNil(t, state, "owned child should be reaped")

	status, ok := state.Sys().(syscall.WaitStatus)
	require.True(t, ok, "expected an owned child wait status")
	assert.Equal(t, syscall.SIGKILL, status.Signal(), "owned child should be killed")
}

func TestKillOwnedVMs(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	ownedFIFO := filepath.Join(dir, "owned-serial.fifo")
	unownedFIFO := filepath.Join(dir, "unowned-serial.fifo")

	for _, path := range []string{ownedFIFO, unownedFIFO} {
		err := syscall.Mkfifo(path, filePerm)
		require.NoError(t, err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	iso, _ := startCleanupChild(t, ctx)
	remoteISO, _ := startCleanupChild(t, ctx)
	unowned, unownedStdin := startCleanupChild(t, ctx)

	vms := &testVMs{
		isoVM:       &qemuVM{cmd: iso, fifoPath: ownedFIFO},
		remoteISOVM: &qemuVM{cmd: remoteISO},
	}
	vms.kill()

	require.NoError(t, ctx.Err(), "cleanup should finish before the child timeout")
	assertChildKilled(t, iso)
	assertChildKilled(t, remoteISO)

	err := unownedStdin.Close()
	require.NoError(t, err)

	err = unowned.Wait()
	require.NoError(t, err, "unowned child should exit normally after stdin closes")

	_, err = os.Lstat(ownedFIFO)
	require.ErrorIs(t, err, os.ErrNotExist, "owned FIFO should be removed")

	_, err = os.Lstat(unownedFIFO)
	assert.NoError(t, err, "unowned FIFO should remain")
}

func TestStartQEMUFailureKeepsOnlyPreexistingFIFO(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir) // No QEMU binary can be found, even if setup unexpectedly succeeds.

	oldLogDir := logDirPath
	logDirPath = dir

	t.Cleanup(func() { logDirPath = oldLogDir })

	const name = "test-vm"

	fifoPath := filepath.Join(dir, name+"-serial.fifo")
	consolePath := filepath.Join(dir, name+"-"+consoleLogName)

	err := os.Mkdir(consolePath, dirPerm)
	require.NoError(t, err)

	_, err = startQEMU(name, 0, netOpen)
	require.ErrorIs(t, err, syscall.EISDIR, "expected console log creation to fail")

	_, err = os.Lstat(fifoPath)
	require.ErrorIs(t, err, os.ErrNotExist, "failed VM's FIFO should be removed")

	err = syscall.Mkfifo(fifoPath, filePerm)
	require.NoError(t, err)

	_, err = startQEMU(name, 0, netOpen)
	require.ErrorIs(t, err, os.ErrExist, "expected FIFO creation to fail without replacing the existing FIFO")

	_, err = os.Lstat(fifoPath)
	assert.NoError(t, err, "preexisting FIFO should remain")
}

package main

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const wantAirGappedNetdev = "user,id=net0,hostfwd=tcp:127.0.0.1:10028-:22,restrict=on"

func TestUserNetdevBindsSSHToLoopback(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "user,id=net0,hostfwd=tcp:127.0.0.1:10022-:22", userNetdev(nixosISOPort, netOpen))
	assert.Equal(t, wantAirGappedNetdev, userNetdev(debianNonixVMPort, netAirGapped))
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
	useTestLogDir(t, dir)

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
	require.NoError(t, err, "preexisting FIFO should remain")

	_, err = startQEMU("missing-qemu", 0, netOpen)
	require.ErrorIs(t, err, exec.ErrNotFound, "expected QEMU startup to fail")

	_, err = os.Lstat(filepath.Join(dir, "missing-qemu-serial.fifo"))
	assert.ErrorIs(t, err, os.ErrNotExist, "startup failure should remove only its own FIFO")
}

func TestBakeVMTimeoutReapsChild(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	cmd, _ := startCleanupChild(t, ctx)

	require.ErrorIs(t, waitForBakeVM(cmd, time.Millisecond), errBakeTimeout)
	require.NoError(t, ctx.Err(), "the bake timeout should reap the child before its deadline")
	assertChildKilled(t, cmd)
}

//nolint:paralleltest // The boot recipes share the stub's environment, argv capture file, and harness log directory.
func TestQEMUBootRecipes(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	useTestLogDir(t, dir)

	argsPath := filepath.Join(dir, "args")
	t.Setenv("TEST_QEMU_ARGS", argsPath)

	const script = `#!/bin/sh
printf '%s\n' "$@" > "$TEST_QEMU_ARGS" || exit 1
while [ "$#" -gt 1 ]; do
  if [ "$1" = '-serial' ]; then
    printf '%s\n' 'fake QEMU console' > "${2#file:}"
    exit "$?"
  fi
  shift
done
exit 2
`

	bin := filepath.Join(dir, "qemu-system-x86_64")
	require.NoError(t, os.WriteFile(bin, []byte(script), 0o700)) //nolint:gosec // test-owned executable

	disk, seed := filepath.Join(dir, "baked disk.qcow2"), filepath.Join(dir, "bake seed.iso")

	t.Run("bake", func(t *testing.T) {
		require.NoError(t, runBakeVM(disk, seed, "bake-vm"))

		data, err := os.ReadFile(argsPath) //nolint:gosec // test-owned scratch file
		require.NoError(t, err)
		assert.Equal(t, strings.Join([]string{
			"-enable-kvm", "-cpu", "host", "-m", "2G",
			"-netdev", "user,id=net0,hostfwd=tcp:127.0.0.1:10024-:22",
			"-device", "virtio-net-pci,netdev=net0",
			"-serial", "file:" + filepath.Join(dir, "bake-vm-console.log"),
			"-nographic", "-display", "none",
			"-drive", "file=" + disk + ",format=qcow2,if=virtio",
			"-cdrom", seed, "",
		}, "\n"), string(data))
	})

	t.Run("air-gapped guest", func(t *testing.T) {
		spec := debianNonixVM.spec()

		t.Cleanup(stopSequentialMgr)

		vm, err := startGuest(spec, guestMedia{disk: disk, cdrom: seed})
		require.NoError(t, err)
		t.Cleanup(vm.kill)

		consolePath := filepath.Join(dir, "debian-nonix-vm-console.log")

		require.Eventually(t, func() bool {
			data, readErr := os.ReadFile(consolePath) //nolint:gosec // test-owned scratch file

			return readErr == nil && strings.Contains(string(data), " fake QEMU console\n")
		}, time.Second, 5*time.Millisecond, "QEMU serial output should reach the guest console log")

		data, err := os.ReadFile(argsPath) //nolint:gosec // test-owned scratch file
		require.NoError(t, err)
		assert.Contains(t, string(data), "-smp\n4\n-m\n4G\n")
		assert.Contains(t, string(data), "-netdev\n"+wantAirGappedNetdev+"\n")
		assert.Contains(t, string(data), "-serial\nfile:"+filepath.Join(dir, "debian-nonix-vm-serial.fifo")+"\n")
		assert.Contains(t, string(data), "-drive\nfile="+disk+",format=qcow2,if=virtio,cache=unsafe\n-cdrom\n"+seed+"\n")
	})
}

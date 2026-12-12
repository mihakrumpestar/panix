package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/pkg/errors"
)

const (
	vmMemory     = "4G"
	vmCPUs       = "4"
	bakeVMMemory = "2G"
	bakeVMPort   = 10024
	bakeTimeout  = 10 * time.Minute

	consoleLogName = "console.log"
)

// netRestrict marks whether QEMU user-net blocks guest outbound traffic
// (slirp restrict=on). Verified empirically: with restrict=on the guest still
// gets its DHCP lease and the SSH banner travels through the hostfwd port,
// while every other guest connection (internet, host services) is dropped.
type netRestrict bool

const (
	netOpen      netRestrict = false
	netAirGapped netRestrict = true
)

var errBakeTimeout = errors.New("bake VM timed out")

type qemuVM struct {
	cmd        *exec.Cmd
	fifoPath   string
	cancelRead context.CancelFunc
}

// userNetdev builds the single source of truth for the user-mode netdev:
// SSH hostfwd plus optional total guest isolation (restrict=on). The
// nix-less VM runs netAirGapped so its scenario is enforced at the QEMU
// level; VMs that bake images or substitute closures need netOpen.
func userNetdev(hostFwdPort int, restrictNet netRestrict) string {
	netdev := fmt.Sprintf("user,id=net0,hostfwd=tcp:127.0.0.1:%d-:22", hostFwdPort)

	if restrictNet == netAirGapped {
		netdev += ",restrict=on"
	}

	return netdev
}

func startQEMU(logName string, hostFwdPort int, restrictNet netRestrict, extraArgs ...string) (*qemuVM, error) {
	consolePath := filepath.Join(logDirPath, logName+"-"+consoleLogName)
	fifoPath := filepath.Join(logDirPath, logName+"-serial.fifo")

	err := syscall.Mkfifo(fifoPath, filePerm)
	if err != nil {
		return nil, errors.Wrap(err, "create FIFO")
	}

	guest := &qemuVM{fifoPath: fifoPath}

	consoleFile, err := os.Create(consolePath) //nolint:gosec
	if err != nil {
		guest.kill()

		return nil, errors.Wrap(err, "create console log")
	}

	guest.cmd, err = startQEMUProcess(
		"start QEMU "+logName, hostFwdPort, restrictNet, fifoPath,
		[]string{"-smp", vmCPUs, "-m", vmMemory}, extraArgs...,
	)
	if err != nil {
		guest.kill()
		closeWithoutErrCheck(consoleFile)

		return nil, err
	}

	guest.cancelRead = startConsoleLogger(fifoPath, consoleFile)

	return guest, nil
}

func startConsoleLogger(fifoPath string, consoleFile *os.File) context.CancelFunc {
	ctx, cancel := context.WithCancel(context.Background())

	go func() {
		defer closeWithoutErrCheck(consoleFile)

		fifo, openErr := os.Open(fifoPath) //nolint:gosec
		if openErr != nil {
			return
		}

		defer closeWithoutErrCheck(fifo)

		scanner := bufio.NewScanner(fifo)

		for scanner.Scan() {
			select {
			case <-ctx.Done():
				return
			default:
			}

			ts := time.Now().Format("2006-01-02T15:04:05.000 ")

			_, writeErr := consoleFile.WriteString(ts + scanner.Text() + "\n")
			if writeErr != nil {
				return
			}
		}
	}()

	return cancel
}

func startQEMUProcess(
	startLabel string, hostFwdPort int, restrictNet netRestrict, serialPath string, machineArgs []string, mediaArgs ...string,
) (*exec.Cmd, error) {
	args := append([]string{"-enable-kvm", "-cpu", "host"}, machineArgs...)
	args = append(args,
		"-netdev", userNetdev(hostFwdPort, restrictNet),
		"-device", "virtio-net-pci,netdev=net0",
		"-serial", "file:"+serialPath,
		"-nographic", "-display", "none",
	)
	args = append(args, mediaArgs...)

	cmd := exec.CommandContext(context.Background(), "qemu-system-x86_64", args...) //nolint:gosec

	err := cmd.Start()
	if err != nil {
		return nil, errors.Wrap(err, startLabel)
	}

	return cmd, nil
}

func (media guestMedia) qemuArgs(driveOptions string) []string {
	return []string{
		"-drive", "file=" + media.disk + ",format=qcow2,if=virtio" + driveOptions,
		"-cdrom", media.cdrom,
	}
}

// killAndReap is for owned children without a separate waiter.
func killAndReap(cmd *exec.Cmd) {
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}
}

func (vm *qemuVM) kill() {
	if vm == nil {
		return
	}

	killAndReap(vm.cmd)

	if vm.cancelRead != nil {
		vm.cancelRead()
	}

	if vm.fifoPath != "" {
		_ = os.Remove(vm.fifoPath)
	}
}

func createDisk(name string, args ...string) (string, error) {
	path := filepath.Join(cacheDirPath, name)
	_ = os.Remove(path)

	allArgs := []string{"create", "-f", "qcow2", path}
	allArgs = append(allArgs, args...)

	out, err := exec.CommandContext(context.Background(), "qemu-img", allArgs...).CombinedOutput() //nolint:gosec
	if err != nil {
		return "", errors.Wrapf(err, "create %s: %s", name, string(out))
	}

	return path, nil
}

// bakeDebianImage bakes the plain Debian image (rsync and curl pre-installed,
// no Nix). It backs the kexec VMs and the nix-less Debian VM.
func bakeDebianImage() (string, error) {
	return bakeDebianWithSeed(filepath.Join(cacheDirPath, "debian-baked.qcow2"), "bake-seed-iso", "bake-vm")
}

// bakeDebianNixImage bakes the Debian image with Nix pre-installed (used by
// the Debian-nix VM).
func bakeDebianNixImage() (string, error) {
	return bakeDebianWithSeed(filepath.Join(cacheDirPath, "debian-baked-nix.qcow2"), "bake-seed-nix-iso", "bake-vm-nix")
}

// bakeDebianWithSeed bakes a Debian qcow2 through a cloud-init seed. The
// completion marker is keyed on the content-addressed base image and seed
// store paths, so changing either (e.g. the baked package list) forces a
// rebake instead of silently reusing a stale image.
func bakeDebianWithSeed(bakedPath, seedAttr, hostname string) (string, error) {
	basePath, err := nixBuild("debian-cloud-image")
	if err != nil {
		return "", err
	}

	seedPath, err := nixBuild(seedAttr)
	if err != nil {
		return "", err
	}

	markerPath := fmt.Sprintf("%s.%s.%s.ok", bakedPath, filepath.Base(basePath), filepath.Base(seedPath))

	_, markerErr := os.Stat(markerPath)
	if markerErr == nil {
		return bakedPath, nil
	}

	_ = os.Remove(bakedPath)

	cpArgs := []string{"--reflink=auto", "--no-preserve=mode", basePath, bakedPath}

	out, err := exec.CommandContext(context.Background(), "cp", cpArgs...).CombinedOutput() //nolint:gosec
	if err != nil {
		return "", errors.Wrapf(err, "cp base image: %s", string(out))
	}

	err = runBakeVM(bakedPath, seedPath, hostname)
	if err != nil {
		return "", err
	}

	// #nosec G306 -- the file contains only the public "ok" marker.
	err = os.WriteFile(markerPath, []byte("ok"), pubFilePerm)
	if err != nil {
		return "", errors.Wrap(err, "write bake marker")
	}

	return bakedPath, nil
}

// runBakeVM boots the cloud-init bake seed against bakedPath and waits for the
// guest to shut itself down after the bake, failing on error or timeout. The
// bake VM needs outbound access (cloud-init installs packages, the withNix
// bake downloads the installer), so it runs netOpen.
func runBakeVM(bakedPath, seedPath, hostname string) error {
	consolePath := filepath.Join(logDirPath, hostname+"-"+consoleLogName)
	media := guestMedia{disk: bakedPath, cdrom: seedPath}

	cmd, err := startQEMUProcess("start bake VM", bakeVMPort, netOpen, consolePath, []string{"-m", bakeVMMemory}, media.qemuArgs("")...)
	if err != nil {
		return err
	}

	return waitForBakeVM(cmd, bakeTimeout)
}

func waitForBakeVM(cmd *exec.Cmd, timeout time.Duration) error {
	done := make(chan error, 1)

	go func() { done <- cmd.Wait() }()

	select {
	case waitErr := <-done:
		return errors.Wrap(waitErr, "bake VM exited with error")
	case <-time.After(timeout):
		_ = cmd.Process.Kill()

		_ = <-done //nolint:staticcheck // S1005: errcheck requires an explicit discard of the expected error after Kill.

		return errBakeTimeout
	}
}

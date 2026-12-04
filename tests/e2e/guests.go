package main

import "fmt"

type guestRole uint8

// Keep the role order used to reap owned VM processes.
const (
	isoVM guestRole = iota
	kexecVM
	remoteISOVM
	remoteKexecVM
	debianNixVM
	debianNonixVM
	guestCount
)

const (
	nixosISOPort      = 10022
	kexecVMPort       = 10023
	remoteISOPort     = 10025
	remoteKexecPort   = 10026
	debianNixVMPort   = 10027
	debianNonixVMPort = 10028
	blankDiskSize     = "10G"
)

type diskBase uint8

const (
	blankDisk diskBase = iota
	plainDebian
	debianWithNix
)

type guestSpec struct {
	machine  string // key in the Panix fixture's port table
	label    string
	bootName string // optional override for the start and SSH-wait labels
	logName  string
	port     int
	network  netRestrict

	diskName string
	diskStep string
	base     diskBase
	seedAttr string // empty for guests booting from the NixOS installer ISO
	seedStep string
}

var guestSpecs = [guestCount]guestSpec{
	isoVM: {
		machine:  "nixos-iso-vm",
		label:    "NixOS ISO VM",
		logName:  "iso-vm",
		port:     nixosISOPort,
		diskName: "blank.qcow2",
		diskStep: "Create blank disk",
		base:     blankDisk,
	},
	kexecVM: {
		machine:  "kexec-vm",
		label:    "kexec VM",
		logName:  "kexec-vm",
		port:     kexecVMPort,
		diskName: "debian-overlay.qcow2",
		diskStep: "Create Debian overlay disk",
		base:     plainDebian,
		seedAttr: "seed-iso",
		seedStep: "Create cloud-init seed",
	},
	remoteISOVM: {
		machine:  "nixos-iso-vm-remote",
		label:    "remote ISO VM",
		bootName: "remote NixOS ISO VM",
		logName:  "iso-vm-remote",
		port:     remoteISOPort,
		diskName: "blank-remote.qcow2",
		diskStep: "Create blank disk (remote)",
		base:     blankDisk,
	},
	remoteKexecVM: {
		machine:  "kexec-vm-remote",
		label:    "remote kexec VM",
		logName:  "kexec-vm-remote",
		port:     remoteKexecPort,
		diskName: "debian-overlay-remote.qcow2",
		diskStep: "Create Debian overlay disk (remote)",
		base:     plainDebian,
		seedAttr: "seed-remote-iso",
		seedStep: "Create cloud-init seed (remote)",
	},
	debianNixVM: {
		machine:  "debian-nix-vm",
		label:    "Debian-nix VM",
		logName:  "debian-nix-vm",
		port:     debianNixVMPort,
		diskName: "debian-overlay-nix.qcow2",
		diskStep: "Create Debian-nix overlay disk",
		base:     debianWithNix,
		seedAttr: "seed-nix-iso",
		seedStep: "Create Debian-nix cloud-init seed",
	},
	// No Nix in the plain Debian bake. The SSH-only seed leaves it that way;
	// QEMU allows forwarded SSH but blocks guest-initiated network traffic.
	debianNonixVM: {
		machine:  "debian-nonix-vm",
		label:    "Debian nonix VM",
		logName:  "debian-nonix-vm",
		port:     debianNonixVMPort,
		network:  netAirGapped,
		diskName: "debian-overlay-nonix.qcow2",
		diskStep: "Create Debian nonix overlay disk",
		base:     plainDebian,
		seedAttr: "seed-nonix-iso",
		seedStep: "Create Debian nonix cloud-init seed",
	},
}

func (r guestRole) spec() guestSpec { return guestSpecs[r] }

func (g guestSpec) bootLabel() string {
	if g.bootName != "" {
		return g.bootName
	}

	return g.label
}

func fixturePorts() map[string]int {
	ports := make(map[string]int, len(guestSpecs))

	for _, guest := range guestSpecs {
		ports[guest.machine] = guest.port
	}

	return ports
}

func (s testScope) guestRoles(local, remote []guestRole) []guestRole {
	var roles []guestRole

	if s.local() {
		roles = append(roles, local...)
	}

	if s.remote() {
		roles = append(roles, remote...)
	}

	return roles
}

type guestMedia struct {
	disk  string
	cdrom string
}

func createDisks(res *testResources) error {
	group := newParallelGroup()

	// Schedule the kexec seed and overlay before the blank disk in each scope.
	for _, role := range testScopeFlag.guestRoles(
		[]guestRole{kexecVM, isoVM, debianNixVM, debianNonixVM},
		[]guestRole{remoteKexecVM, remoteISOVM},
	) {
		spec := role.spec()

		media := &res.guestMedia[role]
		if spec.seedAttr == "" {
			media.cdrom = res.installerISOPath
		} else {
			group.Go(spec.seedStep, storePath(&media.cdrom, func() (string, error) {
				return nixBuild(spec.seedAttr)
			}))
		}

		group.Go(spec.diskStep, storePath(&media.disk, func() (string, error) {
			return spec.createDisk(res)
		}))
	}

	return group.Wait()
}

func (g guestSpec) createDisk(res *testResources) (string, error) {
	if g.base == blankDisk {
		return createDisk(g.diskName, blankDiskSize)
	}

	base := res.debianImagePath
	if g.base == debianWithNix {
		base = res.debianNixImagePath
	}

	return createDisk(g.diskName, "-b", base, "-F", "qcow2")
}

type testVMs [guestCount]*qemuVM

func (vms *testVMs) kill() {
	for _, vm := range vms {
		vm.kill()
	}
}

func startTestVMs(vms *testVMs, res *testResources) error {
	roles := testScopeFlag.guestRoles(
		[]guestRole{isoVM, kexecVM, debianNixVM, debianNonixVM},
		[]guestRole{remoteISOVM, remoteKexecVM},
	)

	for _, role := range roles {
		vm, err := startGuest(role.spec(), res.guestMedia[role])
		if err != nil {
			return err
		}

		vms[role] = vm
	}

	// Launch all SSH waits together, after every selected VM has started.
	checks := newGuestChecks(res.keyPath)

	for _, role := range roles {
		checks.named(role, "Wait for SSH on "+role.spec().bootLabel(), waitForSSH)
	}

	return checks.Wait()
}

func startGuest(spec guestSpec, media guestMedia) (*qemuVM, error) {
	step := startStep("Start %s (port %d)", spec.bootLabel(), spec.port)

	guest, err := startQEMU(spec.logName, spec.port, spec.network,
		"-drive", fmt.Sprintf("file=%s,format=qcow2,if=virtio,cache=unsafe", media.disk),
		"-cdrom", media.cdrom,
	)
	if err != nil {
		step.Fail(err)

		return nil, err
	}

	step.Done()

	return guest, nil
}

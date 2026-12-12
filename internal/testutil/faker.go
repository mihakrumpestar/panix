package testutil

import (
	"fmt"

	"github.com/jaswdr/faker"

	"github.com/mihakrumpestar/panix/internal/config/attributes"
	"github.com/mihakrumpestar/panix/internal/config/tree/flake"
	"github.com/mihakrumpestar/panix/internal/config/tree/fleet"
	"github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/mihakrumpestar/panix/pkg/atomic/atomicorderedmap"
	"github.com/mihakrumpestar/panix/pkg/ssh"
)

const (
	shortStrLen = 4
	homeDirLen  = 6
	secretLen   = 8
)

type Faker struct {
	faker.Faker

	counter int
}

func NewFaker() *Faker {
	return &Faker{faker.New(), 0}
}

func (f *Faker) SSHClient() ssh.SSHClient {
	return ssh.SSHClient{
		Hostname:     f.Internet().Domain(),
		Port:         f.UInt16(),
		Username:     f.Internet().User(),
		IdentityFile: fmt.Sprintf("/home/%s/.ssh/id_%s", f.RandomStringWithLength(homeDirLen), f.RandomStringWithLength(shortStrLen)),
	}
}

func (f *Faker) Machine() *machine.Machine {
	mach := NewMachine()
	mach.SSH = f.SSHClient()

	return mach
}

func (f *Faker) MachineWithSecrets(count int) *machine.Machine {
	mach := f.Machine()

	for range count {
		mach.Secrets = append(mach.Secrets, attributes.TransferSource{
			LocalPath:  fmt.Sprintf("/etc/secrets/%s.key", f.RandomStringWithLength(secretLen)),
			RemotePath: fmt.Sprintf("/etc/secrets/%s.key", f.RandomStringWithLength(secretLen)),
		})
	}

	return mach
}

func (f *Faker) MachineWithBootstrapSSH() *machine.Machine {
	mach := f.Machine()
	mach.Bootstrap.SSH = f.SSHClient()

	return mach
}

func (f *Faker) MachineWithForceBootstrap() *machine.Machine {
	mach := f.Machine()
	mach.Bootstrap.ForceBootstrap = true
	mach.Bootstrap.AllowDestructiveActions = true

	return mach
}

func (f *Faker) Installable(machines ...*machine.Machine) *installable.Installable {
	out := &installable.Installable{
		Nix:      *NewNixConfig(),
		Machines: atomicorderedmap.NewDictWithCap[*machine.Machine](len(machines)),
	}

	// Flake registers every installable under the nixosConfigurations type
	// key, so mirror the preset defaults production Init applies for that
	// type (BootstrapNixOS) instead of leaving BootstrapNone.
	out.Preset = installable.Preset{Bootstrap: installable.BootstrapNixOS}

	for _, mach := range machines {
		out.Machines.Set(f.nextID(), mach)
	}

	return out
}

func (f *Faker) Flake(outputs ...*installable.Installable) *flake.Flake {
	flk := &flake.Flake{
		URL:          f.Internet().URL(),
		Installables: atomicorderedmap.NewDict[*installable.Outputs](),
	}

	if len(outputs) != 0 {
		group := atomicorderedmap.NewDictWithCap[*installable.Installable](len(outputs))
		for _, out := range outputs {
			group.Set(f.nextID(), out)
		}

		flk.Installables.Set("nixosConfigurations", group)
	}

	return flk
}

func (f *Faker) Fleet(flakes ...*flake.Flake) *fleet.Fleet {
	flt := &fleet.Fleet{Flakes: atomicorderedmap.NewDictWithCap[*flake.Flake](len(flakes))}

	for _, flk := range flakes {
		flt.Flakes.Set(f.nextID(), flk)
	}

	return flt
}

func (f *Faker) nextID() string {
	f.counter++

	return fmt.Sprintf("id-%d-%s", f.counter, f.RandomStringWithLength(shortStrLen))
}

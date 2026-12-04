package phaseops

import (
	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/mihakrumpestar/panix/internal/executioner"
	"github.com/pkg/errors"
)

// ReconnectAfterReboot waits on the old connection before switching to the SSH
// configuration for the newly booted system.
func ReconnectAfterReboot(
	exc *executioner.Executioner,
	mach *machine.Machine,
	next machine.SSHType,
	disconnectStatus, reconnectStatus, reconnectFailure string,
) error {
	err := executioner.WaitForDisconnect(exc, mach.GetActiveSSH(), disconnectStatus)
	if err != nil {
		return errors.Wrap(err, "wait for disconnect failed")
	}

	mach.State.Update(func(state *machine.State) { state.ActiveSSH = next })

	err = executioner.WaitForReconnect(exc, mach.GetActiveSSH(), reconnectStatus, reconnectFailure)

	return errors.Wrap(err, "wait for reconnect failed")
}

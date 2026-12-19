package executioner

import (
	"fmt"
	"time"

	"github.com/mihakrumpestar/panix/internal/config/attributes"
	logs_command "github.com/mihakrumpestar/panix/internal/logs/command"
	"github.com/mihakrumpestar/panix/pkg/ssh"
	"github.com/pkg/errors"
)

var (
	ErrHostDisconnectTimeout = errors.New("host did not disconnect within timeout")
	ErrHostReconnectTimeout  = errors.New("host did not reconnect within timeout")
)

const waitPollInterval = time.Second

// waitPollReachabilityTimeout bounds one reachability probe and is
// intentionally shorter than the overall wait timeout.
const waitPollReachabilityTimeout = time.Second

// ExecuteHooks runs hook commands on the target. Hook commands are either
// reserved keywords (waitForOnline/waitForOffline) or shell programs. env
// carries KEY=VALUE pairs exported to every shell hook invocation via
// WithEnv (env(1) prefix), on both the local and SSH transports; the
// keyword hooks take no environment.
func (ex *Executioner) ExecuteHooks(hooks []attributes.HookCommand, hookName string, env []string) error {
	machine := ex.conf.Machine

	for idx, hook := range hooks {
		var err error

		switch hook {
		case attributes.HookWaitForOnline:
			err = WaitForReconnect(
				ex, machine.GetActiveSSH(),
				fmt.Sprintf("waiting for %s to be online", hookName),
				hookName+" did not come online",
			)
		case attributes.HookWaitForOffline:
			err = WaitForDisconnect(ex, machine.GetActiveSSH(), fmt.Sprintf("waiting for %s to go offline", hookName))
		default:
			// Hook commands are shell script strings: one argv element run
			// via sh -c on both transports (SSH quotes it as a literal).
			err = ex.Exec(
				fmt.Sprintf("%s %d", hookName, idx+1),
				fmt.Sprintf("running %s: %s", hookName, hook),
				hookName+" failed",
				WithEnv(env, []string{"sh", "-c", string(hook)}),
			)
		}

		if err != nil {
			return err
		}
	}

	return nil
}

func WaitForDisconnect(exc *Executioner, sshClient ssh.SSHClient, statusMsg string) error {
	return exc.ExecFn(
		"wait for disconnect",
		statusMsg,
		"failed to wait for disconnect",
		func(_ *logs_command.CommandLog) error {
			return exc.waitForReachability(sshClient, exc.conf.Timeouts.Disconnect, false, ErrHostDisconnectTimeout)
		},
	)
}

func WaitForReconnect(exc *Executioner, sshClient ssh.SSHClient, statusMsg, failMsg string) error {
	return exc.ExecFn(
		"wait for reconnect",
		statusMsg,
		failMsg,
		func(_ *logs_command.CommandLog) error {
			return exc.waitForReachability(sshClient, exc.conf.Timeouts.Reconnect, true, ErrHostReconnectTimeout)
		},
	)
}

func (ex *Executioner) waitForReachability(sshClient ssh.SSHClient, timeout time.Duration, wantReachable bool, timeoutErr error) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		select {
		case <-ex.conf.Ctx.Done():
			return ex.conf.Ctx.Err() //nolint:wrapcheck // Preserve the unchanged context error for ExecFn callers.
		default:
		}

		reachable := sshClient.ReachabilityCheck(waitPollReachabilityTimeout) == nil
		if reachable == wantReachable {
			return nil
		}

		time.Sleep(waitPollInterval)
	}

	return errors.Wrap(timeoutErr, sshClient.HostPortString())
}

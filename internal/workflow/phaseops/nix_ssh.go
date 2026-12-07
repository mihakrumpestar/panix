package phaseops

import (
	"os"
	"strings"

	"github.com/mihakrumpestar/panix/pkg/ssh"
	"github.com/pkg/errors"
)

type nixPhaseEnv struct {
	args    []string // existing env wrapper; lets phase PATH resolve the command
	private []string // local subprocess env, not included in command logs
}

// nixSSHPhaseEnv keeps NIX_SSHOPTS out of argv. The caller supplies the
// already merged installable and phase env, which overrides the process env.
// Only operations on Panix-managed SSH stores add connection options.
func nixSSHPhaseEnv(env []string, connection *ssh.SSHClient) (nixPhaseEnv, error) {
	value := os.Getenv(ssh.NixSSHOptsEnv)
	configured := false
	prefix := ssh.NixSSHOptsEnv + "="

	var result nixPhaseEnv

	for _, entry := range env {
		if opts, found := strings.CutPrefix(entry, prefix); found {
			value, configured = opts, true
		} else {
			result.args = append(result.args, entry)
		}
	}

	if connection != nil {
		var err error

		value, err = connection.NixSSHOptions(value)
		if err != nil {
			return nixPhaseEnv{}, errors.Wrap(err, "resolve SSH store options")
		}
	}

	if configured || connection != nil && value != "" {
		result.private = []string{prefix + value}
	}

	return result, nil
}

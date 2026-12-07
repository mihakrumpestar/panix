package phaseops

import (
	"os"
	"strings"

	"github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/pkg/ssh"
	"github.com/pkg/errors"
)

type nixPhaseEnv struct {
	args      []string // existing env wrapper; lets phase PATH resolve custom/local commands
	private   []string // local subprocess env, not included in command logs
	sshPolicy *installable.NixSSHPolicy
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

		result.sshPolicy = nixSSHPolicy(result.args, connection.ConfigFile(), value)
	}

	if configured || connection != nil && value != "" {
		result.private = []string{prefix + value}
	}

	return result, nil
}

func nixSSHPolicy(env []string, configFile, options string) *installable.NixSSHPolicy {
	policy := &installable.NixSSHPolicy{
		ConfigFile:  configFile,
		Options:     options,
		Home:        os.Getenv("HOME"),
		SSHAuthSock: os.Getenv("SSH_AUTH_SOCK"),
	}

	for _, entry := range env {
		key, value, _ := strings.Cut(entry, "=")

		switch key {
		case "HOME":
			policy.Home = value
		case "SSH_AUTH_SOCK":
			policy.SSHAuthSock = value
		}
	}

	return policy
}

// pinManagedNix uses the startup client for a validated stock command.
// Phase env still reaches the child, but cannot select a different nix.
func (e *nixPhaseEnv) pinManagedNix(args []string, connection *ssh.SSHClient) error {
	path := connection.NixExecutable()
	if path == "" {
		return errors.New("managed SSH stores require a nix executable detected at startup")
	}

	args[0] = path
	e.private = append(e.args, e.private...)
	e.args = nil

	return nil
}

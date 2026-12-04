package executioner

import (
	"github.com/mihakrumpestar/panix/pkg/shellquote"
	"github.com/mihakrumpestar/panix/pkg/ssh"
)

// sshCommandWithArgs builds the local ssh argv (flags, target, quoted command
// arguments). The remote shell re-parses each quoted word, so callers pass
// plain argv, including sh -c and su -c strings. Tilde paths stay bare so the
// remote shell can expand preset profile paths.
func sshCommandWithArgs(sshClient ssh.SSHClient, commandWithArgs []string) []string {
	out := []string{"ssh", "-o", "LogLevel=ERROR"}
	out = append(out, sshClient.MaybeSSHCommandArguments()...)
	out = append(out, sshClient.SSHTarget())

	for _, arg := range commandWithArgs {
		out = append(out, shellquote.QuoteWord(arg))
	}

	return out
}

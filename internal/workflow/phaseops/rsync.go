package phaseops

import (
	"fmt"
	"strings"

	"github.com/mihakrumpestar/panix/internal/config/attributes"
	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/mihakrumpestar/panix/internal/executioner"
	"github.com/mihakrumpestar/panix/nix/config"
	"github.com/mihakrumpestar/panix/pkg/argv"
	"github.com/mihakrumpestar/panix/pkg/shellquote"
	"github.com/mihakrumpestar/panix/pkg/ssh"
	"github.com/pkg/errors"
)

// TransferFile rsyncs source to the machine; bootstrapsNixOS routes the
// destination via the bootstrapping root, because the final root may not
// exist yet (see TransferSecret for the parameter semantics).
func TransferFile(
	exc *executioner.Executioner,
	machine *machine.Machine,
	source attributes.TransferSource,
	transferOfWhat string,
	bootstrapsNixOS bool,
) error {
	err := exc.Exec(
		"transfer of "+transferOfWhat,
		"transferring "+transferOfWhat,
		transferOfWhat+" transfer failed",
		rsyncCommandArgs(machine, machine.GetActiveSSH(), source, bootstrapsNixOS),
		executioner.DisableAutoSSHCommand(),
		executioner.Trim(),
	)
	if err != nil {
		return errors.Wrap(err, "transfer failed")
	}

	return nil
}

// Remotely the receiving rsync writes the files, so sudo rides along via
// --rsync-path; locally the whole command is elevated instead. --rsync-path is
// also the only channel a configured command reaches the remote side on, so it
// is emitted whenever the command is not the built-in one.
func rsyncCommandArgs(machine *machine.Machine, activeSSH ssh.SSHClient, source attributes.TransferSource, bootstrapsNixOS bool) []string {
	maybeSudo := machine.MaybeSudo()

	var localSudo, remoteRsync, ownership, transport []string

	if activeSSH.IsLocal() {
		localSudo = maybeSudo
	} else if len(maybeSudo) != 0 || !nixconfig.IsStockRsyncCommand(machine.RsyncCommand) {
		remoteRsync = []string{"--rsync-path=" + remoteRsyncPath(maybeSudo, machine.RsyncCommand)}
	}

	if source.UID != nil && source.GID != nil {
		ownership = []string{fmt.Sprintf("--chown=%d:%d", *source.UID, *source.GID)}
	}

	destination := machine.MaybeBootstrappingPath(source.RemotePath, bootstrapsNixOS)

	if !activeSSH.IsLocal() {
		sshArgs := activeSSH.MaybeSSHCommandArguments()
		if len(sshArgs) != 0 {
			transport = []string{"-e=" + rsyncSSHCommand(sshArgs)}
		}

		destination = activeSSH.SSHTarget() + ":" + destination
	}

	return argv.Argv(localSudo, machine.RsyncCommand, machine.RsyncDefaultFlags, remoteRsync,
		[]string{"--chmod=" + rsyncChmodFlag(source.Permissions)}, ownership,
		[]string{source.LocalPath}, transport, []string{destination})
}

// rsyncSSHCommand renders the -e value. Rsync splits on spaces and uses
// doubled quotes instead of shell backslash escapes.
func rsyncSSHCommand(sshArgs []string) string {
	quoted := make([]string, len(sshArgs)+1)
	quoted[0] = "ssh"

	for i, arg := range sshArgs {
		if arg == "" || strings.ContainsAny(arg, " '\"") {
			arg = "'" + strings.ReplaceAll(arg, "'", "''") + "'"
		}

		quoted[i+1] = arg
	}

	return strings.Join(quoted, " ")
}

// remoteRsyncPath renders the --rsync-path value: the elevation command followed
// by the configured rsync command.
//
// The remote rsync tokenizes this string itself (g_subprocess_argv_parse), so
// an element containing whitespace or quotes would split or corrupt the remote
// invocation. Elements are quoted only when they are not already one inert
// word, keeping the common `sudo rsync` form unchanged.
func remoteRsyncPath(maybeSudo, rsyncCommand []string) string {
	parts := argv.Argv(maybeSudo, rsyncCommand)

	quoted := make([]string, len(parts))
	for i, part := range parts {
		quoted[i] = shellquote.QuoteIfNeeded(part)
	}

	return strings.Join(quoted, " ")
}

// rsyncChmodFlag renders the --chmod value: files use the configured mode,
// while directories stay traversable. Owner rwx is always set; group and other
// execute follow the corresponding read bit, so a 0600 file mode yields D700
// instead of the untraversable D600.
func rsyncChmodFlag(perms attributes.FileMode) string {
	const (
		permissionBits = 0o777
		ownerAccess    = 0o700
	)

	fileMode := perms.Get() & permissionBits

	dirMode := fileMode | ownerAccess
	if fileMode&0o040 != 0 {
		dirMode |= 0o010
	}

	if fileMode&0o004 != 0 {
		dirMode |= 0o001
	}

	return fmt.Sprintf("D%o,F%o", dirMode, fileMode)
}

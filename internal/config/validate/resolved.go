package validate

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/go-playground/validator/v10"
	"github.com/mihakrumpestar/panix/internal/config/attributes"
	"github.com/mihakrumpestar/panix/internal/config/flags"
	"github.com/mihakrumpestar/panix/internal/config/tree/fleet"
	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/mihakrumpestar/panix/pkg/ssh"
	"github.com/mihakrumpestar/panix/pkg/urlx"
	"github.com/pkg/errors"
)

// Keep the existing scalar semantics without reflecting over configuration.
var scalarValidator = validator.New()

type resolvedErrors []string

func (issues *resolvedErrors) add(field, message string) {
	*issues = append(*issues, field+": "+message)
}

func (issues *resolvedErrors) filePath(field, path string) {
	if scalarValidator.Var(path, "omitempty,filepath") != nil {
		issues.add(field, fmt.Sprintf("invalid file path: %q", path))
	}
}

func validateResolvedValues(fleetConfig *fleet.Fleet, effective *flags.Flags) error {
	var issues resolvedErrors

	validateEffectiveFlags(&issues, effective)

	// This precheck applies even when Nix probes are disabled.
	for name, flk := range fleetConfig.Flakes.All {
		if url := flk.URL; scalarValidator.Var(url, "omitempty,uri|dir") != nil {
			issues.add(fmt.Sprintf("fleet.%q.url", name),
				"must be a valid URL or an existing local directory, got: "+url)
		}
	}

	for leaf := range fleetConfig.AllMachines() {
		validateMachine(&issues, leaf.Machine)
	}

	if len(issues) == 0 {
		return nil
	}

	return errors.New("configuration validation errors:\n  - " + strings.Join(issues, "\n  - "))
}

func validateEffectiveFlags(issues *resolvedErrors, effective *flags.Flags) {
	if effective.Config == "" {
		issues.add("flags.config", "is required")
	} else {
		issues.filePath("flags.config", effective.Config)
	}

	switch effective.Output {
	case "", flags.OutputModeTui, flags.OutputModeConsole, flags.OutputModeJSON:
	default:
		issues.add("flags.output", fmt.Sprintf("must be one of [tui console json], got: %s", effective.Output))
	}

	// A snapshot directory need not exist yet.
	if dir := effective.Snapshot.Dir; dir != "" && (strings.TrimSpace(dir) == "" || strings.ContainsRune(dir, 0)) {
		issues.add("flags.snapshot.dir", fmt.Sprintf("must be a directory path, got: %q", dir))
	}

	issues.filePath("flags.logging.logFile", effective.LogFile)
	issues.filePath("flags.profile.cpu", effective.Profile.CPU)
	issues.filePath("flags.profile.mem", effective.Profile.Mem)
	issues.filePath("flags.profile.block", effective.Profile.Block)
	issues.filePath("flags.profile.mutex", effective.Profile.Mutex)
	issues.filePath("flags.profile.goroutine", effective.Profile.Goroutine)

	if interval := effective.ProgressInterval; interval != nil && *interval < 0 {
		issues.add("flags.logging.progressInterval", "must be nonnegative (0s disables progress logs)")
	}

	validateRuntimeTimeouts(issues, effective.Runtime)
}

func validateRuntimeTimeouts(issues *resolvedErrors, runtime flags.Runtime) {
	if runtime.DisconnectTimeout == 0 {
		issues.add("flags.runtime.disconnectTimeout", "must not be zero")
	}

	if runtime.ReconnectTimeout == 0 {
		issues.add("flags.runtime.reconnectTimeout", "must not be zero")
	}

	if runtime.SSHReachabilityTimeout == 0 {
		issues.add("flags.runtime.sshReachabilityTimeout", "must not be zero")
	}

	if runtime.FlakeValidationTimeout == 0 {
		issues.add("flags.runtime.flakeValidationTimeout", "must not be zero")
	}
}

func validateMachine(issues *resolvedErrors, mach *machine.Machine) {
	path := mach.Xpath.String() + ": "
	bootstrap := &mach.Bootstrap

	validateSSH(issues, path+"ssh", &mach.SSH)
	validateSSH(issues, path+"bootstrap.ssh", &bootstrap.SSH)

	if bootstrap.ForceBootstrapKexec && !bootstrap.ForceBootstrap {
		issues.add(path+"bootstrap.forceBootstrap", "must be true when forceBootstrapKexec is enabled")
	}

	if (bootstrap.ForceBootstrap || bootstrap.ForceBootstrapKexec) && !bootstrap.AllowDestructiveActions {
		issues.add(path+"bootstrap.allowDestructiveActions", "must be true when forceBootstrap or forceBootstrapKexec is enabled")
	}

	validateTransfers(issues, path+"secrets", mach.Secrets)
	validateTransfers(issues, path+"bootstrap.diskEncryptionKeys", bootstrap.DiskEncryptionKeys)
	validateArtifactSource(issues, path+"bootstrap.nix.url", bootstrap.Nix.URL)
	validateArtifactSource(issues, path+"bootstrap.kexec.image", string(bootstrap.Kexec.Image))
}

func validateSSH(issues *resolvedErrors, field string, client *ssh.SSHClient) {
	if scalarValidator.Var(client.Hostname, "omitempty,hostname_rfc1123") != nil {
		issues.add(field+".hostname", fmt.Sprintf("must be a valid SSH hostname (RFC 1123), got: %q", client.Hostname))
	}

	// Bootstrap SSH can supply paths without enabling a separate connection.
	issues.filePath(field+".identityFile", client.IdentityFile)
	issues.filePath(field+".knownHostsFile", string(client.KnownHostsFile))
}

func validateTransfers(issues *resolvedErrors, field string, sources []attributes.TransferSource) {
	for idx, source := range sources {
		path := fmt.Sprintf("%s[%d]", field, idx)
		if source.LocalPath == "" && source.Command == "" {
			issues.add(path, "one of command or localPath is required")
		}

		if source.RemotePath == "" {
			issues.add(path+".remotePath", "is required")
		} else if !filepath.IsAbs(source.RemotePath) {
			issues.add(path+".remotePath", fmt.Sprintf("must be an absolute path, got: %q", source.RemotePath))
		}

		switch {
		case source.UID == nil && source.GID != nil:
			issues.add(path+".uid", "is required when gid is set")
		case source.GID == nil && source.UID != nil:
			issues.add(path+".gid", "is required when uid is set")
		}
	}
}

func validateArtifactSource(issues *resolvedErrors, field, source string) {
	// Shape only: local files need not exist at config load time.
	if source != "" && urlx.ValidateSource(source) != nil {
		issues.add(field, "must be an https URL or a local path (unsupported schemes are rejected), got: "+source)
	}
}

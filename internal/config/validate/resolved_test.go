package validate

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mihakrumpestar/panix/internal/config/attributes"
	"github.com/mihakrumpestar/panix/internal/config/flags"
	"github.com/mihakrumpestar/panix/internal/config/tree/fleet"
	installablepkg "github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/pkg/nixver"
	"github.com/mihakrumpestar/panix/pkg/ssh"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newValidationFlags() *flags.Flags {
	const timeout = flags.Duration(time.Second)

	return &flags.Flags{
		ConfigFlags: flags.ConfigFlags{Config: "panix.nix"},
		WorkflowOptions: flags.WorkflowOptions{
			Output: flags.OutputModeConsole,
			Runtime: flags.Runtime{
				DisconnectTimeout:      timeout,
				ReconnectTimeout:       timeout,
				SSHReachabilityTimeout: timeout,
				FlakeValidationTimeout: timeout,
			},
		},
	}
}

func TestDeploymentBootstrapConsent(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		force      bool
		kexec      bool
		consent    bool
		wantErrors []string
	}{
		{name: "default"},
		{name: "force without consent", force: true, wantErrors: []string{"allow_destructive_actions"}},
		{name: "kexec with consent but without force", kexec: true, consent: true, wantErrors: []string{"force_bootstrap"}},
		{name: "kexec with force but without consent", force: true, kexec: true, wantErrors: []string{"allow_destructive_actions"}},
		{name: "kexec without either prerequisite", kexec: true, wantErrors: []string{"force_bootstrap", "allow_destructive_actions"}},
		{name: "force with consent", force: true, consent: true},
		{name: "kexec with both prerequisites", force: true, kexec: true, consent: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			fleetConfig, out := newMachineValidationFleet(t)
			mach := addValidationMachine(out, "app", "10.0.0.1")
			mach.Bootstrap.ForceBootstrap = tt.force
			mach.Bootstrap.ForceBootstrapKexec = tt.kexec
			mach.Bootstrap.AllowDestructiveActions = tt.consent
			err := Deployment(fleetConfig, nil, newValidationFlags())

			if len(tt.wantErrors) == 0 {
				require.NoError(t, err)

				return
			}

			require.ErrorContains(t, err, "configuration validation errors:")

			for _, field := range tt.wantErrors {
				assert.ErrorContains(t, err, "flake0/nixosConfigurations/cfg0/app: bootstrap."+field+": must be true")
			}
		})
	}
}

//nolint:funlen // Run the same transfer rules for ordinary secrets and bootstrap keys.
func TestDeploymentTransferSources(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	file := filepath.Join(dir, "test-key")
	require.NoError(t, os.WriteFile(file, nil, 0o600))

	const (
		command = "printf panix-test-only"
		dest    = "/run/test-key"
	)

	zero := new(uint)
	tests := []struct {
		name      string
		source    attributes.TransferSource
		wantError string
	}{
		{name: "command only", source: attributes.TransferSource{Command: command, RemotePath: dest}},
		{name: "file only", source: attributes.TransferSource{LocalPath: file, RemotePath: dest}},
		{name: "directory only", source: attributes.TransferSource{LocalPath: dir, RemotePath: dest}},
		{name: "file and command", source: attributes.TransferSource{LocalPath: file, Command: command, RemotePath: dest}},
		{
			name:      "missing source",
			source:    attributes.TransferSource{RemotePath: dest},
			wantError: ": one of command or local_path is required",
		},
		{
			name:      "missing destination",
			source:    attributes.TransferSource{Command: command},
			wantError: ".remote_path: is required",
		},
		{
			name:      "relative destination",
			source:    attributes.TransferSource{Command: command, RemotePath: "run/test-key"},
			wantError: ".remote_path: must be an absolute path",
		},
		{
			name:      "uid zero requires gid",
			source:    attributes.TransferSource{Command: command, RemotePath: dest, UID: zero},
			wantError: ".gid: is required when uid is set",
		},
		{
			name:      "gid zero requires uid",
			source:    attributes.TransferSource{Command: command, RemotePath: dest, GID: zero},
			wantError: ".uid: is required when gid is set",
		},
		{name: "root ownership", source: attributes.TransferSource{Command: command, RemotePath: dest, UID: zero, GID: zero}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			for _, field := range []string{"secrets", "bootstrap.disk_encryption_keys"} {
				t.Run(field, func(t *testing.T) {
					t.Parallel()

					fleetConfig, out := newMachineValidationFleet(t)
					mach := addValidationMachine(out, "app", "10.0.0.1")
					sources := []attributes.TransferSource{tt.source}

					if field == "secrets" {
						mach.Secrets = sources
					} else {
						mach.Bootstrap.DiskEncryptionKeys = sources
					}

					effective := newValidationFlags()
					// Prove directory sources pass existence checks, but
					// bootstrap transfer policy also applies without them.
					effective.Validate.BootstrapSecrets = tt.wantError == ""
					err := Deployment(fleetConfig, nil, effective)

					if tt.wantError == "" {
						require.NoError(t, err)

						return
					}

					require.ErrorContains(t, err, "flake0/nixosConfigurations/cfg0/app: "+field+"[0]"+tt.wantError)
					assert.NotContains(t, err.Error(), command)
				})
			}
		})
	}
}

func TestDeploymentBootstrapSources(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		source  string
		wantErr bool
	}{
		{name: "unset uses default"},
		{name: "https", source: "https://host/installer"},
		{name: "local file need not exist", source: filepath.Join(t.TempDir(), "installer")},
		{name: "insecure http rejected", source: "http://host/installer", wantErr: true},
		{name: "unsupported ftp rejected", source: "ftp://host/installer", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			fleetConfig, out := newMachineValidationFleet(t)
			mach := addValidationMachine(out, "app", "10.0.0.1")
			mach.Bootstrap.Nix.URL = tt.source
			mach.Bootstrap.Kexec.Image = attributes.KexecImage(tt.source)
			err := Deployment(fleetConfig, nil, newValidationFlags())

			if !tt.wantErr {
				require.NoError(t, err)

				return
			}

			require.ErrorContains(t, err, "bootstrap.nix.url: must be an https URL or a local path")
			assert.ErrorContains(t, err, "bootstrap.kexec.image: must be an https URL or a local path")
		})
	}
}

func TestDeploymentSSHValues(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	missing := filepath.Join(dir, "not-created")
	tests := []struct {
		name       string
		machine    string
		regular    ssh.SSHClient
		bootstrap  ssh.SSHClient
		wantErrors []string
	}{
		{
			name:      "valid hostnames and file paths that need not exist",
			machine:   "app",
			regular:   ssh.SSHClient{Hostname: "127.0.0.1", IdentityFile: missing},
			bootstrap: ssh.SSHClient{Hostname: "installer.example", KnownHostsFile: ssh.KnownHostsFile(missing)},
		},
		{
			name:       "resolved regular alias and bootstrap host name are checked",
			machine:    "bad_alias",
			bootstrap:  ssh.SSHClient{Hostname: "bad bootstrap"},
			wantErrors: []string{"ssh.hostname: must be a valid SSH hostname", "bootstrap.ssh.hostname: must be a valid SSH hostname"},
		},
		{
			name:      "invalid file paths even without bootstrap hostname",
			machine:   "app",
			regular:   ssh.SSHClient{Hostname: "app.example", IdentityFile: dir, KnownHostsFile: "bad\x00hosts"},
			bootstrap: ssh.SSHClient{IdentityFile: dir, KnownHostsFile: "bad\x00hosts"},
			wantErrors: []string{
				"ssh.identity_file: invalid file path", "ssh.known_hosts_file: invalid file path",
				"bootstrap.ssh.identity_file: invalid file path", "bootstrap.ssh.known_hosts_file: invalid file path",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			fleetConfig, out := newMachineValidationFleet(t)
			mach := addValidationMachine(out, tt.machine, "")
			mach.SSH = tt.regular
			mach.Bootstrap.SSH = tt.bootstrap
			require.NoError(t, mach.InitSSH(tt.machine, nixver.Info{}))

			err := Deployment(fleetConfig, nil, newValidationFlags())

			if len(tt.wantErrors) == 0 {
				require.NoError(t, err)

				return
			}

			require.ErrorContains(t, err, "configuration validation errors:")

			for _, message := range tt.wantErrors {
				assert.ErrorContains(t, err, "flake0/nixosConfigurations/cfg0/"+tt.machine+": "+message)
			}
		})
	}
}

func TestSnapshotDirValidation(t *testing.T) {
	t.Parallel()

	base := t.TempDir()
	file := filepath.Join(base, "file.txt")
	require.NoError(t, os.WriteFile(file, nil, 0o600))

	tests := []struct {
		name    string
		dir     string
		wantErr bool
	}{
		{name: "missing dir passes", dir: filepath.Join(base, "missing", ".panix")},
		{name: "existing dir passes", dir: base},
		{name: "existing file passes, write fails later", dir: file},
		{name: "empty is allowed"},
		{name: "nul byte fails", dir: "bad\x00dir", wantErr: true},
		{name: "whitespace fails", dir: " ", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			effective := newValidationFlags()
			effective.Snapshot.Dir = tt.dir
			err := Deployment(&fleet.Fleet{}, nil, effective)

			if tt.wantErr {
				require.ErrorContains(t, err, "flags.snapshot.dir: must be a directory path")

				return
			}

			require.NoError(t, err)
		})
	}
}

func TestDeploymentFlakeReferenceWithoutProbes(t *testing.T) {
	t.Parallel()

	absolute := t.TempDir()
	cwd, err := os.Getwd()
	require.NoError(t, err)
	relative, err := filepath.Rel(cwd, absolute)
	require.NoError(t, err)

	tests := []struct {
		name    string
		ref     string
		wantErr bool
	}{
		{name: "flake URI", ref: "github:test/test"},
		{name: "existing relative directory", ref: relative},
		{name: "absolute path accepted as URI", ref: filepath.Join(absolute, "missing")},
		{name: "missing relative directory fails without probes", ref: filepath.Join(relative, "missing"), wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			fleetConfig, out := newMachineValidationFleet(t)
			addValidationMachine(out, "app", "10.0.0.1")

			target, _ := fleetConfig.Flakes.Get("flake0")
			target.URL = tt.ref
			deploymentErr := Deployment(fleetConfig, nil, newValidationFlags())

			if tt.wantErr {
				require.ErrorContains(t, deploymentErr,
					`fleet.flakes["flake0"].url: must be a valid URL or an existing local directory, got: `+tt.ref)

				return
			}

			require.NoError(t, deploymentErr)
		})
	}
}

func TestDeploymentEffectiveFlags(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	effective := newValidationFlags()
	effective.Config = dir
	effective.Output = "invalid"
	effective.LogFile = dir
	effective.Profile.CPU = dir
	effective.Profile.Mem = dir
	effective.Profile.Block = dir
	effective.Profile.Mutex = dir
	effective.Profile.Goroutine = dir
	effective.ProgressInterval = new(flags.Duration(-time.Second))
	effective.Runtime = flags.Runtime{}

	err := Deployment(&fleet.Fleet{}, nil, effective)
	require.ErrorContains(t, err, "configuration validation errors:")

	for _, message := range []string{
		"config: invalid file path",
		"output: must be one of [tui console json]",
		"logging.log_file: invalid file path",
		"profile.cpu: invalid file path",
		"profile.mem: invalid file path",
		"profile.block: invalid file path",
		"profile.mutex: invalid file path",
		"profile.goroutine: invalid file path",
		"logging.progress_interval: must be nonnegative",
		"runtime.disconnect_timeout: must not be zero",
		"runtime.reconnect_timeout: must not be zero",
		"runtime.ssh_reachability_timeout: must not be zero",
		"runtime.flake_validation_timeout: must not be zero",
	} {
		require.ErrorContains(t, err, "flags."+message)
	}

	effective.Config = ""
	require.ErrorContains(t, Deployment(&fleet.Fleet{}, nil, effective), "flags.config: is required")
}

func TestDeploymentDurationBoundaries(t *testing.T) {
	t.Parallel()

	const nonzero = flags.Duration(-time.Second)

	effective := newValidationFlags()
	effective.ProgressInterval = new(flags.Duration)
	effective.Runtime = flags.Runtime{
		DisconnectTimeout:      nonzero,
		ReconnectTimeout:       nonzero,
		SSHReachabilityTimeout: nonzero,
		FlakeValidationTimeout: nonzero,
	}

	require.NoError(t, Deployment(&fleet.Fleet{}, nil, effective))
}

func TestDeploymentValidationOrder(t *testing.T) {
	t.Parallel()

	fleetConfig, out := newMachineValidationFleet(t)
	mach := addValidationMachine(out, "app", "10.0.0.1")
	missing := filepath.Join(t.TempDir(), "test-key")
	mach.Secrets = []attributes.TransferSource{{LocalPath: missing, RemotePath: "/run/test-key"}}
	mach.Bootstrap.ForceBootstrap = true
	out.BuildOn = "missing-builder"
	effective := newValidationFlags()
	collision := buildDeclaredPresets("nixosConfigurations", installablepkg.Preset{IsSystemLevel: new(true)})

	err := Deployment(fleetConfig, collision, effective)
	require.ErrorContains(t, err, "invalid output type configuration")
	assert.NotContains(t, err.Error(), "allow_destructive_actions")

	err = Deployment(fleetConfig, nil, effective)
	require.ErrorContains(t, err, "allow_destructive_actions")
	assert.NotContains(t, err.Error(), "build_on")

	mach.Bootstrap.AllowDestructiveActions = true
	err = Deployment(fleetConfig, nil, effective)
	require.ErrorContains(t, err, "invalid builder configuration")
	require.NotErrorIs(t, err, ErrPathValidation)

	out.BuildOn = ""
	err = Deployment(fleetConfig, nil, effective)
	require.ErrorIs(t, err, ErrPathValidation)
	assert.ErrorContains(t, err, "secrets local path does not exist: "+missing)
}

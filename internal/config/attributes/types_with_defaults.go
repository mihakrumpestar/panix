package attributes

import (
	"os"
	"slices"
	"strconv"

	"github.com/pkg/errors"

	"github.com/mihakrumpestar/panix/pkg/filemode"
	"github.com/mihakrumpestar/panix/pkg/ssh"
	"github.com/mihakrumpestar/panix/pkg/structdefault"
)

// KexecImage

var (
	ErrDefaultImageUnsupportedArch = errors.New("architecture not supported by default kexec")
)

type KexecImage string

// Get returns the configured image or the built-in kexec tarball URL from the
// KexecConfig.Image "default" tag ($PANIX_ARCH is expanded at runtime).
func (k KexecImage) Get() KexecImage {
	if k == "" {
		return KexecImage(structdefault.String[KexecConfig]("Image"))
	}

	return k
}

func (k KexecImage) String() string {
	return string(k.Get())
}

func (k KexecImage) IfDefaultImageIsArchSupported(arch string) error {
	if string(k) == "" {
		defaultKexecImageSupportedPlatforms := []string{"x86_64", "aarch64"}

		if !slices.Contains(defaultKexecImageSupportedPlatforms, arch) {
			return errors.Wrapf(ErrDefaultImageUnsupportedArch, "%s (supported: %s)", strconv.Quote(arch), defaultKexecImageSupportedPlatforms)
		}
	}

	return nil
}

// KexecSSHPort

type KexecSSHPort uint16

func (p KexecSSHPort) Get() uint16 {
	if p == 0 {
		return ssh.SSHDefaultPort
	}

	return uint16(p)
}

func (p KexecSSHPort) String() string {
	return strconv.Itoa(int(p.Get()))
}

// SudoProgram

type SudoProgram string

func (s SudoProgram) Get() SudoProgram {
	if s == "" {
		return "sudo"
	}

	return s
}

func (s SudoProgram) String() string {
	return string(s.Get())
}

// FileMode

const FileModeDefault FileMode = 0o700

// FileMode holds permission bits decoded from the Nix config's octal string.
type FileMode os.FileMode

func (f FileMode) Get() FileMode {
	if f == 0 {
		return FileModeDefault
	}

	return f
}

func (f FileMode) String() string {
	return filemode.Format(uint32(f.Get()))
}

// StatString returns the unpadded octal form emitted by stat -c %a.
func (f FileMode) StatString() string {
	return strconv.FormatUint(uint64(f.Get()), 8)
}

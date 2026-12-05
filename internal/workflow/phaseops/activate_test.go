package phaseops

import (
	"strings"
	"testing"

	"github.com/mihakrumpestar/panix/internal/config/attributes"
	"github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/mihakrumpestar/panix/pkg/atomic/atomicpointer"
	"github.com/mihakrumpestar/panix/pkg/nixver"
	"github.com/stretchr/testify/assert"
)

func TestAsUser_EmptyUserReturnsCommandUnchanged(t *testing.T) {
	t.Parallel()

	cmd := []string{"nix", "profile", "add", "/nix/store/abc"}
	result := asUser("", cmd)

	assert.Equal(t, cmd, result)
}

// TestAsUser_QuotingMatrix covers representative argv shapes: every arg is one
// quoted word, except inert ~/ paths which stay bare for tilde expansion.
func TestAsUser_QuotingMatrix(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		user  string
		args  []string
		words string // expected words inside the single -c argument
	}{
		{"single safe word", "root", []string{"reboot"}, `'reboot'`},
		{"multiword command", "alice", []string{"echo", "hello"}, `'echo' 'hello'`},
		{
			"all safe args", "root", []string{"nix", "profile", "add", "/nix/store/abc"},
			`'nix' 'profile' 'add' '/nix/store/abc'`,
		},
		{
			"flags with dashes", "root", []string{"nix-env", "--profile", "/nix/var/nix/profiles/system", "--list-generations"},
			`'nix-env' '--profile' '/nix/var/nix/profiles/system' '--list-generations'`,
		},
		{
			"features with a space in a build command", "root", []string{"nix", "--extra-experimental-features", "nix-command flakes", "build"},
			`'nix' '--extra-experimental-features' 'nix-command flakes' 'build'`,
		},
		{
			"features with a space in a profile command", "root",
			[]string{"nix", "--extra-experimental-features", "nix-command flakes", "profile", "add", "/nix/store/abc"},
			`'nix' '--extra-experimental-features' 'nix-command flakes' 'profile' 'add' '/nix/store/abc'`,
		},
		{"tilde path stays unquoted for expansion", "root", []string{"cat", "~/.bashrc"}, `'cat' ~/.bashrc`},
		{
			"tilde profile operand expands as the target user", "alice",
			[]string{"nix-env", "--profile", "~/.local/state/nix/profiles/home-manager", "--list-generations"},
			`'nix-env' '--profile' ~/.local/state/nix/profiles/home-manager '--list-generations'`,
		},
		{"tilde with unsafe characters stays literal", "root", []string{"echo", `~'x`, `~/a b`}, `'echo' '~'\''x' '~/a b'`},
		{"single quotes", "root", []string{"echo", "it's working"}, `'echo' 'it'\''s working'`},
		{"double quotes", "root", []string{"echo", `say "hello"`}, `'echo' 'say "hello"'`},
		{"dollar references", "root", []string{"echo", "$HOME"}, `'echo' '$HOME'`},
		{"env assignment argv element", "root", []string{"env", "NIX_PAGER=cat", "nix-env"}, `'env' 'NIX_PAGER=cat' 'nix-env'`},
		{"empty arg", "root", []string{"echo", ""}, `'echo' ''`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			want := []string{"su", "-l", tt.user, "-c", `XDG_RUNTIME_DIR=/run/user/$(id -u) ` + tt.words}
			assert.Equal(t, want, asUser(tt.user, tt.args))
		})
	}
}

// TestWrapAsTargetUser_NoTargetUser pins the no-target-user arms: system-level
// types get the sudo program prefixed unless the SSH user is root, user-level
// types run as the SSH user.
func TestWrapAsTargetUser_NoTargetUser(t *testing.T) {
	t.Parallel()

	cmd := []string{"readlink", "/nix/var/nix/profiles/system-3-link"}

	tests := []struct {
		name        string
		isRoot      bool
		sudoProgram attributes.SudoProgram
		systemLevel bool
		want        []string
	}{
		{
			name:        "system-level, root SSH user: no sudo",
			isRoot:      true,
			systemLevel: true,
			want:        cmd,
		},
		{
			name:        "system-level, non-root SSH user: sudo prefixed",
			systemLevel: true,
			want:        []string{"sudo", "readlink", "/nix/var/nix/profiles/system-3-link"},
		},
		{
			name:        "system-level, non-root SSH user, custom sudo program",
			systemLevel: true,
			sudoProgram: attributes.SudoProgram("doas"),
			want:        []string{"doas", "readlink", "/nix/var/nix/profiles/system-3-link"},
		},
		{
			name: "user-level: runs as the SSH user",
			want: cmd,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			mach := newWrapTestMachine(tt.isRoot, tt.sudoProgram)
			preset := installable.Preset{IsSystemLevel: new(tt.systemLevel)}

			assert.Equal(t, tt.want, WrapAsTargetUser(mach, preset, "", cmd))
		})
	}
}

// TestWrapAsTargetUser_WithTargetUser pins the su -l wrapping: user-level wraps
// plainly; system-level elevates inside via MaybeSudoFor, custom program
// honored. One non-root case pins that elevation is independent of SSH rootness.
func TestWrapAsTargetUser_WithTargetUser(t *testing.T) {
	t.Parallel()

	for _, tt := range wrapWithTargetUserCases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			mach := newWrapTestMachine(tt.isRoot, tt.sudoProgram)
			preset := installable.Preset{IsSystemLevel: new(tt.systemLevel)}

			assert.Equal(t, tt.want, WrapAsTargetUser(mach, preset, tt.targetUser, wrapTestCmd))
		})
	}
}

var wrapTestCmd = []string{"readlink", "/nix/var/nix/profiles/system-3-link"}

// suWrap builds the expected asUser argv: su -l with the XDG_RUNTIME_DIR
// prefix, every inner word quoted.
func suWrap(user string, inner ...string) []string {
	quoted := make([]string, len(inner))
	for i, arg := range inner {
		quoted[i] = "'" + arg + "'"
	}

	return []string{"su", "-l", user, "-c", `XDG_RUNTIME_DIR=/run/user/$(id -u) ` + strings.Join(quoted, " ")}
}

var wrapWithTargetUserCases = []struct {
	name        string
	isRoot      bool
	systemLevel bool
	targetUser  string
	sudoProgram attributes.SudoProgram
	want        []string
}{
	{
		name:       "user set, user-level: plain su -l wrap",
		targetUser: "alice",
		want:       suWrap("alice", "readlink", "/nix/var/nix/profiles/system-3-link"),
	},
	{
		name:        "user set, system-level, root SSH user (the realistic su path): sudo inside",
		isRoot:      true,
		systemLevel: true,
		targetUser:  "bob",
		want:        suWrap("bob", "sudo", "readlink", "/nix/var/nix/profiles/system-3-link"),
	},
	{
		name:        "user set, system-level, non-root SSH user: elevation independent of SSH rootness",
		systemLevel: true,
		targetUser:  "bob",
		want:        suWrap("bob", "sudo", "readlink", "/nix/var/nix/profiles/system-3-link"),
	},
	{
		name:        "root target user, system-level, root SSH: normalized to bare command",
		systemLevel: true,
		targetUser:  "root",
		isRoot:      true,
		want:        wrapTestCmd,
	},
	{
		name:        "root target user, system-level, non-root SSH user: normalized to MaybeSudo",
		systemLevel: true,
		targetUser:  "root",
		want:        []string{"sudo", "readlink", "/nix/var/nix/profiles/system-3-link"},
	},
	{
		name:        "user set, system-level, custom sudo program: sudo program inside su -l",
		systemLevel: true,
		targetUser:  "carol",
		sudoProgram: attributes.SudoProgram("doas"),
		want:        suWrap("carol", "doas", "readlink", "/nix/var/nix/profiles/system-3-link"),
	},
}

// TestNormalizedTargetUser pins the root rule: system-level "root" becomes the
// default no-user sudo path, user-level "root" stays a legitimate login-shell
// target.
func TestNormalizedTargetUser(t *testing.T) {
	t.Parallel()

	system := installable.Preset{IsSystemLevel: new(true)}
	user := installable.Preset{IsSystemLevel: new(false)}

	assert.Empty(t, NormalizedTargetUser(system, "root"))
	assert.Equal(t, "bob", NormalizedTargetUser(system, "bob"))
	assert.Empty(t, NormalizedTargetUser(system, ""))

	assert.Equal(t, "root", NormalizedTargetUser(user, "root"))
	assert.Equal(t, "alice", NormalizedTargetUser(user, "alice"))
}

// newWrapTestMachine builds a machine whose MaybeSudo/IsRoot behavior is fully
// caller-controlled (MaybeSudo reads MetaInspect.IsRoot).
func newWrapTestMachine(isRoot bool, sudoProgram attributes.SudoProgram) *machine.Machine {
	mach := &machine.Machine{
		MetaInspect: atomicpointer.New[machine.MetaInspect](),
	}
	mach.SudoProgram = sudoProgram
	mach.MetaInspect.Store(&machine.MetaInspect{IsRoot: isRoot})

	return mach
}

// TestProfileSubcmdForFlavor pins the flavor split: Lix needs "install" because
// it never adopted the Nix 2.30 rename to "add".
func TestProfileSubcmdForFlavor(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		flavor nixver.Flavor
		want   string
	}{
		{
			name:   "Nix uses add",
			flavor: nixver.FlavorNix,
			want:   "add",
		},
		{
			name:   "Lix uses install",
			flavor: nixver.FlavorLix,
			want:   "install",
		},
		{
			name:   "empty flavor defaults to add",
			flavor: "",
			want:   "add",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, profileSubcmdForFlavor(tt.flavor))
		})
	}
}

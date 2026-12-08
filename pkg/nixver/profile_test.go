package nixver

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestProfileInstallSubcommand(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name   string
		output string
		want   string
	}{
		{"version line between warnings", "warning: hardcoded version 9.0.0\r\n  nix (Nix) 2.36.0  \r\nwarning: other version 1.0\r\n", "add"},
		{"Nix boundary", "nix (Nix) 2.30", "add"},
		{"Nix pre-release", "nix (Nix) 2.32.0pre20261001_abc", "add"},
		{"later Nix major", "nix (Nix) 3.0.0", "add"},
		{"older Nix", "nix (Nix) 2.29.99", "install"},
		{"Nix zero minor", "nix (Nix) 2.0", "install"},
		{"Lix beta", "nix (Lix, like Nix) 2.90-beta.0", "install"},
		{"Lix shorter label", "nix (Lix) 2.94.0", "install"},
		{"Determinate migration example", "nix (Determinate Nix 3.4.2) 2.28.3", "add"},
		{"Determinate boundary", "nix (Determinate Nix 3.3.0) 2.28.1", "add"},
		{"older Determinate", "nix (Determinate Nix 3.0.0) 2.26.3", "install"},
		{"unknown Determinate version", "nix (Determinate Nix unknown) 2.28.3", ""},
		{"empty", "", ""},
		{"not a version line", "warning: looked for nix (Nix) 2.36.0", ""},
		{"missing minor", "nix (Nix) 2", ""},
		{"unknown implementation", "nix (Other) 2.36.0", ""},
		{"numeric word after a diagnostic", "nix (Nix) unknown; wanted 2.36.0", ""},
		{"malformed version", "nix (Nix) 2.invalid", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, ProfileInstallSubcommand(tt.output))
		})
	}
}

func TestUsesShellSplitSSHOptions(t *testing.T) {
	t.Parallel()

	assert.True(t, ParseNixVersion("nix (Nix) 2.invalid").UsesShellSplitSSHOptions(), "unknown minor")
	assert.False(t, ParseNixVersion("nix (Nix) 2.0").UsesShellSplitSSHOptions(), "explicit zero minor")
	// The raw minor is known even though parseSemver truncates it.
	assert.False(t, ParseNixVersion("nix (Nix) 2.-0").UsesShellSplitSSHOptions(), "signed zero minor")
}

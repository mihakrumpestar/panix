package fleet

import (
	"fmt"
	"testing"

	"github.com/mihakrumpestar/panix/internal/config/tree/flake"
	"github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/pkg/jsonx"
	"github.com/stretchr/testify/require"
)

func TestPolicyOnlyDecodesAtItsOwningScope(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		target any
		policy string
		key    string
	}{
		{"no Nix policy at fleet", &Fleet{}, `{"nix":{"build_env":{"NIX_CONFIG":"unexpected"}}}`, "nix"},
		{"no Nix policy at flake", &flake.Flake{}, `{"nix":{"build_flags":["--fallback"]}}`, "nix"},
		{"no SSH policy at installable", &installable.Installable{}, `{"ssh":{"hostname":"must-not-leak"}}`, "ssh"},
		{"no custom tags at flake", &flake.Flake{}, `{"tags":["must-not-leak"]}`, "tags"},
		{"no destructive bootstrap at fleet", &Fleet{}, `{"bootstrap":{"allow_destructive_actions":true}}`, "bootstrap"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			require.ErrorContains(t, jsonx.Decode([]byte(tt.policy), tt.target), fmt.Sprintf("unknown field %q", tt.key))
		})
	}
}

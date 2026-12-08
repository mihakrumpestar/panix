package flake

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestResolvedURLPreservesExplicitAndIndirectReferences(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name string
		url  string
		want string
	}{
		{name: "default", want: "."},
		{name: "dash path", url: "-target", want: "./-target"},
		{name: "explicit path", url: "./target", want: "./target"},
		{name: "absolute path", url: "/target", want: "/target"},
		{name: "indirect ref", url: "target/stable", want: "target/stable"},
		{name: "explicit URL", url: "github:owner/fixture", want: "github:owner/fixture"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			f := &Flake{URL: tt.url}
			assert.Equal(t, tt.want, f.ResolvedURL())
		})
	}
}

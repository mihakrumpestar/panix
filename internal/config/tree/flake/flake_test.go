package flake

import (
	"testing"

	"github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/pkg/atomic/atomicorderedmap"
	"github.com/stretchr/testify/assert"
)

func TestAllInstallablesPreservesTopologyOrder(t *testing.T) {
	t.Parallel()

	first := atomicorderedmap.DictFromPairs(
		atomicorderedmap.Pair[string, *installable.Installable]{Key: "zulu", Value: &installable.Installable{}},
		atomicorderedmap.Pair[string, *installable.Installable]{Key: "alpha", Value: nil},
	)
	last := atomicorderedmap.DictFromPairs(
		atomicorderedmap.Pair[string, *installable.Installable]{Key: "gamma", Value: &installable.Installable{}},
	)
	target := &Flake{Installables: atomicorderedmap.DictFromPairs(
		atomicorderedmap.Pair[string, *installable.Outputs]{Key: "last-key", Value: first},
		atomicorderedmap.Pair[string, *installable.Outputs]{Key: "nil-key", Value: nil},
		atomicorderedmap.Pair[string, *installable.Outputs]{Key: "empty-key", Value: atomicorderedmap.NewDict[*installable.Installable]()},
		atomicorderedmap.Pair[string, *installable.Outputs]{Key: "first-key", Value: last},
	)}

	var keys []string

	for group, entry := range target.AllInstallables() {
		keys = append(keys, group+"/"+entry.Key)
		if entry.Key == "alpha" {
			assert.Nil(t, entry.Value, "a nil output still has a topology key")
		}
	}

	assert.Equal(t, []string{"last-key/zulu", "last-key/alpha", "first-key/gamma"}, keys)

	var firstKey string

	for group, entry := range target.AllInstallables() {
		firstKey = group + "/" + entry.Key

		break
	}

	assert.Equal(t, "last-key/zulu", firstKey)
}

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

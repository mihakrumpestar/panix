package buffer

import (
	"bytes"
	"encoding/json/v2"
	"testing"

	"github.com/mihakrumpestar/panix/pkg/jsonx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLineBufJSON(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name, line string
		wire       string // Optional exact encoding.
	}{
		{"Plain", "hello world", `"hello world"`},
		{"SSHCommand", "ssh -q -l root -p 10022 -i /home/user/.ssh/id_ed25519 127.0.0.1 echo OK",
			`"ssh -q -l root -p 10022 -i /home/user/.ssh/id_ed25519 127.0.0.1 echo OK"`},
		{"QuotedCommand", `NIX_SSHOPTS='-o StrictHostKeyChecking=no' nix build --store "ssh-ng://host"`,
			`"NIX_SSHOPTS='-o StrictHostKeyChecking=no' nix build --store \"ssh-ng://host\""`},
		{"SSHRoundTrip", "ssh -q -l root -p 10022 some-host echo OK", ""},
		{"SimpleCommand", "simple command", ""},
		{"SSHOptions", "ssh -o StrictHostKeyChecking=no user@host", ""},
		{"NixCopy", `NIX_SSHOPTS='-o IdentitiesOnly=yes' nix copy --to ssh-ng://host`, ""},
		{"NixPath", "path:/home/user/project#nixosConfigurations.test.config.system.build.toplevel", ""},
		{"EmptyLine", "", ""},
		{"SingleByte", "a", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			buf := NewLineBuf()
			buf.Set([]byte(tt.line))

			data, err := json.Marshal(buf)
			require.NoError(t, err)

			if tt.wire != "" {
				require.Equal(t, tt.wire, string(data))
			}

			restored := NewLineBuf()
			require.NoError(t, json.Unmarshal(data, restored))
			assert.Equal(t, tt.line, string(buf.Bytes()), "marshal must preserve the input")
			assert.Equal(t, tt.line, string(restored.Bytes()))
		})
	}
}

func TestLineBufJSONEmpty(t *testing.T) {
	t.Parallel()

	buf := NewLineBuf()
	data, err := json.Marshal(buf)
	require.NoError(t, err)
	require.Equal(t, `""`, string(data))

	buf.Set([]byte("stale"))
	require.NoError(t, json.Unmarshal(data, buf))
	assert.Zero(t, buf.Len())
}

func TestBufferRejectsInvalidJSON(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name, input string
		target      any
	}{
		{"LineBuf/Malformed", `not json`, NewLineBuf()},
		{"LineBuf/Object", `{}`, NewLineBuf()},
		{"LinesBufVer/Malformed", `not json`, NewLinesBufVer()},
		{"LinesBufVer/InvalidUTF8", "[\"\xff\"]", NewLinesBufVer()},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Error(t, json.Unmarshal([]byte(tt.input), tt.target))
		})
	}
}

func TestLineBufEmbeddedJSON(t *testing.T) {
	t.Parallel()

	type payload struct {
		Command *LineBuf `json:"command,omitzero"`
	}

	buf := NewLineBuf()
	buf.Set([]byte("ssh user@host echo OK"))

	data, err := json.Marshal(payload{Command: buf})
	require.NoError(t, err)
	assert.Equal(t, `{"command":"ssh user@host echo OK"}`, string(data)) //nolint:testifylint // Require exact wire bytes, not semantic JSON equality.

	data, err = json.Marshal(payload{})
	require.NoError(t, err)
	assert.Equal(t, `{}`, string(data))
}

func TestCommandBuffersReplaceInvalidUTF8OnWrite(t *testing.T) {
	t.Parallel()

	line := NewLineBuf()
	line.WriteString("a\xffb")

	lines := NewLinesBufVer()
	lines.Write(line.Bytes())

	for _, buf := range []any{line, lines} {
		var data bytes.Buffer

		require.NoError(t, jsonx.Encode(buf, &data))
		assert.Contains(t, data.String(), "a\ufffdb")
	}

	assert.Equal(t, "a\xffb", line.String())
	assert.Equal(t, "a\xffb", lines.String())
}

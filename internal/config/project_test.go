package config

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"testing"

	"github.com/mihakrumpestar/panix/pkg/atomic/atomicorderedmap"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProjectFilePrefersNixOverLegacyDefault(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	path := filepath.Join(root, "panix.nix")
	require.NoError(t, os.WriteFile(path, []byte("{ }"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "panix.yml"), []byte("synthetic: ["), 0o600))

	file, err := projectFile(path)
	require.NoError(t, err)
	want, err := filepath.EvalSymlinks(path)
	require.NoError(t, err)
	assert.Equal(t, want, file)

	_, err = projectFile(filepath.Join(root, "custom.nix"))
	require.ErrorIs(t, err, os.ErrNotExist)
	assert.NotContains(t, err.Error(), "panix.yml")
}

func TestDecodeProjectOrdersNamedCollections(t *testing.T) {
	t.Parallel()

	const wire = `{
		"flags": {"activationMode":{"allTypes":"test","perType":{"packages":"switch","Packages":"test"}}},
		"outputTypes": {"z/type":{"systemLevel":false},"__proto__":{"systemLevel":true}},
		"fleet": {"flakes": {
			"zulu": {"url":"./zulu"},
			"alpha": {"url":"./alpha","installables":{
				"z/type": {},
				"key": null,
				"__proto__": {"z":{},"value":{"buildOn":"z.host","machines":{"z.host":{},"A":{},"a":{}}}}
			}}
		}}
	}`

	project, err := decodeProject("panix.nix", []byte(wire))
	require.NoError(t, err)
	assert.Equal(t, "test", project.Flags.ActivationMode.AllTypes)
	assert.Equal(t, map[string]string{"packages": "switch", "Packages": "test"}, project.Flags.ActivationMode.PerType)
	assertProjectEntryKeys(t, project.Fleet.Flakes, "alpha", "zulu")
	assertProjectEntryKeys(t, project.OutputTypes, "__proto__", "z/type")

	selected, ok := project.Fleet.Flakes.Get("alpha")
	require.True(t, ok)
	assert.Equal(t, "./alpha", selected.URL)
	assertProjectEntryKeys(t, selected.Installables, "__proto__", "key", "z/type")

	empty, ok := selected.Installables.Get("z/type")
	require.True(t, ok)
	assert.NotNil(t, empty)
	assert.Zero(t, empty.Len())

	absent, ok := selected.Installables.Get("key")
	require.True(t, ok)
	assert.Nil(t, absent)

	group, ok := selected.Installables.Get("__proto__")
	require.True(t, ok)
	assertProjectEntryKeys(t, group, "value", "z")

	output, ok := group.Get("value")
	require.True(t, ok)
	assert.Equal(t, "z.host", output.BuildOn)
	assertProjectEntryKeys(t, output.Machines, "A", "a", "z.host")
}

func assertProjectEntryKeys[T any](t *testing.T, entries *atomicorderedmap.Dict[T], want ...string) {
	t.Helper()

	var keys []string
	for name := range entries.All {
		keys = append(keys, name)
	}

	assert.Equal(t, want, keys)
}

func TestDecodeProjectRejectsNestedTypos(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		field string
		wire  string
	}{
		{"project", "Fleet", `{"Fleet":{}}`},
		{"embedded flag", "activationmode", `{"fleet":{},"flags":{"activationmode":{}}}`},
		{"lowercase allTypes", "alltypes", `{"fleet":{},"flags":{"activationMode":{"alltypes":"test"}}}`},
		{"uppercase allTypes", "ALLTYPES", `{"fleet":{},"flags":{"activationMode":{"ALLTYPES":"test"}}}`},
		{"lowercase perType", "pertype", `{"fleet":{},"flags":{"activationMode":{"pertype":{"packages":"test"}}}}`},
		{"typo after allTypes", "alltypes", `{"fleet":{},"flags":{"activationMode":{"allTypes":"test","alltypes":"switch"}}}`},
		{"typo before perType", "pertype", `{"fleet":{},"flags":{"activationMode":{"pertype":{},"perType":{}}}}`},
		{"fleet", "typo", `{"fleet":{"typo":1}}`},
		{"flake", "typo", `{"fleet":{"flakes":{"f":{"typo":1}}}}`},
		{"installable", "typo", `{"fleet":{"flakes":{"f":{"installables":{"key":{"c":{"typo":1}}}}}}}`},
		{"machine", "typo", `{"fleet":{"flakes":{"f":{"installables":{"key":{"c":{"machines":{"m":{"typo":1}}}}}}}}}`},
		{"machine policy", "typo", `{"fleet":{"flakes":{"f":{"installables":{"key":{"c":{"machines":{"m":{"bootstrap":{"typo":1}}}}}}}}}}`},
		{"machine case", "autoROLLBACK", `{"fleet":{"flakes":{"f":{"installables":{"key":{"c":{"machines":{"m":{"autoROLLBACK":true}}}}}}}}}`},
		{"preset", "typo", `{"fleet":{},"outputTypes":{"__proto__":{"typo":1}}}`},
		{"preset case", "systemlevel", `{"fleet":{},"outputTypes":{"__proto__":{"systemlevel":false}}}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := decodeProject("panix.nix", []byte(tt.wire))
			require.ErrorIs(t, err, json.ErrUnknownName)
			assert.Contains(t, err.Error(), tt.field)
			assert.Contains(t, err.Error(), `"panix.nix"`)
		})
	}
}

func TestDecodeProjectRejectsArrayCollections(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		wire string
	}{
		{"flakes", `{"fleet":{"flakes":[{"key":"f","value":{}}]}}`},
		{"groups", `{"fleet":{"flakes":{"f":{"installables":[]}}}}`},
		{"installables", `{"fleet":{"flakes":{"f":{"installables":{"key":[]}}}}}`},
		{"machines", `{"fleet":{"flakes":{"f":{"installables":{"key":{"c":{"machines":[]}}}}}}}`},
		{"output types", `{"fleet":{},"outputTypes":[]}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := decodeProject("panix.nix", []byte(tt.wire))
			require.ErrorContains(t, err, "JSON array")
		})
	}
}

func TestConfigOutputTypesJSON(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		wire string
		want string
	}{
		{name: "absent", wire: `{"fleet":{}}`},
		{name: "null", wire: `{"fleet":{},"outputTypes":null}`},
		{name: "empty", wire: `{"fleet":{},"outputTypes":{}}`, want: `{}`},
		{
			name: "declared",
			wire: `{"fleet":{},"outputTypes":{"value":{"systemLevel":false}}}`,
			want: `{"value":{"systemLevel":false}}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			project, err := decodeProject("panix.nix", []byte(tt.wire))
			require.NoError(t, err)

			conf := Config{Fleet: project.Fleet, OutputTypes: project.OutputTypes}
			encoded, err := json.Marshal(&conf)
			require.NoError(t, err)

			var fields map[string]jsontext.Value

			require.NoError(t, json.Unmarshal(encoded, &fields))
			assert.Equal(t, tt.want, string(fields["outputTypes"]))

			var replay Config

			require.NoError(t, json.Unmarshal(encoded, &replay))
			assert.Equal(t, project.OutputTypes.Records(), replay.OutputTypes.Records())
		})
	}
}

func TestConfigJSONPreservesTopologyPresence(t *testing.T) {
	t.Parallel()

	const wire = `{"fleet":{"flakes":{
		"missing": {},
		"empty": {"installables": {}},
		"null": null,
		"values": {"installables":{
			"empty": {}, "null": null,
			"type": {"missing": {}, "empty": {"machines": {}}, "null": null}
		}}
	}}}`

	var conf Config

	require.NoError(t, json.Unmarshal([]byte(wire), &conf))
	encoded, err := json.Marshal(&conf)
	require.NoError(t, err)

	var replay Config

	require.NoError(t, json.Unmarshal(encoded, &replay))
	require.NotNil(t, replay.Fleet)
	flakes := replay.Fleet.Flakes.Records()
	assert.Contains(t, flakes, "null")
	assert.Nil(t, flakes["null"])
	require.NotNil(t, flakes["missing"])
	assert.Nil(t, flakes["missing"].Installables)
	require.NotNil(t, flakes["empty"])
	assert.NotNil(t, flakes["empty"].Installables)
	assert.Zero(t, flakes["empty"].Installables.Len())

	require.NotNil(t, flakes["values"])
	groups := flakes["values"].Installables.Records()
	assert.Contains(t, groups, "null")
	assert.Nil(t, groups["null"])
	assert.NotNil(t, groups["empty"])
	assert.Zero(t, groups["empty"].Len())

	outputs := groups["type"].Records()
	assert.Contains(t, outputs, "null")
	assert.Nil(t, outputs["null"])
	require.NotNil(t, outputs["missing"])
	assert.Nil(t, outputs["missing"].Machines)
	require.NotNil(t, outputs["empty"])
	assert.NotNil(t, outputs["empty"].Machines)
	assert.Zero(t, outputs["empty"].Machines.Len())
}

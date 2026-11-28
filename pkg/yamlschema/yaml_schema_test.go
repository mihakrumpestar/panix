package yamlschema

import (
	"net/http"
	"net/rpc"
	"reflect"
	"regexp"
	"testing"
	"time"

	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mihakrumpestar/panix/pkg/filemode"
)

type simpleRoot struct {
	Name   string `yaml:"name"`
	Count  int    `yaml:"count"`
	Active bool   `yaml:"active"`
}

type rootWithRequired struct {
	Name  string `yaml:"name,required"`
	Email string `yaml:"email" validate:"required"`
}

type rootWithNested struct {
	Config simpleRoot `yaml:"config"`
	Label  string     `yaml:"label"`
}

type sharedStruct struct {
	ID   string `yaml:"id"`
	Name string `yaml:"name"`
}

type rootWithDuplicate struct {
	First  sharedStruct `yaml:"first"`
	Second sharedStruct `yaml:"second"`
}

type rootWithSlice struct {
	Items []string `yaml:"items"`
}

type rootWithDuration struct {
	Timeout time.Duration `yaml:"timeout"`
}

// namedDuration mirrors a serializable duration wrapper (e.g.
// yamlx.Duration): time.Duration underneath, exposed via Duration().
type namedDuration time.Duration

// Duration returns the value as a time.Duration.
func (d namedDuration) Duration() time.Duration {
	return time.Duration(d)
}

type rootWithNamedDuration struct {
	Interval namedDuration `yaml:"interval"`
}

// rootWithMapOfStructs uses sharedStruct twice: once as a map value and once
// as a plain field, so the map value must count towards the shared definition.
type rootWithMapOfStructs struct {
	Entries map[string]sharedStruct `yaml:"entries"`
	Extra   sharedStruct            `yaml:"extra"`
}

type rootWithPair struct {
	Pair [2]string `yaml:"pair"`
}

// testFileMode mirrors attributes.FileMode: a scalar whose `default` tag is an
// octal mode.
type testFileMode uint32

// IsFileMode satisfies the schema generation marker for octal file modes.
func (testFileMode) IsFileMode() {}

type rootWithFileMode struct {
	Permissions testFileMode `yaml:"permissions" default:"0700"`
}

type rootWithValidate struct {
	Mode    string `yaml:"mode" validate:"oneof=local remote"`
	Level   int    `yaml:"level" validate:"min=1,max=10"`
	Path    string `yaml:"path" validate:"filepath"`
	AbsPath string `yaml:"abs_path" validate:"abspath"`
	URI     string `yaml:"uri" validate:"uri"`
	URL     string `yaml:"url" validate:"url"`
}

type rootWithDesc struct {
	Name    string `yaml:"name" desc:"The name of the resource"`
	Count   int    `yaml:"count" help:"Number of items"`
	Timeout string `yaml:"timeout" desc:"Max wait time" default:"30s"`
	Port    int    `yaml:"port" desc:"Listen port" default:"8080"`
	Debug   bool   `yaml:"debug" desc:"Enable debug mode" default:"false"`
}

// rootWithDefaultKinds mixes scalar fields carrying `default` tags with slices
// carrying bracket lists, and a slice with a malformed tag that must be ignored.
type rootWithDefaultKinds struct {
	Items   []string `yaml:"items" default:"[a, b]"`
	Command []string `yaml:"command" default:"[nix, build]"`
	Broken  []string `yaml:"broken" default:"not-a-list"`
	Name    string   `yaml:"name" default:"panix"`
	Count   int      `yaml:"count" default:"3"`
	Debug   bool     `yaml:"debug" default:"true"`
}

type rootWithOmit struct {
	Name  string `yaml:"name"`
	Value string `yaml:"-"`
}

type innerStruct struct {
	Key string `yaml:"key"`
}

type rootWithPtrAndSlice struct {
	Inner *innerStruct  `yaml:"inner"`
	Items []innerStruct `yaml:"items"`
}

type mapLikeWrapper struct {
	entries map[string]simpleRoot `validate:"dive"` //nolint:unused
}

type rootWithMapLike struct {
	Entries mapLikeWrapper `yaml:"entries"`
}

type rootWithNullableMap struct {
	Entries mapLikeWrapper `yaml:"entries" schema:"nullable_values"`
}

type inlineBase struct {
	BaseField string `yaml:"base_field"`
}

type rootWithInline struct {
	InlineBase inlineBase `yaml:",inline"`
	ExtraField string     `yaml:"extra_field"`
}

type rootWithDependency struct {
	Mode   string `yaml:"mode" validate:"required_with=Config"`
	Config string `yaml:"config"`
}

// transferSourceLike mirrors attributes.TransferSource: either local_path or
// command must be set, declared symmetrically from both fields.
type transferSourceLike struct {
	LocalPath string `yaml:"local_path" validate:"required_without=Command,omitempty"`
	Command   string `yaml:"command" validate:"required_without=LocalPath"`
}

type rootWithTransferSource struct {
	Source transferSourceLike `yaml:"source"`
}

type rootWithRequiredWithout struct {
	LocalPath string `yaml:"local_path" validate:"required_without=Command,omitempty"`
	Command   string `yaml:"command" validate:"required_without=LocalPath"`
}

type innerWithDependency struct {
	Mode   string `yaml:"mode" validate:"required_with=Config"`
	Config string `yaml:"config"`
}

type rootWithNestedDependency struct {
	Inner innerWithDependency `yaml:"inner"`
}

// mustGetTypeDef extracts a *TypeDefinition from a property map.
// Fatals if the key is missing or the value is not *TypeDefinition.
func mustGetTypeDef(t *testing.T, props map[string]any, key string) *TypeDefinition {
	t.Helper()

	raw, ok := props[key]
	require.Truef(t, ok, "missing property %q", key)

	td, ok := raw.(*TypeDefinition)
	require.Truef(t, ok, "property %q is not *TypeDefinition", key)

	return td
}

func generate(t *testing.T, rootType reflect.Type) *Schema {
	t.Helper()

	gen := NewSchema(SchemaConfig{RootType: rootType})

	schema, err := gen.Generate()
	require.NoError(t, err)

	return schema
}

func TestNewSchema_SimpleStruct(t *testing.T) {
	t.Parallel()

	schema := generate(t, reflect.TypeFor[simpleRoot]())

	assert.Equal(t, "object", schema.Type, "Type mismatch")
	assert.Equal(t, "http://json-schema.org/draft-07/schema#", schema.Schema, "Schema mismatch")

	nameDef := mustGetTypeDef(t, schema.Properties, "name")
	assert.Equal(t, "string", nameDef.Type, "name type mismatch")

	countDef := mustGetTypeDef(t, schema.Properties, "count")
	assert.Equal(t, "integer", countDef.Type, "count type mismatch")

	activeDef := mustGetTypeDef(t, schema.Properties, "active")
	assert.Equal(t, "boolean", activeDef.Type, "active type mismatch")
}

func TestNewSchema_MetaData(t *testing.T) {
	t.Parallel()

	gen := NewSchema(SchemaConfig{
		RootType: reflect.TypeFor[simpleRoot](),
		SchemaID: "https://example.com/simple",
		Title:    "Simple",
		Version:  "1.0",
	})

	schema, err := gen.Generate()
	require.NoError(t, err)

	assert.Equal(t, "https://example.com/simple", schema.ID, "ID mismatch")
	assert.Equal(t, "Simple", schema.Title, "Title mismatch")
	assert.Equal(t, "1.0", schema.Version, "Version mismatch")
}

func TestNewSchema_RequiredFields(t *testing.T) {
	t.Parallel()

	schema := generate(t, reflect.TypeFor[rootWithRequired]())

	require.Len(t, schema.Required, 2)

	requiredMap := make(map[string]bool)
	for _, field := range schema.Required {
		requiredMap[field] = true
	}

	assert.True(t, requiredMap["name"], "'name' should be required")
	assert.True(t, requiredMap["email"], "'email' should be required")
}

func TestNewSchema_NestedStruct(t *testing.T) {
	t.Parallel()

	schema := generate(t, reflect.TypeFor[rootWithNested]())

	configDef := mustGetTypeDef(t, schema.Properties, "config")
	assert.Equal(t, "object", configDef.Type, "config type mismatch")
	assert.Len(t, configDef.Properties, 3)
}

func TestNewSchema_DuplicateStructUsesRef(t *testing.T) {
	t.Parallel()

	schema := generate(t, reflect.TypeFor[rootWithDuplicate]())

	firstDef := mustGetTypeDef(t, schema.Properties, "first")
	assert.Equal(t, "#/definitions/sharedStruct", firstDef.Ref, "first.Ref mismatch")

	secondDef := mustGetTypeDef(t, schema.Properties, "second")
	assert.Equal(t, "#/definitions/sharedStruct", secondDef.Ref, "second.Ref mismatch")

	require.Len(t, schema.Definitions, 1)
	assert.Contains(t, schema.Definitions, "sharedStruct", "missing 'sharedStruct' definition")
}

func TestNewSchema_SliceField(t *testing.T) {
	t.Parallel()

	schema := generate(t, reflect.TypeFor[rootWithSlice]())

	itemsDef := mustGetTypeDef(t, schema.Properties, "items")
	assert.Equal(t, "array", itemsDef.Type, "items type mismatch")

	itemsItem, ok := itemsDef.Items.(*TypeDefinition)
	require.True(t, ok, "items.Items is not TypeDefinition")

	assert.Equal(t, "string", itemsItem.Type, "items.Items type mismatch")
}

func TestNewSchema_TimeDuration(t *testing.T) {
	t.Parallel()

	schema := generate(t, reflect.TypeFor[rootWithDuration]())

	timeoutDef := mustGetTypeDef(t, schema.Properties, "timeout")
	assert.Equal(t, "string", timeoutDef.Type, "timeout type mismatch")
	assert.NotEmpty(t, timeoutDef.Description, "timeout description should not be empty")
}

// Named duration wrappers (e.g. yamlx.Duration) render like
// time.Duration: a duration string, keeping the duration shape uniform across
// generated schemas.
func TestNewSchema_NamedDurationWrapper(t *testing.T) {
	t.Parallel()

	schema := generate(t, reflect.TypeFor[rootWithNamedDuration]())

	intervalDef := mustGetTypeDef(t, schema.Properties, "interval")
	assert.Equal(t, "string", intervalDef.Type, "interval type mismatch")
	assert.NotEmpty(t, intervalDef.Description, "interval description should not be empty")
}

// Struct types reached only through map values count towards shared
// definitions: the map value becomes a $ref like any repeated struct field.
func TestNewSchema_MapValueStructUsesDefinition(t *testing.T) {
	t.Parallel()

	schema := generate(t, reflect.TypeFor[rootWithMapOfStructs]())

	entriesDef := mustGetTypeDef(t, schema.Properties, "entries")
	assert.Equal(t, "object", entriesDef.Type, "entries type mismatch")

	require.NotNil(t, entriesDef.AdditionalProperties, "entries should declare additionalProperties")

	valuesDef, ok := entriesDef.AdditionalProperties.Value.(*TypeDefinition)
	require.True(t, ok, "entries values are not TypeDefinition")
	assert.Equal(t, "#/definitions/sharedStruct", valuesDef.Ref, "entries values should reference the shared definition")

	extraDef := mustGetTypeDef(t, schema.Properties, "extra")
	assert.Equal(t, "#/definitions/sharedStruct", extraDef.Ref, "extra should reference the shared definition")

	require.Contains(t, schema.Definitions, "sharedStruct")
}

// Fixed size arrays ([2]string pairs) carry their exact length as
// minItems/maxItems.
func TestNewSchema_FixedSizeArray(t *testing.T) {
	t.Parallel()

	schema := generate(t, reflect.TypeFor[rootWithPair]())

	pairDef := mustGetTypeDef(t, schema.Properties, "pair")
	assert.Equal(t, "array", pairDef.Type, "pair type mismatch")

	pairItem, ok := pairDef.Items.(*TypeDefinition)
	require.True(t, ok, "pair.Items is not TypeDefinition")
	assert.Equal(t, "string", pairItem.Type, "pair.Items type mismatch")

	require.NotNil(t, pairDef.MinItems, "pair should declare minItems")
	require.NotNil(t, pairDef.MaxItems, "pair should declare maxItems")
	assert.Equal(t, 2, *pairDef.MinItems, "pair minItems mismatch")
	assert.Equal(t, 2, *pairDef.MaxItems, "pair maxItems mismatch")
}

func TestNewSchema_ValidateOneOf(t *testing.T) {
	t.Parallel()

	schema := generate(t, reflect.TypeFor[rootWithValidate]())

	modeDef := mustGetTypeDef(t, schema.Properties, "mode")
	require.Len(t, modeDef.Enum, 2)
	assert.Equal(t, "local", modeDef.Enum[0], "mode enum[0] mismatch")
	assert.Equal(t, "remote", modeDef.Enum[1], "mode enum[1] mismatch")
}

func TestNewSchema_ValidateFormatConstraints(t *testing.T) {
	t.Parallel()

	schema := generate(t, reflect.TypeFor[rootWithValidate]())

	pathDef := mustGetTypeDef(t, schema.Properties, "path")
	assert.Equal(t, "file-path", pathDef.Format, "path format mismatch")

	absPathDef := mustGetTypeDef(t, schema.Properties, "abs_path")
	assert.Equal(t, "uri-reference", absPathDef.Format, "abs_path format mismatch")
	assert.Equal(t, "^/.*", absPathDef.Pattern, "abs_path pattern mismatch")

	uriDef := mustGetTypeDef(t, schema.Properties, "uri")
	assert.Equal(t, "uri", uriDef.Format, "uri format mismatch")

	urlDef := mustGetTypeDef(t, schema.Properties, "url")
	assert.Equal(t, "uri", urlDef.Format, "url format mismatch")
}

func TestNewSchema_DescTag(t *testing.T) {
	t.Parallel()

	schema := generate(t, reflect.TypeFor[rootWithDesc]())

	nameDef := mustGetTypeDef(t, schema.Properties, "name")
	assert.Equal(t, "The name of the resource", nameDef.Description, "name description mismatch")
}

func TestNewSchema_HelpTag(t *testing.T) {
	t.Parallel()

	schema := generate(t, reflect.TypeFor[rootWithDesc]())

	countDef := mustGetTypeDef(t, schema.Properties, "count")
	assert.Equal(t, "Number of items", countDef.Description, "count description mismatch")
}

func TestNewSchema_DefaultTag(t *testing.T) {
	t.Parallel()

	schema := generate(t, reflect.TypeFor[rootWithDesc]())

	timeoutDef := mustGetTypeDef(t, schema.Properties, "timeout")
	assert.Equal(t, "30s", timeoutDef.Default, "timeout default mismatch")

	portDef := mustGetTypeDef(t, schema.Properties, "port")
	assert.Equal(t, 8080, portDef.Default, "port default mismatch")
	assert.Equal(t, "Listen port (default: 8080)", portDef.Description, "port description mismatch")

	debugDef := mustGetTypeDef(t, schema.Properties, "debug")
	assert.Equal(t, false, debugDef.Default, "debug default mismatch")
}

// TestNewSchema_DefaultTagKinds pins how `default` and `default` tags become
// schema defaults: a bracket list becomes an array of items, a malformed list
// yields no default instead of leaking the raw tag text, and scalar tags keep
// producing their typed default. Slice defaults are not appended to the
// description, because the emitted array already carries them.
func TestNewSchema_DefaultTagKinds(t *testing.T) {
	t.Parallel()

	schema := generate(t, reflect.TypeFor[rootWithDefaultKinds]())

	tests := []struct {
		field   string
		wantDef any // nil: the `default` key must be absent from the emitted schema
	}{
		{"items", []string{"a", "b"}},
		{"command", []string{"nix", "build"}},
		{"broken", nil},
		{"name", "panix"},
		{"count", 3},
		{"debug", true},
	}

	for _, tt := range tests {
		t.Run(tt.field, func(t *testing.T) {
			t.Parallel()

			fieldDef := mustGetTypeDef(t, schema.Properties, tt.field)

			if tt.wantDef == nil {
				assert.Nil(t, fieldDef.Default, "%s: an unusable tag must not produce a schema default", tt.field)

				out, err := yaml.Marshal(fieldDef)
				require.NoError(t, err)
				assert.NotContains(t, string(out), "default", "%s: emitted schema must omit the default key", tt.field)

				return
			}

			assert.Equal(t, tt.wantDef, fieldDef.Default, "%s default mismatch", tt.field)
		})
	}
}

func TestNewSchema_YamlDashOmitsField(t *testing.T) {
	t.Parallel()

	schema := generate(t, reflect.TypeFor[rootWithOmit]())

	require.Len(t, schema.Properties, 1)
	assert.Contains(t, schema.Properties, "name", "missing 'name' property")
	assert.NotContains(t, schema.Properties, "value", "'value' should be omitted with yaml:\"-\"")
}

func TestNewSchema_PtrAndSlice(t *testing.T) {
	t.Parallel()

	schema := generate(t, reflect.TypeFor[rootWithPtrAndSlice]())

	// innerStruct appears twice (via ptr + slice) so it becomes a $ref
	innerDef := mustGetTypeDef(t, schema.Properties, "inner")
	assert.Equal(t, "#/definitions/innerStruct", innerDef.Ref, "inner.Ref mismatch")

	itemsDef := mustGetTypeDef(t, schema.Properties, "items")
	assert.Equal(t, "array", itemsDef.Type, "items type mismatch")

	itemsItem, ok := itemsDef.Items.(*TypeDefinition)
	require.True(t, ok, "items.Items is not TypeDefinition")

	assert.Equal(t, "#/definitions/innerStruct", itemsItem.Ref, "items.Items.Ref mismatch")
}

func TestNewSchema_MapLikeWrapper(t *testing.T) {
	t.Parallel()

	schema := generate(t, reflect.TypeFor[rootWithMapLike]())

	entriesDef := mustGetTypeDef(t, schema.Properties, "entries")
	assert.Equal(t, "object", entriesDef.Type, "entries type mismatch")
	require.NotNil(t, entriesDef.AdditionalProperties, "entries should have additionalProperties")
}

func TestNewSchema_NullableMapValues(t *testing.T) {
	t.Parallel()

	schema := generate(t, reflect.TypeFor[rootWithNullableMap]())

	entriesDef := mustGetTypeDef(t, schema.Properties, "entries")
	require.NotNil(t, entriesDef.AdditionalProperties, "entries should have additionalProperties")

	addProps, ok := entriesDef.AdditionalProperties.Value.(map[string]any)
	require.True(t, ok, "additionalProperties.Value is not a map for nullable_values")

	anyOf, ok := addProps["anyOf"].([]any)
	require.True(t, ok, "missing anyOf in additionalProperties")

	assert.Len(t, anyOf, 2)
}

func TestNewSchema_InlineFields(t *testing.T) {
	t.Parallel()

	schema := generate(t, reflect.TypeFor[rootWithInline]())

	assert.Contains(t, schema.Properties, "base_field", "inline 'base_field' should be promoted to root")
	assert.Contains(t, schema.Properties, "extra_field", "missing 'extra_field' property")
}

func TestNewSchema_DependencyCollection(t *testing.T) {
	t.Parallel()

	schema := generate(t, reflect.TypeFor[rootWithDependency]())

	modeDef := mustGetTypeDef(t, schema.Properties, "mode")
	assert.Equal(t, "string", modeDef.Type, "mode type mismatch")

	configDef := mustGetTypeDef(t, schema.Properties, "config")
	assert.Equal(t, "string", configDef.Type, "config type mismatch")
}

// TestNewSchema_RequiredWithoutAnyOf pins the required_without translation on a
// nested object mirroring attributes.TransferSource: the symmetric pair
// deduplicates to a single anyOf with two required variants, and neither field
// stays in the object's required list.
func TestNewSchema_RequiredWithoutAnyOf(t *testing.T) {
	t.Parallel()

	schema := generate(t, reflect.TypeFor[rootWithTransferSource]())

	sourceDef := mustGetTypeDef(t, schema.Properties, "source")

	require.Len(t, sourceDef.AnyOf, 2, "symmetric declarations must deduplicate to one anyOf")
	assert.Equal(t, requiredList{"command"}, sourceDef.AnyOf[0].Required)
	assert.Equal(t, requiredList{"local_path"}, sourceDef.AnyOf[1].Required)
	assert.Empty(t, sourceDef.AllOf, "a single anyOf group needs no allOf wrapper")
	assert.NotContains(t, sourceDef.Required, "local_path")
	assert.NotContains(t, sourceDef.Required, "command")

	// The schema output carries the object-level anyOf key.
	out, err := yaml.Marshal(sourceDef)
	require.NoError(t, err)
	assert.Contains(t, string(out), "anyOf:")
	assert.Contains(t, string(out), "required:")
}

// TestNewSchema_RequiredWithoutAtRoot covers the root-object path: a pair
// declared at the root lands in the top-level anyOf.
func TestNewSchema_RequiredWithoutAtRoot(t *testing.T) {
	t.Parallel()

	schema := generate(t, reflect.TypeFor[rootWithRequiredWithout]())

	require.Len(t, schema.AnyOf, 2)
	assert.Equal(t, requiredList{"command"}, schema.AnyOf[0].Required)
	assert.Equal(t, requiredList{"local_path"}, schema.AnyOf[1].Required)
}

// TestNewSchema_RequiredWithDependenciesPreserved guards that translating
// required_without does not disturb the existing dependencies output produced
// by required_with.
func TestNewSchema_RequiredWithDependenciesPreserved(t *testing.T) {
	t.Parallel()

	schema := generate(t, reflect.TypeFor[rootWithNestedDependency]())

	innerDef := mustGetTypeDef(t, schema.Properties, "inner")

	require.Contains(t, innerDef.Dependencies, "config")
	assert.Equal(t, dependencyList{"mode"}, innerDef.Dependencies["config"])
	assert.Empty(t, innerDef.AnyOf, "required_with must not produce anyOf")
}

func TestNewSchema_AdditionalPropertiesTrue(t *testing.T) {
	t.Parallel()

	schema := generate(t, reflect.TypeFor[simpleRoot]())

	assert.Equal(t, true, schema.AdditionalProperties, "root AdditionalProperties mismatch")
}

func TestNewSchema_NestedAdditionalPropertiesFalse(t *testing.T) {
	t.Parallel()

	schema := generate(t, reflect.TypeFor[rootWithNested]())

	configDef := mustGetTypeDef(t, schema.Properties, "config")
	require.NotNil(t, configDef.AdditionalProperties, "nested object should have additionalProperties")
	assert.Equal(t, false, configDef.AdditionalProperties.Value, "nested AdditionalProperties mismatch")
}

func TestNewSchema_NoDefinitionsForSingleUse(t *testing.T) {
	t.Parallel()

	schema := generate(t, reflect.TypeFor[rootWithNested]())

	assert.Empty(t, schema.Definitions, "no reused types expected")
}

func TestNewSchema_EmptyConfig(t *testing.T) {
	t.Parallel()

	schema := generate(t, reflect.TypeFor[simpleRoot]())

	assert.Empty(t, schema.ID, "ID should be empty")
	assert.Empty(t, schema.Title, "Title should be empty")
	assert.Empty(t, schema.Description, "Description should be empty")
}

func TestFalseAdditionalProperties(t *testing.T) {
	t.Parallel()

	wrapper := FalseAdditionalProperties()
	assert.Equal(t, false, wrapper.Value, "Value mismatch")
}

func TestRequiredList_MarshalYAML(t *testing.T) {
	t.Parallel()

	empty := requiredList{}

	result, err := empty.MarshalYAML()
	require.NoError(t, err)

	list, ok := result.([]string)
	require.True(t, ok, "result is not []string")

	assert.Empty(t, list)

	nonEmpty := requiredList{"a", "b"}

	result, err = nonEmpty.MarshalYAML()
	require.NoError(t, err)

	list, ok = result.([]string)
	require.True(t, ok, "result is not []string")

	assert.Len(t, list, 2)
}

func TestDependencyList_MarshalYAML(t *testing.T) {
	t.Parallel()

	empty := dependencyList{}

	result, err := empty.MarshalYAML()
	require.NoError(t, err)

	list, ok := result.([]string)
	require.True(t, ok, "result is not []string")

	assert.Empty(t, list)
}

func TestDependenciesMap_MarshalYAML(t *testing.T) {
	t.Parallel()

	empty := dependenciesMap{}

	result, err := empty.MarshalYAML()
	require.NoError(t, err)

	depMap, ok := result.(map[string]dependencyList)
	require.True(t, ok, "result is not map[string]dependencyList")

	assert.Empty(t, depMap)
}

func TestAdditionalPropertiesWrapper_MarshalYAML(t *testing.T) {
	t.Parallel()

	wrapper := &additionalPropertiesWrapper{Value: "test"}

	result, err := wrapper.MarshalYAML()
	require.NoError(t, err)

	assert.Equal(t, "test", result, "result mismatch")
}

func TestFindMapValueType_NonStruct(t *testing.T) {
	t.Parallel()

	result := findMapValueType(reflect.TypeFor[string]())
	assert.Nil(t, result, "expected nil for non-struct type")
}

func TestFindMapValueType_StructWithVisibleFields(t *testing.T) {
	t.Parallel()

	result := findMapValueType(reflect.TypeFor[simpleRoot]())
	assert.Nil(t, result, "expected nil for struct with YAML-visible fields")
}

func TestFindMapValueType_MapLikeWrapper(t *testing.T) {
	t.Parallel()

	result := findMapValueType(reflect.TypeFor[mapLikeWrapper]())
	require.NotNil(t, result, "expected non-nil for map-like wrapper")

	assert.Equal(t, reflect.TypeFor[simpleRoot](), result, "value type mismatch")
}

func TestFindMapValueType_PtrToMapLike(t *testing.T) {
	t.Parallel()

	result := findMapValueType(reflect.TypeFor[*mapLikeWrapper]())
	require.NotNil(t, result, "expected non-nil for ptr to map-like wrapper")

	assert.Equal(t, reflect.TypeFor[simpleRoot](), result, "value type mismatch")
}

func TestHasYAMLVisibleFields_True(t *testing.T) {
	t.Parallel()

	result := hasYAMLVisibleFields(reflect.TypeFor[simpleRoot]())
	assert.True(t, result, "expected true for struct with exported fields")
}

func TestHasYAMLVisibleFields_False(t *testing.T) {
	t.Parallel()

	result := hasYAMLVisibleFields(reflect.TypeFor[mapLikeWrapper]())
	assert.False(t, result, "expected false for struct with only unexported/yaml:- fields")
}

func TestYamlFieldName_WithTag(t *testing.T) {
	t.Parallel()

	field, _ := reflect.TypeFor[simpleRoot]().FieldByName("Name")

	result := yamlFieldName(field, field.Tag.Get("yaml"))
	assert.Equal(t, "name", result, "yamlFieldName mismatch")
}

func TestYamlFieldName_WithoutTag(t *testing.T) {
	t.Parallel()

	type noTag struct {
		MyField string
	}

	field, _ := reflect.TypeFor[noTag]().FieldByName("MyField")

	result := yamlFieldName(field, "")
	assert.Equal(t, "myfield", result, "yamlFieldName mismatch")
}

func TestIsFieldRequired_YamlTag(t *testing.T) {
	t.Parallel()

	type reqYaml struct {
		Name string `yaml:"name,required"`
	}

	field, _ := reflect.TypeFor[reqYaml]().FieldByName("Name")
	assert.True(t, isFieldRequired(field, field.Tag.Get("yaml")), "expected field to be required via yaml tag")
}

func TestIsFieldRequired_ValidateTag(t *testing.T) {
	t.Parallel()

	type reqValidate struct {
		Name string `yaml:"name" validate:"required"`
	}

	field, _ := reflect.TypeFor[reqValidate]().FieldByName("Name")
	assert.True(t, isFieldRequired(field, field.Tag.Get("yaml")), "expected field to be required via validate tag")
}

func TestIsFieldRequired_NotRequired(t *testing.T) {
	t.Parallel()

	field, _ := reflect.TypeFor[simpleRoot]().FieldByName("Name")
	assert.False(t, isFieldRequired(field, field.Tag.Get("yaml")), "expected field to not be required")
}

func TestParseDefaultValue_Bool(t *testing.T) {
	t.Parallel()

	result, ok := parseDefaultValue("true", reflect.TypeFor[bool]())
	assert.True(t, ok)
	assert.Equal(t, true, result)

	result, ok = parseDefaultValue("false", reflect.TypeFor[bool]())
	assert.True(t, ok)
	assert.Equal(t, false, result)
}

func TestParseDefaultValue_Int(t *testing.T) {
	t.Parallel()

	result, ok := parseDefaultValue("42", reflect.TypeFor[int]())
	assert.True(t, ok)
	assert.Equal(t, 42, result)
}

func TestParseDefaultValue_FileMode(t *testing.T) {
	t.Parallel()

	pattern := regexp.MustCompile(filemode.Pattern)

	for _, val := range []string{"0700", "0600", "0755", "1777", "7777"} {
		result, ok := parseDefaultValue(val, reflect.TypeFor[testFileMode]())
		require.True(t, ok, "file mode default %q should parse", val)

		formatted, ok := result.(string)
		require.True(t, ok, "file mode default %q must render as a string", val)
		assert.Equal(t, val, formatted, "file mode default %q must stay in canonical form", val)
		assert.True(t, pattern.MatchString(formatted),
			"canonical default %q must satisfy the schema pattern", formatted)
	}
}

func TestNewSchema_FileModeIsFourDigitString(t *testing.T) {
	t.Parallel()

	schema := generate(t, reflect.TypeFor[rootWithFileMode]())

	permissionsDef := mustGetTypeDef(t, schema.Properties, "permissions")
	assert.Equal(t, "string", permissionsDef.Type)
	assert.Empty(t, permissionsDef.AnyOf)
	assert.Equal(t, filemode.Pattern, permissionsDef.Pattern)

	pattern, err := regexp.Compile(permissionsDef.Pattern)
	require.NoError(t, err)

	for _, mode := range []string{"0700", "0600", "0755", "1777", "7777"} {
		assert.True(t, pattern.MatchString(mode), "canonical mode %q must be accepted", mode)
	}

	for _, mode := range []string{"600", "0o600", "0O600", "0000", "409", "999", "10000", ""} {
		assert.False(t, pattern.MatchString(mode), "non-canonical mode %q must be rejected", mode)
	}
}

func TestNewSchema_FileModeDefaultIsOctalString(t *testing.T) {
	t.Parallel()

	schema := generate(t, reflect.TypeFor[rootWithFileMode]())

	permissionsDef := mustGetTypeDef(t, schema.Properties, "permissions")
	assert.Equal(t, "0700", permissionsDef.Default, "schema default must be the four-digit octal string 0700")
}

func TestParseDefaultValue_String(t *testing.T) {
	t.Parallel()

	result, ok := parseDefaultValue("hello", reflect.TypeFor[string]())
	assert.True(t, ok)
	assert.Equal(t, "hello", result)
}

func TestParseDefaultValue_Duration(t *testing.T) {
	t.Parallel()

	for _, typ := range []reflect.Type{reflect.TypeFor[time.Duration](), reflect.TypeFor[*time.Duration]()} {
		result, ok := parseDefaultValue("30s", typ)
		assert.True(t, ok)
		assert.Equal(t, "30s", result)
	}
}

// TestParseDefaultValue_Slice pins that a bracket list becomes a list of items,
// while the kinds that cannot render a default report ok=false and yield none
// (e.g. maps).
func TestParseDefaultValue_Slice(t *testing.T) {
	t.Parallel()

	result, ok := parseDefaultValue("[a, b]", reflect.TypeFor[[]string]())
	assert.True(t, ok)
	assert.Equal(t, []string{"a", "b"}, result)

	result, ok = parseDefaultValue("[]", reflect.TypeFor[[]string]())
	assert.True(t, ok)
	assert.Equal(t, []string{}, result)

	result, ok = parseDefaultValue("not-a-list", reflect.TypeFor[[]string]())
	assert.False(t, ok, "an unusable tag must yield no default")
	assert.Nil(t, result)
}

func TestParseDefaultValue_NonScalar(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		typ  reflect.Type
	}{
		{"map", reflect.TypeFor[map[string]string]()},
		{"struct", reflect.TypeFor[simpleRoot]()},
		{"ptr", reflect.TypeFor[*string]()},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			result, ok := parseDefaultValue("[a,b]", tt.typ)
			assert.False(t, ok, "expected no default for %s kind", tt.typ.Kind())
			assert.Nil(t, result, "expected nil default for %s kind", tt.typ.Kind())
		})
	}
}

func TestResolveYAMLFieldName_WithTag(t *testing.T) {
	t.Parallel()

	result := resolveYAMLFieldName(reflect.TypeFor[simpleRoot](), "Name")
	assert.Equal(t, "name", result)
}

func TestResolveYAMLFieldName_WithoutTag(t *testing.T) {
	t.Parallel()

	type noTag struct {
		MyField string
	}

	result := resolveYAMLFieldName(reflect.TypeFor[noTag](), "MyField")
	assert.Equal(t, "myfield", result)
}

func TestNewSchema_ProcessStruct_NonStructError(t *testing.T) {
	t.Parallel()

	gen := NewSchema(SchemaConfig{
		RootType: reflect.TypeFor[string](),
	})

	_, err := gen.Generate()
	require.Error(t, err)
}

// Distinct types sharing a Go type name (e.g. nix.NixConfig and
// attributes.NixConfig in the real config tree) must get unique,
// package-qualified definition names: without that, the second type silently
// reuses the first type's definition.
func TestDisambiguateDefNames(t *testing.T) {
	t.Parallel()

	// http.Client and rpc.Client are distinct types both named "Client".
	httpClient := reflect.TypeFor[http.Client]()
	rpcClient := reflect.TypeFor[rpc.Client]()

	defTypes := map[reflect.Type]string{
		httpClient: "Client",
		rpcClient:  "Client",
	}

	disambiguateDefNames(defTypes)

	assert.Equal(t, "http_Client", defTypes[httpClient])
	assert.Equal(t, "rpc_Client", defTypes[rpcClient])
}

// Unique definition names stay bare.
func TestDisambiguateDefNames_UniqueNameStaysBare(t *testing.T) {
	t.Parallel()

	typ := reflect.TypeFor[sharedStruct]()
	defTypes := map[reflect.Type]string{typ: "sharedStruct"}

	disambiguateDefNames(defTypes)

	assert.Equal(t, "sharedStruct", defTypes[typ])
}

// A `dive,required` tag constrains the elements of a slice, not the field: the
// field stays optional in the schema, while a plain `required` (before any
// dive) still marks it required. Regression: dive,required once marked the
// whole field required, so an optional command prefix was rejected.
func TestSchema_DiveRequiredDoesNotMarkFieldRequired(t *testing.T) {
	t.Parallel()

	type diveRequiredStruct struct {
		Elements []string `yaml:"elements" validate:"dive,required"`
		Whole    []string `yaml:"whole" validate:"required"`
	}

	schema, err := NewSchema(SchemaConfig{RootType: reflect.TypeFor[diveRequiredStruct]()}).Generate()
	require.NoError(t, err)

	assert.NotContains(t, schema.Required, "elements",
		"dive,required constrains elements, so the field itself stays optional")
	assert.Contains(t, schema.Required, "whole")
}

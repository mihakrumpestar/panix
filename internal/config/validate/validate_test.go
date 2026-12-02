package validate

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/go-playground/validator/v10"
	"github.com/mihakrumpestar/panix/internal/config/attributes"
	"github.com/mihakrumpestar/panix/internal/config/flags"
	"github.com/mihakrumpestar/panix/internal/config/logs"
	"github.com/mihakrumpestar/panix/internal/config/nix"
	"github.com/mihakrumpestar/panix/internal/config/tree/flake"
	"github.com/mihakrumpestar/panix/internal/config/tree/fleet"
	installablepkg "github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/mihakrumpestar/panix/pkg/atomic/atomicorderedmap"
	"github.com/mihakrumpestar/panix/pkg/nixver"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// transferSourceValidator mirrors the validator the loader builds: registered
// path validators plus required-struct semantics.
func transferSourceValidator() *validator.Validate {
	validate := validator.New(validator.WithRequiredStructEnabled())
	registerPathValidators(validate)

	return validate
}

// transferSourceRoot wraps a TransferSource so ValidateStructTags, the entry
// point LoadConfig uses, can validate it exactly like the loader does.
type transferSourceRoot struct {
	Source attributes.TransferSource
}

// TestTransferSourceLocalPathDirectoryRegression guards that an existing
// directory local_path passes ValidateStructTags, the entry point the loader
// uses: rsync and the docs support directory sources, so no path validator may
// reject directories here again.
func TestTransferSourceLocalPathDirectoryRegression(t *testing.T) {
	t.Parallel()

	secretDir := t.TempDir()

	root := transferSourceRoot{
		Source: attributes.TransferSource{LocalPath: secretDir, RemotePath: "/etc/secrets"},
	}

	err := ValidateStructTags(&root, &fleet.Fleet{}, nil, flags.ValidateFlags{}, 0)
	require.NoError(t, err, "an existing directory local_path must pass validation")
}

// TestTransferSourceRequiredWithout covers the local_path/command pair: either
// source alone passes, both together pass, and neither produces a readable
// "one of" error instead of the raw validator tag.
func TestTransferSourceRequiredWithout(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	existingFile := filepath.Join(tmpDir, "secret.key")
	require.NoError(t, os.WriteFile(existingFile, []byte("secret"), 0600))

	validate := transferSourceValidator()

	tests := []struct {
		name    string
		source  attributes.TransferSource
		wantErr bool
	}{
		{
			name:   "command only passes",
			source: attributes.TransferSource{Command: "echo secret", RemotePath: "/etc/secret"},
		},
		{
			name:   "local path only passes",
			source: attributes.TransferSource{LocalPath: existingFile, RemotePath: "/etc/secret"},
		},
		{
			name: "both set passes",
			source: attributes.TransferSource{
				LocalPath:  existingFile,
				Command:    "cat $PANIX_SECRET_LOCAL_PATH",
				RemotePath: "/etc/secret",
			},
		},
		{
			name:    "neither set fails",
			source:  attributes.TransferSource{RemotePath: "/etc/secret"},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := validate.Struct(tt.source)
			if !tt.wantErr {
				assert.NoError(t, err)

				return
			}

			require.Error(t, err)

			msg := humanizeValidationErrors(err)
			assert.Contains(t, msg, "one of command or local_path is required")
			assert.NotContains(t, msg, "failed validation")
		})
	}
}

// The url_or_file validator must surface the actionable house message, not
// the generic "failed validation 'url_or_file'".
func TestHumanizeTagMessage_URLorFile(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		url     string
		wantErr bool
	}{
		{"http url passes", "https://host/installer", false},
		{"local path passes", "./installers/nix-installer", false},
		{"unsupported scheme fails with actionable message", "ftp://host/installer", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			validate := validator.New()
			registerPathValidators(validate)

			err := validate.Struct(attributes.NixConfig{URL: tt.url})

			if !tt.wantErr {
				assert.NoError(t, err)

				return
			}

			require.Error(t, err)

			msg := humanizeValidationErrors(err)
			assert.Contains(t, msg, "must be an https URL or a local path")
			assert.NotContains(t, msg, "failed validation")
		})
	}
}

// buildFleetWithTypes builds a minimal Fleet containing one flake with one
// installable per given output type.
func buildFleetWithTypes(t *testing.T, types ...string) *fleet.Fleet {
	t.Helper()

	flakesMap := atomicorderedmap.New[string, *flake.Flake]()

	flakeObj := &flake.Flake{URL: "github:test/test"}
	flakeObj.Logs = logs.New()
	flakeObj.Installables = atomicorderedmap.New[string, *atomicorderedmap.AtomicOrderedMap[string, *installablepkg.Installable]]()

	for _, typ := range types {
		inst := &installablepkg.Installable{}
		inst.Logs = logs.New()
		// Machines is required by struct tags but validateOutputTypes doesn't
		// access it; Init doesn't either. Leave it nil for this minimal build.

		attrMap := atomicorderedmap.New[string, *installablepkg.Installable]()
		attrMap.Set("cfg0", inst)
		flakeObj.Installables.Set(typ, attrMap)
	}

	flakesMap.Set("flake0", flakeObj)

	return &fleet.Fleet{Flakes: flakesMap}
}

// buildDeclaredPresets builds a CustomOutputTypes ordered map with a single
// declared custom type, mirroring how the output_types section decodes.
func buildDeclaredPresets(typ string, preset installablepkg.Preset) installablepkg.CustomOutputTypes {
	declared := atomicorderedmap.New[string, installablepkg.Preset]()
	declared.Set(typ, preset)

	return declared
}

// TestValidateOutputTypes_AllKnownTypesPass verifies that all 7 known output
// types pass validation without error. This is a pure-function test — no nix
// invocations.
func TestValidateOutputTypes_AllKnownTypesPass(t *testing.T) {
	t.Parallel()

	knownTypes := []string{
		"nixosConfigurations",
		"darwinConfigurations",
		"systemConfigs",
		"homeConfigurations",
		"nixOnDroidConfigurations",
		"packages",
		"maidConfigurations",
	}

	// One flake with all 7 types.
	f := buildFleetWithTypes(t, knownTypes...)

	err := validateOutputTypes(f, nil)
	assert.NoError(t, err, "all 7 known output types should pass validation")
}

// TestValidateOutputTypes_UnknownTypeRejected verifies that an unknown output
// type is rejected with an error mentioning the type and listing known types.
func TestValidateOutputTypes_UnknownTypeRejected(t *testing.T) {
	t.Parallel()

	f := buildFleetWithTypes(t, "unknownConfigurations")

	err := validateOutputTypes(f, nil)
	require.Error(t, err, "unknown output type should be rejected")

	msg := err.Error()
	assert.Contains(t, msg, "unknown output type 'unknownConfigurations'",
		"error should name the unknown type")
	// The error should also list the known types so users can fix it.
	assert.Contains(t, msg, "nixosConfigurations",
		"error should list known types")
	// And point users at declaring custom types under output_types.
	assert.Contains(t, msg, "output_types",
		"error should mention custom types can be declared under output_types")
}

// TestValidateOutputTypes_MixedKnownAndUnknown verifies that when known and
// unknown types coexist, validation fails (one bad type fails the whole fleet).
func TestValidateOutputTypes_MixedKnownAndUnknown(t *testing.T) {
	t.Parallel()

	f := buildFleetWithTypes(t, "nixosConfigurations", "bogusType", "packages")

	err := validateOutputTypes(f, nil)
	require.Error(t, err, "presence of an unknown type should fail validation")
	assert.Contains(t, err.Error(), "bogusType")
}

// TestValidateOutputTypes_EmptyFleet verifies that a fleet with no flakes
// passes validation (vacuously true — nothing to check).
func TestValidateOutputTypes_EmptyFleet(t *testing.T) {
	t.Parallel()

	f := &fleet.Fleet{
		Flakes: atomicorderedmap.New[string, *flake.Flake](),
	}

	err := validateOutputTypes(f, nil)
	assert.NoError(t, err, "empty fleet should pass validation")
}

// TestValidateOutputTypes_NilInstallableSkipped verifies that a nil installable
// pointer is skipped gracefully rather than panicking. The validation loop
// guards against nil installables (see flake.go:191-194).
func TestValidateOutputTypes_NilInstallableSkipped(t *testing.T) {
	t.Parallel()

	flakesMap := atomicorderedmap.New[string, *flake.Flake]()
	flakeObj := &flake.Flake{URL: "github:test/test"}
	flakeObj.Logs = logs.New()
	flakeObj.Installables = atomicorderedmap.New[string, *atomicorderedmap.AtomicOrderedMap[string, *installablepkg.Installable]]()

	// A known type with a nil installable pointer — must not panic.
	attrMap := atomicorderedmap.New[string, *installablepkg.Installable]()
	attrMap.Set("cfg0", nil)
	flakeObj.Installables.Set("nixosConfigurations", attrMap)
	flakesMap.Set("flake0", flakeObj)

	f := &fleet.Fleet{Flakes: flakesMap}

	assert.NotPanics(t, func() {
		_ = validateOutputTypes(f, nil)
	}, "nil installable should be skipped, not panic")
}

// TestValidateOutputTypes_NilAttrMapSkipped verifies that a nil attribute map
// (the second-level map) is skipped gracefully.
func TestValidateOutputTypes_NilAttrMapSkipped(t *testing.T) {
	t.Parallel()

	flakesMap := atomicorderedmap.New[string, *flake.Flake]()
	flakeObj := &flake.Flake{URL: "github:test/test"}
	flakeObj.Logs = logs.New()
	flakeObj.Installables = atomicorderedmap.New[string, *atomicorderedmap.AtomicOrderedMap[string, *installablepkg.Installable]]()

	// Set a type key with a nil attr map.
	flakeObj.Installables.Set("nixosConfigurations", nil)
	flakesMap.Set("flake0", flakeObj)

	f := &fleet.Fleet{Flakes: flakesMap}

	assert.NotPanics(t, func() {
		err := validateOutputTypes(f, nil)
		assert.NoError(t, err, "nil attr map should be skipped, not error")
	}, "nil attr map should be skipped, not panic")
}

// TestValidateOutputTypes_ErrorListsAllKnownTypes verifies that the error
// message for an unknown type includes every known type name, so the user
// knows what's valid.
func TestValidateOutputTypes_ErrorListsAllKnownTypes(t *testing.T) {
	t.Parallel()

	f := buildFleetWithTypes(t, "nope")

	err := validateOutputTypes(f, nil)
	require.Error(t, err)

	msg := err.Error()
	for _, known := range installablepkg.KnownOutputTypes() {
		assert.Contains(t, msg, known.String(),
			"error message should list known type %s, got: %s", known, msg)
	}
}

// TestValidateOutputTypes_DeclaredCustomTypePasses verifies that an output
// type declared under output_types passes validation even though it is not a
// built-in type.
func TestValidateOutputTypes_DeclaredCustomTypePasses(t *testing.T) {
	t.Parallel()

	declared := buildDeclaredPresets("colmenaConfigurations", installablepkg.Preset{
		IsSystemLevel: new(true),
	})

	f := buildFleetWithTypes(t, "colmenaConfigurations")

	err := validateOutputTypes(f, declared)
	assert.NoError(t, err, "declared custom output type should pass validation")
}

// TestValidateOutputTypes_CustomTypeMissingSystemLevel verifies that a custom
// output type declaration without system_level is rejected.
func TestValidateOutputTypes_CustomTypeMissingSystemLevel(t *testing.T) {
	t.Parallel()

	declared := buildDeclaredPresets("colmenaConfigurations", installablepkg.Preset{})

	f := buildFleetWithTypes(t, "colmenaConfigurations")

	err := validateOutputTypes(f, declared)
	require.Error(t, err, "custom type without system_level should be rejected")

	msg := err.Error()
	assert.Contains(t, msg, "colmenaConfigurations", "error should name the offending type")
	assert.Contains(t, msg, "system_level", "error should say system_level is required")
}

// TestValidateOutputTypes_CustomTypeCollidesWithBuiltin verifies that a custom
// type declaration whose name shadows a built-in type is rejected. Both the
// common case (nixosConfigurations) and the less obvious one (maidConfigurations,
// where a user might declare their own nix-maid type) are covered.
func TestValidateOutputTypes_CustomTypeCollidesWithBuiltin(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name string
		typ  string
	}{
		{"nixosConfigurations collides with a built-in", "nixosConfigurations"},
		{"maidConfigurations collides with a built-in", "maidConfigurations"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			declared := buildDeclaredPresets(testCase.typ, installablepkg.Preset{
				IsSystemLevel: new(true),
			})

			f := buildFleetWithTypes(t, testCase.typ)

			err := validateOutputTypes(f, declared)
			require.Error(t, err, "custom type colliding with a built-in should be rejected")

			msg := err.Error()
			assert.Contains(t, msg, testCase.typ, "error should name the colliding type")
			assert.Contains(t, msg, "collides", "error should say the type collides with a built-in")
		})
	}
}

// TestValidateOutputTypes_DeclaredCustomTypeUnknownTypeError verifies that an
// undeclared type still errors when other custom types are declared (the
// declared set does not silently accept arbitrary type keys).
func TestValidateOutputTypes_DeclaredCustomTypeUnknownTypeError(t *testing.T) {
	t.Parallel()

	declared := buildDeclaredPresets("colmenaConfigurations", installablepkg.Preset{
		IsSystemLevel: new(true),
	})

	f := buildFleetWithTypes(t, "colmenaConfigurations", "notDeclaredType")

	err := validateOutputTypes(f, declared)
	require.Error(t, err, "undeclared unknown type should still be rejected")
	assert.Contains(t, err.Error(), "notDeclaredType")
}

// TestValidateOutputTypes_SupportedModesRequireDefaultMode verifies that a
// custom output type declaring activation_supported_modes must also declare
// activation_default_mode (the default mode drives rollback activation for the
// type), while declaring either field on its own is allowed.
func TestValidateOutputTypes_SupportedModesRequireDefaultMode(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name          string
		preset        installablepkg.Preset
		wantErr       bool
		wantErrSubstr string
	}{
		{
			name: "supported modes without default mode rejected",
			preset: installablepkg.Preset{
				IsSystemLevel:   new(true),
				ActivationModes: []string{"switch", "boot"},
			},
			wantErr:       true,
			wantErrSubstr: "declares activation_supported_modes but not activation_default_mode",
		},
		{
			name: "supported modes with default mode accepted",
			preset: installablepkg.Preset{
				IsSystemLevel:         new(true),
				ActivationModes:       []string{"switch", "boot"},
				ActivationDefaultMode: "switch",
			},
			wantErr: false,
		},
		{
			name: "default mode without supported modes accepted",
			preset: installablepkg.Preset{
				IsSystemLevel:         new(true),
				ActivationDefaultMode: "switch",
			},
			wantErr: false,
		},
		{
			name: "neither field declared accepted",
			preset: installablepkg.Preset{
				IsSystemLevel: new(true),
			},
			wantErr: false,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			runSupportedModesRequireDefaultModeCase(t, testCase.preset, testCase.wantErr, testCase.wantErrSubstr)
		})
	}
}

// runSupportedModesRequireDefaultModeCase asserts the outcome of validating a
// declared "colmenaConfigurations" preset against the rule that supported
// activation modes require a declared default mode.
func runSupportedModesRequireDefaultModeCase(t *testing.T, preset installablepkg.Preset, wantErr bool, wantErrSubstr string) {
	t.Helper()

	declared := buildDeclaredPresets("colmenaConfigurations", preset)

	f := buildFleetWithTypes(t, "colmenaConfigurations")

	err := validateOutputTypes(f, declared)
	if wantErr {
		require.Error(t, err, "custom type with supported modes but no default mode should be rejected")

		msg := err.Error()
		assert.Contains(t, msg, "colmenaConfigurations", "error should name the offending type")
		assert.Contains(t, msg, wantErrSubstr, "error should explain the missing activation_default_mode")
		assert.Contains(t, msg, "set activation_default_mode to one of the supported modes",
			"error should tell the user how to fix it")
	} else {
		assert.NoError(t, err, "custom type declaration should pass validation")
	}
}

// TestValidateOutputTypes_DefaultModeMustBeSupported verifies that a custom
// output type whose activation_default_mode is not one of the declared
// activation_supported_modes is rejected, while a default that is a member of
// the supported modes passes.
func TestValidateOutputTypes_DefaultModeMustBeSupported(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name          string
		preset        installablepkg.Preset
		wantErr       bool
		wantErrSubstr string
	}{
		{
			name: "default mode not in supported modes rejected",
			preset: installablepkg.Preset{
				IsSystemLevel:         new(true),
				ActivationModes:       []string{"switch", "boot"},
				ActivationDefaultMode: "test",
			},
			wantErr:       true,
			wantErrSubstr: "activation_default_mode 'test' is not in activation_supported_modes",
		},
		{
			name: "default mode in supported modes accepted",
			preset: installablepkg.Preset{
				IsSystemLevel:         new(true),
				ActivationModes:       []string{"switch", "boot"},
				ActivationDefaultMode: "boot",
			},
			wantErr: false,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			runDefaultModeMustBeSupportedCase(t, testCase.preset, testCase.wantErr, testCase.wantErrSubstr)
		})
	}
}

// runDefaultModeMustBeSupportedCase asserts the outcome of validating a
// declared "colmenaConfigurations" preset against the rule that the default
// activation mode must be one of the supported modes.
func runDefaultModeMustBeSupportedCase(t *testing.T, preset installablepkg.Preset, wantErr bool, wantErrSubstr string) {
	t.Helper()

	declared := buildDeclaredPresets("colmenaConfigurations", preset)

	f := buildFleetWithTypes(t, "colmenaConfigurations")

	err := validateOutputTypes(f, declared)
	if wantErr {
		require.Error(t, err, "default mode outside supported modes should be rejected")

		msg := err.Error()
		assert.Contains(t, msg, "colmenaConfigurations", "error should name the offending type")
		assert.Contains(t, msg, wantErrSubstr, "error should name the offending default mode")
	} else {
		assert.NoError(t, err, "custom type declaration should pass validation")
	}
}

// TestValidateOutputTypes_SetProfileRequiresProfilePath verifies that a custom
// output type declaring set_profile: true without a profile_path is rejected,
// while set_profile: true with a profile_path (and set_profile unset/absent)
// passes.
func TestValidateOutputTypes_SetProfileRequiresProfilePath(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name          string
		preset        installablepkg.Preset
		wantErr       bool
		wantErrSubstr string
	}{
		{
			name: "set_profile true without profile_path rejected",
			preset: installablepkg.Preset{
				IsSystemLevel: new(true),
				SetProfile:    new(true),
			},
			wantErr:       true,
			wantErrSubstr: "declares set_profile: true but has no profile_path",
		},
		{
			name: "set_profile true with profile_path accepted",
			preset: installablepkg.Preset{
				IsSystemLevel: new(true),
				SetProfile:    new(true),
				ProfilePath:   "/nix/var/nix/profiles/system",
			},
			wantErr: false,
		},
		{
			name: "set_profile false without profile_path accepted",
			preset: installablepkg.Preset{
				IsSystemLevel: new(true),
				SetProfile:    new(false),
			},
			wantErr: false,
		},
		{
			name: "set_profile unset without profile_path accepted",
			preset: installablepkg.Preset{
				IsSystemLevel: new(true),
			},
			wantErr: false,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			runSetProfileRequiresProfilePathCase(t, testCase.preset, testCase.wantErr, testCase.wantErrSubstr)
		})
	}
}

// runSetProfileRequiresProfilePathCase asserts the outcome of validating a
// declared "colmenaConfigurations" preset against the rule that
// set_profile: true requires a profile_path.
func runSetProfileRequiresProfilePathCase(t *testing.T, preset installablepkg.Preset, wantErr bool, wantErrSubstr string) {
	t.Helper()

	declared := buildDeclaredPresets("colmenaConfigurations", preset)

	f := buildFleetWithTypes(t, "colmenaConfigurations")

	err := validateOutputTypes(f, declared)
	if wantErr {
		require.Error(t, err, "set_profile: true without profile_path should be rejected")

		msg := err.Error()
		assert.Contains(t, msg, "colmenaConfigurations", "error should name the offending type")
		assert.Contains(t, msg, wantErrSubstr, "error should explain the missing profile_path")
	} else {
		assert.NoError(t, err, "custom type declaration should pass validation")
	}
}

// TestValidateOutputTypes_BootstrapModeRules verifies the bootstrap_mode
// declaration rules: the mode must name a BootstrapMode constant (or be
// empty), 'nixos' mirrors the built-in invariant (system_level: true plus the
// NixOS system toplevel build path), and 'nix-install' has no extra
// requirements.
//
//nolint:funlen
func TestValidateOutputTypes_BootstrapModeRules(t *testing.T) {
	t.Parallel()

	toplevelPath := "requires build_path '" + installablepkg.NixOSSystemBuildPath + "'"

	testCases := []struct {
		name          string
		preset        installablepkg.Preset
		wantErr       bool
		wantErrSubstr string
	}{
		{
			name: "nixos with system_level and toplevel build_path accepted",
			preset: installablepkg.Preset{
				IsSystemLevel: new(true),
				Bootstrap:     installablepkg.BootstrapNixOS,
				BuildPath:     installablepkg.NixOSSystemBuildPath,
			},
			wantErr: false,
		},
		{
			name: "nix-install with empty build_path accepted",
			preset: installablepkg.Preset{
				IsSystemLevel: new(false),
				Bootstrap:     installablepkg.BootstrapNixInstall,
			},
			wantErr: false,
		},
		{
			name: "nix-install with arbitrary build_path accepted",
			preset: installablepkg.Preset{
				IsSystemLevel: new(true),
				Bootstrap:     installablepkg.BootstrapNixInstall,
				BuildPath:     "some.subpath",
			},
			wantErr: false,
		},
		{
			name: "invalid bootstrap_mode value rejected",
			preset: installablepkg.Preset{
				IsSystemLevel: new(true),
				Bootstrap:     installablepkg.BootstrapMode("bogus"),
			},
			wantErr:       true,
			wantErrSubstr: "bootstrap_mode 'bogus' is not a valid bootstrap mode",
		},
		{
			name: "nixos without system_level rejected",
			preset: installablepkg.Preset{
				Bootstrap: installablepkg.BootstrapNixOS,
				BuildPath: installablepkg.NixOSSystemBuildPath,
			},
			wantErr:       true,
			wantErrSubstr: "bootstrap_mode 'nixos' requires system_level: true",
		},
		{
			name: "nixos with wrong build_path rejected",
			preset: installablepkg.Preset{
				IsSystemLevel: new(true),
				Bootstrap:     installablepkg.BootstrapNixOS,
				BuildPath:     "activationPackage",
			},
			wantErr:       true,
			wantErrSubstr: toplevelPath,
		},
		{
			name: "nixos with missing build_path rejected",
			preset: installablepkg.Preset{
				IsSystemLevel: new(true),
				Bootstrap:     installablepkg.BootstrapNixOS,
			},
			wantErr:       true,
			wantErrSubstr: toplevelPath,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			runBootstrapModeRulesCase(t, testCase.preset, testCase.wantErr, testCase.wantErrSubstr)
		})
	}
}

// runBootstrapModeRulesCase asserts the outcome of validating a declared
// "colmenaConfigurations" preset against the bootstrap_mode declaration
// rules.
func runBootstrapModeRulesCase(t *testing.T, preset installablepkg.Preset, wantErr bool, wantErrSubstr string) {
	t.Helper()

	declared := buildDeclaredPresets("colmenaConfigurations", preset)

	f := buildFleetWithTypes(t, "colmenaConfigurations")

	err := validateOutputTypes(f, declared)
	if wantErr {
		require.Error(t, err, "invalid bootstrap_mode declaration should be rejected")

		msg := err.Error()
		assert.Contains(t, msg, "colmenaConfigurations", "error should name the offending type")
		assert.Contains(t, msg, wantErrSubstr, "error should explain the violated bootstrap_mode rule")
	} else {
		assert.NoError(t, err, "custom type declaration should pass validation")
	}
}

type buildOnValidationCase struct {
	name               string
	buildOn            string
	builderHostname    string
	localPeer          bool
	localBootstrapPeer bool
	disabled           bool
	tag                string
	wantError          string
}

func TestValidateBuildOnAfterFiltering(t *testing.T) {
	t.Parallel()

	const (
		builder     = "z-builder"
		remoteHost  = "10.0.0.2"
		localHost   = "local-test"
		absentError = "must name a machine in this installable after filtering"
	)

	tests := []buildOnValidationCase{
		{name: "omitted permits local peer", builderHostname: remoteHost, localPeer: true},
		{name: "exact remote name with remote peer", buildOn: builder, builderHostname: remoteHost},
		{name: "missing named machine", buildOn: "missing", builderHostname: remoteHost, localPeer: true, wantError: absentError},
		{name: "SSH hostname is not a machine key", buildOn: remoteHost, builderHostname: remoteHost, wantError: absentError},
		{name: "disabled builder", buildOn: builder, builderHostname: remoteHost, disabled: true, wantError: absentError},
		{name: "filtered builder", buildOn: builder, builderHostname: remoteHost, tag: "app", wantError: absentError},
		{name: "local builder", buildOn: builder, builderHostname: localHost, wantError: "requires a non-local SSH connection"},
		{
			name: "remote build rejects local peer", buildOn: builder, builderHostname: remoteHost, localPeer: true,
			wantError: `cannot deploy to local peer "app"; omit build_on or split`,
		},
		{name: "filtered local peer is ignored", buildOn: builder, builderHostname: remoteHost, localPeer: true, tag: builder},
		{
			name: "remote build rejects local bootstrap SSH", buildOn: builder, builderHostname: remoteHost, localBootstrapPeer: true,
			wantError: `cannot deploy to local peer "app" via bootstrap.ssh; omit build_on or split`,
		},
		{name: "filtered local bootstrap peer is ignored", buildOn: builder, builderHostname: remoteHost, localBootstrapPeer: true, tag: builder},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			runBuildOnValidationCase(t, tt, builder, localHost)
		})
	}
}

func runBuildOnValidationCase(t *testing.T, tt buildOnValidationCase, builder, localHost string) {
	t.Helper()

	fleetConfig, out := newMachineValidationFleet(t)
	out.BuildOn = tt.buildOn

	peerHostname := "10.0.0.1"
	if tt.localPeer {
		peerHostname = localHost
	}

	peer := addValidationMachine(out, "app", peerHostname, false)
	if tt.localBootstrapPeer {
		peer.Bootstrap.SSH.Hostname = localHost
	}

	addValidationMachine(out, builder, tt.builderHostname, tt.disabled)

	err := validateFilteredBuilderFleet(t, fleetConfig, localHost, tt.tag)

	if tt.wantError == "" {
		require.NoError(t, err)

		return
	}

	require.ErrorContains(t, err, tt.wantError)
	assert.ErrorContains(t, err, `flake0/nixosConfigurations/cfg0: build_on "`+tt.buildOn+`"`)
}

func validateFilteredBuilderFleet(t *testing.T, fleetConfig *fleet.Fleet, localHost, tag string) error {
	t.Helper()

	var opts flags.Flags

	if tag != "" {
		opts.Tags = []string{tag}
	}

	require.NoError(t, fleetConfig.Filter(opts))

	for _, leaf := range fleetConfig.AllMachines() {
		require.NoError(t, leaf.Machine.InitSSH(localHost, nixver.Info{}))
	}

	conf := &struct{ Fleet *fleet.Fleet }{Fleet: fleetConfig}

	return ValidateStructTags(conf, fleetConfig, nil, flags.ValidateFlags{}, 0)
}

func TestValidateMachineSafetyThroughFleet(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		bootstrap attributes.Bootstrap
		secrets   []attributes.TransferSource
		wantError string
	}{
		{
			name:      "force bootstrap without consent",
			bootstrap: attributes.Bootstrap{ForceBootstrap: true},
			wantError: "allow_destructive_actions",
		},
		{
			name:      "force kexec without force bootstrap",
			bootstrap: attributes.Bootstrap{ForceBootstrapKexec: true, AllowDestructiveActions: true},
			wantError: "force_bootstrap",
		},
		{
			name:      "explicit consent",
			bootstrap: attributes.Bootstrap{ForceBootstrap: true, AllowDestructiveActions: true},
		},
		{
			name:      "secret with no source",
			secrets:   []attributes.TransferSource{{RemotePath: "/etc/key"}},
			wantError: "one of command or local_path is required",
		},
		{
			name:      "relative secret destination",
			secrets:   []attributes.TransferSource{{Command: "generate-key", RemotePath: "etc/key"}},
			wantError: "must be an absolute path",
		},
		{
			name:      "invalid file mode bits",
			secrets:   []attributes.TransferSource{{Command: "generate-key", RemotePath: "/etc/key", Permissions: 0o10000}},
			wantError: "permissions",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			fleetConfig, out := newMachineValidationFleet(t)
			out.Machines.Set("app", &machine.Machine{Bootstrap: tt.bootstrap, Secrets: tt.secrets})

			conf := &struct{ Fleet *fleet.Fleet }{Fleet: fleetConfig}
			err := ValidateStructTags(conf, fleetConfig, nil, flags.ValidateFlags{}, 0)

			if tt.wantError == "" {
				require.NoError(t, err)

				return
			}

			require.ErrorContains(t, err, tt.wantError)
		})
	}
}

func newMachineValidationFleet(t *testing.T) (*fleet.Fleet, *installablepkg.Installable) {
	t.Helper()

	fleetConfig := buildFleetWithTypes(t, "nixosConfigurations")
	flakeV, _ := fleetConfig.Flakes.Get("flake0")
	flakeV.Init("flake0", nil)

	group, _ := flakeV.Installables.Get("nixosConfigurations")
	out, _ := group.Get("cfg0")
	out.Init("nixosConfigurations", "cfg0", &flakeV.Attributes, nil)
	out.Machines = atomicorderedmap.New[string, *machine.Machine]()

	return fleetConfig, out
}

func addValidationMachine(out *installablepkg.Installable, name, hostname string, disabled bool) *machine.Machine {
	mach := &machine.Machine{Disabled: disabled}
	mach.SSH.Hostname = hostname
	mach.Init(name, &out.Attributes)
	out.Machines.Set(name, mach)

	return mach
}

// snapshotDirFixture mirrors the loader: flags.Snapshot is embedded, so its
// tags run as they do for a full config.
type snapshotDirFixture struct {
	flags.Snapshot
}

// TestSnapshotDirValidation covers snapshot.dir's dir_shape contract: a
// purely theoretical path check, so missing dirs and existing files pass
// (snapshot.Write creates the dir, issue #30) while malformed paths fail.
func TestSnapshotDirValidation(t *testing.T) {
	t.Parallel()

	base := t.TempDir()
	existingDir := filepath.Join(base, "exists")
	require.NoError(t, os.MkdirAll(existingDir, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(base, "file.txt"), nil, 0o600))

	tests := []struct {
		name    string
		dir     string
		wantErr bool
	}{
		{"missing dir passes", filepath.Join(base, "missing", ".panix"), false},
		{"existing dir passes", existingDir, false},
		{"existing file passes, write fails later", filepath.Join(base, "file.txt"), false},
		{"empty passes via omitempty", "", false},
		{"nul byte fails", "bad\x00dir", true},
		{"whitespace fails", " ", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := ValidateStructTags(&snapshotDirFixture{Snapshot: flags.Snapshot{Dir: tt.dir}}, &fleet.Fleet{}, nil, flags.ValidateFlags{}, 0)
			if tt.wantErr {
				require.ErrorContains(t, err, "must be a directory path")

				return
			}

			require.NoError(t, err)
		})
	}
}

// TestHumanizeTagMessage_URIorDir covers the readable message for the built-in
// 'uri|dir' OR-tag (flake url): a local path that is not an existing directory
// must render as an actionable message, not the raw-tag fallback.
type dirHumanizeFixture struct {
	URL string `validate:"omitempty,uri|dir"`
}

func TestHumanizeTagMessage_URIorDir(t *testing.T) {
	t.Parallel()

	validate := validator.New()
	registerPathValidators(validate)

	err := validate.Struct(dirHumanizeFixture{URL: "./does-not-exist"})
	require.Error(t, err, "a non-existent local flake path must fail the built-in dir check")

	var validationErrors validator.ValidationErrors
	require.ErrorAs(t, err, &validationErrors)
	require.NotEmpty(t, validationErrors)

	assert.Contains(t, humanizeTagMessage(validationErrors[0]), "must be a valid URL or an existing local directory, got: ./does-not-exist")
}

// A command prefix must name an executable. Validation rejects an empty element
// (which would reach exec as an empty argv entry) and an explicitly empty prefix,
// which would leave no command at all; an unset prefix takes the built-in default.
func TestValidateStructTags_CommandPrefixRejectsEmptyElement(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		nix     nix.NixConfig
		wantErr bool
	}{
		{
			name: "unset prefix is fine",
			nix:  nix.NixConfig{},
		},
		{
			name:    "explicitly empty prefix rejected",
			nix:     nix.NixConfig{BuildCommand: []string{}},
			wantErr: true,
		},
		{
			name:    "empty executable rejected",
			nix:     nix.NixConfig{BuildCommand: []string{""}},
			wantErr: true,
		},
		{
			name:    "empty trailing element rejected",
			nix:     nix.NixConfig{CopyCommand: []string{"nix", ""}},
			wantErr: true,
		},
		{
			name: "well-formed prefix is fine",
			nix:  nix.NixConfig{BuildCommand: []string{"nom", "build"}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			conf := &struct {
				Nix nix.NixConfig
			}{Nix: tt.nix}

			validate := validator.New()
			registerPathValidators(validate)

			err := validate.Struct(conf)
			if tt.wantErr {
				require.Error(t, err)

				return
			}

			require.NoError(t, err)
		})
	}
}

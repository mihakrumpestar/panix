package validate

import (
	"testing"

	"github.com/mihakrumpestar/panix/internal/config/logs"
	"github.com/mihakrumpestar/panix/internal/config/tree"
	"github.com/mihakrumpestar/panix/internal/config/tree/flake"
	"github.com/mihakrumpestar/panix/internal/config/tree/fleet"
	installablepkg "github.com/mihakrumpestar/panix/internal/config/tree/installable"
	"github.com/mihakrumpestar/panix/internal/config/tree/machine"
	"github.com/mihakrumpestar/panix/pkg/atomic/atomicorderedmap"
	"github.com/mihakrumpestar/panix/pkg/nixver"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// buildFleetWithTypes builds a minimal Fleet containing one flake with one
// installable per given output type.
func buildFleetWithTypes(t *testing.T, types ...string) *fleet.Fleet {
	t.Helper()

	flakeObj := &flake.Flake{URL: "github:test/test"}
	flakeObj.Logs = logs.New()

	for _, typ := range types {
		inst := &installablepkg.Installable{Logs: logs.New()}
		group := tree.Entries[*installablepkg.Installable]{{Key: "cfg0", Value: inst}}
		flakeObj.Installables = append(flakeObj.Installables, tree.Entry[tree.Entries[*installablepkg.Installable]]{Key: typ, Value: group})
	}

	return &fleet.Fleet{Flakes: tree.Entries[*flake.Flake]{{Key: "flake0", Value: flakeObj}}}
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
		Flakes: tree.Entries[*flake.Flake]{},
	}

	err := validateOutputTypes(f, nil)
	assert.NoError(t, err, "empty fleet should pass validation")
}

// TestValidateOutputTypes_NilInstallableSkipped verifies that a nil installable
// pointer is skipped gracefully rather than panicking.
func TestValidateOutputTypes_NilInstallableSkipped(t *testing.T) {
	t.Parallel()

	flakeObj := &flake.Flake{URL: "github:test/test"}
	flakeObj.Logs = logs.New()

	flakeObj.Installables = tree.Entries[tree.Entries[*installablepkg.Installable]]{
		{Key: "nixosConfigurations", Value: tree.Entries[*installablepkg.Installable]{{Key: "cfg0", Value: nil}}},
	}

	f := &fleet.Fleet{Flakes: tree.Entries[*flake.Flake]{{Key: "flake0", Value: flakeObj}}}

	assert.NotPanics(t, func() {
		_ = validateOutputTypes(f, nil)
	}, "nil installable should be skipped, not panic")
}

func TestValidateOutputTypes_NilGroupSkipped(t *testing.T) {
	t.Parallel()

	flakeObj := &flake.Flake{URL: "github:test/test"}
	flakeObj.Logs = logs.New()
	flakeObj.Installables = tree.Entries[tree.Entries[*installablepkg.Installable]]{{Key: "nixosConfigurations", Value: nil}}

	f := &fleet.Fleet{Flakes: tree.Entries[*flake.Flake]{{Key: "flake0", Value: flakeObj}}}

	assert.NotPanics(t, func() {
		err := validateOutputTypes(f, nil)
		assert.NoError(t, err, "nil group should be skipped, not error")
	}, "nil group should be skipped, not panic")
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
	name                  string
	buildOn               string
	builderHostname       string
	peerHostname          string
	peerBootstrapHostname string
	wantError             string
}

func TestDeploymentBuildOnInSelectedFleet(t *testing.T) {
	t.Parallel()

	const (
		builder     = "z-builder"
		remoteHost  = "10.0.0.2"
		peerHost    = "10.0.0.1"
		localHost   = "local-test"
		absentError = "must name a machine in this installable after filtering"
	)

	tests := []buildOnValidationCase{
		{name: "omitted permits local peer", builderHostname: remoteHost, peerHostname: localHost},
		{name: "exact remote name with remote peer", buildOn: builder, builderHostname: remoteHost, peerHostname: peerHost},
		{name: "selected builder alone", buildOn: builder, builderHostname: remoteHost},
		{name: "builder absent from selection", buildOn: builder, peerHostname: peerHost, wantError: absentError},
		{name: "SSH hostname is not a machine key", buildOn: remoteHost, builderHostname: remoteHost, wantError: absentError},
		{name: "local builder", buildOn: builder, builderHostname: localHost, wantError: "requires a non-local SSH connection"},
		{
			name: "remote build rejects local peer", buildOn: builder, builderHostname: remoteHost, peerHostname: localHost,
			wantError: `cannot deploy to local peer "app"; omit build_on or split`,
		},
		{
			name: "remote build rejects local bootstrap SSH", buildOn: builder, builderHostname: remoteHost,
			peerHostname: peerHost, peerBootstrapHostname: localHost,
			wantError: `cannot deploy to local peer "app" via bootstrap.ssh; omit build_on or split`,
		},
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

	if tt.peerHostname != "" {
		peer := addValidationMachine(out, "app", tt.peerHostname)
		peer.Bootstrap.SSH.Hostname = tt.peerBootstrapHostname
	}

	if tt.builderHostname != "" {
		addValidationMachine(out, builder, tt.builderHostname)
	}

	for leaf := range fleetConfig.AllMachines() {
		require.NoError(t, leaf.Machine.InitSSH(localHost, nixver.Info{}))
	}

	err := Deployment(fleetConfig, nil, newValidationFlags())
	if tt.wantError == "" {
		require.NoError(t, err)

		return
	}

	require.ErrorContains(t, err, tt.wantError)
	assert.ErrorContains(t, err, `flake0/nixosConfigurations/cfg0: build_on "`+tt.buildOn+`"`)
}

func newMachineValidationFleet(t *testing.T) (*fleet.Fleet, *installablepkg.Installable) {
	t.Helper()

	fleetConfig := buildFleetWithTypes(t, "nixosConfigurations")
	flakeV, _ := fleetConfig.Flakes.Get("flake0")
	flakeV.Init("flake0", nil)

	group, _ := flakeV.Installables.Get("nixosConfigurations")
	out, _ := group.Get("cfg0")
	out.Init("nixosConfigurations", "cfg0", &flakeV.Attributes, nil)

	return fleetConfig, out
}

func addValidationMachine(out *installablepkg.Installable, name, hostname string) *machine.Machine {
	mach := &machine.Machine{}
	mach.SSH.Hostname = hostname
	mach.Init(name, &out.Attributes)
	out.Machines = append(out.Machines, tree.Entry[*machine.Machine]{Key: name, Value: mach})

	return mach
}

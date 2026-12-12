package validate

import (
	"testing"

	"github.com/mihakrumpestar/panix/internal/config/logs"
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

	if len(types) > 0 {
		flakeObj.Installables = atomicorderedmap.NewDict[*installablepkg.Outputs]()
	}

	for _, typ := range types {
		inst := &installablepkg.Installable{Logs: logs.New()}
		group := atomicorderedmap.DictFromPairs(atomicorderedmap.Pair[string, *installablepkg.Installable]{Key: "cfg0", Value: inst})
		flakeObj.Installables.Set(typ, group)
	}

	return &fleet.Fleet{Flakes: atomicorderedmap.DictFromPairs(
		atomicorderedmap.Pair[string, *flake.Flake]{Key: "flake0", Value: flakeObj},
	)}
}

// buildDeclaredPresets builds a collection with one declared custom type.
func buildDeclaredPresets(typ string, preset installablepkg.Preset) installablepkg.CustomOutputTypes {
	return atomicorderedmap.DictFromPairs(atomicorderedmap.Pair[string, installablepkg.Preset]{Key: typ, Value: preset})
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
	// And point users at declaring custom types under outputTypes.
	assert.Contains(t, msg, "outputTypes",
		"error should mention custom types can be declared under outputTypes")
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
		Flakes: atomicorderedmap.NewDict[*flake.Flake](),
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

	outputs := atomicorderedmap.DictFromPairs(
		atomicorderedmap.Pair[string, *installablepkg.Installable]{Key: "cfg0", Value: nil},
	)
	flakeObj.Installables = atomicorderedmap.DictFromPairs(
		atomicorderedmap.Pair[string, *installablepkg.Outputs]{Key: "nixosConfigurations", Value: outputs},
	)

	f := &fleet.Fleet{
		Flakes: atomicorderedmap.DictFromPairs(atomicorderedmap.Pair[string, *flake.Flake]{Key: "flake0", Value: flakeObj}),
	}

	assert.NotPanics(t, func() {
		_ = validateOutputTypes(f, nil)
	}, "nil installable should be skipped, not panic")
}

func TestValidateOutputTypes_NilGroupSkipped(t *testing.T) {
	t.Parallel()

	flakeObj := &flake.Flake{URL: "github:test/test"}
	flakeObj.Logs = logs.New()
	flakeObj.Installables = atomicorderedmap.DictFromPairs(
		atomicorderedmap.Pair[string, *installablepkg.Outputs]{Key: "nixosConfigurations", Value: nil},
	)

	f := &fleet.Fleet{
		Flakes: atomicorderedmap.DictFromPairs(atomicorderedmap.Pair[string, *flake.Flake]{Key: "flake0", Value: flakeObj}),
	}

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
// type declared under outputTypes passes validation even though it is not a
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
// output type declaration without systemLevel is rejected.
func TestValidateOutputTypes_CustomTypeMissingSystemLevel(t *testing.T) {
	t.Parallel()

	declared := buildDeclaredPresets("colmenaConfigurations", installablepkg.Preset{})

	f := buildFleetWithTypes(t, "colmenaConfigurations")

	err := validateOutputTypes(f, declared)
	require.Error(t, err, "custom type without systemLevel should be rejected")

	msg := err.Error()
	assert.Contains(t, msg, "colmenaConfigurations", "error should name the offending type")
	assert.Contains(t, msg, "systemLevel", "error should say systemLevel is required")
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

type declaredPresetCase struct {
	name      string
	preset    installablepkg.Preset
	wantError string
	wantHint  string
}

func runDeclaredPresetCases(t *testing.T, tests []declaredPresetCase) {
	t.Helper()

	const outputType = "colmenaConfigurations"

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			declared := buildDeclaredPresets(outputType, tt.preset)

			err := validateOutputTypes(buildFleetWithTypes(t, outputType), declared)
			if tt.wantError == "" {
				assert.NoError(t, err, "custom type declaration should pass validation")

				return
			}

			require.Error(t, err, "invalid custom type declaration should be rejected")

			message := err.Error()
			assert.Contains(t, message, outputType, "error should name the offending type")
			assert.Contains(t, message, tt.wantError)

			if tt.wantHint != "" {
				assert.Contains(t, message, tt.wantHint, "error should tell the user how to fix it")
			}
		})
	}
}

// The default activation mode drives rollback activation for the type.
func TestValidateOutputTypes_SupportedModesRequireDefaultMode(t *testing.T) {
	t.Parallel()

	modes := []string{"switch", "boot"}
	runDeclaredPresetCases(t, []declaredPresetCase{
		{
			name:      "supported modes without default mode rejected",
			preset:    installablepkg.Preset{IsSystemLevel: new(true), ActivationModes: modes},
			wantError: "declares activationSupportedModes but not activationDefaultMode",
			wantHint:  "set activationDefaultMode to one of the supported modes",
		},
		{
			name: "supported modes with default mode accepted",
			preset: installablepkg.Preset{
				IsSystemLevel:         new(true),
				ActivationModes:       modes,
				ActivationDefaultMode: "switch",
			},
		},
		{
			name:   "default mode without supported modes accepted",
			preset: installablepkg.Preset{IsSystemLevel: new(true), ActivationDefaultMode: "switch"},
		},
		{
			name:   "neither field declared accepted",
			preset: installablepkg.Preset{IsSystemLevel: new(true)},
		},
	})
}

func TestValidateOutputTypes_DefaultModeMustBeSupported(t *testing.T) {
	t.Parallel()

	modes := []string{"switch", "boot"}
	runDeclaredPresetCases(t, []declaredPresetCase{
		{
			name: "default mode not in supported modes rejected",
			preset: installablepkg.Preset{
				IsSystemLevel:         new(true),
				ActivationModes:       modes,
				ActivationDefaultMode: "test",
			},
			wantError: "activationDefaultMode 'test' is not in activationSupportedModes",
		},
		{
			name: "default mode in supported modes accepted",
			preset: installablepkg.Preset{
				IsSystemLevel:         new(true),
				ActivationModes:       modes,
				ActivationDefaultMode: "boot",
			},
		},
	})
}

func TestValidateOutputTypes_SetProfileRequiresProfilePath(t *testing.T) {
	t.Parallel()

	runDeclaredPresetCases(t, []declaredPresetCase{
		{
			name:      "setProfile true without profilePath rejected",
			preset:    installablepkg.Preset{IsSystemLevel: new(true), SetProfile: new(true)},
			wantError: "declares setProfile = true but has no profilePath",
		},
		{
			name: "setProfile true with profilePath accepted",
			preset: installablepkg.Preset{
				IsSystemLevel: new(true),
				SetProfile:    new(true),
				ProfilePath:   "/nix/var/nix/profiles/system",
			},
		},
		{
			name:   "setProfile false without profilePath accepted",
			preset: installablepkg.Preset{IsSystemLevel: new(true), SetProfile: new(false)},
		},
		{
			name:   "setProfile unset without profilePath accepted",
			preset: installablepkg.Preset{IsSystemLevel: new(true)},
		},
	})
}

// The nixos bootstrap mirrors the built-in invariant: system-level with the
// NixOS toplevel build path. The nix-install mode has no extra requirements.
func TestValidateOutputTypes_BootstrapModeRules(t *testing.T) {
	t.Parallel()

	const (
		toplevelPath = installablepkg.NixOSSystemBuildPath
		wantToplevel = "requires buildPath '" + toplevelPath + "'"
	)

	runDeclaredPresetCases(t, []declaredPresetCase{
		{
			name: "nixos with systemLevel and toplevel buildPath accepted",
			preset: installablepkg.Preset{
				IsSystemLevel: new(true),
				Bootstrap:     installablepkg.BootstrapNixOS,
				BuildPath:     toplevelPath,
			},
		},
		{
			name:   "nix-install with empty buildPath accepted",
			preset: installablepkg.Preset{IsSystemLevel: new(false), Bootstrap: installablepkg.BootstrapNixInstall},
		},
		{
			name: "nix-install with arbitrary buildPath accepted",
			preset: installablepkg.Preset{
				IsSystemLevel: new(true),
				Bootstrap:     installablepkg.BootstrapNixInstall,
				BuildPath:     "some.subpath",
			},
		},
		{
			name:      "invalid bootstrapMode value rejected",
			preset:    installablepkg.Preset{IsSystemLevel: new(true), Bootstrap: "bogus"},
			wantError: "bootstrapMode 'bogus' is not a valid bootstrap mode",
		},
		{
			name:      "nixos without systemLevel rejected",
			preset:    installablepkg.Preset{Bootstrap: installablepkg.BootstrapNixOS, BuildPath: toplevelPath},
			wantError: "bootstrapMode 'nixos' requires systemLevel = true",
		},
		{
			name: "nixos with wrong buildPath rejected",
			preset: installablepkg.Preset{
				IsSystemLevel: new(true),
				Bootstrap:     installablepkg.BootstrapNixOS,
				BuildPath:     "activationPackage",
			},
			wantError: wantToplevel,
		},
		{
			name:      "nixos with missing buildPath rejected",
			preset:    installablepkg.Preset{IsSystemLevel: new(true), Bootstrap: installablepkg.BootstrapNixOS},
			wantError: wantToplevel,
		},
	})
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
			wantError: `cannot deploy to local peer "app"; omit buildOn or split`,
		},
		{
			name: "remote build rejects local bootstrap SSH", buildOn: builder, builderHostname: remoteHost,
			peerHostname: peerHost, peerBootstrapHostname: localHost,
			wantError: `cannot deploy to local peer "app" via bootstrap.ssh; omit buildOn or split`,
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
		require.NoError(t, leaf.Machine.InitSSH(localHost, nixver.Info{}, ""))
	}

	err := Deployment(fleetConfig, nil, newValidationFlags())
	if tt.wantError == "" {
		require.NoError(t, err)

		return
	}

	require.ErrorContains(t, err, tt.wantError)
	assert.ErrorContains(t, err, `flake0/nixosConfigurations/cfg0: buildOn "`+tt.buildOn+`"`)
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

	if out.Machines == nil {
		out.Machines = atomicorderedmap.NewDict[*machine.Machine]()
	}

	out.Machines.Set(name, mach)

	return mach
}

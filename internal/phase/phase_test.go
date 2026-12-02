package phase

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPhaseString(t *testing.T) {
	t.Parallel()

	tests := []struct {
		phase Phase
		want  string
	}{
		{Inspect, "inspect"},
		{HardwareConfig, "hardware-config"},
		{Build, "build"},
		{Bootstrap, "bootstrap"},
		{Transfer, "transfer"},
		{Secrets, "secrets"},
		{Activate, "activate"},
		{Rollback, "rollback"},
	}

	for _, tt := range tests {
		t.Run("", func(t *testing.T) {
			t.Parallel()

			assertion := assert.New(t)
			assertion.Equal(tt.want, tt.phase.String())
		})
	}
}

func TestGetPhaseMetadata(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		phase          Phase
		wantFound      bool
		wantScope      PhaseScope
		wantValidFirst bool
	}{
		{"inspect", Inspect, true, ScopeMachine, true},
		{"hardware-config", HardwareConfig, true, ScopeMachine, false},
		{"build", Build, true, ScopeInstallable, true},
		{"bootstrap", Bootstrap, true, ScopeMachine, false},
		{"transfer", Transfer, true, ScopeMachine, false},
		{"secrets", Secrets, true, ScopeMachine, false},
		{"activate", Activate, true, ScopeMachine, false},
		{"rollback", Rollback, true, ScopeMachine, false},
		{"unknown", Phase("unknown"), false, ScopeMachine, false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			assertion := assert.New(t)
			meta, found := GetPhaseMetadata(test.phase)
			assertion.Equal(test.wantFound, found)

			if found {
				assertion.Equal(test.wantScope, meta.Scope)
				assertion.Equal(test.wantValidFirst, meta.ValidFirst)
			}
		})
	}
}

func TestGetPhaseScope(t *testing.T) {
	t.Parallel()

	assertion := assert.New(t)
	assertion.Equal(ScopeMachine, Inspect.GetPhaseScope())
	assertion.Equal(ScopeInstallable, Build.GetPhaseScope())
	assertion.Equal(ScopeMachine, Phase("unknown").GetPhaseScope())
}

func TestShouldRunOnce(t *testing.T) {
	t.Parallel()

	tests := []struct {
		phase Phase
		want  bool
	}{
		{Inspect, false},
		{HardwareConfig, false},
		{Build, true},
		{Bootstrap, false},
		{Transfer, false},
		{Secrets, false},
		{Activate, false},
		{Rollback, false},
		{Phase("unknown"), false},
	}

	for _, tt := range tests {
		t.Run("", func(t *testing.T) {
			t.Parallel()

			assertion := assert.New(t)
			assertion.Equal(tt.want, tt.phase.ShouldRunOnce())
		})
	}
}

func TestPhasesInOrder(t *testing.T) {
	t.Parallel()

	assertion := assert.New(t)

	expected := []Phase{Inspect, HardwareConfig, Bootstrap, Build, Transfer, Secrets, Activate, Rollback}
	result := PhasesInOrder()
	assertion.Equal(expected, result)
	assertion.Len(result, len(PhaseRegistry))
}

func TestValidFirstPhases(t *testing.T) {
	t.Parallel()

	assertion := assert.New(t)
	assertion.Equal([]Phase{Inspect, Build}, validFirstPhases())
}

type validatePhasesValidCase struct {
	name       string
	requested  []Phase
	skip       []Phase
	wantResult []Phase
}

func validatePhasesValidCases() []validatePhasesValidCase {
	return []validatePhasesValidCase{
		{
			"normal deploy preserves order",
			[]Phase{Inspect, Build, Activate}, nil,
			[]Phase{Inspect, Build, Activate},
		},
		{
			"out of order input reordered",
			[]Phase{Activate, Transfer, Inspect, Build}, nil,
			[]Phase{Inspect, Build, Transfer, Activate},
		},
		{
			"single valid first phase",
			[]Phase{Inspect}, nil,
			[]Phase{Inspect},
		},
		{
			"build-only without inspect",
			[]Phase{Build}, nil,
			[]Phase{Build},
		},
		{
			"skip phases removes them",
			[]Phase{Inspect, Bootstrap, Build, Activate},
			[]Phase{Bootstrap},
			[]Phase{Inspect, Build, Activate},
		},
		{
			"skip multiple phases",
			[]Phase{Inspect, Bootstrap, Build, Transfer, Secrets, Activate},
			[]Phase{Bootstrap, Transfer},
			[]Phase{Inspect, Build, Secrets, Activate},
		},
		{
			"skipping non-present phases",
			[]Phase{Inspect}, []Phase{Build, Transfer},
			[]Phase{Inspect},
		},
		{
			"secrets without build",
			[]Phase{Inspect, Secrets}, []Phase{Build, Transfer},
			[]Phase{Inspect, Secrets},
		},
		{
			"rollback without build",
			[]Phase{Inspect, Rollback}, []Phase{Build, Transfer},
			[]Phase{Inspect, Rollback},
		},
		{
			"skipping all build dependents",
			[]Phase{Inspect, Build, Transfer, Activate}, []Phase{Build, Transfer, Activate},
			[]Phase{Inspect},
		},
		{
			"skip inspect for a build-only workflow",
			[]Phase{Inspect, Build}, []Phase{Inspect},
			[]Phase{Build},
		},
	}
}

func TestValidatePhasesValidCases(t *testing.T) {
	t.Parallel()

	for _, test := range validatePhasesValidCases() {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			assertion := assert.New(t)

			result, err := ValidatePhases(test.requested, test.skip)
			require.NoError(t, err)
			assertion.Equal(test.wantResult, result)
		})
	}
}

type validatePhasesErrorCase struct {
	name      string
	requested []Phase
	skip      []Phase
	wantErrIs error
}

func validatePhasesErrorCases() []validatePhasesErrorCase {
	return []validatePhasesErrorCase{
		{"unknown phase returns error", []Phase{Inspect, Phase("invalid")}, nil, ErrUnknownPhase},
		{"bootstrap first invalid", []Phase{Bootstrap}, nil, ErrInvalidFirstPhase},
		{"transfer first invalid", []Phase{Transfer}, nil, ErrInvalidFirstPhase},
		{"secrets first invalid", []Phase{Secrets}, nil, ErrInvalidFirstPhase},
		{"activate first invalid", []Phase{Activate}, nil, ErrInvalidFirstPhase},
		{"rollback first invalid", []Phase{Rollback}, nil, ErrInvalidFirstPhase},
		{"all phases skipped", []Phase{Inspect}, []Phase{Inspect}, ErrAllPhasesSkipped},
		{"empty requested", []Phase{}, nil, ErrAllPhasesSkipped},
		{"inspect required before build", []Phase{Inspect, Build, Activate}, []Phase{Inspect, Build}, ErrInspectRequired},
		{
			"skipping inspect with bootstrap remaining",
			[]Phase{Inspect, Bootstrap}, []Phase{Inspect},
			ErrInspectRequired,
		},
		{
			"skipping inspect with transfer remaining",
			[]Phase{Inspect, Build, Transfer}, []Phase{Inspect},
			ErrInspectRequired,
		},
		{
			"skipping inspect with secrets remaining",
			[]Phase{Inspect, Build, Secrets}, []Phase{Inspect},
			ErrInspectRequired,
		},
		{
			"skipping inspect with activate remaining",
			[]Phase{Inspect, Build, Activate}, []Phase{Inspect},
			ErrInspectRequired,
		},
		{
			"skipping inspect with rollback remaining",
			[]Phase{Inspect, Build, Rollback}, []Phase{Inspect},
			ErrInspectRequired,
		},
		{
			"build with transfer but no inspect",
			[]Phase{Build, Transfer}, nil,
			ErrInspectRequired,
		},
		{
			"build with activate but no inspect",
			[]Phase{Build, Activate}, nil,
			ErrInspectRequired,
		},
		{
			"build with rollback but no inspect",
			[]Phase{Build, Rollback}, nil,
			ErrInspectRequired,
		},
		{
			"skipping inspect and bootstrap still leaves activate without inspect",
			[]Phase{Inspect, Bootstrap, Build, Transfer, Secrets, Activate},
			[]Phase{Inspect, Bootstrap},
			ErrInspectRequired,
		},
	}
}

func TestValidatePhasesErrorCases(t *testing.T) {
	t.Parallel()

	for _, tt := range validatePhasesErrorCases() {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := ValidatePhases(tt.requested, tt.skip)
			require.ErrorIs(t, err, tt.wantErrIs)
		})
	}
}

func TestValidatePhasesRejectsUnknownSkip(t *testing.T) {
	t.Parallel()

	_, err := ValidatePhases([]Phase{Inspect}, []Phase{Build, "typo"})
	require.ErrorIs(t, err, ErrUnknownPhase)
	require.ErrorContains(t, err, "skip_phases")
	require.ErrorContains(t, err, "typo")
}

func TestValidatePhasesRequiresBuild(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		requested []Phase
		skip      []Phase
		wantPhase Phase
	}{
		{"transfer remains", []Phase{Inspect, Build, Transfer, Activate}, []Phase{Build}, Transfer},
		{"activate remains", []Phase{Inspect, Build, Transfer, Activate}, []Phase{Build, Transfer}, Activate},
		{"build never requested", []Phase{Inspect, Activate}, nil, Activate},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := ValidatePhases(tt.requested, tt.skip)
			require.ErrorContains(t, err, "cannot run "+tt.wantPhase.String()+" without build")
		})
	}
}

func TestValidatePhasesPreservesRegistryOrder(t *testing.T) {
	t.Parallel()

	assertion := assert.New(t)

	result, err := ValidatePhases([]Phase{Activate, Build, Inspect}, nil)
	require.NoError(t, err)
	assertion.True(slices.Equal(result, []Phase{Inspect, Build, Activate}))
}

package phase

import (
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
		t.Run(tt.want, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, tt.phase.String())
		})
	}
}

func TestPhasesInOrder(t *testing.T) {
	t.Parallel()

	assert.Equal(t, []Phase{Inspect, HardwareConfig, Bootstrap, Build, Transfer, Secrets, Activate, Rollback}, PhasesInOrder())
}

func TestValidateSkipPhases(t *testing.T) {
	t.Parallel()

	require.NoError(t, ValidateSkipPhases(PhasesInOrder()))

	err := ValidateSkipPhases([]Phase{Build, "typo", "second-typo"})
	require.ErrorIs(t, err, ErrUnknownPhase)
	require.EqualError(t, err, `invalid skip_phases entry "typo": unknown phase`)
}

func TestApplySkipsKeepsCommandOrder(t *testing.T) {
	t.Parallel()

	deploy := []Phase{Inspect, Bootstrap, Build, Transfer, Secrets, Activate}
	tests := []struct {
		name string
		plan []Phase
		skip []Phase
		want []Phase
	}{
		{"deploy", deploy, nil, deploy},
		{"deploy with skips", deploy, []Phase{Secrets, Rollback, Bootstrap, Secrets}, []Phase{Inspect, Build, Transfer, Activate}},
		{"deploy build only", deploy, []Phase{Inspect, Bootstrap, Transfer, Secrets, Activate}, []Phase{Build}},
		{"deploy without build and dependents", deploy, []Phase{Build, Transfer, Activate}, []Phase{Inspect, Bootstrap, Secrets}},
		{"build ignores inspect skip", []Phase{Build}, []Phase{Inspect}, []Phase{Build}},
		{"inspect ignores unrelated skips", []Phase{Inspect}, []Phase{Build, Transfer}, []Phase{Inspect}},
		{"hardware-config", []Phase{Inspect, HardwareConfig}, nil, []Phase{Inspect, HardwareConfig}},
		{"secrets without build", []Phase{Inspect, Secrets}, []Phase{Build}, []Phase{Inspect, Secrets}},
		{"rollback without build", []Phase{Inspect, Rollback}, []Phase{Build}, []Phase{Inspect, Rollback}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := ApplySkips(tt.plan, tt.skip)
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestApplySkipsDependencyErrors(t *testing.T) {
	t.Parallel()

	deploy := []Phase{Inspect, Bootstrap, Build, Transfer, Secrets, Activate}
	tests := []struct {
		name        string
		plan        []Phase
		skip        []Phase
		wantCause   error
		wantMessage string
	}{
		{"entire deploy", deploy, deploy, ErrAllPhasesSkipped, "all phases skipped"},
		{"entire build", []Phase{Build}, []Phase{Build}, ErrAllPhasesSkipped, "all phases skipped"},
		{"entire inspect", []Phase{Inspect}, []Phase{Inspect}, ErrAllPhasesSkipped, "all phases skipped"},
		{
			"bootstrap needs inspect first", deploy, []Phase{Inspect, Build},
			ErrInspectRequired, "cannot run bootstrap without inspect: inspect phase required",
		},
		{
			"transfer needs inspect before build", deploy, []Phase{Inspect, Bootstrap, Build},
			ErrInspectRequired, "cannot run transfer without inspect: inspect phase required",
		},
		{
			"deploy secrets need inspect", deploy, []Phase{Inspect, Bootstrap, Transfer},
			ErrInspectRequired, "cannot run secrets without inspect: inspect phase required",
		},
		{
			"activate needs inspect", deploy, []Phase{Inspect, Bootstrap, Transfer, Secrets},
			ErrInspectRequired, "cannot run activate without inspect: inspect phase required",
		},
		{
			"hardware-config needs inspect", []Phase{Inspect, HardwareConfig}, []Phase{Inspect},
			ErrInspectRequired, "cannot run hardware-config without inspect: inspect phase required",
		},
		{
			"secrets needs inspect", []Phase{Inspect, Secrets}, []Phase{Inspect},
			ErrInspectRequired, "cannot run secrets without inspect: inspect phase required",
		},
		{
			"rollback needs inspect", []Phase{Inspect, Rollback}, []Phase{Inspect},
			ErrInspectRequired, "cannot run rollback without inspect: inspect phase required",
		},
		{"transfer needs build first", deploy, []Phase{Build}, ErrBuildRequired, "cannot run transfer without build: build phase required"},
		{"activate needs build", deploy, []Phase{Build, Transfer}, ErrBuildRequired, "cannot run activate without build: build phase required"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := ApplySkips(tt.plan, tt.skip)
			require.ErrorIs(t, err, tt.wantCause)
			require.EqualError(t, err, tt.wantMessage)
			assert.Nil(t, got)
		})
	}
}

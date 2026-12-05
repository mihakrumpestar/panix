package xpath

import (
	"testing"

	"github.com/jaswdr/faker"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPathConstruction(t *testing.T) {
	t.Parallel()

	var zero Xpath
	assert.Equal(t, zero, New([]string{}...))
	assert.Equal(t, 0, zero.Depth())
	assert.Empty(t, zero.String())

	fake := faker.New()
	segA := fake.RandomStringWithLength(4)
	segB := fake.RandomStringWithLength(4)
	segC := fake.RandomStringWithLength(4)
	joined := fake.RandomStringWithLength(4) + "/" +
		fake.RandomStringWithLength(4) + "/" +
		fake.RandomStringWithLength(4)

	tests := []struct {
		name  string
		parts []string
		want  string
		depth int
	}{
		{"one segment", []string{segA}, segA, 1},
		{"two segments", []string{segA, segB}, segA + "/" + segB, 2},
		{"three segments", []string{segA, segB, segC}, segA + "/" + segB + "/" + segC, 3},
		{"empty middle segment", []string{segA, "", segB}, segA + "//" + segB, 3},
		{"prejoined path", []string{joined}, joined, 3},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			path := New(tt.parts...)
			assert.Equal(t, tt.want, path.String())
			assert.Equal(t, tt.depth, path.Depth())
		})
	}
}

func TestNewXpathWithAppend(t *testing.T) {
	t.Parallel()

	fk := faker.New()
	segA := fk.RandomStringWithLength(4)
	segB := fk.RandomStringWithLength(4)
	segC := fk.RandomStringWithLength(4)
	segD := fk.RandomStringWithLength(4)
	segE := fk.RandomStringWithLength(4)

	tests := []struct {
		name  string
		base  Xpath
		parts []string
		want  Xpath
	}{
		{"empty base with one segment", Xpath{}, []string{segA}, New(segA)},
		{"empty base with two segments", Xpath{}, []string{segA, segB}, New(segA, segB)},
		{"append one", New(segA), []string{segB}, New(segA, segB)},
		{"append two", New(segA), []string{segB, segC}, New(segA, segB, segC)},
		{"three-segment base", New(segA, segB, segC), []string{segD, segE}, New(segA, segB, segC, segD, segE)},
		{"append empty segment", New(segA), []string{""}, New(segA, "")},
		{"empty base and segment", Xpath{}, []string{""}, New("")},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, tt.base.NewXpathWithAppend(tt.parts...))
		})
	}
}

func TestFleetLeaf(t *testing.T) {
	t.Parallel()

	fake := faker.New()
	segMach := fake.RandomStringWithLength(4)
	segName := fake.RandomStringWithLength(4)
	segType := fake.RandomStringWithLength(4)
	segFlake := fake.RandomStringWithLength(4)
	segExtra := fake.RandomStringWithLength(4)
	segOne := fake.RandomStringWithLength(4)
	segTwo := fake.RandomStringWithLength(4)

	leaf := [4]string{segFlake, segType, segName, segMach}
	tests := []struct {
		name string
		path Xpath
		want [4]string
	}{
		{"empty", Xpath{}, [4]string{}},
		{"machine", New(segMach), [4]string{"", "", "", segMach}},
		{"output name and machine", New(segName, segMach), [4]string{"", "", segName, segMach}},
		{"output type, name and machine", New(segType, segName, segMach), [4]string{"", segType, segName, segMach}},
		{"complete leaf", New(segFlake, segType, segName, segMach), leaf},
		{"one prefix segment", New(segExtra, segFlake, segType, segName, segMach), leaf},
		{"two prefix segments", New(segOne, segTwo, segFlake, segType, segName, segMach), leaf},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			flake, outputType, outputName, machine := tt.path.FleetLeaf()
			got := [4]string{flake, outputType, outputName, machine}
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestImmutability(t *testing.T) {
	t.Parallel()

	fk := faker.New()
	segA := fk.RandomStringWithLength(4)
	segB := fk.RandomStringWithLength(4)
	segC := fk.RandomStringWithLength(4)

	original := New(segA, segB)
	appended := original.NewXpathWithAppend(segC)

	require.NotEqual(t, original, appended)
	assert.Equal(t, New(segA, segB), original)
	assert.Equal(t, New(segA, segB, segC), appended)
}

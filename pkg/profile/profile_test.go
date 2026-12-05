package profile

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMkdirForFile(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "subdir", "nested", "profile.out")

	require.NoError(t, mkdirForFile(path))

	info, statErr := os.Stat(filepath.Join(tmpDir, "subdir", "nested"))
	require.NoError(t, statErr)
	assert.True(t, info.IsDir())
}

func TestMkdirForFileExistingDir(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()

	require.NoError(t, mkdirForFile(filepath.Join(tmpDir, "profile.out")))
}

func TestStartEmpty(t *testing.T) { //nolint:paralleltest // manipulates global pprof state
	stop, err := Start(Profile{})
	require.NoError(t, err)
	require.NotNil(t, stop)
	stop()
}

//nolint:paralleltest // each subtest changes process-wide profiling state
func TestStartProfiles(t *testing.T) {
	tmpDir := t.TempDir()
	cpu := filepath.Join(tmpDir, "cpu.prof")
	mem := filepath.Join(tmpDir, "mem.prof")
	goroutine := filepath.Join(tmpDir, "goroutine.prof")
	block := filepath.Join(tmpDir, "block.prof")
	mutex := filepath.Join(tmpDir, "mutex.prof")

	for _, tt := range []struct {
		name string
		path string
		conf Profile
	}{
		{"CPU", cpu, Profile{CPU: cpu}},
		{"Mem", mem, Profile{Mem: mem}},
		{"Goroutine", goroutine, Profile{Goroutine: goroutine}},
		{"Block", block, Profile{Block: block}},
		{"Mutex", mutex, Profile{Mutex: mutex}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			stop, err := Start(tt.conf)
			require.NoError(t, err)
			stop()

			info, statErr := os.Stat(tt.path)
			require.NoError(t, statErr)
			assert.NotZero(t, info.Size())
		})
	}
}

func TestStartAllProfiles(t *testing.T) { //nolint:paralleltest // manipulates global pprof state
	tmpDir := t.TempDir()

	stop, err := Start(Profile{
		CPU:       filepath.Join(tmpDir, "cpu.prof"),
		Mem:       filepath.Join(tmpDir, "mem.prof"),
		Goroutine: filepath.Join(tmpDir, "goroutine.prof"),
	})
	require.NoError(t, err)
	stop()

	for _, name := range []string{"cpu.prof", "mem.prof", "goroutine.prof"} {
		path := filepath.Join(tmpDir, name)

		info, statErr := os.Stat(path)
		require.NoError(t, statErr, "stat %s", name)
		assert.NotZero(t, info.Size(), "%s is empty", name)
	}
}

func TestStartCPUInvalidPath(t *testing.T) { //nolint:paralleltest // manipulates global pprof state
	_, err := Start(Profile{CPU: "/dev/null/cpu.prof"})
	assert.Error(t, err)
}

func TestWriteProfile(t *testing.T) { //nolint:paralleltest // manipulates global pprof state
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "goroutine.prof")

	require.NoError(t, writeProfile("goroutine", path))

	info, statErr := os.Stat(path)
	require.NoError(t, statErr)
	assert.NotZero(t, info.Size())
}

func TestWriteProfileInvalidName(t *testing.T) { //nolint:paralleltest // manipulates global pprof state
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "nonexistent.prof")

	assert.Error(t, writeProfile("nonexistent_profile_xyz", path))
}

func TestWriteProfileInvalidPath(t *testing.T) { //nolint:paralleltest // manipulates global pprof state
	assert.Error(t, writeProfile("goroutine", "/dev/null/goroutine.prof"))
}

func TestWriteProfileCreatesDir(t *testing.T) { //nolint:paralleltest // manipulates global pprof state
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "sub", "dir", "goroutine.prof")

	require.NoError(t, writeProfile("goroutine", path))

	info, statErr := os.Stat(path)
	require.NoError(t, statErr)
	assert.NotZero(t, info.Size())
}

func TestDirPermissions(t *testing.T) {
	t.Parallel()

	assert.Equal(t, dirPermissions, os.FileMode(0750))
}

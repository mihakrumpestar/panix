package workflow

import (
	"strconv"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/mihakrumpestar/panix/pkg/xpath"
	"github.com/stretchr/testify/require"
)

func TestConcurrentOnceRegistrationRunsOncePerInstallable(t *testing.T) {
	t.Parallel()

	workflow, err := NewWorkflow(t.Context(), makeWorkflowTestConfig())
	require.NoError(t, err)

	const installables, machines = 32, 32

	for i := range installables {
		scope := xpath.New("local", "nixosConfigurations", strconv.Itoa(i))
		start := make(chan struct{})

		var ready, done sync.WaitGroup

		var builds atomic.Int32

		ready.Add(machines)

		for range machines {
			done.Go(func() {
				ready.Done()

				<-start

				buildErr := workflow.getOrCreateOnceAsync(scope).Do(func() error {
					builds.Add(1)

					return nil
				})
				if buildErr != nil {
					t.Errorf("build for installable %s failed: %v", scope, buildErr)
				}
			})
		}

		ready.Wait()
		close(start)
		done.Wait()

		require.Equal(t, int32(1), builds.Load(), "builds for installable %s", scope)
	}
}

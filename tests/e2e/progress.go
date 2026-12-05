package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/chelnak/ysmrr"
	"github.com/chelnak/ysmrr/pkg/colors"
	"github.com/fatih/color"
	"github.com/mihakrumpestar/panix/pkg/pool"
	"github.com/pkg/errors"
)

const (
	tickerInterval   = 100 * time.Millisecond
	elapsedPrecision = 10 * time.Millisecond
	minutesBase      = 60
	secondsThreshold = 10
	successMark      = "✓"
	failureMark      = "✗"
)

var testStart time.Time

type stepRenderer struct {
	manager ysmrr.SpinnerManager
}

func (r *stepRenderer) start(name string) *stepTimer {
	step := &stepTimer{name: name, started: time.Now()}
	if color.NoColor {
		return step
	}

	if r.manager == nil {
		r.manager = ysmrr.NewSpinnerManager(
			ysmrr.WithCompleteCharacter(successMark),
			ysmrr.WithErrorCharacter(failureMark),
			ysmrr.WithCompleteColor(colors.FgHiGreen),
			ysmrr.WithErrorColor(colors.FgHiRed),
		)
		r.manager.Start()
	}

	step.spinner = r.manager.AddSpinner(name)
	step.stopTicker = step.startElapsedTicker()

	return step
}

func (r *stepRenderer) stop() {
	if r.manager != nil {
		r.manager.Stop()
		r.manager = nil
	}
}

type stepTimer struct {
	name       string
	started    time.Time
	spinner    *ysmrr.Spinner
	stopTicker func()
	result     string
	failed     bool
}

func (st *stepTimer) Done() {
	st.finishSequential(nil)
}

func (st *stepTimer) Fail(stepErr error) {
	st.finishSequential(stepErr)
}

func (st *stepTimer) startElapsedTicker() func() {
	cancel, done := make(chan struct{}), make(chan struct{})

	go func() {
		defer close(done)

		ticker := time.NewTicker(tickerInterval)
		defer ticker.Stop()

		for {
			select {
			case <-ticker.C:
				st.spinner.UpdateMessage(stepMessage(st.name, st.started, nil))
			case <-cancel:
				return
			}
		}
	}()

	// Wait for any in-flight update before setting the final message.
	return func() {
		close(cancel)
		<-done
	}
}

func (st *stepTimer) finish(message string, failed bool) {
	st.result, st.failed = message, failed
	if st.spinner == nil {
		return
	}

	st.stopTicker()

	if failed {
		st.spinner.ErrorWithMessage(message)
	} else {
		st.spinner.CompleteWithMessage(message)
	}
}

func stepMessage(name string, started time.Time, err error) string {
	elapsed := formatElapsed(time.Since(started))
	if err != nil {
		return fmt.Sprintf("%s  FAILED (%s): %s", name, elapsed, err)
	}

	return fmt.Sprintf("%s  %s", name, elapsed)
}

func printStepMessage(message string, failed bool) {
	mark := successMark
	if failed {
		mark = failureMark
	}

	fmt.Printf("  %s %s\n", mark, message)
}

func printStepResult(name string, started time.Time, err error) {
	printStepMessage(stepMessage(name, started, err), err != nil)
}

type parallelGroup struct {
	group    *pool.Group
	pool     *pool.Pool
	renderer stepRenderer
	entries  []*stepTimer
}

func newParallelGroup() *parallelGroup {
	stopSequentialMgr()

	p := pool.New(0, context.Background())

	return &parallelGroup{group: p.NewGroup(), pool: p}
}

func (pg *parallelGroup) Go(name string, task func() error) {
	entry := pg.renderer.start(name)
	pg.entries = append(pg.entries, entry)

	pg.group.SubmitErr(func() error {
		err := task()
		entry.finish(stepMessage(name, entry.started, nil), err != nil)

		return err
	})
}

func (pg *parallelGroup) Wait() error {
	err := pg.group.Wait()

	for _, entry := range pg.entries {
		// The pool can skip tasks after cancellation or recover from a panic.
		if entry.result == "" {
			entry.finish(stepMessage(entry.name, entry.started, nil), true)
		}

		if entry.spinner == nil {
			printStepMessage(entry.result, entry.failed)
		}
	}

	pg.renderer.stop()
	pg.pool.Stop()

	return errors.Wrap(err, "parallel group wait")
}

var seqMgr stepRenderer

func stopSequentialMgr() {
	seqMgr.stop()
}

func startStep(format string, args ...any) *stepTimer {
	return seqMgr.start(fmt.Sprintf(format, args...))
}

func (st *stepTimer) finishSequential(err error) {
	if st.spinner == nil {
		printStepResult(st.name, st.started, err)

		return
	}

	st.finish(stepMessage(st.name, st.started, err), err != nil)
}

func printPhasef(format string) {
	stopSequentialMgr()

	bold := color.New(color.Bold).SprintFunc()
	fmt.Printf("\n%s\n", bold(format))
}

func printFinalf(format string, args ...any) {
	stopSequentialMgr()

	elapsed := formatElapsed(time.Since(testStart))
	green := color.New(color.FgHiGreen, color.Bold).SprintFunc()
	bold := color.New(color.Bold).SprintFunc()
	fmt.Printf("\n  %s %s  %s\n", green(successMark), bold(fmt.Sprintf(format, args...)), bold(elapsed))
}

func failAndExit(exitErr error) {
	stopSequentialMgr()

	elapsed := formatElapsed(time.Since(testStart))
	red := color.New(color.FgHiRed, color.Bold).SprintFunc()
	bold := color.New(color.Bold).SprintFunc()
	fmt.Fprintf(os.Stderr, "\n  %s FAILED  %s\n    %s\n", red(failureMark), bold(elapsed), exitErr)
	os.Exit(1)
}

func formatElapsed(duration time.Duration) string {
	duration = duration.Truncate(elapsedPrecision)
	if duration < time.Second {
		return fmt.Sprintf("%dms", duration.Milliseconds())
	}

	if duration < time.Minute {
		seconds := duration.Seconds()
		if seconds < float64(secondsThreshold) {
			return fmt.Sprintf("%.1fs", seconds)
		}

		return fmt.Sprintf("%.0fs", seconds)
	}

	minutes := int(duration.Minutes())
	seconds := int(duration.Seconds()) - minutes*minutesBase

	return fmt.Sprintf("%dm%ds", minutes, seconds)
}

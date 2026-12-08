package executioner

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"

	"github.com/mihakrumpestar/panix/pkg/pty"
	"github.com/pkg/errors"
)

var ErrWaitAndReadError = errors.New("wait and read error")

const ptyBufferSize = 8192

func (ex *Executioner) shellStream(description, statusIfRunning, statusIfFailed string, commandWithArgs []string, excOpt *ExecOptions) error {
	run, endLog := ex.startLoggedExecution(description, statusIfRunning, statusIfFailed, commandWithArgs, excOpt)
	defer endLog()

	cmdCtx, cancel := context.WithTimeout(ex.conf.Ctx, ex.conf.Timeout)
	defer cancel()

	cmd := ex.prepareCommand(cmdCtx, commandWithArgs)
	cmd.Env = append(cmd.Env, excOpt.localEnv...)

	return ex.runProcess(run, func() error {
		ptyFile, err := pty.Start(cmd)
		if err != nil {
			return errors.Wrap(err, "failed to start pty")
		}

		defer func() { _ = ptyFile.Close() }()

		proc := terminalProcessor{output: run.log.Output}
		readErr := ex.readPTYOutput(cmdCtx, ptyFile, &proc)
		proc.finish()

		return run.finishProcess(consolidateErrors(cmd.Wait(), readErr), statusIfFailed)
	})
}

func (ex *Executioner) prepareCommand(ctx context.Context, commandWithArgs []string) *exec.Cmd {
	// #nosec G204 -- commandWithArgs comes from internal configuration, not user input
	cmd := exec.CommandContext(ctx, commandWithArgs[0], commandWithArgs[1:]...)
	cmd.Env = os.Environ()

	return cmd
}

func (ex *Executioner) readPTYOutput(ctx context.Context, reader io.Reader, proc *terminalProcessor) error {
	buf := make([]byte, ptyBufferSize)

	for {
		select {
		case <-ctx.Done():
			return errors.Wrap(ctx.Err(), "context canceled")
		default:
			bytesRead, err := reader.Read(buf)

			// Process data before the error: a reader may report n > 0 together with an error.
			if bytesRead > 0 {
				proc.process(buf[:bytesRead])

				ex.conf.OnUpdateHook()
			}

			if err != nil {
				if errors.Is(err, io.EOF) {
					// End-of-stream: exit status comes from cmd.Wait.
					return nil
				}

				proc.output.Write([]byte("PTY read error: " + err.Error()))
				proc.output.Write([]byte{})

				return errors.Wrap(err, "pty read")
			}

			if bytesRead == 0 {
				// PTY masters signal end-of-stream as io.EOF; this only guards a no-progress reader.
				return nil
			}
		}
	}
}

func consolidateErrors(waitErr, readErr error) error {
	switch {
	case waitErr != nil && readErr != nil:
		return fmt.Errorf("%w: wait=%w, read=%w", ErrWaitAndReadError, waitErr, readErr) //nolint:forbidigo // multiple %w preserves context.Canceled
	case readErr != nil:
		return readErr
	default:
		return waitErr
	}
}

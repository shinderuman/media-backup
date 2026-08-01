package process

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"syscall"
	"time"
)

type Invocation struct {
	Executable string
	Args       []string
}

type Executor interface {
	Run(context.Context, Invocation, io.Writer) error
}

type OSExecutor struct {
	InterruptGrace time.Duration
}

type Error struct {
	ExitCode int
	Canceled bool
	Err      error
}

func (err *Error) Error() string {
	if err.Canceled {
		return fmt.Sprintf("command canceled: %v", err.Err)
	}
	if err.ExitCode >= 0 {
		return fmt.Sprintf("command exited with code %d: %v", err.ExitCode, err.Err)
	}
	return fmt.Sprintf("command failed: %v", err.Err)
}

func (err *Error) Unwrap() error { return err.Err }

func (executor OSExecutor) Run(ctx context.Context, invocation Invocation, output io.Writer) error {
	if invocation.Executable == "" {
		return errors.New("executable is required")
	}
	if err := ctx.Err(); err != nil {
		return &Error{ExitCode: -1, Canceled: true, Err: err}
	}
	if output == nil {
		output = io.Discard
	}
	command := exec.Command(invocation.Executable, invocation.Args...)
	command.Stdout = output
	command.Stderr = output
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := command.Start(); err != nil {
		return &Error{ExitCode: -1, Err: err}
	}
	waited := make(chan error, 1)
	go func() { waited <- command.Wait() }()
	select {
	case err := <-waited:
		return commandError(err, false)
	case <-ctx.Done():
		_ = syscall.Kill(-command.Process.Pid, syscall.SIGINT)
		grace := executor.InterruptGrace
		if grace <= 0 {
			grace = 10 * time.Second
		}
		timer := time.NewTimer(grace)
		defer timer.Stop()
		select {
		case err := <-waited:
			return commandError(errors.Join(ctx.Err(), err), true)
		case <-timer.C:
			killErr := syscall.Kill(-command.Process.Pid, syscall.SIGKILL)
			if errors.Is(killErr, syscall.ESRCH) {
				killErr = nil
			}
			return commandError(errors.Join(ctx.Err(), killErr, <-waited), true)
		}
	}
}

func commandError(err error, canceled bool) error {
	if err == nil && !canceled {
		return nil
	}
	result := &Error{ExitCode: -1, Canceled: canceled, Err: err}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		result.ExitCode = exitErr.ExitCode()
	}
	return result
}

func IsCanceled(err error) bool {
	var commandErr *Error
	return errors.As(err, &commandErr) && commandErr.Canceled
}

func CurrentExecutable() (string, error) { return os.Executable() }

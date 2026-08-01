package process

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"
)

func TestOSExecutor(t *testing.T) {
	executable, err := CurrentExecutable()
	if err != nil {
		t.Fatal(err)
	}
	t.Run("success", func(t *testing.T) {
		var output bytes.Buffer
		err := (OSExecutor{}).Run(context.Background(), Invocation{Executable: executable, Args: []string{"-test.run=TestProcessHelper", "--", "success"}}, &output)
		if err != nil || output.String() != "ok\n" {
			t.Fatalf("Run() = %q, %v", output.String(), err)
		}
	})
	t.Run("failure", func(t *testing.T) {
		err := (OSExecutor{}).Run(context.Background(), Invocation{Executable: executable, Args: []string{"-test.run=TestProcessHelper", "--", "failure"}}, nil)
		var commandErr *Error
		if !errors.As(err, &commandErr) || commandErr.ExitCode != 7 {
			t.Fatalf("Run() = %T %v", err, err)
		}
	})
	t.Run("cancellation", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		err := (OSExecutor{InterruptGrace: time.Second}).Run(ctx, Invocation{Executable: executable, Args: []string{"-test.run=TestProcessHelper", "--", "wait"}}, nil)
		if !IsCanceled(err) {
			t.Fatalf("Run() = %T %v", err, err)
		}
	})
}

func TestErrorFormatting(t *testing.T) {
	for _, current := range []*Error{
		{ExitCode: -1, Canceled: true, Err: context.Canceled},
		{ExitCode: 7, Err: errors.New("exit")},
		{ExitCode: -1, Err: errors.New("start")},
	} {
		if current.Error() == "" || current.Unwrap() == nil {
			t.Fatalf("error = %#v", current)
		}
	}
}

func TestProcessHelper(t *testing.T) {
	for index, arg := range os.Args {
		if arg != "--" || index+1 >= len(os.Args) {
			continue
		}
		switch os.Args[index+1] {
		case "success":
			fmt.Println("ok")
			os.Exit(0)
		case "failure":
			os.Exit(7)
		case "wait":
			time.Sleep(30 * time.Second)
			os.Exit(0)
		}
	}
}

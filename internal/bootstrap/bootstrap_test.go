package bootstrap

import "testing"

func TestRunRejectsArgumentsBeforeEnvironment(t *testing.T) {
	if err := Run([]string{"unexpected"}); err == nil {
		t.Fatal("unexpected arguments accepted")
	}
}

package basecli

import (
	"errors"
	"fmt"
	"testing"
)

// cliCode is a CLI's own exit-code type, as a consumer would declare it.
type cliCode int

const (
	cliUsage   cliCode = 1
	cliRefused cliCode = 3
)

type refusedError struct{}

func (refusedError) Error() string     { return "refused" }
func (refusedError) ExitCode() cliCode { return cliRefused }

// otherTypeError carries a code of a different type, which must not be
// mistaken for a cliCode.
type otherTypeError struct{}

func (otherTypeError) Error() string      { return "other" }
func (otherTypeError) ExitCode() ExitCode { return 9 }

func TestExitCodeFor(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want cliCode
	}{
		{"nil is zero", nil, 0},
		{"coded error", refusedError{}, cliRefused},
		{"wrapped coded error", fmt.Errorf("ctx: %w", refusedError{}), cliRefused},
		{"plain error falls back", errors.New("x"), cliUsage},
		{"a code of another type falls back", otherTypeError{}, cliUsage},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ExitCodeFor(tt.err, cliUsage); got != tt.want {
				t.Errorf("ExitCodeFor() = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestExitStatus(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want int
	}{
		{"success", nil, 0},
		{"uncoded failure", errors.New("x"), int(ExitUsage)},
		{"coded failure", otherTypeError{}, 9},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ExitStatus(func() error { return tt.err }, ExitUsage); got != tt.want {
				t.Errorf("ExitStatus() = %d, want %d", got, tt.want)
			}
		})
	}
}

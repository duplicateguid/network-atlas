package basecli

import "errors"

// ExitCode is a process exit status. A CLI with its own documented exit-code
// contract declares its own named type over int (webexctl's webex.ExitCode,
// say) and uses the generic helpers below with it; ExitCode is the ready-made
// type for a CLI that only needs the two universal codes.
type ExitCode int

const (
	// ExitOK reports success. Zero is success in every contract.
	ExitOK ExitCode = 0
	// ExitUsage reports a usage or configuration error — the conventional
	// fallback for an error that carries no code of its own, matching
	// cobra's own flag-parsing failures.
	ExitUsage ExitCode = 1
)

// CodedError is an error that carries the exit code the process should
// terminate with, in the CLI's own code type C. A subcommand returns one —
// directly or wrapped — and ExitCodeFor finds it with errors.As, so main
// never has to inspect a client library's internals.
type CodedError[C ~int] interface {
	error
	ExitCode() C
}

// ExitCodeFor maps err to its exit code: zero for nil, the code of the first
// CodedError[C] in err's chain, and fallback for an error that carries none.
func ExitCodeFor[C ~int](err error, fallback C) C {
	if err == nil {
		var ok C
		return ok
	}
	var coded CodedError[C]
	if errors.As(err, &coded) {
		return coded.ExitCode()
	}
	return fallback
}

// ExitStatus runs execute — typically a CLI's cmd.Execute, which prints its
// error through Execute exactly once — and returns the process exit status
// for os.Exit, mapping the error through ExitCodeFor. main reduces to:
//
//	func main() { os.Exit(basecli.ExitStatus(cmd.Execute, basecli.ExitUsage)) }
func ExitStatus[C ~int](execute func() error, fallback C) int {
	return int(ExitCodeFor(execute(), fallback))
}

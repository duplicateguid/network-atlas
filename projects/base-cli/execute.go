package basecli

import (
	"context"
	"fmt"
	"image/color"
	"io"
	"strconv"

	"charm.land/fang/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/spf13/cobra"

	"github.com/duplicateguid/network-atlas/projects/base-cli/ui"
)

// ErrorHandler prints an error returned by the command tree. w is already a
// colour-profile writer over the root's error stream, so styles rendered to it
// are downsampled or stripped to suit the destination; styles is fang's style
// set for the current colour scheme.
type ErrorHandler = fang.ErrorHandler

// ExecuteOption configures Execute.
type ExecuteOption func(*executeSettings)

type executeSettings struct {
	errHandler ErrorHandler
	plainFlags []string
	withoutMan bool
}

// WithErrorHandler replaces the default error printer. The handler is called
// exactly once for an error returned by the command tree; Execute never prints
// the error itself.
func WithErrorHandler(h ErrorHandler) ExecuteOption {
	return func(s *executeSettings) {
		s.errHandler = h
	}
}

// WithoutManCommand stops Execute adding the hidden man command.
func WithoutManCommand() ExecuteOption {
	return func(s *executeSettings) {
		s.withoutMan = true
	}
}

// WithPlainFlag names a boolean flag — webexctl's --json, say — that forces
// plain output when set: help renders without colour and errors print as the
// unstyled "error: <message>" line, whatever the terminal supports.
func WithPlainFlag(name string) ExecuteOption {
	return func(s *executeSettings) {
		s.plainFlags = append(s.plainFlags, name)
	}
}

// Execute runs root under charmbracelet/fang, which styles help, usage and
// errors, and returns the command tree's error unchanged so the caller keeps
// control of the exit code. Execute never calls os.Exit.
//
// The error is printed exactly once, by the ErrorHandler; callers must not
// print it again. The default handler writes fang's styled error block on a
// colour terminal and the plain "error: <message>" line otherwise — when the
// error stream is not a terminal, when NO_COLOR is set, or when a
// WithPlainFlag flag is set.
//
// root is expected to come from New: base-cli owns the version and completion
// commands, so fang's --version flag is disabled and cobra's default completion
// command is suppressed by base-cli's own. Execute adds base-cli's hidden man
// command in place of fang's, unless root already has one or
// WithoutManCommand is given. Hidden shell-completion requests (__complete)
// are untouched and stay byte-clean.
func Execute(ctx context.Context, root *cobra.Command, opts ...ExecuteOption) error {
	s := executeSettings{}
	for _, opt := range opts {
		opt(&s)
	}
	plain := func() bool { return ui.NoColor() || anyFlagSet(root, s.plainFlags) }
	if s.errHandler == nil {
		s.errHandler = defaultErrorHandler(plain)
	}
	if !s.withoutMan && !hasCommand(root, CommandMan) {
		root.AddCommand(newManCmd())
	}
	return fang.Execute(ctx, root,
		fang.WithoutVersion(),
		fang.WithoutManpage(),
		fang.WithColorSchemeFunc(colorSchemeFunc(plain)),
		fang.WithErrorHandler(s.errHandler),
	)
}

func hasCommand(root *cobra.Command, name string) bool {
	for _, c := range root.Commands() {
		if c.Name() == name {
			return true
		}
	}
	return false
}

// colorSchemeFunc returns fang's default scheme, or a colourless one when plain
// output is forced. It is evaluated when help or an error is rendered, which is
// after flag parsing, so a plain flag given on the same command line counts.
func colorSchemeFunc(plain func() bool) fang.ColorSchemeFunc {
	return func(c lipgloss.LightDarkFunc) fang.ColorScheme {
		if plain() {
			return colorlessScheme()
		}
		return fang.DefaultColorScheme(c)
	}
}

// colorlessScheme is a fang colour scheme with every colour unset, so help
// keeps its layout but emits no colour sequences.
func colorlessScheme() fang.ColorScheme {
	none := lipgloss.NoColor{}
	return fang.ColorScheme{
		Base: none, Title: none, Description: none, Codeblock: none,
		Program: none, DimmedArgument: none, Comment: none, Flag: none,
		FlagDefault: none, Command: none, QuotedString: none, Argument: none,
		Help: none, Dash: none, ErrorHeader: [2]color.Color{none, none},
		ErrorDetails: none,
	}
}

// defaultErrorHandler prints err through fang's styled handler only when the
// destination can show colour and plain output is not forced.
func defaultErrorHandler(plain func() bool) ErrorHandler {
	return func(w io.Writer, styles fang.Styles, err error) {
		if plain() || !isColorWriter(w) {
			_, _ = fmt.Fprintf(unwrapWriter(w), "error: %v\n", err)
			return
		}
		fang.DefaultErrorHandler(w, styles, err)
	}
}

// isColorWriter reports whether w is a colour-profile writer whose detected
// profile renders colour. NoTTY and ASCII profiles — a redirected stream, a
// dumb terminal, NO_COLOR — do not.
func isColorWriter(w io.Writer) bool {
	cw, ok := w.(*colorprofile.Writer)
	return ok && cw.Profile > colorprofile.ASCII
}

// unwrapWriter returns the stream beneath a colour-profile writer, so plain
// text reaches it without passing through the profile's downsampling.
func unwrapWriter(w io.Writer) io.Writer {
	if cw, ok := w.(*colorprofile.Writer); ok {
		return cw.Forward
	}
	return w
}

// anyFlagSet reports whether any named boolean flag on root — persistent, so
// every subcommand shares its value, or local — has been set to true.
func anyFlagSet(root *cobra.Command, names []string) bool {
	for _, name := range names {
		if flagIsTrue(root, name) {
			return true
		}
	}
	return false
}

func flagIsTrue(root *cobra.Command, name string) bool {
	f := root.PersistentFlags().Lookup(name)
	if f == nil {
		f = root.Flags().Lookup(name)
	}
	if f == nil {
		return false
	}
	v, err := strconv.ParseBool(f.Value.String())
	return err == nil && v
}

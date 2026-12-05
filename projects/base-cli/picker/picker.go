// Package picker is a generic, fzf-like filterable picker built on huh, for
// resolving a required reference interactively when the user left it off.
// Everything here operates on the caller's own Item values; the candidate
// source and what a picked Value means stay with the calling CLI.
//
// Always guard a picker with Available (or AvailableFor): it refuses when
// --no-input was passed or when stdin/stdout is not a terminal, so a script
// or an agent gets the ordinary usage error instead of a hung prompt.
package picker

import (
	"errors"
	"fmt"
	"os"

	"charm.land/huh/v2"

	"github.com/duplicateguid/network-atlas/projects/base-cli/ui"
)

// Item is one candidate a picker offers. Label is what is shown and
// filtered on, Description is optional secondary text shown alongside it,
// and Value is what the caller receives back when the item is chosen —
// typically an id, so a picked item is used exactly as if that id had been
// typed directly.
type Item struct {
	Label       string
	Description string
	Value       string
}

// display renders the option text Select and MultiSelect filter and show:
// the label alone, or the label followed by its description in parentheses.
func (i Item) display() string {
	if i.Description == "" {
		return i.Label
	}
	return fmt.Sprintf("%s  (%s)", i.Label, i.Description)
}

// ErrCancelled is returned when the user exits a picker with Esc or
// Ctrl-C, rather than choosing something.
var ErrCancelled = errors.New("picker: cancelled")

// ErrNoCandidates is returned when a picker is asked to offer no items at
// all.
var ErrNoCandidates = errors.New("picker: no candidates")

// Available reports whether an interactive picker can be shown at all:
// --no-input (or its equivalent) was not passed, and both stdin and stdout
// are attached to a terminal. A picker reads keystrokes from stdin and
// redraws itself on stdout, so either one being redirected — a script's
// input, or output piped to another program — means it cannot run.
//
// stdinIsTerminal lets a caller reuse its own stdin-terminal seam (one its
// confirmation prompts already use, say) rather than checking os.Stdin a
// second, independent way; a nil func checks os.Stdin directly.
func Available(noInput bool, stdinIsTerminal func() bool) bool {
	if noInput {
		return false
	}
	if stdinIsTerminal == nil {
		stdinIsTerminal = defaultStdinIsTerminal
	}
	return stdinIsTerminal() && ui.IsTerminal(os.Stdout)
}

// defaultStdinIsTerminal is Available's stdin check when the caller has no
// seam of its own to reuse.
func defaultStdinIsTerminal() bool {
	return ui.IsTerminal(os.Stdin)
}

// Select shows a single-select, filterable picker over items and returns
// the chosen Value. Typing narrows the list by substring, exactly like an
// fzf-style fuzzy picker. ErrCancelled is returned when the user exits
// without choosing.
func Select(title string, items []Item) (string, error) {
	if len(items) == 0 {
		return "", ErrNoCandidates
	}
	options := make([]huh.Option[string], len(items))
	for i, item := range items {
		options[i] = huh.NewOption(item.display(), item.Value)
	}
	var value string
	field := huh.NewSelect[string]().
		Title(title).
		Filtering(true).
		Options(options...).
		Value(&value)
	if err := runField(field); err != nil {
		return "", err
	}
	return value, nil
}

// MultiSelect shows a multi-select, filterable picker over items and
// returns the chosen Values. ErrCancelled is returned when the user exits
// without choosing; choosing nothing and confirming is not an error and
// returns an empty, nil slice, so a caller can tell "cancelled" from
// "chose none" and decide for itself which one to treat as "nothing to do".
func MultiSelect(title string, items []Item) ([]string, error) {
	if len(items) == 0 {
		return nil, ErrNoCandidates
	}
	options := make([]huh.Option[string], len(items))
	for i, item := range items {
		options[i] = huh.NewOption(item.display(), item.Value)
	}
	var values []string
	field := huh.NewMultiSelect[string]().
		Title(title).
		Filtering(true).
		Options(options...).
		Value(&values)
	if err := runField(field); err != nil {
		return nil, err
	}
	return values, nil
}

// runField runs a single-field huh form, mapping huh's own cancellation
// error to ErrCancelled so a caller never has to depend on huh directly to
// recognise Esc/Ctrl-C. NO_COLOR degrades the picker to huh's base theme,
// matching ui.Confirm.
func runField(field huh.Field) error {
	form := huh.NewForm(huh.NewGroup(field))
	if ui.NoColor() {
		form = form.WithTheme(huh.ThemeFunc(huh.ThemeBase))
	}
	err := runForm(form)
	if err == nil {
		return nil
	}
	if errors.Is(err, huh.ErrUserAborted) {
		return ErrCancelled
	}
	return err
}

// runForm runs a picker's form; it is the test seam that lets tests drive the
// form without a terminal.
var runForm = func(form *huh.Form) error { return form.Run() }

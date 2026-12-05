package ui

import (
	"errors"
	"os"

	"charm.land/huh/v2"
)

// ErrNotInteractive is returned when there is no TTY to prompt on.
var ErrNotInteractive = errors.New("not an interactive terminal")

// Confirm asks a yes/no question and reports the answer.
//
// It refuses to prompt when stdin is not a terminal, returning defaultValue
// together with ErrNotInteractive, so a CLI running in CI fails visibly rather
// than blocking forever on a hidden prompt. When NO_COLOR is set it still
// prompts, but renders with huh's base theme rather than the coloured default.
func Confirm(title string, defaultValue bool) (bool, error) {
	if !IsTerminal(os.Stdin) {
		return defaultValue, ErrNotInteractive
	}
	value := defaultValue
	form := huh.NewForm(huh.NewGroup(
		huh.NewConfirm().Title(title).Value(&value),
	))
	if NoColor() {
		form = form.WithTheme(huh.ThemeFunc(huh.ThemeBase))
	}
	if err := form.Run(); err != nil {
		return defaultValue, err
	}
	return value, nil
}

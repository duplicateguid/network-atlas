// Package flagval reads cobra flag values without the error plumbing: a flag
// that is not registered on the command reads as its type's zero value rather
// than failing. That lets shared helpers — an output renderer, a picker guard
// — read a standard global flag from any command, including one of a CLI
// that chose not to register it.
package flagval

import "github.com/spf13/cobra"

// Bool reads a boolean flag, treating an unregistered flag as false.
func Bool(cmd *cobra.Command, name string) bool {
	value, err := cmd.Flags().GetBool(name)
	if err != nil {
		return false
	}
	return value
}

// String reads a string flag, treating an unregistered flag as "".
func String(cmd *cobra.Command, name string) string {
	value, err := cmd.Flags().GetString(name)
	if err != nil {
		return ""
	}
	return value
}

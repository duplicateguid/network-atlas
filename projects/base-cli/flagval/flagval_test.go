package flagval

import (
	"testing"

	"github.com/spf13/cobra"
)

func newCmd(t *testing.T, args ...string) *cobra.Command {
	t.Helper()
	cmd := &cobra.Command{Use: "x"}
	cmd.Flags().Bool("on", false, "")
	cmd.Flags().String("name", "", "")
	cmd.Flags().Int("count", 0, "")
	if err := cmd.ParseFlags(args); err != nil {
		t.Fatalf("ParseFlags(%v) error = %v", args, err)
	}
	return cmd
}

func TestBool(t *testing.T) {
	tests := []struct {
		name string
		args []string
		flag string
		want bool
	}{
		{"set", []string{"--on"}, "on", true},
		{"unset", nil, "on", false},
		{"unregistered reads false", nil, "missing", false},
		{"wrong type reads false", []string{"--count", "3"}, "count", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Bool(newCmd(t, tt.args...), tt.flag); got != tt.want {
				t.Errorf("Bool(%q) = %v, want %v", tt.flag, got, tt.want)
			}
		})
	}
}

func TestString(t *testing.T) {
	tests := []struct {
		name string
		args []string
		flag string
		want string
	}{
		{"set", []string{"--name", "abc"}, "name", "abc"},
		{"unset", nil, "name", ""},
		{"unregistered reads empty", nil, "missing", ""},
		{"wrong type reads empty", []string{"--on"}, "on", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := String(newCmd(t, tt.args...), tt.flag); got != tt.want {
				t.Errorf("String(%q) = %q, want %q", tt.flag, got, tt.want)
			}
		})
	}
}

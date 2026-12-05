package basecli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func TestManCommand(t *testing.T) {
	setupErr := errors.New("config missing")
	var out bytes.Buffer
	root := New(Options{
		Use:    testUse,
		Short:  "a test CLI",
		Update: UpdateOptions{Disabled: true},
		Setup:  Hook{Run: func(*cobra.Command, []string) error { return setupErr }},
	})
	root.SetOut(&out)
	root.SetArgs([]string{CommandMan})
	if err := Execute(context.Background(), root); err != nil {
		t.Fatalf("man error = %v, want it to bypass the failing Setup hook", err)
	}
	if got := out.String(); !strings.Contains(got, ".TH") || !strings.Contains(strings.ToUpper(got), strings.ToUpper(testUse)) {
		t.Errorf("man output is not a roff page for %s:\n%s", testUse, got)
	}
}

func TestExecute_ManCommandRegistration(t *testing.T) {
	existing := &cobra.Command{Use: CommandMan, Run: func(*cobra.Command, []string) {}}
	tests := []struct {
		name      string
		commands  []*cobra.Command
		opts      []ExecuteOption
		wantCount int
		wantOwn   bool
	}{
		{name: "added by default", wantCount: 1},
		{name: "omitted on request", opts: []ExecuteOption{WithoutManCommand()}, wantCount: 0},
		{name: "a CLI's own man command is kept", commands: []*cobra.Command{existing}, wantCount: 1, wantOwn: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := New(Options{Use: testUse, Update: UpdateOptions{Disabled: true}, Commands: tt.commands})
			if hasCommand(root, CommandMan) != (len(tt.commands) > 0) {
				t.Fatal("New must not add a man command itself")
			}
			root.SetOut(io.Discard)
			root.SetArgs([]string{CommandVersion})
			if err := Execute(context.Background(), root, tt.opts...); err != nil {
				t.Fatalf("Execute() error = %v", err)
			}
			count := 0
			for _, c := range root.Commands() {
				if c.Name() == CommandMan {
					count++
					if tt.wantOwn && c != existing {
						t.Error("Execute replaced the CLI's own man command")
					}
				}
			}
			if count != tt.wantCount {
				t.Errorf("man commands = %d, want %d", count, tt.wantCount)
			}
		})
	}
}

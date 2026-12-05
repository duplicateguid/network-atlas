package basecli

import (
	"bytes"
	"testing"

	"github.com/spf13/cobra"
)

func TestNewCompletionCmd(t *testing.T) {
	tests := []struct {
		name    string
		arg     string
		wantErr bool
	}{
		{"bash is accepted", "bash", false},
		{"zsh is accepted", "zsh", false},
		{"fish is accepted", "fish", false},
		{"unsupported shell is rejected by ValidArgs", "powershell", true},
		{"missing arg is rejected", "", true},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			root := &cobra.Command{Use: "mycli"}
			completionCmd := newCompletionCmd(root)
			root.AddCommand(completionCmd)

			var out bytes.Buffer
			root.SetOut(&out)
			root.SetErr(&out)
			args := []string{"completion"}
			if tt.arg != "" {
				args = append(args, tt.arg)
			}
			root.SetArgs(args)

			err := root.Execute()
			if (err != nil) != tt.wantErr {
				t.Fatalf("Execute() error = %v, wantErr %v", err, tt.wantErr)
			}
			if !tt.wantErr && out.Len() == 0 {
				t.Errorf("expected non-empty completion script output for %q", tt.arg)
			}
		})
	}
}

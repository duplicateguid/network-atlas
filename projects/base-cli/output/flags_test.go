package output

import (
	"bytes"
	"reflect"
	"testing"

	"github.com/spf13/cobra"
)

func TestParseFields(t *testing.T) {
	tests := []struct {
		raw  string
		want []string
	}{
		{"", nil},
		{"a", []string{"a"}},
		{" a , b ,,", []string{"a", "b"}},
		{",", []string{}},
	}
	for _, tt := range tests {
		if got := ParseFields(tt.raw); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("ParseFields(%q) = %#v, want %#v", tt.raw, got, tt.want)
		}
	}
}

func TestNewRenderer(t *testing.T) {
	tests := []struct {
		name     string
		register bool
		args     []string
		want     Renderer
	}{
		{"defaults", true, nil, Renderer{}},
		{"all set", true, []string{"--json", "--fields", "a,b", "--wide"}, Renderer{JSON: true, Fields: []string{"a", "b"}, Wide: true}},
		{"unregistered flags read as unset", false, nil, Renderer{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			cmd := &cobra.Command{Use: "x"}
			cmd.SetOut(&out)
			if tt.register {
				RegisterFlags(cmd.Flags())
			}
			if err := cmd.ParseFlags(tt.args); err != nil {
				t.Fatalf("ParseFlags() error = %v", err)
			}
			got := NewRenderer(cmd)
			if got.Out != &out {
				t.Error("NewRenderer did not write to the command's output stream")
			}
			if got.JSON != tt.want.JSON || got.Wide != tt.want.Wide || !reflect.DeepEqual(got.Fields, tt.want.Fields) {
				t.Errorf("NewRenderer() = %+v, want %+v", *got, tt.want)
			}
			if JSONRequested(cmd) != tt.want.JSON {
				t.Errorf("JSONRequested() = %v, want %v", JSONRequested(cmd), tt.want.JSON)
			}
		})
	}
}

func TestRegisterFlags_Usage(t *testing.T) {
	cmd := &cobra.Command{Use: "x"}
	RegisterFlags(cmd.Flags())
	for _, name := range []string{FlagJSON, FlagFields, FlagWide} {
		if f := cmd.Flags().Lookup(name); f == nil || f.Usage == "" {
			t.Errorf("flag --%s not registered with help text", name)
		}
	}
}

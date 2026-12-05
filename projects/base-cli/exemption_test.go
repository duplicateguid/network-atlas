package basecli

import (
	"testing"

	"github.com/spf13/cobra"
)

// buildCmdTree wires root -> mid -> leaf, mirroring a nested subcommand
// invocation such as "cli case update" where "update" is nested under "case".
func buildCmdTree(rootName, midName, leafName string) (root, mid, leaf *cobra.Command) {
	root = &cobra.Command{Use: rootName}
	mid = &cobra.Command{Use: midName}
	leaf = &cobra.Command{Use: leafName}
	root.AddCommand(mid)
	mid.AddCommand(leaf)
	return root, mid, leaf
}

func TestExemption_Matches(t *testing.T) {
	tests := []struct {
		name string
		e    Exemption
		cmd  func() *cobra.Command
		want bool
	}{
		{
			name: "zero value never matches",
			e:    Exemption{},
			cmd:  func() *cobra.Command { return &cobra.Command{Use: "update"} },
			want: false,
		},
		{
			name: "top-level command matches by name",
			e:    Exemption{Commands: []string{CommandUpdate}},
			cmd: func() *cobra.Command {
				root, top, _ := buildCmdTree("root", CommandUpdate, "unused")
				_ = root
				return top
			},
			want: true,
		},
		{
			name: "nested command does not inherit a top-level exemption by default",
			e:    Exemption{Commands: []string{CommandUpdate}},
			cmd: func() *cobra.Command {
				// root -> case -> update: "update" here is nested two levels
				// deep, not a direct child of root, so it must not match.
				_, _, leaf := buildCmdTree("root", "case", CommandUpdate)
				return leaf
			},
			want: false,
		},
		{
			name: "nested command matches when AnyDepth is set",
			e:    Exemption{Commands: []string{CommandUpdate}, AnyDepth: true},
			cmd: func() *cobra.Command {
				_, _, leaf := buildCmdTree("root", "case", CommandUpdate)
				return leaf
			},
			want: true,
		},
		{
			name: "unrelated command name never matches",
			e:    Exemption{Commands: []string{CommandUpdate}},
			cmd: func() *cobra.Command {
				root, top, _ := buildCmdTree("root", "other", "unused")
				_ = root
				return top
			},
			want: false,
		},
		{
			name: "Func escape hatch replaces Commands and AnyDepth entirely",
			e: Exemption{
				Commands: []string{CommandUpdate},
				AnyDepth: true,
				Func:     func(c *cobra.Command) bool { return c.Name() == "special" },
			},
			cmd: func() *cobra.Command {
				root, top, _ := buildCmdTree("root", "special", "unused")
				_ = root
				return top
			},
			want: true,
		},
		{
			name: "Func escape hatch returning false overrides a would-be Commands match",
			e: Exemption{
				Commands: []string{CommandUpdate},
				Func:     func(c *cobra.Command) bool { return false },
			},
			cmd: func() *cobra.Command {
				root, top, _ := buildCmdTree("root", CommandUpdate, "unused")
				_ = root
				return top
			},
			want: false,
		},
		{
			name: "empty Commands with no Func never matches even for the root itself",
			e:    Exemption{},
			cmd: func() *cobra.Command {
				root, _, _ := buildCmdTree("root", "mid", "leaf")
				return root
			},
			want: false,
		},
		{
			name: "root command itself is never a root child",
			e:    Exemption{Commands: []string{"root"}, AnyDepth: true},
			cmd: func() *cobra.Command {
				root, _, _ := buildCmdTree("root", "mid", "leaf")
				return root
			},
			// AnyDepth walks up including the root itself, and the root's own
			// name is in Commands, so this does match — this case exists to
			// document that AnyDepth includes the invoked command itself.
			want: true,
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			got := tt.e.Matches(tt.cmd())
			if got != tt.want {
				t.Errorf("Matches() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestExemption_isZero(t *testing.T) {
	tests := []struct {
		name string
		e    Exemption
		want bool
	}{
		{"zero value", Exemption{}, true},
		{"with commands", Exemption{Commands: []string{"a"}}, false},
		{"with func only", Exemption{Func: func(*cobra.Command) bool { return true }}, false},
		{"AnyDepth alone is still zero", Exemption{AnyDepth: true}, true},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.e.isZero(); got != tt.want {
				t.Errorf("isZero() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestIsRootChild(t *testing.T) {
	root, mid, leaf := buildCmdTree("root", "mid", "leaf")

	tests := []struct {
		name string
		cmd  *cobra.Command
		want bool
	}{
		{"root itself has no parent", root, false},
		{"direct child of root is a root child", mid, true},
		{"grandchild of root is not a root child", leaf, false},
		{"detached command with no parent is not a root child", &cobra.Command{Use: "detached"}, false},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			if got := IsRootChild(tt.cmd); got != tt.want {
				t.Errorf("IsRootChild() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestDefaultUpdateExempt(t *testing.T) {
	want := []string{CommandVersion, CommandCompletion, CommandUpdate}
	if len(DefaultUpdateExempt) != len(want) {
		t.Fatalf("DefaultUpdateExempt = %v, want %v", DefaultUpdateExempt, want)
	}
	for i, v := range want {
		if DefaultUpdateExempt[i] != v {
			t.Errorf("DefaultUpdateExempt[%d] = %q, want %q", i, DefaultUpdateExempt[i], v)
		}
	}
}

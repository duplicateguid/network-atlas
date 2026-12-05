package basecli

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/spf13/cobra"
)

func TestSilentCompletion(t *testing.T) {
	tests := []struct {
		name          string
		timeout       time.Duration
		fn            BoundedCompletionFunc
		wantCands     []string
		wantDirective cobra.ShellCompDirective
		wantDeadline  time.Duration
	}{
		{
			name:    "passes candidates through",
			timeout: time.Second,
			fn: func(_ context.Context, _ *cobra.Command, _ []string, toComplete string) ([]string, cobra.ShellCompDirective) {
				return []string{toComplete + "1"}, cobra.ShellCompDirectiveKeepOrder
			},
			wantCands:     []string{"ab1"},
			wantDirective: cobra.ShellCompDirectiveKeepOrder,
			wantDeadline:  time.Second,
		},
		{
			name: "a panic resolves to no candidates",
			fn: func(context.Context, *cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
				panic("boom")
			},
			wantCands:     nil,
			wantDirective: cobra.ShellCompDirectiveNoFileComp,
			wantDeadline:  DefaultCompletionTimeout,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var remaining time.Duration
			fn := func(ctx context.Context, cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
				deadline, ok := ctx.Deadline()
				if !ok {
					t.Fatal("completion context has no deadline")
				}
				remaining = time.Until(deadline)
				return tt.fn(ctx, cmd, args, toComplete)
			}
			cands, directive := SilentCompletion(tt.timeout, fn)(&cobra.Command{}, nil, "ab")
			if !reflect.DeepEqual(cands, tt.wantCands) || directive != tt.wantDirective {
				t.Errorf("got (%v, %v), want (%v, %v)", cands, directive, tt.wantCands, tt.wantDirective)
			}
			if remaining <= 0 || remaining > tt.wantDeadline {
				t.Errorf("deadline %v away, want within (0, %v]", remaining, tt.wantDeadline)
			}
		})
	}
}

func TestSilentCompletion_UsesCommandContext(t *testing.T) {
	type key struct{}
	cmd := &cobra.Command{}
	cmd.SetContext(context.WithValue(context.Background(), key{}, "v"))
	var got any
	SilentCompletion(0, func(ctx context.Context, _ *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
		got = ctx.Value(key{})
		return nil, cobra.ShellCompDirectiveDefault
	})(cmd, nil, "")
	if got != "v" {
		t.Errorf("completion context value = %v, want the command context's", got)
	}
	if commandContext(nil) == nil {
		t.Error("commandContext(nil) = nil, want context.Background")
	}
}

func TestStaticCompletion(t *testing.T) {
	tests := []struct {
		typed string
		want  []string
	}{
		{"", []string{"group", "direct", "grain"}},
		{"gr", []string{"group", "grain"}},
		{"x", []string{}},
	}
	complete := StaticCompletion("group", "direct", "grain")
	for _, tt := range tests {
		got, directive := complete(nil, nil, tt.typed)
		if !reflect.DeepEqual(got, tt.want) || directive != cobra.ShellCompDirectiveNoFileComp {
			t.Errorf("StaticCompletion(%q) = (%v, %v), want (%v, NoFileComp)", tt.typed, got, directive, tt.want)
		}
	}
}

func TestRegisterCompletions(t *testing.T) {
	root := &cobra.Command{Use: "root"}
	parent := &cobra.Command{Use: "rooms"}
	leaf := &cobra.Command{Use: "list", Run: func(*cobra.Command, []string) {}}
	leaf.Flags().String("type", "", "")
	parent.AddCommand(leaf)
	root.AddCommand(parent)

	args := StaticCompletion("a")
	RegisterCompletions(root, []CompletionRegistration{
		{Path: []string{"rooms", "list"}, ValidArgs: args, Flags: []FlagCompletion{{Flag: "type", Func: StaticCompletion("group")}}},
		{Path: []string{"rooms", "missing"}, ValidArgs: args},
		{Path: []string{"rooms"}},
	})

	if leaf.ValidArgsFunction == nil {
		t.Error("ValidArgsFunction not registered on rooms list")
	}
	if parent.ValidArgsFunction != nil {
		t.Error("a registration without ValidArgs must leave the command's own alone")
	}
	if fn, ok := leaf.GetFlagCompletionFunc("type"); !ok || fn == nil {
		t.Error("--type completion not registered on rooms list")
	}
}

func TestFindCommand(t *testing.T) {
	root := &cobra.Command{Use: "root"}
	child := &cobra.Command{Use: "child"}
	root.AddCommand(child)
	tests := []struct {
		name   string
		path   []string
		want   *cobra.Command
		wantOK bool
	}{
		{"empty path is root", nil, root, true},
		{"child", []string{"child"}, child, true},
		{"missing", []string{"nope"}, nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := FindCommand(root, tt.path)
			if got != tt.want || ok != tt.wantOK {
				t.Errorf("FindCommand(%v) = (%v, %v), want (%v, %v)", tt.path, got, ok, tt.want, tt.wantOK)
			}
		})
	}
}

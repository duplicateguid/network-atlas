package basecli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/duplicateguid/network-atlas/projects/base-cli/ui"
)

const (
	fakeRoot      = "mycli"
	goldenRooms   = "commands_rooms.golden.json"
	ansiEscape    = "\x1b["
	flagTitle     = "title"
	flagMaxName   = "max"
	cmdRooms      = "rooms"
	cmdRoomsLeave = "leave"
)

func noopRun(*cobra.Command, []string) {
	// A runnable leaf; the tests never invoke it.
}

func noopCompletion(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	return nil, cobra.ShellCompDirectiveNoFileComp
}

// newFakeTree builds a nested tree with a hidden command, a hidden flag, a
// required flag, aliases, a deprecated command and completion functions, and
// the commands command attached.
func newFakeTree(t *testing.T) *cobra.Command {
	t.Helper()
	root := &cobra.Command{Use: fakeRoot, Short: "A fake CLI"}
	root.CompletionOptions.DisableDefaultCmd = true
	root.PersistentFlags().String("token", "", "API token")
	root.Flags().Bool("local-only", false, "a root-only flag")

	rooms := &cobra.Command{Use: cmdRooms, Aliases: []string{"r"}, Short: "Manage rooms"}
	rooms.PersistentFlags().String("org", "", "organisation id")

	list := &cobra.Command{
		Use: "list", Short: "List rooms", Example: "  mycli rooms list --max 5",
		Run: noopRun, ValidArgsFunction: noopCompletion,
	}
	list.Flags().IntP(flagMaxName, "m", 50, "maximum rooms")
	list.Flags().String(flagTitle, "", "title filter")
	list.Flags().String("secret", "", "hidden flag")
	must(t, list.Flags().MarkHidden("secret"))
	must(t, list.MarkFlagRequired(flagTitle))
	must(t, list.RegisterFlagCompletionFunc(flagTitle, noopCompletion))

	leave := &cobra.Command{
		Use: cmdRoomsLeave + " <room>", Short: "Leave a room", Long: "Leave a room for good.",
		Deprecated: "use rooms exit", Run: noopRun,
	}
	rooms.AddCommand(list, leave)

	hidden := &cobra.Command{Use: "internal", Short: "hidden", Hidden: true, Run: noopRun}
	root.AddCommand(rooms, hidden, newCommandsCmd())
	return root
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func runTree(t *testing.T, root *cobra.Command, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs(args)
	_, err := root.ExecuteC()
	return out.String(), err
}

func TestBuildCommandTree_ExcludesHiddenAndPlumbing(t *testing.T) {
	root := newFakeTree(t)
	root.InitDefaultHelpCmd()
	root.InitDefaultHelpFlag()
	tree := BuildCommandTree(root)

	var names []string
	for _, sub := range tree.Subcommands {
		names = append(names, sub.Name)
	}
	if got, want := strings.Join(names, ","), CommandCommands+","+cmdRooms; got != want {
		t.Errorf("top-level commands = %q, want %q", got, want)
	}
	if tree.SchemaVersion != CommandsSchemaVersion {
		t.Errorf("schemaVersion = %d, want %d", tree.SchemaVersion, CommandsSchemaVersion)
	}
	if len(tree.Flags) != 1 || tree.Flags[0].Name != "local-only" || tree.Flags[0].Persistent {
		t.Errorf("root flags = %+v, want only the non-persistent local-only", tree.Flags)
	}
	if len(tree.PersistentFlags) != 1 || tree.PersistentFlags[0].Name != "token" || !tree.PersistentFlags[0].Persistent {
		t.Errorf("persistentFlags = %+v, want only token", tree.PersistentFlags)
	}
	for _, f := range tree.Subcommands[1].Subcommands[0].Flags {
		if f.Name == "secret" || f.Name == helpName {
			t.Errorf("flag %q should be excluded", f.Name)
		}
	}
}

func TestBuildCommandTree_FlagDetails(t *testing.T) {
	root := newFakeTree(t)
	rooms, err := resolveCommandPath(root, []string{cmdRooms})
	must(t, err)
	tree := BuildCommandTree(rooms)
	list := tree.Subcommands[1]

	byName := map[string]FlagSpec{}
	for _, f := range list.Flags {
		byName[f.Name] = f
	}
	tests := []struct {
		flag string
		want FlagSpec
	}{
		{flagMaxName, FlagSpec{Name: flagMaxName, Shorthand: "m", Type: "int", Default: "50", Usage: "maximum rooms"}},
		{flagTitle, FlagSpec{Name: flagTitle, Type: "string", Usage: "title filter", Required: true, DynamicCompletion: true}},
	}
	for _, tt := range tests {
		t.Run(tt.flag, func(t *testing.T) {
			if got := byName[tt.flag]; got != tt.want {
				t.Errorf("flag = %+v, want %+v", got, tt.want)
			}
		})
	}
	if !list.DynamicCompletion {
		t.Error("list has a ValidArgsFunction; dynamicCompletion should be true")
	}
	if len(tree.Flags) != 0 {
		t.Errorf("rooms' own persistent flag belongs in persistentFlags, got flags %+v", tree.Flags)
	}
	if got := len(tree.PersistentFlags); got != 2 {
		t.Errorf("persistentFlags = %+v, want org and the inherited token", tree.PersistentFlags)
	}
}

func TestOwnFlagSpecs_MarksPersistent(t *testing.T) {
	root := newFakeTree(t)
	tree := BuildCommandTree(root)
	rooms := tree.Subcommands[1]
	if len(rooms.Flags) != 1 || rooms.Flags[0].Name != "org" || !rooms.Flags[0].Persistent {
		t.Errorf("rooms flags = %+v, want the persistent org flag", rooms.Flags)
	}
}

func TestUseArgs(t *testing.T) {
	tests := []struct{ use, want string }{
		{"list", ""},
		{"leave <room>", "<room>"},
		{"  send <room> [text]  ", "<room> [text]"},
		{"", ""},
	}
	for _, tt := range tests {
		t.Run(tt.use, func(t *testing.T) {
			if got := useArgs(tt.use); got != tt.want {
				t.Errorf("useArgs(%q) = %q, want %q", tt.use, got, tt.want)
			}
		})
	}
}

func TestResolveCommandPath(t *testing.T) {
	root := newFakeTree(t)
	tests := []struct {
		name     string
		path     []string
		wantPath string
		wantErr  string
	}{
		{name: "empty path is the root", wantPath: fakeRoot},
		{name: "nested path", path: []string{cmdRooms, cmdRoomsLeave}, wantPath: "mycli rooms leave"},
		{name: "alias", path: []string{"r", "list"}, wantPath: "mycli rooms list"},
		{name: "unknown", path: []string{cmdRooms, "nope"}, wantErr: `unknown command "rooms nope" for "mycli"`},
		{name: "hidden is unknown", path: []string{"internal"}, wantErr: `unknown command "internal"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd, err := resolveCommandPath(root, tt.path)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want it to contain %q", err, tt.wantErr)
				}
				return
			}
			must(t, err)
			if cmd.CommandPath() != tt.wantPath {
				t.Errorf("path = %q, want %q", cmd.CommandPath(), tt.wantPath)
			}
		})
	}
}

func TestCommandsCmd_Text(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{
			name: "whole tree",
			args: []string{CommandCommands},
			want: `mycli          A fake CLI
├── commands   List every command, optionally with its flags
└── rooms      Manage rooms
    ├── leave  Leave a room
    └── list   List rooms
`,
		},
		{
			name: "subtree",
			args: []string{CommandCommands, cmdRooms},
			want: `mycli rooms  Manage rooms
├── leave    Leave a room
└── list     List rooms
`,
		},
		{
			name: "subtree with flags",
			args: []string{CommandCommands, "--flags", cmdRooms},
			want: `mycli rooms  Manage rooms
│       --org string        organisation id [persistent]
│       --token string      API token [persistent]
├── leave    Leave a room
└── list     List rooms
        -m, --max int       maximum rooms (default 50)
            --title string  title filter [required]
`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := runTree(t, newFakeTree(t), tt.args...)
			must(t, err)
			if got != tt.want {
				t.Errorf("output:\n%s\nwant:\n%s", got, tt.want)
			}
		})
	}
}

func TestCommandsCmd_UnknownPathIsUsageError(t *testing.T) {
	_, err := runTree(t, newFakeTree(t), CommandCommands, "nope")
	if err == nil {
		t.Fatal("expected an error for an unknown path")
	}
	if code := ExitCodeFor(err, ExitUsage); code != ExitUsage {
		t.Errorf("exit code = %d, want %d", code, ExitUsage)
	}
}

func TestCommandsCmd_JSONGolden(t *testing.T) {
	got, err := runTree(t, newFakeTree(t), CommandCommands, cmdRooms, "--json")
	must(t, err)
	if !strings.HasSuffix(got, "}\n") || strings.Count(got, "\n") != 1 {
		t.Errorf("JSON should be a single newline-terminated line, got %q", got)
	}
	golden, err := os.ReadFile(filepath.Join("testdata", goldenRooms))
	must(t, err)
	var want bytes.Buffer
	must(t, json.Compact(&want, golden))
	if strings.TrimSuffix(got, "\n") != want.String() {
		t.Errorf("JSON:\n%s\nwant:\n%s", got, want.String())
	}
}

func TestRenderCommandTree_Styling(t *testing.T) {
	tree := BuildCommandTree(newFakeTree(t))
	tests := []struct {
		name       string
		palette    ui.Palette
		wantStyled bool
	}{
		{name: "plain palette", palette: ui.PlainPalette()},
		{name: "colour palette", palette: ui.ColorPalette(), wantStyled: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			must(t, RenderCommandTree(&out, tt.palette, tree, true))
			if got := strings.Contains(out.String(), ansiEscape); got != tt.wantStyled {
				t.Errorf("styled = %v, want %v:\n%q", got, tt.wantStyled, out.String())
			}
		})
	}
}

func TestCommandsCmd_OffTTYIsPlain(t *testing.T) {
	got, err := runTree(t, newFakeTree(t), CommandCommands, "--flags")
	must(t, err)
	if strings.Contains(got, ansiEscape) {
		t.Errorf("off-TTY output contains escape sequences: %q", got)
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, os.ErrClosed }

func TestCommandsWriters_PropagateErrors(t *testing.T) {
	tree := BuildCommandTree(newFakeTree(t))
	if err := RenderCommandTree(failingWriter{}, ui.PlainPalette(), tree, false); err == nil {
		t.Error("RenderCommandTree: expected the write error")
	}
	if err := writeCommandTreeJSON(failingWriter{}, tree); err == nil {
		t.Error("writeCommandTreeJSON: expected the write error")
	}
}

func TestCompleteCommandPath(t *testing.T) {
	root := newFakeTree(t)
	tests := []struct {
		name       string
		args       []string
		toComplete string
		want       []string
	}{
		{name: "top level prefix", toComplete: "ro", want: []string{"rooms\tManage rooms"}},
		{name: "nested", args: []string{cmdRooms}, want: []string{"leave\tLeave a room", "list\tList rooms"}},
		{name: "unknown parent", args: []string{"nope"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, directive := completeCommandPath(root, tt.args, tt.toComplete)
			if strings.Join(got, "|") != strings.Join(tt.want, "|") {
				t.Errorf("candidates = %q, want %q", got, tt.want)
			}
			if directive != cobra.ShellCompDirectiveNoFileComp {
				t.Errorf("directive = %v, want NoFileComp", directive)
			}
		})
	}
}

func TestFlagDescription(t *testing.T) {
	tests := []struct {
		name string
		flag FlagSpec
		want string
	}{
		{name: "zero default hidden", flag: FlagSpec{Usage: "u", Default: "false"}, want: "u"},
		{name: "default shown", flag: FlagSpec{Usage: "u", Default: "group"}, want: "u (default group)"},
		{name: "all markers", flag: FlagSpec{Usage: "u", Required: true, Persistent: true}, want: "u [required] [persistent]"},
		{name: "no usage", flag: FlagSpec{Default: "x"}, want: "(default x)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := flagDescription(tt.flag); got != tt.want {
				t.Errorf("flagDescription = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestNew_CommandsCommand(t *testing.T) {
	tests := []struct {
		name string
		omit bool
		want bool
	}{
		{name: "registered and visible by default", want: true},
		{name: "OmitCommandsCommand suppresses it", omit: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := New(Options{Use: fakeRoot, OmitCommandsCommand: tt.omit, Update: UpdateOptions{Updater: &fakeUpdater{}}})
			cmd, err := resolveCommandPath(root, []string{CommandCommands})
			if got := err == nil && !cmd.Hidden; got != tt.want {
				t.Errorf("commands listed = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCommandsCmd_BypassesSetupHook(t *testing.T) {
	root := New(Options{
		Use:    fakeRoot,
		Update: UpdateOptions{Updater: &fakeUpdater{}},
		Setup: Hook{Run: func(*cobra.Command, []string) error {
			t.Error("the Setup hook must not run for commands")
			return nil
		}},
	})
	out, err := runTree(t, root, CommandCommands)
	must(t, err)
	for _, name := range []string{CommandCommands, CommandCompletion, CommandUpdate, CommandVersion} {
		if !strings.Contains(out, name) {
			t.Errorf("output lacks built-in %q:\n%s", name, out)
		}
	}
}

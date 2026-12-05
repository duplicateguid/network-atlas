package basecli

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/duplicateguid/network-atlas/projects/base-cli/output"
	"github.com/duplicateguid/network-atlas/projects/base-cli/ui"
)

// CommandsSchemaVersion is the version of the JSON document `commands --json`
// emits. It is bumped only for an incompatible change to CommandTree,
// CommandSpec or FlagSpec; adding a field is not one.
const CommandsSchemaVersion = 1

// flagCommandsFlags is the commands command's --flags switch.
const flagCommandsFlags = "flags"

// helpName is cobra's help command and help flag, both of which the commands
// tree leaves out: every command has them, so they carry no information.
const helpName = "help"

// excludedCommands are listed-by-default cobra plumbing the tree leaves out.
// cobra's __complete commands are hidden already; naming them here keeps the
// exclusion explicit rather than dependent on that detail.
var excludedCommands = map[string]bool{
	helpName:                        true,
	cobra.ShellCompRequestCmd:       true,
	cobra.ShellCompNoDescRequestCmd: true,
}

// CommandTree is the document `commands --json` emits: the command the tree
// is rooted at, plus the schema version and the persistent flags in effect
// everywhere beneath it.
type CommandTree struct {
	SchemaVersion int `json:"schemaVersion"`
	CommandSpec
	// PersistentFlags are the persistent flags defined on the tree's top
	// command and inherited from its ancestors, listed once here rather than
	// under every command they apply to.
	PersistentFlags []FlagSpec `json:"persistentFlags"`
}

// CommandSpec describes one visible command and, recursively, its visible
// subcommands.
type CommandSpec struct {
	Name    string   `json:"name"`
	Path    string   `json:"path"`
	Aliases []string `json:"aliases"`
	Short   string   `json:"short"`
	Long    string   `json:"long"`
	Usage   string   `json:"usage"`
	Example string   `json:"example"`
	// Args is the part of cobra's Use that follows the command name, e.g.
	// "<room> [message]".
	Args       string `json:"args"`
	Deprecated string `json:"deprecated"`
	// DynamicCompletion reports whether the command completes its positional
	// arguments with a ValidArgsFunction.
	DynamicCompletion bool          `json:"dynamicCompletion"`
	Flags             []FlagSpec    `json:"flags"`
	Subcommands       []CommandSpec `json:"subcommands"`
}

// FlagSpec describes one visible flag.
type FlagSpec struct {
	Name      string `json:"name"`
	Shorthand string `json:"shorthand"`
	Type      string `json:"type"`
	Default   string `json:"default"`
	Usage     string `json:"usage"`
	Required  bool   `json:"required"`
	// Persistent reports whether the flag is inherited by subcommands.
	Persistent bool `json:"persistent"`
	// DynamicCompletion reports whether a completion function is registered
	// for the flag.
	DynamicCompletion bool `json:"dynamicCompletion"`
}

// BuildCommandTree walks the visible command tree beneath top. Hidden
// commands and flags, cobra's help command and help flag, and cobra's
// __complete commands are left out. top's own non-persistent flags go in
// Flags and every persistent flag in effect at top — its own and those it
// inherits — in PersistentFlags; every other command lists its own flags,
// persistent ones included and marked.
func BuildCommandTree(top *cobra.Command) CommandTree {
	global := flagSpecs(top, top.PersistentFlags(), true)
	global = append(global, flagSpecs(top, top.InheritedFlags(), true)...)
	sort.SliceStable(global, func(i, j int) bool { return global[i].Name < global[j].Name })
	return CommandTree{
		SchemaVersion:   CommandsSchemaVersion,
		CommandSpec:     commandSpec(top, flagSpecs(top, top.LocalNonPersistentFlags(), false)),
		PersistentFlags: global,
	}
}

func commandSpec(cmd *cobra.Command, flags []FlagSpec) CommandSpec {
	return CommandSpec{
		Name:              cmd.Name(),
		Path:              cmd.CommandPath(),
		Aliases:           nonNil(cmd.Aliases),
		Short:             cmd.Short,
		Long:              cmd.Long,
		Usage:             cmd.UseLine(),
		Example:           cmd.Example,
		Args:              useArgs(cmd.Use),
		Deprecated:        cmd.Deprecated,
		DynamicCompletion: cmd.ValidArgsFunction != nil,
		Flags:             flags,
		Subcommands:       subcommandSpecs(cmd),
	}
}

func subcommandSpecs(cmd *cobra.Command) []CommandSpec {
	specs := []CommandSpec{}
	for _, sub := range listedChildren(cmd) {
		specs = append(specs, commandSpec(sub, ownFlagSpecs(sub)))
	}
	return specs
}

// ownFlagSpecs lists the flags sub itself defines, marking the persistent
// ones.
func ownFlagSpecs(sub *cobra.Command) []FlagSpec {
	specs := flagSpecs(sub, sub.LocalFlags(), false)
	for i := range specs {
		specs[i].Persistent = sub.PersistentFlags().Lookup(specs[i].Name) != nil
	}
	return specs
}

func flagSpecs(cmd *cobra.Command, set *pflag.FlagSet, persistent bool) []FlagSpec {
	specs := []FlagSpec{}
	set.VisitAll(func(f *pflag.Flag) {
		if f.Hidden || f.Name == helpName {
			return
		}
		_, dynamic := cmd.GetFlagCompletionFunc(f.Name)
		specs = append(specs, FlagSpec{
			Name:              f.Name,
			Shorthand:         f.Shorthand,
			Type:              f.Value.Type(),
			Default:           f.DefValue,
			Usage:             f.Usage,
			Required:          isRequired(f),
			Persistent:        persistent,
			DynamicCompletion: dynamic,
		})
	})
	return specs
}

func isRequired(f *pflag.Flag) bool {
	values := f.Annotations[cobra.BashCompOneRequiredFlag]
	return len(values) > 0 && values[0] == "true"
}

// useArgs returns what follows the command name in a cobra Use string.
func useArgs(use string) string {
	_, rest, _ := strings.Cut(strings.TrimSpace(use), " ")
	return strings.TrimSpace(rest)
}

func nonNil(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

// listedChildren returns cmd's subcommands the tree shows, in cobra's order.
func listedChildren(cmd *cobra.Command) []*cobra.Command {
	var children []*cobra.Command
	for _, sub := range cmd.Commands() {
		if !sub.Hidden && !excludedCommands[sub.Name()] {
			children = append(children, sub)
		}
	}
	return children
}

// resolveCommandPath follows path — command names or aliases — down from
// root through the commands the tree shows.
func resolveCommandPath(root *cobra.Command, path []string) (*cobra.Command, error) {
	cmd := root
	for i, name := range path {
		next := listedChild(cmd, name)
		if next == nil {
			return nil, fmt.Errorf("unknown command %q for %q", strings.Join(path[:i+1], " "), root.Name())
		}
		cmd = next
	}
	return cmd, nil
}

func listedChild(cmd *cobra.Command, name string) *cobra.Command {
	for _, sub := range listedChildren(cmd) {
		if sub.Name() == name || sub.HasAlias(name) {
			return sub
		}
	}
	return nil
}

// newCommandsCmd returns the commands command, which prints the visible
// command tree beneath the root, or beneath the command named by its
// arguments.
func newCommandsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   CommandCommands + " [command path...]",
		Short: "List every command, optionally with its flags",
		Long: "List the full command tree in one call: every visible command with its " +
			"short description, and with --flags each command's flags as well. Give a " +
			"command path to list only that subtree. --json emits the whole spec as a " +
			"versioned JSON document.",
		Example: "  " + CommandCommands + "\n  " + CommandCommands + " --flags\n  " +
			CommandCommands + " --json",
		Args:              cobra.ArbitraryArgs,
		ValidArgsFunction: completeCommandPath,
		// Listing commands needs neither the CLI's config nor a release check,
		// so this overrides the root's PersistentPreRunE (Setup hook and
		// auto-update), as the man command does.
		PersistentPreRunE: func(*cobra.Command, []string) error { return nil },
		RunE:              runCommands,
	}
	cmd.Flags().Bool(flagCommandsFlags, false, "also list each command's flags")
	// Declared locally so --json works whether or not the CLI registers the
	// standard output flags; a root-level --json is shadowed, not duplicated.
	cmd.Flags().Bool(output.FlagJSON, false, "emit the command tree as JSON")
	return cmd
}

func runCommands(cmd *cobra.Command, args []string) error {
	top, err := resolveCommandPath(cmd.Root(), args)
	if err != nil {
		return err
	}
	tree := BuildCommandTree(top)
	out := cmd.OutOrStdout()
	if output.JSONRequested(cmd) {
		return writeCommandTreeJSON(out, tree)
	}
	withFlags, _ := cmd.Flags().GetBool(flagCommandsFlags)
	return RenderCommandTree(out, ui.PaletteFor(out, false), tree, withFlags)
}

func writeCommandTreeJSON(w io.Writer, tree CommandTree) error {
	// Usage strings are full of <placeholders>; keep them readable.
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(tree); err != nil {
		return fmt.Errorf("could not write the command tree as JSON: %w", err)
	}
	return nil
}

// completeCommandPath completes the next command name of the path given so
// far.
func completeCommandPath(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	parent, err := resolveCommandPath(cmd.Root(), args)
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	var names []string
	for _, sub := range listedChildren(parent) {
		if strings.HasPrefix(sub.Name(), toComplete) {
			names = append(names, sub.Name()+"\t"+sub.Short)
		}
	}
	return names, cobra.ShellCompDirectiveNoFileComp
}

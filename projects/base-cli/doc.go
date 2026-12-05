// Package basecli holds the cobra/updater wiring that every Go CLI in this
// repository would otherwise hand-copy: root construction, the auto-update
// PersistentPreRunE hook, the built-in version/completion/update/commands commands, the
// build-time version variables, and the auto-updater adapter. Execute runs the
// assembled root through charmbracelet/fang for styled help and errors, while
// leaving the exit code to the caller.
//
// base-cli is a sibling of auto-updater, not part of it. auto-updater is about binary
// replacement; folding cobra into it would force every consumer to depend on
// cobra just to self-update.
//
// A consumer builds its root command with a single call:
//
//	root := basecli.New(basecli.Options{
//		Use:   "mytool",
//		Short: "…",
//		Setup: basecli.Hook{Run: loadConfig, Exempt: basecli.Exemption{Commands: []string{"init"}}},
//		Update: basecli.UpdateOptions{StateDirEnv: "MYTOOL_CONFIG"},
//		Commands: []*cobra.Command{newFooCmd(), newBarCmd()},
//	})
//	err := basecli.Execute(ctx, root) // prints err once; the caller picks the exit code
//
// Every field has a working default, so the zero-configuration case is just
// Use and Short.
//
// Beyond root wiring, base-cli is the standard every CLI here conforms to:
// SilentCompletion, StaticCompletion and RegisterCompletions for shell
// completion; ExitCodeFor and ExitStatus for exit-code contracts; and the
// sub-packages output (table/--json/--fields/--wide rendering), picker
// (filterable pickers and --no-input), ui (styles, the colour Palette and
// ProgressLine), flagval and config.
package basecli

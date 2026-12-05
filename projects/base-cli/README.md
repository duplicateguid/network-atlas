# base-cli

`base-cli` is the shared cobra/updater scaffolding for the Go CLIs in this hub. It
holds the wiring every CLI would otherwise hand-copy — root construction, the
auto-update `PersistentPreRunE` hook, the `version` / `completion` / `update` /
`commands` commands (plus a hidden `man`), the build-time version variables, the `auto-updater` adapter,
and [fang](https://github.com/charmbracelet/fang)-styled help and errors —
behind two calls:

```go
root := basecli.New(basecli.Options{
    Use:   "mytool",
    Short: "…",
})
if err := basecli.Execute(context.Background(), root); err != nil {
    os.Exit(1) // the error has already been printed; see "Exit codes"
}
```

## Why it is a sibling of `auto-updater`, not part of it

`auto-updater` is about binary replacement. Folding cobra into it would force
every consumer to depend on cobra just to self-update. `base-cli` depends on
`auto-updater`; the reverse must never be true.

## The `Options` surface

| Field | Type | Default | Purpose |
|---|---|---|---|
| `Use` | `string` | — | Binary name (cobra `Use`). |
| `Short`, `Long` | `string` | — | Root help text. |
| `Build` | `BuildInfo` | ldflag vars | Version identity; empty fields fall back to the package-level ldflag variables. |
| `Setup` | `Hook` | zero (no-op) | Extension point for config loading / credential resolution. |
| `Update` | `UpdateOptions` | see below | Self-update behaviour and the `auto-updater` adapter. |
| `Commands` | `[]*cobra.Command` | `nil` | The CLI's own commands. |
| `PersistentFlags` | `func(*pflag.FlagSet)` | `nil` | Registers global flags on the root. |
| `Out`, `Err` | `io.Writer` | `os.Stdout` / `os.Stderr` | Output streams. |
| `VersionLine` | `func(name string, b BuildInfo) string` | `"<name> <version> (commit: <sha>, built: <date>)"` | Renders the `version` output. |
| `OmitVersionCommand` | `bool` | `false` | Suppress the built-in `version`. |
| `OmitCompletionCommand` | `bool` | `false` | Suppress the built-in `completion`. |
| `OmitUpdateCommand` | `bool` | `false` | Suppress the built-in `update`. |
| `OmitCommandsCommand` | `bool` | `false` | Suppress the built-in [`commands`](#the-commands-command). |
| `EnableVersionFlag` | `bool` | `false` | Also set cobra's root `Version`, which adds `--version`. |
| `Configure` | `func(root *cobra.Command)` | `nil` | Final escape hatch over the assembled root. |

### `Hook` — the setup extension point

Not every CLI has a config-load step, so this is an extension point rather than
an assumption. A nil `Run` is a no-op.

| Field | Type | Purpose |
|---|---|---|
| `Run` | `func(cmd *cobra.Command, args []string) error` | Startup work, invoked from `PersistentPreRunE`. |
| `Exempt` | `Exemption` | Commands that must work without it (`init`, `config`, …). A zero `Exemption` runs the hook for every command. |
| `BeforeUpdate` | `bool` | Run the hook ahead of the auto-update check. Default is after, so a CLI with missing config still self-updates. |

### `UpdateOptions`

| Field | Type | Default | Purpose |
|---|---|---|---|
| `Disabled` | `bool` | `false` | Turn off auto-update and omit the `update` command. |
| `Repo` | `string` | `DefaultRepo` | Release source repository. |
| `BinaryName` | `string` | `Options.Use` | Release asset / state-dir name. |
| `StateDirEnv` | `string` | `""` | Env var consulted before `XDG_CONFIG_HOME`. |
| `StateDirEnvIsFilePath` | `bool` | `false` | Treat that env var's value as a file and use its parent directory. |
| `StateDir` | `func() string` | derived | Replaces the derivation outright. |
| `CompletionDest` | `func() string` | `~/.config/<binary>.completion` | Where generated bash completion is written. |
| `Exempt` | `Exemption` | `DefaultUpdateExempt` | Commands that must not trigger an update check. |
| `UseReleaseVersion` | `bool` | `false` | Compare `BuildInfo.ReleaseVersion` rather than `Version`. |
| `Updater` | `Updater` | `auto-updater`-backed | Substitute implementation (tests, custom transport). |
| `Executable`, `Reexec` | funcs | `os.Executable`, `autoupdater.Reexec` | Process-replacement seams. |
| `NonFatalFailure` | `bool` | `false` | When set, a failed on-demand `update` is reported as `update failed: <reason>` on stderr and the command exits `0` instead of returning the error. Preserves the historical contract of trctl, etch and fsoc. |

### `Exemption`

The exempt-command sets are **not identical** across the existing CLIs, so they
are data rather than a constant.

```go
type Exemption struct {
    Commands []string                 // exempt command names
    AnyDepth bool                     // match at any depth, not just top level
    Func     func(*cobra.Command) bool // replaces the above entirely
}
```

The default match is by **top-level** command name: the tree is walked upward
and only direct children of the root count, so a nested `case update` does not
inherit the exemption of the top-level self-`update`. `Func` is the escape hatch
for order-dependent rules a flat name set cannot express.

## The `commands` command

`<cli> commands` prints the whole visible command tree in one call, so a user
or a Copilot skill does not have to run `-h` on each subcommand in turn:

```
$ webexctl commands rooms --flags   # abridged
webexctl rooms  Manage Webex rooms (spaces)
│       --fields string              comma-separated fields to show, … [persistent]
│       --json                       emit machine-readable JSON instead of a table [persistent]
├── create      Create a Webex room
│           --title string           the room's title (required) [required]
└── list        List Webex rooms
            --type string            only rooms of this type: group or direct
```

- Each line is a command name and its `Short`, aligned and box-drawn; the
  colours come from `ui.PaletteFor`, so output is plain off a terminal or under
  `NO_COLOR`.
- `--flags` lists each command's own flags beneath it. Persistent flags in
  effect at the top of the tree — its own and every inherited global flag —
  are listed once, under the top command.
- A command path (`webexctl commands rooms leave`, aliases accepted) narrows
  the output to that subtree; an unknown path is a plain error, so it maps to
  the usage exit code. The path completes in the shell.
- Hidden commands and hidden flags are left out, as are cobra's `help`
  command, `help` flag and `__complete` plumbing. `commands` bypasses the
  Setup hook and the auto-update check, like `man`.
- `--json` (declared on the command itself, so it works whether or not the CLI
  registers the standard output flags) emits one compact JSON line.

The tree is built by `basecli.BuildCommandTree(cmd)`, a pure walk that returns
a `CommandTree`; `basecli.RenderCommandTree(w, palette, tree, withFlags)` is the
text renderer. The JSON schema is a stable contract — `schemaVersion`
(`basecli.CommandsSchemaVersion`, currently `1`) changes only on an
incompatible change, never for an added field. Every key is always present;
lists are `[]`, never `null`.

| Object | Key | Meaning |
|---|---|---|
| top | `schemaVersion` | Schema version of the document. |
| top | `persistentFlags` | Every persistent flag in effect at the top command (its own and inherited), sorted by name, each with `persistent: true`. |
| command | `name`, `path` | Command name and full command path (`webexctl rooms leave`). |
| command | `aliases` | cobra aliases. |
| command | `short`, `long`, `example` | Help text as declared. |
| command | `usage` | cobra's use line (`webexctl rooms leave [room] [flags]`). |
| command | `args` | The part of `Use` after the name (`[room]`). |
| command | `deprecated` | cobra's deprecation message, or `""`. |
| command | `dynamicCompletion` | `true` when the command has a `ValidArgsFunction`. |
| command | `flags` | The command's own flags. On the top command, only its non-persistent ones. |
| command | `subcommands` | Visible child commands, recursively. |
| flag | `name`, `shorthand`, `type`, `default`, `usage` | As declared on the pflag (`default` is its string form). |
| flag | `required` | Marked with `MarkFlagRequired`. |
| flag | `persistent` | Inherited by subcommands. |
| flag | `dynamicCompletion` | `true` when a completion function is registered for the flag. |

## Sub-packages

- **`base-cli/ui`** — the shared presentation layer. `Styles` (lipgloss v2) that
  degrade to plain text off a TTY or when `NO_COLOR` is set, `Confirm` (huh v2)
  that refuses to prompt in CI and drops to huh's base theme under `NO_COLOR`,
  and `RunWithSpinner` (bubbletea/bubbles v2) that skips the animation when
  output is redirected or `NO_COLOR` is set. The `NO_COLOR` check is `base-cli`'s
  own (`ui.NoColor`/`ui.Plain`): lipgloss renders escape sequences from a
  `lipgloss.Style` regardless of the environment, and strips them only when
  output goes through one of its colour-profile writers. `ui`'s `--json` signal
  is an explicit argument — `PaletteFor(w, machineOutput)` and
  `ProgressLineFor(w, quiet)`, normally fed by `output.JSONRequested(cmd)`;
  `Execute`'s `WithPlainFlag` covers help and errors (below). `ui` also holds the
  [colour palette](#the-colour-palette--uipalette) and the
  [progress line](#progress--uiprogressline).
- **`base-cli/output`** — [table / `--json` / `--fields` / `--wide`
  rendering](#output--base-clioutput).
- **`base-cli/picker`** — [filterable huh pickers and `--no-input`](#pickers--base-clipicker).
- **`base-cli/preflight`** — [dependency checks](#preflight--base-clipreflight):
  per-command tool requirements, version ranges, OS-specific fix hints.
- **`base-cli/flagval`** — `flagval.Bool(cmd, name)` / `flagval.String(cmd, name)`
  read a flag, treating an unregistered one as its zero value, so a helper can
  read a global flag without caring which command it runs under.
- **`base-cli/config`** — the optional viper + yaml loader behind `Setup`. A
  missing config file is not an error, so each CLI decides for itself whether an
  absent file is fatal.

## The standard global flags

Every base-cli-based CLI registers the same output and interaction flags on its
root, so `--json` means the same thing everywhere. `task new-cli` generates
exactly this:

```go
root := basecli.New(basecli.Options{
    // …
    PersistentFlags: func(flags *pflag.FlagSet) {
        output.RegisterFlags(flags)      // --json, --fields, --wide
        picker.RegisterNoInputFlag(flags) // --no-input
    },
})
err := basecli.Execute(ctx, root, basecli.WithPlainFlag(output.FlagJSON))
```

| Flag | Constant | Read back with |
|---|---|---|
| `--json` | `output.FlagJSON` | `output.NewRenderer(cmd)`, `output.JSONRequested(cmd)` |
| `--fields a,b` | `output.FlagFields` | `output.NewRenderer(cmd)` (`output.ParseFields` for the raw value) |
| `--wide` | `output.FlagWide` | `output.NewRenderer(cmd)` |
| `--no-input` | `picker.FlagNoInput` | `picker.NoInput(cmd)`, `picker.AvailableFor(cmd, stdinIsTerminal)` |

## Output — `base-cli/output`

A command declares its result plus the columns a table shows by default, and
the renderer applies `--fields`, `--wide` and `--json` uniformly:

```go
var columns = []output.Column{
    {Field: "id", Kind: output.KindID},
    {Field: "name"},
    {Field: "status", Classify: classifyStatus}, // func(string) ui.OutcomeClass
    {Field: "created", Kind: output.KindTime},
}
return output.NewRenderer(cmd).Render(items, columns) // or RenderItem for one record
```

- **Table** (default): one row per item, headings derived from the field name
  (`displayName` → `DISPLAY NAME`) unless `Header` is set. `Kind` compacts a
  cell — `KindID` keeps the id's tail, `KindTime` shows an age (`3d ago`),
  `KindList` elides after three, `KindBool` is `yes`/`no`, `KindText` is capped
  at 48 runes (`MaxWidth` overrides). `--wide` disables all of that.
  `RenderItem` prints a single record as a vertical `LABEL  value` list.
- **`--json`**: the value's own JSON, one line, never reshaped by `Kind`; a
  collection stays an array.
- **`--fields a,b`**: projects both the table and the JSON down to those
  fields, in that order. A field is known when it appears in the result's
  records **or** is a JSON key of the result's element type (the struct a
  `[]T` or `*T` encodes each record from, following `encoding/json`'s tag,
  `-` and embedded-struct rules), so a valid field is accepted even on an
  empty result or when an `omitempty` key is absent from every row. A
  map-typed result has no static schema, so it is checked against its records
  plus `Renderer.KnownFields`: set that to the resource's field names to make
  `--fields` independent of which keys a response happened to carry. An
  unknown field is a usage error listing the known ones; an empty entry (a
  trailing comma) is ignored.
- **Colour**: headers, `Accent` columns and `Classify` outcomes are coloured
  through `ui.PaletteFor`, so a table is plain under `--json`, `NO_COLOR`, or a
  redirected stdout. Coloured and plain tables have the same layout.
- `Renderer.Now` is the clock `KindTime` ages are measured against (nil =
  `time.Now`); `output.RelativeAge` is exported for commands that want the same
  wording elsewhere.

## The colour palette — `ui.Palette`

`ui.PaletteFor(w, machineOutput)` returns the shared palette — `Header`, `Dim`,
`Success`, `Warn`, `Fail`, `Notice`, `Accent` — or a plain, no-op one when
`machineOutput` is set (`--json`), `NO_COLOR` is set, `w` is not a terminal, or
the terminal has no colour. `Palette.Enabled()` says which you got, and
`Palette.Outcome(class)` maps an `OutcomeClass` (`OutcomeNeutral`,
`OutcomeSuccess`, `OutcomeWarn`, `OutcomeFail`) to its style. Use the palette
rather than ad-hoc lipgloss colours so every CLI shares one colour language.

## Progress — `ui.ProgressLine`

`ui.ProgressLineFor(cmd.ErrOrStderr(), output.JSONRequested(cmd))` reports a
long-running step on stderr: on a terminal `Update` rewrites a single line in
place; otherwise each update is its own line. Under `--json` off a terminal it
returns nil — every method is nil-safe — so a captured stderr stays clean.
`Done(msg)` replaces the line with a final summary; `Clear()` erases it before
an error is printed. `TTY()` lets a caller throttle its updates when they are
not rewritten in place. Write errors are ignored: progress is advisory.

## Pickers — `base-cli/picker`

`picker.Select(title, items)` and `picker.MultiSelect(title, items)` show huh
v2 pickers over `[]picker.Item{Label, Description, Value}` with type-to-filter,
returning the chosen `Value`(s). Esc/Ctrl-C returns `picker.ErrCancelled` and
an empty item list `picker.ErrNoCandidates`; confirming an empty
multi-selection is not an error (an empty slice), so the caller decides what
"chose none" means. `NO_COLOR` drops to huh's base theme, as `ui.Confirm` does. Guard every picker with
`picker.AvailableFor(cmd, stdinIsTerminal)` — false under `--no-input` or when
stdin or stdout is not a terminal — and fall back to a usage error that names
the missing argument. Pass nil for `stdinIsTerminal` to check `os.Stdin`, or
the CLI's own seam so its tests can fake a terminal.

## Preflight — `base-cli/preflight`

Checks that the external tools a command shells out to (`gh`, `kubectl`, …) are
installed and within a supported version range **before** the command runs. It is
modelled on sirius' `toolreq` and has no dependency on any CLI built on it.

```go
// 1. A table of tools — probe, version regexp, semver range, per-OS fix hints.
var tools = []preflight.Tool{{
    Name: "gh", Version: []string{"--version"}, Pattern: `gh version (\d+\.\d+\.\d+)`,
    Range: ">=2.40.0", Health: []string{"auth", "status"}, HealthHint: "gh auth login",
    Hints: preflight.Hints{Windows: "winget install GitHub.cli", Darwin: "brew install gh", Linux: "see https://cli.github.com"},
}, {Name: "flux", Optional: true /* … */}}

// 2. Declare what each command needs (inherited by its subcommands).
preflight.Require(clusterCmd, "gh", "kubectl")

// 3. Check from base-cli's Setup hook.
Setup: basecli.Hook{
    Run: func(cmd *cobra.Command, _ []string) error {
        return preflight.Check(cmd.Context(), cmd, preflight.Options{
            Checker: &preflight.Checker{Tools: tools, CacheDir: cacheDir},
            Exempt:  func(c *cobra.Command) bool { return c.Name() == "version" },
            SkipEnv: "MYTOOL_SKIP_PREFLIGHT",
        })
    },
}
```

- **Statuses** (`Result.Status`): `InRange`, `OutOfRange`, `Missing`,
  `Unrecognized` (ran, output had no parsable version — only when a `Range` is set; a range-less tool just needs to be present), `Unverifiable` (found, but
  the probe could not run). Only `Missing` and `OutOfRange` of a non-`Optional`
  tool are *blocking*; the other two only warn.
- **Local** runs print `⚠️  preflight: <tool> not found` followed by
  `   → <fix hint for runtime.GOOS>` and continue.
- **`CI` set** (any value other than empty/`0`/`false`/`no`/`off`): `Check`
  returns a `*preflight.Error` listing every blocking tool and its hint. The CLI
  maps it to its own exit code with `errors.As` (idp2: exit code 3). Warnings are
  still printed.
- `Tool.Health` is an optional argv run once the version is in range (e.g.
  `gh auth status`); a failure is a warning on an otherwise in-range tool.
- **24 h pass cache**: a clean pass is stored in `<CacheDir>/preflight-pass.json`
  keyed by tool + resolved path + binary mtime + range, so upgrading or moving the
  binary re-probes. An empty `CacheDir` disables caching; a cache that cannot be
  written is ignored.
- `Checker.CheckAll(ctx, names...)` returns the raw `[]Result` (all tools when no
  names are given) — what a `doctor` command renders.
- Everything environmental is injectable on `Checker`/`Options` for hermetic
  tests: `LookPath`, `Runner`, `GOOS`, `Now`, `Mtime`, `Getenv`, `Out`.
- Exempt `version`, `help`, `completion`, `config` and `doctor` through
  `Options.Exempt`; `Options.SkipEnv` names an escape-hatch environment variable.

## Shell completion helpers

For dynamic completion (candidates fetched from an API or a cache), wrap the
function with `basecli.SilentCompletion(timeout, fn)`: `fn` gets a context
bounded by `timeout` (`DefaultCompletionTimeout`, 2s, when zero) and derived
from the command's, and a panic resolves to "no candidates". The function
itself must return nil on any error and never write to stdout/stderr — a
completion that prints corrupts the user's shell line.

`basecli.StaticCompletion(values...)` completes a fixed enum by prefix.
`basecli.RegisterCompletions(root, regs)` wires a table of
`CompletionRegistration{Path, Flags, ValidArgs}` onto the assembled tree —
call it from `Options.Configure` — skipping any path or flag that no longer
exists rather than panicking. `basecli.FindCommand(root, path)` is the lookup it
uses.

```go
Configure: func(root *cobra.Command) {
    basecli.RegisterCompletions(root, []basecli.CompletionRegistration{
        {Path: []string{"items", "get"}, ValidArgs: basecli.SilentCompletion(0, completeItemID)},
        {Path: []string{"items", "list"}, Flags: []basecli.FlagCompletion{
            {Flag: "status", Func: basecli.StaticCompletion("healthy", "degraded", "failed")},
        }},
    })
},
```

## Exit codes

A CLI whose exit status is a contract declares its own code type and returns
errors that carry one:

```go
type ExitCode int // 0 OK, 1 usage, 2 HTTP, …

type CodedError interface { // the shape of basecli.CodedError[ExitCode]
    error
    ExitCode() ExitCode
}

func main() {
    os.Exit(basecli.ExitStatus(cmd.Execute, ExitUsage))
}
```

`basecli.ExitCodeFor(err, fallback)` returns 0 for nil, the code of the first
`CodedError[C]` in `err`'s chain (via `errors.As`), and `fallback` otherwise —
`fallback` is normally the usage code, matching cobra's own flag-parsing
failures. `basecli.ExitStatus(execute, fallback)` runs `execute` and returns the
`int` to pass to `os.Exit`. A CLI without its own contract uses
`basecli.ExitCode` (`ExitOK` = 0, `ExitUsage` = 1).

## Build-time variables

Stamp either the package-level variables or `Options.Build`:

```
-X github.com/duplicateguid/network-atlas/projects/basecli.Version=<semver>
-X github.com/duplicateguid/network-atlas/projects/basecli.GitCommit=<short-sha>
-X github.com/duplicateguid/network-atlas/projects/basecli.BuildDate=<YYYY-MM-DD>
-X github.com/duplicateguid/network-atlas/projects/basecli.ReleaseVersion=<hub-semver>
```

`ReleaseVersion` is the containing hub release, which may differ from the
per-CLI `Version`. It is optional and falls back to `Version`.

## Dependency note — the charm v2 module paths

The charm v2 modules are **not** at `github.com/charmbracelet/...`. At v2 they
declare themselves as `charm.land/<name>/v2`, and the old path resolves to the
v1.1.0 line from March 2025 while reporting itself current. Import
`charm.land/lipgloss/v2`, `charm.land/bubbletea/v2`, `charm.land/bubbles/v2` and
`charm.land/huh/v2`.

## `Execute` — styled help and errors with `fang`

`basecli.Execute(ctx, root, opts...)` runs a root built by `New` through
[`charm.land/fang/v2`](https://pkg.go.dev/charm.land/fang/v2) (v2.0.1, which
shares base-cli's `charm.land/lipgloss/v2`, so a build carries a single lipgloss
major). fang restyles help and usage; base-cli keeps everything else:

| Concern | Who owns it |
|---|---|
| Help / usage layout | fang |
| `version` command and its output format | base-cli (fang's `--version` flag is disabled; `EnableVersionFlag` still opts in to cobra's) |
| `completion` command | base-cli (cobra's default is suppressed by it, as before) |
| `commands` command | base-cli — added by `New`, visible; see [above](#the-commands-command) |
| `man` command | base-cli — added by `Execute` (not `New`) unless the CLI has its own; hidden, writes a roff page to the command's output stream, and bypasses the Setup hook and auto-update (fang's own is disabled) |
| Error printing | base-cli's `ErrorHandler`, called exactly once |
| Exit code | the caller — `Execute` returns the command tree's error unchanged and never calls `os.Exit` |

The default error handler prints fang's styled error block on a colour
terminal, and the plain `error: <message>` line otherwise: when the error
stream is not a terminal (or `TERM=dumb`), when `NO_COLOR` is set to any value,
or when a `WithPlainFlag` flag is set. Help follows the same rules — plain
layout off a terminal and no colour under `NO_COLOR` or a plain flag.

| Option | Purpose |
|---|---|
| `WithPlainFlag(name)` | Name a boolean flag — e.g. `json` — that forces plain help and errors when set. |
| `WithoutManCommand()` | Do not add the hidden `man` command — for a CLI that ships its own man page tooling. |
| `WithErrorHandler(h)` | For a CLI that owns its error format: replace the error printer (`func(w io.Writer, styles fang.Styles, err error)`); `w` is a colour-profile writer over the root's error stream. |

A CLI with an exit-code contract maps the returned error itself and must not
print it again — see [Exit codes](#exit-codes):

```go
os.Exit(basecli.ExitStatus(cmd.Execute, basecli.ExitUsage)) // 0 for nil
```

Shell completion (`__complete` / `__completeNoDesc`) is untouched: its output is
byte-identical to cobra's and never contains escape sequences.

## Status

Every Go CLI in the hub is built on `base-cli` and runs through `Execute`:
`atlas`, `azdoctl`, `etch`, `foursightctl`, `fsoc`, `jenkinsctl`, `trctl` and
`webexctl`. New CLIs start from the `task new-cli` generator, which produces the
same shape.

`base-cli` ships with unit tests: roughly **94%** statement coverage overall —
about 94% for the root package, 90% for `config`, and 96–100% for `output`,
`picker` and `flagval`. `ui` is the outlier at about **80%**, deliberately so:
the remaining uncovered statements are the `bubbletea` program loop and the
`huh` confirm run, which only execute against a real TTY and cannot be driven
from `go test`. The decision logic around them — TTY detection, the `NO_COLOR`
fallback, and the plain-text degradation each surface selects — is covered.

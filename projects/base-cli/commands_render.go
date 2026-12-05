package basecli

import (
	"fmt"
	"io"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/duplicateguid/network-atlas/projects/base-cli/ui"
)

// Tree-drawing glyphs, each four cells wide so every level indents equally.
const (
	branchMid  = "├── "
	branchLast = "└── "
	stemMid    = "│   "
	stemLast   = "    "
	// columnGap separates a label from its description.
	columnGap = "  "
)

// defaultsNotShown are flag defaults too uninformative to print: the zero
// values of the common flag types.
var defaultsNotShown = map[string]bool{"": true, "false": true, "0": true, "[]": true}

// treeLine is one rendered row: a tree prefix, a label and a description.
// flag rows align in a column of their own, separate from command rows.
type treeLine struct {
	prefix string
	label  string
	desc   string
	flag   bool
	top    bool
}

// RenderCommandTree writes tree as an aligned, box-drawn outline of commands
// and their short descriptions — and, when withFlags is set, of each
// command's flags beneath it, with the persistent flags listed once under the
// top command. palette styles the output; pass ui.PlainPalette for plain
// text.
func RenderCommandTree(w io.Writer, palette ui.Palette, tree CommandTree, withFlags bool) error {
	var lines []treeLine
	lines = append(lines, treeLine{label: tree.Path, desc: tree.Short, top: true})
	if withFlags {
		topFlags := append(append([]FlagSpec{}, tree.Flags...), tree.PersistentFlags...)
		lines = append(lines, flagLines(flagPrefix("", tree.Subcommands), topFlags)...)
	}
	lines = append(lines, childLines("", tree.Subcommands, withFlags)...)
	return writeTreeLines(w, palette, lines)
}

func childLines(prefix string, children []CommandSpec, withFlags bool) []treeLine {
	var lines []treeLine
	for i, child := range children {
		branch, stem := branchMid, stemMid
		if i == len(children)-1 {
			branch, stem = branchLast, stemLast
		}
		lines = append(lines, treeLine{prefix: prefix + branch, label: child.Name, desc: child.Short})
		if withFlags {
			lines = append(lines, flagLines(flagPrefix(prefix+stem, child.Subcommands), child.Flags)...)
		}
		lines = append(lines, childLines(prefix+stem, child.Subcommands, withFlags)...)
	}
	return lines
}

// flagPrefix continues the tree's vertical line past a command's flags when
// subcommands follow them.
func flagPrefix(prefix string, children []CommandSpec) string {
	if len(children) > 0 {
		return prefix + stemMid
	}
	return prefix + stemLast
}

func flagLines(prefix string, flags []FlagSpec) []treeLine {
	lines := make([]treeLine, 0, len(flags))
	for _, f := range flags {
		lines = append(lines, treeLine{prefix: prefix, label: flagSignature(f), desc: flagDescription(f), flag: true})
	}
	return lines
}

// flagSignature renders "-s, --name type", omitting the type of a boolean.
func flagSignature(f FlagSpec) string {
	sig := "    --" + f.Name
	if f.Shorthand != "" {
		sig = "-" + f.Shorthand + ", --" + f.Name
	}
	if f.Type != "bool" {
		sig += " " + f.Type
	}
	return sig
}

func flagDescription(f FlagSpec) string {
	var b strings.Builder
	b.WriteString(f.Usage)
	if !defaultsNotShown[f.Default] {
		_, _ = fmt.Fprintf(&b, " (default %s)", f.Default)
	}
	if f.Required {
		b.WriteString(" [required]")
	}
	if f.Persistent {
		b.WriteString(" [persistent]")
	}
	return strings.TrimSpace(b.String())
}

func writeTreeLines(w io.Writer, palette ui.Palette, lines []treeLine) error {
	cmdWidth, flagWidth := columnWidths(lines)
	for _, line := range lines {
		width := cmdWidth
		if line.flag {
			width = flagWidth
		}
		if _, err := fmt.Fprintln(w, formatTreeLine(palette, line, width)); err != nil {
			return err
		}
	}
	return nil
}

// columnWidths returns the widest prefix-plus-label among command rows and
// among flag rows, measured in terminal cells.
func columnWidths(lines []treeLine) (cmdWidth, flagWidth int) {
	for _, line := range lines {
		width := lipgloss.Width(line.prefix + line.label)
		if line.flag {
			flagWidth = max(flagWidth, width)
		} else {
			cmdWidth = max(cmdWidth, width)
		}
	}
	return cmdWidth, flagWidth
}

func formatTreeLine(palette ui.Palette, line treeLine, width int) string {
	head := palette.Dim.Render(line.prefix) + labelStyle(palette, line).Render(line.label)
	if line.desc == "" {
		return head
	}
	pad := strings.Repeat(" ", width-lipgloss.Width(line.prefix+line.label))
	desc := line.desc
	if line.flag {
		desc = palette.Dim.Render(desc)
	}
	return head + pad + columnGap + desc
}

func labelStyle(palette ui.Palette, line treeLine) lipgloss.Style {
	switch {
	case line.top:
		return palette.Header
	case line.flag:
		return palette.Notice
	default:
		return palette.Accent
	}
}

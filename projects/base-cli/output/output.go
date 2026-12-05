// Package output renders a command's result as either a compact human table
// or machine-readable JSON.
//
// A command describes its result once — the typed value plus the columns it
// would show by default — and this package decides how to present it. That
// keeps --json, --fields and --wide behaving identically across every
// subcommand of every base-cli-based CLI instead of each one reimplementing
// them. Colour comes from ui.Palette and switches itself off under
// NO_COLOR, off a terminal, and for JSON output.
package output

import (
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"sort"
	"strings"
	"text/tabwriter"
	"time"
	"unicode/utf8"

	"charm.land/lipgloss/v2"

	"github.com/duplicateguid/network-atlas/projects/base-cli/ui"
)

// Kind classifies a column's value so the renderer knows how to compact it for
// a table. JSON output is never reshaped by Kind: it carries the value's own
// JSON representation.
type Kind int

const (
	// KindText is free text, truncated to keep tables narrow.
	KindText Kind = iota
	// KindID is a long, opaque resource identifier, shown abbreviated to its
	// tail unless --wide is set.
	KindID
	// KindTime is an ISO 8601 timestamp, shown as an age ("3d ago") unless
	// --wide is set.
	KindTime
	// KindList is a list of scalars, joined and elided.
	KindList
	// KindBool is a flag, shown as yes/no.
	KindBool
	// KindNumber is a numeric value, shown verbatim.
	KindNumber
)

const (
	// defaultTextWidth caps a text cell. text/tabwriter pads every row in a
	// column to its widest value, so one long title would otherwise bloat
	// the whole table; --json and --wide give the untruncated text.
	defaultTextWidth = 48
	// shortIDLength is how much of a resource id survives abbreviation. The
	// tail is kept: opaque ids (base64 of a URI, say) commonly share a long
	// prefix and differ at the end.
	shortIDLength = 12
	// listPreviewLimit is how many list elements a narrow table shows before
	// eliding the rest.
	listPreviewLimit = 3
	// ellipsis marks a value the table has shortened.
	ellipsis = "…"
	// tableGutter is the blank space between two columns, matching the
	// padding text/tabwriter is configured with below.
	tableGutter = 2
)

// Column declares one renderable field of a result.
type Column struct {
	// Field is the JSON field name in the rendered value, e.g. "displayName".
	// It is also the name --fields accepts.
	Field string
	// Header is the table heading; when empty it is derived from Field.
	Header string
	// Kind selects the table formatting. The zero value is KindText.
	Kind Kind
	// MaxWidth overrides the default text cap for this column. Ignored for
	// every Kind but KindText.
	MaxWidth int
	// Accent always renders this column's cells with the palette's Accent
	// colour, when colour is enabled. It is for a value the eye should land
	// on — a type, a state — that Classify would only be guessing at.
	Accent bool
	// Classify buckets a cell's plain (already truncated) text into a
	// semantic outcome colour. It is the seam a command uses to colour an
	// outcome column ("left", "refused: …") without this package knowing
	// what any of those words mean — a nil Classify (the default) never
	// colours by outcome.
	Classify func(value string) ui.OutcomeClass
}

// heading is the column's table header.
func (c Column) heading() string {
	if c.Header != "" {
		return strings.ToUpper(c.Header)
	}
	return strings.ToUpper(splitCamel(c.Field))
}

// Renderer writes a command's result in the form the user asked for.
type Renderer struct {
	// Out receives the rendered output.
	Out io.Writer
	// JSON emits machine-readable JSON instead of a table.
	JSON bool
	// Fields projects the output down to these field names, in this order.
	// It applies to both the table and the JSON.
	Fields []string
	// Wide shows full ids and timestamps and skips text truncation.
	Wide bool
	// Now is the clock relative timestamps are measured against. A nil Now
	// means time.Now, so a zero-value Renderer is usable.
	Now func() time.Time
	// KnownFields are further field names the result may carry, for results
	// without a static Go type (a map, or []map): --fields accepts them even
	// when no record has them, exactly as it does for a struct's JSON keys.
	KnownFields []string
}

// Render writes a collection result: a table with one row per item, or JSON.
func (r *Renderer) Render(value any, columns []Column) error {
	records, err := normalize(value)
	if err != nil {
		return err
	}
	cols, err := r.project(columns, value, records)
	if err != nil {
		return err
	}
	if r.JSON {
		return r.renderJSON(value, records, cols)
	}
	return r.renderTable(records, cols)
}

// RenderItem writes a single-resource result. In JSON it is indistinguishable
// from Render; in a table it is laid out vertically, one field per line, since
// a single row of twenty columns is unreadable.
func (r *Renderer) RenderItem(value any, columns []Column) error {
	records, err := normalize(value)
	if err != nil {
		return err
	}
	cols, err := r.project(columns, value, records)
	if err != nil {
		return err
	}
	if r.JSON {
		return r.renderJSON(value, records, cols)
	}
	if len(records) == 0 {
		return nil
	}
	return r.renderVertical(records[0], cols)
}

// writer returns the output destination, defaulting to io.Discard rather than
// panicking on a zero-value Renderer.
func (r *Renderer) writer() io.Writer {
	if r.Out == nil {
		return io.Discard
	}
	return r.Out
}

// now returns the renderer's clock.
func (r *Renderer) now() time.Time {
	if r.Now == nil {
		return time.Now()
	}
	return r.Now()
}

// Palette is the style set this renderer's table and detail views colour
// with: ui.PaletteFor applied to the renderer's writer and its JSON setting.
func (r *Renderer) Palette() ui.Palette {
	return ui.PaletteFor(r.writer(), r.JSON)
}

// project resolves the effective column set: the declared columns, or the
// --fields selection reordered and filled in from them. An undeclared field is
// accepted when the records carry it or value's Go type would encode it, so a
// valid --fields works the same on an empty result as on a full one.
func (r *Renderer) project(columns []Column, value any, records []map[string]any) ([]Column, error) {
	if len(r.Fields) == 0 {
		return columns, nil
	}
	declared := indexColumns(columns)
	known := knownFieldNames(value, records)
	for _, name := range r.KnownFields {
		known[strings.ToLower(name)] = struct{}{}
	}
	cols := make([]Column, 0, len(r.Fields))
	for _, name := range r.Fields {
		col, ok := declared[strings.ToLower(name)]
		if !ok {
			if _, exists := known[strings.ToLower(name)]; !exists {
				return nil, fmt.Errorf("unknown field %q: known fields are %s", name, knownFields(columns, r.KnownFields))
			}
			col = Column{Field: name}
		}
		cols = append(cols, col)
	}
	return cols, nil
}

// indexColumns keys declared columns by their lower-cased field name so
// --fields is case-insensitive.
func indexColumns(columns []Column) map[string]Column {
	index := make(map[string]Column, len(columns))
	for _, col := range columns {
		index[strings.ToLower(col.Field)] = col
	}
	return index
}

// knownFields renders the declared column and KnownFields names for an error
// message, each listed once.
func knownFields(columns []Column, extra []string) string {
	seen := make(map[string]struct{}, len(columns)+len(extra))
	names := make([]string, 0, len(columns)+len(extra))
	for _, name := range extra {
		if _, dup := seen[strings.ToLower(name)]; !dup {
			seen[strings.ToLower(name)] = struct{}{}
			names = append(names, name)
		}
	}
	for _, col := range columns {
		if _, dup := seen[strings.ToLower(col.Field)]; !dup {
			seen[strings.ToLower(col.Field)] = struct{}{}
			names = append(names, col.Field)
		}
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

// renderJSON writes the result as JSON: verbatim when no projection was asked
// for, and projected to the requested fields, in the requested order,
// otherwise. Output is compact and newline-terminated so it pipes into jq.
func (r *Renderer) renderJSON(value any, records []map[string]any, cols []Column) error {
	if len(r.Fields) == 0 {
		raw, err := json.Marshal(value)
		if err != nil {
			return fmt.Errorf("could not encode the result as JSON: %w", err)
		}
		return writeLine(r.writer(), raw)
	}
	raw, err := projectJSON(value, records, cols)
	if err != nil {
		return err
	}
	return writeLine(r.writer(), raw)
}

// projectJSON renders the records with only the selected fields, preserving
// the order the fields were requested in — which json.Marshal of a map would
// not, since it sorts keys.
func projectJSON(value any, records []map[string]any, cols []Column) ([]byte, error) {
	encoded := make([][]byte, 0, len(records))
	for _, record := range records {
		object, err := encodeObject(record, cols)
		if err != nil {
			return nil, err
		}
		encoded = append(encoded, object)
	}
	if isSingle(value) {
		if len(encoded) == 0 {
			return []byte("null"), nil
		}
		return encoded[0], nil
	}
	return []byte("[" + joinBytes(encoded, ",") + "]"), nil
}

// encodeObject renders one record as a JSON object holding just cols, in
// order. A field absent from the record is emitted as null rather than
// dropped, so every object in the array has the same shape.
func encodeObject(record map[string]any, cols []Column) ([]byte, error) {
	parts := make([]string, 0, len(cols))
	for _, col := range cols {
		key, err := json.Marshal(col.Field)
		if err != nil {
			return nil, fmt.Errorf("could not encode field name %q: %w", col.Field, err)
		}
		encoded, err := json.Marshal(lookup(record, col.Field))
		if err != nil {
			return nil, fmt.Errorf("could not encode field %q: %w", col.Field, err)
		}
		parts = append(parts, string(key)+":"+string(encoded))
	}
	return []byte("{" + strings.Join(parts, ",") + "}"), nil
}

// renderTable writes the records as a table: tabwriter-aligned plain text
// when colour is disabled, or the same layout with the palette's colours
// applied. A coloured cell is padded to its plain-text width before being
// wrapped in escape sequences, rather than fed into tabwriter styled — that
// would count the invisible sequences as visible characters and misalign
// every column after the first styled one.
func (r *Renderer) renderTable(records []map[string]any, cols []Column) error {
	if len(cols) == 0 {
		return nil
	}
	headings := make([]string, 0, len(cols))
	for _, col := range cols {
		headings = append(headings, col.heading())
	}
	rows := make([][]string, 0, len(records))
	for _, record := range records {
		rows = append(rows, r.cells(record, cols))
	}
	palette := r.Palette()
	if !palette.Enabled() {
		return writePlainTable(r.writer(), headings, rows)
	}
	return writeColorTable(r.writer(), palette, cols, headings, rows)
}

// writePlainTable renders headings and rows through text/tabwriter — the
// table's original, colour-free layout, byte for byte.
func writePlainTable(out io.Writer, headings []string, rows [][]string) error {
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	if _, err := fmt.Fprintln(w, strings.Join(headings, "\t")); err != nil {
		return err
	}
	for _, row := range rows {
		if _, err := fmt.Fprintln(w, strings.Join(row, "\t")); err != nil {
			return err
		}
	}
	return w.Flush()
}

// writeColorTable renders the header row in the palette's Header style and
// each data row cell in whatever cellStyle picks for its column, manually
// padding every column to the same width tabwriter would have chosen.
func writeColorTable(out io.Writer, palette ui.Palette, cols []Column, headings []string, rows [][]string) error {
	widths := columnWidths(headings, rows)
	headerStyle := func(int) lipgloss.Style { return palette.Header }
	if err := writeColorRow(out, headings, widths, headerStyle); err != nil {
		return err
	}
	for _, row := range rows {
		if err := writeColorRow(out, row, widths, rowStyler(cols, row, palette)); err != nil {
			return err
		}
	}
	return nil
}

// renderVertical writes one record as FIELD/VALUE lines: tabwriter-aligned
// plain text when colour is disabled, or the same layout coloured per the
// palette (the label always in Header, the value per cellStyle).
func (r *Renderer) renderVertical(record map[string]any, cols []Column) error {
	labels := make([]string, 0, len(cols))
	values := make([]string, 0, len(cols))
	for _, col := range cols {
		labels = append(labels, col.heading())
		values = append(values, r.cell(record, col))
	}
	palette := r.Palette()
	if !palette.Enabled() {
		return writePlainVertical(r.writer(), labels, values)
	}
	return writeColorVertical(r.writer(), palette, cols, labels, values)
}

// writePlainVertical renders labels and values through text/tabwriter — the
// detail view's original, colour-free layout, byte for byte.
func writePlainVertical(out io.Writer, labels, values []string) error {
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	for i, label := range labels {
		if _, err := fmt.Fprintf(w, "%s\t%s\n", label, values[i]); err != nil {
			return err
		}
	}
	return w.Flush()
}

// writeColorVertical renders each FIELD/VALUE line with the label in the
// palette's Header style and the value styled per its column, padded to the
// widest label the same way writeColorTable pads a column.
func writeColorVertical(out io.Writer, palette ui.Palette, cols []Column, labels, values []string) error {
	width := maxRuneLen(labels)
	for i, label := range labels {
		pad := width - runeLen(label) + tableGutter
		line := palette.Header.Render(label) + strings.Repeat(" ", pad) + cellStyle(cols[i], values[i], palette).Render(values[i])
		if _, err := fmt.Fprintln(out, line); err != nil {
			return err
		}
	}
	return nil
}

// columnWidths is the plain-text width each column needs: the wider of its
// heading and its widest cell, matching what text/tabwriter would have
// chosen were the cells not about to be coloured.
func columnWidths(headings []string, rows [][]string) []int {
	widths := make([]int, len(headings))
	for i, h := range headings {
		widths[i] = runeLen(h)
	}
	for _, row := range rows {
		for i, cell := range row {
			if i >= len(widths) {
				continue
			}
			if n := runeLen(cell); n > widths[i] {
				widths[i] = n
			}
		}
	}
	return widths
}

// writeColorRow styles and pads one row's cells to widths, then writes it as
// a single line. The last cell is never padded — text/tabwriter does not pad
// a line's final column either, since nothing follows it.
func writeColorRow(out io.Writer, cells []string, widths []int, styleAt func(i int) lipgloss.Style) error {
	var b strings.Builder
	last := len(cells) - 1
	for i, cell := range cells {
		b.WriteString(styleAt(i).Render(cell))
		if i == last || i >= len(widths) {
			continue
		}
		if pad := widths[i] - runeLen(cell) + tableGutter; pad > 0 {
			b.WriteString(strings.Repeat(" ", pad))
		}
	}
	_, err := fmt.Fprintln(out, b.String())
	return err
}

// rowStyler returns the per-cell style function for one already-rendered
// row, so writeColorTable can style header and data rows through the same
// writeColorRow.
func rowStyler(cols []Column, row []string, palette ui.Palette) func(i int) lipgloss.Style {
	return func(i int) lipgloss.Style {
		if i >= len(cols) || i >= len(row) {
			return lipgloss.NewStyle()
		}
		return cellStyle(cols[i], row[i], palette)
	}
}

// cellStyle picks the style a data cell renders with: Classify's bucket when
// it names one, Accent when the column asked for it unconditionally, Dim for
// an id or a timestamp, and no style at all otherwise.
func cellStyle(col Column, plain string, palette ui.Palette) lipgloss.Style {
	if col.Classify != nil {
		if class := col.Classify(plain); class != ui.OutcomeNeutral {
			return palette.Outcome(class)
		}
	}
	if col.Accent {
		return palette.Accent
	}
	switch col.Kind {
	case KindID, KindTime:
		return palette.Dim
	case KindText, KindList, KindBool, KindNumber:
		return lipgloss.NewStyle()
	default:
		return lipgloss.NewStyle()
	}
}

// runeLen is a cell's plain-text width measure. It intentionally counts
// runes rather than display cells (wide CJK/emoji runes are not
// double-counted) so that it stays in lockstep with text/tabwriter's own
// rune-counting width measure: the plain and coloured rendering paths must
// agree on column widths, and tabwriter itself only ever counts runes, not
// display width. A cell containing wide runes will misalign in both paths
// identically, rather than only in one of them.
func runeLen(s string) int {
	return utf8.RuneCountInString(s)
}

// maxRuneLen is the widest of a set of plain-text values.
func maxRuneLen(values []string) int {
	max := 0
	for _, v := range values {
		if n := runeLen(v); n > max {
			max = n
		}
	}
	return max
}

// cells renders one record's row.
func (r *Renderer) cells(record map[string]any, cols []Column) []string {
	row := make([]string, 0, len(cols))
	for _, col := range cols {
		row = append(row, r.cell(record, col))
	}
	return row
}

// cell renders a single table cell per its column's Kind, sanitized whatever
// the Kind so no value can smuggle control characters into the table.
func (r *Renderer) cell(record map[string]any, col Column) string {
	value := lookup(record, col.Field)
	if value == nil {
		return ""
	}
	return sanitize(r.formatCell(value, col))
}

// formatCell formats a non-nil value per its column's Kind.
func (r *Renderer) formatCell(value any, col Column) string {
	switch col.Kind {
	case KindID:
		return shortenID(scalar(value), r.Wide)
	case KindTime:
		return formatTime(scalar(value), r.now(), r.Wide)
	case KindList:
		return formatList(value, r.Wide)
	case KindBool:
		return formatBool(value)
	case KindNumber:
		return scalar(value)
	case KindText:
		return r.textCell(value, col)
	default:
		return r.textCell(value, col)
	}
}

// textCell renders a free-text cell, sanitised and capped.
func (r *Renderer) textCell(value any, col Column) string {
	return truncate(sanitize(scalar(value)), col.textWidth(), r.Wide)
}

// textWidth is the column's effective text cap.
func (c Column) textWidth() int {
	if c.MaxWidth > 0 {
		return c.MaxWidth
	}
	return defaultTextWidth
}

// lookup reads a field from a record, matching case-insensitively so
// --fields displayname works as well as --fields displayName.
func lookup(record map[string]any, field string) any {
	if value, ok := record[field]; ok {
		return value
	}
	for name, value := range record {
		if strings.EqualFold(name, field) {
			return value
		}
	}
	return nil
}

// normalize converts a typed value into the generic records the renderer
// works on, by round-tripping it through its own JSON encoding. That is what
// makes projection generic: a command declares columns by JSON field name and
// needs no reflection code of its own.
func normalize(value any) ([]map[string]any, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("could not encode the result: %w", err)
	}
	var decoded any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return nil, fmt.Errorf("could not read back the encoded result: %w", err)
	}
	return recordsOf(decoded), nil
}

// recordsOf flattens a decoded value into a record list. Anything that is
// neither an object nor a list of objects yields no records — there is nothing
// a column could name in it.
func recordsOf(decoded any) []map[string]any {
	switch typed := decoded.(type) {
	case map[string]any:
		return []map[string]any{typed}
	case []any:
		records := make([]map[string]any, 0, len(typed))
		for _, item := range typed {
			if record, ok := item.(map[string]any); ok {
				records = append(records, record)
			}
		}
		return records
	default:
		return nil
	}
}

// isSingle reports whether a value renders as a JSON object rather than an
// array, so a projected result keeps the shape the unprojected one had. The
// Go type decides, not the marshalled bytes: a nil slice marshals to "null",
// which would otherwise be mistaken for a single object and turn an empty
// collection into null instead of [].
func isSingle(value any) bool {
	v := reflect.ValueOf(value)
	for v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface {
		if v.IsNil() {
			return true
		}
		v = v.Elem()
	}
	return v.Kind() != reflect.Slice && v.Kind() != reflect.Array
}

// joinBytes concatenates encoded objects with a separator.
func joinBytes(parts [][]byte, sep string) string {
	strs := make([]string, 0, len(parts))
	for _, part := range parts {
		strs = append(strs, string(part))
	}
	return strings.Join(strs, sep)
}

// writeLine emits a payload with exactly one trailing newline.
func writeLine(w io.Writer, raw []byte) error {
	if _, err := w.Write(raw); err != nil {
		return err
	}
	_, err := w.Write([]byte("\n"))
	return err
}

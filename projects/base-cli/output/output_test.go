package output

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/duplicateguid/network-atlas/projects/base-cli/ui"
)

// fixedNow is the clock every relative timestamp in these tests is measured
// against.
var fixedNow = time.Date(2026, 9, 28, 12, 0, 0, 0, time.UTC)

const (
	longID  = "abcdefghijklmnopqrstuvwxyz"
	shortID = "short"
	// shortenedLongID is longID as a narrow table shows it.
	shortenedLongID = ellipsis + "opqrstuvwxyz"
)

type widget struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Updated string   `json:"updated,omitempty"`
	Tags    []string `json:"tags,omitempty"`
	Active  bool     `json:"active"`
	Count   float64  `json:"count"`
	Extra   string   `json:"extra,omitempty"`
}

var widgetColumns = []Column{
	{Field: "id", Kind: KindID},
	{Field: "name"},
	{Field: "updated", Kind: KindTime},
}

func sampleWidgets() []widget {
	return []widget{
		{ID: longID, Name: "alpha", Updated: "2026-09-28T11:00:00Z", Tags: []string{"a", "b"}, Active: true, Count: 3, Extra: "x"},
		{ID: shortID, Name: "beta", Count: 1.5},
	}
}

func render(t *testing.T, r *Renderer, item bool, value any, cols []Column) string {
	t.Helper()
	var buf bytes.Buffer
	r.Out = &buf
	if r.Now == nil {
		r.Now = func() time.Time { return fixedNow }
	}
	var err error
	if item {
		err = r.RenderItem(value, cols)
	} else {
		err = r.Render(value, cols)
	}
	if err != nil {
		t.Fatalf("render error = %v", err)
	}
	return buf.String()
}

func TestRender(t *testing.T) {
	tests := []struct {
		name     string
		renderer Renderer
		value    any
		cols     []Column
		want     string
	}{
		{
			name:  "table abbreviates ids and ages timestamps",
			value: sampleWidgets(),
			cols:  widgetColumns,
			want: "ID             NAME   UPDATED\n" +
				shortenedLongID + "  alpha  1h ago\n" +
				"short          beta   \n",
		},
		{
			name:     "wide shows ids and timestamps verbatim",
			renderer: Renderer{Wide: true},
			value:    sampleWidgets()[:1],
			cols:     widgetColumns,
			want: "ID                          NAME   UPDATED\n" +
				longID + "  alpha  2026-09-28T11:00:00Z\n",
		},
		{
			name:     "fields reorders, is case-insensitive and reaches undeclared fields",
			renderer: Renderer{Fields: []string{"NAME", "count"}},
			value:    sampleWidgets(),
			cols:     widgetColumns,
			want:     "NAME   COUNT\nalpha  3\nbeta   1.5\n",
		},
		{
			name:  "json is verbatim without fields",
			value: sampleWidgets()[1:],
			cols:  widgetColumns,
			renderer: Renderer{
				JSON: true,
			},
			want: `[{"id":"short","name":"beta","active":false,"count":1.5}]` + "\n",
		},
		{
			name:     "json with fields keeps the requested order and fills gaps with null",
			renderer: Renderer{JSON: true, Fields: []string{"updated", "id"}},
			value:    sampleWidgets(),
			cols:     widgetColumns,
			want:     `[{"updated":"2026-09-28T11:00:00Z","id":"` + longID + `"},{"updated":null,"id":"short"}]` + "\n",
		},
		{
			name:     "json projection of an empty nil slice stays an array",
			renderer: Renderer{JSON: true, Fields: []string{"id"}},
			value:    []widget(nil),
			cols:     widgetColumns,
			want:     "[]\n",
		},
		{
			name:  "no columns renders nothing",
			value: sampleWidgets(),
			cols:  nil,
			want:  "",
		},
		{
			name:  "a scalar has no records but still renders headings",
			value: 42,
			cols:  []Column{{Field: "x", Header: "custom"}},
			want:  "CUSTOM\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := tt.renderer
			if got := render(t, &r, false, tt.value, tt.cols); got != tt.want {
				t.Errorf("Render() =\n%q\nwant\n%q", got, tt.want)
			}
		})
	}
}

func TestRenderItem(t *testing.T) {
	item := sampleWidgets()[0]
	tests := []struct {
		name     string
		renderer Renderer
		value    any
		cols     []Column
		want     string
	}{
		{
			name:  "vertical detail view",
			value: item,
			cols:  append(widgetColumns, Column{Field: "tags", Kind: KindList}, Column{Field: "active", Kind: KindBool}),
			want: "ID       " + shortenedLongID + "\n" +
				"NAME     alpha\n" +
				"UPDATED  1h ago\n" +
				"TAGS     a, b\n" +
				"ACTIVE   yes\n",
		},
		{
			name:     "json of a single item is an object",
			renderer: Renderer{JSON: true, Fields: []string{"name"}},
			value:    &item,
			cols:     widgetColumns,
			want:     `{"name":"alpha"}` + "\n",
		},
		{
			name:     "json projection of a nil pointer is null",
			renderer: Renderer{JSON: true, Fields: []string{"name"}},
			value:    (*widget)(nil),
			cols:     widgetColumns,
			want:     "null\n",
		},
		{
			name:  "a value with no records renders nothing",
			value: []widget{},
			cols:  widgetColumns,
			want:  "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := tt.renderer
			if got := render(t, &r, true, tt.value, tt.cols); got != tt.want {
				t.Errorf("RenderItem() =\n%q\nwant\n%q", got, tt.want)
			}
		})
	}
}

func TestRender_KnownFieldsOpenAMapResult(t *testing.T) {
	empty := []map[string]any{}
	sparse := []map[string]any{{"id": "w1"}}
	for _, value := range []any{empty, sparse} {
		out := &bytes.Buffer{}
		r := &Renderer{Out: out, JSON: true, Fields: []string{"id", "Owner"}, KnownFields: []string{"owner"}}
		if err := r.Render(value, widgetColumns); err != nil {
			t.Fatalf("Render(%v) = %v", value, err)
		}
	}
	r := &Renderer{Out: &bytes.Buffer{}, Fields: []string{"bogus"}, KnownFields: []string{"owner", "ID"}}
	err := r.Render(empty, widgetColumns)
	if want := `unknown field "bogus": known fields are ID, name, owner, updated`; err == nil || err.Error() != want {
		t.Fatalf("err = %v, want %q", err, want)
	}
}

func TestRender_Errors(t *testing.T) {
	tests := []struct {
		name    string
		fields  []string
		value   any
		wantErr string
	}{
		{"unknown field lists the declared ones", []string{"bogus"}, sampleWidgets(), `unknown field "bogus": known fields are id, name, updated`},
		{"unencodable value", nil, make(chan int), "could not encode the result"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, item := range []bool{false, true} {
				r := &Renderer{Out: &bytes.Buffer{}, Fields: tt.fields}
				var err error
				if item {
					err = r.RenderItem(tt.value, widgetColumns)
				} else {
					err = r.Render(tt.value, widgetColumns)
				}
				if err == nil {
					t.Fatalf("item=%v: expected an error", item)
				}
				if !strings.Contains(err.Error(), tt.wantErr) {
					t.Errorf("item=%v: error = %q, want it to contain %q", item, err, tt.wantErr)
				}
			}
		})
	}
}

type failingWriter struct{ failAfter int }

var errWrite = errors.New("write failed")

func (w *failingWriter) Write(p []byte) (int, error) {
	if w.failAfter <= 0 {
		return 0, errWrite
	}
	w.failAfter--
	return len(p), nil
}

func TestRender_WriteErrors(t *testing.T) {
	tests := []struct {
		name string
		json bool
		item bool
		ok   int
	}{
		{"json payload", true, false, 0},
		{"json newline", true, false, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := &Renderer{Out: &failingWriter{failAfter: tt.ok}, JSON: tt.json}
			if err := r.Render(sampleWidgets(), widgetColumns); !errors.Is(err, errWrite) {
				t.Errorf("Render() error = %v, want %v", err, errWrite)
			}
		})
	}
	plainTable := writePlainTable(&failingWriter{}, []string{"A"}, [][]string{{"x"}})
	plainVertical := writePlainVertical(&failingWriter{}, []string{"A"}, []string{"x"})
	if plainTable == nil || plainVertical == nil {
		t.Errorf("plain writers swallowed a flush error: table=%v vertical=%v", plainTable, plainVertical)
	}
	palette := ui.ColorPalette()
	for i := 0; i < 2; i++ {
		err := writeColorTable(&failingWriter{failAfter: i}, palette, widgetColumns[:1], []string{"ID"}, [][]string{{"x"}})
		if !errors.Is(err, errWrite) {
			t.Errorf("writeColorTable(failAfter=%d) error = %v, want %v", i, err, errWrite)
		}
	}
	if err := writeColorVertical(&failingWriter{}, palette, widgetColumns[:1], []string{"ID"}, []string{"x"}); !errors.Is(err, errWrite) {
		t.Errorf("writeColorVertical() error = %v, want %v", err, errWrite)
	}
}

func TestRenderer_ZeroValue(t *testing.T) {
	var r Renderer
	if err := r.Render(sampleWidgets(), widgetColumns); err != nil {
		t.Fatalf("zero-value Render() error = %v", err)
	}
	if r.now().IsZero() {
		t.Error("zero-value renderer has no clock")
	}
	if r.Palette().Enabled() {
		t.Error("zero-value renderer (io.Discard) must not colour")
	}
}

func TestWriteColorTable_AlignsLikeTabwriter(t *testing.T) {
	palette := ui.ColorPalette()
	cols := []Column{{Field: "id", Kind: KindID}, {Field: "state", Accent: true}, {Field: "result", Classify: classifyResult}}
	headings := []string{"ID", "STATE", "RESULT"}
	rows := [][]string{{"a1", "open", "ok"}, {"b22", "closed", "bad"}, {"c", "x"}}
	var buf bytes.Buffer
	if err := writeColorTable(&buf, palette, cols, headings, rows); err != nil {
		t.Fatalf("writeColorTable() error = %v", err)
	}
	var plain bytes.Buffer
	if err := writePlainTable(&plain, headings, rows); err != nil {
		t.Fatalf("writePlainTable() error = %v", err)
	}
	if got := stripANSI(buf.String()); got != plain.String() {
		t.Errorf("coloured table, stripped =\n%q\nwant the plain layout\n%q", got, plain.String())
	}
	for _, want := range []string{palette.Header.Render("ID"), palette.Accent.Render("open"), palette.Success.Render("ok"), palette.Fail.Render("bad"), palette.Dim.Render("a1")} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("coloured table missing styled cell %q", want)
		}
	}
}

func TestWriteColorVertical_AlignsLikeTabwriter(t *testing.T) {
	palette := ui.ColorPalette()
	labels := []string{"ID", "DISPLAY NAME"}
	values := []string{"a1", "Me"}
	var buf, plain bytes.Buffer
	if err := writeColorVertical(&buf, palette, widgetColumns[:2], labels, values); err != nil {
		t.Fatalf("writeColorVertical() error = %v", err)
	}
	if err := writePlainVertical(&plain, labels, values); err != nil {
		t.Fatalf("writePlainVertical() error = %v", err)
	}
	if got := stripANSI(buf.String()); got != plain.String() {
		t.Errorf("coloured detail view, stripped = %q, want %q", got, plain.String())
	}
}

func classifyResult(v string) ui.OutcomeClass {
	switch v {
	case "ok":
		return ui.OutcomeSuccess
	case "bad":
		return ui.OutcomeFail
	default:
		return ui.OutcomeNeutral
	}
}

func TestCellStyle(t *testing.T) {
	palette := ui.ColorPalette()
	tests := []struct {
		name  string
		col   Column
		value string
		want  lipgloss.Style
	}{
		{"classify wins", Column{Classify: classifyResult, Accent: true}, "bad", palette.Fail},
		{"neutral classification falls through to accent", Column{Classify: classifyResult, Accent: true}, "meh", palette.Accent},
		{"id is dim", Column{Kind: KindID}, "x", palette.Dim},
		{"time is dim", Column{Kind: KindTime}, "x", palette.Dim},
		{"text is unstyled", Column{Kind: KindText}, "x", lipgloss.NewStyle()},
		{"list is unstyled", Column{Kind: KindList}, "x", lipgloss.NewStyle()},
		{"bool is unstyled", Column{Kind: KindBool}, "x", lipgloss.NewStyle()},
		{"number is unstyled", Column{Kind: KindNumber}, "x", lipgloss.NewStyle()},
		{"unknown kind is unstyled", Column{Kind: Kind(99)}, "x", lipgloss.NewStyle()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got, want := cellStyle(tt.col, tt.value, palette).Render("v"), tt.want.Render("v"); got != want {
				t.Errorf("cellStyle().Render = %q, want %q", got, want)
			}
		})
	}
	if got := rowStyler(nil, nil, palette)(3).Render("v"); got != "v" {
		t.Errorf("rowStyler out of range = %q, want unstyled", got)
	}
}

func TestCell(t *testing.T) {
	r := &Renderer{Now: func() time.Time { return fixedNow }}
	record := map[string]any{
		"Name":   "a\tb\nc",
		"when":   "2026-09-27T12:00:00Z",
		"tags":   []any{"a", "b", "c", "d"},
		"flag":   false,
		"n":      float64(7),
		"long":   strings.Repeat("x", 60),
		"odd":    Kind(3),
		"scalar": "solo",
	}
	tests := []struct {
		name string
		col  Column
		want string
	}{
		{"missing field is empty", Column{Field: "absent"}, ""},
		{"text is sanitised and matched case-insensitively", Column{Field: "name"}, "a b c"},
		{"time ages", Column{Field: "when", Kind: KindTime}, "1d ago"},
		{"list elides", Column{Field: "tags", Kind: KindList}, "a, b, c, +1 more"},
		{"list of a scalar", Column{Field: "scalar", Kind: KindList}, "solo"},
		{"bool", Column{Field: "flag", Kind: KindBool}, "no"},
		{"bool of a non-bool", Column{Field: "scalar", Kind: KindBool}, "solo"},
		{"number", Column{Field: "n", Kind: KindNumber}, "7"},
		{"text truncates at the default width", Column{Field: "long"}, strings.Repeat("x", defaultTextWidth) + ellipsis},
		{"max width overrides", Column{Field: "long", MaxWidth: 5}, "xxxxx" + ellipsis},
		{"unknown kind renders as text", Column{Field: "scalar", Kind: Kind(42)}, "solo"},
		{"non-string scalar", Column{Field: "odd"}, "3"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := r.cell(record, tt.col); got != tt.want {
				t.Errorf("cell() = %q, want %q", got, tt.want)
			}
		})
	}
}

// stripANSI removes SGR escape sequences.
func stripANSI(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == 0x1b {
			for i < len(s) && s[i] != 'm' {
				i++
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

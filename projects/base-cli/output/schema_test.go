package output

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
)

type schemaBase struct {
	Created string `json:"created"`
}

type schemaHidden struct {
	Secret string `json:"secret"`
}

type schemaTagged struct {
	Inner string `json:"inner"`
}

type schemaRecord struct {
	schemaBase
	*schemaHidden
	Nested     schemaTagged `json:"nested"`
	ID         string       `json:"id"`
	Opt        string       `json:"opt,omitempty"`
	Skipped    string       `json:"-"`
	Dash       string       `json:"-,"`
	Untagged   string
	unexported string
}

// unexported is set here only so the field counts as used; encoding/json
// never emits it, which is what TestTypeFields checks.
var _ = schemaRecord{unexported: "never encoded"}

func TestTypeFields(t *testing.T) {
	tests := []struct {
		name string
		typ  reflect.Type
		want []string
	}{
		{name: "struct follows encoding/json", typ: reflect.TypeOf(schemaRecord{}),
			want: []string{"created", "secret", "nested", "id", "opt", "-", "Untagged"}},
		{name: "map has no schema", typ: reflect.TypeOf(map[string]any{}), want: nil},
		{name: "scalar has no schema", typ: reflect.TypeOf(0), want: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := typeFields(tt.typ)
			if strings.Join(got, ",") != strings.Join(tt.want, ",") {
				t.Errorf("typeFields(%v) = %v, want %v", tt.typ, got, tt.want)
			}
		})
	}
}

func TestElementType(t *testing.T) {
	want := reflect.TypeOf(widget{})
	tests := []struct {
		name  string
		value any
	}{
		{name: "struct", value: widget{}},
		{name: "pointer", value: &widget{}},
		{name: "slice", value: []widget{}},
		{name: "slice of pointers", value: []*widget{}},
		{name: "pointer to slice", value: &[]widget{}},
		{name: "array", value: [1]widget{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := elementType(reflect.TypeOf(tt.value)); got != want {
				t.Errorf("elementType(%T) = %v, want %v", tt.value, got, want)
			}
		})
	}
}

func TestKnownFieldNames(t *testing.T) {
	if got := knownFieldNames(nil, nil); len(got) != 0 {
		t.Errorf("knownFieldNames(nil, nil) = %v, want empty", got)
	}
	got := knownFieldNames([]map[string]any{}, []map[string]any{{"Dynamic": 1}})
	if _, ok := got["dynamic"]; !ok || len(got) != 1 {
		t.Errorf("knownFieldNames(records only) = %v, want just dynamic", got)
	}
	got = knownFieldNames([]widget{}, nil)
	for _, name := range []string{"id", "name", "updated", "tags", "active", "count", "extra"} {
		if _, ok := got[name]; !ok {
			t.Errorf("knownFieldNames([]widget{}) missing %q", name)
		}
	}
}

// TestRender_FieldsOnEmptyResult proves a --fields selection valid for the
// element type renders an empty result instead of failing, for every shape
// the result can take.
func TestRender_FieldsOnEmptyResult(t *testing.T) {
	tests := []struct {
		name     string
		value    any
		json     bool
		item     bool
		wantOut  string
		wantHead string
	}{
		{name: "empty slice json", value: []widget{}, json: true, wantOut: "[]\n"},
		{name: "nil slice json", value: []widget(nil), json: true, wantOut: "[]\n"},
		{name: "empty pointer slice json", value: []*widget{}, json: true, wantOut: "[]\n"},
		{name: "empty slice table", value: []widget{}, wantHead: "COUNT"},
		{name: "empty slice item", value: []widget{}, item: true, wantOut: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			r := &Renderer{Out: &buf, JSON: tt.json, Fields: []string{"Count", "id"}}
			var err error
			if tt.item {
				err = r.RenderItem(tt.value, widgetColumns)
			} else {
				err = r.Render(tt.value, widgetColumns)
			}
			if err != nil {
				t.Fatalf("render: %v", err)
			}
			if tt.wantHead != "" {
				if !strings.Contains(strings.ToUpper(buf.String()), tt.wantHead) {
					t.Errorf("output = %q, want a %s heading", buf.String(), tt.wantHead)
				}
				return
			}
			if buf.String() != tt.wantOut {
				t.Errorf("output = %q, want %q", buf.String(), tt.wantOut)
			}
		})
	}
}

// TestRender_FieldsOmittedFromEveryRow proves an omitempty field absent from
// every record is still selectable, rendering as null.
func TestRender_FieldsOmittedFromEveryRow(t *testing.T) {
	var buf bytes.Buffer
	r := &Renderer{Out: &buf, JSON: true, Fields: []string{"id", "extra"}}
	if err := r.Render([]widget{{ID: "w1"}}, widgetColumns); err != nil {
		t.Fatalf("Render: %v", err)
	}
	if got, want := buf.String(), `[{"id":"w1","extra":null}]`+"\n"; got != want {
		t.Errorf("output = %q, want %q", got, want)
	}
}

// TestRender_UnknownFieldOnEmptyResult proves an empty result still rejects
// a field its element type does not have.
func TestRender_UnknownFieldOnEmptyResult(t *testing.T) {
	r := &Renderer{Out: &bytes.Buffer{}, JSON: true, Fields: []string{"bogus"}}
	err := r.Render([]widget{}, widgetColumns)
	if err == nil || !strings.Contains(err.Error(), `unknown field "bogus"`) {
		t.Fatalf("err = %v, want an unknown field error", err)
	}
}

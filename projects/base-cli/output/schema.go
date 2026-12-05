package output

import (
	"reflect"
	"strings"
)

// jsonTagKey is the struct tag encoding/json reads field names from.
const jsonTagKey = "json"

// knownFieldNames is every field --fields may name for value: those present
// in its records, plus every field its Go type would encode. The type matters
// because the records alone under-report — an empty collection has no records
// at all, and an omitempty field absent from every row leaves no key — so a
// valid field would otherwise be rejected only when the data happened to lack
// it. Names are keyed lower-cased, matching --fields' case-insensitivity.
func knownFieldNames(value any, records []map[string]any) map[string]struct{} {
	known := make(map[string]struct{})
	for _, record := range records {
		for name := range record {
			known[strings.ToLower(name)] = struct{}{}
		}
	}
	if value == nil {
		return known
	}
	for _, name := range typeFields(elementType(reflect.TypeOf(value))) {
		known[strings.ToLower(name)] = struct{}{}
	}
	return known
}

// elementType unwraps pointers and one level of slice or array to the type a
// single record is encoded from, so both a []T and a *T resolve to T.
func elementType(t reflect.Type) reflect.Type {
	t = derefType(t)
	if t.Kind() == reflect.Slice || t.Kind() == reflect.Array {
		t = derefType(t.Elem())
	}
	return t
}

// derefType strips any number of pointer levels.
func derefType(t reflect.Type) reflect.Type {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t
}

// typeFields lists the JSON object keys encoding/json would emit for a value
// of type t, following the same rules it does: exported fields only, the json
// tag's name when set, "-" skipped, and untagged embedded structs flattened
// into their parent. A non-struct type — a map, an interface — has no static
// schema and yields nothing.
func typeFields(t reflect.Type) []string {
	if t.Kind() != reflect.Struct {
		return nil
	}
	names := make([]string, 0, t.NumField())
	for i := range t.NumField() {
		names = append(names, structFieldNames(t.Field(i))...)
	}
	return names
}

// structFieldNames is the key, or for an untagged embedded struct the keys,
// that one struct field contributes to its parent's JSON object.
func structFieldNames(field reflect.StructField) []string {
	tag := field.Tag.Get(jsonTagKey)
	if tag == "-" {
		return nil
	}
	name, _, _ := strings.Cut(tag, ",")
	if field.Anonymous && name == "" {
		if embedded := derefType(field.Type); embedded.Kind() == reflect.Struct {
			return typeFields(embedded)
		}
	}
	if !field.IsExported() {
		return nil
	}
	if name == "" {
		name = field.Name
	}
	return []string{name}
}

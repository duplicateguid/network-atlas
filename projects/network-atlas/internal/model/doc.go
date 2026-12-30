// Package model holds the types Network Atlas shares between discovery,
// storage, enrichment and the API, and the interfaces that join those parts.
// It has no behaviour.
//
// JSON conventions, shown in full by testdata/api-fixture.json:
//
//   - Field names are camelCase.
//   - Times are RFC 3339. An unset time is left out.
//   - A list without omitempty is sent as [], never null, so whoever builds a
//     value fills empty lists with a non-nil slice.
//   - MAC addresses are lower case and colon separated.
//   - Identifiers are opaque strings. Nothing parses them.
package model

package output

import (
	"encoding"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"time"
)

// BuildDescribeDoc reflects over v — expected to be a struct, a
// map[string]T, or a pointer to either, typically a conjur-api-go API
// response type or a generic JSON-unmarshaled response — and builds a
// DescribeDoc generically. No command hand-writes its own field-to-label
// mapping; see
// docs/superpowers/specs/2026-09-11-reflective-describe-builder-design.md
// and ADR 0001. Map keys are walked sorted, matching this package's other
// generic map rendering (buildTable, joinScalarCollection) — a caller
// that depends on a response's original field order (e.g. one preserving
// the server's own status/created/updated/deleted/errors ordering) should
// keep printing its original bytes for that case rather than routing it
// through BuildDescribeDoc. Returned warnings, if any, should be surfaced
// to the user (e.g. via cmd.ErrOrStderr()) rather than silently discarded
// — they flag API responses that don't match this builder's oneOf
// assumptions, without losing any data.
func BuildDescribeDoc(v any) (*DescribeDoc, []string) {
	rv := reflect.ValueOf(v)
	if !rv.IsValid() || (rv.Kind() == reflect.Ptr && rv.IsNil()) {
		return &DescribeDoc{}, nil
	}
	for rv.Kind() == reflect.Ptr {
		rv = rv.Elem()
	}
	switch rv.Kind() {
	case reflect.Struct:
		fields, groups, tables, warnings := walkTop(rv)
		return &DescribeDoc{Fields: fields, Groups: groups, Tables: tables}, warnings
	case reflect.Map:
		fields, groups, tables, warnings := walkTopMap(rv)
		return &DescribeDoc{Fields: fields, Groups: groups, Tables: tables}, warnings
	default:
		return &DescribeDoc{}, nil
	}
}

// walkTopMap is walkTop's counterpart for a top-level map[string]T: each
// key becomes a field/group/table exactly as a struct field would,
// dispatched through describeTopField, with keys visited in sorted order
// for deterministic output.
func walkTopMap(rv reflect.Value) (fields []DescribeField, groups []DescribeGroup, tables []DescribeTable, warnings []string) {
	keys := make([]string, 0, rv.Len())
	for _, k := range rv.MapKeys() {
		keys = append(keys, k.String())
	}
	sort.Strings(keys)

	for _, k := range keys {
		label := humanizeLabel(k)
		field, group, tbs, w := describeTopField(label, rv.MapIndex(reflect.ValueOf(k)))
		if field != nil {
			fields = append(fields, *field)
		}
		if group != nil {
			groups = append(groups, *group)
		}
		tables = append(tables, tbs...)
		warnings = append(warnings, w...)
	}
	return fields, groups, tables, warnings
}

var timeType = reflect.TypeOf(time.Time{})

// fieldLabel returns a struct field's display label — its json tag with
// options stripped, humanized, falling back to the humanized Go field
// name if there's no tag — and whether the field should be skipped
// (json:"-").
func fieldLabel(f reflect.StructField) (label string, skip bool) {
	name := f.Name
	if tag := f.Tag.Get("json"); tag != "" {
		first := strings.Split(tag, ",")[0]
		if first == "-" {
			return "", true
		}
		if first != "" {
			name = first
		}
	}
	return humanizeLabel(name), false
}

// isOneOf reports whether t looks like an OpenAPI oneOf as codegen'd by
// oapi-codegen's "discriminated pointer struct" style: every exported
// field is a pointer-to-struct, and there's more than one such field (a
// struct with exactly one pointer field is just an optional field, not a
// union). Narrowed to pointer-to-struct (rather than pointer-to-anything)
// deliberately: ordinary structs with several independent optional
// scalar-pointer fields (e.g. WorkloadConfiguration) otherwise misfire as
// oneOf unions, producing spurious "multiple oneOf variants populated"
// warnings. Every real union on this API surface has pointer-to-struct
// fields only, so this excludes no genuine union while dropping the false
// positives — an accepted narrowing of the design spec's oneOf definition.
func isOneOf(t reflect.Type) bool {
	count := 0
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		if f.Type.Kind() != reflect.Ptr || f.Type.Elem().Kind() != reflect.Struct {
			return false
		}
		count++
	}
	return count > 1
}

// populatedOneOfFields returns the exported, non-nil pointer field indexes
// of a oneOf struct, and a warning if there's more than one (an API
// response this builder didn't expect a union to allow — the accepted
// "render all populated variants, warn" rule for that case, so no data is
// lost).
func populatedOneOfFields(t reflect.Type, rv reflect.Value) (idx []int, warnings []string) {
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if f.IsExported() && !rv.Field(i).IsNil() {
			idx = append(idx, i)
		}
	}
	if len(idx) > 1 {
		names := make([]string, len(idx))
		for k, i := range idx {
			names[k] = t.Field(i).Name
		}
		warnings = append(warnings, fmt.Sprintf("multiple oneOf variants populated (%s)", strings.Join(names, ", ")))
	}
	return idx, warnings
}

func allExportedIndexes(t reflect.Type) []int {
	var idx []int
	for i := 0; i < t.NumField(); i++ {
		if t.Field(i).IsExported() {
			idx = append(idx, i)
		}
	}
	return idx
}

// exportedFieldIndexes returns the field indexes walkTop/flattenGroup
// should process: the populated variant(s) of a oneOf struct, or every
// exported field otherwise.
func exportedFieldIndexes(t reflect.Type, rv reflect.Value) (idx []int, warnings []string) {
	if isOneOf(t) {
		return populatedOneOfFields(t, rv)
	}
	return allExportedIndexes(t), nil
}

// walkTop walks rv's exported fields — or, if rv's type is itself a
// oneOf, its resolved populated variant(s) — into top-level
// Fields/Groups/Tables.
func walkTop(rv reflect.Value) (fields []DescribeField, groups []DescribeGroup, tables []DescribeTable, warnings []string) {
	t := rv.Type()
	idx, warns := exportedFieldIndexes(t, rv)
	warnings = append(warnings, warns...)

	for _, i := range idx {
		sf := t.Field(i)
		label, skip := fieldLabel(sf)
		if skip {
			continue
		}
		if embedded, ok := promotedStruct(sf, rv.Field(i)); ok {
			if embedded.IsValid() {
				f, g, tbs, w := walkTop(embedded)
				fields = append(fields, f...)
				groups = append(groups, g...)
				tables = append(tables, tbs...)
				warnings = append(warnings, w...)
			}
			continue
		}
		field, group, tbs, w := describeTopField(label, rv.Field(i))
		if field != nil {
			fields = append(fields, *field)
		}
		if group != nil {
			groups = append(groups, *group)
		}
		tables = append(tables, tbs...)
		warnings = append(warnings, w...)
	}
	return fields, groups, tables, warnings
}

// promotedStruct reports whether sf is an embedded struct whose fields, as
// in encoding/json, count as the outer struct's own (e.g. an API response
// type embedding the request type it extends) rather than as a group of
// their own, and returns that struct. It's invalid for a nil embedded
// pointer, which JSON leaves out and so is shown as nothing.
func promotedStruct(sf reflect.StructField, fv reflect.Value) (reflect.Value, bool) {
	if !sf.Anonymous || strings.Split(sf.Tag.Get("json"), ",")[0] != "" {
		return reflect.Value{}, false
	}
	if fv.Kind() == reflect.Ptr {
		if fv.Type().Elem().Kind() != reflect.Struct {
			return reflect.Value{}, false
		}
		return fv.Elem(), true
	}
	return fv, fv.Kind() == reflect.Struct
}

// unwrapInterface dereferences fv one level if it's an interface value —
// the shape reflect.Value.MapIndex/Index returns for a map[string]any or
// []any element, e.g. from encoding/json.Unmarshal into an any. Every
// Kind()-based dispatch in this file needs the concrete dynamic kind
// underneath (string, float64, map[string]any, []any, ...), which a
// reflect.Interface-kinded value would never match.
func unwrapInterface(v reflect.Value) reflect.Value {
	if v.IsValid() && v.Kind() == reflect.Interface {
		return v.Elem()
	}
	return v
}

// leafValue reports whether fv is a "leaf" value this builder can render
// directly as a single string — a *time.Time/time.Time, a nil pointer, a
// Stringer/TextMarshaler, or a plain scalar — and if so, that string. ok
// is false for struct/slice/array/map values that need further walking.
// A nil pointer or an empty string is "-", so a field with no value still
// reads as one.
func leafValue(fv reflect.Value) (value string, ok bool) {
	fv = unwrapInterface(fv)
	if !fv.IsValid() {
		return "-", true
	}
	if fv.Type() == reflect.PointerTo(timeType) {
		if fv.IsNil() {
			return "-", true
		}
		return fv.Elem().Interface().(time.Time).Format(time.RFC3339), true
	}
	if fv.Type() == timeType {
		return fv.Interface().(time.Time).Format(time.RFC3339), true
	}
	if fv.Kind() == reflect.Ptr {
		if fv.IsNil() {
			return "-", true
		}
		fv = fv.Elem()
	}
	if fv.CanInterface() {
		if s, isStr := fv.Interface().(fmt.Stringer); isStr {
			return s.String(), true
		}
		if tm, isTM := fv.Interface().(encoding.TextMarshaler); isTM {
			if b, err := tm.MarshalText(); err == nil {
				return string(b), true
			}
		}
	}
	switch fv.Kind() {
	case reflect.Struct, reflect.Slice, reflect.Array, reflect.Map:
		return "", false
	case reflect.String:
		if fv.Len() == 0 {
			return "-", true
		}
		return fv.String(), true
	default:
		return fmt.Sprintf("%v", fv.Interface()), true
	}
}

// describeTopField renders a single top-level (or resolved-oneOf-variant)
// field: leaf values first (Task 2), then struct/slice/map (Task 3).
func describeTopField(label string, fv reflect.Value) (field *DescribeField, group *DescribeGroup, tables []DescribeTable, warnings []string) {
	fv = unwrapInterface(fv)
	if v, ok := leafValue(fv); ok {
		return &DescribeField{Label: label, Value: v}, nil, nil, nil
	}

	deref := fv
	if deref.Kind() == reflect.Ptr {
		deref = deref.Elem()
	}

	switch deref.Kind() {
	case reflect.Struct:
		gfields, gtables, warns := flattenGroup(deref, label)
		if len(gfields) == 0 {
			if deref.CanInterface() {
				if jm, ok := deref.Interface().(json.Marshaler); ok {
					if b, err := jm.MarshalJSON(); err == nil && string(b) != "null" {
						return &DescribeField{Label: label, Value: string(b)}, nil, gtables, warns
					}
				}
			}
			return nil, nil, gtables, warns
		}
		return nil, &DescribeGroup{Label: label, Fields: gfields}, gtables, warns
	case reflect.Slice, reflect.Array, reflect.Map:
		if tbl, ok := buildTable(label, deref); ok {
			return nil, nil, []DescribeTable{*tbl}, nil
		}
		return &DescribeField{Label: label, Value: joinScalarCollection(deref)}, nil, nil, nil
	}
	return nil, nil, nil, nil
}

// flattenGroup walks a nested struct (the contents of a DescribeGroup,
// which can't itself contain sub-groups — DescribeGroup only has Fields)
// and flattens every scalar-ish descendant into one Fields list. Any
// slice/map-of-struct found while flattening becomes its own
// DescribeTable, hoisted to the document's top-level Tables rather than
// nested — matching how DescribeDoc has no nested-table representation.
func flattenGroup(rv reflect.Value, label string) (fields []DescribeField, tables []DescribeTable, warnings []string) {
	t := rv.Type()
	idx, warns := exportedFieldIndexes(t, rv)
	if label != "" {
		for i := range warns {
			warns[i] = label + ": " + warns[i]
		}
	}
	warnings = append(warnings, warns...)

	for _, i := range idx {
		sf := t.Field(i)
		label, skip := fieldLabel(sf)
		if skip {
			continue
		}
		fv := rv.Field(i)

		if v, ok := leafValue(fv); ok {
			fields = append(fields, DescribeField{Label: label, Value: v})
			continue
		}

		deref := fv
		if deref.Kind() == reflect.Ptr {
			deref = deref.Elem()
		}

		switch deref.Kind() {
		case reflect.Struct:
			sub, subTables, w := flattenGroup(deref, label)
			if len(sub) == 0 {
				if deref.CanInterface() {
					if jm, ok := deref.Interface().(json.Marshaler); ok {
						if b, err := jm.MarshalJSON(); err == nil && string(b) != "null" {
							fields = append(fields, DescribeField{Label: label, Value: string(b)})
						}
					}
				}
				tables = append(tables, subTables...)
				warnings = append(warnings, w...)
				continue
			}
			fields = append(fields, sub...)
			tables = append(tables, subTables...)
			warnings = append(warnings, w...)
		case reflect.Slice, reflect.Array, reflect.Map:
			if tbl, ok := buildTable(label, deref); ok {
				tables = append(tables, *tbl)
			} else {
				fields = append(fields, DescribeField{Label: label, Value: joinScalarCollection(deref)})
			}
		}
	}
	return fields, tables, warnings
}

// elemStructType reports whether t (a slice/array element type or map
// value type) is struct-shaped, directly or one level under a pointer —
// the signal for rendering a DescribeTable instead of a joined scalar
// field.
func elemStructType(t reflect.Type) (structType reflect.Type, isStruct bool) {
	if t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	if t.Kind() == reflect.Struct {
		return t, true
	}
	return nil, false
}

// structFieldHeaders returns the humanized labels of t's exported,
// non-json:"-" fields, in declaration order — the header row for a
// DescribeTable built from a slice/map of this struct type.
func structFieldHeaders(t reflect.Type) []string {
	var headers []string
	for i := 0; i < t.NumField(); i++ {
		sf := t.Field(i)
		if !sf.IsExported() {
			continue
		}
		label, skip := fieldLabel(sf)
		if skip {
			continue
		}
		headers = append(headers, label)
	}
	return headers
}

// structFieldRow renders rv (a struct value, already dereferenced from any
// pointer) as one DescribeTable row: each exported field's leaf value, in
// declaration order — matching structFieldHeaders. A non-leaf field (a
// nested struct/slice/map inside a table cell) renders via fmt.Sprintf, in
// keeping with the "one level deep only" rule — this builder doesn't
// recurse inside table cells.
func structFieldRow(rv reflect.Value) []string {
	t := rv.Type()
	var row []string
	for i := 0; i < t.NumField(); i++ {
		sf := t.Field(i)
		if !sf.IsExported() {
			continue
		}
		_, skip := fieldLabel(sf)
		if skip {
			continue
		}
		fv := rv.Field(i)
		if v, ok := leafValue(fv); ok {
			row = append(row, v)
			continue
		}

		deref := fv
		if deref.Kind() == reflect.Ptr {
			deref = deref.Elem()
		}

		switch deref.Kind() {
		case reflect.Slice, reflect.Array, reflect.Map:
			row = append(row, joinScalarCollection(deref))
		default:
			row = append(row, fmt.Sprintf("%v", deref.Interface()))
		}
	}
	return row
}

// buildTable renders a slice or map field as a DescribeTable when its
// element/value type is struct-shaped, or reports that it isn't (ok is
// false) so the caller falls back to a joined scalar field.
func buildTable(label string, fv reflect.Value) (tbl *DescribeTable, ok bool) {
	switch fv.Kind() {
	case reflect.Slice, reflect.Array:
		structType, isStruct := elemStructType(fv.Type().Elem())
		if !isStruct {
			return nil, false
		}
		headers := structFieldHeaders(structType)
		var rows [][]string
		for i := 0; i < fv.Len(); i++ {
			ev := fv.Index(i)
			if ev.Kind() == reflect.Ptr {
				if ev.IsNil() {
					continue
				}
				ev = ev.Elem()
			}
			rows = append(rows, structFieldRow(ev))
		}
		return &DescribeTable{Label: label, Headers: headers, Rows: rows}, true
	case reflect.Map:
		structType, isStruct := elemStructType(fv.Type().Elem())
		if !isStruct {
			return nil, false
		}
		headers := append([]string{label}, structFieldHeaders(structType)...)
		keys := make([]string, 0, fv.Len())
		for _, k := range fv.MapKeys() {
			keys = append(keys, k.String())
		}
		sort.Strings(keys)
		var rows [][]string
		for _, k := range keys {
			ev := fv.MapIndex(reflect.ValueOf(k))
			if ev.Kind() == reflect.Ptr {
				if ev.IsNil() {
					continue
				}
				ev = ev.Elem()
			}
			rows = append(rows, append([]string{k}, structFieldRow(ev)...))
		}
		return &DescribeTable{Label: label, Headers: headers, Rows: rows}, true
	}
	return nil, false
}

// joinScalarCollection renders a slice/map of plain scalars as a single
// comma-joined string: each slice element via leafValue, or each map
// entry as "key=value" sorted by key — matching the original
// hand-written joinOrDash/formatStringMap helpers this builder replaces.
// Nested values are rendered by mapEntries and collectionItem.
func joinScalarCollection(fv reflect.Value) string {
	switch fv.Kind() {
	case reflect.Slice, reflect.Array:
		if fv.Len() == 0 {
			return "-"
		}
		parts := make([]string, fv.Len())
		for i := 0; i < fv.Len(); i++ {
			parts[i] = collectionItem(fv.Index(i))
		}
		return joinOrDash(parts)
	case reflect.Map:
		if fv.Len() == 0 {
			return "-"
		}
		return joinOrDash(mapEntries("", fv))
	}
	return "-"
}

// mapEntries renders m's entries as "key=value", sorted by key. A nested
// map's entries follow in place under dotted keys
// (identity.token_app_property=...), so data like an authenticator's
// configuration reads as its keys and values, not in Go's map[...] syntax.
func mapEntries(prefix string, m reflect.Value) []string {
	keys := make([]string, 0, m.Len())
	for _, k := range m.MapKeys() {
		keys = append(keys, k.String())
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		ev := unwrapInterface(m.MapIndex(reflect.ValueOf(k)))
		if ev.Kind() == reflect.Map && ev.Len() > 0 {
			parts = append(parts, mapEntries(prefix+k+".", ev)...)
			continue
		}
		parts = append(parts, fmt.Sprintf("%s%s=%s", prefix, k, collectionItem(ev)))
	}
	return parts
}

// collectionItem renders one element of a joined collection: a leaf via
// leafValue, anything else (e.g. a list inside a map) as compact JSON, as
// plain.go's stringifyPlainValue does.
func collectionItem(v reflect.Value) string {
	if s, ok := leafValue(v); ok {
		return s
	}
	if b, err := json.Marshal(v.Interface()); err == nil {
		return string(b)
	}
	return fmt.Sprintf("%v", v.Interface())
}

// joinOrDash joins parts with ", ", or "-" if parts is empty — the shared
// tail of every "render this collection as one line" path in this
// package (reflection-based here, type-switch-based in plain.go's
// stringifyPlainValue), so the two don't each restate the same
// empty-collection convention independently.
func joinOrDash(parts []string) string {
	if len(parts) == 0 {
		return "-"
	}
	return strings.Join(parts, ", ")
}

package output

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"

	"github.com/spf13/cobra"
)

// PlainList renders data (expected to be a slice, e.g. a list command's
// results) as classic list-style textual output: a list of scalars (e.g.
// []string) prints one per line; a list of multi-field objects prints as a
// padding-aligned table of its scalar fields, with each nested-object
// field rendered as an indented, unpadded sub-row directly below its
// record (recursing for deeper nesting) — so no printed field ever
// contains the column delimiter, unlike embedding a JSON-serialized nested
// object inline would, and a long nested value can never stretch an
// unrelated top-level column. Single-object/generic-map data doesn't go
// through here — see BuildDescribeDoc/Describe for that case, which this
// builder's reflection-based report has superseded.
func PlainList(cmd *cobra.Command, data any) error {
	v := reflect.ValueOf(data)
	for v.IsValid() && (v.Kind() == reflect.Ptr || v.Kind() == reflect.Interface) {
		if v.IsNil() {
			cmd.Println()
			return nil
		}
		v = v.Elem()
	}

	if !v.IsValid() {
		cmd.Println()
		return nil
	}

	if v.Kind() != reflect.Slice && v.Kind() != reflect.Array {
		cmd.Println(sanitizeText(fmt.Sprint(data)))
		return nil
	}

	if v.Len() == 0 {
		return nil
	}

	allScalar := true
	for i := 0; i < v.Len(); i++ {
		if !isPlainListScalar(v.Index(i).Interface()) {
			allScalar = false
			break
		}
	}
	if allScalar {
		for i := 0; i < v.Len(); i++ {
			cmd.Println(sanitizeText(fmt.Sprint(v.Index(i).Interface())))
		}
		return nil
	}

	items := make([]map[string]any, v.Len())
	scalarRows := make([]any, v.Len())
	for i := 0; i < v.Len(); i++ {
		m, err := flattenToMap(v.Index(i).Interface())
		if err != nil {
			return err
		}
		items[i] = m
		scalarRows[i] = scalarOnly(m)
	}

	columns := deriveColumns(scalarRows)

	headers := make([]string, len(columns))
	for i, c := range columns {
		headers[i] = humanizeLabel(c)
	}

	rowValues := make([][]string, len(items))
	widths := make([]int, len(columns))
	for i, h := range headers {
		widths[i] = len(h)
	}
	for ri, m := range items {
		values := make([]string, len(columns))
		for i, c := range columns {
			// A key can be a genuine scalar in most records but nested
			// (or an empty array, which scalarOnly's own per-record check
			// also treats as scalar) in the record that made deriveColumns
			// pick it up as a column at all. Re-check nestedness per
			// record here, not just once globally, so a genuinely nested
			// value never gets flattened into this column just because
			// some other record's value for the same key happened to be
			// scalar-shaped — it stays excluded and renders as a sub-row
			// below instead, same as scalarOnly already treats it.
			if val, ok := m[c]; ok && !isNestedMap(val) && !isNestedObjectArray(val) {
				values[i] = stringifyPlainValue(val)
			}
			if len(values[i]) > widths[i] {
				widths[i] = len(values[i])
			}
		}
		rowValues[ri] = values
	}

	// Cap each column at its fair share of the terminal width: a column
	// whose natural (widest-cell) width already fits stays exactly that
	// tight — small lists of short fields (the common case) don't get
	// artificially stretched. A column that would exceed its share (one
	// long outlier value, e.g. a resource with unusually many annotations)
	// gets capped, and its cells wrap onto multiple lines instead of
	// stretching every row — and every OTHER column — to that outlier's
	// width.
	capWidth := terminalWidth()/len(columns) - 2
	if capWidth < minColumnWidth {
		capWidth = minColumnWidth
	}
	for i := range widths {
		if widths[i] > capWidth {
			widths[i] = capWidth
		}
	}

	var b strings.Builder
	writeWrappedPlainRow(&b, headers, widths)
	for ri, m := range items {
		writeWrappedPlainRow(&b, rowValues[ri], widths)

		nestedKeys := make([]string, 0)
		for k, val := range m {
			if isNestedMap(val) || isNestedObjectArray(val) {
				nestedKeys = append(nestedKeys, k)
			}
		}
		sort.Strings(nestedKeys)
		for _, k := range nestedKeys {
			label := humanizeLabel(k)
			switch val := m[k].(type) {
			case map[string]any:
				writeNestedPlainSubRows(&b, label, val)
			case []any:
				// A nested object array (e.g. a resource's "permissions"
				// list) renders as one sub-row per element, same label
				// repeated — each element is itself object-shaped, so it
				// gets the same field-by-field sub-row treatment a single
				// nested object would, just once per array entry.
				for _, item := range val {
					if obj, ok := item.(map[string]any); ok {
						writeNestedPlainSubRows(&b, label, obj)
					}
				}
			}
		}

		// A blank line separates every record from the next — not just
		// ones with nested sub-rows — so records stay visually distinct
		// in a long listing (e.g. conjur list -i --plain) regardless of
		// whether a given record happened to have nested fields.
		if ri < len(items)-1 {
			b.WriteByte('\n')
		}
	}

	cmd.Print(sanitizeText(b.String()))
	return nil
}

// writePaddedPlainRow writes cells left-justified and padded to width[i]+2
// (a 2-space gutter, matching this package's other table-like renderers),
// except the last cell, which is never padded so lines carry no trailing
// whitespace. Column widths are precomputed across the whole header+data
// block so header and every record's row stay aligned to each other.
func writePaddedPlainRow(b *strings.Builder, cells []string, widths []int) {
	for i, c := range cells {
		if i == len(cells)-1 {
			b.WriteString(c)
			continue
		}
		b.WriteString(c)
		for pad := widths[i] + 2 - len(c); pad > 0; pad-- {
			b.WriteByte(' ')
		}
	}
	b.WriteByte('\n')
}

// writeWrappedPlainRow is writePaddedPlainRow's multiline-aware
// counterpart: each cell is soft-wrapped to widths[i] first (via wrapCell,
// the same per-column wrapping renderTable uses for --output table), so a
// value wider than its column's cap prints on extra lines instead of
// stretching that column past the cap. Every column still lines up across
// all of a row's wrapped lines, including columns whose own cell didn't
// need to wrap (they just print blank on the extra lines).
func writeWrappedPlainRow(b *strings.Builder, cells []string, widths []int) {
	cellLines := make([][]string, len(cells))
	maxLines := 1
	for i, c := range cells {
		lines := strings.Split(wrapCell(c, widths[i]), "\n")
		for j, l := range lines {
			lines[j] = strings.TrimRight(l, " ")
		}
		cellLines[i] = lines
		if len(lines) > maxLines {
			maxLines = len(lines)
		}
	}
	for line := 0; line < maxLines; line++ {
		row := make([]string, len(cells))
		for i := range cells {
			if line < len(cellLines[i]) {
				row[i] = cellLines[i][line]
			}
		}
		writePaddedPlainRow(b, row, widths)
	}
}

// writeNestedPlainSubRows emits an indented sub-row for a nested-object
// field: its own scalar fields, sorted by key, each rendered as "Label:
// value" and joined by a single literal tab (deliberately unpadded —
// unlike the header/data rows above, a nested value's width must never
// influence those columns' widths, e.g. a long JWKS URI shouldn't stretch
// an unrelated Created At column). The per-field label is necessary here,
// unlike the top-level header row: a nested group can have several sibling
// fields (e.g. JWT's signature algorithm, TTLs, key type) on one tab-joined
// line with no header row of its own to name them. Labeled with the
// dotted, humanized path from the top-level field; recurses for
// further-nested objects (and nested object arrays, one sub-row per
// element) so arbitrary depth stays parseable.
func writeNestedPlainSubRows(b *strings.Builder, label string, m map[string]any) {
	scalarKeys := make([]string, 0, len(m))
	nestedKeys := make([]string, 0)
	for k, val := range m {
		if isNestedMap(val) || isNestedObjectArray(val) {
			nestedKeys = append(nestedKeys, k)
		} else {
			scalarKeys = append(scalarKeys, k)
		}
	}
	sort.Strings(scalarKeys)

	values := make([]string, len(scalarKeys))
	for i, k := range scalarKeys {
		values[i] = humanizeLabel(k) + ": " + stringifyPlainValue(m[k])
	}
	writeWrappedPlainCells(b, "  "+label, values)

	sort.Strings(nestedKeys)
	for _, k := range nestedKeys {
		nestedLabel := label + "." + humanizeLabel(k)
		switch val := m[k].(type) {
		case map[string]any:
			writeNestedPlainSubRows(b, nestedLabel, val)
		case []any:
			for _, item := range val {
				if obj, ok := item.(map[string]any); ok {
					writeNestedPlainSubRows(b, nestedLabel, obj)
				}
			}
		}
	}
}

// writeWrappedPlainCells greedily packs label followed by values onto a
// tab-joined line, starting a new line (indented to match label, with no
// tab before the first value on that line) whenever appending the next
// value would exceed the terminal width — but only once the current line
// already holds at least one value, so a single overlong value is never
// split mid-string; it's simply left to overflow on its own line. This
// keeps every printed value intact even when the terminal is too narrow
// for the full record, instead of the terminal itself hard-wrapping a URL
// at an arbitrary column.
func writeWrappedPlainCells(b *strings.Builder, label string, values []string) {
	width := terminalWidth()
	line := []string{label}
	for _, v := range values {
		candidate := strings.Join(append(append([]string{}, line...), v), "\t")
		if len(candidate) > width && len(line) > 1 {
			b.WriteString(strings.Join(line, "\t"))
			b.WriteByte('\n')
			line = []string{"  " + v}
			continue
		}
		line = append(line, v)
	}
	b.WriteString(strings.Join(line, "\t"))
	b.WriteByte('\n')
}

// scalarOnly returns a shallow copy of m with any nested-object fields
// and nested-object-array fields removed, for column derivation: both are
// rendered as sub-rows, never as their own column.
func scalarOnly(m map[string]any) map[string]any {
	sm := make(map[string]any, len(m))
	for k, val := range m {
		if isNestedMap(val) || isNestedObjectArray(val) {
			continue
		}
		sm[k] = val
	}
	return sm
}

func isNestedMap(val any) bool {
	_, ok := val.(map[string]any)
	return ok
}

// isNestedObjectArray reports whether val is a []any whose elements are
// themselves objects (e.g. a resource's "permissions" field, a list of
// {role, privilege} records) — as opposed to a plain scalar array (e.g.
// "annotations": []). Only the first element is checked: these arrays
// come from a single API field, so they're homogeneous in practice.
func isNestedObjectArray(val any) bool {
	arr, ok := val.([]any)
	if !ok || len(arr) == 0 {
		return false
	}
	_, ok = arr[0].(map[string]any)
	return ok
}

func isPlainListScalar(v any) bool {
	rv := reflect.ValueOf(v)
	for rv.IsValid() && (rv.Kind() == reflect.Ptr || rv.Kind() == reflect.Interface) {
		rv = rv.Elem()
	}
	if !rv.IsValid() {
		return true
	}
	switch rv.Kind() {
	case reflect.Struct, reflect.Map:
		return false
	default:
		return true
	}
}

// flattenToMap round-trips data through JSON to normalize it into a flat
// map[string]any, so struct and map inputs are handled uniformly and
// nested objects surface as map[string]any (rather than a typed struct)
// for the nested-field detection in PlainList.
func flattenToMap(data any) (map[string]any, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	return m, nil
}

func stringifyPlainValue(v any) string {
	switch val := v.(type) {
	case nil:
		return ""
	case string:
		return val
	case bool:
		return fmt.Sprintf("%t", val)
	case float64:
		if val == float64(int64(val)) {
			return fmt.Sprintf("%d", int64(val))
		}
		return fmt.Sprintf("%g", val)
	case []any:
		// A plain scalar array (e.g. "annotations": []) joins as one
		// comma-separated line — object arrays never reach here, they're
		// filtered out by scalarOnly/isNestedObjectArray and rendered as
		// sub-rows instead.
		parts := make([]string, len(val))
		for i, item := range val {
			parts[i] = stringifyPlainValue(item)
		}
		return joinOrDash(parts)
	default:
		b, err := json.Marshal(val)
		if err != nil {
			return fmt.Sprintf("%v", val)
		}
		return string(b)
	}
}

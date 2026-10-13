package output

import (
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/cyberark/conjur-cli-go/pkg/utils"
	"github.com/spf13/cobra"
)

// DescribeField is a single labeled value in a describe-style report.
type DescribeField struct {
	Label string
	Value string
}

// DescribeGroup is a labeled, indented block of fields — the rendering for
// a nested object (e.g. a trust domain's jwt configuration).
type DescribeGroup struct {
	Label  string
	Fields []DescribeField
}

// DescribeTable is a labeled sub-table — the rendering for a nested list of
// objects (e.g. permitted roles).
type DescribeTable struct {
	Label   string
	Headers []string
	Rows    [][]string
}

// DescribeDoc is a layout for a single command's default report, built
// generically by BuildDescribeDoc via reflection over the command's API
// response type, per ADR 0001: fields in reading order, human labels,
// nested objects as indented groups, nested lists as sub-tables.
type DescribeDoc struct {
	Fields []DescribeField
	Groups []DescribeGroup
	Tables []DescribeTable
}

type describeOptions struct {
	source        any
	fields        []DescribeField
	prefixFields  []DescribeField
	legacyDefault func() error
}

// DescribeOption customizes Describe's plain-report construction for the
// small amount of per-command presentation that isn't part of the API
// response type itself — everything else is derived generically by
// BuildDescribeDoc.
type DescribeOption func(*describeOptions)

// WithDescribeSource reflects over src instead of data when building the
// plain report — used by apply commands, whose data (for json/yaml/etc.)
// is an action-augmented map, but whose plain report should reflect the
// original typed resource.
func WithDescribeSource(src any) DescribeOption {
	return func(o *describeOptions) { o.source = src }
}

// WithPrefixField prepends a field ahead of whatever BuildDescribeDoc
// produces — used by apply commands to report which of create/update
// occurred, a fact that comes from the client call's return value, not
// the response body.
func WithPrefixField(label, value string) DescribeOption {
	return func(o *describeOptions) {
		o.prefixFields = append(o.prefixFields, DescribeField{Label: label, Value: value})
	}
}

// WithDescribeFields bypasses reflection entirely and uses fields as the
// plain report's only content — used by delete commands, whose result is
// just an identifying key plus a status, not a full API response struct.
func WithDescribeFields(fields ...DescribeField) DescribeOption {
	return func(o *describeOptions) { o.fields = fields }
}

// withLegacyDefault preserves a pre-existing command's historical
// omitted-flag plain rendering (e.g. pretty JSON) instead of the
// generically-built describe report, for exactly that one case —
// --output flag omitted, not explicitly passed. An explicit --output
// plain still renders the same generic describe report as any other
// command; only the default differs. New commands with no pre-migration
// behavior to preserve simply never pass this option, so omitted and
// explicit --output plain stay identical for them, as documented in ADR
// 0001. This is how existing commands (list, issuer, resource, etc.)
// join the same "--output plain always means the describe report"
// convention new commands already have, without silently breaking
// scripts that depend on today's default output. Unexported: callers
// reach it only through DescribeOrJSON/DescribeOrOrderedJSON, the two
// legacy-default shapes every command needs.
func withLegacyDefault(fallback func() error) DescribeOption {
	return func(o *describeOptions) { o.legacyDefault = fallback }
}

// DescribeOrJSON is Describe(cmd, data, withLegacyDefault(func() error {
// return PlainJSON(cmd, data) }), opts...) spelled as one call — the
// common case for an existing command whose legacy default is pretty
// JSON of the same value being described.
func DescribeOrJSON(cmd *cobra.Command, data any, opts ...DescribeOption) error {
	opts = append(opts, withLegacyDefault(func() error { return PlainJSON(cmd, data) }))
	return Describe(cmd, data, opts...)
}

// DescribeOrOrderedJSON is like DescribeOrJSON, but for a command whose
// legacy default must preserve the API response's original key order.
// PlainJSON re-marshals the parsed Go value, which loses source order
// (e.g. map keys get sorted); this instead re-indents raw's own bytes via
// utils.PrettyPrintJSON, so the legacy default renders identically to
// before the describe-report migration.
func DescribeOrOrderedJSON(cmd *cobra.Command, parsed any, raw []byte, opts ...DescribeOption) error {
	opts = append(opts, withLegacyDefault(func() error {
		if pretty, err := utils.PrettyPrintJSON(raw); err == nil {
			raw = pretty
		}
		cmd.Println(sanitizeText(string(raw)))
		return nil
	}))
	return Describe(cmd, parsed, opts...)
}

// Describe is Emit's counterpart for a command's default, describe-style
// report. Resolve collapses an omitted --output and an explicit
// --output plain to the same FormatPlain, so both would render the same
// report identically absent WithLegacyDefault — "plain" means "the
// report, no color", and there is currently no color in either case, so
// this is already true without extra work for any command with no
// pre-migration default to preserve. Every other format
// (json/yaml/table/custom-columns/go-template/interactive) renders data via
// Emit, unchanged. The plain report itself is built generically by
// BuildDescribeDoc; see WithDescribeSource/WithPrefixField/
// WithDescribeFields/WithLegacyDefault for the handful of per-command
// presentation details BuildDescribeDoc can't derive from the API
// response type alone.
func Describe(cmd *cobra.Command, data any, opts ...DescribeOption) error {
	format, isInteractive, err := FromContext(cmd)
	if err != nil {
		return err
	}
	if isInteractive {
		return Emit(cmd, data)
	}
	if format.Type != FormatPlain {
		return Emit(cmd, data)
	}

	var o describeOptions
	for _, opt := range opts {
		opt(&o)
	}
	if o.legacyDefault != nil && !IsExplicit(cmd) {
		return o.legacyDefault()
	}

	var doc *DescribeDoc
	var warnings []string
	if o.fields != nil {
		doc = &DescribeDoc{Fields: o.fields}
	} else {
		source := data
		if o.source != nil {
			source = o.source
		}
		doc, warnings = BuildDescribeDoc(source)
	}
	for _, w := range warnings {
		fmt.Fprintf(cmd.ErrOrStderr(), "Warning: %s\n", w)
	}
	doc.Fields = append(append([]DescribeField{}, o.prefixFields...), doc.Fields...)
	return RenderDescribe(cmd, doc)
}

// RenderDescribe writes doc in describe-style report layout: labels
// right-padded to a common column, nested groups indented under their
// label, nested lists as indented sub-tables. Long values soft-wrap to the
// terminal width rather than being truncated — no field's data is ever cut
// short to fit the screen (ADR 0001).
func RenderDescribe(cmd *cobra.Command, doc *DescribeDoc) error {
	w := safeWriter(cmd.OutOrStdout())
	width := terminalWidth()

	writeDescribeFields(w, doc.Fields, 0, width)

	for _, g := range doc.Groups {
		fmt.Fprintf(w, "\n%s:\n", g.Label)
		writeDescribeFields(w, g.Fields, 2, width)
	}

	for _, t := range doc.Tables {
		fmt.Fprintf(w, "\n%s:\n", t.Label)
		writeDescribeTable(w, t.Headers, t.Rows)
	}

	return nil
}

// writeDescribeFields prints fields as "Label:  value" lines indented by
// indent spaces, with labels right-padded to the widest label in the group
// and values soft-wrapped (via wrapCell) to whatever width remains,
// continuation lines aligned under the value column.
func writeDescribeFields(w io.Writer, fields []DescribeField, indent, width int) {
	if len(fields) == 0 {
		return
	}

	labelWidth := 0
	for _, f := range fields {
		if len(f.Label) > labelWidth {
			labelWidth = len(f.Label)
		}
	}

	const gap = 2
	valueWidth := width - indent - labelWidth - 1 - gap
	if valueWidth < minColumnWidth {
		valueWidth = minColumnWidth
	}

	pad := strings.Repeat(" ", indent)
	contPad := strings.Repeat(" ", indent+labelWidth+1+gap)

	for _, f := range fields {
		lines := strings.Split(wrapCell(f.Value, valueWidth), "\n")
		fmt.Fprintf(w, "%s%-*s%s%s\n", pad, labelWidth+1, f.Label+":", strings.Repeat(" ", gap), lines[0])
		for _, l := range lines[1:] {
			fmt.Fprintf(w, "%s%s\n", contPad, l)
		}
	}
}

// writeDescribeTable renders a sub-table indented by two spaces, sharing
// the column-derivation-free, tabwriter-aligned style renderTable uses for
// top-level list output.
func writeDescribeTable(w io.Writer, headers []string, rows [][]string) {
	var buf strings.Builder
	tw := tabwriter.NewWriter(&buf, 0, 8, 2, ' ', 0)

	upper := make([]string, len(headers))
	for i, h := range headers {
		upper[i] = strings.ToUpper(h)
	}
	fmt.Fprintln(tw, strings.Join(upper, "\t"))
	for _, r := range rows {
		fmt.Fprintln(tw, strings.Join(r, "\t"))
	}
	tw.Flush()

	for _, line := range strings.Split(strings.TrimRight(buf.String(), "\n"), "\n") {
		fmt.Fprintf(w, "  %s\n", line)
	}
}

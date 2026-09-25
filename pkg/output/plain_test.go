package output

import (
	"bytes"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func TestPlainListNonSliceFallsBackToPrintln(t *testing.T) {
	cmd := &cobra.Command{}
	var buf bytes.Buffer
	cmd.SetOut(&buf)

	if err := PlainList(cmd, "raw-value"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := buf.String(); got != "raw-value\n" {
		t.Fatalf("got %q", got)
	}
}

func TestPlainListStringSlice(t *testing.T) {
	cmd := &cobra.Command{}
	var buf bytes.Buffer
	cmd.SetOut(&buf)

	if err := PlainList(cmd, []string{"a", "b"}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := buf.String(); got != "a\nb\n" {
		t.Fatalf("got %q", got)
	}
}

func TestPlainListOfObjects(t *testing.T) {
	cmd := &cobra.Command{}
	var buf bytes.Buffer
	cmd.SetOut(&buf)

	data := []map[string]any{
		{"name": "a", "id": 1},
		{"name": "b", "id": 2},
	}
	if err := PlainList(cmd, data); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := buf.String(); got != "ID  Name\n1   a\n\n2   b\n" {
		t.Fatalf("got %q", got)
	}
}

func TestPlainListOfObjectsWithNestedField(t *testing.T) {
	cmd := &cobra.Command{}
	var buf bytes.Buffer
	cmd.SetOut(&buf)

	data := []map[string]any{
		{
			"name": "a",
			"attrs": map[string]any{
				"color": "red",
				"size":  1,
			},
		},
		{
			"name": "b",
			"attrs": map[string]any{
				"color": "blue",
				"size":  2,
			},
		},
	}
	if err := PlainList(cmd, data); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := "Name\na\n  Attrs\tColor: red\tSize: 1\n\nb\n  Attrs\tColor: blue\tSize: 2\n"
	if got := buf.String(); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestPlainListOfObjectsWithTwoLevelNesting(t *testing.T) {
	cmd := &cobra.Command{}
	var buf bytes.Buffer
	cmd.SetOut(&buf)

	data := []map[string]any{
		{
			"name": "swa-test-td-01",
			"jwt": map[string]any{
				"signature_algorithm": "RS512",
				"token_ttl":           300,
				"discovery_endpoints": map[string]any{
					"jwks_uri": "https://x/jwks",
				},
			},
			"x509": map[string]any{"workload_ttl": 3600},
		},
		{
			"name": "swa-test-td-02",
			"jwt": map[string]any{
				"signature_algorithm": "RS512",
				"token_ttl":           300,
				"discovery_endpoints": map[string]any{
					"jwks_uri": "https://x/jwks2",
				},
			},
			"x509": map[string]any{"workload_ttl": 3600},
		},
	}
	if err := PlainList(cmd, data); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := "Name\nswa-test-td-01\n  JWT\tSignature Algorithm: RS512\tToken TTL: 300\n  JWT.Discovery Endpoints\tJWKS URI: https://x/jwks\n  X509\tWorkload TTL: 3600\n\n" +
		"swa-test-td-02\n  JWT\tSignature Algorithm: RS512\tToken TTL: 300\n  JWT.Discovery Endpoints\tJWKS URI: https://x/jwks2\n  X509\tWorkload TTL: 3600\n"
	if got := buf.String(); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestPlainListEveryRecordSeparatedButNoTrailingBlankLine(t *testing.T) {
	cmd := &cobra.Command{}
	var buf bytes.Buffer
	cmd.SetOut(&buf)

	data := []map[string]any{
		{"name": "a", "attrs": map[string]any{"color": "red"}},
		{"name": "b"},
		{"name": "c", "attrs": map[string]any{"color": "blue"}},
	}
	if err := PlainList(cmd, data); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Every record is blank-line separated from the next, regardless of
	// whether either side has nested content — "b" has none, but still
	// gets its own blank line on both sides. No trailing blank line after
	// the last record ("c") though.
	want := "Name\na\n  Attrs\tColor: red\n\nb\n\nc\n  Attrs\tColor: blue\n"
	if got := buf.String(); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestPlainListNestedSubRowWrapsLongValuesOntoNewLines(t *testing.T) {
	orig := terminalSizeFunc
	terminalSizeFunc = func() (int, int, error) { return 40, 24, nil }
	t.Cleanup(func() { terminalSizeFunc = orig })

	cmd := &cobra.Command{}
	var buf bytes.Buffer
	cmd.SetOut(&buf)

	val1 := strings.Repeat("A", 30)
	val2 := strings.Repeat("B", 30)
	data := []map[string]any{
		{
			"name": "a",
			"attrs": map[string]any{
				"first":  val1,
				"second": val2,
			},
		},
	}
	if err := PlainList(cmd, data); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	want := "Name\na\n  Attrs\tFirst: " + val1 + "\n  Second: " + val2 + "\n"
	if got := buf.String(); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestPlainListEmptySliceProducesNoOutput(t *testing.T) {
	cmd := &cobra.Command{}
	var buf bytes.Buffer
	cmd.SetOut(&buf)

	if err := PlainList(cmd, []string{}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := buf.String(); got != "" {
		t.Fatalf("got %q, want empty output", got)
	}
}

func TestPlainListOfObjectsWithNestedObjectArray(t *testing.T) {
	cmd := &cobra.Command{}
	var buf bytes.Buffer
	cmd.SetOut(&buf)

	data := []map[string]any{
		{
			"id": "dev:host:myhost",
			"permissions": []any{
				map[string]any{"role": "dev:user:alice", "privilege": "read"},
				map[string]any{"role": "dev:user:bob", "privilege": "execute"},
			},
		},
	}
	if err := PlainList(cmd, data); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := "ID\ndev:host:myhost\n  Permissions\tPrivilege: read\tRole: dev:user:alice\n  Permissions\tPrivilege: execute\tRole: dev:user:bob\n"
	if got := buf.String(); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestPlainListOfObjectsWithScalarArrayJoinsAsOneLine(t *testing.T) {
	cmd := &cobra.Command{}
	var buf bytes.Buffer
	cmd.SetOut(&buf)

	data := []map[string]any{
		{"id": "dev:host:myhost", "annotations": []any{"a", "b"}},
		{"id": "dev:host:other", "annotations": []any{}},
	}
	if err := PlainList(cmd, data); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := "ID               Annotations\ndev:host:myhost  a, b\n\ndev:host:other   -\n"
	if got := buf.String(); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestPlainListNestedObjectArrayNotFlattenedWhenAnotherRecordHasItEmpty(t *testing.T) {
	// Regression: deriveColumns computes the column set from the union of
	// keys across all records via scalarOnly, which treats an empty array
	// as "scalar" (isNestedObjectArray requires at least one element to
	// tell it's object-shaped). That must not make "permissions" a real
	// column whose value gets stringified for OTHER records where it
	// genuinely holds objects — those must still render as sub-rows, not
	// inline JSON.
	cmd := &cobra.Command{}
	var buf bytes.Buffer
	cmd.SetOut(&buf)

	data := []map[string]any{
		{"id": "a", "permissions": []any{}},
		{"id": "b", "permissions": []any{
			map[string]any{"role": "x", "privilege": "read"},
		}},
	}
	if err := PlainList(cmd, data); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	got := buf.String()
	if strings.Contains(got, "{") || strings.Contains(got, "map[") {
		t.Fatalf("expected no raw object text in output, got %q", got)
	}
	if !strings.Contains(got, "Permissions\tPrivilege: read\tRole: x") {
		t.Fatalf("expected record b's permissions as a sub-row, got %q", got)
	}
}

func TestPlainListWideColumnWrapsInsteadOfStretchingEveryColumn(t *testing.T) {
	orig := terminalSizeFunc
	terminalSizeFunc = func() (int, int, error) { return 40, 24, nil }
	t.Cleanup(func() { terminalSizeFunc = orig })

	cmd := &cobra.Command{}
	var buf bytes.Buffer
	cmd.SetOut(&buf)

	data := []map[string]any{
		{"id": "a", "note": strings.Repeat("X", 60)},
		{"id": "b", "note": "short"},
	}
	if err := PlainList(cmd, data); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	lines := strings.Split(strings.TrimRight(buf.String(), "\n"), "\n")
	for _, l := range lines {
		if len(l) > 40 {
			t.Errorf("line exceeds terminal width 40: %q (%d chars)", l, len(l))
		}
	}
	// The long value must still appear in full (just wrapped across
	// lines) — no character lost to the cap, only re-flowed.
	if got := strings.Count(buf.String(), "X"); got != 60 {
		t.Fatalf("expected all 60 X's preserved across wrapped lines, got %d", got)
	}
}

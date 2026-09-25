package output

import (
	"bytes"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// newPlainFormatTestCmd builds a *cobra.Command with FormatPlain already
// resolved in its context, following the same SetContext/ParseFormat
// pattern used by TestSetContextFromContext in emit_test.go.
func newPlainFormatTestCmd(t *testing.T) *cobra.Command {
	t.Helper()
	cmd := &cobra.Command{}
	f, err := ParseFormat("plain")
	if err != nil {
		t.Fatalf("ParseFormat: %v", err)
	}
	SetContext(cmd, f, false)
	return cmd
}

type describeFixture struct {
	Name string `json:"name"`
}

func TestDescribe_ReflectsDataByDefault(t *testing.T) {
	cmd := newPlainFormatTestCmd(t)
	var buf bytes.Buffer
	cmd.SetOut(&buf)

	err := Describe(cmd, describeFixture{Name: "prod"})
	if err != nil {
		t.Fatalf("Describe returned error: %v", err)
	}
	if !strings.Contains(buf.String(), "prod") {
		t.Errorf("expected rendered output to contain the reflected field, got %q", buf.String())
	}
}

func TestDescribe_WithDescribeSourceReflectsOverrideValue(t *testing.T) {
	cmd := newPlainFormatTestCmd(t)
	var buf bytes.Buffer
	cmd.SetOut(&buf)

	data := map[string]any{"name": "prod", "action": "created"}
	err := Describe(cmd, data, WithDescribeSource(describeFixture{Name: "prod"}))
	if err != nil {
		t.Fatalf("Describe returned error: %v", err)
	}
	if !strings.Contains(buf.String(), "prod") {
		t.Errorf("expected reflected source value in output, got %q", buf.String())
	}
}

func TestDescribe_WithPrefixFieldPrepended(t *testing.T) {
	cmd := newPlainFormatTestCmd(t)
	var buf bytes.Buffer
	cmd.SetOut(&buf)

	err := Describe(cmd, describeFixture{Name: "prod"}, WithPrefixField("Action", "created"))
	if err != nil {
		t.Fatalf("Describe returned error: %v", err)
	}
	out := buf.String()
	if strings.Index(out, "Action") > strings.Index(out, "Name") {
		t.Errorf("expected Action field before Name field, got %q", out)
	}
}

func TestDescribe_withLegacyDefaultUsesFallbackWhenOmitted(t *testing.T) {
	cmd := newPlainFormatTestCmd(t)
	var buf bytes.Buffer
	cmd.SetOut(&buf)

	err := Describe(cmd, describeFixture{Name: "prod"}, withLegacyDefault(func() error {
		cmd.Println("legacy default")
		return nil
	}))
	if err != nil {
		t.Fatalf("Describe returned error: %v", err)
	}
	if got := buf.String(); got != "legacy default\n" {
		t.Fatalf("expected the legacy fallback when --output is omitted, got %q", got)
	}
}

func TestDescribe_withLegacyDefaultIgnoredWhenExplicit(t *testing.T) {
	cmd := newPlainFormatTestCmd(t)
	SetExplicit(cmd, true)
	var buf bytes.Buffer
	cmd.SetOut(&buf)

	fallbackCalled := false
	err := Describe(cmd, describeFixture{Name: "prod"}, withLegacyDefault(func() error {
		fallbackCalled = true
		return nil
	}))
	if err != nil {
		t.Fatalf("Describe returned error: %v", err)
	}
	if fallbackCalled {
		t.Fatalf("expected explicit --output plain to use the generic describe report, not the legacy fallback")
	}
	if !strings.Contains(buf.String(), "prod") {
		t.Errorf("expected the reflected report, got %q", buf.String())
	}
}

func TestDescribe_WithDescribeFieldsBypassesReflection(t *testing.T) {
	cmd := newPlainFormatTestCmd(t)
	var buf bytes.Buffer
	cmd.SetOut(&buf)

	data := map[string]any{"name": "prod", "status": "deleted"}
	err := Describe(cmd, data,
		WithDescribeFields(DescribeField{Label: "Name", Value: "prod"}, DescribeField{Label: "Status", Value: "deleted"}))
	if err != nil {
		t.Fatalf("Describe returned error: %v", err)
	}
	out := buf.String()
	if !strings.Contains(out, "Name") || !strings.Contains(out, "Status") {
		t.Errorf("expected explicit fields in output, got %q", out)
	}
}

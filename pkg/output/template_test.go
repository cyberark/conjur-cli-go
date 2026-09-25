package output

import (
	"bytes"
	"strings"
	"testing"
)

func TestParseGoTemplate(t *testing.T) {
	t.Run("valid template parses", func(t *testing.T) {
		tmpl, err := parseGoTemplate("{{ .name }}")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if tmpl == nil {
			t.Fatalf("expected non-nil template")
		}
	})

	t.Run("syntax error caught at parse time", func(t *testing.T) {
		_, err := parseGoTemplate("{{ .name ")
		if err == nil {
			t.Fatalf("expected syntax error, got nil")
		}
	})
}

func TestRenderGoTemplate(t *testing.T) {
	t.Run("basic field access", func(t *testing.T) {
		tmpl, err := parseGoTemplate("{{ .name }}")
		if err != nil {
			t.Fatalf("parse error: %v", err)
		}
		var buf bytes.Buffer
		if err := renderGoTemplate(&buf, tmpl, "{{ .name }}", map[string]any{"name": "foo"}); err != nil {
			t.Fatalf("render error: %v", err)
		}
		if buf.String() != "foo\n" {
			t.Fatalf("got %q, want %q", buf.String(), "foo\n")
		}
	})

	t.Run("helper funcs", func(t *testing.T) {
		cases := []struct {
			name string
			tmpl string
			data any
			want string
		}{
			{name: "lower", tmpl: "{{ lower .name }}", data: map[string]any{"name": "FOO"}, want: "foo\n"},
			{name: "upper", tmpl: "{{ upper .name }}", data: map[string]any{"name": "foo"}, want: "FOO\n"},
			{name: "join", tmpl: `{{ join .items "," }}`, data: map[string]any{"items": []string{"a", "b"}}, want: "a,b\n"},
			{name: "json", tmpl: "{{ json .name }}", data: map[string]any{"name": "foo"}, want: "\"foo\"\n"},
		}
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				tmpl, err := parseGoTemplate(c.tmpl)
				if err != nil {
					t.Fatalf("parse error: %v", err)
				}
				var buf bytes.Buffer
				if err := renderGoTemplate(&buf, tmpl, c.tmpl, c.data); err != nil {
					t.Fatalf("render error: %v", err)
				}
				if buf.String() != c.want {
					t.Fatalf("got %q, want %q", buf.String(), c.want)
				}
			})
		}
	})

	t.Run("trailing newline is added when template omits it", func(t *testing.T) {
		tmpl, err := parseGoTemplate("{{ .name }}")
		if err != nil {
			t.Fatalf("parse error: %v", err)
		}
		var buf bytes.Buffer
		if err := renderGoTemplate(&buf, tmpl, "{{ .name }}", map[string]any{"name": "foo"}); err != nil {
			t.Fatalf("render error: %v", err)
		}
		if !strings.HasSuffix(buf.String(), "\n") {
			t.Fatalf("expected trailing newline, got %q", buf.String())
		}
	})

	t.Run("trailing newline is not duplicated when template provides one", func(t *testing.T) {
		tmpl, err := parseGoTemplate("{{ .name }}\n")
		if err != nil {
			t.Fatalf("parse error: %v", err)
		}
		var buf bytes.Buffer
		if err := renderGoTemplate(&buf, tmpl, "{{ .name }}\n", map[string]any{"name": "foo"}); err != nil {
			t.Fatalf("render error: %v", err)
		}
		if buf.String() != "foo\n" {
			t.Fatalf("got %q, want %q", buf.String(), "foo\n")
		}
	})

	t.Run("execution error against a list suggests range", func(t *testing.T) {
		tmpl, err := parseGoTemplate("{{ .name }}")
		if err != nil {
			t.Fatalf("parse error: %v", err)
		}
		var buf bytes.Buffer
		err = renderGoTemplate(&buf, tmpl, "{{ .name }}", []map[string]any{{"name": "foo"}, {"name": "bar"}})
		if err == nil {
			t.Fatalf("expected an execution error")
		}
		if !strings.Contains(err.Error(), "returned a list") {
			t.Fatalf("expected a range suggestion in the error, got %q", err.Error())
		}
		if !strings.Contains(err.Error(), "{{ range . }}{{ .name }}") {
			t.Fatalf("expected the suggested template to be built from the original spec, got %q", err.Error())
		}
	})

	t.Run("execution error against a list already using range is not re-suggested", func(t *testing.T) {
		spec := "{{ range . }}{{ .name.nonexistent }}{{ end }}"
		tmpl, err := parseGoTemplate(spec)
		if err != nil {
			t.Fatalf("parse error: %v", err)
		}
		var buf bytes.Buffer
		err = renderGoTemplate(&buf, tmpl, spec, []map[string]any{{"name": "foo"}})
		if err == nil {
			t.Fatalf("expected an execution error")
		}
		if strings.Contains(err.Error(), "returned a list") {
			t.Fatalf("template already uses range; should not add a range suggestion, got %q", err.Error())
		}
	})

	t.Run("execution error against a single object is not given a range suggestion", func(t *testing.T) {
		spec := "{{ .name.nonexistent }}"
		tmpl, err := parseGoTemplate(spec)
		if err != nil {
			t.Fatalf("parse error: %v", err)
		}
		var buf bytes.Buffer
		err = renderGoTemplate(&buf, tmpl, spec, map[string]any{"name": "foo"})
		if err == nil {
			t.Fatalf("expected an execution error")
		}
		if strings.Contains(err.Error(), "returned a list") {
			t.Fatalf("data isn't a list; should not add a range suggestion, got %q", err.Error())
		}
	})
}

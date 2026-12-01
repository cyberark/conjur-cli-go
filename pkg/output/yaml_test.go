// pkg/output/yaml_test.go
package output

import (
	"bytes"
	"testing"
)

func TestRenderYAML(t *testing.T) {
	data := map[string]any{"name": "foo"}
	var buf bytes.Buffer
	if err := renderYAML(&buf, data); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := "name: foo\n"
	if buf.String() != want {
		t.Fatalf("got %q, want %q", buf.String(), want)
	}
}

func TestRenderYAMLFollowsJSONTags(t *testing.T) {
	type descriptor struct {
		Type      string         `json:"type"`
		ServiceID string         `json:"service_id,omitempty"`
		Data      map[string]any `json:"data,omitempty"`
	}
	type workload struct {
		Name             string       `json:"name"`
		Branch           string       `json:"branch"`
		Owner            *struct{}    `json:"owner,omitempty"`
		AuthnDescriptors []descriptor `json:"authn_descriptors"`
		RestrictedTo     []string     `json:"restricted_to,omitempty"`
		CreatedAt        string       `json:"created_at,omitempty"`
		Version          string       `json:"version"`
		Enabled          string       `json:"enabled"`
	}
	data := []workload{{
		Name:   "my-app",
		Branch: "data/apps",
		AuthnDescriptors: []descriptor{
			{Type: "api_key"},
			{Type: "jwt", ServiceID: "k8s", Data: map[string]any{"sub": "a:b"}},
		},
		CreatedAt: "2026-10-16T10:36:38.335+00:00",
		Version:   "123",
		Enabled:   "true",
	}}

	var buf bytes.Buffer
	if err := renderYAML(&buf, data); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := `- name: my-app
  branch: data/apps
  authn_descriptors:
    - type: api_key
    - type: jwt
      service_id: k8s
      data:
        sub: a:b
  created_at: "2026-10-16T10:36:38.335+00:00"
  version: "123"
  enabled: "true"
`
	if buf.String() != want {
		t.Fatalf("got:\n%s\nwant:\n%s", buf.String(), want)
	}
}

func TestRenderYAMLEmptyAndNil(t *testing.T) {
	for _, tc := range []struct {
		data any
		want string
	}{
		{[]string{}, "[]\n"},
		{map[string]any{}, "{}\n"},
		{nil, "null\n"},
	} {
		var buf bytes.Buffer
		if err := renderYAML(&buf, tc.data); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if buf.String() != tc.want {
			t.Fatalf("renderYAML(%#v) = %q, want %q", tc.data, buf.String(), tc.want)
		}
	}
}

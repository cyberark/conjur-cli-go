package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/cyberark/conjur-api-go/conjurapi"
	"github.com/cyberark/conjur-api-go/conjurapi/contract"
	"github.com/cyberark/conjur-api-go/conjurapi/response"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mockAnnotationClient is a fake annotationClient. Calling a method whose func
// field is nil fails the test.
type mockAnnotationClient struct {
	t      *testing.T
	set    func(kind conjurapi.AnnotationKind, id, name, value string) error
	get    func(kind conjurapi.AnnotationKind, id, name string) (string, error)
	list   func(kind conjurapi.AnnotationKind, id string) (map[string]string, error)
	delete func(kind conjurapi.AnnotationKind, id, name string) error
}

// annotationKindCases lists each supported kind with a resource id of that
// kind.
var annotationKindCases = []struct {
	kind conjurapi.AnnotationKind
	id   string
}{
	{conjurapi.AnnotationKindBranch, "data/team"},
	{conjurapi.AnnotationKindGroup, "data/team/devs"},
	{conjurapi.AnnotationKindWorkload, "data/team/app"},
}

func (m mockAnnotationClient) SetAnnotation(kind conjurapi.AnnotationKind, id, name, value string) error {
	if m.set == nil {
		m.t.Fatalf("unexpected SetAnnotation(%s, %q, %q, %q)", kind, id, name, value)
	}
	return m.set(kind, id, name, value)
}

func (m mockAnnotationClient) GetAnnotation(kind conjurapi.AnnotationKind, id, name string) (string, error) {
	if m.get == nil {
		m.t.Fatalf("unexpected GetAnnotation(%s, %q, %q)", kind, id, name)
	}
	return m.get(kind, id, name)
}

func (m mockAnnotationClient) ListAnnotations(kind conjurapi.AnnotationKind, id string) (map[string]string, error) {
	if m.list == nil {
		m.t.Fatalf("unexpected ListAnnotations(%s, %q)", kind, id)
	}
	return m.list(kind, id)
}

func (m mockAnnotationClient) DeleteAnnotation(kind conjurapi.AnnotationKind, id, name string) error {
	if m.delete == nil {
		m.t.Fatalf("unexpected DeleteAnnotation(%s, %q, %q)", kind, id, name)
	}
	return m.delete(kind, id, name)
}

// runAnnotationCmd runs the annotation command with args against client and
// returns its stdout, stderr and error.
func runAnnotationCmd(t *testing.T, client mockAnnotationClient, args ...string) (string, string, error) {
	t.Helper()
	client.t = t
	cmd := newAnnotationCommand(func(*cobra.Command) (annotationClient, error) { return client, nil })
	return executeCommandForTest(t, cmd, append([]string{"annotation"}, args...)...)
}

// annotationServerError returns the error the SDK builds from a server
// response with status code and body.
func annotationServerError(code int, body string) error {
	return response.NewConjurError(&http.Response{
		StatusCode: code,
		Status:     fmt.Sprintf("%d %s", code, http.StatusText(code)),
		Body:       io.NopCloser(strings.NewReader(body)),
	})
}

// TestAnnotationKindCasesCoverTheSDK checks that annotationKindCases has a case
// for every kind the SDK supports.
func TestAnnotationKindCasesCoverTheSDK(t *testing.T) {
	var covered []conjurapi.AnnotationKind
	for _, c := range annotationKindCases {
		covered = append(covered, c.kind)
	}
	assert.ElementsMatch(t, conjurapi.SupportedAnnotationKinds(), covered)
}

func TestAnnotationCmd(t *testing.T) {
	t.Run("registers set, get, list and delete", func(t *testing.T) {
		var names []string
		for _, verb := range newAnnotationCommand(nil).Commands() {
			names = append(names, verb.Name())
		}
		assert.ElementsMatch(t, []string{"set", "get", "list", "delete"}, names)
	})

	t.Run("no verb registers an identifier flag", func(t *testing.T) {
		for _, verb := range newAnnotationCommand(nil).Commands() {
			assert.Nil(t, verb.Flags().Lookup("id"), "%s registers --id", verb.Name())
			assert.Nil(t, verb.Flags().ShorthandLookup("i"), "%s registers -i", verb.Name())
		}
	})

	t.Run("every command is marked beta", func(t *testing.T) {
		cmd := newAnnotationCommand(nil)
		for _, c := range append([]*cobra.Command{cmd}, cmd.Commands()...) {
			assert.Contains(t, c.Short, "(beta)", "%s Short", c.Name())
			assert.Contains(t, c.Long, "(beta)", "%s Long", c.Name())
		}
	})

	t.Run("help examples cover every kind", func(t *testing.T) {
		for _, verb := range newAnnotationCommand(nil).Commands() {
			for _, c := range annotationKindCases {
				assert.Contains(t, verb.Long, "-k "+string(c.kind), "%s examples should cover %s", verb.Name(), c.kind)
			}
		}
	})

	t.Run("the kind flag lists the supported kinds", func(t *testing.T) {
		usage := newAnnotationSetCmd(nil).Flags().Lookup("kind").Usage
		for _, c := range annotationKindCases {
			assert.Contains(t, usage, string(c.kind))
		}
	})
}

func TestAnnotationSetCmd(t *testing.T) {
	for _, tc := range annotationKindCases {
		kind := string(tc.kind)

		t.Run(kind+" sends the annotation, default output", func(t *testing.T) {
			client := mockAnnotationClient{
				set: func(k conjurapi.AnnotationKind, id, name, value string) error {
					assert.Equal(t, tc.kind, k)
					assert.Equal(t, tc.id, id)
					assert.Equal(t, "owner", name)
					assert.Equal(t, "team-a", value)
					return nil
				},
			}

			stdout, _, err := runAnnotationCmd(t, client, "set", tc.id, "-k", kind, "-n", "owner", "-v", "team-a")

			require.NoError(t, err)
			assert.Regexp(t, `(?m)^Resource:\s+`+kind+`:`+tc.id+`\s*$`, stdout)
			assert.Regexp(t, `(?m)^Annotation:\s+owner\s*$`, stdout)
			assert.Regexp(t, `(?m)^Value:\s+team-a\s*$`, stdout)
			assert.Regexp(t, `(?m)^Status:\s+set\s*$`, stdout)
		})

		t.Run(kind+" with --output json", func(t *testing.T) {
			client := mockAnnotationClient{
				set: func(conjurapi.AnnotationKind, string, string, string) error { return nil },
			}

			stdout, _, err := runAnnotationCmd(t, client, "set", tc.id, "-k", kind, "-n", "owner", "-v", "team-a", "--output", "json")

			require.NoError(t, err)
			var got struct {
				Resource map[string]string `json:"resource"`
				Name     string            `json:"name"`
				Value    string            `json:"value"`
				Status   string            `json:"status"`
			}
			require.NoError(t, json.Unmarshal([]byte(stdout), &got), "stdout: %s", stdout)
			assert.Equal(t, map[string]string{"kind": kind, "id": tc.id}, got.Resource)
			assert.Equal(t, "owner", got.Name)
			assert.Equal(t, "team-a", got.Value)
			assert.Equal(t, "set", got.Status)
		})
	}

	t.Run("names and values needing escaping reach the SDK unchanged", func(t *testing.T) {
		for _, name := range []string{"team/owner", "a:b", "my annotation"} {
			client := mockAnnotationClient{
				set: func(_ conjurapi.AnnotationKind, _, gotName, gotValue string) error {
					assert.Equal(t, name, gotName)
					assert.Equal(t, "a value: with/slash", gotValue)
					return nil
				},
			}

			_, _, err := runAnnotationCmd(t, client, "set", "data/team", "-k", "branch", "-n", name, "-v", "a value: with/slash")

			require.NoError(t, err)
		}
	})

	t.Run("an explicitly empty value is sent", func(t *testing.T) {
		sent := false
		client := mockAnnotationClient{
			set: func(_ conjurapi.AnnotationKind, _, _, value string) error {
				sent = true
				assert.Equal(t, "", value)
				return nil
			},
		}

		_, _, err := runAnnotationCmd(t, client, "set", "data/team", "-k", "branch", "-n", "owner", "-v", "")

		require.NoError(t, err)
		assert.True(t, sent)
	})

	t.Run("the server's refusal of an empty value is shown as the SDK reports it", func(t *testing.T) {
		underlying := annotationServerError(422, `{"error":{"code":"unprocessable_entity","message":"CONJ00190W The annotation value is empty"}}`)
		client := mockAnnotationClient{
			set: func(conjurapi.AnnotationKind, string, string, string) error { return underlying },
		}

		_, _, err := runAnnotationCmd(t, client, "set", "data/team", "-k", "branch", "-n", "owner", "-v", "")

		assert.Equal(t, underlying, err)
		assert.EqualError(t, err, "422 Unprocessable Entity. CONJ00190W The annotation value is empty.")
	})

	t.Run("a 422 for a non-empty value is returned unchanged", func(t *testing.T) {
		underlying := annotationServerError(422, `{"error":{"code":"unprocessable_entity","message":"Annotation 'type' cannot be set"}}`)
		client := mockAnnotationClient{
			set: func(conjurapi.AnnotationKind, string, string, string) error { return underlying },
		}

		_, _, err := runAnnotationCmd(t, client, "set", "data/team/app", "-k", "workload", "-n", "type", "-v", "other")

		assert.Equal(t, underlying, err)
	})

	t.Run("a missing resource is shown as the SDK reports it", func(t *testing.T) {
		client := mockAnnotationClient{
			set: func(conjurapi.AnnotationKind, string, string, string) error {
				return annotationServerError(404, `{"error":{"code":"not_found","message":"Branch 'data/team' not found in account 'conjur'"}}`)
			},
		}

		_, _, err := runAnnotationCmd(t, client, "set", "data/team", "-k", "branch", "-n", "owner", "-v", "x")

		assert.EqualError(t, err, "404 Not Found. Branch 'data/team' not found in account 'conjur'.")
	})
}

func TestAnnotationGetCmd(t *testing.T) {
	for _, tc := range annotationKindCases {
		kind := string(tc.kind)

		t.Run(kind+" prints the bare value by default", func(t *testing.T) {
			client := mockAnnotationClient{
				get: func(k conjurapi.AnnotationKind, id, name string) (string, error) {
					assert.Equal(t, tc.kind, k)
					assert.Equal(t, tc.id, id)
					assert.Equal(t, "owner", name)
					return "team-a", nil
				},
			}

			stdout, _, err := runAnnotationCmd(t, client, "get", tc.id, "-k", kind, "-n", "owner")

			require.NoError(t, err)
			assert.Equal(t, "team-a\n", stdout)
		})

		t.Run(kind+" drops the control characters of a value from the service", func(t *testing.T) {
			client := mockAnnotationClient{
				get: func(conjurapi.AnnotationKind, string, string) (string, error) {
					return "ok\x1b[2J\x1b]0;title\x07\u202e", nil
				},
			}

			stdout, _, err := runAnnotationCmd(t, client, "get", tc.id, "-k", kind, "-n", "owner")

			require.NoError(t, err)
			assert.Equal(t, "ok[2J]0;title\n", stdout)
		})

		t.Run(kind+" with --output json", func(t *testing.T) {
			client := mockAnnotationClient{
				get: func(conjurapi.AnnotationKind, string, string) (string, error) { return "team-a", nil },
			}

			stdout, _, err := runAnnotationCmd(t, client, "get", tc.id, "-k", kind, "-n", "owner", "--output", "json")

			require.NoError(t, err)
			assert.JSONEq(t, `{"name":"owner","value":"team-a"}`, stdout)
		})
	}

	// The error the SDK builds for an annotation the resource does not have.
	t.Run("a missing annotation is shown as the SDK reports it", func(t *testing.T) {
		underlying := &response.ConjurError{
			Code:    404,
			Message: "404 Not Found",
			Details: &response.ConjurErrorDetails{Code: "not_found", Message: "Annotation 'owner' not found on workload 'data/team/app'"},
		}
		client := mockAnnotationClient{
			get: func(conjurapi.AnnotationKind, string, string) (string, error) { return "", underlying },
		}

		_, _, err := runAnnotationCmd(t, client, "get", "data/team/app", "-k", "workload", "-n", "owner")

		assert.Equal(t, underlying, err)
		assert.EqualError(t, err, "404 Not Found. Annotation 'owner' not found on workload 'data/team/app'.")
	})

	t.Run("a missing resource is shown as the SDK reports it", func(t *testing.T) {
		client := mockAnnotationClient{
			get: func(conjurapi.AnnotationKind, string, string) (string, error) {
				return "", annotationServerError(404, `{"error":{"code":"not_found","message":"Workload 'data/team/app' not found in account 'conjur'"}}`)
			},
		}

		_, _, err := runAnnotationCmd(t, client, "get", "data/team/app", "-k", "workload", "-n", "owner")

		assert.EqualError(t, err, "404 Not Found. Workload 'data/team/app' not found in account 'conjur'.")
	})
}

func TestAnnotationListCmd(t *testing.T) {
	annotations := map[string]string{"owner": "team-a", "env": "prod", "cost-center": "1234"}

	for _, tc := range annotationKindCases {
		kind := string(tc.kind)

		t.Run(kind+" drops the control characters of names and values from the service", func(t *testing.T) {
			client := mockAnnotationClient{
				list: func(conjurapi.AnnotationKind, string) (map[string]string, error) {
					return map[string]string{"na\x1b[31mme": "va\x07l\u202eue"}, nil
				},
			}

			stdout, _, err := runAnnotationCmd(t, client, "list", tc.id, "-k", kind)

			require.NoError(t, err)
			assert.Equal(t, "na[31mme=value\n", stdout)
		})

		t.Run(kind+" prints sorted name=value lines by default", func(t *testing.T) {
			client := mockAnnotationClient{
				list: func(k conjurapi.AnnotationKind, id string) (map[string]string, error) {
					assert.Equal(t, tc.kind, k)
					assert.Equal(t, tc.id, id)
					return annotations, nil
				},
			}

			stdout, _, err := runAnnotationCmd(t, client, "list", tc.id, "-k", kind)

			require.NoError(t, err)
			assert.Equal(t, "cost-center=1234\nenv=prod\nowner=team-a\n", stdout)
		})

		t.Run(kind+" with --output json", func(t *testing.T) {
			client := mockAnnotationClient{
				list: func(conjurapi.AnnotationKind, string) (map[string]string, error) { return annotations, nil },
			}

			stdout, _, err := runAnnotationCmd(t, client, "list", tc.id, "-k", kind, "--output", "json")

			require.NoError(t, err)
			assert.JSONEq(t, `{"owner":"team-a","env":"prod","cost-center":"1234"}`, stdout)
		})
	}

	t.Run("--output table prints a name and value row per annotation", func(t *testing.T) {
		client := mockAnnotationClient{
			list: func(conjurapi.AnnotationKind, string) (map[string]string, error) { return annotations, nil },
		}

		stdout, _, err := runAnnotationCmd(t, client, "list", "data/team", "-k", "branch", "--output", "table")

		require.NoError(t, err)
		var rows [][]string
		for _, line := range strings.Split(strings.TrimRight(stdout, "\n"), "\n") {
			rows = append(rows, strings.Fields(line))
		}
		assert.Equal(t, [][]string{
			{"NAME", "VALUE"},
			{"cost-center", "1234"},
			{"env", "prod"},
			{"owner", "team-a"},
		}, rows)
	})

	t.Run("no annotations prints nothing by default and {} as JSON", func(t *testing.T) {
		client := mockAnnotationClient{
			list: func(conjurapi.AnnotationKind, string) (map[string]string, error) { return nil, nil },
		}

		stdout, _, err := runAnnotationCmd(t, client, "list", "data/team", "-k", "branch")
		require.NoError(t, err)
		assert.Empty(t, stdout)

		stdout, _, err = runAnnotationCmd(t, client, "list", "data/team", "-k", "branch", "--output", "json")
		require.NoError(t, err)
		assert.JSONEq(t, `{}`, stdout)
	})

	t.Run("a missing resource is shown as the SDK reports it", func(t *testing.T) {
		client := mockAnnotationClient{
			list: func(conjurapi.AnnotationKind, string) (map[string]string, error) {
				return nil, annotationServerError(404, `{"error":{"code":"not_found","message":"Group 'data/team/devs' not found in account 'conjur'"}}`)
			},
		}

		_, _, err := runAnnotationCmd(t, client, "list", "data/team/devs", "-k", "group")

		assert.EqualError(t, err, "404 Not Found. Group 'data/team/devs' not found in account 'conjur'.")
	})
}

func TestAnnotationDeleteCmd(t *testing.T) {
	for _, tc := range annotationKindCases {
		kind := string(tc.kind)

		t.Run(kind+" deletes the annotation, default output", func(t *testing.T) {
			client := mockAnnotationClient{
				delete: func(k conjurapi.AnnotationKind, id, name string) error {
					assert.Equal(t, tc.kind, k)
					assert.Equal(t, tc.id, id)
					assert.Equal(t, "owner", name)
					return nil
				},
			}

			stdout, _, err := runAnnotationCmd(t, client, "delete", tc.id, "-k", kind, "-n", "owner")

			require.NoError(t, err)
			assert.Regexp(t, `(?m)^Resource:\s+`+kind+`:`+tc.id+`\s*$`, stdout)
			assert.Regexp(t, `(?m)^Annotation:\s+owner\s*$`, stdout)
			assert.Regexp(t, `(?m)^Status:\s+deleted\s*$`, stdout)
		})

		t.Run(kind+" with --output json", func(t *testing.T) {
			client := mockAnnotationClient{
				delete: func(conjurapi.AnnotationKind, string, string) error { return nil },
			}

			stdout, _, err := runAnnotationCmd(t, client, "delete", tc.id, "-k", kind, "-n", "owner", "--output", "json")

			require.NoError(t, err)
			var got struct {
				Resource map[string]string `json:"resource"`
				Name     string            `json:"name"`
				Status   string            `json:"status"`
			}
			require.NoError(t, json.Unmarshal([]byte(stdout), &got), "stdout: %s", stdout)
			assert.Equal(t, map[string]string{"kind": kind, "id": tc.id}, got.Resource)
			assert.Equal(t, "owner", got.Name)
			assert.Equal(t, "deleted", got.Status)
		})
	}

	t.Run("names needing escaping reach the SDK unchanged", func(t *testing.T) {
		for _, name := range []string{"team/owner", "a:b", "my annotation"} {
			client := mockAnnotationClient{
				delete: func(_ conjurapi.AnnotationKind, _, gotName string) error {
					assert.Equal(t, name, gotName)
					return nil
				},
			}

			_, _, err := runAnnotationCmd(t, client, "delete", "data/team", "-k", "branch", "-n", name)

			require.NoError(t, err)
		}
	})

	t.Run("a missing annotation is shown as the SDK reports it", func(t *testing.T) {
		underlying := annotationServerError(404, `{"error":{"code":"not_found","message":"Annotation 'owner' was not found on resource 'conjur:policy:data/team'"}}`)
		client := mockAnnotationClient{
			delete: func(conjurapi.AnnotationKind, string, string) error { return underlying },
		}

		_, _, err := runAnnotationCmd(t, client, "delete", "data/team", "-k", "branch", "-n", "owner")

		assert.Equal(t, underlying, err)
		assert.EqualError(t, err, "404 Not Found. Annotation 'owner' was not found on resource 'conjur:policy:data/team'.")
	})

	t.Run("the server's missing-resource reason is kept", func(t *testing.T) {
		underlying := annotationServerError(404, `{"error":{"code":"not_found","message":"Branch 'data/team' not found"}}`)
		client := mockAnnotationClient{
			delete: func(conjurapi.AnnotationKind, string, string) error { return underlying },
		}

		_, _, err := runAnnotationCmd(t, client, "delete", "data/team", "-k", "branch", "-n", "owner")

		assert.Equal(t, underlying, err)
	})
}

func TestAnnotationCmdErrors(t *testing.T) {
	for _, tc := range []struct {
		name    string
		args    []string
		wantErr string
	}{
		{"set: missing value", []string{"set", "data/team", "-k", "branch", "-n", "owner"}, `required flag(s) "value" not set`},
		{"set: missing name", []string{"set", "data/team", "-k", "branch", "-v", "x"}, `required flag(s) "name" not set`},
		{"get: missing name", []string{"get", "data/team", "-k", "branch"}, `required flag(s) "name" not set`},
		{"delete: missing name", []string{"delete", "data/team", "-k", "branch"}, `required flag(s) "name" not set`},
		{"set: empty name", []string{"set", "data/team", "-k", "branch", "-n", "", "-v", "x"}, "Must specify --name"},
		{"list: missing kind", []string{"list", "data/team"}, `required flag(s) "kind" not set`},
		{"get: missing resource id", []string{"get", "-k", "branch", "-n", "owner"}, "accepts 1 arg(s), received 0"},
		{"delete: extra positional", []string{"delete", "data/team", "extra", "-k", "branch", "-n", "owner"}, "accepts 1 arg(s), received 2"},
		{"list: empty resource id", []string{"list", "", "-k", "branch"}, "Must specify a resource identifier"},
		{"list: a name flag", []string{"list", "data/team", "-k", "branch", "-n", "owner"}, "unknown shorthand flag: 'n'"},
		{"get: a value flag", []string{"get", "data/team", "-k", "branch", "-n", "owner", "-v", "x"}, "unknown shorthand flag: 'v'"},
	} {
		t.Run(tc.name+" is rejected before any client is created", func(t *testing.T) {
			created := false
			cmd := newAnnotationCommand(func(*cobra.Command) (annotationClient, error) {
				created = true
				return nil, nil
			})

			_, _, err := executeCommandForTest(t, cmd, append([]string{"annotation"}, tc.args...)...)

			assert.ErrorContains(t, err, tc.wantErr)
			assert.False(t, created, "the client must not be created")
		})
	}

	t.Run("a missing flag prints the help before the error", func(t *testing.T) {
		stdout, _, err := runAnnotationCmd(t, mockAnnotationClient{}, "set", "data/team", "-k", "branch", "-n", "owner")

		assert.EqualError(t, err, `required flag(s) "value" not set`)
		assert.Contains(t, stdout, "HELP LONG")
	})

	t.Run("no flag is marked required through Cobra", func(t *testing.T) {
		for _, verb := range newAnnotationCommand(nil).Commands() {
			verb.Flags().VisitAll(func(flag *pflag.Flag) {
				assert.Empty(t, flag.Annotations[cobra.BashCompOneRequiredFlag], "%s --%s", verb.Name(), flag.Name)
				assert.True(t, strings.HasPrefix(flag.Usage, "(Required) "), "%s --%s", verb.Name(), flag.Name)
			})
		}
	})

	t.Run("an unknown kind is left to the SDK", func(t *testing.T) {
		sdkErr := errors.New(`unsupported annotation kind "safe" (supported: branch, group, workload)`)
		var got conjurapi.AnnotationKind
		client := mockAnnotationClient{
			list: func(kind conjurapi.AnnotationKind, _ string) (map[string]string, error) {
				got = kind
				return nil, sdkErr
			},
		}

		_, _, err := runAnnotationCmd(t, client, "list", "data/team", "-k", "safe")

		assert.Equal(t, conjurapi.AnnotationKind("safe"), got)
		assert.Equal(t, sdkErr, err)
	})

	t.Run("the SDK's platform gate error is passed through", func(t *testing.T) {
		gate := errors.New("Branch Annotations API is not supported in Conjur Enterprise")
		client := mockAnnotationClient{
			list: func(conjurapi.AnnotationKind, string) (map[string]string, error) { return nil, gate },
		}

		_, _, err := runAnnotationCmd(t, client, "list", "data/team", "-k", "branch")

		assert.Equal(t, gate, err)
	})

	t.Run("a client factory error is returned", func(t *testing.T) {
		factoryErr := errors.New("not logged in")
		cmd := newAnnotationCommand(func(*cobra.Command) (annotationClient, error) { return nil, factoryErr })

		_, _, err := executeCommandForTest(t, cmd, "annotation", "list", "data/team", "-k", "branch")

		assert.Equal(t, factoryErr, err)
	})
}

func TestAnnotationKindCapabilityCoversTheSDK(t *testing.T) {
	var covered []conjurapi.AnnotationKind
	for kind := range annotationKindCapability {
		covered = append(covered, kind)
	}
	assert.ElementsMatch(t, conjurapi.SupportedAnnotationKinds(), covered)
}

func TestAnnotationPlatformGate(t *testing.T) {
	errClientBuilt := errors.New("client built")
	run := func(t *testing.T, config conjurapi.Config, args ...string) error {
		withCapabilityPlatform(t, config)
		cmd := newAnnotationCommand(func(*cobra.Command) (annotationClient, error) { return nil, errClientBuilt })
		_, _, err := executeCommandForTest(t, cmd, append([]string{"annotation"}, args...)...)
		return err
	}
	verbs := func(kind string) [][]string {
		return [][]string{
			{"set", "data/team", "-k", kind, "-n", "owner", "-v", "team-a"},
			{"get", "data/team", "-k", kind, "-n", "owner"},
			{"list", "data/team", "-k", kind},
			{"delete", "data/team", "-k", kind, "-n", "owner"},
		}
	}
	saas := conjurapi.Config{Environment: conjurapi.EnvironmentSaaS}

	for _, tc := range []struct {
		name    string
		config  conjurapi.Config
		kind    string
		refused bool
	}{
		{"group on SaaS", saas, "group", false},
		{"branch on SaaS", saas, "branch", false},
		{"workload on SaaS", saas, "workload", false},
		{"group on Self-Hosted " + contract.V2MinVersion, selfHosted(contract.V2MinVersion), "group", false},
		{"group on Self-Hosted 1.28.0", selfHosted("1.28.0"), "group", true},
		{"group on Self-Hosted with no cached version", selfHosted(""), "group", false},
		{"branch on Self-Hosted " + contract.V2MinVersion, selfHosted(contract.V2MinVersion), "branch", true},
		{"branch on Self-Hosted with no cached version", selfHosted(""), "branch", true},
		{"workload on Self-Hosted " + contract.V2MinVersion, selfHosted(contract.V2MinVersion), "workload", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, args := range verbs(tc.kind) {
				err := run(t, tc.config, args...)
				if tc.refused {
					var notSupported *contract.FeatureNotSupportedError
					assert.ErrorAs(t, err, &notSupported, args[0])
				} else {
					assert.ErrorIs(t, err, errClientBuilt, args[0])
				}
			}
		})
	}

	t.Run("checks group annotations when no kind is given, before the flag check", func(t *testing.T) {
		var notSupported *contract.FeatureNotSupportedError
		assert.ErrorAs(t, run(t, selfHosted("1.28.0"), "list", "data/team"), &notSupported)
	})

	t.Run("leaves an unknown kind to the SDK", func(t *testing.T) {
		assert.ErrorIs(t, run(t, selfHosted(contract.V2MinVersion), "list", "data/team", "-k", "foo"), errClientBuilt)
	})

	t.Run("names the command and the API in the message", func(t *testing.T) {
		assert.EqualError(t, run(t, selfHosted(contract.V2MinVersion), "set", "data/team", "-k", "branch", "-n", "owner", "-v", "team-a"),
			"conjur annotation set: Branch Annotations API is not supported in Idira Secrets Manager/Conjur OSS")
	})

	t.Run("checks a kind picked after the gate", func(t *testing.T) {
		withCapabilityPlatform(t, selfHosted(contract.V2MinVersion))
		cmd := &cobra.Command{Use: "list"}
		addAnnotationKindFlag(cmd)
		require.NoError(t, cmd.Flags().Set("kind", "branch"))

		_, err := resolveAnnotationTarget(cmd, "data/team")

		var notSupported *contract.FeatureNotSupportedError
		assert.ErrorAs(t, err, &notSupported)
	})
}

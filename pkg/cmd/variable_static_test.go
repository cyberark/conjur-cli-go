package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	api "github.com/cyberark/conjur-api-go/conjurapi"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// variableValueSentinel stands in for a secret value in responses and input,
// so tests can assert it never reaches the terminal.
const variableValueSentinel = "s3cr3t-sentinel-value"

// mockVariableStaticClient is a fake variableStaticClient. Calling a method whose func field
// is nil fails the test.
type mockVariableStaticClient struct {
	t           *testing.T
	create      func(api.StaticSecret) (*api.StaticSecretResponse, error)
	get         func(string) (*api.StaticSecretResponse, error)
	permissions func(string) (*api.PermissionResponse, error)
}

// allVariableStaticCommands is create, show and permissions list, each with a valid ID.
var allVariableStaticCommands = [][]string{
	{"create", "data/apps/db-password"},
	{"show", "data/apps/db-password"},
	{"permissions", "list", "data/apps/db-password"},
}

func (m mockVariableStaticClient) CreateStaticSecret(secret api.StaticSecret) (*api.StaticSecretResponse, error) {
	if m.create == nil {
		m.t.Fatal("unexpected CreateStaticSecret call")
	}
	return m.create(secret)
}

func (m mockVariableStaticClient) GetStaticSecretDetails(identifier string) (*api.StaticSecretResponse, error) {
	if m.get == nil {
		m.t.Fatal("unexpected GetStaticSecretDetails call")
	}
	return m.get(identifier)
}

func (m mockVariableStaticClient) GetStaticSecretPermissions(identifier string) (*api.PermissionResponse, error) {
	if m.permissions == nil {
		m.t.Fatal("unexpected GetStaticSecretPermissions call")
	}
	return m.permissions(identifier)
}

// runVariableStaticCmd runs `conjur variable <args...>` against client on a
// SaaS profile, with stdin as the command's input.
func runVariableStaticCmd(t *testing.T, client mockVariableStaticClient, stdin string, args ...string) (string, string, error) {
	t.Helper()
	withVariablePlatform(t, true)
	client.t = t

	root := newRootCommand()
	root.AddCommand(newVariableStaticTestCmd(func(*cobra.Command) (variableStaticClient, error) { return client, nil }))
	root.SetArgs(append([]string{"variable"}, args...))

	stdout, stderr := new(bytes.Buffer), new(bytes.Buffer)
	mockHelpText(root)
	root.SetOut(stdout)
	root.SetErr(stderr)
	root.SetIn(strings.NewReader(stdin))

	err := root.Execute()
	return stdout.String(), stderr.String(), err
}

// newVariableStaticTestCmd is the variable command with create, show and
// permissions list on clientFactory, and get and set on clients that fail.
func newVariableStaticTestCmd(clientFactory variableStaticClientFactoryFunc) *cobra.Command {
	cmd := newVariableCmd(
		func(*cobra.Command) (variableGetClient, error) { return nil, errors.New("unexpected get client") },
		func(*cobra.Command) (variableSetClient, error) { return nil, errors.New("unexpected set client") },
	)
	addVariableStaticCommands(cmd, clientFactory, false)
	return cmd
}

// sampleVariableStaticResponse is a server response that, like the real one may,
// carries the secret's value.
func sampleVariableStaticResponse() *api.StaticSecretResponse {
	return &api.StaticSecretResponse{
		StaticSecret: api.StaticSecret{
			Branch:      "/data/apps",
			Name:        "db-password",
			MimeType:    "text/plain",
			Value:       variableValueSentinel,
			Annotations: map[string]string{"owner": "team-a"},
		},
		Permissions: api.Permission{
			Subject:    api.Subject{Kind: "group", Id: "data/apps/devs"},
			Privileges: []string{"read"},
		},
	}
}

func returnSampleVariable(api.StaticSecret) (*api.StaticSecretResponse, error) {
	return sampleVariableStaticResponse(), nil
}

func getSampleVariable(string) (*api.StaticSecretResponse, error) {
	return sampleVariableStaticResponse(), nil
}

func sampleVariablePermissions(string) (*api.PermissionResponse, error) {
	return &api.PermissionResponse{
		Permission: []api.Permission{{Subject: api.Subject{Kind: "group", Id: "data/apps/devs"}, Privileges: []string{"read", "execute"}}},
		Count:      1,
	}, nil
}

func TestVariableCreate(t *testing.T) {
	t.Run("sends the branch, name and --data metadata", func(t *testing.T) {
		var sent api.StaticSecret
		client := mockVariableStaticClient{create: func(secret api.StaticSecret) (*api.StaticSecretResponse, error) {
			sent = secret
			return sampleVariableStaticResponse(), nil
		}}

		_, _, err := runVariableStaticCmd(t, client, "", "create", "data/apps/db-password", "--value", "v",
			"--data", `{"mime_type": "text/plain", "annotations": {"owner": "team-a"}, "permissions": [{"subject": {"kind": "group", "id": "data/apps/devs"}, "privileges": ["read"]}]}`)

		require.NoError(t, err)
		assert.Equal(t, api.StaticSecret{
			Branch:      "/data/apps",
			Name:        "db-password",
			MimeType:    "text/plain",
			Value:       "v",
			Annotations: map[string]string{"owner": "team-a"},
			Permissions: []api.Permission{{Subject: api.Subject{Kind: "group", Id: "data/apps/devs"}, Privileges: []string{"read"}}},
		}, sent)
	})

	t.Run("value and --data are optional", func(t *testing.T) {
		var sent api.StaticSecret
		client := mockVariableStaticClient{create: func(secret api.StaticSecret) (*api.StaticSecretResponse, error) {
			sent = secret
			return sampleVariableStaticResponse(), nil
		}}

		_, _, err := runVariableStaticCmd(t, client, "", "create", "data/apps/db-password")

		require.NoError(t, err)
		assert.Equal(t, api.StaticSecret{Branch: "/data/apps", Name: "db-password"}, sent)
	})

	t.Run("accepts a rooted variable-id", func(t *testing.T) {
		var sent api.StaticSecret
		client := mockVariableStaticClient{create: func(secret api.StaticSecret) (*api.StaticSecretResponse, error) {
			sent = secret
			return sampleVariableStaticResponse(), nil
		}}

		_, _, err := runVariableStaticCmd(t, client, "", "create", "/data/apps/db-password")

		require.NoError(t, err)
		assert.Equal(t, "/data/apps", sent.Branch)
		assert.Equal(t, "db-password", sent.Name)
	})

	t.Run("default output is the metadata report", func(t *testing.T) {
		stdout, _, err := runVariableStaticCmd(t, mockVariableStaticClient{create: returnSampleVariable}, "", "create", "data/apps/db-password")

		require.NoError(t, err)
		assert.Contains(t, stdout, "db-password")
		assert.Contains(t, stdout, "/data/apps")
		assert.Contains(t, stdout, "text/plain")
		assert.Contains(t, stdout, "team-a")
	})

	t.Run("--output json emits the metadata", func(t *testing.T) {
		stdout, _, err := runVariableStaticCmd(t, mockVariableStaticClient{create: returnSampleVariable}, "", "create", "data/apps/db-password", "--output", "json")

		require.NoError(t, err)
		var got map[string]any
		require.NoError(t, json.Unmarshal([]byte(stdout), &got))
		assert.Equal(t, "db-password", got["name"])
		assert.Equal(t, "/data/apps", got["branch"])
		assert.Equal(t, "text/plain", got["mime_type"])
		assert.Equal(t, map[string]any{"owner": "team-a"}, got["annotations"])
	})

	t.Run("rejects --data that disagrees with variable-id", func(t *testing.T) {
		for _, data := range []string{`{"name": "other"}`, `{"branch": "data/other"}`} {
			_, _, err := runVariableStaticCmd(t, mockVariableStaticClient{}, "", "create", "data/apps/db-password", "--data", data)
			assert.ErrorContains(t, err, "but variable-id")
		}
	})

	t.Run("accepts --data that matches variable-id", func(t *testing.T) {
		_, _, err := runVariableStaticCmd(t, mockVariableStaticClient{create: returnSampleVariable}, "", "create", "data/apps/db-password",
			"--data", `{"name": "db-password", "branch": "/data/apps"}`)
		assert.NoError(t, err)
	})

	t.Run("rejects unknown --data fields", func(t *testing.T) {
		_, _, err := runVariableStaticCmd(t, mockVariableStaticClient{}, "", "create", "data/apps/db-password", "--data", `{"mimetype": "text/plain"}`)
		assert.ErrorContains(t, err, `unknown field "mimetype"`)
	})

	t.Run("rejects malformed --data", func(t *testing.T) {
		_, _, err := runVariableStaticCmd(t, mockVariableStaticClient{}, "", "create", "data/apps/db-password", "--data", `{"mime_type": `)
		assert.ErrorContains(t, err, "failed to parse --data JSON")

		_, _, err = runVariableStaticCmd(t, mockVariableStaticClient{}, "", "create", "data/apps/db-password", "--data", `{} {}`)
		assert.ErrorContains(t, err, "unexpected data after the top-level object")
	})

	t.Run("refuses a value in --data without echoing it", func(t *testing.T) {
		stdout, stderr, err := runVariableStaticCmd(t, mockVariableStaticClient{}, "", "create", "data/apps/db-password",
			"--data", `{"value": "`+variableValueSentinel+`"}`)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "--value or --file")
		assert.NotContains(t, err.Error()+stdout+stderr, variableValueSentinel)
	})

	t.Run("returns the server's error", func(t *testing.T) {
		client := mockVariableStaticClient{create: func(api.StaticSecret) (*api.StaticSecretResponse, error) {
			return nil, errors.New("409 Conflict")
		}}
		_, _, err := runVariableStaticCmd(t, client, "", "create", "data/apps/db-password")
		assert.EqualError(t, err, "409 Conflict")
	})
}

// TestVariableCreateValueInput checks the value input against ADR 0003 and
// against 'conjur variable set', which it must match exactly.
func TestVariableCreateValueInput(t *testing.T) {
	createWith := func(t *testing.T, stdin string, args ...string) (string, error) {
		t.Helper()
		var sent api.StaticSecret
		client := mockVariableStaticClient{create: func(secret api.StaticSecret) (*api.StaticSecretResponse, error) {
			sent = secret
			return sampleVariableStaticResponse(), nil
		}}
		_, _, err := runVariableStaticCmd(t, client, stdin, append([]string{"create", "data/apps/db-password"}, args...)...)
		return sent.Value, err
	}

	t.Run("-f - round-trips piped bytes, trailing newline included", func(t *testing.T) {
		piped := "piped-secret\n"
		value, err := createWith(t, piped, "-f", "-")
		require.NoError(t, err)
		assert.Equal(t, piped, value)
	})

	t.Run("-f - preserves leading and inner whitespace and binary-ish bytes", func(t *testing.T) {
		piped := "  line one\r\n\tline two\x00\n\n"
		value, err := createWith(t, piped, "--file", "-")
		require.NoError(t, err)
		assert.Equal(t, piped, value)
	})

	t.Run("--trim-whitespace trims stdin-sourced value", func(t *testing.T) {
		value, err := createWith(t, "  piped-secret \n", "-f", "-", "--trim-whitespace")
		require.NoError(t, err)
		assert.Equal(t, "piped-secret", value)
	})

	t.Run("--trim-whitespace trims --value", func(t *testing.T) {
		value, err := createWith(t, "", "--value", " v \n", "--trim-whitespace")
		require.NoError(t, err)
		assert.Equal(t, "v", value)
	})

	t.Run("--value is used as given", func(t *testing.T) {
		value, err := createWith(t, "", "-v", " v \n")
		require.NoError(t, err)
		assert.Equal(t, " v \n", value)
	})

	t.Run("--file reads a file's raw bytes", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "value.txt")
		require.NoError(t, os.WriteFile(path, []byte("from-file\n"), 0o600))

		value, err := createWith(t, "", "-f", path)
		require.NoError(t, err)
		assert.Equal(t, "from-file\n", value)
	})

	t.Run("a non-UTF-8 value from stdin is refused", func(t *testing.T) {
		_, err := createWith(t, "\xff\xfe\x00AB", "--file", "-")
		assert.ErrorContains(t, err, "not valid UTF-8")
		assert.ErrorContains(t, err, "conjur variable set")
	})

	t.Run("a non-UTF-8 --file is refused", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "keystore.p12")
		require.NoError(t, os.WriteFile(path, []byte{0xff, 0xfe, 0x00, 'A', 'B'}, 0o600))

		_, err := createWith(t, "", "--file", path)
		assert.ErrorContains(t, err, "not valid UTF-8")
	})

	t.Run("an unreadable --file fails", func(t *testing.T) {
		_, err := createWith(t, "", "-f", filepath.Join(t.TempDir(), "missing"))
		assert.ErrorContains(t, err, "failed to read file")
	})

	t.Run("--value and --file together fail", func(t *testing.T) {
		_, err := createWith(t, "x", "--value", "v", "--file", "-")
		assert.ErrorContains(t, err, "at most one of --value or --file")
	})

	t.Run("an explicit empty --value and --file together fail", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "value.txt")
		require.NoError(t, os.WriteFile(path, []byte("from-file"), 0o600))

		_, err := createWith(t, "", "--value", "", "--file", path)
		assert.ErrorContains(t, err, "at most one of --value or --file")
	})

	t.Run("matches variable set byte for byte", func(t *testing.T) {
		inputs := []struct {
			stdin string
			args  []string
		}{
			{"piped-secret\n", []string{"-f", "-"}},
			{"  piped-secret \n", []string{"-f", "-", "--trim-whitespace"}},
			{"", []string{"-f", "-"}},
			{"", []string{"-v", " v \n"}},
			{"", []string{"-v", " v \n", "--trim-whitespace"}},
		}
		for _, in := range inputs {
			var variableValue string
			variableClient := mockVariableClient{t: t, set: func(_ *testing.T, _, value string) error {
				variableValue = value
				return nil
			}}
			variableCmd := newVariableCmd(
				func(*cobra.Command) (variableGetClient, error) { return variableClient, nil },
				func(*cobra.Command) (variableSetClient, error) { return variableClient, nil },
			)
			_, _, err := executeVariableSetForTest(t, variableCmd, in.stdin, append([]string{"variable", "set", "-i", "foo"}, in.args...)...)
			require.NoError(t, err)

			secretValue, err := createWith(t, in.stdin, in.args...)
			require.NoError(t, err)

			assert.Equal(t, variableValue, secretValue, "stdin %q, args %q", in.stdin, in.args)
		}
	})
}

func TestVariableShow(t *testing.T) {
	t.Run("asks for the variable-id", func(t *testing.T) {
		var asked string
		client := mockVariableStaticClient{get: func(id string) (*api.StaticSecretResponse, error) {
			asked = id
			return sampleVariableStaticResponse(), nil
		}}

		_, _, err := runVariableStaticCmd(t, client, "", "show", "/data/apps/db-password")

		require.NoError(t, err)
		assert.Equal(t, "data/apps/db-password", asked)
	})

	t.Run("default output is the metadata report", func(t *testing.T) {
		stdout, _, err := runVariableStaticCmd(t, mockVariableStaticClient{get: getSampleVariable}, "", "show", "data/apps/db-password")

		require.NoError(t, err)
		assert.Contains(t, stdout, "db-password")
		assert.Contains(t, stdout, "/data/apps")
		assert.Contains(t, stdout, "text/plain")
		assert.Contains(t, stdout, "team-a")
	})

	t.Run("--output json emits the metadata", func(t *testing.T) {
		stdout, _, err := runVariableStaticCmd(t, mockVariableStaticClient{get: getSampleVariable}, "", "show", "data/apps/db-password", "--output", "json")

		require.NoError(t, err)
		var got map[string]any
		require.NoError(t, json.Unmarshal([]byte(stdout), &got))
		assert.Equal(t, map[string]any{
			"branch":      "/data/apps",
			"name":        "db-password",
			"mime_type":   "text/plain",
			"annotations": map[string]any{"owner": "team-a"},
		}, got)
	})

	t.Run("--output yaml uses the same keys as json", func(t *testing.T) {
		stdout, _, err := runVariableStaticCmd(t, mockVariableStaticClient{get: getSampleVariable}, "", "show", "data/apps/db-password", "--output", "yaml")

		require.NoError(t, err)
		assert.Contains(t, stdout, "mime_type: text/plain")
		assert.Contains(t, stdout, "branch: /data/apps")
	})

	t.Run("leaves permissions to permissions list", func(t *testing.T) {
		// The server's "permissions" is only a link to the permissions route.
		stdout, _, err := runVariableStaticCmd(t, mockVariableStaticClient{get: getSampleVariable}, "", "show", "data/apps/db-password", "--output", "json")

		require.NoError(t, err)
		assert.NotContains(t, stdout, "permissions")
	})

	t.Run("fails when the server answers with something else", func(t *testing.T) {
		// What a permissions response decodes to: no branch, no name.
		client := mockVariableStaticClient{get: func(string) (*api.StaticSecretResponse, error) {
			return &api.StaticSecretResponse{}, nil
		}}
		stdout, _, err := runVariableStaticCmd(t, client, "", "show", "data/apps/permissions")

		assert.EqualError(t, err, `the server did not return variable "data/apps/permissions"`)
		assert.NotContains(t, stdout, "Branch:")
	})

	t.Run("returns the server's error", func(t *testing.T) {
		client := mockVariableStaticClient{get: func(string) (*api.StaticSecretResponse, error) {
			return nil, errors.New("404 Not Found")
		}}
		_, _, err := runVariableStaticCmd(t, client, "", "show", "data/apps/db-password")
		assert.EqualError(t, err, "404 Not Found")
	})
}

func TestVariablePermissionsList(t *testing.T) {
	t.Run("asks for the variable-id", func(t *testing.T) {
		var asked string
		client := mockVariableStaticClient{permissions: func(id string) (*api.PermissionResponse, error) {
			asked = id
			return sampleVariablePermissions(id)
		}}

		_, _, err := runVariableStaticCmd(t, client, "", "permissions", "list", "data/apps/db-password")

		require.NoError(t, err)
		assert.Equal(t, "data/apps/db-password", asked)
	})

	t.Run("default output is the shared permission list", func(t *testing.T) {
		stdout, _, err := runVariableStaticCmd(t, mockVariableStaticClient{permissions: sampleVariablePermissions}, "", "permissions", "list", "data/apps/db-password")
		require.NoError(t, err)

		// Rendered by the same layer as 'conjur permission list'.
		want := new(bytes.Buffer)
		cmd := newTestCmdWithOutputContext(false)
		cmd.SetOut(want)
		resp, _ := sampleVariablePermissions("")
		require.NoError(t, renderPermissions(cmd, resp.Permission))
		assert.Equal(t, want.String(), stdout)
		assert.Contains(t, stdout, "data/apps/devs")
	})

	t.Run("--output json emits the permissions only", func(t *testing.T) {
		stdout, _, err := runVariableStaticCmd(t, mockVariableStaticClient{permissions: sampleVariablePermissions}, "", "permissions", "list", "data/apps/db-password", "--output", "json")

		require.NoError(t, err)
		var got []map[string]any
		require.NoError(t, json.Unmarshal([]byte(stdout), &got))
		require.Len(t, got, 1)
		assert.Equal(t, map[string]any{"kind": "group", "id": "data/apps/devs"}, got[0]["subject"])
		assert.Equal(t, []any{"read", "execute"}, got[0]["privileges"])
	})

	t.Run("an empty list is an empty JSON array", func(t *testing.T) {
		client := mockVariableStaticClient{permissions: func(string) (*api.PermissionResponse, error) {
			return &api.PermissionResponse{}, nil
		}}
		stdout, _, err := runVariableStaticCmd(t, client, "", "permissions", "list", "data/apps/db-password", "--output", "json")

		require.NoError(t, err)
		assert.JSONEq(t, "[]", stdout)
	})
}

// TestVariableStaticNeverPrintsValue checks that create, show and permissions
// list never put the value on the terminal, in any output format, even when the server returns it.
func TestVariableStaticNeverPrintsValue(t *testing.T) {
	client := mockVariableStaticClient{
		create: returnSampleVariable,
		get:    getSampleVariable,
		permissions: func(string) (*api.PermissionResponse, error) {
			return &api.PermissionResponse{Permission: []api.Permission{{Subject: api.Subject{Kind: "group", Id: "data/apps/devs"}, Privileges: []string{"read"}}}}, nil
		},
	}
	formats := [][]string{nil, {"--output", "plain"}, {"--output", "json"}, {"--output", "yaml"}, {"--output", "table"}, {"--interactive"}}

	for _, args := range allVariableStaticCommands {
		for _, format := range formats {
			name := strings.Join(append(append([]string{}, args[:len(args)-1]...), format...), " ")
			t.Run(name, func(t *testing.T) {
				full := append(append([]string{}, args...), format...)
				if args[0] == "create" {
					full = append(full, "--value", variableValueSentinel)
				}
				stdout, stderr, err := runVariableStaticCmd(t, client, "", full...)
				require.NoError(t, err)
				assert.NotContains(t, stdout, variableValueSentinel)
				assert.NotContains(t, stderr, variableValueSentinel)
			})
		}
	}

	t.Run("a failed create does not echo the value", func(t *testing.T) {
		failing := mockVariableStaticClient{create: func(api.StaticSecret) (*api.StaticSecretResponse, error) {
			return nil, errors.New("422 Unprocessable Entity")
		}}
		stdout, stderr, err := runVariableStaticCmd(t, failing, variableValueSentinel, "create", "data/apps/db-password", "-f", "-")
		require.Error(t, err)
		assert.NotContains(t, err.Error()+stdout+stderr, variableValueSentinel)
	})

	t.Run("the rendered type has no value field", func(t *testing.T) {
		for field := range reflect.TypeFor[variableMetadata]().Fields() {
			tag, _, _ := strings.Cut(field.Tag.Get("json"), ",")
			assert.NotEqual(t, "value", tag, "field %s", field.Name)
			assert.NotEqual(t, "Value", field.Name)
		}
	})
}

func TestVariableStaticSelfHostedGate(t *testing.T) {
	selfHosted := func(t *testing.T, args ...string) error {
		withVariablePlatform(t, false)
		cmd := newVariableStaticTestCmd(func(*cobra.Command) (variableStaticClient, error) {
			t.Fatal("no client may be built on Self-Hosted")
			return nil, nil
		})
		_, _, err := executeCommandForTest(t, cmd, append([]string{"variable"}, args...)...)
		return err
	}

	for _, args := range allVariableStaticCommands {
		t.Run(strings.Join(args[:len(args)-1], " "), func(t *testing.T) {
			err := selfHosted(t, args...)
			assert.ErrorIs(t, err, errVariableStaticSelfHosted)
			assert.NotContains(t, err.Error(), "404")
		})
	}

	t.Run("fires before positional validation", func(t *testing.T) {
		assert.ErrorIs(t, selfHosted(t, "show"), errVariableStaticSelfHosted)
		assert.ErrorIs(t, selfHosted(t, "permissions", "list"), errVariableStaticSelfHosted)
	})

	t.Run("names Self-Hosted and the commands to use instead", func(t *testing.T) {
		err := selfHosted(t, "show", "data/apps/db-password")
		assert.ErrorContains(t, err, "not supported on Self-Hosted")
		assert.ErrorContains(t, err, "conjur resource show")
	})
}

// Cannot run with t.Parallel(): overrides package-level prompting seams.
func TestVariableStaticPositionalID(t *testing.T) {
	client := mockVariableStaticClient{create: returnSampleVariable, get: getSampleVariable, permissions: sampleVariablePermissions}

	for _, args := range allVariableStaticCommands {
		verb := slices.Clip(args[:len(args)-1])
		t.Run(strings.Join(verb, " "), func(t *testing.T) {
			t.Run("missing variable-id fails without a TTY", func(t *testing.T) {
				withPromptingSeams(t, false)
				_, _, err := runVariableStaticCmd(t, client, "", verb...)
				assert.ErrorContains(t, err, "accepts 1 arg(s), received 0")
			})

			t.Run("--interactive without a TTY still fails", func(t *testing.T) {
				withPromptingSeams(t, false)
				_, _, err := runVariableStaticCmd(t, client, "", append(verb, "--interactive")...)
				assert.ErrorContains(t, err, "accepts 1 arg(s), received 0")
			})

			t.Run("a TTY without --interactive does not prompt", func(t *testing.T) {
				withPromptingSeams(t, true)
				_, _, err := runVariableStaticCmd(t, client, "", verb...)
				assert.ErrorContains(t, err, "accepts 1 arg(s), received 0")
			})

			t.Run("--interactive on a TTY prompts", func(t *testing.T) {
				withPromptingSeams(t, true, "data/apps/db-password")
				_, _, err := runVariableStaticCmd(t, client, "", append(verb, "--interactive")...)
				assert.NoError(t, err)
			})

			t.Run("extra arguments fail", func(t *testing.T) {
				_, _, err := runVariableStaticCmd(t, client, "", append(append([]string{}, args...), "extra")...)
				assert.ErrorContains(t, err, "accepts 1 arg(s), received 2")
			})
		})
	}
}

func TestVariableStaticIDValidation(t *testing.T) {
	for _, id := range []string{"db-password", "data//db", "data/../db", "data/./db", "data/apps/", "../db", "data/db?x=1", "data/db#x", "data/%2e%2e/db"} {
		t.Run(id, func(t *testing.T) {
			_, _, err := runVariableStaticCmd(t, mockVariableStaticClient{}, "", "show", id)
			assert.ErrorContains(t, err, "invalid variable-id")
		})
	}

	t.Run("an unqualified name suggests the qualified form", func(t *testing.T) {
		_, _, err := runVariableStaticCmd(t, mockVariableStaticClient{}, "", "show", "db-password")
		assert.ErrorContains(t, err, "data/db-password")
	})
}

// TestVariableStaticCommandConventions checks the ADR 0004 and help-text rules
// across create, show and permissions list.
func TestVariableStaticCommandConventions(t *testing.T) {
	cmd := &cobra.Command{Use: "variable"}
	addVariableStaticCommands(cmd, variableStaticClientFactory, false)

	var visit func(c *cobra.Command)
	visit = func(c *cobra.Command) {
		t.Run(c.CommandPath(), func(t *testing.T) {
			c.Flags().VisitAll(func(f *pflag.Flag) {
				assert.NotEqual(t, "id", f.Name, "no identifier flag (ADR 0004)")
				assert.NotEqual(t, "i", f.Shorthand, "no -i (ADR 0004)")
			})
			if c.Runnable() {
				assert.Contains(t, c.Long, "Examples:")
				assert.Contains(t, c.Use, "<variable-id>")
			}
		})
		for _, sub := range c.Commands() {
			visit(sub)
		}
	}
	for _, sub := range cmd.Commands() {
		visit(sub)
	}
}

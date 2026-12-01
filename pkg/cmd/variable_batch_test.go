package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/cyberark/conjur-api-go/conjurapi"
	"github.com/cyberark/conjur-api-go/conjurapi/contract"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mixedSecrets is a V2 batch answer with one value, one empty value and two
// failures.
var mixedSecrets = []conjurapi.SecretValue{
	{ID: "data/a", Value: "value-a", Status: 200},
	{ID: "data/empty", Value: "", Status: 204},
	{ID: "data/denied", Status: 403, Description: "Forbidden"},
	{ID: "data/missing", Status: 404},
}

// executeVariableGetStatusForTest runs `conjur <args...>` on a SaaS profile,
// with a "variable get" client that answers V2 batches with respond. Its v1
// client has no single-variable read, so --status reading through v1 panics.
func executeVariableGetStatusForTest(
	t *testing.T, respond func([]string) (*conjurapi.BatchSecretResponse, error), stdin string, args ...string,
) (string, string, error, *mockVariableV2Batcher) {
	t.Helper()
	withVariablePlatform(t, true)
	v1, _ := newV1VariableClient(t)
	v2 := &mockVariableV2Batcher{respond: respond}
	cmd := newVariableCmd(
		func(*cobra.Command) (variableGetClient, error) {
			return variableGetClientFor(saasVariableConfig(), v1, v2), nil
		},
		func(*cobra.Command) (variableSetClient, error) { return v1, nil },
	)
	stdout, stderr, err := executeVariableSetForTest(t, cmd, stdin, args...)
	return stdout, stderr, err, v2
}

// withVariablePlatform points the platform gates of variable get --status and
// of create, show and permissions list at a SaaS or Self-Hosted profile for
// the duration of the test.
func withVariablePlatform(t *testing.T, saas bool) {
	t.Helper()
	origStatus, origStatic := variableStatusConfig, variableStaticConfig
	t.Cleanup(func() { variableStatusConfig, variableStaticConfig = origStatus, origStatic })
	environment := conjurapi.EnvironmentSH
	if saas {
		environment = conjurapi.EnvironmentSaaS
	}
	config := func() (conjurapi.Config, error) {
		return conjurapi.Config{ApplianceURL: "https://example.secretsmgr.cyberark.cloud/api", Account: "conjur", Environment: environment}, nil
	}
	variableStatusConfig, variableStaticConfig = config, config
}

// mixedBatch answers with mixedSecrets.
func mixedBatch([]string) (*conjurapi.BatchSecretResponse, error) {
	return &conjurapi.BatchSecretResponse{Secrets: mixedSecrets}, nil
}

// assertPartialFailure checks that err is the one variable get --status fails
// with when some of the variables couldn't be retrieved: exit code 2, and msg,
// printed unless silent.
func assertPartialFailure(t *testing.T, err error, msg string, silent bool) {
	t.Helper()
	assert.EqualError(t, err, msg)
	assert.Equal(t, exitPartialFailure, exitCode(err))
	assertSilent(t, err, silent)
}

func assertSilent(t *testing.T, err error, silent bool) {
	t.Helper()
	var e *exitCodeError
	require.ErrorAs(t, err, &e)
	assert.Equal(t, silent, e.Silent())
}

func noBatchCall(ids []string) (*conjurapi.BatchSecretResponse, error) {
	return nil, fmt.Errorf("no request expected, got one for %v", ids)
}

func writeVariableIDsFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "variable-ids.txt")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

func TestVariableGetStatus(t *testing.T) {
	t.Run("prints a table of every variable, exits 2", func(t *testing.T) {
		stdout, _, err, v2 := executeVariableGetStatusForTest(t, mixedBatch, "",
			"variable", "get", "-i", "data/a,data/empty,data/denied,data/missing,data/a", "--status")
		assertPartialFailure(t, err, "2 of the 4 variables could not be retrieved", false)
		require.Len(t, v2.calls, 1)
		assert.Equal(t, []string{"data/a", "data/empty", "data/denied", "data/missing"}, v2.calls[0], "duplicates are dropped")
		// PlainList pads every cell but a row's last one, so a row with no
		// value ends in spaces.
		assert.Equal(t, "ID            Description  Status  Value\n"+
			"data/a                     200     value-a\n\n"+
			"data/empty                 204     \n\n"+
			"data/denied   Forbidden    403     \n\n"+
			"data/missing               404     \n", stdout)
	})

	t.Run("--output json prints only the result, exits 2 silently", func(t *testing.T) {
		stdout, _, err, _ := executeVariableGetStatusForTest(t, mixedBatch, "",
			"variable", "get", "-i", "data/a,data/empty,data/denied,data/missing", "--status", "--output", "json")
		assertPartialFailure(t, err, "2 of the 4 variables could not be retrieved", true)
		var got []conjurapi.SecretValue
		require.NoError(t, json.Unmarshal([]byte(stdout), &got), stdout)
		assert.Equal(t, mixedSecrets, got)
	})

	formats := []struct {
		args   []string
		silent bool
	}{
		{[]string{"--json"}, true},
		{[]string{"--yaml"}, true},
		{[]string{"--columns=id,status"}, true},
		{[]string{"--template={{range .}}{{.id}}{{end}}"}, true},
		{[]string{"--plain"}, false},
		{[]string{"--table"}, false},
	}
	for _, tc := range formats {
		t.Run(fmt.Sprintf("%s reports the failure silently: %t", tc.args[0], tc.silent), func(t *testing.T) {
			_, _, err, _ := executeVariableGetStatusForTest(t, mixedBatch, "",
				append([]string{"variable", "get", "-i", "data/a", "--status"}, tc.args...)...)
			assertPartialFailure(t, err, "2 of the 4 variables could not be retrieved", tc.silent)
		})
	}

	t.Run("--columns prints the chosen columns", func(t *testing.T) {
		stdout, _, _, _ := executeVariableGetStatusForTest(t, mixedBatch, "",
			"variable", "get", "-i", "data/a", "--status", "--columns", "id,status")
		assert.Contains(t, stdout, "data/denied")
		assert.Contains(t, stdout, "403")
		assert.NotContains(t, stdout, "value-a")
	})

	t.Run("exits 1 when none of the variables could be retrieved", func(t *testing.T) {
		failed := func([]string) (*conjurapi.BatchSecretResponse, error) {
			return &conjurapi.BatchSecretResponse{Secrets: []conjurapi.SecretValue{
				{ID: "data/denied", Status: 403, Description: "Forbidden"},
				{ID: "data/missing", Status: 404, Description: "Not Found"},
			}}, nil
		}
		stdout, _, err, _ := executeVariableGetStatusForTest(t, failed, "", "variable", "get", "-i", "data/denied,data/missing", "--status")
		assert.EqualError(t, err, "none of the 2 variables could be retrieved")
		assert.Equal(t, 1, exitCode(err))
		assertSilent(t, err, false)
		assert.Contains(t, stdout, "data/denied   Forbidden    403")
		assert.Contains(t, stdout, "data/missing  Not Found    404")

		stdout, _, err, _ = executeVariableGetStatusForTest(t, failed, "", "variable", "get", "-i", "data/denied,data/missing", "--status", "--json")
		assert.EqualError(t, err, "none of the 2 variables could be retrieved")
		assert.Equal(t, 1, exitCode(err))
		assertSilent(t, err, true)
		assert.Contains(t, stdout, `"status": 403`, "--output json still prints the statuses")
	})

	t.Run("an empty value counts as retrieved, exits 0", func(t *testing.T) {
		empty := func([]string) (*conjurapi.BatchSecretResponse, error) {
			return &conjurapi.BatchSecretResponse{Secrets: []conjurapi.SecretValue{{ID: "data/empty", Status: 204}}}, nil
		}
		stdout, _, err, _ := executeVariableGetStatusForTest(t, empty, "", "variable", "get", "-i", "data/empty", "--status")
		require.NoError(t, err)
		assert.Equal(t, "ID          Status  Value\ndata/empty  204     \n", stdout)
	})

	t.Run("control characters in the server's text aren't printed", func(t *testing.T) {
		hostile := func([]string) (*conjurapi.BatchSecretResponse, error) {
			return &conjurapi.BatchSecretResponse{Secrets: []conjurapi.SecretValue{
				{ID: "data/a\x1b[2J", Status: 500, Description: "boom\x1b]0;pwned\x07"},
				{ID: "data/b", Value: "ok\x1b[31m", Status: 200},
			}}, nil
		}
		stdout, _, err, _ := executeVariableGetStatusForTest(t, hostile, "", "variable", "get", "-i", "data/a,data/b", "--status")
		assertPartialFailure(t, err, "1 of the 2 variables could not be retrieved", false)
		assert.NotContains(t, stdout, "\x1b")
		assert.NotContains(t, stdout, "\x07")
		assert.Contains(t, stdout, "data/a[2J")
	})

	t.Run("strips the account and kind prefix and one leading slash", func(t *testing.T) {
		_, _, _, v2 := executeVariableGetStatusForTest(t, mixedBatch, "",
			"variable", "get", "-i", "conjur:variable:data/a,variable:data/b,/data/c,data/a", "--status")
		require.Len(t, v2.calls, 1)
		assert.Equal(t, []string{"data/a", "data/b", "data/c"}, v2.calls[0])
	})

	t.Run("more IDs than one request takes are split", func(t *testing.T) {
		ids := make([]string, conjurapi.MaxSecretsInSingleBatch+1)
		for i := range ids {
			ids[i] = fmt.Sprintf("data/secret%d", i)
		}
		all := func(ids []string) (*conjurapi.BatchSecretResponse, error) {
			secrets := make([]conjurapi.SecretValue, len(ids))
			for i, id := range ids {
				secrets[i] = conjurapi.SecretValue{ID: id, Value: "v", Status: 200}
			}
			return &conjurapi.BatchSecretResponse{Secrets: secrets}, nil
		}
		stdout, _, err, v2 := executeVariableGetStatusForTest(t, all, writeIDs(ids), "variable", "get", "-f", "-", "--status", "--json")
		require.NoError(t, err)
		require.Len(t, v2.calls, 2)
		assert.Len(t, v2.calls[0], conjurapi.MaxSecretsInSingleBatch)
		assert.Len(t, v2.calls[1], 1)
		var got []conjurapi.SecretValue
		require.NoError(t, json.Unmarshal([]byte(stdout), &got))
		assert.Len(t, got, conjurapi.MaxSecretsInSingleBatch+1)
	})

	t.Run("passes a request error through", func(t *testing.T) {
		refused := func([]string) (*conjurapi.BatchSecretResponse, error) {
			return nil, errors.New("422 Unprocessable Entity")
		}
		_, _, err, _ := executeVariableGetStatusForTest(t, refused, "", "variable", "get", "-i", "data/a", "--status")
		assert.EqualError(t, err, "422 Unprocessable Entity")
		assert.Equal(t, 1, exitCode(err))
	})

	t.Run("--version can't be combined with --status", func(t *testing.T) {
		_, _, err, v2 := executeVariableGetStatusForTest(t, noBatchCall, "", "variable", "get", "-i", "data/a", "-v", "1", "--status")
		assert.EqualError(t, err, "version can not be used with --status")
		assert.Empty(t, v2.calls)
	})

	t.Run("refuses an empty ID before any request", func(t *testing.T) {
		_, _, err, v2 := executeVariableGetStatusForTest(t, noBatchCall, "", "variable", "get", "-i", ",", "--status")
		assert.Error(t, err)
		assert.Empty(t, v2.calls)
	})

	t.Run("IDs V2 doesn't take aren't sent or read, and are listed as not retrieved", func(t *testing.T) {
		stdout, _, err, v2 := executeVariableGetStatusForTest(t, allValues, "",
			"variable", "get", "-i", "data/a,conjur/authn-jwt/app/issuer,data/dynamic/aws,data/b", "--status", "--json")
		assertPartialFailure(t, err, "2 of the 4 variables could not be retrieved", true)
		require.Len(t, v2.calls, 1)
		assert.Equal(t, []string{"data/a", "data/b"}, v2.calls[0], "only the IDs V2 takes are sent to it")
		var got []conjurapi.SecretValue
		require.NoError(t, json.Unmarshal([]byte(stdout), &got), stdout)
		assert.Equal(t, []conjurapi.SecretValue{
			{ID: "data/a", Value: "value of data/a", Status: 200},
			{ID: "data/b", Value: "value of data/b", Status: 200},
			{ID: "conjur/authn-jwt/app/issuer", Status: 422, Description: "--status reads only variables under data/, " +
				"outside data/dynamic/; get this one with 'conjur variable get -i conjur/authn-jwt/app/issuer'"},
			{ID: "data/dynamic/aws", Status: 422, Description: "--status reads only variables under data/, " +
				"outside data/dynamic/; get this one with 'conjur variable get -i data/dynamic/aws'"},
		}, got)
	})

	t.Run("only IDs V2 doesn't take: no request, exit 1", func(t *testing.T) {
		stdout, _, err, v2 := executeVariableGetStatusForTest(t, noBatchCall, "",
			"variable", "get", "-i", "conjur/x,variable:conjur/y", "--status")
		assert.EqualError(t, err, "none of the 2 variables could be retrieved")
		assert.Equal(t, 1, exitCode(err))
		assert.Empty(t, v2.calls)
		assert.Contains(t, stdout, "conjur/x")
		assert.Contains(t, stdout, "variable:conjur/y", "listed under the ID as given")
		assert.Contains(t, stdout, "422")
	})
}

func writeIDs(ids []string) string {
	content := ""
	for _, id := range ids {
		content += id + "\n"
	}
	return content
}

func TestVariableGetFile(t *testing.T) {
	t.Run("--file reads the IDs from a file, one per line, as they are", func(t *testing.T) {
		path := writeVariableIDsFile(t, "data/a\r\ndata/b\n\n  data/c with spaces \t\ndata/a\ndata/d")
		stdout, _, _, v2 := executeVariableGetStatusForTest(t, mixedBatch, "", "variable", "get", "--file", path, "--status", "--json")
		require.Len(t, v2.calls, 1)
		assert.Equal(t, []string{"data/a", "data/b", "data/d"}, v2.calls[0])
		// Kept as it is, so it doesn't start with data/: V2 would refuse the
		// whole request, so it isn't sent and is listed as not retrieved.
		assert.Contains(t, stdout, `"id": "  data/c with spaces \t"`)
	})

	t.Run("-f - reads the IDs from stdin", func(t *testing.T) {
		_, _, _, v2 := executeVariableGetStatusForTest(t, mixedBatch, "data/a\ndata/b\n", "variable", "get", "-f", "-", "--status")
		require.Len(t, v2.calls, 1)
		assert.Equal(t, []string{"data/a", "data/b"}, v2.calls[0])
	})

	t.Run("without --status, --file prints the values as -i does", func(t *testing.T) {
		stdout, _, err, v2 := executeVariableGetStatusForTest(t, allValues, "data/app/db\ndata/app/key\n", "variable", "get", "-f", "-")
		require.NoError(t, err)
		assert.Equal(t, "{\n    \"data/app/db\": \"value of data/app/db\",\n    \"data/app/key\": \"value of data/app/key\"\n}\n", stdout)
		assert.Len(t, v2.calls, 1)
	})

	refused := []struct {
		name  string
		stdin string
		args  []string
		err   string
	}{
		{"-i and --file together", "", []string{"-i", "data/a", "-f", "-"}, "must specify the variable IDs with --id or --file, not both"},
		{"a missing file", "", []string{"-f", "does-not-exist.txt"}, "failed to read file does-not-exist.txt: open does-not-exist.txt: no such file or directory"},
		{"nothing on stdin", "\n\n", []string{"-f", "-"}, "no variable IDs in stdin"},
	}
	for _, tc := range refused {
		t.Run("refuses "+tc.name+" before any request", func(t *testing.T) {
			_, _, err, v2 := executeVariableGetStatusForTest(t, noBatchCall, tc.stdin, append([]string{"variable", "get"}, tc.args...)...)
			assert.EqualError(t, err, tc.err)
			assert.Empty(t, v2.calls)
		})
	}

	t.Run("-i is still required without --file", func(t *testing.T) {
		withPromptingSeams(t, false)
		_, _, err, v2 := executeVariableGetStatusForTest(t, noBatchCall, "", "variable", "get")
		assert.ErrorContains(t, err, "id")
		assert.Empty(t, v2.calls)
	})
}

func TestVariableGetStatusPlatform(t *testing.T) {
	selfHosted := func(t *testing.T, stdin string, args ...string) error {
		t.Helper()
		withVariablePlatform(t, false)
		cmd := newVariableCmd(
			func(*cobra.Command) (variableGetClient, error) {
				t.Fatal("no client may be built on Self-Hosted")
				return nil, nil
			},
			func(*cobra.Command) (variableSetClient, error) { return nil, nil },
		)
		_, _, err := executeVariableSetForTest(t, cmd, stdin, append([]string{"variable", "get"}, args...)...)
		return err
	}

	t.Run("--status with IDs", func(t *testing.T) {
		assert.ErrorIs(t, selfHosted(t, "", "-i", "data/a,data/b", "--status"), errVariableStatusSelfHosted)
	})

	t.Run("--status with IDs from stdin", func(t *testing.T) {
		assert.ErrorIs(t, selfHosted(t, "data/a\n", "-f", "-", "--status"), errVariableStatusSelfHosted)
	})

	t.Run("fires before the ID check", func(t *testing.T) {
		assert.ErrorIs(t, selfHosted(t, "", "--status"), errVariableStatusSelfHosted)
	})

	t.Run("names Self-Hosted in the message", func(t *testing.T) {
		assert.ErrorContains(t, selfHosted(t, "", "-i", "data/a", "--status"), "not supported on Self-Hosted")
	})

	// The batch API is released (conjur-api-go v0.21.0), so --status works on
	// SaaS without the unreleased override TestMain sets.
	t.Run("on SaaS works without the unreleased override", func(t *testing.T) {
		t.Setenv(contract.UnreleasedOverrideEnvVar, "")
		stdout, _, err, v2 := executeVariableGetStatusForTest(t, mixedBatch, "", "variable", "get", "-i", "data/a", "--status")
		assertPartialFailure(t, err, "2 of the 4 variables could not be retrieved", false)
		require.Len(t, v2.calls, 1)
		assert.Contains(t, stdout, "value-a")
	})
}

func TestExitCode(t *testing.T) {
	exit2 := &exitCodeError{code: 2, err: errors.New("some failed")}
	assert.Equal(t, 1, exitCode(errors.New("failed")))
	assert.Equal(t, 2, exitCode(exit2))
	assert.Equal(t, 2, exitCode(fmt.Errorf("wrapped: %w", exit2)))
	assert.Equal(t, 2, exitCode(&exitCodeError{code: 2, err: errors.New("some failed"), silent: true}))
	assert.EqualError(t, exit2, "some failed")
}

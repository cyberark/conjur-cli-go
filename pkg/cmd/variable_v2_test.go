package cmd

import (
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/cyberark/conjur-api-go/conjurapi"
	"github.com/cyberark/conjur-api-go/conjurapi/contract"
	"github.com/cyberark/conjur-api-go/conjurapi/response"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type mockVariableV2Batcher struct {
	calls   [][]string
	respond func(ids []string) (*conjurapi.BatchSecretResponse, error)
}

// v1VariableClient records the batches that reach v1.
type v1VariableClient struct {
	mockVariableClient
	batches *[][]string
}

// mockVariableV2Setter serves one static secret and records the reads and
// replaces "variable set" makes.
type mockVariableV2Setter struct {
	current  *conjurapi.StaticSecretResponse
	getErr   error
	putErr   error
	gets     []string
	replaces []setCall
}

type setCall struct {
	identifier  string
	replacement conjurapi.StaticSecretReplacement
}

// v1Setter records the values that reach v1.
type v1Setter struct {
	calls *[]setCall
}

func (m *mockVariableV2Setter) GetStaticSecretDetails(identifier string) (*conjurapi.StaticSecretResponse, error) {
	m.gets = append(m.gets, identifier)
	return m.current, m.getErr
}

func (m *mockVariableV2Setter) ReplaceStaticSecret(identifier string, replacement conjurapi.StaticSecretReplacement) (*conjurapi.StaticSecretResponse, error) {
	m.replaces = append(m.replaces, setCall{identifier, replacement})
	return m.current, m.putErr
}

func (v v1Setter) AddSecret(id string, value string) error {
	*v.calls = append(*v.calls, setCall{id, conjurapi.StaticSecretReplacement{Value: value}})
	return nil
}

func (m *mockVariableV2Batcher) BatchRetrieveSecretsSafe(ids []string) (*conjurapi.BatchSecretResponse, error) {
	m.calls = append(m.calls, ids)
	return m.respond(ids)
}

func (c v1VariableClient) RetrieveBatchSecretsSafe(ids []string) (map[string][]byte, error) {
	*c.batches = append(*c.batches, ids)
	values := map[string][]byte{}
	for _, id := range ids {
		values["conjur:variable:"+id] = []byte("from-v1")
	}
	return values, nil
}

func newV1VariableClient(t *testing.T) (v1VariableClient, *[][]string) {
	batches := &[][]string{}
	return v1VariableClient{mockVariableClient: mockVariableClient{t: t}, batches: batches}, batches
}

// allValues answers every ID with 200 and the value "value of <id>".
func allValues(ids []string) (*conjurapi.BatchSecretResponse, error) {
	resp := &conjurapi.BatchSecretResponse{}
	for _, id := range ids {
		resp.Secrets = append(resp.Secrets, conjurapi.SecretValue{ID: id, Value: "value of " + id, Status: http.StatusOK})
	}
	return resp, nil
}

// withStatus answers id with status and description, and the others with 200.
func withStatus(id string, status int, description string) func([]string) (*conjurapi.BatchSecretResponse, error) {
	return func(ids []string) (*conjurapi.BatchSecretResponse, error) {
		resp, _ := allValues(ids)
		for i := range resp.Secrets {
			if resp.Secrets[i].ID == id {
				resp.Secrets[i] = conjurapi.SecretValue{ID: id, Status: status, Description: description}
			}
		}
		return resp, nil
	}
}

func saasVariableConfig() conjurapi.Config {
	return conjurapi.Config{Environment: conjurapi.EnvironmentSaaS, Account: "conjur"}
}

func TestVariableGetClientFor(t *testing.T) {
	v1, _ := newV1VariableClient(t)
	v2 := &mockVariableV2Batcher{respond: allValues}

	t.Run("SaaS uses the V2 batch API", func(t *testing.T) {
		client := variableGetClientFor(saasVariableConfig(), v1, v2)
		assert.IsType(t, v2BatchVariableClient{}, client)
	})

	t.Run("self-hosted stays on v1", func(t *testing.T) {
		config := conjurapi.Config{Environment: conjurapi.EnvironmentSH, ServerVersion: "1.29.0", Account: "conjur"}
		assert.Equal(t, v1, variableGetClientFor(config, v1, v2))
	})

	// TestMain enables the unreleased V2 APIs; the batch API is released
	// (conjur-api-go v0.21.0), so SaaS uses it without that too.
	t.Run("SaaS uses the V2 batch API without the unreleased override", func(t *testing.T) {
		t.Setenv(contract.UnreleasedOverrideEnvVar, "")
		client := variableGetClientFor(saasVariableConfig(), v1, v2)
		assert.IsType(t, v2BatchVariableClient{}, client)
	})
}

func TestV2BatchVariableClient(t *testing.T) {
	tests := []struct {
		name      string
		ids       []string
		respond   func([]string) (*conjurapi.BatchSecretResponse, error)
		wantV2    [][]string
		wantV1    [][]string
		want      map[string][]byte
		wantError string
	}{
		{
			name:    "values keyed by full ID, as v1 returns them",
			ids:     []string{"data/app/db", "data/app/a:b"},
			respond: allValues,
			wantV2:  [][]string{{"data/app/db", "data/app/a:b"}},
			want: map[string][]byte{
				"conjur:variable:data/app/db":  []byte("value of data/app/db"),
				"conjur:variable:data/app/a:b": []byte("value of data/app/a:b"),
			},
		},
		{
			// V2 refuses qualified IDs (422); v1 accepts them.
			name:    "account and kind prefixes are stripped",
			ids:     []string{"conjur:variable:data/app/db", "variable:data/app/key"},
			respond: allValues,
			wantV2:  [][]string{{"data/app/db", "data/app/key"}},
			want: map[string][]byte{
				"conjur:variable:data/app/db":  []byte("value of data/app/db"),
				"conjur:variable:data/app/key": []byte("value of data/app/key"),
			},
		},
		{
			name:   "an ID outside the data branch sends the batch to v1",
			ids:    []string{"data/app/db", "conjur/authn-jwt/app/jwks-uri"},
			wantV1: [][]string{{"data/app/db", "conjur/authn-jwt/app/jwks-uri"}},
			want: map[string][]byte{
				"conjur:variable:data/app/db":                   []byte("from-v1"),
				"conjur:variable:conjur/authn-jwt/app/jwks-uri": []byte("from-v1"),
			},
		},
		{
			name:   "an ID under data/dynamic sends the batch to v1",
			ids:    []string{"data/app/db", "data/dynamic/aws/creds"},
			wantV1: [][]string{{"data/app/db", "data/dynamic/aws/creds"}},
			want: map[string][]byte{
				"conjur:variable:data/app/db":            []byte("from-v1"),
				"conjur:variable:data/dynamic/aws/creds": []byte("from-v1"),
			},
		},
		{
			// v1 keeps the "/" in the name and answers 404; V2 strips one "/".
			name:    "one leading slash is stripped",
			ids:     []string{"/data/app/db"},
			respond: allValues,
			wantV2:  [][]string{{"data/app/db"}},
			want:    map[string][]byte{"conjur:variable:data/app/db": []byte("value of data/app/db")},
		},
		{
			// The server refuses "//data/..." (422 for the whole batch).
			name:   "two leading slashes send the batch to v1",
			ids:    []string{"//data/app/db"},
			wantV1: [][]string{{"//data/app/db"}},
			want:   map[string][]byte{"conjur:variable://data/app/db": []byte("from-v1")},
		},
		{
			// v1 refuses these as duplicates (400); here the variable is fetched once.
			name:    "two IDs for the same variable are fetched once",
			ids:     []string{"data/app/db", "conjur:variable:data/app/db", "/data/app/db"},
			respond: allValues,
			wantV2:  [][]string{{"data/app/db"}},
			want:    map[string][]byte{"conjur:variable:data/app/db": []byte("value of data/app/db")},
		},
		{
			name:      "a missing variable fails the call as on v1",
			ids:       []string{"data/app/db", "data/app/gone"},
			respond:   withStatus("data/app/gone", http.StatusNotFound, "Variable data/app/gone not found"),
			wantV2:    [][]string{{"data/app/db", "data/app/gone"}},
			wantError: "404 Not Found. CONJ00076E Variable conjur:variable:data/app/gone is empty or not found..",
		},
		{
			name:      "an empty variable fails the call as on v1",
			ids:       []string{"data/app/empty"},
			respond:   withStatus("data/app/empty", http.StatusNoContent, ""),
			wantV2:    [][]string{{"data/app/empty"}},
			wantError: "404 Not Found. CONJ00076E Variable conjur:variable:data/app/empty is empty or not found..",
		},
		{
			name:      "a variable missing from the response fails the call",
			ids:       []string{"data/app/db"},
			respond:   func([]string) (*conjurapi.BatchSecretResponse, error) { return &conjurapi.BatchSecretResponse{}, nil },
			wantV2:    [][]string{{"data/app/db"}},
			wantError: "404 Not Found. CONJ00076E Variable conjur:variable:data/app/db is empty or not found..",
		},
		{
			name:      "no execute fails the call as on v1",
			ids:       []string{"data/app/db"},
			respond:   withStatus("data/app/db", http.StatusForbidden, "Forbidden"),
			wantV2:    [][]string{{"data/app/db"}},
			wantError: "403 Forbidden",
		},
		{
			name:      "other per-secret errors keep the server's description",
			ids:       []string{"data/app/db"},
			respond:   withStatus("data/app/db", http.StatusInternalServerError, "boom"),
			wantV2:    [][]string{{"data/app/db"}},
			wantError: "500 Internal Server Error. boom.",
		},
		{
			name:      "a failed request is returned as is",
			ids:       []string{"data/app/db"},
			respond:   func([]string) (*conjurapi.BatchSecretResponse, error) { return nil, errors.New("connection refused") },
			wantV2:    [][]string{{"data/app/db"}},
			wantError: "connection refused",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v1, v1Batches := newV1VariableClient(t)
			v2 := &mockVariableV2Batcher{respond: tt.respond}
			client := variableGetClientFor(saasVariableConfig(), v1, v2)

			got, err := client.RetrieveBatchSecretsSafe(tt.ids)

			assert.Equal(t, tt.wantV2, v2.calls, "V2 batches")
			if tt.wantV1 == nil {
				assert.Empty(t, *v1Batches, "v1 batches")
			} else {
				assert.Equal(t, tt.wantV1, *v1Batches, "v1 batches")
			}
			if tt.wantError != "" {
				assert.EqualError(t, err, tt.wantError)
				assert.Nil(t, got)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}

	t.Run("more IDs than one V2 request takes are split", func(t *testing.T) {
		ids := make([]string, conjurapi.MaxSecretsInSingleBatch+1)
		for i := range ids {
			ids[i] = fmt.Sprintf("data/app/v%d", i)
		}
		v1, _ := newV1VariableClient(t)
		v2 := &mockVariableV2Batcher{respond: allValues}

		got, err := variableGetClientFor(saasVariableConfig(), v1, v2).RetrieveBatchSecretsSafe(ids)

		require.NoError(t, err)
		require.Len(t, v2.calls, 2)
		assert.Len(t, v2.calls[0], conjurapi.MaxSecretsInSingleBatch)
		assert.Equal(t, []string{ids[len(ids)-1]}, v2.calls[1])
		assert.Len(t, got, len(ids))
	})
}

// TestVariableGetCmdOverV2 runs "variable get" on the V2 client to check its
// output is the v1 output.
func TestVariableGetCmdOverV2(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		respond    func([]string) (*conjurapi.BatchSecretResponse, error)
		wantStdout string
		wantStderr string
	}{
		{
			name:       "one variable prints the bare value",
			args:       []string{"variable", "get", "-i", "data/app/db"},
			respond:    allValues,
			wantStdout: "value of data/app/db\n",
		},
		{
			name:       "several variables print JSON keyed by the last ID segment",
			args:       []string{"variable", "get", "-i", "data/app/db,data/app/key"},
			respond:    allValues,
			wantStdout: "{\n    \"data/app/db\": \"value of data/app/db\",\n    \"data/app/key\": \"value of data/app/key\"\n}\n",
		},
		{
			name:       "a missing variable is the v1 error",
			args:       []string{"variable", "get", "-i", "data/app/db,data/app/gone"},
			respond:    withStatus("data/app/gone", http.StatusNotFound, "Variable data/app/gone not found"),
			wantStderr: "Error: 404 Not Found. CONJ00076E Variable conjur:variable:data/app/gone is empty or not found..\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v1, v1Batches := newV1VariableClient(t)
			v2 := &mockVariableV2Batcher{respond: tt.respond}
			cmd := newVariableCmd(
				func(*cobra.Command) (variableGetClient, error) {
					return variableGetClientFor(saasVariableConfig(), v1, v2), nil
				},
				func(*cobra.Command) (variableSetClient, error) { return v1, nil },
			)

			stdout, stderr, err := executeCommandForTest(t, cmd, tt.args...)

			if tt.wantStderr != "" {
				// A failed command also prints its usage to stdout.
				assert.Error(t, err)
				assert.Contains(t, stderr, tt.wantStderr)
			} else {
				require.NoError(t, err)
				assert.Equal(t, tt.wantStdout, stdout)
			}
			assert.Len(t, v2.calls, 1)
			assert.Empty(t, *v1Batches)
		})
	}

	t.Run("--version stays on v1", func(t *testing.T) {
		v1, _ := newV1VariableClient(t)
		v1.getWithVersion = func(_ *testing.T, id string, version int) ([]byte, error) {
			return []byte(fmt.Sprintf("%s v%d", id, version)), nil
		}
		v2 := &mockVariableV2Batcher{respond: allValues}
		cmd := newVariableCmd(
			func(*cobra.Command) (variableGetClient, error) {
				return variableGetClientFor(saasVariableConfig(), v1, v2), nil
			},
			func(*cobra.Command) (variableSetClient, error) { return v1, nil },
		)

		stdout, _, err := executeCommandForTest(t, cmd, "variable", "get", "-i", "data/app/db", "-v", "2")

		require.NoError(t, err)
		assert.Equal(t, "data/app/db v2\n", stdout)
		assert.Empty(t, v2.calls)
	})
}

func TestVariableIdentifier(t *testing.T) {
	tests := []struct{ id, want string }{
		{"data/app/db", "data/app/db"},
		{"variable:data/app/db", "data/app/db"},
		{"conjur:variable:data/app/db", "data/app/db"},
		{"data/app/a:b", "data/app/a:b"},
		{"other:variable:data/app/db", "other:variable:data/app/db"},
		{"conjur:host:data/app/db", "conjur:host:data/app/db"},
		{"host:data/app/db", "host:data/app/db"},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, variableIdentifier("conjur", tt.id), tt.id)
	}
}

func TestVariableSetClientFor(t *testing.T) {
	v1 := v1Setter{calls: &[]setCall{}}
	v2 := &mockVariableV2Setter{}

	t.Run("SaaS uses the V2 static secret API", func(t *testing.T) {
		assert.IsType(t, v2StaticVariableClient{}, variableSetClientFor(saasVariableConfig(), v1, v2))
	})

	t.Run("self-hosted stays on v1", func(t *testing.T) {
		config := conjurapi.Config{Environment: conjurapi.EnvironmentSH, ServerVersion: "1.29.0", Account: "conjur"}
		assert.Equal(t, v1, variableSetClientFor(config, v1, v2))
	})
}

func TestV2StaticVariableClient(t *testing.T) {
	withAnnotations := &conjurapi.StaticSecretResponse{StaticSecret: conjurapi.StaticSecret{
		Branch: "data/app", Name: "db", MimeType: "text/plain", Annotations: map[string]string{"team": "qa"},
	}}
	kept := func(identifier, value string) []setCall {
		return []setCall{{identifier, conjurapi.StaticSecretReplacement{
			Value: value, MimeType: "text/plain", Annotations: map[string]string{"team": "qa"},
		}}}
	}

	tests := []struct {
		name         string
		id           string
		value        string
		setter       *mockVariableV2Setter
		wantGets     []string
		wantReplaces []setCall
		wantV1       []setCall
		wantError    string
	}{
		{
			name:         "reads the variable, then replaces it keeping the annotations and MIME type",
			id:           "data/app/db",
			value:        "s3cret",
			setter:       &mockVariableV2Setter{current: withAnnotations},
			wantGets:     []string{"data/app/db"},
			wantReplaces: kept("data/app/db", "s3cret"),
		},
		{
			name:         "account and kind prefixes are stripped",
			id:           "conjur:variable:data/app/db",
			value:        "s3cret",
			setter:       &mockVariableV2Setter{current: withAnnotations},
			wantGets:     []string{"data/app/db"},
			wantReplaces: kept("data/app/db", "s3cret"),
		},
		{
			// As for get: V2 takes the name without its leading "/".
			name:         "one leading slash is stripped",
			id:           "/data/app/db",
			value:        "s3cret",
			setter:       &mockVariableV2Setter{current: withAnnotations},
			wantGets:     []string{"data/app/db"},
			wantReplaces: kept("data/app/db", "s3cret"),
		},
		{
			// The server ignores an empty value, so V2 would set nothing.
			name:   "an empty value goes to v1",
			id:     "data/app/db",
			value:  "",
			setter: &mockVariableV2Setter{current: withAnnotations},
			wantV1: []setCall{{"data/app/db", conjurapi.StaticSecretReplacement{Value: ""}}},
		},
		{
			// JSON would replace the invalid bytes with U+FFFD.
			name:   "a value that isn't valid UTF-8 goes to v1",
			id:     "data/app/cert",
			value:  string([]byte{0xff, 0xfe, 0x00, 0x41}),
			setter: &mockVariableV2Setter{current: withAnnotations},
			wantV1: []setCall{{"data/app/cert", conjurapi.StaticSecretReplacement{Value: string([]byte{0xff, 0xfe, 0x00, 0x41})}}},
		},
		{
			name:   "an ID outside the data branch goes to v1",
			id:     "conjur/authn-jwt/app/jwks-uri",
			value:  "https://x",
			setter: &mockVariableV2Setter{current: withAnnotations},
			wantV1: []setCall{{"conjur/authn-jwt/app/jwks-uri", conjurapi.StaticSecretReplacement{Value: "https://x"}}},
		},
		{
			name:   "an ID under data/dynamic goes to v1",
			id:     "data/dynamic/aws/creds",
			value:  "x",
			setter: &mockVariableV2Setter{current: withAnnotations},
			wantV1: []setCall{{"data/dynamic/aws/creds", conjurapi.StaticSecretReplacement{Value: "x"}}},
		},
		{
			name:      "a missing variable is v1's error, and nothing is replaced",
			id:        "data/app/gone",
			value:     "x",
			setter:    &mockVariableV2Setter{getErr: &response.ConjurError{Code: http.StatusNotFound, Message: "Secret 'data/app/gone' not found in account 'conjur'."}},
			wantGets:  []string{"data/app/gone"},
			wantError: "404 Not Found. Variable 'data/app/gone' not found in account 'conjur'.",
		},
		{
			name:         "other errors are returned as they are",
			id:           "data/app/db",
			value:        "x",
			setter:       &mockVariableV2Setter{current: withAnnotations, putErr: &response.ConjurError{Code: http.StatusForbidden, Message: "403 Forbidden"}},
			wantGets:     []string{"data/app/db"},
			wantReplaces: kept("data/app/db", "x"),
			wantError:    "403 Forbidden",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v1 := v1Setter{calls: &[]setCall{}}
			client := variableSetClientFor(saasVariableConfig(), v1, tt.setter)

			err := client.AddSecret(tt.id, tt.value)

			if tt.wantError != "" {
				assert.EqualError(t, err, tt.wantError)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, tt.wantGets, tt.setter.gets, "V2 reads")
			assert.Equal(t, tt.wantReplaces, tt.setter.replaces, "V2 replaces")
			if tt.wantV1 == nil {
				assert.Empty(t, *v1.calls, "v1 calls")
			} else {
				assert.Equal(t, tt.wantV1, *v1.calls, "v1 calls")
			}
		})
	}
}

// TestVariableSetCmdOverV2 runs "variable set" on the V2 client to check its
// output is the v1 output.
func TestVariableSetCmdOverV2(t *testing.T) {
	setter := &mockVariableV2Setter{current: &conjurapi.StaticSecretResponse{StaticSecret: conjurapi.StaticSecret{Annotations: map[string]string{"team": "qa"}}}}
	v1 := v1Setter{calls: &[]setCall{}}
	cmd := newVariableCmd(
		func(*cobra.Command) (variableGetClient, error) { return nil, errors.New("not used") },
		func(*cobra.Command) (variableSetClient, error) {
			return variableSetClientFor(saasVariableConfig(), v1, setter), nil
		},
	)

	stdout, _, err := executeCommandForTest(t, cmd, "variable", "set", "-i", "data/app/db", "-v", "s3cret")

	require.NoError(t, err)
	assert.Equal(t, "Value added\n", stdout)
	require.Len(t, setter.replaces, 1)
	assert.Equal(t, "s3cret", setter.replaces[0].replacement.Value)
	assert.Equal(t, map[string]string{"team": "qa"}, setter.replaces[0].replacement.Annotations)
	assert.Empty(t, *v1.calls)
}

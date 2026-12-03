package cmd

import (
	"errors"
	"fmt"
	"testing"

	api "github.com/cyberark/conjur-api-go/conjurapi"
	"github.com/cyberark/conjur-api-go/conjurapi/contract"
	"github.com/cyberark/conjur-api-go/conjurapi/response"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type mockAuthenticatorClient struct {
	t                       *testing.T
	setAuthenticatorEnabled func(t *testing.T, id string, enabled bool) error
}

func (m mockAuthenticatorClient) SetAuthenticatorEnabled(id string, enabled bool) error {
	return m.setAuthenticatorEnabled(m.t, id, enabled)
}

type authenticatorCmdTestCase struct {
	name                    string
	args                    []string
	setAuthenticatorEnabled func(t *testing.T, id string, enabled bool) error
	clientFactoryError      error
	assert                  func(t *testing.T, stdout string, stderr string, err error)
}

var authenticatorCmdTestCases = []authenticatorCmdTestCase{
	{
		name: "authenticator command help",
		args: []string{"authenticator", "--help"},
		assert: func(t *testing.T, stdout string, stderr string, err error) {
			assert.Contains(t, stdout, "HELP LONG")
		},
	},
}

func sharedAuthenticatorCmdTestCases(
	subcommand string,
) []authenticatorCmdTestCase {
	return []authenticatorCmdTestCase{
		{
			name: fmt.Sprintf("%s subcommand help", subcommand),
			args: []string{"authenticator", subcommand, "--help"},
			assert: func(t *testing.T, stdout string, stderr string, err error) {
				assert.Contains(t, stdout, "HELP LONG")
			},
		},
		{
			name:               fmt.Sprintf("%s subcommand client factory error", subcommand),
			args:               []string{"authenticator", subcommand, "-i", "authn-iam/prod"},
			clientFactoryError: fmt.Errorf("client factory error"),
			assert: func(t *testing.T, stdout, stderr string, err error) {
				assert.Contains(t, stderr, "Error: client factory error")
			},
		},
		{
			name: fmt.Sprintf("%s subcommand missing id", subcommand),
			args: []string{"authenticator", subcommand},
			assert: func(t *testing.T, stdout, stderr string, err error) {
				assert.Contains(t, stderr, "Error: required flag(s) \"id\" not set\n")
			},
		},
		{
			name: fmt.Sprintf("%s subcommand passes the raw id to the client", subcommand),
			args: []string{"authenticator", subcommand, "-i", "authn-iam/prod"},
			setAuthenticatorEnabled: func(t *testing.T, id string, enabled bool) error {
				// The SDK owns parsing/routing now; the CLI passes the id through verbatim.
				assert.Equal(t, "authn-iam/prod", id)
				assert.Equal(t, subcommand == "enable", enabled)
				return nil
			},
			assert: func(t *testing.T, stdout, stderr string, err error) {
				msg := fmt.Sprintf("Authenticator authn-iam/prod is %sd\n", subcommand)
				assert.Equal(t, msg, stdout)
			},
		},
		{
			name: fmt.Sprintf("%s subcommand with output json", subcommand),
			args: []string{"authenticator", subcommand, "-i", "authn-iam/prod", "--output", "json"},
			setAuthenticatorEnabled: func(t *testing.T, id string, enabled bool) error {
				return nil
			},
			assert: func(t *testing.T, stdout, stderr string, err error) {
				assert.JSONEq(t, fmt.Sprintf(`{"authenticator":"authn-iam/prod","status":"%sd"}`, subcommand), stdout)
			},
		},
		{
			name: fmt.Sprintf("%s subcommand response error", subcommand),
			args: []string{"authenticator", subcommand, "-i", "authn-iam/prod"},
			setAuthenticatorEnabled: func(t *testing.T, id string, enabled bool) error {
				return fmt.Errorf("some error")
			},
			assert: func(t *testing.T, stdout, stderr string, err error) {
				assert.Contains(t, stderr, "Error: some error")
			},
		},
	}
}

func TestAuthenticatorCmd(t *testing.T) {
	t.Parallel()

	var allTests []authenticatorCmdTestCase
	for _, cases := range [][]authenticatorCmdTestCase{
		authenticatorCmdTestCases,
		sharedAuthenticatorCmdTestCases("enable"),
		sharedAuthenticatorCmdTestCases("disable"),
	} {
		allTests = append(allTests, cases...)
	}

	for _, tc := range allTests {
		t.Run(tc.name, func(t *testing.T) {
			mockClient := mockAuthenticatorClient{
				t:                       t,
				setAuthenticatorEnabled: tc.setAuthenticatorEnabled,
			}
			cmd := newAuthenticatorCommand(
				func(cmd *cobra.Command) (authenticatorClient, error) {
					return mockClient, tc.clientFactoryError
				},
				func(cmd *cobra.Command) (authenticatorV2Client, error) {
					return &mockAuthenticatorV2Client{}, nil
				},
			)

			stdout, stderr, err := executeCommandForTest(
				t, cmd, tc.args...,
			)
			if tc.assert != nil {
				tc.assert(t, stdout, stderr, err)
			}
		})
	}
}

// --- v2 CRUD ---

type mockAuthenticatorV2Client struct {
	createFn func(authenticator *api.AuthenticatorBase) (*api.AuthenticatorResponse, error)
	getFn    func(authenticatorType, name string) (*api.AuthenticatorResponse, error)
	updateFn func(authenticatorType, name string, patch *api.AuthenticatorPatch) (*api.AuthenticatorResponse, error)
	deleteFn func(authenticatorType, name string) error
	listFn   func(filter *api.AuthenticatorFilter) (*api.AuthenticatorListResponse, error)
}

func (m *mockAuthenticatorV2Client) CreateAuthenticator(a *api.AuthenticatorBase) (*api.AuthenticatorResponse, error) {
	return m.createFn(a)
}
func (m *mockAuthenticatorV2Client) GetAuthenticator(t, n string) (*api.AuthenticatorResponse, error) {
	return m.getFn(t, n)
}
func (m *mockAuthenticatorV2Client) UpdateAuthenticator(t, n string, p *api.AuthenticatorPatch) (*api.AuthenticatorResponse, error) {
	return m.updateFn(t, n, p)
}
func (m *mockAuthenticatorV2Client) DeleteAuthenticator(t, n string) error {
	return m.deleteFn(t, n)
}
func (m *mockAuthenticatorV2Client) ListAuthenticators(f *api.AuthenticatorFilter) (*api.AuthenticatorListResponse, error) {
	return m.listFn(f)
}

func newAuthenticatorV2TestCmd(t *testing.T, mock *mockAuthenticatorV2Client) *cobra.Command {
	withAuthenticatorPlatform(t, api.Config{Environment: api.EnvironmentSaaS})
	return newAuthenticatorCommand(
		func(cmd *cobra.Command) (authenticatorClient, error) {
			return mockAuthenticatorClient{}, nil
		},
		func(cmd *cobra.Command) (authenticatorV2Client, error) {
			return mock, nil
		},
	)
}

// withAuthenticatorPlatform points the v2 platform gate at config for the
// duration of the test.
func withAuthenticatorPlatform(t *testing.T, config api.Config) {
	t.Helper()
	orig := authenticatorConfig
	t.Cleanup(func() { authenticatorConfig = orig })
	config.ApplianceURL = "https://conjur.example.com"
	config.Account = "conjur"
	authenticatorConfig = func() (api.Config, error) { return config, nil }
}

func TestAuthenticatorCreate(t *testing.T) {
	mock := &mockAuthenticatorV2Client{
		createFn: func(a *api.AuthenticatorBase) (*api.AuthenticatorResponse, error) {
			// Type/name always come from the positional identifier.
			assert.Equal(t, "jwt", a.Type)
			assert.Equal(t, "myVendor", a.Name)
			assert.Equal(t, "conjur-cloud", a.Data["audience"])
			return &api.AuthenticatorResponse{AuthenticatorBase: *a}, nil
		},
	}
	cmd := newAuthenticatorV2TestCmd(t, mock)

	body := `{"data":{"audience":"conjur-cloud"}}`
	_, stderr, err := executeCommandForTest(t, withStdin(cmd, body),
		"authenticator", "create", "authn-jwt/myVendor", "--file", "-")

	assert.NoError(t, err, stderr)
}

func TestAuthenticatorFileRejectsUnknownFields(t *testing.T) {
	for _, verb := range []string{"create", "update"} {
		t.Run(verb, func(t *testing.T) {
			cmd := newAuthenticatorV2TestCmd(t, &mockAuthenticatorV2Client{})
			_, _, err := executeCommandForTest(t, withStdin(cmd, `{"enbled": true}`),
				"authenticator", verb, "authn-jwt/myVendor", "--file", "-")
			assert.ErrorContains(t, err, `unknown field "enbled"`)
		})
	}
}

func TestAuthenticatorCreateConflict(t *testing.T) {
	mock := &mockAuthenticatorV2Client{
		createFn: func(a *api.AuthenticatorBase) (*api.AuthenticatorResponse, error) {
			return nil, &response.ConjurError{Code: 409, Message: "conflict"}
		},
	}
	cmd := newAuthenticatorV2TestCmd(t, mock)

	_, stderr, err := executeCommandForTest(t, cmd,
		"authenticator", "create", "authn-jwt/myVendor")

	assert.Error(t, err)
	assert.Contains(t, stderr, `authenticator "authn-jwt/myVendor" already exists`)
}

func TestAuthenticatorGet(t *testing.T) {
	mock := &mockAuthenticatorV2Client{
		getFn: func(authenticatorType, name string) (*api.AuthenticatorResponse, error) {
			assert.Equal(t, "jwt", authenticatorType)
			assert.Equal(t, "myVendor", name)
			return &api.AuthenticatorResponse{
				AuthenticatorBase: api.AuthenticatorBase{Type: "jwt", Name: "myVendor"},
			}, nil
		},
	}
	cmd := newAuthenticatorV2TestCmd(t, mock)

	stdout, stderr, err := executeCommandForTest(t, cmd,
		"authenticator", "get", "authn-jwt/myVendor", "--output", "json")

	assert.NoError(t, err, stderr)
	assert.Contains(t, stdout, `"name": "myVendor"`)
}

func TestAuthenticatorGetMissingID(t *testing.T) {
	cmd := newAuthenticatorV2TestCmd(t, &mockAuthenticatorV2Client{})

	_, stderr, err := executeCommandForTest(t, cmd, "authenticator", "get")

	assert.Error(t, err)
	assert.Contains(t, stderr, "accepts 1 arg(s), received 0")
}

func TestAuthenticatorUpdate(t *testing.T) {
	mock := &mockAuthenticatorV2Client{
		updateFn: func(authenticatorType, name string, patch *api.AuthenticatorPatch) (*api.AuthenticatorResponse, error) {
			assert.Equal(t, "jwt", authenticatorType)
			assert.Equal(t, "myVendor", name)
			assert.Equal(t, "new-aud", patch.Data["audience"])
			return &api.AuthenticatorResponse{
				AuthenticatorBase: api.AuthenticatorBase{Type: authenticatorType, Name: name, Data: patch.Data},
			}, nil
		},
	}
	cmd := newAuthenticatorV2TestCmd(t, mock)

	body := `{"data":{"audience":"new-aud"}}`
	_, stderr, err := executeCommandForTest(t, withStdin(cmd, body),
		"authenticator", "update", "authn-jwt/myVendor", "--file", "-")

	assert.NoError(t, err, stderr)
}

func TestAuthenticatorDelete(t *testing.T) {
	deleting := func(t *testing.T, called *bool) *mockAuthenticatorV2Client {
		return &mockAuthenticatorV2Client{
			deleteFn: func(authenticatorType, name string) error {
				*called = true
				assert.Equal(t, "jwt", authenticatorType)
				assert.Equal(t, "myVendor", name)
				return nil
			},
		}
	}

	t.Run("refuses without --force when no terminal is available", func(t *testing.T) {
		asked := stubConfirm(t, false, true)
		called := false
		_, _, err := executeCommandForTest(t, newAuthenticatorV2TestCmd(t, deleting(t, &called)),
			"authenticator", "delete", "authn-jwt/myVendor")
		assert.ErrorContains(t, err, "--force")
		assert.Empty(t, *asked)
		assert.False(t, called)
	})

	t.Run("--force deletes without asking", func(t *testing.T) {
		asked := stubConfirm(t, true, false)
		called := false
		stdout, _, err := executeCommandForTest(t, newAuthenticatorV2TestCmd(t, deleting(t, &called)),
			"authenticator", "delete", "authn-jwt/myVendor", "--force", "--output", "json")
		require.NoError(t, err)
		assert.True(t, called)
		assert.Empty(t, *asked)
		assert.JSONEq(t, `{"authenticator": "authn-jwt/myVendor", "status": "deleted"}`, stdout)
	})

	t.Run("asks in a terminal", func(t *testing.T) {
		asked := stubConfirm(t, true, true)
		called := false
		_, _, err := executeCommandForTest(t, newAuthenticatorV2TestCmd(t, deleting(t, &called)),
			"authenticator", "delete", "authn-jwt/myVendor")
		require.NoError(t, err)
		assert.True(t, called)
		require.Len(t, *asked, 1)
		assert.Contains(t, (*asked)[0], "authenticator 'authn-jwt/myVendor'")
	})

	t.Run("declining deletes nothing", func(t *testing.T) {
		stubConfirm(t, true, false)
		called := false
		_, _, err := executeCommandForTest(t, newAuthenticatorV2TestCmd(t, deleting(t, &called)),
			"authenticator", "delete", "authn-jwt/myVendor")
		assert.ErrorContains(t, err, "cancelled")
		assert.False(t, called)
	})

	t.Run("an invalid id fails before asking", func(t *testing.T) {
		asked := stubConfirm(t, true, true)
		_, _, err := executeCommandForTest(t, newAuthenticatorV2TestCmd(t, &mockAuthenticatorV2Client{}),
			"authenticator", "delete", "myVendor")
		assert.ErrorContains(t, err, "invalid authenticator ID format")
		assert.Empty(t, *asked)
	})
}

func TestAuthenticatorList(t *testing.T) {
	mock := &mockAuthenticatorV2Client{
		listFn: func(filter *api.AuthenticatorFilter) (*api.AuthenticatorListResponse, error) {
			if filter.Offset > 0 {
				return &api.AuthenticatorListResponse{Count: 2}, nil
			}
			return &api.AuthenticatorListResponse{
				Authenticators: []api.AuthenticatorResponse{
					{AuthenticatorBase: api.AuthenticatorBase{Type: "jwt", Name: "myVendor"}},
					{AuthenticatorBase: api.AuthenticatorBase{Type: "gcp", Name: "default"}},
				},
				Count: 2,
			}, nil
		},
	}

	t.Run("default output has the authenticator-id per line", func(t *testing.T) {
		stdout, stderr, err := executeCommandForTest(t, newAuthenticatorV2TestCmd(t, mock), "authenticator", "list")
		require.NoError(t, err, stderr)
		assert.Equal(t, "jwt/myVendor\ngcp/default\n", stdout)
	})

	t.Run("json lists the authenticator-ids", func(t *testing.T) {
		stdout, stderr, err := executeCommandForTest(t, newAuthenticatorV2TestCmd(t, mock), "authenticator", "list", "--output", "json")
		require.NoError(t, err, stderr)
		assert.JSONEq(t, `["jwt/myVendor", "gcp/default"]`, stdout)
	})

	t.Run("--inspect prints every field as a plain table", func(t *testing.T) {
		stdout, stderr, err := executeCommandForTest(t, newAuthenticatorV2TestCmd(t, mock), "authenticator", "list", "--inspect")
		require.NoError(t, err, stderr)
		assert.Equal(t, "Name      Type\nmyVendor  jwt\n\ndefault   gcp\n", stdout)
	})

	t.Run("--inspect lists every field", func(t *testing.T) {
		stdout, stderr, err := executeCommandForTest(t, newAuthenticatorV2TestCmd(t, mock), "authenticator", "list", "--inspect", "--output", "json")
		require.NoError(t, err, stderr)
		assert.JSONEq(t, `[{"type": "jwt", "name": "myVendor"}, {"type": "gcp", "name": "default"}]`, stdout)
	})
}

func TestAuthenticatorNewVerbsRejectIDFlag(t *testing.T) {
	// ADR 0004: the new verbs take the identifier positionally and must not
	// expose -i/--id, including by inheritance from the parent command. On
	// list, -i is --inspect, as on swa list and branch list.
	for _, verb := range []string{"create", "get", "update", "delete"} {
		t.Run(verb, func(t *testing.T) {
			cmd := newAuthenticatorV2TestCmd(t, &mockAuthenticatorV2Client{})
			_, stderr, err := executeCommandForTest(t, cmd,
				"authenticator", verb, "-i", "authn-jwt/myVendor")
			assert.Error(t, err)
			assert.Contains(t, stderr, "unknown shorthand flag")
		})
	}

	t.Run("list", func(t *testing.T) {
		cmd := newAuthenticatorV2TestCmd(t, &mockAuthenticatorV2Client{})
		list, _, err := cmd.Find([]string{"list"})
		require.NoError(t, err)
		require.NotNil(t, list.Flags().ShorthandLookup("i"))
		assert.Equal(t, "inspect", list.Flags().ShorthandLookup("i").Name)
	})
}

func TestAuthenticatorSelfHostedGate(t *testing.T) {
	errClientBuilt := errors.New("client built")
	run := func(t *testing.T, serverVersion string, args ...string) error {
		withAuthenticatorPlatform(t, api.Config{Environment: api.EnvironmentSH, ServerVersion: serverVersion})
		cmd := newAuthenticatorCommand(
			func(*cobra.Command) (authenticatorClient, error) { return nil, errClientBuilt },
			func(*cobra.Command) (authenticatorV2Client, error) { return nil, errClientBuilt },
		)
		_, _, err := executeCommandForTest(t, cmd, append([]string{"authenticator"}, args...)...)
		return err
	}

	for _, args := range [][]string{
		{"create", "authn-jwt/myVendor"},
		{"get", "authn-jwt/myVendor"},
		{"list"},
		{"update", "authn-jwt/myVendor"},
		{"delete", "authn-jwt/myVendor"},
	} {
		t.Run(args[0], func(t *testing.T) {
			assert.ErrorIs(t, run(t, "1.28.0", args...), errAuthenticatorV2SelfHostedTooOld)
		})
	}

	t.Run("fires before the argument check", func(t *testing.T) {
		assert.ErrorIs(t, run(t, "1.28.0", "get"), errAuthenticatorV2SelfHostedTooOld)
	})

	t.Run("names the command and the version needed in the message", func(t *testing.T) {
		assert.ErrorContains(t, run(t, "1.28.0", "get", "authn-jwt/myVendor"), "authenticator get is not supported on Self-Hosted older than "+contract.V2MinVersion)
	})

	t.Run("leaves enable and disable alone", func(t *testing.T) {
		for _, verb := range []string{"enable", "disable"} {
			assert.ErrorIs(t, run(t, "1.28.0", verb, "-i", "authn-jwt/myVendor"), errClientBuilt, verb)
		}
	})

	t.Run("lets a new enough Self-Hosted through", func(t *testing.T) {
		assert.ErrorIs(t, run(t, contract.V2MinVersion, "get", "authn-jwt/myVendor"), errClientBuilt)
	})

	t.Run("lets Self-Hosted through when its version isn't cached", func(t *testing.T) {
		assert.ErrorIs(t, run(t, "", "get", "authn-jwt/myVendor"), errClientBuilt)
	})
}

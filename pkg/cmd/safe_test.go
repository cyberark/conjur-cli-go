package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/cyberark/conjur-api-go/conjurapi"
	"github.com/cyberark/conjur-api-go/conjurapi/contract"
	"github.com/cyberark/conjur-api-go/conjurapi/response"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mockSafeClient is a fake safeClient. Calling a method whose func field is
// nil fails the test.
type mockSafeClient struct {
	t      *testing.T
	create func(conjurapi.Safe) (*conjurapi.Safe, error)
	get    func(safeType, name string) (*conjurapi.Safe, error)
	list   func(*conjurapi.SafeFilter) (*conjurapi.SafesResponse, error)
	update func(conjurapi.Safe) (*conjurapi.Safe, error)
	delete func(safeType, name string) error
	grant  func(conjurapi.PermissionTarget, conjurapi.PermissionGrant) (*conjurapi.Permission, error)
	revoke func(conjurapi.PermissionTarget, conjurapi.Subject) error
	perms  func(conjurapi.PermissionTarget, *conjurapi.PermissionFilter) (*conjurapi.PermissionResponse, error)
}

// safeTarget is the permission target for managed/MySafe.
var safeTarget = conjurapi.PermissionTarget{Kind: conjurapi.PermissionKindSafe, Identifier: "managed/MySafe"}

// pagedSafes serves total safes, paged by the requested offset and limit,
// and records each request. It is safe for concurrent use.
type pagedSafes struct {
	total int
	mu    sync.Mutex
	calls []conjurapi.SafeFilter
}

func (m mockSafeClient) CreateSafe(safe conjurapi.Safe) (*conjurapi.Safe, error) {
	if m.create == nil {
		m.t.Fatalf("unexpected CreateSafe(%+v)", safe)
	}
	return m.create(safe)
}

func (m mockSafeClient) GetSafeExtended(safeType, name string) (*conjurapi.Safe, error) {
	if m.get == nil {
		m.t.Fatalf("unexpected GetSafeExtended(%q, %q)", safeType, name)
	}
	return m.get(safeType, name)
}

func (m mockSafeClient) ListSafes(filter *conjurapi.SafeFilter) (*conjurapi.SafesResponse, error) {
	if m.list == nil {
		m.t.Fatalf("unexpected ListSafes(%+v)", filter)
	}
	return m.list(filter)
}

func (m mockSafeClient) UpdateSafe(safe conjurapi.Safe) (*conjurapi.Safe, error) {
	if m.update == nil {
		m.t.Fatalf("unexpected UpdateSafe(%+v)", safe)
	}
	return m.update(safe)
}

func (m mockSafeClient) DeleteSafe(safeType, name string) error {
	if m.delete == nil {
		m.t.Fatalf("unexpected DeleteSafe(%q, %q)", safeType, name)
	}
	return m.delete(safeType, name)
}

func (m mockSafeClient) GrantPermission(target conjurapi.PermissionTarget, grant conjurapi.PermissionGrant) (*conjurapi.Permission, error) {
	if m.grant == nil {
		m.t.Fatalf("unexpected GrantPermission(%+v, %+v)", target, grant)
	}
	return m.grant(target, grant)
}

func (m mockSafeClient) RevokePermission(target conjurapi.PermissionTarget, subject conjurapi.Subject) error {
	if m.revoke == nil {
		m.t.Fatalf("unexpected RevokePermission(%+v, %+v)", target, subject)
	}
	return m.revoke(target, subject)
}

func (m mockSafeClient) ListPermissions(target conjurapi.PermissionTarget, filter *conjurapi.PermissionFilter) (*conjurapi.PermissionResponse, error) {
	if m.perms == nil {
		m.t.Fatalf("unexpected ListPermissions(%+v, %+v)", target, filter)
	}
	return m.perms(target, filter)
}

// runSafeCmd runs the safe command with args against client and returns its
// stdout, stderr and error.
func runSafeCmd(t *testing.T, client mockSafeClient, args ...string) (string, string, error) {
	t.Helper()
	client.t = t
	cmd := newSafeCommand(func(*cobra.Command) (safeClient, error) { return client, nil })
	return executeCommandForTest(t, cmd, append([]string{"safe"}, args...)...)
}

// safeServerError returns the error the SDK builds from a server response
// with status code and body.
func safeServerError(code int, body string) error {
	return response.NewConjurError(&http.Response{
		StatusCode: code,
		Status:     fmt.Sprintf("%d %s", code, http.StatusText(code)),
		Body:       io.NopCloser(strings.NewReader(body)),
	})
}

// safeCount returns a pointer to n, for Safe.SecretsCount.
func safeCount(n int) *int {
	return &n
}

func TestParseSafeID(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want safeID
	}{
		{"managed/MySafe", safeID{Type: "managed", Name: "MySafe"}},
		{"managed/team/My Safe", safeID{Type: "managed", Name: "team/My Safe"}},
	} {
		got, err := parseSafeID(tc.raw)
		require.NoError(t, err, tc.raw)
		assert.Equal(t, tc.want, got)
		assert.Equal(t, tc.raw, got.String())
	}

	for _, raw := range []string{"MySafe", "/MySafe", "managed/", ""} {
		_, err := parseSafeID(raw)
		assert.ErrorContains(t, err, "expected <type>/<name>", raw)
	}
}

func TestSafeCmd(t *testing.T) {
	t.Run("registers the CRUD verbs and the permissions group", func(t *testing.T) {
		var names []string
		for _, verb := range newSafeCommand(nil).Commands() {
			names = append(names, verb.Name())
		}
		assert.ElementsMatch(t, []string{"create", "get", "list", "update", "delete", "permissions"}, names)
	})

	t.Run("registers add, remove and list under permissions", func(t *testing.T) {
		var names []string
		for _, verb := range newSafePermissionsCmd(nil).Commands() {
			names = append(names, verb.Name())
		}
		assert.ElementsMatch(t, []string{"add", "remove", "list"}, names)
	})

	t.Run("every command is marked beta and no command takes an identifier flag", func(t *testing.T) {
		var visit func(*cobra.Command)
		visit = func(c *cobra.Command) {
			assert.Contains(t, c.Short, "(beta)", "%s Short", c.CommandPath())
			assert.Contains(t, c.Long, "(beta)", "%s Long", c.CommandPath())
			assert.Nil(t, c.Flags().Lookup("id"), "%s registers --id", c.CommandPath())
			assert.Nil(t, c.Flags().ShorthandLookup("i"), "%s registers -i", c.CommandPath())
			for _, sub := range c.Commands() {
				visit(sub)
			}
		}
		visit(newSafeCommand(nil))
	})

	t.Run("permissions add help shows the role format", func(t *testing.T) {
		long := newSafePermissionsAddCmd(nil).Long
		assert.Contains(t, long, "kind:id")
		assert.Contains(t, long, "group:data/team/devs")
	})

	t.Run("a client factory error is returned", func(t *testing.T) {
		factoryErr := errors.New("not logged in")
		cmd := newSafeCommand(func(*cobra.Command) (safeClient, error) { return nil, factoryErr })

		_, _, err := executeCommandForTest(t, cmd, "safe", "get", "managed/MySafe")

		assert.Equal(t, factoryErr, err)
	})
}

func TestSafeCreateCmd(t *testing.T) {
	t.Run("sends the id and --data fields, default output", func(t *testing.T) {
		client := mockSafeClient{
			create: func(safe conjurapi.Safe) (*conjurapi.Safe, error) {
				assert.Equal(t, conjurapi.Safe{
					Type:        "managed",
					Name:        "team/MySafe",
					Environment: "prod",
					Description: "Team safe",
					Annotations: map[string]string{"owner": "ops"},
				}, safe)
				return &safe, nil
			},
		}

		stdout, _, err := runSafeCmd(t, client, "create", "managed/team/MySafe",
			"--data", `{"environment":"prod","description":"Team safe","annotations":{"owner":"ops"}}`)

		require.NoError(t, err)
		assert.Regexp(t, `(?m)^Type:\s+managed\s*$`, stdout)
		assert.Regexp(t, `(?m)^Name:\s+team/MySafe\s*$`, stdout)
		assert.Regexp(t, `(?m)^Description:\s+Team safe\s*$`, stdout)
	})

	t.Run("without --data only the id is sent", func(t *testing.T) {
		client := mockSafeClient{
			create: func(safe conjurapi.Safe) (*conjurapi.Safe, error) {
				assert.Equal(t, conjurapi.Safe{Type: "managed", Name: "MySafe"}, safe)
				return &safe, nil
			},
		}

		_, _, err := runSafeCmd(t, client, "create", "managed/MySafe")

		require.NoError(t, err)
	})

	t.Run("with --output json", func(t *testing.T) {
		client := mockSafeClient{
			create: func(safe conjurapi.Safe) (*conjurapi.Safe, error) { return &safe, nil },
		}

		stdout, _, err := runSafeCmd(t, client, "create", "managed/MySafe", "--data", `{"environment":"prod"}`, "--output", "json")

		require.NoError(t, err)
		assert.JSONEq(t, `{"type":"managed","name":"MySafe","environment":"prod"}`, stdout)
	})

	t.Run("an existing safe is shown as the SDK reports it", func(t *testing.T) {
		underlying := safeServerError(409, "")
		client := mockSafeClient{
			create: func(conjurapi.Safe) (*conjurapi.Safe, error) { return nil, underlying },
		}

		_, _, err := runSafeCmd(t, client, "create", "managed/MySafe")

		assert.Equal(t, underlying, err)
		assert.EqualError(t, err, "409 Conflict")
	})

	t.Run("a server-supplied reason is kept", func(t *testing.T) {
		underlying := safeServerError(422, `{"error":{"code":"unprocessable_entity","message":"Invalid safe type 'nope'"}}`)
		client := mockSafeClient{
			create: func(conjurapi.Safe) (*conjurapi.Safe, error) { return nil, underlying },
		}

		_, _, err := runSafeCmd(t, client, "create", "nope/MySafe")

		assert.Equal(t, underlying, err)
	})
}

func TestSafeGetCmd(t *testing.T) {
	t.Run("reads the extended safe, default output includes the secrets count", func(t *testing.T) {
		client := mockSafeClient{
			get: func(safeType, name string) (*conjurapi.Safe, error) {
				assert.Equal(t, "managed", safeType)
				assert.Equal(t, "MySafe", name)
				return &conjurapi.Safe{Type: "managed", Name: "MySafe", SecretsCount: safeCount(3)}, nil
			},
		}

		stdout, _, err := runSafeCmd(t, client, "get", "managed/MySafe")

		require.NoError(t, err)
		assert.Regexp(t, `(?m)^Secrets Count:\s+3\s*$`, stdout)
	})

	t.Run("with --output json", func(t *testing.T) {
		client := mockSafeClient{
			get: func(string, string) (*conjurapi.Safe, error) {
				return &conjurapi.Safe{Type: "managed", Name: "MySafe", SecretsCount: safeCount(0)}, nil
			},
		}

		stdout, _, err := runSafeCmd(t, client, "get", "managed/MySafe", "--output", "json")

		require.NoError(t, err)
		assert.JSONEq(t, `{"type":"managed","name":"MySafe","secrets_count":0}`, stdout)
	})

	t.Run("a missing safe is shown as the SDK reports it", func(t *testing.T) {
		client := mockSafeClient{
			get: func(string, string) (*conjurapi.Safe, error) {
				return nil, safeServerError(404, `{"error":{"code":"not_found","message":"Safe 'Nope' not found in account 'conjur'"}}`)
			},
		}

		_, _, err := runSafeCmd(t, client, "get", "managed/Nope")

		assert.EqualError(t, err, "404 Not Found. Safe 'Nope' not found in account 'conjur'.")
	})
}

func (p *pagedSafes) client() mockSafeClient {
	return mockSafeClient{
		list: func(filter *conjurapi.SafeFilter) (*conjurapi.SafesResponse, error) {
			p.mu.Lock()
			p.calls = append(p.calls, *filter)
			p.mu.Unlock()

			resp := &conjurapi.SafesResponse{Count: p.total}
			for i := filter.Offset; i < p.total && i < filter.Offset+filter.Limit; i++ {
				resp.Safes = append(resp.Safes, conjurapi.Safe{Type: "managed", Name: fmt.Sprintf("s%02d", i)})
			}
			return resp, nil
		},
	}
}

func decodeSafeNames(t *testing.T, stdout string) []string {
	t.Helper()
	var safes []conjurapi.Safe
	require.NoError(t, json.Unmarshal([]byte(stdout), &safes), "stdout: %s", stdout)
	names := make([]string, len(safes))
	for i, s := range safes {
		names[i] = s.Name
	}
	return names
}

func TestSafeListCmd(t *testing.T) {
	t.Run("pages are fetched until the server runs out, in order", func(t *testing.T) {
		pages := &pagedSafes{total: 5}

		stdout, stderr, err := runSafeCmd(t, pages.client(), "list", "--page-size", "2", "--output", "json")

		require.NoError(t, err)
		assert.Equal(t, []string{"s00", "s01", "s02", "s03", "s04"}, decodeSafeNames(t, stdout))
		assert.Empty(t, stderr)
	})

	t.Run("--type is passed to the server", func(t *testing.T) {
		client := mockSafeClient{
			list: func(filter *conjurapi.SafeFilter) (*conjurapi.SafesResponse, error) {
				assert.Equal(t, "dynamic", filter.SafeType)
				return &conjurapi.SafesResponse{}, nil
			},
		}

		_, _, err := runSafeCmd(t, client, "list", "--type", "dynamic")

		require.NoError(t, err)
	})

	t.Run("--offset and --limit select a slice", func(t *testing.T) {
		stdout, _, err := runSafeCmd(t, (&pagedSafes{total: 10}).client(), "list", "--offset", "3", "--limit", "2", "--output", "json")

		require.NoError(t, err)
		assert.Equal(t, []string{"s03", "s04"}, decodeSafeNames(t, stdout))
	})

	t.Run("-o is --offset, as in the other list commands", func(t *testing.T) {
		stdout, err := runSafeRootCmd(t, (&pagedSafes{total: 10}).client(), "safe", "list", "-o", "3", "--limit", "2", "--output", "json")

		require.NoError(t, err)
		assert.Equal(t, []string{"s03", "s04"}, decodeSafeNames(t, stdout))
	})

	t.Run("the default cap warns when it truncates", func(t *testing.T) {
		stdout, stderr, err := runSafeCmd(t, (&pagedSafes{total: 50}).client(), "list", "--page-size", "2", "--output", "json")

		require.NoError(t, err)
		assert.Len(t, decodeSafeNames(t, stdout), 20)
		assert.Contains(t, stderr, "Result may be truncated at 20 items")
	})

	t.Run("plain output is a table of the safes", func(t *testing.T) {
		stdout, _, err := runSafeCmd(t, (&pagedSafes{total: 2}).client(), "list")

		require.NoError(t, err)
		assert.Contains(t, stdout, "Name")
		assert.Contains(t, stdout, "s00")
		assert.Contains(t, stdout, "s01")
	})

	t.Run("no safes renders [] as JSON", func(t *testing.T) {
		stdout, _, err := runSafeCmd(t, (&pagedSafes{}).client(), "list", "--output", "json")

		require.NoError(t, err)
		assert.JSONEq(t, `[]`, stdout)
	})

	t.Run("a positional argument is rejected", func(t *testing.T) {
		_, _, err := runSafeCmd(t, mockSafeClient{}, "list", "managed/MySafe")

		assert.ErrorContains(t, err, "unknown command")
	})
}

func TestSafeUpdateCmd(t *testing.T) {
	t.Run("updates the safe's fields, default output", func(t *testing.T) {
		client := mockSafeClient{
			update: func(safe conjurapi.Safe) (*conjurapi.Safe, error) {
				assert.Equal(t, conjurapi.Safe{Type: "managed", Name: "MySafe", Description: "New"}, safe)
				return &safe, nil
			},
		}

		stdout, _, err := runSafeCmd(t, client, "update", "managed/MySafe", "--data", `{"description":"New"}`)

		require.NoError(t, err)
		assert.Regexp(t, `(?m)^Description:\s+New\s*$`, stdout)
	})

	t.Run("with --output json", func(t *testing.T) {
		client := mockSafeClient{
			update: func(safe conjurapi.Safe) (*conjurapi.Safe, error) { return &safe, nil },
		}

		stdout, _, err := runSafeCmd(t, client, "update", "managed/MySafe", "--data", `{"description":"New"}`, "--output", "json")

		require.NoError(t, err)
		assert.JSONEq(t, `{"type":"managed","name":"MySafe","description":"New"}`, stdout)
	})

	t.Run("only the fields in --data are sent, so the others keep their values", func(t *testing.T) {
		client := mockSafeClient{
			update: func(safe conjurapi.Safe) (*conjurapi.Safe, error) {
				assert.Equal(t, conjurapi.Safe{Type: "managed", Name: "MySafe", Annotations: map[string]string{"tier": "gold"}}, safe)
				return &safe, nil
			},
		}

		_, _, err := runSafeCmd(t, client, "update", "managed/MySafe", "--data", `{"annotations":{"tier":"gold"}}`)

		require.NoError(t, err)
	})

	t.Run("--data '{}' sends no fields", func(t *testing.T) {
		client := mockSafeClient{
			update: func(safe conjurapi.Safe) (*conjurapi.Safe, error) {
				assert.Equal(t, conjurapi.Safe{Type: "managed", Name: "MySafe"}, safe)
				return &safe, nil
			},
		}

		_, _, err := runSafeCmd(t, client, "update", "managed/MySafe", "--data", `{}`)

		require.NoError(t, err)
	})

	t.Run("a missing safe is shown as the SDK reports it", func(t *testing.T) {
		client := mockSafeClient{
			update: func(conjurapi.Safe) (*conjurapi.Safe, error) {
				return nil, safeServerError(404, `{"error":{"code":"not_found","message":"Safe 'Nope' not found in account 'conjur'"}}`)
			},
		}

		_, _, err := runSafeCmd(t, client, "update", "managed/Nope", "--data", `{}`)

		assert.EqualError(t, err, "404 Not Found. Safe 'Nope' not found in account 'conjur'.")
	})
}

func TestSafeDeleteCmd(t *testing.T) {
	t.Run("a safe holding secrets is not deleted, and the user is not asked", func(t *testing.T) {
		asked := stubConfirm(t, true, true)
		client := mockSafeClient{
			get: func(string, string) (*conjurapi.Safe, error) {
				return &conjurapi.Safe{Type: "managed", Name: "MySafe", SecretsCount: safeCount(3)}, nil
			},
		}

		_, _, err := runSafeCmd(t, client, "delete", "managed/MySafe")

		assert.EqualError(t, err, `safe "managed/MySafe" holds 3 secret(s); delete them first, or pass --force to delete the safe with its secrets`)
		assert.Empty(t, *asked)
	})

	t.Run("--force deletes without checking for secrets or asking", func(t *testing.T) {
		asked := stubConfirm(t, true, false)
		deleted := false
		client := mockSafeClient{
			delete: func(safeType, name string) error {
				assert.Equal(t, "managed", safeType)
				assert.Equal(t, "MySafe", name)
				deleted = true
				return nil
			},
		}

		stdout, _, err := runSafeCmd(t, client, "delete", "managed/MySafe", "--force")

		require.NoError(t, err)
		assert.True(t, deleted)
		assert.Empty(t, *asked)
		assert.Regexp(t, `(?m)^Safe:\s+managed/MySafe\s*$`, stdout)
		assert.Regexp(t, `(?m)^Status:\s+deleted\s*$`, stdout)
	})

	t.Run("an empty safe is deleted after the user confirms", func(t *testing.T) {
		asked := stubConfirm(t, true, true)
		deleted := false
		client := mockSafeClient{
			get: func(string, string) (*conjurapi.Safe, error) {
				return &conjurapi.Safe{Type: "managed", Name: "MySafe", SecretsCount: safeCount(0)}, nil
			},
			delete: func(string, string) error { deleted = true; return nil },
		}

		_, _, err := runSafeCmd(t, client, "delete", "managed/MySafe")

		require.NoError(t, err)
		assert.True(t, deleted)
		require.Len(t, *asked, 1)
		assert.Contains(t, (*asked)[0], "safe 'managed/MySafe'")
	})

	t.Run("a safe is kept when the user declines", func(t *testing.T) {
		stubConfirm(t, true, false)
		client := mockSafeClient{
			get: func(string, string) (*conjurapi.Safe, error) {
				return &conjurapi.Safe{Type: "managed", Name: "MySafe", SecretsCount: safeCount(0)}, nil
			},
			// delete is nil: calling DeleteSafe fails the test.
		}

		_, _, err := runSafeCmd(t, client, "delete", "managed/MySafe")

		assert.EqualError(t, err, "deletion cancelled")
	})

	t.Run("without a terminal an empty safe is not deleted unless --force is given", func(t *testing.T) {
		asked := stubConfirm(t, false, true)
		client := mockSafeClient{
			get: func(string, string) (*conjurapi.Safe, error) {
				return &conjurapi.Safe{Type: "managed", Name: "MySafe", SecretsCount: safeCount(0)}, nil
			},
		}

		_, _, err := runSafeCmd(t, client, "delete", "managed/MySafe")

		assert.ErrorContains(t, err, "refusing to delete without confirmation in non-interactive mode")
		assert.ErrorContains(t, err, "--force")
		assert.Empty(t, *asked)
	})

	t.Run("a safe with no reported count is not deleted, and the user is not asked", func(t *testing.T) {
		asked := stubConfirm(t, true, true)
		client := mockSafeClient{
			get: func(string, string) (*conjurapi.Safe, error) {
				return &conjurapi.Safe{Type: "managed", Name: "MySafe"}, nil
			},
		}

		_, _, err := runSafeCmd(t, client, "delete", "managed/MySafe")

		assert.EqualError(t, err, `cannot tell whether safe "managed/MySafe" holds secrets: the service did not report a count; pass --force to delete the safe with any secrets it holds`)
		assert.Empty(t, *asked)
	})

	t.Run("no safe in the answer is treated as no reported count", func(t *testing.T) {
		asked := stubConfirm(t, true, true)
		client := mockSafeClient{
			get: func(string, string) (*conjurapi.Safe, error) { return nil, nil },
		}

		_, _, err := runSafeCmd(t, client, "delete", "managed/MySafe")

		assert.EqualError(t, err, `cannot tell whether safe "managed/MySafe" holds secrets: the service did not report a count; pass --force to delete the safe with any secrets it holds`)
		assert.Empty(t, *asked)
	})

	t.Run("with --output json", func(t *testing.T) {
		client := mockSafeClient{
			delete: func(string, string) error { return nil },
		}

		stdout, _, err := runSafeCmd(t, client, "delete", "managed/MySafe", "--force", "--output", "json")

		require.NoError(t, err)
		assert.JSONEq(t, `{"type":"managed","name":"MySafe","status":"deleted"}`, stdout)
	})

	t.Run("a missing safe is shown as the SDK reports it", func(t *testing.T) {
		client := mockSafeClient{
			get: func(string, string) (*conjurapi.Safe, error) {
				return nil, safeServerError(404, `{"error":{"code":"not_found","message":"Safe 'Nope' not found in account 'conjur'"}}`)
			},
		}

		_, _, err := runSafeCmd(t, client, "delete", "managed/Nope")

		assert.EqualError(t, err, "404 Not Found. Safe 'Nope' not found in account 'conjur'.")
	})
}

func TestSafePermissionsCmd(t *testing.T) {
	t.Run("add grants on the safe, default output", func(t *testing.T) {
		client := mockSafeClient{
			grant: func(target conjurapi.PermissionTarget, grant conjurapi.PermissionGrant) (*conjurapi.Permission, error) {
				assert.Equal(t, safeTarget, target)
				assert.Equal(t, conjurapi.Subject{Id: "data/team/ops", Kind: "group"}, grant.Subject)
				assert.Equal(t, []string{"read", "execute"}, grant.Privileges)
				return &conjurapi.Permission{Subject: grant.Subject, Privileges: grant.Privileges}, nil
			},
		}

		stdout, _, err := runSafeCmd(t, client, "permissions", "add", "managed/MySafe", "-r", "group:data/team/ops", "-p", "read,execute")

		require.NoError(t, err)
		assert.Regexp(t, `Safe:\s+managed/MySafe`, stdout)
		assert.Regexp(t, `Role:\s+group:data/team/ops`, stdout)
		assert.Regexp(t, `Privileges:\s+read, execute`, stdout)
		assert.NotContains(t, stdout, "Href", "the service sends no href, so none is shown")
	})

	t.Run("add with --output json", func(t *testing.T) {
		client := mockSafeClient{
			grant: func(_ conjurapi.PermissionTarget, grant conjurapi.PermissionGrant) (*conjurapi.Permission, error) {
				return &conjurapi.Permission{Subject: grant.Subject, Privileges: grant.Privileges}, nil
			},
		}

		stdout, _, err := runSafeCmd(t, client, "permissions", "add", "managed/MySafe", "-r", "user:alice", "-p", "execute", "--output", "json")

		require.NoError(t, err)
		assert.JSONEq(t, `{"resource":{"kind":"safe","id":"managed/MySafe"},"subject":{"id":"alice","kind":"user"},"privileges":["execute"]}`, stdout)
	})

	t.Run("add of an existing grant is shown as the SDK reports it", func(t *testing.T) {
		underlying := safeServerError(409, `{"error":{"code":"conflict","message":"The subject already has permissions on this safe. Delete or update the existing permissions"}}`)
		client := mockSafeClient{
			grant: func(conjurapi.PermissionTarget, conjurapi.PermissionGrant) (*conjurapi.Permission, error) {
				return nil, underlying
			},
		}

		_, _, err := runSafeCmd(t, client, "permissions", "add", "managed/MySafe", "-r", "group:data/team/ops", "-p", "read")

		assert.Equal(t, underlying, err)
		assert.EqualError(t, err, "409 Conflict. The subject already has permissions on this safe. Delete or update the existing permissions.")
	})

	t.Run("add with no permission in the answer fails instead of panicking", func(t *testing.T) {
		client := mockSafeClient{
			grant: func(conjurapi.PermissionTarget, conjurapi.PermissionGrant) (*conjurapi.Permission, error) {
				return nil, nil
			},
		}

		_, _, err := runSafeCmd(t, client, "permissions", "add", "managed/MySafe", "-r", "group:data/team/ops", "-p", "read")

		assert.EqualError(t, err, "the service returned no permission for the grant")
	})

	t.Run("add drops blank and repeated privileges and leaves the role kind to the server", func(t *testing.T) {
		var got conjurapi.PermissionGrant
		client := mockSafeClient{
			grant: func(_ conjurapi.PermissionTarget, grant conjurapi.PermissionGrant) (*conjurapi.Permission, error) {
				got = grant
				return &conjurapi.Permission{Subject: grant.Subject, Privileges: grant.Privileges}, nil
			},
		}

		_, _, err := runSafeCmd(t, client, "permissions", "add", "managed/MySafe", "-r", "workload:data/app", "-p", "bogus, ,bogus")

		require.NoError(t, err)
		assert.Equal(t, conjurapi.Subject{Id: "data/app", Kind: "workload"}, got.Subject)
		assert.Equal(t, []string{"bogus"}, got.Privileges)
	})

	t.Run("remove revokes on the safe, default output", func(t *testing.T) {
		client := mockSafeClient{
			revoke: func(target conjurapi.PermissionTarget, subject conjurapi.Subject) error {
				assert.Equal(t, safeTarget, target)
				assert.Equal(t, conjurapi.Subject{Id: "data/team/ops", Kind: "group"}, subject)
				return nil
			},
		}

		stdout, _, err := runSafeCmd(t, client, "permissions", "remove", "managed/MySafe", "-r", "group:data/team/ops")

		require.NoError(t, err)
		assert.Regexp(t, `(?m)^Safe:\s+managed/MySafe\s*$`, stdout)
		assert.Regexp(t, `(?m)^Role:\s+group:data/team/ops\s*$`, stdout)
		assert.Regexp(t, `(?m)^Status:\s+revoked\s*$`, stdout)
	})

	t.Run("remove with --output json", func(t *testing.T) {
		client := mockSafeClient{
			revoke: func(conjurapi.PermissionTarget, conjurapi.Subject) error { return nil },
		}

		stdout, _, err := runSafeCmd(t, client, "permissions", "remove", "managed/MySafe", "-r", "group:data/team/ops", "--output", "json")

		require.NoError(t, err)
		assert.JSONEq(t, `{"resource":{"kind":"safe","id":"managed/MySafe"},"subject":{"id":"data/team/ops","kind":"group"},"status":"revoked"}`, stdout)
	})

	t.Run("remove of a missing role is shown as the SDK reports it", func(t *testing.T) {
		underlying := safeServerError(422, `{"error":{"code":"unprocessable_entity","message":"Group 'data/team/ops' not found in account 'conjur'"}}`)
		client := mockSafeClient{
			revoke: func(conjurapi.PermissionTarget, conjurapi.Subject) error { return underlying },
		}

		_, _, err := runSafeCmd(t, client, "permissions", "remove", "managed/MySafe", "-r", "group:data/team/ops")

		assert.Equal(t, underlying, err)
		assert.EqualError(t, err, "422 Unprocessable Entity. Group 'data/team/ops' not found in account 'conjur'.")
	})

	t.Run("list pages through the safe's permissions", func(t *testing.T) {
		client := mockSafeClient{
			perms: func(target conjurapi.PermissionTarget, filter *conjurapi.PermissionFilter) (*conjurapi.PermissionResponse, error) {
				assert.Equal(t, safeTarget, target)
				resp := &conjurapi.PermissionResponse{Count: 3}
				for i := filter.Offset; i < 3 && i < filter.Offset+filter.Limit; i++ {
					resp.Permission = append(resp.Permission, conjurapi.Permission{
						Subject:    conjurapi.Subject{Id: fmt.Sprintf("data/g%d", i), Kind: "group"},
						Privileges: []string{"read"},
					})
				}
				return resp, nil
			},
		}

		stdout, _, err := runSafeCmd(t, client, "permissions", "list", "managed/MySafe", "--page-size", "2", "--output", "json")

		require.NoError(t, err)
		var got []conjurapi.Permission
		require.NoError(t, json.Unmarshal([]byte(stdout), &got), "stdout: %s", stdout)
		require.Len(t, got, 3)
		assert.Equal(t, "data/g2", got[2].Subject.Id)
	})

	t.Run("list default output is one line per role, as in conjur permission list", func(t *testing.T) {
		client := mockSafeClient{
			perms: func(conjurapi.PermissionTarget, *conjurapi.PermissionFilter) (*conjurapi.PermissionResponse, error) {
				return &conjurapi.PermissionResponse{Permission: []conjurapi.Permission{
					{Subject: conjurapi.Subject{Id: "data/team/ops", Kind: "group"}, Privileges: []string{"read", "execute"}},
					{Subject: conjurapi.Subject{Id: "alice", Kind: "user"}, Privileges: []string{"read"}},
				}}, nil
			},
		}

		stdout, _, err := runSafeCmd(t, client, "permissions", "list", "managed/MySafe")

		require.NoError(t, err)
		assert.Equal(t, "group:data/team/ops  read, execute\nuser:alice           read\n", stdout)
	})

	t.Run("list: -o is --output, as in conjur permission list", func(t *testing.T) {
		client := mockSafeClient{
			perms: func(_ conjurapi.PermissionTarget, filter *conjurapi.PermissionFilter) (*conjurapi.PermissionResponse, error) {
				assert.Zero(t, filter.Offset)
				return &conjurapi.PermissionResponse{Permission: []conjurapi.Permission{
					{Subject: conjurapi.Subject{Id: "data/team/ops", Kind: "group"}, Privileges: []string{"read"}},
				}}, nil
			},
		}

		stdout, err := runSafeRootCmd(t, client, "safe", "permissions", "list", "managed/MySafe", "-o", "json")

		require.NoError(t, err)
		var got []conjurapi.Permission
		require.NoError(t, json.Unmarshal([]byte(stdout), &got), "stdout: %s", stdout)
		assert.Len(t, got, 1)
	})

	t.Run("list: --offset has no shorthand", func(t *testing.T) {
		cmd := newSafePermissionsListCmd(nil)

		assert.Empty(t, cmd.Flags().Lookup("offset").Shorthand)
	})
}

// runSafeRootCmd runs args under the root command, as conjur does, so that -o
// is assigned to --output where the command has no -o of its own.
func runSafeRootCmd(t *testing.T, client mockSafeClient, args ...string) (string, error) {
	t.Helper()
	client.t = t
	root := newRootCommand()
	root.AddCommand(newSafeCommand(func(*cobra.Command) (safeClient, error) { return client, nil }))
	adjustOutputShorthand(root, args)
	root.SetArgs(args)
	stdout := new(strings.Builder)
	root.SetOut(stdout)
	root.SetErr(io.Discard)
	err := root.Execute()
	return stdout.String(), err
}

func TestSafeCmdErrors(t *testing.T) {
	for _, tc := range []struct {
		name    string
		args    []string
		wantErr string
	}{
		{"create: invalid safe id", []string{"create", "MySafe"}, `invalid safe id "MySafe" (expected <type>/<name>`},
		{"create: missing safe id", []string{"create"}, "accepts 1 arg(s), received 0"},
		{"create: unknown --data field", []string{"create", "managed/MySafe", "--data", `{"owner":"ops"}`}, `invalid --data: json: unknown field "owner"`},
		{"create: invalid --data JSON", []string{"create", "managed/MySafe", "--data", `{"description":`}, "invalid --data"},
		{"create: empty --data", []string{"create", "managed/MySafe", "--data", ""}, "invalid --data: it is empty"},
		{"update: blank --data", []string{"update", "managed/MySafe", "--data", "   "}, "invalid --data: it is empty"},
		{"update: null --data", []string{"update", "managed/MySafe", "--data", " null "}, "invalid --data: it is not a JSON object"},
		{"create: array --data", []string{"create", "managed/MySafe", "--data", "[]"}, "invalid --data: it is not a JSON object"},
		{"update: null field", []string{"update", "managed/MySafe", "--data", `{"description": null}`}, `invalid --data: "description" is null`},
		{"update: null annotations", []string{"update", "managed/MySafe", "--data", `{"annotations": null}`}, `invalid --data: "annotations" is null`},
		{"create: null annotation value", []string{"create", "managed/MySafe", "--data", `{"annotations": {"owner": null, "tier": "gold"}}`}, `invalid --data: annotation "owner" is null`},
		{"update: a second JSON object", []string{"update", "managed/MySafe", "--data", `{"description": "a"} {"environment": "prod"}`}, "invalid --data: it has more after the JSON object"},
		{"update: text after the JSON object", []string{"update", "managed/MySafe", "--data", `{"description": "a"} x`}, "invalid --data: it has more after the JSON object"},
		{"get: extra positional", []string{"get", "managed/A", "managed/B"}, "accepts 1 arg(s), received 2"},
		{"update: missing --data", []string{"update", "managed/MySafe"}, `required flag(s) "data" not set`},
		{"delete: invalid safe id", []string{"delete", "managed/"}, "expected <type>/<name>"},
		{"permissions add: missing flags", []string{"permissions", "add", "managed/MySafe"}, `required flag(s) "role", "privilege" not set`},
		{"permissions add: invalid safe id", []string{"permissions", "add", "MySafe", "-r", "group:data/ops", "-p", "read"}, "expected <type>/<name>"},
		{"permissions add: a kind flag", []string{"permissions", "add", "managed/MySafe", "-k", "branch", "-r", "group:data/ops", "-p", "read"}, "unknown shorthand flag: 'k'"},
		{"permissions add: role without a kind", []string{"permissions", "add", "managed/MySafe", "-r", "data/ops", "-p", "read"}, `invalid --role "data/ops" (expected kind:id`},
		{"permissions add: blank privilege", []string{"permissions", "add", "managed/MySafe", "-r", "group:data/ops", "-p", " "}, "Must specify at least one --privilege"},
		{"permissions remove: missing role", []string{"permissions", "remove", "managed/MySafe"}, `required flag(s) "role" not set`},
		{"permissions remove: role without a kind", []string{"permissions", "remove", "managed/MySafe", "-r", "data/ops"}, `invalid --role "data/ops" (expected kind:id`},
		{"permissions remove: a privilege flag", []string{"permissions", "remove", "managed/MySafe", "-r", "group:data/ops", "-p", "read"}, "unknown shorthand flag: 'p'"},
		{"permissions list: missing safe id", []string{"permissions", "list"}, "accepts 1 arg(s), received 0"},
	} {
		t.Run(tc.name+" is rejected before any client is created", func(t *testing.T) {
			created := false
			cmd := newSafeCommand(func(*cobra.Command) (safeClient, error) {
				created = true
				return nil, nil
			})

			_, _, err := executeCommandForTest(t, cmd, append([]string{"safe"}, tc.args...)...)

			assert.ErrorContains(t, err, tc.wantErr)
			assert.False(t, created, "the client must not be created")
		})
	}

	t.Run("list rejects a bad --limit", func(t *testing.T) {
		_, _, err := runSafeCmd(t, mockSafeClient{}, "list", "--limit", "-5")

		assert.ErrorContains(t, err, "--limit must be -1")
	})

	t.Run("a missing flag prints the help before the error", func(t *testing.T) {
		stdout, _, err := runSafeCmd(t, mockSafeClient{}, "update", "managed/MySafe")

		assert.EqualError(t, err, `required flag(s) "data" not set`)
		assert.Contains(t, stdout, "HELP LONG")
	})

	t.Run("the SDK's platform gate error is passed through", func(t *testing.T) {
		gate := errors.New("Safes API is not supported in Conjur Enterprise")
		client := mockSafeClient{
			get: func(string, string) (*conjurapi.Safe, error) { return nil, gate },
		}

		_, _, err := runSafeCmd(t, client, "get", "managed/MySafe")

		assert.Equal(t, gate, err)
	})
}

func TestSafePlatformGate(t *testing.T) {
	errClientBuilt := errors.New("client built")
	run := func(t *testing.T, config conjurapi.Config, args ...string) error {
		withCapabilityPlatform(t, config)
		cmd := newSafeCommand(func(*cobra.Command) (safeClient, error) { return nil, errClientBuilt })
		_, _, err := executeCommandForTest(t, cmd, append([]string{"safe"}, args...)...)
		return err
	}

	for version, label := range map[string]string{contract.V2MinVersion: contract.V2MinVersion, "": "with no cached version"} {
		for _, args := range [][]string{
			{"create", "managed/MySafe"},
			{"get", "managed/MySafe"},
			{"list"},
			{"update", "managed/MySafe", "--data", `{}`},
			{"delete", "managed/MySafe"},
			{"permissions", "add", "managed/MySafe", "-r", "group:data/team/ops", "-p", "read"},
			{"permissions", "remove", "managed/MySafe", "-r", "group:data/team/ops"},
			{"permissions", "list", "managed/MySafe"},
		} {
			verb := args[0]
			if verb == "permissions" {
				verb += " " + args[1]
			}
			t.Run(verb+" on Self-Hosted "+label, func(t *testing.T) {
				var notSupported *contract.FeatureNotSupportedError
				assert.ErrorAs(t, run(t, selfHosted(version), args...), &notSupported)
			})
		}
	}

	t.Run("fires before the argument check", func(t *testing.T) {
		var notSupported *contract.FeatureNotSupportedError
		assert.ErrorAs(t, run(t, selfHosted(contract.V2MinVersion), "get"), &notSupported)
	})

	t.Run("names the command and the platform in the message", func(t *testing.T) {
		assert.EqualError(t, run(t, selfHosted(contract.V2MinVersion), "permissions", "list", "managed/MySafe"),
			"conjur safe permissions list: Safes API is not supported in Idira Secrets Manager/Conjur OSS")
	})

	t.Run("lets SaaS through", func(t *testing.T) {
		saas := conjurapi.Config{Environment: conjurapi.EnvironmentSaaS}
		for _, args := range [][]string{{"get", "managed/MySafe"}, {"list"}, {"permissions", "list", "managed/MySafe"}} {
			assert.ErrorIs(t, run(t, saas, args...), errClientBuilt, args)
		}
	})
}

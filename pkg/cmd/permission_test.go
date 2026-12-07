package cmd

import (
	"bytes"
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

// mockPermissionClient is a fake permissionClient. Calling a method whose
// func field is nil fails the test.
type mockPermissionClient struct {
	t      *testing.T
	grant  func(conjurapi.PermissionTarget, conjurapi.PermissionGrant) (*conjurapi.Permission, error)
	revoke func(conjurapi.PermissionTarget, conjurapi.Subject) error
	list   func(conjurapi.PermissionTarget, *conjurapi.PermissionFilter) (*conjurapi.PermissionResponse, error)
}

// permissionKindCases lists each supported kind with a resource id and a
// privilege valid for that kind.
var permissionKindCases = []struct {
	kind      conjurapi.PermissionKind
	id        string
	privilege string
}{
	{conjurapi.PermissionKindBranch, "data/team", "create"},
	{conjurapi.PermissionKindGroup, "data/team/devs", "read"},
	{conjurapi.PermissionKindWorkload, "data/team/app", "update"},
	{conjurapi.PermissionKindSafe, "managed/MySafe", "execute"},
}

// pagedPermissions is a fake ListPermissions backend holding total grants. It
// returns the page for the requested offset and limit and records each
// request. It is safe for concurrent use.
type pagedPermissions struct {
	total int
	mu    sync.Mutex
	calls []conjurapi.PermissionFilter
}

// The real client must keep satisfying the narrowed interface, so a signature
// change in the SDK fails here rather than at the call site.
var _ permissionClient = (*conjurapi.ClientV2)(nil)

func (m mockPermissionClient) GrantPermission(target conjurapi.PermissionTarget, grant conjurapi.PermissionGrant) (*conjurapi.Permission, error) {
	if m.grant == nil {
		m.t.Fatalf("unexpected GrantPermission(%+v, %+v)", target, grant)
	}
	return m.grant(target, grant)
}

func (m mockPermissionClient) RevokePermission(target conjurapi.PermissionTarget, subject conjurapi.Subject) error {
	if m.revoke == nil {
		m.t.Fatalf("unexpected RevokePermission(%+v, %+v)", target, subject)
	}
	return m.revoke(target, subject)
}

func (m mockPermissionClient) ListPermissions(target conjurapi.PermissionTarget, filter *conjurapi.PermissionFilter) (*conjurapi.PermissionResponse, error) {
	if m.list == nil {
		m.t.Fatalf("unexpected ListPermissions(%+v, %+v)", target, filter)
	}
	return m.list(target, filter)
}

func runPermissionCmd(t *testing.T, client mockPermissionClient, args ...string) (string, string, error) {
	t.Helper()
	client.t = t
	cmd := newPermissionCommand(func(*cobra.Command) (permissionClient, error) { return client, nil })
	return executeCommandForTest(t, cmd, append([]string{"permission"}, args...)...)
}

// TestPermissionKindCasesCoverTheSDK checks that permissionKindCases has a case
// for every kind the SDK supports.
func TestPermissionKindCasesCoverTheSDK(t *testing.T) {
	var covered []conjurapi.PermissionKind
	for _, c := range permissionKindCases {
		covered = append(covered, c.kind)
	}
	assert.ElementsMatch(t, conjurapi.SupportedPermissionKinds(), covered)
}

func TestPermissionCmd(t *testing.T) {
	t.Run("no verb registers an identifier flag", func(t *testing.T) {
		cmd := newPermissionCommand(nil)
		for _, verb := range cmd.Commands() {
			assert.Nil(t, verb.Flags().Lookup("id"), "%s registers --id", verb.Name())
			assert.Nil(t, verb.Flags().ShorthandLookup("i"), "%s registers -i", verb.Name())
		}
	})

	t.Run("every command is marked beta", func(t *testing.T) {
		cmd := newPermissionCommand(nil)
		for _, c := range append([]*cobra.Command{cmd}, cmd.Commands()...) {
			assert.Contains(t, c.Short, "(beta)", "%s Short", c.Name())
			assert.Contains(t, c.Long, "(beta)", "%s Long", c.Name())
		}
	})

	t.Run("registers grant, revoke and list", func(t *testing.T) {
		cmd := newPermissionCommand(nil)
		var names []string
		for _, verb := range cmd.Commands() {
			names = append(names, verb.Name())
		}
		assert.ElementsMatch(t, []string{"grant", "revoke", "list"}, names)
	})
}

func TestPermissionGrantCmd(t *testing.T) {
	for _, tc := range permissionKindCases {
		kind := string(tc.kind)

		t.Run(kind+" sends the target and grant, default output", func(t *testing.T) {
			client := mockPermissionClient{
				grant: func(target conjurapi.PermissionTarget, grant conjurapi.PermissionGrant) (*conjurapi.Permission, error) {
					assert.Equal(t, conjurapi.PermissionTarget{Kind: tc.kind, Identifier: tc.id}, target)
					assert.Equal(t, conjurapi.Subject{Id: "data/team/ops", Kind: "group"}, grant.Subject)
					assert.Equal(t, []string{tc.privilege}, grant.Privileges)
					return &conjurapi.Permission{Subject: grant.Subject, Privileges: grant.Privileges}, nil
				},
			}

			stdout, _, err := runPermissionCmd(t, client,
				"grant", tc.id, "-k", kind, "-r", "group:data/team/ops", "-p", tc.privilege)

			require.NoError(t, err)
			assert.Regexp(t, `Resource:\s+`+kind+`:`+tc.id, stdout)
			assert.Regexp(t, `Role:\s+group:data/team/ops`, stdout)
			assert.Regexp(t, `Privileges:\s+`+tc.privilege, stdout)
			assert.NotContains(t, stdout, "Href", "the service sends no href, so none is shown")
		})

		t.Run(kind+" with --output json", func(t *testing.T) {
			client := mockPermissionClient{
				grant: func(_ conjurapi.PermissionTarget, grant conjurapi.PermissionGrant) (*conjurapi.Permission, error) {
					return &conjurapi.Permission{Subject: grant.Subject, Privileges: grant.Privileges}, nil
				},
			}

			stdout, _, err := runPermissionCmd(t, client,
				"grant", tc.id, "-k", kind, "-r", "group:data/team/ops", "-p", tc.privilege, "--output", "json")

			require.NoError(t, err)
			assert.JSONEq(t, fmt.Sprintf(`{"resource":{"kind":%q,"id":%q},"subject":{"id":"data/team/ops","kind":"group"},"privileges":[%q]}`,
				kind, tc.id, tc.privilege), stdout)
		})
	}

	t.Run("several privileges are listed on one line", func(t *testing.T) {
		client := mockPermissionClient{
			grant: func(_ conjurapi.PermissionTarget, grant conjurapi.PermissionGrant) (*conjurapi.Permission, error) {
				return &conjurapi.Permission{Subject: grant.Subject, Privileges: grant.Privileges}, nil
			},
		}

		stdout, _, err := runPermissionCmd(t, client,
			"grant", "data/team", "-k", "branch", "-r", "group:data/team/ops", "-p", "read,update")

		require.NoError(t, err)
		assert.Regexp(t, `Privileges:\s+read, update`, stdout)
	})

	t.Run("privileges may be repeated or comma-separated", func(t *testing.T) {
		client := mockPermissionClient{
			grant: func(_ conjurapi.PermissionTarget, grant conjurapi.PermissionGrant) (*conjurapi.Permission, error) {
				assert.Equal(t, []string{"read", "update", "create"}, grant.Privileges)
				return &conjurapi.Permission{}, nil
			},
		}

		_, _, err := runPermissionCmd(t, client,
			"grant", "data/team", "-k", "branch", "-r", "group:data/team/ops", "-p", "read,update", "-p", "create")

		require.NoError(t, err)
	})

	for _, tc := range []struct {
		name    string
		args    []string
		wantErr string
	}{
		{"missing resource id", []string{"grant", "-k", "branch", "-r", "group:devs", "-p", "read"}, "accepts 1 arg(s), received 0"},
		{"extra positional", []string{"grant", "data/team", "extra", "-k", "branch", "-r", "group:devs", "-p", "read"}, "accepts 1 arg(s), received 2"},
		{"missing flags", []string{"grant", "data/team"}, `required flag(s) "role", "privilege", "kind" not set`},
		{"bare role id", []string{"grant", "data/team", "-k", "branch", "-r", "devs", "-p", "read"}, `invalid --role "devs" (expected kind:id`},
		{"blank privilege", []string{"grant", "data/team", "-k", "branch", "-r", "group:devs", "-p", " "}, "Must specify at least one --privilege"},
		{"empty resource id", []string{"grant", "", "-k", "branch", "-r", "group:devs", "-p", "read"}, "Must specify a resource identifier"},
	} {
		t.Run(tc.name+" is rejected before any request", func(t *testing.T) {
			_, _, err := runPermissionCmd(t, mockPermissionClient{}, tc.args...)

			assert.ErrorContains(t, err, tc.wantErr)
		})
	}

	t.Run("no permission in the answer fails instead of panicking", func(t *testing.T) {
		client := mockPermissionClient{
			grant: func(conjurapi.PermissionTarget, conjurapi.PermissionGrant) (*conjurapi.Permission, error) {
				return nil, nil
			},
		}

		_, _, err := runPermissionCmd(t, client, "grant", "data/team", "-k", "branch", "-r", "group:data/team/ops", "-p", "read")

		assert.EqualError(t, err, "the service returned no permission for the grant")
	})

	t.Run("a missing flag prints the help before the error", func(t *testing.T) {
		stdout, _, err := runPermissionCmd(t, mockPermissionClient{}, "grant", "data/team", "-k", "branch", "-r", "group:data/team/ops")

		assert.EqualError(t, err, `required flag(s) "privilege" not set`)
		assert.Contains(t, stdout, "HELP LONG")
	})

	grantArgs := []string{"grant", "data/team", "-k", "branch", "-r", "group:data/team/ops", "-p", "read"}
	failingGrant := func(err error) mockPermissionClient {
		return mockPermissionClient{
			grant: func(conjurapi.PermissionTarget, conjurapi.PermissionGrant) (*conjurapi.Permission, error) {
				return nil, err
			},
		}
	}

	// Bodies the service returns. The CLI shows the SDK's error unchanged.
	for _, tc := range []struct {
		name    string
		status  int
		body    string
		wantErr string
	}{
		{"an existing grant", 409, `{"error":{"code":"conflict","message":"The subject already has permissions on this branch. Delete or update the existing permissions"}}`,
			"409 Conflict. The subject already has permissions on this branch. Delete or update the existing permissions."},
		{"a missing role", 422, `{"error":{"code":"unprocessable_entity","message":"Group 'data/team/ops' not found in account 'conjur'"}}`,
			"422 Unprocessable Entity. Group 'data/team/ops' not found in account 'conjur'."},
		{"a role kind the resource does not take", 422, `{"error":{"code":"unprocessable_entity","message":"The 'subject.kind' parameter must be one of: 'group'."}}`,
			"422 Unprocessable Entity. The 'subject.kind' parameter must be one of: 'group'.."},
		{"a missing resource", 404, `{"error":{"code":"not_found","message":"Branch 'data/team' not found in account 'conjur'"}}`,
			"404 Not Found. Branch 'data/team' not found in account 'conjur'."},
		{"a protected branch", 403, `{"error":{"code":"forbidden","message":"CONJ00019E You cannot operate on a protected branch: 'data'"}}`,
			"403 Forbidden. CONJ00019E You cannot operate on a protected branch: 'data'."},
		{"an empty 403", 403, "", "403 Forbidden"},
	} {
		t.Run(tc.name+" is shown as the SDK reports it", func(t *testing.T) {
			underlying := serverError(tc.status, tc.body)

			_, _, err := runPermissionCmd(t, failingGrant(underlying), grantArgs...)

			assert.Equal(t, underlying, err)
			assert.EqualError(t, err, tc.wantErr)
		})
	}

	t.Run("kind, role kind and privileges are left to the server", func(t *testing.T) {
		var gotTarget conjurapi.PermissionTarget
		var gotGrant conjurapi.PermissionGrant
		client := mockPermissionClient{
			grant: func(target conjurapi.PermissionTarget, grant conjurapi.PermissionGrant) (*conjurapi.Permission, error) {
				gotTarget, gotGrant = target, grant
				return &conjurapi.Permission{Subject: grant.Subject, Privileges: grant.Privileges}, nil
			},
		}

		_, _, err := runPermissionCmd(t, client, "grant", "data/team", "-k", "authenticator", "-r", "workload:data/app", "-p", "bogus")

		require.NoError(t, err)
		assert.Equal(t, conjurapi.PermissionTarget{Kind: "authenticator", Identifier: "data/team"}, gotTarget)
		assert.Equal(t, conjurapi.Subject{Id: "data/app", Kind: "workload"}, gotGrant.Subject)
		assert.Equal(t, []string{"bogus"}, gotGrant.Privileges)
	})

	t.Run("the SDK's platform gate error is passed through", func(t *testing.T) {
		gate := errors.New("Permissions API for workload is not supported in Conjur Enterprise")

		_, _, err := runPermissionCmd(t, failingGrant(gate),
			"grant", "data/team/app", "-k", "workload", "-r", "group:data/team/ops", "-p", "read")

		assert.Equal(t, gate, err)
	})

	t.Run("a client factory error is returned", func(t *testing.T) {
		factoryErr := errors.New("not logged in")
		cmd := newPermissionCommand(func(*cobra.Command) (permissionClient, error) { return nil, factoryErr })

		_, _, err := executeCommandForTest(t, cmd, append([]string{"permission"}, grantArgs...)...)

		assert.Equal(t, factoryErr, err)
	})

	t.Run("help states that grant is not idempotent and how to change a grant", func(t *testing.T) {
		long := newPermissionGrantCmd(nil).Long

		assert.Contains(t, long, "not idempotent")
		assert.Contains(t, long, "revoke the permission and grant it again")
		for _, c := range permissionKindCases {
			assert.Contains(t, long, "-k "+string(c.kind), "examples should cover %s", c.kind)
		}
	})
}

func TestPermissionRevokeCmd(t *testing.T) {
	for _, tc := range permissionKindCases {
		kind := string(tc.kind)

		t.Run(kind+" sends the target and subject, default output", func(t *testing.T) {
			client := mockPermissionClient{
				revoke: func(target conjurapi.PermissionTarget, subject conjurapi.Subject) error {
					assert.Equal(t, conjurapi.PermissionTarget{Kind: tc.kind, Identifier: tc.id}, target)
					assert.Equal(t, conjurapi.Subject{Id: "data/team/ops", Kind: "group"}, subject)
					return nil
				},
			}

			stdout, _, err := runPermissionCmd(t, client, "revoke", tc.id, "-k", kind, "-r", "group:data/team/ops")

			require.NoError(t, err)
			assert.Regexp(t, `(?m)^Resource:\s+`+kind+`:`+tc.id+`\s*$`, stdout)
			assert.Regexp(t, `(?m)^Role:\s+group:data/team/ops\s*$`, stdout)
			assert.Regexp(t, `(?m)^Status:\s+revoked\s*$`, stdout)
		})

		t.Run(kind+" with --output json", func(t *testing.T) {
			client := mockPermissionClient{
				revoke: func(conjurapi.PermissionTarget, conjurapi.Subject) error { return nil },
			}

			stdout, _, err := runPermissionCmd(t, client, "revoke", tc.id, "-k", kind, "-r", "group:data/team/ops", "--output", "json")

			require.NoError(t, err)
			var got struct {
				Resource map[string]string `json:"resource"`
				Subject  conjurapi.Subject `json:"subject"`
				Status   string            `json:"status"`
			}
			require.NoError(t, json.Unmarshal([]byte(stdout), &got), "stdout: %s", stdout)
			assert.Equal(t, map[string]string{"kind": kind, "id": tc.id}, got.Resource)
			assert.Equal(t, conjurapi.Subject{Id: "data/team/ops", Kind: "group"}, got.Subject)
			assert.Equal(t, "revoked", got.Status)
		})
	}

	for _, tc := range []struct {
		name    string
		args    []string
		wantErr string
	}{
		{"missing resource id", []string{"revoke", "-k", "branch", "-r", "group:devs"}, "accepts 1 arg(s), received 0"},
		{"missing flags", []string{"revoke", "data/team"}, `required flag(s) "role", "kind" not set`},
		{"a privilege flag", []string{"revoke", "data/team", "-k", "branch", "-r", "group:devs", "-p", "read"}, "unknown shorthand flag: 'p'"},
		{"bare role id", []string{"revoke", "data/team", "-k", "branch", "-r", "devs"}, `invalid --role "devs" (expected kind:id`},
	} {
		t.Run(tc.name+" is rejected before any request", func(t *testing.T) {
			_, _, err := runPermissionCmd(t, mockPermissionClient{}, tc.args...)

			assert.ErrorContains(t, err, tc.wantErr)
		})
	}

	t.Run("help states that revoking a missing permission succeeds", func(t *testing.T) {
		assert.Contains(t, newPermissionRevokeCmd(nil).Long, "Revoking a permission the role does not hold succeeds.")
	})

	failingRevoke := func(err error) mockPermissionClient {
		return mockPermissionClient{
			revoke: func(conjurapi.PermissionTarget, conjurapi.Subject) error { return err },
		}
	}
	revokeArgs := []string{"revoke", "data/team", "-k", "branch", "-r", "group:data/team/ops"}

	t.Run("a server error is shown as the SDK reports it", func(t *testing.T) {
		underlying := serverError(422, `{"error":{"code":"unprocessable_entity","message":"Group 'data/team/ops' not found in account 'conjur'"}}`)

		_, _, err := runPermissionCmd(t, failingRevoke(underlying), revokeArgs...)

		assert.Equal(t, underlying, err)
		assert.EqualError(t, err, "422 Unprocessable Entity. Group 'data/team/ops' not found in account 'conjur'.")
	})

	t.Run("any role kind is left to the server", func(t *testing.T) {
		var got conjurapi.Subject
		client := mockPermissionClient{
			revoke: func(_ conjurapi.PermissionTarget, subject conjurapi.Subject) error {
				got = subject
				return nil
			},
		}

		_, _, err := runPermissionCmd(t, client, "revoke", "data/team", "-k", "branch", "-r", "bogus:x")

		require.NoError(t, err)
		assert.Equal(t, conjurapi.Subject{Id: "x", Kind: "bogus"}, got)
	})
}

func (p *pagedPermissions) client() mockPermissionClient {
	return mockPermissionClient{
		list: func(_ conjurapi.PermissionTarget, filter *conjurapi.PermissionFilter) (*conjurapi.PermissionResponse, error) {
			p.mu.Lock()
			p.calls = append(p.calls, *filter)
			p.mu.Unlock()

			resp := &conjurapi.PermissionResponse{Count: p.total}
			for i := filter.Offset; i < p.total && i < filter.Offset+filter.Limit; i++ {
				resp.Permission = append(resp.Permission, conjurapi.Permission{
					Subject:    conjurapi.Subject{Id: fmt.Sprintf("data/team/g%d", i), Kind: "group"},
					Privileges: []string{"read"},
				})
			}
			return resp, nil
		},
	}
}

func decodePermissionList(t *testing.T, stdout string) []conjurapi.Permission {
	t.Helper()
	var got []conjurapi.Permission
	require.NoError(t, json.Unmarshal([]byte(stdout), &got), "stdout: %s", stdout)
	return got
}

func TestPermissionListCmd(t *testing.T) {
	for _, tc := range permissionKindCases {
		kind := string(tc.kind)

		t.Run(kind+" sends the target with the default page size", func(t *testing.T) {
			client := mockPermissionClient{
				list: func(target conjurapi.PermissionTarget, filter *conjurapi.PermissionFilter) (*conjurapi.PermissionResponse, error) {
					assert.Equal(t, conjurapi.PermissionTarget{Kind: tc.kind, Identifier: tc.id}, target)
					assert.Equal(t, conjurapi.PermissionFilter{Limit: 1000, Offset: 0}, *filter)
					return &conjurapi.PermissionResponse{
						Permission: []conjurapi.Permission{{Subject: conjurapi.Subject{Id: "data/team/ops", Kind: "group"}, Privileges: []string{tc.privilege}}},
						Count:      1,
					}, nil
				},
			}

			stdout, stderr, err := runPermissionCmd(t, client, "list", tc.id, "-k", kind)

			require.NoError(t, err)
			assert.Contains(t, stdout, "data/team/ops")
			assert.Contains(t, stdout, tc.privilege)
			assert.Empty(t, stderr)
		})

		t.Run(kind+" with --output json renders only the collection", func(t *testing.T) {
			stdout, _, err := runPermissionCmd(t, (&pagedPermissions{total: 2}).client(), "list", tc.id, "-k", kind, "--output", "json")

			require.NoError(t, err)
			got := decodePermissionList(t, stdout)
			require.Len(t, got, 2)
			assert.Equal(t, conjurapi.Subject{Id: "data/team/g0", Kind: "group"}, got[0].Subject)
		})
	}

	t.Run("no permissions renders an empty list", func(t *testing.T) {
		stdout, _, err := runPermissionCmd(t, (&pagedPermissions{}).client(), "list", "data/team", "-k", "branch", "--output", "json")

		require.NoError(t, err)
		assert.JSONEq(t, "[]", stdout)
	})

	t.Run("pages are fetched until the server runs out, in order", func(t *testing.T) {
		pages := &pagedPermissions{total: 5}

		stdout, stderr, err := runPermissionCmd(t, pages.client(), "list", "data/team", "-k", "branch", "--page-size", "2", "--output", "json")

		require.NoError(t, err)
		got := decodePermissionList(t, stdout)
		require.Len(t, got, 5)
		for i, p := range got {
			assert.Equal(t, fmt.Sprintf("data/team/g%d", i), p.Subject.Id)
		}
		for _, call := range pages.calls {
			assert.Equal(t, 2, call.Limit)
		}
		assert.Empty(t, stderr)
	})

	t.Run("the default cap is 10 pages and warns when it truncates", func(t *testing.T) {
		stdout, stderr, err := runPermissionCmd(t, (&pagedPermissions{total: 50}).client(), "list", "data/team", "-k", "branch", "--page-size", "2", "--output", "json")

		require.NoError(t, err)
		assert.Len(t, decodePermissionList(t, stdout), 20)
		assert.Contains(t, stderr, "Result may be truncated at 20 items. Pass --limit -1")
	})

	t.Run("an explicit --limit caps without a warning", func(t *testing.T) {
		stdout, stderr, err := runPermissionCmd(t, (&pagedPermissions{total: 50}).client(), "list", "data/team", "-k", "branch", "--page-size", "2", "--limit", "3", "--output", "json")

		require.NoError(t, err)
		assert.Len(t, decodePermissionList(t, stdout), 3)
		assert.Empty(t, stderr)
	})

	t.Run("--limit -1 fetches everything", func(t *testing.T) {
		stdout, stderr, err := runPermissionCmd(t, (&pagedPermissions{total: 25}).client(), "list", "data/team", "-k", "branch", "--page-size", "2", "--limit", "-1", "--output", "json")

		require.NoError(t, err)
		assert.Len(t, decodePermissionList(t, stdout), 25)
		assert.Empty(t, stderr)
	})

	t.Run("--offset skips the first permissions", func(t *testing.T) {
		stdout, _, err := runPermissionCmd(t, (&pagedPermissions{total: 10}).client(), "list", "data/team", "-k", "branch", "--page-size", "2", "--offset", "7", "--output", "json")

		require.NoError(t, err)
		got := decodePermissionList(t, stdout)
		require.Len(t, got, 3)
		assert.Equal(t, "data/team/g7", got[0].Subject.Id)
	})

	t.Run("-o is --output, not --offset", func(t *testing.T) {
		client := (&pagedPermissions{total: 2}).client()
		client.t = t
		root := newRootCommand()
		root.AddCommand(newPermissionCommand(func(*cobra.Command) (permissionClient, error) { return client, nil }))
		args := []string{"permission", "list", "data/team", "-k", "branch", "-o", "json"}
		// Execute assigns -o to --output only where the command has no -o of its own.
		adjustOutputShorthand(root, args)
		root.SetArgs(args)
		stdout := new(bytes.Buffer)
		root.SetOut(stdout)
		root.SetErr(new(bytes.Buffer))

		require.NoError(t, root.Execute())
		assert.Len(t, decodePermissionList(t, stdout.String()), 2)
	})

	t.Run("--limit 0 renders an empty list without a request", func(t *testing.T) {
		stdout, _, err := runPermissionCmd(t, mockPermissionClient{}, "list", "data/team", "-k", "branch", "--limit", "0", "--output", "json")

		require.NoError(t, err)
		assert.JSONEq(t, "[]", stdout)
	})

	for _, tc := range []struct {
		name    string
		args    []string
		wantErr string
	}{
		{"missing resource id", []string{"list", "-k", "branch"}, "accepts 1 arg(s), received 0"},
		{"missing kind", []string{"list", "data/team"}, `required flag(s) "kind" not set`},
		{"a role flag", []string{"list", "data/team", "-k", "branch", "-r", "group:devs"}, "unknown shorthand flag: 'r'"},
		{"a privilege flag", []string{"list", "data/team", "-k", "branch", "-p", "read"}, "unknown shorthand flag: 'p'"},
		{"a negative limit", []string{"list", "data/team", "-k", "branch", "--limit", "-2"}, "Flag --limit must be -1 (unlimited), 0, or a positive integer"},
		{"a zero page size", []string{"list", "data/team", "-k", "branch", "--page-size", "0"}, "--page-size must be a positive integer"},
	} {
		t.Run(tc.name+" is rejected before any request", func(t *testing.T) {
			_, _, err := runPermissionCmd(t, mockPermissionClient{}, tc.args...)

			assert.ErrorContains(t, err, tc.wantErr)
		})
	}

	failingList := func(err error) mockPermissionClient {
		return mockPermissionClient{
			list: func(conjurapi.PermissionTarget, *conjurapi.PermissionFilter) (*conjurapi.PermissionResponse, error) {
				return nil, err
			},
		}
	}

	t.Run("a server error is shown as the SDK reports it", func(t *testing.T) {
		underlying := serverError(404, `{"error":{"code":"not_found","message":"Branch 'data/team' not found in account 'conjur'"}}`)

		_, _, err := runPermissionCmd(t, failingList(underlying), "list", "data/team", "-k", "branch")

		assert.ErrorIs(t, err, underlying)
		assert.EqualError(t, err, "404 Not Found. Branch 'data/team' not found in account 'conjur'.")
	})

	t.Run("the SDK's platform gate error is passed through", func(t *testing.T) {
		gate := errors.New("Permissions API for workload is not supported in Conjur Enterprise")

		_, _, err := runPermissionCmd(t, failingList(gate), "list", "data/team/app", "-k", "workload")

		assert.ErrorIs(t, err, gate)
	})
}

// serverError builds the error the SDK returns for an HTTP response, so the
// tests show what the user sees for a given server body.
func serverError(code int, body string) error {
	return response.NewConjurError(&http.Response{
		StatusCode: code,
		Status:     fmt.Sprintf("%d %s", code, http.StatusText(code)),
		Body:       io.NopCloser(strings.NewReader(body)),
	})
}

// captureOutput redirects the command's stdout so rendered output can be
// asserted on.
func captureOutput(cmd *cobra.Command) *bytes.Buffer {
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	return buf
}

func TestPermissionFlagDescriptions(t *testing.T) {
	cmd := newPermissionCommand(nil)

	for _, verb := range []string{"grant", "revoke", "list"} {
		t.Run(verb+" lists the SDK's kinds in --kind", func(t *testing.T) {
			sub, _, err := cmd.Find([]string{verb})
			require.NoError(t, err)
			usage := sub.Flags().Lookup("kind").Usage
			for _, kind := range conjurapi.SupportedPermissionKinds() {
				assert.Contains(t, usage, string(kind))
			}
		})
	}

	for _, verb := range []string{"grant", "revoke"} {
		t.Run(verb+" describes --role as kind:id with a full path", func(t *testing.T) {
			sub, _, err := cmd.Find([]string{verb})
			require.NoError(t, err)
			usage := sub.Flags().Lookup("role").Usage
			assert.Contains(t, usage, "kind:id")
			assert.Contains(t, usage, "group:data/team/devs")
			assert.Contains(t, usage, "Allowed kinds depend on the resource kind")
		})
	}
}

func TestPermissionRoleFlag(t *testing.T) {
	for _, verb := range []string{"grant", "revoke"} {
		args := func(role string) []string {
			a := []string{verb, "data/team", "-k", "branch", "-r", role}
			if verb == "grant" {
				a = append(a, "-p", "read")
			}
			return a
		}

		t.Run(verb+" keeps colons inside the role id", func(t *testing.T) {
			var got conjurapi.Subject
			client := mockPermissionClient{
				grant: func(_ conjurapi.PermissionTarget, grant conjurapi.PermissionGrant) (*conjurapi.Permission, error) {
					got = grant.Subject
					return &conjurapi.Permission{Subject: grant.Subject, Privileges: grant.Privileges}, nil
				},
				revoke: func(_ conjurapi.PermissionTarget, subject conjurapi.Subject) error {
					got = subject
					return nil
				},
			}

			_, _, err := runPermissionCmd(t, client, args(" group : data/team:devs ")...)

			require.NoError(t, err)
			assert.Equal(t, conjurapi.Subject{Id: "data/team:devs", Kind: "group"}, got)
		})

		t.Run(verb+" rejects an empty role", func(t *testing.T) {
			_, _, err := runPermissionCmd(t, mockPermissionClient{}, args(" ")...)

			assert.ErrorContains(t, err, "Must specify --role")
		})

		for _, malformed := range []string{":devs", "group:", " : "} {
			t.Run(fmt.Sprintf("%s rejects malformed role %q", verb, malformed), func(t *testing.T) {
				_, _, err := runPermissionCmd(t, mockPermissionClient{}, args(malformed)...)

				assert.ErrorContains(t, err, "(expected kind:id")
			})
		}
	}
}

func TestPermissionPrivilegeFlag(t *testing.T) {
	grantWith := func(t *testing.T, kind conjurapi.PermissionKind, id string, privileges string) ([]string, error) {
		var got []string
		client := mockPermissionClient{
			grant: func(_ conjurapi.PermissionTarget, grant conjurapi.PermissionGrant) (*conjurapi.Permission, error) {
				got = grant.Privileges
				return &conjurapi.Permission{Subject: grant.Subject, Privileges: grant.Privileges}, nil
			},
		}
		_, _, err := runPermissionCmd(t, client, "grant", id, "-k", string(kind), "-r", "group:devs", "-p", privileges)
		return got, err
	}

	t.Run("privileges are passed to the SDK as given", func(t *testing.T) {
		for _, c := range permissionKindCases {
			got, err := grantWith(t, c.kind, c.id, c.privilege+",bogus")

			require.NoError(t, err, "on %s", c.kind)
			assert.Equal(t, []string{c.privilege, "bogus"}, got)
		}
	})

	t.Run("duplicates collapse and blank entries are ignored", func(t *testing.T) {
		got, err := grantWith(t, conjurapi.PermissionKindBranch, "data/team", "read, ,update,read")

		require.NoError(t, err)
		assert.Equal(t, []string{"read", "update"}, got)
	})
}

func TestPermissionPlatformGate(t *testing.T) {
	errClientBuilt := errors.New("client built")
	run := func(t *testing.T, config conjurapi.Config, args ...string) error {
		withCapabilityPlatform(t, config)
		cmd := newPermissionCommand(func(*cobra.Command) (permissionClient, error) { return nil, errClientBuilt })
		_, _, err := executeCommandForTest(t, cmd, append([]string{"permission"}, args...)...)
		return err
	}
	verbs := [][]string{
		{"grant", "data/team", "-k", "branch", "-r", "group:data/team/devs", "-p", "read"},
		{"revoke", "data/team", "-k", "branch", "-r", "group:data/team/devs"},
		{"list", "data/team", "-k", "branch"},
	}

	for version, label := range map[string]string{contract.V2MinVersion: contract.V2MinVersion, "": "with no cached version"} {
		for _, args := range verbs {
			t.Run(args[0]+" on Self-Hosted "+label, func(t *testing.T) {
				var notSupported *contract.FeatureNotSupportedError
				assert.ErrorAs(t, run(t, selfHosted(version), args...), &notSupported)
			})
		}
	}

	t.Run("fires before the argument check", func(t *testing.T) {
		var notSupported *contract.FeatureNotSupportedError
		assert.ErrorAs(t, run(t, selfHosted(contract.V2MinVersion), "grant"), &notSupported)
	})

	t.Run("names the command and the platform in the message", func(t *testing.T) {
		assert.EqualError(t, run(t, selfHosted(contract.V2MinVersion), verbs[2]...),
			"conjur permission list: Permissions API is not supported in Idira Secrets Manager/Conjur OSS")
	})

	t.Run("lets SaaS through", func(t *testing.T) {
		for _, args := range verbs {
			assert.ErrorIs(t, run(t, conjurapi.Config{Environment: conjurapi.EnvironmentSaaS}, args...), errClientBuilt, args[0])
		}
	})
}

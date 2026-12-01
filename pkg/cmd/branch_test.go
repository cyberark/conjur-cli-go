package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"testing"

	api "github.com/cyberark/conjur-api-go/conjurapi"
	"github.com/cyberark/conjur-api-go/conjurapi/contract"
	"github.com/cyberark/conjur-api-go/conjurapi/response"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mockBranchClient records the calls it gets. Unset functions fail the test.
type mockBranchClient struct {
	t        *testing.T
	createFn func(api.Branch) (*api.Branch, error)
	readFn   func(string) (*api.Branch, error)
	listFn   func(*api.BranchFilter) (api.BranchesResponse, error)
	updateFn func(api.Branch) (*api.Branch, error)
	deleteFn func(string) error
}

func (m *mockBranchClient) unexpected(call string) {
	m.t.Helper()
	m.t.Fatalf("unexpected %s call", call)
}

func (m *mockBranchClient) CreateBranch(b api.Branch) (*api.Branch, error) {
	if m.createFn == nil {
		m.unexpected("CreateBranch")
	}
	return m.createFn(b)
}
func (m *mockBranchClient) ReadBranch(id string) (*api.Branch, error) {
	if m.readFn == nil {
		m.unexpected("ReadBranch")
	}
	return m.readFn(id)
}
func (m *mockBranchClient) ReadBranches(f *api.BranchFilter) (api.BranchesResponse, error) {
	if m.listFn == nil {
		m.unexpected("ReadBranches")
	}
	return m.listFn(f)
}
func (m *mockBranchClient) UpdateBranch(b api.Branch) (*api.Branch, error) {
	if m.updateFn == nil {
		m.unexpected("UpdateBranch")
	}
	return m.updateFn(b)
}
func (m *mockBranchClient) DeleteBranch(id string) error {
	if m.deleteFn == nil {
		m.unexpected("DeleteBranch")
	}
	return m.deleteFn(id)
}

// newBranchTestCmd returns the branch command backed by m, on a SaaS profile.
func newBranchTestCmd(m *mockBranchClient) *cobra.Command {
	withBranchPlatform(m.t, api.Config{Environment: api.EnvironmentSaaS})
	return newBranchCommand(func(*cobra.Command) (branchClient, error) { return m, nil })
}

// withBranchPlatform points the platform gate at config for the duration of
// the test.
func withBranchPlatform(t *testing.T, config api.Config) {
	t.Helper()
	orig := branchConfig
	t.Cleanup(func() { branchConfig = orig })
	config.ApplianceURL = "https://conjur.example.com"
	config.Account = "conjur"
	branchConfig = func() (api.Config, error) { return config, nil }
}

func conjurErr(code int, msg string) error {
	return &response.ConjurError{Code: code, Message: msg}
}

func TestBranchCreate(t *testing.T) {
	t.Run("splits the id into parent and name and sends the body", func(t *testing.T) {
		var got api.Branch
		m := &mockBranchClient{t: t, createFn: func(b api.Branch) (*api.Branch, error) {
			got = b
			return &api.Branch{Branch: b.Branch, Name: b.Name, Annotations: b.Annotations, CreatedAt: "2026-10-13T10:00:00Z"}, nil
		}}
		stdout, _, err := executeCommandForTest(t, newBranchTestCmd(m), "branch", "create", "data/apps/prod",
			"--file", writeTestFile(t, `{"owner": {"kind": "group", "id": "data/admins"}, "annotations": {"a": "b"}}`),
			"--output", "json")
		require.NoError(t, err)
		assert.Equal(t, api.Branch{
			Branch:      "data/apps",
			Name:        "prod",
			Owner:       &api.Owner{Kind: "group", Id: "data/admins"},
			Annotations: map[string]string{"a": "b"},
		}, got)
		assert.JSONEq(t, `{"branch": "data/apps", "name": "prod", "annotations": {"a": "b"}, "created_at": "2026-10-13T10:00:00Z"}`, stdout)
	})

	t.Run("without --file sends only the id", func(t *testing.T) {
		var got api.Branch
		m := &mockBranchClient{t: t, createFn: func(b api.Branch) (*api.Branch, error) { got = b; return &b, nil }}
		_, _, err := executeCommandForTest(t, newBranchTestCmd(m), "branch", "create", "data/prod")
		require.NoError(t, err)
		assert.Equal(t, api.Branch{Branch: "data", Name: "prod"}, got)
	})

	t.Run("reads --file - from stdin", func(t *testing.T) {
		var got api.Branch
		m := &mockBranchClient{t: t, createFn: func(b api.Branch) (*api.Branch, error) { got = b; return &b, nil }}
		cmd := withStdin(newBranchTestCmd(m), `{"annotations": {"from": "stdin"}}`)
		_, _, err := executeCommandForTest(t, cmd, "branch", "create", "data/prod", "--file", "-")
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"from": "stdin"}, got.Annotations)
	})

	t.Run("default output describes the branch", func(t *testing.T) {
		m := &mockBranchClient{t: t, createFn: func(b api.Branch) (*api.Branch, error) { return &b, nil }}
		stdout, _, err := executeCommandForTest(t, newBranchTestCmd(m), "branch", "create", "data/apps/prod")
		require.NoError(t, err)
		assert.Contains(t, stdout, "Name:")
		assert.Contains(t, stdout, "prod")
		assert.Contains(t, stdout, "data/apps")
	})

	for _, id := range []string{"prod", "/prod", "data/"} {
		t.Run("rejects "+id, func(t *testing.T) {
			_, _, err := executeCommandForTest(t, newBranchTestCmd(&mockBranchClient{t: t}), "branch", "create", id)
			assert.ErrorContains(t, err, "must be <parent-branch>/<name>")
		})
	}

	t.Run("rejects unknown fields", func(t *testing.T) {
		_, _, err := executeCommandForTest(t, newBranchTestCmd(&mockBranchClient{t: t}), "branch", "create", "data/prod",
			"--file", writeTestFile(t, `{"annotation": {"a": "b"}}`))
		assert.ErrorContains(t, err, `unknown field "annotation"`)
	})

	t.Run("a conflict says it already exists", func(t *testing.T) {
		m := &mockBranchClient{t: t, createFn: func(api.Branch) (*api.Branch, error) { return nil, conflictErr() }}
		_, _, err := executeCommandForTest(t, newBranchTestCmd(m), "branch", "create", "data/prod")
		assert.EqualError(t, err, `branch "data/prod" already exists`)
	})

	t.Run("needs the branch-id", func(t *testing.T) {
		_, _, err := executeCommandForTest(t, newBranchTestCmd(&mockBranchClient{t: t}), "branch", "create")
		assert.ErrorContains(t, err, "accepts 1 arg(s), received 0")
	})
}

func TestBranchGet(t *testing.T) {
	m := &mockBranchClient{t: t, readFn: func(id string) (*api.Branch, error) {
		assert.Equal(t, "data/apps/prod", id)
		return &api.Branch{Branch: "data/apps", Name: "prod", Annotations: map[string]string{"team": "platform"}}, nil
	}}

	t.Run("json", func(t *testing.T) {
		stdout, _, err := executeCommandForTest(t, newBranchTestCmd(m), "branch", "get", "data/apps/prod", "--output", "json")
		require.NoError(t, err)
		assert.JSONEq(t, `{"name": "prod", "branch": "data/apps", "annotations": {"team": "platform"}}`, stdout)
	})

	t.Run("default output describes the branch", func(t *testing.T) {
		stdout, _, err := executeCommandForTest(t, newBranchTestCmd(m), "branch", "get", "data/apps/prod")
		require.NoError(t, err)
		assert.Contains(t, stdout, "Name:")
		assert.Contains(t, stdout, "team")
		assert.Contains(t, stdout, "platform")
	})

	t.Run("not found shows through", func(t *testing.T) {
		notFound := conjurErr(http.StatusNotFound, "Branch 'data/nope' not found")
		m := &mockBranchClient{t: t, readFn: func(string) (*api.Branch, error) { return nil, notFound }}
		_, _, err := executeCommandForTest(t, newBranchTestCmd(m), "branch", "get", "data/nope")
		assert.Equal(t, notFound, err)
	})

	t.Run("an SDK refusal shows through", func(t *testing.T) {
		refusal := errors.New("Branch API is not supported in Idira Secrets Manager versions older than 1.29.0")
		m := &mockBranchClient{t: t, readFn: func(string) (*api.Branch, error) { return nil, refusal }}
		_, _, err := executeCommandForTest(t, newBranchTestCmd(m), "branch", "get", "data/prod")
		assert.Equal(t, refusal, err)
	})
}

func TestBranchList(t *testing.T) {
	t.Run("paginates", func(t *testing.T) {
		var filters []api.BranchFilter
		m := &mockBranchClient{t: t, listFn: func(f *api.BranchFilter) (api.BranchesResponse, error) {
			filters = append(filters, *f)
			var page []api.Branch
			for i := 0; i < f.Limit; i++ {
				page = append(page, api.Branch{Branch: "data", Name: fmt.Sprint(f.Offset + i)})
			}
			return api.BranchesResponse{Branches: page, Count: 100}, nil
		}}
		stdout, _, err := executeCommandForTest(t, newBranchTestCmd(m), "branch", "list", "--limit", "3", "--offset", "1",
			"--page-size", "2", "--inspect", "--output", "json")
		require.NoError(t, err)
		assert.Equal(t, []api.BranchFilter{{Offset: 1, Limit: 2}, {Offset: 3, Limit: 1}}, filters)

		var out []api.Branch
		require.NoError(t, json.Unmarshal([]byte(stdout), &out))
		require.Len(t, out, 3)
		assert.Equal(t, []string{"1", "2", "3"}, []string{out[0].Name, out[1].Name, out[2].Name})
	})

	t.Run("fetches every page without a limit", func(t *testing.T) {
		const total = 1234
		m := &mockBranchClient{t: t, listFn: func(f *api.BranchFilter) (api.BranchesResponse, error) {
			var page []api.Branch
			for i := f.Offset; i < total && i < f.Offset+f.Limit; i++ {
				page = append(page, api.Branch{Branch: "data", Name: fmt.Sprint(i)})
			}
			return api.BranchesResponse{Branches: page, Count: total}, nil
		}}
		stdout, stderr, err := executeCommandForTest(t, newBranchTestCmd(m), "branch", "list", "--page-size", "500", "--output", "json")
		require.NoError(t, err)
		assert.NotContains(t, stderr, "truncated")

		var out []string
		require.NoError(t, json.Unmarshal([]byte(stdout), &out))
		assert.Len(t, out, total)
	})

	twoBranches := func(t *testing.T) *mockBranchClient {
		return &mockBranchClient{t: t, listFn: func(f *api.BranchFilter) (api.BranchesResponse, error) {
			if f.Offset > 0 {
				return api.BranchesResponse{Count: 2}, nil
			}
			return api.BranchesResponse{Branches: []api.Branch{
				{Branch: "data", Name: "a", Annotations: map[string]string{"team": "platform"}},
				{Branch: "data/a", Name: "b"},
			}, Count: 2}, nil
		}}
	}

	t.Run("default output has the full branch-id per line", func(t *testing.T) {
		stdout, _, err := executeCommandForTest(t, newBranchTestCmd(twoBranches(t)), "branch", "list")
		require.NoError(t, err)
		assert.Equal(t, "data/a\ndata/a/b\n", stdout)
	})

	t.Run("the root branch is listed as data", func(t *testing.T) {
		m := &mockBranchClient{t: t, listFn: func(*api.BranchFilter) (api.BranchesResponse, error) {
			return api.BranchesResponse{Branches: []api.Branch{{Name: "data"}, {Branch: "data", Name: "a"}}, Count: 2}, nil
		}}
		stdout, _, err := executeCommandForTest(t, newBranchTestCmd(m), "branch", "list")
		require.NoError(t, err)
		assert.Equal(t, "data\ndata/a\n", stdout)
	})

	t.Run("json lists the branch-ids", func(t *testing.T) {
		stdout, _, err := executeCommandForTest(t, newBranchTestCmd(twoBranches(t)), "branch", "list", "--output", "json")
		require.NoError(t, err)
		assert.JSONEq(t, `["data/a", "data/a/b"]`, stdout)
	})

	t.Run("--inspect lists every field", func(t *testing.T) {
		stdout, _, err := executeCommandForTest(t, newBranchTestCmd(twoBranches(t)), "branch", "list", "--inspect", "--output", "json")
		require.NoError(t, err)
		assert.JSONEq(t, `[
			{"branch": "data", "name": "a", "annotations": {"team": "platform"}},
			{"branch": "data/a", "name": "b"}
		]`, stdout)
	})

	t.Run("an error shows through", func(t *testing.T) {
		forbidden := conjurErr(http.StatusForbidden, "Forbidden")
		m := &mockBranchClient{t: t, listFn: func(*api.BranchFilter) (api.BranchesResponse, error) { return api.BranchesResponse{}, forbidden }}
		_, _, err := executeCommandForTest(t, newBranchTestCmd(m), "branch", "list")
		assert.Equal(t, forbidden, err)
	})
}

func TestBranchUpdate(t *testing.T) {
	t.Run("sends the body for the full id", func(t *testing.T) {
		var got api.Branch
		m := &mockBranchClient{t: t, updateFn: func(b api.Branch) (*api.Branch, error) { got = b; return &b, nil }}
		stdout, _, err := executeCommandForTest(t, newBranchTestCmd(m), "branch", "update", "data/apps/prod",
			"--file", writeTestFile(t, `{"annotations": {"a": "b"}}`), "--output", "json")
		require.NoError(t, err)
		assert.Equal(t, api.Branch{Name: "data/apps/prod", Annotations: map[string]string{"a": "b"}}, got)
		assert.JSONEq(t, `{"name": "data/apps/prod", "branch": "", "annotations": {"a": "b"}}`, stdout)
	})

	t.Run("an owner alone is enough", func(t *testing.T) {
		var got api.Branch
		m := &mockBranchClient{t: t, updateFn: func(b api.Branch) (*api.Branch, error) { got = b; return &b, nil }}
		_, _, err := executeCommandForTest(t, newBranchTestCmd(m), "branch", "update", "data/prod",
			"--file", writeTestFile(t, `{"owner": {"kind": "user", "id": "alice"}}`))
		require.NoError(t, err)
		assert.Equal(t, &api.Owner{Kind: "user", Id: "alice"}, got.Owner)
	})

	t.Run("the server's refusal shows through", func(t *testing.T) {
		refusal := conjurErr(http.StatusUnprocessableEntity, "Unexpected fields: owner")
		m := &mockBranchClient{t: t, updateFn: func(api.Branch) (*api.Branch, error) { return nil, refusal }}
		_, _, err := executeCommandForTest(t, newBranchTestCmd(m), "branch", "update", "data/prod",
			"--file", writeTestFile(t, `{"owner": {"kind": "user", "id": "alice"}}`))
		assert.Equal(t, refusal, err)
	})

	for name, body := range map[string]string{
		"without --file":           "",
		"with an empty body":       `{}`,
		"with an empty annotation": `{"annotations": {}}`,
	} {
		t.Run("refuses an update "+name, func(t *testing.T) {
			args := []string{"branch", "update", "data/prod"}
			if body != "" {
				args = append(args, "--file", writeTestFile(t, body))
			}
			_, _, err := executeCommandForTest(t, newBranchTestCmd(&mockBranchClient{t: t}), args...)
			assert.ErrorContains(t, err, "nothing to update")
		})
	}
}

func TestBranchDelete(t *testing.T) {
	t.Run("refuses without --force when no terminal is available", func(t *testing.T) {
		asked := stubConfirm(t, false, true)
		_, _, err := executeCommandForTest(t, newBranchTestCmd(&mockBranchClient{t: t}), "branch", "delete", "data/prod")
		assert.ErrorContains(t, err, "--force")
		assert.Empty(t, *asked)
	})

	t.Run("--force deletes without asking", func(t *testing.T) {
		asked := stubConfirm(t, true, false)
		var deleted string
		m := &mockBranchClient{t: t, deleteFn: func(id string) error { deleted = id; return nil }}
		stdout, _, err := executeCommandForTest(t, newBranchTestCmd(m), "branch", "delete", "data/prod", "--force", "--output", "json")
		require.NoError(t, err)
		assert.Equal(t, "data/prod", deleted)
		assert.Empty(t, *asked)
		assert.JSONEq(t, `{"branch": "data/prod", "status": "deleted"}`, stdout)
	})

	t.Run("default output", func(t *testing.T) {
		stubConfirm(t, false, false)
		m := &mockBranchClient{t: t, deleteFn: func(string) error { return nil }}
		stdout, _, err := executeCommandForTest(t, newBranchTestCmd(m), "branch", "delete", "data/prod", "--force")
		require.NoError(t, err)
		assert.Contains(t, stdout, "data/prod")
		assert.Contains(t, stdout, "deleted")
	})

	t.Run("asks in a terminal and says everything in it goes", func(t *testing.T) {
		asked := stubConfirm(t, true, true)
		m := &mockBranchClient{t: t, deleteFn: func(string) error { return nil }}
		_, _, err := executeCommandForTest(t, newBranchTestCmd(m), "branch", "delete", "data/prod")
		require.NoError(t, err)
		require.Len(t, *asked, 1)
		assert.Contains(t, (*asked)[0], "branch 'data/prod' and everything in it")
	})

	t.Run("declining deletes nothing", func(t *testing.T) {
		stubConfirm(t, true, false)
		_, _, err := executeCommandForTest(t, newBranchTestCmd(&mockBranchClient{t: t}), "branch", "delete", "data/prod")
		assert.ErrorContains(t, err, "cancelled")
	})

	t.Run("the server's refusal shows through", func(t *testing.T) {
		stubConfirm(t, false, false)
		refusal := conjurErr(http.StatusForbidden, "Insufficient update permissions to delete resources under branch 'data/prod'")
		m := &mockBranchClient{t: t, deleteFn: func(string) error { return refusal }}
		_, _, err := executeCommandForTest(t, newBranchTestCmd(m), "branch", "delete", "data/prod", "--force")
		assert.Equal(t, refusal, err)
	})
}

func TestBranchFileFlag_UsageHintsAtSchemaHelp(t *testing.T) {
	for _, verb := range []string{"create", "update"} {
		sub, _, err := newBranchTestCmd(&mockBranchClient{t: t}).Find([]string{verb})
		require.NoError(t, err)
		assert.Contains(t, sub.Flags().Lookup("file").Usage, "--file <path> --help", verb)
	}
}

func TestBranch_RejectsIDFlag(t *testing.T) {
	_, _, err := executeCommandForTest(t, newBranchTestCmd(&mockBranchClient{t: t}), "branch", "get", "-i", "data/prod")
	assert.ErrorContains(t, err, "unknown shorthand flag: 'i'")
}

var allBranchCommands = [][]string{
	{"create", "data/apps/prod"},
	{"get", "data/apps/prod"},
	{"list"},
	{"update", "data/apps/prod"},
	{"delete", "data/apps/prod"},
}

func TestBranchSelfHostedGate(t *testing.T) {
	errClientBuilt := errors.New("client built")
	run := func(t *testing.T, serverVersion string, args ...string) error {
		withBranchPlatform(t, api.Config{Environment: api.EnvironmentSH, ServerVersion: serverVersion})
		cmd := newBranchCommand(func(*cobra.Command) (branchClient, error) { return nil, errClientBuilt })
		_, _, err := executeCommandForTest(t, cmd, append([]string{"branch"}, args...)...)
		return err
	}

	for _, args := range allBranchCommands {
		t.Run(args[0], func(t *testing.T) {
			assert.ErrorIs(t, run(t, "1.28.0", args...), errBranchSelfHostedTooOld)
		})
	}

	t.Run("fires before required-input validation", func(t *testing.T) {
		assert.ErrorIs(t, run(t, "1.28.0", "create"), errBranchSelfHostedTooOld)
		assert.ErrorIs(t, run(t, "1.28.0", "update", "data/apps/prod"), errBranchSelfHostedTooOld)
	})

	t.Run("names the version needed in the message", func(t *testing.T) {
		assert.ErrorContains(t, run(t, "1.28.0", "get", "data/apps/prod"), "older than "+contract.V2MinVersion)
	})

	t.Run("lets a new enough Self-Hosted through", func(t *testing.T) {
		assert.ErrorIs(t, run(t, contract.V2MinVersion, "get", "data/apps/prod"), errClientBuilt)
	})

	t.Run("lets Self-Hosted through when its version isn't cached", func(t *testing.T) {
		assert.ErrorIs(t, run(t, "", "get", "data/apps/prod"), errClientBuilt)
	})
}

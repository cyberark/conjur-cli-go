package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	api "github.com/cyberark/conjur-api-go/conjurapi"
	"github.com/cyberark/conjur-api-go/conjurapi/contract"
	"github.com/cyberark/conjur-api-go/conjurapi/response"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mockGroupClient records the calls it gets. Unset functions fail the test.
type mockGroupClient struct {
	t                *testing.T
	createFn         func(api.Group) (*api.Group, error)
	readFn           func(string) (*api.Group, error)
	listFn           func(*api.GroupFilter) (api.GroupsResponse, error)
	updateFn         func(api.Group) (*api.Group, error)
	deleteFn         func(string) error
	deleteAnnotation func(id, key string) error
	listMembersFn    func(string, *api.GroupFilter) (api.GroupMembersResponse, error)
	addMemberFn      func(string, api.GroupMember) (*api.GroupMember, error)
	removeMemberFn   func(string, api.GroupMember) ([]byte, error)
}

func (m *mockGroupClient) unexpected(call string) {
	m.t.Helper()
	m.t.Fatalf("unexpected %s call", call)
}

func (m *mockGroupClient) CreateGroup(g api.Group) (*api.Group, error) {
	if m.createFn == nil {
		m.unexpected("CreateGroup")
	}
	return m.createFn(g)
}
func (m *mockGroupClient) ReadGroup(id string) (*api.Group, error) {
	if m.readFn == nil {
		m.unexpected("ReadGroup")
	}
	return m.readFn(id)
}
func (m *mockGroupClient) ReadGroups(f *api.GroupFilter) (api.GroupsResponse, error) {
	if m.listFn == nil {
		m.unexpected("ReadGroups")
	}
	return m.listFn(f)
}
func (m *mockGroupClient) UpdateGroup(g api.Group) (*api.Group, error) {
	if m.updateFn == nil {
		m.unexpected("UpdateGroup")
	}
	return m.updateFn(g)
}
func (m *mockGroupClient) DeleteGroup(id string) error {
	if m.deleteFn == nil {
		m.unexpected("DeleteGroup")
	}
	return m.deleteFn(id)
}
func (m *mockGroupClient) DeleteGroupAnnotation(id, key string) error {
	if m.deleteAnnotation == nil {
		m.unexpected("DeleteGroupAnnotation")
	}
	return m.deleteAnnotation(id, key)
}
func (m *mockGroupClient) ListGroupMembers(id string, f *api.GroupFilter) (api.GroupMembersResponse, error) {
	if m.listMembersFn == nil {
		m.unexpected("ListGroupMembers")
	}
	return m.listMembersFn(id, f)
}
func (m *mockGroupClient) AddGroupMember(id string, member api.GroupMember) (*api.GroupMember, error) {
	if m.addMemberFn == nil {
		m.unexpected("AddGroupMember")
	}
	return m.addMemberFn(id, member)
}
func (m *mockGroupClient) RemoveGroupMember(id string, member api.GroupMember) ([]byte, error) {
	if m.removeMemberFn == nil {
		m.unexpected("RemoveGroupMember")
	}
	return m.removeMemberFn(id, member)
}

// newGroupTestCmd returns the group command backed by m, on a SaaS profile.
func newGroupTestCmd(m *mockGroupClient) *cobra.Command {
	withGroupPlatform(m.t, api.Config{Environment: api.EnvironmentSaaS})
	return newGroupCommand(func(*cobra.Command) (groupClient, error) { return m, nil })
}

// withGroupPlatform points the platform gate at config for the duration of
// the test.
func withGroupPlatform(t *testing.T, config api.Config) {
	t.Helper()
	orig := groupConfig
	t.Cleanup(func() { groupConfig = orig })
	config.ApplianceURL = "https://conjur.example.com"
	config.Account = "conjur"
	groupConfig = func() (api.Config, error) { return config, nil }
}

func conflictErr() error {
	return &response.ConjurError{Code: http.StatusConflict, Message: "conflict"}
}

func writeTestFile(t *testing.T, contents string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "body.json")
	require.NoError(t, os.WriteFile(p, []byte(contents), 0600))
	return p
}

func TestGroupCreate(t *testing.T) {
	t.Run("splits the id into branch and name and sends the annotations", func(t *testing.T) {
		var got api.Group
		m := &mockGroupClient{t: t, createFn: func(g api.Group) (*api.Group, error) {
			got = g
			return &api.Group{Branch: g.Branch, Name: g.Name, Annotations: g.Annotations}, nil
		}}
		stdout, _, err := executeCommandForTest(t, newGroupTestCmd(m), "group", "create", "data/team/devs",
			"--file", writeTestFile(t, `{"annotations": {"a": "b"}}`), "--output", "json")
		require.NoError(t, err)
		assert.Equal(t, api.Group{Branch: "data/team", Name: "devs", Annotations: map[string]string{"a": "b"}}, got)

		var out api.Group
		require.NoError(t, json.Unmarshal([]byte(stdout), &out))
		assert.Equal(t, "devs", out.Name)
	})

	t.Run("without --file sends no annotations", func(t *testing.T) {
		var got api.Group
		m := &mockGroupClient{t: t, createFn: func(g api.Group) (*api.Group, error) { got = g; return &g, nil }}
		_, _, err := executeCommandForTest(t, newGroupTestCmd(m), "group", "create", "data/devs")
		require.NoError(t, err)
		assert.Equal(t, api.Group{Branch: "data", Name: "devs"}, got)
	})

	t.Run("reads --file - from stdin", func(t *testing.T) {
		var got api.Group
		m := &mockGroupClient{t: t, createFn: func(g api.Group) (*api.Group, error) { got = g; return &g, nil }}
		cmd := withStdin(newGroupTestCmd(m), `{"annotations": {"from": "stdin"}}`)
		_, _, err := executeCommandForTest(t, cmd, "group", "create", "data/devs", "--file", "-")
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"from": "stdin"}, got.Annotations)
	})

	for _, id := range []string{"devs", "/devs", "data/"} {
		t.Run("rejects "+id, func(t *testing.T) {
			_, _, err := executeCommandForTest(t, newGroupTestCmd(&mockGroupClient{t: t}), "group", "create", id)
			assert.ErrorContains(t, err, "must be <branch>/<name>")
		})
	}

	t.Run("rejects fields other than annotations", func(t *testing.T) {
		_, _, err := executeCommandForTest(t, newGroupTestCmd(&mockGroupClient{t: t}), "group", "create", "data/devs",
			"--file", writeTestFile(t, `{"owner": "user:admin"}`))
		assert.ErrorContains(t, err, `unknown field "owner"`)
	})

	t.Run("a conflict says it already exists", func(t *testing.T) {
		m := &mockGroupClient{t: t, createFn: func(api.Group) (*api.Group, error) { return nil, conflictErr() }}
		_, _, err := executeCommandForTest(t, newGroupTestCmd(m), "group", "create", "data/devs")
		assert.EqualError(t, err, `group "data/devs" already exists`)
	})

	t.Run("needs the group-id", func(t *testing.T) {
		_, _, err := executeCommandForTest(t, newGroupTestCmd(&mockGroupClient{t: t}), "group", "create")
		assert.ErrorContains(t, err, "accepts 1 arg(s), received 0")
	})
}

func TestGroupGet(t *testing.T) {
	m := &mockGroupClient{t: t, readFn: func(id string) (*api.Group, error) {
		assert.Equal(t, "data/team/devs", id)
		return &api.Group{Branch: "data/team", Name: "devs"}, nil
	}}
	stdout, _, err := executeCommandForTest(t, newGroupTestCmd(m), "group", "get", "data/team/devs", "--output", "json")
	require.NoError(t, err)
	assert.JSONEq(t, `{"name": "devs", "branch": "data/team"}`, stdout)
}

func TestGroupGet_SDKRefusalShowsThrough(t *testing.T) {
	refusal := errors.New("Group API is not supported in Idira Secrets Manager versions older than 1.29.0")
	m := &mockGroupClient{t: t, readFn: func(string) (*api.Group, error) { return nil, refusal }}
	_, _, err := executeCommandForTest(t, newGroupTestCmd(m), "group", "get", "data/devs")
	assert.Equal(t, refusal, err)
}

func TestGroupList_Paginates(t *testing.T) {
	var filters []api.GroupFilter
	m := &mockGroupClient{t: t, listFn: func(f *api.GroupFilter) (api.GroupsResponse, error) {
		filters = append(filters, *f)
		var page []api.Group
		for i := 0; i < f.Limit; i++ {
			page = append(page, api.Group{Branch: "data", Name: fmt.Sprint(f.Offset + i)})
		}
		return api.GroupsResponse{Groups: page}, nil
	}}
	stdout, _, err := executeCommandForTest(t, newGroupTestCmd(m), "group", "list", "--limit", "3", "--offset", "1",
		"--page-size", "2", "--inspect", "--output", "json")
	require.NoError(t, err)
	assert.Equal(t, []api.GroupFilter{{Offset: 1, Limit: 2}, {Offset: 3, Limit: 1}}, filters)

	var out []api.Group
	require.NoError(t, json.Unmarshal([]byte(stdout), &out))
	require.Len(t, out, 3)
	assert.Equal(t, []string{"1", "2", "3"}, []string{out[0].Name, out[1].Name, out[2].Name})
}

func TestGroupList_Output(t *testing.T) {
	twoGroups := func(t *testing.T) *mockGroupClient {
		return &mockGroupClient{t: t, listFn: func(f *api.GroupFilter) (api.GroupsResponse, error) {
			if f.Offset > 0 {
				return api.GroupsResponse{}, nil
			}
			return api.GroupsResponse{Groups: []api.Group{
				{Branch: "data/team", Name: "devs", Annotations: map[string]string{"team": "platform"}},
				{Branch: "data", Name: "ops"},
			}}, nil
		}}
	}

	t.Run("default output has the full group-id per line", func(t *testing.T) {
		stdout, _, err := executeCommandForTest(t, newGroupTestCmd(twoGroups(t)), "group", "list")
		require.NoError(t, err)
		assert.Equal(t, "data/team/devs\ndata/ops\n", stdout)
	})

	t.Run("groups at the root are listed by name alone", func(t *testing.T) {
		mock := &mockGroupClient{t: t, listFn: func(f *api.GroupFilter) (api.GroupsResponse, error) {
			if f.Offset > 0 {
				return api.GroupsResponse{}, nil
			}
			return api.GroupsResponse{Groups: []api.Group{
				{Name: "Conjur_Cloud_Admins"},
				{Name: "data/Authn_Admins"},
			}}, nil
		}}
		stdout, _, err := executeCommandForTest(t, newGroupTestCmd(mock), "group", "list")
		require.NoError(t, err)
		assert.Equal(t, "Conjur_Cloud_Admins\ndata/Authn_Admins\n", stdout)
	})

	t.Run("json lists the group-ids", func(t *testing.T) {
		stdout, _, err := executeCommandForTest(t, newGroupTestCmd(twoGroups(t)), "group", "list", "--output", "json")
		require.NoError(t, err)
		assert.JSONEq(t, `["data/team/devs", "data/ops"]`, stdout)
	})

	t.Run("--inspect prints every field as a plain table", func(t *testing.T) {
		stdout, _, err := executeCommandForTest(t, newGroupTestCmd(twoGroups(t)), "group", "list", "--inspect")
		require.NoError(t, err)
		assert.Equal(t, "Name  Branch\ndevs  data/team\n  Annotations\tTeam: platform\n\nops   data\n", stdout)
	})

	t.Run("--inspect lists every field", func(t *testing.T) {
		stdout, _, err := executeCommandForTest(t, newGroupTestCmd(twoGroups(t)), "group", "list", "--inspect", "--output", "json")
		require.NoError(t, err)
		assert.JSONEq(t, `[
			{"branch": "data/team", "name": "devs", "annotations": {"team": "platform"}},
			{"branch": "data", "name": "ops"}
		]`, stdout)
	})
}

func TestGroupUpdate(t *testing.T) {
	t.Run("sends the annotations for the full id", func(t *testing.T) {
		var got api.Group
		m := &mockGroupClient{t: t, updateFn: func(g api.Group) (*api.Group, error) { got = g; return &g, nil }}
		_, _, err := executeCommandForTest(t, newGroupTestCmd(m), "group", "update", "data/team/devs",
			"--file", writeTestFile(t, `{"annotations": {"a": "b"}}`))
		require.NoError(t, err)
		assert.Equal(t, api.Group{Name: "data/team/devs", Annotations: map[string]string{"a": "b"}}, got)
	})

	for name, args := range map[string][]string{
		"without --file":           {},
		"with no annotations":      {"--file", "EMPTY"},
		"with an empty annotation": {"--file", "EMPTYMAP"},
	} {
		t.Run("refuses an update "+name, func(t *testing.T) {
			for i, a := range args {
				switch a {
				case "EMPTY":
					args[i] = writeTestFile(t, `{}`)
				case "EMPTYMAP":
					args[i] = writeTestFile(t, `{"annotations": {}}`)
				}
			}
			_, _, err := executeCommandForTest(t, newGroupTestCmd(&mockGroupClient{t: t}),
				append([]string{"group", "update", "data/devs"}, args...)...)
			assert.ErrorContains(t, err, "nothing to update")
		})
	}
}

func TestGroupDelete(t *testing.T) {
	t.Run("refuses without --force when no terminal is available", func(t *testing.T) {
		asked := stubConfirm(t, false, true)
		_, _, err := executeCommandForTest(t, newGroupTestCmd(&mockGroupClient{t: t}), "group", "delete", "data/devs")
		assert.ErrorContains(t, err, "--force")
		assert.Empty(t, *asked)
	})

	t.Run("--force deletes without asking", func(t *testing.T) {
		asked := stubConfirm(t, true, false)
		var deleted string
		m := &mockGroupClient{t: t, deleteFn: func(id string) error { deleted = id; return nil }}
		stdout, _, err := executeCommandForTest(t, newGroupTestCmd(m), "group", "delete", "data/devs", "--force", "--output", "json")
		require.NoError(t, err)
		assert.Equal(t, "data/devs", deleted)
		assert.Empty(t, *asked)
		assert.JSONEq(t, `{"group": "data/devs", "status": "deleted"}`, stdout)
	})

	t.Run("asks in a terminal", func(t *testing.T) {
		asked := stubConfirm(t, true, true)
		m := &mockGroupClient{t: t, deleteFn: func(string) error { return nil }}
		_, _, err := executeCommandForTest(t, newGroupTestCmd(m), "group", "delete", "data/devs")
		require.NoError(t, err)
		require.Len(t, *asked, 1)
		assert.Contains(t, (*asked)[0], "group 'data/devs'")
	})

	t.Run("declining deletes nothing", func(t *testing.T) {
		stubConfirm(t, true, false)
		_, _, err := executeCommandForTest(t, newGroupTestCmd(&mockGroupClient{t: t}), "group", "delete", "data/devs")
		assert.ErrorContains(t, err, "cancelled")
	})
}

func TestGroupAnnotationDelete(t *testing.T) {
	var gotID, gotKey string
	m := &mockGroupClient{t: t, deleteAnnotation: func(id, key string) error { gotID, gotKey = id, key; return nil }}
	stdout, _, err := executeCommandForTest(t, newGroupTestCmd(m), "group", "annotation", "delete", "data/devs", "owner-team", "--output", "json")
	require.NoError(t, err)
	assert.Equal(t, "data/devs", gotID)
	assert.Equal(t, "owner-team", gotKey)
	assert.JSONEq(t, `{"group": "data/devs", "annotation": "owner-team", "status": "deleted"}`, stdout)
}

func TestGroupMembersList(t *testing.T) {
	m := &mockGroupClient{t: t, listMembersFn: func(id string, f *api.GroupFilter) (api.GroupMembersResponse, error) {
		assert.Equal(t, "data/devs", id)
		if f.Offset > 0 {
			return api.GroupMembersResponse{}, nil
		}
		return api.GroupMembersResponse{Members: []api.GroupMember{{ID: "data/app", Kind: "workload"}}}, nil
	}}
	stdout, _, err := executeCommandForTest(t, newGroupTestCmd(m), "group", "members", "list", "data/devs", "--output", "json")
	require.NoError(t, err)
	assert.JSONEq(t, `[{"id": "data/app", "kind": "workload"}]`, stdout)

	stdout, _, err = executeCommandForTest(t, newGroupTestCmd(m), "group", "members", "list", "data/devs")
	require.NoError(t, err)
	assert.Equal(t, "ID        Kind\ndata/app  workload\n", stdout, "a plain table by default")
}

func TestGroupMembersAdd(t *testing.T) {
	for arg, want := range map[string]api.GroupMember{
		"host:data/apps/myapp":   {Kind: "host", ID: "data/apps/myapp"},
		"workload:data/apps/app": {Kind: "host", ID: "data/apps/app"},
		"user:alice@data":        {Kind: "user", ID: "alice@data"},
		"group:data/team/leads":  {Kind: "group", ID: "data/team/leads"},
		// Any other kind is left to the SDK and the server to reject.
		"layer:data/apps":       {Kind: "layer", ID: "data/apps"},
		"conjur:host:data/apps": {Kind: "conjur", ID: "host:data/apps"},
	} {
		t.Run(arg, func(t *testing.T) {
			var got api.GroupMember
			m := &mockGroupClient{t: t, addMemberFn: func(id string, member api.GroupMember) (*api.GroupMember, error) {
				assert.Equal(t, "data/devs", id)
				got = member
				return &member, nil
			}}
			_, _, err := executeCommandForTest(t, newGroupTestCmd(m), "group", "members", "add", "data/devs", arg)
			require.NoError(t, err)
			assert.Equal(t, want, got)
		})
	}

	for arg, wantErr := range map[string]string{
		"data/apps/myapp":  `invalid member "data/apps/myapp": must be <kind>:<id>`,
		"host:":            `invalid member "host:": must be <kind>:<id>`,
		":data/apps/myapp": `invalid member ":data/apps/myapp": must be <kind>:<id>`,
	} {
		t.Run("rejects "+arg, func(t *testing.T) {
			_, _, err := executeCommandForTest(t, newGroupTestCmd(&mockGroupClient{t: t}), "group", "members", "add", "data/devs", arg)
			assert.ErrorContains(t, err, wantErr)
		})
	}

	t.Run("a conflict says it's already a member", func(t *testing.T) {
		m := &mockGroupClient{t: t, addMemberFn: func(string, api.GroupMember) (*api.GroupMember, error) { return nil, conflictErr() }}
		_, _, err := executeCommandForTest(t, newGroupTestCmd(m), "group", "members", "add", "data/devs", "host:data/app")
		assert.EqualError(t, err, `group "data/devs" already has host:data/app as a member`)
	})

	t.Run("output shows the member as typed", func(t *testing.T) {
		m := &mockGroupClient{t: t, addMemberFn: func(_ string, member api.GroupMember) (*api.GroupMember, error) { return &member, nil }}
		for _, arg := range []string{"host:data/app", "workload:data/app"} {
			stdout, _, err := executeCommandForTest(t, newGroupTestCmd(m), "group", "members", "add", "data/devs", arg, "--output", "json")
			require.NoError(t, err)
			assert.JSONEq(t, `{"group": "data/devs", "member": "`+arg+`", "status": "added"}`, stdout)
		}
	})

	t.Run("needs both arguments", func(t *testing.T) {
		_, _, err := executeCommandForTest(t, newGroupTestCmd(&mockGroupClient{t: t}), "group", "members", "add", "data/devs")
		assert.ErrorContains(t, err, "accepts 2 arg(s), received 1")
	})
}

func TestGroupMembersRemove(t *testing.T) {
	var got api.GroupMember
	m := &mockGroupClient{t: t, removeMemberFn: func(id string, member api.GroupMember) ([]byte, error) {
		assert.Equal(t, "data/devs", id)
		got = member
		return nil, nil
	}}
	stdout, _, err := executeCommandForTest(t, newGroupTestCmd(m), "group", "members", "remove", "data/devs", "workload:data/app", "--output", "json")
	require.NoError(t, err)
	assert.Equal(t, api.GroupMember{Kind: "host", ID: "data/app"}, got)
	assert.JSONEq(t, `{"group": "data/devs", "member": "workload:data/app", "status": "removed"}`, stdout)
}

func TestGroup_RejectsIDFlag(t *testing.T) {
	_, _, err := executeCommandForTest(t, newGroupTestCmd(&mockGroupClient{t: t}), "group", "get", "-i", "data/devs")
	assert.ErrorContains(t, err, "unknown shorthand flag: 'i'")
}

var allGroupCommands = [][]string{
	{"create", "data/team/devs"},
	{"get", "data/team/devs"},
	{"list"},
	{"update", "data/team/devs"},
	{"delete", "data/team/devs"},
	{"members", "list", "data/team/devs"},
	{"members", "add", "data/team/devs", "user:alice"},
	{"members", "remove", "data/team/devs", "user:alice"},
	{"annotation", "delete", "data/team/devs", "team"},
}

// groupVerb names the command args invoke, e.g. "members add".
func groupVerb(args []string) string {
	if args[0] == "members" || args[0] == "annotation" {
		return args[0] + " " + args[1]
	}
	return args[0]
}

func TestGroupSelfHostedGate(t *testing.T) {
	errClientBuilt := errors.New("client built")
	run := func(t *testing.T, serverVersion string, args ...string) error {
		withGroupPlatform(t, api.Config{Environment: api.EnvironmentSH, ServerVersion: serverVersion})
		cmd := newGroupCommand(func(*cobra.Command) (groupClient, error) { return nil, errClientBuilt })
		_, _, err := executeCommandForTest(t, cmd, append([]string{"group"}, args...)...)
		return err
	}

	for _, args := range allGroupCommands {
		t.Run(groupVerb(args), func(t *testing.T) {
			assert.ErrorIs(t, run(t, "1.28.0", args...), errGroupSelfHostedTooOld)
		})
	}

	t.Run("fires before required-input validation", func(t *testing.T) {
		assert.ErrorIs(t, run(t, "1.28.0", "create"), errGroupSelfHostedTooOld)
		assert.ErrorIs(t, run(t, "1.28.0", "members", "add"), errGroupSelfHostedTooOld)
	})

	t.Run("names the version needed in the message", func(t *testing.T) {
		assert.ErrorContains(t, run(t, "1.28.0", "get", "data/team/devs"), "older than "+contract.V2MinVersion)
	})

	t.Run("lets a new enough Self-Hosted through", func(t *testing.T) {
		assert.ErrorIs(t, run(t, contract.V2MinVersion, "get", "data/team/devs"), errClientBuilt)
	})

	t.Run("lets Self-Hosted through when its version isn't cached", func(t *testing.T) {
		assert.ErrorIs(t, run(t, "", "get", "data/team/devs"), errClientBuilt)
	})
}

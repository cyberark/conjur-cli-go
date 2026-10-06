package cmd

import (
	"context"
	"iter"
	"testing"

	"github.com/cyberark/conjur-api-go/conjurapi/swa"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
)

type mockNodeGroups struct {
	getFn    func(ctx context.Context, trustDomain, serverGroup, name string) (*swa.NodeGroup, error)
	listFn   func(ctx context.Context, trustDomain, serverGroup string, opts *swa.ListOptions) (*swa.NodeGroupList, error)
	createFn func(ctx context.Context, trustDomain, serverGroup string, req swa.NodeGroupCreateRequest) (*swa.NodeGroup, error)
	updateFn func(ctx context.Context, trustDomain, serverGroup, name string, req swa.NodeGroupUpdateRequest) (*swa.NodeGroup, error)
	deleteFn func(ctx context.Context, trustDomain, serverGroup, name string) error
	applyFn  func(ctx context.Context, trustDomain, serverGroup string, req swa.NodeGroupCreateRequest) (*swa.NodeGroup, swa.ApplyAction, error)
}

func (m *mockNodeGroups) Get(ctx context.Context, trustDomain, serverGroup, name string) (*swa.NodeGroup, error) {
	return m.getFn(ctx, trustDomain, serverGroup, name)
}
func (m *mockNodeGroups) List(ctx context.Context, trustDomain, serverGroup string, opts *swa.ListOptions) (*swa.NodeGroupList, error) {
	return m.listFn(ctx, trustDomain, serverGroup, opts)
}
func (m *mockNodeGroups) All(ctx context.Context, trustDomain, serverGroup string, opts *swa.ListOptions) iter.Seq2[swa.NodeGroup, error] {
	return func(yield func(swa.NodeGroup, error) bool) {}
}
func (m *mockNodeGroups) Create(ctx context.Context, trustDomain, serverGroup string, req swa.NodeGroupCreateRequest) (*swa.NodeGroup, error) {
	return m.createFn(ctx, trustDomain, serverGroup, req)
}
func (m *mockNodeGroups) Update(ctx context.Context, trustDomain, serverGroup, name string, req swa.NodeGroupUpdateRequest) (*swa.NodeGroup, error) {
	return m.updateFn(ctx, trustDomain, serverGroup, name, req)
}
func (m *mockNodeGroups) Delete(ctx context.Context, trustDomain, serverGroup, name string) error {
	return m.deleteFn(ctx, trustDomain, serverGroup, name)
}
func (m *mockNodeGroups) Apply(ctx context.Context, trustDomain, serverGroup string, req swa.NodeGroupCreateRequest) (*swa.NodeGroup, swa.ApplyAction, error) {
	return m.applyFn(ctx, trustDomain, serverGroup, req)
}

func newNodeGroupTestCmd(mock *mockNodeGroups) *cobra.Command {
	return newSWANodeGroupCommand(func(cmd *cobra.Command) (swa.NodeGroupsAPI, error) {
		return mock, nil
	})
}

func TestSWANodeGroupCreate(t *testing.T) {
	mock := &mockNodeGroups{
		createFn: func(ctx context.Context, trustDomain, serverGroup string, req swa.NodeGroupCreateRequest) (*swa.NodeGroup, error) {
			assert.Equal(t, "prod.example.com", trustDomain)
			assert.Equal(t, "web-servers", serverGroup)
			assert.Equal(t, "app-pods", req.Name)
			assert.Equal(t, swa.WorkloadType("kubernetes"), req.WorkloadType)
			assert.Equal(t, "spiffe://{{ .trustdomain }}/custom", *req.WorkloadConfiguration.SpiffeIdTemplate)
			return &swa.NodeGroup{Name: req.Name}, nil
		},
	}
	cmd := newNodeGroupTestCmd(mock)

	_, stderr, err := executeCommandForTest(t, cmd, "node-group", "create",
		"prod.example.com", "web-servers", "app-pods",
		"--workload-type", "kubernetes", "--spiffe-id-template", "spiffe://{{ .trustdomain }}/custom")

	assert.NoError(t, err, stderr)
}

func TestSWANodeGroupCreate_WorkloadRegistrationPolicies(t *testing.T) {
	mock := &mockNodeGroups{
		createFn: func(ctx context.Context, trustDomain, serverGroup string, req swa.NodeGroupCreateRequest) (*swa.NodeGroup, error) {
			assert.Equal(t, []string{"policy-a", "policy-b"}, *req.WorkloadConfiguration.WorkloadRegistrationPolicies)
			return &swa.NodeGroup{Name: req.Name}, nil
		},
	}
	cmd := newNodeGroupTestCmd(mock)

	_, stderr, err := executeCommandForTest(t, cmd, "node-group", "create",
		"prod.example.com", "web-servers", "app-pods",
		"--workload-type", "kubernetes", "--workload-registration-policies", "policy-a,policy-b")

	assert.NoError(t, err, stderr)
}

func TestSWANodeGroupUpdate_WorkloadRegistrationPolicies(t *testing.T) {
	mock := &mockNodeGroups{
		updateFn: func(ctx context.Context, trustDomain, serverGroup, name string, req swa.NodeGroupUpdateRequest) (*swa.NodeGroup, error) {
			assert.Equal(t, []string{"policy-a"}, *req.WorkloadConfiguration.WorkloadRegistrationPolicies)
			return &swa.NodeGroup{Name: name}, nil
		},
	}
	cmd := newNodeGroupTestCmd(mock)

	_, stderr, err := executeCommandForTest(t, cmd, "node-group", "update",
		"prod.example.com", "web-servers", "app-pods",
		"--workload-registration-policies", "policy-a")

	assert.NoError(t, err, stderr)
}

func TestSWANodeGroupCreate_MissingWorkloadType(t *testing.T) {
	cmd := newNodeGroupTestCmd(&mockNodeGroups{})

	_, stderr, err := executeCommandForTest(t, cmd, "node-group", "create",
		"prod.example.com", "web-servers", "app-pods")

	assert.Error(t, err)
	assert.Contains(t, stderr, "required flag(s) \"workload-type\" not set")
}

func TestSWANodeGroupList(t *testing.T) {
	mock := &mockNodeGroups{
		listFn: func(ctx context.Context, trustDomain, serverGroup string, opts *swa.ListOptions) (*swa.NodeGroupList, error) {
			assert.Equal(t, "prod.example.com", trustDomain)
			assert.Equal(t, "web-servers", serverGroup)
			return &swa.NodeGroupList{NodeGroups: []swa.NodeGroup{{Name: "app-pods"}}}, nil
		},
	}
	cmd := newNodeGroupTestCmd(mock)

	stdout, stderr, err := executeCommandForTest(t, cmd, "node-group", "list",
		"prod.example.com", "web-servers")

	assert.NoError(t, err, stderr)
	assert.Equal(t, "app-pods\n", stdout)
}

func TestSWANodeGroupListPlain(t *testing.T) {
	mock := &mockNodeGroups{
		listFn: func(ctx context.Context, trustDomain, serverGroup string, opts *swa.ListOptions) (*swa.NodeGroupList, error) {
			assert.Equal(t, "prod.example.com", trustDomain)
			assert.Equal(t, "web-servers", serverGroup)
			return &swa.NodeGroupList{NodeGroups: []swa.NodeGroup{{Name: "app-pods"}}}, nil
		},
	}
	cmd := newNodeGroupTestCmd(mock)

	stdout, stderr, err := executeCommandForTest(t, cmd, "node-group", "list",
		"prod.example.com", "web-servers", "--output", "plain")

	assert.NoError(t, err, stderr)
	assert.Equal(t, "app-pods\n", stdout)
}

func TestSWANodeGroupListInspect(t *testing.T) {
	mock := &mockNodeGroups{
		listFn: func(ctx context.Context, trustDomain, serverGroup string, opts *swa.ListOptions) (*swa.NodeGroupList, error) {
			assert.Equal(t, "prod.example.com", trustDomain)
			assert.Equal(t, "web-servers", serverGroup)
			return &swa.NodeGroupList{NodeGroups: []swa.NodeGroup{{Name: "app-pods"}}}, nil
		},
	}
	cmd := newNodeGroupTestCmd(mock)

	stdout, stderr, err := executeCommandForTest(t, cmd, "node-group", "list",
		"prod.example.com", "web-servers", "--inspect")

	assert.NoError(t, err, stderr)
	assert.Equal(t, "Name      Created At          Updated At          Workload Type\napp-pods  0001-01-            0001-01-            \n          01T00:00:00Z        01T00:00:00Z        \n  Workload Configuration\n", stdout)
}

func TestSWANodeGroupListJSON(t *testing.T) {
	mock := &mockNodeGroups{
		listFn: func(ctx context.Context, trustDomain, serverGroup string, opts *swa.ListOptions) (*swa.NodeGroupList, error) {
			assert.Equal(t, "prod.example.com", trustDomain)
			assert.Equal(t, "web-servers", serverGroup)
			return &swa.NodeGroupList{NodeGroups: []swa.NodeGroup{{Name: "app-pods"}}}, nil
		},
	}
	cmd := newNodeGroupTestCmd(mock)

	stdout, stderr, err := executeCommandForTest(t, cmd, "node-group", "list",
		"prod.example.com", "web-servers", "--output", "json")

	assert.NoError(t, err, stderr)
	assert.Equal(t, "[\n  \"app-pods\"\n]\n", stdout)
}

func TestSWANodeGroupDelete(t *testing.T) {
	mock := &mockNodeGroups{
		deleteFn: func(ctx context.Context, trustDomain, serverGroup, name string) error {
			assert.Equal(t, "app-pods", name)
			return nil
		},
	}
	cmd := newNodeGroupTestCmd(mock)

	stdout, stderr, err := executeCommandForTest(t, cmd, "node-group", "delete",
		"prod.example.com", "web-servers", "app-pods", "--force")

	assert.NoError(t, err, stderr)
	assert.Contains(t, stdout, "Status:")
	assert.Contains(t, stdout, "deleted")
}

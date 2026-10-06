package cmd

import (
	"context"
	"iter"
	"testing"

	"github.com/cyberark/conjur-api-go/conjurapi/swa"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
)

type mockServerGroups struct {
	getFn    func(ctx context.Context, trustDomain, name string) (*swa.ServerGroup, error)
	listFn   func(ctx context.Context, trustDomain string, opts *swa.ListOptions) (*swa.ServerGroupList, error)
	createFn func(ctx context.Context, trustDomain string, req swa.CreateServerGroupRequest) (*swa.ServerGroup, error)
	updateFn func(ctx context.Context, trustDomain, name string, req swa.UpdateServerGroupRequest) (*swa.ServerGroup, error)
	deleteFn func(ctx context.Context, trustDomain, name string) error
	applyFn  func(ctx context.Context, trustDomain string, req swa.CreateServerGroupRequest) (*swa.ServerGroup, swa.ApplyAction, error)
}

func (m *mockServerGroups) Get(ctx context.Context, trustDomain, name string) (*swa.ServerGroup, error) {
	return m.getFn(ctx, trustDomain, name)
}
func (m *mockServerGroups) List(ctx context.Context, trustDomain string, opts *swa.ListOptions) (*swa.ServerGroupList, error) {
	return m.listFn(ctx, trustDomain, opts)
}
func (m *mockServerGroups) All(ctx context.Context, trustDomain string, opts *swa.ListOptions) iter.Seq2[swa.ServerGroup, error] {
	return func(yield func(swa.ServerGroup, error) bool) {}
}
func (m *mockServerGroups) Create(ctx context.Context, trustDomain string, req swa.CreateServerGroupRequest) (*swa.ServerGroup, error) {
	return m.createFn(ctx, trustDomain, req)
}
func (m *mockServerGroups) Update(ctx context.Context, trustDomain, name string, req swa.UpdateServerGroupRequest) (*swa.ServerGroup, error) {
	return m.updateFn(ctx, trustDomain, name, req)
}
func (m *mockServerGroups) Delete(ctx context.Context, trustDomain, name string) error {
	return m.deleteFn(ctx, trustDomain, name)
}
func (m *mockServerGroups) Apply(ctx context.Context, trustDomain string, req swa.CreateServerGroupRequest) (*swa.ServerGroup, swa.ApplyAction, error) {
	return m.applyFn(ctx, trustDomain, req)
}

func newServerGroupTestCmd(mock *mockServerGroups) *cobra.Command {
	return newSWAServerGroupCommand(func(cmd *cobra.Command) (swa.ServerGroupsAPI, error) {
		return mock, nil
	})
}

func TestSWAServerGroupCreate_FlagsOnly(t *testing.T) {
	mock := &mockServerGroups{
		createFn: func(ctx context.Context, trustDomain string, req swa.CreateServerGroupRequest) (*swa.ServerGroup, error) {
			assert.Equal(t, "prod.example.com", trustDomain)
			assert.Equal(t, "web-servers", req.Name)
			assert.Equal(t, "Production web tier", *req.Description)
			assert.Nil(t, req.Attestation)
			return &swa.ServerGroup{Name: req.Name}, nil
		},
	}
	cmd := newServerGroupTestCmd(mock)

	_, _, err := executeCommandForTest(t, cmd, "server-group", "create", "prod.example.com", "web-servers", "--description", "Production web tier")

	assert.NoError(t, err)
}

func TestSWAServerGroupCreate_FileWithDescriptionOverride(t *testing.T) {
	mock := &mockServerGroups{
		createFn: func(ctx context.Context, trustDomain string, req swa.CreateServerGroupRequest) (*swa.ServerGroup, error) {
			assert.Equal(t, "web-servers", req.Name, "name always comes from the positional arg, never the file")
			assert.Equal(t, "overridden", *req.Description, "explicit --description overrides the file's value")
			assert.NotNil(t, req.Attestation)
			assert.NotNil(t, req.Attestation.X509pop)
			return &swa.ServerGroup{Name: req.Name}, nil
		},
	}
	cmd := newServerGroupTestCmd(mock)
	cmd.SetIn(nil)

	body := `{"name":"ignored-by-file","description":"from-file","attestation":{"x509pop":{"ca_certificates":"PEMDATA"}}}`
	_, stderr, err := executeCommandForTest(t, withStdin(cmd, body), "server-group", "create", "prod.example.com", "web-servers", "--file", "-", "--description", "overridden")

	assert.NoError(t, err, stderr)
}

func TestSWAServerGroupCreate_AttestationFlag(t *testing.T) {
	mock := &mockServerGroups{
		createFn: func(ctx context.Context, trustDomain string, req swa.CreateServerGroupRequest) (*swa.ServerGroup, error) {
			assert.NotNil(t, req.Attestation)
			assert.NotNil(t, req.Attestation.AwsIid)
			assert.Nil(t, req.Attestation.GcpServiceAccount)
			return &swa.ServerGroup{Name: req.Name}, nil
		},
	}
	cmd := newServerGroupTestCmd(mock)

	_, _, err := executeCommandForTest(t, cmd, "server-group", "create", "prod.example.com", "web-servers", "--attestation", "aws_iid")

	assert.NoError(t, err)
}

func TestSWAServerGroupCreate_AttestationFlagInvalid(t *testing.T) {
	mock := &mockServerGroups{}
	cmd := newServerGroupTestCmd(mock)

	_, _, err := executeCommandForTest(t, cmd, "server-group", "create", "prod.example.com", "web-servers", "--attestation", "bogus")

	assert.Error(t, err)
	assert.Contains(t, err.Error(), "aws_iid")
}

func TestSWAServerGroupUpdate_AttestationFlag(t *testing.T) {
	mock := &mockServerGroups{
		updateFn: func(ctx context.Context, trustDomain, name string, req swa.UpdateServerGroupRequest) (*swa.ServerGroup, error) {
			assert.NotNil(t, req.Attestation)
			assert.NotNil(t, req.Attestation.GeminiEnterprise)
			assert.Equal(t, []string{"org1"}, req.Attestation.GeminiEnterprise.AllowedOrgIds)
			return &swa.ServerGroup{Name: name}, nil
		},
	}
	cmd := newServerGroupTestCmd(mock)

	_, _, err := executeCommandForTest(t, cmd, "server-group", "update", "prod.example.com", "web-servers", "--attestation", "gemini_enterprise", "--allowed-org-ids", "org1")

	assert.NoError(t, err)
}

func TestSWAServerGroupCreate_AttestationRequiresCompanionFlag(t *testing.T) {
	cmd := newServerGroupTestCmd(&mockServerGroups{})

	_, _, err := executeCommandForTest(t, cmd, "server-group", "create", "prod.example.com", "web-servers", "--attestation", "gcp_service_account")

	assert.ErrorContains(t, err, "--allowed-project-ids")
}

func TestSWAServerGroupCreate_AttestationCompanionFlagMismatch(t *testing.T) {
	cmd := newServerGroupTestCmd(&mockServerGroups{})

	_, _, err := executeCommandForTest(t, cmd, "server-group", "create", "prod.example.com", "web-servers", "--attestation", "aws_iid", "--allowed-org-ids", "org1")

	assert.ErrorContains(t, err, `flag --allowed-org-ids is not used by attestation type "aws_iid"`)
}

func TestSWAServerGroupCreate_AttestationCompanionFlagWithoutAttestation(t *testing.T) {
	cmd := newServerGroupTestCmd(&mockServerGroups{})

	_, _, err := executeCommandForTest(t, cmd, "server-group", "create", "prod.example.com", "web-servers", "--allowed-project-ids", "proj1")

	assert.ErrorContains(t, err, "flag --allowed-project-ids requires --attestation")
}

func TestSWAServerGroupList(t *testing.T) {
	desc := "prod tier"
	mock := &mockServerGroups{
		listFn: func(ctx context.Context, trustDomain string, opts *swa.ListOptions) (*swa.ServerGroupList, error) {
			assert.Equal(t, "prod.example.com", trustDomain)
			return &swa.ServerGroupList{ServerGroups: []swa.ServerGroup{{Name: "web-servers", Description: &desc}}}, nil
		},
	}
	cmd := newServerGroupTestCmd(mock)

	stdout, _, err := executeCommandForTest(t, cmd, "server-group", "list", "prod.example.com")

	assert.NoError(t, err)
	assert.Equal(t, "web-servers\n", stdout)
}

func TestSWAServerGroupListPlain(t *testing.T) {
	desc := "prod tier"
	mock := &mockServerGroups{
		listFn: func(ctx context.Context, trustDomain string, opts *swa.ListOptions) (*swa.ServerGroupList, error) {
			assert.Equal(t, "prod.example.com", trustDomain)
			return &swa.ServerGroupList{ServerGroups: []swa.ServerGroup{{Name: "web-servers", Description: &desc}}}, nil
		},
	}
	cmd := newServerGroupTestCmd(mock)

	stdout, _, err := executeCommandForTest(t, cmd, "server-group", "list", "prod.example.com", "--output", "plain")

	assert.NoError(t, err)
	assert.Equal(t, "web-servers\n", stdout)
}

func TestSWAServerGroupListInspect(t *testing.T) {
	desc := "prod tier"
	mock := &mockServerGroups{
		listFn: func(ctx context.Context, trustDomain string, opts *swa.ListOptions) (*swa.ServerGroupList, error) {
			assert.Equal(t, "prod.example.com", trustDomain)
			return &swa.ServerGroupList{ServerGroups: []swa.ServerGroup{{Name: "web-servers", Description: &desc}}}, nil
		},
	}
	cmd := newServerGroupTestCmd(mock)

	stdout, _, err := executeCommandForTest(t, cmd, "server-group", "list", "prod.example.com", "--inspect")

	assert.NoError(t, err)
	assert.Equal(t, "Name         Description  Trust Domain Name\nweb-servers  prod tier    \n", stdout)
}

func TestSWAServerGroupListJSON(t *testing.T) {
	desc := "prod tier"
	mock := &mockServerGroups{
		listFn: func(ctx context.Context, trustDomain string, opts *swa.ListOptions) (*swa.ServerGroupList, error) {
			assert.Equal(t, "prod.example.com", trustDomain)
			return &swa.ServerGroupList{ServerGroups: []swa.ServerGroup{{Name: "web-servers", Description: &desc}}}, nil
		},
	}
	cmd := newServerGroupTestCmd(mock)

	stdout, _, err := executeCommandForTest(t, cmd, "server-group", "list", "prod.example.com", "--output", "json")

	assert.NoError(t, err)
	assert.Equal(t, "[\n  \"web-servers\"\n]\n", stdout)
}

func TestSWAServerGroupDelete(t *testing.T) {
	mock := &mockServerGroups{
		deleteFn: func(ctx context.Context, trustDomain, name string) error {
			assert.Equal(t, "prod.example.com", trustDomain)
			assert.Equal(t, "web-servers", name)
			return nil
		},
	}
	cmd := newServerGroupTestCmd(mock)

	stdout, _, err := executeCommandForTest(t, cmd, "server-group", "delete", "prod.example.com", "web-servers", "--force")

	assert.NoError(t, err)
	assert.Contains(t, stdout, "Status:")
	assert.Contains(t, stdout, "deleted")
}

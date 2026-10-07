package cmd

import (
	"context"
	"encoding/json"
	"iter"
	"os"
	"path/filepath"
	"testing"

	"github.com/cyberark/conjur-api-go/conjurapi/swa"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type mockServers struct {
	getFn    func(ctx context.Context, trustDomain, serverGroup, name string) (*swa.Server, error)
	listFn   func(ctx context.Context, trustDomain, serverGroup string, opts *swa.ListOptions) (*swa.ServerList, error)
	createFn func(ctx context.Context, trustDomain, serverGroup string, req swa.CreateServerRequest) (*swa.CreateServerResponse, error)
	updateFn func(ctx context.Context, trustDomain, serverGroup, name string, req swa.UpdateServerRequest) (*swa.Server, error)
	deleteFn func(ctx context.Context, trustDomain, serverGroup, name string) error
	applyFn  func(ctx context.Context, trustDomain, serverGroup string, req swa.CreateServerRequest) (*swa.Server, swa.ApplyAction, error)
}

func (m *mockServers) Get(ctx context.Context, trustDomain, serverGroup, name string) (*swa.Server, error) {
	return m.getFn(ctx, trustDomain, serverGroup, name)
}
func (m *mockServers) List(ctx context.Context, trustDomain, serverGroup string, opts *swa.ListOptions) (*swa.ServerList, error) {
	return m.listFn(ctx, trustDomain, serverGroup, opts)
}
func (m *mockServers) All(ctx context.Context, trustDomain, serverGroup string, opts *swa.ListOptions) iter.Seq2[swa.Server, error] {
	return func(yield func(swa.Server, error) bool) {}
}
func (m *mockServers) Create(ctx context.Context, trustDomain, serverGroup string, req swa.CreateServerRequest) (*swa.CreateServerResponse, error) {
	return m.createFn(ctx, trustDomain, serverGroup, req)
}
func (m *mockServers) Update(ctx context.Context, trustDomain, serverGroup, name string, req swa.UpdateServerRequest) (*swa.Server, error) {
	return m.updateFn(ctx, trustDomain, serverGroup, name, req)
}
func (m *mockServers) Delete(ctx context.Context, trustDomain, serverGroup, name string) error {
	return m.deleteFn(ctx, trustDomain, serverGroup, name)
}
func (m *mockServers) Apply(ctx context.Context, trustDomain, serverGroup string, req swa.CreateServerRequest) (*swa.Server, swa.ApplyAction, error) {
	return m.applyFn(ctx, trustDomain, serverGroup, req)
}

func newServerTestCmd(mock *mockServers) *cobra.Command {
	return newSWAServerCommand(func(cmd *cobra.Command) (swa.ServersAPI, error) {
		return mock, nil
	})
}

func TestSWAServerCreate_NoFileOrFlags(t *testing.T) {
	mock := &mockServers{
		createFn: func(ctx context.Context, trustDomain, serverGroup string, req swa.CreateServerRequest) (*swa.CreateServerResponse, error) {
			assert.Equal(t, "server-a", req.Name)
			assert.Equal(t, swa.CreateServerAuthenticationType(""), req.Authentication.Type)
			return &swa.CreateServerResponse{Name: req.Name}, nil
		},
	}
	cmd := newServerTestCmd(mock)

	_, stderr, err := executeCommandForTest(t, cmd, "server", "create",
		"prod.example.com", "web-servers", "server-a")

	assert.NoError(t, err, stderr)
}

func TestSWAServerCreate_WithFile(t *testing.T) {
	mock := &mockServers{
		createFn: func(ctx context.Context, trustDomain, serverGroup string, req swa.CreateServerRequest) (*swa.CreateServerResponse, error) {
			assert.Equal(t, "prod.example.com", trustDomain)
			assert.Equal(t, "web-servers", serverGroup)
			assert.Equal(t, "server-a", req.Name, "name always comes from the positional arg")
			assert.Equal(t, swa.CreateServerAuthenticationType("JWT"), req.Authentication.Type)
			return &swa.CreateServerResponse{Name: req.Name}, nil
		},
	}
	cmd := newServerTestCmd(mock)

	body := `{"name":"ignored","authentication":{"type":"JWT","data":{"audience":"conjur-cloud"}}}`
	_, stderr, err := executeCommandForTest(t, withStdin(cmd, body), "server", "create",
		"prod.example.com", "web-servers", "server-a", "--file", "-")

	assert.NoError(t, err, stderr)
}

func TestSWAServerCreate_JWTFlagsOnly(t *testing.T) {
	mock := &mockServers{
		createFn: func(ctx context.Context, trustDomain, serverGroup string, req swa.CreateServerRequest) (*swa.CreateServerResponse, error) {
			assert.Equal(t, swa.CreateServerAuthenticationType("JWT"), req.Authentication.Type)
			data, err := req.Authentication.Data.AsCreateServerJWTAuthenticationData()
			require.NoError(t, err)
			assert.Equal(t, "app530", data.Sub)
			assert.Equal(t, "conjur-cloud", *data.Audience)
			assert.Equal(t, "https://issuer.example.com", *data.Issuer)
			assert.Equal(t, "https://issuer.example.com/.well-known/jwks.json", *data.JwksUri)
			assert.Equal(t, "app-id", *data.Identity.TokenAppProperty)
			assert.Equal(t, []string{"app-id"}, *data.Identity.EnforcedClaims)
			assert.Equal(t, map[string]string{"environment": "workspace"}, *data.Identity.ClaimAliases)
			assert.Equal(t, "/some/path", *data.Identity.IdentityPath)
			return &swa.CreateServerResponse{Name: req.Name}, nil
		},
	}
	cmd := newServerTestCmd(mock)

	_, stderr, err := executeCommandForTest(t, cmd, "server", "create",
		"prod.example.com", "web-servers", "server-a",
		"--sub", "app530",
		"--audience", "conjur-cloud",
		"--issuer", "https://issuer.example.com",
		"--jwks-uri", "https://issuer.example.com/.well-known/jwks.json",
		"--identity-token-app-property", "app-id",
		"--identity-enforced-claims", "app-id",
		"--identity-claim-aliases", "environment=workspace",
		"--identity-path", "/some/path",
	)

	assert.NoError(t, err, stderr)
}

func TestSWAServerCreate_SubRequiredWithOtherJWTFlags(t *testing.T) {
	cmd := newServerTestCmd(&mockServers{})

	_, stderr, err := executeCommandForTest(t, cmd, "server", "create",
		"prod.example.com", "web-servers", "server-a", "--issuer", "https://issuer.example.com")

	assert.Error(t, err)
	assert.Contains(t, stderr, "--sub is required")
}

func TestSWAServerCreate_JWKSFileAndCaCertFile(t *testing.T) {
	dir := t.TempDir()
	jwksPath := filepath.Join(dir, "jwks.json")
	require.NoError(t, os.WriteFile(jwksPath, []byte(`{"type":"jwks","value":{"keys":[]}}`), 0o600))
	caCertPath := filepath.Join(dir, "ca.pem")
	require.NoError(t, os.WriteFile(caCertPath, []byte("PEMDATA"), 0o600))

	mock := &mockServers{
		createFn: func(ctx context.Context, trustDomain, serverGroup string, req swa.CreateServerRequest) (*swa.CreateServerResponse, error) {
			data, err := req.Authentication.Data.AsCreateServerJWTAuthenticationData()
			require.NoError(t, err)
			var publicKeys map[string]any
			raw, err := json.Marshal(*data.PublicKeys)
			require.NoError(t, err)
			require.NoError(t, json.Unmarshal(raw, &publicKeys))
			assert.Equal(t, "jwks", publicKeys["type"])
			assert.Equal(t, "PEMDATA", *data.CaCert)
			return &swa.CreateServerResponse{Name: req.Name}, nil
		},
	}
	cmd := newServerTestCmd(mock)

	_, stderr, err := executeCommandForTest(t, cmd, "server", "create",
		"prod.example.com", "web-servers", "server-a",
		"--sub", "app530", "--jwks-file", jwksPath, "--jwks-ca-cert-file", caCertPath)

	assert.NoError(t, err, stderr)
}

func TestSWAServerCreate_FileWithFlagOverride(t *testing.T) {
	mock := &mockServers{
		createFn: func(ctx context.Context, trustDomain, serverGroup string, req swa.CreateServerRequest) (*swa.CreateServerResponse, error) {
			data, err := req.Authentication.Data.AsCreateServerJWTAuthenticationData()
			require.NoError(t, err)
			assert.Equal(t, "overridden-sub", data.Sub, "explicit --sub overrides the file's value")
			assert.Equal(t, "conjur-cloud", *data.Audience, "audience survives from the file untouched")
			return &swa.CreateServerResponse{Name: req.Name}, nil
		},
	}
	cmd := newServerTestCmd(mock)
	cmd.SetIn(nil)

	body := `{"name":"ignored","authentication":{"type":"JWT","data":{"sub":"from-file","audience":"conjur-cloud"}}}`
	_, stderr, err := executeCommandForTest(t, withStdin(cmd, body), "server", "create",
		"prod.example.com", "web-servers", "server-a", "--file", "-", "--sub", "overridden-sub")

	assert.NoError(t, err, stderr)
}

func TestSWAServerUpdate_JWTFlagsAndAnnotations(t *testing.T) {
	mock := &mockServers{
		updateFn: func(ctx context.Context, trustDomain, serverGroup, name string, req swa.UpdateServerRequest) (*swa.Server, error) {
			raw, err := json.Marshal(req.Authentication)
			require.NoError(t, err)
			var got map[string]any
			require.NoError(t, json.Unmarshal(raw, &got))
			data := got["data"].(map[string]any)
			assert.Equal(t, "app530", data["sub"])
			assert.Equal(t, "https://issuer.example.com", data["issuer"])
			annotations := got["annotations"].(map[string]any)
			assert.Equal(t, "prod", annotations["env"])
			return &swa.Server{Name: name}, nil
		},
	}
	cmd := newServerTestCmd(mock)

	_, stderr, err := executeCommandForTest(t, cmd, "server", "update",
		"prod.example.com", "web-servers", "server-a",
		"--sub", "app530", "--issuer", "https://issuer.example.com", "--annotations-env", "prod")

	assert.NoError(t, err, stderr)
}

func TestSWAServerList(t *testing.T) {
	mock := &mockServers{
		listFn: func(ctx context.Context, trustDomain, serverGroup string, opts *swa.ListOptions) (*swa.ServerList, error) {
			return &swa.ServerList{Components: []swa.Server{{Name: "server-a"}}}, nil
		},
	}
	cmd := newServerTestCmd(mock)

	stdout, stderr, err := executeCommandForTest(t, cmd, "server", "list",
		"prod.example.com", "web-servers")

	assert.NoError(t, err, stderr)
	assert.Equal(t, "server-a\n", stdout)
}

func TestSWAServerListPlain(t *testing.T) {
	mock := &mockServers{
		listFn: func(ctx context.Context, trustDomain, serverGroup string, opts *swa.ListOptions) (*swa.ServerList, error) {
			return &swa.ServerList{Components: []swa.Server{{Name: "server-a"}}}, nil
		},
	}
	cmd := newServerTestCmd(mock)

	stdout, stderr, err := executeCommandForTest(t, cmd, "server", "list",
		"prod.example.com", "web-servers", "--output", "plain")

	assert.NoError(t, err, stderr)
	assert.Equal(t, "server-a\n", stdout)
}

func TestSWAServerListInspect(t *testing.T) {
	mock := &mockServers{
		listFn: func(ctx context.Context, trustDomain, serverGroup string, opts *swa.ListOptions) (*swa.ServerList, error) {
			return &swa.ServerList{Components: []swa.Server{{Name: "server-a"}}}, nil
		},
	}
	cmd := newServerTestCmd(mock)

	stdout, stderr, err := executeCommandForTest(t, cmd, "server", "list",
		"prod.example.com", "web-servers", "--inspect")

	assert.NoError(t, err, stderr)
	assert.Equal(t, "Name\nserver-a\n", stdout)
}

func TestSWAServerListJSON(t *testing.T) {
	mock := &mockServers{
		listFn: func(ctx context.Context, trustDomain, serverGroup string, opts *swa.ListOptions) (*swa.ServerList, error) {
			return &swa.ServerList{Components: []swa.Server{{Name: "server-a"}}}, nil
		},
	}
	cmd := newServerTestCmd(mock)

	stdout, stderr, err := executeCommandForTest(t, cmd, "server", "list",
		"prod.example.com", "web-servers", "--output", "json")

	assert.NoError(t, err, stderr)
	assert.Equal(t, "[\n  \"server-a\"\n]\n", stdout)
}

func TestSWAServerDelete(t *testing.T) {
	mock := &mockServers{
		deleteFn: func(ctx context.Context, trustDomain, serverGroup, name string) error {
			assert.Equal(t, "server-a", name)
			return nil
		},
	}
	cmd := newServerTestCmd(mock)

	stdout, stderr, err := executeCommandForTest(t, cmd, "server", "delete",
		"prod.example.com", "web-servers", "server-a", "--force")

	assert.NoError(t, err, stderr)
	assert.Contains(t, stdout, "Status:")
	assert.Contains(t, stdout, "deleted")
}

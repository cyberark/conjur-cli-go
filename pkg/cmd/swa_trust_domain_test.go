package cmd

import (
	"context"
	"fmt"
	"iter"
	"testing"

	"github.com/cyberark/conjur-api-go/conjurapi/swa"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
)

type mockTrustDomains struct {
	getFn    func(ctx context.Context, name string) (*swa.TrustDomain, error)
	listFn   func(ctx context.Context, opts *swa.ListOptions) (*swa.TrustDomainList, error)
	createFn func(ctx context.Context, req swa.CreateTrustDomainRequest) (*swa.TrustDomain, error)
	updateFn func(ctx context.Context, name string, req swa.UpdateTrustDomainRequest) (*swa.TrustDomain, error)
	deleteFn func(ctx context.Context, name string) error
	applyFn  func(ctx context.Context, req swa.CreateTrustDomainRequest) (*swa.TrustDomain, swa.ApplyAction, error)
}

func (m *mockTrustDomains) Get(ctx context.Context, name string) (*swa.TrustDomain, error) {
	return m.getFn(ctx, name)
}
func (m *mockTrustDomains) List(ctx context.Context, opts *swa.ListOptions) (*swa.TrustDomainList, error) {
	return m.listFn(ctx, opts)
}
func (m *mockTrustDomains) All(ctx context.Context, opts *swa.ListOptions) iter.Seq2[swa.TrustDomain, error] {
	return func(yield func(swa.TrustDomain, error) bool) {}
}
func (m *mockTrustDomains) Create(ctx context.Context, req swa.CreateTrustDomainRequest) (*swa.TrustDomain, error) {
	return m.createFn(ctx, req)
}
func (m *mockTrustDomains) Update(ctx context.Context, name string, req swa.UpdateTrustDomainRequest) (*swa.TrustDomain, error) {
	return m.updateFn(ctx, name, req)
}
func (m *mockTrustDomains) Delete(ctx context.Context, name string) error {
	return m.deleteFn(ctx, name)
}
func (m *mockTrustDomains) Apply(ctx context.Context, req swa.CreateTrustDomainRequest) (*swa.TrustDomain, swa.ApplyAction, error) {
	return m.applyFn(ctx, req)
}

func newTrustDomainTestCmd(mock *mockTrustDomains, factoryErr error) *cobra.Command {
	return newSWATrustDomainCommand(func(cmd *cobra.Command) (swa.TrustDomainsAPI, error) {
		return mock, factoryErr
	})
}

func TestSWATrustDomainCreate(t *testing.T) {
	mock := &mockTrustDomains{
		createFn: func(ctx context.Context, req swa.CreateTrustDomainRequest) (*swa.TrustDomain, error) {
			assert.Equal(t, "prod.example.com", req.Name)
			assert.Equal(t, swa.SignatureAlgorithm("ES256"), *req.Jwt.SignatureAlgorithm)
			return &swa.TrustDomain{Name: req.Name}, nil
		},
	}
	cmd := newTrustDomainTestCmd(mock, nil)

	stdout, _, err := executeCommandForTest(t, cmd, "trust-domain", "create", "prod.example.com", "--jwt-signature-algorithm", "ES256")

	assert.NoError(t, err)
	assert.Contains(t, stdout, "Name:")
	assert.Contains(t, stdout, "prod.example.com")
}

func TestSWATrustDomainGet(t *testing.T) {
	mock := &mockTrustDomains{
		getFn: func(ctx context.Context, name string) (*swa.TrustDomain, error) {
			assert.Equal(t, "prod.example.com", name)
			return &swa.TrustDomain{Name: name}, nil
		},
	}
	cmd := newTrustDomainTestCmd(mock, nil)

	stdout, _, err := executeCommandForTest(t, cmd, "trust-domain", "get", "prod.example.com")

	assert.NoError(t, err)
	assert.Contains(t, stdout, "Name:")
	assert.Contains(t, stdout, "prod.example.com")
}

func TestSWATrustDomainList(t *testing.T) {
	mock := &mockTrustDomains{
		listFn: func(ctx context.Context, opts *swa.ListOptions) (*swa.TrustDomainList, error) {
			return &swa.TrustDomainList{TrustDomains: []swa.TrustDomain{{Name: "a"}, {Name: "b"}}}, nil
		},
	}
	cmd := newTrustDomainTestCmd(mock, nil)

	stdout, _, err := executeCommandForTest(t, cmd, "trust-domain", "list")

	assert.NoError(t, err)
	assert.Equal(t, "a\nb\n", stdout)
}

func TestSWATrustDomainListPlain(t *testing.T) {
	mock := &mockTrustDomains{
		listFn: func(ctx context.Context, opts *swa.ListOptions) (*swa.TrustDomainList, error) {
			return &swa.TrustDomainList{TrustDomains: []swa.TrustDomain{{Name: "a"}, {Name: "b"}}}, nil
		},
	}
	cmd := newTrustDomainTestCmd(mock, nil)

	stdout, _, err := executeCommandForTest(t, cmd, "trust-domain", "list", "--output", "plain")

	assert.NoError(t, err)
	assert.Equal(t, "a\nb\n", stdout)
}

func TestSWATrustDomainListInspect(t *testing.T) {
	mock := &mockTrustDomains{
		listFn: func(ctx context.Context, opts *swa.ListOptions) (*swa.TrustDomainList, error) {
			return &swa.TrustDomainList{TrustDomains: []swa.TrustDomain{{Name: "a"}, {Name: "b"}}}, nil
		},
	}
	cmd := newTrustDomainTestCmd(mock, nil)

	stdout, _, err := executeCommandForTest(t, cmd, "trust-domain", "list", "--inspect")

	assert.NoError(t, err)
	expected := "Name  Created At            Updated At\n" +
		"a     0001-01-01T00:00:00Z  0001-01-01T00:00:00Z\n" +
		"  JWT\tSignature Algorithm: \tSigning Key TTL: 0\tSigning Key Type: \tToken TTL: 0\n" +
		"  JWT.Discovery Endpoints\tJWKS URI: \tOIDC Discovery URL: \n" +
		"  X509\tWorkload TTL: 0\n" +
		"\n" +
		"b     0001-01-01T00:00:00Z  0001-01-01T00:00:00Z\n" +
		"  JWT\tSignature Algorithm: \tSigning Key TTL: 0\tSigning Key Type: \tToken TTL: 0\n" +
		"  JWT.Discovery Endpoints\tJWKS URI: \tOIDC Discovery URL: \n" +
		"  X509\tWorkload TTL: 0\n"
	assert.Equal(t, expected, stdout)
}

func TestSWATrustDomainListJSON(t *testing.T) {
	mock := &mockTrustDomains{
		listFn: func(ctx context.Context, opts *swa.ListOptions) (*swa.TrustDomainList, error) {
			return &swa.TrustDomainList{TrustDomains: []swa.TrustDomain{{Name: "a"}, {Name: "b"}}}, nil
		},
	}
	cmd := newTrustDomainTestCmd(mock, nil)

	stdout, _, err := executeCommandForTest(t, cmd, "trust-domain", "list", "--output", "json")

	assert.NoError(t, err)
	assert.Equal(t, "[\n  \"a\",\n  \"b\"\n]\n", stdout)
}

func TestSWATrustDomainUpdate(t *testing.T) {
	mock := &mockTrustDomains{
		updateFn: func(ctx context.Context, name string, req swa.UpdateTrustDomainRequest) (*swa.TrustDomain, error) {
			assert.Equal(t, "prod.example.com", name)
			assert.Equal(t, int32(7200), req.X509.WorkloadTtl)
			assert.Equal(t, int32(300), *req.Jwt.TokenTtl)
			return &swa.TrustDomain{Name: name}, nil
		},
	}
	cmd := newTrustDomainTestCmd(mock, nil)

	_, _, err := executeCommandForTest(t, cmd, "trust-domain", "update", "prod.example.com", "--x509-workload-ttl", "7200", "--jwt-token-ttl", "300")

	assert.NoError(t, err)
}

func TestSWATrustDomainDelete(t *testing.T) {
	mock := &mockTrustDomains{
		deleteFn: func(ctx context.Context, name string) error {
			assert.Equal(t, "prod.example.com", name)
			return nil
		},
	}
	cmd := newTrustDomainTestCmd(mock, nil)

	stdout, _, err := executeCommandForTest(t, cmd, "trust-domain", "delete", "prod.example.com", "--force")

	assert.NoError(t, err)
	assert.Contains(t, stdout, "Status:")
	assert.Contains(t, stdout, "deleted")
}

func TestSWATrustDomainApply(t *testing.T) {
	mock := &mockTrustDomains{
		applyFn: func(ctx context.Context, req swa.CreateTrustDomainRequest) (*swa.TrustDomain, swa.ApplyAction, error) {
			return &swa.TrustDomain{Name: req.Name}, swa.ApplyActionCreated, nil
		},
	}
	cmd := newTrustDomainTestCmd(mock, nil)

	stdout, _, err := executeCommandForTest(t, cmd, "trust-domain", "apply", "prod.example.com")

	assert.NoError(t, err)
	assert.Contains(t, stdout, "Action:")
	assert.Contains(t, stdout, "created")
}

func TestSWATrustDomainClientFactoryError(t *testing.T) {
	cmd := newTrustDomainTestCmd(&mockTrustDomains{}, fmt.Errorf("factory boom"))

	_, stderr, err := executeCommandForTest(t, cmd, "trust-domain", "get", "prod.example.com")

	assert.Error(t, err)
	assert.Contains(t, stderr, "factory boom")
}

func TestSWATrustDomainDelete_RejectsDotSegmentName(t *testing.T) {
	mock := &mockTrustDomains{
		deleteFn: func(ctx context.Context, name string) error {
			t.Fatalf("Delete must not be called for name %q", name)
			return nil
		},
	}
	cmd := newTrustDomainTestCmd(mock, nil)

	_, _, err := executeCommandForTest(t, cmd, "trust-domain", "delete", "..", "--force")

	assert.Error(t, err)
	assert.Contains(t, err.Error(), "invalid name")
}

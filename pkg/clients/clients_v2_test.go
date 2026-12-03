package clients

import (
	"io"
	"net/http"
	"testing"

	"github.com/cyberark/conjur-api-go/conjurapi"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
)

// stubNonConjurClient is a ConjurClient implementation that is
// deliberately NOT a *conjurapi.Client, to exercise the type-assertion
// failure path.
type stubNonConjurClient struct{}

func (stubNonConjurClient) Login(login string, password string) ([]byte, error) { return nil, nil }
func (stubNonConjurClient) GetConfig() conjurapi.Config                         { return conjurapi.Config{} }
func (stubNonConjurClient) GetAuthenticator() conjurapi.Authenticator           { return nil }
func (stubNonConjurClient) WhoAmI() ([]byte, error)                             { return nil, nil }
func (stubNonConjurClient) RotateUserAPIKey(userID string) ([]byte, error)      { return nil, nil }
func (stubNonConjurClient) RotateCurrentUserAPIKey() ([]byte, error)            { return nil, nil }
func (stubNonConjurClient) ChangeCurrentUserPassword(newPassword string) ([]byte, error) {
	return nil, nil
}
func (stubNonConjurClient) RotateHostAPIKey(hostID string) ([]byte, error) { return nil, nil }
func (stubNonConjurClient) InternalAuthenticate() ([]byte, error)          { return nil, nil }
func (stubNonConjurClient) LoadPolicy(mode conjurapi.PolicyMode, policyID string, policy io.Reader) (*conjurapi.PolicyResponse, error) {
	return nil, nil
}
func (stubNonConjurClient) FetchPolicy(policyID string, returnJSON bool, policyTreeDepth uint, sizeLimit uint) ([]byte, error) {
	return nil, nil
}
func (stubNonConjurClient) DryRunPolicy(mode conjurapi.PolicyMode, policyID string, policy io.Reader) (*conjurapi.DryRunPolicyResponse, error) {
	return nil, nil
}
func (stubNonConjurClient) AddSecret(variableID string, secretValue string) error { return nil }
func (stubNonConjurClient) RetrieveSecret(variableID string) ([]byte, error)      { return nil, nil }
func (stubNonConjurClient) RetrieveBatchSecretsSafe(variableIDs []string) (map[string][]byte, error) {
	return nil, nil
}
func (stubNonConjurClient) RetrieveSecretWithVersion(variableID string, version int) ([]byte, error) {
	return nil, nil
}
func (stubNonConjurClient) CheckPermission(resourceID string, privilege string) (bool, error) {
	return false, nil
}
func (stubNonConjurClient) CheckPermissionForRole(resourceID string, roleID string, privilege string) (bool, error) {
	return false, nil
}
func (stubNonConjurClient) ResourceExists(resourceID string) (bool, error) { return false, nil }
func (stubNonConjurClient) Resource(resourceID string) (resource map[string]interface{}, err error) {
	return nil, nil
}
func (stubNonConjurClient) Resources(filter *conjurapi.ResourceFilter) ([]map[string]interface{}, error) {
	return nil, nil
}
func (stubNonConjurClient) ResourcesCount(filter *conjurapi.ResourceFilter) (*conjurapi.ResourcesCount, error) {
	return nil, nil
}
func (stubNonConjurClient) PermittedRoles(resourceID, privilege string) ([]string, error) {
	return nil, nil
}
func (stubNonConjurClient) ListOidcProviders() ([]conjurapi.OidcProvider, error) { return nil, nil }
func (stubNonConjurClient) RefreshToken() error                                  { return nil }
func (stubNonConjurClient) ForceRefreshToken() error                             { return nil }
func (stubNonConjurClient) GetHttpClient() *http.Client                          { return nil }
func (stubNonConjurClient) RoleExists(roleID string) (bool, error)               { return false, nil }
func (stubNonConjurClient) Role(roleID string) (role map[string]interface{}, err error) {
	return nil, nil
}
func (stubNonConjurClient) RoleMembers(roleID string) (members []map[string]interface{}, err error) {
	return nil, nil
}
func (stubNonConjurClient) RoleMembershipsAll(roleID string) (memberships []string, err error) {
	return nil, nil
}
func (stubNonConjurClient) CreateToken(durationStr string, hostFactory string, cidrs []string, count int) ([]conjurapi.HostFactoryTokenResponse, error) {
	return nil, nil
}
func (stubNonConjurClient) DeleteToken(token string) error { return nil }
func (stubNonConjurClient) CreateHost(id string, token string) (conjurapi.HostFactoryHostResponse, error) {
	return conjurapi.HostFactoryHostResponse{}, nil
}
func (stubNonConjurClient) PublicKeys(kind string, identifier string) ([]byte, error) {
	return nil, nil
}
func (stubNonConjurClient) EnableAuthenticator(authenticatorType string, serviceID string, enabled bool) error {
	return nil
}
func (stubNonConjurClient) SetAuthenticatorEnabled(id string, enabled bool) error {
	return nil
}

func (stubNonConjurClient) LdapCreateGroupMapping(serviceID, groupName string, roles []string) (*conjurapi.LdapGroupMappingResponse, error) {
	return nil, nil
}
func (stubNonConjurClient) LdapShowGroupMapping(serviceID, groupName string) (*conjurapi.LdapGroupMappingResponse, error) {
	return nil, nil
}
func (stubNonConjurClient) LdapListGroupMappings(serviceID string) (*conjurapi.LdapMappingListResponse, error) {
	return nil, nil
}
func (stubNonConjurClient) LdapDeleteGroupMapping(serviceID, groupName string) error { return nil }
func (stubNonConjurClient) LdapCreateUserMapping(serviceID, username string, roles []string) (*conjurapi.LdapUserMappingResponse, error) {
	return nil, nil
}
func (stubNonConjurClient) LdapShowUserMapping(serviceID, username string) (*conjurapi.LdapUserMappingResponse, error) {
	return nil, nil
}
func (stubNonConjurClient) LdapListUserMappings(serviceID string) (*conjurapi.LdapMappingListResponse, error) {
	return nil, nil
}
func (stubNonConjurClient) LdapDeleteUserMapping(serviceID, username string) error { return nil }

func (stubNonConjurClient) Issuer(issuerID string) (issuer conjurapi.Issuer, err error) {
	return conjurapi.Issuer{}, nil
}
func (stubNonConjurClient) Issuers() (issuers []conjurapi.Issuer, err error)     { return nil, nil }
func (stubNonConjurClient) DeleteIssuer(issuerID string, keepSecrets bool) error { return nil }
func (stubNonConjurClient) CreateIssuer(issuer conjurapi.Issuer) (created conjurapi.Issuer, err error) {
	return conjurapi.Issuer{}, nil
}
func (stubNonConjurClient) UpdateIssuer(issuerID string, issuerUpdate conjurapi.IssuerUpdate) (updated conjurapi.Issuer, err error) {
	return conjurapi.Issuer{}, nil
}

func TestAuthenticatedConjurV2ClientForCommand_NonConjurClient(t *testing.T) {
	cmd := &cobra.Command{}
	orig := authenticatedConjurClientForCommandFunc
	defer func() { authenticatedConjurClientForCommandFunc = orig }()
	authenticatedConjurClientForCommandFunc = func(cmd *cobra.Command) (ConjurClient, error) {
		return stubNonConjurClient{}, nil
	}

	v2, err := AuthenticatedConjurV2ClientForCommand(cmd)

	assert.Nil(t, v2)
	assert.ErrorContains(t, err, "expected *conjurapi.Client")
}

func TestAuthenticatedConjurV2ClientForCommand_WrapsConcreteClient(t *testing.T) {
	cmd := &cobra.Command{}
	orig := authenticatedConjurClientForCommandFunc
	defer func() { authenticatedConjurClientForCommandFunc = orig }()

	concrete, err := conjurapi.NewClient(conjurapi.Config{
		ApplianceURL: "https://example.test",
		Account:      "myaccount",
	}, TelemetryData)
	assert.NoError(t, err)

	authenticatedConjurClientForCommandFunc = func(cmd *cobra.Command) (ConjurClient, error) {
		return concrete, nil
	}

	v2, err := AuthenticatedConjurV2ClientForCommand(cmd)

	assert.NoError(t, err)
	assert.NotNil(t, v2)
}

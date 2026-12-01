package cmd

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/cyberark/conjur-api-go/conjurapi"
	"github.com/cyberark/conjur-api-go/conjurapi/contract"
	"github.com/cyberark/conjur-api-go/conjurapi/response"
)

// The V2 batch API reads only from the data branch, and not from its dynamic
// secrets: it refuses a whole request (422) that names a variable outside
// data/, such as an authenticator's conjur/authn-* variables, or under
// data/dynamic/.
const (
	v2DataBranchPrefix    = "data/"
	v2DynamicBranchPrefix = "data/dynamic/"
)

// variableV2Batcher is the part of the V2 client "variable get" uses.
type variableV2Batcher interface {
	BatchRetrieveSecretsSafe(identifiers []string) (*conjurapi.BatchSecretResponse, error)
}

// variableV2Setter is the part of the V2 client "variable set" uses.
type variableV2Setter interface {
	GetStaticSecretDetails(identifier string) (*conjurapi.StaticSecretResponse, error)
	ReplaceStaticSecret(identifier string, replacement conjurapi.StaticSecretReplacement) (*conjurapi.StaticSecretResponse, error)
}

// v2StaticVariableClient is the "variable set" client where the V2 static
// secret API is available. It sets values through PUT /secrets/static/<id>,
// keeping the variable's annotations and MIME type as v1 does. Values V2
// can't store as v1 would go to the v1 client it wraps.
type v2StaticVariableClient struct {
	variableSetClient
	v2      variableV2Setter
	account string
}

// v2BatchVariableClient is the "variable get" client where the V2 batch API is
// available. It fetches batches through POST /secrets/values and returns them
// as the v1 batch call does, so the command's output and errors stay the same.
// Everything else goes to the v1 client it wraps, including --version, which
// V2 has no equivalent of.
type v2BatchVariableClient struct {
	variableGetClient
	v2      variableV2Batcher
	account string
}

// variableGetClientFor returns the "variable get" client for config: the v1
// client with the V2 batch call where the backend has it (SaaS), otherwise the
// v1 client alone.
func variableGetClientFor(config conjurapi.Config, v1 variableGetClient, v2 variableV2Batcher) variableGetClient {
	if !capabilityAvailable(config, contract.CapabilityBatchRetrieveSecretsV2) {
		return v1
	}
	return v2BatchVariableClient{variableGetClient: v1, v2: v2, account: config.Account}
}

// RetrieveBatchSecretsSafe fetches ids through the V2 batch API and returns
// the values keyed by full variable ID, as the v1 call does. It leaves to v1
// the requests V2 refuses outright: IDs outside the data branch or under
// data/dynamic/.
func (c v2BatchVariableClient) RetrieveBatchSecretsSafe(ids []string) (map[string][]byte, error) {
	identifiers, ok := c.v2Identifiers(ids)
	if !ok {
		return c.variableGetClient.RetrieveBatchSecretsSafe(ids)
	}

	values := make(map[string][]byte, len(identifiers))
	for start := 0; start < len(identifiers); start += conjurapi.MaxSecretsInSingleBatch {
		chunk := identifiers[start:min(start+conjurapi.MaxSecretsInSingleBatch, len(identifiers))]
		resp, err := c.v2.BatchRetrieveSecretsSafe(chunk)
		if err != nil {
			return nil, err
		}
		if err := c.collect(chunk, resp.Secrets, values); err != nil {
			return nil, err
		}
	}
	return values, nil
}

// BatchRetrieveSecretsSafe passes a V2 batch request through, for variable
// get --status, which prints every variable's own status.
func (c v2BatchVariableClient) BatchRetrieveSecretsSafe(ids []string) (*conjurapi.BatchSecretResponse, error) {
	return c.v2.BatchRetrieveSecretsSafe(ids)
}

// v2Identifiers turns the IDs v1 accepts (name, variable:name or
// account:variable:name, with or without one leading "/") into the names V2
// takes, once each. ok is false when V2 can't answer the request as v1 would.
//
// Two IDs that name the same variable, such as data/x and
// conjur:variable:data/x, are sent once. v1 refuses them as duplicates; here
// the variable is fetched and printed once, as for any other ID.
func (c v2BatchVariableClient) v2Identifiers(ids []string) (identifiers []string, ok bool) {
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		identifier := v2Identifier(c.account, id)
		if !v2Addressable(identifier) {
			return nil, false
		}
		if seen[identifier] {
			continue
		}
		seen[identifier] = true
		identifiers = append(identifiers, identifier)
	}
	return identifiers, true
}

// collect adds the values of chunk, in request order, to values. V2 reports a
// failure per secret, while v1 fails the whole call, so the first failure is
// returned as the error v1 gives for it.
func (c v2BatchVariableClient) collect(chunk []string, secrets []conjurapi.SecretValue, values map[string][]byte) error {
	byID := make(map[string]conjurapi.SecretValue, len(secrets))
	for _, secret := range secrets {
		byID[secret.ID] = secret
	}
	for _, identifier := range chunk {
		secret := byID[identifier]
		if secret.Status != http.StatusOK {
			return c.v1Error(identifier, secret)
		}
		values[c.fullID(identifier)] = []byte(secret.Value)
	}
	return nil
}

// v1Error is the error v1 returns for a secret V2 didn't return. v1 reports
// an empty variable (V2's 204), and one left out of the response (Status 0),
// as not found, and gives no detail with a 403.
func (c v2BatchVariableClient) v1Error(identifier string, secret conjurapi.SecretValue) error {
	switch secret.Status {
	case http.StatusNotFound, http.StatusNoContent, 0:
		return &response.ConjurError{
			Code:    http.StatusNotFound,
			Message: statusLine(http.StatusNotFound),
			Details: &response.ConjurErrorDetails{
				Message: fmt.Sprintf("CONJ00076E Variable %s is empty or not found.", c.fullID(identifier)),
			},
		}
	case http.StatusForbidden:
		return &response.ConjurError{Code: http.StatusForbidden, Message: statusLine(http.StatusForbidden)}
	}
	err := &response.ConjurError{Code: secret.Status, Message: statusLine(secret.Status)}
	if secret.Description != "" {
		err.Details = &response.ConjurErrorDetails{Message: secret.Description}
	}
	return err
}

func (c v2BatchVariableClient) fullID(identifier string) string {
	return c.account + ":variable:" + identifier
}

// variableSetClientFor returns the "variable set" client for config: the v1
// client with the V2 set where the backend has it (SaaS), otherwise the v1
// client alone.
func variableSetClientFor(config conjurapi.Config, v1 variableSetClient, v2 variableV2Setter) variableSetClient {
	if !capabilityAvailable(config, contract.CapabilityStaticSecretV2) {
		return v1
	}
	return v2StaticVariableClient{variableSetClient: v1, v2: v2, account: config.Account}
}

// AddSecret sets the value of id through the V2 static secret API in two
// calls: it reads the variable (GET /secrets/static/<id>), then replaces it
// (PUT) with the same annotations and MIME type plus the new value. The PUT
// replaces the whole secret, so without the read it would remove them.
//
// It leaves to v1 what V2 would store differently:
//   - an empty value, which the server ignores, so nothing would be set;
//   - a value that isn't valid UTF-8, which JSON would corrupt;
//   - IDs outside the data branch or under data/dynamic/.
func (c v2StaticVariableClient) AddSecret(id string, value string) error {
	identifier := v2Identifier(c.account, id)
	if value == "" || !utf8.ValidString(value) || !v2Addressable(identifier) {
		return c.variableSetClient.AddSecret(id, value)
	}

	current, err := c.v2.GetStaticSecretDetails(identifier)
	if err != nil {
		return c.v1SetError(identifier, err)
	}
	_, err = c.v2.ReplaceStaticSecret(identifier, conjurapi.StaticSecretReplacement{
		Value:       value,
		MimeType:    current.MimeType,
		Annotations: current.Annotations,
	})
	if err != nil {
		return c.v1SetError(identifier, err)
	}
	return nil
}

// v1SetError gives a missing variable v1's message: V2 says "Secret ... not
// found" where v1 says "Variable ... not found". Other errors are returned as
// they are.
func (c v2StaticVariableClient) v1SetError(identifier string, err error) error {
	var conjurErr *response.ConjurError
	if !errors.As(err, &conjurErr) || conjurErr.Code != http.StatusNotFound {
		return err
	}
	// v1's error is the status line with the text in the details, which
	// ConjurError prints as "404 Not Found. <text>".
	return &response.ConjurError{
		Code:    http.StatusNotFound,
		Message: statusLine(http.StatusNotFound),
		Details: &response.ConjurErrorDetails{
			Message: fmt.Sprintf("Variable '%s' not found in account '%s'", identifier, c.account),
		},
	}
}

// v2Identifier is the name the V2 secret APIs take for a variable ID v1
// accepts: the account and kind are stripped (see variableIdentifier), and so
// is one leading "/", as the server does. v1 keeps that "/" in the name and
// answers 404, so "/data/x" fails on v1 and works here. Two leading slashes
// are left alone: the server refuses "//data/x", so it stays on v1.
func v2Identifier(account, id string) string {
	return strings.TrimPrefix(variableIdentifier(account, id), "/")
}

// v2Addressable reports whether the V2 secret APIs take identifier: it must be
// under data/ but not data/dynamic/.
func v2Addressable(identifier string) bool {
	return strings.HasPrefix(identifier, v2DataBranchPrefix) &&
		!strings.HasPrefix(identifier, v2DynamicBranchPrefix)
}

// variableIdentifier strips the account and kind from a variable ID the way
// the SDK's v1 calls read it (conjurapi's makeFullID): "account:variable:"
// and "variable:" are prefixes, and any other colon is part of the name.
func variableIdentifier(account, id string) string {
	tokens := strings.SplitN(id, ":", 3)
	switch {
	case len(tokens) == 3 && tokens[0] == account && tokens[1] == "variable":
		return tokens[2]
	case len(tokens) == 2 && tokens[0] == "variable":
		return tokens[1]
	}
	return id
}

// statusLine is an HTTP status as net/http writes it, e.g. "404 Not Found",
// which is the message v1 errors carry.
func statusLine(code int) string {
	return fmt.Sprintf("%d %s", code, http.StatusText(code))
}

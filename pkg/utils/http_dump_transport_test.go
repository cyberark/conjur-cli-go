package utils

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestDumpTransport(t *testing.T) {
	reqTestCases := []struct {
		description string
		path        string
		headers     map[string]string
		body        string
		assert      func(t *testing.T, req *http.Request, dump string)
	}{
		{
			description: "Only Authz header is redacted",
			headers: map[string]string{
				"Authorization": "some-token",
				"Other-Header":  "other-value",
			},
			assert: func(t *testing.T, req *http.Request, dump string) {
				assert.NotContains(t, dump, "some-token")
				assert.Contains(t, dump, "other-value")

				assert.Equal(t, req.Header.Get("Authorization"), "some-token")
				assert.Equal(t, req.Header.Get("Other-Header"), "other-value")
			},
		},
		{
			description: "Request body is redacted on authentication requests",
			// Specifically, ensure that if the request also contains "issuer/", it is
			// still redacted.
			path: "/authn-xyz/account/login/host/issuers/authenticate",
			body: "some-body",
			assert: func(t *testing.T, req *http.Request, dump string) {
				assert.Contains(t, dump, redactedString)
				assert.NotContains(t, dump, "some-body")

				reqBody, err := io.ReadAll(req.Body)
				assert.Nil(t, err)
				assert.Equal(t, string(reqBody), "some-body")
			},
		},
		{
			description: "Issuer request is redacted even when the issuer id contains workloads",
			path:        "/issuers/conjur/workloads-aws",
			body:        `{ "data": { "secret_access_key": "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY" } }`,
			assert: func(t *testing.T, req *http.Request, dump string) {
				assert.Contains(t, dump, redactedString)
				assert.NotContains(t, dump, `wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY`)
			},
		},
		{
			description: "Request body is redacted on v1 variable set requests",
			path:        "/api/secrets/conjur/variable/data%2Fapp%2Fdb",
			body:        "s3cr3t-value",
			assert: func(t *testing.T, req *http.Request, dump string) {
				assert.Contains(t, dump, redactedString)
				assert.NotContains(t, dump, "s3cr3t-value")

				reqBody, err := io.ReadAll(req.Body)
				assert.Nil(t, err)
				assert.Equal(t, "s3cr3t-value", string(reqBody))
			},
		},
		{
			description: "Request body is redacted on static secret requests",
			path:        "/api/secrets/static",
			body:        `{"branch":"/data/app","name":"db","value":"s3cr3t-value"}`,
			assert: func(t *testing.T, req *http.Request, dump string) {
				assert.Contains(t, dump, redactedString)
				assert.NotContains(t, dump, "s3cr3t-value")

				reqBody, err := io.ReadAll(req.Body)
				assert.Nil(t, err)
				assert.Contains(t, string(reqBody), "s3cr3t-value")
			},
		},
		{
			description: "Request body is maintained on other secrets requests",
			path:        "/api/secrets/conjur/variablex",
			body:        "some-body",
			assert: func(t *testing.T, req *http.Request, dump string) {
				assert.Contains(t, dump, "some-body")
			},
		},
		{
			description: "Request body is redacted on issuer request with the data key",
			path:        "/issuers/create",
			body:        `{ "data": { "secret_access_key": "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY" } }`,
			assert: func(t *testing.T, req *http.Request, dump string) {
				assert.Contains(t, dump, redactedString)
				assert.NotContains(t, dump, `wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY`)

				reqBody, err := io.ReadAll(req.Body)
				assert.Nil(t, err)
				assert.Equal(t, string(reqBody), `{ "data": { "secret_access_key": "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY" } }`)
			},
		},
		{
			description: "Request body is maintained  on issuer requests without the data key",
			path:        "/issuers/update",
			body:        `{ "id": test-id", "max_ttl": 3001}`,
			assert: func(t *testing.T, req *http.Request, dump string) {
				assert.Contains(t, dump, `{ "id": test-id", "max_ttl": 3001}`)
			},
		},
		{
			description: "Request body is redacted on SWA requests",
			path:        "/api/swa/servers",
			body:        `{"name":"srv","authentication":{"data":"sensitive-material"}}`,
			assert: func(t *testing.T, req *http.Request, dump string) {
				assert.Contains(t, dump, redactedString)
				assert.NotContains(t, dump, "sensitive-material")

				reqBody, err := io.ReadAll(req.Body)
				assert.Nil(t, err)
				assert.Equal(t, `{"name":"srv","authentication":{"data":"sensitive-material"}}`, string(reqBody))
			},
		},
		{
			description: "Request body is redacted on workload requests carrying a value",
			path:        "/api/workloads/data%2Fapp",
			body:        `{"authn_descriptors":[{"type":"api_key","data":{"value":"wl-api-key-value"}}]}`,
			assert: func(t *testing.T, req *http.Request, dump string) {
				assert.Contains(t, dump, redactedString)
				assert.NotContains(t, dump, "wl-api-key-value")

				reqBody, err := io.ReadAll(req.Body)
				assert.Nil(t, err)
				assert.Contains(t, string(reqBody), "wl-api-key-value")
			},
		},
		{
			description: "Request body is maintained on workload requests without a value",
			path:        "/api/workloads",
			body:        `{"name":"app","authn_descriptors":[{"type":"api_key"}]}`,
			assert: func(t *testing.T, req *http.Request, dump string) {
				assert.Contains(t, dump, `{"name":"app","authn_descriptors":[{"type":"api_key"}]}`)
			},
		},
		{
			description: "Request body is maintained on other requests",
			body:        "some-body",
			assert: func(t *testing.T, req *http.Request, dump string) {
				assert.Contains(t, dump, "some-body")
			},
		},
	}

	for _, tc := range reqTestCases {
		t.Run(tc.description, func(t *testing.T) {
			req, err := http.NewRequest(
				"POST",
				fmt.Sprintf("http://somehost.com%s", tc.path),
				bytes.NewBuffer([]byte(tc.body)),
			)
			assert.Nil(t, err)
			for k, v := range tc.headers {
				req.Header.Add(k, v)
			}

			dump := NewDumpTransport(nil, nil).dumpRequest(req)
			tc.assert(t, req, string(dump))
		})
	}

	respTestCases := []struct {
		description string
		body        string
		path        string
		query       string
		assert      func(t *testing.T, res *http.Response, dump string)
	}{
		{
			description: "Body is redacted if it contains a Conjur token",
			body:        "{\"protected\":\"abcde\",\"payload\":\"fghijk\",\"signature\":\"lmnop\"}",
			assert: func(t *testing.T, res *http.Response, dump string) {
				assert.Contains(t, dump, redactedString)
				assert.NotContains(t, dump, "{\"protected\":\"abcde\",\"payload\":\"fghijk\",\"signature\":\"lmnop\"}")

				reqBody, err := io.ReadAll(res.Body)
				assert.Nil(t, err)
				assert.Contains(t, string(reqBody), "{\"protected\":\"abcde\",\"payload\":\"fghijk\",\"signature\":\"lmnop\"}")
			},
		},
		{
			description: "Body is redacted if part of identity flow",
			path:        "/Security/StartAuthentication",
			body:        "{\"some\":\"body\"}",
			assert: func(t *testing.T, res *http.Response, dump string) {
				assert.Contains(t, dump, redactedString)
			},
		},
		{
			description: "Body is redacted on SWA responses",
			path:        "/api/swa/servers/srv",
			body:        `{"name":"srv","authentication":{"data":"sensitive-material"}}`,
			assert: func(t *testing.T, res *http.Response, dump string) {
				assert.Contains(t, dump, redactedString)
				assert.NotContains(t, dump, "sensitive-material")

				body, err := io.ReadAll(res.Body)
				assert.Nil(t, err)
				assert.Contains(t, string(body), "sensitive-material")
			},
		},
		{
			description: "Body is redacted on workload responses carrying a value",
			path:        "/api/workloads",
			body:        `{"name":"app","authn_descriptors":[{"type":"api_key","data":{"value": "wl-api-key-value"}}]}`,
			assert: func(t *testing.T, res *http.Response, dump string) {
				assert.Contains(t, dump, redactedString)
				assert.NotContains(t, dump, "wl-api-key-value")

				body, err := io.ReadAll(res.Body)
				assert.Nil(t, err)
				assert.Contains(t, string(body), "wl-api-key-value")
			},
		},
		{
			description: "Body is maintained on workload responses without a value",
			path:        "/api/workloads/data%2Fapp",
			body:        `{"name":"app","authn_descriptors":[{"type":"api_key"}]}`,
			assert: func(t *testing.T, res *http.Response, dump string) {
				assert.Contains(t, dump, `"authn_descriptors":[{"type":"api_key"}]`)
			},
		},
		{
			description: "Token is redacted on authn responses whose login contains /workloads",
			path:        "/authn-jwt/workloads-gh/conjur/host%2Fdata%2Fworkloads%2Fapp/authenticate",
			body:        `{"protected":"p","payload":"secret-payload","signature":"s"}`,
			assert: func(t *testing.T, res *http.Response, dump string) {
				assert.Contains(t, dump, redactedString)
				assert.NotContains(t, dump, "secret-payload")
			},
		},
		{
			description: "Token is redacted on authn responses with an unescaped /workloads login",
			path:        "/authn/conjur/login/host/data/workloads/app",
			body:        `{"protected":"p","payload":"secret-payload","signature":"s"}`,
			assert: func(t *testing.T, res *http.Response, dump string) {
				assert.NotContains(t, dump, "secret-payload")
			},
		},
		{
			description: "Body is redacted on static secret responses",
			path:        "/api/secrets/static/data/app/db",
			body:        `{"branch":"/data/app","name":"db","value":"s3cr3t-value"}`,
			assert: func(t *testing.T, res *http.Response, dump string) {
				assert.Contains(t, dump, redactedString)
				assert.NotContains(t, dump, "s3cr3t-value")
			},
		},
		{
			description: "Body is redacted on v1 variable get responses",
			path:        "/api/secrets/conjur/variable/data/app/db",
			body:        "s3cr3t-value",
			assert: func(t *testing.T, res *http.Response, dump string) {
				assert.Contains(t, dump, redactedString)
				assert.NotContains(t, dump, "s3cr3t-value")

				body, err := io.ReadAll(res.Body)
				assert.Nil(t, err)
				assert.Equal(t, "s3cr3t-value", string(body))
			},
		},
		{
			description: "Body is redacted on v1 batch variable responses",
			path:        "/api/secrets",
			query:       "variable_ids=conjur%3Avariable%3Adata%2Fapp%2Fdb",
			body:        `{"conjur:variable:data/app/db":"s3cr3t-value"}`,
			assert: func(t *testing.T, res *http.Response, dump string) {
				assert.Contains(t, dump, redactedString)
				assert.NotContains(t, dump, "s3cr3t-value")
			},
		},
		{
			description: "Body is redacted on v1 batch variable responses with a trailing slash",
			path:        "/api/secrets/",
			query:       "variable_ids=conjur%3Avariable%3Adata%2Fapp%2Fdb",
			body:        `{"conjur:variable:data/app/db":"czNjcjN0LXZhbHVl"}`,
			assert: func(t *testing.T, res *http.Response, dump string) {
				assert.Contains(t, dump, redactedString)
				assert.NotContains(t, dump, "czNjcjN0LXZhbHVl")
			},
		},
		{
			description: "Body is maintained on /secrets responses without variable_ids",
			path:        "/api/secrets/",
			body:        `{"secrets":[{"id":"data/app/db"}]}`,
			assert: func(t *testing.T, res *http.Response, dump string) {
				assert.Contains(t, dump, `{"secrets":[{"id":"data/app/db"}]}`)
			},
		},
		{
			description: "Body is maintained on other responses ending in /secrets",
			path:        "/api/safes/managed/app/secrets",
			body:        `{"secrets":[{"name":"db"}]}`,
			assert: func(t *testing.T, res *http.Response, dump string) {
				assert.Contains(t, dump, `{"secrets":[{"name":"db"}]}`)
			},
		},
		{
			description: "Body is redacted on V2 batch secrets responses",
			path:        "/api/secrets/values",
			body:        `{"secrets":[{"id":"data/x","value":"s3cr3t-value","status":200}]}`,
			assert: func(t *testing.T, res *http.Response, dump string) {
				assert.Contains(t, dump, redactedString)
				assert.NotContains(t, dump, "s3cr3t-value")

				body, err := io.ReadAll(res.Body)
				assert.Nil(t, err)
				assert.Contains(t, string(body), "s3cr3t-value")
			},
		},
		{
			description: "Body is redacted on V2 batch secrets responses with an account",
			path:        "/secrets/myaccount/values",
			body:        `{"secrets":[{"id":"data/x","value":"s3cr3t-value","status":200}]}`,
			assert: func(t *testing.T, res *http.Response, dump string) {
				assert.Contains(t, dump, redactedString)
				assert.NotContains(t, dump, "s3cr3t-value")
			},
		},
		{
			description: "Body is maintained otherwise",
			body:        "some-body",
			assert: func(t *testing.T, res *http.Response, dump string) {
				assert.Contains(t, dump, "some-body")
			},
		},
	}

	for _, tc := range respTestCases {
		t.Run(tc.description, func(t *testing.T) {
			resp := http.Response{
				Body:    io.NopCloser(bytes.NewBufferString(tc.body)),
				Request: &http.Request{URL: &url.URL{Path: tc.path, RawQuery: tc.query}},
			}

			dump := NewDumpTransport(nil, nil).dumpResponse(&resp)
			tc.assert(t, &resp, string(dump))
		})
	}
}

func Test_redactCookies(t *testing.T) {
	tests := []struct {
		name    string
		headers http.Header
	}{{
		"empty",
		http.Header{},
	}, {
		"No Set-Cookie header",
		http.Header{"Some-Header": []string{"some-value"}},
	}, {
		"With Set-Cookie header",
		http.Header{
			"Set-Cookie":  []string{"some-cookie=some-value; Path=/; HttpOnly"},
			"Some-Header": []string{"some-value"},
		}}, {
		"Multiple Set-Cookie headers",
		http.Header{
			"Set-Cookie":  []string{"cookie1=value1; Path=/; HttpOnly", "cookie2=value2; Path=/; HttpOnly"},
			"Some-Header": []string{"some-value"},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := &http.Response{}
			res.Header = tt.headers
			cleanup := redactCookies(res)
			if len(tt.headers.Values(setCookieHeader)) == 0 {
				assert.Empty(t, res.Header.Values(setCookieHeader))
			} else {
				assert.Equal(t, res.Header.Get(setCookieHeader), redactedString)
			}
			cleanup()
			assert.Equal(t, tt.headers, res.Header)
		})
	}
}

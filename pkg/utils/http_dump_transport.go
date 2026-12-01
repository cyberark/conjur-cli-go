package utils

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"regexp"
	"strings"
)

const (
	redactedString  = "[REDACTED]"
	setCookieHeader = "Set-Cookie"
)

var (
	// v1VariablePath matches the v1 single-variable route,
	// /secrets/{account}/variable/{id}: a set sends the value and a get
	// returns it.
	v1VariablePath = regexp.MustCompile(`/secrets/[^/]+/variable/.+$`)

	// v1BatchVariablesPath matches the v1 batch route, GET
	// /secrets/?variable_ids=... (the SDK sends the trailing "/"), which
	// returns the values.
	v1BatchVariablesPath = regexp.MustCompile(`/secrets/?$`)

	// v2BatchSecretsPath matches the V2 batch secrets route, POST /secrets/values
	// (or /secrets/{account}/values), whose responses carry secret values.
	v2BatchSecretsPath = regexp.MustCompile(`/secrets/(?:[^/]+/)?values$`)
)

type dumpTransport struct {
	roundTripper http.RoundTripper
	logRequest   func([]byte)
	logResponse  func([]byte)
}

// isV1VariableValueURL reports whether u is a v1 route whose request or
// response carries variable values: the single-variable route, or the batch
// route with its variable_ids query.
func isV1VariableValueURL(u *url.URL) bool {
	if u == nil {
		return false
	}
	if v1VariablePath.MatchString(u.Path) {
		return true
	}
	return v1BatchVariablesPath.MatchString(u.Path) && u.Query().Has("variable_ids")
}

// redactAuthz purges Authorization headers from a given request,
// and returns a function to restore them.
func redactAuthz(req *http.Request) (restore func()) {
	restore = func() {}

	origAuthz := req.Header.Get("Authorization")
	if origAuthz != "" {
		req.Header.Set("Authorization", redactedString)
		restore = func() {
			req.Header.Set("Authorization", origAuthz)
		}
	}

	return
}

// redactCookies purges all headers from a given response,
// and returns a function to restore them.
func redactCookies(res *http.Response) func() {
	if len(res.Header.Values(setCookieHeader)) == 0 {
		return func() {}
	}

	restore := func() {
		origCookies := res.Header.Values(setCookieHeader)
		for _, c := range origCookies {
			res.Header.Add(setCookieHeader, c)
		}
	}
	res.Header.Set(setCookieHeader, redactedString)

	return restore
}

// bodyMatch determines whether a given ReadCloser should be redacted
// given a RegEx, and returns a copy of the ReadCloser.
func bodyMatch(rc io.ReadCloser, rx *regexp.Regexp) (bool, io.ReadCloser, error) {
	if rc == nil || rc == http.NoBody {
		return true, http.NoBody, nil
	}

	var content bytes.Buffer
	if _, err := content.ReadFrom(rc); err != nil {
		return false, rc, err
	}
	if err := rc.Close(); err != nil {
		return false, rc, err
	}

	return rx.Match(content.Bytes()), io.NopCloser(&content), nil
}

// redactBody replaces a given ReadCloser with a redacted one if it
// is found to match the given RegEx, and returns a function to
// restore the ReadCloser.
func redactBody(rc *io.ReadCloser, contentLen *int64, rx *regexp.Regexp) (restore func()) {
	restore = func() {}

	redact, origBody, _ := bodyMatch(*rc, rx)

	if redact {
		origLength := *contentLen

		redactedReader := io.NopCloser(strings.NewReader(redactedString))
		*rc = redactedReader
		*contentLen = int64(len(redactedString))

		restore = func() {
			*rc = origBody
			*contentLen = origLength
		}
	} else {
		*rc = origBody
	}

	return
}

// isWorkloadsPath reports whether a URL path targets the workloads API.
// It matches on the path prefix only: a substring match would also hit
// authentication URLs whose login or service id contains "/workloads".
func isWorkloadsPath(path string) bool {
	const prefix = "/api/workloads"
	if !strings.HasPrefix(path, prefix) {
		return false
	}
	rest := path[len(prefix):]
	return rest == "" || rest[0] == '/'
}

// dumpRequest logs the contents of a given HTTP request, but first:
// 1. sanitizes the Authorization header
// 2. sanitizes the request body if the request is for authentication
func (d *dumpTransport) dumpRequest(req *http.Request) []byte {
	restoreAuthz := redactAuthz(req)
	defer restoreAuthz()

	rx := ""

	// IMPORTANT:
	// Setting the regex to redact the request body most proceed from the most
	// specific regex to the most generic one.
	//
	// This is to ensure the regex can't become more specific in a later
	// condition, potentially cancelling a redaction determined by an earlier
	// condition.

	// We redact any issuers request with a data key
	if strings.Contains(req.URL.Path, "/issuers") {
		rx = `"data":`
	}

	// We redact any workload request carrying a value: an api_key
	// descriptor's API key travels in its data. Requests under
	// /authn-descriptors also match the /authn rule below, which redacts the
	// whole body
	if isWorkloadsPath(req.URL.Path) {
		rx = `"value"\s*:`
	}

	// We redact any SWA request: server authentication data and other
	// workload-access configuration travel in these bodies
	if strings.Contains(req.URL.Path, "/api/swa/") {
		rx = ".*"
	}

	// We redact any v1 variable request: a set carries the value
	if isV1VariableValueURL(req.URL) {
		rx = ".*"
	}

	// We redact any static secret request: a create carries the value
	if strings.Contains(req.URL.Path, "/secrets/static") {
		rx = ".*"
	}

	// We redact any request for authorization, regardless of the body content
	if strings.Contains(req.URL.Path, "/authn") {
		rx = ".*"
	}

	// We redact any request for authorization with identity, regardless of the body content
	if strings.Contains(req.URL.Path, "/Security/") {
		rx = ".*"
	}

	if rx != "" {
		restoreBody := redactBody(
			&req.Body,
			&req.ContentLength,
			regexp.MustCompile(rx),
		)
		defer restoreBody()
	}

	dump, _ := httputil.DumpRequestOut(req, true)
	return dump
}

// dumpResponse logs the contents of a given HTTP response, but first
// sanitizes the response body if it includes a Conjur token.
func (d *dumpTransport) dumpResponse(res *http.Response) []byte {
	tokenRx := "{\"protected\":\".*\",\"payload\":\".*\",\"signature\":\".*\"}"
	rx := tokenRx

	// We redact any workload response carrying a value: the server returns
	// an api_key descriptor's API key in its data on create and update
	if res.Request != nil &&
		res.Request.URL != nil &&
		isWorkloadsPath(res.Request.URL.Path) {
		// Keep the token pattern so a token is never printed, even if a
		// login happens to look like a workloads path.
		rx = `"value"\s*:|` + tokenRx
	}

	// We redact any SWA response body
	if res.Request != nil &&
		res.Request.URL != nil &&
		strings.Contains(res.Request.URL.Path, "/api/swa/") {
		rx = ".*"
	}

	// We redact any V2 batch secrets response body: it holds the values
	if res.Request != nil &&
		res.Request.URL != nil &&
		v2BatchSecretsPath.MatchString(res.Request.URL.Path) {
		rx = ".*"
	}

	// We redact any v1 variable response body: a get returns the values
	if res.Request != nil && isV1VariableValueURL(res.Request.URL) {
		rx = ".*"
	}

	// We redact any static secret response body: it may echo the value
	if res.Request != nil &&
		res.Request.URL != nil &&
		strings.Contains(res.Request.URL.Path, "/secrets/static") {
		rx = ".*"
	}

	// We redact any response and cookies for authorization with identity flow
	if res.Request != nil &&
		res.Request.URL != nil &&
		strings.Contains(res.Request.URL.Path, "/Security/") {
		rx = ".*"
		restoreCookies := redactCookies(res)
		defer restoreCookies()
	}

	restoreBody := redactBody(
		&res.Body,
		&res.ContentLength,
		regexp.MustCompile(rx),
	)
	defer restoreBody()

	dump, _ := httputil.DumpResponse(res, true)
	return dump
}

func (d *dumpTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	dump := d.dumpRequest(req)
	if d.logRequest != nil {
		d.logRequest(dump)
	}

	res, err := d.roundTripper.RoundTrip(req)
	if err != nil {
		if d.logResponse != nil {
			d.logResponse([]byte(err.Error()))
		}
		return res, err
	}

	dump = d.dumpResponse(res)
	if d.logResponse != nil {
		d.logResponse(dump)
	}

	return res, err
}

// NewDumpTransport creates a RoundTripper that can log the dumps of requests and responses
func NewDumpTransport(roundTripper http.RoundTripper, logFunc func([]byte)) *dumpTransport {
	if roundTripper == nil {
		roundTripper = http.DefaultTransport
	}

	return &dumpTransport{
		roundTripper: roundTripper,
		logRequest:   logFunc,
		logResponse:  logFunc,
	}
}

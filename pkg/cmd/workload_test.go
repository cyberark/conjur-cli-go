package cmd

import (
	"encoding/json"
	"errors"
	"testing"

	api "github.com/cyberark/conjur-api-go/conjurapi"
	"github.com/cyberark/conjur-api-go/conjurapi/contract"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type mockWorkloadClient struct {
	t                     *testing.T
	createWorkload        func(api.Workload) ([]byte, error)
	getWorkload           func(string) (*api.Workload, error)
	listWorkloads         func(*api.WorkloadFilter) (*api.WorkloadListResponse, error)
	updateWorkload        func(string, api.WorkloadFields) (*api.Workload, error)
	deleteWorkload        func(string) ([]byte, error)
	listAuthnDescriptors  func(string) (*api.AuthnDescriptorListResponse, error)
	deleteAuthnDescriptor func(string, api.AuthnDescriptor) error
	addAuthnDescriptor    func(string, api.AuthnDescriptor) (*api.AuthnDescriptor, error)
}

// sampleDescriptor is the one descriptor most tests' workload has.
var sampleDescriptor = api.AuthnDescriptor{Type: "jwt", ServiceID: "k8s"}

// allWorkloadCommands is every workload command with the arguments and
// flags it needs to get past input validation.
var allWorkloadCommands = [][]string{
	{"create", "data/my-app"},
	{"get", "data/my-app"},
	{"list"},
	{"update", "data/my-app", "--data", `{"annotations": {"team": "x"}}`},
	{"delete", "data/my-app"},
	{"authn-descriptor", "add", "data/my-app", "--type", "api_key"},
	{"authn-descriptor", "remove", "data/my-app", "--type", "api_key"},
	{"authn-descriptor", "list", "data/my-app"},
}

// workloadAPIKey is the API key a fake server returns in an api_key
// descriptor's data, as the real one does when the descriptor is added.
const workloadAPIKey = "fake-api-key-for-tests-only"

func (m mockWorkloadClient) CreateWorkload(w api.Workload) ([]byte, error) {
	if m.createWorkload == nil {
		m.t.Fatal("unexpected CreateWorkload call")
	}
	return m.createWorkload(w)
}

func (m mockWorkloadClient) GetWorkload(id string) (*api.Workload, error) {
	if m.getWorkload == nil {
		m.t.Fatal("unexpected GetWorkload call")
	}
	return m.getWorkload(id)
}

func (m mockWorkloadClient) ListWorkloads(filter *api.WorkloadFilter) (*api.WorkloadListResponse, error) {
	if m.listWorkloads == nil {
		m.t.Fatal("unexpected ListWorkloads call")
	}
	return m.listWorkloads(filter)
}

func (m mockWorkloadClient) UpdateWorkload(id string, update api.WorkloadFields) (*api.Workload, error) {
	if m.updateWorkload == nil {
		m.t.Fatal("unexpected UpdateWorkload call")
	}
	return m.updateWorkload(id, update)
}

func (m mockWorkloadClient) DeleteWorkload(id string) ([]byte, error) {
	if m.deleteWorkload == nil {
		m.t.Fatal("unexpected DeleteWorkload call")
	}
	return m.deleteWorkload(id)
}

func (m mockWorkloadClient) ListAuthnDescriptors(id string) (*api.AuthnDescriptorListResponse, error) {
	if m.listAuthnDescriptors == nil {
		m.t.Fatal("unexpected ListAuthnDescriptors call")
	}
	return m.listAuthnDescriptors(id)
}

func (m mockWorkloadClient) AddAuthnDescriptor(id string, d api.AuthnDescriptor) (*api.AuthnDescriptor, error) {
	if m.addAuthnDescriptor == nil {
		m.t.Fatal("unexpected AddAuthnDescriptor call")
	}
	return m.addAuthnDescriptor(id, d)
}

func (m mockWorkloadClient) DeleteAuthnDescriptor(id string, d api.AuthnDescriptor) error {
	if m.deleteAuthnDescriptor == nil {
		m.t.Fatal("unexpected DeleteAuthnDescriptor call")
	}
	return m.deleteAuthnDescriptor(id, d)
}

// withWorkloadPlatform points the platform gate at a SaaS or Self-Hosted
// profile for the duration of the test.
func withWorkloadPlatform(t *testing.T, saas bool) {
	t.Helper()
	orig := workloadConfig
	t.Cleanup(func() { workloadConfig = orig })
	environment := api.EnvironmentSH
	if saas {
		environment = api.EnvironmentSaaS
	}
	workloadConfig = func() (api.Config, error) {
		return api.Config{ApplianceURL: "https://example.secretsmgr.cyberark.cloud/api", Account: "conjur", Environment: environment}, nil
	}
}

// runWorkloadCmd runs `conjur workload <args...>` against client on a SaaS
// profile.
func runWorkloadCmd(t *testing.T, client mockWorkloadClient, args ...string) (string, string, error) {
	t.Helper()
	withWorkloadPlatform(t, true)
	client.t = t
	cmd := newWorkloadCommand(func(*cobra.Command) (workloadClient, error) { return client, nil })
	return executeCommandForTest(t, cmd, append([]string{"workload"}, args...)...)
}

func sampleWorkload() *api.Workload {
	return &api.Workload{
		Name:        "my-app",
		Branch:      "data/apps",
		Type:        "other",
		Annotations: map[string]string{"team": "payments"},
		CreatedAt:   "2026-10-15T10:00:00Z",
	}
}

// descriptorList serves descriptors as ListAuthnDescriptors would.
func descriptorList(descriptors ...api.AuthnDescriptor) func(string) (*api.AuthnDescriptorListResponse, error) {
	return func(string) (*api.AuthnDescriptorListResponse, error) {
		return &api.AuthnDescriptorListResponse{AuthnDescriptors: descriptors, Count: len(descriptors)}, nil
	}
}

func TestWorkloadCreate(t *testing.T) {
	t.Run("splits the ID into branch and name and shows the created workload", func(t *testing.T) {
		var sent api.Workload
		client := mockWorkloadClient{
			createWorkload: func(w api.Workload) ([]byte, error) {
				sent = w
				return json.Marshal(sampleWorkload())
			},
		}

		stdout, _, err := runWorkloadCmd(t, client, "create", "data/apps/my-app",
			"--data", `{"type": "kubernetes", "subtype": "eks", "annotations": {"team": "payments"}}`)
		require.NoError(t, err)

		assert.Equal(t, api.Workload{Name: "my-app", Branch: "data/apps", Type: "kubernetes", Subtype: "eks", Annotations: map[string]string{"team": "payments"}}, sent)
		assert.Contains(t, stdout, "my-app")
		assert.Contains(t, stdout, "data/apps")
		assert.NotContains(t, stdout, "{", "default output is the describe report, not JSON")
	})

	t.Run("--data is optional", func(t *testing.T) {
		var sent api.Workload
		client := mockWorkloadClient{
			createWorkload: func(w api.Workload) ([]byte, error) {
				sent = w
				return json.Marshal(sampleWorkload())
			},
		}

		_, _, err := runWorkloadCmd(t, client, "create", "data/apps/my-app")
		require.NoError(t, err)
		assert.Equal(t, api.Workload{Name: "my-app", Branch: "data/apps"}, sent)
	})

	t.Run("--output json emits the workload", func(t *testing.T) {
		client := mockWorkloadClient{
			createWorkload: func(api.Workload) ([]byte, error) { return json.Marshal(sampleWorkload()) },
		}

		stdout, _, err := runWorkloadCmd(t, client, "create", "data/apps/my-app", "--output", "json")
		require.NoError(t, err)

		var got api.Workload
		require.NoError(t, json.Unmarshal([]byte(stdout), &got))
		assert.Equal(t, *sampleWorkload(), got)
	})

	t.Run("shows the server-set attributes from the create response", func(t *testing.T) {
		client := mockWorkloadClient{
			createWorkload: func(api.Workload) ([]byte, error) { return json.Marshal(sampleWorkload()) },
		}

		stdout, _, err := runWorkloadCmd(t, client, "create", "data/apps/my-app", "--json")
		require.NoError(t, err)
		assert.Contains(t, stdout, `"created_at": "2026-10-15T10:00:00Z"`)
	})

	t.Run("reports a create response it can't read instead of reading the workload back", func(t *testing.T) {
		client := mockWorkloadClient{
			createWorkload: func(api.Workload) ([]byte, error) { return []byte("not json"), nil },
		}

		_, _, err := runWorkloadCmd(t, client, "create", "data/apps/my-app")
		assert.ErrorContains(t, err, `workload "data/apps/my-app" was created, but the response couldn't be read`)
	})

	preflight := []struct {
		name    string
		args    []string
		wantErr string
	}{
		{
			name:    "an ID with no branch",
			args:    []string{"create", "my-app"},
			wantErr: `invalid workload-id "my-app": it has no branch. Pass the fully-qualified ID <branch>/<name>, e.g. data/my-app`,
		},
		{
			name:    "an ID with an empty segment",
			args:    []string{"create", "data//my-app"},
			wantErr: `invalid workload-id "data//my-app"`,
		},
		{
			name:    "authn descriptors",
			args:    []string{"create", "data/my-app", "--data", `{"authn_descriptors": [{"type": "api_key"}]}`},
			wantErr: `invalid --data: "authn_descriptors" can't be set on create; add them afterwards with 'conjur workload authn-descriptor add'`,
		},
		{
			name:    "a name that disagrees with the ID",
			args:    []string{"create", "data/my-app", "--data", `{"name": "other"}`},
			wantErr: `conflicting name: --data sets "name" to "other", but workload-id "data/my-app" names "my-app"`,
		},
		{
			name:    "a branch that disagrees with the ID",
			args:    []string{"create", "data/my-app", "--data", `{"branch": "data/other"}`},
			wantErr: `conflicting branch: --data sets "branch" to "data/other", but workload-id "data/my-app" is in branch "data"`,
		},
		{
			name:    "a misspelled field",
			args:    []string{"create", "data/my-app", "--data", `{"annotation": {"team": "x"}}`},
			wantErr: `failed to parse --data JSON: json: unknown field "annotation"`,
		},
		{
			name:    "a field the published API doesn't have",
			args:    []string{"create", "data/my-app", "--data", `{"restricted_to": ["10.0.0.0/24"]}`},
			wantErr: `failed to parse --data JSON: json: unknown field "restricted_to"`,
		},
		{
			name:    "a server-set field",
			args:    []string{"create", "data/my-app", "--data", `{"created_at": "2026-10-15T10:00:00Z"}`},
			wantErr: `invalid --data: "created_at" is set by the server`,
		},
	}
	for _, tc := range preflight {
		t.Run("rejects "+tc.name+" before calling the API", func(t *testing.T) {
			_, _, err := runWorkloadCmd(t, mockWorkloadClient{}, tc.args...)
			assert.ErrorContains(t, err, tc.wantErr)
		})
	}
}

func TestWorkloadGet(t *testing.T) {
	client := mockWorkloadClient{
		getWorkload: func(id string) (*api.Workload, error) {
			assert.Equal(t, "data/apps/my-app", id)
			return sampleWorkload(), nil
		},
	}

	t.Run("default output is the describe report", func(t *testing.T) {
		stdout, _, err := runWorkloadCmd(t, client, "get", "data/apps/my-app")
		require.NoError(t, err)
		assert.Contains(t, stdout, "my-app")
		assert.Contains(t, stdout, "payments")
		assert.NotContains(t, stdout, "{")
	})

	t.Run("--output json emits the workload", func(t *testing.T) {
		stdout, _, err := runWorkloadCmd(t, client, "get", "data/apps/my-app", "--output", "json")
		require.NoError(t, err)
		var got api.Workload
		require.NoError(t, json.Unmarshal([]byte(stdout), &got))
		assert.Equal(t, *sampleWorkload(), got)
	})

	t.Run("API errors pass through", func(t *testing.T) {
		failing := mockWorkloadClient{getWorkload: func(string) (*api.Workload, error) { return nil, errors.New("404 Not Found") }}
		_, _, err := runWorkloadCmd(t, failing, "get", "data/apps/my-app")
		assert.EqualError(t, err, "404 Not Found")
	})
}

// pagedWorkloads serves n workloads as ListWorkloads would, capping each
// page at serverCap regardless of the limit asked for.
func pagedWorkloads(n, serverCap int, calls *int) func(*api.WorkloadFilter) (*api.WorkloadListResponse, error) {
	return func(filter *api.WorkloadFilter) (*api.WorkloadListResponse, error) {
		*calls++
		end := min(filter.Offset+min(filter.Limit, serverCap), n)
		workloads := []api.Workload{}
		for i := filter.Offset; i < end; i++ {
			workloads = append(workloads, api.Workload{Name: "app-" + string(rune('a'+i%26)), Branch: "data"})
		}
		return &api.WorkloadListResponse{Workloads: workloads, Count: n}, nil
	}
}

func TestWorkloadList(t *testing.T) {
	t.Run("default output is a plain table", func(t *testing.T) {
		calls := 0
		stdout, _, err := runWorkloadCmd(t, mockWorkloadClient{listWorkloads: pagedWorkloads(2, 100, &calls)}, "list")
		require.NoError(t, err)
		assert.Contains(t, stdout, "app-a")
		assert.Contains(t, stdout, "app-b")
		assert.NotContains(t, stdout, "{")
	})

	t.Run("--output json emits every workload", func(t *testing.T) {
		calls := 0
		stdout, _, err := runWorkloadCmd(t, mockWorkloadClient{listWorkloads: pagedWorkloads(2, 100, &calls)}, "list", "--output", "json")
		require.NoError(t, err)
		var got []api.Workload
		require.NoError(t, json.Unmarshal([]byte(stdout), &got))
		assert.Len(t, got, 2)
	})

	t.Run("fills pages the server caps below the page size instead of truncating", func(t *testing.T) {
		calls := 0
		stdout, stderr, err := runWorkloadCmd(t, mockWorkloadClient{listWorkloads: pagedWorkloads(250, 100, &calls)}, "list", "--json")
		require.NoError(t, err)
		var got []api.Workload
		require.NoError(t, json.Unmarshal([]byte(stdout), &got))
		assert.Len(t, got, 250)
		assert.Equal(t, 3, calls)
		assert.Empty(t, stderr)
	})

	t.Run("paginates across pages and honors --limit and --offset", func(t *testing.T) {
		calls := 0
		stdout, _, err := runWorkloadCmd(t, mockWorkloadClient{listWorkloads: pagedWorkloads(50, 100, &calls)},
			"list", "--limit", "5", "--offset", "10", "--page-size", "2", "--json")
		require.NoError(t, err)
		var got []api.Workload
		require.NoError(t, json.Unmarshal([]byte(stdout), &got))
		require.Len(t, got, 5)
		assert.Equal(t, "app-k", got[0].Name)
	})

	t.Run("warns when the implicit ceiling cuts the result short", func(t *testing.T) {
		calls := 0
		_, stderr, err := runWorkloadCmd(t, mockWorkloadClient{listWorkloads: pagedWorkloads(30, 100, &calls)},
			"list", "--page-size", "2", "--json")
		require.NoError(t, err)
		assert.Contains(t, stderr, "Result may be truncated at 20 items")
	})

	t.Run("keeps filling capped pages when the server reports no total", func(t *testing.T) {
		calls := 0
		serve := pagedWorkloads(250, 100, &calls)
		noCount := func(filter *api.WorkloadFilter) (*api.WorkloadListResponse, error) {
			page, err := serve(filter)
			page.Count = 0
			return page, err
		}
		stdout, stderr, err := runWorkloadCmd(t, mockWorkloadClient{listWorkloads: noCount}, "list", "--json")
		require.NoError(t, err)
		var got []api.Workload
		require.NoError(t, json.Unmarshal([]byte(stdout), &got))
		assert.Len(t, got, 250)
		assert.Empty(t, stderr)
	})

	t.Run("rejects a negative --offset", func(t *testing.T) {
		_, _, err := runWorkloadCmd(t, mockWorkloadClient{}, "list", "--offset", "-5")
		assert.EqualError(t, err, "invalid --offset: it must be 0 or a positive integer")
	})

	t.Run("rejects positional arguments", func(t *testing.T) {
		_, _, err := runWorkloadCmd(t, mockWorkloadClient{}, "list", "data/my-app")
		assert.ErrorContains(t, err, `unknown command "data/my-app"`)
	})
}

func TestWorkloadUpdate(t *testing.T) {
	t.Run("sends only the attributes --data sets and shows the result", func(t *testing.T) {
		var sent api.WorkloadFields
		client := mockWorkloadClient{
			updateWorkload: func(id string, update api.WorkloadFields) (*api.Workload, error) {
				assert.Equal(t, "data/apps/my-app", id)
				sent = update
				return sampleWorkload(), nil
			},
		}

		stdout, _, err := runWorkloadCmd(t, client, "update", "data/apps/my-app", "--data", `{"annotations": {"team": "payments"}}`)
		require.NoError(t, err)

		assert.Equal(t, api.WorkloadFields{Annotations: map[string]string{"team": "payments"}}, sent)
		assert.Contains(t, stdout, "my-app")
		assert.NotContains(t, stdout, "{")
	})

	t.Run("--output json emits the updated workload", func(t *testing.T) {
		client := mockWorkloadClient{
			updateWorkload: func(string, api.WorkloadFields) (*api.Workload, error) { return sampleWorkload(), nil },
		}
		stdout, _, err := runWorkloadCmd(t, client, "update", "data/apps/my-app",
			"--data", `{"annotations": {"team": "payments"}}`, "--output", "json")
		require.NoError(t, err)
		var got api.Workload
		require.NoError(t, json.Unmarshal([]byte(stdout), &got))
		assert.Equal(t, "my-app", got.Name)
	})

	preflight := []struct {
		name    string
		data    string
		wantErr string
	}{
		{"an empty object", `{}`, `nothing to update: --data must set "annotations"`},
		{"authn descriptors", `{"authn_descriptors": [{"type": "api_key"}]}`, `invalid --data: "authn_descriptors" can't be changed here; use 'conjur workload authn-descriptor add' and 'remove'`},
		{"an empty authn descriptor list", `{"authn_descriptors": []}`, `invalid --data: "authn_descriptors" can't be changed here`},
		{"a null authn descriptor list", `{"authn_descriptors": null}`, `invalid --data: "authn_descriptors" can't be changed here`},
		{"a rename", `{"name": "other"}`, `invalid --data: "name" can't be changed`},
		{"a branch move", `{"branch": "data/other"}`, `invalid --data: "branch" can't be changed`},
		{"a type change", `{"type": "aws"}`, `invalid --data: "type" can't be changed`},
		{"a misspelled field", `{"annotation": {"team": "x"}}`, `json: unknown field "annotation"`},
		{"a field the published API doesn't let PATCH change", `{"restricted_to": []}`, `json: unknown field "restricted_to"`},
		{"invalid JSON", `{`, `failed to parse --data JSON`},
		{"empty annotations", `{"annotations": {}}`, `invalid --data: "annotations" would not change anything`},
		{"null annotations", `{"annotations": null}`, `invalid --data: "annotations" would not change anything`},
		{"a key in the wrong case", `{"Annotations": {"team": "x"}}`, `invalid --data: "Annotations" would not change anything`},
	}
	for _, tc := range preflight {
		t.Run("rejects "+tc.name+" before calling the API", func(t *testing.T) {
			_, _, err := runWorkloadCmd(t, mockWorkloadClient{}, "update", "data/apps/my-app", "--data", tc.data)
			assert.ErrorContains(t, err, tc.wantErr)
		})
	}
}

// Cannot run with t.Parallel(): overrides package-level prompting seams.
func TestWorkloadDelete(t *testing.T) {
	newClient := func(deleted *bool) mockWorkloadClient {
		return mockWorkloadClient{
			deleteWorkload: func(id string) ([]byte, error) {
				assert.Equal(t, "data/apps/my-app", id)
				*deleted = true
				return nil, nil
			},
		}
	}

	t.Run("default output is the describe report", func(t *testing.T) {
		var deleted bool
		stdout, _, err := runWorkloadCmd(t, newClient(&deleted), "delete", "data/apps/my-app", "--force")
		require.NoError(t, err)
		assert.True(t, deleted)
		assert.Contains(t, stdout, "data/apps/my-app")
		assert.Contains(t, stdout, "deleted")
	})

	t.Run("--output json emits the status", func(t *testing.T) {
		var deleted bool
		stdout, _, err := runWorkloadCmd(t, newClient(&deleted), "delete", "data/apps/my-app", "--force", "--output", "json")
		require.NoError(t, err)
		assert.JSONEq(t, `{"id": "data/apps/my-app", "status": "deleted"}`, stdout)
	})

	t.Run("refuses without --force when no terminal is available", func(t *testing.T) {
		asked := stubConfirm(t, false, true)
		var deleted bool
		_, _, err := runWorkloadCmd(t, newClient(&deleted), "delete", "data/apps/my-app")
		assert.ErrorContains(t, err, "--force")
		assert.False(t, deleted)
		assert.Empty(t, *asked)
	})

	t.Run("asks first on a terminal and deletes when confirmed", func(t *testing.T) {
		asked := stubConfirm(t, true, true)
		var deleted bool
		_, _, err := runWorkloadCmd(t, newClient(&deleted), "delete", "data/apps/my-app")
		require.NoError(t, err)
		assert.True(t, deleted)
		require.Len(t, *asked, 1)
		assert.Contains(t, (*asked)[0], "workload 'data/apps/my-app'")
	})

	t.Run("keeps the workload when the answer is no", func(t *testing.T) {
		stubConfirm(t, true, false)
		var deleted bool
		_, _, err := runWorkloadCmd(t, newClient(&deleted), "delete", "data/apps/my-app")
		assert.EqualError(t, err, "deletion cancelled")
		assert.False(t, deleted)
	})

	t.Run("--force skips the question", func(t *testing.T) {
		asked := stubConfirm(t, true, false)
		var deleted bool
		_, _, err := runWorkloadCmd(t, newClient(&deleted), "delete", "data/apps/my-app", "--force")
		require.NoError(t, err)
		assert.True(t, deleted)
		assert.Empty(t, *asked)
	})
}

func TestWorkloadAuthnDescriptorList(t *testing.T) {
	client := mockWorkloadClient{listAuthnDescriptors: func(id string) (*api.AuthnDescriptorListResponse, error) {
		assert.Equal(t, "data/apps/my-app", id)
		return descriptorList(sampleDescriptor)(id)
	}}

	t.Run("default output is a plain table", func(t *testing.T) {
		stdout, _, err := runWorkloadCmd(t, client, "authn-descriptor", "list", "data/apps/my-app")
		require.NoError(t, err)
		assert.Contains(t, stdout, "jwt")
		assert.Contains(t, stdout, "k8s")
		assert.NotContains(t, stdout, "{")
	})

	t.Run("--output json emits the descriptors", func(t *testing.T) {
		stdout, _, err := runWorkloadCmd(t, client, "authn-descriptor", "list", "data/apps/my-app", "--output", "json")
		require.NoError(t, err)
		assert.JSONEq(t, `[{"type": "jwt", "service_id": "k8s"}]`, stdout)
	})
}

func TestWorkloadAuthnDescriptorAdd(t *testing.T) {
	// newClient serves sampleDescriptor, records the descriptor
	// AddAuthnDescriptor gets, and lists it too on the next ListAuthnDescriptors.
	newClient := func(sent *[]api.AuthnDescriptor) mockWorkloadClient {
		return mockWorkloadClient{
			listAuthnDescriptors: func(id string) (*api.AuthnDescriptorListResponse, error) {
				return descriptorList(append([]api.AuthnDescriptor{sampleDescriptor}, *sent...)...)(id)
			},
			addAuthnDescriptor: func(id string, d api.AuthnDescriptor) (*api.AuthnDescriptor, error) {
				assert.Equal(t, "data/apps/my-app", id)
				*sent = append(*sent, d)
				return &d, nil
			},
		}
	}

	t.Run("adds only the new descriptor, keeping the others", func(t *testing.T) {
		var sent []api.AuthnDescriptor
		stdout, _, err := runWorkloadCmd(t, newClient(&sent), "authn-descriptor", "add", "data/apps/my-app",
			"--type", "gcp", "--service-id", "prod")
		require.NoError(t, err)
		assert.Equal(t, []api.AuthnDescriptor{{Type: "gcp", ServiceID: "prod"}}, sent)
		assert.Contains(t, stdout, "gcp")
		assert.Contains(t, stdout, "k8s", "the existing descriptor is still shown")
		assert.NotContains(t, stdout, "{")
	})

	t.Run("--output json emits the workload's descriptors", func(t *testing.T) {
		var sent []api.AuthnDescriptor
		stdout, _, err := runWorkloadCmd(t, newClient(&sent), "authn-descriptor", "add", "data/apps/my-app",
			"--type", "api_key", "--output", "json")
		require.NoError(t, err)
		assert.JSONEq(t, `[{"type": "jwt", "service_id": "k8s"}, {"type": "api_key"}]`, stdout)
	})

	t.Run("rejects a descriptor the workload already has", func(t *testing.T) {
		client := mockWorkloadClient{listAuthnDescriptors: descriptorList(sampleDescriptor)}
		_, _, err := runWorkloadCmd(t, client, "authn-descriptor", "add", "data/apps/my-app", "--type", "jwt", "--service-id", "k8s")
		assert.EqualError(t, err, `workload "data/apps/my-app" already has authn descriptor jwt/k8s`)
	})

	t.Run("requires --service-id for types other than api_key", func(t *testing.T) {
		_, _, err := runWorkloadCmd(t, mockWorkloadClient{}, "authn-descriptor", "add", "data/apps/my-app", "--type", "jwt")
		assert.ErrorContains(t, err, `required flag(s) "service-id" not set`)
	})

	t.Run("rejects --service-id with api_key", func(t *testing.T) {
		_, _, err := runWorkloadCmd(t, mockWorkloadClient{}, "authn-descriptor", "add", "data/apps/my-app", "--type", "api_key", "--service-id", "x")
		assert.EqualError(t, err, "invalid --service-id: --type api_key has no service ID")
	})

	t.Run("requires --type", func(t *testing.T) {
		_, _, err := runWorkloadCmd(t, mockWorkloadClient{}, "authn-descriptor", "add", "data/apps/my-app", "--service-id", "k8s")
		assert.ErrorContains(t, err, `required flag(s) "type" not set`)
	})
}

func TestWorkloadAuthnDescriptorRemove(t *testing.T) {
	twoDescriptors := descriptorList(sampleDescriptor, api.AuthnDescriptor{Type: "api_key"})
	newClient := func(sent *api.AuthnDescriptor) mockWorkloadClient {
		return mockWorkloadClient{
			listAuthnDescriptors: twoDescriptors,
			deleteAuthnDescriptor: func(id string, d api.AuthnDescriptor) error {
				assert.Equal(t, "data/apps/my-app", id)
				*sent = d
				return nil
			},
		}
	}

	t.Run("deletes the addressed descriptor", func(t *testing.T) {
		var sent api.AuthnDescriptor
		stdout, _, err := runWorkloadCmd(t, newClient(&sent), "authn-descriptor", "remove", "data/apps/my-app",
			"--type", "jwt", "--service-id", "k8s")
		require.NoError(t, err)
		assert.Equal(t, api.AuthnDescriptor{Type: "jwt", ServiceID: "k8s"}, sent)
		assert.Contains(t, stdout, "jwt/k8s")
		assert.Contains(t, stdout, "removed")
	})

	t.Run("--output json emits the status", func(t *testing.T) {
		var sent api.AuthnDescriptor
		stdout, _, err := runWorkloadCmd(t, newClient(&sent), "authn-descriptor", "remove", "data/apps/my-app",
			"--type", "api_key", "--output", "json")
		require.NoError(t, err)
		assert.JSONEq(t, `{"workload": "data/apps/my-app", "type": "api_key", "service_id": "", "status": "removed"}`, stdout)
	})

	t.Run("rejects a descriptor the workload doesn't have", func(t *testing.T) {
		client := mockWorkloadClient{listAuthnDescriptors: twoDescriptors}
		_, _, err := runWorkloadCmd(t, client, "authn-descriptor", "remove", "data/apps/my-app", "--type", "jwt", "--service-id", "other")
		assert.EqualError(t, err, `workload "data/apps/my-app" has no authn descriptor jwt/other`)
	})

	t.Run("removes the last descriptor too", func(t *testing.T) {
		var sent api.AuthnDescriptor
		client := newClient(&sent)
		client.listAuthnDescriptors = descriptorList(sampleDescriptor)
		_, _, err := runWorkloadCmd(t, client, "authn-descriptor", "remove", "data/apps/my-app", "--type", "jwt", "--service-id", "k8s")
		require.NoError(t, err)
		assert.Equal(t, api.AuthnDescriptor{Type: "jwt", ServiceID: "k8s"}, sent)
	})

	t.Run("rejects --service-id with api_key", func(t *testing.T) {
		_, _, err := runWorkloadCmd(t, mockWorkloadClient{}, "authn-descriptor", "remove", "data/apps/my-app", "--type", "api_key", "--service-id", "x")
		assert.EqualError(t, err, "invalid --service-id: --type api_key has no service ID")
	})
}

// workloadVerb names the command args invoke, e.g. "authn-descriptor add".
func workloadVerb(args []string) string {
	if args[0] == "authn-descriptor" {
		return args[0] + " " + args[1]
	}
	return args[0]
}

func TestWorkloadSelfHostedGate(t *testing.T) {
	selfHosted := func(t *testing.T, args ...string) error {
		withWorkloadPlatform(t, false)
		cmd := newWorkloadCommand(func(*cobra.Command) (workloadClient, error) {
			t.Fatal("no client may be built on Self-Hosted")
			return nil, nil
		})
		_, _, err := executeCommandForTest(t, cmd, append([]string{"workload"}, args...)...)
		return err
	}

	for _, args := range allWorkloadCommands {
		t.Run(workloadVerb(args), func(t *testing.T) {
			assert.ErrorIs(t, selfHosted(t, args...), errWorkloadSelfHosted)
		})
	}

	t.Run("fires before required-input validation", func(t *testing.T) {
		assert.ErrorIs(t, selfHosted(t, "create"), errWorkloadSelfHosted)
		assert.ErrorIs(t, selfHosted(t, "authn-descriptor", "add"), errWorkloadSelfHosted)
	})

	t.Run("names Self-Hosted in the message", func(t *testing.T) {
		assert.ErrorContains(t, selfHosted(t, "get", "data/my-app"), "not supported on Self-Hosted")
	})

	t.Run("names Self-Hosted there without the unreleased override too", func(t *testing.T) {
		t.Setenv(contract.UnreleasedOverrideEnvVar, "")
		assert.ErrorIs(t, selfHosted(t, "get", "data/my-app"), errWorkloadSelfHosted)
	})
}

// Cannot run with t.Parallel(): overrides package-level prompting seams.
func TestWorkloadPositionalID(t *testing.T) {
	singleTarget := [][]string{
		{"create"},
		{"get"},
		{"update", "--data", `{"annotations": {"team": "x"}}`},
		{"delete"},
		{"authn-descriptor", "add", "--type", "api_key"},
		{"authn-descriptor", "remove", "--type", "api_key"},
		{"authn-descriptor", "list"},
	}

	for _, args := range singleTarget {
		t.Run(workloadVerb(args)+": missing ID fails fast without a TTY", func(t *testing.T) {
			withPromptingSeams(t, false)
			_, _, err := runWorkloadCmd(t, mockWorkloadClient{}, append(args, "--interactive")...)
			assert.EqualError(t, err, "accepts 1 arg(s), received 0")
		})
	}

	t.Run("missing ID is prompted for under --interactive on a TTY", func(t *testing.T) {
		withPromptingSeams(t, true, "data/apps/my-app")
		var gotID string
		client := mockWorkloadClient{getWorkload: func(id string) (*api.Workload, error) {
			gotID = id
			return sampleWorkload(), nil
		}}
		_, _, err := runWorkloadCmd(t, client, "get", "--interactive")
		require.NoError(t, err)
		assert.Equal(t, "data/apps/my-app", gotID)
	})

	t.Run("missing ID fails without --interactive even on a TTY", func(t *testing.T) {
		withPromptingSeams(t, true)
		_, _, err := runWorkloadCmd(t, mockWorkloadClient{}, "get")
		assert.EqualError(t, err, "accepts 1 arg(s), received 0")
	})

	t.Run("no command defines an identifier flag", func(t *testing.T) {
		var walk func(*cobra.Command)
		walk = func(c *cobra.Command) {
			for _, name := range []string{"id", "workload-id"} {
				assert.Nil(t, c.Flags().Lookup(name), "%s defines --%s", c.CommandPath(), name)
			}
			assert.Nil(t, c.Flags().ShorthandLookup("i"), "%s defines -i", c.CommandPath())
			for _, sub := range c.Commands() {
				walk(sub)
			}
		}
		walk(newWorkloadCommand(workloadClientFactory))
	})
}

// descriptorsWithAPIKey is a workload's descriptors as a server that leaks
// the API key would list them.
func descriptorsWithAPIKey() []api.AuthnDescriptor {
	return []api.AuthnDescriptor{
		{Type: "gcp", ServiceID: "default"},
		{Type: "api_key", Data: map[string]any{"value": workloadAPIKey}},
	}
}

// TestWorkloadNeverPrintsAPIKey checks every command that renders authn
// descriptors, in every output format, against a server that returns the API
// key.
func TestWorkloadNeverPrintsAPIKey(t *testing.T) {
	added := false
	client := mockWorkloadClient{
		listAuthnDescriptors: func(id string) (*api.AuthnDescriptorListResponse, error) {
			descriptors := descriptorsWithAPIKey()
			if !added {
				descriptors = descriptors[:1]
			}
			return descriptorList(descriptors...)(id)
		},
		addAuthnDescriptor: func(_ string, d api.AuthnDescriptor) (*api.AuthnDescriptor, error) {
			added = true
			d.Data = map[string]any{"value": workloadAPIKey}
			return &d, nil
		},
	}
	commands := map[string][]string{
		"authn-descriptor add":  {"authn-descriptor", "add", "data/apps/my-app", "--type", "api_key"},
		"authn-descriptor list": {"authn-descriptor", "list", "data/apps/my-app"},
	}
	formats := [][]string{
		nil,
		{"--output", "plain"},
		{"--output", "json"},
		{"--output", "yaml"},
		{"--output", "table"},
		{"--output", "interactive"},
		{"--output", "go-template={{.}}"},
	}
	for name, args := range commands {
		for _, format := range formats {
			label := "default"
			if format != nil {
				label = format[1]
			}
			t.Run(name+" "+label, func(t *testing.T) {
				added = false
				stdout, stderr, err := runWorkloadCmd(t, client, append(append([]string{}, args...), format...)...)

				require.NoError(t, err)
				assert.NotContains(t, stdout, workloadAPIKey)
				assert.NotContains(t, stderr, workloadAPIKey)
			})
		}
	}

	t.Run("the api_key descriptor itself is still shown", func(t *testing.T) {
		added = true
		stdout, _, err := runWorkloadCmd(t, client, "authn-descriptor", "list", "data/apps/my-app", "--output", "json")

		require.NoError(t, err)
		assert.JSONEq(t, `[{"type": "gcp", "service_id": "default"}, {"type": "api_key"}]`, stdout)
	})

	t.Run("data on other descriptor types is kept", func(t *testing.T) {
		client := mockWorkloadClient{listAuthnDescriptors: descriptorList(api.AuthnDescriptor{Type: "jwt", ServiceID: "k8s", Data: map[string]any{"sub": "my-app"}})}

		stdout, _, err := runWorkloadCmd(t, client, "authn-descriptor", "list", "data/apps/my-app", "--output", "json")

		require.NoError(t, err)
		assert.Contains(t, stdout, `"sub": "my-app"`)
	})

	t.Run("redacting doesn't modify the descriptors it was given", func(t *testing.T) {
		descriptors := descriptorsWithAPIKey()
		_ = redactAuthnDescriptors(descriptors)
		assert.Equal(t, workloadAPIKey, descriptors[1].Data["value"])
	})
}

func TestWorkloadEmptyListsAreJSONArrays(t *testing.T) {
	t.Run("workload list", func(t *testing.T) {
		client := mockWorkloadClient{listWorkloads: func(*api.WorkloadFilter) (*api.WorkloadListResponse, error) {
			return &api.WorkloadListResponse{Workloads: nil, Count: 0}, nil
		}}

		stdout, _, err := runWorkloadCmd(t, client, "list", "--output", "json")

		require.NoError(t, err)
		assert.JSONEq(t, `[]`, stdout)
	})

	t.Run("workload list with a server that omits the array", func(t *testing.T) {
		client := mockWorkloadClient{listWorkloads: func(*api.WorkloadFilter) (*api.WorkloadListResponse, error) {
			return &api.WorkloadListResponse{}, nil
		}}

		stdout, _, err := runWorkloadCmd(t, client, "list", "--json")

		require.NoError(t, err)
		assert.JSONEq(t, `[]`, stdout)
	})

	t.Run("authn-descriptor list", func(t *testing.T) {
		client := mockWorkloadClient{listAuthnDescriptors: func(string) (*api.AuthnDescriptorListResponse, error) {
			return &api.AuthnDescriptorListResponse{}, nil
		}}

		stdout, _, err := runWorkloadCmd(t, client, "authn-descriptor", "list", "data/apps/my-app", "--output", "json")

		require.NoError(t, err)
		assert.JSONEq(t, `[]`, stdout)
	})
}

// TestWorkloadHelpUsesServerDescriptorTypes guards against the authn-*
// spellings, which the server rejects as unsupported descriptor types.
func TestWorkloadHelpUsesServerDescriptorTypes(t *testing.T) {
	var walk func(*cobra.Command)
	walk = func(c *cobra.Command) {
		assert.NotContains(t, c.Long, `"type": "authn-`, "%s help", c.CommandPath())
		assert.NotContains(t, c.Long, "--type authn-", "%s help", c.CommandPath())
		if f := c.Flags().Lookup("type"); f != nil {
			assert.NotContains(t, f.Usage, "authn-", "%s --type", c.CommandPath())
		}
		for _, sub := range c.Commands() {
			walk(sub)
		}
	}
	walk(newWorkloadCommand(nil))
}

func TestWorkloadHelpSaysHowToGetAPIKey(t *testing.T) {
	cmd := newWorkloadCommand(nil)
	for _, path := range [][]string{{"create"}, {"authn-descriptor", "add"}} {
		c, _, err := cmd.Find(path)
		require.NoError(t, err)
		assert.Contains(t, c.Long, "conjur host rotate-api-key --id <workload-id>", "%s help", c.CommandPath())
	}
}

func TestWorkloadRejectsAuthnPrefixedDescriptorTypes(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"create refuses descriptors before checking their type", []string{"create", "data/apps/my-app", "--data", `{"authn_descriptors": [{"type": "authn-jwt", "service_id": "k8s-cluster"}]}`},
			`"authn_descriptors" can't be set on create`},
		{"update refuses descriptors before checking their type", []string{"update", "data/apps/my-app", "--data", `{"authn_descriptors": [{"type": "authn-azure", "service_id": "prod"}]}`},
			`"authn_descriptors" can't be changed here`},
		{"authn-descriptor add", []string{"authn-descriptor", "add", "data/apps/my-app", "--type", "authn-jwt", "--service-id", "k8s-cluster"},
			`unsupported authn descriptor type "authn-jwt": descriptor types don't take the "authn-" prefix, e.g. jwt, gcp, azure or api_key; use "jwt"`},
		{"authn-descriptor remove", []string{"authn-descriptor", "remove", "data/apps/my-app", "--type", "authn-jwt", "--service-id", "k8s-cluster"},
			`use "jwt"`},
		{"a prefixed type with no descriptor counterpart gets no suggestion", []string{"authn-descriptor", "add", "data/apps/my-app", "--type", "authn-iam", "--service-id", "default"},
			`unsupported authn descriptor type "authn-iam": descriptor types don't take the "authn-" prefix, e.g. jwt, gcp, azure or api_key`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// No client calls are expected: the check runs before any request.
			_, _, err := runWorkloadCmd(t, mockWorkloadClient{}, tc.args...)

			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}

	t.Run("no suggestion for a type without the prefix", func(t *testing.T) {
		assert.NoError(t, checkAuthnDescriptorType("jwt"))
		assert.NoError(t, checkAuthnDescriptorType("api_key"))
		assert.NoError(t, checkAuthnDescriptorType("future-type"))
	})

	t.Run("authn-iam gets no wrong suggestion", func(t *testing.T) {
		err := checkAuthnDescriptorType("authn-iam")
		require.Error(t, err)
		assert.NotContains(t, err.Error(), "use ")
	})
}

func TestWorkloadAuthnDescriptorAddData(t *testing.T) {
	newClient := func(sent *api.AuthnDescriptor) mockWorkloadClient {
		return mockWorkloadClient{
			listAuthnDescriptors: descriptorList(sampleDescriptor),
			addAuthnDescriptor: func(_ string, d api.AuthnDescriptor) (*api.AuthnDescriptor, error) {
				*sent = d
				return &d, nil
			},
		}
	}

	t.Run("sends --data as the new descriptor's data", func(t *testing.T) {
		var sent api.AuthnDescriptor
		_, _, err := runWorkloadCmd(t, newClient(&sent), "authn-descriptor", "add", "data/apps/my-app",
			"--type", "jwt", "--service-id", "k8s-cluster", "--data", `{"sub": "system:serviceaccount:apps:my-app"}`)

		require.NoError(t, err)
		assert.Equal(t, api.AuthnDescriptor{Type: "jwt", ServiceID: "k8s-cluster", Data: map[string]any{"sub": "system:serviceaccount:apps:my-app"}}, sent)
	})

	t.Run("without --data the descriptor has none", func(t *testing.T) {
		var sent api.AuthnDescriptor
		_, _, err := runWorkloadCmd(t, newClient(&sent), "authn-descriptor", "add", "data/apps/my-app", "--type", "gcp", "--service-id", "default")

		require.NoError(t, err)
		assert.Nil(t, sent.Data)
	})

	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"api_key with --data", []string{"--type", "api_key", "--data", `{"value": "x"}`}, "--type api_key takes no data"},
		{"malformed --data", []string{"--type", "jwt", "--service-id", "k", "--data", `{`}, "failed to parse --data JSON"},
		{"a non-object --data", []string{"--type", "jwt", "--service-id", "k", "--data", `["sub"]`}, "failed to parse --data JSON"},
		{"an empty object", []string{"--type", "jwt", "--service-id", "k", "--data", `{}`}, "at least one field"},
		{"null", []string{"--type", "jwt", "--service-id", "k", "--data", `null`}, "at least one field"},
	} {
		t.Run("rejects "+tc.name+" before calling the server", func(t *testing.T) {
			_, _, err := runWorkloadCmd(t, mockWorkloadClient{}, append([]string{"authn-descriptor", "add", "data/apps/my-app"}, tc.args...)...)

			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}

	t.Run("remove has no --data", func(t *testing.T) {
		remove, _, err := newWorkloadCommand(nil).Find([]string{"authn-descriptor", "remove"})
		require.NoError(t, err)
		assert.Nil(t, remove.Flags().Lookup("data"))
	})
}

func TestWorkloadEmptyPlainLists(t *testing.T) {
	t.Run("workload list", func(t *testing.T) {
		client := mockWorkloadClient{listWorkloads: func(*api.WorkloadFilter) (*api.WorkloadListResponse, error) {
			return &api.WorkloadListResponse{}, nil
		}}

		stdout, _, err := runWorkloadCmd(t, client, "list")

		require.NoError(t, err)
		assert.Equal(t, "No workloads found.\n", stdout)
	})

	t.Run("authn-descriptor list", func(t *testing.T) {
		client := mockWorkloadClient{listAuthnDescriptors: func(string) (*api.AuthnDescriptorListResponse, error) {
			return &api.AuthnDescriptorListResponse{}, nil
		}}

		stdout, _, err := runWorkloadCmd(t, client, "authn-descriptor", "list", "data/apps/my-app")

		require.NoError(t, err)
		assert.Equal(t, "No authn descriptors found.\n", stdout)
	})
}

// TestWorkloadYAMLUsesAPIFieldNames covers the YAML renderer through a real
// workload command.
func TestWorkloadYAMLUsesAPIFieldNames(t *testing.T) {
	client := mockWorkloadClient{getWorkload: func(string) (*api.Workload, error) { return sampleWorkload(), nil }}

	stdout, _, err := runWorkloadCmd(t, client, "get", "data/apps/my-app", "--output", "yaml")

	require.NoError(t, err)
	assert.Contains(t, stdout, "annotations:")
	assert.Contains(t, stdout, "team: payments")
	assert.Contains(t, stdout, `created_at: "2026-10-15T10:00:00Z"`)
	for _, wrong := range []string{"createdat", "identitysource", "owner:", "authn_descriptors"} {
		assert.NotContains(t, stdout, wrong)
	}
}

func TestDecodeWorkloadDataRejectsTrailingData(t *testing.T) {
	valid := `{"annotations":{"team":"x"}}`
	for _, trailing := range []string{"", " ", "\n"} {
		var w api.WorkloadFields
		assert.NoError(t, decodeWorkloadData(valid+trailing, &w), "%q", trailing)
	}
	for _, trailing := range []string{"]", "}", "]anything", "}]", " x", "{}"} {
		var w api.WorkloadFields
		err := decodeWorkloadData(valid+trailing, &w)
		assert.ErrorContains(t, err, "unexpected data after the top-level object", "%q", trailing)
	}
}

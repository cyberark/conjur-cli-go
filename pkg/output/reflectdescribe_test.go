package output

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

type stringerState string

func (s stringerState) String() string { return "state:" + string(s) }

type leafFixture struct {
	Name      string     `json:"name"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt *time.Time `json:"updated_at"`
	Count     *int       `json:"count,omitempty"`
	Ignored   string     `json:"-"`
	unexp     string
	State     stringerState `json:"state"`
	NoTag     string
}

func TestBuildDescribeDoc_Leaves(t *testing.T) {
	created := time.Date(2026, 9, 11, 12, 0, 0, 0, time.UTC)
	updated := time.Date(2026, 9, 12, 13, 30, 0, 0, time.UTC)
	count := 3
	f := leafFixture{
		Name:      "prod",
		CreatedAt: created,
		UpdatedAt: &updated,
		Count:     &count,
		Ignored:   "should not appear",
		unexp:     "should not appear either",
		State:     "ready",
		NoTag:     "fallback-label",
	}

	doc, warnings := BuildDescribeDoc(f)
	if len(warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}

	want := map[string]string{
		"Name":       "prod",
		"Created At": created.Format(time.RFC3339),
		"Updated At": updated.Format(time.RFC3339),
		"Count":      "3",
		"State":      "state:ready",
		"No Tag":     "fallback-label",
	}
	got := map[string]string{}
	for _, fld := range doc.Fields {
		got[fld.Label] = fld.Value
	}
	for label, val := range want {
		if got[label] != val {
			t.Errorf("field %q = %q, want %q", label, got[label], val)
		}
	}
	if _, ok := got["Ignored"]; ok {
		t.Errorf("json:\"-\" field Ignored should not appear, got %v", got)
	}
	if len(doc.Fields) != len(want) {
		t.Errorf("got %d fields, want %d: %+v", len(doc.Fields), len(want), doc.Fields)
	}
}

func TestBuildDescribeDoc_NilPointerField(t *testing.T) {
	doc, _ := BuildDescribeDoc(leafFixture{Name: "x"})
	got := map[string]string{}
	for _, fld := range doc.Fields {
		got[fld.Label] = fld.Value
	}
	if got["Updated At"] != "-" {
		t.Errorf("nil *time.Time should render as \"-\", got %q", got["Updated At"])
	}
	if got["Count"] != "-" {
		t.Errorf("nil *int should render as \"-\", got %q", got["Count"])
	}
}

func TestBuildDescribeDoc_TopLevelNil(t *testing.T) {
	var p *leafFixture
	doc, warnings := BuildDescribeDoc(p)
	if len(warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}
	if len(doc.Fields) != 0 || len(doc.Groups) != 0 || len(doc.Tables) != 0 {
		t.Errorf("typed nil pointer should produce an empty doc, got %+v", doc)
	}

	doc, warnings = BuildDescribeDoc(nil)
	if len(warnings) != 0 || len(doc.Fields) != 0 {
		t.Errorf("nil should produce an empty doc, got %+v / %v", doc, warnings)
	}
}

// timeMarshalFixture is a type implementing json.Marshaler with no
// exported fields at all — the opaque-union shape used by codegen'd
// discriminated unions like CreateServerAuthentication_Data.
type opaqueUnionFixture struct {
	raw json.RawMessage
}

func (o opaqueUnionFixture) MarshalJSON() ([]byte, error) {
	if o.raw == nil {
		return []byte(`null`), nil
	}
	return o.raw, nil
}

type opaqueUnionHolder struct {
	Data opaqueUnionFixture `json:"data"`
}

func TestBuildDescribeDoc_OpaqueUnionFallback(t *testing.T) {
	doc, _ := BuildDescribeDoc(opaqueUnionHolder{Data: opaqueUnionFixture{raw: json.RawMessage(`{"audience":"x"}`)}})
	if len(doc.Fields) != 1 || doc.Fields[0].Label != "Data" || doc.Fields[0].Value != `{"audience":"x"}` {
		t.Errorf("expected opaque union to render as a JSON scalar field, got fields=%+v groups=%+v", doc.Fields, doc.Groups)
	}
}

func TestBuildDescribeDoc_OpaqueUnionNullOmitted(t *testing.T) {
	doc, _ := BuildDescribeDoc(opaqueUnionHolder{})
	if len(doc.Fields) != 0 {
		t.Errorf("a null-marshaling opaque union should be omitted, got %+v", doc.Fields)
	}
}

type clusterFixture struct {
	Audience []string `json:"audience"`
}

type nestedGroupFixture struct {
	Name string `json:"name"`
	JWT  struct {
		Algorithm string `json:"algorithm"`
	} `json:"jwt"`
}

func TestBuildDescribeDoc_NestedGroup(t *testing.T) {
	f := nestedGroupFixture{Name: "prod"}
	f.JWT.Algorithm = "ES256"

	doc, _ := BuildDescribeDoc(f)
	if len(doc.Groups) != 1 || doc.Groups[0].Label != "JWT" {
		t.Fatalf("expected one JWT group, got %+v", doc.Groups)
	}
	if len(doc.Groups[0].Fields) != 1 || doc.Groups[0].Fields[0].Label != "Algorithm" || doc.Groups[0].Fields[0].Value != "ES256" {
		t.Errorf("unexpected group fields: %+v", doc.Groups[0].Fields)
	}
}

type sliceOfStructFixture struct {
	Servers []clusterFixture `json:"servers"`
}

func TestBuildDescribeDoc_SliceOfStructTable(t *testing.T) {
	f := sliceOfStructFixture{Servers: []clusterFixture{
		{Audience: []string{"a", "b"}},
		{Audience: nil},
	}}
	doc, _ := BuildDescribeDoc(f)
	if len(doc.Tables) != 1 {
		t.Fatalf("expected one table, got %+v", doc.Tables)
	}
	tbl := doc.Tables[0]
	if tbl.Label != "Servers" || len(tbl.Headers) != 1 || tbl.Headers[0] != "Audience" {
		t.Errorf("unexpected table shape: %+v", tbl)
	}
	if len(tbl.Rows) != 2 || tbl.Rows[0][0] != "a, b" || tbl.Rows[1][0] != "-" {
		t.Errorf("unexpected table rows: %+v", tbl.Rows)
	}
}

type slicePtrFixture struct {
	Items []*clusterFixture `json:"items"`
}

func TestBuildDescribeDoc_SliceOfPointerStructSkipsNilElements(t *testing.T) {
	f := slicePtrFixture{Items: []*clusterFixture{
		{Audience: []string{"x"}},
		nil,
		{Audience: []string{"y"}},
	}}
	doc, _ := BuildDescribeDoc(f)
	if len(doc.Tables) != 1 || len(doc.Tables[0].Rows) != 2 {
		t.Fatalf("expected 2 rows (nil element skipped), got %+v", doc.Tables)
	}
}

type mapOfStructFixture struct {
	Clusters map[string]clusterFixture `json:"clusters"`
}

func TestBuildDescribeDoc_MapOfStructTableSortedByKey(t *testing.T) {
	f := mapOfStructFixture{Clusters: map[string]clusterFixture{
		"zeta":  {Audience: []string{"z"}},
		"alpha": {Audience: []string{"a"}},
	}}
	doc, _ := BuildDescribeDoc(f)
	if len(doc.Tables) != 1 {
		t.Fatalf("expected one table, got %+v", doc.Tables)
	}
	tbl := doc.Tables[0]
	if tbl.Headers[0] != "Clusters" || tbl.Headers[1] != "Audience" {
		t.Errorf("unexpected headers: %v", tbl.Headers)
	}
	if len(tbl.Rows) != 2 || tbl.Rows[0][0] != "alpha" || tbl.Rows[1][0] != "zeta" {
		t.Errorf("expected key-sorted rows, got %+v", tbl.Rows)
	}
}

type scalarCollectionFixture struct {
	Tags    []string          `json:"tags"`
	Aliases map[string]string `json:"aliases"`
	Empty   []string          `json:"empty"`
}

func TestBuildDescribeDoc_ScalarSliceAndMapJoinAsField(t *testing.T) {
	f := scalarCollectionFixture{
		Tags:    []string{"a", "b"},
		Aliases: map[string]string{"z": "1", "a": "2"},
		Empty:   nil,
	}
	doc, _ := BuildDescribeDoc(f)
	got := map[string]string{}
	for _, fld := range doc.Fields {
		got[fld.Label] = fld.Value
	}
	if got["Tags"] != "a, b" {
		t.Errorf("Tags = %q, want %q", got["Tags"], "a, b")
	}
	if got["Aliases"] != "a=2, z=1" {
		t.Errorf("Aliases = %q, want key-sorted %q", got["Aliases"], "a=2, z=1")
	}
	if got["Empty"] != "-" {
		t.Errorf("Empty = %q, want %q", got["Empty"], "-")
	}
	if len(doc.Tables) != 0 {
		t.Errorf("scalar slice/map must not produce a table, got %+v", doc.Tables)
	}
}

type oneOfFixture struct {
	VariantA *clusterFixture `json:"variant_a"`
	VariantB *clusterFixture `json:"variant_b"`
}

func TestBuildDescribeDoc_OneOf_SingleStructVariant(t *testing.T) {
	f := oneOfFixture{VariantA: &clusterFixture{Audience: []string{"x"}}}
	doc, warnings := BuildDescribeDoc(f)
	if len(warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}
	if len(doc.Groups) != 1 || doc.Groups[0].Label != "Variant A" {
		t.Fatalf("expected one Variant A group, got %+v", doc.Groups)
	}
}

func TestBuildDescribeDoc_OneOf_ZeroPopulated_Omitted(t *testing.T) {
	doc, warnings := BuildDescribeDoc(oneOfFixture{})
	if len(warnings) != 0 {
		t.Errorf("zero populated oneOf variants should not warn, got %v", warnings)
	}
	if len(doc.Groups) != 0 || len(doc.Fields) != 0 {
		t.Errorf("expected empty doc, got %+v", doc)
	}
}

func TestBuildDescribeDoc_OneOf_MultiplePopulated_RendersAllAndWarns(t *testing.T) {
	f := oneOfFixture{
		VariantA: &clusterFixture{Audience: []string{"x"}},
		VariantB: &clusterFixture{Audience: []string{"y"}},
	}
	doc, warnings := BuildDescribeDoc(f)
	if len(warnings) != 1 {
		t.Fatalf("expected one warning, got %v", warnings)
	}
	if len(doc.Groups) != 2 {
		t.Fatalf("expected both variants rendered, got %+v", doc.Groups)
	}
}

type nestedOneOfHolder struct {
	Authentication oneOfFixture `json:"authentication"`
}

func TestBuildDescribeDoc_OneOf_MultiplePopulated_NestedWarningHasParentLabelPrefix(t *testing.T) {
	f := nestedOneOfHolder{Authentication: oneOfFixture{
		VariantA: &clusterFixture{Audience: []string{"x"}},
		VariantB: &clusterFixture{Audience: []string{"y"}},
	}}
	doc, warnings := BuildDescribeDoc(f)
	if len(warnings) != 1 {
		t.Fatalf("expected one warning, got %v", warnings)
	}
	if !strings.Contains(warnings[0], "Authentication: ") {
		t.Errorf("expected warning to be prefixed with parent label %q, got %q", "Authentication: ", warnings[0])
	}
	if len(doc.Groups) != 1 {
		t.Fatalf("expected one Authentication group, got %+v", doc.Groups)
	}
}

type opaqueUnionNestedHolder struct {
	Outer struct {
		Data opaqueUnionFixture `json:"data"`
	} `json:"outer"`
}

func TestBuildDescribeDoc_OpaqueUnionFallback_NestedInGroup(t *testing.T) {
	f := opaqueUnionNestedHolder{}
	f.Outer.Data = opaqueUnionFixture{raw: json.RawMessage(`{"audience":"x"}`)}

	doc, _ := BuildDescribeDoc(f)
	if len(doc.Groups) != 1 || doc.Groups[0].Label != "Outer" {
		t.Fatalf("expected one Outer group, got %+v", doc.Groups)
	}
	group := doc.Groups[0]
	if len(group.Fields) != 1 || group.Fields[0].Label != "Data" || group.Fields[0].Value != `{"audience":"x"}` {
		t.Errorf("expected nested opaque union to render as a JSON blob field in the group, got %+v", group.Fields)
	}
}

type scalarOneOfFixture struct {
	AsString *string         `json:"as_string"`
	AsStruct *clusterFixture `json:"as_struct"`
}

// TestBuildDescribeDoc_MixedPointerFields_NotDetectedAsOneOf documents the
// isOneOf narrowing: a struct with even one pointer-to-scalar field (here,
// AsString) is no longer treated as a oneOf union, even though every
// exported field happens to be a pointer. Both fields render independently
// via the normal (non-oneOf) path: the populated scalar pointer as a bare
// field, and the nil struct pointer as "-" (leafValue's nil-pointer branch
// fires before struct dispatch, so this never reaches a group).
func TestBuildDescribeDoc_MixedPointerFields_NotDetectedAsOneOf(t *testing.T) {
	s := "hello"
	doc, warnings := BuildDescribeDoc(scalarOneOfFixture{AsString: &s})
	if len(warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}
	got := map[string]string{}
	for _, fld := range doc.Fields {
		got[fld.Label] = fld.Value
	}
	if got["As String"] != "hello" {
		t.Errorf("As String = %q, want %q", got["As String"], "hello")
	}
	if got["As Struct"] != "-" {
		t.Errorf("As Struct = %q, want %q (nil pointer-to-struct renders as dash, not a group)", got["As Struct"], "-")
	}
	if len(doc.Groups) != 0 {
		t.Errorf("expected no groups now that this fixture isn't detected as oneOf, got %+v", doc.Groups)
	}
}

// workloadConfigFixture mirrors WorkloadConfiguration's real shape: two
// independent optional pointer fields, one to a scalar and one to a scalar
// slice, both commonly populated together — an ordinary struct, not a
// oneOf union. Regression for the isOneOf false positive.
type workloadConfigFixture struct {
	SpiffeIdTemplate             *string   `json:"spiffe_id_template"`
	WorkloadRegistrationPolicies *[]string `json:"workload_registration_policies"`
}

func TestBuildDescribeDoc_MultiplePointerFieldsBothPopulated_NoWarningNotCollapsed(t *testing.T) {
	tmpl := "spiffe://example.org/ns/{{.Namespace}}"
	policies := []string{"policy-a", "policy-b"}
	f := workloadConfigFixture{SpiffeIdTemplate: &tmpl, WorkloadRegistrationPolicies: &policies}

	doc, warnings := BuildDescribeDoc(f)
	if len(warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}
	got := map[string]string{}
	for _, fld := range doc.Fields {
		got[fld.Label] = fld.Value
	}
	if got["SPIFFE ID Template"] != tmpl {
		t.Errorf("SPIFFE ID Template = %q, want %q", got["SPIFFE ID Template"], tmpl)
	}
	if got["Workload Registration Policies"] != "policy-a, policy-b" {
		t.Errorf("Workload Registration Policies = %q, want %q", got["Workload Registration Policies"], "policy-a, policy-b")
	}
	if len(doc.Groups) != 0 {
		t.Errorf("expected no groups (not a oneOf), got %+v", doc.Groups)
	}
}

// ptrSliceFieldFixture mirrors K8sPsatCluster's *[]string fields, placed as
// a slice-of-struct element so it's rendered via buildTable/structFieldRow.
// Regression for structFieldRow rendering a *[]string cell as Go pointer
// syntax ("&[spire]") instead of the joined value ("spire").
type ptrSliceFieldFixture struct {
	Name                 string    `json:"name"`
	AllowedNodeLabelKeys *[]string `json:"allowed_node_label_keys"`
}

type ptrSliceFieldHolder struct {
	Clusters []ptrSliceFieldFixture `json:"clusters"`
}

func TestBuildDescribeDoc_TableCell_PointerToSliceDereferencedAndJoined(t *testing.T) {
	keys := []string{"spire"}
	f := ptrSliceFieldHolder{Clusters: []ptrSliceFieldFixture{
		{Name: "c1", AllowedNodeLabelKeys: &keys},
		{Name: "c2", AllowedNodeLabelKeys: nil},
	}}
	doc, _ := BuildDescribeDoc(f)
	if len(doc.Tables) != 1 {
		t.Fatalf("expected one table, got %+v", doc.Tables)
	}
	tbl := doc.Tables[0]
	if len(tbl.Rows) != 2 {
		t.Fatalf("expected 2 rows, got %+v", tbl.Rows)
	}
	if tbl.Rows[0][1] != "spire" {
		t.Errorf("populated *[]string cell = %q, want %q (not Go pointer syntax like \"&[spire]\")", tbl.Rows[0][1], "spire")
	}
	if tbl.Rows[1][1] != "-" {
		t.Errorf("nil *[]string cell = %q, want %q", tbl.Rows[1][1], "-")
	}
}

func TestBuildDescribeDoc_TopLevelMap_ScalarFields(t *testing.T) {
	doc, warnings := BuildDescribeDoc(map[string]any{
		"account":  "conjur",
		"username": "alice",
	})
	if len(warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}
	got := map[string]string{}
	for _, f := range doc.Fields {
		got[f.Label] = f.Value
	}
	if got["Account"] != "conjur" || got["Username"] != "alice" {
		t.Errorf("unexpected fields: %+v", doc.Fields)
	}
}

func TestBuildDescribeDoc_TopLevelMap_SortedKeys(t *testing.T) {
	doc, _ := BuildDescribeDoc(map[string]any{"zeta": "z", "alpha": "a"})
	if len(doc.Fields) != 2 || doc.Fields[0].Label != "Alpha" || doc.Fields[1].Label != "Zeta" {
		t.Fatalf("expected sorted-by-key fields, got %+v", doc.Fields)
	}
}

func TestBuildDescribeDoc_TopLevelMap_NullValueRendersDash(t *testing.T) {
	doc, _ := BuildDescribeDoc(map[string]any{"name": "prod", "owner": nil})
	got := map[string]string{}
	for _, f := range doc.Fields {
		got[f.Label] = f.Value
	}
	if got["Owner"] != "-" {
		t.Errorf("expected JSON null to render as \"-\", got %q", got["Owner"])
	}
}

func TestBuildDescribeDoc_TopLevelMap_NestedMapFlattensToOneLine(t *testing.T) {
	// Mirrors a real json.Unmarshal-into-any tree (e.g. a policy load
	// response's "created" object): nested map[string]any values don't
	// match elemStructType's struct-only check (their static element type
	// is interface{}, not a struct), so they render as a compact
	// key=value line via joinScalarCollection rather than a table/group —
	// a disclosed, non-crashing cosmetic limitation for deeply generic
	// JSON trees, not a defect in the typed-struct case this builder was
	// designed for.
	doc, _ := BuildDescribeDoc(map[string]any{
		"status":  "ok",
		"created": map[string]any{"roles": "a, b", "resources": "c"},
	})
	got := map[string]string{}
	for _, f := range doc.Fields {
		got[f.Label] = f.Value
	}
	if got["Status"] != "ok" {
		t.Errorf("unexpected Status field: %+v", doc.Fields)
	}
	if got["Created"] != "resources=c, roles=a, b" {
		t.Errorf("Created = %q, want a sorted key=value line", got["Created"])
	}
}

func TestBuildDescribeDoc_TopLevelMap_JSONArrayOfStrings(t *testing.T) {
	doc, _ := BuildDescribeDoc(map[string]any{"roles": []any{"admin", "user"}})
	got := map[string]string{}
	for _, f := range doc.Fields {
		got[f.Label] = f.Value
	}
	if got["Roles"] != "admin, user" {
		t.Errorf("Roles = %q, want %q", got["Roles"], "admin, user")
	}
}

type EmbeddedBase struct {
	Type string `json:"type"`
	Name string `json:"name"`
}

type embeddedExported struct {
	EmbeddedBase
	Branch string `json:"branch"`
}

type embeddedPointer struct {
	*EmbeddedBase
	Branch string `json:"branch"`
}

type embeddedTagged struct {
	EmbeddedBase `json:"base"`
}

// fieldPairs lists doc's fields as "Label=value", in order.
func fieldPairs(doc *DescribeDoc) []string {
	pairs := make([]string, len(doc.Fields))
	for i, f := range doc.Fields {
		pairs[i] = f.Label + "=" + f.Value
	}
	return pairs
}

func TestBuildDescribeDoc_EmbeddedStructFieldsArePromoted(t *testing.T) {
	// As in encoding/json, an embedded struct's fields read as the outer
	// struct's own, in place, not as a group named after the embedded type.
	doc, _ := BuildDescribeDoc(embeddedExported{EmbeddedBase: EmbeddedBase{Type: "jwt", Name: "myVendor"}, Branch: "conjur/authn-jwt"})
	if got, want := strings.Join(fieldPairs(doc), ", "), "Type=jwt, Name=myVendor, Branch=conjur/authn-jwt"; got != want {
		t.Errorf("fields = %q, want %q", got, want)
	}
	if len(doc.Groups) != 0 {
		t.Errorf("embedded struct must not become a group, got %+v", doc.Groups)
	}
}

func TestBuildDescribeDoc_EmbeddedPointer(t *testing.T) {
	doc, _ := BuildDescribeDoc(embeddedPointer{EmbeddedBase: &EmbeddedBase{Type: "jwt", Name: "myVendor"}, Branch: "b"})
	if got, want := strings.Join(fieldPairs(doc), ", "), "Type=jwt, Name=myVendor, Branch=b"; got != want {
		t.Errorf("fields = %q, want %q", got, want)
	}

	// JSON leaves a nil embedded pointer out, so the report shows nothing for it.
	doc, _ = BuildDescribeDoc(embeddedPointer{Branch: "b"})
	if got, want := strings.Join(fieldPairs(doc), ", "), "Branch=b"; got != want {
		t.Errorf("fields = %q, want %q", got, want)
	}
}

func TestBuildDescribeDoc_EmbeddedStructWithJSONNameIsAGroup(t *testing.T) {
	// A json name makes the embedded struct a named JSON object, so it stays
	// a group of its own.
	doc, _ := BuildDescribeDoc(embeddedTagged{EmbeddedBase{Type: "jwt", Name: "myVendor"}})
	if len(doc.Groups) != 1 || doc.Groups[0].Label != "Base" {
		t.Fatalf("expected one Base group, got %+v", doc.Groups)
	}
}

func TestBuildDescribeDoc_NestedMapUsesDottedKeys(t *testing.T) {
	// Mirrors an authenticator's data: a map[string]any decoded from JSON,
	// with an object and a list inside it.
	var data map[string]any
	if err := json.Unmarshal([]byte(`{
		"audience": "conjur",
		"identity": {"token_app_property": "repository_id", "identity_path": "data/apps"},
		"scopes": ["openid", "email"],
		"empty": {}
	}`), &data); err != nil {
		t.Fatal(err)
	}
	doc, _ := BuildDescribeDoc(struct {
		Data map[string]any `json:"data"`
	}{data})
	want := "audience=conjur, empty={}, identity.identity_path=data/apps, identity.token_app_property=repository_id, scopes=[\"openid\",\"email\"]"
	if len(doc.Fields) != 1 || doc.Fields[0].Value != want {
		t.Errorf("Data = %+v, want %q", doc.Fields, want)
	}
	if strings.Contains(doc.Fields[0].Value, "map[") {
		t.Errorf("nested map must not render in Go syntax: %q", doc.Fields[0].Value)
	}
}

func TestBuildDescribeDoc_SliceOfObjectsJoinsAsJSON(t *testing.T) {
	doc, _ := BuildDescribeDoc(map[string]any{"items": []any{map[string]any{"id": "a"}, "b"}})
	if got, want := doc.Fields[0].Value, `{"id":"a"}, b`; got != want {
		t.Errorf("Items = %q, want %q", got, want)
	}
}

func TestBuildDescribeDoc_EmptyStringRendersDash(t *testing.T) {
	doc, _ := BuildDescribeDoc(struct {
		Name   string            `json:"name"`
		Branch string            `json:"branch"`
		Tags   []string          `json:"tags"`
		Labels map[string]string `json:"labels"`
	}{Name: "x", Tags: []string{"a", ""}, Labels: map[string]string{"k": ""}})
	if got, want := strings.Join(fieldPairs(doc), ", "), "Name=x, Branch=-, Tags=a, -, Labels=k=-"; got != want {
		t.Errorf("fields = %q, want %q", got, want)
	}
}

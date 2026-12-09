package client

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCreateNetworkPathAndBody(t *testing.T) {
	var gotPath, gotMethod string
	var gotBody CreateNetworkRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotMethod = r.URL.Path, r.Method
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		_ = json.NewEncoder(w).Encode(CreateNetworkResponse{Network: 11})
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	id, err := c.CreateNetwork(context.Background(), CreateNetworkRequest{Cluster: 0, Template: "NAME = \"n\"\n"})
	if err != nil {
		t.Fatal(err)
	}
	if id != 11 {
		t.Errorf("id = %d, want 11", id)
	}
	if gotMethod != http.MethodPost || gotPath != "/manifold-api/v3-preview/cloud/network" {
		t.Errorf("unexpected %s %s", gotMethod, gotPath)
	}
	if gotBody.Template == "" {
		t.Error("template not sent")
	}
}

func TestSecurityGroupCRUDPaths(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.Method+" "+r.URL.Path)
		switch {
		case r.Method == http.MethodPost:
			_ = json.NewEncoder(w).Encode(CreateSecurityGroupResponse{SecurityGroup: 5})
		case r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(SecurityGroupResponse{SecurityGroup: SecurityGroup{ID: 5, Name: "sg"}})
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	ctx := context.Background()
	id, err := c.CreateSecurityGroup(ctx, CreateSecurityGroupRequest{Template: "NAME=\"sg\"\n"})
	if err != nil || id != 5 {
		t.Fatalf("create: id=%d err=%v", id, err)
	}
	if _, err := c.GetSecurityGroup(ctx, 5); err != nil {
		t.Fatal(err)
	}
	if err := c.RenameSecurityGroup(ctx, 5, "sg2"); err != nil {
		t.Fatal(err)
	}
	if err := c.CommitSecurityGroup(ctx, 5); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteSecurityGroup(ctx, 5); err != nil {
		t.Fatal(err)
	}

	want := []string{
		"POST /manifold-api/v3-preview/cloud/security-group",
		"GET /manifold-api/v3-preview/cloud/security-group/5",
		"PATCH /manifold-api/v3-preview/cloud/security-group/5/rename",
		"PATCH /manifold-api/v3-preview/cloud/security-group/5/commit",
		"DELETE /manifold-api/v3-preview/cloud/security-group/5",
	}
	if len(paths) != len(want) {
		t.Fatalf("got %v", paths)
	}
	for i := range want {
		if paths[i] != want[i] {
			t.Errorf("step %d: got %q want %q", i, paths[i], want[i])
		}
	}
}

func TestImageCreateAndChangeType(t *testing.T) {
	var lastPath string
	var typeBody ChangeImageTypeRequest
	var createBody CreateImageRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastPath = r.URL.Path
		switch {
		case r.Method == http.MethodPost:
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &createBody)
			_ = json.NewEncoder(w).Encode(CreateImageResponse{Image: 9})
		case r.URL.Path == "/manifold-api/v3-preview/cloud/image/9/type":
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &typeBody)
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	ctx := context.Background()
	id, err := c.CreateImage(ctx, CreateImageRequest{Datastore: 1, Template: "NAME=\"img\"\nTYPE=\"OS\"\n"})
	if err != nil || id != 9 {
		t.Fatalf("create image id=%d err=%v", id, err)
	}
	if createBody.Datastore != 1 {
		t.Errorf("datastore not sent: %+v", createBody)
	}
	if err := c.ChangeImageType(ctx, 9, "DATABLOCK"); err != nil {
		t.Fatal(err)
	}
	if typeBody.Type != "DATABLOCK" {
		t.Errorf("type body = %q", typeBody.Type)
	}
	if lastPath != "/manifold-api/v3-preview/cloud/image/9/type" {
		t.Errorf("last path %q", lastPath)
	}
}

func TestGroupListAndGetPaths(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.Method+" "+r.URL.Path)
		if strings.HasSuffix(r.URL.Path, "/group") {
			_ = json.NewEncoder(w).Encode(map[string]any{"groups": []Group{
				{ID: 0, Name: "oneadmin"}, {ID: 100, Name: "SoftIron Systems"},
			}})
			return
		}
		_ = json.NewEncoder(w).Encode(GroupResponse{Group: Group{
			ID: 100, Name: "SoftIron Systems", Users: flexInts{2, 3}, Admins: flexInts{2},
		}})
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	ctx := context.Background()

	groups, err := c.ListGroups(ctx)
	if err != nil || len(groups) != 2 {
		t.Fatalf("list: got %d groups err=%v", len(groups), err)
	}

	g, err := c.GetGroup(ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	if g.Name != "SoftIron Systems" || len(g.Users.Ints()) != 2 || len(g.Admins.Ints()) != 1 {
		t.Errorf("get: %+v", g)
	}

	want := []string{
		"GET /manifold-api/v3-preview/cloud/group",
		"GET /manifold-api/v3-preview/cloud/group/100",
	}
	for i, w := range want {
		if paths[i] != w {
			t.Errorf("path[%d] = %q, want %q", i, paths[i], w)
		}
	}
}

// The group list endpoint takes no server-side filter, so the client must not
// invent one — a stray query parameter could be rejected or silently ignored.
func TestListGroupsSendsNoQuery(t *testing.T) {
	var gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		_ = json.NewEncoder(w).Encode(map[string]any{"groups": []Group{}})
	}))
	defer srv.Close()

	if _, err := newTestClient(t, srv).ListGroups(context.Background()); err != nil {
		t.Fatal(err)
	}
	if gotQuery != "" {
		t.Errorf("expected no query string, got %q", gotQuery)
	}
}

func TestSetInstanceGroupOmitsUser(t *testing.T) {
	var gotPath, gotMethod string
	var raw []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotMethod = r.URL.Path, r.Method
		raw, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	if err := newTestClient(t, srv).SetInstanceGroup(context.Background(), 42, 7); err != nil {
		t.Fatal(err)
	}
	if gotMethod != http.MethodPatch || gotPath != "/manifold-api/v3-preview/cloud/instance/42/ownership" {
		t.Errorf("unexpected %s %s", gotMethod, gotPath)
	}

	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	if body["group"] != float64(7) {
		t.Errorf("group = %v, want 7", body["group"])
	}
	// A group-only change must not send user, which would reassign the owner.
	if _, present := body["user"]; present {
		t.Errorf("user should be omitted, body = %s", raw)
	}
}

func TestSetInstancePermissionsBody(t *testing.T) {
	var gotPath, gotMethod string
	var gotBody ChangeInstancePermissionsRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotMethod = r.URL.Path, r.Method
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	p, err := ParsePerms("660")
	if err != nil {
		t.Fatal(err)
	}
	if err := newTestClient(t, srv).SetInstancePermissions(context.Background(), 42, p); err != nil {
		t.Fatal(err)
	}
	if gotMethod != http.MethodPatch || gotPath != "/manifold-api/v3-preview/cloud/instance/42/permissions" {
		t.Errorf("unexpected %s %s", gotMethod, gotPath)
	}
	if !gotBody.Permissions.OwnerUse || !gotBody.Permissions.GroupManage || gotBody.Permissions.OtherUse {
		t.Errorf("permissions body wrong: %+v", gotBody.Permissions)
	}
}

func TestInstancePermissionsDecoding(t *testing.T) {
	// Reads are grouped by actor, unlike the flat write form.
	body := `{"instance":{"id":"7","permissions":{"owner":{"use":true,"manage":true,"admin":false},` +
		`"group":{"use":true,"manage":true,"admin":false},"other":{"use":false,"manage":false,"admin":false}}}}`
	var resp InstanceResponse
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.Instance.Permissions == nil {
		t.Fatal("permissions not decoded")
	}
	if got := resp.Instance.Permissions.String(); got != "660" {
		t.Errorf("permissions = %s, want 660", got)
	}
}

func TestInstanceWithoutPermissionsDecodes(t *testing.T) {
	// Older payloads omit the field entirely; it must stay nil rather than
	// reading back as "000".
	var resp InstanceResponse
	if err := json.Unmarshal([]byte(`{"instance":{"id":"7"}}`), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.Instance.Permissions != nil {
		t.Errorf("permissions = %+v, want nil", resp.Instance.Permissions)
	}
}

func TestListInstances(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"instances": []Instance{
			{ID: 1, Name: "a", State: newVMState(StateActive)}, {ID: 2, Name: "b", State: newVMState(StatePoweroff)},
		}})
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	vms, err := c.ListInstances(context.Background())
	if err != nil || len(vms) != 2 {
		t.Fatalf("got %d vms err=%v", len(vms), err)
	}
}

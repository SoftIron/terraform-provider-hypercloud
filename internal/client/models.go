package client

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
)

// The Manifold API is inconsistent about JSON scalar types: numeric fields are
// sometimes encoded as JSON numbers and sometimes as quoted strings (e.g.
// "state": "3"). The flex* types below accept either form so decoding is robust.

// flexInt is an int that unmarshals from a JSON number or a quoted number.
type flexInt int

func (f *flexInt) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || string(b) == "null" {
		*f = 0
		return nil
	}
	// Strip surrounding quotes if present.
	if b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		if s == "" {
			*f = 0
			return nil
		}
		b = []byte(s)
	}
	n, err := strconv.ParseInt(string(b), 10, 64)
	if err != nil {
		// Tolerate values like "2.0".
		ff, ferr := strconv.ParseFloat(string(b), 64)
		if ferr != nil {
			return fmt.Errorf("flexInt: cannot parse %q as integer", string(b))
		}
		n = int64(ff)
	}
	*f = flexInt(n)
	return nil
}

// Int returns the value as a plain int.
func (f flexInt) Int() int { return int(f) }

// flexInts is a slice of flexInt with a helper to recover a []int.
type flexInts []flexInt

// Ints converts the slice to a plain []int.
func (s flexInts) Ints() []int {
	out := make([]int, len(s))
	for i, v := range s {
		out[i] = int(v)
	}
	return out
}

// flexStr is a string that also accepts a JSON number (rendered as its text).
type flexStr string

func (f *flexStr) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || string(b) == "null" {
		*f = ""
		return nil
	}
	if b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*f = flexStr(s)
		return nil
	}
	*f = flexStr(string(b))
	return nil
}

// String returns the value as a plain string.
func (f flexStr) String() string { return string(f) }

// Template is the free-form HyperCloud template/user_template object. The
// Manifold OpenAPI spec models these as open objects, so we keep them as a
// generic map and extract well-known keys (CPU, MEMORY, NIC, …) on demand.
type Template map[string]any

// LoginResponse is returned by GET /manifold-api/login.
type LoginResponse struct {
	Token        string `json:"token"`
	RefreshToken string `json:"refresh_token"`
}

// InfoResponse is returned by GET /manifold-api/v2 and used as a cheap auth probe.
type InfoResponse struct {
	ProductName    string `json:"product_name"`
	ProductRelease string `json:"product_release"`
}

// SystemVersionResponse is returned by GET /v3-preview/cloud/system/version.
type SystemVersionResponse struct {
	Version string `json:"version"`
}

// Instance is the HyperCloud VM object (subset of the spec's LockedInstance that
// is stable and useful to Terraform). The free-form deployment data is kept in
// Template/UserTemplate.
type Instance struct {
	ID           flexInt      `json:"id"`
	Name         string       `json:"name"`
	State        vmState      `json:"state"`
	LCMState     flexStr      `json:"lcm_state"`
	UserID       flexInt      `json:"user_id"`
	UserName     string       `json:"user_name"`
	GroupID      flexInt      `json:"group_id"`
	GroupName    string       `json:"group_name"`
	StartTime    flexStr      `json:"start_time"`
	EndTime      flexStr      `json:"end_time"`
	DeployID     string       `json:"deploy_id"`
	Permissions  *Permissions `json:"permissions"`
	Template     Template     `json:"template"`
	UserTemplate Template     `json:"user_template"`
}

// Permissions is the read side of an object's access bits, as returned by the
// GET endpoints. Note the asymmetry with Perms below: reads are grouped by
// actor, writes are a flat set of nine booleans.
type Permissions struct {
	Owner PermBits `json:"owner"`
	Group PermBits `json:"group"`
	Other PermBits `json:"other"`
}

// PermBits is one actor's use/manage/admin triple.
type PermBits struct {
	Use    bool `json:"use"`
	Manage bool `json:"manage"`
	Admin  bool `json:"admin"`
}

// Perms is the write side of the access bits, as accepted by the PATCH
// permissions endpoints.
type Perms struct {
	OwnerUse    bool `json:"owner_use"`
	OwnerManage bool `json:"owner_manage"`
	OwnerAdmin  bool `json:"owner_admin"`
	GroupUse    bool `json:"group_use"`
	GroupManage bool `json:"group_manage"`
	GroupAdmin  bool `json:"group_admin"`
	OtherUse    bool `json:"other_use"`
	OtherManage bool `json:"other_manage"`
	OtherAdmin  bool `json:"other_admin"`
}

// ChangeInstanceOwnershipRequest is the body of PATCH /instance/{id}/ownership.
// Both fields are optional; omitting one leaves that side of the ownership
// unchanged, so a group-only change does not disturb the owning user.
type ChangeInstanceOwnershipRequest struct {
	User  *int `json:"user,omitempty"`
	Group *int `json:"group,omitempty"`
}

// ChangeInstancePermissionsRequest is the body of PATCH /instance/{id}/permissions.
type ChangeInstancePermissionsRequest struct {
	Permissions Perms `json:"permissions"`
}

// InstanceResponse wraps GET /instance/{id}.
type InstanceResponse struct {
	Instance Instance `json:"instance"`
}

// InstantiateTemplateRequest is the body of PATCH /template/{id}/instantiate.
type InstantiateTemplateRequest struct {
	Name     string `json:"name,omitempty"`
	Data     string `json:"data,omitempty"`
	DiskCopy bool   `json:"disk_copy"`
	Hold     bool   `json:"hold"`
}

// InstantiateTemplateResponse is returned by the instantiate endpoint.
type InstantiateTemplateResponse struct {
	Instance flexInt `json:"instance"`
}

// SetInstanceActionRequest is the body of PATCH /instance/{id}/action.
type SetInstanceActionRequest struct {
	Action string `json:"action"`
}

// SetInstanceNameRequest is the body of PATCH /instance/{id}/name.
type SetInstanceNameRequest struct {
	Name string `json:"name"`
}

// InstanceTemplate is a registered VM template.
type InstanceTemplate struct {
	ID       flexInt  `json:"id"`
	Name     string   `json:"name"`
	UID      flexInt  `json:"uid"`
	UName    string   `json:"uname"`
	GID      flexInt  `json:"gid"`
	GName    string   `json:"gname"`
	RegTime  flexInt  `json:"regtime"`
	Template Template `json:"template"`
}

// Host is a compute host.
type Host struct {
	ID        flexInt  `json:"id"`
	Name      string   `json:"name"`
	State     flexStr  `json:"state"`
	Cluster   string   `json:"cluster"`
	ClusterID flexInt  `json:"cluster_id"`
	Instances flexInts `json:"instances"`
	Template  Template `json:"template"`
}

// HostResponse wraps GET /host/{id}.
type HostResponse struct {
	Host Host `json:"host"`
}

// Datastore is a storage datastore.
type Datastore struct {
	ID        flexInt  `json:"id"`
	Name      string   `json:"name"`
	State     flexStr  `json:"state"`
	Type      flexStr  `json:"type"`
	TotalMB   flexInt  `json:"total_mb"`
	FreeMB    flexInt  `json:"free_mb"`
	UsedMB    flexInt  `json:"used_mb"`
	UserID    flexInt  `json:"user_id"`
	UserName  string   `json:"user_name"`
	GroupID   flexInt  `json:"group_id"`
	GroupName string   `json:"group_name"`
	Clusters  flexInts `json:"clusters"`
	Images    flexInts `json:"images"`
	Template  Template `json:"template"`
}

// Image is a VM image.
type Image struct {
	ID               flexInt  `json:"id"`
	Name             string   `json:"name"`
	State            flexStr  `json:"state"`
	Type             flexStr  `json:"type"`
	Size             flexInt  `json:"size"`
	Datastore        string   `json:"datastore"`
	DatastoreID      flexInt  `json:"datastore_id"`
	Persistent       flexInt  `json:"persistent"`
	RunningInstances flexInt  `json:"running_instances"`
	UserID           flexInt  `json:"user_id"`
	UserName         string   `json:"user_name"`
	GroupID          flexInt  `json:"group_id"`
	GroupName        string   `json:"group_name"`
	Template         Template `json:"template"`
}

// Network is a virtual network.
type Network struct {
	ID         flexInt  `json:"id"`
	Name       string   `json:"name"`
	State      flexStr  `json:"state"`
	Bridge     string   `json:"bridge"`
	VLANID     flexStr  `json:"vlanid"`
	UsedLeases flexInt  `json:"used_leases"`
	UID        flexInt  `json:"uid"`
	UserName   string   `json:"user_name"`
	GID        flexInt  `json:"gid"`
	GroupName  string   `json:"group_name"`
	Clusters   flexInts `json:"clusters"`
	Template   Template `json:"template"`
}

// Group is a HyperCloud user group. Quotas are deliberately not decoded: they
// are deeply nested, change shape between releases, and nothing in the provider
// consumes them.
type Group struct {
	ID       flexInt  `json:"id"`
	Name     string   `json:"name"`
	Users    flexInts `json:"users"`
	Admins   flexInts `json:"admins"`
	Template Template `json:"template"`
}

// GroupResponse wraps GET /group/{id}.
type GroupResponse struct {
	Group Group `json:"group"`
}

// SecurityGroup is a security group.
type SecurityGroup struct {
	ID        flexInt  `json:"id"`
	Name      string   `json:"name"`
	UserID    flexInt  `json:"user_id"`
	UserName  string   `json:"user_name"`
	GroupID   flexInt  `json:"group_id"`
	GroupName string   `json:"group_name"`
	Template  Template `json:"template"`
}

// Cluster is a HyperCloud cluster grouping hosts/datastores/networks.
type Cluster struct {
	ID         flexInt  `json:"id"`
	Name       string   `json:"name"`
	Hosts      flexInts `json:"hosts"`
	Datastores flexInts `json:"datastores"`
	Networks   flexInts `json:"networks"`
	Template   Template `json:"template"`
}

// ClusterResponse wraps GET /cluster/{id}.
type ClusterResponse struct {
	Cluster Cluster `json:"cluster"`
}

// NameRequest is the body for the various rename/name endpoints ({name}).
type NameRequest struct {
	Name string `json:"name"`
}

// --- Network create/update ---

// CreateNetworkRequest is the body of POST /network.
type CreateNetworkRequest struct {
	Cluster  int    `json:"cluster"`
	Template string `json:"template"`
}

// CreateNetworkResponse is returned by POST /network.
type CreateNetworkResponse struct {
	Network flexInt `json:"network"`
}

// UpdateNetworkRequest is the body of PATCH /network/{id}.
type UpdateNetworkRequest struct {
	Merge    bool   `json:"merge"`
	Template string `json:"template"`
}

// NetworkResponse wraps GET /network/{id}.
type NetworkResponse struct {
	Network Network `json:"network"`
}

// --- Security group create/update ---

// CreateSecurityGroupRequest is the body of POST /security-group.
type CreateSecurityGroupRequest struct {
	Template string `json:"template"`
}

// CreateSecurityGroupResponse is returned by POST /security-group.
type CreateSecurityGroupResponse struct {
	SecurityGroup flexInt `json:"security_group"`
}

// UpdateSecurityGroupRequest is the body of PATCH /security-group/{id}.
type UpdateSecurityGroupRequest struct {
	Merge    bool   `json:"merge"`
	Template string `json:"template"`
}

// SecurityGroupResponse wraps GET /security-group/{id}.
type SecurityGroupResponse struct {
	SecurityGroup SecurityGroup `json:"security_group"`
}

// --- Image create/update ---

// CreateImageRequest is the body of POST /image.
type CreateImageRequest struct {
	Datastore       int    `json:"datastore"`
	EnforceCapacity bool   `json:"enforce_capacity,omitempty"`
	Template        string `json:"template"`
}

// CreateImageResponse is returned by POST /image.
type CreateImageResponse struct {
	Image flexInt `json:"image"`
}

// UpdateImageRequest is the body of PATCH /image/{id}.
type UpdateImageRequest struct {
	Merge    bool   `json:"merge"`
	Template string `json:"template"`
}

// ImageResponse wraps GET /image/{id}.
type ImageResponse struct {
	Image Image `json:"image"`
}

// ChangeImageTypeRequest is the body of PATCH /image/{id}/type.
type ChangeImageTypeRequest struct {
	Type string `json:"type"`
}

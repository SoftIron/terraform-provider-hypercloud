package provider

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/softiron/terraform-provider-hypercloud/internal/client"
)

var (
	_ resource.Resource                = (*networkResource)(nil)
	_ resource.ResourceWithConfigure   = (*networkResource)(nil)
	_ resource.ResourceWithImportState = (*networkResource)(nil)
)

type networkResource struct {
	client *client.Client
}

// NewNetworkResource returns the hypercloud_network managed resource.
func NewNetworkResource() resource.Resource { return &networkResource{} }

type networkResourceModel struct {
	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	ClusterID    types.Int64  `tfsdk:"cluster_id"`
	Template     types.String `tfsdk:"template"`
	State        types.String `tfsdk:"state"`
	Bridge       types.String `tfsdk:"bridge"`
	VLANID       types.String `tfsdk:"vlan_id"`
	UsedLeases   types.Int64  `tfsdk:"used_leases"`
	TemplateJSON types.String `tfsdk:"template_json"`

	Timeouts timeouts.Value `tfsdk:"timeouts"`
}

func (r *networkResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_network"
}

func (r *networkResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a HyperCloud virtual network. The network's attributes (VN_MAD, BRIDGE, " +
			"PHYDEV, address ranges, …) are supplied through the free-form `template` body. `name` and " +
			"`template` are updated in place; `cluster_id` forces replacement.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "Network ID.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "Network name. Updated in place.",

				Validators: []validator.String{nonBlankName("network")},
			},
			"cluster_id": schema.Int64Attribute{
				Optional:      true,
				Computed:      true,
				Default:       int64default.StaticInt64(0),
				Description:   "Cluster to create the network in. Defaults to 0. Forces replacement when changed.",
				PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()},
			},
			"template": schema.StringAttribute{
				Optional: true,
				Description: "Free-form network template body (without NAME), e.g. " +
					"`VN_MAD = \"bridge\"\\nBRIDGE = \"br0\"`. Updated in place (replaces the template).",
			},
			"state":         schema.StringAttribute{Computed: true, Description: "Network state."},
			"bridge":        schema.StringAttribute{Computed: true, Description: "Backing bridge."},
			"vlan_id":       schema.StringAttribute{Computed: true, Description: "VLAN ID."},
			"used_leases":   schema.Int64Attribute{Computed: true, Description: "Number of leases in use."},
			"template_json": schema.StringAttribute{Computed: true, Description: "Observed template body as JSON."},
		},
		Blocks: map[string]schema.Block{
			"timeouts": timeouts.Block(ctx, timeouts.Opts{Delete: true}),
		},
	}
}

func (r *networkResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFromProviderData(req.ProviderData, &resp.Diagnostics)
}

func (r *networkResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		providerNotConfigured(&resp.Diagnostics)
		return
	}
	var plan networkResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id, err := r.client.CreateNetwork(ctx, client.CreateNetworkRequest{
		Cluster:  int(plan.ClusterID.ValueInt64()),
		Template: composeNamedTemplate(plan.Name.ValueString(), plan.Template.ValueString()),
	})
	if err != nil {
		apiError(&resp.Diagnostics, "creating", refByName("network", plan.Name.ValueString()), err)
		return
	}

	net, err := r.client.GetNetwork(ctx, id)
	if err != nil {
		// The network exists — the provider just cannot describe it. Saying so
		// matters, because a bare "create failed" would send the user looking
		// for a network that is actually there.
		apiError(&resp.Diagnostics, "reading back the newly created",
			ref("network", plan.Name.ValueString(), strconv.Itoa(id)), err)
		return
	}
	plan.applyNetwork(net)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *networkResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		providerNotConfigured(&resp.Diagnostics)
		return
	}
	var state networkResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := strconv.Atoi(state.ID.ValueString())
	if err != nil {
		corruptStateID(&resp.Diagnostics, "network", "hypercloud_network", state.ID.ValueString())
		return
	}
	net, err := r.client.GetNetwork(ctx, id)
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		apiError(&resp.Diagnostics, "reading",
			ref("network", state.Name.ValueString(), state.ID.ValueString()), err)
		return
	}
	state.applyNetwork(net)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *networkResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		providerNotConfigured(&resp.Diagnostics)
		return
	}
	var plan, state networkResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := strconv.Atoi(state.ID.ValueString())
	if err != nil {
		corruptStateID(&resp.Diagnostics, "network", "hypercloud_network", state.ID.ValueString())
		return
	}
	obj := ref("network", state.Name.ValueString(), state.ID.ValueString())

	if plan.Name.ValueString() != state.Name.ValueString() {
		if err := r.client.SetNetworkName(ctx, id, plan.Name.ValueString()); err != nil {
			apiError(&resp.Diagnostics, "renaming", obj, err,
				fmt.Sprintf("to %q", plan.Name.ValueString()))
			return
		}
	}
	if plan.Template.ValueString() != state.Template.ValueString() {
		if err := r.client.UpdateNetwork(ctx, id, client.UpdateNetworkRequest{
			Merge:    false,
			Template: composeNamedTemplate(plan.Name.ValueString(), plan.Template.ValueString()),
		}); err != nil {
			apiError(&resp.Diagnostics, "updating the template of", obj, err)
			return
		}
	}

	net, err := r.client.GetNetwork(ctx, id)
	if err != nil {
		apiError(&resp.Diagnostics, "reading back the updated", obj, err)
		return
	}
	plan.applyNetwork(net)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *networkResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		providerNotConfigured(&resp.Diagnostics)
		return
	}
	var state networkResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := strconv.Atoi(state.ID.ValueString())
	if err != nil {
		corruptStateID(&resp.Diagnostics, "network", "hypercloud_network", state.ID.ValueString())
		return
	}
	obj := ref("network", state.Name.ValueString(), state.ID.ValueString())
	if err := r.client.DeleteNetwork(ctx, id); err != nil {
		// Already gone is the outcome the destroy wanted.
		if client.IsNotFound(err) {
			return
		}
		deleteBlocked(&resp.Diagnostics, obj, err)
		return
	}

	deleteTimeout, diags := state.Timeouts.Delete(ctx, 5*time.Minute)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	waitCtx, cancel := context.WithTimeout(ctx, deleteTimeout)
	defer cancel()

	// Confirm the network is actually gone so Terraform does not drop a
	// still-existing (e.g. lease-blocked) network from state.
	if err := r.client.WaitForNetworkGone(waitCtx, id); err != nil {
		waitFailure{
			Obj:         obj,
			Goal:        "be deleted",
			Timeout:     deleteTimeout,
			TimeoutAttr: "delete",
			Err:         err,
		}.addTo(&resp.Diagnostics)
	}
}

func (r *networkResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if _, err := strconv.Atoi(req.ID); err != nil {
		invalidImportID(&resp.Diagnostics, "network", "hypercloud_network", req.ID)
		return
	}
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// applyNetwork refreshes observable/computed fields. The write-only `template`
// input is left untouched to avoid perpetual diffs.
func (m *networkResourceModel) applyNetwork(n *client.Network) {
	m.ID = types.StringValue(strconv.Itoa(n.ID.Int()))
	m.Name = types.StringValue(n.Name)
	m.State = types.StringValue(n.State.String())
	m.Bridge = types.StringValue(n.Bridge)
	m.VLANID = types.StringValue(n.VLANID.String())
	m.UsedLeases = types.Int64Value(int64(n.UsedLeases))
	m.TemplateJSON = templateJSON(n.Template)
}

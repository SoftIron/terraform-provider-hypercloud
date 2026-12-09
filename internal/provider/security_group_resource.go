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
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/softiron/terraform-provider-hypercloud/internal/client"
)

var (
	_ resource.Resource                = (*securityGroupResource)(nil)
	_ resource.ResourceWithConfigure   = (*securityGroupResource)(nil)
	_ resource.ResourceWithImportState = (*securityGroupResource)(nil)
)

type securityGroupResource struct {
	client *client.Client
}

// NewSecurityGroupResource returns the hypercloud_security_group managed resource.
func NewSecurityGroupResource() resource.Resource { return &securityGroupResource{} }

type securityGroupResourceModel struct {
	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	Template     types.String `tfsdk:"template"`
	UserName     types.String `tfsdk:"user_name"`
	GroupName    types.String `tfsdk:"group_name"`
	TemplateJSON types.String `tfsdk:"template_json"`

	Timeouts timeouts.Value `tfsdk:"timeouts"`
}

func (r *securityGroupResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_security_group"
}

func (r *securityGroupResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a HyperCloud security group. Rules are supplied through the free-form " +
			"`template` body (RULE = [ ... ] blocks). After a template change the provider commits the " +
			"group so its members pick up the new rules. `name` and `template` are updated in place.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "Security group ID.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "Security group name. Updated in place.",

				Validators: []validator.String{nonBlankName("security group")},
			},
			"template": schema.StringAttribute{
				Optional: true,
				Description: "Free-form security group template body (without NAME), typically one or more " +
					"`RULE = [ ... ]` blocks. Updated in place (replaces the template).",
			},
			"user_name":     schema.StringAttribute{Computed: true, Description: "Owner user name."},
			"group_name":    schema.StringAttribute{Computed: true, Description: "Owner group name."},
			"template_json": schema.StringAttribute{Computed: true, Description: "Observed template body as JSON."},
		},
		Blocks: map[string]schema.Block{
			"timeouts": timeouts.Block(ctx, timeouts.Opts{Delete: true}),
		},
	}
}

func (r *securityGroupResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFromProviderData(req.ProviderData, &resp.Diagnostics)
}

func (r *securityGroupResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		providerNotConfigured(&resp.Diagnostics)
		return
	}
	var plan securityGroupResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id, err := r.client.CreateSecurityGroup(ctx, client.CreateSecurityGroupRequest{
		Template: composeNamedTemplate(plan.Name.ValueString(), plan.Template.ValueString()),
	})
	if err != nil {
		apiError(&resp.Diagnostics, "creating", refByName("security group", plan.Name.ValueString()), err)
		return
	}

	sg, err := r.client.GetSecurityGroup(ctx, id)
	if err != nil {
		apiError(&resp.Diagnostics, "reading back the newly created",
			ref("security group", plan.Name.ValueString(), strconv.Itoa(id)), err)
		return
	}
	plan.applySecurityGroup(sg)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *securityGroupResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		providerNotConfigured(&resp.Diagnostics)
		return
	}
	var state securityGroupResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := strconv.Atoi(state.ID.ValueString())
	if err != nil {
		corruptStateID(&resp.Diagnostics, "security group", "hypercloud_security_group", state.ID.ValueString())
		return
	}
	sg, err := r.client.GetSecurityGroup(ctx, id)
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		apiError(&resp.Diagnostics, "reading",
			ref("security group", state.Name.ValueString(), state.ID.ValueString()), err)
		return
	}
	state.applySecurityGroup(sg)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *securityGroupResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		providerNotConfigured(&resp.Diagnostics)
		return
	}
	var plan, state securityGroupResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := strconv.Atoi(state.ID.ValueString())
	if err != nil {
		corruptStateID(&resp.Diagnostics, "security group", "hypercloud_security_group", state.ID.ValueString())
		return
	}
	obj := ref("security group", state.Name.ValueString(), state.ID.ValueString())

	if plan.Name.ValueString() != state.Name.ValueString() {
		if err := r.client.RenameSecurityGroup(ctx, id, plan.Name.ValueString()); err != nil {
			apiError(&resp.Diagnostics, "renaming", obj, err,
				fmt.Sprintf("to %q", plan.Name.ValueString()))
			return
		}
	}
	if plan.Template.ValueString() != state.Template.ValueString() {
		if err := r.client.UpdateSecurityGroup(ctx, id, client.UpdateSecurityGroupRequest{
			Merge:    false,
			Template: composeNamedTemplate(plan.Name.ValueString(), plan.Template.ValueString()),
		}); err != nil {
			apiError(&resp.Diagnostics, "updating the rules of", obj, err)
			return
		}
		// Propagate the new rules to member VMs. A failed commit means member
		// VMs are still enforcing the OLD rules, so this must be a hard error:
		// state is not updated and the next apply retries the update + commit.
		if err := r.client.CommitSecurityGroup(ctx, id); err != nil {
			_, serverDetail := apiErrorText("committing the new rules of", obj, err)
			resp.Diagnostics.AddError(
				fmt.Sprintf("New rules for %s are not being enforced", obj.short()),
				join(
					fmt.Sprintf("HyperCloud accepted the new rules for %s, but the commit that pushes "+
						"them out to the VMs using the group did not succeed. Those VMs are still "+
						"enforcing the PREVIOUS rules.", obj),
					"If the change tightened access, the traffic you intended to block is still "+
						"allowed; if it loosened access, the traffic you intended to allow is still "+
						"blocked. Terraform has not recorded the change, so re-running terraform "+
						"apply retries both the update and the commit.",
					serverDetail,
				))
			return
		}
	}

	sg, err := r.client.GetSecurityGroup(ctx, id)
	if err != nil {
		apiError(&resp.Diagnostics, "reading back the updated", obj, err)
		return
	}
	plan.applySecurityGroup(sg)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *securityGroupResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		providerNotConfigured(&resp.Diagnostics)
		return
	}
	var state securityGroupResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := strconv.Atoi(state.ID.ValueString())
	if err != nil {
		corruptStateID(&resp.Diagnostics, "security group", "hypercloud_security_group", state.ID.ValueString())
		return
	}
	obj := ref("security group", state.Name.ValueString(), state.ID.ValueString())
	if err := r.client.DeleteSecurityGroup(ctx, id); err != nil {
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

	// Confirm the group is actually gone (deletion fails if it is still
	// attached to VMs) so Terraform does not drop a live group from state.
	if err := r.client.WaitForSecurityGroupGone(waitCtx, id); err != nil {
		waitFailure{
			Obj:         obj,
			Goal:        "be deleted",
			Timeout:     deleteTimeout,
			TimeoutAttr: "delete",
			Err:         err,
		}.addTo(&resp.Diagnostics)
	}
}

func (r *securityGroupResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if _, err := strconv.Atoi(req.ID); err != nil {
		invalidImportID(&resp.Diagnostics, "security group", "hypercloud_security_group", req.ID)
		return
	}
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func (m *securityGroupResourceModel) applySecurityGroup(sg *client.SecurityGroup) {
	m.ID = types.StringValue(strconv.Itoa(sg.ID.Int()))
	m.Name = types.StringValue(sg.Name)
	m.UserName = types.StringValue(sg.UserName)
	m.GroupName = types.StringValue(sg.GroupName)
	m.TemplateJSON = templateJSON(sg.Template)
}

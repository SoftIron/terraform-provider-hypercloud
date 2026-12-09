package provider

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/float64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"github.com/softiron/terraform-provider-hypercloud/internal/client"
)

var (
	_ resource.Resource                = (*vmResource)(nil)
	_ resource.ResourceWithConfigure   = (*vmResource)(nil)
	_ resource.ResourceWithImportState = (*vmResource)(nil)
)

// permissionsPattern matches the three-digit octal access-bit form, e.g. "660".
var permissionsPattern = regexp.MustCompile(`^[0-7]{3}$`)

type vmResource struct {
	client *client.Client
}

// NewVMResource returns the hypercloud_vm managed resource.
func NewVMResource() resource.Resource { return &vmResource{} }

type vmResourceModel struct {
	ID                types.String  `tfsdk:"id"`
	Name              types.String  `tfsdk:"name"`
	TemplateID        types.Int64   `tfsdk:"template_id"`
	VCPU              types.Int64   `tfsdk:"vcpu"`
	CPU               types.Float64 `tfsdk:"cpu"`
	MemoryMB          types.Int64   `tfsdk:"memory_mb"`
	DiskSizeMB        types.Int64   `tfsdk:"disk_size_mb"`
	Hold              types.Bool    `tfsdk:"hold"`
	DiskCopy          types.Bool    `tfsdk:"disk_copy"`
	TerminateHard     types.Bool    `tfsdk:"terminate_hard"`
	DesiredPowerState types.String  `tfsdk:"desired_power_state"`
	Data              types.String  `tfsdk:"data"`
	Context           types.Map     `tfsdk:"context"`
	SecurityGroups    types.List    `tfsdk:"security_groups"`
	GroupID           types.Int64   `tfsdk:"group_id"`
	Permissions       types.String  `tfsdk:"permissions"`
	Network           []vmNICModel  `tfsdk:"network"`
	Disk              []vmDiskModel `tfsdk:"disk"`

	State       types.Int64  `tfsdk:"state"`
	StateName   types.String `tfsdk:"state_name"`
	IPAddresses types.List   `tfsdk:"ip_addresses"`
	NICs        types.List   `tfsdk:"nics"`
	GroupName   types.String `tfsdk:"group_name"`
	CreatedAt   types.String `tfsdk:"created_at"`

	Timeouts timeouts.Value `tfsdk:"timeouts"`
}

type vmNICModel struct {
	NetworkID      types.Int64  `tfsdk:"network_id"`
	SecurityGroups types.List   `tfsdk:"security_groups"`
	Model          types.String `tfsdk:"model"`
	IP             types.String `tfsdk:"ip"`
	VirtioQueues   types.String `tfsdk:"virtio_queues"`
}

type vmDiskModel struct {
	ImageID   types.Int64  `tfsdk:"image_id"`
	SizeMB    types.Int64  `tfsdk:"size_mb"`
	Target    types.String `tfsdk:"target"`
	DevPrefix types.String `tfsdk:"dev_prefix"`
}

// vmObservedNICModel is the per-interface view of a running VM's NICs exposed
// as the computed `nics` attribute.
type vmObservedNICModel struct {
	NICID     types.Int64  `tfsdk:"nic_id"`
	NetworkID types.Int64  `tfsdk:"network_id"`
	Network   types.String `tfsdk:"network"`
	IP        types.String `tfsdk:"ip"`
	IP6       types.String `tfsdk:"ip6"`
	IP6Global types.String `tfsdk:"ip6_global"`
	IP6ULA    types.String `tfsdk:"ip6_ula"`
	MAC       types.String `tfsdk:"mac"`
}

// vmObservedNICType mirrors vmObservedNICModel for list construction.
var vmObservedNICType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"nic_id":     types.Int64Type,
	"network_id": types.Int64Type,
	"network":    types.StringType,
	"ip":         types.StringType,
	"ip6":        types.StringType,
	"ip6_global": types.StringType,
	"ip6_ula":    types.StringType,
	"mac":        types.StringType,
}}

func (r *vmResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_vm"
}

func (r *vmResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a HyperCloud VM (instance) created from a template via the Manifold " +
			"instantiate API. Template-shaping inputs (vcpu, cpu, memory, disks, context, network, " +
			"security groups, raw data) are composed into a HyperCloud template override. Changing any " +
			"of them forces replacement; name, group_id, permissions and desired_power_state update " +
			"in place.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "Instance ID.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "VM name. Updatable in place.",
				Validators:  []validator.String{nonBlankName("VM")},
			},
			"template_id": schema.Int64Attribute{
				Required:      true,
				Description:   "ID of the template to instantiate from.",
				PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()},
				Validators:    []validator.Int64{int64validator.AtLeast(0)},
			},
			"vcpu": schema.Int64Attribute{
				Optional:      true,
				Description:   "Number of virtual CPUs (overrides the template VCPU).",
				PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()},
				Validators:    []validator.Int64{int64validator.AtLeast(1)},
			},
			"cpu": schema.Float64Attribute{
				Optional:      true,
				Description:   "Physical CPU share (overrides the template CPU).",
				PlanModifiers: []planmodifier.Float64{float64planmodifier.RequiresReplace()},
				Validators:    []validator.Float64{positiveCPUShare()},
			},
			"memory_mb": schema.Int64Attribute{
				Optional:      true,
				Description:   "Memory in MB (overrides the template MEMORY).",
				PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()},
				Validators:    []validator.Int64{int64validator.AtLeast(1)},
			},
			"disk_size_mb": schema.Int64Attribute{
				Optional: true,
				Description: "Override the size (MB) of the template's first disk. Best-effort; see provider docs. " +
					"Mutually exclusive with `disk` blocks, which describe the whole disk list explicitly.",
				PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()},
				Validators: []validator.Int64{
					int64validator.AtLeast(1),
					int64validator.ConflictsWith(path.MatchRoot("disk")),
				},
			},
			"hold": schema.BoolAttribute{
				Optional:      true,
				Computed:      true,
				Default:       booldefault.StaticBool(false),
				Description:   "Start the VM in the HOLD state instead of scheduling it for deployment.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.RequiresReplace()},
			},
			"disk_copy": schema.BoolAttribute{
				Optional:      true,
				Computed:      true,
				Default:       booldefault.StaticBool(false),
				Description:   "Copy the template's disk images instead of referencing them.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.RequiresReplace()},
			},
			"terminate_hard": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
				Description: "When destroying, use the \"terminate-hard\" action instead of a graceful \"terminate\".",
			},
			"desired_power_state": schema.StringAttribute{
				Optional: true,
				Description: "Desired power state, reconciled idempotently after create and on update. " +
					"One of \"running\", \"poweroff\", or \"suspended\". Leave unset to let the provider " +
					"ignore power state (the VM keeps whatever state the template/hold produced).",
				Validators: []validator.String{
					stringvalidator.OneOf(client.PowerRunning, client.PowerPoweroff, client.PowerSuspended),
				},
			},
			"data": schema.StringAttribute{
				Optional:      true,
				Description:   "Raw HyperCloud template override appended verbatim after generated blocks. For advanced use.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"context": schema.MapAttribute{
				Optional:      true,
				ElementType:   types.StringType,
				Description:   "Key/value pairs merged into the VM CONTEXT section.",
				PlanModifiers: []planmodifier.Map{mapplanmodifier.RequiresReplace()},
			},
			"security_groups": schema.ListAttribute{
				Optional:      true,
				ElementType:   types.Int64Type,
				Description:   "Security group IDs applied to NICs that do not declare their own.",
				PlanModifiers: []planmodifier.List{listplanmodifier.RequiresReplace()},
			},
			"group_id": schema.Int64Attribute{
				Optional: true,
				Description: "ID of the group that owns the VM. Applied after creation via the ownership " +
					"endpoint and updatable in place. Leave unset to keep the group the API account's " +
					"default assigns. Takes a numeric group ID; use the `hypercloud_group` data source " +
					"to resolve one from a group name.",
				Validators: []validator.Int64{int64validator.AtLeast(0)},
			},
			"permissions": schema.StringAttribute{
				Optional: true,
				Description: "Access bits as three octal digits (owner, group, other), each the sum of " +
					"USE=4, MANAGE=2, ADMIN=1 — for example \"660\". Applied after creation and updatable " +
					"in place. Leave unset to keep the cluster default.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(permissionsPattern,
						"must be exactly three octal digits (0-7), for example \"660\""),
				},
			},
			"state":        schema.Int64Attribute{Computed: true, Description: "Numeric VM STATE.", PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()}},
			"state_name":   schema.StringAttribute{Computed: true, Description: "Human-readable VM state.", PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"group_name":   schema.StringAttribute{Computed: true, Description: "Name of the owning group, as reported by the API."},
			"ip_addresses": schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "Best-effort flat list of every NIC address, in template order. Cannot distinguish which NIC an address belongs to; use `nics` for that."},
			"nics": schema.ListNestedAttribute{
				Computed: true,
				Description: "Observed network interfaces in template order, each keeping its addresses " +
					"associated with the interface. Prefer this over `ip_addresses` on multi-NIC VMs: " +
					"select an interface by its `network_id` rather than by position.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"nic_id":     schema.Int64Attribute{Computed: true, Description: "NIC index within the VM."},
						"network_id": schema.Int64Attribute{Computed: true, Description: "ID of the attached virtual network."},
						"network":    schema.StringAttribute{Computed: true, Description: "Name of the attached virtual network."},
						"ip":         schema.StringAttribute{Computed: true, Description: "IPv4 address, if any."},
						"ip6":        schema.StringAttribute{Computed: true, Description: "IPv6 address, if any."},
						"ip6_global": schema.StringAttribute{Computed: true, Description: "Global IPv6 address, if any."},
						"ip6_ula":    schema.StringAttribute{Computed: true, Description: "Unique-local IPv6 address, if any."},
						"mac":        schema.StringAttribute{Computed: true, Description: "MAC address, if reported."},
					},
				},
			},
			"created_at": schema.StringAttribute{Computed: true, Description: "VM start time as reported by the API.", PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
		},
		Blocks: map[string]schema.Block{
			"network": schema.ListNestedBlock{
				Description:   "Network interfaces to attach. Each becomes a NIC override.",
				PlanModifiers: []planmodifier.List{listplanmodifier.RequiresReplace()},
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"network_id": schema.Int64Attribute{
							Required:    true,
							Description: "Virtual network ID to attach.",
						},
						"security_groups": schema.ListAttribute{
							Optional:    true,
							ElementType: types.Int64Type,
							Description: "Security group IDs for this NIC.",
						},
						"model": schema.StringAttribute{
							Optional:    true,
							Description: "NIC device model, e.g. \"virtio\". Emitted as MODEL.",
						},
						"ip": schema.StringAttribute{
							Optional:    true,
							Description: "Request a specific address from the network's pool. Emitted as IP.",
						},
						"virtio_queues": schema.StringAttribute{
							Optional: true,
							Description: "Number of virtio queues, or \"auto\". Emitted as VIRTIO_QUEUES; only " +
								"meaningful when `model` is a virtio variant.",
						},
					},
				},
			},
			"disk": schema.ListNestedBlock{
				Description: "Disks to attach, replacing the template's disk list. Blocks are emitted in " +
					"declared order and the API matches them to the template positionally, so ordering is " +
					"significant. Mutually exclusive with `disk_size_mb`.",
				PlanModifiers: []planmodifier.List{listplanmodifier.RequiresReplace()},
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"image_id": schema.Int64Attribute{
							Optional:    true,
							Description: "ID of the image backing this disk. Omit for a volatile disk sized by `size_mb`.",
							Validators:  []validator.Int64{int64validator.AtLeast(0)},
						},
						"size_mb": schema.Int64Attribute{
							Optional:    true,
							Description: "Disk size in MB.",
							Validators:  []validator.Int64{int64validator.AtLeast(1)},
						},
						"target": schema.StringAttribute{
							Optional:    true,
							Description: "Guest device name, e.g. \"vdb\". Emitted as TARGET.",
						},
						"dev_prefix": schema.StringAttribute{
							Optional:    true,
							Description: "Device name prefix, e.g. \"sd\" or \"vd\". Emitted as DEV_PREFIX.",
						},
					},
				},
			},
			"timeouts": timeouts.Block(ctx, timeouts.Opts{Create: true, Update: true, Delete: true}),
		},
	}
}

func (r *vmResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFromProviderData(req.ProviderData, &resp.Diagnostics)
}

func (r *vmResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		providerNotConfigured(&resp.Diagnostics)
		return
	}

	var plan vmResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	inputs, diags := plan.toTemplateInputs(ctx)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	body := client.InstantiateTemplateRequest{
		Name:     plan.Name.ValueString(),
		Data:     buildInstantiateData(inputs),
		DiskCopy: plan.DiskCopy.ValueBool(),
		Hold:     plan.Hold.ValueBool(),
	}

	tflog.Debug(ctx, "instantiating VM from template", map[string]any{
		"template_id": plan.TemplateID.ValueInt64(),
		"name":        body.Name,
	})

	templateID := plan.TemplateID.ValueInt64()
	id, err := r.client.InstantiateTemplate(ctx, int(templateID), body)
	if err != nil {
		// A 404 here is about the template, not the VM: the VM does not exist
		// yet, so reporting "VM not found" would be actively misleading.
		if client.IsNotFound(err) {
			resp.Diagnostics.AddError(
				fmt.Sprintf("No template with ID %d exists", templateID),
				join(
					fmt.Sprintf("The VM %q is created by instantiating template %d, and HyperCloud "+
						"has no template with that ID visible to this account.",
						plan.Name.ValueString(), templateID),
					"Check template_id against the templates the account can see — the "+
						"hypercloud_templates data source lists them. Note that template_id takes "+
						"the template's numeric ID, not its name.",
				))
			return
		}
		apiError(&resp.Diagnostics, "creating", refByName("VM", plan.Name.ValueString()), err,
			fmt.Sprintf("from template %d", templateID))
		return
	}

	createTimeout, diags := plan.Timeouts.Create(ctx, 15*time.Minute)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	waitCtx, cancel := context.WithTimeout(ctx, createTimeout)
	defer cancel()

	inst, err := r.client.WaitForInstanceStable(waitCtx, id)
	if err != nil {
		// The VM may exist but failed to become ready. Persist the id so the
		// user can inspect/destroy it, then surface the error. Computed fields
		// must be known (or null) for Terraform to accept the result object.
		plan.ID = types.StringValue(strconv.Itoa(id))
		plan.setComputedNull()
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
		waitFailure{
			Obj:         ref("VM", plan.Name.ValueString(), strconv.Itoa(id)),
			Goal:        "become ready",
			LastState:   lastInstanceState(inst),
			Timeout:     createTimeout,
			TimeoutAttr: "create",
			StillExists: true,
			Err:         err,
		}.addTo(&resp.Diagnostics)
		return
	}

	// Ownership and permissions are applied after the VM exists; the
	// instantiate call cannot carry them.
	accessApplied, failedStep, err := r.applyAccess(ctx, id, plan.GroupID, plan.Permissions)
	if err != nil {
		resp.Diagnostics.Append(plan.applyInstance(ctx, inst)...)
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
		accessError(&resp.Diagnostics, ref("VM", plan.Name.ValueString(), strconv.Itoa(id)),
			failedStep, plan.GroupID, err)
		return
	}

	// Reconcile the requested power state, if any.
	if ps := plan.DesiredPowerState; !ps.IsNull() && ps.ValueString() != "" {
		reconciled, perr := r.reconcilePowerState(waitCtx, id, ps.ValueString())
		if reconciled != nil {
			inst = reconciled
		}
		if perr != nil {
			resp.Diagnostics.Append(plan.applyInstance(ctx, inst)...)
			resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
			powerStateError(&resp.Diagnostics, ref("VM", plan.Name.ValueString(), strconv.Itoa(id)),
				ps.ValueString(), inst, createTimeout, "create", perr)
			return
		}
	}

	// The instance read above predates the ownership/permissions writes, so
	// re-read to record the values the API actually settled on.
	if accessApplied {
		fresh, err := r.client.GetInstance(ctx, id)
		if err != nil {
			resp.Diagnostics.Append(plan.applyInstance(ctx, inst)...)
			resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
			apiError(&resp.Diagnostics, "reading back the group and permissions of",
				ref("VM", plan.Name.ValueString(), strconv.Itoa(id)), err)
			return
		}
		inst = fresh
	}

	resp.Diagnostics.Append(plan.applyInstance(ctx, inst)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *vmResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		providerNotConfigured(&resp.Diagnostics)
		return
	}

	var state vmResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id, err := strconv.Atoi(state.ID.ValueString())
	if err != nil {
		corruptStateID(&resp.Diagnostics, "VM", "hypercloud_vm", state.ID.ValueString())
		return
	}

	inst, err := r.client.GetInstance(ctx, id)
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		apiError(&resp.Diagnostics, "reading",
			ref("VM", state.Name.ValueString(), state.ID.ValueString()), err)
		return
	}

	// A terminated VM still readable as DONE is, for Terraform purposes, gone.
	if inst.State.Code() == client.StateDone {
		resp.State.RemoveResource(ctx)
		return
	}

	resp.Diagnostics.Append(state.applyInstance(ctx, inst)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *vmResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		providerNotConfigured(&resp.Diagnostics)
		return
	}

	var plan, state vmResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id, err := strconv.Atoi(state.ID.ValueString())
	if err != nil {
		corruptStateID(&resp.Diagnostics, "VM", "hypercloud_vm", state.ID.ValueString())
		return
	}
	obj := ref("VM", state.Name.ValueString(), state.ID.ValueString())

	// Only name, group_id, permissions and desired_power_state are updatable in
	// place; all other changes force replacement (via RequiresReplace plan
	// modifiers).
	if plan.Name.ValueString() != state.Name.ValueString() {
		if err := r.client.SetInstanceName(ctx, id, plan.Name.ValueString()); err != nil {
			apiError(&resp.Diagnostics, "renaming", obj, err,
				fmt.Sprintf("to %q", plan.Name.ValueString()))
			return
		}
	}

	// Only push the access bits that actually changed, so an unrelated update
	// does not re-assert ownership the operator may have moved deliberately.
	group, perms := plan.GroupID, plan.Permissions
	if group.Equal(state.GroupID) {
		group = types.Int64Null()
	}
	if perms.Equal(state.Permissions) {
		perms = types.StringNull()
	}
	if _, failedStep, err := r.applyAccess(ctx, id, group, perms); err != nil {
		accessError(&resp.Diagnostics, obj, failedStep, group, err)
		return
	}

	if ps := plan.DesiredPowerState; !ps.IsNull() && ps.ValueString() != "" {
		updateTimeout, diags := plan.Timeouts.Update(ctx, 15*time.Minute)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		waitCtx, cancel := context.WithTimeout(ctx, updateTimeout)
		defer cancel()
		last, err := r.reconcilePowerState(waitCtx, id, ps.ValueString())
		if err != nil {
			powerStateError(&resp.Diagnostics, obj, ps.ValueString(), last,
				updateTimeout, "update", err)
			return
		}
	}

	inst, err := r.client.GetInstance(ctx, id)
	if err != nil {
		apiError(&resp.Diagnostics, "reading back the updated", obj, err)
		return
	}
	resp.Diagnostics.Append(plan.applyInstance(ctx, inst)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *vmResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		providerNotConfigured(&resp.Diagnostics)
		return
	}

	var state vmResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id, err := strconv.Atoi(state.ID.ValueString())
	if err != nil {
		corruptStateID(&resp.Diagnostics, "VM", "hypercloud_vm", state.ID.ValueString())
		return
	}
	obj := ref("VM", state.Name.ValueString(), state.ID.ValueString())

	action := "terminate"
	if state.TerminateHard.ValueBool() {
		action = "terminate-hard"
	}

	if err := r.client.InstanceAction(ctx, id, action); err != nil {
		// Already gone is the outcome the destroy wanted.
		if client.IsNotFound(err) {
			return
		}
		deleteBlocked(&resp.Diagnostics, obj, err)
		return
	}

	deleteTimeout, diags := state.Timeouts.Delete(ctx, 15*time.Minute)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	waitCtx, cancel := context.WithTimeout(ctx, deleteTimeout)
	defer cancel()

	if err := r.client.WaitForInstanceGone(waitCtx, id); err != nil {
		waitFailure{
			Obj:         obj,
			Goal:        "terminate",
			Timeout:     deleteTimeout,
			TimeoutAttr: "delete",
			Err:         err,
		}.addTo(&resp.Diagnostics)
		return
	}
}

func (r *vmResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if _, err := strconv.Atoi(req.ID); err != nil {
		invalidImportID(&resp.Diagnostics, "VM", "hypercloud_vm", req.ID)
		return
	}
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// applyAccess pushes the configured group and permissions to an existing VM.
// Null arguments are skipped, so callers can pass only what changed. It reports
// whether it issued any call, which tells the caller its cached instance is
// stale.
func (r *vmResource) applyAccess(ctx context.Context, id int, groupID types.Int64, permissions types.String) (applied bool, failed accessStep, err error) {
	if !groupID.IsNull() && !groupID.IsUnknown() {
		if err := r.client.SetInstanceGroup(ctx, id, int(groupID.ValueInt64())); err != nil {
			return applied, accessStep{
				kind:      accessGroup,
				action:    "moving",
				qualifier: fmt.Sprintf("into group %d", groupID.ValueInt64()),
			}, err
		}
		applied = true
	}

	if !permissions.IsNull() && !permissions.IsUnknown() {
		step := accessStep{
			kind:      accessPermissions,
			action:    "setting the permissions of",
			qualifier: fmt.Sprintf("to %q", permissions.ValueString()),
		}
		p, err := client.ParsePerms(permissions.ValueString())
		if err != nil {
			return applied, step, err
		}
		if err := r.client.SetInstancePermissions(ctx, id, p); err != nil {
			return applied, step, err
		}
		applied = true
	}

	return applied, accessStep{}, nil
}

// accessStep names which post-creation access call failed, and how to phrase it.
// The kind is what lets accessError special-case a group ID that does not
// exist — the one access failure the user can act on directly.
type accessStep struct {
	kind      accessKind
	action    string
	qualifier string
}

type accessKind int

const (
	accessNone accessKind = iota
	accessGroup
	accessPermissions
)

// reconcilePowerState drives a VM toward the desired managed power state via the
// minimal sequence of actions, polling to each intermediate target. It returns
// the last observed instance (which may be non-nil even on error, best-effort).
func (r *vmResource) reconcilePowerState(ctx context.Context, id int, desired string) (*client.Instance, error) {
	inst, err := r.client.GetInstance(ctx, id)
	if err != nil {
		return nil, err
	}
	steps, err := client.PowerPlan(inst.State.Code(), desired)
	if err != nil {
		return inst, err
	}
	for _, step := range steps {
		if err := r.client.InstanceAction(ctx, id, step.Action); err != nil {
			return inst, fmt.Errorf("applying power action %q: %w", step.Action, err)
		}
		inst, err = r.client.WaitForInstanceState(ctx, id, step.Target)
		if err != nil {
			return inst, err
		}
	}
	return inst, nil
}

// setComputedNull marks the API-derived computed fields as null. It is used on
// partial-failure paths so Terraform receives a valid (all-known) result object.
func (m *vmResourceModel) setComputedNull() {
	m.State = types.Int64Null()
	m.StateName = types.StringNull()
	m.CreatedAt = types.StringNull()
	m.GroupName = types.StringNull()
	m.IPAddresses = types.ListNull(types.StringType)
	m.NICs = types.ListNull(vmObservedNICType)
}

// applyInstance refreshes the computed/observable fields of the model from an
// API instance. Write-mostly input fields (vcpu, memory, context, …) are left
// untouched to avoid perpetual diffs.
func (m *vmResourceModel) applyInstance(ctx context.Context, inst *client.Instance) diag.Diagnostics {
	var diags diag.Diagnostics
	m.ID = types.StringValue(strconv.Itoa(inst.ID.Int()))
	m.Name = types.StringValue(inst.Name)

	// Import support: an imported VM has no template_id (Required +
	// RequiresReplace) or hold/disk_copy defaults in state, which would make
	// the first plan after import propose replacing the imported VM. Recover
	// template_id from the instance's TEMPLATE_ID template key and backfill
	// the boolean defaults. Values already present in state are never touched.
	if m.TemplateID.IsNull() || m.TemplateID.IsUnknown() {
		if tid, ok := templateInt(inst.Template, "TEMPLATE_ID"); ok {
			m.TemplateID = types.Int64Value(tid)
		}
	}
	if m.Hold.IsNull() {
		m.Hold = types.BoolValue(false)
	}
	if m.DiskCopy.IsNull() {
		m.DiskCopy = types.BoolValue(false)
	}
	if m.TerminateHard.IsNull() {
		m.TerminateHard = types.BoolValue(false)
	}
	m.State = types.Int64Value(int64(inst.State.Code()))
	m.StateName = types.StringValue(inst.State.Name())
	m.CreatedAt = types.StringValue(inst.StartTime.String())

	// If the user manages power state, refresh it from the observed state so
	// external drift is detected. Skip transitional states (keep prior value).
	if !m.DesiredPowerState.IsNull() {
		if ps, ok := client.ObservedPowerState(inst.State.Code()); ok {
			m.DesiredPowerState = types.StringValue(ps)
		}
	}

	m.GroupName = types.StringValue(inst.GroupName)

	// group_id and permissions are only refreshed when the user manages them,
	// so an unmanaged VM does not gain values that would then show as a diff.
	// Refreshing a managed one is what surfaces out-of-band drift.
	if !m.GroupID.IsNull() {
		m.GroupID = types.Int64Value(int64(inst.GroupID.Int()))
	}
	if !m.Permissions.IsNull() && inst.Permissions != nil {
		m.Permissions = types.StringValue(inst.Permissions.String())
	}

	ips := inst.IPAddresses()
	ipList, d := types.ListValueFrom(ctx, types.StringType, ips)
	diags = append(diags, d...)
	m.IPAddresses = ipList

	observed := inst.NICs()
	nics := make([]vmObservedNICModel, 0, len(observed))
	for _, n := range observed {
		nics = append(nics, vmObservedNICModel{
			NICID:     parsedInt64OrNull(n.NICID),
			NetworkID: parsedInt64OrNull(n.NetworkID),
			Network:   stringOrNull(n.Network),
			IP:        stringOrNull(n.IP),
			IP6:       stringOrNull(n.IP6),
			IP6Global: stringOrNull(n.IP6Global),
			IP6ULA:    stringOrNull(n.IP6ULA),
			MAC:       stringOrNull(n.MAC),
		})
	}
	nicList, d := types.ListValueFrom(ctx, vmObservedNICType, nics)
	diags = append(diags, d...)
	m.NICs = nicList

	return diags
}

// stringOrNull maps an absent (empty) template value to a null attribute rather
// than an empty string, so "not reported" is distinguishable in configs.
func stringOrNull(s string) types.String {
	if s == "" {
		return types.StringNull()
	}
	return types.StringValue(s)
}

// parsedInt64OrNull parses a template value the API renders as a string into an
// int64 attribute, yielding null when absent or non-numeric.
func parsedInt64OrNull(s string) types.Int64 {
	if s == "" {
		return types.Int64Null()
	}
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil {
		return types.Int64Null()
	}
	return types.Int64Value(n)
}

// toTemplateInputs converts the Terraform model into the structured override
// inputs used by buildInstantiateData.
func (m *vmResourceModel) toTemplateInputs(ctx context.Context) (vmTemplateInputs, diag.Diagnostics) {
	var diags diag.Diagnostics
	in := vmTemplateInputs{}

	if !m.CPU.IsNull() && !m.CPU.IsUnknown() {
		v := m.CPU.ValueFloat64()
		in.CPU = &v
	}
	if !m.VCPU.IsNull() && !m.VCPU.IsUnknown() {
		v := m.VCPU.ValueInt64()
		in.VCPU = &v
	}
	if !m.MemoryMB.IsNull() && !m.MemoryMB.IsUnknown() {
		v := m.MemoryMB.ValueInt64()
		in.MemoryMB = &v
	}
	if !m.DiskSizeMB.IsNull() && !m.DiskSizeMB.IsUnknown() {
		v := m.DiskSizeMB.ValueInt64()
		in.DiskSizeMB = &v
	}
	if !m.Data.IsNull() && !m.Data.IsUnknown() {
		in.RawData = m.Data.ValueString()
	}

	if !m.Context.IsNull() && !m.Context.IsUnknown() {
		ctxMap := map[string]string{}
		diags = append(diags, m.Context.ElementsAs(ctx, &ctxMap, false)...)
		in.Context = ctxMap
	}

	if !m.SecurityGroups.IsNull() && !m.SecurityGroups.IsUnknown() {
		var sgs []int64
		diags = append(diags, m.SecurityGroups.ElementsAs(ctx, &sgs, false)...)
		in.SecurityGroups = sgs
	}

	for _, nic := range m.Network {
		var ni vmNICInput
		if !nic.NetworkID.IsNull() && !nic.NetworkID.IsUnknown() {
			v := nic.NetworkID.ValueInt64()
			ni.NetworkID = &v
		}
		if !nic.SecurityGroups.IsNull() && !nic.SecurityGroups.IsUnknown() {
			var sgs []int64
			diags = append(diags, nic.SecurityGroups.ElementsAs(ctx, &sgs, false)...)
			ni.SecurityGroups = sgs
		}
		ni.Model = stringPtr(nic.Model)
		ni.IP = stringPtr(nic.IP)
		ni.VirtioQueues = stringPtr(nic.VirtioQueues)
		in.NICs = append(in.NICs, ni)
	}

	for _, d := range m.Disk {
		in.Disks = append(in.Disks, vmDiskInput{
			ImageID:   int64Ptr(d.ImageID),
			SizeMB:    int64Ptr(d.SizeMB),
			Target:    stringPtr(d.Target),
			DevPrefix: stringPtr(d.DevPrefix),
		})
	}

	return in, diags
}

// stringPtr returns a pointer to the value of a configured string attribute, or
// nil when it is absent, so the template builder can omit the key entirely.
func stringPtr(v types.String) *string {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	s := v.ValueString()
	return &s
}

// int64Ptr is the int64 counterpart of stringPtr.
func int64Ptr(v types.Int64) *int64 {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	n := v.ValueInt64()
	return &n
}

// lastInstanceState reports a VM's observed state for a diagnostic, or the
// empty string when the provider never managed to read the VM at all.
func lastInstanceState(inst *client.Instance) string {
	if inst == nil {
		return ""
	}
	return inst.State.Name()
}

// accessError explains a failure to apply a VM's group or permissions.
//
// These calls run after the VM already exists, so the VM itself is fine and the
// user needs to know that: the apply failed, but a VM was created. The group
// case gets special handling because group_id is a raw numeric ID the user
// typed, and a 404 on it means that ID, not the VM.
func accessError(diags *diag.Diagnostics, obj objectRef, step accessStep, groupID types.Int64, err error) {
	settingGroup := step.kind == accessGroup && !groupID.IsNull() && !groupID.IsUnknown()

	if settingGroup && client.IsNotFound(err) {
		diags.AddError(
			fmt.Sprintf("No group with ID %d exists", groupID.ValueInt64()),
			join(
				fmt.Sprintf("%s was created, but it could not be moved into group %d because "+
					"HyperCloud has no group with that ID visible to this account.",
					obj.capitalised(), groupID.ValueInt64()),
				"group_id takes a numeric HyperCloud group ID, not a group name. Use the "+
					"hypercloud_group data source to resolve a name into an ID:\n\n"+
					"  data \"hypercloud_group\" \"team\" {\n    name = \"SoftIron Systems\"\n  }\n\n"+
					"  resource \"hypercloud_vm\" \"example\" {\n    group_id = data.hypercloud_group.team.id\n  }",
			))
		return
	}

	summary, detail := apiErrorText(step.action, obj, err, step.qualifier)
	diags.AddError(summary, join(
		fmt.Sprintf("%s exists and is running; only the requested access change failed.", obj.capitalised()),
		detail,
	))
}

// powerStateError explains a failure to reach the configured
// desired_power_state. The case worth separating is a VM that is in a state the
// requested transition simply cannot start from, which is a fact about the VM
// rather than a failed request.
func powerStateError(diags *diag.Diagnostics, obj objectRef, desired string, last *client.Instance,
	timeout time.Duration, timeoutAttr string, err error) {

	var transition *client.PowerTransitionError
	if errors.As(err, &transition) {
		diags.AddError(
			fmt.Sprintf("Cannot bring %s to %q from its current state", obj.short(), desired),
			join(
				fmt.Sprintf("%s is in state %s, and HyperCloud has no transition from %s to %q.",
					obj.capitalised(), transition.CurrentName(), transition.CurrentName(), desired),
				"This usually means the VM is mid-operation (still deploying, cloning, or shutting "+
					"down) or has failed. Wait for it to settle into a stable state and re-run the "+
					"apply. If it is stuck in a failure state, the VM needs attention in HyperCloud "+
					"before Terraform can manage its power state.",
			))
		return
	}

	waitFailure{
		Obj:         obj,
		Goal:        fmt.Sprintf("reach %q", desired),
		LastState:   lastInstanceState(last),
		Timeout:     timeout,
		TimeoutAttr: timeoutAttr,
		StillExists: true,
		Err:         err,
	}.addTo(diags)
}

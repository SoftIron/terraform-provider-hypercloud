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
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/softiron/terraform-provider-hypercloud/internal/client"
)

var (
	_ resource.Resource                = (*imageResource)(nil)
	_ resource.ResourceWithConfigure   = (*imageResource)(nil)
	_ resource.ResourceWithImportState = (*imageResource)(nil)
)

type imageResource struct {
	client *client.Client
}

// NewImageResource returns the hypercloud_image managed resource.
func NewImageResource() resource.Resource { return &imageResource{} }

type imageResourceModel struct {
	ID              types.String `tfsdk:"id"`
	Name            types.String `tfsdk:"name"`
	DatastoreID     types.Int64  `tfsdk:"datastore_id"`
	Type            types.String `tfsdk:"type"`
	Template        types.String `tfsdk:"template"`
	EnforceCapacity types.Bool   `tfsdk:"enforce_capacity"`
	State           types.String `tfsdk:"state"`
	SizeMB          types.Int64  `tfsdk:"size_mb"`
	Persistent      types.Bool   `tfsdk:"persistent"`
	TemplateJSON    types.String `tfsdk:"template_json"`

	Timeouts timeouts.Value `tfsdk:"timeouts"`
}

func (r *imageResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_image"
}

func (r *imageResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a HyperCloud image. Image attributes (PATH, SOURCE, SIZE, FORMAT, …) are " +
			"supplied through the free-form `template` body. `name`, `type` and `template` are updated in " +
			"place; `datastore_id` forces replacement.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "Image ID.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "Image name. Updated in place.",

				Validators: []validator.String{nonBlankName("image")},
			},
			"datastore_id": schema.Int64Attribute{
				Required:      true,
				Description:   "Datastore to create the image in. Forces replacement when changed.",
				PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()},
			},
			"type": schema.StringAttribute{
				Optional:    true,
				Description: "Image type (e.g. OS, CDROM, DATABLOCK). Updated in place via the change-type endpoint.",
			},
			"template": schema.StringAttribute{
				Optional: true,
				Description: "Free-form image template body (without NAME), e.g. " +
					"`PATH = \"http://.../image.qcow2\"` or `SIZE = \"10240\"\\nFORMAT = \"qcow2\"`.",
			},
			"enforce_capacity": schema.BoolAttribute{
				Optional:      true,
				Computed:      true,
				Default:       booldefault.StaticBool(false),
				Description:   "Enforce datastore capacity checks at creation. Create-only; forces replacement.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.RequiresReplace()},
			},
			"state":         schema.StringAttribute{Computed: true, Description: "Image state."},
			"size_mb":       schema.Int64Attribute{Computed: true, Description: "Image size in MB."},
			"persistent":    schema.BoolAttribute{Computed: true, Description: "Whether the image is persistent."},
			"template_json": schema.StringAttribute{Computed: true, Description: "Observed template body as JSON."},
		},
		Blocks: map[string]schema.Block{
			"timeouts": timeouts.Block(ctx, timeouts.Opts{Create: true, Delete: true}),
		},
	}
}

func (r *imageResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFromProviderData(req.ProviderData, &resp.Diagnostics)
}

func (r *imageResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		providerNotConfigured(&resp.Diagnostics)
		return
	}
	var plan imageResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	body := composeNamedTemplate(plan.Name.ValueString(), r.bodyWithType(plan))
	id, err := r.client.CreateImage(ctx, client.CreateImageRequest{
		Datastore:       int(plan.DatastoreID.ValueInt64()),
		EnforceCapacity: plan.EnforceCapacity.ValueBool(),
		Template:        body,
	})
	if err != nil {
		apiError(&resp.Diagnostics, "creating", refByName("image", plan.Name.ValueString()), err)
		return
	}

	createTimeout, diags := plan.Timeouts.Create(ctx, 20*time.Minute)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	waitCtx, cancel := context.WithTimeout(ctx, createTimeout)
	defer cancel()

	// Image creation is asynchronous (e.g. downloading from PATH). Wait until
	// the image is usable so dependent resources in the same apply succeed.
	img, err := r.client.WaitForImageReady(waitCtx, id)
	if err != nil {
		// The image exists but is not ready (still locked, or ERROR). Persist
		// the id so the user can inspect or destroy it, then surface the error.
		plan.ID = types.StringValue(strconv.Itoa(id))
		if img != nil {
			plan.applyImage(img)
		} else {
			plan.State = types.StringNull()
			plan.SizeMB = types.Int64Null()
			plan.Persistent = types.BoolNull()
			plan.TemplateJSON = types.StringNull()
		}
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
		waitFailure{
			Obj:         ref("image", plan.Name.ValueString(), strconv.Itoa(id)),
			Goal:        "become ready",
			LastState:   lastImageState(img),
			Timeout:     createTimeout,
			TimeoutAttr: "create",
			StillExists: true,
			Err:         err,
		}.addTo(&resp.Diagnostics)
		return
	}
	plan.applyImage(img)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *imageResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		providerNotConfigured(&resp.Diagnostics)
		return
	}
	var state imageResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := strconv.Atoi(state.ID.ValueString())
	if err != nil {
		corruptStateID(&resp.Diagnostics, "image", "hypercloud_image", state.ID.ValueString())
		return
	}
	img, err := r.client.GetImage(ctx, id)
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		apiError(&resp.Diagnostics, "reading",
			ref("image", state.Name.ValueString(), state.ID.ValueString()), err)
		return
	}
	state.applyImage(img)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *imageResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		providerNotConfigured(&resp.Diagnostics)
		return
	}
	var plan, state imageResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := strconv.Atoi(state.ID.ValueString())
	if err != nil {
		corruptStateID(&resp.Diagnostics, "image", "hypercloud_image", state.ID.ValueString())
		return
	}
	obj := ref("image", state.Name.ValueString(), state.ID.ValueString())

	if plan.Name.ValueString() != state.Name.ValueString() {
		if err := r.client.SetImageName(ctx, id, plan.Name.ValueString()); err != nil {
			apiError(&resp.Diagnostics, "renaming", obj, err,
				fmt.Sprintf("to %q", plan.Name.ValueString()))
			return
		}
	}
	if plan.Type.ValueString() != state.Type.ValueString() && plan.Type.ValueString() != "" {
		if err := r.client.ChangeImageType(ctx, id, plan.Type.ValueString()); err != nil {
			apiError(&resp.Diagnostics, "changing the type of", obj, err,
				fmt.Sprintf("to %q", plan.Type.ValueString()))
			return
		}
	}
	if plan.Template.ValueString() != state.Template.ValueString() {
		if err := r.client.UpdateImage(ctx, id, client.UpdateImageRequest{
			Merge:    false,
			Template: composeNamedTemplate(plan.Name.ValueString(), plan.Template.ValueString()),
		}); err != nil {
			apiError(&resp.Diagnostics, "updating the template of", obj, err)
			return
		}
	}

	img, err := r.client.GetImage(ctx, id)
	if err != nil {
		apiError(&resp.Diagnostics, "reading back the updated", obj, err)
		return
	}
	plan.applyImage(img)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *imageResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		providerNotConfigured(&resp.Diagnostics)
		return
	}
	var state imageResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := strconv.Atoi(state.ID.ValueString())
	if err != nil {
		corruptStateID(&resp.Diagnostics, "image", "hypercloud_image", state.ID.ValueString())
		return
	}
	obj := ref("image", state.Name.ValueString(), state.ID.ValueString())
	if err := r.client.DeleteImage(ctx, id); err != nil {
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

	// Image deletion is asynchronous; confirm the image is actually gone so
	// Terraform does not drop a still-existing (e.g. in-use) image from state.
	if err := r.client.WaitForImageGone(waitCtx, id); err != nil {
		waitFailure{
			Obj:         obj,
			Goal:        "be deleted",
			Timeout:     deleteTimeout,
			TimeoutAttr: "delete",
			Err:         err,
		}.addTo(&resp.Diagnostics)
	}
}

func (r *imageResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if _, err := strconv.Atoi(req.ID); err != nil {
		invalidImportID(&resp.Diagnostics, "image", "hypercloud_image", req.ID)
		return
	}
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// bodyWithType prepends a TYPE assignment to the template body when the type
// attribute is set, so the image is created with the right type in one call.
func (r *imageResource) bodyWithType(plan imageResourceModel) string {
	body := plan.Template.ValueString()
	if t := plan.Type.ValueString(); t != "" {
		body = "TYPE = \"" + t + "\"\n" + body
	}
	return body
}

func (m *imageResourceModel) applyImage(img *client.Image) {
	m.ID = types.StringValue(strconv.Itoa(img.ID.Int()))
	m.Name = types.StringValue(img.Name)
	m.State = types.StringValue(img.State.String())
	m.SizeMB = types.Int64Value(int64(img.Size))
	m.Persistent = types.BoolValue(img.Persistent != 0)
	m.TemplateJSON = templateJSON(img.Template)
}

// lastImageState reports an image's observed state for a diagnostic, or the
// empty string when the provider never managed to read the image at all.
func lastImageState(img *client.Image) string {
	if img == nil {
		return ""
	}
	return client.NormalizeImageState(img.State.String())
}

package provider

import (
	"context"
	"fmt"
	"sort"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/softiron/terraform-provider-hypercloud/internal/client"
)

var (
	_ datasource.DataSource              = (*groupDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*groupDataSource)(nil)
)

type groupDataSource struct {
	client *client.Client
}

// NewGroupDataSource returns the hypercloud_group data source.
func NewGroupDataSource() datasource.DataSource { return &groupDataSource{} }

type groupModel struct {
	ID           types.Int64   `tfsdk:"id"`
	Name         types.String  `tfsdk:"name"`
	UserIDs      []types.Int64 `tfsdk:"user_ids"`
	AdminIDs     []types.Int64 `tfsdk:"admin_ids"`
	TemplateJSON types.String  `tfsdk:"template_json"`
}

func (d *groupDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_group"
}

func (d *groupDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Resolves exactly one HyperCloud group, by name or by ID. This is the way to turn a " +
			"group name into the numeric ID that hypercloud_vm.group_id requires. Unlike the collection " +
			"data sources, a lookup that matches zero or more than one group is an error, not an empty " +
			"result — a mistyped group name fails the plan instead of silently leaving the VM ungrouped.",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Description: "Group ID. Set this to look up by ID, or leave it unset and set `name`.",
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Exact group name. Set this to look up by name, or leave it unset and set `id`.",
			},
			"user_ids": schema.ListAttribute{
				Computed:    true,
				ElementType: types.Int64Type,
				Description: "IDs of users in the group.",
			},
			"admin_ids": schema.ListAttribute{
				Computed:    true,
				ElementType: types.Int64Type,
				Description: "IDs of the group's administrators.",
			},
			"template_json": schema.StringAttribute{Computed: true, Description: "Raw group template body as JSON."},
		},
	}
}

func (d *groupDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clientFromProviderData(req.ProviderData, &resp.Diagnostics)
}

func (d *groupDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		providerNotConfigured(&resp.Diagnostics)
		return
	}

	var cfg groupModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	hasID := !cfg.ID.IsNull() && !cfg.ID.IsUnknown()
	hasName := !cfg.Name.IsNull() && !cfg.Name.IsUnknown()

	switch {
	case hasID && hasName:
		resp.Diagnostics.AddError(
			"Group lookup sets both \"id\" and \"name\"",
			join(
				"The hypercloud_group data source resolves exactly one group, from either its ID or "+
					"its name — supplying both leaves it ambiguous which one should win if they "+
					"disagree.",
				"Remove whichever of \"id\" or \"name\" is not the one you want to look up by.",
			))
		return
	case !hasID && !hasName:
		resp.Diagnostics.AddError(
			"Group lookup sets neither \"id\" nor \"name\"",
			join(
				"The hypercloud_group data source needs to know which group to resolve.",
				"Set \"name\" to the exact group name, or \"id\" to its numeric HyperCloud group ID.",
			))
		return
	}

	var group *client.Group
	if hasID {
		id := cfg.ID.ValueInt64()
		g, err := d.client.GetGroup(ctx, int(id))
		if err != nil {
			if client.IsNotFound(err) {
				resp.Diagnostics.AddError(
					fmt.Sprintf("No group with ID %d exists", id),
					join(
						fmt.Sprintf("HyperCloud has no group with ID %d visible to this account.", id),
						"The ID is well-formed, so either the group has been deleted or the "+
							"authenticating account cannot see it. Look the group up by \"name\" "+
							"instead to see which groups are visible.",
					))
				return
			}
			apiError(&resp.Diagnostics, "reading", refByID("group", strconv.FormatInt(id, 10)), err)
			return
		}
		group = g
	} else {
		g, ok := d.lookupByName(ctx, cfg.Name.ValueString(), &resp.Diagnostics)
		if !ok {
			return
		}
		group = g
	}

	cfg.ID = types.Int64Value(int64(group.ID.Int()))
	cfg.Name = types.StringValue(group.Name)
	cfg.UserIDs = intSliceToValues(group.Users.Ints())
	cfg.AdminIDs = intSliceToValues(group.Admins.Ints())
	cfg.TemplateJSON = templateJSON(group.Template)

	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}

// lookupByName resolves an exact group name. The /group endpoint has no
// server-side filter, so the match is client-side over the full list.
func (d *groupDataSource) lookupByName(ctx context.Context, name string, diags *diag.Diagnostics) (*client.Group, bool) {
	groups, err := d.client.ListGroups(ctx)
	if err != nil {
		apiError(diags, "looking up", refByName("group", name), err)
		return nil, false
	}

	var matches []client.Group
	names := make([]string, 0, len(groups))
	for _, g := range groups {
		names = append(names, g.Name)
		if g.Name == name {
			matches = append(matches, g)
		}
	}

	switch len(matches) {
	case 1:
		return &matches[0], true
	case 0:
		diags.AddError(
			fmt.Sprintf("No group named %q", name),
			notFoundByName("group", "groups", name, names),
		)
	default:
		ids := make([]string, 0, len(matches))
		for _, m := range matches {
			ids = append(ids, strconv.Itoa(m.ID.Int()))
		}
		sort.Strings(ids)
		diags.AddError(
			fmt.Sprintf("Multiple groups named %q", name),
			duplicateNameDetail("group", "groups", name, ids),
		)
	}
	return nil, false
}

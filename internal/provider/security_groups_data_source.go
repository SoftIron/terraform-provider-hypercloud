package provider

import (
	"context"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/softiron/terraform-provider-hypercloud/internal/client"
)

var (
	_ datasource.DataSource              = (*securityGroupsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*securityGroupsDataSource)(nil)
)

type securityGroupsDataSource struct {
	client *client.Client
}

// NewSecurityGroupsDataSource returns the hypercloud_security_groups data source.
func NewSecurityGroupsDataSource() datasource.DataSource { return &securityGroupsDataSource{} }

type securityGroupsModel struct {
	Name           types.String         `tfsdk:"name"`
	NameRegex      types.String         `tfsdk:"name_regex"`
	SecurityGroups []securityGroupModel `tfsdk:"security_groups"`
}

type securityGroupModel struct {
	ID           types.Int64  `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	UserName     types.String `tfsdk:"user_name"`
	GroupName    types.String `tfsdk:"group_name"`
	TemplateJSON types.String `tfsdk:"template_json"`
}

func (d *securityGroupsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_security_groups"
}

func (d *securityGroupsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists HyperCloud security groups, with optional filtering. " +
			"Security-group rules live in the free-form template body, exposed here as template_json.",
		Attributes: map[string]schema.Attribute{
			"name":       schema.StringAttribute{Optional: true, Description: "Client-side exact-match filter on security group name."},
			"name_regex": schema.StringAttribute{Optional: true, Description: "Client-side RE2 regex filter on security group name."},
			"security_groups": schema.ListNestedAttribute{
				Computed:    true,
				Description: "Matching security groups.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":            schema.Int64Attribute{Computed: true, Description: "Security group ID."},
						"name":          schema.StringAttribute{Computed: true, Description: "Security group name."},
						"user_name":     schema.StringAttribute{Computed: true, Description: "Owner user name."},
						"group_name":    schema.StringAttribute{Computed: true, Description: "Owner group name."},
						"template_json": schema.StringAttribute{Computed: true, Description: "Raw security group body (including rules) as JSON."},
					},
				},
			},
		},
	}
}

func (d *securityGroupsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clientFromProviderData(req.ProviderData, &resp.Diagnostics)
}

func (d *securityGroupsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		providerNotConfigured(&resp.Diagnostics)
		return
	}

	var cfg securityGroupsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	filter, ok := compileNameFilter(cfg.Name, cfg.NameRegex, &resp.Diagnostics)
	if !ok {
		return
	}

	groups, err := d.client.ListSecurityGroups(ctx)
	if err != nil {
		apiError(&resp.Diagnostics, "listing", objectRef{Kind: "security groups"}, err)
		return
	}

	cfg.SecurityGroups = make([]securityGroupModel, 0, len(groups))
	for _, g := range groups {
		if !filter.matches(g.Name) {
			continue
		}
		cfg.SecurityGroups = append(cfg.SecurityGroups, securityGroupModel{
			ID:           types.Int64Value(int64(g.ID)),
			Name:         types.StringValue(g.Name),
			UserName:     types.StringValue(g.UserName),
			GroupName:    types.StringValue(g.GroupName),
			TemplateJSON: templateJSON(g.Template),
		})
	}

	// Sort by ID so result ordering is stable across refreshes regardless
	// of API ordering.
	sort.Slice(cfg.SecurityGroups, func(i, j int) bool {
		return cfg.SecurityGroups[i].ID.ValueInt64() < cfg.SecurityGroups[j].ID.ValueInt64()
	})

	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}

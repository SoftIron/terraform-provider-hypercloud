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
	_ datasource.DataSource              = (*networksDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*networksDataSource)(nil)
)

type networksDataSource struct {
	client *client.Client
}

// NewNetworksDataSource returns the hypercloud_networks data source.
func NewNetworksDataSource() datasource.DataSource { return &networksDataSource{} }

type networksModel struct {
	Name      types.String   `tfsdk:"name"`
	NameRegex types.String   `tfsdk:"name_regex"`
	Networks  []networkModel `tfsdk:"networks"`
}

type networkModel struct {
	ID           types.Int64  `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	State        types.String `tfsdk:"state"`
	Bridge       types.String `tfsdk:"bridge"`
	VLANID       types.String `tfsdk:"vlan_id"`
	UsedLeases   types.Int64  `tfsdk:"used_leases"`
	UserName     types.String `tfsdk:"user_name"`
	GroupName    types.String `tfsdk:"group_name"`
	TemplateJSON types.String `tfsdk:"template_json"`
}

func (d *networksDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_networks"
}

func (d *networksDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists HyperCloud virtual networks, with optional filtering.",
		Attributes: map[string]schema.Attribute{
			"name":       schema.StringAttribute{Optional: true, Description: "Client-side exact-match filter on network name."},
			"name_regex": schema.StringAttribute{Optional: true, Description: "Client-side RE2 regex filter on network name."},
			"networks": schema.ListNestedAttribute{
				Computed:    true,
				Description: "Matching networks.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":          schema.Int64Attribute{Computed: true, Description: "Network ID."},
						"name":        schema.StringAttribute{Computed: true, Description: "Network name."},
						"state":       schema.StringAttribute{Computed: true, Description: "Network state."},
						"bridge":      schema.StringAttribute{Computed: true, Description: "Backing bridge."},
						"vlan_id":     schema.StringAttribute{Computed: true, Description: "VLAN ID."},
						"used_leases": schema.Int64Attribute{Computed: true, Description: "Number of leases in use."},
						"user_name":   schema.StringAttribute{Computed: true, Description: "Owner user name."},
						"group_name":  schema.StringAttribute{Computed: true, Description: "Owner group name."},
						"template_json": schema.StringAttribute{
							Computed: true,
							Description: "The network's free-form template body as a JSON object string. Use " +
								"`jsondecode()` to read attributes the typed fields above do not cover, such as " +
								"`GATEWAY`, `NETWORK_ADDRESS`, or `NETWORK_MASK`. Null when the network has an " +
								"empty template.",
						},
					},
				},
			},
		},
	}
}

func (d *networksDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clientFromProviderData(req.ProviderData, &resp.Diagnostics)
}

func (d *networksDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		providerNotConfigured(&resp.Diagnostics)
		return
	}

	var cfg networksModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	filter, ok := compileNameFilter(cfg.Name, cfg.NameRegex, &resp.Diagnostics)
	if !ok {
		return
	}

	networks, err := d.client.ListNetworks(ctx)
	if err != nil {
		apiError(&resp.Diagnostics, "listing", objectRef{Kind: "networks"}, err)
		return
	}

	cfg.Networks = make([]networkModel, 0, len(networks))
	for _, n := range networks {
		if !filter.matches(n.Name) {
			continue
		}
		cfg.Networks = append(cfg.Networks, networkModel{
			ID:           types.Int64Value(int64(n.ID)),
			Name:         types.StringValue(n.Name),
			State:        types.StringValue(n.State.String()),
			Bridge:       types.StringValue(n.Bridge),
			VLANID:       types.StringValue(n.VLANID.String()),
			UsedLeases:   types.Int64Value(int64(n.UsedLeases)),
			UserName:     types.StringValue(n.UserName),
			GroupName:    types.StringValue(n.GroupName),
			TemplateJSON: templateJSON(n.Template),
		})
	}

	// Sort by ID so result ordering is stable across refreshes regardless
	// of API ordering.
	sort.Slice(cfg.Networks, func(i, j int) bool { return cfg.Networks[i].ID.ValueInt64() < cfg.Networks[j].ID.ValueInt64() })

	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}

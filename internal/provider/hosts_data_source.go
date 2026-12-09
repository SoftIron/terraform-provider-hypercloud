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
	_ datasource.DataSource              = (*hostsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*hostsDataSource)(nil)
)

type hostsDataSource struct {
	client *client.Client
}

// NewHostsDataSource returns the hypercloud_hosts data source.
func NewHostsDataSource() datasource.DataSource { return &hostsDataSource{} }

type hostsModel struct {
	Name      types.String `tfsdk:"name"`
	NameRegex types.String `tfsdk:"name_regex"`
	Hosts     []hostModel  `tfsdk:"hosts"`
}

type hostModel struct {
	ID        types.Int64  `tfsdk:"id"`
	Name      types.String `tfsdk:"name"`
	State     types.String `tfsdk:"state"`
	Cluster   types.String `tfsdk:"cluster"`
	ClusterID types.Int64  `tfsdk:"cluster_id"`
}

func (d *hostsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_hosts"
}

func (d *hostsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists HyperCloud compute hosts. The v3 cloud API has no host-collection " +
			"endpoint, so hosts are enumerated via clusters and fetched individually.",
		Attributes: map[string]schema.Attribute{
			"name":       schema.StringAttribute{Optional: true, Description: "Client-side exact-match filter on host name."},
			"name_regex": schema.StringAttribute{Optional: true, Description: "Client-side RE2 regex filter on host name."},
			"hosts": schema.ListNestedAttribute{
				Computed:    true,
				Description: "Matching hosts.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":         schema.Int64Attribute{Computed: true, Description: "Host ID."},
						"name":       schema.StringAttribute{Computed: true, Description: "Host name."},
						"state":      schema.StringAttribute{Computed: true, Description: "Host state."},
						"cluster":    schema.StringAttribute{Computed: true, Description: "Cluster name."},
						"cluster_id": schema.Int64Attribute{Computed: true, Description: "Cluster ID."},
					},
				},
			},
		},
	}
}

func (d *hostsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clientFromProviderData(req.ProviderData, &resp.Diagnostics)
}

func (d *hostsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		providerNotConfigured(&resp.Diagnostics)
		return
	}

	var cfg hostsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	filter, ok := compileNameFilter(cfg.Name, cfg.NameRegex, &resp.Diagnostics)
	if !ok {
		return
	}

	hosts, err := d.client.ListHosts(ctx)
	if err != nil {
		apiError(&resp.Diagnostics, "listing", objectRef{Kind: "hosts"}, err)
		return
	}

	cfg.Hosts = make([]hostModel, 0, len(hosts))
	for _, h := range hosts {
		if !filter.matches(h.Name) {
			continue
		}
		cfg.Hosts = append(cfg.Hosts, hostModel{
			ID:        types.Int64Value(int64(h.ID)),
			Name:      types.StringValue(h.Name),
			State:     types.StringValue(h.State.String()),
			Cluster:   types.StringValue(h.Cluster),
			ClusterID: types.Int64Value(int64(h.ClusterID)),
		})
	}

	// Sort by ID so result ordering is stable across refreshes regardless
	// of API ordering.
	sort.Slice(cfg.Hosts, func(i, j int) bool { return cfg.Hosts[i].ID.ValueInt64() < cfg.Hosts[j].ID.ValueInt64() })

	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}

package provider

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/softiron/terraform-provider-hypercloud/internal/client"
)

var (
	_ datasource.DataSource              = (*clusterDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*clusterDataSource)(nil)
)

type clusterDataSource struct {
	client *client.Client
}

// NewClusterDataSource returns the hypercloud_cluster data source.
func NewClusterDataSource() datasource.DataSource { return &clusterDataSource{} }

type clusterModel struct {
	ID           types.Int64   `tfsdk:"id"`
	Name         types.String  `tfsdk:"name"`
	HostIDs      []types.Int64 `tfsdk:"host_ids"`
	DatastoreIDs []types.Int64 `tfsdk:"datastore_ids"`
	NetworkIDs   []types.Int64 `tfsdk:"network_ids"`
	TemplateJSON types.String  `tfsdk:"template_json"`
}

func (d *clusterDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cluster"
}

func (d *clusterDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads metadata and membership for a single HyperCloud cluster by ID.",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				Required:    true,
				Description: "Cluster ID to read.",
			},
			"name": schema.StringAttribute{Computed: true, Description: "Cluster name."},
			"host_ids": schema.ListAttribute{
				Computed:    true,
				ElementType: types.Int64Type,
				Description: "IDs of hosts in the cluster.",
			},
			"datastore_ids": schema.ListAttribute{
				Computed:    true,
				ElementType: types.Int64Type,
				Description: "IDs of datastores in the cluster.",
			},
			"network_ids": schema.ListAttribute{
				Computed:    true,
				ElementType: types.Int64Type,
				Description: "IDs of virtual networks in the cluster.",
			},
			"template_json": schema.StringAttribute{Computed: true, Description: "Raw cluster template body as JSON."},
		},
	}
}

func (d *clusterDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clientFromProviderData(req.ProviderData, &resp.Diagnostics)
}

func (d *clusterDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		providerNotConfigured(&resp.Diagnostics)
		return
	}

	var cfg clusterModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	clusterID := cfg.ID.ValueInt64()
	cl, err := d.client.GetCluster(ctx, int(clusterID))
	if err != nil {
		if client.IsNotFound(err) {
			resp.Diagnostics.AddError(
				fmt.Sprintf("No cluster with ID %d exists", clusterID),
				join(
					fmt.Sprintf("HyperCloud has no cluster with ID %d visible to this account.", clusterID),
					"Cluster IDs are small integers assigned by HyperCloud; the default cluster is 0. "+
						"Check the ID in the HyperCloud dashboard.",
				))
			return
		}
		apiError(&resp.Diagnostics, "reading",
			refByID("cluster", strconv.FormatInt(clusterID, 10)), err)
		return
	}

	cfg.Name = types.StringValue(cl.Name)
	cfg.HostIDs = intSliceToValues(cl.Hosts.Ints())
	cfg.DatastoreIDs = intSliceToValues(cl.Datastores.Ints())
	cfg.NetworkIDs = intSliceToValues(cl.Networks.Ints())
	cfg.TemplateJSON = templateJSON(cl.Template)

	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}

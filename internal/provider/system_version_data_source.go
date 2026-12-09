package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/softiron/terraform-provider-hypercloud/internal/client"
)

var (
	_ datasource.DataSource              = (*systemVersionDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*systemVersionDataSource)(nil)
)

type systemVersionDataSource struct {
	client *client.Client
}

// NewSystemVersionDataSource returns the hypercloud_system_version data source.
func NewSystemVersionDataSource() datasource.DataSource {
	return &systemVersionDataSource{}
}

type systemVersionModel struct {
	Version        types.String `tfsdk:"version"`
	ProductName    types.String `tfsdk:"product_name"`
	ProductRelease types.String `tfsdk:"product_release"`
}

func (d *systemVersionDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_system_version"
}

func (d *systemVersionDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads HyperCloud system/API version details.",
		Attributes: map[string]schema.Attribute{
			"version": schema.StringAttribute{
				Computed:    true,
				Description: "Core system version string.",
			},
			"product_name": schema.StringAttribute{
				Computed:    true,
				Description: "Product name reported by the API (from the v2 info endpoint).",
			},
			"product_release": schema.StringAttribute{
				Computed:    true,
				Description: "Product release reported by the API (from the v2 info endpoint).",
			},
		},
	}
}

func (d *systemVersionDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clientFromProviderData(req.ProviderData, &resp.Diagnostics)
}

func (d *systemVersionDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		providerNotConfigured(&resp.Diagnostics)
		return
	}

	var state systemVersionModel

	ver, err := d.client.SystemVersion(ctx)
	if err != nil {
		apiError(&resp.Diagnostics, "reading the version of", objectRef{Kind: "the HyperCloud cluster"}, err)
		return
	}
	state.Version = types.StringValue(ver.Version)

	// Best-effort product info; do not fail the data source if it is unavailable.
	if info, err := d.client.Info(ctx); err == nil {
		state.ProductName = types.StringValue(info.ProductName)
		state.ProductRelease = types.StringValue(info.ProductRelease)
	} else {
		state.ProductName = types.StringNull()
		state.ProductRelease = types.StringNull()
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

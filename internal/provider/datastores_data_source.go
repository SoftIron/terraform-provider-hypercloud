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
	_ datasource.DataSource              = (*datastoresDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*datastoresDataSource)(nil)
)

type datastoresDataSource struct {
	client *client.Client
}

// NewDatastoresDataSource returns the hypercloud_datastores data source.
func NewDatastoresDataSource() datasource.DataSource { return &datastoresDataSource{} }

type datastoresModel struct {
	Name       types.String     `tfsdk:"name"`
	NameRegex  types.String     `tfsdk:"name_regex"`
	Datastores []datastoreModel `tfsdk:"datastores"`
}

type datastoreModel struct {
	ID        types.Int64  `tfsdk:"id"`
	Name      types.String `tfsdk:"name"`
	State     types.String `tfsdk:"state"`
	Type      types.String `tfsdk:"type"`
	TotalMB   types.Int64  `tfsdk:"total_mb"`
	FreeMB    types.Int64  `tfsdk:"free_mb"`
	UsedMB    types.Int64  `tfsdk:"used_mb"`
	UserName  types.String `tfsdk:"user_name"`
	GroupName types.String `tfsdk:"group_name"`
}

func (d *datastoresDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_datastores"
}

func (d *datastoresDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists HyperCloud datastores with capacity information.",
		Attributes: map[string]schema.Attribute{
			"name":       schema.StringAttribute{Optional: true, Description: "Client-side exact-match filter on datastore name."},
			"name_regex": schema.StringAttribute{Optional: true, Description: "Client-side RE2 regex filter on datastore name."},
			"datastores": schema.ListNestedAttribute{
				Computed:    true,
				Description: "Matching datastores.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":         schema.Int64Attribute{Computed: true, Description: "Datastore ID."},
						"name":       schema.StringAttribute{Computed: true, Description: "Datastore name."},
						"state":      schema.StringAttribute{Computed: true, Description: "Datastore state."},
						"type":       schema.StringAttribute{Computed: true, Description: "Datastore type."},
						"total_mb":   schema.Int64Attribute{Computed: true, Description: "Total capacity in MB."},
						"free_mb":    schema.Int64Attribute{Computed: true, Description: "Free capacity in MB."},
						"used_mb":    schema.Int64Attribute{Computed: true, Description: "Used capacity in MB."},
						"user_name":  schema.StringAttribute{Computed: true, Description: "Owner user name."},
						"group_name": schema.StringAttribute{Computed: true, Description: "Owner group name."},
					},
				},
			},
		},
	}
}

func (d *datastoresDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clientFromProviderData(req.ProviderData, &resp.Diagnostics)
}

func (d *datastoresDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		providerNotConfigured(&resp.Diagnostics)
		return
	}

	var cfg datastoresModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	filter, ok := compileNameFilter(cfg.Name, cfg.NameRegex, &resp.Diagnostics)
	if !ok {
		return
	}

	datastores, err := d.client.ListDatastores(ctx)
	if err != nil {
		apiError(&resp.Diagnostics, "listing", objectRef{Kind: "datastores"}, err)
		return
	}

	cfg.Datastores = make([]datastoreModel, 0, len(datastores))
	for _, ds := range datastores {
		if !filter.matches(ds.Name) {
			continue
		}
		cfg.Datastores = append(cfg.Datastores, datastoreModel{
			ID:        types.Int64Value(int64(ds.ID)),
			Name:      types.StringValue(ds.Name),
			State:     types.StringValue(ds.State.String()),
			Type:      types.StringValue(ds.Type.String()),
			TotalMB:   types.Int64Value(int64(ds.TotalMB)),
			FreeMB:    types.Int64Value(int64(ds.FreeMB)),
			UsedMB:    types.Int64Value(int64(ds.UsedMB)),
			UserName:  types.StringValue(ds.UserName),
			GroupName: types.StringValue(ds.GroupName),
		})
	}

	// Sort by ID so result ordering is stable across refreshes regardless
	// of API ordering.
	sort.Slice(cfg.Datastores, func(i, j int) bool { return cfg.Datastores[i].ID.ValueInt64() < cfg.Datastores[j].ID.ValueInt64() })

	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}

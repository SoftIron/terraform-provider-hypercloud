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
	_ datasource.DataSource              = (*imagesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*imagesDataSource)(nil)
)

type imagesDataSource struct {
	client *client.Client
}

// NewImagesDataSource returns the hypercloud_images data source.
func NewImagesDataSource() datasource.DataSource { return &imagesDataSource{} }

type imagesModel struct {
	Name      types.String `tfsdk:"name"`
	NameRegex types.String `tfsdk:"name_regex"`
	Images    []imageModel `tfsdk:"images"`
}

type imageModel struct {
	ID               types.Int64  `tfsdk:"id"`
	Name             types.String `tfsdk:"name"`
	State            types.String `tfsdk:"state"`
	Type             types.String `tfsdk:"type"`
	SizeMB           types.Int64  `tfsdk:"size_mb"`
	Datastore        types.String `tfsdk:"datastore"`
	DatastoreID      types.Int64  `tfsdk:"datastore_id"`
	Persistent       types.Bool   `tfsdk:"persistent"`
	RunningInstances types.Int64  `tfsdk:"running_instances"`
	UserName         types.String `tfsdk:"user_name"`
	GroupName        types.String `tfsdk:"group_name"`
}

func (d *imagesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_images"
}

func (d *imagesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists HyperCloud images, with optional client-side name filtering.",
		Attributes: map[string]schema.Attribute{
			"name":       schema.StringAttribute{Optional: true, Description: "Client-side exact-match filter on image name."},
			"name_regex": schema.StringAttribute{Optional: true, Description: "Client-side RE2 regex filter on image name."},
			"images": schema.ListNestedAttribute{
				Computed:    true,
				Description: "Matching images.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":                schema.Int64Attribute{Computed: true, Description: "Image ID."},
						"name":              schema.StringAttribute{Computed: true, Description: "Image name."},
						"state":             schema.StringAttribute{Computed: true, Description: "Image state."},
						"type":              schema.StringAttribute{Computed: true, Description: "Image type."},
						"size_mb":           schema.Int64Attribute{Computed: true, Description: "Image size in MB."},
						"datastore":         schema.StringAttribute{Computed: true, Description: "Datastore name."},
						"datastore_id":      schema.Int64Attribute{Computed: true, Description: "Datastore ID."},
						"persistent":        schema.BoolAttribute{Computed: true, Description: "Whether the image is persistent."},
						"running_instances": schema.Int64Attribute{Computed: true, Description: "Number of running instances using the image."},
						"user_name":         schema.StringAttribute{Computed: true, Description: "Owner user name."},
						"group_name":        schema.StringAttribute{Computed: true, Description: "Owner group name."},
					},
				},
			},
		},
	}
}

func (d *imagesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clientFromProviderData(req.ProviderData, &resp.Diagnostics)
}

func (d *imagesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		providerNotConfigured(&resp.Diagnostics)
		return
	}

	var cfg imagesModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	filter, ok := compileNameFilter(cfg.Name, cfg.NameRegex, &resp.Diagnostics)
	if !ok {
		return
	}

	images, err := d.client.ListImages(ctx)
	if err != nil {
		apiError(&resp.Diagnostics, "listing", objectRef{Kind: "images"}, err)
		return
	}

	cfg.Images = make([]imageModel, 0, len(images))
	for _, im := range images {
		if !filter.matches(im.Name) {
			continue
		}
		cfg.Images = append(cfg.Images, imageModel{
			ID:               types.Int64Value(int64(im.ID)),
			Name:             types.StringValue(im.Name),
			State:            types.StringValue(im.State.String()),
			Type:             types.StringValue(im.Type.String()),
			SizeMB:           types.Int64Value(int64(im.Size)),
			Datastore:        types.StringValue(im.Datastore),
			DatastoreID:      types.Int64Value(int64(im.DatastoreID)),
			Persistent:       types.BoolValue(im.Persistent != 0),
			RunningInstances: types.Int64Value(int64(im.RunningInstances)),
			UserName:         types.StringValue(im.UserName),
			GroupName:        types.StringValue(im.GroupName),
		})
	}

	// Sort by ID so result ordering is stable across refreshes regardless
	// of API ordering.
	sort.Slice(cfg.Images, func(i, j int) bool { return cfg.Images[i].ID.ValueInt64() < cfg.Images[j].ID.ValueInt64() })

	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}

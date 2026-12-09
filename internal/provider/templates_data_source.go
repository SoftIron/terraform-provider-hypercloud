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
	_ datasource.DataSource              = (*templatesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*templatesDataSource)(nil)
)

type templatesDataSource struct {
	client *client.Client
}

// NewTemplatesDataSource returns the hypercloud_templates data source.
func NewTemplatesDataSource() datasource.DataSource {
	return &templatesDataSource{}
}

type templatesModel struct {
	Name      types.String    `tfsdk:"name"`
	NameRegex types.String    `tfsdk:"name_regex"`
	Templates []templateModel `tfsdk:"templates"`
}

type templateModel struct {
	ID           types.Int64  `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	UserID       types.Int64  `tfsdk:"user_id"`
	UserName     types.String `tfsdk:"user_name"`
	GroupID      types.Int64  `tfsdk:"group_id"`
	GroupName    types.String `tfsdk:"group_name"`
	TemplateJSON types.String `tfsdk:"template_json"`
}

func (d *templatesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_templates"
}

func (d *templatesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists HyperCloud VM templates, with optional client-side name filtering.",
		Attributes: map[string]schema.Attribute{
			"name": schema.StringAttribute{
				Optional:    true,
				Description: "Client-side exact-match filter on template name.",
			},
			"name_regex": schema.StringAttribute{
				Optional:    true,
				Description: "Client-side RE2 regular-expression filter on template name.",
			},
			"templates": schema.ListNestedAttribute{
				Computed:    true,
				Description: "Matching templates.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":            schema.Int64Attribute{Computed: true, Description: "Template ID."},
						"name":          schema.StringAttribute{Computed: true, Description: "Template name."},
						"user_id":       schema.Int64Attribute{Computed: true, Description: "Owner user ID."},
						"user_name":     schema.StringAttribute{Computed: true, Description: "Owner user name."},
						"group_id":      schema.Int64Attribute{Computed: true, Description: "Owner group ID."},
						"group_name":    schema.StringAttribute{Computed: true, Description: "Owner group name."},
						"template_json": schema.StringAttribute{Computed: true, Description: "Raw template body as JSON."},
					},
				},
			},
		},
	}
}

func (d *templatesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clientFromProviderData(req.ProviderData, &resp.Diagnostics)
}

func (d *templatesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		providerNotConfigured(&resp.Diagnostics)
		return
	}

	var cfg templatesModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	filter, ok := compileNameFilter(cfg.Name, cfg.NameRegex, &resp.Diagnostics)
	if !ok {
		return
	}

	templates, err := d.client.ListTemplates(ctx)
	if err != nil {
		apiError(&resp.Diagnostics, "listing", objectRef{Kind: "templates"}, err)
		return
	}

	cfg.Templates = make([]templateModel, 0, len(templates))
	for _, t := range templates {
		if !filter.matches(t.Name) {
			continue
		}
		cfg.Templates = append(cfg.Templates, templateModel{
			ID:           types.Int64Value(int64(t.ID)),
			Name:         types.StringValue(t.Name),
			UserID:       types.Int64Value(int64(t.UID)),
			UserName:     types.StringValue(t.UName),
			GroupID:      types.Int64Value(int64(t.GID)),
			GroupName:    types.StringValue(t.GName),
			TemplateJSON: templateJSON(t.Template),
		})
	}

	// Sort by ID so result ordering is stable across refreshes regardless
	// of API ordering.
	sort.Slice(cfg.Templates, func(i, j int) bool { return cfg.Templates[i].ID.ValueInt64() < cfg.Templates[j].ID.ValueInt64() })

	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}

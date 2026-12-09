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
	_ datasource.DataSource              = (*vmsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*vmsDataSource)(nil)
)

type vmsDataSource struct {
	client *client.Client
}

// NewVMsDataSource returns the hypercloud_vms data source.
func NewVMsDataSource() datasource.DataSource { return &vmsDataSource{} }

type vmsModel struct {
	Name      types.String   `tfsdk:"name"`
	NameRegex types.String   `tfsdk:"name_regex"`
	State     types.Int64    `tfsdk:"state"`
	VMs       []vmEntryModel `tfsdk:"vms"`
}

type vmEntryModel struct {
	ID          types.Int64  `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	State       types.Int64  `tfsdk:"state"`
	StateName   types.String `tfsdk:"state_name"`
	IPAddresses types.List   `tfsdk:"ip_addresses"`
	UserName    types.String `tfsdk:"user_name"`
	GroupName   types.String `tfsdk:"group_name"`
	CreatedAt   types.String `tfsdk:"created_at"`
}

func (d *vmsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_vms"
}

func (d *vmsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists HyperCloud VMs (instances), with optional client-side filtering.",
		Attributes: map[string]schema.Attribute{
			"name":       schema.StringAttribute{Optional: true, Description: "Client-side exact-match filter on VM name."},
			"name_regex": schema.StringAttribute{Optional: true, Description: "Client-side RE2 regex filter on VM name."},
			"state":      schema.Int64Attribute{Optional: true, Description: "Filter to VMs with this numeric STATE."},
			"vms": schema.ListNestedAttribute{
				Computed:    true,
				Description: "Matching VMs.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":           schema.Int64Attribute{Computed: true, Description: "Instance ID."},
						"name":         schema.StringAttribute{Computed: true, Description: "VM name."},
						"state":        schema.Int64Attribute{Computed: true, Description: "Numeric VM STATE."},
						"state_name":   schema.StringAttribute{Computed: true, Description: "Human-readable VM state."},
						"ip_addresses": schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "Best-effort NIC IP addresses."},
						"user_name":    schema.StringAttribute{Computed: true, Description: "Owner user name."},
						"group_name":   schema.StringAttribute{Computed: true, Description: "Owner group name."},
						"created_at":   schema.StringAttribute{Computed: true, Description: "VM start time."},
					},
				},
			},
		},
	}
}

func (d *vmsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clientFromProviderData(req.ProviderData, &resp.Diagnostics)
}

func (d *vmsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		providerNotConfigured(&resp.Diagnostics)
		return
	}

	var cfg vmsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	filter, ok := compileNameFilter(cfg.Name, cfg.NameRegex, &resp.Diagnostics)
	if !ok {
		return
	}

	instances, err := d.client.ListInstances(ctx)
	if err != nil {
		apiError(&resp.Diagnostics, "listing", objectRef{Kind: "VMs"}, err)
		return
	}

	hasStateFilter := !cfg.State.IsNull() && !cfg.State.IsUnknown()
	cfg.VMs = make([]vmEntryModel, 0, len(instances))
	for i := range instances {
		inst := instances[i]
		if !filter.matches(inst.Name) {
			continue
		}
		if hasStateFilter && int64(inst.State.Code()) != cfg.State.ValueInt64() {
			continue
		}
		ipList, d := types.ListValueFrom(ctx, types.StringType, inst.IPAddresses())
		resp.Diagnostics.Append(d...)
		cfg.VMs = append(cfg.VMs, vmEntryModel{
			ID:          types.Int64Value(int64(inst.ID)),
			Name:        types.StringValue(inst.Name),
			State:       types.Int64Value(int64(inst.State.Code())),
			StateName:   types.StringValue(inst.State.Name()),
			IPAddresses: ipList,
			UserName:    types.StringValue(inst.UserName),
			GroupName:   types.StringValue(inst.GroupName),
			CreatedAt:   types.StringValue(inst.StartTime.String()),
		})
	}

	// Sort by ID so result ordering is stable across refreshes regardless
	// of API ordering.
	sort.Slice(cfg.VMs, func(i, j int) bool { return cfg.VMs[i].ID.ValueInt64() < cfg.VMs[j].ID.ValueInt64() })

	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}

// Package provider implements the HyperCloud Terraform provider using the
// HashiCorp Terraform Plugin Framework.
package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/resource"

	"github.com/softiron/terraform-provider-hypercloud/internal/client"
)

// Ensure the implementation satisfies the framework interface.
var _ provider.Provider = (*hypercloudProvider)(nil)

// hypercloudProvider is the provider implementation.
type hypercloudProvider struct {
	// version is set by the build (or "dev"/"test").
	version string
}

// New returns a provider factory bound to a build version.
func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &hypercloudProvider{version: version}
	}
}

func (p *hypercloudProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "hypercloud"
	resp.Version = p.version
}

func (p *hypercloudProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		NewVMResource,
		NewNetworkResource,
		NewSecurityGroupResource,
		NewImageResource,
	}
}

func (p *hypercloudProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		NewSystemVersionDataSource,
		NewClusterDataSource,
		NewHostsDataSource,
		NewDatastoresDataSource,
		NewImagesDataSource,
		NewTemplatesDataSource,
		NewNetworksDataSource,
		NewSecurityGroupsDataSource,
		NewGroupDataSource,
		NewVMsDataSource,
	}
}

// providerData is what Configure stores for resources/data sources to consume.
type providerData struct {
	Client *client.Client
}

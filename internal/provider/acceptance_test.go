package provider

import (
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// testAccProtoV6ProviderFactories wires the in-process provider for acceptance
// tests under the address used in test configurations.
var testAccProtoV6ProviderFactories = map[string]func() (tfprotov6.ProviderServer, error){
	"hypercloud": providerserver.NewProtocol6WithError(New("test")()),
}

// testAccPreCheck guards every acceptance test. Acceptance tests are skipped
// unless HYPERCLOUD_ACC=1 (in addition to the standard TF_ACC) and the required
// connection environment variables are present. This prevents accidental runs
// against a real cluster.
//
// The public tree contains only read-only acceptance tests. Destructive
// lifecycle tests (which create and destroy real resources) are maintained
// privately by SoftIron and are not part of this repository.
func testAccPreCheck(t *testing.T) {
	if os.Getenv("HYPERCLOUD_ACC") != "1" {
		t.Skip("Set HYPERCLOUD_ACC=1 (and TF_ACC=1) to run acceptance tests against a lab cluster")
	}
	for _, v := range []string{"HYPERCLOUD_ENDPOINT", "HYPERCLOUD_USERNAME", "HYPERCLOUD_PASSWORD"} {
		if os.Getenv(v) == "" {
			t.Fatalf("%s must be set for acceptance tests", v)
		}
	}
}

// TestAccSystemVersionDataSource is a minimal read-only acceptance test. It
// creates nothing on the cluster.
func TestAccSystemVersionDataSource(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `data "hypercloud_system_version" "this" {}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("data.hypercloud_system_version.this", "version"),
				),
			},
		},
	})
}

// terraform-provider-hypercloud is a Terraform provider for SoftIron HyperCloud,
// exposing a safe, declarative subset of the Manifold API.
package main

import (
	"context"
	"flag"
	"log"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"

	"github.com/softiron/terraform-provider-hypercloud/internal/provider"
)

// version is set at build time via -ldflags. It defaults to "dev".
var version = "dev"

func main() {
	var debug bool
	flag.BoolVar(&debug, "debug", false, "set to true to run the provider with support for debuggers like delve")
	flag.Parse()

	opts := providerserver.ServeOpts{
		// Registry address used in required_providers blocks.
		Address: "registry.terraform.io/softiron/hypercloud",
		Debug:   debug,
	}

	if err := providerserver.Serve(context.Background(), provider.New(version), opts); err != nil {
		log.Fatal(err.Error())
	}
}

package provider

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"github.com/softiron/terraform-provider-hypercloud/internal/client"
)

// Environment variable names for provider configuration.
const (
	envEndpoint = "HYPERCLOUD_ENDPOINT"
	envUsername = "HYPERCLOUD_USERNAME"
	envPassword = "HYPERCLOUD_PASSWORD"
	envInsecure = "HYPERCLOUD_INSECURE_SKIP_VERIFY"
	envTimeout  = "HYPERCLOUD_TIMEOUT"
)

// providerConfigModel maps the provider configuration block.
type providerConfigModel struct {
	Endpoint           types.String `tfsdk:"endpoint"`
	Username           types.String `tfsdk:"username"`
	Password           types.String `tfsdk:"password"`
	InsecureSkipVerify types.Bool   `tfsdk:"insecure_skip_verify"`
	Timeout            types.String `tfsdk:"timeout"`
}

func (p *hypercloudProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Interact with SoftIron HyperCloud via the Manifold API. " +
			"Credentials may be supplied via configuration or the HYPERCLOUD_* environment variables. " +
			"Prefer environment variables so secrets do not appear in configuration files.",
		Attributes: map[string]schema.Attribute{
			"endpoint": schema.StringAttribute{
				Optional:    true,
				Description: "Base URL or host for the HyperCloud / Manifold API, e.g. \"https://hc.example.com\". May also be set via " + envEndpoint + ".",
			},
			"username": schema.StringAttribute{
				Optional:    true,
				Description: "Username for Manifold API authentication. May also be set via " + envUsername + ".",
			},
			"password": schema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "Password for Manifold API authentication. May also be set via " + envPassword + ". Never stored in state.",
			},
			"insecure_skip_verify": schema.BoolAttribute{
				Optional:    true,
				Description: "Skip TLS certificate verification. Defaults to false. Use only for lab/dev with self-signed certificates. May also be set via " + envInsecure + ".",
			},
			"timeout": schema.StringAttribute{
				Optional:    true,
				Description: "Per-request HTTP timeout as a Go duration string (e.g. \"30s\", \"2m\"). Defaults to 30s. May also be set via " + envTimeout + ".",
			},
		},
	}
}

func (p *hypercloudProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var cfg providerConfigModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Resolve each field: explicit config wins, otherwise fall back to env.
	endpoint := stringWithEnv(cfg.Endpoint, envEndpoint)
	username := stringWithEnv(cfg.Username, envUsername)
	password := stringWithEnv(cfg.Password, envPassword)

	if endpoint == "" {
		resp.Diagnostics.AddAttributeError(pathRoot("endpoint"),
			"No HyperCloud API endpoint configured",
			join(
				"The provider needs to know which HyperCloud cluster to talk to, and neither the "+
					"\"endpoint\" argument nor the "+envEndpoint+" environment variable is set.",
				"Set one of them to the cluster's base URL:\n\n"+
					"  provider \"hypercloud\" {\n    endpoint = \"https://hypercloud.example.com\"\n  }\n\n"+
					"or\n\n  export "+envEndpoint+"=https://hypercloud.example.com",
			))
	}
	if username == "" {
		resp.Diagnostics.AddAttributeError(pathRoot("username"),
			"No HyperCloud username configured",
			join(
				"The provider authenticates to the Manifold API with a username and password, and "+
					"neither the \"username\" argument nor the "+envUsername+" environment "+
					"variable is set.",
				"Prefer the environment variable, so the credential does not end up in a "+
					"configuration file:\n\n  export "+envUsername+"=your-username",
			))
	}
	if password == "" {
		resp.Diagnostics.AddAttributeError(pathRoot("password"),
			"No HyperCloud password configured",
			join(
				"The provider authenticates to the Manifold API with a username and password, and "+
					"neither the \"password\" argument nor the "+envPassword+" environment "+
					"variable is set.",
				"Prefer the environment variable, so the credential does not end up in a "+
					"configuration file or in Terraform state:\n\n  export "+envPassword+"=...",
			))
	}

	insecure, err := boolWithEnv(cfg.InsecureSkipVerify, envInsecure)
	if err != nil {
		resp.Diagnostics.AddAttributeError(pathRoot("insecure_skip_verify"),
			"Invalid "+envInsecure+" value",
			join(
				"The "+envInsecure+" environment variable must be a boolean, and its current value "+
					"is not one.",
				"Set it to \"true\" or \"false\", or unset it to leave TLS verification enabled "+
					"(the default, and the right setting outside a lab).",
				underlying("Parse error", err),
			))
	}

	timeout := defaultProviderTimeout
	if rawTimeout := stringWithEnv(cfg.Timeout, envTimeout); rawTimeout != "" {
		switch parsed, err := time.ParseDuration(rawTimeout); {
		case err != nil:
			resp.Diagnostics.AddAttributeError(pathRoot("timeout"),
				fmt.Sprintf("Invalid provider timeout %q", rawTimeout),
				join(
					"The provider timeout is a Go duration string: a number followed by a unit, "+
						"such as \"30s\", \"90s\" or \"2m\". A bare number is not accepted.",
					"This is the per-HTTP-request timeout, not the time Terraform will wait for a "+
						"VM to build — that is the per-resource timeouts block.",
					underlying("Parse error", err),
				))
		case parsed <= 0:
			// A zero or negative timeout would silently fall back to the default
			// in the client, which is worse than saying the value is unusable.
			resp.Diagnostics.AddAttributeError(pathRoot("timeout"),
				fmt.Sprintf("Provider timeout %q is not a positive duration", rawTimeout),
				join(
					"The provider timeout must be greater than zero; it is the deadline for each "+
						"individual HTTP request to the Manifold API.",
					"Use a value like \"30s\" or \"2m\". Remove the setting entirely to use the "+
						"default of "+defaultProviderTimeout.String()+".",
				))
		default:
			timeout = parsed
		}
	}

	if resp.Diagnostics.HasError() {
		return
	}

	c, err := client.New(client.Config{
		Endpoint:           endpoint,
		Username:           username,
		Password:           password,
		InsecureSkipVerify: insecure,
		Timeout:            timeout,
		UserAgent:          "terraform-provider-hypercloud/" + p.version,
	})
	if err != nil {
		// The endpoint is the only input client.New rejects, so this is always
		// an endpoint problem — and the message must not echo the value back,
		// because the rejected-credentials case is a URL with a password in it.
		resp.Diagnostics.AddAttributeError(pathRoot("endpoint"),
			"Invalid HyperCloud API endpoint",
			join(
				"The configured endpoint is not a usable HyperCloud API address: "+err.Error()+".",
				"Valid forms are \"https://hypercloud.example.com\", "+
					"\"hypercloud.example.com\" (https is assumed), "+
					"\"https://hypercloud.example.com:8443\", or a host with a path prefix. "+
					"Do not include the /manifold-api path — the provider appends it.",
			))
		return
	}

	if insecure {
		tflog.Warn(ctx, "TLS certificate verification is disabled (insecure_skip_verify=true); use only in lab/dev environments")
	}
	// Note: we deliberately log nothing that could reveal credentials.
	tflog.Debug(ctx, "configured HyperCloud client", map[string]any{
		"endpoint":             endpoint,
		"insecure_skip_verify": insecure,
		"timeout":              timeout.String(),
	})

	data := &providerData{Client: c}
	resp.DataSourceData = data
	resp.ResourceData = data
}

const defaultProviderTimeout = 30 * time.Second

// stringWithEnv returns the config value if known/non-null, else the env var.
func stringWithEnv(v types.String, env string) string {
	if !v.IsNull() && !v.IsUnknown() && v.ValueString() != "" {
		return v.ValueString()
	}
	return os.Getenv(env)
}

// boolWithEnv returns the config value if set, else parses the env var.
func boolWithEnv(v types.Bool, env string) (bool, error) {
	if !v.IsNull() && !v.IsUnknown() {
		return v.ValueBool(), nil
	}
	if raw := os.Getenv(env); raw != "" {
		b, err := strconv.ParseBool(raw)
		if err != nil {
			return false, err
		}
		return b, nil
	}
	return false, nil
}

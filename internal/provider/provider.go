package provider

import (
	"context"
	"os"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const defaultEndpoint = "https://accounts.wsoft.ws"

type wsoftProvider struct{ version string }

type providerModel struct {
	Endpoint types.String `tfsdk:"endpoint"`
	Token    types.String `tfsdk:"token"`
}

func New(version string) func() provider.Provider {
	return func() provider.Provider { return &wsoftProvider{version: version} }
}

func (p *wsoftProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "wsoft"
	resp.Version = p.version
}

func (p *wsoftProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages WSOFT account resources with an access token.",
		Attributes: map[string]schema.Attribute{
			"endpoint": schema.StringAttribute{
				Optional:    true,
				Description: "Base URL of the WSOFT account service. Defaults to the WSOFT_ENDPOINT environment variable, then " + defaultEndpoint + ".",
			},
			"token": schema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "Access token (wsoft_pat_...). Defaults to the WSOFT_PAT environment variable. The token decides which owner (you or a group) the provider manages.",
			},
		},
	}
}

func (p *wsoftProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var cfg providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if cfg.Endpoint.IsUnknown() || cfg.Token.IsUnknown() {
		resp.Diagnostics.AddError("Provider configuration is not known yet", "endpoint and token must be known when the provider is configured.")
		return
	}
	endpoint := firstNonEmpty(cfg.Endpoint.ValueString(), os.Getenv("WSOFT_ENDPOINT"), defaultEndpoint)
	token := firstNonEmpty(cfg.Token.ValueString(), os.Getenv("WSOFT_PAT"))
	if token == "" {
		resp.Diagnostics.AddAttributeError(path.Root("token"), "Missing token", "Set token or the WSOFT_PAT environment variable.")
		return
	}
	c, err := newAPIClient(endpoint, token, "terraform-provider-wsoft/"+p.version)
	if err != nil {
		resp.Diagnostics.AddError("Cannot authenticate to WSOFT", err.Error())
		return
	}
	resp.ResourceData = c
	resp.DataSourceData = c
}

func (p *wsoftProvider) Resources(context.Context) []func() resource.Resource {
	return []func() resource.Resource{newOAuth2ClientResource, newGroupResource, newGroupMemberResource}
}

func (p *wsoftProvider) DataSources(context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{newGroupDataSource}
}

func firstNonEmpty(vs ...string) string {
	for _, v := range vs {
		if v != "" {
			return v
		}
	}
	return ""
}

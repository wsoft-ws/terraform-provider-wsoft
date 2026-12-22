package provider

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.ResourceWithConfigure   = (*oauth2ClientResource)(nil)
	_ resource.ResourceWithImportState = (*oauth2ClientResource)(nil)
)

type oauth2ClientResource struct{ api *apiClient }

func newOAuth2ClientResource() resource.Resource { return &oauth2ClientResource{} }

type oauth2ClientModel struct {
	ID                      types.String `tfsdk:"id"`
	ClientSecret            types.String `tfsdk:"client_secret"`
	Owner                   types.String `tfsdk:"owner"`
	ClientName              types.String `tfsdk:"client_name"`
	Visibility              types.String `tfsdk:"visibility"`
	Scope                   types.String `tfsdk:"scope"`
	GrantTypes              types.List   `tfsdk:"grant_types"`
	ResponseTypes           types.List   `tfsdk:"response_types"`
	TokenEndpointAuthMethod types.String `tfsdk:"token_endpoint_auth_method"`
	RedirectURIs            types.List   `tfsdk:"redirect_uris"`
	PostLogoutRedirectURIs  types.List   `tfsdk:"post_logout_redirect_uris"`
	Contacts                types.List   `tfsdk:"contacts"`
	ClientURI               types.String `tfsdk:"client_uri"`
	LogoURI                 types.String `tfsdk:"logo_uri"`
	PolicyURI               types.String `tfsdk:"policy_uri"`
	TosURI                  types.String `tfsdk:"tos_uri"`
	BackchannelLogoutURI    types.String `tfsdk:"backchannel_logout_uri"`
}

// Optional fields the API clears when sent as JSON null.
var (
	optionalStrings = []string{"client_uri", "logo_uri", "policy_uri", "tos_uri", "backchannel_logout_uri"}
	optionalLists   = []string{"redirect_uris", "post_logout_redirect_uris", "contacts"}
)

func (m *oauth2ClientModel) strField(name string) *types.String {
	return map[string]*types.String{
		"client_uri": &m.ClientURI, "logo_uri": &m.LogoURI, "policy_uri": &m.PolicyURI,
		"tos_uri": &m.TosURI, "backchannel_logout_uri": &m.BackchannelLogoutURI,
	}[name]
}

func (m *oauth2ClientModel) listField(name string) *types.List {
	return map[string]*types.List{
		"redirect_uris": &m.RedirectURIs, "post_logout_redirect_uris": &m.PostLogoutRedirectURIs,
		"contacts": &m.Contacts,
	}[name]
}

func (r *oauth2ClientResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_oauth2_client"
}

func (r *oauth2ClientResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	keepList := []planmodifier.List{listplanmodifier.UseStateForUnknown()}
	// Unset and empty are the same to the API, so both are stored as empty:
	// omitting a field and writing "" or [] never differ, even after import.
	optStr := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{
			Optional: true, Computed: true, Description: desc,
			PlanModifiers: []planmodifier.String{emptyIfUnset{}},
		}
	}
	optList := func(desc string) schema.ListAttribute {
		return schema.ListAttribute{
			Optional: true, Computed: true, ElementType: types.StringType, Description: desc,
			PlanModifiers: []planmodifier.List{emptyIfUnset{}},
		}
	}
	resp.Schema = schema.Schema{
		Description: "An OAuth2/OIDC client application. Changing any setting re-prompts users for consent.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true, PlanModifiers: keep,
				Description: "The client ID.",
			},
			"client_secret": schema.StringAttribute{
				Computed: true, Sensitive: true, PlanModifiers: keep,
				Description: "The client secret. Only known for clients created by this provider; empty for public clients.",
			},
			"owner": schema.StringAttribute{
				Optional: true, Computed: true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown(), stringplanmodifier.RequiresReplace()},
				Description:   "Owner of the client. Defaults to the access token's target (you or g/<group id>). Changing it replaces the client.",
			},
			"client_name": schema.StringAttribute{Required: true, Description: "Display name (up to 100 bytes)."},
			"visibility": schema.StringAttribute{
				Optional: true, Computed: true, PlanModifiers: keep,
				Description: `"private" (default) or "public". Public clients need policy_uri and contacts.`,
			},
			"scope": schema.StringAttribute{
				Optional: true, Computed: true, PlanModifiers: keep,
				Description: "Space-separated scopes the client may request.",
			},
			"grant_types": schema.ListAttribute{
				Optional: true, Computed: true, ElementType: types.StringType, PlanModifiers: keepList,
				Description: "OAuth2 grant types.",
			},
			"response_types": schema.ListAttribute{
				Optional: true, Computed: true, ElementType: types.StringType, PlanModifiers: keepList,
				Description: "OAuth2 response types.",
			},
			"token_endpoint_auth_method": schema.StringAttribute{
				Optional: true, Computed: true, PlanModifiers: keep,
				Description: `Client authentication method, e.g. "client_secret_basic" or "none" for public clients.`,
			},
			"redirect_uris":             optList("Allowed redirect URIs."),
			"post_logout_redirect_uris": optList("Allowed post-logout redirect URIs."),
			"contacts":                  optList("Contact email addresses."),
			"client_uri":                optStr("Home page URL."),
			"logo_uri":                  optStr("Logo URL."),
			"policy_uri":                optStr("Privacy policy URL."),
			"tos_uri":                   optStr("Terms of service URL."),
			"backchannel_logout_uri":    optStr("OIDC back-channel logout URL."),
		},
	}
}

func (r *oauth2ClientResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*apiClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", fmt.Sprintf("got %T", req.ProviderData))
		return
	}
	r.api = c
}

// body builds the request from the plan. On update an empty optional field
// is sent as null so the API clears it; on create it is left out.
func (m *oauth2ClientModel) body(ctx context.Context, update bool) (map[string]any, diag.Diagnostics) {
	var diags diag.Diagnostics
	b := map[string]any{"client_name": m.ClientName.ValueString()}
	setStr := func(key string, v types.String) {
		if !v.IsNull() && !v.IsUnknown() {
			b[key] = v.ValueString()
		}
	}
	setList := func(key string, v types.List) {
		if v.IsNull() || v.IsUnknown() {
			return
		}
		var out []string
		diags.Append(v.ElementsAs(ctx, &out, false)...)
		b[key] = out
	}
	setStr("scope", m.Scope)
	setStr("token_endpoint_auth_method", m.TokenEndpointAuthMethod)
	setList("grant_types", m.GrantTypes)
	setList("response_types", m.ResponseTypes)
	for _, k := range optionalStrings {
		if v := *m.strField(k); v.ValueString() != "" {
			b[k] = v.ValueString()
		} else if update {
			b[k] = nil
		}
	}
	for _, k := range optionalLists {
		if v := *m.listField(k); len(v.Elements()) > 0 {
			setList(k, v)
		} else if update {
			b[k] = nil
		}
	}
	if !m.Visibility.IsNull() && !m.Visibility.IsUnknown() {
		b["metadata"] = map[string]any{"visibility": m.Visibility.ValueString()}
	}
	if !update {
		setStr("owner", m.Owner)
	}
	return b, diags
}

// apply copies the API's view of the client into m.
func (m *oauth2ClientModel) apply(c map[string]any) {
	meta, _ := c["metadata"].(map[string]any)
	m.ID = types.StringValue(str(c["client_id"]))
	m.ClientName = types.StringValue(str(c["client_name"]))
	m.Owner = types.StringValue(str(meta["owner"]))
	vis := str(meta["visibility"])
	if vis == "" {
		vis = "private"
	}
	m.Visibility = types.StringValue(vis)
	m.Scope = types.StringValue(str(c["scope"]))
	m.TokenEndpointAuthMethod = types.StringValue(str(c["token_endpoint_auth_method"]))
	m.GrantTypes = stringList(c["grant_types"])
	m.ResponseTypes = stringList(c["response_types"])
	for _, k := range optionalStrings {
		*m.strField(k) = types.StringValue(str(c[k]))
	}
	for _, k := range optionalLists {
		*m.listField(k) = stringList(c[k])
	}
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

func stringList(v any) types.List {
	raw, _ := v.([]any)
	elems := make([]attr.Value, 0, len(raw))
	for _, e := range raw {
		elems = append(elems, types.StringValue(str(e)))
	}
	return types.ListValueMust(types.StringType, elems)
}

func (r *oauth2ClientResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan oauth2ClientModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	body, diags := plan.body(ctx, false)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	c, err := r.api.createClient(ctx, body)
	if err != nil {
		resp.Diagnostics.AddError("Cannot create OAuth2 client", err.Error())
		return
	}
	plan.apply(c)
	// The secret is only ever returned here.
	if s := str(c["client_secret"]); s != "" {
		plan.ClientSecret = types.StringValue(s)
	} else {
		plan.ClientSecret = types.StringNull()
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *oauth2ClientResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state oauth2ClientModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	c, err := r.api.getClient(ctx, state.ID.ValueString())
	if errors.Is(err, errNotFound) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Cannot read OAuth2 client", err.Error())
		return
	}
	state.apply(c)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *oauth2ClientResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state oauth2ClientModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	body, diags := plan.body(ctx, true)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	c, err := r.api.updateClient(ctx, state.ID.ValueString(), body)
	if err != nil {
		resp.Diagnostics.AddError("Cannot update OAuth2 client", err.Error())
		return
	}
	plan.apply(c)
	plan.ClientSecret = state.ClientSecret
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *oauth2ClientResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state oauth2ClientModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.api.deleteClient(ctx, state.ID.ValueString()); err != nil {
		resp.Diagnostics.AddError("Cannot delete OAuth2 client", err.Error())
	}
}

// ImportState takes a client ID. The secret of an imported client is unknown
// to Terraform (it stays null).
func (r *oauth2ClientResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// emptyIfUnset plans "" or [] for an optional field left out of the config,
// so it is stored the same way the API reports it.
type emptyIfUnset struct{}

func (emptyIfUnset) Description(context.Context) string {
	return "An unset value is the same as an empty one."
}

func (m emptyIfUnset) MarkdownDescription(ctx context.Context) string { return m.Description(ctx) }

func (emptyIfUnset) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.ConfigValue.IsNull() {
		resp.PlanValue = types.StringValue("")
	}
}

func (emptyIfUnset) PlanModifyList(_ context.Context, req planmodifier.ListRequest, resp *planmodifier.ListResponse) {
	if req.ConfigValue.IsNull() {
		resp.PlanValue = types.ListValueMust(types.StringType, nil)
	}
}

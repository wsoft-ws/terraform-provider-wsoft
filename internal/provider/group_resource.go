package provider

import (
	"context"
	"errors"
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.ResourceWithConfigure     = (*groupResource)(nil)
	_ resource.ResourceWithModifyPlan    = (*groupResource)(nil)
	_ resource.ResourceWithImportState   = (*groupResource)(nil)
	_ datasource.DataSourceWithConfigure = (*groupDataSource)(nil)
)

var groupIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

type groupModel struct {
	ID          types.String `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	Description types.String `tfsdk:"description"`
	ParentID    types.String `tfsdk:"parent_id"`
	Path        types.String `tfsdk:"path"`
}

func (m *groupModel) apply(g *group) {
	m.ID = types.StringValue(g.ID)
	m.Name = types.StringValue(g.Name)
	m.Description = types.StringValue(g.Description)
	m.Path = types.StringValue(g.Path)
	m.ParentID = types.StringNull()
	if g.ParentGroupID != "" {
		m.ParentID = types.StringValue(g.ParentGroupID)
	}
}

func providerClient(data any) (*apiClient, error) {
	if data == nil {
		return nil, nil
	}
	c, ok := data.(*apiClient)
	if !ok {
		return nil, fmt.Errorf("unexpected provider data %T", data)
	}
	return c, nil
}

// --- resource ---

type groupResource struct{ api *apiClient }

func newGroupResource() resource.Resource { return &groupResource{} }

func (r *groupResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_group"
}

func (r *groupResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	resp.Schema = schema.Schema{
		Description: "A group. Needs a group access token with wsoft:group:write; it can manage its own group (import it) and create groups under it. New top-level groups are made in the WSOFT account settings.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, PlanModifiers: keep, Description: "The group ID."},
			"name": schema.StringAttribute{
				Required: true, PlanModifiers: replace,
				Description: "The name under its parent (letters, digits, - and _). Changing it replaces the group.",
			},
			"description": schema.StringAttribute{
				Optional: true, Computed: true, Default: stringdefault.StaticString(""),
				Description: "The description.",
			},
			"parent_id": schema.StringAttribute{
				Optional: true, PlanModifiers: replace,
				Description: "The parent group. Leave it out for a top-level group. Changing it replaces the group.",
			},
			"path": schema.StringAttribute{Computed: true, PlanModifiers: keep, Description: `The full path, e.g. "wsoft/design".`},
		},
	}
}

func (r *groupResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, err := providerClient(req.ProviderData)
	if err != nil {
		resp.Diagnostics.AddError("Unexpected provider data", err.Error())
	}
	r.api = c
}

// ModifyPlan stops, at plan time, a plan that would create a top-level group:
// an access token cannot, and a replacement would delete the old group first.
// Managing an imported top-level group in place stays allowed.
func (r *groupResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return // destroy
	}
	var plan groupModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || !plan.ParentID.IsNull() || plan.Name.IsUnknown() {
		return
	}
	if !req.State.Raw.IsNull() {
		var state groupModel
		resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
		if state.ParentID.IsNull() && state.Name.Equal(plan.Name) {
			return // the same top-level group, kept in place
		}
	}
	resp.Diagnostics.AddAttributeError(path.Root("parent_id"), "Cannot create a top-level group",
		"An access token cannot create a top-level group, and replacing this group with one would delete it first. "+
			"Set parent_id, or, to manage the token's own group, import it: terraform import <address> <path or id>")
}

func (r *groupResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan groupModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	g, err := r.api.createGroup(ctx, plan.Name.ValueString(), plan.Description.ValueString(), plan.ParentID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Cannot create group", err.Error())
		return
	}
	plan.apply(g)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	resp.Diagnostics.Append(r.api.rememberTokenGroup(ctx, resp.Private)...)
}

func (r *groupResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state groupModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	g, err := r.api.getGroup(ctx, state.ID.ValueString())
	if errors.Is(err, errNotFound) {
		err = r.api.confirmGone(ctx, req.Private)
		if err == nil {
			resp.State.RemoveResource(ctx)
			return
		}
	}
	if err != nil {
		resp.Diagnostics.AddError("Cannot read group", err.Error())
		return
	}
	state.apply(g)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	resp.Diagnostics.Append(r.api.rememberTokenGroup(ctx, resp.Private)...)
}

// Update can only change the description (name and parent replace).
func (r *groupResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan groupModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	g, err := r.api.updateGroup(ctx, plan.ID.ValueString(), plan.Description.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Cannot update group", err.Error())
		return
	}
	plan.apply(g)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	resp.Diagnostics.Append(r.api.rememberTokenGroup(ctx, resp.Private)...)
}

func (r *groupResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state groupModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.api.deleteGroup(ctx, state.ID.ValueString())
	if errors.Is(err, errNotFound) {
		err = r.api.confirmGone(ctx, req.Private)
	}
	if err != nil {
		resp.Diagnostics.AddError("Cannot delete group", err.Error())
	}
}

// ImportState takes a group ID or a path such as "wsoft/design" (or "g/wsoft/design").
func (r *groupResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id := req.ID
	if !groupIDPattern.MatchString(id) {
		g, err := r.api.groupByPath(ctx, id)
		if err != nil {
			resp.Diagnostics.AddError("Cannot find group", err.Error())
			return
		}
		id = g.ID
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
	resp.Diagnostics.Append(r.api.rememberTokenGroup(ctx, resp.Private)...)
}

// --- data source ---

type groupDataSource struct{ api *apiClient }

func newGroupDataSource() datasource.DataSource { return &groupDataSource{} }

func (d *groupDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_group"
}

func (d *groupDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dsschema.Schema{
		Description: "Looks up a group the access token can see, by ID or path.",
		Attributes: map[string]dsschema.Attribute{
			"id":          dsschema.StringAttribute{Optional: true, Computed: true, Description: "The group ID. Set this or path."},
			"path":        dsschema.StringAttribute{Optional: true, Computed: true, Description: `The full path, e.g. "wsoft/design". Set this or id.`},
			"name":        dsschema.StringAttribute{Computed: true, Description: "The name under its parent."},
			"description": dsschema.StringAttribute{Computed: true, Description: "The description."},
			"parent_id":   dsschema.StringAttribute{Computed: true, Description: "The parent group, null for a top-level group."},
		},
	}
}

func (d *groupDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, err := providerClient(req.ProviderData)
	if err != nil {
		resp.Diagnostics.AddError("Unexpected provider data", err.Error())
	}
	d.api = c
}

func (d *groupDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m groupModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var g *group
	var err error
	switch {
	case m.ID.ValueString() != "":
		g, err = d.api.getGroup(ctx, m.ID.ValueString())
	case m.Path.ValueString() != "":
		g, err = d.api.groupByPath(ctx, m.Path.ValueString())
	default:
		resp.Diagnostics.AddError("Missing group", "Set id or path.")
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Cannot find group", err.Error())
		return
	}
	m.apply(g)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

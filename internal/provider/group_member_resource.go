package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.ResourceWithConfigure   = (*groupMemberResource)(nil)
	_ resource.ResourceWithImportState = (*groupMemberResource)(nil)
)

type groupMemberResource struct{ api *apiClient }

func newGroupMemberResource() resource.Resource { return &groupMemberResource{} }

type groupMemberModel struct {
	ID               types.String `tfsdk:"id"`
	GroupID          types.String `tfsdk:"group_id"`
	WsoftAccountName types.String `tfsdk:"wsoft_account_name"`
	Role             types.String `tfsdk:"role"`
	UserID           types.String `tfsdk:"user_id"`
}

func (r *groupMemberResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_group_member"
}

func (r *groupMemberResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keep := stringplanmodifier.UseStateForUnknown()
	replace := stringplanmodifier.RequiresReplace()
	resp.Schema = schema.Schema{
		Description: "A user's membership in a group. Needs a group access token with wsoft:group:members:write, or wsoft:group:members:admin for role = \"admin\".",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true, PlanModifiers: []planmodifier.String{keep},
				Description: "<group_id>/<user_id>.",
			},
			"group_id": schema.StringAttribute{
				Optional: true, Computed: true, PlanModifiers: []planmodifier.String{keep, replace},
				Description: "The group. Defaults to the access token's group; it can only be that group.",
			},
			"wsoft_account_name": schema.StringAttribute{
				Required: true, PlanModifiers: []planmodifier.String{replace},
				Description: "The user's WSOFT account name (case-insensitive).",
			},
			"role": schema.StringAttribute{
				Optional: true, Computed: true, Default: stringdefault.StaticString("member"),
				Validators:  []validator.String{roleValidator{}},
				Description: `"member" (default) or "admin". The token's own issuer cannot be demoted, and the last admin cannot be removed.`,
			},
			"user_id": schema.StringAttribute{
				Computed: true, PlanModifiers: []planmodifier.String{keep},
				Description: "The user's ID.",
			},
		},
	}
}

func (r *groupMemberResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// group returns the configured group, or the token's own.
func (r *groupMemberResource) group(ctx context.Context, v types.String) (string, error) {
	if !v.IsNull() && !v.IsUnknown() && v.ValueString() != "" {
		return v.ValueString(), nil
	}
	g, err := r.api.tokenGroup(ctx)
	if err == nil && g == "" {
		err = fmt.Errorf("the access token is not for a group; issue one for the group to manage its members")
	}
	return g, err
}

// roleValidator rejects an unknown role at plan time, before a replacement
// could remove the old membership.
type roleValidator struct{}

func (roleValidator) Description(context.Context) string { return `"member" or "admin"` }

func (v roleValidator) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (roleValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if err := validRole(req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid role", err.Error())
	}
}

func validRole(role string) error {
	if role != "member" && role != "admin" {
		return fmt.Errorf(`role must be "member" or "admin", got %q`, role)
	}
	return nil
}

// refresh reads m's membership into m. It reports false when the user is not
// a member. A known user_id identifies the user; otherwise the name does.
func (r *groupMemberResource) refresh(ctx context.Context, m *groupMemberModel) (bool, error) {
	members, err := r.api.listMembers(ctx, m.GroupID.ValueString())
	if err != nil {
		return false, err
	}
	for _, mem := range members {
		if (m.UserID.ValueString() != "" && mem.UserID == m.UserID.ValueString()) ||
			(m.UserID.ValueString() == "" && strings.EqualFold(mem.WsoftAccountName, m.WsoftAccountName.ValueString())) {
			m.UserID = types.StringValue(mem.UserID)
			m.ID = types.StringValue(m.GroupID.ValueString() + "/" + mem.UserID)
			m.Role = types.StringValue(mem.Role)
			// Keep the spelling in the config: the name is case-insensitive.
			if !strings.EqualFold(m.WsoftAccountName.ValueString(), mem.WsoftAccountName) {
				m.WsoftAccountName = types.StringValue(mem.WsoftAccountName)
			}
			return true, nil
		}
	}
	return false, nil
}

func (r *groupMemberResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan groupMemberModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	group, err := r.group(ctx, plan.GroupID)
	if err != nil {
		resp.Diagnostics.AddError("Cannot find the group", err.Error())
		return
	}
	plan.GroupID = types.StringValue(group)
	which := "members"
	if plan.Role.ValueString() == "admin" {
		which = "admins"
	}
	if err := r.api.memberChange(ctx, http.MethodPost, group, which, plan.WsoftAccountName.ValueString()); err != nil {
		resp.Diagnostics.AddError("Cannot add group member", err.Error())
		return
	}
	plan.UserID = types.StringValue("")
	found, err := r.refresh(ctx, &plan)
	if err == nil && !found {
		err = fmt.Errorf("%s is not listed in the group after being added", plan.WsoftAccountName.ValueString())
	}
	if err != nil {
		resp.Diagnostics.AddError("Cannot read group member", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	resp.Diagnostics.Append(r.api.rememberTokenGroup(ctx, resp.Private)...)
}

func (r *groupMemberResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state groupMemberModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	found, err := r.refresh(ctx, &state)
	// A group deleted outside Terraform takes its members with it.
	if errors.Is(err, errNotFound) {
		err = r.api.confirmGone(ctx, req.Private)
	}
	if !found && err == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Cannot read group member", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	resp.Diagnostics.Append(r.api.rememberTokenGroup(ctx, resp.Private)...)
}

// Update can only change the role (everything else replaces).
func (r *groupMemberResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state groupMemberModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if plan.Role.ValueString() != state.Role.ValueString() {
		method := http.MethodPost // member -> admin
		if plan.Role.ValueString() == "member" {
			method = http.MethodDelete // admin -> member
		}
		if err := r.api.memberChange(ctx, method, state.GroupID.ValueString(), "admins", state.WsoftAccountName.ValueString()); err != nil {
			resp.Diagnostics.AddError("Cannot change the role", err.Error())
			return
		}
	}
	found, err := r.refresh(ctx, &state)
	if err == nil && !found {
		err = fmt.Errorf("%s is no longer in the group", state.WsoftAccountName.ValueString())
	}
	if err != nil {
		resp.Diagnostics.AddError("Cannot read group member", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	resp.Diagnostics.Append(r.api.rememberTokenGroup(ctx, resp.Private)...)
}

func (r *groupMemberResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state groupMemberModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	group, name := state.GroupID.ValueString(), state.WsoftAccountName.ValueString()
	// An admin has to be demoted before leaving the group. A group that is
	// gone (404 with the same token group) has no members left to remove.
	gone := func(err error) error {
		if errors.Is(err, errNotFound) {
			return r.api.confirmGone(ctx, req.Private)
		}
		return err
	}
	if state.Role.ValueString() == "admin" {
		if err := gone(r.api.memberChange(ctx, http.MethodDelete, group, "admins", name)); err != nil {
			resp.Diagnostics.AddError("Cannot demote the admin before removing", err.Error())
			return
		}
	}
	if err := gone(r.api.memberChange(ctx, http.MethodDelete, group, "members", name)); err != nil {
		resp.Diagnostics.AddError("Cannot remove group member", err.Error())
	}
}

// ImportState takes "<group_id>/<wsoft_account_name>", or just the name for
// the access token's group.
func (r *groupMemberResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	group, name, ok := strings.Cut(req.ID, "/")
	if !ok {
		group, name = "", req.ID
	}
	g, err := r.group(ctx, types.StringValue(group))
	if err != nil {
		resp.Diagnostics.AddError("Cannot find the group", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("group_id"), g)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("wsoft_account_name"), name)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("user_id"), "")...)
	resp.Diagnostics.Append(r.api.rememberTokenGroup(ctx, resp.Private)...)
}

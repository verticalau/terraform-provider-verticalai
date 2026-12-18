package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/verticalau/terraform-provider-verticalai/internal/client"
)

type phoneNumberAssignmentResource struct {
	client *client.Client
}

type phoneNumberAssignmentModel struct {
	ID          types.String `tfsdk:"id"`
	Workspace   types.String `tfsdk:"workspace"`
	PhoneNumber types.String `tfsdk:"phone_number"`
	Agent       types.String `tfsdk:"agent"`
	AgentID     types.String `tfsdk:"agent_id"`
}

func NewPhoneNumberAssignmentResource() resource.Resource { return &phoneNumberAssignmentResource{} }

func (r *phoneNumberAssignmentResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_phone_number_assignment"
}

func (r *phoneNumberAssignmentResource) Configure(_ context.Context, req resource.ConfigureRequest, _ *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData)
}

func (r *phoneNumberAssignmentResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Points one of the workspace's phone numbers at an agent, so calls to it reach that agent straight away. The number must already be in the workspace. Destroying this unassigns the number; the workspace keeps it.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The phone number's id.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"workspace":    schema.StringAttribute{MarkdownDescription: "The workspace's slug.", Required: true, PlanModifiers: replace},
			"phone_number": schema.StringAttribute{MarkdownDescription: "The number in E.164 form, such as `+61812345678`.", Required: true, PlanModifiers: replace},
			"agent":        schema.StringAttribute{MarkdownDescription: "The agent's handle, `workspace/agent`.", Required: true, PlanModifiers: replace},
			"agent_id": schema.StringAttribute{
				MarkdownDescription: "The agent's id, as the number records it.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *phoneNumberAssignmentResource) find(ctx context.Context, workspace, number string) (*client.PhoneNumber, error) {
	all, err := r.client.ListPhoneNumbers(ctx, workspace)
	if err != nil {
		return nil, err
	}
	for i := range all {
		if all[i].PhoneNumber == number {
			return &all[i], nil
		}
	}
	return nil, nil
}

func (r *phoneNumberAssignmentResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan phoneNumberAssignmentModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	n, err := r.find(ctx, plan.Workspace.ValueString(), plan.PhoneNumber.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Couldn't list the workspace's numbers", err.Error())
		return
	}
	if n == nil {
		resp.Diagnostics.AddError("Number not found", fmt.Sprintf("%s isn't one of workspace %s's numbers. Buy or move it into the workspace first.", plan.PhoneNumber.ValueString(), plan.Workspace.ValueString()))
		return
	}
	if err := r.client.AssignPhoneNumber(ctx, plan.Workspace.ValueString(), n.ID, plan.Agent.ValueString()); err != nil {
		resp.Diagnostics.AddError("Couldn't assign the number", err.Error())
		return
	}
	after, err := r.find(ctx, plan.Workspace.ValueString(), plan.PhoneNumber.ValueString())
	if err != nil || after == nil || after.AgentID == nil {
		resp.Diagnostics.AddError("Couldn't confirm the assignment", fmt.Sprint(err))
		return
	}
	plan.ID = types.StringValue(n.ID)
	plan.AgentID = types.StringValue(*after.AgentID)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *phoneNumberAssignmentResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state phoneNumberAssignmentModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	n, err := r.find(ctx, state.Workspace.ValueString(), state.PhoneNumber.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Couldn't list the workspace's numbers", err.Error())
		return
	}
	if n == nil || n.AgentID == nil || *n.AgentID != state.AgentID.ValueString() {
		resp.State.RemoveResource(ctx)
		return
	}
	state.ID = types.StringValue(n.ID)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *phoneNumberAssignmentResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan phoneNumberAssignmentModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *phoneNumberAssignmentResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state phoneNumberAssignmentModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	n, err := r.find(ctx, state.Workspace.ValueString(), state.PhoneNumber.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Couldn't list the workspace's numbers", err.Error())
		return
	}
	if n == nil || n.AgentID == nil || *n.AgentID != state.AgentID.ValueString() {
		return
	}
	if err := r.client.UnassignPhoneNumber(ctx, state.Workspace.ValueString(), n.ID); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Couldn't unassign the number", err.Error())
	}
}

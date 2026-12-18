package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/verticalau/terraform-provider-verticalai/internal/client"
)

type agentSecretResource struct {
	client *client.Client
}

type agentSecretModel struct {
	ID             types.String `tfsdk:"id"`
	Agent          types.String `tfsdk:"agent"`
	Name           types.String `tfsdk:"name"`
	Value          types.String `tfsdk:"value"`
	ValueWO        types.String `tfsdk:"value_wo"`
	ValueWOVersion types.String `tfsdk:"value_wo_version"`
}

func NewAgentSecretResource() resource.Resource { return &agentSecretResource{} }

func (r *agentSecretResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_agent_secret"
}

func (r *agentSecretResource) Configure(_ context.Context, req resource.ConfigureRequest, _ *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData)
}

func (r *agentSecretResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A secret `{{variable}}` on an agent, such as an API key its HTTP tools send. The platform never returns the value, so Terraform can't see a change made in the app. " +
			"Use `value_wo` on Terraform 1.11 or later so the value never reaches the state file, and change `value_wo_version` to send a new one. " +
			"The secret lands on the agent's draft: publish the agent to put it live.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"agent": schema.StringAttribute{
				MarkdownDescription: "The agent's handle, `workspace/agent`.",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "The variable's name, as the prompt and tools write it inside `{{ }}`.",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"value_wo": schema.StringAttribute{
				MarkdownDescription: "The secret, write-only: Terraform sends it and never stores it. Needs Terraform 1.11 or later.",
				Optional:            true,
				Sensitive:           true,
				WriteOnly:           true,
				Validators: []validator.String{
					stringvalidator.ExactlyOneOf(path.MatchRoot("value"), path.MatchRoot("value_wo")),
					stringvalidator.AlsoRequires(path.MatchRoot("value_wo_version")),
				},
			},
			"value_wo_version": schema.StringAttribute{
				MarkdownDescription: "Change this to send `value_wo` again, for example when you rotate the key.",
				Optional:            true,
			},
			"value": schema.StringAttribute{
				MarkdownDescription: "The secret, for Terraform older than 1.11. It's kept in the state file, so prefer `value_wo`.",
				Optional:            true,
				Sensitive:           true,
			},
		},
	}
}

func (r *agentSecretResource) write(ctx context.Context, config agentSecretModel) (client.Handle, error) {
	h, err := client.ParseHandle(config.Agent.ValueString())
	if err != nil {
		return h, err
	}
	if err := r.client.EnsureDraft(ctx, h); err != nil {
		return h, err
	}
	value := config.Value.ValueString()
	if !config.ValueWO.IsNull() {
		value = config.ValueWO.ValueString()
	}
	return h, r.client.SetSecret(ctx, h, config.Name.ValueString(), value)
}

func (r *agentSecretResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan, config agentSecretModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	h, err := r.write(ctx, config)
	if err != nil {
		resp.Diagnostics.AddError("Couldn't set the secret", err.Error())
		return
	}
	plan.ID = types.StringValue(h.String() + "/" + plan.Name.ValueString())
	plan.ValueWO = types.StringNull()
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *agentSecretResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state agentSecretModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	h, err := client.ParseHandle(state.Agent.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Bad agent handle", err.Error())
		return
	}
	spec, err := r.client.GetSpec(ctx, h, "")
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Couldn't read the agent", err.Error())
		return
	}
	for _, s := range spec.Secrets {
		if s.Name == state.Name.ValueString() && s.HasValue {
			return
		}
	}
	resp.State.RemoveResource(ctx)
}

func (r *agentSecretResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state, config agentSecretModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	changed := !plan.Value.Equal(state.Value) || !plan.ValueWOVersion.Equal(state.ValueWOVersion)
	if changed {
		if _, err := r.write(ctx, config); err != nil {
			resp.Diagnostics.AddError("Couldn't set the secret", err.Error())
			return
		}
	}
	plan.ID = state.ID
	plan.ValueWO = types.StringNull()
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *agentSecretResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state agentSecretModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	h, err := client.ParseHandle(state.Agent.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Bad agent handle", err.Error())
		return
	}
	if err := r.client.EnsureDraft(ctx, h); err != nil {
		if client.IsNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Couldn't open a draft to remove the secret", err.Error())
		return
	}
	if err := r.client.DeleteVariable(ctx, h, state.Name.ValueString()); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Couldn't remove the secret", err.Error())
	}
}

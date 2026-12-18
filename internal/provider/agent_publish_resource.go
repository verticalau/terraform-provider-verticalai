package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/verticalau/terraform-provider-verticalai/internal/client"
)

type agentPublishResource struct {
	client *client.Client
}

type agentPublishModel struct {
	ID            types.String `tfsdk:"id"`
	Agent         types.String `tfsdk:"agent"`
	Triggers      types.Map    `tfsdk:"triggers"`
	AllowUntested types.Bool   `tfsdk:"allow_untested"`
	Version       types.Int64  `tfsdk:"version"`
}

func NewAgentPublishResource() resource.Resource { return &agentPublishResource{} }

func (r *agentPublishResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_agent_publish"
}

func (r *agentPublishResource) Configure(_ context.Context, req resource.ConfigureRequest, _ *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData)
}

func (r *agentPublishResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Publishes an agent's draft, so the next call uses it. This is the only resource that changes what callers get.\n\n" +
			"It publishes when it's created and again whenever `triggers` change. It also publishes on the next apply if someone leaves an unpublished draft on the agent, in the app or through Terraform. " +
			"The platform checks the draft first: it refuses a draft with validation errors, and a draft whose tests haven't passed on this version unless `allow_untested` is true. " +
			"Destroying it unpublishes nothing.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"agent": schema.StringAttribute{
				MarkdownDescription: "The agent's handle, `workspace/agent`. Use `verticalai_agent.<name>.id`.",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"triggers": schema.MapAttribute{
				MarkdownDescription: "Any change to these values publishes again. Put `verticalai_agent.<name>.revision` here, and the ids or versions of the secrets, tests and knowledge that should ship with it.",
				Optional:            true,
				ElementType:         types.StringType,
				PlanModifiers:       []planmodifier.Map{mapplanmodifier.RequiresReplace()},
			},
			"allow_untested": schema.BoolAttribute{
				MarkdownDescription: "Publish even when the agent's tests haven't all passed on this version. Defaults to `false`, so the platform refuses until they have. Run them in the app, through the MCP, or with your own pipeline step first.",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
			},
			"version": schema.Int64Attribute{
				MarkdownDescription: "The version number that's live.",
				Computed:            true,
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *agentPublishResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan agentPublishModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	h, err := client.ParseHandle(plan.Agent.ValueString())
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("agent"), "Bad agent handle", err.Error())
		return
	}
	current, err := r.client.GetSpec(ctx, h, "")
	if err != nil {
		resp.Diagnostics.AddError("Couldn't read the agent", err.Error())
		return
	}
	version := current.Version.Number
	if !current.Version.IsPublished {
		res, err := r.client.Publish(ctx, h, plan.AllowUntested.ValueBool())
		if err != nil {
			resp.Diagnostics.AddError("The platform refused to publish the agent", publishHint(err))
			return
		}
		if res.Version != nil && res.Version.Number > 0 {
			version = res.Version.Number
		}
	}
	plan.ID = types.StringValue(fmt.Sprintf("%s@%d", h.String(), version))
	plan.Version = types.Int64Value(version)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func publishHint(err error) string {
	switch {
	case client.HasCode(err, "suite_not_green"):
		return err.Error() + "\n\nThe agent's tests haven't all passed on this version. Run them first, or set allow_untested = true to publish anyway."
	default:
		return err.Error()
	}
}

func (r *agentPublishResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state agentPublishModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	h, err := client.ParseHandle(state.Agent.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Bad agent handle", err.Error())
		return
	}
	current, err := r.client.GetSpec(ctx, h, "")
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Couldn't read the agent", err.Error())
		return
	}
	if !current.Version.IsPublished {
		resp.State.RemoveResource(ctx)
		return
	}
	state.Version = types.Int64Value(current.Version.Number)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *agentPublishResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state agentPublishModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = state.ID
	plan.Version = state.Version
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *agentPublishResource) Delete(context.Context, resource.DeleteRequest, *resource.DeleteResponse) {
}

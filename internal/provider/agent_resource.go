package provider

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/verticalau/terraform-provider-verticalai/internal/client"
)

const importingKey = "importing"

var (
	_ resource.ResourceWithConfigure      = (*agentResource)(nil)
	_ resource.ResourceWithImportState    = (*agentResource)(nil)
	_ resource.ResourceWithModifyPlan     = (*agentResource)(nil)
	_ resource.ResourceWithValidateConfig = (*agentResource)(nil)
)

type agentResource struct {
	client *client.Client
}

func NewAgentResource() resource.Resource { return &agentResource{} }

func (r *agentResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_agent"
}

func (r *agentResource) Configure(_ context.Context, req resource.ConfigureRequest, _ *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData)
}

func jsonAttr(desc string) schema.StringAttribute {
	return schema.StringAttribute{MarkdownDescription: desc, Optional: true, CustomType: jsontypes.NormalizedType{}}
}

func (r *agentResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A voice or text agent. Every change lands on the agent's draft and goes live only when a `verticalai_agent_publish` publishes it.\n\n" +
			"Terraform manages only the fields you set. A field you leave out keeps whatever it has in the app, and removing a field from your configuration stops Terraform managing it without changing the agent. " +
			"Lists (`builtin_tools`, `http_tools`, `variables`, `knowledge`) are authoritative: an item that isn't in your configuration is removed from the draft.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The agent's handle, `workspace/agent`.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"workspace": schema.StringAttribute{
				MarkdownDescription: "The workspace's slug. Changing it creates a new agent.",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "The agent's name. Its slug comes from the first name and stays the same when you rename it.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"slug": schema.StringAttribute{
				MarkdownDescription: "The agent's slug, the second half of its handle.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"description":        schema.StringAttribute{MarkdownDescription: "A short note on what the agent is for. Callers never hear it.", Optional: true},
			"system_prompt":      schema.StringAttribute{MarkdownDescription: "The system prompt. The guide at https://docs.verticalai.com.au/docs/build/writing-prompts says how to write one.", Optional: true},
			"greeting":           schema.StringAttribute{MarkdownDescription: "The first thing the agent says when a call connects, word for word.", Optional: true},
			"returning_greeting": schema.StringAttribute{MarkdownDescription: "The greeting for a caller the agent remembers.", Optional: true},
			"outbound_greeting":  schema.StringAttribute{MarkdownDescription: "The opener when the agent places the call.", Optional: true},
			"channels": schema.ListAttribute{
				MarkdownDescription: "Where the agent works: `voice`, `text` or both.",
				Optional:            true,
				ElementType:         types.StringType,
				Validators: []validator.List{
					listvalidator.SizeAtLeast(1),
					listvalidator.UniqueValues(),
					listvalidator.ValueStringsAre(stringvalidator.OneOf("voice", "text")),
				},
			},
			"timezone":      schema.StringAttribute{MarkdownDescription: "The agent's IANA time zone, such as `Australia/Perth`. It decides answering hours and the times the agent reads out.", Optional: true},
			"model":         schema.StringAttribute{MarkdownDescription: "The language model's id. Leave it out to keep the platform default.", Optional: true},
			"voice":         jsonAttr("The voice, as JSON: `jsonencode({ ... })`, in the shape `verticalai_agent` data source's `spec` shows under `voice`. Only the keys you set are managed."),
			"settings":      jsonAttr("Agent settings as JSON: disclosures, recording, privacy and retention. Only the keys you set are managed."),
			"builtin_tools": jsonAttr("The built-in tools, as a JSON list of objects with a `name` (`end_call`, `transfer_to_human` and so on) and their settings. Authoritative: a built-in tool not in the list is removed."),
			"http_tools":    jsonAttr("HTTP tools, as a JSON list of objects with a `name`, `description`, `method`, `url` and the rest. Authoritative: an HTTP tool not in the list is removed."),
			"variables": schema.MapAttribute{
				MarkdownDescription: "Plain `{{variables}}` the prompt and tools read, by name. Keep keys and passwords in `verticalai_agent_secret`, which this list never touches.",
				Optional:            true,
				ElementType:         types.StringType,
			},
			"knowledge": schema.ListNestedAttribute{
				MarkdownDescription: "Knowledge the agent searches during a call. Each source has a `name` and either `text` or a `url` to read. Files uploaded in the app are left alone.",
				Optional:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{Required: true, MarkdownDescription: "The source's name, unique on the agent."},
						"text": schema.StringAttribute{Optional: true, MarkdownDescription: "The text itself."},
						"url":  schema.StringAttribute{Optional: true, MarkdownDescription: "A page to read."},
					},
				},
			},
			"spec": jsonAttr("Any other spec fields, as a JSON object keyed as the API names them: `answeringHours`, `callHandling`, `turnTaking`, `postCallAnalysis`, `workflow` and the rest. Objects merge key by key and lists are authoritative. Fields with their own attribute above can't appear here."),
			"deletion_mode": schema.StringAttribute{
				MarkdownDescription: "What `terraform destroy` does: `archive` (the default) archives the agent, and it can be restored in the app; `delete` archives it and then deletes it for good.",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("archive"),
				Validators:          []validator.String{stringvalidator.OneOf("archive", "delete")},
			},
			"revision": schema.StringAttribute{
				MarkdownDescription: "A hash of everything this resource manages. Pass it to `verticalai_agent_publish.triggers` so a change republishes the agent.",
				Computed:            true,
			},
		},
	}
}

func (r *agentResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var m agentModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if v, ok, err := jsonValue(m.Spec); err == nil && ok {
		obj, isObj := v.(map[string]any)
		if !isObj {
			resp.Diagnostics.AddAttributeError(path.Root("spec"), "spec must be a JSON object", "Pass it as jsonencode({ field = value }).")
			return
		}
		for k := range obj {
			if attr, typed := typedSpecKeys[k]; typed {
				resp.Diagnostics.AddAttributeError(path.Root("spec"), "Field set twice", fmt.Sprintf("Set %q with the %s attribute, not inside spec.", k, attr))
			}
		}
	}
	for _, f := range listFields {
		if v, ok, err := jsonValue(*f.get(&m)); err == nil && ok {
			if _, isList := v.([]any); !isList {
				resp.Diagnostics.AddError("Expected a JSON list", fmt.Sprintf("%s must be a JSON list of tool objects.", typedSpecKeys[f.key]))
			}
		}
	}
	for _, f := range objectFields {
		if v, ok, err := jsonValue(*f.get(&m)); err == nil && ok {
			if _, isObj := v.(map[string]any); !isObj {
				resp.Diagnostics.AddError("Expected a JSON object", fmt.Sprintf("%s must be a JSON object.", typedSpecKeys[f.key]))
			}
		}
	}
	items, d := m.knowledgeItems(ctx)
	resp.Diagnostics.Append(d...)
	for i, it := range items {
		if it.Text.IsUnknown() || it.URL.IsUnknown() {
			continue
		}
		if it.Text.IsNull() == it.URL.IsNull() {
			resp.Diagnostics.AddAttributeError(path.Root("knowledge").AtListIndex(i), "Give text or url", "Each knowledge source needs exactly one of text or url.")
		}
	}
}

func (r *agentResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	var plan agentModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	rev, d := plan.revision(ctx)
	resp.Diagnostics.Append(d...)
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("revision"), rev)...)
}

func (r *agentResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan agentModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	in := client.CreateAgentInput{Name: plan.Name.ValueString()}
	if !plan.Description.IsNull() {
		in.Description = plan.Description.ValueStringPointer()
	}
	if !plan.SystemPrompt.IsNull() {
		in.SystemPrompt = plan.SystemPrompt.ValueStringPointer()
	}
	if !plan.Timezone.IsNull() {
		in.Timezone = plan.Timezone.ValueStringPointer()
	}
	if !plan.Channels.IsNull() {
		var ch []string
		resp.Diagnostics.Append(plan.Channels.ElementsAs(ctx, &ch, false)...)
		in.Channel = channelFor(ch)
	}
	created, err := r.client.CreateAgent(ctx, plan.Workspace.ValueString(), in)
	if err != nil {
		resp.Diagnostics.AddError("Couldn't create the agent", err.Error())
		return
	}
	slug := created.Slug
	if slug == "" {
		if h, perr := client.ParseHandle(created.Agent); perr == nil {
			slug = h.Agent
		}
	}
	h := client.Handle{Workspace: plan.Workspace.ValueString(), Agent: slug}
	plan.ID = types.StringValue(h.String())
	plan.Slug = types.StringValue(slug)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.apply(ctx, h, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *agentResource) apply(ctx context.Context, h client.Handle, plan *agentModel) (diags diag.Diagnostics) {
	current, err := r.client.GetSpec(ctx, h, "")
	if err != nil {
		diags.AddError("Couldn't read the agent", err.Error())
		return diags
	}
	parts, d := plan.buildSpec(ctx, current.Spec)
	diags.Append(d...)
	if diags.HasError() {
		return diags
	}
	if len(parts.merge) > 0 {
		res, err := r.client.ApplySpec(ctx, h, parts.merge, false)
		if err != nil {
			diags.AddError("Couldn't update the agent's draft", err.Error())
			return diags
		}
		warnValidation(&diags, res)
	}
	if len(parts.replace) > 0 {
		res, err := r.client.ApplySpec(ctx, h, parts.replace, true)
		if err != nil {
			diags.AddError("Couldn't update the agent's tools, variables or knowledge", err.Error())
			return diags
		}
		warnValidation(&diags, res)
	}
	return diags
}

func warnValidation(diags *diag.Diagnostics, res *client.ApplyResult) {
	if res == nil || res.ErrorCount == 0 {
		return
	}
	detail, _ := json.MarshalIndent(res.Diagnostics, "", "  ")
	diags.AddWarning(
		"The agent's draft has validation errors",
		fmt.Sprintf("%s\n\nThe draft saved, but publishing will refuse it until they're fixed.\n\n%s", res.Summary, detail),
	)
}

func (r *agentResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state agentModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	h, err := client.ParseHandle(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Bad agent id", err.Error())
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
	flag, d := req.Private.GetKey(ctx, importingKey)
	resp.Diagnostics.Append(d...)
	importing := len(flag) > 0
	state.Workspace = types.StringValue(h.Workspace)
	state.Slug = types.StringValue(h.Agent)
	if state.DeletionMode.IsNull() {
		state.DeletionMode = types.StringValue("archive")
	}
	resp.Diagnostics.Append(state.refresh(ctx, spec.Spec, importing)...)
	if importing {
		rev, d := state.revision(ctx)
		resp.Diagnostics.Append(d...)
		state.Revision = rev
		resp.Diagnostics.Append(resp.Private.SetKey(ctx, importingKey, nil)...)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *agentResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan agentModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	h, err := client.ParseHandle(plan.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Bad agent id", err.Error())
		return
	}
	resp.Diagnostics.Append(r.apply(ctx, h, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *agentResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state agentModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	h, err := client.ParseHandle(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Bad agent id", err.Error())
		return
	}
	if err := r.client.ArchiveAgent(ctx, h); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Couldn't archive the agent", err.Error())
		return
	}
	if state.DeletionMode.ValueString() == "delete" {
		if err := r.client.DeleteAgentPermanently(ctx, h); err != nil && !client.IsNotFound(err) {
			resp.Diagnostics.AddError("Archived the agent but couldn't delete it", err.Error())
		}
	}
}

func (r *agentResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	h, err := client.ParseHandle(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Bad import id", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), h.String())...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("workspace"), h.Workspace)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("slug"), h.Agent)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("deletion_mode"), "archive")...)
	resp.Diagnostics.Append(resp.Private.SetKey(ctx, importingKey, []byte("1"))...)
}

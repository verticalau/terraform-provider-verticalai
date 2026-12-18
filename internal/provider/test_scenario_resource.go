package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/verticalau/terraform-provider-verticalai/internal/client"
)

type testScenarioResource struct {
	client *client.Client
}

type testScenarioModel struct {
	ID               types.String         `tfsdk:"id"`
	Agent            types.String         `tfsdk:"agent"`
	Name             types.String         `tfsdk:"name"`
	Description      types.String         `tfsdk:"description"`
	Instructions     types.String         `tfsdk:"instructions"`
	FirstMessage     types.String         `tfsdk:"first_message"`
	ExpectedOutcome  types.String         `tfsdk:"expected_outcome"`
	ConnectionMode   types.String         `tfsdk:"connection_mode"`
	ToolMode         types.String         `tfsdk:"tool_mode"`
	AgentSpeaksFirst types.Bool           `tfsdk:"agent_speaks_first"`
	MaxCallDuration  types.Int64          `tfsdk:"max_call_duration"`
	Language         types.String         `tfsdk:"language"`
	Folder           types.String         `tfsdk:"folder"`
	Tags             types.List           `tfsdk:"tags"`
	Rubrics          types.List           `tfsdk:"rubrics"`
	Assertions       jsontypes.Normalized `tfsdk:"assertions"`
	WorkflowChecks   jsontypes.Normalized `tfsdk:"workflow_checks"`
	CallSetup        jsontypes.Normalized `tfsdk:"call_setup"`
}

func NewTestScenarioResource() resource.Resource { return &testScenarioResource{} }

func (r *testScenarioResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_test_scenario"
}

func (r *testScenarioResource) Configure(_ context.Context, req resource.ConfigureRequest, _ *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData)
}

func (r *testScenarioResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A test for an agent: a simulated caller the platform plays against the agent and grades. Terraform creates and edits the test; it doesn't run it. " +
			"The guide at https://docs.verticalai.com.au/docs/operate/testing-an-agent says how to write a good one.",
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
			"name":             schema.StringAttribute{MarkdownDescription: "A short label, unique on the agent.", Required: true},
			"instructions":     schema.StringAttribute{MarkdownDescription: "The caller's brief: who they are, what they want and how they behave.", Required: true},
			"description":      schema.StringAttribute{MarkdownDescription: "What the test checks, for people reading the list.", Optional: true},
			"first_message":    schema.StringAttribute{MarkdownDescription: "The caller's opening line.", Optional: true},
			"expected_outcome": schema.StringAttribute{MarkdownDescription: "What a pass looks like, for the grader.", Optional: true},
			"connection_mode": schema.StringAttribute{
				MarkdownDescription: "`text` (no audio, fast and cheap), `bridge` (real audio) or `phone` (rings the agent's number).",
				Optional:            true,
				Validators:          []validator.String{stringvalidator.OneOf("text", "bridge", "phone")},
			},
			"tool_mode": schema.StringAttribute{
				MarkdownDescription: "`mock` answers HTTP tools from their mocks. `real` calls the live API.",
				Optional:            true,
				Validators:          []validator.String{stringvalidator.OneOf("mock", "real")},
			},
			"agent_speaks_first": schema.BoolAttribute{MarkdownDescription: "Set `false` for the caller to open.", Optional: true},
			"max_call_duration":  schema.Int64Attribute{MarkdownDescription: "The longest the test call may run, in seconds.", Optional: true},
			"language":           schema.StringAttribute{MarkdownDescription: "The caller's language, such as `en`.", Optional: true},
			"folder":             schema.StringAttribute{MarkdownDescription: "The folder the test sits in.", Optional: true},
			"tags": schema.ListAttribute{
				MarkdownDescription: "Labels for filtering tests.",
				Optional:            true,
				ElementType:         types.StringType,
			},
			"rubrics": schema.ListAttribute{
				MarkdownDescription: "Yes-or-no questions the grader answers about the call, each written so yes is a pass.",
				Optional:            true,
				ElementType:         types.StringType,
			},
			"assertions":      jsonAttrScenario("Checks on the agent's tool calls, as a JSON list: `[{ type = \"tool_called\", tool = \"end_call\" }]`."),
			"workflow_checks": jsonAttrScenario("Checks on the agent's pre-call, hang-up and post-call functions, as a JSON list."),
			"call_setup":      jsonAttrScenario("How the call starts, as a JSON object: inbound from a caller number, a lead callback or a campaign call."),
		},
	}
}

func jsonAttrScenario(desc string) schema.StringAttribute {
	return schema.StringAttribute{MarkdownDescription: desc, Optional: true, CustomType: jsontypes.NormalizedType{}}
}

type scenarioField struct {
	key string
	str func(*testScenarioModel) *types.String
}

var scenarioStrings = []scenarioField{
	{"name", func(m *testScenarioModel) *types.String { return &m.Name }},
	{"instructions", func(m *testScenarioModel) *types.String { return &m.Instructions }},
	{"description", func(m *testScenarioModel) *types.String { return &m.Description }},
	{"firstMessage", func(m *testScenarioModel) *types.String { return &m.FirstMessage }},
	{"expectedOutcomePrompt", func(m *testScenarioModel) *types.String { return &m.ExpectedOutcome }},
	{"connectionMode", func(m *testScenarioModel) *types.String { return &m.ConnectionMode }},
	{"toolMode", func(m *testScenarioModel) *types.String { return &m.ToolMode }},
	{"language", func(m *testScenarioModel) *types.String { return &m.Language }},
	{"folder", func(m *testScenarioModel) *types.String { return &m.Folder }},
}

var scenarioJSON = []struct {
	key string
	get func(*testScenarioModel) *jsontypes.Normalized
}{
	{"assertions", func(m *testScenarioModel) *jsontypes.Normalized { return &m.Assertions }},
	{"workflowChecks", func(m *testScenarioModel) *jsontypes.Normalized { return &m.WorkflowChecks }},
	{"callSetup", func(m *testScenarioModel) *jsontypes.Normalized { return &m.CallSetup }},
}

func (m *testScenarioModel) body(ctx context.Context, prior *testScenarioModel) (map[string]any, diag.Diagnostics) {
	var diags diag.Diagnostics
	out := map[string]any{}
	for _, f := range scenarioStrings {
		v := f.str(m)
		if !v.IsNull() {
			out[f.key] = v.ValueString()
		} else if prior != nil && !f.str(prior).IsNull() && f.key != "name" && f.key != "instructions" {
			out[f.key] = nil
		}
	}
	if !m.AgentSpeaksFirst.IsNull() {
		out["agentSpeaksFirst"] = m.AgentSpeaksFirst.ValueBool()
	}
	if !m.MaxCallDuration.IsNull() {
		out["maxCallDurationS"] = m.MaxCallDuration.ValueInt64()
	}
	if !m.Tags.IsNull() {
		var tags []string
		diags.Append(m.Tags.ElementsAs(ctx, &tags, false)...)
		out["tags"] = tags
	}
	if !m.Rubrics.IsNull() {
		var qs []string
		diags.Append(m.Rubrics.ElementsAs(ctx, &qs, false)...)
		rubrics := []map[string]string{}
		for _, q := range qs {
			rubrics = append(rubrics, map[string]string{"question": q})
		}
		out["rubrics"] = rubrics
	}
	for _, f := range scenarioJSON {
		v, ok, err := jsonValue(*f.get(m))
		if err != nil {
			diags.AddError("Invalid JSON", fmt.Sprintf("%s: %s", f.key, err))
		} else if ok {
			out[f.key] = v
		}
	}
	return out, diags
}

func (m *testScenarioModel) refresh(ctx context.Context, s client.Scenario) diag.Diagnostics {
	var diags diag.Diagnostics
	for _, f := range scenarioStrings {
		v := f.str(m)
		got, present := s[f.key]
		if v.IsNull() && f.key != "name" && f.key != "instructions" {
			continue
		}
		if str, ok := got.(string); ok && present {
			*v = types.StringValue(str)
		}
	}
	if !m.AgentSpeaksFirst.IsNull() {
		if b, ok := s["agentSpeaksFirst"].(bool); ok {
			m.AgentSpeaksFirst = types.BoolValue(b)
		}
	}
	if !m.MaxCallDuration.IsNull() {
		if n, ok := s["maxCallDurationS"].(float64); ok {
			m.MaxCallDuration = types.Int64Value(int64(n))
		}
	}
	if !m.Tags.IsNull() {
		tags := []string{}
		for _, t := range listOf(s["tags"]) {
			if str, ok := t.(string); ok {
				tags = append(tags, str)
			}
		}
		lv, d := types.ListValueFrom(ctx, types.StringType, tags)
		diags.Append(d...)
		m.Tags = lv
	}
	if !m.Rubrics.IsNull() {
		qs := []string{}
		for _, it := range listOf(s["rubrics"]) {
			if r, ok := it.(map[string]any); ok {
				if q, ok := r["question"].(string); ok {
					qs = append(qs, q)
				}
			}
		}
		lv, d := types.ListValueFrom(ctx, types.StringType, qs)
		diags.Append(d...)
		m.Rubrics = lv
	}
	for _, f := range scenarioJSON {
		got, present := s[f.key]
		*f.get(m) = refreshJSON(*f.get(m), got, present)
	}
	return diags
}

func (r *testScenarioResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan testScenarioModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	h, err := client.ParseHandle(plan.Agent.ValueString())
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("agent"), "Bad agent handle", err.Error())
		return
	}
	body, d := plan.body(ctx, nil)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := r.client.CreateScenario(ctx, h, body)
	if err != nil {
		resp.Diagnostics.AddError("Couldn't create the test", err.Error())
		return
	}
	plan.ID = types.StringValue(id)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *testScenarioResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state testScenarioModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	h, err := client.ParseHandle(state.Agent.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Bad agent handle", err.Error())
		return
	}
	s, err := r.client.GetScenario(ctx, h, state.ID.ValueString())
	if client.IsNotFound(err) || (err == nil && s == nil) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Couldn't read the test", err.Error())
		return
	}
	resp.Diagnostics.Append(state.refresh(ctx, s)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *testScenarioResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state testScenarioModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	h, err := client.ParseHandle(plan.Agent.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Bad agent handle", err.Error())
		return
	}
	body, d := plan.body(ctx, &state)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.UpdateScenario(ctx, h, state.ID.ValueString(), body); err != nil {
		resp.Diagnostics.AddError("Couldn't update the test", err.Error())
		return
	}
	plan.ID = state.ID
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *testScenarioResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state testScenarioModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	h, err := client.ParseHandle(state.Agent.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Bad agent handle", err.Error())
		return
	}
	if err := r.client.DeleteScenario(ctx, h, state.ID.ValueString()); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Couldn't delete the test", err.Error())
	}
}

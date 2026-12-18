package provider

import (
	"context"
	"encoding/json"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/verticalau/terraform-provider-verticalai/internal/client"
)

type workspaceDataSource struct {
	client *client.Client
}

type workspaceDataModel struct {
	Slug   types.String `tfsdk:"slug"`
	ID     types.String `tfsdk:"id"`
	Name   types.String `tfsdk:"name"`
	Counts types.Map    `tfsdk:"counts"`
}

func NewWorkspaceDataSource() datasource.DataSource { return &workspaceDataSource{} }

func (d *workspaceDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workspace"
}

func (d *workspaceDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, _ *datasource.ConfigureResponse) {
	d.client = clientFrom(req.ProviderData)
}

func (d *workspaceDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Reads a workspace the credentials can reach.",
		Attributes: map[string]schema.Attribute{
			"slug":   schema.StringAttribute{MarkdownDescription: "The workspace's slug.", Required: true},
			"id":     schema.StringAttribute{MarkdownDescription: "The workspace's id.", Computed: true},
			"name":   schema.StringAttribute{MarkdownDescription: "The workspace's name.", Computed: true},
			"counts": schema.MapAttribute{MarkdownDescription: "How many agents, numbers and so on it holds.", Computed: true, ElementType: types.Int64Type},
		},
	}
}

func (d *workspaceDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m workspaceDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	ws, err := d.client.GetWorkspace(ctx, m.Slug.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Couldn't read the workspace", err.Error())
		return
	}
	m.ID = types.StringValue(ws.ID)
	m.Name = types.StringValue(ws.Name)
	counts := map[string]int64{}
	for k, v := range ws.Counts {
		counts[k] = int64(v)
	}
	mv, diags := types.MapValueFrom(ctx, types.Int64Type, counts)
	resp.Diagnostics.Append(diags...)
	m.Counts = mv
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

type agentDataSource struct {
	client *client.Client
}

type agentDataModel struct {
	ID            types.String         `tfsdk:"id"`
	Version       types.String         `tfsdk:"version"`
	Name          types.String         `tfsdk:"name"`
	VersionNumber types.Int64          `tfsdk:"version_number"`
	Published     types.Bool           `tfsdk:"published"`
	Spec          jsontypes.Normalized `tfsdk:"spec"`
	SecretNames   types.List           `tfsdk:"secret_names"`
}

func NewAgentDataSource() datasource.DataSource { return &agentDataSource{} }

func (d *agentDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_agent"
}

func (d *agentDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, _ *datasource.ConfigureResponse) {
	d.client = clientFrom(req.ProviderData)
}

func (d *agentDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Reads an agent's spec: the same shape `verticalai_agent` writes. Use it to copy an agent built in the app into Terraform, or to read one Terraform doesn't manage.",
		Attributes: map[string]schema.Attribute{
			"id":             schema.StringAttribute{MarkdownDescription: "The agent's handle, `workspace/agent`.", Required: true},
			"version":        schema.StringAttribute{MarkdownDescription: "`latest` (the default) reads the draft if there is one. `published` reads what callers get.", Optional: true},
			"name":           schema.StringAttribute{MarkdownDescription: "The agent's name.", Computed: true},
			"version_number": schema.Int64Attribute{MarkdownDescription: "The version read.", Computed: true},
			"published":      schema.BoolAttribute{MarkdownDescription: "Whether that version is live.", Computed: true},
			"spec":           schema.StringAttribute{MarkdownDescription: "The spec as JSON. Read fields with `jsondecode(...)`.", Computed: true, CustomType: jsontypes.NormalizedType{}},
			"secret_names":   schema.ListAttribute{MarkdownDescription: "The secret variables the agent has. Values are never returned.", Computed: true, ElementType: types.StringType},
		},
	}
}

func (d *agentDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m agentDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	h, err := client.ParseHandle(m.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Bad agent handle", err.Error())
		return
	}
	version := ""
	if m.Version.ValueString() == "published" {
		version = "published"
	}
	spec, err := d.client.GetSpec(ctx, h, version)
	if err != nil {
		resp.Diagnostics.AddError("Couldn't read the agent", err.Error())
		return
	}
	if name, ok := spec.Spec["name"].(string); ok {
		m.Name = types.StringValue(name)
	} else {
		m.Name = types.StringNull()
	}
	m.VersionNumber = types.Int64Value(spec.Version.Number)
	m.Published = types.BoolValue(spec.Version.IsPublished)
	b, _ := json.Marshal(spec.Spec)
	m.Spec = jsontypes.NewNormalizedValue(string(b))
	names := []string{}
	for _, s := range spec.Secrets {
		names = append(names, s.Name)
	}
	lv, diags := types.ListValueFrom(ctx, types.StringType, names)
	resp.Diagnostics.Append(diags...)
	m.SecretNames = lv
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

package provider

import (
	"context"
	"os"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/verticalau/terraform-provider-verticalai/internal/client"
)

type VerticalAIProvider struct {
	version string
}

type providerModel struct {
	Token             types.String `tfsdk:"token"`
	BaseURL           types.String `tfsdk:"base_url"`
	GitHubActionsOIDC types.Bool   `tfsdk:"github_actions_oidc"`
}

func New(version string) func() provider.Provider {
	return func() provider.Provider { return &VerticalAIProvider{version: version} }
}

func (p *VerticalAIProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "verticalai"
	resp.Version = p.version
}

func (p *VerticalAIProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manage Vertical AI voice and text agents as code. Authenticate with a personal access token, or from GitHub Actions with the job's own OIDC token.",
		Attributes: map[string]schema.Attribute{
			"token": schema.StringAttribute{
				MarkdownDescription: "A personal access token (`vai_pat_...`) from **Settings > API tokens**. Give it **Edit** access, and **Delete** if Terraform should delete tests, secrets or agents. Defaults to the `VERTICALAI_TOKEN` environment variable.",
				Optional:            true,
				Sensitive:           true,
			},
			"base_url": schema.StringAttribute{
				MarkdownDescription: "The API's origin. Defaults to `VERTICALAI_BASE_URL`, then `https://app.verticalai.com.au`.",
				Optional:            true,
			},
			"github_actions_oidc": schema.BoolAttribute{
				MarkdownDescription: "Sign in with the GitHub Actions job's OIDC token instead of a personal access token. The job needs `permissions: id-token: write`, and the workspace must trust the workflow as a trusted caller. Defaults to `VERTICALAI_GITHUB_ACTIONS_OIDC`.",
				Optional:            true,
			},
		},
	}
}

func (p *VerticalAIProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var cfg providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	baseURL := firstNonEmpty(cfg.BaseURL.ValueString(), os.Getenv("VERTICALAI_BASE_URL"), client.DefaultBaseURL)
	baseURL = strings.TrimRight(baseURL, "/")
	useOIDC := cfg.GitHubActionsOIDC.ValueBool()
	if cfg.GitHubActionsOIDC.IsNull() {
		useOIDC = os.Getenv("VERTICALAI_GITHUB_ACTIONS_OIDC") == "true" || os.Getenv("VERTICALAI_GITHUB_ACTIONS_OIDC") == "1"
	}
	token := firstNonEmpty(cfg.Token.ValueString(), os.Getenv("VERTICALAI_TOKEN"))

	var tokens client.TokenSource
	switch {
	case token != "":
		tokens = client.StaticToken(token)
	case useOIDC:
		tokens = &client.GitHubActionsToken{
			Audience:   baseURL,
			RequestURL: os.Getenv("ACTIONS_ID_TOKEN_REQUEST_URL"),
			Bearer:     os.Getenv("ACTIONS_ID_TOKEN_REQUEST_TOKEN"),
		}
	default:
		resp.Diagnostics.AddError(
			"No Vertical AI credentials",
			"Set VERTICALAI_TOKEN to a personal access token from Settings > API tokens, or set github_actions_oidc = true when running in GitHub Actions.",
		)
		return
	}
	c := client.New(baseURL, tokens, "terraform-provider-verticalai/"+p.version)
	resp.ResourceData = c
	resp.DataSourceData = c
}

func (p *VerticalAIProvider) Resources(context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		NewAgentResource,
		NewAgentPublishResource,
		NewAgentSecretResource,
		NewTestScenarioResource,
		NewPhoneNumberAssignmentResource,
	}
}

func (p *VerticalAIProvider) DataSources(context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		NewWorkspaceDataSource,
		NewAgentDataSource,
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func clientFrom(data any) *client.Client {
	c, _ := data.(*client.Client)
	return c
}

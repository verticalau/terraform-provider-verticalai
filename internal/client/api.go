package client

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

type Handle struct {
	Workspace string
	Agent     string
}

func (h Handle) String() string { return h.Workspace + "/" + h.Agent }

func ParseHandle(s string) (Handle, error) {
	parts := strings.Split(s, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return Handle{}, fmt.Errorf("%q is not an agent handle: write it as workspace-slug/agent-slug", s)
	}
	return Handle{Workspace: parts[0], Agent: parts[1]}, nil
}

func (h Handle) path() string {
	return "/workspaces/" + url.PathEscape(h.Workspace) + "/agents/" + url.PathEscape(h.Agent)
}

type Version struct {
	ID          string `json:"id"`
	Number      int64  `json:"number"`
	IsPublished bool   `json:"isPublished"`
}

type Spec struct {
	Version Version        `json:"version"`
	Spec    map[string]any `json:"spec"`
	Secrets []SecretState  `json:"secrets"`
}

type SecretState struct {
	Name     string `json:"name"`
	HasValue bool   `json:"hasValue"`
}

type Workspace struct {
	Workspace string         `json:"workspace"`
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Counts    map[string]int `json:"counts"`
}

type CreatedAgent struct {
	Agent     string `json:"agent"`
	ID        string `json:"id"`
	Slug      string `json:"slug"`
	Workspace string `json:"workspace"`
}

type CreateAgentInput struct {
	Name         string  `json:"name"`
	Description  *string `json:"description,omitempty"`
	SystemPrompt *string `json:"systemPrompt,omitempty"`
	Channel      string  `json:"channel,omitempty"`
	Timezone     *string `json:"timezone,omitempty"`
}

type ApplyResult struct {
	Summary     string         `json:"summary"`
	Applied     []any          `json:"applied"`
	Version     *Version       `json:"version"`
	ErrorCount  int            `json:"errorCount"`
	Diagnostics map[string]any `json:"diagnostics"`
}

type PublishResult struct {
	Summary string   `json:"summary"`
	Version *Version `json:"version"`
}

func (c *Client) GetWorkspace(ctx context.Context, slug string) (*Workspace, error) {
	var out Workspace
	err := c.Do(ctx, http.MethodGet, "/workspaces/"+url.PathEscape(slug), nil, nil, &out)
	return &out, err
}

func (c *Client) CreateAgent(ctx context.Context, workspace string, in CreateAgentInput) (*CreatedAgent, error) {
	var out CreatedAgent
	err := c.Do(ctx, http.MethodPost, "/workspaces/"+url.PathEscape(workspace)+"/agents", nil, in, &out)
	return &out, err
}

func (c *Client) GetSpec(ctx context.Context, h Handle, version string) (*Spec, error) {
	q := url.Values{}
	if version != "" {
		q.Set("version", version)
	}
	var out Spec
	err := c.Do(ctx, http.MethodGet, h.path()+"/spec", q, nil, &out)
	if err == nil && out.Spec == nil {
		out.Spec = map[string]any{}
	}
	return &out, err
}

func (c *Client) ApplySpec(ctx context.Context, h Handle, spec map[string]any, replace bool) (*ApplyResult, error) {
	body := map[string]any{}
	for k, v := range spec {
		body[k] = v
	}
	body["confirm"] = true
	if replace {
		body["replace"] = true
	}
	var out ApplyResult
	err := c.Do(ctx, http.MethodPatch, h.path(), nil, body, &out)
	return &out, err
}

func (c *Client) ArchiveAgent(ctx context.Context, h Handle) error {
	return c.Do(ctx, http.MethodDelete, h.path(), url.Values{"confirm": {"true"}}, nil, nil)
}

func (c *Client) DeleteAgentPermanently(ctx context.Context, h Handle) error {
	return c.Do(ctx, http.MethodPost, "/operations/permanent_delete_agent", nil, map[string]any{"agent": h.String(), "confirm": true}, nil)
}

func (c *Client) CreateDraft(ctx context.Context, h Handle) error {
	return c.Do(ctx, http.MethodPost, h.path()+"/versions", nil, map[string]any{}, nil)
}

func (c *Client) EnsureDraft(ctx context.Context, h Handle) error {
	spec, err := c.GetSpec(ctx, h, "")
	if err != nil {
		return err
	}
	if !spec.Version.IsPublished {
		return nil
	}
	return c.CreateDraft(ctx, h)
}

func (c *Client) Publish(ctx context.Context, h Handle, acknowledgeSuite bool) (*PublishResult, error) {
	body := map[string]any{"confirm": true}
	if acknowledgeSuite {
		body["acknowledgeSuite"] = true
	}
	var out PublishResult
	err := c.Do(ctx, http.MethodPost, h.path()+"/versions/publish", nil, body, &out)
	return &out, err
}

func (c *Client) SetSecret(ctx context.Context, h Handle, name, value string) error {
	return c.Do(ctx, http.MethodPut, h.path()+"/secrets/"+url.PathEscape(name), nil, map[string]any{"value": value}, nil)
}

func (c *Client) DeleteVariable(ctx context.Context, h Handle, name string) error {
	return c.Do(ctx, http.MethodDelete, h.path()+"/variables/"+url.PathEscape(name), url.Values{"confirm": {"true"}}, nil, nil)
}

type Scenario map[string]any

func (c *Client) CreateScenario(ctx context.Context, h Handle, in map[string]any) (string, error) {
	var out struct {
		ID         string         `json:"id"`
		ScenarioID string         `json:"scenarioId"`
		Scenario   map[string]any `json:"scenario"`
	}
	if err := c.Do(ctx, http.MethodPost, h.path()+"/tests", nil, in, &out); err != nil {
		return "", err
	}
	switch {
	case out.ScenarioID != "":
		return out.ScenarioID, nil
	case out.ID != "":
		return out.ID, nil
	case out.Scenario != nil:
		if id, ok := out.Scenario["id"].(string); ok {
			return id, nil
		}
	}
	return "", fmt.Errorf("the API created the test scenario but returned no id")
}

func (c *Client) GetScenario(ctx context.Context, h Handle, id string) (Scenario, error) {
	var out struct {
		Scenario Scenario `json:"scenario"`
	}
	err := c.Do(ctx, http.MethodGet, h.path()+"/tests/"+url.PathEscape(id), nil, nil, &out)
	return out.Scenario, err
}

func (c *Client) UpdateScenario(ctx context.Context, h Handle, id string, in map[string]any) error {
	return c.Do(ctx, http.MethodPatch, h.path()+"/tests/"+url.PathEscape(id), nil, in, nil)
}

func (c *Client) DeleteScenario(ctx context.Context, h Handle, id string) error {
	return c.Do(ctx, http.MethodDelete, h.path()+"/tests/"+url.PathEscape(id), url.Values{"confirm": {"true"}}, nil, nil)
}

type PhoneNumber struct {
	ID          string  `json:"id"`
	PhoneNumber string  `json:"phoneNumber"`
	AgentID     *string `json:"agentId"`
}

func (c *Client) ListPhoneNumbers(ctx context.Context, workspace string) ([]PhoneNumber, error) {
	var all []PhoneNumber
	cursor := ""
	for {
		q := url.Values{"limit": {"200"}}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		var page struct {
			Data       []PhoneNumber `json:"data"`
			HasMore    bool          `json:"has_more"`
			NextCursor *string       `json:"next_cursor"`
		}
		if err := c.Do(ctx, http.MethodGet, "/workspaces/"+url.PathEscape(workspace)+"/phone-numbers", q, nil, &page); err != nil {
			return nil, err
		}
		all = append(all, page.Data...)
		if !page.HasMore || page.NextCursor == nil || *page.NextCursor == "" {
			return all, nil
		}
		cursor = *page.NextCursor
	}
}

func (c *Client) AssignPhoneNumber(ctx context.Context, workspace, numberID, agent string) error {
	return c.Do(ctx, http.MethodPost, "/workspaces/"+url.PathEscape(workspace)+"/phone-numbers/"+url.PathEscape(numberID)+"/assign", nil, map[string]any{"agent": agent}, nil)
}

func (c *Client) UnassignPhoneNumber(ctx context.Context, workspace, numberID string) error {
	return c.Do(ctx, http.MethodPost, "/workspaces/"+url.PathEscape(workspace)+"/phone-numbers/"+url.PathEscape(numberID)+"/unassign", nil, map[string]any{}, nil)
}

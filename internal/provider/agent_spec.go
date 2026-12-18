package provider

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type agentModel struct {
	ID                types.String         `tfsdk:"id"`
	Workspace         types.String         `tfsdk:"workspace"`
	Name              types.String         `tfsdk:"name"`
	Slug              types.String         `tfsdk:"slug"`
	Description       types.String         `tfsdk:"description"`
	SystemPrompt      types.String         `tfsdk:"system_prompt"`
	Greeting          types.String         `tfsdk:"greeting"`
	ReturningGreeting types.String         `tfsdk:"returning_greeting"`
	OutboundGreeting  types.String         `tfsdk:"outbound_greeting"`
	Channels          types.List           `tfsdk:"channels"`
	Timezone          types.String         `tfsdk:"timezone"`
	Model             types.String         `tfsdk:"model"`
	Voice             jsontypes.Normalized `tfsdk:"voice"`
	Settings          jsontypes.Normalized `tfsdk:"settings"`
	BuiltinTools      jsontypes.Normalized `tfsdk:"builtin_tools"`
	HTTPTools         jsontypes.Normalized `tfsdk:"http_tools"`
	Variables         types.Map            `tfsdk:"variables"`
	Knowledge         types.List           `tfsdk:"knowledge"`
	Spec              jsontypes.Normalized `tfsdk:"spec"`
	DeletionMode      types.String         `tfsdk:"deletion_mode"`
	Revision          types.String         `tfsdk:"revision"`
}

type knowledgeModel struct {
	Name types.String `tfsdk:"name"`
	Text types.String `tfsdk:"text"`
	URL  types.String `tfsdk:"url"`
}

var knowledgeAttrTypes = map[string]attr.Type{
	"name": types.StringType,
	"text": types.StringType,
	"url":  types.StringType,
}

var scalarFields = []struct {
	key string
	get func(*agentModel) *types.String
}{
	{"description", func(m *agentModel) *types.String { return &m.Description }},
	{"systemPrompt", func(m *agentModel) *types.String { return &m.SystemPrompt }},
	{"greeting", func(m *agentModel) *types.String { return &m.Greeting }},
	{"returningGreeting", func(m *agentModel) *types.String { return &m.ReturningGreeting }},
	{"outboundGreeting", func(m *agentModel) *types.String { return &m.OutboundGreeting }},
	{"model", func(m *agentModel) *types.String { return &m.Model }},
}

var objectFields = []struct {
	key string
	get func(*agentModel) *jsontypes.Normalized
}{
	{"voice", func(m *agentModel) *jsontypes.Normalized { return &m.Voice }},
	{"settings", func(m *agentModel) *jsontypes.Normalized { return &m.Settings }},
}

var listFields = []struct {
	key string
	get func(*agentModel) *jsontypes.Normalized
}{
	{"builtinTools", func(m *agentModel) *jsontypes.Normalized { return &m.BuiltinTools }},
	{"httpTools", func(m *agentModel) *jsontypes.Normalized { return &m.HTTPTools }},
}

var typedSpecKeys = map[string]string{
	"name":              "name",
	"description":       "description",
	"systemPrompt":      "system_prompt",
	"greeting":          "greeting",
	"returningGreeting": "returning_greeting",
	"outboundGreeting":  "outbound_greeting",
	"channels":          "channels",
	"model":             "model",
	"voice":             "voice",
	"settings":          "settings",
	"builtinTools":      "builtin_tools",
	"httpTools":         "http_tools",
	"variables":         "variables",
	"knowledge":         "knowledge",
}

type specParts struct {
	merge   map[string]any
	replace map[string]any
}

func jsonValue(v jsontypes.Normalized) (any, bool, error) {
	if v.IsNull() || v.IsUnknown() {
		return nil, false, nil
	}
	out, err := decodeJSON(v.ValueString())
	return out, true, err
}

func (m *agentModel) knowledgeItems(ctx context.Context) ([]knowledgeModel, diag.Diagnostics) {
	var items []knowledgeModel
	if m.Knowledge.IsNull() || m.Knowledge.IsUnknown() {
		return nil, nil
	}
	d := m.Knowledge.ElementsAs(ctx, &items, false)
	return items, d
}

func (m *agentModel) buildSpec(ctx context.Context, current map[string]any) (specParts, diag.Diagnostics) {
	var diags diag.Diagnostics
	parts := specParts{merge: map[string]any{}, replace: map[string]any{}}
	parts.merge["name"] = m.Name.ValueString()
	for _, f := range scalarFields {
		v := f.get(m)
		if !v.IsNull() && !v.IsUnknown() {
			parts.merge[f.key] = v.ValueString()
		}
	}
	if !m.Channels.IsNull() && !m.Channels.IsUnknown() {
		var ch []string
		diags.Append(m.Channels.ElementsAs(ctx, &ch, false)...)
		parts.merge["channels"] = ch
	}
	for _, f := range objectFields {
		v, ok, err := jsonValue(*f.get(m))
		if err != nil {
			diags.AddError("Invalid JSON", fmt.Sprintf("%s: %s", f.key, err))
		} else if ok {
			parts.merge[f.key] = v
		}
	}
	if !m.Timezone.IsNull() && !m.Timezone.IsUnknown() {
		settings, _ := parts.merge["settings"].(map[string]any)
		if settings == nil {
			settings = map[string]any{}
		}
		settings["timezone"] = m.Timezone.ValueString()
		parts.merge["settings"] = settings
	}
	for _, f := range listFields {
		v, ok, err := jsonValue(*f.get(m))
		if err != nil {
			diags.AddError("Invalid JSON", fmt.Sprintf("%s: %s", f.key, err))
		} else if ok {
			parts.replace[f.key] = v
		}
	}
	if !m.Variables.IsNull() && !m.Variables.IsUnknown() {
		plain := map[string]string{}
		diags.Append(m.Variables.ElementsAs(ctx, &plain, false)...)
		names := make([]string, 0, len(plain))
		for k := range plain {
			names = append(names, k)
		}
		sort.Strings(names)
		vars := []any{}
		for _, k := range names {
			vars = append(vars, map[string]any{"name": k, "value": plain[k]})
		}
		for _, it := range listOf(current["variables"]) {
			if !isPlainVariable(it) {
				vars = append(vars, it)
			}
		}
		parts.replace["variables"] = vars
	}
	if !m.Knowledge.IsNull() && !m.Knowledge.IsUnknown() {
		items, d := m.knowledgeItems(ctx)
		diags.Append(d...)
		out := []any{}
		for _, it := range items {
			entry := map[string]any{"name": it.Name.ValueString()}
			if !it.Text.IsNull() {
				entry["text"] = it.Text.ValueString()
			}
			if !it.URL.IsNull() {
				entry["url"] = it.URL.ValueString()
			}
			out = append(out, entry)
		}
		for _, it := range listOf(current["knowledge"]) {
			if !isManagedKnowledge(it) {
				out = append(out, it)
			}
		}
		parts.replace["knowledge"] = out
	}
	if v, ok, err := jsonValue(m.Spec); err != nil {
		diags.AddError("Invalid JSON", fmt.Sprintf("spec: %s", err))
	} else if ok {
		obj, isObj := v.(map[string]any)
		if !isObj {
			diags.AddError("Invalid spec", "spec must be a JSON object of spec fields, such as jsonencode({ answeringHours = { ... } }).")
			return parts, diags
		}
		for k, val := range obj {
			if _, isList := val.([]any); isList {
				parts.replace[k] = val
			} else {
				parts.merge[k] = val
			}
		}
	}
	return parts, diags
}

func listOf(v any) []any {
	l, _ := v.([]any)
	return l
}

func isPlainVariable(v any) bool {
	m, ok := v.(map[string]any)
	if !ok {
		return false
	}
	_, hasValue := m["value"]
	secret, _ := m["secret"].(bool)
	_, hasDefault := m["default"]
	return hasValue && !secret && !hasDefault
}

func isManagedKnowledge(v any) bool {
	m, ok := v.(map[string]any)
	if !ok {
		return false
	}
	_, text := m["text"]
	_, url := m["url"]
	return text || url
}

func (m *agentModel) revision(ctx context.Context) (types.String, diag.Diagnostics) {
	unknown := m.Name.IsUnknown() || m.Channels.IsUnknown() || m.Variables.IsUnknown() || m.Knowledge.IsUnknown() ||
		m.Voice.IsUnknown() || m.Settings.IsUnknown() || m.BuiltinTools.IsUnknown() || m.HTTPTools.IsUnknown() ||
		m.Spec.IsUnknown() || m.Timezone.IsUnknown()
	for _, f := range scalarFields {
		if f.get(m).IsUnknown() {
			unknown = true
		}
	}
	if unknown {
		return types.StringUnknown(), nil
	}
	parts, diags := m.buildSpec(ctx, map[string]any{})
	if diags.HasError() {
		return types.StringUnknown(), diags
	}
	b, _ := json.Marshal(map[string]any{"merge": canonicalValue(parts.merge), "replace": canonicalValue(parts.replace)})
	sum := sha256.Sum256(b)
	return types.StringValue(hex.EncodeToString(sum[:])), diags
}

func refreshJSON(prior jsontypes.Normalized, exported any, present bool) jsontypes.Normalized {
	if prior.IsNull() || prior.IsUnknown() || !present {
		return prior
	}
	want, err := decodeJSON(prior.ValueString())
	if err != nil {
		return prior
	}
	projected := project(want, exported)
	if sameJSON(projected, want) {
		return prior
	}
	b, _ := json.Marshal(projected)
	return jsontypes.NewNormalizedValue(string(b))
}

func refreshString(prior types.String, exported any, present bool) types.String {
	if prior.IsNull() || !present {
		return prior
	}
	s, ok := exported.(string)
	if !ok {
		return prior
	}
	return types.StringValue(s)
}

func (m *agentModel) refresh(ctx context.Context, spec map[string]any, importing bool) diag.Diagnostics {
	var diags diag.Diagnostics
	if name, ok := spec["name"].(string); ok {
		m.Name = types.StringValue(name)
	}
	for _, f := range scalarFields {
		v := f.get(m)
		exported, present := spec[f.key]
		if importing && present {
			if s, ok := exported.(string); ok {
				*v = types.StringValue(s)
			}
			continue
		}
		*v = refreshString(*v, exported, present)
	}
	settings, _ := spec["settings"].(map[string]any)
	if tz, ok := settings["timezone"].(string); ok && (importing || !m.Timezone.IsNull()) {
		m.Timezone = types.StringValue(tz)
	}
	if exported, ok := spec["channels"].([]any); ok && (importing || !m.Channels.IsNull()) {
		var prior []string
		if !m.Channels.IsNull() {
			diags.Append(m.Channels.ElementsAs(ctx, &prior, false)...)
		}
		got := []string{}
		for _, c := range exported {
			if s, ok := c.(string); ok {
				got = append(got, s)
			}
		}
		if !sameStringSet(prior, got) {
			lv, d := types.ListValueFrom(ctx, types.StringType, got)
			diags.Append(d...)
			m.Channels = lv
		}
	}
	for _, f := range objectFields {
		exported, present := spec[f.key]
		*f.get(m) = refreshJSON(*f.get(m), exported, present)
	}
	for _, f := range listFields {
		exported, present := spec[f.key]
		if !present {
			exported, present = []any{}, true
		}
		*f.get(m) = refreshJSON(*f.get(m), exported, present)
	}
	if importing || !m.Variables.IsNull() {
		plain := map[string]string{}
		for _, it := range listOf(spec["variables"]) {
			if isPlainVariable(it) {
				item := it.(map[string]any)
				name, _ := item["name"].(string)
				value, _ := item["value"].(string)
				plain[name] = value
			}
		}
		if !(importing && len(plain) == 0 && m.Variables.IsNull()) {
			mv, d := types.MapValueFrom(ctx, types.StringType, plain)
			diags.Append(d...)
			m.Variables = mv
		}
	}
	if importing || !m.Knowledge.IsNull() {
		prior, d := m.knowledgeItems(ctx)
		diags.Append(d...)
		got := map[string]map[string]any{}
		order := []string{}
		for _, it := range listOf(spec["knowledge"]) {
			if isManagedKnowledge(it) {
				item := it.(map[string]any)
				name, _ := item["name"].(string)
				got[name] = item
				order = append(order, name)
			}
		}
		out := []knowledgeModel{}
		used := map[string]bool{}
		for _, p := range prior {
			if g, ok := got[p.Name.ValueString()]; ok {
				out = append(out, knowledgeFrom(g))
				used[p.Name.ValueString()] = true
			}
		}
		for _, name := range order {
			if !used[name] {
				out = append(out, knowledgeFrom(got[name]))
			}
		}
		if !(importing && len(out) == 0 && m.Knowledge.IsNull()) {
			lv, d := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: knowledgeAttrTypes}, out)
			diags.Append(d...)
			m.Knowledge = lv
		}
	}
	if !m.Spec.IsNull() {
		m.Spec = refreshJSON(m.Spec, spec, true)
	}
	return diags
}

func knowledgeFrom(item map[string]any) knowledgeModel {
	k := knowledgeModel{Name: types.StringNull(), Text: types.StringNull(), URL: types.StringNull()}
	if s, ok := item["name"].(string); ok {
		k.Name = types.StringValue(s)
	}
	if s, ok := item["text"].(string); ok {
		k.Text = types.StringValue(s)
	}
	if s, ok := item["url"].(string); ok {
		k.URL = types.StringValue(s)
	}
	return k
}

func sameStringSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	seen := map[string]int{}
	for _, s := range a {
		seen[s]++
	}
	for _, s := range b {
		seen[s]--
	}
	for _, n := range seen {
		if n != 0 {
			return false
		}
	}
	return true
}

func channelFor(channels []string) string {
	voice, text := false, false
	for _, c := range channels {
		switch c {
		case "voice":
			voice = true
		case "text":
			text = true
		}
	}
	switch {
	case voice && text:
		return "both"
	case text:
		return "text"
	default:
		return "voice"
	}
}

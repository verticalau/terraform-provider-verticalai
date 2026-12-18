package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
)

type fakeAgent struct {
	id        string
	spec      map[string]any
	secrets   map[string]bool
	version   int64
	published bool
	archived  bool
}

type fakeAPI struct {
	t         *testing.T
	mu        sync.Mutex
	agents    map[string]*fakeAgent
	scenarios map[string]map[string]any
	numbers   []map[string]any
	nextID    int
	publishes int
	refuse    string
	calls     []string
}

func newFakeAPI(t *testing.T) (*fakeAPI, *httptest.Server) {
	f := &fakeAPI{
		t:         t,
		agents:    map[string]*fakeAgent{},
		scenarios: map[string]map[string]any{},
		numbers: []map[string]any{
			{"id": "num-1", "phoneNumber": "+61800000001", "agentId": nil},
		},
	}
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	return f, srv
}

func defaultSpec(name string) map[string]any {
	return map[string]any{
		"name":         name,
		"greeting":     "Hi, how can I help?",
		"channels":     []any{"voice"},
		"model":        "default-model",
		"voice":        map[string]any{"id": "default-voice", "speed": 1.0},
		"settings":     map[string]any{"callRecordingEnabled": true, "aiDisclosureEnabled": true, "timezone": "Australia/Perth"},
		"builtinTools": []any{map[string]any{"name": "end_call"}, map[string]any{"name": "transfer_to_human", "phoneNumber": ""}},
		"toolOrder":    []any{"end_call", "transfer_to_human"},
	}
}

func clone(v any) any {
	b, _ := json.Marshal(v)
	var out any
	_ = json.Unmarshal(b, &out)
	return out
}

var (
	reWorkspace = regexp.MustCompile(`^/api/v1/workspaces/([^/]+)$`)
	reAgents    = regexp.MustCompile(`^/api/v1/workspaces/([^/]+)/agents$`)
	reAgent     = regexp.MustCompile(`^/api/v1/workspaces/([^/]+)/agents/([^/]+)(/.*)?$`)
	reNumbers   = regexp.MustCompile(`^/api/v1/workspaces/([^/]+)/phone-numbers(/([^/]+)/(assign|unassign))?$`)
)

func (f *fakeAPI) write(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func (f *fakeAPI) problem(w http.ResponseWriter, status int, code, detail string) {
	f.write(w, status, map[string]any{"status": status, "code": code, "detail": detail})
}

func (f *fakeAPI) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, r.Method+" "+r.URL.Path)
	if r.Header.Get("Authorization") != "Bearer test-token" {
		f.problem(w, 401, "unauthorized", "bad token")
		return
	}
	if r.Method == http.MethodPost && r.Header.Get("Idempotency-Key") == "" {
		f.t.Errorf("POST %s without an Idempotency-Key", r.URL.Path)
	}
	var body map[string]any
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	p := r.URL.Path
	switch {
	case p == "/api/v1/operations/permanent_delete_agent":
		handle, _ := body["agent"].(string)
		a := f.agents[handle]
		if a == nil {
			f.problem(w, 404, "not_found", "no agent")
			return
		}
		if !a.archived {
			f.problem(w, 409, "not_archived", "archive it first")
			return
		}
		delete(f.agents, handle)
		f.write(w, 200, map[string]any{"ok": true})
	case reWorkspace.MatchString(p):
		m := reWorkspace.FindStringSubmatch(p)
		f.write(w, 200, map[string]any{"workspace": m[1], "id": "ws-" + m[1], "name": "Lab", "counts": map[string]int{"agents": len(f.agents)}})
	case reAgents.MatchString(p) && r.Method == http.MethodPost:
		m := reAgents.FindStringSubmatch(p)
		name, _ := body["name"].(string)
		slug := strings.ToLower(strings.ReplaceAll(name, " ", "-"))
		handle := m[1] + "/" + slug
		f.nextID++
		spec := defaultSpec(name)
		if v, ok := body["systemPrompt"]; ok {
			spec["systemPrompt"] = v
		}
		if v, ok := body["description"]; ok {
			spec["description"] = v
		}
		if v, ok := body["timezone"].(string); ok {
			spec["settings"].(map[string]any)["timezone"] = v
		}
		switch body["channel"] {
		case "text":
			spec["channels"] = []any{"text"}
		case "both":
			spec["channels"] = []any{"voice", "text"}
		}
		f.agents[handle] = &fakeAgent{id: fmt.Sprintf("agent-%d", f.nextID), spec: spec, secrets: map[string]bool{}, version: 1}
		f.write(w, 201, map[string]any{"agent": handle, "id": f.agents[handle].id, "slug": slug, "workspace": m[1]})
	case reNumbers.MatchString(p):
		m := reNumbers.FindStringSubmatch(p)
		if m[2] == "" {
			f.write(w, 200, map[string]any{"data": clone(f.numbers), "has_more": false, "next_cursor": nil})
			return
		}
		for _, n := range f.numbers {
			if n["id"] == m[3] {
				if m[4] == "assign" {
					handle, _ := body["agent"].(string)
					a := f.agents[handle]
					if a == nil {
						f.problem(w, 404, "not_found", "no agent")
						return
					}
					n["agentId"] = a.id
				} else {
					n["agentId"] = nil
				}
				f.write(w, 200, map[string]any{"ok": true})
				return
			}
		}
		f.problem(w, 404, "not_found", "no number")
	case reAgent.MatchString(p):
		m := reAgent.FindStringSubmatch(p)
		handle := m[1] + "/" + m[2]
		a := f.agents[handle]
		if a == nil || a.archived {
			f.problem(w, 404, "not_found", "no agent "+handle)
			return
		}
		f.agentRoute(w, r, a, m[3], body)
	default:
		f.problem(w, 404, "not_found", "no route "+p)
	}
}

func (f *fakeAPI) openDraft(a *fakeAgent) {
	if a.published {
		a.version++
		a.published = false
	}
}

func (f *fakeAPI) agentRoute(w http.ResponseWriter, r *http.Request, a *fakeAgent, sub string, body map[string]any) {
	switch {
	case sub == "" && r.Method == http.MethodDelete:
		a.archived = true
		f.write(w, 200, map[string]any{"ok": true})
	case sub == "" && r.Method == http.MethodPatch:
		replace, _ := body["replace"].(bool)
		delete(body, "replace")
		delete(body, "confirm")
		changed := false
		for k, v := range body {
			cur, exists := a.spec[k]
			next := clone(v)
			if obj, ok := next.(map[string]any); ok && !replace {
				if curObj, ok := cur.(map[string]any); ok {
					merged := clone(curObj).(map[string]any)
					for kk, vv := range obj {
						merged[kk] = vv
					}
					next = merged
				}
			}
			if !exists || !sameJSON(cur, next) {
				changed = true
			}
			if k == "variables" {
				kept := []any{}
				for _, it := range listOf(next) {
					item := it.(map[string]any)
					if secret, _ := item["secret"].(bool); secret && !a.secrets[item["name"].(string)] {
						continue
					}
					kept = append(kept, item)
				}
				next = kept
			}
			a.spec[k] = next
		}
		if changed {
			f.openDraft(a)
		}
		f.write(w, 200, map[string]any{"summary": "applied", "errorCount": 0, "diagnostics": []any{}, "version": map[string]any{"number": a.version, "isPublished": a.published}})
	case sub == "/spec" && r.Method == http.MethodGet:
		secrets := []any{}
		for name, has := range a.secrets {
			secrets = append(secrets, map[string]any{"name": name, "hasValue": has})
		}
		f.write(w, 200, map[string]any{
			"version": map[string]any{"id": fmt.Sprintf("v%d", a.version), "number": a.version, "isPublished": a.published},
			"spec":    clone(a.spec),
			"secrets": secrets,
		})
	case sub == "/versions" && r.Method == http.MethodPost:
		f.openDraft(a)
		f.write(w, 201, map[string]any{"ok": true})
	case sub == "/versions/publish" && r.Method == http.MethodPost:
		if a.published {
			f.problem(w, 409, "nothing_to_publish", "already live")
			return
		}
		if f.refuse != "" {
			if ack, _ := body["acknowledgeSuite"].(bool); !ack {
				f.problem(w, 409, f.refuse, "tests haven't run on this version")
				return
			}
		}
		a.published = true
		f.publishes++
		f.write(w, 200, map[string]any{"summary": "published", "version": map[string]any{"number": a.version, "isPublished": true}})
	case strings.HasPrefix(sub, "/secrets/") && r.Method == http.MethodPut:
		if a.published {
			f.problem(w, 409, "published_version", "open a draft first")
			return
		}
		name := strings.TrimPrefix(sub, "/secrets/")
		a.secrets[name] = true
		vars := listOf(a.spec["variables"])
		found := false
		for _, it := range vars {
			if it.(map[string]any)["name"] == name {
				found = true
			}
		}
		if !found {
			a.spec["variables"] = append(vars, map[string]any{"name": name, "secret": true})
		}
		f.write(w, 200, map[string]any{"ok": true})
	case strings.HasPrefix(sub, "/variables/") && r.Method == http.MethodDelete:
		if a.published {
			f.problem(w, 409, "published_version", "open a draft first")
			return
		}
		name := strings.TrimPrefix(sub, "/variables/")
		delete(a.secrets, name)
		kept := []any{}
		for _, it := range listOf(a.spec["variables"]) {
			if it.(map[string]any)["name"] != name {
				kept = append(kept, it)
			}
		}
		a.spec["variables"] = kept
		f.write(w, 200, map[string]any{"ok": true})
	case sub == "/tests" && r.Method == http.MethodPost:
		f.nextID++
		id := fmt.Sprintf("scenario-%d", f.nextID)
		s := map[string]any{"id": id, "tags": []any{}, "rubrics": []any{}, "assertions": []any{}, "workflowChecks": []any{}, "callSetup": map[string]any{}, "connectionMode": "text", "toolMode": "mock", "agentSpeaksFirst": true, "language": "en", "folder": "default", "description": nil, "firstMessage": nil, "expectedOutcomePrompt": nil}
		for k, v := range body {
			s[k] = clone(v)
		}
		f.scenarios[id] = s
		f.write(w, 201, map[string]any{"scenarioId": id})
	case strings.HasPrefix(sub, "/tests/"):
		id := strings.TrimPrefix(sub, "/tests/")
		s := f.scenarios[id]
		if s == nil {
			f.problem(w, 404, "not_found", "no test")
			return
		}
		switch r.Method {
		case http.MethodGet:
			f.write(w, 200, map[string]any{"scenario": clone(s)})
		case http.MethodPatch:
			for k, v := range body {
				s[k] = clone(v)
			}
			f.write(w, 200, map[string]any{"ok": true})
		case http.MethodDelete:
			delete(f.scenarios, id)
			f.write(w, 200, map[string]any{"ok": true})
		}
	default:
		f.problem(w, 404, "not_found", "no route "+r.Method+" "+sub)
	}
}

func testProviders() map[string]func() (tfprotov6.ProviderServer, error) {
	return map[string]func() (tfprotov6.ProviderServer, error){
		"verticalai": providerserver.NewProtocol6WithError(New("test")()),
	}
}

func providerBlock(url string) string {
	return fmt.Sprintf(`
provider "verticalai" {
  base_url = %q
  token    = "test-token"
}
`, url)
}

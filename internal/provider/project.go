package provider

import (
	"bytes"
	"encoding/json"
	"reflect"
)

func project(want, got any) any {
	if got == nil {
		return want
	}
	switch w := want.(type) {
	case map[string]any:
		g, ok := got.(map[string]any)
		if !ok {
			return got
		}
		out := make(map[string]any, len(w))
		for k, wv := range w {
			if gv, present := g[k]; present {
				out[k] = project(wv, gv)
			} else {
				out[k] = wv
			}
		}
		return out
	case []any:
		g, ok := got.([]any)
		if !ok {
			return got
		}
		if namedList(w) && namedList(g) {
			return projectNamed(w, g)
		}
		if len(w) != len(g) {
			return g
		}
		out := make([]any, len(w))
		for i := range w {
			out[i] = project(w[i], g[i])
		}
		return out
	default:
		if sameJSON(want, got) || sameEncodedJSON(want, got) {
			return want
		}
		return got
	}
}

func sameEncodedJSON(want, got any) bool {
	ws, ok1 := want.(string)
	gs, ok2 := got.(string)
	if !ok1 || !ok2 {
		return false
	}
	wv, err1 := decodeJSON(ws)
	gv, err2 := decodeJSON(gs)
	if err1 != nil || err2 != nil {
		return false
	}
	switch wv.(type) {
	case map[string]any, []any:
		return sameJSON(wv, gv)
	}
	return false
}

func namedList(items []any) bool {
	for _, it := range items {
		m, ok := it.(map[string]any)
		if !ok {
			return false
		}
		if _, ok := m["name"].(string); !ok {
			return false
		}
	}
	return true
}

func projectNamed(want, got []any) []any {
	byName := map[string]any{}
	order := []string{}
	for _, it := range got {
		name := it.(map[string]any)["name"].(string)
		byName[name] = it
		order = append(order, name)
	}
	used := map[string]bool{}
	out := []any{}
	for _, it := range want {
		name := it.(map[string]any)["name"].(string)
		if gv, ok := byName[name]; ok {
			out = append(out, project(it, gv))
			used[name] = true
		}
	}
	for _, name := range order {
		if !used[name] {
			out = append(out, byName[name])
		}
	}
	return out
}

func canonical(v any) []byte {
	b, _ := json.Marshal(v)
	var norm any
	_ = json.Unmarshal(b, &norm)
	out, _ := json.Marshal(norm)
	return out
}

func sameJSON(a, b any) bool {
	return bytes.Equal(canonical(a), canonical(b))
}

func decodeJSON(s string) (any, error) {
	var v any
	dec := json.NewDecoder(bytes.NewReader([]byte(s)))
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	return v, nil
}

func equalValues(a, b any) bool {
	return reflect.DeepEqual(canonicalValue(a), canonicalValue(b))
}

func canonicalValue(v any) any {
	var out any
	_ = json.Unmarshal(canonical(v), &out)
	return out
}

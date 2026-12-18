package provider

import "testing"

func mustJSON(t *testing.T, s string) any {
	t.Helper()
	v, err := decodeJSON(s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestProjectKeepsOnlyTheDeclaredKeys(t *testing.T) {
	want := mustJSON(t, `{"voiceId":"v1"}`)
	got := mustJSON(t, `{"voiceId":"v1","voiceName":"Ella","ttsModel":"m"}`)
	if !sameJSON(project(want, got), want) {
		t.Fatalf("got %s", canonical(project(want, got)))
	}
}

func TestProjectShowsAChangedValue(t *testing.T) {
	want := mustJSON(t, `{"voiceId":"v1"}`)
	got := mustJSON(t, `{"voiceId":"v2","voiceName":"Ella"}`)
	if string(canonical(project(want, got))) != `{"voiceId":"v2"}` {
		t.Fatalf("got %s", canonical(project(want, got)))
	}
}

func TestProjectMatchesNamedItemsAndShowsExtras(t *testing.T) {
	want := mustJSON(t, `[{"name":"b","description":"x"},{"name":"a"}]`)
	got := mustJSON(t, `[{"name":"a","params":{}},{"name":"b","description":"x","config":"{}"},{"name":"c"}]`)
	if string(canonical(project(want, got))) != `[{"description":"x","name":"b"},{"name":"a"},{"name":"c"}]` {
		t.Fatalf("got %s", canonical(project(want, got)))
	}
}

func TestProjectDropsANamedItemThatIsGone(t *testing.T) {
	want := mustJSON(t, `[{"name":"a"},{"name":"b"}]`)
	got := mustJSON(t, `[{"name":"a"}]`)
	if string(canonical(project(want, got))) != `[{"name":"a"}]` {
		t.Fatalf("got %s", canonical(project(want, got)))
	}
}

func TestProjectKeepsAValueTheServerLeftOut(t *testing.T) {
	want := mustJSON(t, `{"maxCallDurationSecs":900,"voicemail":true}`)
	got := mustJSON(t, `{"maxCallDurationSecs":900}`)
	if !sameJSON(project(want, got), want) {
		t.Fatalf("got %s", canonical(project(want, got)))
	}
}

func TestProjectTreatsNumbersByValue(t *testing.T) {
	want := mustJSON(t, `{"n":1.0}`)
	got := mustJSON(t, `{"n":1}`)
	if !sameJSON(project(want, got), want) {
		t.Fatal("1.0 and 1 differ")
	}
}

func TestProjectTreatsEncodedJSONByValue(t *testing.T) {
	want := map[string]any{"config": `{"destination":"+61800000000","screening":"press1"}`}
	got := map[string]any{"config": `{"screening": "press1", "destination": "+61800000000"}`, "template": "transfer_to_human"}
	if !sameJSON(project(want, got), want) {
		t.Fatalf("got %v", project(want, got))
	}
}

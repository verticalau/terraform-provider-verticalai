package client

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func noSleep(context.Context, time.Duration) error { return nil }

func TestRetriesKeepTheSameIdempotencyKey(t *testing.T) {
	var calls int32
	keys := map[string]bool{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		keys[r.Header.Get("Idempotency-Key")] = true
		if atomic.AddInt32(&calls, 1) < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	c := New(srv.URL, StaticToken("t"), "test")
	c.Sleep = noSleep
	if err := c.Do(context.Background(), http.MethodPost, "/x", nil, map[string]any{}, nil); err != nil {
		t.Fatal(err)
	}
	if calls != 3 || len(keys) != 1 {
		t.Fatalf("calls=%d keys=%v", calls, keys)
	}
}

func TestAConflictIsNotRetriedUnlessTheKeyIsInUse(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.WriteHeader(http.StatusConflict)
		w.Write([]byte(`{"status":409,"code":"suite_not_green","detail":"untested"}`))
	}))
	defer srv.Close()
	c := New(srv.URL, StaticToken("t"), "test")
	c.Sleep = noSleep
	err := c.Do(context.Background(), http.MethodPost, "/x", nil, map[string]any{}, nil)
	if !HasCode(err, "suite_not_green") || calls != 1 {
		t.Fatalf("err=%v calls=%d", err, calls)
	}
}

func TestNotFoundIsReported(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		w.Write([]byte(`{"status":404,"code":"not_found","detail":"gone"}`))
	}))
	defer srv.Close()
	c := New(srv.URL, StaticToken("t"), "test")
	if err := c.Do(context.Background(), http.MethodGet, "/x", nil, nil, nil); !IsNotFound(err) {
		t.Fatalf("err=%v", err)
	}
}

func TestGitHubActionsTokenAsksForTheAudienceAndCaches(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		if r.URL.Query().Get("audience") != "https://app.example" || r.Header.Get("Authorization") != "Bearer req" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Write([]byte(`{"value":"jwt"}`))
	}))
	defer srv.Close()
	g := &GitHubActionsToken{Audience: "https://app.example", RequestURL: srv.URL + "/token?x=1", Bearer: "req"}
	for i := 0; i < 2; i++ {
		tok, err := g.Token(context.Background())
		if err != nil || tok != "jwt" {
			t.Fatalf("tok=%q err=%v", tok, err)
		}
	}
	if calls != 1 {
		t.Fatalf("calls=%d", calls)
	}
}

func TestParseHandle(t *testing.T) {
	if _, err := ParseHandle("ws/agent"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "ws", "ws/", "/a", "a/b/c"} {
		if _, err := ParseHandle(bad); err == nil {
			t.Fatalf("%q parsed", bad)
		}
	}
}

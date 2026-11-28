package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOpenAICompat(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("path %s", r.URL.Path)
		}
		if got := r.Header.Get("authorization"); got != "Bearer k" {
			t.Errorf("auth %q", got)
		}
		var body struct {
			Model    string `json:"model"`
			Messages []struct{ Role, Content string }
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Model != "m" || len(body.Messages) != 2 || body.Messages[0].Role != "system" {
			t.Errorf("body %+v", body)
		}
		w.Write([]byte(`{"choices":[{"message":{"content":"ls"}}]}`))
	}))
	defer srv.Close()

	p, err := New("x", Settings{Kind: "openai", BaseURL: srv.URL + "/v1", Model: "m", APIKey: "k"})
	if err != nil {
		t.Fatal(err)
	}
	out, err := p.Complete(context.Background(), Request{System: "s", Messages: []Message{{"user", "q"}}, MaxTokens: 10})
	if err != nil || out != "ls" {
		t.Fatalf("got %q, %v", out, err)
	}
}

func TestAnthropic(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" || r.Header.Get("x-api-key") != "k" || r.Header.Get("anthropic-version") == "" {
			t.Errorf("bad request %s %v", r.URL.Path, r.Header)
		}
		w.Write([]byte(`{"content":[{"type":"text","text":"pwd"}]}`))
	}))
	defer srv.Close()

	p, _ := New("anthropic", Settings{Kind: "anthropic", BaseURL: srv.URL, Model: "m", APIKey: "k", NeedKey: true})
	out, err := p.Complete(context.Background(), Request{System: "s", Messages: []Message{{"user", "q"}}, MaxTokens: 10})
	if err != nil || out != "pwd" {
		t.Fatalf("got %q, %v", out, err)
	}
}

func TestAPIErrorSurfaced(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		w.Write([]byte(`{"error":{"message":"invalid x-api-key"}}`))
	}))
	defer srv.Close()
	p, _ := New("anthropic", Settings{Kind: "anthropic", BaseURL: srv.URL, APIKey: "bad", NeedKey: true})
	if _, err := p.Complete(context.Background(), Request{}); err == nil || err.Error() != "anthropic: invalid x-api-key (HTTP 401)" {
		t.Fatalf("err = %v", err)
	}
}

func TestMissingKey(t *testing.T) {
	if _, err := New("groq", Presets["groq"].Settings); err == nil {
		t.Fatal("want missing key error")
	}
}

func TestIsLocalURL(t *testing.T) {
	cases := []struct {
		url  string
		want bool
	}{
		{"http://localhost:11434/v1", true},
		{"http://LOCALHOST:8080/v1", true},
		{"http://ollama.localhost:11434/v1", true},
		{"http://127.0.0.1:11434/v1", true},
		{"http://[::1]:11434/v1", true},
		{"https://api.groq.com/openai/v1", false},
		{"https://api.anthropic.com", false},
		{"https://localhost.evil.com/v1", false},
		{"https://127.0.0.1.evil.com/v1", false},
		{"http://0.0.0.0:11434/v1", false},
		{"://bad-url", false},
	}
	for _, tc := range cases {
		if got := IsLocalURL(tc.url); got != tc.want {
			t.Errorf("IsLocalURL(%q) = %v, want %v", tc.url, got, tc.want)
		}
	}
}

func TestBuildPayload(t *testing.T) {
	req := Request{System: "sys", Messages: []Message{{"user", "list files"}}, MaxTokens: 100}

	u, body, err := BuildPayload("groq", Settings{
		Kind:    "openai",
		BaseURL: "https://api.groq.com/openai/v1",
		Model:   "llama-3.3-70b-versatile",
		APIKey:  "secret-test-key",
		NeedKey: true,
	}, req)
	if err != nil {
		t.Fatal(err)
	}
	if u != "https://api.groq.com/openai/v1/chat/completions" {
		t.Errorf("openai url = %q", u)
	}
	if strings.Contains(string(body), "secret-test-key") {
		t.Errorf("API key leaked into payload: %s", body)
	}
	var oa struct {
		Model    string `json:"model"`
		Messages []struct{ Role, Content string }
	}
	if err := json.Unmarshal(body, &oa); err != nil || oa.Model != "llama-3.3-70b-versatile" || len(oa.Messages) != 2 {
		t.Errorf("bad openai payload %s: %v", body, err)
	}

	u, body, err = BuildPayload("anthropic", Settings{
		Kind:    "anthropic",
		BaseURL: "https://api.anthropic.com",
		Model:   "claude-haiku-5-5",
		NeedKey: true,
	}, req)
	if err != nil {
		t.Fatal(err)
	}
	if u != "https://api.anthropic.com/v1/messages" {
		t.Errorf("anthropic url = %q", u)
	}
	var an struct {
		Model  string `json:"model"`
		System string `json:"system"`
	}
	if err := json.Unmarshal(body, &an); err != nil || an.Model != "claude-haiku-5-5" || an.System != "sys" {
		t.Errorf("bad anthropic payload %s: %v", body, err)
	}
}

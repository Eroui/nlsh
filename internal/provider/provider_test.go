package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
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
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ls"}}]}`))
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
		_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"pwd"}]}`))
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
		_, _ = w.Write([]byte(`{"error":{"message":"invalid x-api-key"}}`))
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
	s := Presets["groq"].Settings
	s.KeyHint = "NLSH_API_KEY is set but unscoped; set NLSH_API_KEY_PROVIDER=groq"
	if _, err := New("groq", s); err == nil || !strings.Contains(err.Error(), "("+s.KeyHint+")") {
		t.Fatalf("expected hint in missing key error, got %v", err)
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
		Model:   "openai/gpt-oss-120b",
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
	if err := json.Unmarshal(body, &oa); err != nil || oa.Model != "openai/gpt-oss-120b" || len(oa.Messages) != 2 {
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

func TestRefusesKeyOverNonLocalHTTP(t *testing.T) {
	if _, err := New("openai", Settings{
		Kind:    "openai",
		BaseURL: "http://example.com/v1",
		APIKey:  "sk-secret",
		NeedKey: true,
	}); err == nil {
		t.Fatal("expected New to refuse API key over non-local http")
	}

	if _, err := New("anthropic", Settings{
		Kind:    "anthropic",
		BaseURL: "http://192.0.2.1",
		APIKey:  "sk-secret",
		NeedKey: true,
	}); err == nil {
		t.Fatal("expected New to refuse API key over non-local IP http")
	}

	if _, err := New("openai", Settings{
		Kind:    "openai",
		BaseURL: "ftp://example.com/v1",
		APIKey:  "sk-secret",
		NeedKey: true,
	}); err == nil {
		t.Fatal("expected New to refuse unsupported scheme")
	}

	// Direct Complete calls also enforce endpoint validation.
	o := &OpenAICompat{name: "openai", s: Settings{Kind: "openai", BaseURL: "http://example.com/v1", APIKey: "sk-secret"}}
	if _, err := o.Complete(context.Background(), Request{}); err == nil {
		t.Fatal("expected OpenAICompat.Complete to refuse non-local http with key")
	}
	a := &Anthropic{name: "anthropic", s: Settings{Kind: "anthropic", BaseURL: "http://example.com", APIKey: "sk-secret"}}
	if _, err := a.Complete(context.Background(), Request{}); err == nil {
		t.Fatal("expected Anthropic.Complete to refuse non-local http with key")
	}

	// HTTPS and keyless local/non-local http are allowed.
	if _, err := New("openai", Settings{
		Kind:    "openai",
		BaseURL: "https://example.com/v1",
		APIKey:  "sk-secret",
		NeedKey: true,
	}); err != nil {
		t.Fatalf("unexpected error for https: %v", err)
	}
	if _, err := New("ollama", Settings{
		Kind:    "openai",
		BaseURL: "http://ollama.internal:11434/v1",
	}); err != nil {
		t.Fatalf("unexpected error for keyless http: %v", err)
	}
}

func TestRefusesCrossHostRedirect(t *testing.T) {
	targetHit := false
	srvTarget := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetHit = true
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ls"}}]}`))
	}))
	defer srvTarget.Close()

	srvStart := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, srvTarget.URL+"/v1/chat/completions", http.StatusTemporaryRedirect)
	}))
	defer srvStart.Close()

	p, err := New("x", Settings{Kind: "openai", BaseURL: srvStart.URL, Model: "m", APIKey: "k"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = p.Complete(context.Background(), Request{Messages: []Message{{"user", "q"}}})
	if err == nil || !strings.Contains(err.Error(), "cross-host redirect") {
		t.Fatalf("expected cross-host redirect error, got %v", err)
	}
	if targetHit {
		t.Fatal("redirect target unexpectedly received request")
	}
}

func TestCheckRedirect(t *testing.T) {
	mustURL := func(raw string) *url.URL {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		return u
	}

	httpsURL := mustURL("https://api.example.com/v1/messages")
	httpURL := mustURL("http://api.example.com/v1/messages")
	if err := checkRedirect(&http.Request{URL: httpURL}, []*http.Request{{URL: httpsURL}}); err == nil {
		t.Fatal("expected https->http downgrade to be refused")
	}

	sameHTTPS := mustURL("https://api.example.com/v2/messages")
	if err := checkRedirect(&http.Request{URL: sameHTTPS}, []*http.Request{{URL: httpsURL}}); err != nil {
		t.Fatalf("unexpected error on same-host https redirect: %v", err)
	}

	via := make([]*http.Request, 10)
	for i := range via {
		via[i] = &http.Request{URL: httpsURL}
	}
	if err := checkRedirect(&http.Request{URL: sameHTTPS}, via); err == nil {
		t.Fatal("expected >=10 redirects to be refused")
	}
}

func TestResponseBodySizeBound(t *testing.T) {
	big := bytes.Repeat([]byte("a"), int(maxResponseBytes)+10)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(big)
	}))
	defer srv.Close()

	op, err := New("x", Settings{Kind: "openai", BaseURL: srv.URL, Model: "m", APIKey: "k"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := op.Complete(context.Background(), Request{}); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("openai expected size-limit error, got %v", err)
	}

	ap, err := New("anthropic", Settings{Kind: "anthropic", BaseURL: srv.URL, Model: "m", APIKey: "k", NeedKey: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ap.Complete(context.Background(), Request{}); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("anthropic expected size-limit error, got %v", err)
	}
}

func TestOpenAICompatModelParameters(t *testing.T) {
	groq, openai := Presets["groq"].Settings, Presets["openai"].Settings
	with := func(s Settings, baseURL, model string) Settings {
		s.BaseURL, s.Model = baseURL, model
		return s
	}
	const (
		plain    = `{"max_tokens":400,"temperature":0}`
		luna     = `{"max_completion_tokens":400,"reasoning_effort":"none"}`
		groqOSS  = `{"include_reasoning":false,"max_completion_tokens":1424,"reasoning_effort":"low","temperature":0}`
		localURL = "http://localhost:1234/v1"
	)
	cases := []struct {
		name string
		s    Settings
		want string
	}{
		{"groq default", groq, groqOSS},
		{"groq gpt-oss-20b", with(groq, groq.BaseURL, "openai/gpt-oss-20b"), groqOSS},
		{"groq other model", with(groq, groq.BaseURL, "other"), plain},
		{"openai default", openai, luna},
		{"openai snapshot", with(openai, openai.BaseURL, "gpt-6-luna-2026-09-01"), luna},
		{"openai other model", with(openai, openai.BaseURL, "gpt-4.1"), plain},
		{"gpt-oss elsewhere", with(groq, localURL, "openai/gpt-oss-20b"), plain},
		{"ollama default", Presets["ollama"].Settings, plain},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, body, err := BuildPayload("x", tc.s, Request{Messages: []Message{{"user", "q"}}, MaxTokens: 400})
			if err != nil {
				t.Fatal(err)
			}
			var got map[string]any
			if err := json.Unmarshal(body, &got); err != nil {
				t.Fatal(err)
			}
			delete(got, "model")
			delete(got, "messages")
			params, err := json.Marshal(got)
			if err != nil {
				t.Fatal(err)
			}
			if string(params) != tc.want {
				t.Errorf("params = %s, want %s", params, tc.want)
			}
		})
	}
}

func TestOpenAICompatEmptyReply(t *testing.T) {
	cases := []struct {
		name, reply, want string
	}{
		{"truncated, empty content", `{"choices":[{"message":{"content":""},"finish_reason":"length"}]}`, `x: empty reply (finish_reason: "length")`},
		{"truncated, null content", `{"choices":[{"message":{"content":null},"finish_reason":"length"}]}`, `x: empty reply (finish_reason: "length")`},
		{"whitespace, no finish reason", `{"choices":[{"message":{"content":" \n"}}]}`, "x: empty reply"},
		{"no choices", `{"choices":[]}`, "x: empty reply"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(tc.reply))
			}))
			defer srv.Close()
			p, err := New("x", Settings{Kind: "openai", BaseURL: srv.URL, Model: "m"})
			if err != nil {
				t.Fatal(err)
			}
			if out, err := p.Complete(context.Background(), Request{}); err == nil || err.Error() != tc.want {
				t.Fatalf("got %q, %v; want error %q", out, err, tc.want)
			}
		})
	}
}

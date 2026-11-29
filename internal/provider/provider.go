// Package provider defines the model-agnostic interface the engine talks to,
// plus concrete backends (Anthropic, and any OpenAI-compatible API such as
// Ollama, Groq, OpenRouter, Gemini or OpenAI itself).
package provider

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// Message is a single chat turn.
type Message struct {
	Role    string // "user" or "assistant"
	Content string
}

// Request is what the engine sends to a model.
type Request struct {
	System    string
	Messages  []Message
	MaxTokens int
}

// Provider turns a Request into the model's raw text reply.
// Adding a new model backend means implementing this one method.
type Provider interface {
	Name() string
	Complete(ctx context.Context, req Request) (string, error)
}

// Settings configure a provider instance.
type Settings struct {
	Kind    string // "anthropic" or "openai" (OpenAI-compatible wire format)
	BaseURL string
	Model   string
	APIKey  string
	KeyEnv  string // env var the key is normally read from (informational)
	KeyHint string // optional note appended to the missing-key error
	NeedKey bool
}

// Preset is a known provider with sensible defaults.
type Preset struct {
	Settings
	Description string
}

// Presets lists the built-in providers. Any of these can be overridden in the
// config file, and new OpenAI-compatible endpoints can be added there too.
var Presets = map[string]Preset{
	"ollama": {
		Settings:    Settings{Kind: "openai", BaseURL: "http://localhost:11434/v1", Model: "qwen2.5-coder:7b"},
		Description: "Local models via Ollama. Free, private, no key.",
	},
	"anthropic": {
		Settings:    Settings{Kind: "anthropic", BaseURL: "https://api.anthropic.com", Model: "claude-haiku-5-5", KeyEnv: "ANTHROPIC_API_KEY", NeedKey: true},
		Description: "Claude via the Anthropic API (paid credits).",
	},
	"groq": {
		Settings:    Settings{Kind: "openai", BaseURL: "https://api.groq.com/openai/v1", Model: "llama-3.3-70b-versatile", KeyEnv: "GROQ_API_KEY", NeedKey: true},
		Description: "Groq cloud. Free tier with a free account key.",
	},
	"openrouter": {
		Settings:    Settings{Kind: "openai", BaseURL: "https://openrouter.ai/api/v1", Model: "meta-llama/llama-3.3-70b-instruct:free", KeyEnv: "OPENROUTER_API_KEY", NeedKey: true},
		Description: "OpenRouter. Has ':free' models with a free account key.",
	},
	"gemini": {
		Settings:    Settings{Kind: "openai", BaseURL: "https://generativelanguage.googleapis.com/v1beta/openai", Model: "gemini-2.5-flash", KeyEnv: "GEMINI_API_KEY", NeedKey: true},
		Description: "Google Gemini. Free tier with a free AI Studio key.",
	},
	"openai": {
		Settings:    Settings{Kind: "openai", BaseURL: "https://api.openai.com/v1", Model: "gpt-4.1-mini", KeyEnv: "OPENAI_API_KEY", NeedKey: true},
		Description: "OpenAI API (paid).",
	},
}

// PresetNames returns preset names in a stable order.
func PresetNames() []string {
	names := make([]string, 0, len(Presets))
	for n := range Presets {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

const maxResponseBytes int64 = 1 << 20

var httpClient = &http.Client{
	Timeout:       60 * time.Second,
	CheckRedirect: checkRedirect,
}

func readBounded(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("response body exceeds %d bytes", limit)
	}
	return data, nil
}

func validateEndpoint(name, rawURL, apiKey string) error {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return fmt.Errorf("provider %q: invalid base URL %q", name, rawURL)
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
		return nil
	case "http":
		if apiKey != "" && !IsLocalURL(rawURL) {
			return fmt.Errorf("provider %q: refusing to send API key over non-local http URL %q (use https)", name, rawURL)
		}
		return nil
	default:
		return fmt.Errorf("provider %q: unsupported URL scheme %q (use https or http)", name, u.Scheme)
	}
}

func checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return fmt.Errorf("stopped after 10 redirects")
	}
	if len(via) > 0 {
		orig := via[0].URL
		next := req.URL
		if !strings.EqualFold(orig.Host, next.Host) {
			return fmt.Errorf("refusing cross-host redirect from %q to %q", orig.Host, next.Host)
		}
		if strings.EqualFold(orig.Scheme, "https") && !strings.EqualFold(next.Scheme, "https") {
			return fmt.Errorf("refusing redirect downgrade from https to %q", next.Scheme)
		}
	}
	return nil
}

type payloadProvider interface {
	Provider
	buildPayload(req Request) (string, []byte, error)
}

func build(name string, s Settings) (payloadProvider, error) {
	switch s.Kind {
	case "anthropic":
		return &Anthropic{name: name, s: s}, nil
	case "openai", "":
		return &OpenAICompat{name: name, s: s}, nil
	default:
		return nil, fmt.Errorf("provider %q: unknown kind %q (use \"anthropic\" or \"openai\")", name, s.Kind)
	}
}

// New builds a Provider from settings.
func New(name string, s Settings) (Provider, error) {
	if s.NeedKey && s.APIKey == "" {
		hint := s.KeyEnv
		if hint == "" {
			hint = "an API key"
		}
		if s.KeyHint != "" {
			return nil, fmt.Errorf("provider %q needs an API key: set %s or run `nlsh key set %s` (%s)", name, hint, name, s.KeyHint)
		}
		return nil, fmt.Errorf("provider %q needs an API key: set %s or run `nlsh key set %s`", name, hint, name)
	}
	if err := validateEndpoint(name, s.BaseURL, s.APIKey); err != nil {
		return nil, err
	}
	return build(name, s)
}

// IsLocalURL reports whether rawURL targets the local machine (localhost or a
// loopback IP address). Malformed URLs return false.
func IsLocalURL(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// BuildPayload builds the endpoint URL and JSON request body for the named
// provider without checking API keys or making network calls.
func BuildPayload(name string, s Settings, req Request) (string, []byte, error) {
	p, err := build(name, s)
	if err != nil {
		return "", nil, err
	}
	return p.buildPayload(req)
}

package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// OpenAICompat talks to any /chat/completions endpoint in the OpenAI wire
// format. That covers Ollama, LM Studio, Groq, OpenRouter, Gemini and OpenAI.
type OpenAICompat struct {
	name string
	s    Settings
}

func (o *OpenAICompat) Name() string { return o.name }

// reasoningHeadroom is the extra token allowance for models that always reason
// before replying.
const reasoningHeadroom = 1024

// isHost reports whether the provider's endpoint is on the given host.
func (o *OpenAICompat) isHost(host string) bool {
	u, err := url.Parse(o.s.BaseURL)
	return err == nil && strings.EqualFold(u.Hostname(), host)
}

// isModel reports whether model is name or a dated snapshot of it.
func isModel(model, name string) bool {
	return model == name || strings.HasPrefix(model, name+"-20")
}

func (o *OpenAICompat) buildPayload(req Request) (string, []byte, error) {
	type msg struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	body := struct {
		Model               string   `json:"model"`
		Messages            []msg    `json:"messages"`
		MaxTokens           int      `json:"max_tokens,omitempty"`
		MaxCompletionTokens int      `json:"max_completion_tokens,omitempty"`
		ReasoningEffort     string   `json:"reasoning_effort,omitempty"`
		IncludeReasoning    *bool    `json:"include_reasoning,omitempty"`
		Temperature         *float64 `json:"temperature,omitempty"`
	}{Model: o.s.Model}
	temperature, includeReasoning := 0.0, false
	switch {
	case o.isHost("api.openai.com") && isModel(o.s.Model, "gpt-6-luna"):
		// Reasons by default, which would use up the reply's token limit, so
		// turn that off. Temperature is left out as a precaution: the model
		// rejects it while reasoning, and some endpoints reject it always.
		body.MaxCompletionTokens = req.MaxTokens
		body.ReasoningEffort = "none"
	case o.isHost("api.groq.com") && strings.HasPrefix(o.s.Model, "openai/gpt-oss-"):
		// Reasoning can't be turned off and counts towards the limit, so keep
		// it low and leave room for it on top of the reply.
		if req.MaxTokens > 0 {
			body.MaxCompletionTokens = req.MaxTokens + reasoningHeadroom
		}
		body.ReasoningEffort = "low"
		body.IncludeReasoning = &includeReasoning
		body.Temperature = &temperature
	default:
		body.MaxTokens = req.MaxTokens
		body.Temperature = &temperature
	}
	if req.System != "" {
		body.Messages = append(body.Messages, msg{"system", req.System})
	}
	for _, m := range req.Messages {
		body.Messages = append(body.Messages, msg(m))
	}
	buf, err := json.Marshal(body)
	if err != nil {
		return "", nil, err
	}
	return strings.TrimRight(o.s.BaseURL, "/") + "/chat/completions", buf, nil
}

func (o *OpenAICompat) Complete(ctx context.Context, req Request) (string, error) {
	url, buf, err := o.buildPayload(req)
	if err != nil {
		return "", err
	}
	// Defence in depth: re-check the final request URL even though New validates BaseURL.
	if err := validateEndpoint(o.name, url, o.s.APIKey); err != nil {
		return "", err
	}
	hreq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(buf))
	if err != nil {
		return "", err
	}
	hreq.Header.Set("content-type", "application/json")
	if o.s.APIKey != "" {
		hreq.Header.Set("authorization", "Bearer "+o.s.APIKey)
	}

	resp, err := httpClient.Do(hreq)
	if err != nil {
		if strings.Contains(err.Error(), "connection refused") && strings.Contains(o.s.BaseURL, "11434") {
			return "", fmt.Errorf("%s: can't reach Ollama at %s (is it running? try `ollama serve`)", o.name, o.s.BaseURL)
		}
		return "", fmt.Errorf("%s: %w", o.name, err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := readBounded(resp.Body, maxResponseBytes)
	if err != nil {
		return "", fmt.Errorf("%s: %w", o.name, err)
	}

	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.Unmarshal(raw, &out)
	if resp.StatusCode != http.StatusOK {
		if out.Error != nil && out.Error.Message != "" {
			return "", fmt.Errorf("%s: %s (HTTP %d)", o.name, out.Error.Message, resp.StatusCode)
		}
		return "", fmt.Errorf("%s: HTTP %d", o.name, resp.StatusCode)
	}
	if len(out.Choices) == 0 {
		return "", fmt.Errorf("%s: empty reply", o.name)
	}
	choice := out.Choices[0]
	if strings.TrimSpace(choice.Message.Content) == "" {
		// For example, reasoning used up the whole token limit ("length").
		if choice.FinishReason != "" {
			return "", fmt.Errorf("%s: empty reply (finish_reason: %q)", o.name, choice.FinishReason)
		}
		return "", fmt.Errorf("%s: empty reply", o.name)
	}
	return choice.Message.Content, nil
}

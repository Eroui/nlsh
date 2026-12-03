package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// Anthropic talks to the Claude Messages API.
type Anthropic struct {
	name string
	s    Settings
}

func (a *Anthropic) Name() string { return a.name }

func (a *Anthropic) buildPayload(req Request) (string, []byte, error) {
	type msg struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	body := struct {
		Model     string `json:"model"`
		MaxTokens int    `json:"max_tokens"`
		System    string `json:"system,omitempty"`
		Messages  []msg  `json:"messages"`
	}{Model: a.s.Model, MaxTokens: req.MaxTokens, System: req.System}
	for _, m := range req.Messages {
		body.Messages = append(body.Messages, msg(m))
	}
	buf, err := json.Marshal(body)
	if err != nil {
		return "", nil, err
	}
	url := strings.TrimRight(a.s.BaseURL, "/") + "/v1/messages"
	return url, buf, nil
}

func (a *Anthropic) Complete(ctx context.Context, req Request) (string, error) {
	url, buf, err := a.buildPayload(req)
	if err != nil {
		return "", err
	}
	// Defence in depth: re-check the final request URL even though New validates BaseURL.
	if err := validateEndpoint(a.name, url, a.s.APIKey); err != nil {
		return "", err
	}
	hreq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(buf))
	if err != nil {
		return "", err
	}
	hreq.Header.Set("content-type", "application/json")
	hreq.Header.Set("x-api-key", a.s.APIKey)
	hreq.Header.Set("anthropic-version", "2023-06-01")

	resp, err := httpClient.Do(hreq)
	if err != nil {
		return "", fmt.Errorf("anthropic: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := readBounded(resp.Body, maxResponseBytes)
	if err != nil {
		return "", fmt.Errorf("anthropic: %w", err)
	}

	var out struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.Unmarshal(raw, &out)
	if resp.StatusCode != http.StatusOK {
		if out.Error != nil {
			return "", fmt.Errorf("anthropic: %s (HTTP %d)", out.Error.Message, resp.StatusCode)
		}
		return "", fmt.Errorf("anthropic: HTTP %d", resp.StatusCode)
	}
	var sb strings.Builder
	for _, c := range out.Content {
		if c.Type == "text" {
			sb.WriteString(c.Text)
		}
	}
	return sb.String(), nil
}

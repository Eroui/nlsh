package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"nlsh/internal/config"
)

func TestWriteDryRun(t *testing.T) {
	home := t.TempDir()
	work := filepath.Join(home, "proj")
	if err := os.MkdirAll(work, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "secret_file.txt"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Chdir(work)
	t.Setenv("NLSH_NO_KEYCHAIN", "1")
	t.Setenv("NLSH_CONFIG", filepath.Join(home, "missing.json"))
	t.Setenv("NLSH_API_KEY", "")
	t.Setenv("GROQ_API_KEY", "")

	cfg, err := config.Load("groq", "")
	if err != nil {
		t.Fatal(err)
	}

	var txt bytes.Buffer
	if err := writeDryRun(&txt, cfg, "list files", "text"); err != nil {
		t.Fatal(err)
	}
	out := txt.String()
	if !strings.Contains(out, "POST https://api.groq.com/openai/v1/chat/completions") {
		t.Errorf("missing endpoint in text output:\n%s", out)
	}
	if !strings.Contains(out, "send_dir_listing: false") {
		t.Errorf("missing send_dir_listing in text output:\n%s", out)
	}
	if strings.Contains(out, "secret_file.txt") || strings.Contains(out, "Directory contents") {
		t.Errorf("directory listing leaked for cloud dry-run:\n%s", out)
	}
	if !strings.Contains(out, "~/proj") || strings.Contains(out, home) {
		t.Errorf("expected ~/proj and no full home path in:\n%s", out)
	}

	var js bytes.Buffer
	if err := writeDryRun(&js, cfg, "list files", "json"); err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		Provider       string          `json:"provider"`
		URL            string          `json:"url"`
		SendDirListing bool            `json:"send_dir_listing"`
		Payload        json.RawMessage `json:"payload"`
	}
	if err := json.Unmarshal(js.Bytes(), &parsed); err != nil {
		t.Fatalf("invalid json dry-run output: %v\n%s", err, js.String())
	}
	if parsed.Provider != "groq" || parsed.SendDirListing || parsed.URL != "https://api.groq.com/openai/v1/chat/completions" || len(parsed.Payload) == 0 {
		t.Errorf("unexpected parsed json: %+v", parsed)
	}
}

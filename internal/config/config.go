// Package config loads nlsh settings from ~/.config/nlsh/config.json, env
// vars and the macOS Keychain, and resolves them into provider settings.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/Eroui/nlsh/internal/provider"
)

// ProviderOverride lets the config file tweak a preset or define a new
// OpenAI-compatible endpoint.
type ProviderOverride struct {
	Kind    string `json:"kind,omitempty"`
	BaseURL string `json:"base_url,omitempty"`
	Model   string `json:"model,omitempty"`
	KeyEnv  string `json:"key_env,omitempty"`
	NeedKey *bool  `json:"need_key,omitempty"`
}

// File is the on-disk config.
type File struct {
	Provider       string                      `json:"provider,omitempty"`
	Model          string                      `json:"model,omitempty"`
	SendDirListing *bool                       `json:"send_dir_listing,omitempty"`
	SendToolList   *bool                       `json:"send_tool_list,omitempty"`
	Learn          *bool                       `json:"learn,omitempty"`
	Providers      map[string]ProviderOverride `json:"providers,omitempty"`
}

// Resolved is the effective configuration.
type Resolved struct {
	ProviderName   string
	Settings       provider.Settings
	SendDirListing bool
	SendToolList   bool
	// LearnLog records accepted suggestions in the local history file.
	LearnLog bool
	// LearnExamples sends a few relevant past ones to the model as examples.
	LearnExamples bool
	Path          string
}

// KeychainService is the Keychain service name keys are stored under.
const KeychainService = "nlsh"

// Path returns the config file path.
func Path() string {
	if p := os.Getenv("NLSH_CONFIG"); p != "" {
		return p
	}
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "nlsh", "config.json")
}

// Load reads the config file (missing is fine) and applies env overrides.
// providerFlag/modelFlag come from the command line and win over everything.
func Load(providerFlag, modelFlag string) (Resolved, error) {
	var f File
	path := Path()
	if b, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(b, &f); err != nil {
			return Resolved{}, fmt.Errorf("config %s: %w", path, err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return Resolved{}, err
	}

	name := first(providerFlag, os.Getenv("NLSH_PROVIDER"), f.Provider, "ollama")
	preset, known := provider.Presets[name]
	ov, hasOv := f.Providers[name]
	if !known && !hasOv {
		return Resolved{}, fmt.Errorf("unknown provider %q (known: %s; or define it under \"providers\" in %s)",
			name, strings.Join(provider.PresetNames(), ", "), path)
	}
	s := preset.Settings
	if hasOv {
		s.Kind = first(ov.Kind, s.Kind)
		s.BaseURL = first(ov.BaseURL, s.BaseURL)
		s.Model = first(ov.Model, s.Model)
		s.KeyEnv = first(ov.KeyEnv, s.KeyEnv)
		if ov.NeedKey != nil {
			s.NeedKey = *ov.NeedKey
		}
	}
	s.BaseURL = first(os.Getenv("NLSH_BASE_URL"), s.BaseURL)
	s.Model = first(modelFlag, os.Getenv("NLSH_MODEL"), f.Model, s.Model)
	s.APIKey, s.KeyHint = lookupKey(name, s.KeyEnv)

	listing := provider.IsLocalURL(s.BaseURL)
	if f.SendDirListing != nil {
		listing = *f.SendDirListing
	}
	tools := true
	if f.SendToolList != nil {
		tools = *f.SendToolList
	}
	// Unset: always log locally, but only send examples to local providers.
	learnLog, learnExamples := true, provider.IsLocalURL(s.BaseURL)
	if f.Learn != nil {
		learnLog, learnExamples = *f.Learn, *f.Learn
	}
	return Resolved{ProviderName: name, Settings: s, SendDirListing: listing, SendToolList: tools,
		LearnLog: learnLog, LearnExamples: learnExamples, Path: path}, nil
}

// lookupKey checks NLSH_API_KEY (when scoped to name via NLSH_API_KEY_PROVIDER
// or NLSH_PROVIDER), the provider's env var, then the Keychain.
func lookupKey(name, keyEnv string) (string, string) {
	var hint string
	if k := os.Getenv("NLSH_API_KEY"); k != "" {
		scope := first(os.Getenv("NLSH_API_KEY_PROVIDER"), os.Getenv("NLSH_PROVIDER"))
		if scope == name {
			return k, ""
		}
		if scope == "" {
			hint = fmt.Sprintf("NLSH_API_KEY is set but unscoped; set NLSH_API_KEY_PROVIDER=%s", name)
		} else {
			hint = fmt.Sprintf("NLSH_API_KEY is set but scoped to %q; set NLSH_API_KEY_PROVIDER=%s", scope, name)
		}
	}
	if keyEnv != "" {
		if k := os.Getenv(keyEnv); k != "" {
			return k, ""
		}
	}
	if k := KeychainGet(name); k != "" {
		return k, ""
	}
	return "", hint
}

// KeychainGet reads a key stored with `nlsh key set <provider>`.
func KeychainGet(name string) string {
	if os.Getenv("NLSH_NO_KEYCHAIN") != "" {
		return ""
	}
	out, err := exec.Command("security", "find-generic-password", "-s", KeychainService, "-a", name, "-w").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func first(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Eroui/nlsh/internal/provider"
)

func TestSendDirListingDefaults(t *testing.T) {
	t.Setenv("NLSH_NO_KEYCHAIN", "1")
	t.Setenv("NLSH_CONFIG", filepath.Join(t.TempDir(), "missing.json"))
	t.Setenv("NLSH_PROVIDER", "")
	t.Setenv("NLSH_MODEL", "")
	t.Setenv("NLSH_BASE_URL", "")
	t.Setenv("NLSH_API_KEY", "")

	cfg, err := Load("ollama", "")
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.SendDirListing {
		t.Errorf("ollama SendDirListing = false, want true")
	}

	for _, cloud := range []string{"groq", "anthropic", "openai", "gemini", "openrouter"} {
		cfg, err := Load(cloud, "")
		if err != nil {
			t.Fatal(err)
		}
		if cfg.SendDirListing {
			t.Errorf("cloud provider %s SendDirListing = true, want false", cloud)
		}
	}

	// Overriding ollama to a remote base URL flips default off.
	t.Setenv("NLSH_BASE_URL", "https://ollama.example.com/v1")
	cfg, err = Load("ollama", "")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SendDirListing {
		t.Errorf("remote ollama SendDirListing = true, want false")
	}
	t.Setenv("NLSH_BASE_URL", "")

	// Explicit config values override defaults in both directions.
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	t.Setenv("NLSH_CONFIG", cfgPath)

	if err := os.WriteFile(cfgPath, []byte(`{"provider":"groq","send_dir_listing":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load("", "")
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.SendDirListing {
		t.Errorf("explicit true for groq: got false, want true")
	}

	if err := os.WriteFile(cfgPath, []byte(`{"provider":"ollama","send_dir_listing":false}`), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load("", "")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SendDirListing {
		t.Errorf("explicit false for ollama: got true, want false")
	}
}

func TestAPIKeyScoping(t *testing.T) {
	t.Setenv("NLSH_NO_KEYCHAIN", "1")
	t.Setenv("NLSH_CONFIG", filepath.Join(t.TempDir(), "missing.json"))
	t.Setenv("NLSH_PROVIDER", "")
	t.Setenv("NLSH_MODEL", "")
	t.Setenv("NLSH_BASE_URL", "")
	t.Setenv("NLSH_API_KEY", "sk-generic")
	t.Setenv("NLSH_API_KEY_PROVIDER", "")
	t.Setenv("GROQ_API_KEY", "")

	// Unscoped NLSH_API_KEY must not be sent to any provider and explains why.
	cfg, err := Load("groq", "")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Settings.APIKey != "" {
		t.Errorf("unscoped NLSH_API_KEY = %q, want empty", cfg.Settings.APIKey)
	}
	if !strings.Contains(cfg.Settings.KeyHint, "unscoped") || !strings.Contains(cfg.Settings.KeyHint, "NLSH_API_KEY_PROVIDER=groq") {
		t.Errorf("unscoped KeyHint = %q, want unscoped hint", cfg.Settings.KeyHint)
	}
	if _, err := provider.New(cfg.ProviderName, cfg.Settings); err == nil || !strings.Contains(err.Error(), "NLSH_API_KEY is set but unscoped; set NLSH_API_KEY_PROVIDER=groq") {
		t.Errorf("provider.New err = %v, want unscoped hint", err)
	}

	// NLSH_PROVIDER scopes NLSH_API_KEY to that provider.
	t.Setenv("NLSH_PROVIDER", "groq")
	cfg, err = Load("", "")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ProviderName != "groq" || cfg.Settings.APIKey != "sk-generic" || cfg.Settings.KeyHint != "" {
		t.Errorf("scoped via NLSH_PROVIDER: provider=%q key=%q hint=%q", cfg.ProviderName, cfg.Settings.APIKey, cfg.Settings.KeyHint)
	}

	// Switching provider via flag must not send another provider's scoped key,
	// and surfaces the mismatch if no provider-specific key is set.
	t.Setenv("NLSH_PROVIDER", "anthropic")
	cfg, err = Load("groq", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.New(cfg.ProviderName, cfg.Settings); err == nil || !strings.Contains(err.Error(), `NLSH_API_KEY is set but scoped to "anthropic"; set NLSH_API_KEY_PROVIDER=groq`) {
		t.Errorf("provider.New mismatch err = %v", err)
	}

	// Provider-specific env var still works and clears KeyHint.
	t.Setenv("GROQ_API_KEY", "sk-groq")
	cfg, err = Load("groq", "")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Settings.APIKey != "sk-groq" || cfg.Settings.KeyHint != "" {
		t.Errorf("provider flag override got key=%q hint=%q, want sk-groq and empty hint", cfg.Settings.APIKey, cfg.Settings.KeyHint)
	}

	// NLSH_API_KEY_PROVIDER explicitly scopes NLSH_API_KEY over NLSH_PROVIDER.
	t.Setenv("NLSH_API_KEY_PROVIDER", "groq")
	cfg, err = Load("groq", "")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Settings.APIKey != "sk-generic" || cfg.Settings.KeyHint != "" {
		t.Errorf("scoped via NLSH_API_KEY_PROVIDER got key=%q hint=%q", cfg.Settings.APIKey, cfg.Settings.KeyHint)
	}
}

func TestSendToolList(t *testing.T) {
	t.Setenv("NLSH_NO_KEYCHAIN", "1")
	t.Setenv("NLSH_PROVIDER", "")
	t.Setenv("NLSH_MODEL", "")
	t.Setenv("NLSH_BASE_URL", "")
	t.Setenv("NLSH_API_KEY", "")

	t.Setenv("NLSH_CONFIG", filepath.Join(t.TempDir(), "missing.json"))
	cfg, err := Load("groq", "")
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.SendToolList {
		t.Error("SendToolList defaults to false, want true")
	}

	cfgPath := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(cfgPath, []byte(`{"send_tool_list": false}`), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NLSH_CONFIG", cfgPath)
	cfg, err = Load("ollama", "")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SendToolList {
		t.Error(`"send_tool_list": false was ignored`)
	}
}

func TestLearnDefaults(t *testing.T) {
	t.Setenv("NLSH_NO_KEYCHAIN", "1")
	t.Setenv("NLSH_PROVIDER", "")
	t.Setenv("NLSH_MODEL", "")
	t.Setenv("NLSH_BASE_URL", "")
	t.Setenv("NLSH_API_KEY", "")
	t.Setenv("NLSH_CONFIG", filepath.Join(t.TempDir(), "missing.json"))

	local, _ := Load("ollama", "")
	cloud, _ := Load("groq", "")
	if !local.LearnLog || !local.LearnExamples {
		t.Errorf("ollama: log %v examples %v, want both on", local.LearnLog, local.LearnExamples)
	}
	if !cloud.LearnLog || cloud.LearnExamples {
		t.Errorf("groq: log %v examples %v, want log on, examples off", cloud.LearnLog, cloud.LearnExamples)
	}

	for _, v := range []bool{true, false} {
		p := filepath.Join(t.TempDir(), "c.json")
		if err := os.WriteFile(p, []byte(fmt.Sprintf(`{"learn": %v}`, v)), 0600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("NLSH_CONFIG", p)
		cfg, err := Load("groq", "")
		if err != nil {
			t.Fatal(err)
		}
		if cfg.LearnLog != v || cfg.LearnExamples != v {
			t.Errorf(`"learn": %v gave log %v examples %v`, v, cfg.LearnLog, cfg.LearnExamples)
		}
	}
}

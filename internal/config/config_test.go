package config

import (
	"os"
	"path/filepath"
	"testing"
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

	// Unscoped NLSH_API_KEY must not be sent to any provider.
	cfg, err := Load("groq", "")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Settings.APIKey != "" {
		t.Errorf("unscoped NLSH_API_KEY = %q, want empty", cfg.Settings.APIKey)
	}

	// NLSH_PROVIDER scopes NLSH_API_KEY to that provider.
	t.Setenv("NLSH_PROVIDER", "groq")
	cfg, err = Load("", "")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ProviderName != "groq" || cfg.Settings.APIKey != "sk-generic" {
		t.Errorf("scoped via NLSH_PROVIDER: provider=%q key=%q", cfg.ProviderName, cfg.Settings.APIKey)
	}

	// Switching provider via flag must not send another provider's scoped key;
	// provider-specific env var still works.
	t.Setenv("NLSH_PROVIDER", "anthropic")
	t.Setenv("GROQ_API_KEY", "sk-groq")
	cfg, err = Load("groq", "")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Settings.APIKey != "sk-groq" {
		t.Errorf("provider flag override got key=%q, want sk-groq", cfg.Settings.APIKey)
	}

	// NLSH_API_KEY_PROVIDER explicitly scopes NLSH_API_KEY over NLSH_PROVIDER.
	t.Setenv("NLSH_API_KEY_PROVIDER", "groq")
	cfg, err = Load("groq", "")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Settings.APIKey != "sk-generic" {
		t.Errorf("scoped via NLSH_API_KEY_PROVIDER got key=%q, want sk-generic", cfg.Settings.APIKey)
	}
}

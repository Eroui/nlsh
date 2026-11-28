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

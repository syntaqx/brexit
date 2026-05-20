package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadAppliesDotenvWithoutOverridingProcessEnv(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("BREXIT_CARDS=local\nBREXIT_BANKING=increase-sandbox\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".env.local"), []byte("BREXIT_CARDS=lithic-sandbox\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	unsetCapabilityEnv(t)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if got := cfg.CapabilityAdapter("cards"); got != "lithic-sandbox" {
		t.Errorf("cards: got %q, want lithic-sandbox", got)
	}
	if got := cfg.CapabilityAdapter("banking"); got != "increase-sandbox" {
		t.Errorf("banking: got %q, want increase-sandbox", got)
	}
}

func TestProductionRequiresConfirmation(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	unsetCapabilityEnv(t)
	t.Setenv("BREXIT_ENV", "production")
	t.Setenv("BREXIT_CONFIRM_PRODUCTION", "")

	if _, err := Load(); err == nil {
		t.Fatal("expected production guard to refuse start")
	}
}

// unsetCapabilityEnv removes BREXIT_* capability variables for the duration
// of the test and restores them afterward.
func unsetCapabilityEnv(t *testing.T) {
	t.Helper()
	keys := []string{"BREXIT_ENV", "BREXIT_CONFIRM_PRODUCTION"}
	for _, k := range CapabilityKeys {
		keys = append(keys, "BREXIT_"+upper(k))
	}
	for _, k := range keys {
		orig, existed := os.LookupEnv(k)
		_ = os.Unsetenv(k)
		k := k
		t.Cleanup(func() {
			if existed {
				_ = os.Setenv(k, orig)
			} else {
				_ = os.Unsetenv(k)
			}
		})
	}
}

func upper(s string) string {
	out := make([]byte, len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' {
			c -= 32
		}
		out[i] = c
	}
	return string(out)
}

package officeapp

import "testing"

func TestNormalizeSettingsKeepsCustomRelayToken(t *testing.T) {
	cfg := defaultSettings()
	cfg.RelayToken = "  custom-token-for-self-hosted-relay  "
	normalizeSettings(&cfg)
	if cfg.RelayToken != "custom-token-for-self-hosted-relay" {
		t.Fatalf("got %q", cfg.RelayToken)
	}
}

func TestNormalizeSettingsFallsBackToDefaultRelayToken(t *testing.T) {
	cfg := defaultSettings()
	cfg.RelayToken = "   "
	normalizeSettings(&cfg)
	if cfg.RelayToken != defaultRelayToken {
		t.Fatalf("got %q", cfg.RelayToken)
	}
}

func TestSaveKeepsCurrentTokenWhenBlank(t *testing.T) {
	store := &settingsStore{path: t.TempDir() + "/settings.json"}
	store.current = defaultSettings()
	store.current.RelayToken = "kept-custom-token"

	next := store.current
	next.RelayToken = ""
	if err := store.Save(next); err != nil {
		t.Fatal(err)
	}
	if store.Get().RelayToken != "kept-custom-token" {
		t.Fatalf("got %q", store.Get().RelayToken)
	}
}

func TestDefaultSettingsDisableIPv6Listen(t *testing.T) {
	cfg := defaultSettings()
	if cfg.ListenIPv6 {
		t.Fatal("IPv6 listen should be disabled by default")
	}
}

func TestSaveUsesCustomRelayToken(t *testing.T) {
	store := &settingsStore{path: t.TempDir() + "/settings.json"}
	store.current = defaultSettings()

	next := store.current
	next.RelayToken = "self-hosted-token"
	if err := store.Save(next); err != nil {
		t.Fatal(err)
	}
	if store.Get().RelayToken != "self-hosted-token" {
		t.Fatalf("got %q", store.Get().RelayToken)
	}
}

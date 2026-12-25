package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStarterEquipmentEnabledDefaultsTrue(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "server.toml")
	// Existing deployments' config files do not contain the key yet.
	if err := os.WriteFile(p, []byte("[character]\ndefault_slots = 6\nauto_create_accounts = true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(p)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cfg.Character.StarterEquipmentEnabled {
		t.Fatalf("starter_equipment_enabled should default to true when key is absent")
	}
}

func TestStarterEquipmentEnabledCanBeDisabledViaTOML(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "server.toml")
	if err := os.WriteFile(p, []byte("[character]\nstarter_equipment_enabled = false\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(p)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Character.StarterEquipmentEnabled {
		t.Fatalf("starter_equipment_enabled=false in TOML must disable the feature")
	}
}

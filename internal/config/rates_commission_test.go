package config

import (
	"os"
	"path/filepath"
	"testing"
)

// 12/31 委託測試參數（COMMISSION-TEST-RATES-20261230.md）：
//   - 打怪經驗 = 經典版怪物基礎經驗 × 5
//   - 掉寶 / 掉金 / 武器與防具強化概率 = 經典版原值（1x；weapon 0.68 / armor 0.52）
//   - 測試 profile 為獨立檔案（config/server.commission-20261231.toml），
//     正式環境預設 config/server.toml 不得啟用任何測試倍率。
//   - 新創角色金幣：正式預設 20000，測試 profile 1000000000。

func loadConfigFile(t *testing.T, rel string) *Config {
	t.Helper()
	cfg, err := Load(filepath.Join("..", "..", "config", rel))
	if err != nil {
		t.Fatalf("Load(%s): %v", rel, err)
	}
	return cfg
}

func TestFormalConfigsKeepClassicOneXAndNoTestRates(t *testing.T) {
	for _, rel := range []string{"server.toml", "server.docker.toml"} {
		cfg := loadConfigFile(t, rel)

		if cfg.Rates.ExpRate != 1 {
			t.Errorf("%s: exp_rate=%v want 1 (formal default must not enable test multiplier)", rel, cfg.Rates.ExpRate)
		}
		if cfg.Rates.DropRate != 1 {
			t.Errorf("%s: drop_rate=%v want 1", rel, cfg.Rates.DropRate)
		}
		if cfg.Rates.GoldRate != 1 {
			t.Errorf("%s: gold_rate=%v want 1", rel, cfg.Rates.GoldRate)
		}
		if cfg.Rates.LawfulRate != 1.0 {
			t.Errorf("%s: lawful_rate=%v want 1.0", rel, cfg.Rates.LawfulRate)
		}
		if cfg.Rates.PetExpRate != 1.0 {
			t.Errorf("%s: pet_exp_rate=%v want 1.0", rel, cfg.Rates.PetExpRate)
		}
		if cfg.Enchant.WeaponChance != 0.68 {
			t.Errorf("%s: weapon_chance=%v want classic 0.68", rel, cfg.Enchant.WeaponChance)
		}
		if cfg.Enchant.ArmorChance != 0.52 {
			t.Errorf("%s: armor_chance=%v want classic 0.52", rel, cfg.Enchant.ArmorChance)
		}
		if cfg.Character.StarterAdenaCount != 20000 {
			t.Errorf("%s: starter_adena_count=%d want formal default 20000", rel, cfg.Character.StarterAdenaCount)
		}
	}
}

func TestCommissionTestProfileValues(t *testing.T) {
	cfg := loadConfigFile(t, "server.commission-20261231.toml")

	if cfg.Rates.ExpRate != 5 {
		t.Errorf("commission profile: exp_rate=%v want 5 (classic monster base exp x5)", cfg.Rates.ExpRate)
	}
	if cfg.Rates.DropRate != 1 {
		t.Errorf("commission profile: drop_rate=%v want 1 (classic original)", cfg.Rates.DropRate)
	}
	if cfg.Rates.GoldRate != 1 {
		t.Errorf("commission profile: gold_rate=%v want 1 (classic original)", cfg.Rates.GoldRate)
	}
	if cfg.Rates.LawfulRate != 1.0 {
		t.Errorf("commission profile: lawful_rate=%v want 1.0 (unchanged)", cfg.Rates.LawfulRate)
	}
	if cfg.Rates.PetExpRate != 1.0 {
		t.Errorf("commission profile: pet_exp_rate=%v want 1.0 (unchanged)", cfg.Rates.PetExpRate)
	}
	if cfg.Enchant.WeaponChance != 0.68 {
		t.Errorf("commission profile: weapon_chance=%v want classic 0.68", cfg.Enchant.WeaponChance)
	}
	if cfg.Enchant.ArmorChance != 0.52 {
		t.Errorf("commission profile: armor_chance=%v want classic 0.52", cfg.Enchant.ArmorChance)
	}
	if !cfg.Character.StarterEquipmentEnabled {
		t.Errorf("commission profile: starter_equipment_enabled must be true")
	}
	if cfg.Character.StarterAdenaCount != 1000000000 {
		t.Errorf("commission profile: starter_adena_count=%d want 1000000000", cfg.Character.StarterAdenaCount)
	}
}

func TestDefaultsWithoutKeysStayClassicAndFormal(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "server.toml")
	// 舊部署的設定檔可能沒有新欄位：必須回落到正式預設值，不得是測試倍率。
	if err := os.WriteFile(p, []byte("[server]\nname = \"legacy\"\n[character]\ndefault_slots = 6\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(p)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Rates.ExpRate != 1 || cfg.Rates.DropRate != 1 || cfg.Rates.GoldRate != 1 {
		t.Fatalf("rates defaults must be 1x, got exp=%v drop=%v gold=%v",
			cfg.Rates.ExpRate, cfg.Rates.DropRate, cfg.Rates.GoldRate)
	}
	if cfg.Rates.LawfulRate != 1.0 || cfg.Rates.PetExpRate != 1.0 {
		t.Fatalf("lawful/pet defaults must be 1.0, got lawful=%v pet=%v", cfg.Rates.LawfulRate, cfg.Rates.PetExpRate)
	}
	if cfg.Enchant.WeaponChance != 0.68 || cfg.Enchant.ArmorChance != 0.52 {
		t.Fatalf("enchant defaults must be classic 0.68/0.52, got %v/%v", cfg.Enchant.WeaponChance, cfg.Enchant.ArmorChance)
	}
	if cfg.Character.StarterAdenaCount != 20000 {
		t.Fatalf("starter_adena_count default=%d want 20000", cfg.Character.StarterAdenaCount)
	}
}

func TestStarterAdenaCountParsedFromTOML(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "server.toml")
	if err := os.WriteFile(p, []byte("[character]\nstarter_adena_count = 1000000000\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(p)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Character.StarterAdenaCount != 1000000000 {
		t.Fatalf("starter_adena_count=%d want 1000000000", cfg.Character.StarterAdenaCount)
	}
}

func TestCommissionProfileIsOptInNotTheDefaultFormalFile(t *testing.T) {
	// cmd/l1jgo 未設定 L1JGO_CONFIG 時載入 config/server.toml（正式預設），
	// 測試 profile 必須另外以 L1JGO_CONFIG=config/server.commission-20261231.toml 選用。
	formal := loadConfigFile(t, "server.toml")
	commission := loadConfigFile(t, "server.commission-20261231.toml")
	if formal.Rates.ExpRate == commission.Rates.ExpRate {
		t.Fatalf("formal default must not equal commission test exp_rate (%v)", formal.Rates.ExpRate)
	}
	if formal.Character.StarterAdenaCount == commission.Character.StarterAdenaCount {
		t.Fatalf("formal default starter adena must not equal commission test value")
	}
}

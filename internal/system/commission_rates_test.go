package system

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/l1jgo/server/internal/config"
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/scripting"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// 12/31 委託測試參數回歸測試（COMMISSION-TEST-RATES-20261230.md）：
//   - 打怪經驗 = 經典版怪物基礎經驗 × 5，只作用於怪物擊殺基礎經驗一次（不疊乘）。
//   - 掉寶 / 掉金 = 經典版原值 1x（不放大、不截斷成必定掉落）。
//   - 武器 / 防具強化成功概率 = 經典版原值（weapon_chance 0.68 / armor_chance 0.52），
//     走既有的 scripts/item/enchant.lua 公式（weapon +6 safe 邊界 chance=84 → rnd<84 → 83%；
//     armor +4 safe 邊界 chance=77 → rnd<77 → 76%）。
// 這些測試直接載入 config/server.commission-20261231.toml，確認 profile 真的驅動行為。

func loadCommissionConfig(t *testing.T) *config.Config {
	t.Helper()
	cfg, err := config.Load("../../config/server.commission-20261231.toml")
	if err != nil {
		t.Fatalf("載入測試 profile 失敗: %v", err)
	}
	return cfg
}

func loadClassicItems(t *testing.T) *data.ItemTable {
	t.Helper()
	items, err := data.LoadItemTable(
		"../../data/yaml/weapon_list.yaml",
		"../../data/yaml/armor_list.yaml",
		"../../data/yaml/etcitem_list.yaml",
	)
	if err != nil {
		t.Fatalf("載入物品表失敗: %v", err)
	}
	return items
}

func newCommissionTestEngine(t *testing.T) *scripting.Engine {
	t.Helper()
	engine, err := scripting.NewEngine("../../scripts", zap.NewNop())
	if err != nil {
		t.Fatalf("建立 Lua engine 失敗: %v", err)
	}
	t.Cleanup(engine.Close)
	return engine
}

// TestCommissionProfileMonsterKillExpEqualsBaseTimesFive：
// 怪物基礎經驗 100，套用委託 profile 後擊殺只乘一次 → 500；正式 config（1x）→ 100。
func TestCommissionProfileMonsterKillExpEqualsBaseTimesFive(t *testing.T) {
	cases := []struct {
		name    string
		cfgPath string
		want    int32
	}{
		{"commission-x5", "../../config/server.commission-20261231.toml", 500},
		{"formal-1x", "../../config/server.toml", 100},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := config.Load(tc.cfgPath)
			if err != nil {
				t.Fatalf("載入 config 失敗: %v", err)
			}
			ws := world.NewState()
			player := addSkillTestPlayer(ws, &world.PlayerInfo{
				SessionID: 1,
				Session:   newSkillTestSession(t, 1),
				CharID:    1001,
				Name:      "hunter",
				X:         100,
				Y:         100,
				MapID:     4,
			})
			deps := &handler.Deps{
				World:     ws,
				Config:    cfg,
				Scripting: newCommissionTestEngine(t),
				Log:       zap.NewNop(),
				PvP:       &fakePvPManager{},
			}
			const baseExp int32 = 100
			npc := &world.NpcInfo{
				ID:    2001,
				NpcID: 45005,
				Impl:  "L1Monster",
				Name:  "mob",
				X:     101,
				Y:     100,
				MapID: 4,
				HP:    10,
				MaxHP: 10,
				Exp:   baseExp,
			}
			res := handleNpcDeath(npc, player, nil, deps)
			if player.Exp != tc.want {
				t.Fatalf("玩家獲得經驗=%d，期望 %d（基礎 %d）", player.Exp, tc.want, baseExp)
			}
			if res == nil || res.ExpGained != tc.want {
				t.Fatalf("NpcKillResult.ExpGained=%v，期望 %d", res, tc.want)
			}
		})
	}
}

// TestCommissionMonsterKillExpSplitAppliesMultiplierOnceBeforeShare：
// 多人打怪時先乘基礎經驗再一次分配，不是每人各乘一次；總和恰為 基礎×5。
func TestCommissionMonsterKillExpSplitAppliesMultiplierOnceBeforeShare(t *testing.T) {
	cfg := loadCommissionConfig(t)
	ws := world.NewState()
	p1 := addSkillTestPlayer(ws, &world.PlayerInfo{
		SessionID: 1, Session: newSkillTestSession(t, 1), CharID: 1001, Name: "p1", X: 100, Y: 100, MapID: 4,
	})
	p2 := addSkillTestPlayer(ws, &world.PlayerInfo{
		SessionID: 2, Session: newSkillTestSession(t, 2), CharID: 1002, Name: "p2", X: 100, Y: 100, MapID: 4,
	})
	deps := &handler.Deps{
		World:     ws,
		Config:    cfg,
		Scripting: newCommissionTestEngine(t),
		Log:       zap.NewNop(),
		PvP:       &fakePvPManager{},
	}
	npc := &world.NpcInfo{
		ID:       2002,
		NpcID:    45005,
		Impl:     "L1Monster",
		Name:     "mob",
		X:        101,
		Y:        100,
		MapID:    4,
		HP:       10,
		MaxHP:    10,
		Exp:      100,
		HateList: map[uint64]int32{1: 30, 2: 70},
	}
	res := handleNpcDeath(npc, p1, nil, deps)
	if res == nil || res.ExpGained != 500 {
		t.Fatalf("ExpGained=%v，期望 500", res)
	}
	if p1.Exp != 150 || p2.Exp != 350 {
		t.Fatalf("分配經驗 p1=%d p2=%d，期望 150/350（500 再按 30:70 分配）", p1.Exp, p2.Exp)
	}
	if p1.Exp+p2.Exp != 500 {
		t.Fatalf("總經驗=%d，期望 500（不得疊乘）", p1.Exp+p2.Exp)
	}
}

// TestCommissionNonKillExpChannelsAreNotMultiplied：
// addExp 本身不套倍率；任務/GM/木人等其他經驗渠道直接走 addExp，維持原值不 ×5。
func TestCommissionNonKillExpChannelsAreNotMultiplied(t *testing.T) {
	cfg := loadCommissionConfig(t)
	ws := world.NewState()
	player := addSkillTestPlayer(ws, &world.PlayerInfo{
		SessionID: 1, Session: newSkillTestSession(t, 1), CharID: 1001, Name: "q", X: 100, Y: 100, MapID: 4,
	})
	sys := &CombatSystem{deps: &handler.Deps{
		World:     ws,
		Config:    cfg,
		Scripting: newCommissionTestEngine(t),
		Log:       zap.NewNop(),
		PvP:       &fakePvPManager{},
	}}
	sys.AddExp(player, 100)
	if player.Exp != 100 {
		t.Fatalf("非怪物擊殺渠道經 addExp 後經驗=%d，期望 100（不得套用 exp_rate=5）", player.Exp)
	}
}

func newCommissionItemUseSystem(t *testing.T, ws *world.State, cfg *config.Config, drops *data.DropTable) *ItemUseSystem {
	t.Helper()
	return NewItemUseSystem(&handler.Deps{
		World:     ws,
		Config:    cfg,
		Scripting: newCommissionTestEngine(t),
		Items:     loadClassicItems(t),
		Drops:     drops,
		Log:       zap.NewNop(),
	})
}

// TestCommissionEnchantChancesKeepClassicOriginals：
// 以真實 Lua 公式與委託 profile（weapon 0.68 / armor 0.52）做端到端 EnchantItem 抽樣：
//   武器 +6（safe_enchant=6）：chance=floor((100+6*68)/6)=84，rnd∈1..100 <84 → 83%。
//   防具 +4（safe_enchant=4）：chance=floor((100+4*52)/4)=77，rnd∈1..100 <77 → 76%。
// 若被誤改為提升成功率（如 10 倍/1.0）或錯用預設值，比例會明顯偏離。
func TestCommissionEnchantChancesKeepClassicOriginals(t *testing.T) {
	cfg := loadCommissionConfig(t)
	if cfg.Enchant.WeaponChance != 0.68 || cfg.Enchant.ArmorChance != 0.52 {
		t.Fatalf("測試 profile 強化係數應為經典原值 0.68/0.52，got %v/%v", cfg.Enchant.WeaponChance, cfg.Enchant.ArmorChance)
	}
	ws := world.NewState()
	player := addSkillTestPlayer(ws, &world.PlayerInfo{
		SessionID: 1, Session: newSkillTestSession(t, 1), CharID: 1001, Name: "smith", X: 100, Y: 100, MapID: 4,
	})
	sys := newCommissionItemUseSystem(t, ws, cfg, nil)

	const trials = 3000
	runTrials := func(objBase int32, targetItemID, scrollItemID int32, startLvl int) (success int32, breakN int32) {
		items := sys.deps.Items
		targetInfo := items.Get(targetItemID)
		scrollInfo := items.Get(scrollItemID)
		if targetInfo == nil || scrollInfo == nil {
			t.Fatalf("找不到測試物品 target=%d scroll=%d", targetItemID, scrollItemID)
		}
		for i := 0; i < trials; i++ {
			objID := objBase + int32(i)*2
			scrollObjID := objID + 1
			target := player.Inv.AddItemWithID(objID, targetItemID, 1, targetInfo.Name, targetInfo.InvGfx, targetInfo.Weight, false, 1)
			target.EnchantLvl = int8(startLvl)
			scroll := player.Inv.AddItemWithID(scrollObjID, scrollItemID, 1, scrollInfo.Name, scrollInfo.InvGfx, scrollInfo.Weight, false, 1)

			w := packet.NewWriterWithOpcode(packet.C_OPCODE_USE_ITEM)
			w.WriteD(target.ObjectID)
			sys.EnchantItem(player.Session, packet.NewReader(w.Bytes()), player, scroll, scrollInfo)

			if player.Inv.FindByObjectID(scroll.ObjectID) != nil {
				t.Fatalf("第 %d 次：衝裝卷軸未被消耗（target=%d scroll=%d）", i, targetItemID, scrollItemID)
			}
			if after := player.Inv.FindByObjectID(target.ObjectID); after == nil {
				breakN++
			} else if after.EnchantLvl == int8(startLvl+1) {
				success++
				// 成功後移除道具，避免測試背包累積與 ObjectID 重用。
				player.Inv.RemoveItem(after.ObjectID, after.Count)
			} else {
				t.Fatalf("第 %d 次：非預期結果，EnchantLvl=%d（起始 %d）", i, after.EnchantLvl, startLvl)
			}
			drainSkillTestPackets(player.Session)
		}
		return success, breakN
	}

	assertRate := func(name string, got int32, want float64) {
		t.Helper()
		rate := float64(got) / float64(trials)
		t.Logf("%s: %d/%d = %.4f（期望 %.2f）", name, got, trials, rate, want)
		// 6σ 以上容差：trials=3000 時 σ≤0.9%，±0.045 約 5σ。
		if math.Abs(rate-want) > 0.045 {
			t.Fatalf("%s 成功率=%.4f，偏離經典原值期望 %.2f 超過容差", name, rate, want)
		}
	}

	// 武器：item 1 歐西斯匕首（safe_enchant=6），卷軸 40087 對武器施法的卷軸（use_type dai）。
	wSuccess, wBreak := runTrials(1_000_000, 1, 40087, 6)
	if wSuccess+wBreak != trials {
		t.Fatalf("武器試驗次數不符：success=%d break=%d total=%d", wSuccess, wBreak, trials)
	}
	assertRate("weapon +6 chance 84 → rnd<84", wSuccess, 0.83)

	// 防具：item 20001 皮帽子（safe_enchant=4），卷軸 40074 對盔甲施法的卷軸（use_type zel）。
	aSuccess, aBreak := runTrials(2_000_000, 20001, 40074, 4)
	if aSuccess+aBreak != trials {
		t.Fatalf("防具試驗次數不符：success=%d break=%d total=%d", aSuccess, aBreak, trials)
	}
	assertRate("armor +4 chance 77 → rnd<77", aSuccess, 0.76)
}

// TestCommissionDropAndGoldRatesKeepClassicOneX：
// 掉寶與掉金維持經典原值 1x：
//   - 必掉（chance=1000000）金幣 min=max=123 → 實得恰為 123（不放大）。
//   - chance=500000 的 50% 掉寶/掉金，抽樣仍約 50%（5x/10x 會飽和成 100%）。
func TestCommissionDropAndGoldRatesKeepClassicOneX(t *testing.T) {
	cfg := loadCommissionConfig(t)
	if cfg.Rates.DropRate != 1 || cfg.Rates.GoldRate != 1 {
		t.Fatalf("測試 profile 掉寶/掉金應為經典原值 1x，got drop=%v gold=%v", cfg.Rates.DropRate, cfg.Rates.GoldRate)
	}

	dir := t.TempDir()
	dropYAML := `drops:
  - mob_id: 900001
    items:
      - item_id: 40308
        min: 123
        max: 123
        chance: 1000000
        enchant_level: 0
  - mob_id: 900002
    items:
      - item_id: 40308
        min: 100
        max: 100
        chance: 500000
        enchant_level: 0
  - mob_id: 900003
    items:
      - item_id: 40010
        min: 1
        max: 1
        chance: 500000
        enchant_level: 0
`
	dropPath := filepath.Join(dir, "drop_list.yaml")
	if err := os.WriteFile(dropPath, []byte(dropYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	drops, err := data.LoadDropTable(dropPath)
	if err != nil {
		t.Fatalf("載入測試掉落表失敗: %v", err)
	}
	ws := world.NewState()
	player := addSkillTestPlayer(ws, &world.PlayerInfo{
		SessionID: 1, Session: newSkillTestSession(t, 1), CharID: 1001, Name: "looter", X: 100, Y: 100, MapID: 4,
	})
	sys := newCommissionItemUseSystem(t, ws, cfg, drops)

	// 必掉金幣：min=max=123，1x → 恰 123。
	sys.GiveDrops(player, &world.NpcInfo{ID: 1, NpcID: 900001, X: 100, Y: 100, MapID: 4})
	if got := player.Inv.GetAdena(); got != 123 {
		t.Fatalf("必掉金幣 1x 應得 123，got %d", got)
	}
	drainSkillTestPackets(player.Session)
	// 清掉必掉測試的金幣，避免影響後續統計。
	if adena := player.Inv.FindByItemID(world.AdenaItemID); adena != nil {
		player.Inv.RemoveItem(adena.ObjectID, adena.Count)
	}

	const trials = 3000
	npcGold := &world.NpcInfo{ID: 2, NpcID: 900002, X: 100, Y: 100, MapID: 4}
	npcItem := &world.NpcInfo{ID: 3, NpcID: 900003, X: 100, Y: 100, MapID: 4}
	for i := 0; i < trials; i++ {
		sys.GiveDrops(player, npcGold)
		sys.GiveDrops(player, npcItem)
		drainSkillTestPackets(player.Session)
	}

	adenaTotal := int64(0)
	if adena := player.Inv.FindByItemID(world.AdenaItemID); adena != nil {
		adenaTotal = int64(adena.Count)
	}
	if adenaTotal%100 != 0 {
		t.Fatalf("1x 金幣掉落數量應為 100 的整數倍，總額=%d", adenaTotal)
	}
	goldDrops := adenaTotal / 100
	itemDrops := int64(0)
	if it := player.Inv.FindByItemID(40010); it != nil {
		itemDrops = int64(it.Count)
	}
	want := 0.5
	// ±5% 容差（trials=3000 時 σ≈0.9%，約 5.5σ）。
	if diff := math.Abs(float64(goldDrops)/float64(trials) - want); diff > 0.05 {
		t.Fatalf("金幣 50%% 掉落率實測 %.4f，偏離 1x 原值 0.50", float64(goldDrops)/float64(trials))
	}
	if diff := math.Abs(float64(itemDrops)/float64(trials) - want); diff > 0.05 {
		t.Fatalf("道具 50%% 掉落率實測 %.4f，偏離 1x 原值 0.50", float64(itemDrops)/float64(trials))
	}
	t.Logf("gold drops=%d/%d (%.4f), item drops=%d/%d (%.4f)",
		goldDrops, trials, float64(goldDrops)/float64(trials), itemDrops, trials, float64(itemDrops)/float64(trials))
}

package handler

import (
	"fmt"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

// Starter equipment grant (P0 hotfix 2026-12-25) — 只有新創角色在建立時領取一次。
//
// Classic 3.80C 象牙塔新手裝備（ItemDesc 1320-1336；裝備清單對照見
// whale-bridge/signoff/starter-equipment-20261225/）：
//   - 防具 +4：20028 象牙塔皮頭盔、20082 象牙塔T恤、20126 象牙塔皮盔甲、
//     20173 象牙塔皮手套、20206 象牙塔皮涼鞋、20232 象牙塔皮盾牌、20282 象牙塔戒指
//     （現行 armor_list 名稱為「修練者…」，itemdesc_id 1330-1336 即象牙塔系列）
//   - 武器 +6：依職業挑選該職業可裝備的象牙塔武器（見 starterWeaponIDByClass）
//   - 20,000 金幣：維持既有「首次進入世界且無道具時發放啟動金幣」的行為，
//     改由建角時一次性寫入，避免因背包已有裝備而漏發。
//
// 既有角色不會補發；開關關閉時完全沿用舊流程（登入時才發啟動金幣）。
const (
	starterArmorEnchant  int16 = 4
	starterWeaponEnchant int16 = 6
	// starterDefaultAdenaCount 是未設定或設定值 <= 0 時的唯一預設（正式預設 20,000）。
	// 12/31 測試 profile 透過 Config.Character.StarterAdenaCount 設為 1,000,000,000，
	// 不改變本常數與正式預設。
	starterDefaultAdenaCount int32 = 20000
	starterItemCount         int32 = 1
	starterItemBless         int16 = 1
)

// resolveStarterAdenaCount 決定本次建角要寫入的金幣數量：
//   - configured > 0：使用設定值（測試 profile 1,000,000,000；int32 上限 2,147,483,647）
//   - configured <= 0：退回 starterDefaultAdenaCount（20,000），避免 0 金幣或負值入庫
func resolveStarterAdenaCount(configured int32) int32 {
	if configured <= 0 {
		return starterDefaultAdenaCount
	}
	return configured
}

// starterArmorIDs 是 Classic 3.80C 象牙塔防具七件（依 world.EquipSlot 自動裝備，
// 但 T 恤與盔甲分層互斥、雙手武器時盾牌不同時裝備，見下）。
var starterArmorIDs = []int32{
	20028, // 象牙塔皮頭盔 (helm) itemdesc 1330
	20082, // 象牙塔T恤    (T)    itemdesc 1336
	20126, // 象牙塔皮盔甲 (armor) itemdesc 1331
	20173, // 象牙塔皮手套 (glove) itemdesc 1333
	20206, // 象牙塔皮涼鞋 (boots) itemdesc 1332
	20232, // 象牙塔皮盾牌 (shield) itemdesc 1334
	20282, // 象牙塔戒指   (ring)  itemdesc 1335
}

// starterWeaponIDByClass maps ClassType (0=Prince/王族,1=Knight/騎士,2=Elf/妖精,
// 3=Wizard/魔法師,4=DarkElf/黑暗妖精,5=DragonKnight/龍騎士,6=Illusionist/幻術士)
// to a class-usable ivory-tower weapon from data/yaml/weapon_list.yaml.
var starterWeaponIDByClass = map[int16]int32{
	0: 35,  // 象牙塔單手劍 (sword, 王族/騎士/妖精/魔法師/黑暗妖精/龍騎士)
	1: 35,  // 象牙塔單手劍 (PiPi guide: 騎士 1~15 級 象牙塔雙手劍或象牙塔單手劍；選單手劍可配盾)
	2: 175, // 象牙塔長弓 (bow, 妖精/幻術士)
	3: 120, // 象牙塔魔杖 (staff, 魔法師/幻術士)
	4: 73,  // 象牙塔雙刀 (edoryu, 黑暗妖精限定)
	5: 48,  // 象牙塔雙手劍 (tohandsword, 王族/騎士/龍騎士)
	6: 120, // 象牙塔魔杖 (staff, 魔法師/幻術士)
}

// buildStarterEquipmentRows 回傳新角色的一次性新手裝備（含啟動金幣）。
// 任何資料缺漏/職業不可裝備都會 fail closed（回傳錯誤，讓建角整個失敗而不會寫入半套）。
func buildStarterEquipmentRows(classType int16, items *data.ItemTable, adenaCount int32) ([]persist.NewItemRow, error) {
	if items == nil {
		return nil, fmt.Errorf("starter equipment: item table unavailable")
	}
	weaponID, ok := starterWeaponIDByClass[classType]
	if !ok {
		return nil, fmt.Errorf("starter equipment: unsupported class %d", classType)
	}
	weaponInfo := items.Get(weaponID)
	if weaponInfo == nil || weaponInfo.Category != data.CategoryWeapon {
		return nil, fmt.Errorf("starter equipment: weapon %d missing", weaponID)
	}
	if !canClassUse(classType, weaponInfo) {
		return nil, fmt.Errorf("starter equipment: class %d cannot use weapon %d", classType, weaponID)
	}

	rows := make([]persist.NewItemRow, 0, len(starterArmorIDs)+2)
	rows = append(rows, persist.NewItemRow{
		ItemID:     weaponID,
		Count:      starterItemCount,
		EnchantLvl: starterWeaponEnchant,
		Bless:      starterItemBless,
		Equipped:   true,
		Identified: true,
		EquipSlot:  int16(world.SlotWeapon),
	})

	for _, armorID := range starterArmorIDs {
		info := items.Get(armorID)
		if info == nil || info.Category != data.CategoryArmor {
			return nil, fmt.Errorf("starter equipment: armor %d missing", armorID)
		}
		if !canClassUse(classType, info) {
			return nil, fmt.Errorf("starter equipment: class %d cannot use armor %d", classType, armorID)
		}
		slot := autoEquipSlotForStarterArmor(info, weaponInfo)
		rows = append(rows, persist.NewItemRow{
			ItemID:     armorID,
			Count:      starterItemCount,
			EnchantLvl: starterArmorEnchant,
			Bless:      starterItemBless,
			Equipped:   slot != world.SlotNone,
			Identified: true,
			EquipSlot:  int16(slot),
		})
	}

	// 保留原本第一次登入時「背包為空 → 發放 20,000 金幣」的起始金幣，
	// 改在建角交易內一次性寫入，避免背包已有裝備後舊邏輯不再觸發。
	// 數量由 resolveStarterAdenaCount 決定（正式預設 20,000；12/31 測試 profile 1,000,000,000）。
	if items.Get(world.AdenaItemID) == nil {
		return nil, fmt.Errorf("starter equipment: adena item %d missing", world.AdenaItemID)
	}
	adena := resolveStarterAdenaCount(adenaCount)
	if adena <= 0 {
		return nil, fmt.Errorf("starter equipment: invalid adena count %d", adenaCount)
	}
	rows = append(rows, persist.NewItemRow{
		ItemID:     world.AdenaItemID,
		Count:      adena,
		EnchantLvl: 0,
		Bless:      starterItemBless,
		Equipped:   false,
		Identified: true,
		EquipSlot:  0,
	})

	return rows, nil
}

// autoEquipSlotForStarterArmor decides the persisted equip slot for an armor
// piece. Items that would conflict with the auto-equipped weapon (two-handed
// weapon vs shield) or armor layer (T-shirt vs body armor) stay in the bag so
// the character starts in a legal equipment state.
func autoEquipSlotForStarterArmor(info *data.ItemInfo, weaponInfo *data.ItemInfo) world.EquipSlot {
	if info == nil {
		return world.SlotNone
	}
	slot := world.ArmorSlotFromType(info.Type)
	switch slot {
	case world.SlotTShirt:
		// EquipSystem 不允許 T 恤與身體盔甲同時裝備；保留盔甲穿著，T 恤放背包。
		return world.SlotNone
	case world.SlotShield:
		// 雙手武器（弓/雙刀/雙手劍/鋼爪等）會強制脫下盾牌；此時盾牌放背包。
		if weaponInfo != nil && world.IsTwoHanded(weaponInfo.Type) {
			return world.SlotNone
		}
		return slot
	default:
		return slot
	}
}

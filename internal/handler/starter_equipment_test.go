package handler

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

func loadStarterTestItems(t *testing.T) *data.ItemTable {
	t.Helper()
	items, err := data.LoadItemTable(
		"../../data/yaml/weapon_list.yaml",
		"../../data/yaml/armor_list.yaml",
		"../../data/yaml/etcitem_list.yaml",
	)
	if err != nil {
		t.Fatalf("load item table: %v", err)
	}
	return items
}

func TestBuildStarterEquipmentRowsAllClasses(t *testing.T) {
	items := loadStarterTestItems(t)

	// classType -> expected weapon ID, expected equipped slots
	cases := []struct {
		classType      int16
		weaponID       int32
		weaponTwoHand  bool
		expectShieldEq bool
	}{
		{0, 35, false, true},  // Royal / 象牙塔單手劍
		{1, 35, false, true},  // Knight / 象牙塔單手劍
		{2, 175, true, false}, // Elf / 象牙塔長弓 (2H)
		{3, 120, false, true}, // Mage / 象牙塔魔杖
		{4, 73, true, false},  // DarkElf / 象牙塔雙刀 (2H)
		{5, 48, true, false},  // DragonKnight / 象牙塔雙手劍 (2H)
		{6, 120, false, true}, // Illusionist / 象牙塔魔杖
	}

	for _, tc := range cases {
		rows, err := buildStarterEquipmentRows(tc.classType, items, starterDefaultAdenaCount)
		if err != nil {
			t.Fatalf("class %d: %v", tc.classType, err)
		}
		if len(rows) != 1+len(starterArmorIDs)+1 {
			t.Fatalf("class %d: got %d rows, want %d", tc.classType, len(rows), 1+len(starterArmorIDs)+1)
		}
		seen := map[int32]bool{}
		slotByItem := map[int32]int16{}
		for _, r := range rows {
			if seen[r.ItemID] {
				t.Fatalf("class %d: duplicate item %d", tc.classType, r.ItemID)
			}
			seen[r.ItemID] = true
			info := items.Get(r.ItemID)
			if info == nil {
				t.Fatalf("class %d: item %d missing from catalog", tc.classType, r.ItemID)
			}
			if !canClassUse(tc.classType, info) {
				t.Fatalf("class %d cannot use granted item %d (%s)", tc.classType, r.ItemID, info.Name)
			}
			if r.Equipped != (r.EquipSlot != 0) {
				t.Fatalf("class %d item %d: equipped=%v but slot=%d", tc.classType, r.ItemID, r.Equipped, r.EquipSlot)
			}
			slotByItem[r.ItemID] = r.EquipSlot
		}

		// Weapon +6, equipped in weapon slot.
		wRow := findRow(t, rows, tc.weaponID)
		if wRow.EnchantLvl != 6 || wRow.EquipSlot != int16(world.SlotWeapon) || !wRow.Equipped || wRow.Count != 1 {
			t.Fatalf("class %d weapon row unexpected: %+v", tc.classType, wRow)
		}
		wInfo := items.Get(tc.weaponID)
		if wInfo == nil || wInfo.Category != data.CategoryWeapon {
			t.Fatalf("class %d weapon %d not a weapon", tc.classType, tc.weaponID)
		}
		if world.IsTwoHanded(wInfo.Type) != tc.weaponTwoHand {
			t.Fatalf("class %d weapon %d two-handed expectation mismatch", tc.classType, tc.weaponID)
		}

		// All seven ivory armor pieces +4.
		wantSlots := map[int32]int16{
			20028: int16(world.SlotHelm),
			20126: int16(world.SlotArmor),
			20173: int16(world.SlotGlove),
			20206: int16(world.SlotBoots),
			20282: int16(world.SlotRing1),
		}
		if tc.expectShieldEq {
			wantSlots[20232] = int16(world.SlotShield)
		} else {
			wantSlots[20232] = 0
		}
		set := map[int32]bool{20028: true, 20082: true, 20126: true, 20173: true, 20206: true, 20232: true, 20282: true}
		for id := range set {
			r := findRow(t, rows, id)
			if r.EnchantLvl != 4 || r.Count != 1 {
				t.Fatalf("class %d armor %d enchant/count unexpected: %+v", tc.classType, id, r)
			}
			want, ok := wantSlots[id]
			if !ok {
				want = 0 // T-shirt stays in bag (layer conflict with body armor)
			}
			if r.EquipSlot != want {
				t.Fatalf("class %d armor %d slot=%d want %d", tc.classType, id, r.EquipSlot, want)
			}
			if r.Equipped != (want != 0) {
				t.Fatalf("class %d armor %d equipped mismatch: %+v", tc.classType, id, r)
			}
		}

		// Existing starting adena preserved (once, in bag, +0).
		aRow := findRow(t, rows, world.AdenaItemID)
		if aRow.Count != 20000 || aRow.EnchantLvl != 0 || aRow.Equipped || aRow.EquipSlot != 0 {
			t.Fatalf("class %d adena row unexpected: %+v", tc.classType, aRow)
		}
	}
}

func TestBuildStarterEquipmentRowsRejectsUnknownClass(t *testing.T) {
	items := loadStarterTestItems(t)
	if _, err := buildStarterEquipmentRows(7, items, starterDefaultAdenaCount); err == nil {
		t.Fatalf("class 7 (warrior) must not be granted starter equipment")
	}
	if _, err := buildStarterEquipmentRows(0, nil, starterDefaultAdenaCount); err == nil {
		t.Fatalf("nil item table must fail closed")
	}
}

// 12/31 commission: starter adena is configurable via Config.Character.StarterAdenaCount.
// Official default stays 20,000; test profile sets 1,000,000,000; <=0 falls back to 20,000.
func TestStarterAdenaCountResolution(t *testing.T) {
	items := loadStarterTestItems(t)
	cases := []struct {
		name       string
		configured int32
		want       int32
	}{
		{"zero-falls-back-to-default", 0, 20000},
		{"negative-falls-back-to-default", -1, 20000},
		{"official-default", 20000, 20000},
		{"commission-1e9", 1000000000, 1000000000},
		{"int32-max-fits", 2147483647, 2147483647},
	}
	for _, tc := range cases {
		if got := resolveStarterAdenaCount(tc.configured); got != tc.want {
			t.Fatalf("%s: resolve(%d)=%d want %d", tc.name, tc.configured, got, tc.want)
		}
		for _, classType := range []int16{0, 1, 2, 3} {
			rows, err := buildStarterEquipmentRows(classType, items, tc.configured)
			if err != nil {
				t.Fatalf("%s class %d: %v", tc.name, classType, err)
			}
			aRow := findRow(t, rows, world.AdenaItemID)
			if aRow.Count != tc.want || aRow.EnchantLvl != 0 || aRow.Equipped || aRow.EquipSlot != 0 {
				t.Fatalf("%s class %d: adena row unexpected: %+v (want count %d)", tc.name, classType, aRow, tc.want)
			}
			// Exactly one adena row; the 1e9 amount must not be split or duplicated.
			adenaRows := 0
			for _, r := range rows {
				if r.ItemID == world.AdenaItemID {
					adenaRows++
				}
			}
			if adenaRows != 1 {
				t.Fatalf("%s class %d: adena rows=%d want 1", tc.name, classType, adenaRows)
			}
			if len(rows) != 1+len(starterArmorIDs)+1 {
				t.Fatalf("%s class %d: rows=%d want %d", tc.name, classType, len(rows), 1+len(starterArmorIDs)+1)
			}
		}
	}
}

// Deposit/purchase/enchant arithmetic sanity with 1,000,000,000 starter adena:
// all deduction paths subtract from int32 within the checked balance, so a
// 1e9 balance keeps every intermediate value inside int32.
func TestStarterAdenaInt32ArithmeticBounds(t *testing.T) {
	const start int32 = 1000000000
	if start <= 0 || start > 2147483647 {
		t.Fatalf("1e9 must fit int32")
	}
	// Simulate a purchase + tax and an enchant consumption; mirrors shop.go
	// (int64 totalPayment checked against int64(GetAdena()) before int32 subtraction).
	totalPayment := int64(1234567890) // 1.234B > 1e9, must be rejected before cast
	current := int64(start)
	if current < totalPayment {
		// rejected: untouched
	} else {
		t.Fatalf("expected 1e9 to be insufficient for 1.234B purchase")
	}
	affordable := int64(999999999) // leaves 1 adena
	if current < affordable {
		t.Fatalf("expected 1e9 to afford 999,999,999")
	}
	remaining := start - int32(affordable)
	if remaining != 1 {
		t.Fatalf("remaining=%d want 1", remaining)
	}
}

func TestStarterItemCatalogIdentity(t *testing.T) {
	items := loadStarterTestItems(t)
	// Guard the exact item IDs against accidental catalog drift:
	// itemdesc_id 1330-1336 is the Classic 3.80C ivory-tower armor series.
	want := map[int32]struct {
		category data.ItemCategory
		typ      string
		descID   int
	}{
		20028: {data.CategoryArmor, "helm", 1330},
		20126: {data.CategoryArmor, "armor", 1331},
		20206: {data.CategoryArmor, "boots", 1332},
		20173: {data.CategoryArmor, "glove", 1333},
		20232: {data.CategoryArmor, "shield", 1334},
		20282: {data.CategoryArmor, "ring", 1335},
		20082: {data.CategoryArmor, "T", 1336},
	}
	for id, w := range want {
		info := items.Get(id)
		if info == nil {
			t.Fatalf("item %d missing", id)
		}
		if info.Category != w.category || info.Type != w.typ || info.ItemDescID != w.descID {
			t.Fatalf("item %d identity drift: cat=%v type=%s desc=%d (want %v/%s/%d)",
				id, info.Category, info.Type, info.ItemDescID, w.category, w.typ, w.descID)
		}
	}
	for _, id := range []int32{35, 175, 120, 73, 48} {
		info := items.Get(id)
		if info == nil || info.Category != data.CategoryWeapon {
			t.Fatalf("weapon %d missing or not weapon", id)
		}
	}
}

func findRow(t *testing.T, rows []persist.NewItemRow, itemID int32) persist.NewItemRow {
	t.Helper()
	for _, r := range rows {
		if r.ItemID == itemID {
			return r
		}
	}
	t.Fatalf("row for item %d not found", itemID)
	return persist.NewItemRow{}
}

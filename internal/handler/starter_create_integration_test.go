package handler

import (
	"context"
	"fmt"
	stdnet "net"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/config"
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/scripting"
	"github.com/l1jgo/server/internal/world"
	l1net "github.com/l1jgo/server/internal/net"
	"go.uber.org/zap"
)

// 12/31 commission integration tests for one-time starter grant at character creation:
//   - 4 classic classes x 2 sexes via real HandleCreateChar + real Lua scripts + isolated PG
//   - 1,000,000,000 adena (item 40308) persisted once in the same CreateWithItems transaction
//   - idempotent on duplicate create / retry; re-login load does NOT add a second grant
//   - existing characters untouched; flag-off keeps legacy behavior; <=0 adena falls back to 20,000
//
// Required env: L1JGO_TEST_DSN=postgres://...@127.0.0.1:<port>/<disposable_db>
// Refuses to run against non-local DSNs (never touches the live DB).

func starterIntegrationDB(t *testing.T) *persist.DB {
	t.Helper()
	dsn := os.Getenv("L1JGO_TEST_DSN")
	if dsn == "" {
		t.Skip("L1JGO_TEST_DSN not set; skipping starter integration test")
	}
	if !strings.Contains(dsn, "127.0.0.1") && !strings.Contains(dsn, "localhost") {
		t.Fatalf("refusing non-local test DSN")
	}
	ctx := context.Background()
	db, err := persist.NewDB(ctx, config.DatabaseConfig{
		DSN: dsn, MaxOpenConns: 4, MaxIdleConns: 1, ConnMaxLifetime: time.Minute,
	}, zap.NewNop())
	if err != nil {
		t.Fatalf("connect test db: %v", err)
	}
	if err := persist.RunMigrations(ctx, db.Pool); err != nil {
		db.Close()
		t.Fatalf("migrations: %v", err)
	}
	t.Cleanup(db.Close)
	return db
}

func starterTestSession(t *testing.T, id uint64) *l1net.Session {
	t.Helper()
	client, server := stdnet.Pipe()
	t.Cleanup(func() { _ = client.Close() })
	sess := l1net.NewSession(server, id, 64, 64, 0, zap.NewNop())
	t.Cleanup(sess.Close)
	return sess
}

// createCharPayload builds a C_CreateChar payload: opcode, name\0, class, sex, str,dex,con,wis,cha,intel.
func createCharPayload(name string, classType, sex int16, stats [6]int16) []byte {
	buf := []byte{84}
	buf = append(buf, []byte(name)...)
	buf = append(buf, 0, byte(classType), byte(sex))
	for _, s := range stats {
		buf = append(buf, byte(s))
	}
	return buf
}

// createStatusFromSession flushes buffered packets and returns (opcode, reason) of the first reply.
func createStatusFromSession(sess *l1net.Session) (byte, byte, bool) {
	sess.FlushOutput()
	select {
	case pkt := <-sess.OutQueue:
		if len(pkt) >= 2 {
			return pkt[0], pkt[1], true
		}
		return 0, 0, false
	default:
		return 0, 0, false
	}
}

func statsForClass(t *testing.T, cd *scripting.CharCreateData) [6]int16 {
	t.Helper()
	bases := [6]int{cd.BaseSTR, cd.BaseDEX, cd.BaseCON, cd.BaseWIS, cd.BaseCHA, cd.BaseINT}
	var stats [6]int16
	sum := 0
	for i, b := range bases {
		stats[i] = int16(b)
		sum += b
	}
	rem := 75 - sum
	for i, b := range bases {
		if rem <= 0 {
			break
		}
		upper := b + cd.BonusAmount
		if upper > 20 {
			upper = 20
		}
		add := upper - b
		if add > rem {
			add = rem
		}
		stats[i] += int16(add)
		rem -= add
	}
	if rem != 0 {
		t.Fatalf("cannot distribute creation bonus: remaining=%d (base sum=%d, bonus=%d)", rem, sum, cd.BonusAmount)
	}
	return stats
}

func TestStarterCreateHandlerIntegration(t *testing.T) {
	db := starterIntegrationDB(t)
	ctx := context.Background()

	engine, err := scripting.NewEngine("../../scripts", zap.NewNop())
	if err != nil {
		t.Fatalf("scripting engine: %v", err)
	}
	items, err := data.LoadItemTable(
		"../../data/yaml/weapon_list.yaml",
		"../../data/yaml/armor_list.yaml",
		"../../data/yaml/etcitem_list.yaml",
	)
	if err != nil {
		t.Fatalf("load item table: %v", err)
	}

	accRepo := persist.NewAccountRepo(db)
	charRepo := persist.NewCharacterRepo(db)
	itemRepo := persist.NewItemRepo(db)

	ts := fmt.Sprintf("%d", time.Now().UnixNano())
	suffix := ts[len(ts)-8:]
	account := "st_" + suffix
	if _, err := db.Pool.Exec(ctx, `INSERT INTO accounts (name, password_hash) VALUES ($1, $2)`, account, "x"); err != nil {
		t.Fatalf("insert account: %v", err)
	}
	t.Cleanup(func() {
		_, _ = db.Pool.Exec(ctx, `DELETE FROM character_items WHERE char_id IN (SELECT id FROM characters WHERE account_name=$1)`, account)
		_, _ = db.Pool.Exec(ctx, `DELETE FROM characters WHERE account_name=$1`, account)
		_, _ = db.Pool.Exec(ctx, `DELETE FROM accounts WHERE name=$1`, account)
	})

	// Test config: this is the 12/31 test profile value (not the official default).
	cfg := &config.Config{
		Character: config.CharacterConfig{
			DefaultSlots:             20,
			StarterEquipmentEnabled:  true,
			StarterAdenaCount:        1000000000,
		},
	}
	deps := &Deps{
		AccountRepo: accRepo,
		CharRepo:    charRepo,
		ItemRepo:    itemRepo,
		Config:      cfg,
		Log:         zap.NewNop(),
		Scripting:   engine,
		Items:       items,
	}

	weaponByClass := map[int16]int32{0: 35, 1: 35, 2: 175, 3: 120}
	twoHandByClass := map[int16]bool{0: false, 1: false, 2: true, 3: false}
	className := map[int16]string{0: "royal", 1: "knight", 2: "elf", 3: "mage"}

	var createdNames []string
	for _, cls := range []int16{0, 1, 2, 3} {
		for _, sex := range []int16{0, 1} {
			cd := engine.GetCharCreateData(int(cls))
			if cd == nil {
				t.Fatalf("class %d: no Lua creation data", cls)
			}
			stats := statsForClass(t, cd)
			name := fmt.Sprintf("St%d%d%s", cls, sex, suffix)
			sess := starterTestSession(t, uint64(100+cls*2+sex))
			sess.AccountName = account

			r := packet.NewReader(createCharPayload(name, cls, sex, stats))
			HandleCreateChar(sess, r, deps)

			op, reason, ok := createStatusFromSession(sess)
			if !ok || op != packet.S_OPCODE_CREATE_CHARACTER_CHECK || reason != charCreateOK {
				t.Fatalf("%s sex=%d: create status op=%d reason=0x%02x ok=%v, want OK(0x02)", className[cls], sex, op, reason, ok)
			}

			// Character row written with right class/sex/GFX.
			var (
				charID         int32
				dbClass, dbSex int16
				dbClassID      int32
			)
			if err := db.Pool.QueryRow(ctx,
				`SELECT id, class_type, sex, class_id FROM characters WHERE name=$1`, name,
			).Scan(&charID, &dbClass, &dbSex, &dbClassID); err != nil {
				t.Fatalf("%s sex=%d: read char: %v", className[cls], sex, err)
			}
			wantGFX := int32(cd.MaleGFX)
			if sex == 1 {
				wantGFX = int32(cd.FemaleGFX)
			}
			if dbClass != cls || dbSex != sex || dbClassID != wantGFX {
				t.Fatalf("%s sex=%d: class/sex/gfx=%d/%d/%d want %d/%d/%d", className[cls], sex, dbClass, dbSex, dbClassID, cls, sex, wantGFX)
			}

			// Item rows: weapon +6, 7 ivory armor +4, 1 adena row = 1,000,000,000.
			rows, err := itemRepo.LoadByCharID(ctx, charID)
			if err != nil {
				t.Fatalf("%s sex=%d: load items: %v", className[cls], sex, err)
			}
			if len(rows) != 1+len(starterArmorIDs)+1 {
				t.Fatalf("%s sex=%d: item rows=%d want %d", className[cls], sex, len(rows), 1+len(starterArmorIDs)+1)
			}
			byID := map[int32]persist.ItemRow{}
			for _, row := range rows {
				if _, dup := byID[row.ItemID]; dup {
					t.Fatalf("%s sex=%d: duplicate item row %d", className[cls], sex, row.ItemID)
				}
				byID[row.ItemID] = row
			}
			w := byID[weaponByClass[cls]]
			if w.EnchantLvl != 6 || w.Count != 1 || !w.Equipped || w.EquipSlot != int16(world.SlotWeapon) {
				t.Fatalf("%s sex=%d: weapon row unexpected: %+v", className[cls], sex, w)
			}
			for _, armorID := range starterArmorIDs {
				a, ok := byID[armorID]
				if !ok {
					t.Fatalf("%s sex=%d: missing armor %d", className[cls], sex, armorID)
				}
				if a.EnchantLvl != 4 || a.Count != 1 {
					t.Fatalf("%s sex=%d: armor %d enchant/count unexpected: %+v", className[cls], sex, armorID, a)
				}
			}
			// Shield: equipped for 1H classes (royal/knight/mage), in bag for 2H elf.
			if sh := byID[20232]; twoHandByClass[cls] {
				if sh.Equipped || sh.EquipSlot != 0 {
					t.Fatalf("%s sex=%d: 2H class shield must stay in bag: %+v", className[cls], sex, sh)
				}
			} else if !sh.Equipped || sh.EquipSlot != int16(world.SlotShield) {
				t.Fatalf("%s sex=%d: 1H class shield must be equipped: %+v", className[cls], sex, sh)
			}
			// T-shirt stays in bag (armor layer conflict).
			if ts := byID[20082]; ts.Equipped || ts.EquipSlot != 0 {
				t.Fatalf("%s sex=%d: T-shirt must stay in bag: %+v", className[cls], sex, ts)
			}

			// Adena 40308: exactly one row, 1,000,000,000, unequipped.
			adena, ok := byID[world.AdenaItemID]
			if !ok {
				t.Fatalf("%s sex=%d: missing adena row", className[cls], sex)
			}
			if adena.Count != 1000000000 || adena.EnchantLvl != 0 || adena.Equipped || adena.EquipSlot != 0 {
				t.Fatalf("%s sex=%d: adena row unexpected: %+v", className[cls], sex, adena)
			}

			// Re-login load from DB: adena is loaded as 1e9 and NO second grant (+20000 / +1e9) is added.
			player := &world.PlayerInfo{
				CharID: charID,
				Name:   name,
				Inv:    world.NewInventory(),
			}
			loadInventoryFromDB(player, deps)
			if got := player.Inv.GetAdena(); got != 1000000000 {
				t.Fatalf("%s sex=%d: after relogin load adena=%d want 1000000000", className[cls], sex, got)
			}
			if player.Inv.Size() != 9 {
				t.Fatalf("%s sex=%d: after relogin load inv size=%d want 9", className[cls], sex, player.Inv.Size())
			}

			// Re-send / retry same character name: must be rejected and must not alter stored rows.
			sess2 := starterTestSession(t, uint64(200+cls*2+sex))
			sess2.AccountName = account
			HandleCreateChar(sess2, packet.NewReader(createCharPayload(name, cls, sex, stats)), deps)
			op2, reason2, ok2 := createStatusFromSession(sess2)
			if !ok2 || op2 != packet.S_OPCODE_CREATE_CHARACTER_CHECK || reason2 != charCreateNameExists {
				t.Fatalf("%s sex=%d: duplicate create status op=%d reason=0x%02x ok=%v, want NAME_EXISTS(0x06)", className[cls], sex, op2, reason2, ok2)
			}
			var charCount, itemCount, adenaRows, adenaSum int
			if err := db.Pool.QueryRow(ctx,
				`SELECT COUNT(*) FROM characters WHERE name=$1`, name).Scan(&charCount); err != nil {
				t.Fatalf("count chars: %v", err)
			}
			if err := db.Pool.QueryRow(ctx,
				`SELECT COUNT(*), COUNT(*) FILTER (WHERE item_id=$2), COALESCE(SUM(count) FILTER (WHERE item_id=$2),0)
				 FROM character_items WHERE char_id=$1`, charID, world.AdenaItemID,
			).Scan(&itemCount, &adenaRows, &adenaSum); err != nil {
				t.Fatalf("count items: %v", err)
			}
			if charCount != 1 || itemCount != 9 || adenaRows != 1 || adenaSum != 1000000000 {
				t.Fatalf("%s sex=%d: after duplicate attempt chars=%d items=%d adenaRows=%d adenaSum=%d", className[cls], sex, charCount, itemCount, adenaRows, adenaSum)
			}
			t.Logf("PASS class=%s(%d) sex=%d name=%s class_id=%d weapon=%d(+6 equipped) armor=7(+4) shield_equipped=%v adena=%d items=%d relogin_adena=%d dup_attempt_items=%d",
				className[cls], cls, sex, name, dbClassID, weaponByClass[cls], !twoHandByClass[cls], adenaSum, itemCount, player.Inv.GetAdena(), itemCount)
			createdNames = append(createdNames, name)
		}
	}
	if len(createdNames) != 8 {
		t.Fatalf("created %d characters, want 8", len(createdNames))
	}

	// --- Existing characters must not change when a new character is created on the same account. ---
	legacyName := "Legacy" + suffix
	legacyRow := &persist.CharacterRow{
		AccountName: account, Name: legacyName, ClassType: 1, Sex: 0, ClassID: 1,
		Str: 16, Dex: 12, Con: 14, Wis: 9, Cha: 8, Intel: 8,
		Level: 30, HP: 500, MP: 100, MaxHP: 500, MaxMP: 100, AC: 10,
		X: startX, Y: startY, MapID: startMapID, Food: 40,
	}
	if err := charRepo.CreateWithItems(ctx, legacyRow, nil, nil); err != nil {
		t.Fatalf("create legacy char: %v", err)
	}
	var legacyItemsBefore int
	if err := db.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM character_items WHERE char_id=$1`, legacyRow.ID).Scan(&legacyItemsBefore); err != nil {
		t.Fatalf("legacy items before: %v", err)
	}

	// Create one more new character on the same account in the test profile.
	newName := "NewOnLegacy" + suffix
	cd0 := engine.GetCharCreateData(0)
	sessNew := starterTestSession(t, 301)
	sessNew.AccountName = account
	HandleCreateChar(sessNew, packet.NewReader(createCharPayload(newName, 0, 1, statsForClass(t, cd0))), deps)
	if op, reason, ok := createStatusFromSession(sessNew); !ok || op != packet.S_OPCODE_CREATE_CHARACTER_CHECK || reason != charCreateOK {
		t.Fatalf("new char on legacy account failed: op=%d reason=0x%02x", op, reason)
	}

	var legacyItemsAfter int
	if err := db.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM character_items WHERE char_id=$1`, legacyRow.ID).Scan(&legacyItemsAfter); err != nil {
		t.Fatalf("legacy items after: %v", err)
	}
	if legacyItemsBefore != 0 || legacyItemsAfter != 0 {
		t.Fatalf("existing character items changed: before=%d after=%d", legacyItemsBefore, legacyItemsAfter)
	}
	// Existing empty-bag character login keeps the legacy 20,000 gold rule (not 1e9, not 1e9+20000).
	legacyPlayer := &world.PlayerInfo{CharID: legacyRow.ID, Name: legacyName, Inv: world.NewInventory()}
	loadInventoryFromDB(legacyPlayer, deps)
	if got := legacyPlayer.Inv.GetAdena(); got != 20000 {
		t.Fatalf("legacy empty-inventory login gave adena=%d want legacy 20000", got)
	}

	// --- Flag OFF: no starter rows (items or adena) are written at creation. ---
	deps.Config = &config.Config{Character: config.CharacterConfig{
		DefaultSlots: 20, StarterEquipmentEnabled: false, StarterAdenaCount: 1000000000,
	}}
	offName := "FlagOff" + suffix
	cd2 := engine.GetCharCreateData(2)
	sessOff := starterTestSession(t, 302)
	sessOff.AccountName = account
	HandleCreateChar(sessOff, packet.NewReader(createCharPayload(offName, 2, 0, statsForClass(t, cd2))), deps)
	if op, reason, ok := createStatusFromSession(sessOff); !ok || op != packet.S_OPCODE_CREATE_CHARACTER_CHECK || reason != charCreateOK {
		t.Fatalf("flag-off create failed: op=%d reason=0x%02x", op, reason)
	}
	var offItems int
	if err := db.Pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM character_items ci JOIN characters c ON c.id=ci.char_id WHERE c.name=$1`, offName,
	).Scan(&offItems); err != nil {
		t.Fatalf("flag-off items: %v", err)
	}
	if offItems != 0 {
		t.Fatalf("flag-off starter rows=%d want 0", offItems)
	}

	// --- Configured starter_adena_count <= 0 falls back to 20,000 (not 0 / negative). ---
	deps.Config = &config.Config{Character: config.CharacterConfig{
		DefaultSlots: 20, StarterEquipmentEnabled: true, StarterAdenaCount: 0,
	}}
	fallbackName := "Fallback" + suffix
	cd3 := engine.GetCharCreateData(3)
	sessFb := starterTestSession(t, 303)
	sessFb.AccountName = account
	HandleCreateChar(sessFb, packet.NewReader(createCharPayload(fallbackName, 3, 1, statsForClass(t, cd3))), deps)
	if op, reason, ok := createStatusFromSession(sessFb); !ok || op != packet.S_OPCODE_CREATE_CHARACTER_CHECK || reason != charCreateOK {
		t.Fatalf("fallback create failed: op=%d reason=0x%02x", op, reason)
	}
	var fbAdena int32
	if err := db.Pool.QueryRow(ctx,
		`SELECT ci.count FROM character_items ci JOIN characters c ON c.id=ci.char_id WHERE c.name=$1 AND ci.item_id=$2`,
		fallbackName, world.AdenaItemID,
	).Scan(&fbAdena); err != nil {
		t.Fatalf("fallback adena row: %v", err)
	}
	if fbAdena != 20000 {
		t.Fatalf("fallback adena=%d want 20000", fbAdena)
	}

	// --- Post-creation deduction roundtrip with 1e9 balance (purchase + enchant deduction shape). ---
	// Mirrors shop.go / npc_service.consumeAdena: balance checked before subtraction.
	rowsFirst, err := itemRepo.LoadByCharID(ctx, findCharID(t, db, createdNames[0]))
	if err != nil {
		t.Fatalf("load first char items: %v", err)
	}
	inv := world.NewInventory()
	var equip world.Equipment
	var adenaItem *world.InvItem
	for _, row := range rowsFirst {
		info := items.Get(row.ItemID)
		invItem := inv.AddItemWithID(row.ObjID, row.ItemID, row.Count, info.Name, info.InvGfx, info.Weight, info.Stackable || row.ItemID == world.AdenaItemID, byte(row.Bless))
		invItem.EnchantLvl = int8(row.EnchantLvl)
		invItem.Identified = row.Identified
		if row.Equipped && row.EquipSlot > 0 {
			invItem.Equipped = true
			equip.Set(world.EquipSlot(row.EquipSlot), invItem)
		}
		if row.ItemID == world.AdenaItemID {
			adenaItem = invItem
		}
	}
	if adenaItem == nil || adenaItem.Count != 1000000000 {
		t.Fatalf("inventory adena unexpected: %+v", adenaItem)
	}
	// A single purchase / enchant deduction stays inside int32 and persists exactly.
	const deduction int32 = 123456789
	if int64(adenaItem.Count) < int64(deduction) {
		t.Fatalf("unexpected insufficient balance")
	}
	adenaItem.Count -= deduction
	if err := itemRepo.SaveInventory(ctx, rowsFirst[0].CharID, inv, &equip); err != nil {
		t.Fatalf("save reduced inventory: %v", err)
	}
	reloaded, err := itemRepo.LoadByCharID(ctx, rowsFirst[0].CharID)
	if err != nil {
		t.Fatalf("reload items: %v", err)
	}
	var gotAfter int32 = -1
	for _, row := range reloaded {
		if row.ItemID == world.AdenaItemID {
			gotAfter = row.Count
		}
	}
	if gotAfter != 1000000000-deduction {
		t.Fatalf("persisted adena after deduction=%d want %d", gotAfter, 1000000000-deduction)
	}
}

func findCharID(t *testing.T, db *persist.DB, name string) int32 {
	t.Helper()
	var id int32
	if err := db.Pool.QueryRow(context.Background(), `SELECT id FROM characters WHERE name=$1`, name).Scan(&id); err != nil {
		t.Fatalf("find char %s: %v", name, err)
	}
	return id
}

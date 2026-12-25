package persist

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/zap"
)

// Integration test for CreateWithItems (starter equipment atomicity).
// Required env: L1JGO_TEST_DSN=postgres://...@127.0.0.1:<port>/<disposable_db>
// Refuses to run against non-local DSNs.
func integrationDB(t *testing.T) (*DB, string) {
	t.Helper()
	dsn := os.Getenv("L1JGO_TEST_DSN")
	if dsn == "" {
		t.Skip("L1JGO_TEST_DSN not set; skipping DB integration test")
	}
	if !strings.Contains(dsn, "127.0.0.1") && !strings.Contains(dsn, "localhost") {
		t.Fatalf("refusing non-local test DSN")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		t.Fatalf("ping: %v", err)
	}
	if err := RunMigrations(ctx, pool); err != nil {
		pool.Close()
		t.Fatalf("migrations: %v", err)
	}
	return &DB{Pool: pool, log: zap.NewNop()}, dsn
}

func testCharRow(account, name string) *CharacterRow {
	return &CharacterRow{
		AccountName: account,
		Name:        name,
		ClassType:   3,
		Sex:         0,
		ClassID:     734,
		Str:         8, Dex: 7, Con: 12, Wis: 12, Cha: 8, Intel: 12,
		Level: 1, HP: 12, MP: 10, MaxHP: 12, MaxMP: 10, AC: 10,
		X: 32689, Y: 32842, MapID: 2005, Food: 40,
	}
}

func sampleStarterItems(weaponID int32) []NewItemRow {
	rows := []NewItemRow{{
		ItemID: weaponID, Count: 1, EnchantLvl: 6, Bless: 1,
		Equipped: true, Identified: true, EquipSlot: 11,
	}}
	armor := []struct {
		id   int32
		slot int16
		eq   bool
	}{
		{20028, 1, true}, {20082, 0, false}, {20126, 2, true},
		{20173, 3, true}, {20206, 4, true}, {20232, 5, true}, {20282, 7, true},
	}
	for _, a := range armor {
		rows = append(rows, NewItemRow{
			ItemID: a.id, Count: 1, EnchantLvl: 4, Bless: 1,
			Equipped: a.eq, Identified: true, EquipSlot: a.slot,
		})
	}
	rows = append(rows, NewItemRow{ItemID: 40308, Count: 20000, Bless: 1, Identified: true})
	return rows
}

func TestCreateWithItemsIntegration(t *testing.T) {
	db, _ := integrationDB(t)
	defer db.Close()
	ctx := context.Background()
	repo := NewCharacterRepo(db)

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	account := "it_" + suffix
	if _, err := db.Pool.Exec(ctx,
		`INSERT INTO accounts (name, password_hash) VALUES ($1, $2)`, account, "x"); err != nil {
		t.Fatalf("insert account: %v", err)
	}
	defer func() {
		_, _ = db.Pool.Exec(ctx, `DELETE FROM characters WHERE account_name = $1`, account)
		_, _ = db.Pool.Exec(ctx, `DELETE FROM accounts WHERE name = $1`, account)
	}()

	countChars := func(name string) int {
		var n int
		if err := db.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM characters WHERE name = $1`, name).Scan(&n); err != nil {
			t.Fatalf("count chars: %v", err)
		}
		return n
	}
	countItems := func(name string) int {
		var n int
		if err := db.Pool.QueryRow(ctx,
			`SELECT COUNT(*) FROM character_items ci JOIN characters c ON c.id = ci.char_id WHERE c.name = $1`, name).Scan(&n); err != nil {
			t.Fatalf("count items: %v", err)
		}
		return n
	}

	// 1. Happy path: character + 9 items + initial spells in one transaction.
	name1 := "ItChar1" + suffix[len(suffix)-6:]
	row1 := testCharRow(account, name1)
	items1 := sampleStarterItems(120)
	if err := repo.CreateWithItems(ctx, row1, items1, []int32{1, 2, 4}); err != nil {
		t.Fatalf("CreateWithItems happy path: %v", err)
	}
	if row1.ID <= 0 {
		t.Fatalf("character id not set: %d", row1.ID)
	}
	if got := countChars(name1); got != 1 {
		t.Fatalf("char count=%d want 1", got)
	}
	if got := countItems(name1); got != len(items1) {
		t.Fatalf("item count=%d want %d", got, len(items1))
	}
	var equippedCount, weaponEnchant, armorEnchants int
	if err := db.Pool.QueryRow(ctx,
		`SELECT COUNT(*) FILTER (WHERE equipped),
		        COALESCE(MAX(CASE WHEN item_id=120 THEN enchant_lvl END),0),
		        COUNT(*) FILTER (WHERE item_id IN (20028,20082,20126,20173,20206,20232,20282) AND enchant_lvl=4)
		 FROM character_items WHERE char_id=$1`, row1.ID).Scan(&equippedCount, &weaponEnchant, &armorEnchants); err != nil {
		t.Fatalf("verify items: %v", err)
	}
	if equippedCount != 7 || weaponEnchant != 6 || armorEnchants != 7 {
		t.Fatalf("item state wrong: equipped=%d weapon=%d armor4=%d", equippedCount, weaponEnchant, armorEnchants)
	}
	var spellsRaw string
	if err := db.Pool.QueryRow(ctx, `SELECT known_spells::text FROM characters WHERE id=$1`, row1.ID).Scan(&spellsRaw); err != nil {
		t.Fatalf("read spells: %v", err)
	}
	if spellsRaw != "[1, 2, 4]" && spellsRaw != "[1,2,4]" {
		t.Fatalf("known_spells=%s", spellsRaw)
	}

	// 2. Atomic rollback: force an item insert failure AFTER the character insert.
	if _, err := db.Pool.Exec(ctx, `ALTER TABLE character_items ADD CONSTRAINT it_reject_neg99 CHECK (item_id <> -99)`); err != nil {
		t.Fatalf("add temp constraint: %v", err)
	}
	nameFail := "ItFail" + suffix[len(suffix)-6:]
	rowFail := testCharRow(account, nameFail)
	badItems := append(sampleStarterItems(120), NewItemRow{ItemID: -99, Count: 1})
	if err := repo.CreateWithItems(ctx, rowFail, badItems, nil); err == nil {
		t.Fatalf("expected item insert failure to fail transaction")
	}
	if got := countChars(nameFail); got != 0 {
		t.Fatalf("rollback failed: character row still exists (%d)", got)
	}
	if _, err := db.Pool.Exec(ctx, `ALTER TABLE character_items DROP CONSTRAINT it_reject_neg99`); err != nil {
		t.Fatalf("drop temp constraint: %v", err)
	}

	// 3. Retry same name after failure → exactly one character + one item set.
	rowRetry := testCharRow(account, nameFail)
	if err := repo.CreateWithItems(ctx, rowRetry, sampleStarterItems(120), nil); err != nil {
		t.Fatalf("retry after rollback: %v", err)
	}
	if got := countChars(nameFail); got != 1 {
		t.Fatalf("retry char count=%d want 1", got)
	}
	if got := countItems(nameFail); got != 9 {
		t.Fatalf("retry item count=%d want 9", got)
	}

	// 4. Duplicate create (retry after success) must fail and not touch existing items.
	rowDup := testCharRow(account, nameFail)
	if err := repo.CreateWithItems(ctx, rowDup, sampleStarterItems(35), nil); err == nil {
		t.Fatalf("duplicate character name must fail")
	}
	if got := countItems(nameFail); got != 9 {
		t.Fatalf("duplicate create modified existing items: %d", got)
	}

	// 5. Concurrent create same name → exactly one winner, no duplicated items.
	for i := 0; i < 5; i++ {
		raceName := fmt.Sprintf("ItRace%d%s", i, suffix[len(suffix)-6:])
		var wg sync.WaitGroup
		start := make(chan struct{})
		errs := make([]error, 2)
		ids := make([]int32, 2)
		for g := 0; g < 2; g++ {
			wg.Add(1)
			go func(g int) {
				defer wg.Done()
				r := testCharRow(account, raceName)
				<-start
				errs[g] = repo.CreateWithItems(ctx, r, sampleStarterItems(int32(120+g)), nil)
				ids[g] = r.ID
			}(g)
		}
		close(start)
		wg.Wait()
		okCount := 0
		for _, err := range errs {
			if err == nil {
				okCount++
			}
		}
		if okCount != 1 {
			t.Fatalf("race %d: winners=%d want 1 (errs=%v)", i, okCount, errs)
		}
		if got := countChars(raceName); got != 1 {
			t.Fatalf("race %d: char count=%d want 1", i, got)
		}
		if got := countItems(raceName); got != 9 {
			t.Fatalf("race %d: item count=%d want 9", i, got)
		}
	}

	// 6. Same account, second character isolation.
	name2 := "ItChar2" + suffix[len(suffix)-6:]
	row2 := testCharRow(account, name2)
	items2 := sampleStarterItems(35)[:3]
	if err := repo.CreateWithItems(ctx, row2, items2, nil); err != nil {
		t.Fatalf("second char: %v", err)
	}
	if got := countItems(name2); got != 3 {
		t.Fatalf("second char items=%d want 3", got)
	}
	if got := countItems(name1); got != 9 {
		t.Fatalf("first char items changed: %d", got)
	}
	if row1.ID == row2.ID {
		t.Fatalf("character ids collided")
	}
}

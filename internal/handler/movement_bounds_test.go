package handler

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/l1jgo/server/internal/config"
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// newMovementBoundsTestMapData 建一張 4x4 的地圖 900（100..103 × 100..103），tile 內容由 tileData 指定。
func newMovementBoundsTestMapData(t *testing.T, tileData string) *data.MapDataTable {
	t.Helper()
	dir := t.TempDir()
	tileDir := filepath.Join(dir, "maps")
	if err := os.Mkdir(tileDir, 0o755); err != nil {
		t.Fatalf("建立測試地圖目錄失敗: %v", err)
	}
	yamlPath := filepath.Join(dir, "map_list.yaml")
	yaml := `maps:
  - map_id: 900
    name: test-bounds
    start_x: 100
    end_x: 103
    start_y: 100
    end_y: 103
`
	if err := os.WriteFile(yamlPath, []byte(yaml), 0o644); err != nil {
		t.Fatalf("寫入 map_list.yaml 失敗: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tileDir, "900.txt"), []byte(tileData), 0o644); err != nil {
		t.Fatalf("寫入 900.txt 失敗: %v", err)
	}
	maps, err := data.LoadMapData(yamlPath, tileDir)
	if err != nil {
		t.Fatalf("載入測試地圖失敗: %v", err)
	}
	if maps.GetInfo(900) == nil {
		t.Fatalf("測試地圖 900 未載入")
	}
	return maps
}

func newMovementBoundsPlayer(t *testing.T, ws *world.State, id uint64, x, y int32, maps *data.MapDataTable) (*world.PlayerInfo, *Deps) {
	t.Helper()
	sess := newHandlerTestSession(t, id)
	player := &world.PlayerInfo{
		SessionID: sess.ID,
		Session:   sess,
		CharID:    int32(1000 + id),
		Name:      fmt.Sprintf("bounds-%d", id),
		X:         x,
		Y:         y,
		MapID:     900,
	}
	ws.AddPlayer(player)
	deps := &Deps{
		World:   ws,
		Config:  &config.Config{Server: config.ServerConfig{Language: 5}},
		Log:     zap.NewNop(),
		MapData: maps,
	}
	return player, deps
}

func TestHandleMoveRejectsOutOfMapBounds(t *testing.T) {
	allPassable := "3,3,3,3\n3,3,3,3\n3,3,3,3\n3,3,3,3\n"
	ws := world.NewState()
	maps := newMovementBoundsTestMapData(t, allPassable)
	player, deps := newMovementBoundsPlayer(t, ws, 1, 103, 100, maps)
	// heading 2 = East，目的地 x=104 超出 map 900 end_x=103。
	HandleMove(player.Session, moveReader(103, 100, 2), deps)
	if player.X != 103 || player.Y != 100 {
		t.Fatalf("越界移動應被拒絕且座標不變，got=(%d,%d)", player.X, player.Y)
	}
}

func TestHandleMoveRejectsImpassableTerrain(t *testing.T) {
	// row y=100: x=100 passable, x=101 blocked, x=102/103 passable；其餘列全 passable。
	tileData := "3,0,3,3\n3,3,3,3\n3,3,3,3\n3,3,3,3\n"
	ws := world.NewState()
	maps := newMovementBoundsTestMapData(t, tileData)
	player, deps := newMovementBoundsPlayer(t, ws, 2, 100, 100, maps)
	HandleMove(player.Session, moveReader(100, 100, 2), deps)
	if player.X != 100 || player.Y != 100 {
		t.Fatalf("不可通行地形應被拒絕且座標不變，got=(%d,%d)", player.X, player.Y)
	}
}

func TestHandleMoveAllowsPassableTile(t *testing.T) {
	allPassable := "3,3,3,3\n3,3,3,3\n3,3,3,3\n3,3,3,3\n"
	ws := world.NewState()
	maps := newMovementBoundsTestMapData(t, allPassable)
	player, deps := newMovementBoundsPlayer(t, ws, 3, 100, 101, maps)
	// heading 2 = East，目的格 (101,101) 可通行。
	HandleMove(player.Session, moveReader(100, 101, 2), deps)
	if player.X != 101 || player.Y != 101 {
		t.Fatalf("可通行格應正常移動到 (101,101)，got=(%d,%d)", player.X, player.Y)
	}
}

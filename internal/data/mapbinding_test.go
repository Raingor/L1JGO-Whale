package data

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTempFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("建立目錄失敗：%v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("寫入 %s 失敗：%v", name, err)
	}
	return path
}

func TestMapBindingPixelToTileRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := writeTempFile(t, dir, "map_bindings.yaml", `mapping_version: 1
bindings:
  - binding_id: b-test-1
    binding_version: 1
    status: candidate
    source_kind: classic_scene_art
    pipi_map_id: ''
    internal_map_id: 2005
    grid:
      tile_px: 24
      pixel_origin_x: 0
      pixel_origin_y: 0
      origin_world_x: 32662
      origin_world_y: 32813
    bounds: {x0: 32512, x1: 32895, y0: 32704, y1: 33087}
    bounds_verified: true
    walk_mask_source: whale_tiles
    spawn: {x: 32689, y: 32842, heading: 0}
    portals: []
    persistence_impact: none
    rollback_ref: whale_native_tiles
    evidence: test
`)
	table, err := LoadMapBindings(path)
	if err != nil {
		t.Fatalf("LoadMapBindings() error = %v", err)
	}
	b := table.ByInternalMap(2005)
	if b == nil {
		t.Fatalf("找不到 internal_map_id 2005 的綁定")
	}

	// 像素 (0,0) 就是世界格原點 (32662,32813)。
	if x, y := b.PixelToTile(0, 0); x != 32662 || y != 32813 {
		t.Fatalf("PixelToTile(0,0) = (%d,%d)，應為 (32662,32813)", x, y)
	}
	// 每 24 px 進一格；不足一格的像素仍屬同一格。
	if x, y := b.PixelToTile(23.9, 47.9); x != 32662 || y != 32814 {
		t.Fatalf("PixelToTile(23.9,47.9) = (%d,%d)，應為 (32662,32814)", x, y)
	}
	if x, y := b.PixelToTile(24, 24); x != 32663 || y != 32814 {
		t.Fatalf("PixelToTile(24,24) = (%d,%d)，應為 (32663,32814)", x, y)
	}
	// 出生點 32689,32842 → 像素 (648,696)，中心像素再加半格。
	if px, py := b.WorldToPixel(32689, 32842); px != 648 || py != 696 {
		t.Fatalf("WorldToPixel(32689,32842) = (%v,%v)，應為 (648,696)", px, py)
	}
	if px, py := b.TileCenterPixel(32689, 32842); px != 660 || py != 708 {
		t.Fatalf("TileCenterPixel(32689,32842) = (%v,%v)，應為 (660,708)", px, py)
	}
	// 任一格的左上像素轉回格網必須是同一格（等比、無拉伸）。
	for _, tile := range [][2]int32{{32662, 32813}, {32689, 32842}, {32741, 32857}} {
		px, py := b.WorldToPixel(float64(tile[0]), float64(tile[1]))
		if gx, gy := b.PixelToTile(px, py); gx != tile[0] || gy != tile[1] {
			t.Fatalf("格 (%d,%d) → 像素 (%v,%v) → 格 (%d,%d) 不一致", tile[0], tile[1], px, py, gx, gy)
		}
	}
}

func TestLoadMapBindingsRejectsUnknownFields(t *testing.T) {
	dir := t.TempDir()
	// source_scale_x / source_scale_y 這種「x/y 各一個比例」的欄位不得存在：會拉伸圖片。
	path := writeTempFile(t, dir, "map_bindings.yaml", `mapping_version: 1
bindings:
  - binding_id: b-stretch
    binding_version: 1
    status: candidate
    source_kind: pipi_map_image
    internal_map_id: 2005
    source_scale_x: 1.0
    grid: {tile_px: 24, pixel_origin_x: 0, pixel_origin_y: 0, origin_world_x: 32662, origin_world_y: 32813}
    rollback_ref: whale_native_tiles
`)
	if _, err := LoadMapBindings(path); err == nil {
		t.Fatalf("未知欄位 source_scale_x 應被拒絕，但載入成功")
	}
}

func TestLoadMapBindingsMissingFileIsEmpty(t *testing.T) {
	table, err := LoadMapBindings(filepath.Join(t.TempDir(), "does_not_exist.yaml"))
	if err != nil {
		t.Fatalf("缺檔應回空表而非錯誤：%v", err)
	}
	if table.Count() != 0 {
		t.Fatalf("缺檔時 Count() = %d，應為 0", table.Count())
	}
}

// smallMapTable 建一個 4x4 的測試地圖：中心 (900,100) 不可通行，其餘可通行。
func smallMapTable(t *testing.T) *MapDataTable {
	t.Helper()
	dir := t.TempDir()
	yamlPath := writeTempFile(t, dir, "map_list.yaml", `maps:
  - map_id: 900
    name: testmap
    start_x: 896
    end_x: 899
    start_y: 98
    end_y: 101
  - map_id: 901
    name: othermap
    start_x: 1000
    end_x: 1003
    start_y: 200
    end_y: 203
`)
	tileDir := filepath.Join(dir, "maps")
	// 每行 = 一個 Y，逗號分隔 = X；3 = passable east+north。
	writeTempFile(t, tileDir, "900.txt", strings.Join([]string{
		"3,3,3,3",
		"3,0,3,3",
		"3,3,3,3",
		"3,3,3,3",
	}, "\n"))
	writeTempFile(t, tileDir, "901.txt", strings.Join([]string{
		"3,3,3,3",
		"3,3,3,3",
		"3,3,3,3",
		"3,3,3,3",
	}, "\n"))
	maps, err := LoadMapData(yamlPath, tileDir)
	if err != nil {
		t.Fatalf("LoadMapData() error = %v", err)
	}
	return maps
}

func bindingYAML(overrides string) string {
	return `mapping_version: 1
bindings:
  - binding_id: b-900-1
    binding_version: 1
    status: candidate
    source_kind: pipi_map_image
    pipi_map_id: 'p-900'
    internal_map_id: 900
    grid: {tile_px: 16, pixel_origin_x: 0, pixel_origin_y: 0, origin_world_x: 896, origin_world_y: 98}
    bounds: {x0: 896, x1: 899, y0: 98, y1: 101}
    bounds_verified: true
    walk_mask_source: whale_tiles
    spawn: {x: 898, y: 100, heading: 0}
    portals: []
    persistence_impact: none
    rollback_ref: whale_native_tiles
    evidence: test
` + overrides
}

func TestValidateMapBindingAgainstMapData(t *testing.T) {
	maps := smallMapTable(t)

	t.Run("clean binding passes", func(t *testing.T) {
		path := writeTempFile(t, t.TempDir(), "map_bindings.yaml", bindingYAML(""))
		table, err := LoadMapBindings(path)
		if err != nil {
			t.Fatalf("LoadMapBindings() error = %v", err)
		}
		if problems := table.Validate(maps); len(problems) != 0 {
			t.Fatalf("預期無問題，得到 %v", problems)
		}
		if table.ByPipiMap("p-900") == nil {
			t.Fatalf("ByPipiMap(p-900) 應找到綁定")
		}
		if table.ByInternalMap(900) == nil || table.ByInternalMap(901) != nil {
			t.Fatalf("ByInternalMap 索引錯誤")
		}
	})

	t.Run("bounds must equal map_list", func(t *testing.T) {
		bad := strings.Replace(bindingYAML(""), "bounds: {x0: 896, x1: 899, y0: 98, y1: 101}", "bounds: {x0: 896, x1: 900, y0: 98, y1: 101}", 1)
		path := writeTempFile(t, t.TempDir(), "map_bindings.yaml", bad)
		table, err := LoadMapBindings(path)
		if err != nil {
			t.Fatalf("LoadMapBindings() error = %v", err)
		}
		if !hasCode(table.Validate(maps), "bounds_mismatch") {
			t.Fatalf("bounds 與 map_list 不一致應回報 bounds_mismatch：%v", table.Validate(maps))
		}
	})

	t.Run("spawn must be passable", func(t *testing.T) {
		// (897,99) 在測試地圖是不可通行格。
		bad := strings.Replace(bindingYAML(""), "spawn: {x: 898, y: 100, heading: 0}", "spawn: {x: 897, y: 99, heading: 0}", 1)
		path := writeTempFile(t, t.TempDir(), "map_bindings.yaml", bad)
		table, err := LoadMapBindings(path)
		if err != nil {
			t.Fatalf("LoadMapBindings() error = %v", err)
		}
		if !hasCode(table.Validate(maps), "spawn_not_passable") {
			t.Fatalf("出生點在不可通行格應回報 spawn_not_passable：%v", table.Validate(maps))
		}
	})

	t.Run("portal destination must exist and be in bounds", func(t *testing.T) {
		bad := strings.Replace(bindingYAML(""),
			"    portals: []\n",
			"    portals:\n      - {kind: cross_map, src_x: 897, src_y: 100, dst_map_id: 999, dst_x: 1000, dst_y: 200, note: bad}\n      - {kind: cross_map, src_x: 897, src_y: 100, dst_map_id: 901, dst_x: 5000, dst_y: 200, note: bad2}\n", 1)
		path := writeTempFile(t, t.TempDir(), "map_bindings.yaml", bad)
		table, err := LoadMapBindings(path)
		if err != nil {
			t.Fatalf("LoadMapBindings() error = %v", err)
		}
		problems := table.Validate(maps)
		if !hasCode(problems, "portal_unknown_dst_map") || !hasCode(problems, "portal_dst_out_of_bounds") {
			t.Fatalf("跨圖 portal 驗證失敗：%v", problems)
		}
	})

	t.Run("unknown internal map", func(t *testing.T) {
		bad := strings.Replace(bindingYAML(""), "internal_map_id: 900", "internal_map_id: 950", 1)
		path := writeTempFile(t, t.TempDir(), "map_bindings.yaml", bad)
		table, err := LoadMapBindings(path)
		if err != nil {
			t.Fatalf("LoadMapBindings() error = %v", err)
		}
		if !hasCode(table.Validate(maps), "unknown_internal_map") {
			t.Fatalf("不存在的內部地圖應回報 unknown_internal_map：%v", table.Validate(maps))
		}
	})

	t.Run("verified requires pipi id and rollback must resolve", func(t *testing.T) {
		bad := strings.Replace(bindingYAML(""), "status: candidate", "status: verified", 1)
		bad = strings.Replace(bad, "pipi_map_id: 'p-900'", "pipi_map_id: ''", 1)
		bad = strings.Replace(bad, "rollback_ref: whale_native_tiles", "rollback_ref: b-missing", 1)
		path := writeTempFile(t, t.TempDir(), "map_bindings.yaml", bad)
		table, err := LoadMapBindings(path)
		if err != nil {
			t.Fatalf("LoadMapBindings() error = %v", err)
		}
		problems := table.Validate(maps)
		if !hasCode(problems, "verified_without_pipi_id") || !hasCode(problems, "unknown_rollback_ref") {
			t.Fatalf("verified/rollback 驗證失敗：%v", problems)
		}
	})

	t.Run("duplicate internal map is reported", func(t *testing.T) {
		dup := bindingYAML("") + `  - binding_id: b-900-2
    binding_version: 2
    status: candidate
    source_kind: pipi_map_image
    pipi_map_id: 'p-900b'
    internal_map_id: 900
    grid: {tile_px: 32, pixel_origin_x: 0, pixel_origin_y: 0, origin_world_x: 896, origin_world_y: 98}
    bounds: {x0: 896, x1: 899, y0: 98, y1: 101}
    bounds_verified: true
    walk_mask_source: whale_tiles
    spawn: {x: 898, y: 100, heading: 0}
    portals: []
    persistence_impact: none
    rollback_ref: b-900-1
    evidence: test
`
		path := writeTempFile(t, t.TempDir(), "map_bindings.yaml", dup)
		table, err := LoadMapBindings(path)
		if err != nil {
			t.Fatalf("LoadMapBindings() error = %v", err)
		}
		problems := table.Validate(maps)
		if !hasCode(problems, "duplicate_internal_map") {
			t.Fatalf("重複 internal_map_id 應被回報：%v", problems)
		}
		// 第二版 rollback 指回第一版 → 必須可解析（不得回報 unknown_rollback_ref）。
		if hasCode(problems, "unknown_rollback_ref") {
			t.Fatalf("rollback_ref 指回既有 binding_id 應可解析：%v", problems)
		}
	})
}

// 出貨資料自我檢查：data/yaml/map_bindings.yaml 必須能對 Whale 真實地圖資料通過驗證。
func TestShippedMapBindingsValidateAgainstWhaleMaps(t *testing.T) {
	yamlDir := filepath.Join("..", "..", "data", "yaml")
	table, err := LoadMapBindings(filepath.Join(yamlDir, "map_bindings.yaml"))
	if err != nil {
		t.Fatalf("LoadMapBindings(出貨檔) error = %v", err)
	}
	if table.Count() == 0 {
		t.Fatalf("出貨的 map_bindings.yaml 沒有任何綁定")
	}
	maps, err := LoadMapData(filepath.Join(yamlDir, "map_list.yaml"), filepath.Join("..", "..", "map"))
	if err != nil {
		t.Fatalf("LoadMapData(真實地圖) error = %v", err)
	}
	if problems := table.Validate(maps); len(problems) != 0 {
		t.Fatalf("出貨綁定對真實地圖驗證失敗：%v", problems)
	}
	b := table.ByInternalMap(2005)
	if b == nil {
		t.Fatalf("出貨綁定應包含既有內部地圖 2005")
	}
	// 既有存檔位置（migrations/001_phase1.sql 的 characters 預設值）必須落在綁定 bounds 內。
	if !b.Bounds.Contains(32689, 32842) {
		t.Fatalf("characters 預設位置 32689,32842 不在 2005 綁定 bounds 內")
	}
	if b.Status == BindingStatusVerified && b.PipiMapID == "" {
		t.Fatalf("尚無 pipi_map_id 的綁定不得標 verified")
	}
}

func hasCode(problems []BindingProblem, code string) bool {
	for _, p := range problems {
		if p.Code == code {
			return true
		}
	}
	return false
}

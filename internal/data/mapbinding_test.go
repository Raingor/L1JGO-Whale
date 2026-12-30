package data

import (
	"os"
	"path/filepath"
	"strconv"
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
    camera_clamp: art_rect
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
    camera_clamp: art_rect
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
		// 同一張圖、同一個 binding_version 的兩筆綁定互相矛盾 → 必須回報。
		// （不同 binding_version 是版本歷史，不算重複，見 TestVersionSupersede。）
		dup := bindingYAML("") + `  - binding_id: b-900-2
    binding_version: 1
    status: candidate
    source_kind: pipi_map_image
    pipi_map_id: 'p-900b'
    internal_map_id: 900
    grid: {tile_px: 32, pixel_origin_x: 0, pixel_origin_y: 0, origin_world_x: 896, origin_world_y: 98}
    bounds: {x0: 896, x1: 899, y0: 98, y1: 101}
    bounds_verified: true
    camera_clamp: art_rect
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

// 場景圖的真實覆蓋範圍由 grid + source_image 算出，不假裝整圖。
func TestSceneRectAndCoverageFromSourceImage(t *testing.T) {
	dir := t.TempDir()
	path := writeTempFile(t, dir, "map_bindings.yaml", `mapping_version: 2
bindings:
  - binding_id: b-art-1
    binding_version: 1
    status: candidate
    source_kind: classic_scene_art
    internal_map_id: 900
    grid: {tile_px: 24, pixel_origin_x: 0, pixel_origin_y: 0, origin_world_x: 897, origin_world_y: 99}
    source_image: {path: assets/x.jpg, natural_width: 48, natural_height: 48}
    bounds: {x0: 896, x1: 899, y0: 98, y1: 101}
    bounds_verified: true
    camera_clamp: map_bounds
    walk_mask_source: whale_tiles
    spawn: {x: 898, y: 100, heading: 0}
    portals: []
    persistence_impact: none
    rollback_ref: whale_native_tiles
    evidence: test
`)
	table, err := LoadMapBindings(path)
	if err != nil {
		t.Fatalf("LoadMapBindings() error = %v", err)
	}
	b := table.ByInternalMap(900)
	if b == nil {
		t.Fatalf("找不到 internal_map_id 900 的綁定")
	}
	// 48x48 px / 24 px = 2x2 格，從 (897,99) 開始。
	rect, ok := b.SceneRect()
	if !ok {
		t.Fatalf("有 source_image 時 SceneRect() 應成立")
	}
	if rect.X0 != 897 || rect.X1 != 898 || rect.Y0 != 99 || rect.Y1 != 100 {
		t.Fatalf("SceneRect() = %d..%d/%d..%d，應為 897..898/99..100", rect.X0, rect.X1, rect.Y0, rect.Y1)
	}
	// 地圖 4x4 = 16 格，圖覆蓋 4 格 → 25%。
	if got := b.SceneCoveragePercent(); got < 24.99 || got > 25.01 {
		t.Fatalf("SceneCoveragePercent() = %v，應為 25", got)
	}
}

func TestValidateFallbackBindingRules(t *testing.T) {
	maps := smallMapTable(t)
	fallback := func(overrides string) string {
		return `mapping_version: 2
bindings:
  - binding_id: b-900-fb
    binding_version: 2
    status: fallback_candidate
    source_kind: legacy_local_classic_whale_fallback
    pipi_map_id: ''
    internal_map_id: 900
    grid: {tile_px: 16, pixel_origin_x: 0, pixel_origin_y: 0, origin_world_x: 896, origin_world_y: 98}
    source_image: {path: assets/area/1920x1080/x.jpg, natural_width: 48, natural_height: 48}
    bounds: {x0: 896, x1: 899, y0: 98, y1: 101}
    bounds_verified: true
    camera_clamp: map_bounds
    walk_mask_source: whale_tiles
    spawn: {x: 898, y: 100, heading: 0}
    portals: []
    persistence_impact: none
    rollback_ref: whale_native_tiles
    evidence: test
` + overrides
	}
	load := func(t *testing.T, body string) *MapBindingTable {
		t.Helper()
		table, err := LoadMapBindings(writeTempFile(t, t.TempDir(), "map_bindings.yaml", body))
		if err != nil {
			t.Fatalf("LoadMapBindings() error = %v", err)
		}
		return table
	}

	t.Run("clean fallback binding passes", func(t *testing.T) {
		if problems := load(t, fallback("")).Validate(maps); len(problems) != 0 {
			t.Fatalf("預期無問題，得到 %v", problems)
		}
	})

	t.Run("fallback must not claim a pipi map id", func(t *testing.T) {
		body := strings.Replace(fallback(""), "pipi_map_id: ''", "pipi_map_id: 'p-900'", 1)
		if problems := load(t, body).Validate(maps); !hasCode(problems, "fallback_with_pipi_id") {
			t.Fatalf("fallback 自稱有 pipi_map_id 應回報 fallback_with_pipi_id：%v", problems)
		}
	})

	t.Run("camera_clamp must be declared", func(t *testing.T) {
		body := strings.Replace(fallback(""), "    camera_clamp: map_bounds\n", "", 1)
		if problems := load(t, body).Validate(maps); !hasCode(problems, "unknown_camera_clamp") {
			t.Fatalf("未宣告 camera_clamp 應回報 unknown_camera_clamp：%v", problems)
		}
	})

	t.Run("source image must declare a path and size", func(t *testing.T) {
		body := strings.Replace(fallback(""), "natural_width: 48, natural_height: 48", "natural_width: 0, natural_height: 48", 1)
		if problems := load(t, body).Validate(maps); !hasCode(problems, "invalid_source_image") {
			t.Fatalf("source_image 缺尺寸應回報 invalid_source_image：%v", problems)
		}
	})

	t.Run("scene art must overlap the map and cover the spawn", func(t *testing.T) {
		// 圖面擺到地圖外（origin_world 896+50）。
		outside := strings.Replace(fallback(""), "origin_world_x: 896", "origin_world_x: 946", 1)
		if problems := load(t, outside).Validate(maps); !hasCode(problems, "scene_art_outside_map") {
			t.Fatalf("圖面落在地圖外應回報 scene_art_outside_map：%v", problems)
		}
		// 圖面只覆蓋 3x1 格（896..898/98..98），出生點 898,100 在圖外。
		short := strings.Replace(fallback(""), "natural_width: 48, natural_height: 48", "natural_width: 48, natural_height: 16", 1)
		if problems := load(t, short).Validate(maps); !hasCode(problems, "spawn_outside_scene_art") {
			t.Fatalf("出生點在圖面外應回報 spawn_outside_scene_art：%v", problems)
		}
	})
}

// 回退：只載入到某個 binding_version，就可以回到上一版呈現（v3 皮皮原生地形 → v2 Classic fallback → v1 2005）。
func TestUpToVersionRollbackDropsFallbackBindings(t *testing.T) {
	yamlDir := filepath.Join("..", "..", "data", "yaml")
	table, err := LoadMapBindings(filepath.Join(yamlDir, "map_bindings.yaml"))
	if err != nil {
		t.Fatalf("LoadMapBindings(出貨檔) error = %v", err)
	}
	full := table.Count()
	if full != 91 {
		t.Fatalf("出貨綁定應含 2005 基準 + 3 筆 v2 fallback + 3 筆 v3 皮皮原生地形 + 17 筆 v4 batch1 + 13 筆 v5 batch2 + 39 筆 v6 batch3 + 8 筆 v7 batch4 + 6 筆 v8 batch5 + 1 筆 v9 map 4，實際 %d 筆", full)
	}
	if table.ActiveCount() != 88 {
		t.Fatalf("實際生效的綁定應為 88 筆（2005 + 53/63/72 最高版 + 17 張 batch1 + 13 張 batch2 + 39 張 batch3 + 8 張 batch4 + 6 張 batch5 + map 4），得到 %d", table.ActiveCount())
	}
	rolled := table.UpToVersion(1)
	if rolled.ByInternalMap(2005) == nil {
		t.Fatalf("回退到 binding_version 1 應保留 2005 基準")
	}
	if rolled.Count() != 1 || rolled.ActiveCount() != 1 {
		t.Fatalf("UpToVersion(1) 應只剩 2005 基準（1/1），得到 %d/%d", rolled.Count(), rolled.ActiveCount())
	}
	for _, id := range []int16{53, 63, 72, 20, 77} {
		if b := rolled.ByInternalMap(id); b != nil {
			t.Fatalf("回退到 binding_version 1 後 map %d 仍被綁定（binding_version=%d）", id, b.BindingVersion)
		}
	}
	if rolled.Count() >= full {
		t.Fatalf("UpToVersion(1) 應濾掉試點綁定：%d → %d", full, rolled.Count())
	}
	if got := table.UpToVersion(0); got.Count() != full {
		t.Fatalf("UpToVersion(0) 應不限制（%d），得到 %d", full, got.Count())
	}
	// v2 切片：回到 Classic fallback 呈現，pipi_map_id 仍為空（CHECK）。
	v2 := table.UpToVersion(2)
	if v2.Count() != 4 || v2.ActiveCount() != 4 {
		t.Fatalf("UpToVersion(2) 應只剩 2005 + 3 筆 v2 fallback（4/4），得到 %d/%d", v2.Count(), v2.ActiveCount())
	}
	for _, id := range []int16{53, 63, 72} {
		b := v2.ByInternalMap(id)
		if b == nil || b.BindingVersion != 2 || b.Status != BindingStatusFallbackCandidate || b.PipiMapID != "" {
			t.Fatalf("UpToVersion(2) 的 map %d 應回到 v2 fallback（pipi_map_id 空），實際 %+v", id, b)
		}
	}
	// 完整表（v4）：三張 v3 試點圖 + 17 張 v4 batch1 都是皮皮原生地形；v3 切片只留 3 張試點。
	if got := table.UpToVersion(3); got.Count() != 7 || got.ActiveCount() != 4 {
		t.Fatalf("UpToVersion(3) 應只剩 2005 + 3 筆 v2 + 3 筆 v3（7/4），得到 %d/%d", got.Count(), got.ActiveCount())
	}
	v3 := table.UpToVersion(3)
	for _, id := range []int16{53, 63, 72} {
		if b := v3.ByInternalMap(id); b == nil || b.BindingVersion != 3 {
			t.Fatalf("UpToVersion(3) 的 map %d 應回到 v3 皮皮原生地形試點，實際 %+v", id, b)
		}
	}
	for _, id := range []int16{20, 43, 44, 45, 46, 47, 48, 49, 50, 61, 76, 77, 78, 79, 80, 81, 82} {
		if b := v3.ByInternalMap(id); b != nil {
			t.Fatalf("UpToVersion(3) 後 batch1 map %d 仍被綁定（binding_version=%d），應只剩 3 張試點圖", id, b.BindingVersion)
		}
	}
	if got := table.UpToVersion(4); got.Count() != 24 || got.ActiveCount() != 21 {
		t.Fatalf("UpToVersion(4) 應只剩 24 筆綁定 / 21 筆生效（2005 + 3 張 v3 試點 + 17 張 batch1，不含 13 筆 v5），得到 %d/%d",
			got.Count(), got.ActiveCount())
	}
	v4 := table.UpToVersion(4)
	for _, id := range []int16{53, 63, 72} {
		if b := v4.ByInternalMap(id); b == nil || b.BindingVersion != 3 {
			t.Fatalf("UpToVersion(4) 的 map %d 應為 v3 試點，實際 %+v", id, b)
		}
	}
	for _, id := range []int16{20, 43, 46, 81} {
		if b := v4.ByInternalMap(id); b == nil || b.BindingVersion != 4 {
			t.Fatalf("UpToVersion(4) 的 batch1 map %d 應為 v4 綁定，實際 %+v", id, b)
		}
	}
	for _, id := range []int16{3, 21, 59, 60, 75, 455, 461, 473, 521, 522, 523, 524, 530} {
		if b := v4.ByInternalMap(id); b != nil {
			t.Fatalf("UpToVersion(4) 後 batch2 map %d 仍被綁定（binding_version=%d），應只剩 20 圖", id, b.BindingVersion)
		}
	}
	// v5 切片：回到 batch2 上線前的狀態（37 筆 / 34 筆生效），batch3 39 張全部沒有綁定。
	if got := table.UpToVersion(5); got.Count() != 37 || got.ActiveCount() != 34 {
		t.Fatalf("UpToVersion(5) 應剩 37 筆綁定 / 34 筆生效（2005 + 3 張 v3 試點 + 17 張 batch1 + 13 張 batch2，不含 39 筆 v6），得到 %d/%d",
			got.Count(), got.ActiveCount())
	}
	v5 := table.UpToVersion(5)
	for _, id := range []int16{3, 21, 59, 530} {
		if b := v5.ByInternalMap(id); b == nil || b.BindingVersion != 5 {
			t.Fatalf("UpToVersion(5) 的 batch2 map %d 應為 v5 綁定，實際 %+v", id, b)
		}
	}
	for _, id := range []int16{28, 1, 30, 51, 308, 307, 441} {
		if b := v5.ByInternalMap(id); b != nil {
			t.Fatalf("UpToVersion(5) 後 batch3 map %d 仍被綁定（binding_version=%d），應只剩 34 圖", id, b.BindingVersion)
		}
	}
	// v6 切片：回到 batch4 上線前的狀態（76 筆 / 73 筆生效 = 72 圖），batch4 8 張全部沒有綁定。
	if got := table.UpToVersion(6); got.Count() != 76 || got.ActiveCount() != 73 {
		t.Fatalf("UpToVersion(6) 應剩 76 筆綁定 / 73 筆生效（2005 + 3 張 v3 試點 + 17 張 batch1 + 13 張 batch2 + 39 張 batch3，不含 8 筆 v7），得到 %d/%d",
			got.Count(), got.ActiveCount())
	}
	v6 := table.UpToVersion(6)
	for _, id := range []int16{28, 1, 30, 308} {
		if b := v6.ByInternalMap(id); b == nil || b.BindingVersion != 6 {
			t.Fatalf("UpToVersion(6) 的 batch3 map %d 應為 v6 綁定，實際 %+v", id, b)
		}
	}
	for _, id := range []int16{309, 480, 69, 244, 70, 1017, 0, 440} {
		if b := v6.ByInternalMap(id); b != nil {
			t.Fatalf("UpToVersion(6) 後 batch4 map %d 仍被綁定（binding_version=%d），應只剩 72 圖", id, b.BindingVersion)
		}
	}
	// v7 切片：回到 batch5 上線前的狀態（84 筆 / 81 筆生效 = 80 圖），batch5 6 張全部沒有綁定。
	if got := table.UpToVersion(7); got.Count() != 84 || got.ActiveCount() != 81 {
		t.Fatalf("UpToVersion(7) 應剩 84 筆綁定 / 81 筆生效（2005 + 3 v3 + 17 batch1 + 13 batch2 + 39 batch3 + 8 batch4，不含 6 筆 v8），得到 %d/%d",
			got.Count(), got.ActiveCount())
	}
	v7 := table.UpToVersion(7)
	for _, id := range []int16{309, 480, 0, 440} {
		if b := v7.ByInternalMap(id); b == nil || b.BindingVersion != 7 {
			t.Fatalf("UpToVersion(7) 的 batch4 map %d 應為 v7 綁定，實際 %+v", id, b)
		}
	}
	for _, id := range []int16{304, 25, 26, 27, 303, 450} {
		if b := v7.ByInternalMap(id); b != nil {
			t.Fatalf("UpToVersion(7) 後 batch5 map %d 仍被綁定（binding_version=%d），應只剩 80 圖", id, b.BindingVersion)
		}
	}
	// v8 切片：回到 batch6 上線前的狀態（90 筆 / 87 筆生效 = 86 張公開圖 + 2005 基準），map 4 沒有 v9。
	if got := table.UpToVersion(8); got.Count() != 90 || got.ActiveCount() != 87 {
		t.Fatalf("UpToVersion(8) 應剩 90 筆綁定 / 87 筆生效（86 圖 + 2005，不含 map 4 v9），得到 %d/%d",
			got.Count(), got.ActiveCount())
	}
	v8 := table.UpToVersion(8)
	for _, id := range []int16{304, 25, 26, 27, 303, 450} {
		if b := v8.ByInternalMap(id); b == nil || b.BindingVersion != 8 {
			t.Fatalf("UpToVersion(8) 的 batch5 map %d 應為 v8 綁定，實際 %+v", id, b)
		}
	}
	if b := v8.ByInternalMap(4); b != nil {
		t.Fatalf("UpToVersion(8) 後 map 4 不得有綁定（得到 %s v%d）", b.BindingID, b.BindingVersion)
	}
	if got := table.UpToVersion(9); got.Count() != full || got.ActiveCount() != table.ActiveCount() {
		t.Fatalf("UpToVersion(9) 應等於完整表（%d/%d），得到 %d/%d",
			full, table.ActiveCount(), got.Count(), got.ActiveCount())
	}
}

// 版本取代：同一張圖可以有 v1/v2/v3 多筆；索引取最高版，舊版留在檔案裡當回退點。
func TestVersionSupersedeKeepsRollbackTargets(t *testing.T) {
	yamlDir := filepath.Join("..", "..", "data", "yaml")
	table, err := LoadMapBindings(filepath.Join(yamlDir, "map_bindings.yaml"))
	if err != nil {
		t.Fatalf("LoadMapBindings(出貨檔) error = %v", err)
	}
	for _, id := range []int16{53, 63, 72} {
		b := table.ByInternalMap(id)
		if b == nil || b.BindingVersion != 3 {
			t.Fatalf("map %d 的生效綁定應為 binding_version 3，得到 %+v", id, b)
		}
		prev := table.ByID(b.RollbackRef)
		if prev == nil {
			t.Fatalf("map %d 的 rollback_ref %q 找不到對應綁定", id, b.RollbackRef)
		}
		if prev.InternalMapID != id || prev.BindingVersion != 2 || prev.Status != BindingStatusFallbackCandidate {
			t.Fatalf("map %d 的回退點應為同圖 v2 fallback，實際 map %d v%d %s",
				id, prev.InternalMapID, prev.BindingVersion, prev.Status)
		}
		if prev.PipiMapID != "" {
			t.Fatalf("回退點 %s 是 fallback 綁定，pipi_map_id 必須留空", prev.BindingID)
		}
	}
}

// 出貨的 3 筆 fallback 試點（mapping_version 2）：改的是「呈現」，不是 Whale 權威。
// v3 上線後 v2 仍是回退點，所以這裡用 UpToVersion(2) 驗 v2 切片本身。
func TestShippedFallbackBindingsCoverPilotMaps(t *testing.T) {
	yamlDir := filepath.Join("..", "..", "data", "yaml")
	full, err := LoadMapBindings(filepath.Join(yamlDir, "map_bindings.yaml"))
	if err != nil {
		t.Fatalf("LoadMapBindings(出貨檔) error = %v", err)
	}
	if full.MappingVersion != 9 {
		t.Fatalf("mapping_version = %d，應為 9（v9 = 加上 batch6 map 4）", full.MappingVersion)
	}
	table := full.UpToVersion(2)
	maps, err := LoadMapData(filepath.Join(yamlDir, "map_list.yaml"), filepath.Join("..", "..", "map"))
	if err != nil {
		t.Fatalf("LoadMapData(真實地圖) error = %v", err)
	}
	want := map[int16]struct {
		spawnX, spawnY int32
		artW, artH     int32
		minCoverPct    float64
	}{
		53: {32810, 32731, 80, 45, 5.4},
		63: {32806, 32869, 80, 45, 3.5},
		72: {32871, 32834, 80, 45, 14.6},
	}
	for mapID, w := range want {
		b := table.ByInternalMap(mapID)
		if b == nil {
			t.Fatalf("出貨綁定缺少 fallback 試點 map %d", mapID)
		}
		if b.Status != BindingStatusFallbackCandidate || b.SourceKind != BindingSourceLegacyLocalFallback {
			t.Fatalf("map %d 的 status/source_kind = %s/%s，應為 fallback_candidate/legacy_local_classic_whale_fallback",
				mapID, b.Status, b.SourceKind)
		}
		if b.PipiMapID != "" {
			t.Fatalf("map %d 是 fallback 試點，pipi_map_id 必須留空（CHECK），得到 %q", mapID, b.PipiMapID)
		}
		if b.RollbackRef != RollbackWhaleNativeTiles {
			t.Fatalf("map %d 的 rollback_ref = %q，應為 %s", mapID, b.RollbackRef, RollbackWhaleNativeTiles)
		}
		if b.CameraClamp != BindingCameraMapBounds {
			t.Fatalf("map %d 只覆蓋部分地圖，camera_clamp = %q 應為 %s", mapID, b.CameraClamp, BindingCameraMapBounds)
		}
		if b.WalkMaskSource != WalkMaskWhaleTiles {
			t.Fatalf("map %d 的碰撞來源 = %q，應為 %s", mapID, b.WalkMaskSource, WalkMaskWhaleTiles)
		}
		if b.Spawn.X != w.spawnX || b.Spawn.Y != w.spawnY {
			t.Fatalf("map %d 出生點 = %d,%d，應為 %d,%d", mapID, b.Spawn.X, b.Spawn.Y, w.spawnX, w.spawnY)
		}
		if info := maps.GetInfo(mapID); info == nil || !b.Bounds.Contains(info.StartX, info.StartY) {
			t.Fatalf("map %d 的 bounds 與 map_list 不一致", mapID)
		}
		rect, ok := b.SceneRect()
		if !ok {
			t.Fatalf("map %d 缺 source_image", mapID)
		}
		if rect.X1-rect.X0+1 != w.artW || rect.Y1-rect.Y0+1 != w.artH {
			t.Fatalf("map %d 場景圖覆蓋 %dx%d 格，應為 %dx%d（1920x1080 / 24px，不得拉伸）",
				mapID, rect.X1-rect.X0+1, rect.Y1-rect.Y0+1, w.artW, w.artH)
		}
		if pct := b.SceneCoveragePercent(); pct < w.minCoverPct {
			t.Fatalf("map %d 場景圖覆蓋率 = %.2f%%，低於預期 %.1f%%（覆蓋限制被竄改？）", mapID, pct, w.minCoverPct)
		}
		if !rect.Contains(b.Spawn.X, b.Spawn.Y) {
			t.Fatalf("map %d 出生點不在場景圖覆蓋範圍內", mapID)
		}
		if len(b.Portals) == 0 {
			t.Fatalf("map %d 應有 portal_list 的門/出口", mapID)
		}
		for _, p := range b.Portals {
			if p.DstMapID != b.InternalMapID && maps.GetInfo(p.DstMapID) == nil {
				t.Fatalf("map %d 的 portal 目的地 map %d 不存在", mapID, p.DstMapID)
			}
		}
		if b.BindingVersion != 2 {
			t.Fatalf("map %d 的 fallback 綁定應為 binding_version 2（可回退到 1）", mapID)
		}
	}
}

// 出貨的 3 筆皮皮公開原生地形試點（mapping_version 3）：pipi_map_id 有值、投影不得拉伸、
// bounds/grid 與 Whale 完全一致、spawn = 皮皮 zone spawn 且 Whale 可通行。
func TestShippedPipiTerrainBindingsCoverPilotMaps(t *testing.T) {
	yamlDir := filepath.Join("..", "..", "data", "yaml")
	table, err := LoadMapBindings(filepath.Join(yamlDir, "map_bindings.yaml"))
	if err != nil {
		t.Fatalf("LoadMapBindings(出貨檔) error = %v", err)
	}
	maps, err := LoadMapData(filepath.Join(yamlDir, "map_list.yaml"), filepath.Join("..", "..", "map"))
	if err != nil {
		t.Fatalf("LoadMapData(真實地圖) error = %v", err)
	}
	type want struct {
		pipiID     string
		zone       string
		spawnX     int32
		spawnY     int32
		cells      [2]int
		blocks     int
		tilesets   int
		edges      string
		coverageLo float64
		x0, x1     int32
		y0, y1     int32
	}
	cases := map[int16]want{
		53: {"53", "奇岩地監1樓", 32806, 32734, [2]int{256, 256}, 11, 62, PipiEdgesIdentical, 68.75, 32640, 32895, 32640, 32895},
		63: {"63", "伊娃王國", 32735, 32799, [2]int{320, 320}, 25, 100, PipiEdgesIdentical, 100, 32576, 32895, 32640, 32959},
		72: {"72", "水晶洞穴1樓", 32743, 32833, [2]int{192, 128}, 6, 69, PipiEdgesIdenticalExceptCheck, 100, 32704, 32895, 32768, 32895},
	}
	for mapID, w := range cases {
		b := table.ByInternalMap(mapID)
		if b == nil {
			t.Fatalf("出貨綁定缺少皮皮原生地形試點 map %d", mapID)
		}
		if b.BindingVersion != 3 {
			t.Fatalf("map %d 生效綁定應為 binding_version 3，得到 %d", mapID, b.BindingVersion)
		}
		if b.Status != BindingStatusPilotImportCandidate || b.SourceKind != BindingSourcePipiNativeTerrain {
			t.Fatalf("map %d 的 status/source_kind = %s/%s，應為 %s/%s", mapID, b.Status, b.SourceKind,
				BindingStatusPilotImportCandidate, BindingSourcePipiNativeTerrain)
		}
		if b.PipiMapID != w.pipiID {
			t.Fatalf("map %d 的 pipi_map_id = %q，應為 %q（不再 CHECK）", mapID, b.PipiMapID, w.pipiID)
		}
		if table.ByPipiMap(w.pipiID) != b {
			t.Fatalf("ByPipiMap(%s) 應回傳 map %d 的綁定", w.pipiID, mapID)
		}
		if b.CameraClamp != BindingCameraMapBounds || b.WalkMaskSource != WalkMaskWhaleTiles {
			t.Fatalf("map %d 的 camera_clamp/walk_mask_source = %q/%q", mapID, b.CameraClamp, b.WalkMaskSource)
		}
		if b.PortalsSource != PortalsSourceWhaleFallback || b.NpcPosSource != NpcPosSourceWhaleSpawnList {
			t.Fatalf("map %d 的 portals_source/npc_pos_source = %q/%q，應為 Whale 本機 fallback（皮皮 portal/NPC ㏐ CHECK）",
				mapID, b.PortalsSource, b.NpcPosSource)
		}
		if b.SourceImage != nil {
			t.Fatalf("map %d 的皮皮原生地形綁定不得帶 source_image（那是 v2 fallback 的圖）", mapID)
		}
		terr := b.PipiTerrain
		if terr == nil {
			t.Fatalf("map %d 缺 pipi_terrain", mapID)
		}
		if terr.Projection != PipiTerrainProjectionIsometric || terr.TileSize != 24 ||
			terr.CellW != 48 || terr.CellH != 24 || terr.BlockCells != 64 {
			t.Fatalf("map %d 的投影常數不符：%+v", mapID, terr)
		}
		if terr.AssetBase != "research/pipi-native-terrain-v341/" || terr.Revision != "3.4.341" {
			t.Fatalf("map %d 的 asset_base/revision = %q/%q", mapID, terr.AssetBase, terr.Revision)
		}
		if terr.License != PipiTerrainLicenseResearchOnly {
			t.Fatalf("map %d 的授權標註 = %q，應為 %s（只本機研究、不進 Git）", mapID, terr.License, PipiTerrainLicenseResearchOnly)
		}
		if terr.Zone != w.zone {
			t.Fatalf("map %d 的 zone = %q，應為 %q", mapID, terr.Zone, w.zone)
		}
		if terr.ZoneSpawn.X != w.spawnX || terr.ZoneSpawn.Y != w.spawnY {
			t.Fatalf("map %d 的 zone_spawn = %d,%d，應為 %d,%d", mapID, terr.ZoneSpawn.X, terr.ZoneSpawn.Y, w.spawnX, w.spawnY)
		}
		// spawn 新基準 = 皮皮 zone spawn（非 Whale portal 進圖點）。
		if b.Spawn.X != w.spawnX || b.Spawn.Y != w.spawnY {
			t.Fatalf("map %d 的 spawn = %d,%d，應為皮皮 zone spawn %d,%d", mapID, b.Spawn.X, b.Spawn.Y, w.spawnX, w.spawnY)
		}
		if !maps.IsPassablePoint(mapID, b.Spawn.X, b.Spawn.Y) {
			t.Fatalf("map %d 的皮皮 zone spawn %d,%d 在 Whale 格網不可通行", mapID, b.Spawn.X, b.Spawn.Y)
		}
		if !b.HasTerrainBlock(b.Spawn.X, b.Spawn.Y) {
			t.Fatalf("map %d 的 spawn 不在任何 pipi block 内（沒地形）", mapID)
		}
		if len(terr.GridCells) != 2 || terr.GridCells[0] != w.cells[0] || terr.GridCells[1] != w.cells[1] {
			t.Fatalf("map %d 的 grid_cells = %v，應為 %v", mapID, terr.GridCells, w.cells)
		}
		if len(terr.Blocks) != w.blocks {
			t.Fatalf("map %d 的 block 數 = %d，應為 %d", mapID, len(terr.Blocks), w.blocks)
		}
		if terr.TilesetCount != w.tilesets {
			t.Fatalf("map %d 的 tileset_count = %d，應為 %d", mapID, terr.TilesetCount, w.tilesets)
		}
		if terr.EdgesCheck != w.edges {
			t.Fatalf("map %d 的 edges_check = %q，應為 %q", mapID, terr.EdgesCheck, w.edges)
		}
		// bounds 必須與 map.json（= map_list）完全一致。
		if b.Bounds.X0 != w.x0 || b.Bounds.X1 != w.x1 || b.Bounds.Y0 != w.y0 || b.Bounds.Y1 != w.y1 {
			t.Fatalf("map %d 的 bounds = %+v，應為 %d..%d/%d..%d", mapID, b.Bounds, w.x0, w.x1, w.y0, w.y1)
		}
		if pct := b.TerrainCoveragePercent(); pct < w.coverageLo || pct > w.coverageLo+0.01 {
			t.Fatalf("map %d 的 block 覆蓋率 = %.2f%%，應為 %.2f%%", mapID, pct, w.coverageLo)
		}
		if len(b.Portals) == 0 {
			t.Fatalf("map %d 應有 Whale portal_list 的門/出口（本機 fallback）", mapID)
		}
		if b.RollbackRef != "b-"+w.pipiID+"-legacy-fallback-0002" {
			t.Fatalf("map %d 的 rollback_ref = %q，應指回 v2 fallback", mapID, b.RollbackRef)
		}
	}
}

// 出貨的 17 筆 batch1 綁定（mapping_version 4）：128x128 小圖、每圖 4 個 pipi block、
// edges_check 照 A 的 BATCH1-MAPS.csv（2 圖 identical：20/61；15 圖 identical_except_check，CHECK）、
// zone_spawn 照拄皮皮 manifest 原值；runtime spawn 走「pipi edges 與 Whale map/<id>.txt 兩邊都
// 可通行」規則（46/47/48/81 的 zone_spawn 兩邊都不是可走格 → 取最近的 dual-passable 格）。
func TestShippedPipiTerrainBindingsCoverBatch1Maps(t *testing.T) {
	yamlDir := filepath.Join("..", "..", "data", "yaml")
	table, err := LoadMapBindings(filepath.Join(yamlDir, "map_bindings.yaml"))
	if err != nil {
		t.Fatalf("LoadMapBindings(出貨檔) error = %v", err)
	}
	maps, err := LoadMapData(filepath.Join(yamlDir, "map_list.yaml"), filepath.Join("..", "..", "map"))
	if err != nil {
		t.Fatalf("LoadMapData(真實地圖) error = %v", err)
	}
	// zone / zone_spawn 是 work/A/round2/PIPI-ZONES.csv（皮皮 manifest zones）原值；spawn 是
	// work/B/runs/batch1/batch1-facts.json 的 runtime spawn 決定（見各筆 evidence）。
	type want struct {
		zone               string
		zoneSpawnX         int32
		zoneSpawnY         int32
		runtimeX           int32
		runtimeY           int32
		tilesets           int
		edges              string
		spawnFromZoneSpawn bool
	}
	cases := map[int16]want{
		20: {"眠龍洞穴2樓", 32767, 32767, 32767, 32767, 17, PipiEdgesIdentical, true},
		43: {"螞蟻洞窟1樓", 32767, 32767, 32767, 32767, 36, PipiEdgesIdenticalExceptCheck, true},
		44: {"螞蟻洞窟2樓", 32767, 32767, 32767, 32767, 35, PipiEdgesIdenticalExceptCheck, true},
		61: {"伊娃王國地監3樓", 32694, 32828, 32694, 32828, 19, PipiEdgesIdentical, true},
		78: {"象牙塔4樓", 32895, 32767, 32895, 32767, 98, PipiEdgesIdenticalExceptCheck, true},
		79: {"象牙塔5樓", 32773, 32806, 32773, 32806, 76, PipiEdgesIdenticalExceptCheck, true},
		80: {"象牙塔6樓", 32767, 32831, 32767, 32831, 57, PipiEdgesIdenticalExceptCheck, true},
		81: {"象牙塔7樓", 32767, 32831, 32758, 32831, 76, PipiEdgesIdenticalExceptCheck, false},
		82: {"象牙塔8樓", 32703, 32831, 32703, 32831, 69, PipiEdgesIdenticalExceptCheck, true},
		45: {"螞蟻洞窟3樓", 32767, 32767, 32767, 32767, 36, PipiEdgesIdenticalExceptCheck, true},
		46: {"螞蟻洞窟4樓", 32767, 32767, 32767, 32765, 38, PipiEdgesIdenticalExceptCheck, false},
		47: {"螞蟻洞窟5樓", 32767, 32767, 32768, 32768, 38, PipiEdgesIdenticalExceptCheck, false},
		48: {"螞蟻洞窟6樓", 32767, 32767, 32767, 32766, 39, PipiEdgesIdenticalExceptCheck, false},
		49: {"螞蟻洞窟7樓", 32767, 32767, 32767, 32767, 39, PipiEdgesIdenticalExceptCheck, true},
		50: {"螞蟻洞窟8樓", 32767, 32767, 32767, 32767, 37, PipiEdgesIdenticalExceptCheck, true},
		76: {"象牙塔2樓", 32767, 32831, 32767, 32831, 98, PipiEdgesIdenticalExceptCheck, true},
		77: {"象牙塔3樓", 32767, 32831, 32767, 32831, 110, PipiEdgesIdenticalExceptCheck, true},
	}
	for mapID, w := range cases {
		b := table.ByInternalMap(mapID)
		if b == nil {
			t.Fatalf("出貨綁定缺少 batch1 map %d", mapID)
		}
		if b.BindingVersion != 4 {
			t.Fatalf("map %d 生效綁定應為 binding_version 4，得到 %d", mapID, b.BindingVersion)
		}
		if b.BindingID != "b-"+strconv.Itoa(int(mapID))+"-pipi-terrain-0004" {
			t.Fatalf("map %d 的 binding_id = %q", mapID, b.BindingID)
		}
		if b.Status != BindingStatusPilotImportCandidate || b.SourceKind != BindingSourcePipiNativeTerrain {
			t.Fatalf("map %d 的 status/source_kind = %s/%s", mapID, b.Status, b.SourceKind)
		}
		if b.PipiMapID != strconv.Itoa(int(mapID)) {
			t.Fatalf("map %d 的 pipi_map_id = %q", mapID, b.PipiMapID)
		}
		if b.SourceImage != nil {
			t.Fatalf("map %d 的皮皮原生地形綁定不得帶 source_image（那是 v2 fallback 的圖）", mapID)
		}
		if b.CameraClamp != BindingCameraMapBounds || b.WalkMaskSource != WalkMaskWhaleTiles {
			t.Fatalf("map %d 的 camera_clamp/walk_mask_source = %q/%q（碰撞權威必須還是 Whale）",
				mapID, b.CameraClamp, b.WalkMaskSource)
		}
		if b.PortalsSource != PortalsSourceWhaleFallback || b.NpcPosSource != NpcPosSourceWhaleSpawnList {
			t.Fatalf("map %d 的 portals_source/npc_pos_source = %q/%q", mapID, b.PortalsSource, b.NpcPosSource)
		}
		// 這 17 圖過去沒有 v1/v2/v3 綁定 → 回退點就是「不改任何東西」的現況。
		if b.RollbackRef != RollbackWhaleNativeTiles {
			t.Fatalf("map %d 的 rollback_ref = %q，應為 %s", mapID, b.RollbackRef, RollbackWhaleNativeTiles)
		}
		terr := b.PipiTerrain
		if terr == nil {
			t.Fatalf("map %d 缺 pipi_terrain", mapID)
		}
		if terr.Projection != PipiTerrainProjectionIsometric || terr.TileSize != 24 ||
			terr.CellW != 48 || terr.CellH != 24 || terr.BlockCells != 64 {
			t.Fatalf("map %d 的投影常數不符：%+v", mapID, terr)
		}
		if terr.AssetBase != "research/pipi-native-terrain-v341/" || terr.Revision != "3.4.341" {
			t.Fatalf("map %d 的 asset_base/revision = %q/%q", mapID, terr.AssetBase, terr.Revision)
		}
		if terr.License != PipiTerrainLicenseResearchOnly {
			t.Fatalf("map %d 的授權標註 = %q", mapID, terr.License)
		}
		if terr.Zone != w.zone {
			t.Fatalf("map %d 的 zone = %q，應為 %q（皮皮 manifest 區名）", mapID, terr.Zone, w.zone)
		}
		// zone_spawn 是皮皮原值，不得為了讓 runtime 能跑而改寫。
		if terr.ZoneSpawn.X != w.zoneSpawnX || terr.ZoneSpawn.Y != w.zoneSpawnY {
			t.Fatalf("map %d 的 zone_spawn = %d,%d，應為皮皮 manifest 原值 %d,%d",
				mapID, terr.ZoneSpawn.X, terr.ZoneSpawn.Y, w.zoneSpawnX, w.zoneSpawnY)
		}
		if b.Spawn.X != w.runtimeX || b.Spawn.Y != w.runtimeY {
			t.Fatalf("map %d 的 runtime spawn = %d,%d，應為 %d,%d", mapID, b.Spawn.X, b.Spawn.Y, w.runtimeX, w.runtimeY)
		}
		if w.spawnFromZoneSpawn && (b.Spawn.X != terr.ZoneSpawn.X || b.Spawn.Y != terr.ZoneSpawn.Y) {
			t.Fatalf("map %d 的 zone_spawn 兩邊都可通行，runtime spawn 應等於 zone_spawn", mapID)
		}
		if !w.spawnFromZoneSpawn && (b.Spawn.X == terr.ZoneSpawn.X && b.Spawn.Y == terr.ZoneSpawn.Y) {
			t.Fatalf("map %d 的 zone_spawn 不是 dual-passable，runtime spawn 不應等於 zone_spawn", mapID)
		}
		// 128x128 小圖、每圖 4 個 block（= map.json 的 blocks）。
		if len(terr.GridCells) != 2 || terr.GridCells[0] != 128 || terr.GridCells[1] != 128 {
			t.Fatalf("map %d 的 grid_cells = %v，應為 [128 128]", mapID, terr.GridCells)
		}
		if b.Bounds.X1-b.Bounds.X0+1 != 128 || b.Bounds.Y1-b.Bounds.Y0+1 != 128 {
			t.Fatalf("map %d 的 bounds = %+v，應為 128x128", mapID, b.Bounds)
		}
		if len(terr.Blocks) != 4 {
			t.Fatalf("map %d 的 block 數 = %d，應為 4", mapID, len(terr.Blocks))
		}
		if pct := b.TerrainCoveragePercent(); pct < 99.99 {
			t.Fatalf("map %d 的 block 覆蓋率 = %.2f%%，4 個 64x64 block 應蓋滿 128x128 = 100%%", mapID, pct)
		}
		if terr.TilesetCount != w.tilesets {
			t.Fatalf("map %d 的 tileset_count = %d，應為 %d", mapID, terr.TilesetCount, w.tilesets)
		}
		if terr.EdgesCheck != w.edges {
			t.Fatalf("map %d 的 edges_check = %q，應為 %q（A 的 BATCH1-MAPS.csv；有差就不得寫 identical）",
				mapID, terr.EdgesCheck, w.edges)
		}
		if terr.EdgesCheck == PipiEdgesIdentical && (mapID != 20 && mapID != 61) {
			t.Fatalf("map %d 的走位位元與 Whale 有差（BATCH1-EDGES-CHECK.json），不得標 identical", mapID)
		}
		if !maps.IsPassablePoint(mapID, b.Spawn.X, b.Spawn.Y) {
			t.Fatalf("map %d 的 runtime spawn %d,%d 在 Whale 格網不可通行", mapID, b.Spawn.X, b.Spawn.Y)
		}
		if !b.HasTerrainBlock(b.Spawn.X, b.Spawn.Y) {
			t.Fatalf("map %d 的 runtime spawn %d,%d 不在任何 pipi block 内", mapID, b.Spawn.X, b.Spawn.Y)
		}
	}
	// 25/26/27 是 GRID_DIFF（Whale 格網大於 128x128）→ v4 不硬套 Whale 尺寸建綁定；
	// v8（batch5）才以 bounds_policy=pipi_render_within_map_bounds 綁（差異區走位 0 格，見 batch5 測試）。
	for _, id := range []int16{25, 26, 27} {
		for _, b := range table.Bindings {
			if b.InternalMapID == id && b.BindingVersion <= 4 {
				t.Fatalf("GRID_DIFF 的 map %d 不得有 v<=4 綁定，得到 %s（v%d）", id, b.BindingID, b.BindingVersion)
			}
		}
	}
	// batch1 全部不得有 spawn_not_passable（46/47/48/81 的 runtime spawn 必须是 dual-passable 選出的）。
	for _, p := range table.Validate(maps) {
		if p.Code == "spawn_not_passable" || p.Code == "spawn_outside_terrain" {
			t.Fatalf("batch1 綁定的 spawn 驗証失敗：%s", p.String())
		}
	}
}

func TestShippedPipiTerrainBindingsCoverBatch2Maps(t *testing.T) {
	yamlDir := filepath.Join("..", "..", "data", "yaml")
	table, err := LoadMapBindings(filepath.Join(yamlDir, "map_bindings.yaml"))
	if err != nil {
		t.Fatalf("LoadMapBindings(出貨檔) error = %v", err)
	}
	maps, err := LoadMapData(filepath.Join(yamlDir, "map_list.yaml"), filepath.Join("..", "..", "map"))
	if err != nil {
		t.Fatalf("LoadMapData(真實地圖) error = %v", err)
	}
	// zone / zone_spawn 是 work/A/round2/PIPI-ZONES.csv（皮皮 manifest zones）原值（map 3 例外，見下）；
	// spawn 是 work/B/runs/batch2/batch2-facts.json 的 runtime spawn 決定（見各筆 evidence）。
	type want struct {
		zone               string
		zoneSpawnX         int32
		zoneSpawnY         int32
		runtimeX           int32
		runtimeY           int32
		tilesets           int
		edges              string
		runtimeIsZoneSpawn bool
		gridW              int
		gridH              int
		blocks             int
		minCoverPct        float64
	}
	cases := map[int16]want{
		21:  {"眠龍洞穴3樓", 32760, 32761, 32760, 32761, 46, PipiEdgesIdentical, true, 192, 192, 6, 66.6},
		59:  {"伊娃王國地監1樓", 32710, 32788, 32710, 32788, 31, PipiEdgesIdenticalExceptCheck, true, 192, 128, 6, 100},
		60:  {"伊娃王國地監2樓", 32747, 32861, 32747, 32861, 41, PipiEdgesIdentical, true, 128, 192, 6, 100},
		522: {"暗影神殿1樓", 32657, 32896, 32657, 32896, 34, PipiEdgesIdentical, true, 256, 128, 8, 100},
		523: {"暗影神殿2樓", 32700, 32896, 32700, 32896, 37, PipiEdgesIdentical, true, 256, 128, 8, 100},
		455: {"魔獸訓練場", 32767, 32831, 32767, 32831, 76, PipiEdgesIdentical, true, 192, 128, 5, 83.3},
		75:  {"象牙塔1樓", 32767, 32863, 32767, 32863, 100, PipiEdgesIdenticalExceptCheck, true, 128, 192, 6, 100},
		// map 3（Gunters House）皮皮 manifest zones 沒有這張圖 → 主 Agent 2026-12-26 裁定 A：
		// zone 用 Whale map_list 名稱、zone_spawn 用 Whale portal_list 進圖點（非皮皮原值，CHECK）。
		3:   {"甘特之屋", 32675, 32814, 32675, 32814, 9, PipiEdgesIdenticalExceptCheck, true, 256, 256, 7, 43.7},
		461: {"黑魔法研究室", 32767, 32831, 32768, 32832, 134, PipiEdgesIdentical, false, 256, 128, 8, 100},
		473: {"冥法軍訓練場", 32831, 32831, 32831, 32831, 90, PipiEdgesIdentical, true, 256, 128, 8, 100},
		521: {"暗影神殿外圍", 32676, 32960, 32676, 32960, 134, PipiEdgesIdenticalExceptCheck, true, 192, 192, 8, 88.8},
		524: {"暗影神殿3樓", 32691, 32894, 32691, 32894, 36, PipiEdgesIdentical, true, 256, 128, 8, 100},
		530: {"格蘭肯神殿．長老之室", 32799, 32831, 32803, 32835, 93, PipiEdgesIdentical, false, 256, 192, 8, 66.6},
	}
	identicalOK := map[int16]bool{21: true, 60: true, 522: true, 523: true, 455: true,
		461: true, 473: true, 524: true, 530: true}
	for mapID, w := range cases {
		b := table.ByInternalMap(mapID)
		if b == nil {
			t.Fatalf("出貨綁定缺少 batch2 map %d", mapID)
		}
		if b.BindingVersion != 5 {
			t.Fatalf("map %d 生效綁定應為 binding_version 5，得到 %d", mapID, b.BindingVersion)
		}
		if b.BindingID != "b-"+strconv.Itoa(int(mapID))+"-pipi-terrain-0005" {
			t.Fatalf("map %d 的 binding_id = %q", mapID, b.BindingID)
		}
		if b.Status != BindingStatusPilotImportCandidate || b.SourceKind != BindingSourcePipiNativeTerrain {
			t.Fatalf("map %d 的 status/source_kind = %s/%s", mapID, b.Status, b.SourceKind)
		}
		if b.PipiMapID != strconv.Itoa(int(mapID)) {
			t.Fatalf("map %d 的 pipi_map_id = %q", mapID, b.PipiMapID)
		}
		if b.SourceImage != nil {
			t.Fatalf("map %d 的皮皮原生地形綁定不得帶 source_image（那是 v2 fallback 的圖）", mapID)
		}
		if b.CameraClamp != BindingCameraMapBounds || b.WalkMaskSource != WalkMaskWhaleTiles {
			t.Fatalf("map %d 的 camera_clamp/walk_mask_source = %q/%q（碰撞權威必須還是 Whale）",
				mapID, b.CameraClamp, b.WalkMaskSource)
		}
		if b.PortalsSource != PortalsSourceWhaleFallback || b.NpcPosSource != NpcPosSourceWhaleSpawnList {
			t.Fatalf("map %d 的 portals_source/npc_pos_source = %q/%q", mapID, b.PortalsSource, b.NpcPosSource)
		}
		// 這 13 圖過去沒有 v1/v2/v3/v4 綁定 → 回退點就是「不改任何東西」的現況。
		if b.RollbackRef != RollbackWhaleNativeTiles {
			t.Fatalf("map %d 的 rollback_ref = %q，應為 %s", mapID, b.RollbackRef, RollbackWhaleNativeTiles)
		}
		terr := b.PipiTerrain
		if terr == nil {
			t.Fatalf("map %d 缺 pipi_terrain", mapID)
		}
		if terr.Projection != PipiTerrainProjectionIsometric || terr.TileSize != 24 ||
			terr.CellW != 48 || terr.CellH != 24 || terr.BlockCells != 64 {
			t.Fatalf("map %d 的投影常數不符：%+v", mapID, terr)
		}
		if terr.AssetBase != "research/pipi-native-terrain-v341/" || terr.Revision != "3.4.341" {
			t.Fatalf("map %d 的 asset_base/revision = %q/%q", mapID, terr.AssetBase, terr.Revision)
		}
		if terr.License != PipiTerrainLicenseResearchOnly {
			t.Fatalf("map %d 的授權標註 = %q", mapID, terr.License)
		}
		if terr.Zone != w.zone {
			t.Fatalf("map %d 的 zone = %q，應為 %q", mapID, terr.Zone, w.zone)
		}
		if terr.ZoneSpawn.X != w.zoneSpawnX || terr.ZoneSpawn.Y != w.zoneSpawnY {
			t.Fatalf("map %d 的 zone_spawn = %d,%d，應為 %d,%d",
				mapID, terr.ZoneSpawn.X, terr.ZoneSpawn.Y, w.zoneSpawnX, w.zoneSpawnY)
		}
		if b.Spawn.X != w.runtimeX || b.Spawn.Y != w.runtimeY {
			t.Fatalf("map %d 的 runtime spawn = %d,%d，應為 %d,%d", mapID, b.Spawn.X, b.Spawn.Y, w.runtimeX, w.runtimeY)
		}
		if w.runtimeIsZoneSpawn && (b.Spawn.X != terr.ZoneSpawn.X || b.Spawn.Y != terr.ZoneSpawn.Y) {
			t.Fatalf("map %d 的 zone_spawn 兩邊都可通行，runtime spawn 應等於 zone_spawn", mapID)
		}
		if !w.runtimeIsZoneSpawn && (b.Spawn.X == terr.ZoneSpawn.X && b.Spawn.Y == terr.ZoneSpawn.Y) {
			t.Fatalf("map %d 的 zone_spawn 不是 dual-passable，runtime spawn 不應等於 zone_spawn", mapID)
		}
		if len(terr.GridCells) != 2 || terr.GridCells[0] != w.gridW || terr.GridCells[1] != w.gridH {
			t.Fatalf("map %d 的 grid_cells = %v，應為 [%d %d]", mapID, terr.GridCells, w.gridW, w.gridH)
		}
		if b.Bounds.X1-b.Bounds.X0+1 != int32(w.gridW) || b.Bounds.Y1-b.Bounds.Y0+1 != int32(w.gridH) {
			t.Fatalf("map %d 的 bounds = %+v，應為 %dx%d", mapID, b.Bounds, w.gridW, w.gridH)
		}
		if len(terr.Blocks) != w.blocks {
			t.Fatalf("map %d 的 block 數 = %d，應為 %d", mapID, len(terr.Blocks), w.blocks)
		}
		if pct := b.TerrainCoveragePercent(); pct < w.minCoverPct {
			t.Fatalf("map %d 的 block 覆蓋率 = %.2f%%，低於預期 %.1f%%", mapID, pct, w.minCoverPct)
		}
		if terr.TilesetCount != w.tilesets {
			t.Fatalf("map %d 的 tileset_count = %d，應為 %d", mapID, terr.TilesetCount, w.tilesets)
		}
		if terr.EdgesCheck != w.edges {
			t.Fatalf("map %d 的 edges_check = %q，應為 %q（BATCH2-MAPS.csv；有差就不得寫 identical）",
				mapID, terr.EdgesCheck, w.edges)
		}
		if terr.EdgesCheck == PipiEdgesIdentical && !identicalOK[mapID] {
			t.Fatalf("map %d 的走位位元與 Whale 有差（BATCH2-EDGES-CHECK.json），不得標 identical", mapID)
		}
		if !maps.IsPassablePoint(mapID, b.Spawn.X, b.Spawn.Y) {
			t.Fatalf("map %d 的 runtime spawn %d,%d 在 Whale 格網不可通行", mapID, b.Spawn.X, b.Spawn.Y)
		}
		if !b.HasTerrainBlock(b.Spawn.X, b.Spawn.Y) {
			t.Fatalf("map %d 的 runtime spawn %d,%d 不在任何 pipi block 内", mapID, b.Spawn.X, b.Spawn.Y)
		}
		// zone 來源必須寫在 evidence（皮皮 manifest 原值 vs map 3 的 Whale fallback）。
		if mapID == 3 {
			for _, want := range []string{"zone_source=whale_map_list_fallback",
				"zone_spawn_source=whale_portal_entry_fallback", "no_pipi_zone"} {
				if !strings.Contains(b.Evidence, want) {
					t.Fatalf("map 3 的 evidence 應明記 %q（皮皮 manifest zones 無此圖，非皮皮原值）", want)
				}
			}
		} else {
			for _, want := range []string{"zone_source=pipi_manifest_zones", "zone_spawn_source=pipi_manifest_zones"} {
				if !strings.Contains(b.Evidence, want) {
					t.Fatalf("map %d 的 evidence 應明記 %q", mapID, want)
				}
			}
		}
	}
	// 13 張 batch2 綁定不得有 spawn_not_passable（461/530 的 runtime spawn 是 dual-passable 選出來的）。
	for _, p := range table.Validate(maps) {
		if p.Code == "spawn_not_passable" || p.Code == "spawn_outside_terrain" {
			t.Fatalf("batch2 綁定的 spawn 驗証失敗：%s", p.String())
		}
	}
}

// TestShippedPipiTerrainBindingsCoverBatch3Maps：batch3 39 張 MATCH 圖（mapping_version 6）出貨綁定
// 逐圖核對。數值來源：work/B/runs/batch3/batch3-facts.json（前置檢查 + runtime spawn 決定）、
// work/A/round2/batch3{a..e}/BATCH3?-MAPS.csv（edges_status）與 PIPI-ZONES.csv（皮皮 manifest zone）。
// 39 圖在皮皮 manifest zones 都有 zone → zone/zone_spawn 一律皮皮原值（0 圖 fallback）。
// map 450（拉斯塔巴德正門）GRID_DIFF → 不得有任何綁定。
func TestShippedPipiTerrainBindingsCoverBatch3Maps(t *testing.T) {
	yamlDir := filepath.Join("..", "..", "data", "yaml")
	table, err := LoadMapBindings(filepath.Join(yamlDir, "map_bindings.yaml"))
	if err != nil {
		t.Fatalf("LoadMapBindings(出貨檔) error = %v", err)
	}
	maps, err := LoadMapData(filepath.Join(yamlDir, "map_list.yaml"), filepath.Join("..", "..", "map"))
	if err != nil {
		t.Fatalf("LoadMapData(真實地圖) error = %v", err)
	}
	type want struct {
		zone               string
		zoneSpawnX         int32
		zoneSpawnY         int32
		runtimeX           int32
		runtimeY           int32
		tilesets           int
		edges              string
		runtimeIsZoneSpawn bool
		gridW              int
		gridH              int
		blocks             int
		minCoverPct        float64
	}
	cases := map[int16]want{
		28:  {"沙漠地監4樓", 32794, 32800, 32794, 32800, 19, PipiEdgesIdenticalExceptCheck, true, 256, 192, 9, 75},
		10:  {"古魯丁地監4樓", 32764, 32774, 32764, 32774, 12, PipiEdgesIdentical, true, 192, 256, 10, 83.3},
		19:  {"眠龍洞穴1樓", 32767, 32767, 32767, 32767, 17, PipiEdgesIdentical, true, 192, 256, 9, 75},
		74:  {"水晶洞穴3樓", 32799, 32863, 32806, 32863, 57, PipiEdgesIdenticalExceptCheck, false, 192, 192, 9, 100},
		102: {"傲慢之塔2樓", 32799, 32799, 32798, 32799, 37, PipiEdgesIdentical, false, 192, 192, 9, 100},
		103: {"傲慢之塔3樓", 32799, 32799, 32798, 32799, 46, PipiEdgesIdenticalExceptCheck, false, 192, 192, 9, 100},
		104: {"傲慢之塔4樓", 32671, 32863, 32670, 32863, 63, PipiEdgesIdenticalExceptCheck, false, 192, 192, 9, 100},
		105: {"傲慢之塔5樓", 32671, 32863, 32671, 32863, 93, PipiEdgesIdenticalExceptCheck, true, 192, 192, 9, 100},
		1:   {"說話之島地監1樓", 32703, 32831, 32702, 32831, 66, PipiEdgesIdentical, false, 256, 256, 12, 75},
		7:   {"古魯丁地監1樓", 32810, 32728, 32810, 32728, 14, PipiEdgesIdentical, true, 256, 256, 12, 75},
		8:   {"古魯丁地監2樓", 32767, 32767, 32767, 32767, 13, PipiEdgesIdentical, true, 256, 256, 12, 75},
		9:   {"古魯丁地監3樓", 32797, 32751, 32797, 32751, 12, PipiEdgesIdentical, true, 256, 256, 12, 75},
		11:  {"古魯丁地監5樓", 32726, 32727, 32726, 32727, 12, PipiEdgesIdentical, true, 256, 256, 12, 75},
		12:  {"古魯丁地監6樓", 32767, 32767, 32767, 32767, 13, PipiEdgesIdentical, true, 256, 256, 12, 75},
		13:  {"古魯丁地監7樓", 32767, 32767, 32767, 32767, 14, PipiEdgesIdenticalExceptCheck, true, 256, 256, 12, 75},
		2:   {"說話之島地監2樓", 32735, 32831, 32735, 32832, 49, PipiEdgesIdentical, false, 320, 256, 16, 80},
		54:  {"奇岩地監2樓", 32809, 32793, 32809, 32793, 39, PipiEdgesIdenticalExceptCheck, true, 256, 256, 11, 68.7},
		55:  {"奇岩地監3樓", 32731, 32728, 32731, 32728, 36, PipiEdgesIdentical, true, 192, 256, 10, 83.3},
		30:  {"龍之谷地監1樓", 32767, 32767, 32768, 32767, 21, PipiEdgesIdenticalExceptCheck, false, 256, 256, 12, 75},
		31:  {"龍之谷地監2樓", 32767, 32767, 32767, 32766, 21, PipiEdgesIdenticalExceptCheck, false, 256, 256, 12, 75},
		32:  {"龍之谷地監3樓", 32703, 32831, 32703, 32831, 24, PipiEdgesIdenticalExceptCheck, true, 256, 256, 12, 75},
		33:  {"龍之谷地監4樓", 32703, 32831, 32702, 32832, 28, PipiEdgesIdenticalExceptCheck, false, 256, 256, 12, 75},
		35:  {"龍之谷地監5樓", 32703, 32831, 32703, 32833, 23, PipiEdgesIdenticalExceptCheck, false, 256, 256, 12, 75},
		36:  {"龍之谷地監6樓", 32703, 32831, 32703, 32831, 24, PipiEdgesIdenticalExceptCheck, true, 256, 256, 12, 75},
		56:  {"奇岩地監4樓", 32767, 32767, 32766, 32767, 48, PipiEdgesIdentical, false, 256, 256, 12, 75},
		73:  {"水晶洞穴2樓", 32799, 32799, 32799, 32784, 74, PipiEdgesIdenticalExceptCheck, false, 256, 256, 12, 75},
		51:  {"螞蟻洞窟9樓", 32735, 32799, 32735, 32799, 40, PipiEdgesIdenticalExceptCheck, true, 192, 192, 9, 100},
		101: {"傲慢之塔1樓", 32795, 32798, 32795, 32798, 55, PipiEdgesIdenticalExceptCheck, true, 192, 192, 9, 100},
		442: {"海賊島地監2樓", 32804, 32801, 32804, 32801, 56, PipiEdgesIdentical, true, 192, 192, 9, 100},
		106: {"傲慢之塔6樓", 32593, 32831, 32593, 32831, 96, PipiEdgesIdenticalExceptCheck, true, 1280, 192, 11, 18.3},
		37:  {"龍之谷地監7樓", 32667, 32868, 32667, 32868, 56, PipiEdgesIdenticalExceptCheck, true, 256, 256, 12, 75},
		307: {"拉斯塔巴德地下洞穴1樓", 32761, 32825, 32761, 32825, 75, PipiEdgesIdenticalExceptCheck, true, 256, 192, 12, 100},
		107: {"傲慢之塔7樓", 32671, 32863, 32670, 32863, 58, PipiEdgesIdenticalExceptCheck, false, 192, 192, 9, 100},
		108: {"傲慢之塔8樓", 32671, 32863, 32670, 32863, 88, PipiEdgesIdenticalExceptCheck, false, 192, 192, 9, 100},
		109: {"傲慢之塔9樓", 32671, 32863, 32670, 32863, 54, PipiEdgesIdenticalExceptCheck, false, 192, 192, 9, 100},
		110: {"傲慢之塔10樓", 32754, 32739, 32754, 32739, 43, PipiEdgesIdenticalExceptCheck, true, 192, 192, 9, 100},
		441: {"海賊島地監1樓", 32737, 32808, 32737, 32808, 51, PipiEdgesIdentical, true, 256, 256, 12, 75},
		443: {"海賊島地監3樓", 32808, 32800, 32808, 32800, 67, PipiEdgesIdentical, true, 256, 320, 14, 70},
		308: {"拉斯塔巴德地下洞穴2樓", 32750, 32827, 32750, 32827, 94, PipiEdgesIdenticalExceptCheck, true, 320, 192, 15, 100},
	}
	// A 的 BATCH3?-MAPS.csv 標 identical 的 15 張（B 獨立重比 runs/batch3/pipi-edges-check-39.json 相同）；
	// 其餘 24 張走位位元或高位元有差 → identical_except_check（CHECK 未解讀，walk_mask_source 仍 whale_tiles）。
	identicalOK := map[int16]bool{10: true, 19: true, 102: true, 1: true, 7: true, 8: true, 9: true,
		11: true, 12: true, 2: true, 55: true, 56: true, 442: true, 441: true, 443: true}
	if len(cases) != 39 {
		t.Fatalf("batch3 應為 39 張，cases 有 %d 張", len(cases))
	}
	for mapID, w := range cases {
		b := table.ByInternalMap(mapID)
		if b == nil {
			t.Fatalf("出貨綁定缺少 batch3 map %d", mapID)
		}
		if b.BindingVersion != 6 {
			t.Fatalf("map %d 生效綁定應為 binding_version 6，得到 %d", mapID, b.BindingVersion)
		}
		if b.BindingID != "b-"+strconv.Itoa(int(mapID))+"-pipi-terrain-0006" {
			t.Fatalf("map %d 的 binding_id = %q", mapID, b.BindingID)
		}
		if b.Status != BindingStatusPilotImportCandidate || b.SourceKind != BindingSourcePipiNativeTerrain {
			t.Fatalf("map %d 的 status/source_kind = %s/%s", mapID, b.Status, b.SourceKind)
		}
		if b.PipiMapID != strconv.Itoa(int(mapID)) {
			t.Fatalf("map %d 的 pipi_map_id = %q", mapID, b.PipiMapID)
		}
		if b.SourceImage != nil {
			t.Fatalf("map %d 的皮皮原生地形綁定不得帶 source_image（那是 v2 fallback 的圖）", mapID)
		}
		if b.CameraClamp != BindingCameraMapBounds || b.WalkMaskSource != WalkMaskWhaleTiles {
			t.Fatalf("map %d 的 camera_clamp/walk_mask_source = %q/%q（碰撞權威必須還是 Whale）",
				mapID, b.CameraClamp, b.WalkMaskSource)
		}
		if b.PortalsSource != PortalsSourceWhaleFallback || b.NpcPosSource != NpcPosSourceWhaleSpawnList {
			t.Fatalf("map %d 的 portals_source/npc_pos_source = %q/%q", mapID, b.PortalsSource, b.NpcPosSource)
		}
		// 這 39 圖過去沒有 v1–v5 綁定 → 回退點就是「不改任何東西」的現況。
		if b.RollbackRef != RollbackWhaleNativeTiles {
			t.Fatalf("map %d 的 rollback_ref = %q，應為 %s", mapID, b.RollbackRef, RollbackWhaleNativeTiles)
		}
		terr := b.PipiTerrain
		if terr == nil {
			t.Fatalf("map %d 缺 pipi_terrain", mapID)
		}
		if terr.Projection != PipiTerrainProjectionIsometric || terr.TileSize != 24 ||
			terr.CellW != 48 || terr.CellH != 24 || terr.BlockCells != 64 {
			t.Fatalf("map %d 的投影常數不符：%+v", mapID, terr)
		}
		if terr.AssetBase != "research/pipi-native-terrain-v341/" || terr.Revision != "3.4.341" {
			t.Fatalf("map %d 的 asset_base/revision = %q/%q", mapID, terr.AssetBase, terr.Revision)
		}
		if terr.License != PipiTerrainLicenseResearchOnly {
			t.Fatalf("map %d 的授權標註 = %q", mapID, terr.License)
		}
		if terr.Zone != w.zone {
			t.Fatalf("map %d 的 zone = %q，應為 %q", mapID, terr.Zone, w.zone)
		}
		if terr.ZoneSpawn.X != w.zoneSpawnX || terr.ZoneSpawn.Y != w.zoneSpawnY {
			t.Fatalf("map %d 的 zone_spawn = %d,%d，應為 %d,%d",
				mapID, terr.ZoneSpawn.X, terr.ZoneSpawn.Y, w.zoneSpawnX, w.zoneSpawnY)
		}
		if b.Spawn.X != w.runtimeX || b.Spawn.Y != w.runtimeY {
			t.Fatalf("map %d 的 runtime spawn = %d,%d，應為 %d,%d", mapID, b.Spawn.X, b.Spawn.Y, w.runtimeX, w.runtimeY)
		}
		if w.runtimeIsZoneSpawn && (b.Spawn.X != terr.ZoneSpawn.X || b.Spawn.Y != terr.ZoneSpawn.Y) {
			t.Fatalf("map %d 的 zone_spawn 兩邊都可通行，runtime spawn 應等於 zone_spawn", mapID)
		}
		if !w.runtimeIsZoneSpawn && (b.Spawn.X == terr.ZoneSpawn.X && b.Spawn.Y == terr.ZoneSpawn.Y) {
			t.Fatalf("map %d 的 zone_spawn 不是 dual-passable，runtime spawn 不應等於 zone_spawn", mapID)
		}
		if len(terr.GridCells) != 2 || terr.GridCells[0] != w.gridW || terr.GridCells[1] != w.gridH {
			t.Fatalf("map %d 的 grid_cells = %v，應為 [%d %d]", mapID, terr.GridCells, w.gridW, w.gridH)
		}
		if b.Bounds.X1-b.Bounds.X0+1 != int32(w.gridW) || b.Bounds.Y1-b.Bounds.Y0+1 != int32(w.gridH) {
			t.Fatalf("map %d 的 bounds = %+v，應為 %dx%d", mapID, b.Bounds, w.gridW, w.gridH)
		}
		if len(terr.Blocks) != w.blocks {
			t.Fatalf("map %d 的 block 數 = %d，應為 %d", mapID, len(terr.Blocks), w.blocks)
		}
		if pct := b.TerrainCoveragePercent(); pct < w.minCoverPct {
			t.Fatalf("map %d 的 block 覆蓋率 = %.2f%%，低於預期 %.1f%%", mapID, pct, w.minCoverPct)
		}
		if terr.TilesetCount != w.tilesets {
			t.Fatalf("map %d 的 tileset_count = %d，應為 %d", mapID, terr.TilesetCount, w.tilesets)
		}
		if terr.EdgesCheck != w.edges {
			t.Fatalf("map %d 的 edges_check = %q，應為 %q（BATCH3?-MAPS.csv；有差就不得寫 identical）",
				mapID, terr.EdgesCheck, w.edges)
		}
		if terr.EdgesCheck == PipiEdgesIdentical && !identicalOK[mapID] {
			t.Fatalf("map %d 的走位位元與 Whale 有差（pipi-edges-check-39.json），不得標 identical", mapID)
		}
		if !maps.IsPassablePoint(mapID, b.Spawn.X, b.Spawn.Y) {
			t.Fatalf("map %d 的 runtime spawn %d,%d 在 Whale 格網不可通行", mapID, b.Spawn.X, b.Spawn.Y)
		}
		if !b.HasTerrainBlock(b.Spawn.X, b.Spawn.Y) {
			t.Fatalf("map %d 的 runtime spawn %d,%d 不在任何 pipi block 内", mapID, b.Spawn.X, b.Spawn.Y)
		}
		// 39 圖都有皮皮 zone → evidence 必須明記 zone/zone_spawn 是皮皮 manifest 原值。
		for _, want := range []string{"zone_source=pipi_manifest_zones", "zone_spawn_source=pipi_manifest_zones"} {
			if !strings.Contains(b.Evidence, want) {
				t.Fatalf("map %d 的 evidence 應明記 %q", mapID, want)
			}
		}
	}
	// map 450（拉斯塔巴德正門）是 A 的 GRID_DIFF_excluded（pipi 256x192 vs Whale 192x192）→ v6 不得綁定
	// （v8（batch5）才以 bounds_policy=pipi_render_covers_map_bounds 綁，見 batch5 測試）。
	for _, id := range []int16{450} {
		for _, b := range table.Bindings {
			if b.InternalMapID == id && b.BindingVersion <= 6 {
				t.Fatalf("map %d 是 GRID_DIFF 排除圖，不得有 v<=6 綁定（得到 %s v%d）", id, b.BindingID, b.BindingVersion)
			}
		}
	}
	// batch3 綁定不得有 spawn_not_passable / spawn_outside_terrain。
	for _, p := range table.Validate(maps) {
		if p.Code == "spawn_not_passable" || p.Code == "spawn_outside_terrain" {
			t.Fatalf("batch3 綁定的 spawn 驗証失敗：%s", p.String())
		}
	}
}

// 出貨的 batch4 8 張（mapping_version 7）：17–64 blocks 的大圖、bounds 與 map_list 逐值一致。
// 480 的走位位元與 Whale 逐格全等（identical）；其餘 7 張 identical_except_check（CHECK 未解讀）。
// map 303（GRID_DIFF）、map 4（602 blocks，另批）、map 304（bounds_mismatch：pipi map 384x256 vs
// map_list 384x320，主 Agent 裁定 hold）都不得有 v7 綁定。
func TestShippedPipiTerrainBindingsCoverBatch4Maps(t *testing.T) {
	yamlDir := filepath.Join("..", "..", "data", "yaml")
	table, err := LoadMapBindings(filepath.Join(yamlDir, "map_bindings.yaml"))
	if err != nil {
		t.Fatalf("LoadMapBindings(出貨檔) error = %v", err)
	}
	maps, err := LoadMapData(filepath.Join(yamlDir, "map_list.yaml"), filepath.Join("..", "..", "map"))
	if err != nil {
		t.Fatalf("LoadMapData(真實地圖) error = %v", err)
	}
	type want struct {
		zone               string
		zoneSpawnX         int32
		zoneSpawnY         int32
		runtimeX           int32
		runtimeY           int32
		tilesets           int
		edges              string
		runtimeIsZoneSpawn bool
		gridW              int
		gridH              int
		blocks             int
		minCoverPct        float64
	}
	cases := map[int16]want{
		309:  {"拉斯塔巴德地下洞穴3樓", 32754, 32839, 32754, 32839, 96, PipiEdgesIdenticalExceptCheck, true, 384, 192, 18, 100},
		480:  {"海賊島後半部", 32763, 32894, 32763, 32894, 267, PipiEdgesIdentical, true, 320, 256, 18, 90},
		69:   {"隱藏之谷", 32675, 32861, 32675, 32861, 211, PipiEdgesIdenticalExceptCheck, true, 320, 320, 25, 100},
		244:  {"污染的祝福之地", 32982, 32808, 32982, 32808, 213, PipiEdgesIdenticalExceptCheck, true, 320, 320, 25, 100},
		70:   {"遺忘之島", 32799, 32863, 32811, 32871, 199, PipiEdgesIdenticalExceptCheck, false, 448, 448, 49, 100},
		1017: {"風龍窟", 32672, 33022, 32672, 33022, 55, PipiEdgesIdenticalExceptCheck, true, 512, 512, 49, 76.5},
		0:    {"說話之島", 32580, 32932, 32580, 32932, 471, PipiEdgesIdenticalExceptCheck, true, 512, 512, 64, 100},
		440:  {"海賊島港口", 32508, 33024, 32508, 33024, 477, PipiEdgesIdenticalExceptCheck, true, 512, 512, 64, 100},
	}
	// A 的 BATCH4?-MAPS.csv 只標 480 identical（B 獨立重比 runs/batch4/pipi-edges-check-9.json 相同）；
	// 其餘 7 張走位位元或高位元有差 → identical_except_check（CHECK 未解讀，walk_mask_source 仍 whale_tiles）。
	identicalOK := map[int16]bool{480: true}
	if len(cases) != 8 {
		t.Fatalf("batch4 應為 8 張（304 hold），cases 有 %d 張", len(cases))
	}
	for mapID, w := range cases {
		b := table.ByInternalMap(mapID)
		if b == nil {
			t.Fatalf("出貨綁定缺少 batch4 map %d", mapID)
		}
		if b.BindingVersion != 7 {
			t.Fatalf("map %d 生效綁定應為 binding_version 7，得到 %d", mapID, b.BindingVersion)
		}
		if b.BindingID != "b-"+strconv.Itoa(int(mapID))+"-pipi-terrain-0007" {
			t.Fatalf("map %d 的 binding_id = %q", mapID, b.BindingID)
		}
		if b.Status != BindingStatusPilotImportCandidate || b.SourceKind != BindingSourcePipiNativeTerrain {
			t.Fatalf("map %d 的 status/source_kind = %s/%s", mapID, b.Status, b.SourceKind)
		}
		if b.PipiMapID != strconv.Itoa(int(mapID)) {
			t.Fatalf("map %d 的 pipi_map_id = %q", mapID, b.PipiMapID)
		}
		if b.SourceImage != nil {
			t.Fatalf("map %d 的皮皮原生地形綁定不得帶 source_image（那是 v2 fallback 的圖）", mapID)
		}
		if b.CameraClamp != BindingCameraMapBounds || b.WalkMaskSource != WalkMaskWhaleTiles {
			t.Fatalf("map %d 的 camera_clamp/walk_mask_source = %q/%q（碰撞權威必須還是 Whale）",
				mapID, b.CameraClamp, b.WalkMaskSource)
		}
		if b.PortalsSource != PortalsSourceWhaleFallback || b.NpcPosSource != NpcPosSourceWhaleSpawnList {
			t.Fatalf("map %d 的 portals_source/npc_pos_source = %q/%q", mapID, b.PortalsSource, b.NpcPosSource)
		}
		// 這 8 圖過去沒有 v1–v6 綁定 → 回退點就是「不改任何東西」的現況。
		if b.RollbackRef != RollbackWhaleNativeTiles {
			t.Fatalf("map %d 的 rollback_ref = %q，應為 %s", mapID, b.RollbackRef, RollbackWhaleNativeTiles)
		}
		terr := b.PipiTerrain
		if terr == nil {
			t.Fatalf("map %d 缺 pipi_terrain", mapID)
		}
		if terr.Projection != PipiTerrainProjectionIsometric || terr.TileSize != 24 ||
			terr.CellW != 48 || terr.CellH != 24 || terr.BlockCells != 64 {
			t.Fatalf("map %d 的投影常數不符：%+v", mapID, terr)
		}
		if terr.AssetBase != "research/pipi-native-terrain-v341/" || terr.Revision != "3.4.341" {
			t.Fatalf("map %d 的 asset_base/revision = %q/%q", mapID, terr.AssetBase, terr.Revision)
		}
		if terr.License != PipiTerrainLicenseResearchOnly {
			t.Fatalf("map %d 的授權標註 = %q", mapID, terr.License)
		}
		if terr.Zone != w.zone {
			t.Fatalf("map %d 的 zone = %q，應為 %q", mapID, terr.Zone, w.zone)
		}
		if terr.ZoneSpawn.X != w.zoneSpawnX || terr.ZoneSpawn.Y != w.zoneSpawnY {
			t.Fatalf("map %d 的 zone_spawn = %d,%d，應為 %d,%d",
				mapID, terr.ZoneSpawn.X, terr.ZoneSpawn.Y, w.zoneSpawnX, w.zoneSpawnY)
		}
		if b.Spawn.X != w.runtimeX || b.Spawn.Y != w.runtimeY {
			t.Fatalf("map %d 的 runtime spawn = %d,%d，應為 %d,%d", mapID, b.Spawn.X, b.Spawn.Y, w.runtimeX, w.runtimeY)
		}
		if w.runtimeIsZoneSpawn && (b.Spawn.X != terr.ZoneSpawn.X || b.Spawn.Y != terr.ZoneSpawn.Y) {
			t.Fatalf("map %d 的 zone_spawn 兩邊都可通行，runtime spawn 應等於 zone_spawn", mapID)
		}
		if !w.runtimeIsZoneSpawn && (b.Spawn.X == terr.ZoneSpawn.X && b.Spawn.Y == terr.ZoneSpawn.Y) {
			t.Fatalf("map %d 的 zone_spawn 不是 dual-passable，runtime spawn 不應等於 zone_spawn", mapID)
		}
		if len(terr.GridCells) != 2 || terr.GridCells[0] != w.gridW || terr.GridCells[1] != w.gridH {
			t.Fatalf("map %d 的 grid_cells = %v，應為 [%d %d]", mapID, terr.GridCells, w.gridW, w.gridH)
		}
		if b.Bounds.X1-b.Bounds.X0+1 != int32(w.gridW) || b.Bounds.Y1-b.Bounds.Y0+1 != int32(w.gridH) {
			t.Fatalf("map %d 的 bounds = %+v，應為 %dx%d", mapID, b.Bounds, w.gridW, w.gridH)
		}
		if len(terr.Blocks) != w.blocks {
			t.Fatalf("map %d 的 block 數 = %d，應為 %d", mapID, len(terr.Blocks), w.blocks)
		}
		if pct := b.TerrainCoveragePercent(); pct < w.minCoverPct {
			t.Fatalf("map %d 的 block 覆蓋率 = %.2f%%，低於預期 %.1f%%", mapID, pct, w.minCoverPct)
		}
		if terr.TilesetCount != w.tilesets {
			t.Fatalf("map %d 的 tileset_count = %d，應為 %d", mapID, terr.TilesetCount, w.tilesets)
		}
		if terr.EdgesCheck != w.edges {
			t.Fatalf("map %d 的 edges_check = %q，應為 %q（BATCH4?-MAPS.csv；有差就不得寫 identical）",
				mapID, terr.EdgesCheck, w.edges)
		}
		if terr.EdgesCheck == PipiEdgesIdentical && !identicalOK[mapID] {
			t.Fatalf("map %d 的走位位元與 Whale 有差（pipi-edges-check-9.json），不得標 identical", mapID)
		}
		if !maps.IsPassablePoint(mapID, b.Spawn.X, b.Spawn.Y) {
			t.Fatalf("map %d 的 runtime spawn %d,%d 在 Whale 格網不可通行", mapID, b.Spawn.X, b.Spawn.Y)
		}
		if !b.HasTerrainBlock(b.Spawn.X, b.Spawn.Y) {
			t.Fatalf("map %d 的 runtime spawn %d,%d 不在任何 pipi block 内", mapID, b.Spawn.X, b.Spawn.Y)
		}
		// 8 圖都有皮皮 zone → evidence 必須明記 zone/zone_spawn 是皮皮 manifest 原值。
		for _, want := range []string{"zone_source=pipi_manifest_zones", "zone_spawn_source=pipi_manifest_zones"} {
			if !strings.Contains(b.Evidence, want) {
				t.Fatalf("map %d 的 evidence 應明記 %q", mapID, want)
			}
		}
	}
	// map 304（沉默洞穴）bounds_mismatch（pipi map 384x256 vs map_list 384x320，主 Agent 裁定 hold）、
	// map 303（GRID_DIFF）、map 304（bounds_mismatch）、map 4（602 blocks，另批）→ 都不得有 v7 綁定。
	// （304/303 由 batch5（v8）解掉：304 修 map_list start_y、303 用 bounds_policy，見 batch5 測試。）
	for _, id := range []int16{303, 304, 4} {
		for _, b := range table.Bindings {
			if b.InternalMapID == id && b.BindingVersion == 7 {
				t.Fatalf("map %d 不得有 v7 綁定（得到 %s）", id, b.BindingID)
			}
		}
	}
	if b := table.ByInternalMap(4); b != nil && b.BindingVersion == 7 {
		t.Fatalf("map 4 不得有 v7 綁定（得到 %s）", b.BindingID)
	}
	// batch4 綁定不得有 spawn_not_passable / spawn_outside_terrain。
	for _, p := range table.Validate(maps) {
		if p.Code == "spawn_not_passable" || p.Code == "spawn_outside_terrain" || p.Code == "bounds_mismatch" {
			t.Fatalf("batch4 綁定的驗証失敗：%s", p.String())
		}
	}
}

// pilotMapTable 建一個 64x64 的測試地圖（剛好一個 pipi block）：全格可通行。
// map 902 bounds 896..959 x 4096..4159 = block (14, 64) 的範圍。
func pilotMapTable(t *testing.T) *MapDataTable {
	t.Helper()
	dir := t.TempDir()
	yamlPath := writeTempFile(t, dir, "map_list.yaml", `maps:
  - map_id: 902
    name: pilotmap
    start_x: 896
    end_x: 959
    start_y: 4096
    end_y: 4159
`)
	row := strings.TrimSuffix(strings.Repeat("3,", 64), ",")
	writeTempFile(t, filepath.Join(dir, "maps"), "902.txt", strings.TrimSuffix(strings.Repeat(row+"\n", 64), "\n"))
	maps, err := LoadMapData(yamlPath, filepath.Join(dir, "maps"))
	if err != nil {
		t.Fatalf("LoadMapData() error = %v", err)
	}
	return maps
}

// 皮皮原生地形綁定的結構約束：缺 pipi_map_id、投影變形、授權不明、带 fallback 圖都不能過。
func TestValidatePipiTerrainBindingRules(t *testing.T) {
	maps := pilotMapTable(t)
	pilot := func(overrides string) string {
		return `mapping_version: 3
bindings:
  - binding_id: b-902-pipi
    binding_version: 3
    status: pilot_import_candidate
    source_kind: pipi_public_native_terrain_v341
    pipi_map_id: 'p902'
    internal_map_id: 902
    grid: {tile_px: 24, pixel_origin_x: 0, pixel_origin_y: 0, origin_world_x: 896, origin_world_y: 4096}
    pipi_terrain:
      asset_base: research/pipi-native-terrain-v341/
      revision: '3.4.341'
      projection: isometric
      tile_size: 24
      cell_w: 48
      cell_h: 24
      block_cells: 64
      grid_cells: [64, 64]
      blocks: [[14, 64]]
      tileset_count: 1
      edges_check: identical
      zone: 測試區
      zone_spawn: {x: 900, y: 4100}
      license: research_only_no_commercial_no_git
    bounds: {x0: 896, x1: 959, y0: 4096, y1: 4159}
    bounds_verified: true
    camera_clamp: map_bounds
    walk_mask_source: whale_tiles
    portals_source: whale_local_fallback
    npc_pos_source: whale_spawn_list
    spawn: {x: 900, y: 4100, heading: 0}
    portals: []
    persistence_impact: none
    rollback_ref: whale_native_tiles
    evidence: test
` + overrides
	}
	load := func(t *testing.T, body string) *MapBindingTable {
		t.Helper()
		table, err := LoadMapBindings(writeTempFile(t, t.TempDir(), "map_bindings.yaml", body))
		if err != nil {
			t.Fatalf("LoadMapBindings() error = %v", err)
		}
		return table
	}

	t.Run("clean pipi terrain binding passes", func(t *testing.T) {
		if problems := load(t, pilot("")).Validate(maps); len(problems) != 0 {
			t.Fatalf("預期無問題，得到 %v", problems)
		}
	})

	t.Run("pilot must declare a pipi map id", func(t *testing.T) {
		body := strings.Replace(pilot(""), "pipi_map_id: 'p902'", "pipi_map_id: ''", 1)
		if problems := load(t, body).Validate(maps); !hasCode(problems, "pilot_without_pipi_id") {
			t.Fatalf("status=pilot_import_candidate 但 pipi_map_id 空應回報 pilot_without_pipi_id：%v", problems)
		}
	})

	t.Run("pipi terrain must not be stretched", func(t *testing.T) {
		body := strings.Replace(pilot(""), "      cell_h: 24", "      cell_h: 36", 1)
		if problems := load(t, body).Validate(maps); !hasCode(problems, "invalid_pipi_cell_size") {
			t.Fatalf("cell 高度與 tile_size 不同比例應回報 invalid_pipi_cell_size：%v", problems)
		}
		body = strings.Replace(pilot(""), "      tile_size: 24", "      tile_size: 16", 1)
		if problems := load(t, body).Validate(maps); !hasCode(problems, "invalid_pipi_tile_size") {
			t.Fatalf("tile_size 與 grid.tile_px 不一致應回報 invalid_pipi_tile_size：%v", problems)
		}
	})

	t.Run("terrain must be declared and match the map grid", func(t *testing.T) {
		body := strings.Replace(pilot(""), "      grid_cells: [64, 64]", "      grid_cells: [128, 64]", 1)
		if problems := load(t, body).Validate(maps); !hasCode(problems, "pipi_grid_cells_mismatch") {
			t.Fatalf("grid_cells 與 bounds 不一致應回報 pipi_grid_cells_mismatch：%v", problems)
		}
		body = strings.Replace(pilot(""), "      blocks: [[14, 64]]", "      blocks: []", 1)
		if problems := load(t, body).Validate(maps); !hasCode(problems, "missing_pipi_blocks") {
			t.Fatalf("沒有 block 應回報 missing_pipi_blocks：%v", problems)
		}
		body = strings.Replace(pilot(""), "      blocks: [[14, 64]]", "      blocks: [[0, 0]]", 1)
		problems := load(t, body).Validate(maps)
		if !hasCode(problems, "terrain_outside_map") || !hasCode(problems, "spawn_outside_terrain") {
			t.Fatalf("block 落在地圖外/沒地形又站 spawn 應回報 terrain_outside_map + spawn_outside_terrain：%v", problems)
		}
		body = strings.Replace(pilot(""), "      blocks: [[14, 64]]", "      blocks: [[14], [14, 64]]", 1)
		if problems := load(t, body).Validate(maps); !hasCode(problems, "invalid_pipi_block") {
			t.Fatalf("block 不是 [bx,by] 應回報 invalid_pipi_block：%v", problems)
		}
	})

	t.Run("license and source declarations must be explicit", func(t *testing.T) {
		body := strings.Replace(pilot(""), "      license: research_only_no_commercial_no_git", "      license: commercial_ok", 1)
		if problems := load(t, body).Validate(maps); !hasCode(problems, "invalid_pipi_license") {
			t.Fatalf("授權標註不明應回報 invalid_pipi_license：%v", problems)
		}
		body = strings.Replace(pilot(""), "    portals_source: whale_local_fallback\n", "", 1)
		if problems := load(t, body).Validate(maps); !hasCode(problems, "pilot_portals_source_required") {
			t.Fatalf("未宣告 portals_source 應回報 pilot_portals_source_required：%v", problems)
		}
		body = strings.Replace(pilot(""), "    npc_pos_source: whale_spawn_list\n", "", 1)
		if problems := load(t, body).Validate(maps); !hasCode(problems, "pilot_npc_source_required") {
			t.Fatalf("未宣告 npc_pos_source 應回報 pilot_npc_source_required：%v", problems)
		}
	})

	t.Run("fallback scene image must not ride along with pipi terrain", func(t *testing.T) {
		body := strings.Replace(pilot(""), "    bounds: {x0: 896, x1: 959, y0: 4096, y1: 4159}",
			"    source_image: {path: assets/x.jpg, natural_width: 48, natural_height: 48}\n    bounds: {x0: 896, x1: 959, y0: 4096, y1: 4159}", 1)
		if problems := load(t, body).Validate(maps); !hasCode(problems, "pilot_with_source_image") {
			t.Fatalf("皮皮原生地形帶 Classic 場景圖應回報 pilot_with_source_image：%v", problems)
		}
	})

	t.Run("missing terrain block is reported", func(t *testing.T) {
		body := strings.Replace(pilot(""), "    pipi_terrain:\n", "", 1)
		body = strings.Replace(body, "      asset_base: research/pipi-native-terrain-v341/\n", "", 1)
		body = strings.Replace(body, "      revision: '3.4.341'\n", "", 1)
		body = strings.Replace(body, "      projection: isometric\n", "", 1)
		body = strings.Replace(body, "      tile_size: 24\n", "", 1)
		body = strings.Replace(body, "      cell_w: 48\n", "", 1)
		body = strings.Replace(body, "      cell_h: 24\n", "", 1)
		body = strings.Replace(body, "      block_cells: 64\n", "", 1)
		body = strings.Replace(body, "      grid_cells: [64, 64]\n", "", 1)
		body = strings.Replace(body, "      blocks: [[14, 64]]\n", "", 1)
		body = strings.Replace(body, "      tileset_count: 1\n", "", 1)
		body = strings.Replace(body, "      edges_check: identical\n", "", 1)
		body = strings.Replace(body, "      zone: 測試區\n", "", 1)
		body = strings.Replace(body, "      zone_spawn: {x: 900, y: 4100}\n", "", 1)
		body = strings.Replace(body, "      license: research_only_no_commercial_no_git\n", "", 1)
		if problems := load(t, body).Validate(maps); !hasCode(problems, "pipi_terrain_missing") {
			t.Fatalf("缺 pipi_terrain 應回報 pipi_terrain_missing：%v", problems)
		}
	})
}

func hasCode(problems []BindingProblem, code string) bool {
	for _, p := range problems {
		if p.Code == code {
			return true
		}
	}
	return false
}

// 出貨的 batch5 6 張（mapping_version 8）：map 304（map_list start_y 修正後 bounds 相等）+
// 25/26/27（pipi render ⊂ Whale，policy=pipi_render_within_map_bounds）+ 303/450（pipi render ⊃ Whale，
// policy=pipi_render_covers_map_bounds）→ 公開圖 86 張，只剩 map 4（素材缺口 atlas 1703）沒有綁定。
//
// 這 6 圖的 bounds 一律是 Whale map_list bounds（伺服器走位/邊界權威），皮皮自己的格網範圍寫在
// pipi_terrain.render_bounds；差集必須全不可走（Validate 逐格證明，見 validatePipiBoundsPolicy）。
func TestShippedPipiTerrainBindingsCoverBatch5Maps(t *testing.T) {
	yamlDir := filepath.Join("..", "..", "data", "yaml")
	table, err := LoadMapBindings(filepath.Join(yamlDir, "map_bindings.yaml"))
	if err != nil {
		t.Fatalf("LoadMapBindings(出貨檔) error = %v", err)
	}
	maps, err := LoadMapData(filepath.Join(yamlDir, "map_list.yaml"), filepath.Join("..", "..", "map"))
	if err != nil {
		t.Fatalf("LoadMapData(真實地圖) error = %v", err)
	}
	type want struct {
		zone          string
		zoneSpawnX    int32
		zoneSpawnY    int32
		runtimeX      int32
		runtimeY      int32
		tilesets      int
		blocks        int
		gridW         int
		gridH         int
		policy        string
		renderX0      int32
		renderX1      int32
		renderY0      int32
		renderY1      int32
		boundX0       int32
		boundX1       int32
		boundY0       int32
		boundY1       int32
		portals       int
		runtimeIsZone bool
		minCoverPct   float64
	}
	cases := map[int16]want{
		// 304：map_list start_y 32704→32768（= map/304.txt 第 0 列）→ bounds == pipi map.json 384x256。
		304: {"沉默洞穴", 32625, 32803, 32625, 32803, 162, 24, 384, 256, PipiBoundsEqual,
			32576, 32959, 32768, 33023, 32576, 32959, 32768, 33023, 3, true, 100},
		// 25/26/27：pipi 128x128 @(32704,32704) ⊂ Whale map_list；差異區（Whale 有、皮皮沒有）走位 0 格。
		25: {"沙漠地監1樓", 32806, 32814, 32806, 32812, 16, 4, 128, 128, PipiBoundsRenderInsideMap,
			32704, 32831, 32704, 32831, 32704, 32895, 32704, 32831, 2, false, 100},
		26: {"沙漠地監2樓", 32803, 32815, 32803, 32815, 14, 4, 128, 128, PipiBoundsRenderInsideMap,
			32704, 32831, 32704, 32831, 32704, 32895, 32640, 32895, 2, true, 100},
		27: {"沙漠地監3樓", 32805, 32811, 32805, 32811, 14, 4, 128, 128, PipiBoundsRenderInsideMap,
			32704, 32831, 32704, 32831, 32640, 32895, 32704, 32895, 2, true, 100},
		// 303/450：pipi render ⊃ Whale map_list；Whale bounds 不擴張，皮皮多出的格走位 0。
		303: {"夢幻之島", 32635, 32817, 32635, 32817, 172, 30, 384, 384, PipiBoundsRenderCoversMap,
			32576, 32959, 32512, 32895, 32576, 32895, 32576, 32895, 0, true, 83},
		450: {"拉斯塔巴德正門", 32735, 32863, 32694, 32863, 180, 10, 256, 192, PipiBoundsRenderCoversMap,
			32576, 32831, 32768, 32959, 32640, 32831, 32768, 32959, 6, false, 83},
	}
	if len(cases) != 6 {
		t.Fatalf("batch5 應為 6 張，cases 有 %d 張", len(cases))
	}
	for mapID, w := range cases {
		b := table.ByInternalMap(mapID)
		if b == nil {
			t.Fatalf("出貨綁定缺少 batch5 map %d", mapID)
		}
		if b.BindingVersion != 8 {
			t.Fatalf("map %d 生效綁定應為 binding_version 8，得到 %d", mapID, b.BindingVersion)
		}
		if b.BindingID != "b-"+strconv.Itoa(int(mapID))+"-pipi-terrain-0008" {
			t.Fatalf("map %d 的 binding_id = %q", mapID, b.BindingID)
		}
		if b.Status != BindingStatusPilotImportCandidate || b.SourceKind != BindingSourcePipiNativeTerrain {
			t.Fatalf("map %d 的 status/source_kind = %s/%s", mapID, b.Status, b.SourceKind)
		}
		if b.PipiMapID != strconv.Itoa(int(mapID)) {
			t.Fatalf("map %d 的 pipi_map_id = %q", mapID, b.PipiMapID)
		}
		if b.SourceImage != nil {
			t.Fatalf("map %d 的皮皮原生地形綁定不得帶 source_image", mapID)
		}
		if b.CameraClamp != BindingCameraMapBounds || b.WalkMaskSource != WalkMaskWhaleTiles {
			t.Fatalf("map %d 的 camera_clamp/walk_mask_source = %q/%q（碰撞權威必須還是 Whale）",
				mapID, b.CameraClamp, b.WalkMaskSource)
		}
		if b.PortalsSource != PortalsSourceWhaleFallback || b.NpcPosSource != NpcPosSourceWhaleSpawnList {
			t.Fatalf("map %d 的 portals_source/npc_pos_source = %q/%q", mapID, b.PortalsSource, b.NpcPosSource)
		}
		if b.RollbackRef != RollbackWhaleNativeTiles {
			t.Fatalf("map %d 的 rollback_ref = %q，應為 %s", mapID, b.RollbackRef, RollbackWhaleNativeTiles)
		}
		terr := b.PipiTerrain
		if terr == nil {
			t.Fatalf("map %d 缺 pipi_terrain", mapID)
		}
		// bounds 一律是 Whale map_list bounds（不擴張）；render_bounds 才是皮皮自己的格網。
		if b.Bounds.X0 != w.boundX0 || b.Bounds.X1 != w.boundX1 || b.Bounds.Y0 != w.boundY0 || b.Bounds.Y1 != w.boundY1 {
			t.Fatalf("map %d 的 bounds = %+v，應為 %d..%d/%d..%d", mapID, b.Bounds, w.boundX0, w.boundX1, w.boundY0, w.boundY1)
		}
		info := maps.GetInfo(mapID)
		if info == nil {
			t.Fatalf("map %d 不在 map_list.yaml", mapID)
		}
		if info.StartX != w.boundX0 || info.EndX != w.boundX1 || info.StartY != w.boundY0 || info.EndY != w.boundY1 {
			t.Fatalf("map %d 的 map_list bounds = %d..%d/%d..%d，與綁定不一致", mapID,
				info.StartX, info.EndX, info.StartY, info.EndY)
		}
		if b.BoundsPolicy() != w.policy || terr.BoundsPolicy != w.policy {
			t.Fatalf("map %d 的 bounds_policy = %q/%q，應為 %q", mapID, b.BoundsPolicy(), terr.BoundsPolicy, w.policy)
		}
		r := b.RenderBounds()
		if r.X0 != w.renderX0 || r.X1 != w.renderX1 || r.Y0 != w.renderY0 || r.Y1 != w.renderY1 {
			t.Fatalf("map %d 的 render bounds = %+v，應為 %d..%d/%d..%d", mapID, r, w.renderX0, w.renderX1, w.renderY0, w.renderY1)
		}
		if w.policy == PipiBoundsEqual && terr.RenderBounds != nil {
			t.Fatalf("map %d policy=equal_to_map_bounds 時不該另外宣告 render_bounds", mapID)
		}
		if w.policy != PipiBoundsEqual && terr.RenderBounds == nil {
			t.Fatalf("map %d policy=%s 必須宣告 render_bounds", mapID, w.policy)
		}
		if len(terr.GridCells) != 2 || terr.GridCells[0] != w.gridW || terr.GridCells[1] != w.gridH {
			t.Fatalf("map %d 的 grid_cells = %v，應為 [%d %d]", mapID, terr.GridCells, w.gridW, w.gridH)
		}
		if int(r.X1-r.X0)+1 != w.gridW || int(r.Y1-r.Y0)+1 != w.gridH {
			t.Fatalf("map %d 的 render bounds 尺寸與 grid_cells %dx%d 不一致", mapID, w.gridW, w.gridH)
		}
		if len(terr.Blocks) != w.blocks {
			t.Fatalf("map %d 的 block 數 = %d，應為 %d", mapID, len(terr.Blocks), w.blocks)
		}
		if terr.TilesetCount != w.tilesets {
			t.Fatalf("map %d 的 tileset_count = %d，應為 %d", mapID, terr.TilesetCount, w.tilesets)
		}
		if terr.Projection != PipiTerrainProjectionIsometric || terr.TileSize != 24 ||
			terr.CellW != 48 || terr.CellH != 24 || terr.BlockCells != 64 {
			t.Fatalf("map %d 的投影常數不符：%+v", mapID, terr)
		}
		if terr.AssetBase != "research/pipi-native-terrain-v341/" || terr.Revision != "3.4.341" ||
			terr.License != PipiTerrainLicenseResearchOnly {
			t.Fatalf("map %d 的 asset_base/revision/license = %q/%q/%q",
				mapID, terr.AssetBase, terr.Revision, terr.License)
		}
		if terr.EdgesCheck != PipiEdgesIdenticalExceptCheck {
			t.Fatalf("map %d 的 edges_check = %q（6 圖走位/高位元皆有差，只能記 CHECK）", mapID, terr.EdgesCheck)
		}
		if terr.Zone != w.zone {
			t.Fatalf("map %d 的 zone = %q，應為 %q", mapID, terr.Zone, w.zone)
		}
		if terr.ZoneSpawn.X != w.zoneSpawnX || terr.ZoneSpawn.Y != w.zoneSpawnY {
			t.Fatalf("map %d 的 zone_spawn = %d,%d，應為 %d,%d",
				mapID, terr.ZoneSpawn.X, terr.ZoneSpawn.Y, w.zoneSpawnX, w.zoneSpawnY)
		}
		if !r.Contains(terr.ZoneSpawn.X, terr.ZoneSpawn.Y) {
			t.Fatalf("map %d 的 zone_spawn 不在皮皮 render bounds 內", mapID)
		}
		if b.Spawn.X != w.runtimeX || b.Spawn.Y != w.runtimeY {
			t.Fatalf("map %d 的 runtime spawn = %d,%d，應為 %d,%d", mapID, b.Spawn.X, b.Spawn.Y, w.runtimeX, w.runtimeY)
		}
		if w.runtimeIsZone != (b.Spawn.X == terr.ZoneSpawn.X && b.Spawn.Y == terr.ZoneSpawn.Y) {
			t.Fatalf("map %d 的 runtime spawn 與 zone_spawn 的 fallback 判定不符", mapID)
		}
		if len(b.Portals) != w.portals {
			t.Fatalf("map %d 的 portal 數 = %d，應為 %d", mapID, len(b.Portals), w.portals)
		}
		if pct := b.TerrainCoveragePercent(); pct < w.minCoverPct {
			t.Fatalf("map %d 的 block 覆蓋率（相對於皮皮 render bounds）= %.2f%%，低於預期 %.1f%%", mapID, pct, w.minCoverPct)
		}
		if pct := b.TerrainCoveragePercent(); pct > 100.01 {
			t.Fatalf("map %d 的 block 覆蓋率 = %.2f%%（分母必須是皮皮 render bounds，不得 >100%%）", mapID, pct)
		}
		if !maps.IsPassablePoint(mapID, b.Spawn.X, b.Spawn.Y) {
			t.Fatalf("map %d 的 runtime spawn %d,%d 在 Whale 格網不可通行", mapID, b.Spawn.X, b.Spawn.Y)
		}
		if !b.HasTerrainBlock(b.Spawn.X, b.Spawn.Y) {
			t.Fatalf("map %d 的 runtime spawn %d,%d 不在任何 pipi block 內", mapID, b.Spawn.X, b.Spawn.Y)
		}
		for _, want := range []string{"zone_source=pipi_manifest_zones", "zone_spawn_source=pipi_manifest_zones"} {
			if !strings.Contains(b.Evidence, want) {
				t.Fatalf("map %d 的 evidence 應明記 %q", mapID, want)
			}
		}
	}
	// 出貨面：87 張 pilot_import_candidate（3 v3 + 17 v4 + 13 v5 + 39 v6 + 8 v7 + 6 v8 + map 4 v9）。
	covered := map[int16]int{}
	for _, b := range table.Bindings {
		if b.Status == BindingStatusPilotImportCandidate && b.SourceKind == BindingSourcePipiNativeTerrain {
			covered[b.InternalMapID] = b.BindingVersion
		}
	}
	if len(covered) != 87 {
		t.Fatalf("pilot_import_candidate 圖數 = %d，應為 87", len(covered))
	}
	byVersion := map[int]int{}
	for _, b := range table.Bindings {
		if b.Status == BindingStatusPilotImportCandidate {
			byVersion[b.BindingVersion]++
		}
	}
	if byVersion[3] != 3 || byVersion[4] != 17 || byVersion[5] != 13 || byVersion[6] != 39 ||
		byVersion[7] != 8 || byVersion[8] != 6 || byVersion[9] != 1 {
		t.Fatalf("各版本 pilot_import_candidate 筆數不符（應 3/17/13/39/8/6/1）：%v", byVersion)
	}
	if b := table.ByInternalMap(4); b == nil || b.BindingVersion != 9 {
		t.Fatalf("map 4 應由 v9 綁定生效（得到 %+v）", b)
	}
	for _, b := range table.Bindings {
		if b.InternalMapID == 4 && b.BindingVersion == 8 {
			t.Fatalf("map 4 不得有 v8 綁定（得到 %s）", b.BindingID)
		}
	}
	// 6 張都不得讓 Validate 出問題（bounds 政策 + 差異區走位證明）。
	for _, p := range table.Validate(maps) {
		if p.Code == "bounds_policy_difference_passable" || p.Code == "bounds_policy_mismatch" ||
			p.Code == "spawn_not_passable" || p.Code == "spawn_outside_terrain" ||
			p.Code == "spawn_outside_pipi_render" || p.Code == "portal_src_outside_pipi_render" {
			t.Fatalf("batch5 綁定的政策/走位驗証失敗：%s", p.String())
		}
	}
}

// map 304（沉默洞穴）的 map_list bounds 修正：start_y 32704 → 32768，對齊 map/304.txt 的 256 列。
//
// 修正前：map_list 384x320 但 tile 檔只有 256 列 → LoadMapData 把列 0 錨在 y=32704，底部 64 列全 0，
// 與皮皮世界座標（384x256 @ y32768..33023）錯位 64 格（A 的比對：41.8% 走位不同）。
// 修正後：map_list == tile 檔 == 皮皮 map.json（384x256），且本圖所有實體都還在 bounds 內。
func TestMap304BoundsMatchTileFileAndEntities(t *testing.T) {
	yamlDir := filepath.Join("..", "..", "data", "yaml")
	maps, err := LoadMapData(filepath.Join(yamlDir, "map_list.yaml"), filepath.Join("..", "..", "map"))
	if err != nil {
		t.Fatalf("LoadMapData(真實地圖) error = %v", err)
	}
	info := maps.GetInfo(304)
	if info == nil {
		t.Fatalf("map 304 不在 map_list.yaml")
	}
	if info.StartX != 32576 || info.EndX != 32959 || info.StartY != 32768 || info.EndY != 33023 {
		t.Fatalf("map 304 bounds = %d..%d/%d..%d，應為 32576..32959/32768..33023（384x256）",
			info.StartX, info.EndX, info.StartY, info.EndY)
	}
	raw, err := os.ReadFile(filepath.Join("..", "..", "map", "304.txt"))
	if err != nil {
		t.Fatalf("讀 map/304.txt 失敗：%v", err)
	}
	rows := 0
	cols := 0
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		rows++
		if n := len(strings.Split(line, ",")); cols == 0 {
			cols = n
		} else if cols != n {
			t.Fatalf("map/304.txt 第 %d 列有 %d 欄（前幾列是 %d 欄）— 列寬不一致", rows, n, cols)
		}
	}
	if rows != 256 || cols != 384 {
		t.Fatalf("map/304.txt = %dx%d，應為 384x256（== map_list bounds）", cols, rows)
	}
	// 遊戲讀檔對位：第 0 列 = start_y（32768）。修正前 32704 會讓走位整體上移 64 格。
	if maps.IsInMap(304, 32576, 32767) {
		t.Fatalf("map 304 的 (32576,32767) 應在 bounds 外（start_y=32768）")
	}
	if !maps.IsInMap(304, 32576, 32768) || !maps.IsInMap(304, 32959, 33023) {
		t.Fatalf("map 304 的 bounds 角落 (32576,32768)/(32959,33023) 應在界內")
	}
	// 實體稽核：本圖所有 spawn / portal / teleport 的 y 都必須 >= 32768（沒有 32704..32767 的實體被切掉）。
	spawns, err := LoadSpawnList(filepath.Join(yamlDir, "spawn_list.yaml"))
	if err != nil {
		t.Fatalf("LoadSpawnList error = %v", err)
	}
	spawnCount, minY := 0, int32(1<<30)
	for _, s := range spawns {
		if s.MapID != 304 {
			continue
		}
		spawnCount++
		for _, y := range []int32{s.Y, s.LocY1, s.LocY2} {
			if y == 0 {
				continue // 0 = 未使用（point spawn 沒有 area 範圍）
			}
			if y < 32768 || y > 33023 {
				t.Fatalf("spawn_list 的 map 304 實體 y=%d 落在修正後 bounds 外（npc_id=%d x=%d）", y, s.NpcID, s.X)
			}
			if y < minY {
				minY = y
			}
		}
		if s.X != 0 && (s.X < 32576 || s.X > 32959) {
			t.Fatalf("spawn_list 的 map 304 實體 x=%d 落在 bounds 外（npc_id=%d）", s.X, s.NpcID)
		}
	}
	if spawnCount == 0 {
		t.Fatalf("spawn_list.yaml 找不到 map 304 的實體（稽核資料缺失）")
	}
	if minY < 32768 {
		t.Fatalf("spawn_list 的 map 304 最小 y = %d，應 >= 32768", minY)
	}
	portals, err := LoadPortalTable(filepath.Join(yamlDir, "portal_list.yaml"))
	if err != nil {
		t.Fatalf("LoadPortalTable error = %v", err)
	}
	portalCount := 0
	for _, p := range portals.portals {
		if p.SrcMapID == 304 {
			portalCount++
			if p.SrcY < 32768 || p.SrcY > 33023 || p.SrcX < 32576 || p.SrcX > 32959 {
				t.Fatalf("portal_list 的 map 304 出口 src %d,%d 落在 bounds 外（dst map %d）", p.SrcX, p.SrcY, p.DstMapID)
			}
		}
		if p.DstMapID == 304 {
			if p.DstY < 32768 || p.DstY > 33023 || p.DstX < 32576 || p.DstX > 32959 {
				t.Fatalf("portal_list 的 map 304 落點 dst %d,%d 落在 bounds 外（src map %d）", p.DstX, p.DstY, p.SrcMapID)
			}
		}
	}
	if portalCount == 0 {
		t.Fatalf("portal_list.yaml 找不到 map 304 的出口（稽核資料缺失）")
	}
	teleports, err := LoadTeleportTable(filepath.Join(yamlDir, "teleport_list.yaml"))
	if err != nil {
		t.Fatalf("LoadTeleportTable error = %v", err)
	}
	teleCount := 0
	for _, d := range teleports.dests {
		if d.MapID != 304 {
			continue
		}
		teleCount++
		if d.Y < 32768 || d.Y > 33023 || d.X < 32576 || d.X > 32959 {
			t.Fatalf("teleport_list 的 map 304 傳送點 %d,%d 落在 bounds 外（action=%s）", d.X, d.Y, d.Action)
		}
	}
	if teleCount == 0 {
		t.Fatalf("teleport_list.yaml 找不到 map 304 的傳送點（稽核資料缺失）")
	}
	// 綁定層：map_list 修正後 304 的 v8 綁定 bounds 與 map_list 逐值相同（bounds_mismatch 消失）。
	table, err := LoadMapBindings(filepath.Join(yamlDir, "map_bindings.yaml"))
	if err != nil {
		t.Fatalf("LoadMapBindings(出貨檔) error = %v", err)
	}
	b := table.ByInternalMap(304)
	if b == nil || b.BindingVersion != 8 {
		t.Fatalf("map 304 應有 v8 綁定，得到 %+v", b)
	}
	if b.Bounds != (BindingBounds{X0: 32576, X1: 32959, Y0: 32768, Y1: 33023}) {
		t.Fatalf("map 304 的綁定 bounds = %+v，應為 32576..32959/32768..33023", b.Bounds)
	}
	for _, p := range table.Validate(maps) {
		if p.BindingID == b.BindingID {
			t.Fatalf("map 304 的 v8 綁定驗證有問題：%s", p.String())
		}
	}
}

// boundsPolicyMapTable 建一張 128x128 的地圖（map 903，896..1023 x 4096..4223）：passAll=false 時只有
// 左上 64x64（896..959 x 4096..4159）可通行、其餘全 0；passAll=true 時整張全可通行 →
// 給 bounds_policy 的正/負測用（差集必須全不可走才算通過）。
func boundsPolicyMapTable(t *testing.T, passAll bool) *MapDataTable {
	t.Helper()
	mapID := 903
	if passAll {
		mapID = 904
	}
	dir := t.TempDir()
	yamlPath := writeTempFile(t, dir, "map_list.yaml", `maps:
  - map_id: `+strconv.Itoa(mapID)+`
    name: policymap
    start_x: 896
    end_x: 1023
    start_y: 4096
    end_y: 4223
`)
	pass := strings.TrimSuffix(strings.Repeat("3,", 64), ",")
	zero := strings.TrimSuffix(strings.Repeat("0,", 64), ",")
	var rows []string
	for y := 0; y < 128; y++ {
		switch {
		case passAll:
			rows = append(rows, pass+","+pass)
		case y < 64:
			rows = append(rows, pass+","+zero)
		default:
			rows = append(rows, zero+","+zero)
		}
	}
	writeTempFile(t, filepath.Join(dir, "maps"), strconv.Itoa(mapID)+".txt", strings.Join(rows, "\n"))
	maps, err := LoadMapData(yamlPath, filepath.Join(dir, "maps"))
	if err != nil {
		t.Fatalf("LoadMapData() error = %v", err)
	}
	return maps
}

// bounds_policy 是「必須由 Whale 資料證明」的政策，不是放行旗標：
//   - 沒宣告政策（空 = equal）但 bounds 與皮皮格網不同 → bounds_policy_mismatch；
//   - 宣告 inside/covers 但沒 render_bounds → missing_render_bounds；
//   - 政策方向與幾何不符（inside 卻沒被 bounds 包住、covers 卻沒覆蓋）→ bounds_policy_mismatch；
//   - 差異區有可通行格 → bounds_policy_difference_passable（fail-closed）；
//   - spawn / zone_spawn / portal src 落在皮皮 render bounds 外 → 對應問題；
//   - 政策 + 幾何 + 差異區全不可走 → 0 問題（25/26/27 與 303/450 用的就是這條）。
func TestValidatePipiBoundsPolicyRules(t *testing.T) {
	maps := boundsPolicyMapTable(t, false)
	tmpl := func(mapID int, terrainOverrides string, bodyOverrides string) string {
		id := strconv.Itoa(mapID)
		return `mapping_version: 8
bindings:
  - binding_id: b-` + id + `-policy
    binding_version: 8
    status: pilot_import_candidate
    source_kind: pipi_public_native_terrain_v341
    pipi_map_id: '` + id + `'
    internal_map_id: ` + id + `
    grid: {tile_px: 24, pixel_origin_x: 0, pixel_origin_y: 0, origin_world_x: 896, origin_world_y: 4096}
    pipi_terrain:
      asset_base: research/pipi-native-terrain-v341/
      revision: '3.4.341'
      projection: isometric
      tile_size: 24
      cell_w: 48
      cell_h: 24
      block_cells: 64
      grid_cells: [64, 64]
      blocks: [[14, 64]]
      tileset_count: 1
      edges_check: identical_except_check
      zone: 測試區
      zone_spawn: {x: 900, y: 4100}
      license: research_only_no_commercial_no_git
` + terrainOverrides + `    bounds: {x0: 896, x1: 1023, y0: 4096, y1: 4223}
    bounds_verified: true
    camera_clamp: map_bounds
    walk_mask_source: whale_tiles
    portals_source: whale_local_fallback
    npc_pos_source: whale_spawn_list
    spawn: {x: 900, y: 4100, heading: 0}
    portals: []
    persistence_impact: none
    rollback_ref: whale_native_tiles
    evidence: test
` + bodyOverrides
	}
	load := func(t *testing.T, body string) *MapBindingTable {
		t.Helper()
		table, err := LoadMapBindings(writeTempFile(t, t.TempDir(), "map_bindings.yaml", body))
		if err != nil {
			t.Fatalf("LoadMapBindings() error = %v", err)
		}
		return table
	}
	const insidePolicy = "      bounds_policy: pipi_render_within_map_bounds\n      render_bounds: {x0: 896, x1: 959, y0: 4096, y1: 4159}\n"
	const coversPolicy = "      bounds_policy: pipi_render_covers_map_bounds\n      render_bounds: {x0: 896, x1: 1023, y0: 4096, y1: 4223}\n"
	const wideBounds = "    bounds: {x0: 896, x1: 1023, y0: 4096, y1: 4223}\n"
	const narrowBounds = "    bounds: {x0: 896, x1: 959, y0: 4096, y1: 4159}\n"

	t.Run("inside policy with impassable difference passes", func(t *testing.T) {
		if problems := load(t, tmpl(903, insidePolicy, "")).Validate(maps); len(problems) != 0 {
			t.Fatalf("預期無問題（差異區全不可走），得到 %v", problems)
		}
	})

	t.Run("undeclared policy with differing grid is rejected", func(t *testing.T) {
		// 只宣告 render_bounds 但不宣告政策 → 政策視為 equal，必須被擋（fail-closed）。
		body := tmpl(903, "      render_bounds: {x0: 896, x1: 959, y0: 4096, y1: 4159}\n", "")
		if problems := load(t, body).Validate(maps); !hasCode(problems, "bounds_policy_mismatch") {
			t.Fatalf("未宣告政策但 render_bounds != bounds 應回報 bounds_policy_mismatch：%v", problems)
		}
	})

	t.Run("non-equal policy requires render_bounds", func(t *testing.T) {
		body := tmpl(903, "      bounds_policy: pipi_render_within_map_bounds\n", "")
		if problems := load(t, body).Validate(maps); !hasCode(problems, "missing_render_bounds") {
			t.Fatalf("policy 非 equal 但沒有 render_bounds 應回報 missing_render_bounds：%v", problems)
		}
	})

	t.Run("unknown policy is rejected", func(t *testing.T) {
		body := tmpl(903, "      bounds_policy: stretch_to_fit\n      render_bounds: {x0: 896, x1: 959, y0: 4096, y1: 4159}\n", "")
		if problems := load(t, body).Validate(maps); !hasCode(problems, "unknown_bounds_policy") {
			t.Fatalf("未知政策應回報 unknown_bounds_policy：%v", problems)
		}
	})

	t.Run("policy direction must match the geometry", func(t *testing.T) {
		// inside 但 render 沒有被 bounds 包住（bounds 只有 64x64、render 是 128x128）。
		body := tmpl(903, coversPolicy, "")
		body = strings.Replace(body, wideBounds, narrowBounds, 1)
		body = strings.Replace(body, "      grid_cells: [64, 64]", "      grid_cells: [128, 128]", 1)
		body = strings.Replace(body, "pipi_render_covers_map_bounds", "pipi_render_within_map_bounds", 1)
		if problems := load(t, body).Validate(maps); !hasCode(problems, "bounds_policy_mismatch") {
			t.Fatalf("render 不在 bounds 內時 inside 政策應回報 bounds_policy_mismatch：%v", problems)
		}
		// covers 但 render 沒覆蓋 bounds（render 只有 64x64、bounds 是 128x128）。
		body2 := strings.Replace(tmpl(903, insidePolicy, ""), "pipi_render_within_map_bounds", "pipi_render_covers_map_bounds", 1)
		if problems := load(t, body2).Validate(maps); !hasCode(problems, "bounds_policy_mismatch") {
			t.Fatalf("render 沒覆蓋 bounds 時 covers 政策應回報 bounds_policy_mismatch：%v", problems)
		}
	})

	t.Run("difference region must be impassable in Whale tiles", func(t *testing.T) {
		// map 904：整張 128x128 全可通行 → inside 政策的差異區（外圈）是可走的，必須被擋。
		full := boundsPolicyMapTable(t, true)
		problems := load(t, tmpl(904, insidePolicy, "")).Validate(full)
		if !hasCode(problems, "bounds_policy_difference_passable") {
			t.Fatalf("差異區有可通行格應回報 bounds_policy_difference_passable：%v", problems)
		}
	})

	t.Run("spawn, zone_spawn and portal src must stay in the pipi render bounds", func(t *testing.T) {
		// render bounds 只含 896..959/4096..4159；spawn/zone_spawn 移到 1000,4200（皮皮沒畫、Whale 也不可走）。
		body := tmpl(903, insidePolicy, "")
		body = strings.Replace(body, "spawn: {x: 900, y: 4100, heading: 0}", "spawn: {x: 1000, y: 4200, heading: 0}", 1)
		body = strings.Replace(body, "      zone_spawn: {x: 900, y: 4100}", "      zone_spawn: {x: 1000, y: 4200}", 1)
		problems := load(t, body).Validate(maps)
		if !hasCode(problems, "spawn_outside_pipi_render") || !hasCode(problems, "pipi_zone_spawn_out_of_bounds") {
			t.Fatalf("spawn/zone_spawn 在皮皮 render bounds 外應回報 spawn_outside_pipi_render + pipi_zone_spawn_out_of_bounds：%v", problems)
		}
		body2 := tmpl(903, insidePolicy, "")
		body2 = strings.Replace(body2, "    portals: []\n",
			"    portals:\n      - kind: cross_map\n        src_x: 1000\n        src_y: 4200\n        dst_map_id: 903\n        dst_x: 900\n        dst_y: 4100\n        note: out\n", 1)
		if problems := load(t, body2).Validate(maps); !hasCode(problems, "portal_src_outside_pipi_render") {
			t.Fatalf("portal src 在皮皮 render bounds 外應回報 portal_src_outside_pipi_render：%v", problems)
		}
	})

	t.Run("covers policy with impassable pipi-only area passes", func(t *testing.T) {
		// map 902（64x64 全可通行）當 Whale 權威：bounds 就是這 64x64，皮皮 render 是 128x128
		// （多出的那一圈在 Whale 格網外 → 走位 0）→ covers 政策必須通過。
		narrow := pilotMapTable(t)
		body := tmpl(902, coversPolicy, "")
		body = strings.Replace(body, wideBounds, narrowBounds, 1)
		body = strings.Replace(body, "      grid_cells: [64, 64]", "      grid_cells: [128, 128]", 1)
		if problems := load(t, body).Validate(narrow); len(problems) != 0 {
			t.Fatalf("covers 政策 + 差異區全不可走應無問題，得到 %v", problems)
		}
	})
}

// 出貨的 batch6 map 4（Mainland Aden / Whale [新版] 亞丁大陸，602 blocks）：mapping_version 9。
//
// 本機研究素材：87 圖 / 1,621 blocks / 2,865 webp（1,918 + 947 唯一新檔；927 重用；5 重疊）。
// Atlas 1703 來源端為空檔（A batch4f：HTTP 200 / 0 bytes），只明確宣告在 missing_tilesets，
// 不偽造、不當成已載入；missing_atlas_uses=256（objects 256 codes 435968–436223；floor/decor 0）。
func TestShippedPipiTerrainBindingsCoverBatch6Map4(t *testing.T) {
	yamlDir := filepath.Join("..", "..", "data", "yaml")
	table, err := LoadMapBindings(filepath.Join(yamlDir, "map_bindings.yaml"))
	if err != nil {
		t.Fatalf("LoadMapBindings(出貨檔) error = %v", err)
	}
	maps, err := LoadMapData(filepath.Join(yamlDir, "map_list.yaml"), filepath.Join("..", "..", "map"))
	if err != nil {
		t.Fatalf("LoadMapData(真實地圖) error = %v", err)
	}
	b := table.ByInternalMap(4)
	if b == nil {
		t.Fatalf("出貨綁定缺少 map 4（Mainland Aden）")
	}
	if b.BindingVersion != 9 || b.BindingID != "b-4-pipi-terrain-0009" {
		t.Fatalf("map 4 綁定 = %s v%d，應為 b-4-pipi-terrain-0009 v9", b.BindingID, b.BindingVersion)
	}
	if b.Status != BindingStatusPilotImportCandidate || b.SourceKind != BindingSourcePipiNativeTerrain {
		t.Fatalf("map 4 status/source_kind = %s/%s", b.Status, b.SourceKind)
	}
	if b.PipiMapID != "4" || b.SourceImage != nil {
		t.Fatalf("map 4 pipi_map_id/source_image = %q/%v", b.PipiMapID, b.SourceImage)
	}
	if b.CameraClamp != BindingCameraMapBounds || b.WalkMaskSource != WalkMaskWhaleTiles ||
		b.PortalsSource != PortalsSourceWhaleFallback || b.NpcPosSource != NpcPosSourceWhaleSpawnList {
		t.Fatalf("map 4 權威欄位不符：camera=%q walk=%q portals=%q npc=%q",
			b.CameraClamp, b.WalkMaskSource, b.PortalsSource, b.NpcPosSource)
	}
	if b.RollbackRef != RollbackWhaleNativeTiles {
		t.Fatalf("map 4 rollback_ref = %q，應為 %s", b.RollbackRef, RollbackWhaleNativeTiles)
	}
	// bounds 1856x1536，等於 Whale map_list bounds（equal_to_map_bounds）。
	if b.Bounds != (BindingBounds{X0: 32448, X1: 34303, Y0: 32064, Y1: 33599}) {
		t.Fatalf("map 4 bounds = %+v", b.Bounds)
	}
	info := maps.GetInfo(4)
	if info == nil || info.StartX != 32448 || info.EndX != 34303 || info.StartY != 32064 || info.EndY != 33599 {
		t.Fatalf("map 4 map_list bounds 不符：%+v", info)
	}
	if b.Bounds.X1-b.Bounds.X0+1 != 1856 || b.Bounds.Y1-b.Bounds.Y0+1 != 1536 {
		t.Fatalf("map 4 bounds 尺寸應為 1856x1536")
	}
	terr := b.PipiTerrain
	if terr == nil {
		t.Fatalf("map 4 缺 pipi_terrain")
	}
	if b.BoundsPolicy() != PipiBoundsEqual || terr.BoundsPolicy != PipiBoundsEqual || terr.RenderBounds != nil {
		t.Fatalf("map 4 bounds_policy = %q/%q render=%v，應為 equal_to_map_bounds 且不另宣告 render_bounds",
			b.BoundsPolicy(), terr.BoundsPolicy, terr.RenderBounds)
	}
	if len(terr.GridCells) != 2 || terr.GridCells[0] != 1856 || terr.GridCells[1] != 1536 {
		t.Fatalf("map 4 grid_cells = %v，應為 [1856 1536]", terr.GridCells)
	}
	if len(terr.Blocks) != 602 {
		t.Fatalf("map 4 blocks = %d，應為 602", len(terr.Blocks))
	}
	if terr.TilesetCount != 1880 {
		t.Fatalf("map 4 tileset_count = %d，應為 1880（927 既有 + 952 取得 + 1 缺）", terr.TilesetCount)
	}
	if terr.Projection != PipiTerrainProjectionIsometric || terr.TileSize != 24 ||
		terr.CellW != 48 || terr.CellH != 24 || terr.BlockCells != 64 {
		t.Fatalf("map 4 投影常數不符：%+v", terr)
	}
	if terr.AssetBase != "research/pipi-native-terrain-v341/" || terr.Revision != "3.4.341" ||
		terr.License != PipiTerrainLicenseResearchOnly {
		t.Fatalf("map 4 asset_base/revision/license = %q/%q/%q", terr.AssetBase, terr.Revision, terr.License)
	}
	// 缺 atlas 1703：明確宣告 + partial_missing_atlas + uses 256。
	if len(terr.MissingTilesets) != 1 || terr.MissingTilesets[0] != 1703 {
		t.Fatalf("map 4 missing_tilesets = %v，應為 [1703]", terr.MissingTilesets)
	}
	if terr.AtlasIntegrity != PipiAtlasIntegrityPartialMissing || terr.MissingAtlasUses != 256 {
		t.Fatalf("map 4 atlas_integrity/missing_atlas_uses = %q/%d，應為 partial_missing_atlas/256",
			terr.AtlasIntegrity, terr.MissingAtlasUses)
	}
	if terr.EdgesCheck != PipiEdgesIdenticalExceptCheck {
		t.Fatalf("map 4 edges_check = %q，應為 identical_except_check", terr.EdgesCheck)
	}
	if terr.Zone != "銀騎士村" || terr.ZoneSpawn.X != 33083 || terr.ZoneSpawn.Y != 33387 {
		t.Fatalf("map 4 zone/zone_spawn = %q %d,%d", terr.Zone, terr.ZoneSpawn.X, terr.ZoneSpawn.Y)
	}
	if b.Spawn.X != 33083 || b.Spawn.Y != 33387 {
		t.Fatalf("map 4 runtime spawn = %d,%d，應為 33083,33387（zone_spawn 雙邊可通行）", b.Spawn.X, b.Spawn.Y)
	}
	if !maps.IsPassablePoint(4, b.Spawn.X, b.Spawn.Y) || !b.HasTerrainBlock(b.Spawn.X, b.Spawn.Y) {
		t.Fatalf("map 4 spawn 33083,33387 必須在 Whale 可通行且在 pipi block 內")
	}
	if len(b.Portals) != 66 {
		t.Fatalf("map 4 綁定 portal 數 = %d，應為 66（67 筆 Whale portal_list，1 筆 dst 超出 map 83 bounds → CHECK 未列）", len(b.Portals))
	}
	for _, want := range []string{"missing_tilesets=[1703]", "missing_atlas_uses=256", "127,222", "4.46%",
		"zone_source=pipi_manifest_zones", "zone_spawn_source=pipi_manifest_zones", "portal CHECK: 1 筆"} {
		if !strings.Contains(b.Evidence, want) {
			t.Fatalf("map 4 evidence 應明記 %q", want)
		}
	}
	// 87 張公開圖（pilot_import_candidate）+ 1,621 blocks。
	pilots := 0
	blocks := 0
	for _, x := range table.Bindings {
		if x.Status == BindingStatusPilotImportCandidate && x.SourceKind == BindingSourcePipiNativeTerrain &&
			x.BindingVersion == table.ByInternalMap(x.InternalMapID).BindingVersion {
			pilots++
			blocks += len(x.PipiTerrain.Blocks)
		}
	}
	if pilots != 87 {
		t.Fatalf("生效 pilot_import_candidate 圖數 = %d，應為 87", pilots)
	}
	if blocks != 1621 {
		t.Fatalf("87 圖 blocks 合計 = %d，應為 1,621", blocks)
	}
	for _, p := range table.Validate(maps) {
		switch p.Code {
		case "spawn_not_passable", "bounds_mismatch", "spawn_outside_terrain",
			"spawn_outside_pipi_render", "portal_src_outside_pipi_render", "portal_dst_out_of_bounds",
			"invalid_pipi_atlas_integrity", "invalid_pipi_missing_atlas_uses":
			t.Fatalf("map 4 驗証失敗：%s", p.String())
		}
	}
}

// 缺 atlas 宣告 fail-closed：只有明確宣告 missing_tilesets + partial_missing_atlas + uses>0 才放行；
// 未宣告卻標 partial、缺 uses、重複/非正數 id 一律 error。
func TestValidatePipiMissingAtlasRules(t *testing.T) {
	maps := pilotMapTable(t)
	base := func(terrainExtra string) string {
		return `mapping_version: 9
bindings:
  - binding_id: b-902-missing
    binding_version: 9
    status: pilot_import_candidate
    source_kind: pipi_public_native_terrain_v341
    pipi_map_id: '902'
    internal_map_id: 902
    grid: {tile_px: 24, pixel_origin_x: 0, pixel_origin_y: 0, origin_world_x: 896, origin_world_y: 4096}
    pipi_terrain:
      asset_base: research/pipi-native-terrain-v341/
      revision: '3.4.341'
      projection: isometric
      tile_size: 24
      cell_w: 48
      cell_h: 24
      block_cells: 64
      grid_cells: [64, 64]
      blocks: [[14, 64]]
      tileset_count: 2
      edges_check: identical
      zone: 測試區
      zone_spawn: {x: 900, y: 4100}
      license: research_only_no_commercial_no_git
` + terrainExtra + `    bounds: {x0: 896, x1: 959, y0: 4096, y1: 4159}
    bounds_verified: true
    camera_clamp: map_bounds
    walk_mask_source: whale_tiles
    portals_source: whale_local_fallback
    npc_pos_source: whale_spawn_list
    spawn: {x: 900, y: 4100, heading: 0}
    portals: []
    persistence_impact: none
    rollback_ref: whale_native_tiles
    evidence: test
`
	}
	load := func(t *testing.T, body string) *MapBindingTable {
		t.Helper()
		table, err := LoadMapBindings(writeTempFile(t, t.TempDir(), "map_bindings.yaml", body))
		if err != nil {
			t.Fatalf("LoadMapBindings() error = %v", err)
		}
		return table
	}
	t.Run("declared missing atlas passes", func(t *testing.T) {
		body := base("      missing_tilesets: [1]\n      atlas_integrity: partial_missing_atlas\n      missing_atlas_uses: 256\n")
		if problems := load(t, body).Validate(maps); len(problems) != 0 {
			t.Fatalf("明確宣告缺 atlas 應通過，得到 %v", problems)
		}
	})
	t.Run("missing tilesets without integrity is rejected", func(t *testing.T) {
		body := base("      missing_tilesets: [1]\n      missing_atlas_uses: 256\n")
		if problems := load(t, body).Validate(maps); !hasCode(problems, "invalid_pipi_atlas_integrity") {
			t.Fatalf("有 missing_tilesets 但沒有 partial_missing_atlas 應回報 invalid_pipi_atlas_integrity：%v", problems)
		}
	})
	t.Run("missing tilesets without uses is rejected", func(t *testing.T) {
		body := base("      missing_tilesets: [1]\n      atlas_integrity: partial_missing_atlas\n")
		if problems := load(t, body).Validate(maps); !hasCode(problems, "invalid_pipi_missing_atlas_uses") {
			t.Fatalf("有 missing_tilesets 但 missing_atlas_uses=0 應回報 invalid_pipi_missing_atlas_uses：%v", problems)
		}
	})
	t.Run("duplicate and non-positive missing tileset ids are rejected", func(t *testing.T) {
		body := base("      missing_tilesets: [1, 1, 0]\n      atlas_integrity: partial_missing_atlas\n      missing_atlas_uses: 1\n")
		problems := load(t, body).Validate(maps)
		if !hasCode(problems, "duplicate_pipi_missing_tileset") || !hasCode(problems, "invalid_pipi_missing_tileset") {
			t.Fatalf("重複/非正數 missing_tilesets 應被擋：%v", problems)
		}
	})
	t.Run("undeclared integrity or uses without missing_tilesets is rejected", func(t *testing.T) {
		body := base("      atlas_integrity: partial_missing_atlas\n")
		if problems := load(t, body).Validate(maps); !hasCode(problems, "invalid_pipi_atlas_integrity") {
			t.Fatalf("未宣告 missing_tilesets 卻標 partial 應回報 invalid_pipi_atlas_integrity：%v", problems)
		}
		body = base("      missing_atlas_uses: 5\n")
		if problems := load(t, body).Validate(maps); !hasCode(problems, "invalid_pipi_missing_atlas_uses") {
			t.Fatalf("未宣告 missing_tilesets 卻有 missing_atlas_uses 應回報 invalid_pipi_missing_atlas_uses：%v", problems)
		}
	})
}

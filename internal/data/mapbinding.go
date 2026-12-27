package data

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"os"

	"gopkg.in/yaml.v3"
)

// 版本化地圖綁定：把「來源（皮皮）地圖」綁到「Whale 內部地圖格網」。
//
// 座標權威一律是 map_list.yaml 的 start_x/end_x/start_y/end_y 與 map/{id}.txt 通行位元；
// 綁定只能宣告與其相同的 bounds，不能反過來用舊圖尺寸限制新圖——要換尺寸就換 map_list 與
// tile 檔，再新增一版綁定（binding_version/rollback_ref 指回上一版）。
// 來源圖面像素只在 BindingGrid 一處換算，且只有單一 tile_px（等比），因此結構上無法
// 表達「x/y 不同比例」的拉伸；未知欄位在解碼時即被拒絕（KnownFields）。

const (
	// BindingStatusCandidate：幾何已對齊但目前資料來自既有素材，尚非來源圖面。
	BindingStatusCandidate = "candidate"
	// BindingStatusVerified：來源圖面、碰撞與跨圖都由可信來源核實（需 pipi_map_id）。
	BindingStatusVerified = "verified"
	// BindingStatusBlocked：缺來源資料（例如 A 尚未提供），僅佔位，不參與比對。
	BindingStatusBlocked = "blocked"
	// BindingStatusFallbackCandidate：以既有合法本機素材（Classic 場景圖 + Whale 格網）做的
	// 技術試點；不是皮皮原圖，pipi_map_id 必須留空（CHECK）。
	BindingStatusFallbackCandidate = "fallback_candidate"
	// BindingStatusPilotImportCandidate：皮皮公開原生地形（native-terrain-v341）的本機可逆匯入
	// 試點；pipi_map_id 必須有值（= manifest 的 map id），原始圖檔只在本機 untracked 目錄。
	BindingStatusPilotImportCandidate = "pilot_import_candidate"

	// WalkMaskWhaleTiles：碰撞用 Whale 自己的 map/{id}.txt 通行位元。
	WalkMaskWhaleTiles = "whale_tiles"
	// WalkMaskPipiMask：碰撞由來源圖面推導（需先有可信來源，目前一律 blocked）。
	WalkMaskPipiMask = "pipi_mask"

	// BindingSourcePipiImage：像素欄位描述來源（皮皮）地圖圖面。
	BindingSourcePipiImage = "pipi_map_image"
	// BindingSourceClassicArt：像素欄位描述現有 Classic 場景圖（例如 2005 的 新兵修練場.jpg）。
	BindingSourceClassicArt = "classic_scene_art"
	// BindingSourceLegacyLocalFallback：像素欄位描述既有合法本機 Classic 場景圖，用於 fallback
	// 技術試點；不是皮皮來源圖面，不得據此宣稱皮皮座標完成。
	BindingSourceLegacyLocalFallback = "legacy_local_classic_whale_fallback"
	// BindingSourcePipiNativeTerrain：呈現來源是皮皮公開原生地形（map.json + 每 block JSON +
	// tiles/*.webp）。圖檔本身不進 Git，只在本機 untracked 目錄（見 BindingPipiTerrain.AssetBase）。
	BindingSourcePipiNativeTerrain = "pipi_public_native_terrain_v341"

	// BindingCameraArtRect：鏡頭夾在場景圖覆蓋範圍內（現況 2005 基準行為）。
	BindingCameraArtRect = "art_rect"
	// BindingCameraMapBounds：鏡頭夾在整張內部地圖 bounds（場景圖只覆蓋部分地圖時使用）。
	BindingCameraMapBounds = "map_bounds"

	// RollbackWhaleNativeTiles：回退到「不改任何東西」的現況（Whale 原生 tile + 現有場景圖）。
	RollbackWhaleNativeTiles = "whale_native_tiles"

	// PipiTerrainProjectionIsometric：pipi 原生地形的等距投影
	// （sx=(col+row)*24, sy=(row-col)*12；1 世界格 = 48x24 px 菱形 = 2 個 24x24 sprite）。
	PipiTerrainProjectionIsometric = "isometric"
	// PipiTerrainLicenseResearchOnly：素材授權狀態（僅個人研究、禁商業、不進 Git、不部署）。
	PipiTerrainLicenseResearchOnly = "research_only_no_commercial_no_git"

	// PipiAtlasIntegrityPartialMissing：已明確宣告 missing_tilesets（來源端空檔），其餘 atlas 齊全；
	// 未宣告的缺 atlas 一律 fail-closed。
	PipiAtlasIntegrityPartialMissing = "partial_missing_atlas"

	// PortalsSourceWhaleFallback：皮皮公開資料沒有 portal 欄位，門/出口用 Whale 本機 portal_list。
	PortalsSourceWhaleFallback = "whale_local_fallback"
	// NpcPosSourceWhaleSpawnList：NPC 定點用 Whale 自己的 spawn_list（皮皮 NPC 座標需登入 → CHECK）。
	NpcPosSourceWhaleSpawnList = "whale_spawn_list"

	// PipiEdgesIdentical：pipi edges 與 Whale map/<id>.txt 通行位元逐格相同。
	PipiEdgesIdentical = "identical"
	// PipiEdgesIdenticalExceptCheck：除少數格（已知 CHECK，例如 Whale 多帶 0x20）外相同。
	PipiEdgesIdenticalExceptCheck = "identical_except_check"
	// PipiBoundsEqual：皮皮 map.json 的格網範圍 == Whale map_list bounds（v3–v7 的 80 張圖與 304）。
	PipiBoundsEqual = "equal_to_map_bounds"
	// PipiBoundsRenderInsideMap：皮皮 render bounds ⊂ Whale bounds（25/26/27）。差異區（Whale 有、皮皮沒有）
	// 必須全不可走，且 spawn / portal src / zone_spawn 全落在皮皮 render bounds 內。
	PipiBoundsRenderInsideMap = "pipi_render_within_map_bounds"
	// PipiBoundsRenderCoversMap：皮皮 render bounds ⊃ Whale bounds（303/450）。綁定 bounds 仍是 Whale
	// map_list bounds（伺服器走位/邊界不擴張），皮皮多出的格必須全不可走。
	PipiBoundsRenderCoversMap = "pipi_render_covers_map_bounds"
)

// BindingGrid 是來源圖面像素 → 世界格網的唯一換算來源。
//
//	world = origin_world + (pixel - pixel_origin) / tile_px
//	pixel = pixel_origin + (world - origin_world) * tile_px
//
// TilePx 只有一個（不是 x/y 兩個）: 來源圖面必須等比，禁止拉伸。
type BindingGrid struct {
	TilePx       float64 `yaml:"tile_px"`
	PixelOriginX float64 `yaml:"pixel_origin_x"`
	PixelOriginY float64 `yaml:"pixel_origin_y"`
	OriginWorldX int32   `yaml:"origin_world_x"`
	OriginWorldY int32   `yaml:"origin_world_y"`
}

// BindingBounds 是世界格座標的封閉區間，必須等於 map_list.yaml 的 start/end。
type BindingBounds struct {
	X0 int32 `yaml:"x0"`
	X1 int32 `yaml:"x1"`
	Y0 int32 `yaml:"y0"`
	Y1 int32 `yaml:"y1"`
}

// Contains 回報世界座標 (x,y) 是否在綁定 bounds 內（封閉區間）。
func (b BindingBounds) Contains(x, y int32) bool {
	return b.X0 <= x && x <= b.X1 && b.Y0 <= y && y <= b.Y1
}

// Overlaps 回報兩個格網區間是否有交集（封閉區間）。
func (b BindingBounds) Overlaps(o BindingBounds) bool {
	return b.X0 <= o.X1 && o.X0 <= b.X1 && b.Y0 <= o.Y1 && o.Y0 <= b.Y1
}

// BindingSourceImage 是支撐此綁定的本機場景圖（Classic 逐區圖）。
// 只記路徑與圖檔原始像素尺寸；縮放一律由 BindingGrid.TilePx 決定，不在這裡宣告比例。
// 場景圖常常只畫了地圖的一角：實際覆蓋範圍由 SceneRect 算出來，不假裝整圖。
type BindingSourceImage struct {
	Path          string `yaml:"path"`
	NaturalWidth  int    `yaml:"natural_width"`
	NaturalHeight int    `yaml:"natural_height"`
}

// BindingSpawn 是進圖／死亡回到此圖時的落點（世界格座標）。
type BindingSpawn struct {
	X       int32 `yaml:"x"`
	Y       int32 `yaml:"y"`
	Heading int16 `yaml:"heading"`
}

// BindingPipiTerrain 描述一筆 pipi 公開原生地形（native-terrain-v341）來源。
//
// 圖檔（map.json、每 block JSON、tiles/*.webp）不進 Git，只在本機 untracked 目錄；
// AssetBase 相對於前端根目錄。這裡只記事實：manifest revision、投影常數、block 清單、
// 圖集數、區名/zone spawn、授權狀態。
// 投影常數綁死等距投影：cell_w 必須 = 2*tile_size、cell_h 必須 = tile_size，
// 所以結構上不得宣告 x/y 不同比例的拉伸。
type BindingPipiTerrain struct {
	AssetBase    string  `yaml:"asset_base"`
	Revision     string  `yaml:"revision"`
	Projection   string  `yaml:"projection"`
	TileSize     int     `yaml:"tile_size"`
	CellW        int     `yaml:"cell_w"`
	CellH        int     `yaml:"cell_h"`
	BlockCells   int     `yaml:"block_cells"`
	GridCells    []int   `yaml:"grid_cells"`    // [w,h] = map.json 的 x1-x0+1 / y1-y0+1
	Blocks       [][]int `yaml:"blocks"`        // [[bx,by]...] = map.json 的 blocks（世界格 / block_cells）
	TilesetCount int     `yaml:"tileset_count"` // 該圖唯一 tileset（atlas）數
	// MissingTilesets：明確宣告來源端缺檔的 atlas id（例如 map 4 的 1703）。只有連同
	// AtlasIntegrity=partial_missing_atlas 與 MissingAtlasUses>0 一起宣告才被接受；其餘 atlas 必須存在。
	MissingTilesets  []int  `yaml:"missing_tilesets"`
	AtlasIntegrity   string `yaml:"atlas_integrity"`
	MissingAtlasUses int    `yaml:"missing_atlas_uses"`
	EdgesCheck       string `yaml:"edges_check"` // identical | identical_except_check
	// BoundsPolicy 宣告皮皮地形格網與 Whale map_list bounds 的關係；空字串 = equal_to_map_bounds
	// （v3–v7 的 80 張圖）。非 equal 的政策必須由 Validate 的差異區走位證明背書，不是放行旗標。
	BoundsPolicy string `yaml:"bounds_policy"`
	// RenderBounds：皮皮 map.json 的 x0..y1（皮皮自己的格網世界範圍）。policy=equal 時可省略（= bounds）；
	// policy 非 equal 時必填，且與 Whale bounds 的差集必須全不可走。
	RenderBounds *BindingBounds `yaml:"render_bounds"`
	Zone         string         `yaml:"zone"`       // 皮皮 manifest zones 的區名（中文）
	ZoneSpawn    BindingCoord   `yaml:"zone_spawn"` // 皮皮 zone 的 spawn（世界格）
	License      string         `yaml:"license"`    // research_only_no_commercial_no_git
}

// BindingCoord 是一個世界格座標（無 heading）。
type BindingCoord struct {
	X int32 `yaml:"x"`
	Y int32 `yaml:"y"`
}

// BindingPortal 描述此圖的門／出口／跨圖映射；Src 一律在此綁定的內部地圖上。
type BindingPortal struct {
	Kind     string `yaml:"kind"` // door | exit | cross_map
	SrcX     int32  `yaml:"src_x"`
	SrcY     int32  `yaml:"src_y"`
	DstMapID int16  `yaml:"dst_map_id"`
	DstX     int32  `yaml:"dst_x"`
	DstY     int32  `yaml:"dst_y"`
	Note     string `yaml:"note"`
}

// MapBinding 是一筆版本化綁定（欄位與 COORDINATE-MAPPING.csv 一一對應）。
type MapBinding struct {
	BindingID      string        `yaml:"binding_id"`
	BindingVersion int           `yaml:"binding_version"`
	Status         string        `yaml:"status"`
	SourceKind     string        `yaml:"source_kind"`
	PipiMapID      string        `yaml:"pipi_map_id"` // 空字串 = CHECK（來源未確認，禁止猜填）
	InternalMapID  int16         `yaml:"internal_map_id"`
	Grid           BindingGrid   `yaml:"grid"`
	Bounds         BindingBounds `yaml:"bounds"`
	BoundsVerified bool          `yaml:"bounds_verified"`
	// SourceImage 非 nil 時，代表有本機場景圖支撐這個綁定的呈現（像素↔格網見 Grid）。
	SourceImage *BindingSourceImage `yaml:"source_image"`
	// PipiTerrain 非 nil 時，代表呈現來自 pipi 公開原生地形（native-terrain-v341）。
	// 與 SourceImage 互斥：一張 fallback 場景圖不得冒充皮皮原生地形。
	PipiTerrain *BindingPipiTerrain `yaml:"pipi_terrain"`
	// PortalsSource 記録門/出口資料的來源（皮皮公開資料沒有 portal 欄位）。
	PortalsSource string `yaml:"portals_source"`
	// NpcPosSource 記録 NPC 定點資料的來源（皮皮 NPC 座標需登入，仍 CHECK）。
	NpcPosSource string `yaml:"npc_pos_source"`
	// CameraClamp：鏡頭要夾在場景圖範圍（art_rect）還是整張內部地圖（map_bounds）。
	CameraClamp       string          `yaml:"camera_clamp"`
	WalkMaskSource    string          `yaml:"walk_mask_source"`
	Spawn             BindingSpawn    `yaml:"spawn"`
	Portals           []BindingPortal `yaml:"portals"`
	PersistenceImpact string          `yaml:"persistence_impact"`
	RollbackRef       string          `yaml:"rollback_ref"`
	Evidence          string          `yaml:"evidence"`
}

// RenderBounds 回傳皮皮地形自己的世界格網範圍：宣告了 render_bounds 就用它，
// 否則與 Whale bounds 相同（v3–v7 的 80 張圖 map.json bounds == map_list bounds）。
func (b *MapBinding) RenderBounds() BindingBounds {
	if b.PipiTerrain != nil && b.PipiTerrain.RenderBounds != nil {
		return *b.PipiTerrain.RenderBounds
	}
	return b.Bounds
}

// BoundsPolicy 回傳正規化後的 bounds 政策（空字串 = equal_to_map_bounds）。
func (b *MapBinding) BoundsPolicy() string {
	if b.PipiTerrain == nil || b.PipiTerrain.BoundsPolicy == "" {
		return PipiBoundsEqual
	}
	return b.PipiTerrain.BoundsPolicy
}

// PixelToWorld 把來源圖面像素換算成連續世界座標（未取整）。
func (b *MapBinding) PixelToWorld(px, py float64) (float64, float64) {
	return float64(b.Grid.OriginWorldX) + (px-b.Grid.PixelOriginX)/b.Grid.TilePx,
		float64(b.Grid.OriginWorldY) + (py-b.Grid.PixelOriginY)/b.Grid.TilePx
}

// PixelToTile 把來源圖面像素換算成格網整格座標（該像素所屬的格）。
func (b *MapBinding) PixelToTile(px, py float64) (int32, int32) {
	wx, wy := b.PixelToWorld(px, py)
	return int32(math.Floor(wx)), int32(math.Floor(wy))
}

// WorldToPixel 把世界座標換算成該格左上角的來源圖面像素。
func (b *MapBinding) WorldToPixel(wx, wy float64) (float64, float64) {
	return b.Grid.PixelOriginX + (wx-float64(b.Grid.OriginWorldX))*b.Grid.TilePx,
		b.Grid.PixelOriginY + (wy-float64(b.Grid.OriginWorldY))*b.Grid.TilePx
}

// TileCenterPixel 回傳世界格 (wx,wy) 在來源圖面上的中心像素。
func (b *MapBinding) TileCenterPixel(wx, wy int32) (float64, float64) {
	px, py := b.WorldToPixel(float64(wx), float64(wy))
	half := b.Grid.TilePx / 2
	return px + half, py + half
}

// SceneRect 回傳場景圖在內部格網上真實覆蓋的封閉區間；沒有 source_image 時 ok=false。
// 圖面通常只覆蓋地圖的一部分：這裡回傳圖面自己的範圍，不是整張地圖。
func (b *MapBinding) SceneRect() (BindingBounds, bool) {
	if b.SourceImage == nil || b.Grid.TilePx <= 0 ||
		b.SourceImage.NaturalWidth <= 0 || b.SourceImage.NaturalHeight <= 0 {
		return BindingBounds{}, false
	}
	// (0,0) 是圖面左上角像素，(w,h) 是右下角外緣；換成格網後取整到格。
	x0, y0 := b.PixelToWorld(0, 0)
	x1, y1 := b.PixelToWorld(float64(b.SourceImage.NaturalWidth), float64(b.SourceImage.NaturalHeight))
	return BindingBounds{
		X0: int32(math.Floor(x0)), X1: int32(math.Ceil(x1)) - 1,
		Y0: int32(math.Floor(y0)), Y1: int32(math.Ceil(y1)) - 1,
	}, true
}

// SceneCoveragePercent 回傳場景圖覆蓋這張內部地圖的面積百分比（只算與 bounds 重疊的格）。
func (b *MapBinding) SceneCoveragePercent() float64 {
	rect, ok := b.SceneRect()
	if !ok {
		return 0
	}
	mapTiles := int64(b.Bounds.X1-b.Bounds.X0+1) * int64(b.Bounds.Y1-b.Bounds.Y0+1)
	if mapTiles <= 0 {
		return 0
	}
	ix0, ix1 := max(rect.X0, b.Bounds.X0), min(rect.X1, b.Bounds.X1)
	iy0, iy1 := max(rect.Y0, b.Bounds.Y0), min(rect.Y1, b.Bounds.Y1)
	if ix1 < ix0 || iy1 < iy0 {
		return 0
	}
	return float64(int64(ix1-ix0+1)*int64(iy1-iy0+1)) / float64(mapTiles) * 100
}

// TerrainRect 回傳 pipi 原生地形（blocks 聯集）覆蓋的格網區間；沒有 pipi_terrain 時 ok=false。
// block (bx,by) 覆蓋世界格 x ∈ [bx*block_cells, bx*block_cells+block_cells-1]、y 同理。
func (b *MapBinding) TerrainRect() (BindingBounds, bool) {
	t := b.PipiTerrain
	if t == nil || t.BlockCells <= 0 || len(t.Blocks) == 0 {
		return BindingBounds{}, false
	}
	out := BindingBounds{
		X0: math.MaxInt32, X1: math.MinInt32,
		Y0: math.MaxInt32, Y1: math.MinInt32,
	}
	cell := int32(t.BlockCells)
	for _, blk := range t.Blocks {
		if len(blk) != 2 {
			return BindingBounds{}, false
		}
		x0, y0 := int32(blk[0])*cell, int32(blk[1])*cell
		out.X0 = min(out.X0, x0)
		out.X1 = max(out.X1, x0+cell-1)
		out.Y0 = min(out.Y0, y0)
		out.Y1 = max(out.Y1, y0+cell-1)
	}
	return out, true
}

// HasTerrainBlock 回報世界格 (x,y) 是否落在一個存在的 pipi block 内。
func (b *MapBinding) HasTerrainBlock(x, y int32) bool {
	t := b.PipiTerrain
	if t == nil || t.BlockCells <= 0 {
		return false
	}
	cell := int32(t.BlockCells)
	for _, blk := range t.Blocks {
		if len(blk) != 2 {
			continue
		}
		if x >= int32(blk[0])*cell && x < int32(blk[0])*cell+cell &&
			y >= int32(blk[1])*cell && y < int32(blk[1])*cell+cell {
			return true
		}
	}
	return false
}

// TerrainCoveragePercent 回傳 pipi 原生地形（blocks）覆蓋這張內部地圖的面積百分比
// （只算與 bounds 重疊的格）。與 SceneRect 不同：blocks 就是皮皮地形自己的範圍，不是猜想的圖面。
func (b *MapBinding) TerrainCoveragePercent() float64 {
	t := b.PipiTerrain
	if t == nil || t.BlockCells <= 0 || len(t.Blocks) == 0 {
		return 0
	}
	// 分母用皮皮自己的 render bounds（= map.json x0..y1），不是 Whale bounds：
	// 303/450 的皮皮格網比 Whale 大（policy=pipi_render_covers_map_bounds），用 Whale bounds 會 >100%。
	render := b.RenderBounds()
	mapTiles := int64(render.X1-render.X0+1) * int64(render.Y1-render.Y0+1)
	if mapTiles <= 0 {
		return 0
	}
	cell := int64(t.BlockCells)
	var covered int64
	for _, blk := range t.Blocks {
		if len(blk) != 2 {
			continue
		}
		x0, y0 := int32(blk[0])*int32(cell), int32(blk[1])*int32(cell)
		ix0, ix1 := max(x0, render.X0), min(x0+int32(cell)-1, render.X1)
		iy0, iy1 := max(y0, render.Y0), min(y0+int32(cell)-1, render.Y1)
		if ix1 < ix0 || iy1 < iy0 {
			continue
		}
		covered += int64(ix1-ix0+1) * int64(iy1-iy0+1)
	}
	return float64(covered) / float64(mapTiles) * 100
}

// MapBindingTable 是 data/yaml/map_bindings.yaml 的載入結果。
type MapBindingTable struct {
	MappingVersion int
	Bindings       []*MapBinding
	byInternal     map[int16]*MapBinding
	byPipi         map[string]*MapBinding
	byID           map[string]*MapBinding
}

type mapBindingFile struct {
	MappingVersion int           `yaml:"mapping_version"`
	Bindings       []*MapBinding `yaml:"bindings"`
}

// LoadMapBindings 載入地圖綁定檔。檔案不存在時回傳空表（與 mapdata.go 相同：
// 缺檔非致命，讓尚未建立綁定的環境仍可啟動）；結構錯誤（含未知欄位）則回報錯誤。
func LoadMapBindings(path string) (*MapBindingTable, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return &MapBindingTable{byInternal: map[int16]*MapBinding{}, byPipi: map[string]*MapBinding{}, byID: map[string]*MapBinding{}}, nil
		}
		return nil, fmt.Errorf("read map bindings %s: %w", path, err)
	}

	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	var file mapBindingFile
	if err := dec.Decode(&file); err != nil {
		return nil, fmt.Errorf("parse map bindings %s: %w", path, err)
	}

	table := &MapBindingTable{
		MappingVersion: file.MappingVersion,
		byInternal:     make(map[int16]*MapBinding, len(file.Bindings)),
		byPipi:         make(map[string]*MapBinding, len(file.Bindings)),
		byID:           make(map[string]*MapBinding, len(file.Bindings)),
	}
	for _, b := range file.Bindings {
		table.add(b)
	}
	return table, nil
}

// add 把一筆綁定加進表格與索引。
// 同一張內部地圖可以有多個版本（版本歷史）：索引位（ByInternalMap / ByPipiMap）以
// binding_version 最大者為準，所以新版綁定自然取代舊版，舊版仍在 Bindings 裡供回退切片。
func (t *MapBindingTable) add(b *MapBinding) {
	if b == nil {
		return
	}
	t.Bindings = append(t.Bindings, b)
	if prev, dup := t.byInternal[b.InternalMapID]; !dup || b.BindingVersion > prev.BindingVersion {
		t.byInternal[b.InternalMapID] = b
	}
	if b.PipiMapID != "" {
		if prev, dup := t.byPipi[b.PipiMapID]; !dup || b.BindingVersion > prev.BindingVersion {
			t.byPipi[b.PipiMapID] = b
		}
	}
	if b.BindingID != "" {
		if _, dup := t.byID[b.BindingID]; !dup {
			t.byID[b.BindingID] = b
		}
	}
}

// UpToVersion 回傳只保留 binding_version <= v 的綁定表，用於按版本回退：
// v=1 只剩既有基準（例：2005）；v=2 回到 3 張試點圖的 Classic fallback 呈現；
// v<=0 表示不限制，回傳原表。切片後索引重新結算（同一張圖取版本最高者）。
func (t *MapBindingTable) UpToVersion(v int) *MapBindingTable {
	if v <= 0 {
		return t
	}
	out := &MapBindingTable{
		MappingVersion: t.MappingVersion,
		byInternal:     map[int16]*MapBinding{},
		byPipi:         map[string]*MapBinding{},
		byID:           map[string]*MapBinding{},
	}
	for _, b := range t.Bindings {
		if b == nil || b.BindingVersion > v {
			continue
		}
		out.add(b)
	}
	return out
}

// Count 回傳表格裡的綁定筆數（含被新版取代的舊版綁定，即版本歷史全長）。
func (t *MapBindingTable) Count() int { return len(t.Bindings) }

// ActiveCount 回傳實際生效的綁定數（每張內部地圖只有版本最高的一筆）。
func (t *MapBindingTable) ActiveCount() int { return len(t.byInternal) }

// ByInternalMap 以 Whale 內部地圖 ID 找綁定。
func (t *MapBindingTable) ByInternalMap(mapID int16) *MapBinding { return t.byInternal[mapID] }

// ByPipiMap 以來源（皮皮）地圖 ID 找綁定；空字串不回傳結果。
func (t *MapBindingTable) ByPipiMap(pipiID string) *MapBinding {
	if pipiID == "" {
		return nil
	}
	return t.byPipi[pipiID]
}

// ByID 以 binding_id 找綁定。
func (t *MapBindingTable) ByID(id string) *MapBinding { return t.byID[id] }

// BindingProblem 是一條綁定驗證結果（不中斷啟動，由呼叫端決定記錄或擋下）。
type BindingProblem struct {
	BindingID string
	Code      string
	Detail    string
}

func (p BindingProblem) String() string {
	return fmt.Sprintf("%s: %s (%s)", p.BindingID, p.Code, p.Detail)
}

// Validate 把綁定與 Whale 自己的地圖資料互相核對。
// 只檢查可由 MapDataTable 證明的事實（地圖存在、bounds 一致、出生點/傳送點在界內且可通行）。
func (t *MapBindingTable) Validate(maps *MapDataTable) []BindingProblem {
	var problems []BindingProblem
	add := func(b *MapBinding, code, detail string) {
		id := ""
		if b != nil {
			id = b.BindingID
		}
		problems = append(problems, BindingProblem{BindingID: id, Code: code, Detail: detail})
	}

	if t.MappingVersion <= 0 {
		add(nil, "invalid_mapping_version", fmt.Sprintf("mapping_version=%d", t.MappingVersion))
	}

	seenID := map[string]bool{}
	// 重複只在「同一張圖、同一個 binding_version」時才算矛盾；不同版本是版本歷史（新取代舊）。
	type mapVersionKey struct {
		mapID   int16
		version int
	}
	seenInternal := map[mapVersionKey]string{}
	seenPipi := map[string]int{}

	for _, b := range t.Bindings {
		if b == nil {
			add(nil, "empty_binding", "nil entry")
			continue
		}
		if b.BindingID == "" {
			add(b, "missing_binding_id", fmt.Sprintf("internal_map_id=%d", b.InternalMapID))
		} else if seenID[b.BindingID] {
			add(b, "duplicate_binding_id", b.BindingID)
		}
		seenID[b.BindingID] = true

		switch b.Status {
		case BindingStatusCandidate, BindingStatusVerified, BindingStatusBlocked,
			BindingStatusFallbackCandidate, BindingStatusPilotImportCandidate:
		default:
			add(b, "unknown_status", b.Status)
		}
		switch b.SourceKind {
		case BindingSourcePipiImage, BindingSourceClassicArt, BindingSourceLegacyLocalFallback,
			BindingSourcePipiNativeTerrain:
		default:
			add(b, "unknown_source_kind", b.SourceKind)
		}
		switch b.CameraClamp {
		case BindingCameraArtRect, BindingCameraMapBounds:
		default:
			add(b, "unknown_camera_clamp", b.CameraClamp)
		}
		switch b.WalkMaskSource {
		case WalkMaskWhaleTiles, WalkMaskPipiMask:
		default:
			add(b, "unknown_walk_mask_source", b.WalkMaskSource)
		}
		if b.Grid.TilePx <= 0 {
			add(b, "invalid_grid", fmt.Sprintf("tile_px=%v", b.Grid.TilePx))
		}
		if b.BindingVersion <= 0 {
			add(b, "invalid_binding_version", fmt.Sprintf("binding_version=%d", b.BindingVersion))
		}
		if b.Status == BindingStatusVerified && b.PipiMapID == "" {
			add(b, "verified_without_pipi_id", "status=verified 需 pipi_map_id")
		}
		// fallback 試點不得冒稱皮皮座標：有 pipi_map_id 就不是 fallback。
		if b.Status == BindingStatusFallbackCandidate && b.PipiMapID != "" {
			add(b, "fallback_with_pipi_id", b.PipiMapID)
		}
		switch b.PortalsSource {
		case "", PortalsSourceWhaleFallback:
		default:
			add(b, "unknown_portals_source", b.PortalsSource)
		}
		switch b.NpcPosSource {
		case "", NpcPosSourceWhaleSpawnList:
		default:
			add(b, "unknown_npc_pos_source", b.NpcPosSource)
		}
		// pipi 原生地形試點（mapping_version 3）：status/source_kind/pipi_map_id 必須一致。
		pilot := b.Status == BindingStatusPilotImportCandidate || b.SourceKind == BindingSourcePipiNativeTerrain
		if b.Status == BindingStatusPilotImportCandidate && b.PipiMapID == "" {
			add(b, "pilot_without_pipi_id", "status=pilot_import_candidate 需 pipi_map_id")
		}
		if b.SourceKind == BindingSourcePipiNativeTerrain && b.Status != BindingStatusPilotImportCandidate {
			add(b, "pipi_terrain_status_mismatch", b.Status)
		}
		if b.Status == BindingStatusPilotImportCandidate && b.SourceKind != BindingSourcePipiNativeTerrain {
			add(b, "pilot_source_kind_mismatch", b.SourceKind)
		}
		if pilot {
			validatePilotTerrain(b, add)
		}
		if b.SourceImage != nil {
			if b.SourceImage.Path == "" || b.SourceImage.NaturalWidth <= 0 || b.SourceImage.NaturalHeight <= 0 {
				add(b, "invalid_source_image", fmt.Sprintf("path=%q %dx%d",
					b.SourceImage.Path, b.SourceImage.NaturalWidth, b.SourceImage.NaturalHeight))
			} else if rect, ok := b.SceneRect(); ok {
				if !rect.Overlaps(b.Bounds) {
					add(b, "scene_art_outside_map", fmt.Sprintf("scene %d..%d/%d..%d", rect.X0, rect.X1, rect.Y0, rect.Y1))
				} else if !rect.Contains(b.Spawn.X, b.Spawn.Y) {
					add(b, "spawn_outside_scene_art", fmt.Sprintf("spawn %d,%d scene %d..%d/%d..%d",
						b.Spawn.X, b.Spawn.Y, rect.X0, rect.X1, rect.Y0, rect.Y1))
				}
			}
		}

		// 內部地圖必須存在，且 bounds 必須與 map_list.yaml 完全一致（綁定不得改圖尺寸）。
		key := mapVersionKey{mapID: b.InternalMapID, version: b.BindingVersion}
		if prev, dup := seenInternal[key]; dup {
			add(b, "duplicate_internal_map", fmt.Sprintf("map_id=%d v%d 已由 %s 綁定", b.InternalMapID, b.BindingVersion, prev))
		} else {
			seenInternal[key] = b.BindingID
		}
		if b.PipiMapID != "" {
			if prev, dup := seenPipi[b.PipiMapID]; dup && prev == b.BindingVersion {
				add(b, "duplicate_pipi_map", fmt.Sprintf("pipi_map_id=%s v%d 重複", b.PipiMapID, b.BindingVersion))
			} else if !dup || b.BindingVersion > prev {
				seenPipi[b.PipiMapID] = b.BindingVersion
			}
		}

		if b.RollbackRef == "" {
			add(b, "missing_rollback_ref", "rollback_ref 不可為空")
		} else if b.RollbackRef != RollbackWhaleNativeTiles && t.byID[b.RollbackRef] == nil {
			add(b, "unknown_rollback_ref", b.RollbackRef)
		}

		if maps == nil {
			continue
		}
		info := maps.GetInfo(b.InternalMapID)
		if info == nil {
			add(b, "unknown_internal_map", fmt.Sprintf("map_id=%d 不在 map_list.yaml", b.InternalMapID))
			continue
		}
		if b.Bounds.X0 != info.StartX || b.Bounds.X1 != info.EndX ||
			b.Bounds.Y0 != info.StartY || b.Bounds.Y1 != info.EndY {
			add(b, "bounds_mismatch", fmt.Sprintf("binding %d..%d/%d..%d vs map_list %d..%d/%d..%d",
				b.Bounds.X0, b.Bounds.X1, b.Bounds.Y0, b.Bounds.Y1,
				info.StartX, info.EndX, info.StartY, info.EndY))
		}
		if !b.Bounds.Contains(b.Spawn.X, b.Spawn.Y) {
			add(b, "spawn_out_of_bounds", fmt.Sprintf("spawn %d,%d", b.Spawn.X, b.Spawn.Y))
		} else if !maps.IsPassablePoint(b.InternalMapID, b.Spawn.X, b.Spawn.Y) {
			add(b, "spawn_not_passable", fmt.Sprintf("spawn %d,%d", b.Spawn.X, b.Spawn.Y))
		}
		if pilot {
			validatePipiBoundsPolicy(b, maps, add)
		}

		for i, p := range b.Portals {
			if p.DstMapID == b.InternalMapID {
				if !b.Bounds.Contains(p.SrcX, p.SrcY) {
					add(b, "portal_src_out_of_bounds", fmt.Sprintf("portal[%d] src %d,%d", i, p.SrcX, p.SrcY))
				}
				if !b.Bounds.Contains(p.DstX, p.DstY) {
					add(b, "portal_dst_out_of_bounds", fmt.Sprintf("portal[%d] dst %d,%d", i, p.DstX, p.DstY))
				}
				continue
			}
			dstInfo := maps.GetInfo(p.DstMapID)
			if dstInfo == nil {
				add(b, "portal_unknown_dst_map", fmt.Sprintf("portal[%d] dst_map_id=%d", i, p.DstMapID))
				continue
			}
			if !b.Bounds.Contains(p.SrcX, p.SrcY) {
				add(b, "portal_src_out_of_bounds", fmt.Sprintf("portal[%d] src %d,%d", i, p.SrcX, p.SrcY))
			}
			if p.DstX < dstInfo.StartX || p.DstX > dstInfo.EndX || p.DstY < dstInfo.StartY || p.DstY > dstInfo.EndY {
				add(b, "portal_dst_out_of_bounds", fmt.Sprintf("portal[%d] dst %d,%d map %d", i, p.DstX, p.DstY, p.DstMapID))
			}
		}
	}
	return problems
}

// boundsDifference 回傳 outer 減掉 inner 的矩形聯集（最多 4 塊；inner 必須在 outer 内，否則回傳 nil）。
func boundsDifference(outer, inner BindingBounds) []BindingBounds {
	if inner.X0 < outer.X0 || inner.X1 > outer.X1 || inner.Y0 < outer.Y0 || inner.Y1 > outer.Y1 {
		return nil
	}
	var out []BindingBounds
	add := func(x0, x1, y0, y1 int32) {
		if x0 <= x1 && y0 <= y1 {
			out = append(out, BindingBounds{X0: x0, X1: x1, Y0: y0, Y1: y1})
		}
	}
	// 上、下、左、右四條帶（不含重疊，完整覆蓋 outer\inner）
	add(outer.X0, outer.X1, outer.Y0, inner.Y0-1)
	add(outer.X0, outer.X1, inner.Y1+1, outer.Y1)
	add(outer.X0, inner.X0-1, inner.Y0, inner.Y1)
	add(inner.X1+1, outer.X1, inner.Y0, inner.Y1)
	return out
}

// validatePipiBoundsPolicy 是 bounds 政策的**走位證明**：皮皮地形格網與 Whale map_list bounds
// 不同時，差集必須在 Whale 權威格網上完全不可走（差集內沒有任何可站立格），否则 fail-closed。
//
//	inside  （25/26/27）：bounds \ render 必須全不可走 → 皮皮沒畫到的區域本來就走不進去。
//	covers  （303/450）：render \ bounds 必須全不可走 → 皮皮多畫的區域在 Whale 權威下走不進去。
//	equal   （v3–v7 + 304）：差集為空，不需證明。
func validatePipiBoundsPolicy(b *MapBinding, maps *MapDataTable, add func(*MapBinding, string, string)) {
	if maps == nil {
		return
	}
	render := b.RenderBounds()
	var diff []BindingBounds
	switch b.BoundsPolicy() {
	case PipiBoundsRenderInsideMap:
		diff = boundsDifference(b.Bounds, render)
	case PipiBoundsRenderCoversMap:
		diff = boundsDifference(render, b.Bounds)
	default:
		return
	}
	if diff == nil {
		return // 結構不符已由 validatePilotTerrain 回報 bounds_policy_mismatch
	}
	var cells int64
	for _, r := range diff {
		for x := r.X0; x <= r.X1; x++ {
			for y := r.Y0; y <= r.Y1; y++ {
				cells++
				if maps.IsPassablePoint(b.InternalMapID, x, y) {
					add(b, "bounds_policy_difference_passable", fmt.Sprintf(
						"policy=%s 差異區 (%d,%d) 在 Whale 格網可通行（已檢查 %d 格）",
						b.BoundsPolicy(), x, y, cells))
					return
				}
			}
		}
	}
}

// validatePilotTerrain 驗 pipi 原生地形試點（mapping_version 3）的結構性宣告：
// 欄位必須齊全、投影常數不得拉伸、block/格網必須與 bounds 一致、spawn 必須站在有地形、
// 授權状態必須明說只做本機研究（不進 Git、不商用）。
func validatePilotTerrain(b *MapBinding, add func(*MapBinding, string, string)) {
	if b.SourceImage != nil {
		// source_image 是 fallback 的 Classic 逐區圖；同一筆不能再拿它當皮皮原生地形。
		add(b, "pilot_with_source_image", b.SourceImage.Path)
	}
	if b.CameraClamp != BindingCameraMapBounds {
		add(b, "pilot_camera_clamp_required", b.CameraClamp)
	}
	if b.PortalsSource != PortalsSourceWhaleFallback {
		add(b, "pilot_portals_source_required", fmt.Sprintf("portals_source=%q", b.PortalsSource))
	}
	if b.NpcPosSource != NpcPosSourceWhaleSpawnList {
		add(b, "pilot_npc_source_required", fmt.Sprintf("npc_pos_source=%q", b.NpcPosSource))
	}
	t := b.PipiTerrain
	if t == nil {
		add(b, "pipi_terrain_missing", "source_kind=pipi_public_native_terrain_v341 需要 pipi_terrain")
		return
	}
	if t.Projection != PipiTerrainProjectionIsometric {
		add(b, "invalid_pipi_projection", t.Projection)
	}
	if t.TileSize <= 0 || float64(t.TileSize) != b.Grid.TilePx {
		add(b, "invalid_pipi_tile_size", fmt.Sprintf("tile_size=%d grid.tile_px=%v", t.TileSize, b.Grid.TilePx))
	}
	// 等距格 = 2 個 sprite 寬、 1 個 sprite 高；不符合就是宣告了另一種（拉伸）投影。
	if t.CellW != 2*t.TileSize || t.CellH != t.TileSize {
		add(b, "invalid_pipi_cell_size", fmt.Sprintf("cell %dx%d tile_size=%d", t.CellW, t.CellH, t.TileSize))
	}
	if t.BlockCells != 64 {
		add(b, "invalid_pipi_block_cells", fmt.Sprintf("block_cells=%d", t.BlockCells))
	}
	if t.AssetBase == "" {
		add(b, "invalid_pipi_asset_base", "asset_base 不可為空（本機 untracked 目錄）")
	}
	if t.Revision == "" {
		add(b, "invalid_pipi_revision", "revision 不可為空（manifest revision）")
	}
	if t.License != PipiTerrainLicenseResearchOnly {
		add(b, "invalid_pipi_license", fmt.Sprintf("license=%q", t.License))
	}
	if t.TilesetCount <= 0 {
		add(b, "invalid_pipi_tileset_count", fmt.Sprintf("tileset_count=%d", t.TilesetCount))
	}
	// 缺 atlas 只能「明確宣告」：missing_tilesets 非空時必須同時有 partial_missing_atlas 與 uses>0，
	// 且 id 不得重複/非正數；沒有宣告就不能有缺 atlas（素材端檢查見 gen_wb_pipi_terrain_config.py
	// --assets-root，未宣告的缺檔一律 fail-closed）。
	if len(t.MissingTilesets) > 0 {
		if t.AtlasIntegrity != PipiAtlasIntegrityPartialMissing {
			add(b, "invalid_pipi_atlas_integrity", fmt.Sprintf("atlas_integrity=%q", t.AtlasIntegrity))
		}
		if t.MissingAtlasUses <= 0 {
			add(b, "invalid_pipi_missing_atlas_uses", fmt.Sprintf("missing_atlas_uses=%d", t.MissingAtlasUses))
		}
		seen := map[int]bool{}
		for _, id := range t.MissingTilesets {
			if id <= 0 {
				add(b, "invalid_pipi_missing_tileset", fmt.Sprintf("missing_tilesets 含 %d", id))
				continue
			}
			if seen[id] {
				add(b, "duplicate_pipi_missing_tileset", fmt.Sprintf("missing_tilesets 重複 %d", id))
			}
			seen[id] = true
		}
	} else {
		if t.AtlasIntegrity != "" {
			add(b, "invalid_pipi_atlas_integrity", fmt.Sprintf("atlas_integrity=%q 但沒有 missing_tilesets", t.AtlasIntegrity))
		}
		if t.MissingAtlasUses != 0 {
			add(b, "invalid_pipi_missing_atlas_uses", fmt.Sprintf("missing_atlas_uses=%d 但沒有 missing_tilesets", t.MissingAtlasUses))
		}
	}
	switch t.EdgesCheck {
	case PipiEdgesIdentical, PipiEdgesIdenticalExceptCheck:
	default:
		add(b, "invalid_pipi_edges_check", t.EdgesCheck)
	}
	// bounds 政策：皮皮地形格網相對於 Whale map_list bounds 的關係（結構部分；走位證明見 validatePipiBoundsPolicy）。
	render := b.RenderBounds()
	switch policy := b.BoundsPolicy(); policy {
	case PipiBoundsEqual:
		if t.RenderBounds != nil && *t.RenderBounds != b.Bounds {
			add(b, "bounds_policy_mismatch", fmt.Sprintf("equal_to_map_bounds 但 render_bounds %d..%d/%d..%d != bounds %d..%d/%d..%d",
				t.RenderBounds.X0, t.RenderBounds.X1, t.RenderBounds.Y0, t.RenderBounds.Y1,
				b.Bounds.X0, b.Bounds.X1, b.Bounds.Y0, b.Bounds.Y1))
		}
	case PipiBoundsRenderInsideMap:
		if t.RenderBounds == nil {
			add(b, "missing_render_bounds", "policy=pipi_render_within_map_bounds 需要 render_bounds")
		} else if render.X0 < b.Bounds.X0 || render.X1 > b.Bounds.X1 ||
			render.Y0 < b.Bounds.Y0 || render.Y1 > b.Bounds.Y1 {
			add(b, "bounds_policy_mismatch", fmt.Sprintf("render %d..%d/%d..%d 不在 bounds %d..%d/%d..%d 内",
				render.X0, render.X1, render.Y0, render.Y1, b.Bounds.X0, b.Bounds.X1, b.Bounds.Y0, b.Bounds.Y1))
		}
	case PipiBoundsRenderCoversMap:
		if t.RenderBounds == nil {
			add(b, "missing_render_bounds", "policy=pipi_render_covers_map_bounds 需要 render_bounds")
		} else if render.X0 > b.Bounds.X0 || render.X1 < b.Bounds.X1 ||
			render.Y0 > b.Bounds.Y0 || render.Y1 < b.Bounds.Y1 {
			add(b, "bounds_policy_mismatch", fmt.Sprintf("render %d..%d/%d..%d 未覆蓋 bounds %d..%d/%d..%d",
				render.X0, render.X1, render.Y0, render.Y1, b.Bounds.X0, b.Bounds.X1, b.Bounds.Y0, b.Bounds.Y1))
		}
	default:
		add(b, "unknown_bounds_policy", policy)
	}
	// 格網必須與皮皮 render bounds 一致（map.json 的 x0..y1）；policy=equal 時 render bounds == Whale bounds。
	w := int(render.X1-render.X0) + 1
	h := int(render.Y1-render.Y0) + 1
	if w <= 0 || h <= 0 || len(t.GridCells) != 2 || t.GridCells[0] != w || t.GridCells[1] != h {
		add(b, "pipi_grid_cells_mismatch", fmt.Sprintf("grid_cells=%v render=%dx%d", t.GridCells, w, h))
	}
	if len(t.Blocks) == 0 {
		add(b, "missing_pipi_blocks", "blocks 不可為空")
	} else {
		for i, blk := range t.Blocks {
			if len(blk) != 2 {
				add(b, "invalid_pipi_block", fmt.Sprintf("blocks[%d]=%v", i, blk))
			}
		}
		if rect, ok := b.TerrainRect(); ok {
			if rect.X0 < render.X0 || rect.X1 > render.X1 || rect.Y0 < render.Y0 || rect.Y1 > render.Y1 {
				add(b, "terrain_outside_map", fmt.Sprintf("terrain %d..%d/%d..%d render %d..%d/%d..%d",
					rect.X0, rect.X1, rect.Y0, rect.Y1, render.X0, render.X1, render.Y0, render.Y1))
			}
			if !b.HasTerrainBlock(b.Spawn.X, b.Spawn.Y) {
				add(b, "spawn_outside_terrain", fmt.Sprintf("spawn %d,%d", b.Spawn.X, b.Spawn.Y))
			}
		}
	}
	if t.Zone == "" {
		add(b, "invalid_pipi_zone", "zone 不可為空（manifest zones 區名）")
	}
	if !render.Contains(t.ZoneSpawn.X, t.ZoneSpawn.Y) {
		add(b, "pipi_zone_spawn_out_of_bounds", fmt.Sprintf("zone_spawn %d,%d render %d..%d/%d..%d",
			t.ZoneSpawn.X, t.ZoneSpawn.Y, render.X0, render.X1, render.Y0, render.Y1))
	}
	// spawn / portal src 必須落在皮皮 render bounds 内（差異區沒有皮皮地形，不得擺實體）。
	if !render.Contains(b.Spawn.X, b.Spawn.Y) {
		add(b, "spawn_outside_pipi_render", fmt.Sprintf("spawn %d,%d render %d..%d/%d..%d",
			b.Spawn.X, b.Spawn.Y, render.X0, render.X1, render.Y0, render.Y1))
	}
	for i, p := range b.Portals {
		if !render.Contains(p.SrcX, p.SrcY) {
			add(b, "portal_src_outside_pipi_render", fmt.Sprintf("portal[%d] src %d,%d render %d..%d/%d..%d",
				i, p.SrcX, p.SrcY, render.X0, render.X1, render.Y0, render.Y1))
		}
	}
}

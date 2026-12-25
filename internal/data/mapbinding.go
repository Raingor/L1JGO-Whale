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

	// BindingCameraArtRect：鏡頭夾在場景圖覆蓋範圍內（現況 2005 基準行為）。
	BindingCameraArtRect = "art_rect"
	// BindingCameraMapBounds：鏡頭夾在整張內部地圖 bounds（場景圖只覆蓋部分地圖時使用）。
	BindingCameraMapBounds = "map_bounds"

	// RollbackWhaleNativeTiles：回退到「不改任何東西」的現況（Whale 原生 tile + 現有場景圖）。
	RollbackWhaleNativeTiles = "whale_native_tiles"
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
	// CameraClamp：鏡頭要夾在場景圖範圍（art_rect）還是整張內部地圖（map_bounds）。
	CameraClamp       string          `yaml:"camera_clamp"`
	WalkMaskSource    string          `yaml:"walk_mask_source"`
	Spawn             BindingSpawn    `yaml:"spawn"`
	Portals           []BindingPortal `yaml:"portals"`
	PersistenceImpact string          `yaml:"persistence_impact"`
	RollbackRef       string          `yaml:"rollback_ref"`
	Evidence          string          `yaml:"evidence"`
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

// add 把一筆綁定加進表格與索引（首次出現者為準）。
func (t *MapBindingTable) add(b *MapBinding) {
	if b == nil {
		return
	}
	t.Bindings = append(t.Bindings, b)
	if _, dup := t.byInternal[b.InternalMapID]; !dup {
		t.byInternal[b.InternalMapID] = b
	}
	if b.PipiMapID != "" {
		if _, dup := t.byPipi[b.PipiMapID]; !dup {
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
// v=1 只剩既有基準（例：2005），fallback 試點綁定整批消失，就回到 Whale 原生呈現。
// v<=0 表示不限制，回傳原表。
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

// Count 回傳綁定筆數。
func (t *MapBindingTable) Count() int { return len(t.Bindings) }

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

	seenInternal := map[int16]string{}
	seenPipi := map[string]string{}
	seenID := map[string]bool{}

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
		case BindingStatusCandidate, BindingStatusVerified, BindingStatusBlocked, BindingStatusFallbackCandidate:
		default:
			add(b, "unknown_status", b.Status)
		}
		switch b.SourceKind {
		case BindingSourcePipiImage, BindingSourceClassicArt, BindingSourceLegacyLocalFallback:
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
		if prev, dup := seenInternal[b.InternalMapID]; dup {
			add(b, "duplicate_internal_map", fmt.Sprintf("map_id=%d 已由 %s 綁定", b.InternalMapID, prev))
		} else {
			seenInternal[b.InternalMapID] = b.BindingID
		}
		if b.PipiMapID != "" {
			if prev, dup := seenPipi[b.PipiMapID]; dup {
				add(b, "duplicate_pipi_map", fmt.Sprintf("pipi_map_id=%s 已由 %s 綁定", b.PipiMapID, prev))
			} else {
				seenPipi[b.PipiMapID] = b.BindingID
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

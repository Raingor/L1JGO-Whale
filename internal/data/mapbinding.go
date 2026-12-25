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

	// WalkMaskWhaleTiles：碰撞用 Whale 自己的 map/{id}.txt 通行位元。
	WalkMaskWhaleTiles = "whale_tiles"
	// WalkMaskPipiMask：碰撞由來源圖面推導（需先有可信來源，目前一律 blocked）。
	WalkMaskPipiMask = "pipi_mask"

	// BindingSourcePipiImage：像素欄位描述來源（皮皮）地圖圖面。
	BindingSourcePipiImage = "pipi_map_image"
	// BindingSourceClassicArt：像素欄位描述現有 Classic 場景圖（例如 2005 的 新兵修練場.jpg）。
	BindingSourceClassicArt = "classic_scene_art"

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
	BindingID         string          `yaml:"binding_id"`
	BindingVersion    int             `yaml:"binding_version"`
	Status            string          `yaml:"status"`
	SourceKind        string          `yaml:"source_kind"`
	PipiMapID         string          `yaml:"pipi_map_id"` // 空字串 = CHECK（來源未確認，禁止猜填）
	InternalMapID     int16           `yaml:"internal_map_id"`
	Grid              BindingGrid     `yaml:"grid"`
	Bounds            BindingBounds   `yaml:"bounds"`
	BoundsVerified    bool            `yaml:"bounds_verified"`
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
		Bindings:       file.Bindings,
		byInternal:     make(map[int16]*MapBinding, len(file.Bindings)),
		byPipi:         make(map[string]*MapBinding, len(file.Bindings)),
		byID:           make(map[string]*MapBinding, len(file.Bindings)),
	}
	for _, b := range file.Bindings {
		if b == nil {
			continue
		}
		if _, dup := table.byInternal[b.InternalMapID]; !dup {
			table.byInternal[b.InternalMapID] = b
		}
		if b.PipiMapID != "" {
			if _, dup := table.byPipi[b.PipiMapID]; !dup {
				table.byPipi[b.PipiMapID] = b
			}
		}
		if b.BindingID != "" {
			if _, dup := table.byID[b.BindingID]; !dup {
				table.byID[b.BindingID] = b
			}
		}
	}
	return table, nil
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
		case BindingStatusCandidate, BindingStatusVerified, BindingStatusBlocked:
		default:
			add(b, "unknown_status", b.Status)
		}
		switch b.SourceKind {
		case BindingSourcePipiImage, BindingSourceClassicArt:
		default:
			add(b, "unknown_source_kind", b.SourceKind)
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

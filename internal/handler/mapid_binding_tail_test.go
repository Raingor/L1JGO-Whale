package handler

import (
	"encoding/binary"
	stdnet "net"
	"strconv"
	"testing"

	"github.com/l1jgo/server/internal/data"
	l1net "github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"go.uber.org/zap"
)

// S_MapID 的既有前綴（Java S_MapID 原樣）：opcode(1) + mapId(H) + underwater(C) + 3 個未用 int(D)。
const mapIDPacketPrefixLen = 1 + 2 + 1 + 12

type mapBindingTail struct {
	version    int
	bindingID  string
	sourceKind string
	pipiMapID  string
}

func newMapIDTestSession(t *testing.T, id uint64) *l1net.Session {
	t.Helper()
	client, server := stdnet.Pipe()
	t.Cleanup(func() { _ = client.Close() })
	sess := l1net.NewSession(server, id, 32, 32, 0, zap.NewNop())
	t.Cleanup(sess.Close)
	return sess
}

// drainMapIDPackets 取出這一次 Send 的封包（與 whale-bridge 收到的一模一樣的位元組）。
func drainMapIDPackets(sess *l1net.Session) [][]byte {
	sess.FlushOutput()
	var packets [][]byte
	for {
		select {
		case pkt := <-sess.OutQueue:
			packets = append(packets, pkt)
		default:
			return packets
		}
	}
}

// readMapBindingTail 用與 whale-bridge decode.go 相同的方式讀尾端：
// 舊 server 沒有這段時 Remaining()==0 → version 0（沒有綁定）。
func readMapBindingTail(t *testing.T, pkt []byte) mapBindingTail {
	t.Helper()
	r := packet.NewReader(pkt)
	_ = r.ReadH() // mapId
	_ = r.ReadC() // underwater
	_ = r.ReadD()
	_ = r.ReadD()
	_ = r.ReadD()
	if r.Remaining() < 1 {
		return mapBindingTail{}
	}
	tail := mapBindingTail{version: int(r.ReadC())}
	if tail.version == 0 {
		return tail
	}
	tail.bindingID = r.ReadS()
	tail.sourceKind = r.ReadS()
	tail.pipiMapID = r.ReadS()
	return tail
}

func sendMapIDForTest(t *testing.T, table *data.MapBindingTable, mapID int16) []byte {
	t.Helper()
	sess := newMapIDTestSession(t, 1)
	sendMapIDForPlayer(sess, nil, mapID, &Deps{MapBindings: table})
	packets := drainMapIDPackets(sess)
	if len(packets) != 1 {
		t.Fatalf("map %d: want 1 packet, got %d", mapID, len(packets))
	}
	return packets[0]
}

// TestSendMapIDReportsServerBindingTail 驗證 S_MapID 前綴（mapId/underwater/3 個未用 int）不變，
// 且尾端回報的是「版本切片後」實際生效的綁定：L1JGO_MAP_BINDING_VERSION=6 時 batch4 圖（例 309、480、440）
// 沒有任何綁定、28 仍是 v6；=5 時 batch3 圖（例 28、308）沒有任何綁定、21 仍是 v5；=4 時 batch2 圖（例 21）
// 沒有任何綁定、20 仍是 v4；=3 時 20 沒有綁定、53 只有 v3；=2 時 53 回到 v2 fallback；=1 時只剩 2005 基準。
// v8（batch5）6 張（304、25、26、27、303、450）在 =7 及更早的切片都不得有綁定；
// v9（batch6）map 4（Mainland Aden，602 blocks）在 =8 及更早的切片都不得有綁定。
func TestSendMapIDReportsServerBindingTail(t *testing.T) {
	full, err := data.LoadMapBindings("../../data/yaml/map_bindings.yaml")
	if err != nil {
		t.Fatalf("load map_bindings.yaml: %v", err)
	}
	cases := []struct {
		name        string
		slice       int
		mapID       int16
		wantVersion int
		wantID      string
		wantKind    string
	}{
		{"v7/map309", 0, 309, 7, "b-309-pipi-terrain-0007", "pipi_public_native_terrain_v341"},
		{"v7/map480", 0, 480, 7, "b-480-pipi-terrain-0007", "pipi_public_native_terrain_v341"},
		{"v7/map70", 0, 70, 7, "b-70-pipi-terrain-0007", "pipi_public_native_terrain_v341"},
		{"v7/map440", 0, 440, 7, "b-440-pipi-terrain-0007", "pipi_public_native_terrain_v341"},
		{"v7/map28", 0, 28, 6, "b-28-pipi-terrain-0006", "pipi_public_native_terrain_v341"},
		{"v7/map21", 0, 21, 5, "b-21-pipi-terrain-0005", "pipi_public_native_terrain_v341"},
		{"v8/map304", 0, 304, 8, "b-304-pipi-terrain-0008", "pipi_public_native_terrain_v341"},
		{"v8/map25", 0, 25, 8, "b-25-pipi-terrain-0008", "pipi_public_native_terrain_v341"},
		{"v8/map26", 0, 26, 8, "b-26-pipi-terrain-0008", "pipi_public_native_terrain_v341"},
		{"v8/map27", 0, 27, 8, "b-27-pipi-terrain-0008", "pipi_public_native_terrain_v341"},
		{"v8/map303", 0, 303, 8, "b-303-pipi-terrain-0008", "pipi_public_native_terrain_v341"},
		{"v8/map450", 0, 450, 8, "b-450-pipi-terrain-0008", "pipi_public_native_terrain_v341"},
		{"v9/map4", 0, 4, 9, "b-4-pipi-terrain-0009", "pipi_public_native_terrain_v341"},
		{"v6/map28", 0, 28, 6, "b-28-pipi-terrain-0006", "pipi_public_native_terrain_v341"},
		{"v6/map1", 0, 1, 6, "b-1-pipi-terrain-0006", "pipi_public_native_terrain_v341"},
		{"v6/map308", 0, 308, 6, "b-308-pipi-terrain-0006", "pipi_public_native_terrain_v341"},
		{"v6/map21", 0, 21, 5, "b-21-pipi-terrain-0005", "pipi_public_native_terrain_v341"},
		{"slice6/map28", 6, 28, 6, "b-28-pipi-terrain-0006", "pipi_public_native_terrain_v341"},
		{"slice6/map309-no-binding", 6, 309, 0, "", ""},
		{"slice6/map480-no-binding", 6, 480, 0, "", ""},
		{"slice6/map440-no-binding", 6, 440, 0, "", ""},
		{"slice6/map304-no-binding", 6, 304, 0, "", ""},
		{"slice7/map309", 7, 309, 7, "b-309-pipi-terrain-0007", "pipi_public_native_terrain_v341"},
		{"slice7/map304-no-binding", 7, 304, 0, "", ""},
		{"slice7/map25-no-binding", 7, 25, 0, "", ""},
		{"slice7/map303-no-binding", 7, 303, 0, "", ""},
		{"slice7/map450-no-binding", 7, 450, 0, "", ""},
		{"slice8/map304", 8, 304, 8, "b-304-pipi-terrain-0008", "pipi_public_native_terrain_v341"},
		{"slice8/map303", 8, 303, 8, "b-303-pipi-terrain-0008", "pipi_public_native_terrain_v341"},
		{"slice8/map4-no-binding", 8, 4, 0, "", ""},
		{"slice9/map4", 9, 4, 9, "b-4-pipi-terrain-0009", "pipi_public_native_terrain_v341"},
		{"slice5/map28-no-binding", 5, 28, 0, "", ""},
		{"slice5/map1-no-binding", 5, 1, 0, "", ""},
		{"slice5/map308-no-binding", 5, 308, 0, "", ""},
		{"slice5/map441-no-binding", 5, 441, 0, "", ""},
		{"v5/map21", 0, 21, 5, "b-21-pipi-terrain-0005", "pipi_public_native_terrain_v341"},
		{"v5/map3", 0, 3, 5, "b-3-pipi-terrain-0005", "pipi_public_native_terrain_v341"},
		{"v5/map530", 0, 530, 5, "b-530-pipi-terrain-0005", "pipi_public_native_terrain_v341"},
		{"v5/map20", 0, 20, 4, "b-20-pipi-terrain-0004", "pipi_public_native_terrain_v341"},
		{"v5/map53", 0, 53, 3, "b-53-pipi-terrain-0003", "pipi_public_native_terrain_v341"},
		{"v5/map2005", 0, 2005, 1, "b-2005-classic-art-0001", "classic_scene_art"},
		{"slice5/map21", 5, 21, 5, "b-21-pipi-terrain-0005", "pipi_public_native_terrain_v341"},
		{"slice4/map21-no-binding", 4, 21, 0, "", ""},
		{"slice4/map3-no-binding", 4, 3, 0, "", ""},
		{"slice4/map530-no-binding", 4, 530, 0, "", ""},
		{"slice4/map46", 4, 46, 4, "b-46-pipi-terrain-0004", "pipi_public_native_terrain_v341"},
		{"slice4/map20", 4, 20, 4, "b-20-pipi-terrain-0004", "pipi_public_native_terrain_v341"},
		{"slice5/map53", 5, 53, 3, "b-53-pipi-terrain-0003", "pipi_public_native_terrain_v341"},
		{"slice3/map20-no-binding", 3, 20, 0, "", ""},
		{"slice3/map46-no-binding", 3, 46, 0, "", ""},
		{"slice3/map53", 3, 53, 3, "b-53-pipi-terrain-0003", "pipi_public_native_terrain_v341"},
		{"slice3/map63", 3, 63, 3, "b-63-pipi-terrain-0003", "pipi_public_native_terrain_v341"},
		{"slice3/map72", 3, 72, 3, "b-72-pipi-terrain-0003", "pipi_public_native_terrain_v341"},
		{"slice3/map2005", 3, 2005, 1, "b-2005-classic-art-0001", "classic_scene_art"},
		{"slice2/map53", 2, 53, 2, "b-53-legacy-fallback-0002", "legacy_local_classic_whale_fallback"},
		{"slice2/map20-no-binding", 2, 20, 0, "", ""},
		{"slice1/map53-no-binding", 1, 53, 0, "", ""},
		{"slice1/map2005", 1, 2005, 1, "b-2005-classic-art-0001", "classic_scene_art"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pkt := sendMapIDForTest(t, full.UpToVersion(tc.slice), tc.mapID)
			if pkt[0] != packet.S_OPCODE_WORLD {
				t.Fatalf("opcode = %d want %d", pkt[0], packet.S_OPCODE_WORLD)
			}
			if got := int16(binary.LittleEndian.Uint16(pkt[1:3])); got != tc.mapID {
				t.Fatalf("mapId = %d want %d", got, tc.mapID)
			}
			if pkt[3] != 0 {
				t.Fatalf("underwater = %d want 0", pkt[3])
			}
			for i := 4; i < mapIDPacketPrefixLen; i++ {
				if pkt[i] != 0 {
					t.Fatalf("prefix int byte %d = %d want 0", i, pkt[i])
				}
			}
			tail := readMapBindingTail(t, pkt)
			if tail.version != tc.wantVersion || tail.bindingID != tc.wantID || tail.sourceKind != tc.wantKind {
				t.Fatalf("tail = %+v want version=%d id=%q kind=%q", tail, tc.wantVersion, tc.wantID, tc.wantKind)
			}
			if tc.wantVersion > 0 {
				wantPipi := ""
				if tc.wantKind == "pipi_public_native_terrain_v341" {
					wantPipi = strconv.Itoa(int(tc.mapID))
				}
				if tail.pipiMapID != wantPipi {
					t.Fatalf("pipiMapId = %q want %q", tail.pipiMapID, wantPipi)
				}
			}
		})
	}
}

// TestSendMapIDWithoutDepsReportsNoBinding：沒有綁定表（例如 system 套件呼叫的 SendMapID）時
// 明確回報 version=0，前端就不會渲染任何皮皮地形（fail-closed）。
func TestSendMapIDWithoutDepsReportsNoBinding(t *testing.T) {
	sess := newMapIDTestSession(t, 2)
	SendMapID(sess, 20, false)
	packets := drainMapIDPackets(sess)
	if len(packets) != 1 {
		t.Fatalf("want 1 packet, got %d", len(packets))
	}
	if tail := readMapBindingTail(t, packets[0]); tail.version != 0 || tail.bindingID != "" {
		t.Fatalf("tail = %+v want no binding", tail)
	}
}

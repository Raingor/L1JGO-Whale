#!/usr/bin/env python3
"""產生前端 fallback 地圖鏡射（idle-lineage-class-3/js/43-wb-map-fallback.js）。

單一真實來源是 L1JGO-Whale 自己的資料：
  * data/yaml/map_bindings.yaml  → 哪些內部地圖有 fallback 綁定、像素↔格網、bounds、出生點、覆蓋率
  * data/yaml/map_list.yaml      → 地圖名稱與 bounds（權威，綁定不得與其不一致）
  * map/<id>.txt                 → Whale 通行位元（只取 bit 0-1，2 bits/格，4 格/byte，與 2005 鏡射同格式）

產出只含 Whale 自己的通行位元與綁定數值；場景圖是 idle-lineage-class-3 既有的 Classic 逐區圖，
不是皮皮原圖（source_kind=legacy_local_classic_whale_fallback、pipi_map_id 空 = CHECK）。

另外（mapping_version 4 起，v5/v6/v7/v8 同）：皮皮公開原生地形（status=pilot_import_candidate）的圖也補一份
WB_MAP_TILES 通行位元（一樣只取 Whale map/<id>.txt bit0-1，不含任何皮皮素材），讓小地圖、
本地走路預測、A* 尋路、本地預檢與 53/63/72 同等待遇。這些圖的「呈現」歸 js/46+js/47，
本檔只給 Whale 權威的通行位元；scene（bg）仍只給 3 筆 v2 fallback，不動。
注意：batch1 15 張圖的 pipi edges 與 Whale 走位位元有 3.2–6.9% 差異，batch2 4 張圖
（59、75、3、521；v5）、batch3 24 張（v6）、batch4 7 張（v7：309、69、244、70、1017、0、440）、
batch5 6 張（v8：304、25、26、27、303、450）與 batch6 map 4（v9：Mainland Aden，602 blocks；missing_tilesets=[1703]）
也是 identical_except_check（CHECK，未解讀）（綁定 pipi_terrain.edges_check=identical_except_check，CHECK）→ 鏡射一律用 Whale
（walk_mask_source=whale_tiles），小地圖畫的是 Whale 通行位元，不是皮皮地形縮圖。

用法：
  python3 tools/gen_wb_map_fallback.py            # 寫出檔案
  python3 tools/gen_wb_map_fallback.py --check    # 只比對（不一致則 exit 1）
"""

import argparse
import base64
import hashlib
import json
import os
import struct
import sys

import yaml

HERE = os.path.dirname(os.path.abspath(__file__))
REPO = os.path.dirname(HERE)
DEFAULT_FRONTEND = os.path.join(os.path.dirname(REPO), "idle-lineage-class-3")
OUT_REL = os.path.join("js", "43-wb-map-fallback.js")

FALLBACK_STATUS = "fallback_candidate"
FALLBACK_SOURCE = "legacy_local_classic_whale_fallback"

PILOT_STATUS = "pilot_import_candidate"
PILOT_SOURCE = "pipi_public_native_terrain_v341"


def jpeg_size(path):
    """從 JPEG SOF 段讀原始像素尺寸（不依賴 PIL）。"""
    with open(path, "rb") as fh:
        data = fh.read()
    if data[:2] != b"\xff\xd8":
        raise ValueError(f"{path}: 不是 JPEG")
    i = 2
    while i + 9 < len(data):
        if data[i] != 0xFF:
            raise ValueError(f"{path}: 損壞的 JPEG 標記")
        marker = data[i + 1]
        if marker in (0xC0, 0xC1, 0xC2, 0xC3):
            h, w = struct.unpack(">HH", data[i + 5 : i + 9])
            return w, h
        seg_len = struct.unpack(">H", data[i + 2 : i + 4])[0]
        i += 2 + seg_len
    raise ValueError(f"{path}: 找不到 SOF 段")


def load_walk_mirror(map_id, bounds):
    """map/<id>.txt → 2 bits/格 的 base64 鏡射（與 js/43-wb-map2005.js 相同格式）。"""
    path = os.path.join(REPO, "map", f"{map_id}.txt")
    raw = open(path, "rb").read()
    rows = [line for line in raw.decode("utf-8").splitlines() if line.strip()]
    w = max(len(r.split(",")) for r in rows)
    h = len(rows)
    if (w, h) != (bounds["x1"] - bounds["x0"] + 1, bounds["y1"] - bounds["y0"] + 1):
        raise ValueError(
            f"map/{map_id}.txt 是 {w}x{h}，與 map_list bounds {bounds['x0']}..{bounds['x1']}x"
            f"{bounds['y0']}..{bounds['y1']}（{bounds['x1'] - bounds['x0'] + 1}x"
            f"{bounds['y1'] - bounds['y0'] + 1}）不一致"
        )
    # tiles[x*h+y]：檔案每行是一個 Y，逗號分隔是 X。
    tiles = bytearray(w * h)
    for y, row in enumerate(rows):
        for x, cell in enumerate(row.split(",")):
            tiles[x * h + y] = int(cell) & 0x03
    packed = bytearray()
    for i in range(0, len(tiles), 4):
        b = 0
        for k in range(4):
            if i + k < len(tiles):
                b |= (tiles[i + k] & 0x03) << (2 * k)
        packed.append(b)
    return {
        "bounds": bounds,
        "w": w,
        "h": h,
        "pack": 4,
        "source": f"L1JGO-Whale/map/{map_id}.txt",
        "sha256": hashlib.sha256(raw).hexdigest(),
        "bits": base64.b64encode(bytes(packed)).decode("ascii"),
    }


def scene_entry(binding, map_name):
    """一筆 fallback 綁定 → 前端 WB_SCENES 條目（座標/鏡頭/覆蓋範圍全部來自綁定）。"""
    grid = binding["grid"]
    image = binding["source_image"]
    tile_px = float(grid["tile_px"])
    scene_w = image["natural_width"] / tile_px
    scene_h = image["natural_height"] / tile_px
    x0 = grid["origin_world_x"] + (0 - grid["pixel_origin_x"]) / tile_px
    y0 = grid["origin_world_y"] + (0 - grid["pixel_origin_y"]) / tile_px
    x1 = grid["origin_world_x"] + (image["natural_width"] - grid["pixel_origin_x"]) / tile_px - 1
    y1 = grid["origin_world_y"] + (image["natural_height"] - grid["pixel_origin_y"]) / tile_px - 1
    bounds = binding["bounds"]
    map_tiles = (bounds["x1"] - bounds["x0"] + 1) * (bounds["y1"] - bounds["y0"] + 1)
    covered = (int(x1) - int(x0) + 1) * (int(y1) - int(y0) + 1)
    return {
        "key": f"fallback-{binding['internal_map_id']}",
        "name": map_name,
        "bg": image["path"],
        "bounds": {k: int(bounds[k]) for k in ("x0", "x1", "y0", "y1")},
        # anchor + anchorPx：場景圖左上角像素 (0,0) 對應的世界格（js/38 sceneRectFor）。
        "anchor": {"x": int(x0), "y": int(y0)},
        "art": {"pxPerTile": int(tile_px) if tile_px.is_integer() else tile_px,
                "anchorPx": {"x": 0, "y": 0}},
        "cameraClamp": binding["camera_clamp"],
        "coverage": {
            "x0": int(x0),
            "x1": int(x1),
            "y0": int(y0),
            "y1": int(y1),
            "percent": round(covered / map_tiles * 100, 2),
        },
        "spawn": {
            "x": binding["spawn"]["x"],
            "y": binding["spawn"]["y"],
            "heading": binding["spawn"]["heading"],
        },
        # 門/出口/跨圖：直接照 portal_list 綁定（Whale 權威），前端只用來標記/避開探針。
        "portals": [
            {
                "kind": p["kind"],
                "x": p["src_x"],
                "y": p["src_y"],
                "dstMapId": p["dst_map_id"],
                "dstX": p["dst_x"],
                "dstY": p["dst_y"],
            }
            for p in (binding.get("portals") or [])
        ],
        "status": binding["status"],
        "sourceType": binding["source_kind"],
        "pipiMapId": binding["pipi_map_id"],
        "rollbackRef": binding["rollback_ref"],
        "bindingId": binding["binding_id"],
        "bindingVersion": binding["binding_version"],
        "artPx": [image["natural_width"], image["natural_height"]],
        "artTiles": [int(scene_w), int(scene_h)],
    }


def build(frontend_root):
    bindings_doc = yaml.safe_load(open(os.path.join(REPO, "data", "yaml", "map_bindings.yaml"), encoding="utf-8"))
    maps_doc = yaml.safe_load(open(os.path.join(REPO, "data", "yaml", "map_list.yaml"), encoding="utf-8"))
    map_names = {int(m["map_id"]): m["name"] for m in maps_doc["maps"]}

    fallbacks = [
        b for b in bindings_doc["bindings"]
        if b.get("status") == FALLBACK_STATUS and b.get("source_kind") == FALLBACK_SOURCE
    ]
    fallbacks.sort(key=lambda b: int(b["internal_map_id"]))
    if not fallbacks:
        raise ValueError("map_bindings.yaml 裡沒有任何 fallback 綁定")

    tiles, scenes, lines = {}, {}, []
    for b in fallbacks:
        map_id = int(b["internal_map_id"])
        bounds = {k: int(b["bounds"][k]) for k in ("x0", "x1", "y0", "y1")}
        expected = map_names[map_id]
        if b["pipi_map_id"]:
            raise ValueError(f"map {map_id}: fallback 綁定不得有 pipi_map_id")
        # 場景圖檔案必須真的存在，且原始尺寸與綁定宣告一致（否則就是偷拉伸）。
        image_path = os.path.join(frontend_root, b["source_image"]["path"])
        if not os.path.exists(image_path):
            raise ValueError(f"map {map_id}: 找不到場景圖 {image_path}")
        real = jpeg_size(image_path)
        declared = (b["source_image"]["natural_width"], b["source_image"]["natural_height"])
        if real != declared:
            raise ValueError(f"map {map_id}: 場景圖實際 {real}，綁定宣告 {declared}")
        mirror = load_walk_mirror(map_id, bounds)
        tiles[map_id] = mirror
        scenes[map_id] = scene_entry(b, expected)
        if not (scenes[map_id]["coverage"]["x0"] <= b["spawn"]["x"] <= scenes[map_id]["coverage"]["x1"]
                and scenes[map_id]["coverage"]["y0"] <= b["spawn"]["y"] <= scenes[map_id]["coverage"]["y1"]):
            raise ValueError(f"map {map_id}: 出生點不在場景圖覆蓋範圍內")
        lines.append(mirror["sha256"])

    # 皮皮公開原生地形（v3/v4）的圖：只補 Whale 通行位元（小地圖 / 本地走路預測 / A* 尋路 /
    # 本地預檢）。已經有同圖 v2 fallback 鏡射的（53/63/72）不重複輸出——兩邊來源同一份 map/<id>.txt。
    # scene（bg 場景圖）不補：那些圖的畫面由 js/46-wb-pipi-terrain-config.js + js/47 負責。
    pilots = sorted(
        (b for b in bindings_doc["bindings"]
         if b.get("status") == PILOT_STATUS and b.get("source_kind") == PILOT_SOURCE),
        key=lambda b: int(b["internal_map_id"]),
    )
    pilot_tiles = {}
    for b in pilots:
        map_id = int(b["internal_map_id"])
        if map_id in tiles:
            continue
        bounds = {k: int(b["bounds"][k]) for k in ("x0", "x1", "y0", "y1")}
        pilot_tiles[map_id] = load_walk_mirror(map_id, bounds)
        tiles[map_id] = pilot_tiles[map_id]
        lines.append(pilot_tiles[map_id]["sha256"])

    digest = hashlib.sha256("\n".join(lines).encode()).hexdigest()
    out = []
    out.append("/* Auto-generated read-only fallback map mirror + binding registry. 勿手改。")
    out.append(" * Generator: L1JGO-Whale/tools/gen_wb_map_fallback.py（--check 可驗證是否同步）。")
    out.append(f" * Source of truth: L1JGO-Whale/data/yaml/map_bindings.yaml（mapping_version "
               f"{bindings_doc['mapping_version']}；本檔鏡射 status=fallback_candidate 的 "
               f"{len(fallbacks)} 筆 v2 fallback 綁定 = v3–v9 的回退點，另補 "
               f"{len(pilot_tiles)} 筆 status=pilot_import_candidate 圖的 Whale 通行位元）+ map/<id>.txt 通行位元。")
    out.append(" * 皮皮公開原生地形（mapping_version 3–9）的「呈現」由 js/46-wb-pipi-terrain-config.js + "
               "js/47-wb-pipi-terrain.js 負責；停用那兩個檔就回到本檔的 v2 Classic fallback 呈現（3 張圖）"
               "或 Whale 原生「此區域尚未提供地圖」（其餘圖）。")
    out.append(" * 本檔的 WB_MAP_TILES 一律是 Whale map/<id>.txt 的 bit0-1（walk_mask_source=whale_tiles）："
               "batch1 15 張圖的 pipi edges 與 Whale 走位位元有 3.2–6.9% 差異，"
               "batch3 24 張（v6）、batch4 7 張（v7）與 batch5 6 張（v8：304、25、26、27、303、450）與 batch6 map 4（v9：Mainland Aden，602 blocks；missing_tilesets=[1703]）也是 identical_except_check"
               "（綁定 pipi_terrain.edges_check=identical_except_check，CHECK），"
               "所以小地圖/走路預測/尋路/本地預檢都用 Whale 權威，不是皮皮地形縮圖。")
    out.append(" * 這些圖面是既有合法本機 Classic 逐區圖，不是皮皮原圖：")
    out.append(" *   source_type=legacy_local_classic_whale_fallback、status=fallback_candidate、pipi_map_id 空（CHECK）。")
    out.append(" * 場景圖只覆蓋地圖的一部分：bounds 是 Whale 權威邊界，coverage 是圖面真實覆蓋範圍，")
    out.append(" * 鏡頭依 cameraClamp 夾在整張內部地圖（map_bounds），圖外不偽造地形。")
    out.append(f" * tile_mirror_sha256={digest}")
    out.append(" * 不含任何美術素材；通行位元 bit 0-1、2 bits/格、4 格/byte（與 js/43-wb-map2005.js 同格式）。")
    out.append(" */")
    out.append("window.WB_MAP_TILES = window.WB_MAP_TILES || {};")
    for map_id in sorted(tiles):
        t = tiles[map_id]
        out.append(f"window.WB_MAP_TILES[{map_id}] = {{")
        out.append("  bounds: { x0: %d, x1: %d, y0: %d, y1: %d }," % (
            t["bounds"]["x0"], t["bounds"]["x1"], t["bounds"]["y0"], t["bounds"]["y1"]))
        out.append(f"  w: {t['w']}, h: {t['h']}, pack: {t['pack']},")
        out.append(f"  source: '{t['source']}',")
        out.append(f"  sha256: '{t['sha256']}',")
        out.append(f"  bits: '{t['bits']}'")
        out.append("};")
    out.append("")
    out.append("// js/38-whale-bridge-mode.js 會把 scenes 併進 WB_SCENES（已存在的 2005 基準不覆蓋）。")
    out.append("window.WB_MAP_BINDINGS = {")
    out.append(f"  mapping_version: {bindings_doc['mapping_version']},")
    out.append("  scenes: {")
    for map_id in sorted(scenes):
        out.append(f"    {map_id}: " + json.dumps(scenes[map_id], ensure_ascii=False) + ",")
    out.append("  }")
    out.append("};")
    return "\n".join(out) + "\n"


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--frontend-root", default=DEFAULT_FRONTEND)
    ap.add_argument("--check", action="store_true", help="只比對現有檔案，不一致 exit 1")
    args = ap.parse_args()

    content = build(args.frontend_root)
    target = os.path.join(args.frontend_root, OUT_REL)
    if args.check:
        if not os.path.exists(target):
            print(f"MISSING {target}", file=sys.stderr)
            return 1
        current = open(target, encoding="utf-8").read()
        if current != content:
            print(f"OUT OF DATE {target}", file=sys.stderr)
            return 1
        print(f"OK {target} ({len(content)} bytes)")
        return 0
    os.makedirs(os.path.dirname(target), exist_ok=True)
    with open(target, "w", encoding="utf-8") as fh:
        fh.write(content)
    print(f"wrote {target} ({len(content)} bytes)")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())

#!/usr/bin/env python3
"""產生前端皮皮原生地形設定（idle-lineage-class-3/js/46-wb-pipi-terrain-config.js）。

單一真實來源是 L1JGO-Whale 自己的資料：
  * data/yaml/map_bindings.yaml  → status=pilot_import_candidate / source_kind=pipi_public_native_terrain_v341
                                   的綁定（mapping_version 3–7）：bounds、blocks、投影常數、asset_base、
                                   zone/zone_spawn、授權標註、portal（Whale 本機 fallback）
  * data/yaml/map_list.yaml      → 地圖名稱與 bounds（權威，綁定不得與其不一致）

產出只含綁定數值（誰也不含）：不含任何皮皮圖檔、block JSON、tiles webp。
原始素材在本機 untracked 目錄（asset_base），由前端在瀏覽器裡自己讀 map.json / block JSON / tiles。

版本切片（與伺服端的 L1JGO_MAP_BINDING_VERSION 同一個旋鈕）：
  預設輸出所有 pilot_import_candidate 綁定（mapping_version 7 = 3 張 v3 試點 + 17 張 v4 batch1 +
  13 張 v5 batch2 + 39 張 v6 batch3 + 8 張 v7 batch4 = 80 張；map 304 裁定 hold 不入）.
  `--max-binding-version 3`（或環境變數 L1JGO_MAP_BINDING_VERSION=3）只輸出 binding_version <= 3
  → 前端回到「只有 3 張試點圖有皮皮地形」，其餘圖顯示 Whale 原生「此區域尚未提供地圖」；
  `--max-binding-version 4` 則只輸出 v3 + v4（20 圖，不含 batch2 的 13 張 v5）
  對齊伺服端同一環境變數切出來的綁定表（見 internal/data/mapbinding.go UpToVersion）。

用法：
  python3 tools/gen_wb_pipi_terrain_config.py                      # 寫出檔案
  python3 tools/gen_wb_pipi_terrain_config.py --check              # 只比對（不一致 exit 1）
  python3 tools/gen_wb_pipi_terrain_config.py --assets-root DIR    # 額外核對本機素材與綁定一致
  python3 tools/gen_wb_pipi_terrain_config.py --max-binding-version 3   # 只輸出 v3 以前（回退切片）
"""

import argparse
import hashlib
import json
import os
import sys

import yaml

HERE = os.path.dirname(os.path.abspath(__file__))
REPO = os.path.dirname(HERE)
DEFAULT_FRONTEND = os.path.join(os.path.dirname(REPO), "idle-lineage-class-3")
OUT_REL = os.path.join("js", "46-wb-pipi-terrain-config.js")

PILOT_STATUS = "pilot_import_candidate"
PILOT_SOURCE = "pipi_public_native_terrain_v341"


def block_key(bx, by):
    """block.json 檔名：pad4hex(bx+0x7e00) + pad4hex(by+0x7e00)（A2 COLLECT2-REPORT §4.1）。"""
    return "%04x%04x" % (bx + 0x7E00, by + 0x7E00)


def map_entry(binding, map_name):
    t = binding["pipi_terrain"]
    b = binding["bounds"]
    render = t.get("render_bounds") or b
    return {
        "bindingId": binding["binding_id"],
        "bindingVersion": int(binding["binding_version"]),
        "status": binding["status"],
        "sourceType": binding["source_kind"],
        "pipiMapId": str(binding["pipi_map_id"]),
        "name": map_name,
        "zone": t["zone"],
        "zoneSpawn": {"x": int(t["zone_spawn"]["x"]), "y": int(t["zone_spawn"]["y"])},
        "bounds": {k: int(b[k]) for k in ("x0", "x1", "y0", "y1")},
        # bounds 永遠是 Whale map_list bounds（伺服器走位/邊界權威）；renderBounds 是皮皮 map.json 自己的
        # 格網範圍（policy=equal_to_map_bounds 時與 bounds 相同）。兩者關係寫在 boundsPolicy。
        "renderBounds": {k: int(render[k]) for k in ("x0", "x1", "y0", "y1")},
        "boundsPolicy": t.get("bounds_policy") or "equal_to_map_bounds",
        "cells": [int(t["grid_cells"][0]), int(t["grid_cells"][1])],
        "blocks": [[int(p[0]), int(p[1])] for p in t["blocks"]],
        "blockCells": int(t["block_cells"]),
        "projection": t["projection"],
        "tileSize": int(t["tile_size"]),
        "cellPx": [int(t["cell_w"]), int(t["cell_h"])],
        "assetBase": t["asset_base"],
        "revision": str(t["revision"]),
        "tilesets": int(t["tileset_count"]),
        # 明確宣告的缺 atlas（來源端空檔，例如 map 4 的 1703）；前端/--assets-root 都據此 fail-closed，
        # 不得把缺的 atlas 當成已載入。
        "missingAtlases": [int(x) for x in (t.get("missing_tilesets") or [])],
        **({"atlasIntegrity": t["atlas_integrity"]} if t.get("atlas_integrity") else {}),
        **({"missingAtlasUses": int(t["missing_atlas_uses"])} if t.get("missing_atlas_uses") else {}),
        "edgesCheck": t["edges_check"],
        "cameraClamp": binding["camera_clamp"],
        "walkMaskSource": binding["walk_mask_source"],
        "portalsSource": binding["portals_source"],
        "npcPosSource": binding["npc_pos_source"],
        "license": t["license"],
        "spawn": {
            "x": int(binding["spawn"]["x"]),
            "y": int(binding["spawn"]["y"]),
            "heading": int(binding["spawn"]["heading"]),
        },
        "portals": [
            {
                "kind": p["kind"],
                "x": int(p["src_x"]),
                "y": int(p["src_y"]),
                "dstMapId": int(p["dst_map_id"]),
                "dstX": int(p["dst_x"]),
                "dstY": int(p["dst_y"]),
            }
            for p in (binding.get("portals") or [])
        ],
        "rollbackRef": binding["rollback_ref"],
    }


def build(frontend_root, max_binding_version=0):
    bindings_doc = yaml.safe_load(open(os.path.join(REPO, "data", "yaml", "map_bindings.yaml"), encoding="utf-8"))
    maps_doc = yaml.safe_load(open(os.path.join(REPO, "data", "yaml", "map_list.yaml"), encoding="utf-8"))
    map_names = {int(m["map_id"]): m["name"] for m in maps_doc["maps"]}

    pilots = {}
    for b in bindings_doc["bindings"]:
        if b.get("status") != PILOT_STATUS or b.get("source_kind") != PILOT_SOURCE:
            continue
        if max_binding_version and int(b["binding_version"]) > max_binding_version:
            continue
        map_id = int(b["internal_map_id"])
        if not b["pipi_map_id"]:
            raise ValueError(f"map {map_id}: pilot_import_candidate 必須有 pipi_map_id")
        if map_id in pilots and int(pilots[map_id]["binding_version"]) >= int(b["binding_version"]):
            continue
        pilots[map_id] = b
    if not pilots:
        raise ValueError("map_bindings.yaml 裡沒有任何皮皮原生地形試點綁定")

    entries = {}
    for map_id in sorted(pilots):
        b = pilots[map_id]
        e = map_entry(b, map_names[map_id])
        # 投影常數不得被改成「可拉伸」的形狀。
        if e["projection"] != "isometric" or e["cellPx"] != [2 * e["tileSize"], e["tileSize"]]:
            raise ValueError(f"map {map_id}: 投影常數不符（{e['projection']} {e['cellPx']}）")
        rb, bb, pol = e["renderBounds"], e["bounds"], e["boundsPolicy"]
        if e["cells"] != [rb["x1"] - rb["x0"] + 1, rb["y1"] - rb["y0"] + 1]:
            raise ValueError(f"map {map_id}: cells 與 renderBounds 不一致")
        if pol == "equal_to_map_bounds":
            if rb != bb:
                raise ValueError(f"map {map_id}: equal_to_map_bounds 但 renderBounds != bounds")
        elif pol == "pipi_render_within_map_bounds":
            if not (rb["x0"] >= bb["x0"] and rb["x1"] <= bb["x1"] and rb["y0"] >= bb["y0"] and rb["y1"] <= bb["y1"]):
                raise ValueError(f"map {map_id}: pipi_render_within_map_bounds 但 renderBounds 不在 bounds 内")
        elif pol == "pipi_render_covers_map_bounds":
            if not (rb["x0"] <= bb["x0"] and rb["x1"] >= bb["x1"] and rb["y0"] <= bb["y0"] and rb["y1"] >= bb["y1"]):
                raise ValueError(f"map {map_id}: pipi_render_covers_map_bounds 但 renderBounds 未覆蓋 bounds")
        else:
            raise ValueError(f"map {map_id}: 未知 bounds_policy {pol!r}")
        if e["license"] != "research_only_no_commercial_no_git":
            raise ValueError(f"map {map_id}: 授權標註必須是 research_only_no_commercial_no_git")
        entries[map_id] = e

    out = []
    out.append("/* Auto-generated pipi native-terrain pilot config. 勿手改。")
    out.append(" * Generator: L1JGO-Whale/tools/gen_wb_pipi_terrain_config.py（--check 可驗證是否同步）。")
    slice_note = f"；本檔只收 binding_version <= {max_binding_version}（回退切片）" if max_binding_version else ""
    out.append(f" * Source of truth: L1JGO-Whale/data/yaml/map_bindings.yaml mapping_version "
               f"{bindings_doc['mapping_version']}（pilot_import_candidate {len(entries)} 筆{slice_note}）。")
    out.append(" * 這裡只有綁定數值，沒有任何皮皮圖檔：map.json / block JSON / tiles/*.webp 在本機")
    out.append(" * untracked 目錄（assetBase，預設 research/pipi-native-terrain-v341/），不進 Git、不部署。")
    out.append(" * 授權：revision 3.4.341 圖集原著作為 NCSoft；皮皮站方僅個人研究/教學、禁商業 →")
    out.append(" *      license=research_only_no_commercial_no_git（只本機研究環境）。")
    out.append(" * 碰撞/傳送/存檔權威仍是 Whale：walkMaskSource=whale_tiles、portalsSource=whale_local_fallback、")
    out.append(" * npcPosSource=whale_spawn_list（皮皮 portal/NPC 座標仍 CHECK）。")
    out.append(" */")
    out.append("window.WB_PIPI_TERRAIN_CONFIG = {")
    out.append(f"  mappingVersion: {bindings_doc['mapping_version']},")
    out.append("  revision: '%s'," % entries[sorted(entries)[0]]["revision"])
    out.append("  maps: {")
    for map_id in sorted(entries):
        out.append("    %d: %s," % (map_id, json.dumps(entries[map_id], ensure_ascii=False)))
    out.append("  }")
    out.append("};")
    return "\n".join(out) + "\n"


def check_assets(assets_root, entries):
    """本機素材 ↔ 綁定一致性（manifest binding）：map.json 的 id/bounds/blocks 必須逐值相同，
    且每個 block 檔存在、每張用到的 tileset 檔存在。回傳 (problems, stats)。
    目錄佈局與 A 的 work/A/round2/assets 相同：maps/<mapId>/map.json、maps/<mapId>/<blockKey>.json、
    tiles/<atlasId>.webp。"""
    problems, stats = [], {}
    for map_id, e in sorted(entries.items()):
        mdir = os.path.join(assets_root, "maps", str(map_id))
        mj_path = os.path.join(mdir, "map.json")
        if not os.path.exists(mj_path):
            problems.append(f"map {map_id}: 缺 {mj_path}")
            continue
        mj = json.load(open(mj_path, encoding="utf-8"))
        if int(mj.get("id", -1)) != int(e["pipiMapId"]):
            problems.append(f"map {map_id}: map.json id={mj.get('id')} != pipi_map_id {e['pipiMapId']}")
        got_bounds = [int(mj["x0"]), int(mj["y0"]), int(mj["x1"]), int(mj["y1"])]
        want_bounds = [e["renderBounds"]["x0"], e["renderBounds"]["y0"],
                       e["renderBounds"]["x1"], e["renderBounds"]["y1"]]
        if got_bounds != want_bounds:
            problems.append(f"map {map_id}: map.json bounds {got_bounds} != renderBounds {want_bounds}")
        if [int(mj["x1"]) - int(mj["x0"]) + 1, int(mj["y1"]) - int(mj["y0"]) + 1] != e["cells"]:
            problems.append(f"map {map_id}: map.json 格數 != 綁定 cells {e['cells']}")
        got_blocks = sorted([[int(b[0]), int(b[1])] for b in mj["blocks"]])
        want_blocks = sorted(e["blocks"])
        if got_blocks != want_blocks:
            problems.append(f"map {map_id}: map.json blocks({len(got_blocks)}) != 綁定 blocks({len(want_blocks)})")
        tilesets = set()
        codes = 0
        missing_uses = {}
        declared_missing = set(int(x) for x in (e.get("missingAtlases") or []))
        for bx, by in want_blocks:
            bpath = os.path.join(mdir, block_key(bx, by) + ".json")
            if not os.path.exists(bpath):
                problems.append(f"map {map_id}: 缺 block {os.path.basename(bpath)}")
                continue
            blk = json.load(open(bpath, encoding="utf-8"))
            for c in blk.get("floor", []):
                tilesets.add(c // 256)
                if c // 256 in declared_missing:
                    missing_uses[c // 256] = missing_uses.get(c // 256, 0) + 1
                codes += 1
            for rec in blk.get("decor", []):
                tilesets.add(rec[2] // 256)
                if rec[2] // 256 in declared_missing:
                    missing_uses[rec[2] // 256] = missing_uses.get(rec[2] // 256, 0) + 1
                codes += 1
            for rec in blk.get("objects", []):
                tilesets.add(rec[3] // 256)
                if rec[3] // 256 in declared_missing:
                    missing_uses[rec[3] // 256] = missing_uses.get(rec[3] // 256, 0) + 1
                codes += 1
        # fail-closed：缺的 atlas 必須逐一在 missing_tilesets 明確宣告；未宣告的缺檔仍是 error。
        # 其餘 atlas 必須存在且是合法非空 WebP（RIFF....WEBP）。
        missing = [t for t in sorted(tilesets) if not os.path.exists(os.path.join(assets_root, "tiles", f"{t}.webp"))]
        undeclared = [t for t in missing if t not in declared_missing]
        if undeclared:
            problems.append(f"map {map_id}: 缺 {len(undeclared)} 張未宣告的 tileset（例：{undeclared[:5]}）")
        present_declared = [t for t in sorted(declared_missing) if os.path.exists(os.path.join(assets_root, "tiles", f"{t}.webp"))]
        if present_declared:
            problems.append(f"map {map_id}: 宣告 missing_tilesets 但檔案存在（{present_declared[:5]}）")
        unused_declared = [t for t in sorted(declared_missing) if t not in tilesets]
        if unused_declared:
            problems.append(f"map {map_id}: missing_tilesets 宣告了未使用的 atlas（{unused_declared[:5]}）")
        if declared_missing:
            if e.get("atlasIntegrity") != "partial_missing_atlas":
                problems.append(f"map {map_id}: 有 missing_tilesets 但 atlas_integrity != partial_missing_atlas")
            got_uses = sum(missing_uses.values())
            if got_uses != int(e.get("missingAtlasUses") or 0):
                problems.append(f"map {map_id}: 缺 atlas 使用次數 {got_uses} != missing_atlas_uses {e.get('missingAtlasUses')}")
        for t in sorted(tilesets):
            if t in declared_missing:
                continue
            p = os.path.join(assets_root, "tiles", f"{t}.webp")
            if not os.path.exists(p):
                continue
            with open(p, "rb") as fh:
                head = fh.read(12)
            if len(head) < 12 or head[:4] != b"RIFF" or head[8:12] != b"WEBP":
                problems.append(f"map {map_id}: tiles/{t}.webp 不是合法 WebP")
        if len(tilesets) != e["tilesets"]:
            problems.append(f"map {map_id}: block 內用到的 tileset 數 {len(tilesets)} != 綁定 tileset_count {e['tilesets']}")
        stats[map_id] = {"blocks": len(want_blocks), "tilesets": len(tilesets), "codes": codes,
                         "missing_tilesets": sorted(declared_missing), "missing_atlas_uses": sum(missing_uses.values())}
    return problems, stats


def max_binding_version_from(args):
    """--max-binding-version 優先；沒給就看環境變數 L1JGO_MAP_BINDING_VERSION（與伺服端同一旋鈕）。"""
    raw = args.max_binding_version or os.environ.get("L1JGO_MAP_BINDING_VERSION", "")
    return int(raw) if raw else 0


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--frontend-root", default=DEFAULT_FRONTEND)
    ap.add_argument("--check", action="store_true", help="只比對現有檔案，不一致 exit 1")
    ap.add_argument("--assets-root", default="", help="本機 untracked 素材根目錄（額外核對 map.json/blocks/tiles）")
    ap.add_argument("--max-binding-version", default="",
                    help="只用 binding_version <= N 的綁定（回退切片；預設全部）")
    args = ap.parse_args()

    maxv = max_binding_version_from(args)
    content = build(args.frontend_root, maxv)
    target = os.path.join(args.frontend_root, OUT_REL)
    if args.check:
        if not os.path.exists(target):
            print(f"MISSING {target}", file=sys.stderr)
            return 1
        if open(target, encoding="utf-8").read() != content:
            print(f"OUT OF DATE {target}", file=sys.stderr)
            return 1
        print(f"OK {target} ({len(content)} bytes)")
    else:
        os.makedirs(os.path.dirname(target), exist_ok=True)
        with open(target, "w", encoding="utf-8") as fh:
            fh.write(content)
        print(f"wrote {target} ({len(content)} bytes)")

    if args.assets_root:
        # 直接重算 entries（不解析 JS 產出）後核對本機素材。
        bindings_doc = yaml.safe_load(open(os.path.join(REPO, "data", "yaml", "map_bindings.yaml"), encoding="utf-8"))
        maps_doc = yaml.safe_load(open(os.path.join(REPO, "data", "yaml", "map_list.yaml"), encoding="utf-8"))
        names = {int(m["map_id"]): m["name"] for m in maps_doc["maps"]}
        entries = {int(b["internal_map_id"]): map_entry(b, names[int(b["internal_map_id"])])
                   for b in bindings_doc["bindings"]
                   if b.get("status") == PILOT_STATUS and b.get("source_kind") == PILOT_SOURCE
                   and not (maxv and int(b["binding_version"]) > maxv)}
        problems, stats = check_assets(args.assets_root, entries)
        if problems:
            print("ASSET CHECK FAILED:", file=sys.stderr)
            for p in problems:
                print("  - " + p, file=sys.stderr)
            return 1
        print("ASSET CHECK OK: " + json.dumps(stats, ensure_ascii=False))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())

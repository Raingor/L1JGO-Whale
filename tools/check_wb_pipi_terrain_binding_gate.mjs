#!/usr/bin/env node
// 皮皮地形「伺服器綁定閘門」檢查（js/47 handles()/serverConfirms()）。
//
// 目的：L1JGO_MAP_BINDING_VERSION 切片回退（v4→v3/v2/v1）時，前端不得再畫伺服器沒啟用的
// 皮皮地形（D batch1 FAIL 1）。js/47 的 handles(mapId) 只有在「伺服器回報的 mapBinding 與
// js/46 這張圖的條目一致」時才為 true；沒有回報/版本不符 → false（不載入也不畫）。
//
// 用法：node tools/check_wb_pipi_terrain_binding_gate.mjs
import fs from 'node:fs';
import path from 'node:path';
import vm from 'node:vm';

const here = path.dirname(new URL(import.meta.url).pathname);
const idleDir = path.resolve(here, '../../idle-lineage-class-3');

function loadIdle(files) {
  const sandbox = { console };
  sandbox.window = sandbox;
  sandbox.document = {
    getElementById: () => null,
    createElement: () => ({ style: {}, getContext: () => null }),
  };
  sandbox.Image = function Image() { this.style = {}; };
  sandbox.fetch = () => Promise.reject(new Error('check script: fetch not available'));
  vm.createContext(sandbox);
  for (const f of files) {
    vm.runInContext(fs.readFileSync(path.join(idleDir, f), 'utf8'), sandbox, { filename: f });
  }
  return sandbox;
}

const failures = [];
function check(name, got, want) {
  const ok = got === want;
  if (!ok) failures.push(`${name}: got ${JSON.stringify(got)} want ${JSON.stringify(want)}`);
  console.log(`${ok ? 'ok  ' : 'FAIL'} ${name} = ${JSON.stringify(got)}`);
}

const win = loadIdle(['js/46-wb-pipi-terrain-config.js', 'js/47-wb-pipi-terrain.js']);
const CFG = win.WB_PIPI_TERRAIN_CONFIG;
const T = win.WB_PIPI_TERRAIN;
if (!T || !T.handles || !T.serverConfirms) {
  console.error('FAIL js/47 WB_PIPI_TERRAIN.handles/serverConfirms not exported');
  process.exit(1);
}
// js/38 會把伺服器回報的綁定放在這裡；這裡直接模擬它。
win.__whaleMode = { mapId: 0, mapBindings: {} };

const bind = (mapId, entry) => { win.__whaleMode.mapBindings[String(mapId)] = entry; };
const cfgOf = (mapId) => CFG.maps[String(mapId)];
const serverEntry = (mapId, over) => Object.assign({
  bindingId: cfgOf(mapId).bindingId,
  bindingVersion: cfgOf(mapId).bindingVersion,
  sourceType: cfgOf(mapId).sourceType,
  pipiMapId: cfgOf(mapId).pipiMapId,
}, over || {});

console.log('--- server 未回報任何綁定（fail-closed） ---');
check('handles(20) no report', T.handles(20), false);
check('handles(53) no report', T.handles(53), false);
check('state(20) no report', T.state(20), null);

console.log('--- server v4：17 張 batch1 圖抽樣 + 3 張 v3 試點 ---');
for (const id of [20, 46, 61, 81, 53, 63, 72]) bind(id, serverEntry(id));
for (const id of [20, 46, 61, 81, 53, 63, 72]) check(`handles(${id}) server v4`, T.handles(id), true);
check('handles(2005) untouched', T.handles(2005), false);

console.log('--- server 切片到 v3：20/46 沒有綁定 → 不畫；53/63/72 仍是 v3 → 照常 ---');
for (const id of [20, 46, 61, 81]) delete win.__whaleMode.mapBindings[String(id)];
check('handles(20) server v3', T.handles(20), false);
check('handles(46) server v3', T.handles(46), false);
check('handles(61) server v3', T.handles(61), false);
check('handles(81) server v3', T.handles(81), false);
check('handles(53) server v3', T.handles(53), true);
check('handles(63) server v3', T.handles(63), true);
check('handles(72) server v3', T.handles(72), true);
check('state(20) server v3', T.state(20), null);

console.log('--- server 切片到 v2：53 回報 v2 fallback（≠ js/46 的 v3）→ 不畫 v3/v4 地形 ---');
bind(53, { bindingId: 'b-53-legacy-fallback-0002', bindingVersion: 2, sourceType: 'legacy_local_classic_whale_fallback', pipiMapId: '' });
check('handles(53) server v2', T.handles(53), false);

console.log('--- 不一致的綁定一律不畫（bindingId / version / sourceType / pipiMapId） ---');
bind(61, serverEntry(61, { bindingId: 'b-61-something-else-0004' }));
check('handles(61) wrong bindingId', T.handles(61), false);
bind(61, serverEntry(61, { bindingVersion: 3 }));
check('handles(61) wrong version', T.handles(61), false);
bind(61, serverEntry(61, { sourceType: 'legacy_local_classic_whale_fallback' }));
check('handles(61) wrong sourceType', T.handles(61), false);
bind(61, serverEntry(61, { pipiMapId: '99' }));
check('handles(61) wrong pipiMapId', T.handles(61), false);
bind(61, serverEntry(61));
check('handles(61) restored', T.handles(61), true);

console.log('--- 手動回退旗標仍有效（WB_PIPI_TERRAIN_DISABLED=true） ---');
win.WB_PIPI_TERRAIN_DISABLED = true;
check('handles(61) disabled flag', T.handles(61), false);
check('handles(53) disabled flag', T.handles(53), false);
win.WB_PIPI_TERRAIN_DISABLED = false;
check('handles(61) flag off again', T.handles(61), true);

if (failures.length) {
  console.error(`\nFAILED ${failures.length}:`);
  for (const f of failures) console.error('  ' + f);
  process.exit(1);
}
console.log('\nOK 皮皮地形綁定閘門（server 未回報/不符/切片回退 → 不畫）');

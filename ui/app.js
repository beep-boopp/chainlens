/* ═══════════════════════════════════════════════════════════════
   Chain Lens — app.js
   Vanilla JS only. No build tools, no npm.
   ═══════════════════════════════════════════════════════════════ */

'use strict';

/* ── Sample fixture (P2WPKH → P2WPKH + P2TR) ───────────────── */
const SAMPLE_FIXTURE = {
  "network": "mainnet",
  "raw_tx": "0200000000010122222222222222222222222222222222222222222222222222222222222222220100000000feffffff02102700000000000016001403030303030303030303030303030303030303038813000000000000225120040404040404040404040404040404040404040404040404040404040404040402471e5180f383a5dcf31ae239e5999f8e6bc8928cd7bbc6c47dc0c596703d009d141c49d1197302d0e4af7dad5035654059faffed5bce60ffbe83a313b957168e894a497524e0a5b421b7934f06d9b55e5d766c1766e4958d7fde1d6c81cdc0dd99e07d65ea8642d86b9000000000",
  "prevouts": [
    {
      "txid": "2222222222222222222222222222222222222222222222222222222222222222",
      "vout": 1,
      "value_sats": 20000,
      "script_pubkey_hex": "00140505050505050505050505050505050505050505"
    }
  ]
};

/* ── DOM references ─────────────────────────────────────────── */
const $ = id => document.getElementById(id);
const $q = sel => document.querySelector(sel);

const tabTx     = $('tab-tx');
const tabBlock  = $('tab-block');
const btnTabs   = document.querySelectorAll('.tab-btn');
const loading   = $('loading');
const errBanner = $('error-banner');
const errCode   = $('error-code');
const errMsg    = $('error-message');
const resultsTx    = $('results-tx');
const resultsBlock = $('results-block');
const tooltip   = $('tooltip');

/* ── Tab switching ──────────────────────────────────────────── */
btnTabs.forEach(btn => {
  btn.addEventListener('click', () => {
    btnTabs.forEach(b => b.classList.remove('active'));
    btn.classList.add('active');
    const target = btn.dataset.tab;
    tabTx.classList.toggle('hidden', target !== 'tx');
    tabBlock.classList.toggle('hidden', target !== 'block');
  });
});

/* ── Sample loader ──────────────────────────────────────────── */
$('btn-sample').addEventListener('click', () => {
  $('fixture-input').value = JSON.stringify(SAMPLE_FIXTURE, null, 2);
});

/* ── Tooltip logic ──────────────────────────────────────────── */
document.addEventListener('mouseover', e => {
  const anchor = e.target.closest('.tooltip-anchor');
  if (!anchor) return;
  tooltip.textContent = anchor.dataset.tip;
  tooltip.classList.remove('hidden');
  positionTooltip(e);
});
document.addEventListener('mousemove', e => {
  if (!tooltip.classList.contains('hidden')) positionTooltip(e);
});
document.addEventListener('mouseout', e => {
  if (e.target.closest('.tooltip-anchor')) tooltip.classList.add('hidden');
});
function positionTooltip(e) {
  const x = Math.min(e.clientX + 14, window.innerWidth - 300);
  const y = e.clientY - tooltip.offsetHeight - 10;
  tooltip.style.left = x + 'px';
  tooltip.style.top  = Math.max(y, 6) + 'px';
}

/* ── Analyze transaction ────────────────────────────────────── */
$('btn-analyze').addEventListener('click', async () => {
  const raw = $('fixture-input').value.trim();
  if (!raw) { showError('EMPTY_INPUT', 'Please paste a fixture JSON first.'); return; }
  let fixture;
  try { fixture = JSON.parse(raw); } catch(e) {
    showError('INVALID_JSON', 'Could not parse JSON: ' + e.message); return;
  }
  setLoading(true);
  try {
    const res = await fetch('/api/analyze', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(fixture)
    });
    const data = await res.json();
    setLoading(false);
    if (!data.ok) { showError(data.error.code, data.error.message); return; }
    clearError();
    renderTx(data);
  } catch(e) {
    setLoading(false);
    showError('NETWORK_ERROR', e.message);
  }
});

/* ── Analyze block ──────────────────────────────────────────── */
$('btn-analyze-block').addEventListener('click', async () => {
  const blk = $('blk-file').files[0];
  const rev = $('rev-file').files[0];
  const xor = $('xor-file').files[0];
  if (!blk || !rev || !xor) {
    showError('MISSING_FILES', 'Please select all three files: blk*.dat, rev*.dat, xor.dat'); return;
  }
  const fd = new FormData();
  fd.append('blk', blk);
  fd.append('rev', rev);
  fd.append('xor', xor);
  setLoading(true);
  try {
    const res = await fetch('/api/analyze-block', { method: 'POST', body: fd });
    const data = await res.json();
    setLoading(false);
    if (!data.ok) { showError(data.error.code, data.error.message); return; }
    clearError();
    renderBlock(data);
  } catch(e) {
    setLoading(false);
    showError('NETWORK_ERROR', e.message);
  }
});

/* ── UI state helpers ───────────────────────────────────────── */
function setLoading(on) {
  loading.classList.toggle('hidden', !on);
  resultsTx.classList.add('hidden');
  resultsBlock.classList.add('hidden');
}
function showError(code, message) {
  errCode.textContent = code;
  errMsg.textContent  = message;
  errBanner.classList.remove('hidden');
}
function clearError() {
  errBanner.classList.add('hidden');
}

/* ════════════════════════════════════════════════════════════════
   TRANSACTION RENDERING
   ════════════════════════════════════════════════════════════════ */
function renderTx(d) {
  resultsTx.classList.remove('hidden');
  resultsBlock.classList.add('hidden');

  renderStory(d);
  renderStatsTx(d);
  renderWarnings(d.warnings, $('warnings-container'));
  renderFlow(d);
  renderInputs(d);
  renderOutputs(d);
  renderSegwitSavings(d);
  renderTechDetails(d);
}

/* ── Story card ─────────────────────────────────────────────── */
function renderStory(d) {
  const el = $('story-card');
  const btcIn  = satsToDisplay(d.total_input_sats);
  const btcOut = satsToDisplay(d.total_output_sats);
  const feeSats = d.fee_sats.toLocaleString();

  const locktimeStr = (() => {
    if (d.locktime_type === 'none') return '';
    if (d.locktime_type === 'block_height')
      return ` It cannot be mined before <span class="hi">block ${d.locktime_value.toLocaleString()}</span>.`;
    const date = new Date(d.locktime_value * 1000).toUTCString();
    return ` It is time-locked until <span class="hi">${date}</span>.`;
  })();

  const rbfNote = d.rbf_signaling
    ? `<p>⚠️ This transaction signals <strong>RBF</strong> — the sender can replace it with a higher-fee version before it confirms. Think of it as a "replaceable reservation" in the mempool.</p>`
    : '';

  const segwitNote = d.segwit
    ? `Uses the <span class="hi">SegWit</span> format, which moves signature data off the main transaction body — saving block space and reducing fees.`
    : `Uses the <span class="lo">legacy</span> transaction format.`;

  el.innerHTML = `
    <h2>What happened?</h2>
    <p>
      This Bitcoin transaction moved <span class="hi">${btcIn}</span> from
      <span class="hi">${d.vin.length} input${d.vin.length > 1 ? 's' : ''}</span> and created
      <span class="hi">${d.vout.length} output${d.vout.length > 1 ? 's' : ''}</span>
      (${btcOut} in total outputs).
      The miner collected a fee of <span class="hi">${feeSats} sats</span>
      (${d.fee_rate_sat_vb} sat/vByte).${locktimeStr}
    </p>
    <p>${segwitNote} Version: <span class="hi">${d.version}</span>. Size: <span class="hi">${d.vbytes} vBytes</span>.</p>
    ${rbfNote}
  `;
}

/* ── Stats ribbon ───────────────────────────────────────────── */
function renderStatsTx(d) {
  const ribbon = $('stats-ribbon');
  ribbon.innerHTML = '';
  const tiles = [
    { label: 'TXID',        value: shortenHex(d.txid), cls: 'mono', copy: d.txid },
    { label: 'Fee',         value: d.fee_sats.toLocaleString() + ' sats' },
    { label: 'Fee Rate',    value: d.fee_rate_sat_vb + ' sat/vB' },
    { label: 'vBytes',      value: d.vbytes.toLocaleString() },
    { label: 'Weight',      value: d.weight.toLocaleString() + ' wu' },
    { label: 'Inputs',      value: d.vin.length },
    { label: 'Outputs',     value: d.vout.length },
    { label: 'Locktime',    value: locktimeLabel(d) },
  ];
  tiles.forEach(t => {
    const tile = document.createElement('div');
    tile.className = 'stat-tile';
    tile.innerHTML = `
      <span class="stat-value ${t.cls||''}">${t.value}${t.copy ? `<button class="copy-btn" title="Copy" data-copy="${t.copy}">&#128203;</button>` : ''}</span>
      <span class="stat-label">${t.label}</span>
    `;
    ribbon.appendChild(tile);
  });
  // copy button handler
  ribbon.querySelectorAll('.copy-btn').forEach(btn => {
    btn.addEventListener('click', () => {
      navigator.clipboard.writeText(btn.dataset.copy).catch(() => {});
      btn.textContent = '✓';
      setTimeout(() => btn.innerHTML = '&#128203;', 1200);
    });
  });
  $('input-count').textContent = d.vin.length;
  $('output-count').textContent = d.vout.length;
}

/* ── Warnings ───────────────────────────────────────────────── */
const WARNING_META = {
  HIGH_FEE:             { cls: 'warn-high', icon: '🚨', title: 'High Fee', desc: 'The fee is unusually high — either extremely large in absolute sats or over 200 sat/vByte.' },
  DUST_OUTPUT:          { cls: 'warn-med',  icon: '⚠️', title: 'Dust Output', desc: 'At least one output is below the 546-satoshi dust threshold and may be ignored by wallets.' },
  UNKNOWN_OUTPUT_SCRIPT:{ cls: 'warn-low',  icon: 'ℹ️', title: 'Unknown Script Type', desc: 'An output uses a script pattern not recognised as any standard Bitcoin output type.' },
  RBF_SIGNALING:        { cls: 'warn-med',  icon: '↺',  title: 'Replace-By-Fee (RBF)', desc: 'This transaction signals it can be replaced by a version with a higher fee, before it confirms.' },
};
function renderWarnings(warnings, container) {
  container.innerHTML = '';
  if (!warnings || warnings.length === 0) return;
  const wrap = document.createElement('div');
  wrap.className = 'warnings-container';
  warnings.forEach(w => {
    const m = WARNING_META[w.code] || { cls: 'warn-low', icon: 'ℹ️', title: w.code, desc: '' };
    const el = document.createElement('div');
    el.className = `warning-banner ${m.cls}`;
    el.innerHTML = `<span class="warn-icon">${m.icon}</span><div><div class="warn-title">${m.title}</div><div class="warn-desc">${m.desc}</div></div>`;
    wrap.appendChild(el);
  });
  container.appendChild(wrap);
}

/* ── Value flow diagram ─────────────────────────────────────── */
function renderFlow(d) {
  const container = $('flow-diagram');
  container.innerHTML = '';

  const totalIn = d.total_input_sats;
  if (totalIn === 0) { container.textContent = 'No value flow data.'; return; }

  const MIN_BAR_PCT = 3; // minimum bar height as % of total so tiny bars are visible

  function makeBars(items, isInput) {
    const col = document.createElement('div');
    col.className = 'flow-col';
    items.forEach(item => {
      const pct = Math.max(MIN_BAR_PCT, (item.value / totalIn) * 100);
      const bar = document.createElement('div');
      const cls = isInput ? 'st-input' : (item.cls || 'st-unknown');
      bar.className = `flow-bar ${cls}`;
      bar.style.flex = `${pct} 0 0`;
      bar.title = `${item.label}\n${item.value.toLocaleString()} sats`;
      bar.innerHTML = `
        <span class="bar-label">${item.label}</span>
        <span class="bar-sats">${formatSats(item.value)}</span>
      `;
      col.appendChild(bar);
    });
    return col;
  }

  // Build input items
  const inputItems = d.vin.map((v, i) => ({
    label: v.address ? shortenAddr(v.address) : `Input ${i}`,
    value: v.prevout.value_sats,
    cls: scriptTypeFlowClass(v.script_type),
  }));

  // Build output items (+ fee)
  const outputItems = d.vout.map((v, i) => ({
    label: v.address ? shortenAddr(v.address) : (v.script_type === 'op_return' ? 'OP_RETURN' : `Output ${i}`),
    value: v.value_sats,
    cls: scriptTypeFlowClass(v.script_type),
  }));
  if (d.fee_sats > 0) {
    outputItems.push({ label: 'Miner Fee', value: d.fee_sats, cls: 'st-fee' });
  }

  const wrap = document.createElement('div');
  wrap.className = 'flow-wrap';

  const inCol   = makeBars(inputItems, true);
  const outCol  = makeBars(outputItems, false);

  const center = document.createElement('div');
  center.className = 'flow-center';
  center.innerHTML = `
    <span style="font-size:.8rem;color:var(--text-dim)">&#9658;</span>
    <div class="flow-tx-box">
      <div class="fee-label">miner fee</div>
      <div class="fee-val">${d.fee_sats.toLocaleString()} sats</div>
    </div>
    <span style="font-size:.8rem;color:var(--text-dim)">&#9658;</span>
  `;

  wrap.appendChild(inCol);
  wrap.appendChild(center);
  wrap.appendChild(outCol);
  container.appendChild(wrap);
}

/* ── Inputs ─────────────────────────────────────────────────── */
function renderInputs(d) {
  const list = $('inputs-list');
  list.innerHTML = '';
  d.vin.forEach((v, i) => {
    const item = makeIoItem({
      index: i,
      type: v.script_type,
      address: v.address,
      sats: v.prevout.value_sats,
      isInput: true,
      fields: buildInputFields(v),
    });
    list.appendChild(item);
  });
}

function buildInputFields(v) {
  const fields = [];
  fields.push({ key: 'Spending TXID', val: v.txid, mono: true });
  fields.push({ key: 'Output index (vout)', val: v.vout });
  fields.push({ key: 'Value in', val: v.prevout.value_sats.toLocaleString() + ' sats', prominent: true });
  fields.push({ key: 'Script type', val: v.script_type });
  fields.push({ key: 'Sequence', val: '0x' + v.sequence.toString(16).padStart(8, '0'), mono: true });

  // Relative timelock
  const rtl = v.relative_timelock;
  if (rtl.enabled) {
    const rtlStr = rtl.type === 'blocks'
      ? `${rtl.value} block${rtl.value !== 1 ? 's' : ''}`
      : `${rtl.value} seconds (~${(rtl.value / 512).toFixed(1)} × 512s units)`;
    fields.push({ key: 'Relative timelock', val: rtlStr, badge: 'lock-block' });
  } else {
    fields.push({ key: 'Relative timelock', val: 'Disabled' });
  }

  if (v.script_sig_hex) {
    fields.push({ key: 'ScriptSig (hex)', val: v.script_sig_hex || '(empty)', mono: true });
    if (v.script_asm) fields.push({ key: 'ScriptSig (ASM)', val: v.script_asm, mono: true });
  }

  if (v.witness && v.witness.length > 0) {
    fields.push({ key: `Witness (${v.witness.length} items)`, val: v.witness, isList: true });
    if (v.witness_script_asm) fields.push({ key: 'Witness script ASM', val: v.witness_script_asm, mono: true });
  }

  return fields;
}

/* ── Outputs ────────────────────────────────────────────────── */
function renderOutputs(d) {
  const list = $('outputs-list');
  list.innerHTML = '';
  d.vout.forEach((v, i) => {
    const item = makeIoItem({
      index: i,
      type: v.script_type,
      address: v.address,
      sats: v.value_sats,
      isInput: false,
      fields: buildOutputFields(v),
    });
    list.appendChild(item);
  });
}

function buildOutputFields(v) {
  const fields = [];
  fields.push({ key: 'Value', val: v.value_sats.toLocaleString() + ' sats', prominent: true });
  if (v.address) fields.push({ key: 'Address', val: v.address, mono: true });
  fields.push({ key: 'Script type', val: v.script_type });
  fields.push({ key: 'ScriptPubKey (hex)', val: v.script_pubkey_hex, mono: true });
  if (v.script_asm) fields.push({ key: 'ScriptPubKey (ASM)', val: v.script_asm, mono: true });
  if (v.script_type === 'op_return') {
    fields.push({ key: 'OP_RETURN data (hex)', val: v.op_return_data_hex || '(empty)', mono: true });
    if (v.op_return_data_utf8) fields.push({ key: 'OP_RETURN data (text)', val: v.op_return_data_utf8 });
    fields.push({ key: 'Protocol', val: v.op_return_protocol });
  }
  return fields;
}

/* ── IO item builder ────────────────────────────────────────── */
function makeIoItem({ index, type, address, sats, isInput, fields }) {
  const item = document.createElement('div');
  item.className = 'io-item';

  const displayAddr = address ? shortenAddr(address) : (type === 'op_return' ? 'OP_RETURN data' : 'No address');

  const header = document.createElement('div');
  header.className = 'io-header';
  header.innerHTML = `
    <span class="io-index">#${index}</span>
    <span class="io-addr">${displayAddr}</span>
    <span class="io-type-badge ${badgeClass(type)}">${friendlyScriptType(type)}</span>
    <span class="io-sats">${formatSats(sats)}</span>
    <span class="io-chevron">&#9660;</span>
  `;

  const body = document.createElement('div');
  body.className = 'io-body';

  fields.forEach(f => {
    const row = document.createElement('div');
    row.className = 'io-field';
    const key = document.createElement('span');
    key.className = 'io-field-key';
    key.textContent = f.key;

    const val = document.createElement('span');
    val.className = 'io-field-val' + (f.prominent ? ' prominent' : '') + (f.mono ? ' mono' : '');

    if (f.isList && Array.isArray(f.val)) {
      const ul = document.createElement('ul');
      ul.className = 'witness-list';
      f.val.forEach((witem, wi) => {
        const li = document.createElement('li');
        li.textContent = `[${wi}] ` + (witem || '(empty)');
        ul.appendChild(li);
      });
      val.appendChild(ul);
    } else if (f.badge) {
      val.innerHTML = `<span class="lock-badge ${f.badge}">${f.val}</span>`;
    } else {
      val.textContent = f.val;
    }

    row.appendChild(key);
    row.appendChild(val);
    body.appendChild(row);
  });

  header.addEventListener('click', () => {
    item.classList.toggle('open');
  });

  item.appendChild(header);
  item.appendChild(body);
  return item;
}

/* ── SegWit savings ─────────────────────────────────────────── */
function renderSegwitSavings(d) {
  const card = $('segwit-card');
  if (!d.segwit_savings) { card.classList.add('hidden'); return; }
  card.classList.remove('hidden');

  const s = d.segwit_savings;
  const actualPct    = (s.weight_actual / s.weight_if_legacy) * 100;
  const nonWitFrac   = (s.non_witness_bytes / s.total_bytes) * 100;
  const witFrac      = (s.witness_bytes / s.total_bytes) * 100;

  $('segwit-diagram').innerHTML = `
    <div class="segwit-compare">
      <div class="sw-col">
        <div class="sw-label">Actual (SegWit) — ${s.weight_actual} wu</div>
        <div class="sw-bar-wrap">
          <div class="sw-bar-inner">
            <div class="sw-non-wit" style="flex:${nonWitFrac}"></div>
            <div class="sw-wit"     style="flex:${witFrac}"></div>
          </div>
          <div class="sw-bar-text">${s.weight_actual} wu</div>
        </div>
        <div class="sw-detail">
          Non-witness: <strong style="color:var(--accent2)">${s.non_witness_bytes} B</strong> ×4 = ${s.non_witness_bytes*4} wu<br>
          Witness:     <strong style="color:rgba(59,130,246,.6)">${s.witness_bytes} B</strong> ×1 = ${s.witness_bytes} wu
        </div>
      </div>
      <div class="sw-col">
        <div class="sw-label">Hypothetical legacy — ${s.weight_if_legacy} wu</div>
        <div class="sw-bar-wrap">
          <div class="sw-bar-inner">
            <div class="sw-non-wit" style="flex:${actualPct}"></div>
            <div class="sw-savings" style="flex:${100-actualPct}"></div>
          </div>
          <div class="sw-bar-text">${s.weight_if_legacy} wu</div>
        </div>
        <div class="sw-detail">
          All bytes ×4 = ${s.weight_if_legacy} wu<br>
          SegWit saves <strong>${s.savings_pct}%</strong> of block weight
        </div>
      </div>
    </div>
  `;
}

/* ── Technical details ──────────────────────────────────────── */
function renderTechDetails(d) {
  const container = $('tech-content');
  container.innerHTML = '';

  const fields = [
    { key: 'TXID', val: d.txid },
    d.wtxid ? { key: 'wTXID (with witness)', val: d.wtxid } : null,
    { key: 'Version', val: d.version },
    { key: 'Locktime', val: `${d.locktime} (${d.locktime_type})` },
    { key: 'Size (bytes)', val: d.size_bytes },
    { key: 'Weight units', val: d.weight },
    { key: 'vBytes', val: d.vbytes },
    { key: 'Total inputs (sats)', val: d.total_input_sats.toLocaleString() },
    { key: 'Total outputs (sats)', val: d.total_output_sats.toLocaleString() },
    { key: 'Fee (sats)', val: d.fee_sats.toLocaleString() },
    { key: 'Fee rate (sat/vB)', val: d.fee_rate_sat_vb },
    { key: 'RBF signaling', val: d.rbf_signaling ? 'Yes' : 'No' },
    { key: 'SegWit', val: d.segwit ? 'Yes' : 'No' },
    { key: 'Network', val: d.network },
  ].filter(Boolean);

  fields.forEach(f => {
    const div = document.createElement('div');
    div.className = 'tech-field';
    div.innerHTML = `<div class="tech-key">${f.key}</div><div class="tech-val">${f.val}</div>`;
    container.appendChild(div);
  });
}

/* ════════════════════════════════════════════════════════════════
   BLOCK RENDERING
   ════════════════════════════════════════════════════════════════ */
function renderBlock(d) {
  resultsBlock.classList.remove('hidden');
  resultsTx.classList.add('hidden');

  renderBlockStory(d);
  renderBlockStats(d);
  renderBlockScriptSummary(d);
  renderBlockTxList(d);
}

function renderBlockStory(d) {
  const el = $('block-story-card');
  const h = d.block_header;
  const date = new Date(h.timestamp * 1000).toUTCString();
  const merkleOk = h.merkle_root_valid
    ? '<span style="color:var(--green)">✓ valid</span>'
    : '<span style="color:var(--red)">✗ INVALID</span>';

  el.innerHTML = `
    <h2>Block Overview</h2>
    <p>
      Block <span class="hi">#${d.coinbase.bip34_height.toLocaleString()}</span>
      mined on <span class="hi">${date}</span>.
      Contains <span class="hi">${d.tx_count}</span> transactions.
      Total fees collected by the miner: <span class="hi">${d.block_stats.total_fees_sats.toLocaleString()} sats</span>
      at an average fee rate of <span class="hi">${d.block_stats.avg_fee_rate_sat_vb} sat/vB</span>.
    </p>
    <p>Merkle root: ${merkleOk}. Block hash: <code>${shortenHex(h.block_hash)}</code></p>
  `;
}

function renderBlockStats(d) {
  const ribbon = $('block-stats-ribbon');
  ribbon.innerHTML = '';
  const h = d.block_header;
  const tiles = [
    { label: 'Block Hash',   value: shortenHex(h.block_hash), cls: 'mono', copy: h.block_hash },
    { label: 'Height',       value: d.coinbase.bip34_height.toLocaleString() },
    { label: 'Transactions', value: d.tx_count },
    { label: 'Total Fees',   value: d.block_stats.total_fees_sats.toLocaleString() + ' sats' },
    { label: 'Avg Fee Rate', value: d.block_stats.avg_fee_rate_sat_vb + ' sat/vB' },
    { label: 'Total Weight', value: d.block_stats.total_weight.toLocaleString() + ' wu' },
    { label: 'Merkle Root',  value: d.block_header.merkle_root_valid ? '✓ Valid' : '✗ Invalid' },
    { label: 'Timestamp',    value: new Date(h.timestamp * 1000).toISOString().slice(0,10) },
  ];
  tiles.forEach(t => {
    const tile = document.createElement('div');
    tile.className = 'stat-tile';
    tile.innerHTML = `
      <span class="stat-value ${t.cls||''}">${t.value}${t.copy ? `<button class="copy-btn" title="Copy" data-copy="${t.copy}">&#128203;</button>` : ''}</span>
      <span class="stat-label">${t.label}</span>
    `;
    ribbon.appendChild(tile);
  });
  ribbon.querySelectorAll('.copy-btn').forEach(btn => {
    btn.addEventListener('click', () => {
      navigator.clipboard.writeText(btn.dataset.copy).catch(() => {});
      btn.textContent = '✓';
      setTimeout(() => btn.innerHTML = '&#128203;', 1200);
    });
  });
}

function renderBlockScriptSummary(d) {
  const container = $('block-script-summary');
  container.innerHTML = '';
  const summary = d.block_stats.script_type_summary || {};
  if (Object.keys(summary).length === 0) {
    container.textContent = 'No data.';
    return;
  }
  const grid = document.createElement('div');
  grid.className = 'script-summary-grid';
  Object.entries(summary).sort((a, b) => b[1] - a[1]).forEach(([type, count]) => {
    const tile = document.createElement('div');
    tile.className = 'ss-tile';
    tile.innerHTML = `<span class="ss-count">${count}</span><span class="ss-type">${friendlyScriptType(type)}</span>`;
    grid.appendChild(tile);
  });
  container.appendChild(grid);
}

function renderBlockTxList(d) {
  const container = $('block-txlist');
  container.innerHTML = '';
  d.transactions.forEach((tx, i) => {
    const row = document.createElement('div');
    row.className = 'block-tx-row';

    const isCoinbase = i === 0;
    const feeStr = isCoinbase ? 'coinbase' : `${tx.fee_sats.toLocaleString()} sats`;

    const header = document.createElement('div');
    header.className = 'block-tx-header';
    header.innerHTML = `
      <span class="block-tx-index">#${i}</span>
      <span class="block-tx-id">${tx.txid}</span>
      <span class="block-tx-fee">${feeStr}</span>
      <span class="io-chevron">&#9660;</span>
    `;

    const body = document.createElement('div');
    body.className = 'block-tx-body';

    header.addEventListener('click', () => {
      row.classList.toggle('open');
      if (row.classList.contains('open') && !body._rendered) {
        renderInlineTx(body, tx);
        body._rendered = true;
      }
    });

    row.appendChild(header);
    row.appendChild(body);
    container.appendChild(row);
  });
}

function renderInlineTx(container, d) {
  // Mini stats
  const statsWrap = document.createElement('div');
  statsWrap.className = 'stats-ribbon';
  statsWrap.style.marginBottom = '14px';
  [
    { label: 'vBytes', value: d.vbytes },
    { label: 'Weight', value: d.weight + ' wu' },
    { label: 'Inputs', value: d.vin.length },
    { label: 'Outputs', value: d.vout.length },
    { label: 'Fee', value: d.fee_sats.toLocaleString() + ' sats' },
    { label: 'Fee Rate', value: d.fee_rate_sat_vb + ' sat/vB' },
  ].forEach(t => {
    const tile = document.createElement('div');
    tile.className = 'stat-tile';
    tile.innerHTML = `<span class="stat-value">${t.value}</span><span class="stat-label">${t.label}</span>`;
    statsWrap.appendChild(tile);
  });
  container.appendChild(statsWrap);

  // Outputs only (for brevity in block mode)
  const outTitle = document.createElement('h3');
  outTitle.style.cssText = 'font-size:.85rem;color:var(--text-muted);margin-bottom:8px;';
  outTitle.textContent = `Outputs (${d.vout.length})`;
  container.appendChild(outTitle);

  d.vout.forEach((v, i) => {
    const item = makeIoItem({
      index: i,
      type: v.script_type,
      address: v.address,
      sats: v.value_sats,
      isInput: false,
      fields: buildOutputFields(v),
    });
    container.appendChild(item);
  });
}

/* ════════════════════════════════════════════════════════════════
   UTILITY FUNCTIONS
   ════════════════════════════════════════════════════════════════ */

function satsToDisplay(sats) {
  if (sats === 0) return '0 sats';
  if (sats < 1000) return sats.toLocaleString() + ' sats';
  if (sats < 100_000_000) return (sats / 100_000_000).toFixed(8).replace(/0+$/, '') + ' BTC';
  return (sats / 100_000_000).toFixed(8) + ' BTC';
}

function formatSats(sats) {
  if (sats >= 100_000_000) return (sats / 100_000_000).toFixed(4) + ' BTC';
  if (sats >= 1_000) return (sats / 100_000_000).toFixed(6).replace(/0+$/, '').replace(/\.$/, '') + ' BTC';
  return sats.toLocaleString() + ' sat';
}

function shortenHex(hex, len = 8) {
  if (!hex || hex.length <= len * 2 + 3) return hex;
  return hex.slice(0, len) + '…' + hex.slice(-4);
}

function shortenAddr(addr, len = 10) {
  if (!addr) return '';
  if (addr.length <= len * 2 + 3) return addr;
  return addr.slice(0, len) + '…' + addr.slice(-6);
}

function locktimeLabel(d) {
  if (d.locktime_type === 'none') return 'None';
  if (d.locktime_type === 'block_height') return 'Block ' + d.locktime_value.toLocaleString();
  const date = new Date(d.locktime_value * 1000);
  return date.toISOString().slice(0, 10);
}

function friendlyScriptType(t) {
  const map = {
    p2wpkh:        'P2WPKH',
    p2tr:          'Taproot',
    p2pkh:         'P2PKH',
    p2sh:          'P2SH',
    p2wsh:         'P2WSH',
    'p2sh-p2wpkh': 'P2SH-P2WPKH',
    'p2sh-p2wsh':  'P2SH-P2WSH',
    op_return:     'OP_RETURN',
    p2tr_keypath:  'Taproot Key',
    p2tr_scriptpath:'Taproot Script',
    unknown:       'Unknown',
  };
  return map[t] || t;
}

function badgeClass(t) {
  if (!t) return 'badge-unknown';
  return 'badge-' + t.replace(/-/g, '-');
}

function scriptTypeFlowClass(t) {
  const map = {
    p2wpkh:        'st-p2wpkh',
    p2tr:          'st-p2tr',
    p2tr_keypath:  'st-p2tr',
    p2tr_scriptpath: 'st-p2tr',
    p2pkh:         'st-p2pkh',
    p2sh:          'st-p2sh',
    'p2sh-p2wpkh': 'st-p2wpkh',
    'p2sh-p2wsh':  'st-p2wsh',
    p2wsh:         'st-p2wsh',
    op_return:     'st-op_return',
  };
  return map[t] || 'st-unknown';
}

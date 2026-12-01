import './style.css';
import {
  GetSettings, SaveSettings, ResetProviders, CheckEnv, DownloadModel, CancelDownload,
  Start, Stop, History, OpenPath,
} from '../wailsjs/go/main/App';
import { EventsOn } from '../wailsjs/runtime/runtime';

const $ = (sel) => document.querySelector(sel);
const esc = (s) => String(s ?? '').replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' }[c]));

const STEPS = [
  ['info', '影片資訊'], ['subtitles', '尋找字幕'], ['download', '下載音訊'],
  ['convert', '轉檔'], ['transcribe', 'Whisper 轉錄'], ['summarize', 'AI 整理'], ['save', '儲存筆記'],
];
const ICONS = { pending: '○', running: '◐', done: '●', skipped: '–', error: '✕' };

let settings = null;
let running = false;

// ---------- 分頁 ----------
document.querySelectorAll('.tabs button').forEach((btn) => {
  btn.addEventListener('click', () => {
    document.querySelectorAll('.tabs button').forEach((b) => b.classList.toggle('active', b === btn));
    document.querySelectorAll('.tab').forEach((t) => t.classList.toggle('active', t.id === 'tab-' + btn.dataset.tab));
    if (btn.dataset.tab === 'env') refreshEnv();
    if (btn.dataset.tab === 'history') refreshHistory();
  });
});

// ---------- 設定 ----------
async function loadSettings() {
  settings = await GetSettings();
  fillProviderSelects();
  $('#s-outputDir').value = settings.outputDir;
  $('#s-language').value = settings.language;
  $('#s-whisperModel').value = settings.whisperModel || '';
  $('#s-useSubtitles').checked = settings.useSubtitles;
  $('#s-includeTranscript').checked = settings.includeTranscript;
  $('#s-keepAudio').checked = settings.keepAudio;
  $('#s-providers').value = JSON.stringify(settings.providers, null, 2);
}

function fillProviderSelects() {
  const opts = settings.providers.map((p) => `<option value="${esc(p.id)}">${esc(p.name)}</option>`).join('');
  for (const sel of [$('#quick-provider'), $('#s-provider')]) {
    sel.innerHTML = opts;
    sel.value = settings.provider;
  }
}

function readSettingsForm() {
  const providers = JSON.parse($('#s-providers').value); // 格式錯誤會丟例外
  return {
    ...settings,
    outputDir: $('#s-outputDir').value.trim(),
    language: $('#s-language').value,
    whisperModel: $('#s-whisperModel').value.trim(),
    provider: $('#s-provider').value,
    useSubtitles: $('#s-useSubtitles').checked,
    includeTranscript: $('#s-includeTranscript').checked,
    keepAudio: $('#s-keepAudio').checked,
    providers,
  };
}

$('#btn-save').addEventListener('click', async () => {
  try {
    const next = readSettingsForm();
    await SaveSettings(next);
    await loadSettings();
    flash('已儲存');
  } catch (e) {
    flash('儲存失敗：' + (e.message || e), true);
  }
});

$('#btn-reset-providers').addEventListener('click', async () => {
  settings = await ResetProviders();
  await loadSettings();
  flash('已還原 AI CLI 預設參數');
});

$('#quick-provider').addEventListener('change', async (e) => {
  settings.provider = e.target.value;
  $('#s-provider').value = settings.provider;
  await SaveSettings(settings);
});

function flash(msg, isErr) {
  const el = $('#save-msg');
  el.textContent = msg;
  el.style.color = isErr ? 'var(--err)' : '';
  setTimeout(() => { el.textContent = ''; }, 4000);
}

// ---------- 處理 ----------
function resetSteps() {
  $('#steps').innerHTML = STEPS.map(([id, label]) =>
    `<li data-step="${id}" data-status="pending"><span class="icon">${ICONS.pending}</span><span>${label}</span><span class="detail"></span></li>`).join('');
  setProgress(0, '');
  $('#summary').textContent = '';
  $('#summary-card').hidden = true;
  $('#job-result').hidden = true;
}

function setProgress(pct, label) {
  const bar = $('#bar');
  if (pct < 0) { bar.classList.add('indeterminate'); bar.style.width = ''; }
  else { bar.classList.remove('indeterminate'); bar.style.width = Math.min(100, pct) + '%'; }
  $('#progress-label').textContent = label ? (pct >= 0 ? `${label} ${pct.toFixed(0)}%` : label) : '';
}

function setRunning(on) {
  running = on;
  $('#btn-start').disabled = on;
  $('#btn-stop').disabled = !on;
  $('#urls').disabled = on;
}

$('#btn-start').addEventListener('click', async () => {
  const urls = $('#urls').value.split('\n').map((s) => s.trim()).filter(Boolean);
  $('#log').textContent = '';
  try {
    setRunning(true);
    await Start(urls);
  } catch (e) {
    setRunning(false);
    alert(e.message || e);
  }
});
$('#btn-stop').addEventListener('click', () => Stop());

EventsOn('job-start', ({ index, total, url }) => {
  $('#job-card').hidden = false;
  $('#job-title').textContent = url;
  $('#job-count').textContent = total > 1 ? `${index + 1} / ${total}` : '';
  resetSteps();
});

EventsOn('step', ({ step, status, detail }) => {
  const li = $(`#steps li[data-step="${step}"]`);
  if (!li) return;
  li.dataset.status = status;
  li.querySelector('.icon').textContent = ICONS[status] || '○';
  li.querySelector('.detail').textContent = detail || '';
  if (step === 'info' && status === 'done' && detail) $('#job-title').textContent = detail.split('｜')[0];
});

EventsOn('progress', ({ pct, label }) => setProgress(pct, label));

EventsOn('summary', ({ text }) => {
  $('#summary-card').hidden = false;
  const el = $('#summary');
  el.textContent += text;
  el.scrollTop = el.scrollHeight;
});

EventsOn('log', (line) => {
  const el = $('#log');
  el.textContent += line + '\n';
  if (el.textContent.length > 200000) el.textContent = el.textContent.slice(-150000);
  el.scrollTop = el.scrollHeight;
});

EventsOn('job-done', ({ result }) => {
  const box = $('#job-result');
  box.hidden = false;
  box.className = 'result';
  box.innerHTML = `✓ 已儲存：<code>${esc(result.path)}</code> <button class="small" data-open="${esc(result.path)}">開啟</button>`;
});

EventsOn('job-error', ({ error }) => {
  $('#job-card').hidden = false;
  const box = $('#job-result');
  box.hidden = false;
  box.className = 'result error';
  box.textContent = '✕ ' + error;
  setProgress(0, '');
});

EventsOn('queue-done', () => setRunning(false));

document.addEventListener('click', (e) => {
  const p = e.target?.dataset?.open;
  if (p) OpenPath(p).catch((err) => alert(err.message || err));
});

// ---------- 環境檢查 ----------
async function refreshEnv() {
  const env = await CheckEnv();
  $('#env-sys').textContent = `${env.os} / ${env.arch}｜Whisper 執行緒 ${env.threads}｜輸出到 ${env.outputDir}`;
  if (env.os === 'windows' && env.arch === 'arm64') {
    $('#env-sys').textContent += '｜注意：ARM 版 Windows 執行 x64 的 whisper 會比較慢';
  }

  $('#env-tools').innerHTML = env.tools.map((t) => `<tr>
    <td class="name">${esc(t.name)}</td>
    <td class="state ${t.found ? 'ok' : 'bad'}">${t.found ? '已安裝' : '缺少'}</td>
    <td>${t.found ? `<code>${esc(t.path)}</code>` : `安裝方式：<code>${esc(t.install)}</code>`}</td></tr>`).join('');

  $('#env-models').innerHTML = env.models.map((m) => `<tr>
    <td class="name">${esc(m.name)}</td>
    <td class="state ${m.installed ? 'ok' : 'bad'}">${m.installed ? '已下載' : '未下載'}</td>
    <td>${m.installed ? `<code>${esc(m.path)}</code>`
      : `<button class="small" data-model="${esc(m.name)}">下載（${esc(m.sizeHint)}）</button>`}</td></tr>`).join('');

  $('#env-ai').innerHTML = env.providers.map((p) => `<tr>
    <td class="name">${esc(p.name)}</td>
    <td class="state ${p.available ? 'ok' : 'bad'}">${p.available ? '已安裝' : '缺少'}</td>
    <td>${p.available ? `<code>${esc(p.path)}</code>` : esc(p.installTip)}</td></tr>`).join('');
}

$('#btn-recheck').addEventListener('click', refreshEnv);

document.addEventListener('click', async (e) => {
  const name = e.target?.dataset?.model;
  if (!name) return;
  try {
    await DownloadModel(name);
    e.target.disabled = true;
    $('#model-progress').innerHTML = `下載 ${esc(name)}… <button class="small" id="btn-cancel-dl">取消</button>`;
    $('#btn-cancel-dl').onclick = () => CancelDownload();
  } catch (err) {
    alert(err.message || err);
  }
});

EventsOn('model-progress', ({ name, done, total }) => {
  const mb = (n) => (n / 1048576).toFixed(0);
  const pct = total > 0 ? ` ${(done / total * 100).toFixed(0)}%` : '';
  const label = $('#model-progress').firstChild;
  if (label) label.textContent = `下載 ${name}… ${mb(done)} / ${mb(total)} MB${pct} `;
});

EventsOn('model-done', ({ name, error }) => {
  $('#model-progress').textContent = error ? `${name} 下載失敗：${error}` : `${name} 下載完成`;
  refreshEnv();
});

// ---------- 歷史 ----------
async function refreshHistory() {
  const items = await History();
  $('#history').innerHTML = items.length ? items.map((h) => `<li>
    <div class="spacer"><div>${esc(h.title)}</div>
      <div class="meta">${esc(h.date)}｜${esc(h.source)}｜${esc(h.provider)}</div></div>
    <button class="small" data-open="${esc(h.path)}">開啟</button></li>`).join('')
    : '<li class="muted">還沒有紀錄</li>';
}

// ---------- 啟動 ----------
resetSteps();
loadSettings();

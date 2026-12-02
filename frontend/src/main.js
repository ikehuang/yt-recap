import './style.css';
import { marked } from 'marked';
import DOMPurify from 'dompurify';
import {
  GetSettings, SaveSettings, ResetProviders, CheckEnv, DownloadModel, CancelDownload,
  Start, Stop, History, OpenPath, OpenURL, ListTemplates, OpenTemplatesFolder,
  InstallTools, UpdateYtDlp, CancelInstall,
  GetDriveStatus, ImportClientSecret, ClearDriveClient, DriveLogin, DriveCancelLogin, DriveLogout,
} from '../wailsjs/go/main/App';
import { EventsOn } from '../wailsjs/runtime/runtime';

const $ = (sel) => document.querySelector(sel);
const esc = (s) => String(s ?? '').replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' }[c]));

const STEPS = [
  ['info', '影片資訊'], ['subtitles', '尋找字幕'], ['download', '下載音訊'],
  ['convert', '轉檔'], ['transcribe', 'Whisper 轉錄'], ['summarize', 'AI 整理'], ['save', '儲存筆記'],
  ['drive', '上傳 Drive'],
];
const ICONS = { pending: '○', running: '◐', done: '●', skipped: '–', error: '✕' };

let settings = null;
let running = false;
let templates = [];
let summaryText = '';
let summaryFrame = 0;

marked.setOptions({ gfm: true, breaks: true });

// ---------- 分頁 ----------
document.querySelectorAll('.tabs button').forEach((btn) => {
  btn.addEventListener('click', () => {
    document.querySelectorAll('.tabs button').forEach((b) => b.classList.toggle('active', b === btn));
    document.querySelectorAll('.tab').forEach((t) => t.classList.toggle('active', t.id === 'tab-' + btn.dataset.tab));
    if (btn.dataset.tab === 'env') refreshEnv();
    if (btn.dataset.tab === 'history') refreshHistory();
    if (btn.dataset.tab === 'settings') refreshDrive();
  });
});

// ---------- 設定 ----------
async function loadSettings() {
  settings = await GetSettings();
  fillProviderSelects();
  await loadTemplates();
  $('#s-outputDir').value = settings.outputDir;
  $('#s-language').value = settings.language;
  $('#s-whisperModel').value = settings.whisperModel || '';
  $('#s-useSubtitles').checked = settings.useSubtitles;
  $('#s-includeTranscript').checked = settings.includeTranscript;
  $('#s-keepAudio').checked = settings.keepAudio;
  $('#s-providers').value = JSON.stringify(settings.providers, null, 2);
  $('#s-driveEnabled').checked = settings.driveEnabled;
  $('#s-driveFolder').value = settings.driveFolder || 'Study';
}

function fillProviderSelects() {
  const opts = settings.providers.map((p) => `<option value="${esc(p.id)}">${esc(p.name)}</option>`).join('');
  for (const sel of [$('#quick-provider'), $('#s-provider')]) {
    sel.innerHTML = opts;
    sel.value = settings.provider;
  }
}

async function loadTemplates() {
  templates = await ListTemplates();
  const group = (custom) => templates.filter((t) => t.custom === custom)
    .map((t) => `<option value="${esc(t.id)}">${esc(t.name)}</option>`).join('');
  const custom = group(true);
  const opts = `<optgroup label="內建">${group(false)}</optgroup>` +
    (custom ? `<optgroup label="自訂">${custom}</optgroup>` : '');
  const current = templates.some((t) => t.id === settings.template) ? settings.template : templates[0]?.id;
  for (const sel of [$('#quick-template'), $('#s-template')]) {
    sel.innerHTML = opts;
    sel.value = current;
  }
  showTemplateDesc();
}

function showTemplateDesc() {
  const t = templates.find((x) => x.id === $('#s-template').value);
  $('#template-desc').textContent = t ? (t.description || (t.custom ? `自訂版型：${t.path}` : '')) : '';
  $('#quick-template').title = t?.description || '';
}

$('#s-template').addEventListener('change', showTemplateDesc);

$('#quick-template').addEventListener('change', async (e) => {
  settings.template = e.target.value;
  $('#s-template').value = settings.template;
  showTemplateDesc();
  await SaveSettings(settings);
});

$('#btn-open-templates').addEventListener('click', async () => {
  try { await OpenTemplatesFolder(); } catch (e) { flash(e.message || e, true); }
});
$('#btn-reload-templates').addEventListener('click', async () => {
  await loadTemplates();
  flash(`已載入 ${templates.length} 個版型`);
});

function readSettingsForm() {
  const providers = JSON.parse($('#s-providers').value); // 格式錯誤會丟例外
  return {
    ...settings,
    outputDir: $('#s-outputDir').value.trim(),
    language: $('#s-language').value,
    whisperModel: $('#s-whisperModel').value.trim(),
    provider: $('#s-provider').value,
    template: $('#s-template').value,
    useSubtitles: $('#s-useSubtitles').checked,
    includeTranscript: $('#s-includeTranscript').checked,
    keepAudio: $('#s-keepAudio').checked,
    driveEnabled: $('#s-driveEnabled').checked,
    driveFolder: $('#s-driveFolder').value.trim() || 'Study',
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
  summaryText = '';
  $('#summary').innerHTML = '';
  $('#summary-raw').textContent = '';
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

// 摘要預覽：AI 串流輸出時逐步排版（每個畫面更新一次，避免太頻繁重繪）
function renderSummary() {
  summaryFrame = 0;
  for (const el of [$('#summary'), $('#summary-raw')]) {
    const atBottom = el.scrollHeight - el.scrollTop - el.clientHeight < 40;
    if (el.id === 'summary') el.innerHTML = DOMPurify.sanitize(marked.parse(summaryText));
    else el.textContent = summaryText;
    if (atBottom) el.scrollTop = el.scrollHeight;
  }
}

EventsOn('summary', ({ text }) => {
  $('#summary-card').hidden = false;
  summaryText += text;
  if (!summaryFrame) summaryFrame = requestAnimationFrame(renderSummary);
});

$('#btn-summary-raw').addEventListener('click', () => {
  const raw = $('#summary-raw');
  raw.hidden = !raw.hidden;
  $('#summary').hidden = !raw.hidden;
  $('#btn-summary-raw').textContent = raw.hidden ? '顯示 Markdown 原文' : '顯示排版預覽';
});

$('#btn-summary-copy').addEventListener('click', async () => {
  try {
    await navigator.clipboard.writeText(summaryText);
    $('#btn-summary-copy').textContent = '已複製';
  } catch {
    $('#btn-summary-copy').textContent = '複製失敗';
  }
  setTimeout(() => { $('#btn-summary-copy').textContent = '複製 Markdown'; }, 1500);
});

// 摘要裡的連結用系統瀏覽器開啟，不要在 app 視窗裡跳轉
$('#summary').addEventListener('click', (e) => {
  const a = e.target.closest('a');
  if (!a) return;
  e.preventDefault();
  if (a.href.startsWith('https://')) OpenURL(a.href);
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
  let html = `✓ 已儲存：<code>${esc(result.path)}</code> <button class="small" data-open="${esc(result.path)}">開啟</button>`;
  if (result.driveLink) html += `<br>✓ Google 文件：<button class="small" data-url="${esc(result.driveLink)}">在 Drive 開啟</button>`;
  if (result.driveError) html += `<br><span style="color:var(--err)">✕ Drive 上傳失敗：${esc(result.driveError)}</span>`;
  box.innerHTML = html;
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
  const u = e.target?.dataset?.url;
  if (u) OpenURL(u);
});

// ---------- 環境檢查 ----------
async function refreshEnv() {
  const env = await CheckEnv();
  $('#env-sys').textContent = `${env.os} / ${env.arch}｜Whisper 執行緒 ${env.threads}｜輸出到 ${env.outputDir}`;
  if (env.os === 'windows' && env.arch === 'arm64') {
    $('#env-sys').textContent += '｜注意：ARM 版 Windows 執行 x64 的 whisper 會比較慢';
  }

  $('#env-tools').innerHTML = env.tools.map((t) => {
    let action;
    if (t.found) {
      action = `<code>${esc(t.path)}</code>`;
      if (t.name === 'yt-dlp') action += ` <button class="small" data-update-ytdlp="1">更新</button>`;
    } else if (t.install.kind === 'manual') {
      action = esc(t.install.detail);
    } else {
      action = `<button class="small" data-install="${esc(t.name)}">安裝</button> <span class="muted small">${esc(t.install.detail)}</span>`;
    }
    return `<tr><td class="name">${esc(t.name)}</td>
      <td class="state ${t.found ? 'ok' : 'bad'}" data-tool-state="${esc(t.name)}">${t.found ? '已安裝' : '缺少'}</td>
      <td>${action}</td></tr>`;
  }).join('');
  const installable = env.tools.filter((t) => !t.found && t.install.kind !== 'manual');
  $('#btn-install-all').hidden = installable.length === 0 || installing;
  setInstallButtons();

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

// ---------- 一鍵安裝 ----------
let installing = false;

function setInstallButtons() {
  document.querySelectorAll('[data-install],[data-update-ytdlp]').forEach((b) => { b.disabled = installing; });
  $('#btn-install-cancel').hidden = !installing;
  if (installing) $('#btn-install-all').hidden = true;
}

async function startInstall(fn) {
  try {
    installing = true;
    $('#install-log').textContent = '';
    $('#install-log-box').hidden = false;
    $('#install-status').textContent = '準備中…';
    $('#install-status').style.color = '';
    setInstallButtons();
    await fn();
  } catch (e) {
    installing = false;
    setInstallButtons();
    $('#install-status').textContent = e.message || e;
    $('#install-status').style.color = 'var(--err)';
  }
}

$('#btn-install-all').addEventListener('click', () => startInstall(() => InstallTools([])));
$('#btn-install-cancel').addEventListener('click', () => CancelInstall());
document.addEventListener('click', (e) => {
  const tool = e.target?.dataset?.install;
  if (tool) startInstall(() => InstallTools([tool]));
  if (e.target?.dataset?.updateYtdlp) startInstall(() => UpdateYtDlp());
});

EventsOn('install-log', (line) => {
  const el = $('#install-log');
  el.textContent += line + '\n';
  el.scrollTop = el.scrollHeight;
});

EventsOn('install-progress', ({ tool, done, total }) => {
  const mb = (n) => (n / 1048576).toFixed(1);
  let msg = `${tool}：`;
  if (total > 0) msg += `下載中 ${mb(done)} / ${mb(total)} MB（${(done / total * 100).toFixed(0)}%）`;
  else if (done > 0) msg += `下載中 ${mb(done)} MB`;
  else msg += '安裝中（詳見安裝紀錄）…';
  $('#install-status').textContent = msg;
  const cell = document.querySelector(`[data-tool-state="${tool}"]`);
  if (cell) cell.textContent = '安裝中';
});

EventsOn('install-done', ({ tool, error }) => {
  const st = $('#install-status');
  st.textContent = error ? `${tool} 失敗：${error}` : `${tool} 完成`;
  st.style.color = error ? 'var(--err)' : 'var(--ok)';
});

EventsOn('install-finished', () => {
  installing = false;
  refreshEnv();
});

// ---------- 歷史 ----------
async function refreshHistory() {
  const items = await History();
  $('#history').innerHTML = items.length ? items.map((h) => `<li>
    <div class="spacer"><div>${esc(h.title)}</div>
      <div class="meta">${esc(h.date)}｜${esc(h.source)}｜${esc(h.provider)}</div></div>
    <button class="small" data-open="${esc(h.path)}">開啟</button>
    ${h.driveLink ? `<button class="small" data-url="${esc(h.driveLink)}">Drive</button>` : ''}</li>`).join('')
    : '<li class="muted">還沒有紀錄</li>';
}

// ---------- Google Drive ----------
function renderDrive(st) {
  const msg = $('#drive-msg');
  msg.textContent = st.error || '';
  msg.style.color = st.error ? 'var(--err)' : '';

  $('#drive-client-state').textContent = st.configured
    ? (settings?.driveClientId ? `✓ 已匯入（${settings.driveClientId.split('-')[0]}…）` : '✓ 使用內建用戶端')
    : '尚未設定';
  $('#btn-clear-client').hidden = !settings?.driveClientId;
  $('#drive-client').hidden = st.builtinClient && !settings?.driveClientId && st.configured;

  $('#drive-login-state').textContent = st.loggedIn ? `✓ ${st.email || '已登入'}` : '尚未登入';
  $('#btn-drive-login').hidden = st.loggedIn;
  $('#btn-drive-login').disabled = !st.configured;
  $('#btn-drive-logout').hidden = !st.loggedIn;

  const badge = $('#drive-badge');
  if (st.enabled && st.loggedIn) { badge.textContent = '● 已啟用'; badge.className = 'small badge-ok'; }
  else if (st.enabled) { badge.textContent = '● 已啟用但未登入'; badge.className = 'small badge-warn'; }
  else { badge.textContent = '未啟用'; badge.className = 'muted small'; }
}

async function refreshDrive() {
  settings = await GetSettings();
  renderDrive(await GetDriveStatus());
}

function driveError(e) {
  const msg = $('#drive-msg');
  msg.textContent = e?.message || String(e);
  msg.style.color = 'var(--err)';
}

$('#btn-import-client').addEventListener('click', async () => {
  try { await ImportClientSecret(); await refreshDrive(); } catch (e) { driveError(e); }
});
$('#btn-clear-client').addEventListener('click', async () => {
  try { await ClearDriveClient(); await refreshDrive(); } catch (e) { driveError(e); }
});
$('#btn-drive-login').addEventListener('click', async () => {
  $('#btn-drive-login').disabled = true;
  $('#btn-drive-cancel').hidden = false;
  $('#drive-login-state').textContent = '請在瀏覽器完成登入…';
  try {
    await DriveLogin();
    await loadSettings(); // 登入後會自動勾選「上傳」
  } catch (e) { driveError(e); }
  $('#btn-drive-cancel').hidden = true;
  const st = await GetDriveStatus();
  renderDrive(st);
  if (!$('#drive-msg').textContent && st.loggedIn) $('#drive-msg').textContent = '登入成功';
});
$('#btn-drive-cancel').addEventListener('click', () => DriveCancelLogin());
$('#btn-drive-logout').addEventListener('click', async () => {
  try { renderDrive(await DriveLogout()); } catch (e) { driveError(e); }
});
$('#link-gcp-help').addEventListener('click', (e) => {
  e.preventDefault();
  $('#gcp-help').hidden = !$('#gcp-help').hidden;
});

// ---------- 啟動 ----------
resetSteps();
loadSettings().then(refreshDrive);

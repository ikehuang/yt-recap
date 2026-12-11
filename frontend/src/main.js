import './style.css';
import { marked } from 'marked';
import DOMPurify from 'dompurify';
import {
  GetSettings, SaveSettings, ResetProviders, CheckEnv, ListModels, DownloadModel, CancelDownload,
  Start, Stop, History, OpenPath, OpenURL, ListTemplates, OpenTemplatesFolder,
  InstallTools, UpdateYtDlp, CancelInstall,
  ChooseOutputDir, ChooseFiles,
} from '../wailsjs/go/main/App';
import { EventsOn, OnFileDrop } from '../wailsjs/runtime/runtime';

const $ = (sel) => document.querySelector(sel);
const esc = (s) => String(s ?? '').replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' }[c]));

// 步驟名稱；實際要顯示哪些步驟由後端的 steps 事件決定（依來源不同）
const STEP_LABELS = {
  info: '影片資訊', read: '讀取檔案', fetch: '下載網頁', extract: '擷取內文', subtitles: '尋找字幕', download: '下載音訊',
  convert: '轉檔', transcribe: 'Whisper 轉錄', summarize: 'AI 整理', save: '儲存筆記',
};
const DEFAULT_STEPS = ['info', 'subtitles', 'download', 'convert', 'transcribe', 'summarize', 'save'];
// 狀態點的形狀由 CSS 依 data-status 畫出；這裡只提供給螢幕閱讀器的文字
const STATUS_TEXT = { pending: '等待中', running: '進行中', done: '完成', skipped: '略過', error: '失敗' };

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
  });
});

// ---------- 設定 ----------
async function loadSettings() {
  settings = await GetSettings();
  fillProviderSelects();
  await loadTemplates();
  $('#s-outputDir').value = settings.outputDir;
  $('#s-language').value = settings.language;
  await fillModelSelect(settings.whisperModel || '');
  $('#s-useSubtitles').checked = settings.useSubtitles;
  $('#s-includeTranscript').checked = settings.includeTranscript;
  $('#s-keepAudio').checked = settings.keepAudio;
  $('#s-providers').value = JSON.stringify(settings.providers, null, 2);
}

// Whisper 模型下拉選單：未下載的反灰；舊設定若是自訂路徑或清單外名稱，保留成一個選項。
async function fillModelSelect(current) {
  let models = [];
  try { models = await ListModels(); } catch { /* 讀不到就只留「自動」 */ }
  const firstInstalled = models.find((m) => m.installed);
  let opts = `<option value="">自動${firstInstalled ? `（目前會用 ${esc(firstInstalled.name)}）` : '（尚無已下載的模型）'}</option>`;
  opts += models.map((m) => `<option value="${esc(m.name)}"${m.installed ? '' : ' disabled'}>${esc(m.name)}${
    m.installed ? '' : `（未下載${m.sizeHint ? `，${esc(m.sizeHint)}` : ''}）`}</option>`).join('');
  const known = current === '' || models.some((m) => m.name === current);
  if (!known) opts += `<option value="${esc(current)}">自訂：${esc(current)}</option>`;
  const sel = $('#s-whisperModel');
  sel.innerHTML = opts;
  const chosen = models.find((m) => m.name === current);
  // 已選的模型被刪掉時仍顯示原值（反灰），儲存時改回自動
  sel.value = current;
  if (chosen && !chosen.installed) sel.title = '這個模型已不在電腦上，處理時會自動改用其他已下載的模型';
  else sel.title = '';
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
    whisperModel: $('#s-whisperModel').selectedOptions[0]?.disabled ? '' : $('#s-whisperModel').value,
    provider: $('#s-provider').value,
    template: $('#s-template').value,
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
  el.classList.remove('dirty');
  el.textContent = msg;
  el.style.color = isErr ? 'var(--err)' : '';
  setTimeout(() => { if (!el.classList.contains('dirty')) el.textContent = ''; }, 4000);
}

// 設定頁有改動但還沒按「儲存」時提示
$('#tab-settings').addEventListener('input', (e) => {
  if (e.target.matches('#s-providers, [id^="s-"]')) {
    const el = $('#save-msg');
    el.textContent = '有未儲存的變更';
    el.style.color = '';
    el.classList.add('dirty');
  }
});

// 取代 alert()：畫面下方的短暫提示
let toastTimer = 0;
function toast(msg) {
  const el = $('#toast');
  el.textContent = String(msg);
  el.classList.add('show');
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => el.classList.remove('show'), 5000);
}

// ---------- 處理 ----------
// renderSteps 畫出步驟清單；已經有狀態的步驟保留原狀態（處理中途換來源時用）
function renderSteps(ids) {
  const old = new Map([...document.querySelectorAll('#steps li')].map((li) => [li.dataset.step, li]));
  $('#steps').innerHTML = ids.map((id) => {
    const prev = old.get(id);
    const status = prev?.dataset.status || 'pending';
    const detail = prev?.querySelector('.detail').textContent || '';
    return `<li data-step="${esc(id)}" data-status="${status}"><span class="icon" role="img" aria-label="${STATUS_TEXT[status]}"></span>`
      + `<span>${esc(STEP_LABELS[id] || id)}</span><span class="detail">${esc(detail)}</span></li>`;
  }).join('');
}

function resetSteps() {
  $('#steps').innerHTML = '';
  renderSteps(DEFAULT_STEPS);
  setProgress(0, '');
  summaryText = '';
  $('#summary').innerHTML = '';
  $('#summary-raw').textContent = '';
  $('#summary-card').hidden = true;
  $('#job-result').hidden = true;
}

function setProgress(pct, label) {
  const bar = $('#bar');
  if (pct < 0) { bar.classList.add('indeterminate'); bar.style.transform = ''; }
  else { bar.classList.remove('indeterminate'); bar.style.transform = `scaleX(${Math.max(0, Math.min(100, pct)) / 100})`; }
  $('#progress-label').textContent = label ? (pct >= 0 ? `${label} ${pct.toFixed(0)}%` : label) : '';
}

function setRunning(on) {
  running = on;
  $('#btn-start').disabled = on;
  $('#btn-stop').disabled = !on;
  $('#urls').disabled = on;
  $('#btn-add-files').disabled = on;
}

$('#btn-start').addEventListener('click', async () => {
  const urls = $('#urls').value.split('\n').map((s) => s.trim()).filter(Boolean);
  $('#log').textContent = '';
  try {
    setRunning(true);
    await Start(urls);
  } catch (e) {
    setRunning(false);
    toast(e.message || e);
  }
});
$('#btn-stop').addEventListener('click', () => Stop());

// 把檔案路徑加到輸入框（略過已經在清單裡的）
function addPaths(paths) {
  const box = $('#urls');
  const lines = box.value.split('\n').map((s) => s.trim()).filter(Boolean);
  for (const p of paths) if (!lines.includes(p)) lines.push(p);
  box.value = lines.join('\n');
}

$('#btn-add-files').addEventListener('click', async () => {
  try {
    const paths = await ChooseFiles();
    if (paths?.length) addPaths(paths);
  } catch (err) { toast(err.message || err); }
});

OnFileDrop((_x, _y, paths) => {
  if (running) { toast('處理中，請等目前的清單完成再加入檔案'); return; }
  if (paths?.length) {
    addPaths(paths);
    document.querySelector('[data-tab="run"]')?.click();
  }
}, false);

EventsOn('job-start', ({ index, total, url }) => {
  $('#job-card').hidden = false;
  $('#job-title').textContent = url;
  $('#job-count').textContent = total > 1 ? `${index + 1} / ${total}` : '';
  resetSteps();
});

EventsOn('steps', ({ steps }) => renderSteps(steps || []));

EventsOn('step', ({ step, status, detail }) => {
  const li = $(`#steps li[data-step="${step}"]`);
  if (!li) return;
  li.dataset.status = status;
  li.querySelector('.icon').setAttribute('aria-label', STATUS_TEXT[status] || STATUS_TEXT.pending);
  li.querySelector('.detail').textContent = detail || '';
  if (['info', 'read', 'extract'].includes(step) && status === 'done' && detail) $('#job-title').textContent = detail.split('｜')[0];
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
  let html = `已儲存：<code>${esc(result.path)}</code> <button class="small" data-open="${esc(result.path)}">開啟</button>`;
  box.innerHTML = html;
});

EventsOn('job-error', ({ error }) => {
  $('#job-card').hidden = false;
  const box = $('#job-result');
  box.hidden = false;
  box.className = 'result error';
  box.textContent = error;
  setProgress(0, '');
});

EventsOn('queue-done', () => setRunning(false));

document.addEventListener('click', (e) => {
  const p = e.target?.dataset?.open;
  if (p) OpenPath(p).catch((err) => toast(err.message || err));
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
    // 選用工具（pdftotext）沒裝不算缺少，只在處理 PDF 時需要
    const state = t.found ? ['ok', '已安裝'] : t.optional ? ['off', '選用（處理 PDF 需要）'] : ['bad', '缺少'];
    return `<tr><td class="name">${esc(t.name)}</td>
      <td class="state ${state[0]}" data-tool-state="${esc(t.name)}">${state[1]}</td>
      <td>${action}</td></tr>`;
  }).join('');
  const installable = env.tools.filter((t) => !t.found && !t.optional && t.install.kind !== 'manual');
  $('#btn-install-all').hidden = installable.length === 0 || installing;
  setInstallButtons();

  const anyModel = env.models.some((m) => m.installed);
  $('#env-models').innerHTML = env.models.map((m) => `<tr>
    <td class="name">${esc(m.name)}</td>
    <td class="state ${m.installed ? 'ok' : anyModel ? 'off' : 'bad'}">${m.installed ? '已下載' : '未下載'}</td>
    <td>${m.installed ? `<code>${esc(m.path)}</code>`
      : `<button class="small" data-model="${esc(m.name)}">下載（${esc(m.sizeHint)}）</button>`}</td></tr>`).join('');

  const anyAI = env.providers.some((p) => p.available);
  $('#env-ai').innerHTML = env.providers.map((p) => `<tr>
    <td class="name">${esc(p.name)}</td>
    <td class="state ${p.available ? 'ok' : anyAI ? 'off' : 'bad'}">${p.available ? '已安裝' : anyAI ? '未安裝' : '缺少'}</td>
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
    toast(err.message || err);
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
  if (!error) fillModelSelect($('#s-whisperModel').value);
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
    <button class="small" data-open="${esc(h.path)}">開啟</button></li>`).join('')
    : '<li class="empty">還沒有紀錄。在「處理」貼上網址開始後，完成的筆記會列在這裡。</li>';
}

// ---------- 輸出資料夾 ----------
$('#btn-choose-dir').addEventListener('click', async (e) => {
  e.preventDefault();
  try {
    const dir = await ChooseOutputDir($('#s-outputDir').value.trim());
    if (dir) $('#s-outputDir').value = dir;
  } catch (err) { flash(err.message || err, true); }
});

// ---------- 啟動 ----------
resetSteps();
loadSettings();

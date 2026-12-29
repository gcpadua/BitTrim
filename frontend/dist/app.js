// BitTrim Frontend Logic (Wails v2)

const state = {
  sysInfo: null,
  video: null, // LoadedVideo
  duration: 0,
  trimStart: 0,
  trimEnd: 0,
  codec: 'h264',
  useHW: true,
  lockMode: 'size', // 'size' | 'bitrate'
  targetSizeMB: 10,
  isCustomSize: false,
  lockedBitrateKbps: 3000,
  calcBitrateKbps: 1000,
  audioBitrateKbps: 128,
  maxHeight: 0,
  lastExportPath: '',
  previewRequested: false,
};

// DOM Elements
const $ = (id) => document.getElementById(id);

const dropScreen = $('drop-screen');
const editorScreen = $('editor-screen');
const dropZone = $('drop-zone');
const systemStatus = $('system-status');

const videoEl = $('video-player');
const previewOverlay = $('preview-overlay');
const previewOverlayText = $('preview-overlay-text');

const fileNameEl = $('file-name');
const fileDetailsEl = $('file-details');
const btnPlay = $('btn-play');
const currentTimeEl = $('current-time');
const totalTimeEl = $('total-time');
const clipDurationEl = $('clip-duration');
const chkLoopTrim = $('chk-loop-trim');
const volumeSlider = $('volume-slider');

const timelineTrack = $('timeline-track');
const timelineThumbs = $('timeline-thumbs');
const trimDimLeft = $('trim-dim-left');
const trimDimRight = $('trim-dim-right');
const trimSelection = $('trim-selection');
const handleStart = $('handle-start');
const handleEnd = $('handle-end');
const tooltipStart = $('tooltip-start');
const tooltipEnd = $('tooltip-end');
const playhead = $('playhead');
const inputStart = $('input-start');
const inputEnd = $('input-end');

const chkHW = $('chk-hw-accel');
const hwToggleLabel = $('hw-toggle-label');
const panelLockSize = $('panel-lock-size');
const panelLockBitrate = $('panel-lock-bitrate');
const customSizeRow = $('custom-size-row');
const inputCustomMB = $('input-custom-mb');
const displayLockedSize = $('display-locked-size');
const displayCalcBitrate = $('display-calc-bitrate');
const bitrateWarning = $('bitrate-warning');

const sliderBitrate = $('slider-bitrate');
const inputBitrate = $('input-bitrate');
const displayLockedBitrate = $('display-locked-bitrate');
const displayEstSize = $('display-est-size');

const selectAudio = $('select-audio');
const selectResolution = $('select-resolution');
const encoderSummary = $('encoder-summary');
const btnExport = $('btn-export');

const exportModal = $('export-modal');
const modalTitle = $('modal-title');
const modalSubtitle = $('modal-subtitle');
const progressFill = $('progress-fill');
const progressPct = $('progress-pct');
const progressSpeed = $('progress-speed');
const modalActionsRunning = $('modal-actions-running');
const modalActionsDone = $('modal-actions-done');
const toastEl = $('toast');

// Backend helper
function backend() {
  return window.go && window.go.main && window.go.main.App;
}

// Formatting helpers
function formatTime(sec) {
  if (!isFinite(sec) || sec < 0) sec = 0;
  const hrs = Math.floor(sec / 3600);
  const mins = Math.floor((sec % 3600) / 60);
  const secs = sec % 60;
  const sStr = secs.toFixed(1).padStart(4, '0');
  if (hrs > 0) {
    return `${String(hrs).padStart(2, '0')}:${String(mins).padStart(2, '0')}:${sStr}`;
  }
  return `${String(mins).padStart(2, '0')}:${sStr}`;
}

function parseTime(str) {
  const parts = str.trim().split(':').map(Number);
  if (parts.some((n) => isNaN(n) || n < 0)) return null;
  if (parts.length === 1) return parts[0];
  if (parts.length === 2) return parts[0] * 60 + parts[1];
  if (parts.length === 3) return parts[0] * 3600 + parts[1] * 60 + parts[2];
  return null;
}

function formatBitrate(kbps) {
  if (kbps >= 1000) {
    return `${(kbps / 1000).toFixed(2)} Mbps (${kbps} kbps)`;
  }
  return `${kbps} kbps`;
}

let toastTimer = null;
function showToast(msg, ms = 3500) {
  toastEl.textContent = msg;
  toastEl.classList.remove('hidden');
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => toastEl.classList.add('hidden'), ms);
}

// Initialization
async function init() {
  if (!backend()) {
    systemStatus.textContent = 'Aguardando runtime Wails...';
    return;
  }

  try {
    const info = await backend().GetSystemInfo();
    state.sysInfo = info;
    if (!info.ready) {
      systemStatus.textContent = `Erro FFmpeg: ${info.error}`;
      systemStatus.classList.add('err');
    } else {
      const caps = info.capabilities;
      const hwLabels = [];
      ['h264', 'h265', 'av1'].forEach((c) => {
        const cs = caps.codecs && caps.codecs[c];
        const pill = $(`pill-${c}`);
        if (cs && cs.hwVerified && cs.hwLabel) {
          pill.textContent = cs.hwLabel;
          pill.classList.add('hw-yes');
          if (!hwLabels.includes(cs.hwLabel)) hwLabels.push(cs.hwLabel);
        } else {
          pill.textContent = 'CPU';
          pill.classList.remove('hw-yes');
        }
      });

      const hwText = hwLabels.length > 0
        ? `GPU pronta (${hwLabels.join('/')})`
        : 'Modo CPU (sem encoder GPU detectado)';
      hwToggleLabel.textContent = hwLabels.length > 0 ? `GPU (${hwLabels[0]})` : 'GPU (indisp.)';
      systemStatus.textContent = `FFmpeg pronto (${caps.ffmpegSource}) · ${hwText}`;
      systemStatus.classList.add('ok');
      updateEncoderSummary();
    }
  } catch (err) {
    systemStatus.textContent = `Erro ao iniciar: ${err}`;
    systemStatus.classList.add('err');
  }

  // Subscribe to Wails events
  if (window.runtime && window.runtime.EventsOn) {
    window.runtime.EventsOn('video:dropped', (path) => {
      if (path) loadVideoByPath(path);
    });
    window.runtime.EventsOn('export:progress', handleExportProgress);
    window.runtime.EventsOn('export:done', handleExportDone);
    window.runtime.EventsOn('export:error', handleExportError);
  }
}

// Loading video
async function selectVideoDialog() {
  try {
    const loaded = await backend().OpenVideoDialog();
    if (loaded) applyLoadedVideo(loaded);
  } catch (err) {
    showToast(`Erro ao abrir vídeo: ${err}`);
  }
}

async function loadVideoByPath(path) {
  try {
    const loaded = await backend().LoadVideoPath(path);
    if (loaded) applyLoadedVideo(loaded);
  } catch (err) {
    showToast(`Não foi possível abrir o vídeo: ${err}`);
  }
}

async function applyLoadedVideo(loaded) {
  state.video = loaded;
  state.previewRequested = false;
  const info = loaded.info;
  state.duration = info.duration || 0;
  state.trimStart = 0;
  state.trimEnd = state.duration;

  fileNameEl.textContent = info.fileName;
  const fpsStr = info.fps > 0 ? `${info.fps.toFixed(1)} fps` : '';
  fileDetailsEl.textContent =
    `${info.width}×${info.height} · ${info.videoCodec.toUpperCase()} · ${fpsStr} · ${info.fileSizeMB.toFixed(1)} MB`;

  // Audio option default
  if (!info.hasAudio) {
    selectAudio.value = '0';
    state.audioBitrateKbps = 0;
  } else if (state.audioBitrateKbps === 0) {
    selectAudio.value = '128';
    state.audioBitrateKbps = 128;
  }

  // Initialize bitrate slider with source bitrate if reasonable
  if (info.bitrateKbps > 200) {
    const clamped = Math.min(25000, Math.max(200, Math.round(info.bitrateKbps / 100) * 100));
    state.lockedBitrateKbps = clamped;
    sliderBitrate.value = clamped;
    inputBitrate.value = clamped;
  }

  // Switch screens
  dropScreen.classList.remove('active');
  editorScreen.classList.add('active');

  totalTimeEl.textContent = formatTime(state.duration);
  currentTimeEl.textContent = formatTime(0);

  // Load video source
  previewOverlay.classList.add('hidden');
  videoEl.src = loaded.streamUrl;
  videoEl.load();

  updateTimelineUI();
  recalculateMetrics();
  updateEncoderSummary();

  // If Linux/unsupported container, proactively generate preview if needed
  if (info.needsPreviewProxy) {
    requestPreviewProxy();
  }

  // Load timeline thumbnails asynchronously
  timelineThumbs.innerHTML = '';
  try {
    const urls = await backend().GetThumbnails(info.path, info.duration, 10);
    if (urls && urls.length > 0 && state.video && state.video.info.path === info.path) {
      timelineThumbs.innerHTML = urls.map((u) => `<img src="${u}" alt="" />`).join('');
    }
  } catch (_) {
    // Thumbnails are optional
  }
}

async function requestPreviewProxy() {
  if (!state.video || state.previewRequested) return;
  state.previewRequested = true;
  previewOverlayText.textContent = 'Gerando preview compatível para o player...';
  previewOverlay.classList.remove('hidden');
  try {
    const url = await backend().GeneratePreview(state.video.info.path);
    if (url) {
      videoEl.src = url;
      videoEl.load();
    }
  } catch (err) {
    showToast(`Preview indisponível, mas você ainda pode cortar e exportar: ${err}`);
  } finally {
    previewOverlay.classList.add('hidden');
  }
}

// Video player events
videoEl.addEventListener('error', () => {
  if (state.video && !state.previewRequested) {
    requestPreviewProxy();
  }
});

videoEl.addEventListener('loadedmetadata', () => {
  if (state.duration <= 0 && isFinite(videoEl.duration)) {
    state.duration = videoEl.duration;
    state.trimEnd = state.duration;
    totalTimeEl.textContent = formatTime(state.duration);
    updateTimelineUI();
    recalculateMetrics();
  }
});

videoEl.addEventListener('play', () => { btnPlay.textContent = '❚❚'; });
videoEl.addEventListener('pause', () => { btnPlay.textContent = '▶'; });

videoEl.addEventListener('timeupdate', () => {
  const t = videoEl.currentTime;
  if (chkLoopTrim.checked && state.trimEnd > state.trimStart) {
    if (t >= state.trimEnd) {
      videoEl.currentTime = state.trimStart;
      if (videoEl.paused) return;
      videoEl.play().catch(() => {});
    }
  }
  currentTimeEl.textContent = formatTime(videoEl.currentTime);
  updatePlayhead();
});

function togglePlay() {
  if (!state.video) return;
  if (videoEl.paused) {
    if (videoEl.currentTime < state.trimStart || videoEl.currentTime >= state.trimEnd) {
      videoEl.currentTime = state.trimStart;
    }
    videoEl.play().catch(() => {});
  } else {
    videoEl.pause();
  }
}

// Timeline rendering & dragging
function updatePlayhead() {
  if (state.duration <= 0) return;
  const pct = Math.min(100, Math.max(0, (videoEl.currentTime / state.duration) * 100));
  playhead.style.left = `${pct}%`;
}

function updateTimelineUI() {
  const dur = state.duration || 1;
  const startPct = (state.trimStart / dur) * 100;
  const endPct = (state.trimEnd / dur) * 100;

  trimDimLeft.style.width = `${startPct}%`;
  trimDimRight.style.width = `${100 - endPct}%`;
  trimSelection.style.left = `${startPct}%`;
  trimSelection.style.width = `${Math.max(0, endPct - startPct)}%`;

  handleStart.style.left = `${startPct}%`;
  handleEnd.style.left = `${endPct}%`;

  const sFmt = formatTime(state.trimStart);
  const eFmt = formatTime(state.trimEnd);
  tooltipStart.textContent = sFmt;
  tooltipEnd.textContent = eFmt;
  if (document.activeElement !== inputStart) inputStart.value = sFmt;
  if (document.activeElement !== inputEnd) inputEnd.value = eFmt;

  const clipDur = Math.max(0, state.trimEnd - state.trimStart);
  clipDurationEl.textContent = formatTime(clipDur);
  updatePlayhead();
}

let dragMode = null; // 'start' | 'end' | 'seek'

function clientXToTime(clientX) {
  const rect = timelineTrack.getBoundingClientRect();
  const ratio = Math.min(1, Math.max(0, (clientX - rect.left) / rect.width));
  return ratio * state.duration;
}

handleStart.addEventListener('pointerdown', (e) => {
  e.stopPropagation();
  dragMode = 'start';
  handleStart.classList.add('dragging');
  handleStart.setPointerCapture(e.pointerId);
});

handleEnd.addEventListener('pointerdown', (e) => {
  e.stopPropagation();
  dragMode = 'end';
  handleEnd.classList.add('dragging');
  handleEnd.setPointerCapture(e.pointerId);
});

timelineTrack.addEventListener('pointerdown', (e) => {
  if (e.target.closest('.trim-handle')) return;
  dragMode = 'seek';
  timelineTrack.setPointerCapture(e.pointerId);
  const t = clientXToTime(e.clientX);
  videoEl.currentTime = t;
  updatePlayhead();
});

window.addEventListener('pointermove', (e) => {
  if (!dragMode || state.duration <= 0) return;
  const t = clientXToTime(e.clientX);
  const minGap = Math.min(0.2, state.duration * 0.01);

  if (dragMode === 'start') {
    state.trimStart = Math.max(0, Math.min(t, state.trimEnd - minGap));
    videoEl.currentTime = state.trimStart;
    updateTimelineUI();
    recalculateMetrics();
  } else if (dragMode === 'end') {
    state.trimEnd = Math.min(state.duration, Math.max(t, state.trimStart + minGap));
    videoEl.currentTime = state.trimEnd;
    updateTimelineUI();
    recalculateMetrics();
  } else if (dragMode === 'seek') {
    videoEl.currentTime = t;
    updatePlayhead();
  }
});

window.addEventListener('pointerup', () => {
  if (!dragMode) return;
  handleStart.classList.remove('dragging');
  handleEnd.classList.remove('dragging');
  dragMode = null;
});

// Exact time text inputs
inputStart.addEventListener('change', () => {
  const parsed = parseTime(inputStart.value);
  if (parsed !== null && parsed >= 0 && parsed < state.trimEnd - 0.1) {
    state.trimStart = parsed;
    videoEl.currentTime = parsed;
    updateTimelineUI();
    recalculateMetrics();
  } else {
    inputStart.value = formatTime(state.trimStart);
  }
});

inputEnd.addEventListener('change', () => {
  const parsed = parseTime(inputEnd.value);
  if (parsed !== null && parsed > state.trimStart + 0.1 && parsed <= state.duration) {
    state.trimEnd = parsed;
    videoEl.currentTime = parsed;
    updateTimelineUI();
    recalculateMetrics();
  } else {
    inputEnd.value = formatTime(state.trimEnd);
  }
});

// Bitrate / Size Lock Calculation (Client-side instant + matches Go backend formula)
function recalculateMetrics() {
  const clipDur = Math.max(0.05, state.trimEnd - state.trimStart);
  const hasAudio = state.video ? state.video.info.hasAudio : true;
  const effAudioKbps = hasAudio ? state.audioBitrateKbps : 0;

  if (state.lockMode === 'size') {
    const targetMB = Math.max(0.1, state.targetSizeMB);
    const usableBits = targetMB * 1024 * 1024 * 8 * 0.96;
    const totalKbps = usableBits / clipDur / 1000;
    const rawVideoKbps = Math.floor(totalKbps) - effAudioKbps;
    const videoKbps = Math.max(50, rawVideoKbps);

    state.calcBitrateKbps = videoKbps;
    displayLockedSize.textContent = `${targetMB.toFixed(1)} MB`;
    displayCalcBitrate.textContent = formatBitrate(videoKbps);

    if (videoKbps < 200 || rawVideoKbps < 50) {
      bitrateWarning.classList.remove('hidden');
    } else {
      bitrateWarning.classList.add('hidden');
    }
  } else {
    const vKbps = Math.max(50, state.lockedBitrateKbps);
    const totalBits = (vKbps + effAudioKbps) * 1000 * clipDur;
    const estMB = ((totalBits / 8) * 1.03) / (1024 * 1024);

    displayLockedBitrate.textContent = formatBitrate(vKbps);
    displayEstSize.textContent = `${estMB.toFixed(2)} MB`;
  }
}

function updateEncoderSummary() {
  if (!state.sysInfo || !state.sysInfo.ready) return;
  const cs = state.sysInfo.capabilities.codecs && state.sysInfo.capabilities.codecs[state.codec];
  if (!cs) return;

  const usingHW = state.useHW && cs.hwVerified && cs.hwEncoder;
  const encName = usingHW ? cs.hwEncoder : cs.swEncoder;
  const modeLabel = usingHW ? `GPU (${cs.hwLabel})` : 'CPU (Software)';
  const twoPass = !usingHW && state.lockMode === 'size' && (encName === 'libx264' || encName === 'libx265')
    ? ' · 2-Pass'
    : '';
  encoderSummary.innerHTML = `Encoder: <strong>${encName}</strong> · ${modeLabel}${twoPass}`;
}

// UI Bindings
$('btn-select-video').addEventListener('click', selectVideoDialog);
$('btn-open-another').addEventListener('click', selectVideoDialog);
btnPlay.addEventListener('click', togglePlay);

$('btn-set-in').addEventListener('click', () => {
  if (videoEl.currentTime < state.trimEnd - 0.1) {
    state.trimStart = videoEl.currentTime;
    updateTimelineUI();
    recalculateMetrics();
  }
});

$('btn-set-out').addEventListener('click', () => {
  if (videoEl.currentTime > state.trimStart + 0.1) {
    state.trimEnd = videoEl.currentTime;
    updateTimelineUI();
    recalculateMetrics();
  }
});

volumeSlider.addEventListener('input', () => {
  videoEl.volume = parseFloat(volumeSlider.value);
});

// Codec Selector
$('codec-selector').addEventListener('click', (e) => {
  const btn = e.target.closest('.seg-btn');
  if (!btn) return;
  document.querySelectorAll('#codec-selector .seg-btn').forEach((b) => b.classList.remove('active'));
  btn.classList.add('active');
  state.codec = btn.dataset.codec;
  updateEncoderSummary();
});

chkHW.addEventListener('change', () => {
  state.useHW = chkHW.checked;
  updateEncoderSummary();
});

// Lock Mode Selector
$('lock-mode-selector').addEventListener('click', (e) => {
  const btn = e.target.closest('.seg-btn');
  if (!btn) return;
  document.querySelectorAll('#lock-mode-selector .seg-btn').forEach((b) => b.classList.remove('active'));
  btn.classList.add('active');
  state.lockMode = btn.dataset.mode;

  panelLockSize.classList.toggle('active', state.lockMode === 'size');
  panelLockBitrate.classList.toggle('active', state.lockMode === 'bitrate');
  recalculateMetrics();
  updateEncoderSummary();
});

// Size Presets
$('size-presets').addEventListener('click', (e) => {
  const btn = e.target.closest('.preset-btn');
  if (!btn) return;
  document.querySelectorAll('#size-presets .preset-btn').forEach((b) => b.classList.remove('active'));
  btn.classList.add('active');

  if (btn.dataset.mb === 'custom') {
    state.isCustomSize = true;
    customSizeRow.classList.remove('hidden');
    state.targetSizeMB = parseFloat(inputCustomMB.value) || 25;
  } else {
    state.isCustomSize = false;
    customSizeRow.classList.add('hidden');
    state.targetSizeMB = parseFloat(btn.dataset.mb);
  }
  recalculateMetrics();
});

inputCustomMB.addEventListener('input', () => {
  const v = parseFloat(inputCustomMB.value);
  if (!isNaN(v) && v > 0) {
    state.targetSizeMB = v;
    recalculateMetrics();
  }
});

// Bitrate Slider + Number Input
sliderBitrate.addEventListener('input', () => {
  state.lockedBitrateKbps = parseInt(sliderBitrate.value, 10) || 1000;
  inputBitrate.value = state.lockedBitrateKbps;
  recalculateMetrics();
});

inputBitrate.addEventListener('input', () => {
  const v = parseInt(inputBitrate.value, 10);
  if (!isNaN(v) && v >= 50) {
    state.lockedBitrateKbps = v;
    if (v <= 25000) sliderBitrate.value = v;
    recalculateMetrics();
  }
});

selectAudio.addEventListener('change', () => {
  state.audioBitrateKbps = parseInt(selectAudio.value, 10) || 0;
  recalculateMetrics();
});

selectResolution.addEventListener('change', () => {
  state.maxHeight = parseInt(selectResolution.value, 10) || 0;
});

// Keyboard shortcuts
window.addEventListener('keydown', (e) => {
  if (!state.video || e.target.tagName === 'INPUT' || e.target.tagName === 'SELECT') return;
  if (e.code === 'Space') {
    e.preventDefault();
    togglePlay();
  } else if (e.key === '[') {
    $('btn-set-in').click();
  } else if (e.key === ']') {
    $('btn-set-out').click();
  } else if (e.key === 'ArrowLeft') {
    videoEl.currentTime = Math.max(0, videoEl.currentTime - 1);
  } else if (e.key === 'ArrowRight') {
    videoEl.currentTime = Math.min(state.duration, videoEl.currentTime + 1);
  }
});

// Export Flow
btnExport.addEventListener('click', async () => {
  if (!state.video) return;
  try {
    const outPath = await backend().ChooseExportPath(state.video.info.path, state.codec);
    if (!outPath) return;

    state.lastExportPath = outPath;
    modalTitle.textContent = 'Exportando Vídeo...';
    modalSubtitle.textContent = 'Iniciando FFmpeg...';
    progressFill.style.width = '0%';
    progressPct.textContent = '0%';
    progressSpeed.textContent = '';
    modalActionsRunning.classList.remove('hidden');
    modalActionsDone.classList.add('hidden');
    exportModal.classList.remove('hidden');

    videoEl.pause();

    await backend().StartExport({
      inputPath: state.video.info.path,
      outputPath: outPath,
      startSec: state.trimStart,
      endSec: state.trimEnd,
      codec: state.codec,
      hwAccel: state.useHW ? 'auto' : 'software',
      lockMode: state.lockMode,
      targetSizeMB: state.targetSizeMB,
      videoBitrateKbps: state.lockMode === 'size' ? state.calcBitrateKbps : state.lockedBitrateKbps,
      audioBitrateKbps: state.audioBitrateKbps,
      maxHeight: state.maxHeight,
      hasAudio: state.video.info.hasAudio,
    });
  } catch (err) {
    exportModal.classList.add('hidden');
    showToast(`Erro ao iniciar exportação: ${err}`);
  }
});

function handleExportProgress(p) {
  progressFill.style.width = `${p.percent}%`;
  progressPct.textContent = `${p.percent.toFixed(1)}%`;
  progressSpeed.textContent = p.speed ? `Velocidade: ${p.speed}` : '';
  modalSubtitle.textContent = `${p.stage} · Encoder: ${p.encoder}`;
}

function handleExportDone(res) {
  progressFill.style.width = '100%';
  progressPct.textContent = '100%';
  modalTitle.textContent = 'Exportação Concluída!';
  modalSubtitle.textContent =
    `Arquivo salvo (${res.outputSizeMB.toFixed(2)} MB) em ${res.elapsedSec}s usando ${res.encoderUsed}.`;
  modalActionsRunning.classList.add('hidden');
  modalActionsDone.classList.remove('hidden');
}

function handleExportError(errMsg) {
  modalTitle.textContent = 'Exportação Interrompida';
  modalSubtitle.textContent = errMsg;
  modalActionsRunning.classList.add('hidden');
  modalActionsDone.classList.remove('hidden');
}

$('btn-cancel-export').addEventListener('click', () => {
  backend().CancelExport();
});

$('btn-open-folder').addEventListener('click', () => {
  if (state.lastExportPath) {
    backend().OpenInFileManager(state.lastExportPath);
  }
});

$('btn-close-modal').addEventListener('click', () => {
  exportModal.classList.add('hidden');
});

// Start
window.addEventListener('DOMContentLoaded', init);

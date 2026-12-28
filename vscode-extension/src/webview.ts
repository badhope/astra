import { renderMarkdown } from './markdown';

type VsCodeApi = { postMessage(message: unknown): void };
declare function acquireVsCodeApi(): VsCodeApi;

interface SelectionContextPayload {
  text?: string;
  fileName?: string;
}

interface WebviewMessage {
  type?: string;
  history?: Array<{ role?: string; content?: string }>;
  models?: string[];
  model?: string;
  baseUrl?: string;
  hasApiKey?: boolean;
  text?: string;
  context?: SelectionContextPayload | null;
  delta?: string;
  content?: string;
  message?: string;
  kind?: string;
}

const vscode = acquireVsCodeApi();

function byId<T extends HTMLElement>(id: string): T {
  const element = document.getElementById(id);
  if (!element) throw new Error(`missing element #${id}`);
  return element as T;
}

const messagesEl = byId<HTMLDivElement>('messages');
const inputEl = byId<HTMLTextAreaElement>('input');
const modelEl = byId<HTMLSelectElement>('model');
const sendBtn = byId<HTMLButtonElement>('send');
const stopBtn = byId<HTMLButtonElement>('stop');
const clearBtn = byId<HTMLButtonElement>('clear');
const refreshBtn = byId<HTMLButtonElement>('refresh');
const settingsBtn = byId<HTMLButtonElement>('settings');
const noticeEl = byId<HTMLDivElement>('notice');
const contextEl = byId<HTMLDivElement>('context');
const contextTextEl = byId<HTMLSpanElement>('contextText');
const clearContextBtn = byId<HTMLButtonElement>('clearContext');

let streaming = false;
let currentAssistant: HTMLElement | null = null;
let currentAssistantRaw = '';
let currentContext: SelectionContextPayload | null = null;
let currentModel = '';

function setStreaming(on: boolean): void {
  streaming = on;
  sendBtn.style.display = on ? 'none' : '';
  stopBtn.style.display = on ? '' : 'none';
  sendBtn.disabled = on;
}

function scrollBottom(): void {
  messagesEl.scrollTop = messagesEl.scrollHeight;
}

function clearEmpty(): void {
  const empty = messagesEl.querySelector('.empty');
  if (empty) empty.remove();
}

function appendMessage(role: string, text: string, meta?: string): HTMLElement {
  clearEmpty();
  const div = document.createElement('div');
  div.className = `msg ${role}`;
  if (meta) {
    const label = document.createElement('span');
    label.className = 'meta';
    label.textContent = meta;
    div.appendChild(label);
  }
  const body = document.createElement('div');
  if (role === 'user') body.textContent = text;
  else body.innerHTML = renderMarkdown(text);
  div.appendChild(body);
  messagesEl.appendChild(div);
  scrollBottom();
  return body;
}

function resetAssistant(): void {
  currentAssistant = null;
  currentAssistantRaw = '';
}

function showNotice(text: string, kind?: string): void {
  if (!text) {
    noticeEl.className = 'notice';
    noticeEl.textContent = '';
    return;
  }
  noticeEl.className = `notice show ${kind === 'error' ? 'error' : 'info'}`;
  noticeEl.textContent = text;
}

function updateContext(ctx: SelectionContextPayload | null | undefined): void {
  currentContext = ctx || null;
  if (currentContext) {
    const fileName = currentContext.fileName || '选区';
    const length = String(currentContext.text || '').length;
    contextTextEl.textContent = `已带入选区：${fileName}（${length} 字符）`;
    contextEl.className = 'context show';
  } else {
    contextTextEl.textContent = '';
    contextEl.className = 'context';
  }
}

function setModels(models: unknown, selected: string): void {
  modelEl.innerHTML = '';
  const list = Array.isArray(models) ? (models as string[]).slice() : [];
  if (selected && list.indexOf(selected) < 0) list.unshift(selected);
  if (!list.length) {
    const option = document.createElement('option');
    option.value = '';
    option.textContent = '暂无模型（请配置 API Key）';
    modelEl.appendChild(option);
    return;
  }
  for (const name of list) {
    const option = document.createElement('option');
    option.value = name;
    option.textContent = name;
    if (name === selected) option.selected = true;
    modelEl.appendChild(option);
  }
  if (selected) currentModel = selected;
}

function send(): void {
  if (streaming) return;
  const text = inputEl.value.trim();
  if (!text && !currentContext) return;
  const ctx = currentContext;
  const realText = text || '请分析这段代码。';
  inputEl.value = '';
  updateContext(null);
  appendMessage('user', realText, ctx ? `附带选区：${ctx.fileName || '选区'}` : '');
  showNotice('');
  vscode.postMessage({ type: 'send', text, context: ctx || undefined });
}

sendBtn.addEventListener('click', send);
stopBtn.addEventListener('click', () => vscode.postMessage({ type: 'stop' }));
clearBtn.addEventListener('click', () => vscode.postMessage({ type: 'clear' }));
refreshBtn.addEventListener('click', () => vscode.postMessage({ type: 'refreshModels' }));
settingsBtn.addEventListener('click', () => vscode.postMessage({ type: 'openSettings' }));
clearContextBtn.addEventListener('click', () => updateContext(null));
modelEl.addEventListener('change', () => {
  currentModel = modelEl.value;
  vscode.postMessage({ type: 'selectModel', model: currentModel });
});
inputEl.addEventListener('keydown', (event) => {
  if (event.key === 'Enter' && !event.shiftKey && !event.isComposing) {
    event.preventDefault();
    send();
  }
});
messagesEl.addEventListener('click', (event) => {
  const target = event.target as HTMLElement | null;
  const anchor = target?.closest('a');
  if (!anchor) return;
  event.preventDefault();
  const href = anchor.getAttribute('href');
  if (href) vscode.postMessage({ type: 'openLink', url: href });
});

window.addEventListener('message', (event: MessageEvent<WebviewMessage>) => {
  const msg = event.data;
  if (!msg || typeof msg.type !== 'string') return;
  if (msg.type === 'state') {
    setModels(msg.models || [], msg.model || '');
    if (msg.baseUrl) document.title = `Astra · ${msg.baseUrl}`;
    messagesEl.innerHTML = '';
    if (!msg.history || !msg.history.length) {
      const empty = document.createElement('div');
      empty.className = 'empty';
      empty.textContent = '向 Astra 提问，或从编辑器右键选区使用「提问 / 解释 / 审查」。API Key 通过命令面板运行「Astra: 设置 API Key」保存。';
      messagesEl.appendChild(empty);
    } else {
      for (const item of msg.history) {
        appendMessage(item.role === 'user' ? 'user' : 'assistant', item.content || '', item.role === 'user' ? '' : 'Astra');
      }
    }
    if (!msg.hasApiKey) showNotice('尚未配置 API Key：请点击右上角 ⚙ 或运行命令「Astra: 设置 API Key」', 'info');
    return;
  }
  if (msg.type === 'ask') {
    updateContext(msg.context || null);
    const text = String(msg.text || '').trim();
    if (text) inputEl.value = text;
    send();
    return;
  }
  if (msg.type === 'start') {
    setStreaming(true);
    showNotice('');
    currentAssistantRaw = '';
    currentAssistant = appendMessage('assistant', '…', msg.model ? `Astra · ${msg.model}` : 'Astra');
    return;
  }
  if (msg.type === 'delta') {
    if (!currentAssistant) currentAssistant = appendMessage('assistant', '', 'Astra');
    currentAssistantRaw += String(msg.delta || '');
    currentAssistant.innerHTML = renderMarkdown(currentAssistantRaw);
    scrollBottom();
    return;
  }
  if (msg.type === 'done') {
    setStreaming(false);
    const text = String(msg.content || currentAssistantRaw || '');
    if (!currentAssistant) currentAssistant = appendMessage('assistant', text, 'Astra');
    else currentAssistant.innerHTML = renderMarkdown(text);
    resetAssistant();
    scrollBottom();
    return;
  }
  if (msg.type === 'stopped') {
    setStreaming(false);
    if (currentAssistant && !currentAssistantRaw) currentAssistant.innerHTML = '<em>已停止</em>';
    resetAssistant();
    return;
  }
  if (msg.type === 'error') {
    setStreaming(false);
    if (currentAssistant && !currentAssistantRaw && currentAssistant.parentElement) {
      currentAssistant.parentElement.remove();
    }
    resetAssistant();
    const message = String(msg.message || '请求失败');
    appendMessage('error', message, '请求失败');
    showNotice(message, 'error');
    if (/API Key|401|未授权/.test(message)) {
      const button = document.createElement('button');
      button.className = 'btn secondary';
      button.type = 'button';
      button.textContent = '设置 API Key';
      button.style.marginLeft = '6px';
      button.addEventListener('click', () => vscode.postMessage({ type: 'setApiKey' }));
      noticeEl.appendChild(button);
    }
    return;
  }
  if (msg.type === 'cleared') {
    setStreaming(false);
    resetAssistant();
    messagesEl.innerHTML = '<div class="empty">对话已清空。向 Astra 提问，或从编辑器右键选区使用「提问 / 解释 / 审查」。</div>';
    showNotice('');
    return;
  }
  if (msg.type === 'modelList') {
    setModels(msg.models || [], msg.model || '');
    return;
  }
  if (msg.type === 'model') {
    currentModel = msg.model || '';
    if (msg.models) setModels(msg.models, currentModel);
    else modelEl.value = currentModel;
    return;
  }
  if (msg.type === 'notice') {
    showNotice(String(msg.text || ''), msg.kind === 'error' ? 'error' : 'info');
  }
});

vscode.postMessage({ type: 'ready' });

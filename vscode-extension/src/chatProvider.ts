import { randomBytes } from 'node:crypto';
import * as vscode from 'vscode';

import { AstraApiError, AstraClient } from './client';
import type { ChatMessage } from './client';

export interface SelectionContext {
  text: string;
  fileName: string;
  languageId: string;
}

export interface AskPayload {
  text: string;
  context?: SelectionContext;
}

type IncomingMessage =
  | { type: 'ready' }
  | { type: 'send'; text?: string; context?: SelectionContext }
  | { type: 'stop' }
  | { type: 'clear' }
  | { type: 'selectModel'; model?: string }
  | { type: 'refreshModels' }
  | { type: 'openSettings' }
  | { type: 'setApiKey' };

const SECRET_KEY = 'astra.apiKey';
const HISTORY_KEY = 'astra.chat.history';
const SELECTED_MODEL_KEY = 'astra.chat.selectedModel';
const MAX_HISTORY_MESSAGES = 40;
const MAX_SELECTION_CHARS = 12000;

export class ChatProvider implements vscode.WebviewViewProvider {
  private readonly context: vscode.ExtensionContext;
  private view?: vscode.WebviewView;
  private webviewReady = false;
  private history: ChatMessage[];
  private models: string[] = [];
  private abortController?: AbortController;
  private sending = false;
  private pendingAsk?: AskPayload;

  constructor(context: vscode.ExtensionContext) {
    this.context = context;
    const saved = context.globalState.get<ChatMessage[]>(HISTORY_KEY, []);
    this.history = Array.isArray(saved) ? saved.filter((m) => m && typeof m.content === 'string') : [];
  }

  resolveWebviewView(view: vscode.WebviewView): void {
    this.view = view;
    this.webviewReady = false;
    view.webview.options = {
      enableScripts: true,
      localResourceRoots: [],
    };
    view.webview.html = this.getHtml(view.webview);
    view.onDidDispose(() => {
      this.view = undefined;
      this.webviewReady = false;
      this.abortController?.abort();
    });
    view.webview.onDidReceiveMessage((message: IncomingMessage) => {
      void this.handleMessage(message);
    });
  }

  dispose(): void {
    this.abortController?.abort();
  }

  private getConfig() {
    const config = vscode.workspace.getConfiguration('astra');
    return {
      baseUrl: config.get<string>('baseUrl', 'https://astra.badhope.top'),
      model: config.get<string>('model', ''),
      systemPrompt: config.get<string>('systemPrompt', ''),
      maxTokens: config.get<number>('maxTokens', 4096),
    };
  }

  private async getClient(): Promise<AstraClient> {
    const apiKey = (await this.context.secrets.get(SECRET_KEY)) || '';
    if (!apiKey.trim()) {
      throw new AstraApiError('还没有配置 Astra API Key，请运行命令「Astra: 设置 API Key」');
    }
    const { baseUrl } = this.getConfig();
    return new AstraClient(baseUrl, apiKey);
  }

  private async postState(): Promise<void> {
    if (!this.view || !this.webviewReady) return;
    const selected = this.selectedModel();
    const apiKey = (await this.context.secrets.get(SECRET_KEY)) || '';
    void this.view.webview.postMessage({
      type: 'state',
      history: this.history,
      models: this.models,
      model: selected || this.models[0] || '',
      hasApiKey: Boolean(apiKey.trim()),
      baseUrl: this.getConfig().baseUrl,
    });
  }

  private selectedModel(): string {
    const stored = this.context.globalState.get<string>(SELECTED_MODEL_KEY, '');
    return stored || this.getConfig().model || '';
  }

  private postNotice(text: string, kind: 'info' | 'error' = 'info'): void {
    if (!this.view) return;
    void this.view.webview.postMessage({ type: 'notice', text, kind });
  }

  async saveApiKey(key: string): Promise<{ ok: boolean; modelsCount?: number; error?: string }> {
    await this.context.secrets.store(SECRET_KEY, key.trim());
    this.models = [];
    await this.postState();
    try {
      await this.refreshModels();
      return { ok: true, modelsCount: this.models.length };
    } catch (err) {
      return { ok: true, error: err instanceof Error ? err.message : String(err) };
    }
  }

  async clearApiKey(): Promise<void> {
    await this.context.secrets.delete(SECRET_KEY);
    this.models = [];
    await this.postState();
  }

  async refreshModels(): Promise<string[]> {
    const client = await this.getClient();
    const models = await client.listModels();
    this.models = models;
    if (this.view && this.webviewReady) {
      void this.view.webview.postMessage({
        type: 'modelList',
        models,
        model: this.resolveModelName(models),
      });
    }
    return models;
  }

  private resolveModelName(models: string[]): string {
    const preferred = this.selectedModel();
    if (preferred && (models.length === 0 || models.includes(preferred))) return preferred;
    return models[0] || preferred || '';
  }

  private async ensureModel(): Promise<string> {
    if (!this.models.length) await this.refreshModels();
    const model = this.resolveModelName(this.models);
    if (!model) throw new AstraApiError('Astra 没有返回可用模型，请检查模型目录或稍后重试');
    if (!this.models.includes(model)) this.models = [model, ...this.models];
    return model;
  }

  async selectModel(): Promise<void> {
    try {
      await this.refreshModels();
    } catch (err) {
      const message = err instanceof Error ? err.message : String(err);
      const action = await vscode.window.showErrorMessage(`获取 Astra 模型失败：${message}`, '设置 API Key');
      if (action) await vscode.commands.executeCommand('astra.setApiKey');
      return;
    }
    const current = this.resolveModelName(this.models);
    const items = this.models.map((model) => ({ label: model, picked: model === current }));
    const picked = await vscode.window.showQuickPick(items, {
      placeHolder: current ? `当前模型：${current}` : '选择 Astra 模型',
      matchOnDescription: true,
    });
    if (!picked) return;
    await this.context.globalState.update(SELECTED_MODEL_KEY, picked.label);
    if (this.view && this.webviewReady) {
      void this.view.webview.postMessage({ type: 'model', model: picked.label, models: this.models });
    }
  }

  async setModelFromWebview(model: string): Promise<void> {
    if (!model) return;
    await this.context.globalState.update(SELECTED_MODEL_KEY, model);
  }

  async focus(): Promise<void> {
    try {
      await vscode.commands.executeCommand('astra.chatView.focus');
    } catch {
      await vscode.commands.executeCommand('workbench.view.extension.astra');
    }
  }

  async askSelection(context: SelectionContext, instruction: string): Promise<void> {
    const payload: AskPayload = { text: instruction, context };
    if (this.view && this.webviewReady) {
      void this.view.webview.postMessage({ type: 'ask', ...payload });
      await this.focus();
      return;
    }
    this.pendingAsk = payload;
    await this.focus();
  }

  async clearChat(): Promise<void> {
    this.abortController?.abort();
    this.abortController = undefined;
    this.history = [];
    await this.context.globalState.update(HISTORY_KEY, []);
    if (this.view && this.webviewReady) void this.view.webview.postMessage({ type: 'cleared' });
  }

  private async handleMessage(message: IncomingMessage): Promise<void> {
    if (!message || typeof message.type !== 'string') return;
    if (message.type === 'ready') {
      this.webviewReady = true;
      await this.postState();
      if (this.pendingAsk) {
        const payload = this.pendingAsk;
        this.pendingAsk = undefined;
        this.view?.webview.postMessage({ type: 'ask', ...payload });
      }
      return;
    }
    if (message.type === 'send') {
      await this.handleSend(message.text || '', message.context);
      return;
    }
    if (message.type === 'stop') {
      this.abortController?.abort();
      return;
    }
    if (message.type === 'clear') {
      await this.clearChat();
      return;
    }
    if (message.type === 'selectModel') {
      if (message.model) await this.setModelFromWebview(message.model);
      return;
    }
    if (message.type === 'refreshModels') {
      try {
        await this.refreshModels();
        this.postNotice('模型列表已刷新');
      } catch (err) {
        this.postNotice(err instanceof Error ? err.message : String(err), 'error');
      }
      return;
    }
    if (message.type === 'openSettings') {
      await vscode.commands.executeCommand('workbench.action.openSettings', 'astra');
      return;
    }
    if (message.type === 'setApiKey') {
      await vscode.commands.executeCommand('astra.setApiKey');
    }
  }

  private async handleSend(rawText: string, context?: SelectionContext): Promise<void> {
    const text = rawText.trim();
    if (!text && !context?.text) return;
    if (this.sending || this.abortController) {
      this.postNotice('请等待当前回复完成，或先点击「停止」');
      return;
    }
    this.sending = true;
    const settings = this.getConfig();
    let model = '';
    let client: AstraClient;
    try {
      model = await this.ensureModel();
      client = await this.getClient();
    } catch (err) {
      this.sending = false;
      await this.postStreamError(err);
      return;
    }
    let userText = text;
    if (context?.text) {
      const code = context.text.length > MAX_SELECTION_CHARS
        ? `${context.text.slice(0, MAX_SELECTION_CHARS)}\n…（选区过长，已截断）`
        : context.text;
      userText = `当前编辑器选区（${context.fileName}，语言 ${context.languageId || 'text'}）：\n\`\`\`${context.languageId || 'text'}\n${code}\n\`\`\`\n\n${text || '请分析这段代码。'}`;
    }
    const messages: ChatMessage[] = [];
    const systemPrompt = settings.systemPrompt.trim();
    if (systemPrompt) messages.push({ role: 'system', content: systemPrompt });
    for (const m of this.history.slice(-MAX_HISTORY_MESSAGES)) messages.push(m);
    messages.push({ role: 'user', content: userText });

    this.abortController = new AbortController();
    this.view?.webview.postMessage({ type: 'start', model, userText });
    try {
      const full = await client.streamChat(messages, model, {
        signal: this.abortController.signal,
        maxTokens: settings.maxTokens,
        onDelta: (delta) => {
          this.view?.webview.postMessage({ type: 'delta', delta });
        },
      });
      if (!full.trim()) throw new AstraApiError('模型返回了空内容');
      this.history.push({ role: 'user', content: userText }, { role: 'assistant', content: full });
      this.history = this.history.slice(-MAX_HISTORY_MESSAGES);
      await this.context.globalState.update(HISTORY_KEY, this.history);
      this.view?.webview.postMessage({ type: 'done', content: full });
    } catch (err) {
      if (err instanceof Error && err.name === 'AbortError') {
        this.view?.webview.postMessage({ type: 'stopped' });
      } else {
        await this.postStreamError(err);
      }
    } finally {
      this.abortController = undefined;
      this.sending = false;
    }
  }

  private async postStreamError(err: unknown): Promise<void> {
    let message = err instanceof Error ? err.message : String(err);
    const apiKey = (await this.context.secrets.get(SECRET_KEY)) || '';
    if (apiKey) message = message.split(apiKey).join('***');
    this.view?.webview.postMessage({ type: 'error', message });
  }

  private getHtml(webview: vscode.Webview): string {
    const nonce = randomBytes(16).toString('base64');
    const csp = `default-src 'none'; style-src 'unsafe-inline'; script-src 'nonce-${nonce}'; img-src data:;`;
    return `<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="UTF-8" />
<meta http-equiv="Content-Security-Policy" content="${csp}" />
<meta name="viewport" content="width=device-width, initial-scale=1.0" />
<style>
  :root { color-scheme: light dark; }
  * { box-sizing: border-box; }
  body {
    margin: 0; padding: 0; color: var(--vscode-foreground);
    background: var(--vscode-sideBar-background);
    font-family: var(--vscode-font-family);
    font-size: var(--vscode-font-size);
    height: 100vh; overflow: hidden;
  }
  #app { display: flex; flex-direction: column; height: 100vh; }
  .topbar {
    display: flex; align-items: center; gap: 6px; padding: 8px 10px;
    border-bottom: 1px solid var(--vscode-sideBarSectionHeader-border, var(--vscode-panel-border));
  }
  .topbar select {
    flex: 1; min-width: 0; height: 26px; padding: 0 6px;
    color: var(--vscode-dropdown-foreground); background: var(--vscode-dropdown-background);
    border: 1px solid var(--vscode-dropdown-border); border-radius: 4px;
  }
  .icon-btn {
    flex: none; width: 26px; height: 26px; border: 0; border-radius: 4px; cursor: pointer;
    color: var(--vscode-icon-foreground); background: transparent;
  }
  .icon-btn:hover { background: var(--vscode-toolbar-hoverBackground); }
  .messages { flex: 1; overflow-y: auto; padding: 10px; display: flex; flex-direction: column; gap: 8px; }
  .empty { color: var(--vscode-descriptionForeground); font-size: 12px; line-height: 1.6; padding: 10px 4px; }
  .msg { max-width: 100%; padding: 8px 10px; border-radius: 8px; line-height: 1.5; word-break: break-word; white-space: normal; }
  .msg.user { align-self: flex-end; max-width: 90%; background: var(--vscode-button-background); color: var(--vscode-button-foreground); }
  .msg.assistant { background: var(--vscode-editorWidget-background); border: 1px solid var(--vscode-panel-border); }
  .msg.error { background: var(--vscode-inputValidation-errorBackground); border: 1px solid var(--vscode-inputValidation-errorBorder); color: var(--vscode-errorForeground); }
  .msg .meta { display: block; font-size: 10px; opacity: .65; margin-bottom: 3px; }
  .msg pre { margin: 6px 0; padding: 7px 8px; overflow-x: auto; border-radius: 4px; background: var(--vscode-textCodeBlock-background); font-family: var(--vscode-editor-font-family); font-size: 12px; white-space: pre; }
  .msg code { font-family: var(--vscode-editor-font-family); font-size: 12px; }
  .msg :not(pre) > code { padding: 1px 4px; border-radius: 3px; background: var(--vscode-textCodeBlock-background); }
  .context {
    display: none; margin: 0 10px 6px; padding: 6px 8px; border-radius: 5px; font-size: 11px;
    border: 1px solid var(--vscode-panel-border); background: var(--vscode-editorWidget-background);
    align-items: center; justify-content: space-between; gap: 6px;
  }
  .context.show { display: flex; }
  .context span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .context button { border: 0; background: transparent; color: var(--vscode-textLink-foreground); cursor: pointer; font-size: 11px; }
  .composer { padding: 8px 10px 10px; border-top: 1px solid var(--vscode-panel-border); }
  textarea {
    width: 100%; min-height: 58px; max-height: 180px; resize: vertical; padding: 7px 8px;
    color: var(--vscode-input-foreground); background: var(--vscode-input-background);
    border: 1px solid var(--vscode-input-border, var(--vscode-panel-border)); border-radius: 5px;
    font-family: var(--vscode-font-family); font-size: var(--vscode-font-size); line-height: 1.45; outline: none;
  }
  textarea:focus { border-color: var(--vscode-focusBorder); }
  .actions { display: flex; align-items: center; gap: 6px; margin-top: 6px; }
  .hint { flex: 1; color: var(--vscode-descriptionForeground); font-size: 10px; }
  .btn {
    height: 26px; padding: 0 10px; border: 0; border-radius: 4px; cursor: pointer;
    color: var(--vscode-button-foreground); background: var(--vscode-button-background); font-size: 12px;
  }
  .btn:hover { background: var(--vscode-button-hoverBackground); }
  .btn.secondary { color: var(--vscode-button-secondaryForeground); background: var(--vscode-button-secondaryBackground); }
  .btn:disabled { opacity: .45; cursor: default; }
  .notice { display: none; margin: 6px 10px 0; padding: 6px 8px; border-radius: 4px; font-size: 11px; }
  .notice.show { display: block; }
  .notice.info { background: var(--vscode-editorInfo-background, var(--vscode-editorWidget-background)); border: 1px solid var(--vscode-editorInfo-border, var(--vscode-panel-border)); }
  .notice.error { background: var(--vscode-inputValidation-errorBackground); border: 1px solid var(--vscode-inputValidation-errorBorder); }
</style>
</head>
<body>
<div id="app">
  <div class="topbar">
    <select id="model" title="选择模型"></select>
    <button id="refresh" class="icon-btn" title="刷新模型列表">⟳</button>
    <button id="settings" class="icon-btn" title="打开 Astra 设置">⚙</button>
  </div>
  <div id="notice" class="notice"></div>
  <div id="messages" class="messages"><div class="empty">向 Astra 提问，或从编辑器右键选区使用「提问 / 解释 / 审查」。API Key 通过命令面板运行「Astra: 设置 API Key」保存。</div></div>
  <div id="context" class="context"><span id="contextText"></span><button id="clearContext" type="button">移除选区</button></div>
  <div class="composer">
    <textarea id="input" placeholder="输入问题，Enter 发送，Shift+Enter 换行"></textarea>
    <div class="actions">
      <span class="hint">Astra OpenAI 兼容网关 · 流式回复</span>
      <button id="clear" class="btn secondary" type="button" title="清空对话">清空</button>
      <button id="stop" class="btn secondary" type="button" style="display:none">停止</button>
      <button id="send" class="btn" type="button">发送</button>
    </div>
  </div>
</div>
<script nonce="${nonce}">
(function () {
  const vscode = acquireVsCodeApi();
  const messagesEl = document.getElementById('messages');
  const inputEl = document.getElementById('input');
  const modelEl = document.getElementById('model');
  const sendBtn = document.getElementById('send');
  const stopBtn = document.getElementById('stop');
  const clearBtn = document.getElementById('clear');
  const refreshBtn = document.getElementById('refresh');
  const settingsBtn = document.getElementById('settings');
  const noticeEl = document.getElementById('notice');
  const contextEl = document.getElementById('context');
  const contextTextEl = document.getElementById('contextText');
  const clearContextBtn = document.getElementById('clearContext');

  let streaming = false;
  let currentAssistant = null;
  let currentAssistantRaw = '';
  let currentContext = null;
  let currentModel = '';

  function esc(value) {
    return String(value).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
  }
  function renderMarkdown(text) {
    const parts = String(text || '').split('\\x60\\x60\\x60');
    let html = '';
    for (let i = 0; i < parts.length; i++) {
      if (i % 2 === 1) {
        let code = parts[i];
        const nl = code.indexOf('\\n');
        if (nl >= 0) code = code.slice(nl + 1);
        html += '<pre><code>' + esc(code.replace(/\\n$/, '')) + '</code></pre>';
      } else {
        html += esc(parts[i])
          .replace(/\\x60([^\\x60\\n]+)\\x60/g, '<code>$1</code>')
          .replace(/\\*\\*([^*]+)\\*\\*/g, '<strong>$1</strong>')
          .replace(/\\n/g, '<br>');
      }
    }
    return html;
  }
  function setStreaming(on) {
    streaming = on;
    sendBtn.style.display = on ? 'none' : '';
    stopBtn.style.display = on ? '' : 'none';
    sendBtn.disabled = on;
  }
  function scrollBottom() {
    messagesEl.scrollTop = messagesEl.scrollHeight;
  }
  function clearEmpty() {
    const empty = messagesEl.querySelector('.empty');
    if (empty) empty.remove();
  }
  function appendMessage(role, text, meta) {
    clearEmpty();
    const div = document.createElement('div');
    div.className = 'msg ' + role;
    if (meta) {
      const m = document.createElement('span');
      m.className = 'meta';
      m.textContent = meta;
      div.appendChild(m);
    }
    const body = document.createElement('div');
    if (role === 'user') body.textContent = text;
    else body.innerHTML = renderMarkdown(text);
    div.appendChild(body);
    messagesEl.appendChild(div);
    scrollBottom();
    return body;
  }
  function resetAssistant() {
    currentAssistant = null;
    currentAssistantRaw = '';
  }
  function showNotice(text, kind) {
    if (!text) {
      noticeEl.className = 'notice';
      noticeEl.textContent = '';
      return;
    }
    noticeEl.className = 'notice show ' + (kind === 'error' ? 'error' : 'info');
    noticeEl.textContent = text;
  }
  function updateContext(ctx) {
    currentContext = ctx || null;
    if (currentContext) {
      contextTextEl.textContent = '已带入选区：' + currentContext.fileName + '（' + currentContext.text.length + ' 字符）';
      contextEl.className = 'context show';
    } else {
      contextTextEl.textContent = '';
      contextEl.className = 'context';
    }
  }
  function setModels(models, selected) {
    modelEl.innerHTML = '';
    const list = Array.isArray(models) ? models.slice() : [];
    if (selected && list.indexOf(selected) < 0) list.unshift(selected);
    if (!list.length) {
      const opt = document.createElement('option');
      opt.value = '';
      opt.textContent = '暂无模型（请配置 API Key）';
      modelEl.appendChild(opt);
      return;
    }
    list.forEach(function (name) {
      const opt = document.createElement('option');
      opt.value = name;
      opt.textContent = name;
      if (name === selected) opt.selected = true;
      modelEl.appendChild(opt);
    });
    if (selected) currentModel = selected;
  }
  function send() {
    if (streaming) return;
    const text = inputEl.value.trim();
    if (!text && !currentContext) return;
    const ctx = currentContext;
    const realText = text || '请分析这段代码。';
    inputEl.value = '';
    updateContext(null);
    appendMessage('user', realText, ctx ? '附带选区：' + ctx.fileName : '');
    showNotice('');
    vscode.postMessage({ type: 'send', text: text, context: ctx || undefined });
  }

  sendBtn.addEventListener('click', send);
  stopBtn.addEventListener('click', function () { vscode.postMessage({ type: 'stop' }); });
  clearBtn.addEventListener('click', function () { vscode.postMessage({ type: 'clear' }); });
  refreshBtn.addEventListener('click', function () { vscode.postMessage({ type: 'refreshModels' }); });
  settingsBtn.addEventListener('click', function () { vscode.postMessage({ type: 'openSettings' }); });
  clearContextBtn.addEventListener('click', function () { updateContext(null); });
  modelEl.addEventListener('change', function () {
    currentModel = modelEl.value;
    vscode.postMessage({ type: 'selectModel', model: currentModel });
  });
  inputEl.addEventListener('keydown', function (e) {
    if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) {
      e.preventDefault();
      send();
    }
  });

  window.addEventListener('message', function (event) {
    const msg = event.data;
    if (!msg || typeof msg.type !== 'string') return;
    if (msg.type === 'state') {
      setModels(msg.models || [], msg.model || '');
      if (msg.baseUrl) document.title = 'Astra · ' + msg.baseUrl;
      messagesEl.innerHTML = '';
      if (!msg.history || !msg.history.length) {
        const empty = document.createElement('div');
        empty.className = 'empty';
        empty.textContent = '向 Astra 提问，或从编辑器右键选区使用「提问 / 解释 / 审查」。API Key 通过命令面板运行「Astra: 设置 API Key」保存。';
        messagesEl.appendChild(empty);
      } else {
        msg.history.forEach(function (m) {
          appendMessage(m.role === 'user' ? 'user' : 'assistant', m.content, m.role === 'user' ? '' : 'Astra');
        });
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
      currentAssistant = appendMessage('assistant', '…', msg.model ? 'Astra · ' + msg.model : 'Astra');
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
      if (currentAssistant && !currentAssistantRaw) {
        currentAssistant.innerHTML = '<em>已停止</em>';
      }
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
        const btn = document.createElement('button');
        btn.className = 'btn secondary';
        btn.type = 'button';
        btn.textContent = '设置 API Key';
        btn.style.marginLeft = '6px';
        btn.addEventListener('click', function () { vscode.postMessage({ type: 'setApiKey' }); });
        noticeEl.appendChild(btn);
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
})();
</script>
</body>
</html>`;
  }
}

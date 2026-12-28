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
  | { type: 'openLink'; url?: string }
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
      localResourceRoots: [vscode.Uri.joinPath(this.context.extensionUri, 'media')],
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
    if (message.type === 'openLink') {
      const target = String(message.url || '').trim();
      if (!target) return;
      try {
        const uri = vscode.Uri.parse(target);
        if (['http', 'https', 'mailto'].includes(uri.scheme)) {
          await vscode.env.openExternal(uri);
        }
      } catch {
        // ignore malformed links from model output
      }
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
    const scriptUri = webview.asWebviewUri(
      vscode.Uri.joinPath(this.context.extensionUri, 'media', 'webview.js')
    );
    const styleUri = webview.asWebviewUri(
      vscode.Uri.joinPath(this.context.extensionUri, 'media', 'webview.css')
    );
    const csp = [
      "default-src 'none'",
      `style-src ${webview.cspSource} 'unsafe-inline'`,
      `script-src 'nonce-${nonce}' ${webview.cspSource}`,
      `img-src data: ${webview.cspSource}`,
    ].join('; ') + ';';
    return `<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="UTF-8" />
<meta http-equiv="Content-Security-Policy" content="${csp}" />
<meta name="viewport" content="width=device-width, initial-scale=1.0" />
<link rel="stylesheet" href="${styleUri.toString()}" />
<title>Astra</title>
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
<script nonce="${nonce}" src="${scriptUri.toString()}"></script>
</body>
</html>`;
  }
}

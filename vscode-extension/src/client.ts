export interface ChatMessage {
  role: 'system' | 'user' | 'assistant';
  content: string;
}

export interface StreamChatOptions {
  signal?: AbortSignal;
  maxTokens?: number;
  temperature?: number;
  onDelta?: (delta: string) => void;
}

export class AstraApiError extends Error {
  readonly status?: number;

  constructor(message: string, status?: number) {
    super(message);
    this.name = 'AstraApiError';
    this.status = status;
  }
}

export function normalizeBaseUrl(raw: string): string {
  const trimmed = (raw || '').trim();
  const fallback = 'https://astra.badhope.top';
  const input = trimmed || fallback;
  let url: URL;
  try {
    url = new URL(input);
  } catch {
    throw new AstraApiError('Astra 服务地址格式无效，请填写例如 https://astra.badhope.top');
  }
  if (url.protocol !== 'http:' && url.protocol !== 'https:') {
    throw new AstraApiError('Astra 服务地址必须以 http:// 或 https:// 开头');
  }
  let pathname = url.pathname.replace(/\/+$/, '');
  if (pathname.endsWith('/v1')) pathname = pathname.slice(0, -3);
  url.pathname = pathname || '/';
  url.search = '';
  url.hash = '';
  return url.toString().replace(/\/$/, '');
}

export function buildEndpoint(baseUrl: string, path: string): string {
  const normalizedPath = path.startsWith('/') ? path : `/${path}`;
  return `${normalizeBaseUrl(baseUrl)}${normalizedPath}`;
}

/** 解析 OpenAI 兼容 SSE 流；支持跨 chunk 的分隔符，过滤注释与空行。 */
export class SseParser {
  private buffer = '';
  private readonly onData: (data: string) => void;

  constructor(onData: (data: string) => void) {
    this.onData = onData;
  }

  feed(chunk: string): void {
    this.buffer += chunk;
    for (;;) {
      const match = /\r?\n\r?\n/.exec(this.buffer);
      if (!match || match.index === undefined) break;
      const block = this.buffer.slice(0, match.index);
      this.buffer = this.buffer.slice(match.index + match[0].length);
      this.dispatch(block);
    }
  }

  flush(): void {
    const remaining = this.buffer;
    this.buffer = '';
    if (remaining.trim()) this.dispatch(remaining);
  }

  private dispatch(block: string): void {
    for (const line of block.split(/\r?\n/)) {
      if (!line.startsWith('data:')) continue;
      const data = line.slice(5).trimStart();
      if (data) this.onData(data);
    }
  }
}

async function readHttpError(response: Response): Promise<AstraApiError> {
  let message = `HTTP ${response.status}`;
  let text = '';
  try {
    text = await response.text();
    const parsed = JSON.parse(text) as { error?: { message?: string }; message?: string };
    if (parsed?.error?.message) message = String(parsed.error.message);
    else if (parsed?.message) message = String(parsed.message);
  } catch {
    if (text.trim()) message = text.trim().slice(0, 240);
  }
  if (response.status === 401) message = `API Key 无效或未授权（HTTP 401）：${message}`;
  else if (response.status === 403) message = `没有调用权限或额度不足（HTTP 403）：${message}`;
  else if (response.status === 429) message = `请求过于频繁或额度受限（HTTP 429）：${message}`;
  return new AstraApiError(message, response.status);
}

export class AstraClient {
  private readonly baseUrl: string;
  private readonly apiKey: string;
  private readonly fetchImpl: typeof fetch;

  constructor(baseUrl: string, apiKey: string, fetchImpl: typeof fetch = fetch) {
    this.baseUrl = normalizeBaseUrl(baseUrl);
    this.apiKey = apiKey.trim();
    this.fetchImpl = fetchImpl;
  }

  private authHeaders(extra?: Record<string, string>): Record<string, string> {
    if (!this.apiKey) throw new AstraApiError('还没有配置 Astra API Key，请运行命令 Astra: 设置 API Key');
    return {
      Authorization: `Bearer ${this.apiKey}`,
      ...(extra || {}),
    };
  }

  async listModels(): Promise<string[]> {
    const response = await this.fetchImpl(buildEndpoint(this.baseUrl, '/v1/models'), {
      method: 'GET',
      headers: this.authHeaders(),
    });
    if (!response.ok) throw await readHttpError(response);
    const json = (await response.json()) as { data?: Array<{ id?: string }> };
    const ids = new Set<string>();
    for (const item of json?.data || []) {
      const id = String(item?.id || '').trim();
      if (id) ids.add(id);
    }
    return [...ids].sort((a, b) => a.localeCompare(b));
  }

  async streamChat(
    messages: ChatMessage[],
    model: string,
    options: StreamChatOptions = {}
  ): Promise<string> {
    const body: Record<string, unknown> = {
      model,
      messages,
      stream: true,
    };
    if (options.maxTokens) body.max_tokens = options.maxTokens;
    if (options.temperature !== undefined) body.temperature = options.temperature;

    const response = await this.fetchImpl(buildEndpoint(this.baseUrl, '/v1/chat/completions'), {
      method: 'POST',
      headers: this.authHeaders({ 'Content-Type': 'application/json' }),
      body: JSON.stringify(body),
      signal: options.signal,
    });
    if (!response.ok) throw await readHttpError(response);

    const contentType = (response.headers.get('content-type') || '').toLowerCase();
    if (contentType.includes('application/json')) {
      const json = (await response.json()) as {
        choices?: Array<{ message?: { content?: string }; text?: string }>;
      };
      const content = json?.choices?.[0]?.message?.content ?? json?.choices?.[0]?.text ?? '';
      if (content) options.onDelta?.(content);
      return content;
    }
    if (!response.body) throw new AstraApiError('Astra 返回了空响应');

    const reader = response.body.getReader();
    const decoder = new TextDecoder();
    let full = '';
    let finished = false;
    const parser = new SseParser((data) => {
      if (data === '[DONE]') {
        finished = true;
        return;
      }
      const payload = JSON.parse(data) as {
        error?: { message?: string };
        choices?: Array<{ delta?: { content?: string }; text?: string }>;
      };
      if (payload?.error?.message) throw new AstraApiError(String(payload.error.message));
      const delta = payload?.choices?.[0]?.delta?.content ?? payload?.choices?.[0]?.text ?? '';
      if (delta) {
        full += delta;
        options.onDelta?.(delta);
      }
    });
    try {
      while (!finished) {
        const { value, done } = await reader.read();
        if (done) break;
        parser.feed(decoder.decode(value, { stream: true }));
      }
      parser.feed(decoder.decode());
      parser.flush();
    } finally {
      reader.releaseLock();
    }
    return full;
  }
}

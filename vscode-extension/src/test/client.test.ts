import assert from 'node:assert/strict';
import test from 'node:test';

import { AstraApiError, AstraClient, buildEndpoint, normalizeBaseUrl } from '../client';
import type { ChatMessage } from '../client';

function sseResponse(chunks: string[], status = 200, contentType = 'text/event-stream'): Response {
  const encoder = new TextEncoder();
  return new Response(
    new ReadableStream({
      start(controller) {
        for (const chunk of chunks) controller.enqueue(encoder.encode(chunk));
        controller.close();
      },
    }),
    { status, headers: { 'content-type': contentType } }
  );
}

test('normalizeBaseUrl strips trailing slashes and duplicate /v1 suffix', () => {
  assert.equal(normalizeBaseUrl('https://astra.badhope.top/'), 'https://astra.badhope.top');
  assert.equal(normalizeBaseUrl('https://astra.badhope.top/v1/'), 'https://astra.badhope.top');
  assert.equal(normalizeBaseUrl('  https://demo.example.com/api/v1  '), 'https://demo.example.com/api');
  assert.equal(buildEndpoint('https://astra.badhope.top/v1', '/v1/models'), 'https://astra.badhope.top/v1/models');
  assert.throws(() => normalizeBaseUrl('ftp://bad.example.com'), AstraApiError);
});

test('streamChat handles CRLF, keepalive comments and chunk boundaries', async () => {
  const deltas: string[] = [];
  const mockFetch = (async () =>
    sseResponse([
      'data: {"choices":[{"delta":{"content":"你"}}]}\r\n\r\ndata: [DO',
      'NE]\n\n: keepalive\n\ndata: {"choices":[{"delta":{"content":"好"}}]}',
    ])) as typeof fetch;
  const client = new AstraClient('https://astra.badhope.top', 'sk-test', mockFetch);
  const content = await client.streamChat([{ role: 'user', content: 'hi' }], 'test-model', {
    onDelta: (delta) => deltas.push(delta),
  });
  assert.equal(content, '你好');
  assert.deepEqual(deltas, ['你', '好']);
});

test('streamChat rejects malformed SSE payloads with a friendly error', async () => {
  const mockFetch = (async () => sseResponse(['data: not-json\n\n'])) as typeof fetch;
  const client = new AstraClient('https://astra.badhope.top', 'sk-test', mockFetch);
  await assert.rejects(
    () => client.streamChat([{ role: 'user', content: 'hi' }], 'test-model'),
    (err: unknown) => err instanceof AstraApiError && /无法解析/.test(err.message)
  );
});

test('listModels sends bearer token and sorts unique model ids', async () => {
  let requestedUrl = '';
  let authHeader = '';
  const mockFetch = (async (input: string | URL, init?: RequestInit) => {
    requestedUrl = String(input);
    const headers = init?.headers as Record<string, string>;
    authHeader = headers.Authorization;
    return new Response(
      JSON.stringify({ data: [{ id: 'z-model' }, { id: 'a-model' }, { id: 'a-model' }] }),
      { status: 200, headers: { 'content-type': 'application/json' } }
    );
  }) as typeof fetch;
  const client = new AstraClient('https://astra.badhope.top/v1', 'sk-test', mockFetch);
  assert.deepEqual(await client.listModels(), ['a-model', 'z-model']);
  assert.equal(requestedUrl, 'https://astra.badhope.top/v1/models');
  assert.equal(authHeader, 'Bearer sk-test');
});

test('streamChat accumulates SSE deltas and reports [DONE]', async () => {
  const deltas: string[] = [];
  const mockFetch = (async () =>
    sseResponse([
      'data: {"choices":[{"delta":{"content":"你"}}]}\n\n',
      'data: {"choices":[{"delta":{"content":"好"}}]}\n\ndata: [DONE]\n\n',
    ])) as typeof fetch;
  const messages: ChatMessage[] = [{ role: 'user', content: '打个招呼' }];
  const client = new AstraClient('https://astra.badhope.top', 'sk-test', mockFetch);
  const content = await client.streamChat(messages, 'test-model', { onDelta: (d) => deltas.push(d) });
  assert.equal(content, '你好');
  assert.deepEqual(deltas, ['你', '好']);
});

test('streamChat reads JSON responses and surfaces sanitized HTTP errors', async () => {
  const jsonFetch = (async () =>
    new Response(JSON.stringify({ choices: [{ message: { content: '非流式回复' } }] }), {
      status: 200,
      headers: { 'content-type': 'application/json' },
    })) as typeof fetch;
  const jsonClient = new AstraClient('https://astra.badhope.top', 'sk-test', jsonFetch);
  assert.equal(await jsonClient.streamChat([{ role: 'user', content: 'hi' }], 'test-model'), '非流式回复');

  const errorFetch = (async () =>
    new Response(JSON.stringify({ error: { message: 'invalid token' } }), {
      status: 401,
      headers: { 'content-type': 'application/json' },
    })) as typeof fetch;
  const errorClient = new AstraClient('https://astra.badhope.top', 'sk-secret', errorFetch);
  await assert.rejects(
    () => errorClient.streamChat([{ role: 'user', content: 'hi' }], 'test-model'),
    (err: unknown) => err instanceof AstraApiError && err.status === 401 && /API Key/.test(err.message) && !err.message.includes('sk-secret')
  );
});

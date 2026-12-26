import { describe, expect, it, vi } from 'vitest'

import { streamChat } from './stream'

function sseResponse(chunks: string[]) {
  const encoder = new TextEncoder()
  return new Response(
    new ReadableStream({
      start(controller) {
        for (const chunk of chunks) controller.enqueue(encoder.encode(chunk))
        controller.close()
      },
    }),
    { status: 200, headers: { 'content-type': 'text/event-stream' } }
  )
}

describe('streamChat', () => {
  it('parses chunked SSE through eventsource-parser', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async () =>
        sseResponse([
          'data: {"choices":[{"delta":{"reasoning_content":"思"}}]}\n\n',
          'data: {"choices":[{"delta":{"content":"你"}}]}\n\ndata: {"choices":[{"delta":{"content":"好"}}]}\n\n',
          'data: {"usage":{"prompt_tokens":10,"completion_tokens":2,"total_tokens":12}}\n\n',
          'data: [DONE]\n\n',
        ])
      )
    )
    const content: string[] = []
    const reasoning: string[] = []
    const usage: unknown[] = []
    const { promise } = streamChat(
      { model: 'test-model', messages: [] },
      {
        isLoggedIn: false,
        onContent: (c) => content.push(c),
        onReasoning: (c) => reasoning.push(c),
        onUsage: (u) => usage.push(u),
      }
    )
    const result = await promise
    expect(result.ok).toBe(true)
    expect(reasoning.join('')).toBe('思')
    expect(content.join('')).toBe('你好')
    expect(usage).toHaveLength(1)
  })

  it('still reports empty SSE streams and JSON error payloads', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => sseResponse(['data: [DONE]\n\n'])))
    const empty = await streamChat({ model: 'x', messages: [] }, { isLoggedIn: false }).promise
    expect(empty.ok).toBe(false)
    expect(empty.code).toBe('empty_response')

    vi.stubGlobal(
      'fetch',
      vi.fn(
        async () =>
          new Response(JSON.stringify({ error: { message: '余额不足', type: 'insufficient_quota' } }), {
            status: 200,
            headers: { 'content-type': 'application/json' },
          })
      )
    )
    const jsonErr = await streamChat({ model: 'x', messages: [] }, { isLoggedIn: false }).promise
    expect(jsonErr.ok).toBe(false)
    expect(jsonErr.error).toBe('余额不足')
  })
})

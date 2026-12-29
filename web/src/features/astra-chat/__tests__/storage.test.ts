import { describe, expect, it } from 'vitest'

import { normalizeConversations } from '../storage'
import type { Conversation } from '../types'

function baseConv(overrides: Partial<Conversation> = {}): Conversation {
  return {
    id: 'c1',
    title: 't',
    createdAt: 1,
    updatedAt: Date.now(),
    mode: 'single',
    tier: 'balanced',
    compareModels: [],
    deepThink: true,
    webSearch: false,
    systemPrompt: '',
    temperature: 0.7,
    turns: [],
    ...overrides,
  }
}

describe('normalizeConversations task options', () => {
  it('fills safe defaults for legacy conversations', () => {
    const [got] = normalizeConversations([baseConv()])
    expect(got.agentGoalMode).toBe(false)
    expect(got.agentGoal).toBe('')
    expect(got.agentAcceptance).toBe('')
    expect(got.agentAllowlist).toBe('')
  })

  it('preserves per-conversation goal and network allowlist settings', () => {
    const [got] = normalizeConversations([
      baseConv({
        agentGoalMode: true,
        agentGoal: '通过全部单测',
        agentAcceptance: 'go test ./...',
        agentAllowlist: 'api.example.com, cdn.example.com',
      }),
    ])
    expect(got.agentGoalMode).toBe(true)
    expect(got.agentGoal).toBe('通过全部单测')
    expect(got.agentAcceptance).toBe('go test ./...')
    expect(got.agentAllowlist).toBe('api.example.com, cdn.example.com')
  })
})

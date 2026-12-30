import { describe, expect, it, beforeEach } from 'vitest'
import { loadChatPresets, removeChatPreset, upsertChatPreset } from './presets'

describe('chat presets storage', () => {
  beforeEach(() => {
    localStorage.clear()
  })
  it('upserts and removes presets', () => {
    let presets = upsertChatPreset([], { name: '周报模板', prompt: '帮我整理周报', model: 'gpt-4o', deepThink: true })
    expect(presets).toHaveLength(1)
    expect(loadChatPresets()[0].prompt).toBe('帮我整理周报')
    const id = presets[0].id
    presets = upsertChatPreset(presets, { id, name: '周报模板2', prompt: '改一下' })
    expect(presets[0].name).toBe('周报模板2')
    expect(removeChatPreset(presets, id)).toHaveLength(0)
  })
})

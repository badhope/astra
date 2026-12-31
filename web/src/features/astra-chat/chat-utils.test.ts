import { describe, expect, it } from 'vitest'
import { deriveAgentTitle, fmtCost, looksLikeAgentTask } from './chat-utils'

describe('chat-utils', () => {
  it('derives concise agent titles from prompts', () => {
    expect(deriveAgentTitle('请帮我整理一个项目报告')).toBe('整理一个项目报告')
    expect(deriveAgentTitle('')).toBe('Agent 任务')
  })

  it('detects workspace work tasks', () => {
    expect(looksLikeAgentTask('帮我创建一个 Python 脚本文件', [])).toBe(true)
    expect(looksLikeAgentTask('你好，介绍一下你自己', [])).toBe(false)
  })

  it('formats CNY cost with small-value precision', () => {
    expect(fmtCost(0)).toBe('¥0')
    expect(fmtCost(0.0012)).toBe('¥0.0012')
    expect(fmtCost(1.2)).toBe('¥1.20')
  })
})

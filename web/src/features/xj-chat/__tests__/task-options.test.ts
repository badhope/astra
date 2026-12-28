import { describe, expect, it } from 'vitest'

import { activeTaskOptionLabels, agentTaskOptionsFromConversation } from '../task-options'

describe('agentTaskOptionsFromConversation', () => {
  it('normalizes allowlist separators and deduplicates domains', () => {
    const opts = agentTaskOptionsFromConversation({
      agentGoalMode: true,
      agentGoal: '  修复登录  ',
      agentAcceptance: ' 单元测试通过 ',
      agentAllowlist: 'api.example.com，cdn.example.com; API.EXAMPLE.COM\nimg.example.com',
    })
    expect(opts).toEqual({
      goalMode: true,
      goal: '修复登录',
      acceptance: '单元测试通过',
      networkAllowlist: ['api.example.com', 'cdn.example.com', 'img.example.com'],
    })
  })

  it('returns safe empty defaults for legacy conversations without task options', () => {
    expect(agentTaskOptionsFromConversation(undefined)).toEqual({
      goalMode: false,
      goal: '',
      acceptance: '',
      networkAllowlist: [],
    })
  })
})

describe('activeTaskOptionLabels', () => {
  it('keeps the default composer summary empty', () => {
    expect(activeTaskOptionLabels({ accessMode: 'site', systemPrompt: '   ' })).toEqual([])
  })

  it('summarizes only enabled task options', () => {
    expect(
      activeTaskOptionLabels({
        goalMode: true,
        allowlistCount: 2,
        permissionLabel: '完全访问',
        accessMode: 'provider',
        systemPrompt: '只用中文回答',
      })
    ).toEqual(['目标模式', '白名单 2 条', '权限：完全访问', '自带密钥', '自定义系统提示'])
  })
})

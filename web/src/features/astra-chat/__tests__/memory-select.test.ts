import { describe, expect, it } from 'vitest'

import { selectRelevantMemories } from '../memory-select'

describe('selectRelevantMemories', () => {
  it('puts task-relevant memories first and keeps unrelated memories as fallback', () => {
    const memories = ['喜欢深色主题', '部署前先运行 go test ./controller 验证后端', '常用编辑器是 VS Code']
    const selected = selectRelevantMemories(memories, '帮我运行 go test ./controller 验证后端', 2000)
    expect(selected[0]).toContain('go test ./controller')
    expect(selected).toHaveLength(3)
  })

  it('matches Chinese bigrams and clips each memory to 200 chars', () => {
    const long = '登录'.repeat(120)
    const selected = selectRelevantMemories(['周末买咖啡', long], '请检查登录流程', 2000)
    expect(selected[0]).toBe('登录'.repeat(100))
  })

  it('respects the memory character budget and skips blank entries', () => {
    const memories = ['  ', '甲'.repeat(120), '乙'.repeat(120)]
    const selected = selectRelevantMemories(memories, '', 200)
    expect(selected).toHaveLength(1)
    expect(selected[0]).toHaveLength(120)
  })
})

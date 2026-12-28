import type { Conversation } from './types'

export interface AgentTaskOptions {
  goalMode: boolean
  goal: string
  acceptance: string
  networkAllowlist: string[]
}

/** 把会话里的任务选项整理成创建 Agent 任务所需的稳定载荷；兼容空白与中文分隔符。 */
export function agentTaskOptionsFromConversation(
  conv: Pick<Conversation, 'agentGoalMode' | 'agentGoal' | 'agentAcceptance' | 'agentAllowlist'> | null | undefined
): AgentTaskOptions {
  const allowlistRaw = conv?.agentAllowlist || ''
  const networkAllowlist = [
    ...new Set(
      allowlistRaw
        .split(/[\s,;，；]+/)
        .map((x) => x.trim().toLowerCase())
        .filter(Boolean)
    ),
  ]
  return {
    goalMode: Boolean(conv?.agentGoalMode),
    goal: (conv?.agentGoal || '').trim(),
    acceptance: (conv?.agentAcceptance || '').trim(),
    networkAllowlist,
  }
}

/** 输入区顶部只展示真正开启过的选项，默认界面保持干净。 */
export function activeTaskOptionLabels(input: {
  goalMode?: boolean
  allowlistCount?: number
  accessMode?: 'site' | 'provider'
  systemPrompt?: string
  permissionLabel?: string
}): string[] {
  const labels: string[] = []
  if (input.goalMode) labels.push('目标模式')
  if ((input.allowlistCount || 0) > 0) labels.push(`白名单 ${input.allowlistCount} 条`)
  const permission = (input.permissionLabel || '').trim()
  if (permission) labels.push(`权限：${permission}`)
  if (input.accessMode === 'provider') labels.push('自带密钥')
  if ((input.systemPrompt || '').trim()) labels.push('自定义系统提示')
  return labels
}

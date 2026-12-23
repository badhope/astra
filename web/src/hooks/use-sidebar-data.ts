import {
  BookOpen,
  Box,
  Code2,
  Gift,
  LayoutDashboard,
  MessageSquare,
  User,
  Wallet,
} from 'lucide-react'

import type { SidebarBadges, SidebarData } from '@/components/layout/types'
import { ROLE } from '@/lib/roles'

/**
 * Astra登录后侧栏：按产品域分组，不再把 new-api 旧控制台入口混进来。
 * 模型广场 / 开发者 / 钱包 / 账户 / 管理后台。
 */
export function useSidebarData(_badges: SidebarBadges = {}): SidebarData {
  return {
    navGroups: [
      {
        id: 'workspace',
        title: '工作台',
        items: [
          { title: '对话', url: '/', icon: MessageSquare },
          { title: '模型广场', url: '/models', icon: Box },
          { title: '接入', url: '/developer', icon: Code2 },
          { title: '钱包', url: '/wallet', icon: Wallet },
        ],
      },
      {
        id: 'personal',
        title: '我的',
        items: [
          { title: '免费模型', url: '/models', search: { costType: 'free' }, icon: Gift },
          { title: '设置', url: '/settings/profile', icon: User },
          { title: 'API 文档', url: '/docs', icon: BookOpen },
        ],
      },
      {
        id: 'admin',
        title: '管理',
        items: [
          {
            title: '管理后台',
            url: '/admin',
            icon: LayoutDashboard,
            requiredRole: ROLE.ADMIN,
          },
        ],
      },
    ],
  }
}

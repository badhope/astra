/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import type { NavGroup } from '@/components/layout/types'

/** Astra新导航入口由产品域决定，不再裁剪 old gateway sidebar_modules。 */
export function useSidebarConfig(navGroups: NavGroup[]): NavGroup[] {
  return navGroups
}

export function useIsSidebarModuleVisible(_url: string): boolean {
  return true
}

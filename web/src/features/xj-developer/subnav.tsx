/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { Link, useRouterState } from '@tanstack/react-router'
import { BarChart3, House, KeyRound, Terminal } from 'lucide-react'

const ITEMS = [
  { to: '/developer', label: '接入中心', icon: House },
  { to: '/developer/keys', label: 'API 密钥', icon: KeyRound },
  { to: '/developer/playground', label: 'API 调试台', icon: Terminal },
  { to: '/developer/usage', label: '调用记录', icon: BarChart3 },
] as const

export function DeveloperSubnav() {
  const pathname = useRouterState({ select: (s) => s.location.pathname })

  return (
    <nav className='section-tabs' aria-label='接入中心导航'>
      {ITEMS.map((item) => {
        const Icon = item.icon
        const active =
          item.to === '/developer'
            ? pathname === '/developer' || pathname === '/developer/'
            : pathname === item.to || pathname.startsWith(`${item.to}/`)
        return (
          <Link
            key={item.to}
            to={item.to}
            activeOptions={{ exact: true }}
            className={active ? 'section-tab active' : 'section-tab'}
          >
            <Icon className='h-3.5 w-3.5' />
            {item.label}
          </Link>
        )
      })}
    </nav>
  )
}

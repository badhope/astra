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
import { Outlet, useRouterState } from '@tanstack/react-router'
import type { ReactNode } from 'react'

import { cn } from '@/lib/utils'

/**
 * Lightweight page transitions.
 *
 * Earlier versions animated every page with motion/react and animated a
 * full-page `filter: blur(4px)` on mount. On mid-range phones that forced a
 * compositing layer over the whole page on every navigation and made scrolling
 * and first paint feel sticky. The same fade/slide is now pure CSS (opacity +
 * transform only) and respects prefers-reduced-motion without shipping a JS
 * animation runtime to public pages.
 */
interface PageTransitionProps {
  children: ReactNode
  className?: string
}

export function PageTransition(props: PageTransitionProps) {
  return (
    <div className={cn('astra-page-enter', props.className)}>
      {props.children}
    </div>
  )
}

export function AnimatedOutlet() {
  // Key the page transition by the matched route id, not the resolved pathname.
  // Navigating between params of the same route (e.g. dashboard tabs served by
  // /dashboard/$section) then re-renders in place instead of remounting the
  // route component and discarding its state (such as the selected time range).
  const routeKey = useRouterState({
    select: (s) => s.matches.at(-1)?.routeId ?? s.location.pathname,
  })

  return (
    <div
      key={routeKey}
      className='astra-page-enter flex min-h-0 flex-1 flex-col'
    >
      <Outlet />
    </div>
  )
}

interface StaggerContainerProps {
  children: ReactNode
  className?: string
  variants?: unknown
}

interface StaggerItemProps {
  children: ReactNode
  className?: string
  variants?: unknown
}

export function StaggerContainer(props: StaggerContainerProps) {
  return (
    <div className={cn('astra-fade-in', props.className)}>
      {props.children}
    </div>
  )
}

export function StaggerItem(props: StaggerItemProps) {
  return <div className={props.className}>{props.children}</div>
}

export function TableStaggerContainer(props: StaggerContainerProps) {
  return (
    <tbody className={cn('astra-fade-in', props.className)}>
      {props.children}
    </tbody>
  )
}

export function TableStaggerRow(props: StaggerItemProps) {
  return <tr className={props.className}>{props.children}</tr>
}

export function CardStaggerContainer(props: StaggerContainerProps) {
  return (
    <div className={cn('astra-fade-in', props.className)}>
      {props.children}
    </div>
  )
}

export function CardStaggerItem(props: StaggerItemProps) {
  return <div className={props.className}>{props.children}</div>
}

interface FadeInProps {
  children: ReactNode
  className?: string
  delay?: number
}

export function FadeIn(props: FadeInProps) {
  return (
    <div
      className={cn('astra-fade-in', props.className)}
      style={props.delay ? { animationDelay: `${props.delay}ms` } : undefined}
    >
      {props.children}
    </div>
  )
}
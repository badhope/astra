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
/**
 * Cookie helpers backed by js-cookie (SSR safe: no document, no-op).
 */
import Cookies from 'js-cookie'

const DEFAULT_MAX_AGE = 60 * 60 * 24 * 7 // 7 days, in seconds

/**
 * Get a cookie value by name
 */
export function getCookie(name: string): string | undefined {
  return Cookies.get(name)
}

/**
 * Set a cookie with name, value, and optional max age (seconds)
 */
export function setCookie(
  name: string,
  value: string,
  maxAge: number = DEFAULT_MAX_AGE
): void {
  Cookies.set(name, value, { path: '/', expires: maxAge / 86400 })
}

/**
 * Remove a cookie
 */
export function removeCookie(name: string): void {
  Cookies.remove(name, { path: '/' })
}
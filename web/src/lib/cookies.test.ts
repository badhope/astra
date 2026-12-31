import { describe, expect, it } from 'vitest'
import { getCookie, removeCookie, setCookie } from './cookies'

describe('cookies', () => {
  it('round-trips encoded values and removes cookies', () => {
    setCookie('astra-test-cookie', 'a b/c', 60)
    expect(getCookie('astra-test-cookie')).toBe('a b/c')
    removeCookie('astra-test-cookie')
    expect(getCookie('astra-test-cookie')).toBeUndefined()
  })
})

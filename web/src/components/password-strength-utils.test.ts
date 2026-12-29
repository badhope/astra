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
import { describe, expect, it } from 'vitest'

import { evaluatePasswordStrength } from './password-strength-utils'

describe('evaluatePasswordStrength', () => {
  it('applies the account length policy independently of hints', () => {
    const short = evaluatePasswordStrength('Ab1!')
    expect(short.meetsRequirements).toBe(false)
    expect(short.lengthState).toBe('too-short')
    expect(short.score).toBe(1)

    const long = evaluatePasswordStrength('correct-horse-battery-staple')
    expect(long.meetsRequirements).toBe(true)
    expect(long.score).toBe(4)
  })

  it('lowers the score when zxcvbn marks the password as guessable', () => {
    const password = 'Password123!'
    const normal = evaluatePasswordStrength(password, false)
    const guessable = evaluatePasswordStrength(password, true)
    expect(normal.meetsRequirements).toBe(true)
    expect(normal.score).toBe(3)
    expect(guessable.guessable).toBe(true)
    expect(guessable.score).toBe(1)
  })
})

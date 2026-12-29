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

import {
  arrayBufferToBase64Url,
  base64UrlToArrayBuffer,
  isPasskeyCancelled,
  prepareCredentialCreationOptions,
  prepareCredentialRequestOptions,
} from './passkey'

describe('passkey helpers', () => {
  it('unwraps backend envelopes and drops empty attestationFormats', () => {
    const payload = {
      publicKey: {
        challenge: 'Y2hhbGxlbmdl',
        rp: { id: 'astra.badhope.top', name: 'Astra' },
        user: { id: 'dXNlcg', name: 'user@example.com', displayName: 'User' },
        pubKeyCredParams: [{ alg: -7, type: 'public-key' }],
        attestationFormats: [],
      },
    }
    const options = prepareCredentialCreationOptions(payload)
    expect(options.challenge).toBe('Y2hhbGxlbmdl')
    expect('attestationFormats' in options).toBe(false)
  })

  it('unwraps response envelopes for assertions', () => {
    const options = prepareCredentialRequestOptions({
      response: {
        challenge: 'Y2hhbGxlbmdl',
        rpId: 'astra.badhope.top',
        allowCredentials: [],
      },
    })
    expect(options.rpId).toBe('astra.badhope.top')
  })

  it('round-trips base64url helpers', () => {
    const buffer = base64UrlToArrayBuffer('aGVsbG8')
    expect(arrayBufferToBase64Url(buffer)).toBe('aGVsbG8')
  })

  it('classifies WebAuthn cancellations', () => {
    expect(isPasskeyCancelled({ name: 'NotAllowedError' })).toBe(true)
    expect(
      isPasskeyCancelled({ code: 'ERROR_PASSTHROUGH_SEE_CAUSE_PROPERTY' })
    ).toBe(true)
    expect(isPasskeyCancelled(new Error('network'))).toBe(false)
  })
})

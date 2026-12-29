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
 * Passkey helpers backed by @simplewebauthn/browser.
 *
 * The library handles base64url <-> ArrayBuffer conversion, WebAuthn options
 * normalization, browser capability checks, and standardized WebAuthnError
 * mapping. This module only unwraps backend envelopes and keeps the existing
 * hook-facing API surface.
 */
import {
  base64URLStringToBuffer,
  browserSupportsWebAuthn,
  bufferToBase64URLString,
  startAuthentication,
  startRegistration,
  type AuthenticationResponseJSON,
  type PublicKeyCredentialCreationOptionsJSON,
  type PublicKeyCredentialRequestOptionsJSON,
  type RegistrationResponseJSON,
} from '@simplewebauthn/browser'

/* eslint-disable @typescript-eslint/no-explicit-any */

function unwrapOptions(payload: any): any {
  return (
    payload?.publicKey ??
    payload?.PublicKey ??
    payload?.response ??
    payload?.Response ??
    payload
  )
}

/**
 * Convert a base64url string to an ArrayBuffer (kept for backwards compatible
 * imports; new code can use @simplewebauthn/browser directly).
 */
export function base64UrlToArrayBuffer(value?: string | null): ArrayBuffer {
  if (!value) return new ArrayBuffer(0)
  return base64URLStringToBuffer(value)
}

/**
 * Convert an ArrayBuffer to a base64url string.
 */
export function arrayBufferToBase64Url(
  buffer?: ArrayBuffer | ArrayBufferLike | null
): string {
  if (!buffer) return ''
  return bufferToBase64URLString(buffer as ArrayBuffer)
}

/**
 * Prepare credential creation options returned by the backend for
 * SimpleWebAuthn's JSON-based registration API.
 */
export function prepareCredentialCreationOptions(
  payload: any
): PublicKeyCredentialCreationOptionsJSON {
  const options = unwrapOptions(payload)
  if (!options) {
    throw new Error(
      'Unable to parse Passkey registration options from response'
    )
  }
  const normalized: any = { ...options }
  if (
    Array.isArray(normalized.attestationFormats) &&
    normalized.attestationFormats.length === 0
  ) {
    delete normalized.attestationFormats
  }
  return normalized as PublicKeyCredentialCreationOptionsJSON
}

/**
 * Prepare credential request options returned by the backend for
 * SimpleWebAuthn's JSON-based authentication API.
 */
export function prepareCredentialRequestOptions(
  payload: any
): PublicKeyCredentialRequestOptionsJSON {
  const options = unwrapOptions(payload)
  if (!options) {
    throw new Error('Unable to parse Passkey login options from response')
  }
  return options as PublicKeyCredentialRequestOptionsJSON
}

/**
 * Execute an async Passkey credential creation flow and return the
 * standardized RegistrationResponseJSON payload expected by the backend.
 */
export async function createCredential(
  options: PublicKeyCredentialCreationOptionsJSON,
  signal?: AbortSignal
): Promise<RegistrationResponseJSON | null> {
  if (!options) return null
  return startRegistration({
    optionsJSON: options,
    overrideCreateOptions: (rawOptions) => {
      if (signal) rawOptions.signal = signal
      return rawOptions
    },
  })
}

/**
 * Execute an async Passkey credential assertion flow and return the
 * standardized AuthenticationResponseJSON payload expected by the backend.
 */
export async function getCredential(
  options: PublicKeyCredentialRequestOptionsJSON,
  signal?: AbortSignal
): Promise<AuthenticationResponseJSON | null> {
  if (!options) return null
  const credential = await startAuthentication({
    optionsJSON: options,
    overrideGetOptions: (rawOptions) => {
      if (signal) rawOptions.signal = signal
      return rawOptions
    },
  })
  return {
    ...credential,
    response: {
      ...credential.response,
      userHandle: credential.response.userHandle ?? null,
    } as AuthenticationResponseJSON['response'],
  }
}

/**
 * Passkey cancellations surface as WebAuthnError with name NotAllowedError in
 * @simplewebauthn/browser; keep a helper so callers don't depend on DOMException.
 */
export function isPasskeyCancelled(error: unknown): boolean {
  if (!error || typeof error !== 'object') return false
  const candidate = error as { name?: string; code?: string }
  return (
    candidate.name === 'NotAllowedError' ||
    candidate.name === 'AbortError' ||
    candidate.code === 'ERROR_CEREMONY_ABORTED' ||
    candidate.code === 'ERROR_PASSTHROUGH_SEE_CAUSE_PROPERTY'
  )
}

/**
 * Check if current environment supports Passkey/WebAuthn.
 */
export async function isPasskeySupported(): Promise<boolean> {
  return browserSupportsWebAuthn()
}

/**
 * Normalize library registration responses before sending them to the API.
 * SimpleWebAuthn already returns the exact JSON shape the backend consumes.
 */
export function buildRegistrationResult(
  credential: RegistrationResponseJSON | null
): Record<string, any> | null {
  return credential ? (credential as Record<string, any>) : null
}

/**
 * Normalize library authentication responses before sending them to the API.
 */
export function buildAssertionResult(
  credential: AuthenticationResponseJSON | null
): Record<string, any> | null {
  return credential ? (credential as Record<string, any>) : null
}
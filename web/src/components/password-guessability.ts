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
import type { ZxcvbnFactory } from '@zxcvbn-ts/core'

let estimatorPromise: Promise<ZxcvbnFactory> | null = null

function loadEstimator(): Promise<ZxcvbnFactory> {
  if (!estimatorPromise) {
    estimatorPromise = Promise.all([
      import('@zxcvbn-ts/core'),
      import('@zxcvbn-ts/language-common'),
    ]).then(([core, common]) => {
      return new core.ZxcvbnFactory({
        graphs: common.adjacencyGraphs,
        dictionary: { ...common.dictionary },
      })
    })
  }
  return estimatorPromise
}

/**
 * Estimate whether a password is trivially guessable using zxcvbn-ts.
 * The library and its common dictionary are loaded lazily so the auth pages
 * do not pay for the chunk until a user actually types a password.
 */
export async function assessPasswordGuessability(
  password: string
): Promise<boolean> {
  if ([...password].length < 4) return false
  try {
    const estimator = await loadEstimator()
    return estimator.check(password).score <= 1
  } catch {
    return false
  }
}

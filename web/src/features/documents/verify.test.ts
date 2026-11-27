import { describe, expect, it } from 'vitest'

import { matchVersion, sha256Hex } from './verify'

describe('sha256Hex', () => {
  it('rend l’empreinte SHA-256 en hexadécimal', async () => {
    // Empreinte connue de la chaîne « abc » (FIPS 180-2).
    expect(await sha256Hex(new Blob(['abc']))).toBe('ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad')
  })
})

describe('matchVersion', () => {
  const versions = [
    { id: 'v1', sha256: 'aa'.repeat(32) },
    { id: 'v2', sha256: 'bb'.repeat(32) },
  ]

  it('retrouve la version d’un fichier, sans tenir compte de la casse', () => {
    expect(matchVersion('BB'.repeat(32), versions)?.id).toBe('v2')
  })

  it('ne retrouve rien pour un fichier qui n’a jamais été publié', () => {
    expect(matchVersion('cc'.repeat(32), versions)).toBeUndefined()
  })
})

import { describe, expect, it } from 'vitest'

import { signedDay, signedMention, todayISO } from './format'

describe('signedMention', () => {
  it('dit quand la piece a ete signee et comment elle est arrivee', () => {
    expect(signedMention('2026-03-03', 'email')).toBe('Signé le 3 mars 2026, reçu par e-mail')
    expect(signedMention('2026-11-30', 'courrier')).toBe('Signé le 30 novembre 2026, reçu par courrier')
    expect(signedMention('2026-12-01', 'signature_electronique')).toBe(
      'Signé le 1 décembre 2026, par signature électronique hors de Piilot',
    )
  })

  it('ne decale pas la date selon le fuseau : AAAA-MM-JJ est une date locale', () => {
    expect(signedDay('2027-01-01')).toBe('1 janvier 2027')
  })

  it('rend une date illisible telle quelle', () => {
    expect(signedDay('hier')).toBe('hier')
  })
})

describe('todayISO', () => {
  it('ecrit la date locale sur deux chiffres', () => {
    expect(todayISO(new Date(2026, 2, 5, 23, 30))).toBe('2026-03-05')
  })
})

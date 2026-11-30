import { describe, expect, it } from 'vitest'

import { certificateText, formatDuration, formatUptime, healthLabel, uptimeColor } from './format'

describe('disponibilité', () => {
  it('écrit un pourcentage à la française, ou un tiret sans contrôle', () => {
    expect(formatUptime(99.95)).toBe('99,95 %')
    expect(formatUptime(100)).toBe('100 %')
    expect(formatUptime(null)).toBe('—')
  })

  it('colore une case selon sa disponibilité', () => {
    expect(uptimeColor(null)).toBe('#ebebeb')
    expect(uptimeColor(100)).toBe('#0db471')
    expect(uptimeColor(99.5)).toBe('#7fd3a8')
    expect(uptimeColor(97)).toBe('#eab308')
    expect(uptimeColor(80)).toBe('#e5484d')
  })

  it('dit une durée en mots courts', () => {
    expect(formatDuration(42)).toBe('42 s')
    expect(formatDuration(240)).toBe('4 min')
    expect(formatDuration(2 * 3600 + 600)).toBe('2 h 10')
    expect(formatDuration(3 * 3600)).toBe('3 h')
    expect(formatDuration(3 * 86400 + 4 * 3600)).toBe('3 j 4 h')
  })
})

describe('santé du site', () => {
  it('dit la pastille, accordée au nombre d’incidents', () => {
    expect(healthLabel('ok', 0)).toBe('Tout va bien')
    expect(healthLabel('incidents', 1)).toBe('Un incident ce mois-ci')
    expect(healthLabel('incidents', 3)).toBe('3 incidents ce mois-ci')
    expect(healthLabel('certificate', 0)).toBe('Certificat à renouveler')
    expect(healthLabel('down', 1)).toBe('Hors ligne')
  })

  it('dit le certificat en une ligne', () => {
    expect(certificateText(null)).toBe('Non suivi')
    expect(certificateText({ state: 'valid', days_left: 77, expires_on: '2027-02-12' })).toBe('Valide jusqu’au 12 février 2027')
    expect(certificateText({ state: 'valid', days_left: null, expires_on: null })).toBe('Valide')
    expect(certificateText({ state: 'expiring', days_left: 9, expires_on: '2026-12-06' })).toBe('Expire dans 9 jours')
    expect(certificateText({ state: 'expiring', days_left: 1, expires_on: '2026-11-28' })).toBe('Expire demain')
    expect(certificateText({ state: 'invalid', days_left: 0, expires_on: '2026-11-27' })).toBe('Expiré')
    expect(certificateText({ state: 'invalid', days_left: 40, expires_on: '2027-01-06' })).toBe('Invalide')
  })
})

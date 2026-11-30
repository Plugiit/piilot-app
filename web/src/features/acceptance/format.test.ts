import { describe, expect, it } from 'vitest'

import { reportLabel, termsSentence } from './format'

describe('termsSentence', () => {
  it('ecrit les conditions par defaut en une phrase', () => {
    expect(termsSentence({ reminder_days: [5, 10], tacit_after_days: 15, warranty_months: 3 })).toBe(
      'relances à J+5 et J+10, recette tacite à J+15, garantie de 3 mois',
    )
  })

  it('accorde une relance seule et une garantie nulle', () => {
    expect(termsSentence({ reminder_days: [7], tacit_after_days: 30, warranty_months: 0 })).toBe(
      'relance à J+7, recette tacite à J+30, sans garantie',
    )
  })

  it('enumere trois relances', () => {
    expect(termsSentence({ reminder_days: [3, 6, 9], tacit_after_days: 14, warranty_months: 12 })).toBe(
      'relances à J+3, J+6 et J+9, recette tacite à J+14, garantie de 12 mois',
    )
  })
})

describe('reportLabel', () => {
  it('nomme un PV emis par son numero, un brouillon sans', () => {
    expect(reportLabel(2)).toBe('PV n° 2')
    expect(reportLabel(null)).toBe('PV')
  })
})

import { describe, expect, it } from 'vitest'

import { centsInput, formatAmount, parseDecimal, parseEuros } from './format'

describe('parseEuros', () => {
  it('lit les montants saisis a la francaise', () => {
    expect(parseEuros('1 250,50')).toBe(125050)
    expect(parseEuros('1 250 €')).toBe(125000)
    expect(parseEuros('90')).toBe(9000)
    expect(parseEuros('0,1')).toBe(10)
  })

  it('distingue le vide de l illisible', () => {
    expect(parseEuros('  ')).toBeNull()
    expect(parseEuros('12,345')).toBeNaN()
    expect(parseEuros('-5')).toBeNaN()
    expect(parseEuros('douze')).toBeNaN()
  })
})

describe('parseDecimal', () => {
  it('lit les heures, et le vide comme zero', () => {
    expect(parseDecimal('12,5')).toBe(12.5)
    expect(parseDecimal('')).toBe(0)
    expect(parseDecimal('1h')).toBeNaN()
  })
})

describe('formatAmount', () => {
  it('affiche le montant HT, ou un tiret quand il est cache', () => {
    expect(formatAmount(125050).replace(/\s/g, ' ')).toBe('1 250,50 € HT')
    expect(formatAmount(null)).toBe('—')
  })
})

describe('centsInput', () => {
  it('remet un montant en saisie', () => {
    expect(centsInput(125050)).toBe('1250,50')
    expect(centsInput(null)).toBe('')
  })
})

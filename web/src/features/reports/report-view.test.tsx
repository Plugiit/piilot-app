import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'

import type { ReportData } from '@/types/api'

import { ReportView } from './report-view'

/** Un rapport reduit a sa disponibilite : une panne, et ce que l'API en dit. */
function report(message: string): ReportData {
  return {
    month: '2026-09',
    project: { name: 'Refonte', client_name: 'Client' },
    plan: { name: 'Essentielle', included_minutes: 60 },
    availability: {
      sites: [],
      incidents: [
        {
          site: 'Vitrine',
          started_at: '2026-09-12T08:00:00Z',
          ended_at: '2026-09-12T08:40:00Z',
          duration_seconds: 2400,
          message,
          reason: 'Le site ne répondait pas',
        },
      ],
    },
    audience: null,
    interventions: null,
    deployments: null,
    updates: null,
    backups: null,
    domain: null,
  }
}

describe('ReportView, incidents', () => {
  it('montre au client le libellé clair, sans raison brute', () => {
    render(<ReportView data={report('')} editorial="" />)
    expect(screen.getByText(/Le site ne répondait pas/)).toBeInTheDocument()
    expect(screen.queryByText(/Kuma/)).not.toBeInTheDocument()
  })

  it('montre en plus la raison brute à l’équipe', () => {
    render(<ReportView data={report('timeout of 48000ms exceeded')} editorial="" />)
    expect(screen.getByText(/Le site ne répondait pas/)).toBeInTheDocument()
    expect(screen.getByText('Kuma, pour l’équipe : timeout of 48000ms exceeded')).toBeInTheDocument()
  })
})

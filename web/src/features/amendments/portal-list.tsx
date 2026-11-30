import { Agreement02Icon } from '@hugeicons/core-free-icons'
import { HugeiconsIcon } from '@hugeicons/react'
import { Link } from '@tanstack/react-router'

import { formatAmount, PORTAL_AMENDMENT_STATUS } from '@/features/amendments/format'
import { since } from '@/features/portal/format'
import { StatusPill } from '@/features/projects/ui'
import type { PortalAmendmentSummary } from '@/types/api'

/**
 * Les avenants emis, cote client : dans l'onglet Documents d'un projet et sous
 * la demande d'ou ils partent. Chaque ligne mene a la page de reponse.
 */
export function PortalAmendmentList({ amendments }: { amendments: PortalAmendmentSummary[] }) {
  return (
    <ul className="flex flex-col overflow-hidden rounded-[14px] border border-[#e8e8e9] bg-white">
      {amendments.map((a) => {
        const status = PORTAL_AMENDMENT_STATUS[a.status]
        return (
          <li key={a.id} className="border-b border-[#f3f4f4] last:border-b-0">
            <Link
              to="/client/avenants/$id"
              params={{ id: a.id }}
              className="flex items-center gap-3 px-4 py-3 transition-colors hover:bg-[#fafafa]"
            >
              <HugeiconsIcon icon={Agreement02Icon} size={18} strokeWidth={1.6} className="shrink-0 text-[#8d8d8d]" />
              <span className="flex min-w-0 flex-1 flex-col">
                <span className="truncate text-[14px] text-[#1b1b1b]">{a.title}</span>
                <span className="text-[12px] text-[#8d8d8d]">
                  Avenant n° {a.numero}
                  {a.amount_cents !== null && ` · ${formatAmount(a.amount_cents)}`}
                  {a.issued_at !== null && ` · émis ${since(a.issued_at)}`}
                </span>
              </span>
              <StatusPill label={status.label} color={status.color} pill={status.pill} />
            </Link>
          </li>
        )
      })}
    </ul>
  )
}

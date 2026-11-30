import { PlusSignIcon } from '@hugeicons/core-free-icons'
import { HugeiconsIcon } from '@hugeicons/react'
import { Link, useNavigate } from '@tanstack/react-router'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { useCreateAcceptanceReport } from '@/features/acceptance/api'
import { ACCEPTANCE_OUTCOME, ACCEPTANCE_STATUS, reportLabel } from '@/features/acceptance/format'
import { parseApiDate } from '@/features/projects/format'
import { StatusPill } from '@/features/projects/ui'
import { formatDateTime } from '@/features/tickets/format'
import { HttpError } from '@/lib/api'
import type { AcceptanceReportSummary } from '@/types/api'

const DAY = new Intl.DateTimeFormat('fr-FR', { day: 'numeric', month: 'long', year: 'numeric' })

/**
 * Les PV de recette du projet, dans l'onglet Documents : ceux qui attendent
 * le client, ceux qui ont ete tranches, et le brouillon en cours.
 *
 * Rediger un PV ouvre directement son ecran : le brouillon y prend ses
 * livrables et ses conditions.
 */
export function AcceptanceReportList({
  projectId,
  reports,
  canWrite,
  internal,
}: {
  projectId: string
  reports: AcceptanceReportSummary[]
  canWrite: boolean
  internal: boolean
}) {
  const create = useCreateAcceptanceReport(projectId)
  const navigate = useNavigate()

  return (
    <section aria-labelledby="acceptance-title" className="flex flex-col gap-3 px-4 pb-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-col gap-0.5">
          <h2 id="acceptance-title" className="text-[15px] font-medium">
            Procès-verbaux de recette
          </h2>
          <p className="text-muted-foreground text-[13px]">
            Le client accepte la livraison, avec ou sans réserves, depuis son espace. Sa date ouvre la garantie.
          </p>
        </div>
        {canWrite && !internal && (
          <Button
            size="sm"
            variant="outline"
            disabled={create.isPending}
            onClick={() =>
              create.mutate(undefined, {
                onSuccess: (report) =>
                  void navigate({ to: '/pm/projets/$id/recettes/$reportId', params: { id: projectId, reportId: report.id } }),
                onError: (e) => toast.error(e instanceof HttpError ? e.message : 'Création impossible'),
              })
            }
          >
            <HugeiconsIcon icon={PlusSignIcon} size={16} strokeWidth={1.8} />
            {create.isPending ? 'Création…' : 'Rédiger un PV'}
          </Button>
        )}
      </div>

      {reports.length === 0 ? (
        <p className="text-muted-foreground rounded-[12px] border border-dashed p-4 text-[14px]">
          {internal ? 'Projet interne : pas de recette à faire accepter.' : 'Aucun PV sur ce projet.'}
        </p>
      ) : (
        <ul className="flex flex-col divide-y rounded-[12px] border">
          {reports.map((report) => {
            const status = ACCEPTANCE_STATUS[report.status]
            const warranty = parseApiDate(report.warranty_ends_on)

            return (
              <li key={report.id} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2.5">
                <Link
                  to="/pm/projets/$id/recettes/$reportId"
                  params={{ id: projectId, reportId: report.id }}
                  className="focus-visible:ring-ring flex min-w-0 flex-col rounded focus-visible:ring-2 focus-visible:outline-none"
                >
                  <span className="truncate text-[14px] font-medium hover:underline">
                    {reportLabel(report.numero)} · {report.title}
                  </span>
                  <span className="text-muted-foreground text-[12px]">
                    {report.issued_at === null
                      ? `Brouillon créé le ${formatDateTime(report.created_at)}`
                      : report.outcome === null
                        ? `Émis le ${formatDateTime(report.issued_at)}`
                        : `${ACCEPTANCE_OUTCOME[report.outcome]} le ${formatDateTime(report.decided_at ?? report.issued_at)}`}
                    {warranty !== null && ` · garantie jusqu’au ${DAY.format(warranty)}`}
                  </span>
                </Link>
                <div className="flex items-center gap-2">
                  {report.status === 'reserves' && (
                    <span className="text-muted-foreground text-[12px]">
                      {report.reservations_open} réserve{report.reservations_open > 1 ? 's' : ''} ouverte
                      {report.reservations_open > 1 ? 's' : ''}
                    </span>
                  )}
                  <StatusPill label={status.label} color={status.color} pill={status.pill} />
                </div>
              </li>
            )
          })}
        </ul>
      )}
    </section>
  )
}

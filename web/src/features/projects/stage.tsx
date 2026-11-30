import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useId, useState, type ReactNode } from 'react'

import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Textarea } from '@/components/ui/textarea'
import { PROJECT_STATUS } from '@/features/projects/format'
import { HttpError } from '@/lib/api'
import { can, sessionQuery } from '@/lib/auth'
import type { ProjectStage, ProjectStatus, StageMissing } from '@/types/api'

/**
 * Etapes bloquees : un projet client n'entre en production qu'avec ses pieces
 * acceptees, et n'est livre qu'avec son dernier PV clos. La regle vit en base ;
 * l'ecran traduit ses codes et propose, a qui le peut, de passer outre avec un
 * motif.
 */
export const STAGE_MISSING: Record<StageMissing, string> = {
  devis: 'Le devis, accepté par le client',
  cahier_des_charges: 'Le cahier des charges, accepté par le client',
  donnees_personnelles: 'La réponse : le projet traite-t-il des données personnelles ?',
  dpa: 'L’accord de sous-traitance (DPA), accepté par le client',
  pv_recette: 'Le dernier procès-verbal de recette, clos',
}

/** Plus court, pour une liste dans une fiche. */
export const STAGE_MISSING_SHORT: Record<StageMissing, string> = {
  devis: 'Devis accepté',
  cahier_des_charges: 'Cahier des charges accepté',
  donnees_personnelles: 'Réponse sur les données personnelles',
  dpa: 'DPA accepté',
  pv_recette: 'PV de recette clos',
}

const MIN_REASON = 10

interface Blocked {
  status: ProjectStatus
  missing: StageMissing[]
  retry: (reason: string) => Promise<void>
}

/**
 * Intercepte un refus du controle des etapes et ouvre le dialogue qui le
 * dit. `intercept` rend vrai quand l'erreur etait la sienne ; `retry` rejoue
 * le geste avec le motif de la derogation.
 */
export function useStageGate(projectId: string | undefined): {
  intercept: (error: unknown, retry: (reason: string) => Promise<void>) => boolean
  dialog: ReactNode
} {
  const [blocked, setBlocked] = useState<Blocked | null>(null)

  function intercept(error: unknown, retry: (reason: string) => Promise<void>): boolean {
    if (!(error instanceof HttpError) || error.code !== 'STAGE_BLOCKED') return false
    const missing = Array.isArray(error.details.missing) ? (error.details.missing as StageMissing[]) : []
    setBlocked({ status: String(error.details.status) as ProjectStatus, missing, retry })
    return true
  }

  return {
    intercept,
    dialog: <StageBlockedDialog projectId={projectId} blocked={blocked} onClose={() => setBlocked(null)} />,
  }
}

function StageBlockedDialog({
  projectId,
  blocked,
  onClose,
}: {
  projectId: string | undefined
  blocked: Blocked | null
  onClose: () => void
}) {
  const { data: session } = useQuery(sessionQuery)
  const canOverride = can(session, 'documents.manage')
  const [reason, setReason] = useState('')
  const [pending, setPending] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const base = useId()
  const label = blocked === null ? '' : (PROJECT_STATUS[blocked.status]?.label ?? blocked.status)

  function close() {
    setReason('')
    setError(null)
    onClose()
  }

  async function override() {
    if (blocked === null) return
    setPending(true)
    setError(null)
    try {
      await blocked.retry(reason.trim())
      close()
    } catch (e) {
      setError(e instanceof HttpError ? e.message : 'Passage impossible')
    } finally {
      setPending(false)
    }
  }

  return (
    <Dialog open={blocked !== null} onOpenChange={(open) => !open && close()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Il manque des pièces pour « {label} »</DialogTitle>
          <DialogDescription>Le projet ne change pas d’étape tant que ces pièces manquent.</DialogDescription>
        </DialogHeader>

        <ul className="flex list-disc flex-col gap-1 pl-5 text-[14px]">
          {blocked?.missing.map((code) => (
            <li key={code}>{STAGE_MISSING[code] ?? code}</li>
          ))}
        </ul>

        {projectId !== undefined && (
          <Link
            to="/pm/projets/$id/documents"
            params={{ id: projectId }}
            search={{ page: 1 }}
            onClick={close}
            className="text-brand self-start text-[14px] font-medium hover:underline"
          >
            Voir les documents du projet
          </Link>
        )}

        {canOverride ? (
          <div className="flex flex-col gap-1.5">
            <label htmlFor={`${base}-reason`} className="text-[14px] font-medium">
              Passer outre, avec un motif
            </label>
            <Textarea
              id={`${base}-reason`}
              value={reason}
              rows={3}
              maxLength={1000}
              placeholder="Devis signé sur papier, scan déposé dans les documents…"
              aria-describedby={`${base}-hint`}
              onChange={(e) => setReason(e.target.value)}
            />
            <p id={`${base}-hint`} className={error !== null ? 'text-destructive text-[13px]' : 'text-muted-foreground text-[13px]'}>
              {error ?? 'Au moins 10 caractères. La dérogation reste sur la fiche du projet et au journal.'}
            </p>
          </div>
        ) : (
          <p className="text-muted-foreground text-[13px]">Seul un administrateur peut passer outre, avec un motif.</p>
        )}

        <DialogFooter>
          <Button type="button" variant="outline" onClick={close}>
            Fermer
          </Button>
          {canOverride && (
            <Button type="button" disabled={pending || reason.trim().length < MIN_REASON} onClick={() => void override()}>
              {pending ? 'Passage…' : 'Passer outre'}
            </Button>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

const AT = new Intl.DateTimeFormat('fr-FR', { day: 'numeric', month: 'long', year: 'numeric' })

/**
 * Ou en est le projet face aux etapes gardees, dans l'onglet Documents : ce
 * qui manque pour entrer en production et pour livrer, et les derogations
 * passees, avec leur motif.
 */
export function StageSummary({ projectId, stage }: { projectId: string; stage: ProjectStage }) {
  if (stage.is_internal) return null

  const rows: { label: string; missing: StageMissing[] }[] = [
    { label: 'Entrer en production', missing: stage.missing_production },
    { label: 'Livrer ou héberger', missing: stage.missing_delivery },
  ]

  return (
    <section aria-labelledby="stage-title" className="flex flex-col gap-3 px-4 pb-4">
      <div className="flex flex-col gap-0.5">
        <h2 id="stage-title" className="text-[15px] font-medium">
          Étapes du projet
        </h2>
        <p className="text-muted-foreground text-[13px]">
          Ce que le projet doit réunir pour changer d’étape. Seul un administrateur peut passer outre, avec un motif.
        </p>
      </div>

      <ul className="flex flex-col divide-y rounded-[12px] border">
        {rows.map((row) => (
          <li key={row.label} className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1 px-3 py-2.5 text-[14px]">
            <span className="font-medium">{row.label}</span>
            <span className={row.missing.length === 0 ? 'text-[#006f1f]' : 'text-muted-foreground'}>
              {row.missing.length === 0
                ? 'Tout est réuni'
                : `Il manque : ${row.missing.map((code) => STAGE_MISSING_SHORT[code] ?? code).join(', ')}`}
            </span>
          </li>
        ))}
      </ul>

      {stage.personal_data === null && (
        <p className="text-[13px]">
          La question des données personnelles n’a pas de réponse.{' '}
          <Link to="/pm/projets/$id/parametres" params={{ id: projectId }} className="text-brand font-medium hover:underline">
            Y répondre dans les paramètres
          </Link>
        </p>
      )}

      {stage.overrides.length > 0 && (
        <div className="flex flex-col gap-1.5">
          <h3 className="text-[14px] font-medium">Dérogations</h3>
          <ul className="flex flex-col gap-2">
            {stage.overrides.map((o) => (
              <li key={o.id} className="rounded-[12px] border px-3 py-2.5 text-[13px]">
                <p>
                  {o.from_status === '' ? 'Créé en' : 'Passé en'} {PROJECT_STATUS[o.to_status as ProjectStatus]?.label ?? o.to_status}{' '}
                  sans : {o.missing.map((code) => STAGE_MISSING_SHORT[code] ?? code).join(', ')}.
                </p>
                <p className="[overflow-wrap:anywhere]">« {o.reason} »</p>
                <p className="text-muted-foreground">
                  {o.by !== '' ? `${o.by}, le ` : 'Le '}
                  {AT.format(new Date(o.at))}
                </p>
              </li>
            ))}
          </ul>
        </div>
      )}
    </section>
  )
}

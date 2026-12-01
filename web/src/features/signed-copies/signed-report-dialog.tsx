import { Delete02Icon, PlusSignIcon } from '@hugeicons/core-free-icons'
import { HugeiconsIcon } from '@hugeicons/react'
import { useId, useState } from 'react'

import { Button } from '@/components/ui/button'
import { Textarea } from '@/components/ui/textarea'
import { type SignedReportValues, useSignAcceptanceReport } from '@/features/signed-copies/api'
import { dayOf } from '@/features/signed-copies/format'
import { SignedCopyDialog } from '@/features/signed-copies/signed-copy-dialog'
import type { AcceptanceReportDetail } from '@/types/api'

type Outcome = Exclude<SignedReportValues['outcome'], ''>

const OUTCOMES: { value: Outcome; label: string }[] = [
  { value: 'sans_reserves', label: 'Accepté sans réserves' },
  { value: 'avec_reserves', label: 'Accepté avec réserves' },
  { value: 'refus', label: 'Refusé' },
]

interface Reservation {
  key: number
  deliverableId: string
  description: string
}

/**
 * L'exemplaire signe d'un PV, renvoye par le client hors de Piilot :
 *   - au brouillon, le PV est emis en meme temps, sans e-mail ni compte du
 *     portail exige, et recoit l'issue de l'exemplaire ;
 *   - en attente, il recoit son issue ;
 *   - accepte ou repute accepte, l'exemplaire le complete, sans issue.
 *
 * Les reserves deviennent des tickets visibles du client ; la cloture et la
 * validation des livrables suivent comme pour une reponse sur le portail.
 */
export function SignedReportDialog({ report, disabled = false }: { report: AcceptanceReportDetail; disabled?: boolean }) {
  const sign = useSignAcceptanceReport(report.id)
  const base = useId()
  const [outcome, setOutcome] = useState<Outcome>('sans_reserves')
  const [reservations, setReservations] = useState<Reservation[]>([{ key: 0, deliverableId: '', description: '' }])
  const [reason, setReason] = useState('')
  const draft = report.status === 'brouillon'
  const complement = report.outcome !== null
  const filled = reservations.filter((r) => r.description.trim() !== '')

  function reset() {
    setOutcome('sans_reserves')
    setReservations([{ key: 0, deliverableId: '', description: '' }])
    setReason('')
  }

  function edit(key: number, patch: Partial<Reservation>) {
    setReservations((rows) => rows.map((r) => (r.key === key ? { ...r, ...patch } : r)))
  }

  const texts = draft
    ? {
        trigger: 'Émettre avec l’exemplaire signé',
        title: 'Émettre le PV avec l’exemplaire signé',
        description: (
          <p>
            Le client a signé ce PV hors de Piilot. Le PV est émis et reçoit l’issue de l’exemplaire, à la date de signature. Aucun
            e-mail ne part et la recette tacite ne court pas.
          </p>
        ),
        submit: 'Émettre et déposer',
        success: 'PV émis avec son exemplaire signé',
      }
    : complement
      ? {
          trigger: 'Ajouter l’exemplaire signé',
          title: 'Ajouter l’exemplaire signé',
          description: (
            <p>
              Ce PV a déjà son issue. L’exemplaire signé la complète, sans la changer ni changer sa date ou la garantie.
            </p>
          ),
          submit: 'Déposer l’exemplaire',
          success: 'Exemplaire signé ajouté',
        }
      : {
          trigger: 'Déposer l’exemplaire signé',
          title: 'Déposer l’exemplaire signé',
          description: (
            <p>
              Le client a renvoyé ce PV signé hors de Piilot. Le dépôt vaut sa réponse, à la date de signature : choisissez l’issue que
              porte l’exemplaire.
            </p>
          ),
          submit: 'Déposer et enregistrer l’issue',
          success: 'Exemplaire déposé : l’issue du PV est enregistrée',
        }

  return (
    <SignedCopyDialog
      trigger={texts.trigger}
      title={texts.title}
      description={texts.description}
      submitLabel={texts.submit}
      success={texts.success}
      variant={draft ? 'outline' : 'default'}
      disabled={disabled}
      minDate={!draft && report.issued_at !== null ? dayOf(report.issued_at) : undefined}
      onOpen={reset}
      validateExtra={() => {
        if (complement) return null
        if (outcome === 'avec_reserves' && filled.length === 0) return 'Indiquez au moins une réserve'
        if (outcome === 'refus' && reason.trim() === '') return 'Indiquez le motif du refus'
        return null
      }}
      onSubmit={(values) =>
        sign.mutateAsync({
          ...values,
          outcome: complement ? '' : outcome,
          reservations:
            complement || outcome === 'sans_reserves'
              ? []
              : filled.map((r) => ({
                  deliverable_id: r.deliverableId === '' ? null : r.deliverableId,
                  description: r.description.trim(),
                })),
          reason: !complement && outcome === 'refus' ? reason.trim() : '',
        })
      }
    >
      {!complement && (
        <>
          <fieldset className="flex flex-col gap-2">
            <legend className="mb-1 text-[14px] font-medium">Issue portée par l’exemplaire</legend>
            {OUTCOMES.map((o) => (
              <label key={o.value} className="flex items-center gap-2 text-[14px]">
                <input
                  type="radio"
                  name={`${base}-outcome`}
                  value={o.value}
                  checked={outcome === o.value}
                  onChange={() => setOutcome(o.value)}
                  className="accent-brand size-4 shrink-0"
                />
                {o.label}
              </label>
            ))}
          </fieldset>

          {outcome === 'refus' && (
            <div className="flex flex-col gap-1.5">
              <label htmlFor={`${base}-reason`} className="text-[14px] font-medium">
                Motif du refus
              </label>
              <Textarea
                id={`${base}-reason`}
                value={reason}
                rows={2}
                maxLength={2000}
                onChange={(e) => setReason(e.target.value)}
              />
            </div>
          )}

          {outcome !== 'sans_reserves' && (
            <fieldset className="flex flex-col gap-2">
              <legend className="mb-1 text-[14px] font-medium">
                {outcome === 'refus' ? 'Points à reprendre (facultatif)' : 'Réserves de l’exemplaire'}
              </legend>
              <p className="text-muted-foreground text-[12px]">Chacune devient un ticket, visible du client.</p>
              {reservations.map((r, index) => (
                <div key={r.key} className="flex flex-col gap-1.5 rounded-[12px] border p-3">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <label htmlFor={`${base}-d-${r.key}`} className="text-muted-foreground text-[13px]">
                      {outcome === 'refus' ? 'Point' : 'Réserve'} {index + 1} · livrable concerné
                    </label>
                    {reservations.length > 1 && (
                      <Button
                        type="button"
                        variant="ghost"
                        size="sm"
                        aria-label={`Retirer ${outcome === 'refus' ? 'le point' : 'la réserve'} ${index + 1}`}
                        onClick={() => setReservations((rows) => rows.filter((x) => x.key !== r.key))}
                      >
                        <HugeiconsIcon icon={Delete02Icon} size={16} strokeWidth={1.8} />
                      </Button>
                    )}
                  </div>
                  <select
                    id={`${base}-d-${r.key}`}
                    value={r.deliverableId}
                    onChange={(e) => edit(r.key, { deliverableId: e.target.value })}
                    className="border-input focus-visible:ring-ring/50 h-9 rounded-lg border bg-transparent px-2.5 text-[14px] focus-visible:ring-3 focus-visible:outline-none"
                  >
                    <option value="">L’ensemble de la livraison</option>
                    {report.items.map((item) => (
                      <option key={item.deliverable.id} value={item.deliverable.id}>
                        {item.deliverable.name}
                      </option>
                    ))}
                  </select>
                  <label htmlFor={`${base}-t-${r.key}`} className="sr-only">
                    Description {index + 1}
                  </label>
                  <Textarea
                    id={`${base}-t-${r.key}`}
                    value={r.description}
                    rows={2}
                    maxLength={2000}
                    placeholder="Ce que l’exemplaire relève, et où le voir"
                    onChange={(e) => edit(r.key, { description: e.target.value })}
                  />
                </div>
              ))}
              {reservations.length < 20 && (
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  className="gap-1.5 self-start"
                  onClick={() =>
                    setReservations((rows) => [...rows, { key: (rows.at(-1)?.key ?? 0) + 1, deliverableId: '', description: '' }])
                  }
                >
                  <HugeiconsIcon icon={PlusSignIcon} size={16} strokeWidth={1.8} />
                  {outcome === 'refus' ? 'Ajouter un point' : 'Ajouter une réserve'}
                </Button>
              )}
            </fieldset>
          )}
        </>
      )}
    </SignedCopyDialog>
  )
}

import { ArrowLeft01Icon, CheckmarkCircle02Icon, Delete02Icon, PlusSignIcon } from '@hugeicons/core-free-icons'
import { HugeiconsIcon } from '@hugeicons/react'
import { useQuery } from '@tanstack/react-query'
import { createFileRoute, Link } from '@tanstack/react-router'
import { useId, useState } from 'react'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Textarea } from '@/components/ui/textarea'
import { portalAcceptanceQuery, useDecideAcceptance } from '@/features/acceptance/api'
import { ACCEPTANCE_OUTCOME, LIFTED_LABEL, PORTAL_ACCEPTANCE_STATUS, termsSentence } from '@/features/acceptance/format'
import { fileSize } from '@/features/portal/format'
import { parseApiDate } from '@/features/projects/format'
import { StatusPill } from '@/features/projects/ui'
import { PortalSignedCopyCard } from '@/features/signed-copies/portal-signed-copy'
import { HttpError } from '@/lib/api'
import type { PortalAcceptanceReport } from '@/types/api'

/**
 * Un PV de recette, vu par le client : ce que l'agence livre, et sa reponse
 * — accepter sans reserves, avec reserves, ou refuser.
 *
 * Comme pour un document, la phrase validee vient du serveur et part avec
 * l'empreinte du PV : si le contenu ou le nom du client ont change entre
 * l'affichage et le clic, le serveur refuse. Chaque reserve devient une
 * demande que le client suit dans son espace.
 */
export const Route = createFileRoute('/client/recettes/$id')({
  loader: ({ context, params }) => context.queryClient.ensureQueryData(portalAcceptanceQuery(params.id)),
  component: ClientAcceptancePage,
  errorComponent: () => (
    <div className="flex flex-col items-start gap-3">
      <Link to="/client/projets" className="text-muted-foreground hover:text-foreground flex items-center gap-1 text-[14px]">
        <HugeiconsIcon icon={ArrowLeft01Icon} size={16} strokeWidth={1.8} />
        Mes projets
      </Link>
      <p className="bg-card text-muted-foreground rounded-[14px] border p-6 text-[15px]">
        Ce procès-verbal est introuvable, ou il ne fait pas partie de votre espace.
      </p>
    </div>
  ),
})

const WHEN = new Intl.DateTimeFormat('fr-FR', { day: 'numeric', month: 'long', year: 'numeric', hour: '2-digit', minute: '2-digit' })
const DAY = new Intl.DateTimeFormat('fr-FR', { day: 'numeric', month: 'long', year: 'numeric' })

function ClientAcceptancePage() {
  const { id } = Route.useParams()
  const { data: report } = useQuery(portalAcceptanceQuery(id))

  if (report === undefined) return null

  const status = PORTAL_ACCEPTANCE_STATUS[report.status]
  const warranty = parseApiDate(report.warranty_ends_on)

  return (
    <div className="mx-auto flex w-full max-w-[720px] flex-col gap-5">
      <Link
        to="/client/projets/$id"
        params={{ id: report.project.id }}
        hash="documents"
        className="text-muted-foreground hover:text-foreground flex items-center gap-1 self-start text-[14px]"
      >
        <HugeiconsIcon icon={ArrowLeft01Icon} size={16} strokeWidth={1.8} />
        {report.project.name}
      </Link>

      <header className="flex flex-col gap-2">
        <p className="text-muted-foreground text-[13px]">Procès-verbal de recette n° {report.numero}</p>
        <div className="flex flex-wrap items-center gap-2">
          <h1 className="font-heading text-foreground text-[24px] leading-tight font-medium [overflow-wrap:anywhere]">
            {report.title}
          </h1>
          <StatusPill label={status.label} color={status.color} pill={status.pill} />
        </div>
        <p className="text-muted-foreground text-[14px]">
          Émis le {DAY.format(new Date(report.issued_at))} · {termsSentence(report.terms)}.
        </p>
        {report.tacit_at !== null && (
          <p className="text-[14px]">
            Sans réponse de votre part, la recette sera réputée acceptée le {WHEN.format(new Date(report.tacit_at))}.
          </p>
        )}
      </header>

      <section aria-labelledby="items-title" className="flex flex-col gap-2">
        <h2 id="items-title" className="text-[15px] font-medium">
          Ce qui vous est livré
        </h2>
        <ul className="bg-card flex flex-col divide-y rounded-[14px] border">
          {report.items.map((item) => (
            <li key={item.version_id} className="flex flex-col gap-0.5 p-4">
              <Link
                to="/client/livrables/$id"
                params={{ id: item.deliverable.id }}
                className="text-[15px] font-medium hover:underline [overflow-wrap:anywhere]"
              >
                {item.deliverable.name}
              </Link>
              <span className="text-muted-foreground text-[13px] [overflow-wrap:anywhere]">
                Version {item.version}
                {item.filename !== '' && ` · ${item.filename} · ${fileSize(item.size_bytes)}`}
              </span>
              {item.url !== '' && (
                <a href={item.url} target="_blank" rel="noopener noreferrer" className="text-muted-foreground text-[13px] underline [overflow-wrap:anywhere]">
                  {item.url}
                </a>
              )}
            </li>
          ))}
        </ul>
        {report.notes !== '' && (
          <p className="text-muted-foreground text-[14px] whitespace-pre-line [overflow-wrap:anywhere]">{report.notes}</p>
        )}
        <p className="text-muted-foreground font-mono text-[12px] [overflow-wrap:anywhere]">
          Empreinte SHA-256 du procès-verbal {report.sha256}
        </p>
      </section>

      {report.statements !== null ? (
        <DecisionForm report={report} />
      ) : (
        <Outcome report={report} warranty={warranty} />
      )}

      {report.signed_copy !== null && <PortalSignedCopyCard copy={report.signed_copy} />}

      {report.reservations.length > 0 && (
        <section aria-labelledby="reservations-title" className="flex flex-col gap-2">
          <h2 id="reservations-title" className="text-[15px] font-medium">
            {report.outcome === 'refus' ? 'Points à reprendre' : 'Vos réserves'}
          </h2>
          <ul className="bg-card flex flex-col divide-y rounded-[14px] border">
            {report.reservations.map((r) => (
              <li key={r.id} className="flex flex-col gap-1 p-4 text-[14px]">
                <p className="whitespace-pre-line [overflow-wrap:anywhere]">{r.description}</p>
                <p className="text-muted-foreground flex flex-wrap gap-x-2 text-[13px]">
                  {r.deliverable !== null && <span>{r.deliverable.name}</span>}
                  {r.ticket !== null && (
                    <Link to="/client/tickets/$id" params={{ id: r.ticket.id }} className="hover:text-foreground underline">
                      Demande n° {r.ticket.numero} · {r.ticket.status}
                    </Link>
                  )}
                  {r.lifted_how !== null && <span>{LIFTED_LABEL[r.lifted_how]}</span>}
                </p>
              </li>
            ))}
          </ul>
        </section>
      )}
    </div>
  )
}

function Outcome({ report, warranty }: { report: PortalAcceptanceReport; warranty: Date | null }) {
  const lines: string[] = []
  if (report.decision !== null) {
    lines.push(
      `${ACCEPTANCE_OUTCOME[report.decision.outcome]} par ${report.decision.mine ? 'vous' : report.decision.actor_name} le ${WHEN.format(new Date(report.decision.at))}.`,
    )
  } else if (report.outcome === 'tacite' && report.decided_at !== null) {
    lines.push(`Réputé accepté sans réserves le ${WHEN.format(new Date(report.decided_at))}, faute de réponse après relances.`)
  } else if (report.outcome !== null && report.signed_copy !== null) {
    lines.push(`${ACCEPTANCE_OUTCOME[report.outcome]}, d’après l’exemplaire signé que vous avez renvoyé.`)
  }
  if (report.status === 'reserves') lines.push('Le procès-verbal sera clos quand toutes vos réserves seront levées.')
  if (report.status === 'clos' && report.outcome === 'avec_reserves') lines.push('Toutes vos réserves sont levées : le procès-verbal est clos.')
  if (warranty !== null) lines.push(`Garantie jusqu’au ${DAY.format(warranty)} inclus.`)

  return (
    <section aria-label="Réponse" role="status" className="flex flex-col gap-1.5 rounded-[14px] border p-4 text-[14px]">
      <p className="flex items-start gap-2 font-medium">
        <HugeiconsIcon icon={CheckmarkCircle02Icon} size={20} strokeWidth={1.8} className="text-brand shrink-0" />
        {lines[0] ?? 'Réponse enregistrée.'}
      </p>
      {lines.slice(1).map((line) => (
        <p key={line} className="text-muted-foreground">
          {line}
        </p>
      ))}
      {report.decision !== null && report.decision.reason !== '' && (
        <p className="text-muted-foreground whitespace-pre-line [overflow-wrap:anywhere]">Motif : {report.decision.reason}</p>
      )}
    </section>
  )
}

type Choice = 'sans_reserves' | 'avec_reserves' | 'refus'

interface Reservation {
  key: number
  deliverableId: string
  description: string
}

const CHOICES: { value: Choice; label: string }[] = [
  { value: 'sans_reserves', label: 'J’accepte la livraison sans réserves' },
  { value: 'avec_reserves', label: 'J’accepte la livraison avec des réserves' },
  { value: 'refus', label: 'Je refuse la livraison' },
]

/**
 * La reponse. La case qui reprend la phrase du serveur precede l'envoi :
 * repondre ne doit pas se faire d'un clic machinal.
 */
function DecisionForm({ report }: { report: PortalAcceptanceReport }) {
  const decide = useDecideAcceptance(report.id)
  const base = useId()
  const [choice, setChoice] = useState<Choice | null>(null)
  const [reservations, setReservations] = useState<Reservation[]>([{ key: 0, deliverableId: '', description: '' }])
  const [reason, setReason] = useState('')
  const [checked, setChecked] = useState(false)
  const [errors, setErrors] = useState<Record<string, string>>({})

  const statements = report.statements
  if (statements === null) return null

  const filled = reservations.filter((r) => r.description.trim() !== '')
  const ready =
    choice !== null &&
    checked &&
    (choice !== 'avec_reserves' || filled.length > 0) &&
    (choice !== 'refus' || reason.trim() !== '')
  const statement = choice === null ? '' : statements[choice]

  function pick(next: Choice) {
    setChoice(next)
    setChecked(false)
    setErrors({})
  }

  function edit(key: number, patch: Partial<Reservation>) {
    setReservations((rows) => rows.map((r) => (r.key === key ? { ...r, ...patch } : r)))
    setErrors({})
  }

  function send() {
    if (choice === null) return
    decide.mutate(
      {
        outcome: choice,
        reservations:
          choice === 'sans_reserves'
            ? []
            : filled.map((r) => ({ deliverable_id: r.deliverableId === '' ? null : r.deliverableId, description: r.description })),
        reason: choice === 'refus' ? reason : '',
        sha256: report.sha256,
        statement,
      },
      {
        onSuccess: () => toast.success('Votre réponse est enregistrée'),
        onError: (error) => {
          if (error instanceof HttpError && error.code === 'VALIDATION_FAILED') {
            setErrors(Object.fromEntries(Object.entries(error.details).map(([k, v]) => [k, String(v)])))
            return
          }
          toast.error(error instanceof HttpError ? error.message : 'Enregistrement impossible')
        },
      },
    )
  }

  return (
    <section aria-labelledby={`${base}-title`} className="flex flex-col gap-4 rounded-[14px] border p-4">
      <h2 id={`${base}-title`} className="text-[15px] font-medium">
        Votre réponse
      </h2>

      <fieldset className="flex flex-col gap-2">
        <legend className="sr-only">Votre décision</legend>
        {CHOICES.map((c) => (
          <label key={c.value} className="flex items-center gap-2 text-[14px]">
            <input
              type="radio"
              name={`${base}-choice`}
              value={c.value}
              checked={choice === c.value}
              onChange={() => pick(c.value)}
              className="accent-brand size-4 shrink-0"
            />
            {c.label}
          </label>
        ))}
      </fieldset>

      {choice === 'refus' && (
        <div className="flex flex-col gap-1.5">
          <label htmlFor={`${base}-reason`} className="text-[14px] font-medium">
            Motif du refus
          </label>
          <Textarea
            id={`${base}-reason`}
            value={reason}
            rows={3}
            maxLength={2000}
            aria-invalid={errors.reason !== undefined}
            onChange={(e) => {
              setReason(e.target.value)
              setErrors({})
            }}
          />
          {errors.reason !== undefined && <p className="text-destructive text-[13px]">{errors.reason}</p>}
        </div>
      )}

      {(choice === 'avec_reserves' || choice === 'refus') && (
        <fieldset className="flex flex-col gap-3">
          <legend className="mb-1 text-[14px] font-medium">
            {choice === 'refus' ? 'Points à reprendre (facultatif)' : 'Vos réserves'}
          </legend>
          {reservations.map((r, index) => (
            <div key={r.key} className="flex flex-col gap-1.5 rounded-[12px] border p-3">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <label htmlFor={`${base}-d-${r.key}`} className="text-muted-foreground text-[13px]">
                  {choice === 'refus' ? 'Point' : 'Réserve'} {index + 1} · livrable concerné
                </label>
                {reservations.length > 1 && (
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    aria-label={`Retirer ${choice === 'refus' ? 'le point' : 'la réserve'} ${index + 1}`}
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
                placeholder="Ce qui ne va pas, et où le voir"
                onChange={(e) => edit(r.key, { description: e.target.value })}
              />
            </div>
          ))}
          {reservations.length < 20 && (
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="self-start"
              onClick={() =>
                setReservations((rows) => [...rows, { key: Math.max(...rows.map((x) => x.key)) + 1, deliverableId: '', description: '' }])
              }
            >
              <HugeiconsIcon icon={PlusSignIcon} size={16} strokeWidth={1.8} />
              {choice === 'refus' ? 'Ajouter un point' : 'Ajouter une réserve'}
            </Button>
          )}
          {errors.reservations !== undefined && <p className="text-destructive text-[13px]">{errors.reservations}</p>}
          <p className="text-muted-foreground text-[13px]">Chacun devient une demande, que vous suivez dans votre espace.</p>
        </fieldset>
      )}

      {choice !== null && (
        <div className="flex items-start gap-2">
          <input
            id={`${base}-statement`}
            type="checkbox"
            checked={checked}
            onChange={(e) => setChecked(e.target.checked)}
            className="accent-brand mt-1 size-4 shrink-0"
          />
          <label htmlFor={`${base}-statement`} className="min-w-0 text-[14px] leading-[1.6] [overflow-wrap:anywhere]">
            {statement}
          </label>
        </div>
      )}

      <p className="text-muted-foreground text-[13px]">
        Votre réponse est horodatée et rattachée à votre compte. Elle vaut signature, selon les conditions générales de l’agence.
      </p>
      <Button size="lg" className="self-start" disabled={!ready || decide.isPending} onClick={send}>
        {decide.isPending ? 'Enregistrement…' : 'Envoyer ma réponse'}
      </Button>
    </section>
  )
}

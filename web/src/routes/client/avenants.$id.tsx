import { ArrowLeft01Icon, CheckmarkCircle02Icon } from '@hugeicons/core-free-icons'
import { HugeiconsIcon } from '@hugeicons/react'
import { useQuery } from '@tanstack/react-query'
import { createFileRoute, Link } from '@tanstack/react-router'
import { useId, useState } from 'react'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Textarea } from '@/components/ui/textarea'
import { portalAmendmentQuery, useDecideAmendment } from '@/features/amendments/api'
import { formatAmount, formatHours, PORTAL_AMENDMENT_STATUS } from '@/features/amendments/format'
import { StatusPill } from '@/features/projects/ui'
import { PortalSignedCopyCard } from '@/features/signed-copies/portal-signed-copy'
import { HttpError } from '@/lib/api'
import type { PortalAmendment } from '@/types/api'

/**
 * Un avenant, vu par le client : ce que l'agence ajoute, son prix, et sa
 * reponse — accepter ou refuser.
 *
 * Comme pour un PV, la phrase validee vient du serveur et part avec
 * l'empreinte de l'avenant : si le contenu a change entre l'affichage et le
 * clic, le serveur refuse.
 */
export const Route = createFileRoute('/client/avenants/$id')({
  loader: ({ context, params }) => context.queryClient.ensureQueryData(portalAmendmentQuery(params.id)),
  component: ClientAmendmentPage,
  errorComponent: () => (
    <div className="flex flex-col items-start gap-3">
      <Link to="/client/projets" className="text-muted-foreground hover:text-foreground flex items-center gap-1 text-[14px]">
        <HugeiconsIcon icon={ArrowLeft01Icon} size={16} strokeWidth={1.8} />
        Mes projets
      </Link>
      <p className="bg-card text-muted-foreground rounded-[14px] border p-6 text-[15px]">
        Cet avenant est introuvable, ou il ne fait pas partie de votre espace.
      </p>
    </div>
  ),
})

const WHEN = new Intl.DateTimeFormat('fr-FR', { day: 'numeric', month: 'long', year: 'numeric', hour: '2-digit', minute: '2-digit' })
const DAY = new Intl.DateTimeFormat('fr-FR', { day: 'numeric', month: 'long', year: 'numeric' })

function ClientAmendmentPage() {
  const { id } = Route.useParams()
  const { data: amendment } = useQuery(portalAmendmentQuery(id))

  if (amendment === undefined) return null

  const status = PORTAL_AMENDMENT_STATUS[amendment.status]
  const terms = [formatAmount(amendment.amount_cents)]
  if (amendment.hours_added !== null) {
    terms.push(`${formatHours(amendment.hours_added)} de travail en plus`)
  }
  if (amendment.delay_days > 0) {
    terms.push(`délai allongé de ${amendment.delay_days} jour${amendment.delay_days > 1 ? 's' : ''}`)
  }

  return (
    <div className="mx-auto flex w-full max-w-[720px] flex-col gap-5">
      <Link
        to="/client/projets/$id"
        params={{ id: amendment.project.id }}
        hash="documents"
        className="text-muted-foreground hover:text-foreground flex items-center gap-1 self-start text-[14px]"
      >
        <HugeiconsIcon icon={ArrowLeft01Icon} size={16} strokeWidth={1.8} />
        {amendment.project.name}
      </Link>

      <header className="flex flex-col gap-2">
        <p className="text-muted-foreground text-[13px]">Avenant n° {amendment.numero}</p>
        <div className="flex flex-wrap items-center gap-2">
          <h1 className="font-heading text-foreground text-[24px] leading-tight font-medium [overflow-wrap:anywhere]">
            {amendment.title}
          </h1>
          <StatusPill label={status.label} color={status.color} pill={status.pill} />
        </div>
        <p className="text-muted-foreground text-[14px]">
          Émis le {DAY.format(new Date(amendment.issued_at))}
          {amendment.ticket !== null && (
            <>
              {' · suite à votre '}
              <Link to="/client/tickets/$id" params={{ id: amendment.ticket.id }} className="hover:text-foreground underline">
                demande n° {amendment.ticket.numero}
              </Link>
            </>
          )}
        </p>
      </header>

      <section aria-labelledby="scope-title" className="flex flex-col gap-2">
        <h2 id="scope-title" className="text-[15px] font-medium">
          Ce que l’avenant ajoute
        </h2>
        <p className="bg-card rounded-[14px] border p-4 text-[15px] leading-[1.6] whitespace-pre-line [overflow-wrap:anywhere]">
          {amendment.scope}
        </p>
        <p className="text-[15px] font-medium">{terms.join(' · ')}</p>
        <p className="text-muted-foreground font-mono text-[12px] [overflow-wrap:anywhere]">
          Empreinte SHA-256 de l’avenant {amendment.sha256}
        </p>
      </section>

      {amendment.statements !== null ? <DecisionForm amendment={amendment} /> : <Outcome amendment={amendment} />}

      {amendment.signed_copy !== null && <PortalSignedCopyCard copy={amendment.signed_copy} />}
    </div>
  )
}

function Outcome({ amendment }: { amendment: PortalAmendment }) {
  if (amendment.decision === null && amendment.signed_copy !== null && amendment.status === 'accepte') {
    return (
      <p role="status" className="flex items-start gap-2 rounded-[14px] border p-4 text-[14px] font-medium">
        <HugeiconsIcon icon={CheckmarkCircle02Icon} size={20} strokeWidth={1.8} className="text-brand shrink-0" />
        Accepté, d’après l’exemplaire signé que vous avez renvoyé.
      </p>
    )
  }
  if (amendment.decision === null) {
    return (
      <p role="status" className="text-muted-foreground rounded-[14px] border p-4 text-[14px]">
        {amendment.withdrawn_at !== null
          ? `L’agence a retiré cet avenant le ${WHEN.format(new Date(amendment.withdrawn_at))} : il n’attend plus de réponse.`
          : 'Cet avenant n’attend pas de réponse.'}
      </p>
    )
  }
  const who = amendment.decision.mine ? 'vous' : amendment.decision.actor_name

  return (
    <section aria-label="Réponse" role="status" className="flex flex-col gap-1.5 rounded-[14px] border p-4 text-[14px]">
      <p className="flex items-start gap-2 font-medium">
        <HugeiconsIcon icon={CheckmarkCircle02Icon} size={20} strokeWidth={1.8} className="text-brand shrink-0" />
        {amendment.decision.decision === 'accepte' ? 'Accepté' : 'Refusé'} par {who} le{' '}
        {WHEN.format(new Date(amendment.decision.at))}.
      </p>
      {amendment.decision.reason !== '' && (
        <p className="text-muted-foreground whitespace-pre-line [overflow-wrap:anywhere]">Motif : {amendment.decision.reason}</p>
      )}
    </section>
  )
}

type Choice = 'accepte' | 'refuse'

const CHOICES: { value: Choice; label: string }[] = [
  { value: 'accepte', label: 'J’accepte l’avenant' },
  { value: 'refuse', label: 'Je refuse l’avenant' },
]

/**
 * La reponse. La case qui reprend la phrase du serveur precede l'envoi :
 * engager une depense ne doit pas se faire d'un clic machinal.
 */
function DecisionForm({ amendment }: { amendment: PortalAmendment }) {
  const decide = useDecideAmendment(amendment.id)
  const base = useId()
  const [choice, setChoice] = useState<Choice | null>(null)
  const [reason, setReason] = useState('')
  const [checked, setChecked] = useState(false)
  const [errors, setErrors] = useState<Record<string, string>>({})

  const statements = amendment.statements
  if (statements === null) return null

  const ready = choice !== null && checked && (choice !== 'refuse' || reason.trim() !== '')
  const statement = choice === null ? '' : statements[choice]

  function pick(next: Choice) {
    setChoice(next)
    setChecked(false)
    setErrors({})
  }

  function send() {
    if (choice === null) return
    decide.mutate(
      { decision: choice, reason: choice === 'refuse' ? reason : '', sha256: amendment.sha256, statement },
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

      {choice === 'refuse' && (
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

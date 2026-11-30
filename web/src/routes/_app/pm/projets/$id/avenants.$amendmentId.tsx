import { Alert02Icon, ArrowLeft01Icon } from '@hugeicons/core-free-icons'
import { HugeiconsIcon } from '@hugeicons/react'
import { useQuery } from '@tanstack/react-query'
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
import { useId, useState } from 'react'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import {
  amendmentQuery,
  useApplyAmendment,
  useDeleteAmendment,
  useIssueAmendment,
  useUpdateAmendment,
  useWithdrawAmendment,
} from '@/features/amendments/api'
import {
  AMENDMENT_STATUS,
  amendmentLabel,
  centsInput,
  formatAmount,
  formatHours as hours,
  parseDecimal,
  parseEuros,
} from '@/features/amendments/format'
import { parseApiDate } from '@/features/projects/format'
import { StatusPill } from '@/features/projects/ui'
import { formatDateTime } from '@/features/tickets/format'
import { HttpError } from '@/lib/api'
import { can, sessionQuery } from '@/lib/auth'
import type { AmendmentDetail, UpdateAmendment } from '@/types/api'

/**
 * Un avenant, cote agence.
 *
 * Il part d'un ticket d'evolution. Au brouillon, l'equipe decrit le perimetre ;
 * qui voit les budgets le chiffre et l'emet. Le contenu se fige alors avec son
 * empreinte, le client l'accepte ou le refuse sur le portail, et une fois
 * accepte, le report sur le projet (heures vendues, echeance) se fait d'un
 * geste.
 */
export const Route = createFileRoute('/_app/pm/projets/$id/avenants/$amendmentId')({
  loader: ({ context, params }) => context.queryClient.ensureQueryData(amendmentQuery(params.amendmentId)),
  component: AmendmentPage,
  errorComponent: () => (
    <p role="alert" className="text-destructive m-4 rounded-[12px] border p-4 text-[13px]">
      Cet avenant est introuvable.
    </p>
  ),
})

const DAY = new Intl.DateTimeFormat('fr-FR', { day: 'numeric', month: 'long', year: 'numeric' })

function failure(error: unknown, fallback: string) {
  toast.error(error instanceof HttpError ? error.message : fallback)
}

function day(value: string | null): string {
  const date = parseApiDate(value)
  return date === null ? 'aucune' : DAY.format(date)
}

function AmendmentPage() {
  const { id, amendmentId } = Route.useParams()
  const { data: session } = useQuery(sessionQuery)
  const { data: amendment } = useQuery(amendmentQuery(amendmentId))

  if (amendment === undefined) return null

  const status = AMENDMENT_STATUS[amendment.status]
  const canWrite = can(session, 'documents.write')

  return (
    <div className="mx-auto flex w-full max-w-[880px] flex-col gap-4 p-4">
      <Link
        to="/pm/projets/$id/documents"
        params={{ id }}
        search={{ page: 1 }}
        className="text-muted-foreground hover:text-foreground flex items-center gap-1 self-start text-[13px]"
      >
        <HugeiconsIcon icon={ArrowLeft01Icon} size={16} strokeWidth={1.8} />
        Documents du projet
      </Link>

      <header className="flex flex-col gap-1">
        <p className="text-muted-foreground text-[13px]">
          {amendmentLabel(amendment.numero)} · depuis le{' '}
          <Link to="/pm/tickets/$id" params={{ id: amendment.ticket.id }} className="hover:text-foreground underline">
            ticket #{amendment.ticket.numero}
          </Link>
        </p>
        <div className="flex flex-wrap items-center gap-2">
          <h1 className="text-[22px] leading-tight font-medium [overflow-wrap:anywhere]">{amendment.title}</h1>
          <StatusPill label={status.label} color={status.color} pill={status.pill} />
        </div>
        {amendment.replaces_id !== null && (
          <p className="text-muted-foreground text-[13px]">
            Remplace un{' '}
            <Link
              to="/pm/projets/$id/avenants/$amendmentId"
              params={{ id, amendmentId: amendment.replaces_id }}
              className="hover:text-foreground underline"
            >
              avenant retiré ou refusé
            </Link>
            .
          </p>
        )}
      </header>

      {amendment.status === 'brouillon' ? (
        canWrite ? (
          <DraftEditor key={amendment.id} amendment={amendment} projectId={id} />
        ) : (
          <p className="text-muted-foreground rounded-[12px] border p-4 text-[14px]">Cet avenant est en cours de rédaction.</p>
        )
      ) : (
        <IssuedAmendment amendment={amendment} canWrite={canWrite} canApply={can(session, 'projects.write')} />
      )}
    </div>
  )
}

// --- Brouillon -------------------------------------------------------------------

interface DraftValues {
  title: string
  scope: string
  amount: string
  hours: string
  delay: string
}

function valuesOf(amendment: AmendmentDetail): DraftValues {
  return {
    title: amendment.title,
    scope: amendment.scope,
    amount: centsInput(amendment.amount_cents),
    hours: amendment.hours_added === null ? '' : String(amendment.hours_added).replace('.', ','),
    delay: amendment.delay_days === 0 ? '' : String(amendment.delay_days),
  }
}

/** La saisie en corps de requete ; une valeur illisible devient une erreur de champ. */
function bodyOf(values: DraftValues, budgetHidden: boolean): { body: UpdateAmendment; errors: Record<string, string> } {
  const errors: Record<string, string> = {}
  const body: UpdateAmendment = { title: values.title, scope: values.scope }
  const delay = values.delay.trim() === '' ? 0 : Number(values.delay.trim())
  if (Number.isInteger(delay)) body.delay_days = delay
  else errors.delay_days = 'Nombre de jours entier attendu'

  if (!budgetHidden) {
    const amount = parseEuros(values.amount)
    if (Number.isNaN(amount)) errors.amount_cents = 'Montant attendu, par exemple « 1 250,00 »'
    else if (amount !== null) body.amount_cents = amount
    const added = parseDecimal(values.hours)
    if (Number.isNaN(added)) errors.hours_added = 'Nombre d’heures attendu, par exemple « 12,5 »'
    else body.hours_added = added
  }
  return { body, errors }
}

function DraftEditor({ amendment, projectId }: { amendment: AmendmentDetail; projectId: string }) {
  const update = useUpdateAmendment(amendment.id)
  const issue = useIssueAmendment(amendment.id)
  const remove = useDeleteAmendment(amendment.id)
  const navigate = useNavigate()
  const base = useId()
  const initial = valuesOf(amendment)
  const [values, setValues] = useState(initial)
  const [errors, setErrors] = useState<Record<string, string>>({})
  const [confirming, setConfirming] = useState(false)
  const dirty = JSON.stringify(values) !== JSON.stringify(initial)
  const busy = update.isPending || issue.isPending || remove.isPending

  function set<K extends keyof DraftValues>(key: K, value: DraftValues[K]) {
    setValues((v) => ({ ...v, [key]: value }))
    setErrors({})
  }

  function save() {
    const { body, errors: local } = bodyOf(values, amendment.budget_hidden)
    if (Object.keys(local).length > 0) {
      setErrors(local)
      return
    }
    update.mutate(body, {
      onSuccess: (next) => {
        setValues(valuesOf(next))
        toast.success('Brouillon enregistré')
      },
      onError: (error) => {
        if (error instanceof HttpError && error.code === 'VALIDATION_FAILED') {
          setErrors(Object.fromEntries(Object.entries(error.details).map(([k, v]) => [k, String(v)])))
          return
        }
        failure(error, 'Enregistrement impossible')
      },
    })
  }

  return (
    <form
      noValidate
      className="flex flex-col gap-4"
      onSubmit={(event) => {
        event.preventDefault()
        save()
      }}
    >
      <section className="flex flex-col gap-3 rounded-[12px] border p-4">
        <Field id={`${base}-title`} label="Titre" error={errors.title}>
          <Input
            id={`${base}-title`}
            value={values.title}
            maxLength={200}
            aria-invalid={errors.title !== undefined}
            onChange={(e) => set('title', e.target.value)}
          />
        </Field>
        <Field id={`${base}-scope`} label="Périmètre" hint="Ce que l’avenant ajoute, tel que le client le lira." error={errors.scope}>
          <Textarea
            id={`${base}-scope`}
            value={values.scope}
            rows={6}
            aria-invalid={errors.scope !== undefined}
            aria-describedby={`${base}-scope-hint`}
            onChange={(e) => set('scope', e.target.value)}
          />
        </Field>
      </section>

      <fieldset className="grid gap-3 rounded-[12px] border p-4 sm:grid-cols-3">
        <legend className="px-1 text-[15px] font-medium">Chiffrage</legend>
        {amendment.budget_hidden ? (
          <p className="text-muted-foreground text-[14px] sm:col-span-2">
            Le montant et les heures sont réservés aux comptes qui voient les budgets.
          </p>
        ) : (
          <>
            <Field id={`${base}-amount`} label="Montant HT (€)" hint="Exigé pour émettre." error={errors.amount_cents}>
              <Input
                id={`${base}-amount`}
                value={values.amount}
                inputMode="decimal"
                placeholder="1 250,00"
                aria-invalid={errors.amount_cents !== undefined}
                aria-describedby={`${base}-amount-hint`}
                onChange={(e) => set('amount', e.target.value)}
              />
            </Field>
            <Field id={`${base}-hours`} label="Heures vendues en plus" hint="Vide : aucune." error={errors.hours_added}>
              <Input
                id={`${base}-hours`}
                value={values.hours}
                inputMode="decimal"
                aria-invalid={errors.hours_added !== undefined}
                aria-describedby={`${base}-hours-hint`}
                onChange={(e) => set('hours', e.target.value)}
              />
            </Field>
          </>
        )}
        <Field id={`${base}-delay`} label="Délai en plus (jours)" hint="Vide : l’échéance ne bouge pas." error={errors.delay_days}>
          <Input
            id={`${base}-delay`}
            value={values.delay}
            inputMode="numeric"
            aria-invalid={errors.delay_days !== undefined}
            aria-describedby={`${base}-delay-hint`}
            onChange={(e) => set('delay', e.target.value)}
          />
        </Field>
      </fieldset>

      <div className="flex flex-wrap items-center gap-2">
        <Button type="submit" variant="outline" disabled={!dirty || busy}>
          {update.isPending ? 'Enregistrement…' : 'Enregistrer le brouillon'}
        </Button>
        <Button
          type="button"
          variant="ghost"
          disabled={busy}
          onClick={() =>
            remove.mutate(undefined, {
              onSuccess: () => {
                toast.success('Brouillon supprimé')
                void navigate({ to: '/pm/projets/$id/documents', params: { id: projectId }, search: { page: 1 } })
              },
              onError: (e) => failure(e, 'Suppression impossible'),
            })
          }
        >
          Supprimer le brouillon
        </Button>
      </div>

      <section aria-label="Émission" className="flex flex-col gap-2 rounded-[12px] border p-4">
        {amendment.is_internal ? (
          <p className="text-muted-foreground text-[14px]">Projet interne : pas de client à qui soumettre l’avenant.</p>
        ) : amendment.budget_hidden ? (
          <p className="text-muted-foreground text-[14px]">
            Un compte qui voit les budgets chiffre l’avenant et l’émet au client.
          </p>
        ) : amendment.portal_recipients === 0 ? (
          <Warning text="Aucun compte du portail n’est ouvert pour ce client : invitez quelqu’un avant d’émettre l’avenant." />
        ) : confirming ? (
          <>
            <p className="text-[14px]">
              Émettre fige l’avenant à {formatAmount(amendment.amount_cents)} avec son empreinte, et prévient{' '}
              {amendment.portal_recipients} compte{amendment.portal_recipients > 1 ? 's' : ''} du portail. Il ne se modifie
              plus ensuite.
            </p>
            <div className="flex flex-wrap gap-2">
              <Button
                type="button"
                disabled={busy}
                onClick={() =>
                  issue.mutate(undefined, {
                    onSuccess: () => {
                      toast.success('Avenant émis : le client est prévenu')
                      setConfirming(false)
                    },
                    onError: (e) => {
                      setConfirming(false)
                      failure(e, 'Émission impossible')
                    },
                  })
                }
              >
                {issue.isPending ? 'Émission…' : 'Confirmer l’émission'}
              </Button>
              <Button type="button" variant="outline" disabled={busy} onClick={() => setConfirming(false)}>
                Annuler
              </Button>
            </div>
          </>
        ) : (
          <>
            <p className="text-muted-foreground text-[14px]">
              {amendment.amount_cents === null
                ? 'Chiffrez l’avenant avant de l’émettre.'
                : amendment.scope.trim() === ''
                  ? 'Décrivez le périmètre avant d’émettre l’avenant.'
                  : `Le client l’accepte ou le refuse sur le portail.${dirty ? ' Enregistrez le brouillon avant de l’émettre.' : ''}`}
            </p>
            <Button
              type="button"
              className="self-start"
              disabled={busy || dirty || amendment.amount_cents === null || amendment.scope.trim() === ''}
              onClick={() => setConfirming(true)}
            >
              Émettre l’avenant
            </Button>
          </>
        )}
      </section>
    </form>
  )
}

function Field({
  id,
  label,
  hint,
  error,
  children,
}: {
  id: string
  label: string
  hint?: string
  error?: string
  children: React.ReactNode
}) {
  return (
    <div className="flex flex-col gap-1.5">
      <Label htmlFor={id}>{label}</Label>
      {children}
      {(error ?? hint) !== undefined && (
        <p id={`${id}-hint`} className={error !== undefined ? 'text-destructive text-[12px]' : 'text-muted-foreground text-[12px]'}>
          {error ?? hint}
        </p>
      )}
    </div>
  )
}

function Warning({ text }: { text: string }) {
  return (
    <p role="status" className="flex items-start gap-2 rounded-[10px] bg-[#fff2ea] px-3 py-2 text-[13px] text-[#b84a0c]">
      <HugeiconsIcon icon={Alert02Icon} size={16} strokeWidth={1.8} className="mt-0.5 shrink-0" />
      {text}
    </p>
  )
}

// --- Emis ---------------------------------------------------------------------------

function IssuedAmendment({
  amendment,
  canWrite,
  canApply,
}: {
  amendment: AmendmentDetail
  canWrite: boolean
  canApply: boolean
}) {
  const withdraw = useWithdrawAmendment(amendment.id)
  const apply = useApplyAmendment(amendment.id)
  const [withdrawing, setWithdrawing] = useState(false)
  const preview = amendment.apply

  return (
    <div className="flex flex-col gap-4">
      <section className="flex flex-col gap-1.5 rounded-[12px] border p-4 text-[14px]">
        <p>
          Émis le {amendment.issued_at !== null && formatDateTime(amendment.issued_at)}
          {!amendment.budget_hidden && ` · ${formatAmount(amendment.amount_cents)}`}
          {amendment.hours_added !== null && ` · ${hours(amendment.hours_added)} en plus`}
          {amendment.delay_days > 0 && ` · délai allongé de ${amendment.delay_days} jour${amendment.delay_days > 1 ? 's' : ''}`}.
        </p>
        <p className="text-muted-foreground font-mono text-[12px] [overflow-wrap:anywhere]" title={amendment.sha256}>
          Empreinte SHA-256 du contenu {amendment.sha256}
        </p>
        {amendment.withdrawn_at !== null && <p>Retiré le {formatDateTime(amendment.withdrawn_at)}.</p>}
      </section>

      <section aria-labelledby="scope-title" className="flex flex-col gap-2">
        <h2 id="scope-title" className="text-[15px] font-medium">
          Périmètre
        </h2>
        <p className="rounded-[12px] border p-3 text-[14px] whitespace-pre-line [overflow-wrap:anywhere]">{amendment.scope}</p>
      </section>

      {amendment.decision !== null && (
        <section aria-labelledby="decision-title" className="flex flex-col gap-1.5 rounded-[12px] border p-4 text-[14px]">
          <h2 id="decision-title" className="text-[15px] font-medium">
            {amendment.decision.decision === 'accepte' ? 'Accepté' : 'Refusé'} par {amendment.decision.actor_name} le{' '}
            {formatDateTime(amendment.decision.at)}
          </h2>
          {amendment.decision.statement !== '' && <p className="[overflow-wrap:anywhere]">« {amendment.decision.statement} »</p>}
          {amendment.decision.reason !== '' && <p className="whitespace-pre-line">Motif : {amendment.decision.reason}</p>}
          <p className="text-muted-foreground text-[12px]">
            {amendment.decision.actor_email}
            {amendment.decision.ip !== '' && ` · IP ${amendment.decision.ip}`}
          </p>
        </section>
      )}

      {amendment.status === 'en_attente' && canWrite && (
        <section aria-label="Retrait" className="flex flex-col gap-2 rounded-[12px] border p-4 text-[14px]">
          {withdrawing ? (
            <>
              <p>Retirer l’avenant le rend caduc : le client ne peut plus y répondre. Un nouvel avenant pourra le remplacer.</p>
              <div className="flex flex-wrap gap-2">
                <Button
                  type="button"
                  variant="destructive"
                  disabled={withdraw.isPending}
                  onClick={() =>
                    withdraw.mutate(undefined, {
                      onSuccess: () => {
                        toast.success('Avenant retiré')
                        setWithdrawing(false)
                      },
                      onError: (e) => {
                        setWithdrawing(false)
                        failure(e, 'Retrait impossible')
                      },
                    })
                  }
                >
                  {withdraw.isPending ? 'Retrait…' : 'Confirmer le retrait'}
                </Button>
                <Button type="button" variant="outline" disabled={withdraw.isPending} onClick={() => setWithdrawing(false)}>
                  Annuler
                </Button>
              </div>
            </>
          ) : (
            <>
              <p className="text-muted-foreground">En attente de la réponse du client sur le portail.</p>
              <Button type="button" variant="outline" className="self-start" onClick={() => setWithdrawing(true)}>
                Retirer l’avenant
              </Button>
            </>
          )}
        </section>
      )}

      {amendment.status === 'accepte' && (
        <section aria-labelledby="apply-title" className="flex flex-col gap-2 rounded-[12px] border p-4 text-[14px]">
          <h2 id="apply-title" className="text-[15px] font-medium">
            Report sur le projet
          </h2>
          {amendment.applied_at !== null ? (
            <p>Reporté le {formatDateTime(amendment.applied_at)}.</p>
          ) : preview !== null && canApply ? (
            <>
              <ul className="text-muted-foreground flex flex-col gap-0.5">
                {preview.hours_sold_after !== preview.hours_sold_before && (
                  <li>
                    Heures vendues : {hours(preview.hours_sold_before)} → {hours(preview.hours_sold_after)}
                  </li>
                )}
                {preview.due_on_after !== preview.due_on_before && (
                  <li>
                    Échéance : {day(preview.due_on_before)} → {day(preview.due_on_after)}
                  </li>
                )}
                {preview.hours_sold_after === preview.hours_sold_before && preview.due_on_after === preview.due_on_before && (
                  <li>Ni heures ni échéance à changer : le report marque seulement l’avenant comme pris en compte.</li>
                )}
              </ul>
              <Button
                type="button"
                className="self-start"
                disabled={apply.isPending}
                onClick={() =>
                  apply.mutate(undefined, {
                    onSuccess: () => toast.success('Avenant reporté sur le projet'),
                    onError: (e) => failure(e, 'Report impossible'),
                  })
                }
              >
                {apply.isPending ? 'Report…' : 'Reporter sur le projet'}
              </Button>
            </>
          ) : (
            <p className="text-muted-foreground">Pas encore reporté : un compte qui voit les budgets s’en charge.</p>
          )}
        </section>
      )}
    </div>
  )
}

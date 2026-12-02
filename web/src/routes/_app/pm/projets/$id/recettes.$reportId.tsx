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
  acceptanceReportQuery,
  useDeleteAcceptanceReport,
  useIssueAcceptanceReport,
  useUpdateAcceptanceReport,
} from '@/features/acceptance/api'
import { ACCEPTANCE_OUTCOME, ACCEPTANCE_STATUS, LIFTED_LABEL, reportLabel, termsSentence } from '@/features/acceptance/format'
import { shortHash } from '@/features/documents/format'
import { fileSize } from '@/features/portal/format'
import { parseApiDate } from '@/features/projects/format'
import { StatusPill } from '@/features/projects/ui'
import { SignedCopyList } from '@/features/signed-copies/signed-copy-list'
import { SignedReportDialog } from '@/features/signed-copies/signed-report-dialog'
import { formatDateTime } from '@/features/tickets/format'
import { HttpError } from '@/lib/api'
import { can, sessionQuery } from '@/lib/auth'
import type { AcceptanceItem, AcceptanceReportDetail } from '@/types/api'

/**
 * Un PV de recette, cote agence.
 *
 * Au brouillon, on choisit les livrables et on ajuste les conditions ; a
 * l'emission, le contenu se fige avec son empreinte et le client est prevenu.
 * Ensuite l'ecran suit la recette : relances, reponse, reserves et leurs
 * tickets, garantie. L'admin y depose aussi l'exemplaire que le client a
 * signe hors de Piilot (1.7.2).
 */
export const Route = createFileRoute('/_app/pm/projets/$id/recettes/$reportId')({
  loader: ({ context, params }) => context.queryClient.ensureQueryData(acceptanceReportQuery(params.reportId)),
  component: AcceptanceReportPage,
  errorComponent: () => (
    <p role="alert" className="text-destructive m-4 rounded-[12px] border p-4 text-[13px]">
      Ce PV est introuvable.
    </p>
  ),
})

const DAY = new Intl.DateTimeFormat('fr-FR', { day: 'numeric', month: 'long', year: 'numeric' })

function failure(error: unknown, fallback: string) {
  toast.error(error instanceof HttpError ? error.message : fallback)
}

function AcceptanceReportPage() {
  const { id, reportId } = Route.useParams()
  const { data: session } = useQuery(sessionQuery)
  const { data: report } = useQuery(acceptanceReportQuery(reportId))

  if (report === undefined) return null

  const status = ACCEPTANCE_STATUS[report.status]
  const canWrite = can(session, 'documents.write')
  const canManage = can(session, 'documents.manage')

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
        <p className="text-muted-foreground text-[13px]">{reportLabel(report.numero)} de recette</p>
        <div className="flex flex-wrap items-center gap-2">
          <h1 className="text-[22px] leading-tight font-medium [overflow-wrap:anywhere]">{report.title}</h1>
          <StatusPill label={status.label} color={status.color} pill={status.pill} />
        </div>
      </header>

      {report.status === 'brouillon' ? (
        canWrite ? (
          <DraftEditor key={report.id} report={report} projectId={id} canManage={canManage} />
        ) : (
          <p className="text-muted-foreground rounded-[12px] border p-4 text-[14px]">Ce PV est en cours de rédaction.</p>
        )
      ) : (
        <IssuedReport report={report} canManage={canManage} />
      )}
    </div>
  )
}

// --- Brouillon -------------------------------------------------------------------

interface DraftValues {
  title: string
  notes: string
  reminders: string
  tacit: string
  warranty: string
  selected: string[]
}

function valuesOf(report: AcceptanceReportDetail): DraftValues {
  return {
    title: report.title,
    notes: report.notes,
    reminders: report.terms.reminder_days.join(', '),
    tacit: String(report.terms.tacit_after_days),
    warranty: String(report.terms.warranty_months),
    selected: report.candidates.filter((c) => c.selected).map((c) => c.id),
  }
}

/** « 5, 10 » en [5, 10] ; une saisie illisible part telle quelle, le serveur la refuse. */
function parseDays(raw: string): number[] {
  return raw
    .split(/[,;\s]+/)
    .filter((part) => part !== '')
    .map((part) => Number.parseInt(part, 10))
}

function DraftEditor({
  report,
  projectId,
  canManage,
}: {
  report: AcceptanceReportDetail
  projectId: string
  canManage: boolean
}) {
  const update = useUpdateAcceptanceReport(report.id)
  const issue = useIssueAcceptanceReport(report.id)
  const remove = useDeleteAcceptanceReport(report.id)
  const navigate = useNavigate()
  const base = useId()
  const initial = valuesOf(report)
  const [values, setValues] = useState(initial)
  const [errors, setErrors] = useState<Record<string, string>>({})
  const [confirming, setConfirming] = useState(false)
  const dirty = JSON.stringify(values) !== JSON.stringify(initial)
  const busy = update.isPending || issue.isPending || remove.isPending
  const outdated = report.items.some((item) => item.outdated)
  // Une version sur laquelle le client a deja fait des retours le reste, meme
  // s'il accepte le PV : une reponse rendue ne se reecrit pas.
  const withFeedback = report.candidates.filter((c) => values.selected.includes(c.id) && c.decision === 'retours')

  function set<K extends keyof DraftValues>(key: K, value: DraftValues[K]) {
    setValues((v) => ({ ...v, [key]: value }))
    setErrors({})
  }

  function save() {
    update.mutate(
      {
        title: values.title,
        notes: values.notes,
        reminder_days: parseDays(values.reminders),
        tacit_after_days: Number.parseInt(values.tacit, 10),
        warranty_months: Number.parseInt(values.warranty, 10),
        deliverable_ids: values.selected,
      },
      {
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
      },
    )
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
        <div className="flex flex-col gap-1.5">
          <Label htmlFor={`${base}-title`}>Titre</Label>
          <Input
            id={`${base}-title`}
            value={values.title}
            maxLength={200}
            aria-invalid={errors.title !== undefined}
            onChange={(e) => set('title', e.target.value)}
          />
          {errors.title !== undefined && <p className="text-destructive text-[12px]">{errors.title}</p>}
        </div>
        <div className="flex flex-col gap-1.5">
          <Label htmlFor={`${base}-notes`}>Notes au client</Label>
          <Textarea
            id={`${base}-notes`}
            value={values.notes}
            rows={3}
            placeholder="Périmètre de la recette, points à vérifier…"
            aria-invalid={errors.notes !== undefined}
            onChange={(e) => set('notes', e.target.value)}
          />
          {errors.notes !== undefined && <p className="text-destructive text-[12px]">{errors.notes}</p>}
        </div>
      </section>

      <fieldset className="flex flex-col gap-2 rounded-[12px] border p-4">
        <legend className="px-1 text-[15px] font-medium">Livrables recettés</legend>
        {report.candidates.length === 0 ? (
          <p className="text-muted-foreground text-[14px]">
            Aucun livrable avec une version sur ce projet. Déposez-en un avant de rédiger le PV.
          </p>
        ) : (
          <ul className="flex flex-col gap-1.5">
            {report.candidates.map((c) => {
              const checkId = `${base}-d-${c.id}`
              const checked = values.selected.includes(c.id)
              return (
                <li key={c.id} className="flex items-start gap-2">
                  <input
                    id={checkId}
                    type="checkbox"
                    checked={checked}
                    onChange={(e) =>
                      set('selected', e.target.checked ? [...values.selected, c.id] : values.selected.filter((x) => x !== c.id))
                    }
                    className="accent-brand mt-1 size-4 shrink-0"
                  />
                  <label htmlFor={checkId} className="min-w-0 text-[14px] [overflow-wrap:anywhere]">
                    {c.title} <span className="text-muted-foreground">· version {c.version}</span>
                    {c.decision === 'valide' && <span className="text-muted-foreground"> · validée par le client</span>}
                    {c.decision === 'retours' && <span className="text-muted-foreground"> · retours du client</span>}
                  </label>
                </li>
              )
            })}
          </ul>
        )}
        {outdated && (
          <p className="rounded-[10px] bg-[#fff2ea] px-3 py-2 text-[13px] text-[#b84a0c]">
            Un livrable a reçu une nouvelle version : enregistrez le brouillon pour recetter la dernière.
          </p>
        )}
        {withFeedback.length > 0 && (
          <Warning
            text={`${
              withFeedback.length === 1
                ? `Le client a fait des retours sur « ${withFeedback[0]!.title} » dans cette version.`
                : `Le client a fait des retours sur ${withFeedback.length} de ces livrables dans leur version.`
            } S’il accepte le PV, ${withFeedback.length === 1 ? 'elle restera' : 'elles resteront'} « retours » : déposez une nouvelle version si les retours sont traités.`}
          />
        )}
        {errors.items !== undefined && <p className="text-destructive text-[12px]">{errors.items}</p>}
      </fieldset>

      <fieldset className="grid gap-3 rounded-[12px] border p-4 sm:grid-cols-3">
        <legend className="px-1 text-[15px] font-medium">Conditions</legend>
        <TermField
          id={`${base}-reminders`}
          label="Relances (jours après l’émission)"
          hint="Une à trois, par exemple « 5, 10 »."
          value={values.reminders}
          error={errors.reminder_days}
          onChange={(v) => set('reminders', v)}
        />
        <TermField
          id={`${base}-tacit`}
          label="Recette tacite (jours)"
          hint="Sans réponse après les relances."
          value={values.tacit}
          error={errors.tacit_after_days}
          inputMode="numeric"
          onChange={(v) => set('tacit', v)}
        />
        <TermField
          id={`${base}-warranty`}
          label="Garantie (mois)"
          hint="À partir de la date du PV."
          value={values.warranty}
          error={errors.warranty_months}
          inputMode="numeric"
          onChange={(v) => set('warranty', v)}
        />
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
        {report.is_internal ? (
          <p className="text-muted-foreground text-[14px]">Projet interne : pas de client à qui soumettre le PV.</p>
        ) : report.portal_recipients === 0 ? (
          <Warning text="Aucun compte du portail n’est ouvert pour ce client : invitez quelqu’un avant d’émettre le PV." />
        ) : confirming ? (
          <>
            <p className="text-[14px]">
              Émettre fige le contenu du PV et son empreinte, et prévient {report.portal_recipients} compte
              {report.portal_recipients > 1 ? 's' : ''} du portail. Il ne se modifie plus ensuite.
            </p>
            <div className="flex flex-wrap gap-2">
              <Button
                type="button"
                disabled={busy}
                onClick={() =>
                  issue.mutate(undefined, {
                    onSuccess: () => {
                      toast.success('PV émis : le client est prévenu')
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
              Conditions : {termsSentence(report.terms)}.{dirty && ' Enregistrez le brouillon avant de l’émettre.'}
            </p>
            <Button
              type="button"
              className="self-start"
              disabled={busy || dirty || report.items.length === 0}
              onClick={() => setConfirming(true)}
            >
              Émettre le PV
            </Button>
          </>
        )}
        {canManage && !report.is_internal && !confirming && (
          <div className="flex flex-col items-start gap-2 border-t pt-3">
            <p className="text-muted-foreground text-[13px]">
              Le client a déjà signé ce PV hors de Piilot ? Émettez-le avec son exemplaire signé : rien ne part par e-mail
              {report.portal_recipients === 0 && ', et aucun compte du portail n’est nécessaire'}.
            </p>
            <SignedReportDialog report={report} disabled={busy || dirty || report.items.length === 0} />
          </div>
        )}
      </section>
    </form>
  )
}

/**
 * L'exemplaire signe hors plateforme : l'issue qu'il a portee quand le client
 * n'a pas repondu sur le portail, le fichier et son remplacement, et le
 * depot pour l'admin.
 */
function SignedSection({ report, canManage }: { report: AcceptanceReportDetail; canManage: boolean }) {
  const copies = report.signed_copies
  const decisive = copies.find((c) => c.decision !== null)
  const inForce = copies.some((c) => c.replaced_at === null)
  const actionable = canManage && !inForce && report.status !== 'refuse'
  if (copies.length === 0 && !actionable) return null

  return (
    <section aria-labelledby="signed-title" className="flex flex-col gap-2 rounded-[12px] border p-4 text-[14px]">
      <h2 id="signed-title" className="text-[15px] font-medium">
        {decisive !== undefined && decisive.decision !== null
          ? `${ACCEPTANCE_OUTCOME[decisive.decision as keyof typeof ACCEPTANCE_OUTCOME]} d’après l’exemplaire signé hors plateforme`
          : 'Exemplaire signé'}
      </h2>
      {decisive !== undefined && decisive.reason !== '' && <p className="whitespace-pre-line">Motif : {decisive.reason}</p>}
      {copies.length === 0 && (
        <p className="text-muted-foreground">
          {report.status === 'en_attente'
            ? 'Le client a renvoyé ce PV signé par e-mail ou par courrier ? Déposez l’exemplaire : il vaut sa réponse.'
            : 'Le client a aussi renvoyé ce PV signé ? Joignez l’exemplaire, sans changer l’issue enregistrée.'}
        </p>
      )}
      <SignedCopyList copies={copies} restricted={false} canManage={canManage} />
      {actionable && (
        <div className="self-start">
          <SignedReportDialog report={report} />
        </div>
      )}
    </section>
  )
}

function TermField({
  id,
  label,
  hint,
  value,
  error,
  inputMode,
  onChange,
}: {
  id: string
  label: string
  hint: string
  value: string
  error?: string
  inputMode?: 'numeric'
  onChange: (value: string) => void
}) {
  return (
    <div className="flex flex-col gap-1.5">
      <Label htmlFor={id}>{label}</Label>
      <Input
        id={id}
        value={value}
        inputMode={inputMode}
        aria-invalid={error !== undefined}
        aria-describedby={`${id}-hint`}
        onChange={(e) => onChange(e.target.value)}
      />
      <p id={`${id}-hint`} className={error !== undefined ? 'text-destructive text-[12px]' : 'text-muted-foreground text-[12px]'}>
        {error ?? hint}
      </p>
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

function IssuedReport({ report, canManage }: { report: AcceptanceReportDetail; canManage: boolean }) {
  const warranty = parseApiDate(report.warranty_ends_on)
  // Clos, le PV a valide les versions en attente ; celles en retours le
  // restent, et l'equipe doit le voir.
  const stillFeedback = report.closed_at === null ? [] : report.items.filter((item) => item.decision === 'retours')

  return (
    <div className="flex flex-col gap-4">
      <section className="flex flex-col gap-1.5 rounded-[12px] border p-4 text-[14px]">
        <p>
          Émis le {report.issued_at !== null && formatDateTime(report.issued_at)} · {termsSentence(report.terms)}.
        </p>
        <p className="text-muted-foreground font-mono text-[12px] [overflow-wrap:anywhere]" title={report.sha256}>
          Empreinte SHA-256 du contenu {report.sha256}
        </p>
        {report.status === 'en_attente' && (
          <>
            {report.next_reminder_at !== null && (
              <p className="text-muted-foreground">Prochaine relance le {formatDateTime(report.next_reminder_at)}.</p>
            )}
            {report.tacit_at !== null && report.tacit_blocked === '' && (
              <p className="text-muted-foreground">Sans réponse, réputé accepté le {formatDateTime(report.tacit_at)}.</p>
            )}
            {report.tacit_blocked === 'no_recipient' && (
              <Warning text="Plus aucun compte du portail n’est actif pour ce client : les relances ne partent pas et la recette tacite ne court pas." />
            )}
            {report.tacit_blocked === 'mail_disabled' && (
              <Warning text="L’envoi d’e-mails n’est pas configuré : les relances ne partent pas et la recette tacite ne court pas." />
            )}
          </>
        )}
        {warranty !== null && <p>Garantie jusqu’au {DAY.format(warranty)} inclus.</p>}
      </section>

      <section aria-labelledby="items-title" className="flex flex-col gap-2">
        <h2 id="items-title" className="text-[15px] font-medium">
          Livrables recettés
        </h2>
        <ul className="flex flex-col divide-y rounded-[12px] border">
          {report.items.map((item) => (
            <ItemRow key={item.version_id} item={item} />
          ))}
        </ul>
        {report.notes !== '' && (
          <p className="text-muted-foreground rounded-[12px] border p-3 text-[14px] whitespace-pre-line [overflow-wrap:anywhere]">
            {report.notes}
          </p>
        )}
      </section>

      {stillFeedback.length > 0 && (
        <section aria-labelledby="feedback-title" className="flex flex-col gap-2 rounded-[12px] border p-4 text-[14px]">
          <h2 id="feedback-title" className="text-[15px] font-medium">
            Restés en « retours »
          </h2>
          <p className="text-muted-foreground">
            Le PV a validé les livrables en attente. {stillFeedback.length === 1 ? 'Celui-ci garde' : 'Ceux-ci gardent'} les
            retours que le client avait faits sur la version recettée : une réponse rendue ne se réécrit pas.
          </p>
          <ul className="flex flex-col gap-1">
            {stillFeedback.map((item) => (
              <li key={item.version_id}>
                <Link
                  to="/pm/projets/$id/livrables"
                  params={{ id: report.project.id }}
                  search={{ page: 1 }}
                  className="underline [overflow-wrap:anywhere] hover:no-underline"
                >
                  {item.deliverable.name} · version {item.version}
                </Link>
              </li>
            ))}
          </ul>
        </section>
      )}

      {report.decision !== null && (
        <section aria-labelledby="decision-title" className="flex flex-col gap-1.5 rounded-[12px] border p-4 text-[14px]">
          <h2 id="decision-title" className="text-[15px] font-medium">
            {ACCEPTANCE_OUTCOME[report.decision.outcome]} par {report.decision.actor_name} le {formatDateTime(report.decision.at)}
          </h2>
          <p className="[overflow-wrap:anywhere]">« {report.decision.statement} »</p>
          {report.decision.reason !== '' && <p className="whitespace-pre-line">Motif : {report.decision.reason}</p>}
          <p className="text-muted-foreground text-[12px]">
            {report.decision.actor_email}
            {report.decision.ip !== '' && ` · IP ${report.decision.ip}`}
          </p>
        </section>
      )}
      <SignedSection report={report} canManage={canManage} />

      {report.outcome === 'tacite' && report.decided_at !== null && (
        <p className="rounded-[12px] border p-4 text-[14px]">
          Réputé accepté sans réserves le {formatDateTime(report.decided_at)}, faute de réponse après relances.
        </p>
      )}

      {report.reservations.length > 0 && (
        <section aria-labelledby="reservations-title" className="flex flex-col gap-2">
          <h2 id="reservations-title" className="text-[15px] font-medium">
            {report.outcome === 'refus' ? 'Points à reprendre' : 'Réserves'}
          </h2>
          <ul className="flex flex-col divide-y rounded-[12px] border">
            {report.reservations.map((r) => (
              <li key={r.id} className="flex flex-col gap-1 px-3 py-2.5 text-[14px]">
                <p className="whitespace-pre-line [overflow-wrap:anywhere]">{r.description}</p>
                <p className="text-muted-foreground flex flex-wrap items-center gap-x-2 text-[12px]">
                  {r.deliverable !== null && <span>{r.deliverable.name}</span>}
                  {r.ticket !== null && (
                    <Link to="/pm/tickets/$id" params={{ id: r.ticket.id }} className="hover:text-foreground underline">
                      Ticket #{r.ticket.numero}
                    </Link>
                  )}
                  <span>
                    {r.lifted_how !== null && r.lifted_at !== null
                      ? `${LIFTED_LABEL[r.lifted_how]} le ${formatDateTime(r.lifted_at)}`
                      : 'Ouverte'}
                  </span>
                </p>
              </li>
            ))}
          </ul>
        </section>
      )}

      <section aria-labelledby="sends-title" className="flex flex-col gap-2">
        <h2 id="sends-title" className="text-[15px] font-medium">
          Envois au client
        </h2>
        {report.reminders.length === 0 ? (
          <p className="text-muted-foreground text-[14px]">Aucun e-mail envoyé.</p>
        ) : (
          <ul className="flex flex-col gap-1 text-[14px]">
            {report.reminders.map((m) => (
              <li key={m.rank} className="text-muted-foreground [overflow-wrap:anywhere]">
                {m.rank === 0 ? 'Émission' : `Relance ${m.rank}`} le {formatDateTime(m.sent_at)} · {m.recipient_count}{' '}
                destinataire{m.recipient_count > 1 ? 's' : ''}
                {m.recipients.length > 0 && ` (${m.recipients.join(', ')})`}
              </li>
            ))}
          </ul>
        )}
      </section>
    </div>
  )
}

function ItemRow({ item }: { item: AcceptanceItem }) {
  return (
    <li className="flex flex-col gap-0.5 px-3 py-2.5 text-[14px]">
      <span className="font-medium [overflow-wrap:anywhere]">
        {item.deliverable.name} <span className="text-muted-foreground font-normal">· version {item.version}</span>
      </span>
      {item.filename !== '' && (
        <span className="text-muted-foreground text-[12px] [overflow-wrap:anywhere]">
          {item.filename} · {fileSize(item.size_bytes)}
          {item.sha256 !== '' && ` · SHA-256 ${shortHash(item.sha256)}…`}
        </span>
      )}
      {item.url !== '' && (
        <a href={item.url} target="_blank" rel="noreferrer" className="text-muted-foreground text-[12px] underline [overflow-wrap:anywhere]">
          {item.url}
        </a>
      )}
    </li>
  )
}

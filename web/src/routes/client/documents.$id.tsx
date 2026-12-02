import { ArrowLeft01Icon, CheckmarkCircle02Icon, Download04Icon } from '@hugeicons/core-free-icons'
import { HugeiconsIcon } from '@hugeicons/react'
import { useQuery } from '@tanstack/react-query'
import { createFileRoute, Link } from '@tanstack/react-router'
import { useId, useState } from 'react'
import { toast } from 'sonner'

import { Button, buttonVariants } from '@/components/ui/button'
import { portalDocumentFileUrl, portalDocumentQuery, useAcknowledgeDocument } from '@/features/documents/api'
import { DOCUMENT_KIND, DOCUMENT_STATUS, shortHash } from '@/features/documents/format'
import { fileSize } from '@/features/portal/format'
import { StatusPill } from '@/features/projects/ui'
import { PortalSignedCopyCard } from '@/features/signed-copies/portal-signed-copy'
import { HttpError } from '@/lib/api'
import { cn } from '@/lib/utils'
import type { PortalDocumentDetail, PortalDocumentVersion } from '@/types/api'

/**
 * Un document de projet, vu par le client : le fichier a lire, et le geste
 * que l'agence attend de lui — en accuser la lecture, ou l'accepter.
 *
 * La phrase validee vient du serveur et s'affiche telle quelle : c'est elle
 * qui s'ecrit dans l'accuse, avec l'empreinte du fichier. L'empreinte part
 * avec le clic : si le document a change entre-temps, le serveur refuse.
 *
 * Signe hors de Piilot et renvoye a l'agence, le document montre l'exemplaire
 * signe a cote de l'original : il n'attend plus de geste.
 */
export const Route = createFileRoute('/client/documents/$id')({
  loader: ({ context, params }) => context.queryClient.ensureQueryData(portalDocumentQuery(params.id)),
  component: ClientDocumentPage,
  errorComponent: () => (
    <div className="flex flex-col items-start gap-3">
      <Link to="/client/projets" className="text-muted-foreground hover:text-foreground flex items-center gap-1 text-[14px]">
        <HugeiconsIcon icon={ArrowLeft01Icon} size={16} strokeWidth={1.8} />
        Mes projets
      </Link>
      <p className="bg-card text-muted-foreground rounded-[14px] border p-6 text-[15px]">
        Ce document est introuvable, ou il ne fait pas partie de votre espace.
      </p>
    </div>
  ),
})

const WHEN = new Intl.DateTimeFormat('fr-FR', { day: 'numeric', month: 'long', year: 'numeric', hour: '2-digit', minute: '2-digit' })
const DAY = new Intl.DateTimeFormat('fr-FR', { day: 'numeric', month: 'long', year: 'numeric' })

function ClientDocumentPage() {
  const { id } = Route.useParams()
  const { data: doc } = useQuery(portalDocumentQuery(id))

  if (doc === undefined) return null

  const status = DOCUMENT_STATUS[doc.status]

  return (
    <div className="mx-auto flex w-full max-w-[720px] flex-col gap-5">
      <Link
        to="/client/projets/$id"
        params={{ id: doc.project.id }}
        hash="documents"
        className="text-muted-foreground hover:text-foreground flex items-center gap-1 self-start text-[14px]"
      >
        <HugeiconsIcon icon={ArrowLeft01Icon} size={16} strokeWidth={1.8} />
        {doc.project.name}
      </Link>

      <header className="flex flex-col gap-2">
        <p className="text-muted-foreground text-[13px]">{DOCUMENT_KIND[doc.kind]}</p>
        <div className="flex flex-wrap items-center gap-2">
          <h1 className="font-heading text-foreground text-[24px] leading-tight font-medium">{doc.title}</h1>
          <StatusPill label={status.label} color={status.color} pill={status.pill} />
        </div>
      </header>

      <VersionFile version={doc.current} label={`Version ${doc.current.numero}`} />
      {doc.current.signed_copy !== null && <PortalSignedCopyCard copy={doc.current.signed_copy} />}

      <Gesture doc={doc} />

      {doc.current.acknowledgements.length > 0 && (
        <section aria-labelledby="acks-title" className="flex flex-col gap-2">
          <h2 id="acks-title" className="text-[15px] font-medium">
            Chez vous
          </h2>
          <ul className="flex flex-col gap-1.5">
            {doc.current.acknowledgements.map((ack, index) => (
              <li key={`${ack.at}-${index}`} className="text-muted-foreground text-[14px]">
                {ack.decision === 'accepte' ? 'Accepté' : 'Lu'} par {ack.mine ? 'vous' : ack.actor_name} le{' '}
                {WHEN.format(new Date(ack.at))}
              </li>
            ))}
          </ul>
        </section>
      )}

      {doc.previous.length > 0 && (
        <section aria-labelledby="previous-title" className="flex flex-col gap-2">
          <h2 id="previous-title" className="text-[15px] font-medium">
            Versions précédentes
          </h2>
          <ul className="flex flex-col gap-2">
            {doc.previous.map((version) => (
              <li key={version.id} className="flex flex-col gap-2">
                <VersionFile version={version} label={`Version ${version.numero}`} muted />
                {version.signed_copy !== null && <PortalSignedCopyCard copy={version.signed_copy} />}
              </li>
            ))}
          </ul>
        </section>
      )}
    </div>
  )
}

function VersionFile({ version, label, muted = false }: { version: PortalDocumentVersion; label: string; muted?: boolean }) {
  return (
    <div className={cn('bg-card flex flex-wrap items-center justify-between gap-3 rounded-[14px] border p-4', muted && 'bg-transparent')}>
      <div className="flex min-w-0 flex-col gap-1">
        <p className="text-[15px] font-medium">{label}</p>
        <p className="text-muted-foreground text-[13px]">
          {version.filename} · {fileSize(version.size_bytes)} · publiée le {DAY.format(new Date(version.published_at))}
        </p>
        <p className="text-muted-foreground font-mono text-[12px]" title={version.sha256}>
          Empreinte SHA-256 {shortHash(version.sha256)}…
        </p>
      </div>
      <a href={portalDocumentFileUrl(version.id)} className={buttonVariants({ variant: 'outline', size: 'lg' })}>
        <HugeiconsIcon icon={Download04Icon} size={18} strokeWidth={1.8} />
        Télécharger le PDF
      </a>
    </div>
  )
}

/**
 * Le geste attendu. Pour un document a accepter, la case « j'ai lu » precede
 * le bouton : accepter sans avoir ouvert le fichier ne doit pas se faire d'un
 * clic machinal.
 */
function Gesture({ doc }: { doc: PortalDocumentDetail }) {
  const acknowledge = useAcknowledgeDocument(doc.id)
  const [checked, setChecked] = useState(false)
  const checkId = useId()
  const accept = doc.expects === 'acceptation'

  function send(decision: 'lu' | 'accepte') {
    acknowledge.mutate(
      {
        versionId: doc.current.id,
        decision,
        sha256: doc.current.sha256,
        statement: decision === 'accepte' ? doc.statements.accepte : doc.statements.lu,
      },
      {
        onSuccess: () =>
          toast.success(decision === 'accepte' ? 'Votre acceptation est enregistrée' : 'Lecture enregistrée'),
        onError: (error) => toast.error(error instanceof HttpError ? error.message : 'Enregistrement impossible'),
      },
    )
  }

  // Signe hors de Piilot : l'exemplaire vaut l'acceptation, rien n'est
  // attendu ici.
  if (accept && doc.current.signed_copy !== null) {
    return <Done text="L’agence a reçu cette version signée : elle est acceptée. L’exemplaire signé est à côté de l’original." />
  }
  if (accept && doc.accepted_by_me) {
    return <Done text="Vous avez accepté cette version. Votre acceptation est enregistrée avec l’empreinte du fichier." />
  }
  if (!accept && doc.read_by_me) {
    return <Done text="Vous avez indiqué avoir lu ce document." />
  }

  if (!accept) {
    return (
      <section aria-label="Votre réponse" className="flex flex-col gap-3 rounded-[14px] border p-4">
        <p className="text-[14px] [overflow-wrap:anywhere]">{doc.statements.lu}</p>
        <Button size="lg" className="self-start" disabled={acknowledge.isPending} onClick={() => send('lu')}>
          {acknowledge.isPending ? 'Enregistrement…' : 'J’ai lu ce document'}
        </Button>
      </section>
    )
  }

  return (
    <section aria-label="Votre réponse" className="flex flex-col gap-3 rounded-[14px] border p-4">
      <p className="text-[14px] font-medium">Ce document attend votre acceptation.</p>
      <div className="flex items-start gap-2">
        <input
          id={checkId}
          type="checkbox"
          checked={checked}
          onChange={(event) => setChecked(event.target.checked)}
          className="accent-brand mt-1 size-4 shrink-0"
        />
        <label htmlFor={checkId} className="min-w-0 text-[14px] leading-[1.6] [overflow-wrap:anywhere]">
          {doc.statements.accepte}
        </label>
      </div>
      <p className="text-muted-foreground text-[13px]">
        Votre acceptation est horodatée et rattachée à votre compte. Elle vaut signature, selon les conditions générales de l’agence.
      </p>
      <Button size="lg" className="self-start" disabled={!checked || acknowledge.isPending} onClick={() => send('accepte')}>
        {acknowledge.isPending ? 'Enregistrement…' : 'Accepter le document'}
      </Button>
    </section>
  )
}

function Done({ text }: { text: string }) {
  return (
    <p role="status" className="flex items-start gap-2 rounded-[14px] border p-4 text-[14px]">
      <HugeiconsIcon icon={CheckmarkCircle02Icon} size={20} strokeWidth={1.8} className="text-brand shrink-0" />
      {text}
    </p>
  )
}

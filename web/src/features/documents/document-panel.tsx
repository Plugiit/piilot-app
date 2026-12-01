import { Copy01Icon, Download04Icon, FileVerifiedIcon, Upload04Icon } from '@hugeicons/core-free-icons'
import { HugeiconsIcon } from '@hugeicons/react'
import { useQuery } from '@tanstack/react-query'
import { useId, useRef, useState } from 'react'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from '@/components/ui/sheet'
import {
  documentFileUrl,
  documentQuery,
  useAddDocumentVersion,
  useDeleteDocument,
  useDeleteDocumentDraft,
  usePublishDocumentVersion,
} from '@/features/documents/api'
import { DOCUMENT_KIND, DOCUMENT_STATUS, EXPECTS_LABEL, shortHash } from '@/features/documents/format'
import { matchVersion, sha256Hex } from '@/features/documents/verify'
import { fileSize } from '@/features/portal/format'
import { StatusPill } from '@/features/projects/ui'
import { useSignDocumentVersion } from '@/features/signed-copies/api'
import { dayOf } from '@/features/signed-copies/format'
import { SignedCopyDialog } from '@/features/signed-copies/signed-copy-dialog'
import { SignedCopyList } from '@/features/signed-copies/signed-copy-list'
import { formatDateTime } from '@/features/tickets/format'
import { HttpError } from '@/lib/api'
import type { DocumentVersionEntry, ProjectDocumentDetail } from '@/types/api'

/**
 * Le panneau d'un document : ses versions, ce que le client en a dit, et les
 * gestes de l'agence (publier, deposer une nouvelle version, jeter un
 * brouillon). L'admin (documents.manage) y depose aussi l'exemplaire signe
 * que le client a renvoye hors de Piilot.
 *
 * Il s'ouvre par `?document=` dans l'adresse de l'onglet : un document se
 * partage par son lien.
 */
export function DocumentPanel({
  documentId,
  onClose,
  canWrite,
  canManage = false,
}: {
  documentId: string | undefined
  onClose: () => void
  canWrite: boolean
  /** documents.manage : deposer et remplacer un exemplaire signe. */
  canManage?: boolean
}) {
  return (
    <Sheet open={documentId !== undefined} onOpenChange={(open) => !open && onClose()}>
      <SheetContent className="w-full overflow-y-auto sm:max-w-[560px]">
        {documentId !== undefined && (
          <PanelBody documentId={documentId} onClose={onClose} canWrite={canWrite} canManage={canManage} />
        )}
      </SheetContent>
    </Sheet>
  )
}

function failure(error: unknown, fallback: string) {
  toast.error(error instanceof HttpError ? error.message : fallback)
}

function PanelBody({
  documentId,
  onClose,
  canWrite,
  canManage,
}: {
  documentId: string
  onClose: () => void
  canWrite: boolean
  canManage: boolean
}) {
  const { data: doc, isError, error } = useQuery(documentQuery(documentId))

  if (isError) {
    return (
      <p role="alert" className="text-destructive m-4 text-[13px]">
        {error instanceof HttpError ? error.message : 'Chargement impossible'}
      </p>
    )
  }
  if (doc === undefined) {
    return <p className="text-muted-foreground m-4 text-[13px]">Chargement…</p>
  }

  const status = DOCUMENT_STATUS[doc.status]
  const draft = doc.versions.find((v) => v.published_at === null)
  const published = doc.versions.filter((v) => v.published_at !== null)
  const writable = canWrite && !doc.restricted
  const signable = canManage && !doc.restricted && doc.expects === 'acceptation'

  return (
    <div className="flex flex-col gap-5 pb-6">
      <SheetHeader className="gap-2 pr-10">
        <p className="text-muted-foreground text-[12px] tracking-wide uppercase">{DOCUMENT_KIND[doc.kind]}</p>
        <SheetTitle className="text-[18px] leading-snug">{doc.title}</SheetTitle>
        <SheetDescription asChild>
          <div className="flex flex-wrap items-center gap-2">
            <StatusPill label={status.label} color={status.color} pill={status.pill} />
            <span className="text-muted-foreground text-[13px]">{EXPECTS_LABEL[doc.expects]}</span>
          </div>
        </SheetDescription>
      </SheetHeader>

      <div className="flex flex-col gap-5 px-4">
        {doc.restricted && (
          <p className="bg-muted text-muted-foreground rounded-[10px] px-3 py-2 text-[13px]">
            Ce document porte des montants : son fichier est réservé à qui voit les budgets. Vous voyez où il en est.
          </p>
        )}

        {writable && <Actions doc={doc} draft={draft} hasPublished={published.length > 0} onDeleted={onClose} />}

        {signable && <SignedAction doc={doc} draft={draft} />}

        <section aria-labelledby="versions-title" className="flex flex-col gap-3">
          <h3 id="versions-title" className="text-[14px] font-medium">
            Versions
          </h3>
          <ol className="flex flex-col gap-3">
            {doc.versions.map((version) => (
              <VersionCard key={version.id} version={version} restricted={doc.restricted} canManage={canManage} />
            ))}
          </ol>
        </section>

        {published.length > 0 && <VerifyFile versions={published} />}
      </div>
    </div>
  )
}

function Actions({
  doc,
  draft,
  hasPublished,
  onDeleted,
}: {
  doc: ProjectDocumentDetail
  draft: DocumentVersionEntry | undefined
  hasPublished: boolean
  onDeleted: () => void
}) {
  const publish = usePublishDocumentVersion()
  const dropDraft = useDeleteDocumentDraft()
  const addVersion = useAddDocumentVersion(doc.id)
  const remove = useDeleteDocument()
  const input = useRef<HTMLInputElement>(null)
  const inputId = useId()
  // Publier ne se rattrape pas : le client est prevenu et la version se
  // fige. Le geste demande donc une confirmation, posee dans le panneau.
  const [confirming, setConfirming] = useState(false)
  const busy = publish.isPending || dropDraft.isPending || addVersion.isPending || remove.isPending

  return (
    <section aria-label="Actions" className="flex flex-col gap-3 rounded-[12px] border p-3">
      {draft !== undefined ? (
        confirming ? (
          <div className="flex flex-col gap-2">
            <p className="text-[13px]">
              Publier cette version la fige et prévient le client{hasPublished ? ' ; elle remplace la version courante' : ''}.
            </p>
            <div className="flex flex-wrap gap-2">
              <Button
                size="sm"
                disabled={busy}
                onClick={() =>
                  publish.mutate(draft.id, {
                    onSuccess: () => {
                      toast.success('Version publiée : le client est prévenu')
                      setConfirming(false)
                    },
                    onError: (e) => failure(e, 'Publication impossible'),
                  })
                }
              >
                {publish.isPending ? 'Publication…' : 'Confirmer la publication'}
              </Button>
              <Button size="sm" variant="outline" disabled={busy} onClick={() => setConfirming(false)}>
                Annuler
              </Button>
            </div>
          </div>
        ) : (
          <div className="flex flex-wrap gap-2">
            <Button size="sm" disabled={busy} onClick={() => setConfirming(true)}>
              Publier le brouillon
            </Button>
            <Button
              size="sm"
              variant="outline"
              disabled={busy}
              onClick={() =>
                dropDraft.mutate(draft.id, {
                  onSuccess: () => toast.success('Brouillon supprimé'),
                  onError: (e) => failure(e, 'Suppression impossible'),
                })
              }
            >
              Supprimer le brouillon
            </Button>
          </div>
        )
      ) : (
        <div className="flex flex-wrap items-center gap-2">
          <label htmlFor={inputId} className="sr-only">
            Fichier PDF de la nouvelle version
          </label>
          <input
            id={inputId}
            ref={input}
            type="file"
            accept="application/pdf,.pdf"
            className="sr-only"
            onChange={(event) => {
              const file = event.target.files?.[0]
              event.target.value = ''
              if (file === undefined) return
              addVersion.mutate(file, {
                onSuccess: () => toast.success('Nouvelle version déposée en brouillon'),
                onError: (e) => failure(e, 'Dépôt impossible'),
              })
            }}
          />
          <Button size="sm" variant="outline" className="gap-1.5" disabled={busy} onClick={() => input.current?.click()}>
            <HugeiconsIcon icon={Upload04Icon} size={16} strokeWidth={1.8} />
            {addVersion.isPending ? 'Dépôt…' : 'Déposer une nouvelle version'}
          </Button>
        </div>
      )}

      {!hasPublished && (
        <Button
          size="sm"
          variant="ghost"
          className="text-destructive self-start"
          disabled={busy}
          onClick={() =>
            remove.mutate(doc.id, {
              onSuccess: () => {
                toast.success('Document supprimé')
                onDeleted()
              },
              onError: (e) => failure(e, 'Suppression impossible'),
            })
          }
        >
          Supprimer le document
        </Button>
      )}
    </section>
  )
}

/**
 * Deposer l'exemplaire signe que le client a renvoye hors de Piilot. Sur un
 * brouillon, la version est publiee en meme temps, sans e-mail ; sur la
 * version en attente, elle devient acceptee ; sur une version deja acceptee,
 * l'exemplaire la complete.
 */
function SignedAction({ doc, draft }: { doc: ProjectDocumentDetail; draft: DocumentVersionEntry | undefined }) {
  const sign = useSignDocumentVersion()
  const current = doc.versions.find((v) => v.current)
  const target = draft ?? current
  if (target === undefined) return null
  // Un exemplaire en vigueur se remplace depuis sa carte.
  if (draft === undefined && target.signed_copies.some((c) => c.replaced_at === null)) return null

  const accepted = draft === undefined && target.accepted_at !== null
  const copy =
    draft !== undefined
      ? {
          trigger: 'Publier avec l’exemplaire signé',
          title: 'Publier avec l’exemplaire signé',
          description: (
            <p>
              Le brouillon est publié déjà accepté, à la date de signature. Le client ne reçoit ni l’e-mail « nouveau document »
              ni demande d’acceptation ; il voit l’original et l’exemplaire signé dans son espace.
            </p>
          ),
          submit: 'Publier et déposer',
          success: 'Version publiée et acceptée',
        }
      : accepted
        ? {
            trigger: 'Ajouter l’exemplaire signé',
            title: 'Ajouter l’exemplaire signé',
            description: (
              <p>
                Le client a déjà accepté cette version sur son espace. L’exemplaire signé la complète, sans changer la décision ni
                sa date.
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
                Le client a renvoyé la version {target.numero ?? ''} signée hors de Piilot. Le dépôt vaut son acceptation, à la date de
                signature.
              </p>
            ),
            submit: 'Déposer et accepter',
            success: 'Exemplaire déposé : la version est acceptée',
          }

  return (
    <section aria-label="Exemplaire signé" className="flex flex-col items-start gap-2 rounded-[12px] border p-3">
      <p className="text-muted-foreground text-[13px]">
        {accepted
          ? 'Le client a aussi renvoyé cette version signée ? Joignez l’exemplaire à son acceptation.'
          : 'Le client l’a signé hors de Piilot, par e-mail ou par courrier ? Déposez l’exemplaire : il vaut son acceptation.'}
      </p>
      <SignedCopyDialog
        trigger={copy.trigger}
        title={copy.title}
        description={copy.description}
        submitLabel={copy.submit}
        success={copy.success}
        minDate={draft === undefined && target.published_at !== null ? dayOf(target.published_at) : undefined}
        onSubmit={(values) => sign.mutateAsync({ versionId: target.id, values })}
      />
    </section>
  )
}

function VersionCard({
  version,
  restricted,
  canManage,
}: {
  version: DocumentVersionEntry
  restricted: boolean
  canManage: boolean
}) {
  return (
    <li className="flex flex-col gap-2 rounded-[12px] border p-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-[14px] font-medium">
          {version.numero === null ? 'Brouillon' : `Version ${version.numero}`}
          {version.current && <span className="text-muted-foreground font-normal"> · courante</span>}
        </p>
        {!restricted && (
          <a
            href={documentFileUrl(version.id)}
            className="text-muted-foreground hover:text-foreground focus-visible:ring-ring flex items-center gap-1 rounded text-[13px] focus-visible:ring-2 focus-visible:outline-none"
          >
            <HugeiconsIcon icon={Download04Icon} size={16} strokeWidth={1.6} />
            Télécharger
          </a>
        )}
      </div>

      <p className="text-muted-foreground text-[13px]">
        {version.filename} · {fileSize(version.size_bytes)} ·{' '}
        {version.published_at === null ? `déposé le ${formatDateTime(version.created_at)}` : `publié le ${formatDateTime(version.published_at)}`}
      </p>

      <Fingerprint hash={version.sha256} />

      <SignedCopyList copies={version.signed_copies} restricted={restricted} canManage={canManage} />

      {version.acknowledgements.length > 0 && (
        <ul className="flex flex-col gap-1.5 border-t pt-2">
          {version.acknowledgements.map((ack) => (
            <li key={ack.id} className="flex flex-col gap-0.5 text-[13px]">
              <span>
                <strong className="font-medium">{ack.decision === 'accepte' ? 'Accepté' : 'Lu'}</strong> par{' '}
                {ack.actor_name !== '' ? ack.actor_name : 'un compte anonymisé'} ({ack.client_name}) le {formatDateTime(ack.at)}
              </span>
              {ack.ip !== '' && <span className="text-muted-foreground text-[12px]">Depuis {ack.ip}</span>}
              <details className="text-muted-foreground text-[12px]">
                <summary className="cursor-pointer">Phrase validée</summary>
                <p className="mt-1 [overflow-wrap:anywhere]">{ack.statement}</p>
              </details>
            </li>
          ))}
        </ul>
      )}
    </li>
  )
}

/** L'empreinte, abregee a l'ecran et copiee en entier. */
function Fingerprint({ hash }: { hash: string }) {
  return (
    <div className="flex items-center gap-2">
      <code className="bg-muted rounded px-1.5 py-0.5 font-mono text-[12px]" title={hash}>
        SHA-256 {shortHash(hash)}…
      </code>
      <Button
        size="icon-sm"
        variant="ghost"
        aria-label="Copier l’empreinte complète"
        onClick={() =>
          void navigator.clipboard.writeText(hash).then(
            () => toast.success('Empreinte copiée'),
            () => toast.error('Copie impossible'),
          )
        }
      >
        <HugeiconsIcon icon={Copy01Icon} size={14} strokeWidth={1.8} />
      </Button>
    </div>
  )
}

/**
 * Verifier un fichier recu ailleurs : son empreinte est calculee dans le
 * navigateur, rien n'est envoye.
 */
function VerifyFile({ versions }: { versions: DocumentVersionEntry[] }) {
  const inputId = useId()
  const [result, setResult] = useState<string | null>(null)

  return (
    <section aria-labelledby={`${inputId}-title`} className="flex flex-col gap-2 rounded-[12px] border p-3">
      <h3 id={`${inputId}-title`} className="flex items-center gap-1.5 text-[14px] font-medium">
        <HugeiconsIcon icon={FileVerifiedIcon} size={16} strokeWidth={1.6} />
        Vérifier un fichier
      </h3>
      <p className="text-muted-foreground text-[13px]">
        Choisissez un PDF : son empreinte est calculée ici, sans envoi, et comparée aux versions publiées.
      </p>
      <label htmlFor={inputId} className="sr-only">
        Fichier à vérifier
      </label>
      <input
        id={inputId}
        type="file"
        className="text-[13px]"
        onChange={(event) => {
          const file = event.target.files?.[0]
          if (file === undefined) return
          setResult('Calcul de l’empreinte…')
          void sha256Hex(file).then((hash) => {
            const match = matchVersion(hash, versions)
            setResult(
              match === undefined
                ? `Aucune version publiée n’a cette empreinte (${shortHash(hash)}…).`
                : `C’est la version ${match.numero ?? ''}, publiée le ${match.published_at === null ? '' : formatDateTime(match.published_at)}.`,
            )
          })
        }}
      />
      {result !== null && (
        <p role="status" className="text-[13px]">
          {result}
        </p>
      )}
    </section>
  )
}

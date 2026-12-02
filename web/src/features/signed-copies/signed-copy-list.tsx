import { Download04Icon, SignatureIcon } from '@hugeicons/core-free-icons'
import { HugeiconsIcon } from '@hugeicons/react'
import { useId, useState } from 'react'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import { shortHash } from '@/features/documents/format'
import { fileSize } from '@/features/portal/format'
import { signedCopyFileUrl, useReplaceSignedCopy } from '@/features/signed-copies/api'
import { signedMention } from '@/features/signed-copies/format'
import { FieldError } from '@/features/signed-copies/signed-copy-dialog'
import { formatDateTime } from '@/features/tickets/format'
import { HttpError } from '@/lib/api'
import type { SignedCopy } from '@/types/api'

/**
 * Les exemplaires signes d'une piece, cote agence : celui en vigueur, puis
 * les fichiers remplaces, gardes avec leur motif (ou effaces, s'ils etaient
 * la piece d'un autre client : la ligne reste, sans fichier). Ce ne sont pas
 * des accuses du client : ni phrase validee, ni adresse IP.
 *
 * `restricted` : le fichier porte des montants que l'appelant ne voit pas
 * (devis, contrat, cession, avenant sans budgets.read).
 */
export function SignedCopyList({
  copies,
  restricted,
  canManage,
}: {
  copies: SignedCopy[]
  restricted: boolean
  canManage: boolean
}) {
  if (copies.length === 0) return null

  const current = copies.filter((c) => c.replaced_at === null)
  const replaced = copies.filter((c) => c.replaced_at !== null).reverse()

  return (
    <div className="flex flex-col gap-2">
      {current.map((copy) => (
        <CopyCard key={copy.id} copy={copy} restricted={restricted} canManage={canManage} />
      ))}
      {replaced.length > 0 && (
        <details className="text-muted-foreground text-[12px]">
          <summary className="focus-visible:ring-ring cursor-pointer rounded focus-visible:ring-2 focus-visible:outline-none">
            {replaced.length === 1 ? 'Un fichier remplacé' : `${replaced.length} fichiers remplacés`}
          </summary>
          <ul className="mt-2 flex flex-col gap-2">
            {replaced.map((copy) => (
              <li key={copy.id} className="flex flex-col gap-0.5 rounded-[10px] border border-dashed p-2.5">
                <span className="[overflow-wrap:anywhere]">
                  {copy.filename !== '' ? `${copy.filename} · déposé` : 'Déposé'} par{' '}
                  {copy.uploader_name !== '' ? copy.uploader_name : 'un compte supprimé'} le {formatDateTime(copy.uploaded_at)}
                </span>
                <span>
                  Remplacé le {copy.replaced_at !== null && formatDateTime(copy.replaced_at)}
                  {copy.replaced_reason !== '' && ` : ${copy.replaced_reason}`}
                </span>
                {copy.file_erased_at !== null && (
                  <span className="flex flex-wrap items-center gap-x-1.5">
                    <span className="text-foreground font-medium">Fichier effacé : pièce d’un autre client</span>
                    <code className="font-mono text-[12px]" title={copy.sha256}>
                      SHA-256 {shortHash(copy.sha256)}…
                    </code>
                  </span>
                )}
                {/* Remplace, il a pu etre la piece d'un autre client : seul
                    documents.manage l'ouvre encore. Efface, il n'existe plus. */}
                {copy.file_erased_at === null && !restricted && canManage && (
                  <a
                    href={signedCopyFileUrl(copy.id)}
                    className="hover:text-foreground focus-visible:ring-ring self-start rounded underline focus-visible:ring-2 focus-visible:outline-none"
                  >
                    Télécharger le fichier remplacé
                  </a>
                )}
              </li>
            ))}
          </ul>
        </details>
      )}
    </div>
  )
}

function CopyCard({ copy, restricted, canManage }: { copy: SignedCopy; restricted: boolean; canManage: boolean }) {
  return (
    <div className="bg-muted/40 flex flex-col gap-1.5 rounded-[10px] border p-3 text-[13px]">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="flex items-center gap-1.5 font-medium">
          <HugeiconsIcon icon={SignatureIcon} size={16} strokeWidth={1.6} />
          Exemplaire signé hors plateforme
        </p>
        {!restricted && (
          <a
            href={signedCopyFileUrl(copy.id)}
            className="text-muted-foreground hover:text-foreground focus-visible:ring-ring flex items-center gap-1 rounded focus-visible:ring-2 focus-visible:outline-none"
          >
            <HugeiconsIcon icon={Download04Icon} size={16} strokeWidth={1.6} />
            Télécharger
          </a>
        )}
      </div>
      <p>{signedMention(copy.signed_on, copy.channel)}.</p>
      <p className="text-muted-foreground">
        Déposé par {copy.uploader_name !== '' ? copy.uploader_name : 'un compte supprimé'} le {formatDateTime(copy.uploaded_at)}
        {copy.complement && ', en complément de la décision déjà enregistrée'}.
      </p>
      <p className="text-muted-foreground [overflow-wrap:anywhere]">
        {copy.filename !== '' && `${copy.filename} · `}
        {fileSize(copy.size_bytes)} ·{' '}
        <code className="font-mono text-[12px]" title={copy.sha256}>
          SHA-256 {shortHash(copy.sha256)}…
        </code>
      </p>
      {copy.replaces_id !== null && (
        <p className="text-muted-foreground">
          Remplace un fichier déposé par erreur{copy.replace_reason !== '' && ` : ${copy.replace_reason}`}
        </p>
      )}
      {copy.note !== '' && <p className="whitespace-pre-line [overflow-wrap:anywhere]">{copy.note}</p>}
      {canManage && !restricted && <ReplaceDialog copy={copy} />}
    </div>
  )
}

/**
 * Remplacer un fichier errone : un motif, et l'ancien reste au dossier de
 * preuve, sauf s'il concerne un autre client : il est alors efface, et sa
 * ligne garde ses dates, son empreinte et le motif.
 */
function ReplaceDialog({ copy }: { copy: SignedCopy }) {
  const [open, setOpen] = useState(false)
  const [file, setFile] = useState<File | null>(null)
  const [reason, setReason] = useState('')
  const [note, setNote] = useState(copy.note)
  const [otherClient, setOtherClient] = useState(false)
  const [errors, setErrors] = useState<Record<string, string>>({})
  const replace = useReplaceSignedCopy()
  const ids = { file: useId(), reason: useId(), note: useId(), otherClient: useId() }

  function submit() {
    const next: Record<string, string> = {}
    if (file === null) next.file = 'Choisissez le bon fichier'
    if (reason.trim().length < 10) next.reason = 'Le motif compte au moins 10 caractères'
    setErrors(next)
    if (file === null || Object.keys(next).length > 0) return

    replace.mutate(
      { id: copy.id, file, reason: reason.trim(), note: note.trim(), otherClient },
      {
        onSuccess: () => {
          toast.success(
            otherClient
              ? 'Exemplaire remplacé : l’ancien fichier est effacé, sa trace reste'
              : 'Exemplaire remplacé : l’ancien fichier reste au dossier de preuve',
          )
          setOpen(false)
        },
        onError: (error) => {
          if (error instanceof HttpError) {
            setErrors(
              Object.fromEntries(
                Object.entries(error.details).filter((entry): entry is [string, string] => typeof entry[1] === 'string'),
              ),
            )
            toast.error(error.message)
            return
          }
          toast.error('Remplacement impossible')
        },
      },
    )
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (replace.isPending) return
        setOpen(next)
        if (next) {
          setFile(null)
          setReason('')
          setNote(copy.note)
          setOtherClient(false)
          setErrors({})
        }
      }}
    >
      <DialogTrigger asChild>
        <Button size="sm" variant="ghost" className="self-start">
          Remplacer le fichier
        </Button>
      </DialogTrigger>
      <DialogContent className="sm:max-w-[500px]">
        <form
          onSubmit={(event) => {
            event.preventDefault()
            event.stopPropagation()
            submit()
          }}
          className="flex flex-col gap-4"
          noValidate
        >
          <DialogHeader>
            <DialogTitle>Remplacer l’exemplaire signé</DialogTitle>
            <DialogDescription>
              Pour un fichier déposé par erreur. L’ancien reste au dossier de preuve, marqué « remplacé » avec votre motif,
              sauf s’il concerne un autre client ; le client ne voit plus que le nouveau. La date de signature, le canal et la
              décision ne changent pas.
            </DialogDescription>
          </DialogHeader>

          <div className="flex flex-col gap-2">
            <Label htmlFor={ids.file}>Bon fichier (PDF)</Label>
            <Input
              id={ids.file}
              type="file"
              accept="application/pdf,.pdf"
              aria-invalid={errors.file !== undefined}
              aria-describedby={errors.file !== undefined ? `${ids.file}-error` : undefined}
              onChange={(event) => setFile(event.target.files?.[0] ?? null)}
            />
            <FieldError id={`${ids.file}-error`} text={errors.file} />
          </div>
          <div className="flex flex-col gap-2">
            <Label htmlFor={ids.reason}>Motif</Label>
            <Input
              id={ids.reason}
              value={reason}
              maxLength={500}
              placeholder="Fichier d’un autre dossier déposé par erreur"
              aria-invalid={errors.reason !== undefined}
              aria-describedby={errors.reason !== undefined ? `${ids.reason}-error` : undefined}
              onChange={(event) => setReason(event.target.value)}
            />
            <FieldError id={`${ids.reason}-error`} text={errors.reason} />
          </div>
          <div className="flex items-start gap-2 rounded-[12px] border p-3">
            <input
              id={ids.otherClient}
              type="checkbox"
              checked={otherClient}
              onChange={(event) => {
                const checked = event.target.checked
                setOtherClient(checked)
                // La note de l'ancien depot peut parler de l'autre client :
                // elle ne passe pas d'office sur le nouveau.
                if (checked && note === copy.note) setNote('')
                if (!checked && note === '') setNote(copy.note)
              }}
              className="accent-brand mt-0.5 size-4 shrink-0"
            />
            <Label htmlFor={ids.otherClient} className="flex-col items-start gap-0.5 leading-snug">
              <span>Ce fichier concerne un autre client</span>
              <span className="text-muted-foreground text-[12px] font-normal">
                L’ancien fichier sera effacé, avec son nom et sa note. Sa trace reste : dates, empreinte et motif. Ne
                nommez pas l’autre client dans le motif.
              </span>
            </Label>
          </div>
          <div className="flex flex-col gap-2">
            <Label htmlFor={ids.note}>
              Note <span className="text-muted-foreground font-normal">(facultative)</span>
            </Label>
            <Textarea id={ids.note} value={note} maxLength={2000} rows={2} onChange={(event) => setNote(event.target.value)} />
            <FieldError id={`${ids.note}-error`} text={errors.note} />
          </div>

          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => setOpen(false)} disabled={replace.isPending}>
              Annuler
            </Button>
            <Button type="submit" variant={otherClient ? 'destructive' : 'default'} disabled={replace.isPending}>
              {replace.isPending ? 'Remplacement…' : otherClient ? 'Remplacer et effacer l’ancien' : 'Remplacer'}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

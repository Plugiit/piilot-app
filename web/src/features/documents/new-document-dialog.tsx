import { PlusSignIcon } from '@hugeicons/core-free-icons'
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
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'
import { useCreateDocument } from '@/features/documents/api'
import { COMMERCIAL_KINDS, DEFAULT_EXPECTS, DOCUMENT_KIND, DOCUMENT_KIND_ORDER } from '@/features/documents/format'
import { useCreateSignedDocument } from '@/features/signed-copies/api'
import { SIGNED_CHANNEL, SIGNED_CHANNEL_ORDER, todayISO } from '@/features/signed-copies/format'
import { HttpError } from '@/lib/api'
import type { DocumentExpects, DocumentKind, SignedCopyChannel } from '@/types/api'

/**
 * Depot d'un document de projet : un PDF redige ailleurs.
 *
 * Il nait en brouillon, invisible du client : on le relit, puis on le publie
 * depuis son panneau. L'empreinte du fichier est prise par le serveur au
 * depot, jamais ici.
 *
 * `commercial` : l'appelant voit les montants (budgets.read). Sans cela, le
 * devis, le contrat et la cession ne sont pas proposes (D1).
 *
 * `canManage` : l'admin (documents.manage) peut deposer un document deja
 * signe par le client hors de Piilot, avec son exemplaire signe : il est
 * publie deja accepte, sans e-mail au client.
 */
export function NewDocumentDialog({
  projectId,
  commercial,
  canManage = false,
}: {
  projectId: string
  commercial: boolean
  canManage?: boolean
}) {
  const [open, setOpen] = useState(false)
  const kinds = DOCUMENT_KIND_ORDER.filter((kind) => commercial || !COMMERCIAL_KINDS.has(kind))
  const firstKind = kinds[0] ?? 'autre'

  const [kind, setKind] = useState<DocumentKind>(firstKind)
  const [expects, setExpects] = useState<DocumentExpects>(DEFAULT_EXPECTS[firstKind])
  const [title, setTitle] = useState('')
  const [file, setFile] = useState<File | null>(null)
  const [errors, setErrors] = useState<Record<string, string>>({})
  // Deja signe hors de Piilot : l'exemplaire part avec l'original.
  const [signed, setSigned] = useState(false)
  const [signedFile, setSignedFile] = useState<File | null>(null)
  const [signedOn, setSignedOn] = useState(todayISO())
  const [channel, setChannel] = useState<SignedCopyChannel>('email')
  const [note, setNote] = useState('')
  const create = useCreateDocument(projectId)
  const createSigned = useCreateSignedDocument(projectId)
  const pending = create.isPending || createSigned.isPending
  const ids = {
    kind: useId(),
    expects: useId(),
    title: useId(),
    file: useId(),
    signed: useId(),
    signedFile: useId(),
    signedOn: useId(),
    channel: useId(),
    note: useId(),
  }
  const signable = canManage && expects === 'acceptation'
  const withSignature = signable && signed

  function reset() {
    setKind(firstKind)
    setExpects(DEFAULT_EXPECTS[firstKind])
    setTitle('')
    setFile(null)
    setErrors({})
    setSigned(false)
    setSignedFile(null)
    setSignedOn(todayISO())
    setChannel('email')
    setNote('')
  }

  function failed(error: unknown) {
    if (error instanceof HttpError) {
      const details = Object.fromEntries(
        Object.entries(error.details).filter((entry): entry is [string, string] => typeof entry[1] === 'string'),
      )
      setErrors(details)
      toast.error(error.message)
      return
    }
    toast.error('Dépôt impossible')
  }

  function submit() {
    const next: Record<string, string> = {}
    if (title.trim() === '') next.title = 'Le titre est requis'
    if (file === null) next.file = 'Choisissez un fichier PDF'
    if (withSignature) {
      if (signedFile === null) next.signed_file = 'Choisissez l’exemplaire signé'
      if (signedOn === '') next.signed_on = 'Indiquez la date de signature'
      else if (signedOn > todayISO()) next.signed_on = 'La date de signature ne peut pas être dans le futur'
    }
    setErrors(next)
    if (file === null || Object.keys(next).length > 0) return

    if (withSignature && signedFile !== null) {
      createSigned.mutate(
        { kind, title: title.trim(), original: file, signed: { file: signedFile, signedOn, channel, note: note.trim() } },
        {
          onSuccess: (doc) => {
            toast.success(`« ${doc.title} » publié et accepté, avec son exemplaire signé`)
            setOpen(false)
            reset()
          },
          onError: failed,
        },
      )
      return
    }

    create.mutate(
      { kind, title: title.trim(), expects, file },
      {
        onSuccess: (doc) => {
          toast.success(`« ${doc.title} » déposé en brouillon`)
          setOpen(false)
          reset()
        },
        onError: failed,
      },
    )
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        setOpen(next)
        if (next) reset()
      }}
    >
      <DialogTrigger asChild>
        <Button size="lg" className="gap-1.5">
          <HugeiconsIcon icon={PlusSignIcon} size={16} strokeWidth={2} />
          Déposer un document
        </Button>
      </DialogTrigger>

      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-[520px]">
        <form
          onSubmit={(event) => {
            event.preventDefault()
            submit()
          }}
          className="flex flex-col gap-4"
          noValidate
        >
          <DialogHeader>
            <DialogTitle>Déposer un document</DialogTitle>
            <DialogDescription>
              {withSignature
                ? 'Le client l’a déjà signé hors de Piilot : l’original est publié déjà accepté, avec son exemplaire signé, sans e-mail au client.'
                : 'Un PDF rédigé ailleurs. Il reste en brouillon, invisible du client, jusqu’à sa publication.'}
            </DialogDescription>
          </DialogHeader>

          <div className="grid gap-4 sm:grid-cols-2">
            <div className="flex flex-col gap-2">
              <Label htmlFor={ids.kind}>Type</Label>
              <Select
                value={kind}
                onValueChange={(value) => {
                  const next = value as DocumentKind
                  setKind(next)
                  setExpects(DEFAULT_EXPECTS[next])
                }}
              >
                <SelectTrigger id={ids.kind} className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {kinds.map((k) => (
                    <SelectItem key={k} value={k}>
                      {DOCUMENT_KIND[k]}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>

            <div className="flex flex-col gap-2">
              <Label htmlFor={ids.expects}>Le client doit</Label>
              <Select value={expects} onValueChange={(value) => setExpects(value as DocumentExpects)}>
                <SelectTrigger id={ids.expects} className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {(['acceptation', 'lecture'] as const).map((e) => (
                    <SelectItem key={e} value={e}>
                      {e === 'acceptation' ? 'L’accepter' : 'Le lire'}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <p className="text-muted-foreground text-[12px]">
                {expects === 'acceptation'
                  ? 'Une fois publié, le client l’accepte depuis son espace.'
                  : 'Une fois publié, le client en accuse la lecture.'}
              </p>
            </div>
          </div>

          <div className="flex flex-col gap-2">
            <Label htmlFor={ids.title}>Titre</Label>
            <Input
              id={ids.title}
              value={title}
              maxLength={200}
              placeholder="Devis 2026-014"
              aria-invalid={errors.title !== undefined}
              aria-describedby={errors.title !== undefined ? `${ids.title}-error` : undefined}
              onChange={(event) => setTitle(event.target.value)}
            />
            {errors.title !== undefined && (
              <p id={`${ids.title}-error`} className="text-destructive text-[12px]">
                {errors.title}
              </p>
            )}
          </div>

          <div className="flex flex-col gap-2">
            <Label htmlFor={ids.file}>Fichier PDF</Label>
            <Input
              id={ids.file}
              type="file"
              accept="application/pdf,.pdf"
              aria-invalid={errors.file !== undefined}
              aria-describedby={errors.file !== undefined ? `${ids.file}-error` : undefined}
              onChange={(event) => setFile(event.target.files?.[0] ?? null)}
            />
            {errors.file !== undefined && (
              <p id={`${ids.file}-error`} className="text-destructive text-[12px]">
                {errors.file}
              </p>
            )}
          </div>

          {signable && (
            <div className="flex flex-col gap-3 rounded-[12px] border p-3">
              <div className="flex items-start gap-2">
                <input
                  id={ids.signed}
                  type="checkbox"
                  checked={signed}
                  onChange={(event) => setSigned(event.target.checked)}
                  className="accent-brand mt-0.5 size-4 shrink-0"
                />
                <Label htmlFor={ids.signed} className="flex-col items-start gap-0.5 leading-snug">
                  <span>Le client l’a déjà signé</span>
                  <span className="text-muted-foreground text-[12px] font-normal">
                    Renvoyé signé par e-mail, par courrier ou par un outil de signature. Le dépôt vaut son acceptation.
                  </span>
                </Label>
              </div>

              {signed && (
                <>
                  <div className="flex flex-col gap-2">
                    <Label htmlFor={ids.signedFile}>Exemplaire signé (PDF)</Label>
                    <Input
                      id={ids.signedFile}
                      type="file"
                      accept="application/pdf,.pdf"
                      aria-invalid={errors.signed_file !== undefined}
                      aria-describedby={errors.signed_file !== undefined ? `${ids.signedFile}-error` : undefined}
                      onChange={(event) => setSignedFile(event.target.files?.[0] ?? null)}
                    />
                    {errors.signed_file !== undefined && (
                      <p id={`${ids.signedFile}-error`} className="text-destructive text-[12px]">
                        {errors.signed_file}
                      </p>
                    )}
                  </div>
                  <div className="grid gap-4 sm:grid-cols-2">
                    <div className="flex flex-col gap-2">
                      <Label htmlFor={ids.signedOn}>Signé le</Label>
                      <Input
                        id={ids.signedOn}
                        type="date"
                        value={signedOn}
                        max={todayISO()}
                        aria-invalid={errors.signed_on !== undefined}
                        aria-describedby={errors.signed_on !== undefined ? `${ids.signedOn}-error` : undefined}
                        onChange={(event) => setSignedOn(event.target.value)}
                      />
                      {errors.signed_on !== undefined && (
                        <p id={`${ids.signedOn}-error`} className="text-destructive text-[12px]">
                          {errors.signed_on}
                        </p>
                      )}
                    </div>
                    <div className="flex flex-col gap-2">
                      <Label htmlFor={ids.channel}>Reçu par</Label>
                      <Select value={channel} onValueChange={(value) => setChannel(value as SignedCopyChannel)}>
                        <SelectTrigger id={ids.channel} className="w-full">
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          {SIGNED_CHANNEL_ORDER.map((c) => (
                            <SelectItem key={c} value={c}>
                              {SIGNED_CHANNEL[c]}
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                    </div>
                  </div>
                  <div className="flex flex-col gap-2">
                    <Label htmlFor={ids.note}>
                      Note <span className="text-muted-foreground font-normal">(facultative)</span>
                    </Label>
                    <Textarea id={ids.note} value={note} maxLength={2000} rows={2} onChange={(event) => setNote(event.target.value)} />
                  </div>
                </>
              )}
            </div>
          )}

          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => setOpen(false)} disabled={pending}>
              Annuler
            </Button>
            <Button type="submit" disabled={pending}>
              {pending ? 'Dépôt…' : withSignature ? 'Publier comme accepté' : 'Déposer en brouillon'}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

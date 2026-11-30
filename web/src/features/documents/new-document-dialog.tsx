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
import { useCreateDocument } from '@/features/documents/api'
import { COMMERCIAL_KINDS, DEFAULT_EXPECTS, DOCUMENT_KIND, DOCUMENT_KIND_ORDER } from '@/features/documents/format'
import { HttpError } from '@/lib/api'
import type { DocumentExpects, DocumentKind } from '@/types/api'

/**
 * Depot d'un document de projet : un PDF redige ailleurs.
 *
 * Il nait en brouillon, invisible du client : on le relit, puis on le publie
 * depuis son panneau. L'empreinte du fichier est prise par le serveur au
 * depot, jamais ici.
 *
 * `commercial` : l'appelant voit les montants (budgets.read). Sans cela, le
 * devis, le contrat et la cession ne sont pas proposes (D1).
 */
export function NewDocumentDialog({ projectId, commercial }: { projectId: string; commercial: boolean }) {
  const [open, setOpen] = useState(false)
  const kinds = DOCUMENT_KIND_ORDER.filter((kind) => commercial || !COMMERCIAL_KINDS.has(kind))
  const firstKind = kinds[0] ?? 'autre'

  const [kind, setKind] = useState<DocumentKind>(firstKind)
  const [expects, setExpects] = useState<DocumentExpects>(DEFAULT_EXPECTS[firstKind])
  const [title, setTitle] = useState('')
  const [file, setFile] = useState<File | null>(null)
  const [errors, setErrors] = useState<Record<string, string>>({})
  const create = useCreateDocument(projectId)
  const ids = { kind: useId(), expects: useId(), title: useId(), file: useId() }

  function reset() {
    setKind(firstKind)
    setExpects(DEFAULT_EXPECTS[firstKind])
    setTitle('')
    setFile(null)
    setErrors({})
  }

  function submit() {
    const next: Record<string, string> = {}
    if (title.trim() === '') next.title = 'Le titre est requis'
    if (file === null) next.file = 'Choisissez un fichier PDF'
    setErrors(next)
    if (file === null || Object.keys(next).length > 0) return

    create.mutate(
      { kind, title: title.trim(), expects, file },
      {
        onSuccess: (doc) => {
          toast.success(`« ${doc.title} » déposé en brouillon`)
          setOpen(false)
          reset()
        },
        onError: (error) => {
          if (error instanceof HttpError) {
            const details = Object.fromEntries(
              Object.entries(error.details).filter((entry): entry is [string, string] => typeof entry[1] === 'string'),
            )
            setErrors(details)
            toast.error(error.message)
            return
          }
          toast.error('Dépôt impossible')
        },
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

      <DialogContent className="sm:max-w-[520px]">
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
              Un PDF rédigé ailleurs. Il reste en brouillon, invisible du client, jusqu’à sa publication.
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

          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => setOpen(false)} disabled={create.isPending}>
              Annuler
            </Button>
            <Button type="submit" disabled={create.isPending}>
              {create.isPending ? 'Dépôt…' : 'Déposer en brouillon'}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

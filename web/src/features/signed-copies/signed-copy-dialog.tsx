import { FileUploadIcon } from '@hugeicons/core-free-icons'
import { HugeiconsIcon } from '@hugeicons/react'
import { type ReactNode, useId, useState } from 'react'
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
import type { SignedCopyValues } from '@/features/signed-copies/api'
import { SIGNED_CHANNEL, SIGNED_CHANNEL_ORDER, todayISO } from '@/features/signed-copies/format'
import { HttpError } from '@/lib/api'
import type { SignedCopyChannel } from '@/types/api'

/** Les champs que ce dialogue tient lui-meme ; les autres erreurs vont a la piece. */
const OWN_FIELDS = new Set(['file', 'signed_on', 'channel', 'note'])

/**
 * Depot d'un exemplaire signe hors plateforme : le PDF signe, la date de
 * signature, le canal de reception et une note. Ce que la piece ajoute
 * (l'issue d'un PV) passe par `children`, tenu par l'ecran appelant.
 *
 * Le depot vaut decision du client et ne se reprend pas : le dialogue le dit
 * avant le bouton. Aucun e-mail ne part au client.
 */
export function SignedCopyDialog({
  trigger,
  title,
  description,
  submitLabel,
  success,
  minDate,
  variant = 'outline',
  disabled = false,
  children,
  onOpen,
  validateExtra,
  onSubmit,
}: {
  trigger: string
  title: string
  description: ReactNode
  submitLabel: string
  success: string
  /** AAAA-MM-JJ : une piece deja publiee n'a pas pu etre signee avant. */
  minDate?: string
  variant?: 'default' | 'outline'
  /** Le bouton qui ouvre le dialogue est inactif (brouillon non enregistre). */
  disabled?: boolean
  children?: ReactNode
  /** Remet a zero la partie de la piece a l'ouverture. */
  onOpen?: () => void
  /** Verifie la partie de la piece ; un message bloque l'envoi. */
  validateExtra?: () => string | null
  /** La mutation ; ses erreurs reviennent au dialogue. */
  onSubmit: (values: SignedCopyValues) => Promise<unknown>
}) {
  const [open, setOpen] = useState(false)
  const [file, setFile] = useState<File | null>(null)
  const [signedOn, setSignedOn] = useState(todayISO())
  const [channel, setChannel] = useState<SignedCopyChannel>('email')
  const [note, setNote] = useState('')
  const [errors, setErrors] = useState<Record<string, string>>({})
  const [other, setOther] = useState<string[]>([])
  const [pending, setPending] = useState(false)
  const ids = { file: useId(), date: useId(), channel: useId(), note: useId() }
  const max = todayISO()

  function reset() {
    setFile(null)
    setSignedOn(max)
    setChannel('email')
    setNote('')
    setErrors({})
    setOther([])
    onOpen?.()
  }

  async function submit() {
    const next: Record<string, string> = {}
    if (file === null) next.file = 'Choisissez le PDF signé'
    if (signedOn === '') next.signed_on = 'Indiquez la date de signature'
    else if (signedOn > max) next.signed_on = 'La date de signature ne peut pas être dans le futur'
    else if (minDate !== undefined && signedOn < minDate) next.signed_on = 'La date précède la publication de la pièce'
    const extra = validateExtra?.() ?? null
    setErrors(next)
    setOther(extra === null ? [] : [extra])
    if (file === null || Object.keys(next).length > 0 || extra !== null) return

    setPending(true)
    try {
      await onSubmit({ file, signedOn, channel, note: note.trim() })
      toast.success(success)
      setOpen(false)
    } catch (error) {
      if (error instanceof HttpError) {
        const own: Record<string, string> = {}
        const rest: string[] = []
        for (const [key, value] of Object.entries(error.details)) {
          if (typeof value !== 'string') continue
          if (OWN_FIELDS.has(key)) own[key] = value
          else rest.push(value)
        }
        setErrors(own)
        setOther(rest)
        toast.error(error.message)
      } else {
        toast.error('Dépôt impossible')
      }
    } finally {
      setPending(false)
    }
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (pending) return
        setOpen(next)
        if (next) reset()
      }}
    >
      <DialogTrigger asChild>
        <Button size="sm" variant={variant} className="gap-1.5" disabled={disabled}>
          <HugeiconsIcon icon={FileUploadIcon} size={16} strokeWidth={1.8} />
          {trigger}
        </Button>
      </DialogTrigger>

      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-[540px]">
        <form
          onSubmit={(event) => {
            event.preventDefault()
            // Le dialogue peut s'ouvrir dans un autre formulaire (le brouillon
            // d'un PV) : l'envoi remonterait jusqu'a lui a travers le portail.
            event.stopPropagation()
            void submit()
          }}
          className="flex flex-col gap-4"
          noValidate
        >
          <DialogHeader>
            <DialogTitle>{title}</DialogTitle>
            <DialogDescription asChild>
              <div className="flex flex-col gap-1.5">{description}</div>
            </DialogDescription>
          </DialogHeader>

          <div className="flex flex-col gap-2">
            <Label htmlFor={ids.file}>Exemplaire signé (PDF)</Label>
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

          <div className="grid gap-4 sm:grid-cols-2">
            <div className="flex flex-col gap-2">
              <Label htmlFor={ids.date}>Signé le</Label>
              <Input
                id={ids.date}
                type="date"
                value={signedOn}
                min={minDate}
                max={max}
                aria-invalid={errors.signed_on !== undefined}
                aria-describedby={errors.signed_on !== undefined ? `${ids.date}-error` : undefined}
                onChange={(event) => setSignedOn(event.target.value)}
              />
              <FieldError id={`${ids.date}-error`} text={errors.signed_on} />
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
              <FieldError id={`${ids.channel}-error`} text={errors.channel} />
            </div>
          </div>

          {children}

          <div className="flex flex-col gap-2">
            <Label htmlFor={ids.note}>
              Note <span className="text-muted-foreground font-normal">(facultative)</span>
            </Label>
            <Textarea
              id={ids.note}
              value={note}
              maxLength={2000}
              rows={2}
              placeholder="Retourné signé par la direction, avec le bon de commande"
              aria-invalid={errors.note !== undefined}
              onChange={(event) => setNote(event.target.value)}
            />
            <FieldError id={`${ids.note}-error`} text={errors.note} />
          </div>

          {other.length > 0 && (
            <ul role="alert" className="text-destructive flex flex-col gap-1 text-[13px]">
              {other.map((message) => (
                <li key={message}>{message}</li>
              ))}
            </ul>
          )}

          <p className="text-muted-foreground text-[12px]">
            Le dépôt vaut la décision du client et ne se reprend pas ; un fichier erroné se remplace, avec un motif. Aucun
            e-mail ne part au client.
          </p>

          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => setOpen(false)} disabled={pending}>
              Annuler
            </Button>
            <Button type="submit" disabled={pending}>
              {pending ? 'Dépôt…' : submitLabel}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

export function FieldError({ id, text }: { id: string; text: string | undefined }) {
  if (text === undefined) return null
  return (
    <p id={id} className="text-destructive text-[12px]">
      {text}
    </p>
  )
}

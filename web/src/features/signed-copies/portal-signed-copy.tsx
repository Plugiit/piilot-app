import { Download04Icon, SignatureIcon } from '@hugeicons/core-free-icons'
import { HugeiconsIcon } from '@hugeicons/react'

import { buttonVariants } from '@/components/ui/button'
import { shortHash } from '@/features/documents/format'
import { fileSize } from '@/features/portal/format'
import { portalSignedCopyFileUrl } from '@/features/signed-copies/api'
import { signedMention } from '@/features/signed-copies/format'
import type { PortalSignedCopy } from '@/types/api'

/**
 * L'exemplaire signe, vu par le client, a cote de l'original : le fichier
 * qu'il a renvoye signe, quand il l'a signe et comment l'agence l'a recu.
 */
export function PortalSignedCopyCard({ copy }: { copy: PortalSignedCopy }) {
  return (
    <section
      aria-label="Exemplaire signé"
      className="bg-card flex flex-wrap items-center justify-between gap-3 rounded-[14px] border p-4"
    >
      <div className="flex min-w-0 flex-col gap-1">
        <p className="flex items-center gap-1.5 text-[15px] font-medium">
          <HugeiconsIcon icon={SignatureIcon} size={18} strokeWidth={1.6} className="text-brand shrink-0" />
          Exemplaire signé
        </p>
        <p className="text-[14px]">{signedMention(copy.signed_on, copy.channel)}.</p>
        <p className="text-muted-foreground text-[13px] [overflow-wrap:anywhere]">
          {copy.filename} · {fileSize(copy.size_bytes)}
        </p>
        <p className="text-muted-foreground font-mono text-[12px]" title={copy.sha256}>
          Empreinte SHA-256 {shortHash(copy.sha256)}…
        </p>
      </div>
      <a href={portalSignedCopyFileUrl(copy.id)} className={buttonVariants({ variant: 'outline', size: 'lg' })}>
        <HugeiconsIcon icon={Download04Icon} size={18} strokeWidth={1.8} />
        Télécharger l’exemplaire signé
      </a>
    </section>
  )
}

import { ArrowLeft01Icon } from '@hugeicons/core-free-icons'
import { HugeiconsIcon } from '@hugeicons/react'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { createFileRoute, Link } from '@tanstack/react-router'
import { z } from 'zod'

import { Button } from '@/components/ui/button'
import { portalSiteHealthQuery } from '@/features/portal/api'
import { certificateText, formatDuration, formatUptime, healthLabel, SITE_HEALTH } from '@/features/uptime/format'
import { MonitorStatus, UptimeStrip } from '@/features/uptime/ui'
import { HttpError } from '@/lib/api'
import type { PortalHealthSite, PortalSiteHealth, SiteHealth } from '@/types/api'

/**
 * La sante du site d'un projet, pour le client : la pastille qui dit en un mot
 * si tout va bien, puis chaque site de production — etat, disponibilite sur
 * trente jours, certificat — et les incidents du mois.
 *
 * Tout vient des tables du module de disponibilite, que la releve d'Uptime
 * Kuma tient a jour : la page ne parle jamais a Kuma.
 */
export const Route = createFileRoute('/client/projets_/$id/sante')({
  validateSearch: z.object({ page: z.number().int().min(1).optional().catch(undefined) }),
  loaderDeps: ({ search }) => ({ page: search.page ?? 1 }),
  // Un 404 (projet d'un autre client, site non suivi) se dit dans la page,
  // pas dans un ecran d'erreur : le chargement ne le leve pas.
  loader: ({ context, params, deps }) =>
    context.queryClient.ensureQueryData(portalSiteHealthQuery(params.id, deps.page)).catch(() => undefined),
  component: SiteHealthPage,
})

const MONTH = new Intl.DateTimeFormat('fr-FR', { month: 'long', year: 'numeric' })
const DAY = new Intl.DateTimeFormat('fr-FR', { day: 'numeric', month: 'short' })
const TIME = new Intl.DateTimeFormat('fr-FR', { hour: '2-digit', minute: '2-digit' })

/**
 * La phrase sous la pastille. Elle ne dit que ce que la pastille garantit : un
 * site sans TLS n'a pas de certificat a dire valide, un site en maintenance
 * ne « repond » pas forcement — son etat le dit plus bas.
 */
function healthSentence(health: SiteHealth): string {
  switch (health) {
    case 'ok':
      return 'Aucun incident ce mois-ci, rien à signaler.'
    case 'down':
      return 'Le site ne répond plus. L’agence en est prévenue automatiquement.'
    case 'incidents':
      return 'Le site a connu des interruptions ce mois-ci : le détail est plus bas.'
    case 'certificate':
      return 'Le certificat de sécurité expire bientôt ou n’est plus valide : il doit être renouvelé.'
  }
}

/** N'ouvre que les adresses web : l'adresse vient de Kuma, pas d'un lien sur. */
function webUrl(url: string): string | null {
  return /^https?:\/\//i.test(url) ? url : null
}

function SiteHealthPage() {
  const { id } = Route.useParams()
  const { page = 1 } = Route.useSearch()
  const navigate = Route.useNavigate()
  // La page d'incidents precedente reste affichee pendant que la suivante arrive.
  const { data, error } = useQuery({ ...portalSiteHealthQuery(id, page), placeholderData: keepPreviousData })

  return (
    <div className="flex flex-col gap-5">
      <div className="flex flex-col gap-3">
        <Link to="/client/projets/$id" params={{ id }} className="flex items-center gap-1 text-[14px] text-[#73757c] hover:text-[#1b1b1b]">
          <HugeiconsIcon icon={ArrowLeft01Icon} size={16} strokeWidth={1.8} />
          {data?.project_name ?? 'Le projet'}
        </Link>
        <h1 className="font-heading text-[24px] leading-tight font-medium text-[#1b1b1b]">Santé du site</h1>
      </div>

      {error !== null && data === undefined && (
        <p className="rounded-[14px] border border-[#e8e8e9] bg-white p-4 text-[14px] text-[#4b4b4f]">
          {error instanceof HttpError && error.status === 404
            ? 'La santé du site de ce projet n’est pas suivie.'
            : 'La santé du site n’a pas pu être chargée. Réessayez dans un instant.'}
        </p>
      )}

      {data !== undefined && (
        <>
          <Summary data={data} />
          {data.sites.map((site) => (
            <SiteCard key={site.id} site={site} />
          ))}
          <Incidents data={data} many={data.sites.length > 1} onPage={(p) => void navigate({ search: { page: p } })} />
        </>
      )}
    </div>
  )
}

/** La pastille de la page : le site le plus mal en point donne le ton. */
function Summary({ data }: { data: PortalSiteHealth }) {
  const tone = SITE_HEALTH[data.health]
  return (
    <section
      aria-labelledby="sante-pastille"
      className="flex items-start gap-3 rounded-[14px] border p-4"
      style={{ backgroundColor: tone.pill.bg, borderColor: tone.pill.border }}
    >
      <span aria-hidden className="mt-[7px] size-2.5 shrink-0 rounded-full" style={{ backgroundColor: tone.color }} />
      <div className="flex min-w-0 flex-col gap-0.5">
        {/* Le titre reste sombre : l'ambre et le rouge des etats, sur leur
            fond pale, n'atteignent pas le contraste AA. La couleur est dans
            la pastille et le fond. */}
        <h2 id="sante-pastille" className="text-[16px] font-medium text-[#1b1b1b]">
          {healthLabel(data.health, data.incidents.total)}
        </h2>
        <p className="text-[14px] text-[#4b4b4f]">{healthSentence(data.health)}</p>
      </div>
    </section>
  )
}

function SiteCard({ site }: { site: PortalHealthSite }) {
  const href = webUrl(site.url)
  const cert = site.certificate
  const certWarn = cert !== null && cert.state !== 'valid'
  return (
    <section aria-label={site.name} className="flex flex-col gap-4 rounded-[14px] border border-[#e8e8e9] bg-white p-4">
      <header className="flex flex-wrap items-center justify-between gap-x-3 gap-y-2">
        <div className="flex min-w-0 flex-col">
          <h2 className="truncate text-[15px] font-medium text-[#1b1b1b]">{site.name}</h2>
          {href !== null && (
            <a
              href={href}
              target="_blank"
              rel="noopener noreferrer"
              className="truncate text-[13px] text-[#73757c] underline-offset-2 hover:text-[#1b1b1b] hover:underline"
            >
              {href.replace(/^https?:\/\//i, '').replace(/\/$/, '')}
            </a>
          )}
        </div>
        <MonitorStatus status={site.status} />
      </header>

      <dl className="grid grid-cols-1 gap-2 sm:grid-cols-3">
        <Figure label="Disponibilité sur 30 jours" value={formatUptime(site.uptime_30d)} />
        <Figure label="Certificat de sécurité" value={certificateText(cert)} warn={certWarn} />
        <Figure label="Incidents ce mois-ci" value={site.month_incidents === 0 ? 'Aucun' : String(site.month_incidents)} />
      </dl>

      <div className="flex flex-col gap-1.5">
        <UptimeStrip days={site.days} />
        <div aria-hidden className="flex justify-between text-[12px] text-[#8d8d8d]">
          <span>Il y a 30 jours</span>
          <span>Aujourd’hui</span>
        </div>
      </div>
    </section>
  )
}

/** Un chiffre du site. Un certificat a renouveler se signale par sa pastille. */
function Figure({ label, value, warn = false }: { label: string; value: string; warn?: boolean }) {
  return (
    <div className="flex flex-col gap-1 rounded-[10px] bg-[#f6f6f7] px-3 py-2.5">
      <dt className="text-[12px] text-[#73757c]">{label}</dt>
      <dd className="flex items-center gap-1.5 text-[15px] font-medium text-[#1b1b1b] tabular-nums">
        {warn && <span aria-hidden className="size-2 shrink-0 rounded-full" style={{ backgroundColor: SITE_HEALTH.certificate.color }} />}
        {value}
      </dd>
    </div>
  )
}

/** Les incidents du mois, les plus recents d'abord, vingt par page. */
function Incidents({ data, many, onPage }: { data: PortalSiteHealth; many: boolean; onPage: (page: number) => void }) {
  const { items, total, page, page_size } = data.incidents
  const pages = Math.max(1, Math.ceil(total / page_size))
  return (
    <section aria-labelledby="sante-incidents" className="flex flex-col gap-3 rounded-[14px] border border-[#e8e8e9] bg-white p-4">
      <header className="flex flex-wrap items-baseline justify-between gap-2">
        <h2 id="sante-incidents" className="text-[15px] font-medium text-[#1b1b1b]">
          Incidents du mois
        </h2>
        <span className="text-[13px] text-[#73757c] first-letter:uppercase">{MONTH.format(new Date(`${data.month}T00:00:00`))}</span>
      </header>

      {total === 0 ? (
        <p className="text-[14px] text-[#006f1f]">Aucun incident ce mois-ci.</p>
      ) : items.length === 0 ? (
        // Un lien garde d'un mois a l'autre peut viser une page qui n'existe plus.
        <p className="text-[14px] text-[#73757c]">Cette page est vide : les incidents du mois tiennent sur {pages === 1 ? 'une page' : `${pages} pages`}.</p>
      ) : (
        <ul className="flex flex-col">
          {items.map((i) => {
            const open = i.ended_at === null
            const started = new Date(i.started_at)
            return (
              <li key={i.id} className="flex flex-wrap items-baseline gap-x-3 gap-y-0.5 border-b border-[#f3f4f4] py-2.5 last:border-b-0">
                {/* Sur telephone, la date prend sa ligne : la raison garde la largeur. */}
                <span className="w-full shrink-0 text-[13px] text-[#73757c] sm:w-[130px]">
                  {DAY.format(started)}, {TIME.format(started)}
                </span>
                <span className="min-w-0 flex-1 text-[14px] text-[#1b1b1b]">
                  {many ? `Interruption de ${i.site}` : 'Interruption'}
                  {/* Le libelle vient du serveur : la raison brute de Kuma reste a l'agence. */}
                  <span className="text-[#73757c]"> · {i.reason}</span>
                </span>
                {/* « En cours » en texte sombre : le rouge des etats, en 13 px,
                    n'atteint pas le contraste AA ; la pastille porte la couleur. */}
                <span className="flex items-center gap-1.5 text-[13px] text-[#4b4b4f] tabular-nums">
                  {open && <span aria-hidden className="size-2 rounded-full" style={{ backgroundColor: SITE_HEALTH.down.color }} />}
                  {open ? 'En cours' : i.duration_seconds === null ? '' : formatDuration(i.duration_seconds)}
                </span>
              </li>
            )
          })}
        </ul>
      )}

      {(pages > 1 || page > 1) && (
        <div className="flex items-center justify-end gap-2 text-[13px] text-[#73757c]">
          Page {page} sur {pages}
          <Button variant="outline" size="sm" disabled={page <= 1} onClick={() => onPage(page - 1)}>
            Précédent
          </Button>
          <Button variant="outline" size="sm" disabled={page >= pages} onClick={() => onPage(page + 1)}>
            Suivant
          </Button>
        </div>
      )}
    </section>
  )
}

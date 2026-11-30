import { useQuery } from '@tanstack/react-query'
import { createFileRoute, redirect } from '@tanstack/react-router'
import { useState } from 'react'
import { toast } from 'sonner'

import { PageFrame } from '@/components/layout/page-frame'
import { CHAMP, Card, Field, SaveBar } from '@/components/settings-ui'
import { Input } from '@/components/ui/input'
import { documentSettingsQuery, useUpdateDocumentSettings } from '@/features/acceptance/api'
import { termsSentence } from '@/features/acceptance/format'
import { HttpError } from '@/lib/api'
import { can } from '@/lib/auth'
import type { DocumentSettings } from '@/types/api'

/**
 * Reglages de la recette : quand relancer le client sur un PV sans reponse,
 * quand le reputer accepte, combien de temps dure la garantie.
 *
 * Chaque nouveau PV les reprend, et ils restent modifiables sur son
 * brouillon. Les changer ne touche pas aux PV deja crees : un client n'a pas
 * a voir changer les conditions de ce qu'on lui a deja soumis.
 */
export const Route = createFileRoute('/_app/parametres/documents/')({
  beforeLoad: ({ context }) => {
    if (!can(context.user, 'documents.manage')) throw redirect({ to: '/parametres/services', search: { page: 1 }, replace: true })
  },
  loader: ({ context }) => context.queryClient.ensureQueryData(documentSettingsQuery),
  component: DocumentSettingsPage,
})

function DocumentSettingsPage() {
  const { data } = useQuery(documentSettingsQuery)

  return (
    <PageFrame title="Recette des projets">
      <div className="flex flex-col gap-3 p-4">
        {data === undefined ? (
          <div className="h-[240px] animate-pulse rounded-[12px] bg-[#f3f4f4]" />
        ) : (
          <SettingsForm key={data.updated_at} settings={data} />
        )}
      </div>
    </PageFrame>
  )
}

interface Values {
  reminders: string
  tacit: string
  warranty: string
}

function valuesOf(s: DocumentSettings): Values {
  return { reminders: s.reminder_days.join(', '), tacit: String(s.tacit_after_days), warranty: String(s.warranty_months) }
}

function SettingsForm({ settings }: { settings: DocumentSettings }) {
  const update = useUpdateDocumentSettings()
  const initial = valuesOf(settings)
  const [values, setValues] = useState(initial)
  const [errors, setErrors] = useState<Record<string, string>>({})
  const dirty = JSON.stringify(values) !== JSON.stringify(initial)

  function set<K extends keyof Values>(key: K, value: string) {
    setValues((v) => ({ ...v, [key]: value }))
    setErrors({})
  }

  return (
    <form
      noValidate
      className="flex flex-col gap-3"
      onSubmit={(event) => {
        event.preventDefault()
        update.mutate(
          {
            reminder_days: values.reminders
              .split(/[,;\s]+/)
              .filter((part) => part !== '')
              .map((part) => Number.parseInt(part, 10)),
            tacit_after_days: Number.parseInt(values.tacit, 10),
            warranty_months: Number.parseInt(values.warranty, 10),
          },
          {
            onSuccess: () => toast.success('Réglages enregistrés'),
            onError: (error) => {
              if (error instanceof HttpError && error.code === 'VALIDATION_FAILED') {
                setErrors(Object.fromEntries(Object.entries(error.details).map(([k, v]) => [k, String(v)])))
                return
              }
              toast.error(error instanceof HttpError ? error.message : 'Enregistrement impossible')
            },
          },
        )
      }}
    >
      <Card
        title="Procès-verbal de recette"
        description={`Repris par chaque nouveau PV, modifiable sur son brouillon. Aujourd’hui : ${termsSentence(settings)}.`}
      >
        <Field
          label="Relances"
          hint="En jours après l’émission, une à trois, séparées par des virgules. La dernière part au moins deux jours avant la recette tacite."
          error={errors.reminder_days}
        >
          <Input className={CHAMP} value={values.reminders} placeholder="5, 10" onChange={(e) => set('reminders', e.target.value)} />
        </Field>
        <Field
          label="Recette tacite"
          hint="En jours après l’émission (7 à 90). Sans réponse du client à cette date, après ses relances, le PV est réputé accepté."
          error={errors.tacit_after_days}
        >
          <Input className={CHAMP} inputMode="numeric" value={values.tacit} onChange={(e) => set('tacit', e.target.value)} />
        </Field>
        <Field
          label="Garantie"
          hint="En mois (0 à 24), à partir de la date du PV. Une anomalie ouverte pendant ce temps s’affiche « sous garantie »."
          error={errors.warranty_months}
        >
          <Input className={CHAMP} inputMode="numeric" value={values.warranty} onChange={(e) => set('warranty', e.target.value)} />
        </Field>
      </Card>
      <SaveBar dirty={dirty} pending={update.isPending} onCancel={() => setValues(initial)} />
    </form>
  )
}

import { useMutation, useQueryClient } from '@tanstack/react-query'

import { acceptanceKeys } from '@/features/acceptance/api'
import { amendmentKeys } from '@/features/amendments/api'
import { documentKeys } from '@/features/documents/api'
import { projectKeys } from '@/features/projects/api'
import { ticketKeys } from '@/features/tickets/api'
import { apiUrl, postFile, postFiles } from '@/lib/api'
import type {
  AcceptanceReportDetail,
  AmendmentDetail,
  DocumentKind,
  ProjectDocumentDetail,
  SignedCopyChannel,
  SignedCopyTarget,
} from '@/types/api'

/**
 * Exemplaires signes hors plateforme : l'admin depose le fichier signe que le
 * client a renvoye par e-mail ou par courrier, et ce depot vaut sa decision.
 * Aucun e-mail ne part au client.
 *
 * Tout part en multipart : le fichier et son empreinte ne se separent jamais,
 * c'est le serveur qui la calcule en ecrivant.
 */
export interface SignedCopyValues {
  file: File
  /** AAAA-MM-JJ. */
  signedOn: string
  channel: SignedCopyChannel
  note: string
}

function fields(values: SignedCopyValues): Record<string, string> {
  return { signed_on: values.signedOn, channel: values.channel, note: values.note }
}

/** Le fichier d'un exemplaire, remplace compris, cote agence. */
export function signedCopyFileUrl(id: string): string {
  return apiUrl(`/api/v1/admin/signed-copies/${id}/file`)
}

/** L'exemplaire en vigueur, cote portail. */
export function portalSignedCopyFileUrl(id: string): string {
  return apiUrl(`/api/v1/client/signed-copies/${id}/file`)
}

/**
 * Apres un depot : l'onglet Documents et son compteur « en attente du
 * client », le blocage d'etape de la fiche projet, et l'ecran de la piece.
 */
function useRefresh() {
  const queryClient = useQueryClient()

  return () => {
    void queryClient.invalidateQueries({ queryKey: documentKeys.all })
    void queryClient.invalidateQueries({ queryKey: projectKeys.all })
    void queryClient.invalidateQueries({ queryKey: acceptanceKeys.all })
    void queryClient.invalidateQueries({ queryKey: amendmentKeys.all })
    // Les reserves d'un PV signe deviennent des tickets.
    void queryClient.invalidateQueries({ queryKey: ticketKeys.all })
  }
}

/**
 * L'exemplaire d'une version : un brouillon est publie en meme temps, une
 * version en attente devient acceptee, une version deja acceptee le recoit
 * en complement.
 */
export function useSignDocumentVersion() {
  const refresh = useRefresh()
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: ({ versionId, values }: { versionId: string; values: SignedCopyValues }) =>
      postFile<ProjectDocumentDetail>(`/api/v1/admin/document-versions/${versionId}/signed-copy`, 'file', values.file, fields(values)),
    onSuccess: (detail) => {
      queryClient.setQueryData(documentKeys.detail(detail.id), detail)
      refresh()
    },
  })
}

export interface SignedDocumentValues {
  kind: DocumentKind
  title: string
  original: File
  signed: SignedCopyValues
}

/** Un document deja signe : l'original et l'exemplaire d'un coup, publie accepte. */
export function useCreateSignedDocument(projectId: string) {
  const refresh = useRefresh()

  return useMutation({
    mutationFn: (values: SignedDocumentValues) =>
      postFiles<ProjectDocumentDetail>(
        `/api/v1/admin/projects/${projectId}/documents/signed`,
        { file: values.original, signed_file: values.signed.file },
        { kind: values.kind, title: values.title, ...fields(values.signed) },
      ),
    onSuccess: refresh,
  })
}

export interface SignedReportValues extends SignedCopyValues {
  /** Vide pour un complement, sur un PV deja accepte ou repute accepte. */
  outcome: '' | 'sans_reserves' | 'avec_reserves' | 'refus'
  reservations: { deliverable_id: string | null; description: string }[]
  reason: string
}

export function useSignAcceptanceReport(reportId: string) {
  const refresh = useRefresh()
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: (values: SignedReportValues) =>
      postFile<AcceptanceReportDetail>(`/api/v1/admin/acceptance-reports/${reportId}/signed-copy`, 'file', values.file, {
        ...fields(values),
        outcome: values.outcome,
        reason: values.reason,
        reservations: JSON.stringify(values.reservations),
      }),
    onSuccess: (report) => {
      queryClient.setQueryData(acceptanceKeys.detail(report.id), report)
      refresh()
    },
  })
}

export function useSignAmendment(amendmentId: string) {
  const refresh = useRefresh()
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: (values: SignedCopyValues) =>
      postFile<AmendmentDetail>(`/api/v1/admin/amendments/${amendmentId}/signed-copy`, 'file', values.file, fields(values)),
    onSuccess: (amendment) => {
      queryClient.setQueryData(amendmentKeys.detail(amendment.id), amendment)
      refresh()
    },
  })
}

export interface ReplaceValues {
  id: string
  file: File
  reason: string
  note: string
  /** L'ancien fichier est la piece d'un autre client : il est efface, sa trace reste. */
  otherClient: boolean
}

/**
 * Remplace un exemplaire depose par erreur : l'ancien reste, marque
 * « remplace », ou efface s'il concerne un autre client.
 */
export function useReplaceSignedCopy() {
  const refresh = useRefresh()

  return useMutation({
    mutationFn: (values: ReplaceValues) =>
      postFile<SignedCopyTarget>(`/api/v1/admin/signed-copies/${values.id}/replacement`, 'file', values.file, {
        reason: values.reason,
        note: values.note,
        other_client: values.otherClient ? 'true' : 'false',
      }),
    onSuccess: refresh,
  })
}

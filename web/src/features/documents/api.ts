import { keepPreviousData, queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'

import { portalKeys } from '@/features/portal/api'
import { projectKeys } from '@/features/projects/api'
import { api, apiUrl, postFile, unwrap } from '@/lib/api'
import type { DocumentExpects, DocumentKind, PortalDocumentDetail, ProjectDocumentDetail } from '@/types/api'

/**
 * Documents de projet, cote agence et cote portail.
 *
 * Le depot et les nouvelles versions partent en multipart : le fichier et son
 * empreinte ne se separent jamais, c'est le serveur qui la calcule en ecrivant.
 */
export const documentKeys = {
  all: ['documents'] as const,
  project: (projectId: string, page: number) => [...documentKeys.all, 'project', projectId, page] as const,
  detail: (id: string) => [...documentKeys.all, 'detail', id] as const,
}

export function projectDocumentsQuery(projectId: string, page: number) {
  return queryOptions({
    queryKey: documentKeys.project(projectId, page),
    queryFn: async () =>
      unwrap(
        await api.GET('/api/v1/admin/projects/{id}/documents', {
          params: { path: { id: projectId }, query: { page } },
        }),
      ),
    placeholderData: keepPreviousData,
  })
}

export function documentQuery(id: string) {
  return queryOptions({
    queryKey: documentKeys.detail(id),
    queryFn: async () => unwrap(await api.GET('/api/v1/admin/documents/{id}', { params: { path: { id } } })),
  })
}

/** Le fichier d'une version, brouillon compris. */
export function documentFileUrl(versionId: string): string {
  return apiUrl(`/api/v1/admin/document-versions/${versionId}/file`)
}

/** Le dossier de preuve d'un projet, en archive zip. */
export function evidenceUrl(projectId: string): string {
  return apiUrl(`/api/v1/admin/projects/${projectId}/documents/evidence`)
}

/**
 * Apres un geste sur un document : sa liste, son panneau, et le compteur
 * « en attente du client » de la fiche projet.
 */
function useRefresh() {
  const queryClient = useQueryClient()

  return (detail?: ProjectDocumentDetail) => {
    void queryClient.invalidateQueries({ queryKey: documentKeys.all })
    void queryClient.invalidateQueries({ queryKey: projectKeys.all })
    if (detail !== undefined) queryClient.setQueryData(documentKeys.detail(detail.id), detail)
  }
}

export interface CreateDocumentValues {
  kind: DocumentKind
  title: string
  expects: DocumentExpects
  file: File
}

export function useCreateDocument(projectId: string) {
  const refresh = useRefresh()

  return useMutation({
    mutationFn: (values: CreateDocumentValues) =>
      postFile<ProjectDocumentDetail>(`/api/v1/admin/projects/${projectId}/documents`, 'file', values.file, {
        kind: values.kind,
        title: values.title,
        expects: values.expects,
      }),
    onSuccess: refresh,
  })
}

export function useAddDocumentVersion(documentId: string) {
  const refresh = useRefresh()

  return useMutation({
    mutationFn: (file: File) =>
      postFile<ProjectDocumentDetail>(`/api/v1/admin/documents/${documentId}/versions`, 'file', file),
    onSuccess: refresh,
  })
}

export function usePublishDocumentVersion() {
  const refresh = useRefresh()

  return useMutation({
    mutationFn: async (versionId: string) =>
      unwrap(
        await api.POST('/api/v1/admin/document-versions/{id}/publish', { params: { path: { id: versionId } } }),
      ),
    onSuccess: refresh,
  })
}

export function useDeleteDocumentDraft() {
  const refresh = useRefresh()

  return useMutation({
    mutationFn: async (versionId: string) =>
      unwrap(await api.DELETE('/api/v1/admin/document-versions/{id}', { params: { path: { id: versionId } } })),
    onSuccess: refresh,
  })
}

export function useDeleteDocument() {
  const refresh = useRefresh()

  return useMutation({
    mutationFn: async (documentId: string) =>
      unwrap(await api.DELETE('/api/v1/admin/documents/{id}', { params: { path: { id: documentId } } })),
    onSuccess: () => refresh(),
  })
}

// --- Portail -------------------------------------------------------------------

export function portalDocumentQuery(id: string) {
  return queryOptions({
    queryKey: [...portalKeys.all, 'document', id] as const,
    queryFn: async () => unwrap(await api.GET('/api/v1/client/documents/{id}', { params: { path: { id } } })),
  })
}

export function portalDocumentFileUrl(versionId: string): string {
  return apiUrl(`/api/v1/client/document-versions/${versionId}/file`)
}

export interface AcknowledgeValues {
  versionId: string
  decision: 'lu' | 'accepte'
  /** L'empreinte affichee : le serveur refuse si le document a change entre-temps. */
  sha256: string
  /** La phrase affichee : celle qui s'ecrit dans l'accuse, refusee si elle a change. */
  statement: string
}

export function useAcknowledgeDocument(documentId: string) {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: async (values: AcknowledgeValues) =>
      unwrap(
        await api.POST('/api/v1/client/document-versions/{id}/acknowledgements', {
          params: { path: { id: values.versionId } },
          body: { decision: values.decision, sha256: values.sha256, statement: values.statement },
        }),
      ),
    onSuccess: (detail: PortalDocumentDetail) => {
      queryClient.setQueryData([...portalKeys.all, 'document', documentId], detail)
      // La page du projet et l'accueil comptent ce qui attend le client.
      void queryClient.invalidateQueries({ queryKey: portalKeys.all })
    },
  })
}

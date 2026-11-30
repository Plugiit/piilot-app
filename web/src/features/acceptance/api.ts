import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'

import { documentKeys } from '@/features/documents/api'
import { portalKeys } from '@/features/portal/api'
import { projectKeys } from '@/features/projects/api'
import { api, unwrap } from '@/lib/api'
import type {
  AcceptanceDecisionRequest,
  AcceptanceReportDetail,
  AcceptanceTerms,
  PortalAcceptanceReport,
  UpdateAcceptanceReport,
} from '@/types/api'

/**
 * PV de recette, cote agence et cote portail.
 *
 * Le PV vit dans l'onglet Documents du projet : apres chaque geste, la liste
 * de l'onglet et le compteur « en attente du client » se rechargent.
 */
export const acceptanceKeys = {
  all: ['acceptance'] as const,
  detail: (id: string) => [...acceptanceKeys.all, 'detail', id] as const,
  settings: () => [...acceptanceKeys.all, 'settings'] as const,
  portal: (id: string) => [...portalKeys.all, 'acceptance', id] as const,
}

export function acceptanceReportQuery(id: string) {
  return queryOptions({
    queryKey: acceptanceKeys.detail(id),
    queryFn: async () => unwrap(await api.GET('/api/v1/admin/acceptance-reports/{id}', { params: { path: { id } } })),
  })
}

export const documentSettingsQuery = queryOptions({
  queryKey: acceptanceKeys.settings(),
  queryFn: async () => unwrap(await api.GET('/api/v1/admin/documents/settings')),
})

function useRefresh() {
  const queryClient = useQueryClient()

  return (detail?: AcceptanceReportDetail) => {
    void queryClient.invalidateQueries({ queryKey: documentKeys.all })
    void queryClient.invalidateQueries({ queryKey: projectKeys.all })
    if (detail !== undefined) queryClient.setQueryData(acceptanceKeys.detail(detail.id), detail)
  }
}

export function useCreateAcceptanceReport(projectId: string) {
  const refresh = useRefresh()

  return useMutation({
    mutationFn: async () =>
      unwrap(
        await api.POST('/api/v1/admin/projects/{id}/acceptance-reports', {
          params: { path: { id: projectId } },
          body: {},
        }),
      ),
    onSuccess: refresh,
  })
}

export function useUpdateAcceptanceReport(id: string) {
  const refresh = useRefresh()

  return useMutation({
    mutationFn: async (body: UpdateAcceptanceReport) =>
      unwrap(await api.PATCH('/api/v1/admin/acceptance-reports/{id}', { params: { path: { id } }, body })),
    onSuccess: refresh,
  })
}

export function useIssueAcceptanceReport(id: string) {
  const refresh = useRefresh()

  return useMutation({
    mutationFn: async () =>
      unwrap(await api.POST('/api/v1/admin/acceptance-reports/{id}/issue', { params: { path: { id } } })),
    onSuccess: refresh,
  })
}

export function useDeleteAcceptanceReport(id: string) {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: async () =>
      unwrap(await api.DELETE('/api/v1/admin/acceptance-reports/{id}', { params: { path: { id } } })),
    onSuccess: () => {
      queryClient.removeQueries({ queryKey: acceptanceKeys.detail(id) })
      void queryClient.invalidateQueries({ queryKey: documentKeys.all })
    },
  })
}

export function useUpdateDocumentSettings() {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: async (body: AcceptanceTerms) => unwrap(await api.PUT('/api/v1/admin/documents/settings', { body })),
    onSuccess: (settings) => queryClient.setQueryData(acceptanceKeys.settings(), settings),
  })
}

// --- Portail -------------------------------------------------------------------

export function portalAcceptanceQuery(id: string) {
  return queryOptions({
    queryKey: acceptanceKeys.portal(id),
    queryFn: async () => unwrap(await api.GET('/api/v1/client/acceptance-reports/{id}', { params: { path: { id } } })),
  })
}

export function useDecideAcceptance(id: string) {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: async (body: AcceptanceDecisionRequest) =>
      unwrap(await api.POST('/api/v1/client/acceptance-reports/{id}/decision', { params: { path: { id } }, body })),
    onSuccess: (report: PortalAcceptanceReport) => {
      queryClient.setQueryData(acceptanceKeys.portal(id), report)
      // La fiche du projet, l'accueil et les demandes comptent ce qui attend
      // le client, et les reserves sont devenues des demandes.
      void queryClient.invalidateQueries({ queryKey: portalKeys.all })
    },
  })
}

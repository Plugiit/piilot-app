import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'

import { documentKeys } from '@/features/documents/api'
import { portalKeys } from '@/features/portal/api'
import { projectKeys } from '@/features/projects/api'
import { ticketKeys } from '@/features/tickets/api'
import { api, unwrap } from '@/lib/api'
import type { AmendmentDecisionRequest, AmendmentDetail, PortalAmendment, UpdateAmendment } from '@/types/api'

/**
 * Avenants, cote agence et cote portail. Le montant et les heures ne
 * reviennent que pour qui a budgets.read : l'ecran n'a rien a masquer.
 */
export const amendmentKeys = {
  all: ['amendments'] as const,
  detail: (id: string) => [...amendmentKeys.all, 'detail', id] as const,
  portal: (id: string) => [...portalKeys.all, 'amendment', id] as const,
}

export function amendmentQuery(id: string) {
  return queryOptions({
    queryKey: amendmentKeys.detail(id),
    queryFn: async () => unwrap(await api.GET('/api/v1/admin/amendments/{id}', { params: { path: { id } } })),
  })
}

/** Apres un geste : l'onglet Documents, le ticket et le projet (report). */
function useRefresh() {
  const queryClient = useQueryClient()

  return (detail?: AmendmentDetail) => {
    void queryClient.invalidateQueries({ queryKey: documentKeys.all })
    void queryClient.invalidateQueries({ queryKey: ticketKeys.all })
    void queryClient.invalidateQueries({ queryKey: projectKeys.all })
    if (detail !== undefined) queryClient.setQueryData(amendmentKeys.detail(detail.id), detail)
  }
}

export function useCreateAmendment(ticketId: string) {
  const refresh = useRefresh()

  return useMutation({
    mutationFn: async () =>
      unwrap(await api.POST('/api/v1/admin/tickets/{id}/amendments', { params: { path: { id: ticketId } } })),
    onSuccess: refresh,
  })
}

export function useUpdateAmendment(id: string) {
  const refresh = useRefresh()

  return useMutation({
    mutationFn: async (body: UpdateAmendment) =>
      unwrap(await api.PATCH('/api/v1/admin/amendments/{id}', { params: { path: { id } }, body })),
    onSuccess: refresh,
  })
}

function useGesture(id: string, gesture: 'issue' | 'withdraw' | 'apply') {
  const refresh = useRefresh()

  return useMutation({
    mutationFn: async () => {
      const params = { params: { path: { id } } }
      switch (gesture) {
        case 'issue':
          return unwrap(await api.POST('/api/v1/admin/amendments/{id}/issue', params))
        case 'withdraw':
          return unwrap(await api.POST('/api/v1/admin/amendments/{id}/withdraw', params))
        default:
          return unwrap(await api.POST('/api/v1/admin/amendments/{id}/apply', params))
      }
    },
    onSuccess: refresh,
  })
}

export const useIssueAmendment = (id: string) => useGesture(id, 'issue')
export const useWithdrawAmendment = (id: string) => useGesture(id, 'withdraw')
export const useApplyAmendment = (id: string) => useGesture(id, 'apply')

export function useDeleteAmendment(id: string) {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: async () => unwrap(await api.DELETE('/api/v1/admin/amendments/{id}', { params: { path: { id } } })),
    onSuccess: () => {
      queryClient.removeQueries({ queryKey: amendmentKeys.detail(id) })
      void queryClient.invalidateQueries({ queryKey: documentKeys.all })
      void queryClient.invalidateQueries({ queryKey: ticketKeys.all })
    },
  })
}

// --- Portail -------------------------------------------------------------------

export function portalAmendmentQuery(id: string) {
  return queryOptions({
    queryKey: amendmentKeys.portal(id),
    queryFn: async () => unwrap(await api.GET('/api/v1/client/amendments/{id}', { params: { path: { id } } })),
  })
}

export function useDecideAmendment(id: string) {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: async (body: AmendmentDecisionRequest) =>
      unwrap(await api.POST('/api/v1/client/amendments/{id}/decision', { params: { path: { id } }, body })),
    onSuccess: (amendment: PortalAmendment) => {
      queryClient.setQueryData(amendmentKeys.portal(id), amendment)
      void queryClient.invalidateQueries({ queryKey: portalKeys.all })
    },
  })
}

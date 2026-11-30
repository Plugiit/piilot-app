import type { StatusPill } from '@/features/projects/format'
import type { DocumentExpects, DocumentKind, DocumentStatus } from '@/types/api'

/**
 * Libelles des documents de projet.
 *
 * L'API renvoie des cles stables ; la traduction vit ici, comme pour les
 * livrables et les tickets.
 */
export const DOCUMENT_KIND: Record<DocumentKind, string> = {
  devis: 'Devis',
  cahier_des_charges: 'Cahier des charges',
  contrat: 'Contrat',
  dpa: 'Accord de sous-traitance (DPA)',
  cession_droits: 'Cession de droits',
  compte_rendu: 'Compte rendu',
  maquette: 'Maquette',
  autre: 'Autre',
}

export const DOCUMENT_KIND_ORDER: DocumentKind[] = [
  'devis',
  'cahier_des_charges',
  'contrat',
  'dpa',
  'cession_droits',
  'compte_rendu',
  'maquette',
  'autre',
]

/**
 * Ce que l'agence attend par defaut : une acceptation pour ce qui engage, une
 * lecture pour le reste. Le serveur applique la meme regle quand le champ est
 * absent.
 */
export const DEFAULT_EXPECTS: Record<DocumentKind, DocumentExpects> = {
  devis: 'acceptation',
  cahier_des_charges: 'acceptation',
  contrat: 'acceptation',
  dpa: 'acceptation',
  cession_droits: 'acceptation',
  compte_rendu: 'lecture',
  maquette: 'lecture',
  autre: 'lecture',
}

/**
 * Les documents qui portent des montants : leur fichier demande budgets.read
 * (D1). Le serveur refuse de toute facon ; l'ecran ne propose pas le type.
 */
export const COMMERCIAL_KINDS: ReadonlySet<DocumentKind> = new Set(['devis', 'contrat', 'cession_droits'])

/**
 * Ce que le document demande, independamment de son etat : « a accepter »
 * se lisait mal a cote d'un document deja accepte.
 */
export const EXPECTS_LABEL: Record<DocumentExpects, string> = {
  acceptation: 'Engage le client',
  lecture: 'Pour information',
}

/**
 * Etats d'un document. Les teintes reprennent celles des livrables : le
 * brouillon est neutre, l'attente ambre, une acceptation se lit comme une
 * validation.
 */
export const DOCUMENT_STATUS: Record<DocumentStatus, { label: string; color: string; pill: StatusPill }> = {
  brouillon: { label: 'Brouillon', color: '#8a8c91', pill: { bg: '#f3f4f4', border: '#e3e4e6', text: '#8a8c91' } },
  en_attente: { label: 'En attente', color: '#d99a00', pill: { bg: '#fff1d4', border: '#ffe8b7', text: '#9a6a00' } },
  lu: { label: 'Lu', color: '#8a8c91', pill: { bg: '#f3f4f4', border: '#e3e4e6', text: '#4b4b4f' } },
  accepte: { label: 'Accepté', color: '#16a34a', pill: { bg: '#dcf7ea', border: '#afe3ca', text: '#006f1f' } },
}

/** Le debut d'une empreinte, assez pour la reconnaitre a l'oeil. */
export function shortHash(hex: string): string {
  return hex.slice(0, 12)
}

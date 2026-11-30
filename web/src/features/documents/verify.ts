/**
 * Verifier un fichier : son empreinte SHA-256, calculee dans le navigateur,
 * sans rien envoyer. C'est la reponse a un litige du type « le devis que j'ai
 * n'est pas celui-la » : meme empreinte, meme fichier.
 */
export async function sha256Hex(file: Blob): Promise<string> {
  const digest = await crypto.subtle.digest('SHA-256', await file.arrayBuffer())

  return Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, '0')).join('')
}

/** La version dont l'empreinte est celle du fichier verifie, s'il y en a une. */
export function matchVersion<T extends { sha256: string }>(hash: string, versions: readonly T[]): T | undefined {
  const wanted = hash.trim().toLowerCase()

  return versions.find((version) => version.sha256.toLowerCase() === wanted)
}

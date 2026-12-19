// A GitHub administrator signs a repository-specific machine key with their SSH agent.
import { base64url, decodeJwt } from "jose"

type Approval = { login: string; user: string; machine: string; signer: string; signature: string }

export async function approval(jwt: string, endpoint: string, repo: string) {
  const { repository_id: id, repository_owner_id: owner, approval } = decodeJwt(jwt)
  if (
    typeof id !== "string" || !/^[1-9]\d*$/.test(id) || !Number.isSafeInteger(Number(id)) ||
    typeof owner !== "string" || !/^[1-9]\d*$/.test(owner) ||
    !approval || typeof approval !== "object"
  ) return null
  const { login, user, machine, signer, signature } = approval as Approval
  if (
    typeof login !== "string" || !/^[a-zA-Z0-9-]{1,39}$/.test(login) ||
    typeof user !== "string" || !/^[1-9]\d*$/.test(user) ||
    typeof machine !== "string" || !/^[\w-]{43}$/.test(machine) ||
    typeof signer !== "string" || !/^[\w-]{43}$/.test(signer) ||
    typeof signature !== "string" || !/^[\w-]{86}$/.test(signature)
  ) return null
  const key = await crypto.subtle.importKey("raw", Uint8Array.from(base64url.decode(signer)), "Ed25519", false, ["verify"])
  const message = [endpoint, repo, owner, id, login, user, machine].join("\n")
  if (!(await crypto.subtle.verify("Ed25519", key, Uint8Array.from(base64url.decode(signature)), new TextEncoder().encode(message)))) return null
  // OpenSSH encodes the algorithm and key as length-prefixed strings.
  const wire = "\0\0\0\x0bssh-ed25519\0\0\0\x20" + String.fromCharCode(...base64url.decode(signer))
  return { owner, id, x: machine, admin: { login, user, key: "ssh-ed25519 " + btoa(wire) } }
}

export type Admin = { login: string; user: string; key: string }

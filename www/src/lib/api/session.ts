import { atom } from "nanostores"
import type { User } from "../pb/common"
export type SessionSnapshot = { token?: string; user?: User }
export const $session = atom<SessionSnapshot>({})

export function isSessionCurrent(origin: SessionSnapshot): boolean {
  const session = $session.get()
  return (
    session.user === origin.user &&
    (!!origin.user || session.token === origin.token)
  )
}
export function setSessionToken(token: string): void {
  $session.set({ ...$session.get(), token })
}
export function setSessionUser(user: User): void {
  $session.set({ ...$session.get(), user })
}
export function clearSession(): void {
  $session.set({})
}

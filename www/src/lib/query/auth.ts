import { mutationOptions } from "@tanstack/react-query"
import { login, logout, register } from "../api/auth"
import type { LoginRequest, RegisterRequest } from "../pb/api_auth"

export const loginOptions = mutationOptions({
  mutationKey: ["session", "login"],
  mutationFn: ({
    credentials,
    signal,
  }: {
    credentials: LoginRequest
    signal: AbortSignal
  }) => login(credentials, { signal }),
})
export const registerOptions = mutationOptions({
  mutationKey: ["session", "register"],
  mutationFn: ({
    credentials,
    signal,
  }: {
    credentials: RegisterRequest
    signal: AbortSignal
  }) => register(credentials, { signal }),
})
export const logoutOptions = mutationOptions({
  mutationKey: ["session", "logout"],
  mutationFn: () => logout(),
})

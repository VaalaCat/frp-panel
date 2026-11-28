import assert from "node:assert/strict"
import { test } from "node:test"
import {
  clearSession,
  $session,
  isSessionCurrent,
  setSessionToken,
  setSessionUser,
} from "./session"
import { User } from "../pb/common"

test("session publishes identity and clears both token and user on logout", () => {
  let changes = 0
  const stop = $session.listen(() => {
    changes++
  })
  setSessionToken("session-token")
  const user = User.create({ userID: 1n, tenantID: 1n, userName: "alice" })
  setSessionUser(user)
  assert.equal($session.get().token, "session-token")
  assert.equal($session.get().user, user)
  const origin = $session.get()
  setSessionToken("renewed-token")
  assert.equal($session.get().user, user)
  assert.equal(isSessionCurrent(origin), true)
  clearSession()
  assert.deepEqual($session.get(), {})
  assert.equal(isSessionCurrent(origin), false)
  assert.equal(changes, 4)
  stop()
  setSessionToken("next-token")
  assert.equal(changes, 4)
  clearSession()
})

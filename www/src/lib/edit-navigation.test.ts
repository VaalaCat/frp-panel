import assert from "node:assert/strict"
import { test } from "node:test"
import { getEditResourceKey } from "./edit-navigation"
test("页签留在同一资源，离开资源及切换创建目标需要确认", () => {
  const key = (href: string) =>
    getEditResourceKey(new URL(href, "https://panel.example.com"))
  assert.equal(
    key("/frp/servers/detail?id=a&tab=overview"),
    key("/frp/servers/detail?id=a&tab=configuration&returnTo=/agents")
  )
  assert.notEqual(
    key("/frp/servers/detail?id=a"),
    key("/frp/servers/detail?id=b")
  )
  assert.notEqual(key("/frp/servers/detail?id=a"), key("/agents"))
  assert.notEqual(
    key("/frp/servers/create?agentId=a"),
    key("/frp/servers/create?agentId=b")
  )
})
test("service creation placement changes protect the local draft", () => {
  const key = (search: string) => getEditResourceKey({ pathname: "/services/create", search })
  assert.notEqual(key("?agentId=a&serverId=one"), key("?agentId=a&serverId=two"))
  assert.notEqual(key("?clientId=one"), key("?clientId=two"))
  assert.equal(key("?clientId=one"), key("?clientId=one&returnTo=%2Fservices"))
})

import assert from "node:assert/strict"
import { test } from "node:test"
import { FRPClientInfo } from "./pb/types_frp"
import { readDeleteImpact, willReclaimConnector } from "./delete-impact"

function items(prefix: string, count: number) {
  return Array.from({ length: count }, (_, index) => ({
    name: `${prefix}-${index}`,
    to: `/${prefix}/detail?id=${index}`,
  }))
}

test("blocked impact keeps five names and the full total", () => {
  const connectors = items("connector", 7)
  const impact = readDeleteImpact("blocked", [
    { kind: "connector", items: connectors, total: 7 },
  ])
  assert.equal(impact.mode, "blocked")
  assert.equal(impact.dependents.length, 5)
  assert.equal(impact.total, 7)
  assert.deepEqual(impact.dependents[0], {
    ...connectors[0],
    kind: "connector",
  })
})

test("no dependents means free", () => {
  const impact = readDeleteImpact("cascade", [
    { kind: "service", items: [], total: 0 },
  ])
  assert.equal(impact.mode, "free")
  assert.equal(impact.total, 0)
})

test("cascade groups keep their order", () => {
  const impact = readDeleteImpact("cascade", [
    { kind: "service", items: items("service", 3), total: 3 },
    { kind: "visitor", items: items("visitor", 4), total: 4 },
  ])
  assert.deepEqual(
    impact.dependents.map((dependent) => dependent.kind),
    ["service", "service", "service", "visitor", "visitor"]
  )
  assert.equal(impact.total, 7)
})

test("only the last service of a service-created connector reclaims it", () => {
  const created = FRPClientInfo.create({ createdByService: true })
  assert.equal(willReclaimConnector(created, 1, 0), true)
  assert.equal(willReclaimConnector(created, 2, 0), false)
  assert.equal(willReclaimConnector(created, 1, 1), false)
  assert.equal(
    willReclaimConnector(
      FRPClientInfo.create({ createdByService: false }),
      1,
      0
    ),
    false
  )
})

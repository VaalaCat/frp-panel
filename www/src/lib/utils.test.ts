import assert from "node:assert/strict"
import test from "node:test"
import { cn, downloadBlob } from "./utils"

test("project typography retains tooltip contrast colors", () => {
  for (const role of ["title", "section", "body", "ui", "table", "metric"]) {
    const classes = cn("bg-foreground text-xs text-background", `text-${role}`)
    assert.ok(classes.split(" ").includes("text-background"))
    assert.ok(classes.split(" ").includes(`text-${role}`))
    assert.ok(!classes.split(" ").includes("text-xs"))
  }
})

test("project link decoration preserves typography and text color", () => {
  assert.equal(
    cn("text-ui text-primary", "text-link"),
    "text-ui text-primary text-link"
  )
  assert.equal(
    cn("text-ui text-link text-primary", "text-help"),
    "text-ui text-primary text-help"
  )
})

test("project typography and colors can be overridden independently", () => {
  assert.equal(
    cn("text-body text-muted-foreground", "text-ui text-destructive"),
    "text-ui text-destructive"
  )
})

test("downloadBlob clicks a link to the object URL and revokes it one second later", (t) => {
  const revoked: string[] = []
  t.mock.method(URL, "createObjectURL", () => "blob:p6")
  t.mock.method(URL, "revokeObjectURL", (url: string) => revoked.push(url))
  const link = {
    href: "",
    download: "",
    clicks: 0,
    removed: 0,
    click() {
      this.clicks++
    },
    remove() {
      this.removed++
    },
  }
  const appended: unknown[] = []
  const original = Object.getOwnPropertyDescriptor(globalThis, "document")
  Object.defineProperty(globalThis, "document", {
    value: {
      createElement: () => link,
      body: { append: (element: unknown) => appended.push(element) },
    },
    configurable: true,
  })
  t.mock.timers.enable({ apis: ["setTimeout"] })
  try {
    downloadBlob(new Blob(["x"]), "a.log")
    assert.equal(link.href, "blob:p6")
    assert.equal(link.download, "a.log")
    assert.equal(link.clicks, 1)
    assert.equal(link.removed, 1)
    assert.deepEqual(appended, [link])
    t.mock.timers.tick(999)
    assert.deepEqual(revoked, [])
    t.mock.timers.tick(1)
    assert.deepEqual(revoked, ["blob:p6"])
  } finally {
    t.mock.timers.reset()
    if (original) Object.defineProperty(globalThis, "document", original)
    else Reflect.deleteProperty(globalThis, "document")
  }
})

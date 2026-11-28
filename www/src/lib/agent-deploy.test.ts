import assert from "node:assert/strict"
import { test } from "node:test"
import {
  mkdtempSync,
  writeFileSync,
  readFileSync,
  rmSync,
  existsSync,
} from "node:fs"
import { tmpdir } from "node:os"
import { join, delimiter } from "node:path"
import { execFileSync } from "node:child_process"
import { buildAgentDeployCommand, getAgentWebSocketURL } from "./agent-deploy"
import {
  buildAgentInstallCommand,
  buildAgentEnvFile,
  agentReleaseURL,
} from "./agent-install"
import type { AgentDeploySettings } from "./agent-deploy"

const settings: AgentDeploySettings = {
  method: "binary",
  system: "linux",
  architecture: "amd64",
  apiUrl: "https://panel.example.com/panel",
  rpcUrl: "wss://panel.example.com/panel/api/v2/wsgrpc",
  dockerImage: "registry.example.com/panel:current",
  binaryUrl: "https://downloads.example.com/frp-panel-linux-amd64",
  binaryPath: "./frp-panel",
  tlsRPC: true,
  tlsSkipVerify: false,
}

test("copied Linux and Docker commands preserve credentials as literal arguments", () => {
  const dir = mkdtempSync(join(tmpdir(), "frpp-deploy-"))
  try {
    const secret = `quoted' $(touch ${join(dir, "injected")})\nsecret`
    const capture = join(dir, "capture.json")
    const binary = join(dir, "binary")
    const recorder = `#!/usr/bin/env node\nrequire('fs').writeFileSync(process.env.CAPTURE, JSON.stringify({args:process.argv.slice(2),tls:process.env.AGENT_TLS_RPC,skip:process.env.AGENT_TLS_INSECURE_SKIP_VERIFY}));\n`
    writeFileSync(binary, recorder, { mode: 0o700 })
    writeFileSync(join(dir, "docker"), recorder, { mode: 0o700 })
    writeFileSync(
      join(dir, "curl"),
      `#!/usr/bin/env node\nconst a=process.argv.slice(2);require('fs').copyFileSync(process.env.STUB_BINARY,a[a.indexOf('--output')+1]);\n`,
      { mode: 0o700 }
    )
    for (const method of ["binary", "docker"] as const) {
      const command = buildAgentDeployCommand({
        agentId: "node-a",
        secret,
        settings: { ...settings, method },
      })
      assert.equal(command.kind, "ready")
      if (command.kind !== "ready") throw Error("invalid fixture")
      assert.ok(!command.maskedCommand.includes(secret))
      execFileSync("sh", ["-c", command.command], {
        cwd: dir,
        env: {
          ...process.env,
          PATH: dir + delimiter + process.env.PATH,
          CAPTURE: capture,
          STUB_BINARY: binary,
        },
      })
      const observed = JSON.parse(readFileSync(capture, "utf8")) as {
        args: string[]
        tls: string
        skip: string
      }
      assert.equal(observed.args[observed.args.indexOf("--secret") + 1], secret)
      assert.equal(
        observed.args[observed.args.indexOf("--api-url") + 1],
        settings.apiUrl
      )
      assert.equal(
        observed.args[observed.args.indexOf("--rpc-url") + 1],
        settings.rpcUrl
      )
      if (method === "binary") {
        assert.equal(observed.args[0], "agent")
        assert.equal(observed.tls, "true")
        assert.equal(observed.skip, "false")
      } else {
        assert.ok(observed.args.includes("host"))
        assert.ok(observed.args.includes("unless-stopped"))
        assert.ok(observed.args.includes("frpp-agent-v02-node-a"))
        assert.ok(
          observed.args.includes("AGENT_TLS_INSECURE_SKIP_VERIFY=false")
        )
        assert.equal(
          observed.args[observed.args.indexOf(settings.dockerImage) + 1],
          "agent"
        )
        assert.ok(!observed.args.includes("--privileged"))
      }
      assert.equal(existsSync(join(dir, "injected")), false)
    }
  } finally {
    rmSync(dir, { recursive: true, force: true })
  }
})

test("an existing binary runs directly with a literal path and no download settings", () => {
  const dir = mkdtempSync(join(tmpdir(), "frpp-run-"))
  try {
    const binaryPath = join(dir, "agent's binary $(touch injected)")
    const capture = join(dir, "capture.json")
    const secret = "quoted' $secret"
    writeFileSync(
      binaryPath,
      `#!/usr/bin/env node\nrequire('fs').writeFileSync(process.env.CAPTURE, JSON.stringify({args:process.argv.slice(2),tls:process.env.AGENT_TLS_RPC,skip:process.env.AGENT_TLS_INSECURE_SKIP_VERIFY}));\n`,
      { mode: 0o700 }
    )
    const command = buildAgentDeployCommand({
      agentId: "node-a",
      secret,
      settings: {
        ...settings,
        method: "run",
        binaryPath,
        binaryUrl: "",
        dockerImage: "",
        tlsRPC: false,
        tlsSkipVerify: true,
      },
    })
    assert.equal(command.kind, "ready")
    if (command.kind !== "ready") throw Error("invalid fixture")
    execFileSync("sh", ["-c", command.command], {
      cwd: dir,
      env: { ...process.env, CAPTURE: capture },
    })
    assert.deepEqual(JSON.parse(readFileSync(capture, "utf8")), {
      args: [
        "agent",
        "--id",
        "node-a",
        "--secret",
        secret,
        "--api-url",
        settings.apiUrl,
        "--rpc-url",
        settings.rpcUrl,
      ],
      tls: "false",
      skip: "true",
    })
    assert.equal(existsSync(join(dir, "injected")), false)
    assert.ok(!command.maskedCommand.includes(secret))
  } finally {
    rmSync(dir, { recursive: true, force: true })
  }
  const windows = buildAgentDeployCommand({
    agentId: "node-a",
    secret: "quoted' $secret",
    settings: {
      ...settings,
      method: "run",
      system: "windows",
      binaryUrl: "",
      binaryPath: "C:\\Agent's folder\\frp-panel.exe",
    },
  })
  assert.equal(windows.kind, "ready")
  if (windows.kind !== "ready") throw Error("invalid fixture")
  assert.ok(windows.command.startsWith("$env:AGENT_TLS_RPC = 'true'"))
  assert.ok(
    windows.command.includes("& 'C:\\Agent''s folder\\frp-panel.exe' agent")
  )
  assert.ok(windows.command.includes("--secret 'quoted'' $secret'"))
  for (const binaryPath of ["", "  ", "./frp-panel\nagent"]) {
    const invalid = buildAgentDeployCommand({
      agentId: "node-a",
      secret: "s",
      settings: { ...settings, method: "run", binaryPath },
    })
    assert.equal(invalid.kind, "invalid")
    if (invalid.kind === "invalid") assert.ok(invalid.issues.binaryPath)
  }
})

test("PowerShell and macOS commands use the selected artifact and explicit TLS settings", () => {
  for (const system of ["windows", "darwin"] as const) {
    const command = buildAgentDeployCommand({
      agentId: "node-a",
      secret: "quoted' $secret",
      settings: {
        ...settings,
        system,
        architecture: "arm64",
        tlsRPC: false,
        tlsSkipVerify: true,
      },
    })
    assert.equal(command.kind, "ready")
    if (command.kind !== "ready") throw Error("invalid fixture")
    assert.ok(
      command.command.includes(
        `frp-panel-${system}-arm64${system === "windows" ? ".exe" : ""}`
      )
    )
    if (system === "windows") {
      assert.ok(command.command.includes("'quoted'' $secret'"))
      assert.ok(command.command.includes("$env:AGENT_TLS_RPC = 'false'"))
      assert.ok(
        command.command.includes("& '.\\frp-panel-windows-arm64.exe' agent")
      )
    } else {
      assert.ok(command.command.includes("AGENT_TLS_RPC=false"))
      assert.ok(command.command.includes("AGENT_TLS_INSECURE_SKIP_VERIFY=true"))
    }
    assert.ok(!command.maskedCommand.includes("quoted"))
  }
})

test("connection and artifact validation follows actual Agent transports", () => {
  for (const rpcUrl of [
    "grpc://panel.example.com",
    "grpc://panel.example.com:0",
    "grpc://panel.example.com:65536",
    "grpc://panel.example.com:9001/path",
    "wss://u:p@panel.example.com",
    "wss://panel.example.com?x=1",
    "wss://panel.example.com#fragment",
    "ws://panel.\nexample.com",
  ]) {
    const command = buildAgentDeployCommand({
      agentId: "node-a",
      secret: "s",
      settings: { ...settings, rpcUrl },
    })
    assert.equal(command.kind, "invalid", rpcUrl)
    if (command.kind === "invalid") assert.ok(command.issues.rpcUrl)
  }
  for (const apiUrl of [
    "ftp://panel.example.com",
    "https://u:p@panel.example.com",
    "https://panel.example.com?x=1",
    "https://panel.example.com#fragment",
  ]) {
    assert.equal(
      buildAgentDeployCommand({
        agentId: "node-a",
        secret: "s",
        settings: { ...settings, apiUrl },
      }).kind,
      "invalid"
    )
  }
  assert.equal(
    buildAgentDeployCommand({
      agentId: "node-a",
      secret: "s",
      settings: { ...settings, rpcUrl: "grpc://[::1]:9001" },
    }).kind,
    "ready"
  )
  for (const dockerImage of [
    "",
    "--privileged",
    "panel latest",
    "panel\nlatest",
  ]) {
    assert.equal(
      buildAgentDeployCommand({
        agentId: "node-a",
        secret: "s",
        settings: { ...settings, method: "docker", dockerImage },
      }).kind,
      "invalid"
    )
  }
  assert.equal(
    buildAgentDeployCommand({
      agentId: "node-a",
      secret: "s",
      settings: { ...settings, binaryUrl: "" },
    }).kind,
    "invalid"
  )
})

test("WebSocket shortcut preserves the API prefix and its TLS scheme, never the gRPC port", () => {
  assert.equal(
    getAgentWebSocketURL("https://panel.example.com/panel"),
    "wss://panel.example.com/panel/api/v2/wsgrpc"
  )
  assert.equal(
    getAgentWebSocketURL("http://127.0.0.1:9000/panel"),
    "ws://127.0.0.1:9000/panel/api/v2/wsgrpc"
  )
  assert.equal(
    getAgentWebSocketURL("https://[::1]:9443"),
    "wss://[::1]:9443/api/v2/wsgrpc"
  )
  for (const invalid of [
    "",
    "grpc://panel.example.com:9001",
    "https://u:p@panel.example.com",
    "https://panel.example.com?token=x",
    "http://panel.\nexample.com",
  ])
    assert.equal(getAgentWebSocketURL(invalid), undefined)
})

test("joining a node runs with the restricted token instead of a pre-created identity", () => {
  const dir = mkdtempSync(join(tmpdir(), "frpp-join-"))
  try {
    const capture = join(dir, "capture.json")
    const binary = join(dir, "frp-panel")
    const token = "token' $(touch injected)"
    writeFileSync(
      binary,
      `#!/usr/bin/env node\nrequire('fs').writeFileSync(process.env.CAPTURE, JSON.stringify(process.argv.slice(2)));\n`,
      { mode: 0o700 }
    )
    const result = buildAgentDeployCommand({
      joinToken: token,
      settings: { ...settings, method: "run", binaryPath: binary },
    })
    assert.equal(result.kind, "ready")
    if (result.kind !== "ready") throw Error("invalid fixture")
    execFileSync("sh", ["-c", result.command], {
      cwd: dir,
      env: { ...process.env, CAPTURE: capture },
    })
    assert.deepEqual(JSON.parse(readFileSync(capture, "utf8")), [
      "agent",
      "--join-token",
      token,
      "--api-url",
      settings.apiUrl,
      "--rpc-url",
      settings.rpcUrl,
    ])
    assert.ok(!result.maskedCommand.includes(token))
    assert.equal(existsSync(join(dir, "injected")), false)
  } finally {
    rmSync(dir, { recursive: true, force: true })
  }
})

test("service installation uses the chosen binary, persists TLS and passes literal Agent arguments", () => {
  const dir = mkdtempSync(join(tmpdir(), "frpp-install-"))
  try {
    const capture = join(dir, "capture.jsonl")
    const recorder = join(dir, "binary")
    writeFileSync(
      recorder,
      `#!/usr/bin/env node\nrequire('fs').appendFileSync(process.env.CAPTURE,JSON.stringify({args:process.argv.slice(2),cwd:process.cwd()})+'\\n');\n`,
      { mode: 0o700 }
    )
    writeFileSync(
      join(dir, "curl"),
      `#!/usr/bin/env node\nconst a=process.argv.slice(2);require('fs').copyFileSync(process.env.STUB_BINARY,a[a.indexOf('--output')+1]);\n`,
      { mode: 0o700 }
    )
    writeFileSync(join(dir, "sudo"), '#!/bin/sh\nexec "$@"\n', { mode: 0o700 })
    const result = buildAgentInstallCommand({
      agentId: "node-a",
      secret: "literal' $secret",
      settings: { ...settings, tlsRPC: false, tlsSkipVerify: true },
    })
    assert.equal(result.kind, "ready")
    if (result.kind !== "ready") throw Error("invalid fixture")
    execFileSync("sh", ["-c", result.command], {
      cwd: dir,
      env: {
        ...process.env,
        PATH: dir + delimiter + process.env.PATH,
        CAPTURE: capture,
        STUB_BINARY: recorder,
      },
    })
    const calls = readFileSync(capture, "utf8")
      .trim()
      .split("\n")
      .map((line) => JSON.parse(line))
    assert.deepEqual(calls[0].args, [
      "install",
      "agent",
      "--id",
      "node-a",
      "--secret",
      "literal' $secret",
      "--api-url",
      settings.apiUrl,
      "--rpc-url",
      settings.rpcUrl,
    ])
    assert.deepEqual(calls[1].args, ["start", "agent"])
    const env = readFileSync(join(calls[0].cwd, ".env"), "utf8")
    assert.match(env, /AGENT_TLS_RPC=false/)
    assert.match(env, /AGENT_TLS_INSECURE_SKIP_VERIFY=true/)
    assert.ok(!result.maskedCommand.includes("literal"))
    assert.equal(existsSync(join(dir, "injected")), false)
  } finally {
    rmSync(dir, { recursive: true, force: true })
  }
})

test("release downloads and environment export use current Agent identity", () => {
  assert.equal(
    agentReleaseURL("windows", "arm64", "v2.0.0"),
    "https://github.com/VaalaCat/frp-panel/releases/download/v2.0.0/frp-panel-windows-arm64.exe"
  )
  assert.equal(
    agentReleaseURL("linux", "amd64", "latest", "https://mirror.example.com/"),
    "https://mirror.example.com/https://github.com/VaalaCat/frp-panel/releases/latest/download/frp-panel-linux-amd64"
  )
  const env = buildAgentEnvFile({
    agentId: "node-a",
    secret: 'a"$b\\c',
    settings,
  })
  assert.match(env, /AGENT_ID="node-a"/)
  assert.match(env, /AGENT_SECRET="a\\"\\\$b\\\\c"/)
  assert.match(
    env,
    /AGENT_RPC_URL="wss:\/\/panel.example.com\/panel\/api\/v2\/wsgrpc"/
  )
  assert.ok(!env.includes("CLIENT_ID"))
})

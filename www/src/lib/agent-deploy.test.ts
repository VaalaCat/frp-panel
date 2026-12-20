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
import { load } from "js-yaml"
import {
  buildAgentDeployCommand,
  buildAgentSidecar,
  getAgentConnectionDefaults,
  getAgentWebSocketURL,
} from "./agent-deploy"
import {
  buildAgentInstallCommand,
  buildAgentEnvFile,
  agentReleaseURL,
  resolveAgentReleaseTag,
} from "./agent-install"
import type { AgentDeploySettings } from "./agent-deploy"

test("release downloads follow platform defaults until the user chooses a tag", () => {
  assert.equal(resolveAgentReleaseTag(undefined), "alpha")
  assert.equal(resolveAgentReleaseTag("v0.2.0"), "v0.2.0")
  assert.equal(resolveAgentReleaseTag("v0.2.0", "latest"), "latest")
  assert.equal(resolveAgentReleaseTag("v0.3.0", "v0.2.0"), "v0.2.0")
  assert.equal(resolveAgentReleaseTag("v0.3.0", ""), "v0.3.0")
  assert.match(agentReleaseURL("linux", "amd64"), /\/download\/alpha\//)
})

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
      assert.ok(!observed.args.includes("--rpc-url"))
      if (method === "binary") {
        assert.equal(observed.args[0], "agent")
        assert.ok(!observed.args.includes("--tls-rpc"))
        assert.ok(!observed.args.includes("--tls-insecure-skip-verify"))
      } else {
        assert.ok(observed.args.includes("host"))
        assert.ok(observed.args.includes("unless-stopped"))
        assert.ok(observed.args.includes("frpp-agent-v02-node-a"))
        assert.ok(!observed.args.some((arg) => arg.startsWith("AGENT_TLS_")))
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
        "--tls-insecure-skip-verify",
      ],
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
  assert.ok(!windows.command.includes("AGENT_TLS_RPC"))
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
      assert.ok(command.command.includes("--tls-insecure-skip-verify"))
      assert.ok(
        command.command.includes("& '.\\frp-panel-windows-arm64.exe' agent")
      )
    } else {
      assert.ok(command.command.includes("--tls-insecure-skip-verify"))
      assert.ok(!command.command.includes("--tls-rpc"))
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
    ])
    assert.ok(!result.maskedCommand.includes(token))
    assert.equal(existsSync(join(dir, "injected")), false)
  } finally {
    rmSync(dir, { recursive: true, force: true })
  }
})

test("join commands quote the node name and set the temporary flag on each OS", () => {
  for (const system of ["linux", "darwin", "windows"] as const) {
    const result = buildAgentDeployCommand({
      settings: { ...settings, method: "run", system },
      joinToken: "frpp_test",
      name: "service's node",
      ephemeral: true,
    })
    assert.equal(result.kind, "ready")
    assert.ok(
      result.command.includes(
        system === "windows"
          ? "--name 'service''s node'"
          : `--name 'service'"'"'s node'`
      )
    )
    assert.ok(result.command.includes(" --ephemeral "))
    assert.ok(!result.maskedCommand.includes("frpp_test"))
  }
})

test("sidecar YAML preserves string values and independent identity options", () => {
  const grpc = {
    ...settings,
    rpcUrl: "grpc://panel.example.com:9001",
    tlsRPC: false,
    tlsSkipVerify: true,
  }
  const joinToken = 'frpp_"token\\\n'
  for (const [name, ephemeral] of [
    ["true: # $(name)", false],
    [undefined, true],
    ["true", true],
  ] as const) {
    const result = buildAgentSidecar({
      settings: grpc,
      joinToken,
      name,
      ephemeral,
    })
    assert.equal(result.kind, "ready")
    const expected = (token: string) => [
      {
        name: "frpp-agent",
        image: grpc.dockerImage,
        args: ["agent"],
        env: [
          { name: "FRPP_TOKEN", value: token },
          { name: "AGENT_API_URL", value: grpc.apiUrl },
          { name: "AGENT_RPC_URL", value: grpc.rpcUrl },
          ...(name
            ? [
                {
                  name: "AGENT_NAME",
                  value: name.replace("$(name)", () => "$$(name)"),
                },
              ]
            : []),
          ...(ephemeral ? [{ name: "AGENT_EPHEMERAL", value: "true" }] : []),
          { name: "AGENT_TLS_RPC", value: "false" },
          { name: "AGENT_TLS_INSECURE_SKIP_VERIFY", value: "true" },
        ],
      },
    ]
    assert.deepEqual(load(result.command), expected(joinToken))
    assert.deepEqual(load(result.maskedCommand), expected("••••••••"))
  }
  assert.deepEqual(
    buildAgentSidecar({
      settings: { ...grpc, dockerImage: "" },
      joinToken,
      ephemeral: false,
    }),
    {
      kind: "invalid",
      issues: { dockerImage: "required" },
    }
  )
})

test("service install passes literal arguments and parses in sh and fish", () => {
  const dir = mkdtempSync(join(tmpdir(), "frpp-install-"))
  try {
    const capture = join(dir, "capture.jsonl")
    writeFileSync(
      join(dir, "sudo"),
      `#!/usr/bin/env node
require('fs').appendFileSync(process.env.CAPTURE,JSON.stringify(process.argv.slice(2))+'\\n');
`,
      { mode: 0o700 }
    )
    const secret = "literal' $secret \\path"
    const result = buildAgentInstallCommand({
      agentId: "node-a",
      secret,
      settings: { ...settings, tlsSkipVerify: true },
    })
    assert.equal(result.kind, "ready")
    if (result.kind !== "ready") throw Error("invalid fixture")
    execFileSync("sh", ["-n"], { input: result.command })
    for (const shell of ["sh", "fish"] as const) {
      if (shell === "fish") {
        // CI 未预装 fish 时继续执行 POSIX 验证。
        try {
          execFileSync(shell, ["--version"])
        } catch (error) {
          if ((error as NodeJS.ErrnoException).code === "ENOENT") continue
          throw error
        }
        execFileSync(shell, [
          "--no-config",
          "--no-execute",
          "-c",
          result.command,
        ])
      }
      rmSync(capture, { force: true })
      execFileSync(shell, ["-c", result.command], {
        cwd: dir,
        env: {
          ...process.env,
          PATH: dir + delimiter + process.env.PATH,
          CAPTURE: capture,
        },
      })
      const calls = readFileSync(capture, "utf8")
        .trim()
        .split("\n")
        .map((line) => JSON.parse(line))
      assert.deepEqual(calls, [
        ["mkdir", "-p", "/usr/local/bin"],
        [
          "curl",
          "-fSL",
          settings.binaryUrl,
          "-o",
          "/usr/local/bin/frp-panel.new",
        ],
        ["chmod", "755", "/usr/local/bin/frp-panel.new"],
        [
          "mv",
          "-f",
          "/usr/local/bin/frp-panel.new",
          "/usr/local/bin/frp-panel",
        ],
        [
          "/usr/local/bin/frp-panel",
          "install",
          "agent",
          "--id",
          "node-a",
          "--secret",
          secret,
          "--api-url",
          settings.apiUrl,
          "--tls-insecure-skip-verify",
        ],
        ["/usr/local/bin/frp-panel", "start", "agent"],
      ])
    }
    assert.doesNotMatch(result.command, /printf|\btee\b|chmod 600|\(cd/)
    assert.ok(!result.maskedCommand.includes("literal"))
  } finally {
    rmSync(dir, { recursive: true, force: true })
  }
})

test("HTTP defaults select native TLS and overrides retain their value", () => {
  const apiUrl = "http://panel.example.com:9881"
  const rpcUrl = "grpc://panel.example.com:9882"
  const defaults = getAgentConnectionDefaults(apiUrl, {
    advertisedRPCURL: rpcUrl,
  })
  assert.equal(defaults.transport, "grpc")
  assert.equal(defaults.rpcUrl, rpcUrl)
  assert.equal(defaults.tlsRPC, true)
  assert.equal(defaults.tlsSkipVerify, true)
  const https = getAgentConnectionDefaults(settings.apiUrl)
  assert.equal(https.transport, "websocket")
  assert.equal(https.rpcUrl, settings.rpcUrl)
  assert.equal(https.tlsSkipVerify, false)
  assert.equal(
    getAgentConnectionDefaults(settings.apiUrl, {
      preferredRPCURL: rpcUrl,
    }).rpcUrl,
    rpcUrl
  )
  assert.equal(
    getAgentConnectionDefaults(apiUrl, {
      preferredRPCURL: settings.rpcUrl,
    }).rpcUrl,
    settings.rpcUrl
  )
  const result = buildAgentInstallCommand({
    agentId: "node-a",
    secret: "secret",
    settings: { ...settings, ...defaults, apiUrl, rpcUrl },
  })
  assert.equal(result.kind, "ready")
  if (result.kind !== "ready") return
  assert.match(
    result.command,
    /--rpc-url 'grpc:\/\/panel.example.com:9882' --tls-rpc --tls-insecure-skip-verify/
  )

  const customRPC = "wss://custom.example.com/control"
  for (const overrides of [
    { rpcUrl: customRPC, tlsRPC: true, tlsSkipVerify: false },
    { rpcUrl, tlsRPC: false, tlsSkipVerify: false },
  ]) {
    const changed = buildAgentInstallCommand({
      agentId: "node-a",
      secret: "secret",
      settings: { ...settings, apiUrl, ...overrides },
    })
    assert.equal(changed.kind, "ready")
    if (changed.kind !== "ready") return
    assert.ok(changed.command.includes(`--rpc-url '${overrides.rpcUrl}'`))
    assert.equal(changed.command.includes("--tls-rpc=false"), !overrides.tlsRPC)
    assert.ok(!changed.command.includes("--tls-insecure-skip-verify"))
  }
})

test("Windows service install stops old process and stages the executable", () => {
  const result = buildAgentInstallCommand({
    agentId: "node-a",
    secret: "quoted' secret",
    settings: { ...settings, system: "windows" },
  })
  assert.equal(result.kind, "ready")
  if (result.kind !== "ready") return
  assert.match(result.command, /Join-Path \$env:ProgramData 'frpp-agent-v02'/)
  assert.match(
    result.command,
    /Invoke-WebRequest[\s\S]*stop agent[\s\S]*Move-Item[\s\S]*install agent[\s\S]*start agent/
  )
  assert.match(result.command, /-OutFile "\$frppBinary.new"/)
  assert.match(result.command, /--secret 'quoted'' secret'/)
  assert.doesNotMatch(
    result.command,
    /WriteAllText|\.env|frpp-agent-v02-node-a|--rpc-url|--tls-/
  )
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

test("same-origin WSS service installation uses only identity and API flags", () => {
  const result = buildAgentInstallCommand({
    agentId: "node-a",
    secret: "secret",
    settings,
  })
  assert.equal(result.kind, "ready")
  if (result.kind !== "ready") return
  assert.match(
    result.command,
    /install agent --id 'node-a' --secret 'secret' --api-url 'https:\/\/panel.example.com\/panel' &&/
  )
  assert.doesNotMatch(result.command, /--rpc-url|--tls-|printf|\(cd/)
})

test("RPC defaults share IPv6, advertised WS and API override rules", () => {
  const advertisedRPCURL = "wss://proxy.example/custom"
  const settings = {
    advertisedRPCURL,
    masterRPCHost: "::1",
    masterRPCPort: 9882,
  }
  assert.equal(
    getAgentConnectionDefaults("http://panel.example", settings).rpcUrl,
    "grpc://[::1]:9882"
  )
  assert.equal(
    getAgentConnectionDefaults("https://panel.example", settings).rpcUrl,
    advertisedRPCURL
  )
  assert.equal(
    getAgentConnectionDefaults("https://new.example/prefix", {
      ...settings,
      apiOverridden: true,
    }).rpcUrl,
    "wss://new.example/prefix/api/v2/wsgrpc"
  )
  assert.equal(
    getAgentConnectionDefaults("https://panel.example", {
      ...settings,
      advertisedRPCURL: "ws://proxy.example/custom",
    }).rpcUrl,
    "wss://panel.example/api/v2/wsgrpc"
  )
})

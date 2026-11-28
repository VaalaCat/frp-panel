import { readdir, mkdir, rm } from "node:fs/promises"
import { spawnSync } from "node:child_process"
import { fileURLToPath } from "node:url"

const root = new URL("../", import.meta.url)
const idl = fileURLToPath(new URL("../../idl/", import.meta.url))
const output = fileURLToPath(new URL("../src/lib/pb/", import.meta.url))
const files = (await readdir(idl))
  .filter(
    (name) => name === "common.proto" || /^(api_|types_).*\.proto$/.test(name)
  )
  .sort()
await mkdir(output, { recursive: true })
// 目录只包含生成物，删除失效协议对应的文件。
for (const name of await readdir(output))
  if (name.endsWith(".ts"))
    await rm(new URL(`../src/lib/pb/${name}`, import.meta.url))
const result = spawnSync(
  "protoc",
  [
    `--plugin=protoc-gen-ts=${fileURLToPath(new URL("node_modules/.bin/protoc-gen-ts", root))}`,
    `--proto_path=${idl}`,
    `--ts_out=${output}`,
    "--ts_opt=long_type_bigint,generate_dependencies,ts_nocheck",
    ...files,
  ],
  { cwd: idl, stdio: "inherit" }
)
if (result.error) throw result.error
process.exitCode = result.status ?? 1

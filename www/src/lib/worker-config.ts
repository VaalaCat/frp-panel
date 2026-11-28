import { Worker } from "./pb/common"
// 创建默认值对应 defs/const.go；未启用自定义模板时交由后端赋值。
export const workerDefaultCode =
  'export default {\n  async fetch(req, env) {\n    try {\n\t\tlet resp = new Response("worker: " + req.url + " is online! -- " + new Date())\n\t\treturn resp\n\t} catch(e) {\n\t\treturn new Response(e.stack, { status: 500 })\n\t}\n  }\n};'
export const workerDefaultTemplate = `using Workerd = import "/workerd/workerd.capnp";

const config :Workerd.Config = (
  services = [
    (name = "{{.WorkerId}}", worker = .v{{.WorkerId}}Worker),
  ],

  sockets = [
    (
      name = "{{.WorkerId}}",
      address = "{{.Socket.Address}}",
      http=(),
      service="{{.WorkerId}}"
    ),
  ]
);

const v{{.WorkerId}}Worker :Workerd.Worker = (
  modules = [
    (name = "{{.CodeEntry}}", esModule = embed "src/{{.CodeEntry}}"),
  ],
  compatibilityDate = "2023-04-03",
);`
export function workerDraftValid(worker: Worker, creation = false) {
  return (
    !!worker.name?.trim() &&
    !!worker.code?.trim() &&
    worker.agentIds.length > 0 &&
    (!creation || /^[^/\\]+\.js$/.test(worker.codeEntry ?? "")) &&
    (creation
      ? worker.configTemplate === undefined || !!worker.configTemplate.trim()
      : !!worker.configTemplate?.trim()) &&
    (creation || !!worker.socket?.address?.trim())
  )
}
// Worker 发布表单里服务的默认名称：跟着所选协议（http / tcp）。
export function workerServiceName(
  workerName: string | undefined,
  protocol: string
) {
  return `${workerName ?? ""}-${protocol}`
}

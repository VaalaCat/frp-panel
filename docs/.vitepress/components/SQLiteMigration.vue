<script setup lang="ts">
import { computed, onBeforeUnmount, ref, shallowRef } from 'vue'
import { MAX_BYTES, type ConversionResult, type Issue } from '../migration/convert'
import target from '../migration/target-schema.json'

const props=withDefaults(defineProps<{locale?:'zh'|'en'}>(),{locale:'zh'})
const zh=computed(()=>props.locale==='zh')
const copy=computed(()=>zh.value ? {
  heading:'生成新版数据库',local:'文件仅在浏览器内处理，不上传',choose:'选择旧 SQLite 文件',hint:'单文件一致性备份 · 最大 64 MiB',busy:'正在读取旧库…',loading:'正在加载本地转换工具…',converting:'正在转换并检查数据库…',success:'转换完成，可以下载新版数据库。',failed:'转换未完成，没有生成可下载的数据库。',cancel:'取消转换',cancelled:'已取消，可重新选择文件。',large:'文件超过 64 MiB，请缩减历史数据后重新备份。',loadError:'无法加载转换工具。请刷新页面或检查静态资源部署后重试。',fileError:'无法读取所选文件，请重新选择。',download:'下载新版 .db',report:'下载迁移报告',upgrades:'下载 Agent 升级清单（含密钥）',sensitive:'新数据库和升级清单包含凭据，请妥善保管。报告不包含密码或密钥。',warning:'迁移提醒',errors:'需要处理的问题',details:'全部迁移数量',target:'目标',counts:{users:'账户',agents:'Agent',frp_clients:'FRPC',frp_servers:'FRPS',frp_client_proxies:'代理',wireguards:'WG 成员'}
} : {
  heading:'Generate a new database',local:'Processed in your browser; no file upload',choose:'Select legacy SQLite file',hint:'Consistent single-file backup · up to 64 MiB',busy:'Reading the legacy database…',loading:'Loading the local converter…',converting:'Converting and checking the database…',success:'Conversion complete. Your new database is ready.',failed:'Conversion failed. No downloadable database was generated.',cancel:'Cancel conversion',cancelled:'Cancelled. Select a file to try again.',large:'File exceeds 64 MiB. Reduce historical data and create a new backup.',loadError:'Unable to load the converter. Refresh or check the static site deployment and try again.',fileError:'Unable to read the selected file. Please select it again.',download:'Download new .db',report:'Download migration report',upgrades:'Download Agent upgrade list (contains secrets)',sensitive:'The new database and upgrade list contain credentials. Store them securely. The report contains no passwords or keys.',warning:'Migration notices',errors:'Issues to resolve',details:'All migration counts',target:'Target',counts:{users:'Accounts',agents:'Agents',frp_clients:'FRPC',frp_servers:'FRPS',frp_client_proxies:'Proxies',wireguards:'WG members'}
})
const noticeText: Record<string,string>={
  'shared-frps':'共享 FRPS 迁移后只接受创建者认证。该 Client 保留原归属和连接配置，移除正式服务器关联；其他账户的连接会被拒绝。',
  'auth-plugin':'旧版平台登录插件已替换为新版平台认证，仅接受 FRPS 创建者。其他插件保留。',
  'default-owner':'无创建者的默认服务器已分配给第一个有效管理员。',
  'empty-server':'该 Server 没有 FRPS 配置，也没有 Client 引用，已转为空 Agent 节点，保留原归属和密钥，不创建 FRPS 实例。',
  'missing-worker-binding':'绑定的 Worker 已不存在，已跳过这条失效部署关系。现存 Worker 的部署关系正常保留。',
  'missing-server-client':'关联的 Server 已不存在，已跳过该 FRPC 配置及其代理、Visitor；对应根 Agent 节点和其他业务关系保留。',
  'missing-wireguard-endpoint':'关联的 WireGuard 已不存在，已跳过该连接地址；对应 Agent 节点和其他有效组网资源保留。',
  'raw-server':'服务器的未知字段已完整保留，使用原文 JSON 模式。',
  'wg-link-state':'旧链路两个方向的启停状态不一致，已保留原值。该网络暂时无法下发到 Agent，需要在新版 WireGuard 页面保存该链路对，使两侧启停状态一致。',
}
function issueText(issue: Issue) { return zh.value && noticeText[issue.code] ? noticeText[issue.code] : issue.message }
const result=shallowRef<ConversionResult>()
const filename=ref(''), stage=ref(''), failure=ref(''), busy=ref(false)
const downloads=ref<{database?:string;report?:string;upgrades?:string}>({})
let worker: Worker|undefined, generation=0
function release() {
  generation++; worker?.terminate(); worker=undefined
  for (const url of Object.values(downloads.value)) if (url) URL.revokeObjectURL(url)
  downloads.value={}; result.value=undefined; busy.value=false
}
function cancel() { release(); stage.value=copy.value.cancelled; failure.value='' }
function url(content: Uint8Array|string, type: string) {
  return URL.createObjectURL(new Blob([typeof content==='string'?content:new Uint8Array(content)],{type}))
}
async function selectFile(event: Event) {
  const input=event.target as HTMLInputElement
  const file=input.files?.[0]
  input.value=''
  release(); failure.value=''; stage.value=''; filename.value=file?.name ?? ''
  if (!file) return
  if (file.size>MAX_BYTES) {failure.value=copy.value.large; return}
  busy.value=true; stage.value=copy.value.busy
  const job=generation
  let bytes: ArrayBuffer
  try { bytes=await file.arrayBuffer() }
  catch { if (job===generation) {busy.value=false; failure.value=copy.value.fileError}; return }
  if (job!==generation) return
  try { worker=new Worker(new URL('../migration/worker.ts',import.meta.url),{type:'module'}) }
  catch {busy.value=false; failure.value=copy.value.loadError; return}
  const active=worker
  active.onerror=()=>{ if (job===generation) {active.terminate(); busy.value=false; failure.value=copy.value.loadError} }
  active.onmessage=({data})=>{
    if (job!==generation) return
    if (data.type==='progress') { stage.value=data.stage==='loading'?copy.value.loading:copy.value.converting; return }
    active.terminate(); worker=undefined; busy.value=false
    if (data.type==='error') {failure.value=copy.value.loadError; return}
    result.value=data.result
    stage.value=data.result.database?copy.value.success:copy.value.failed
    downloads.value.report=url(JSON.stringify(data.result.report,null,2),'application/json')
    if (data.result.database && !data.result.report.errors.length) {
      downloads.value.database=url(data.result.database,'application/vnd.sqlite3')
      downloads.value.upgrades=url(JSON.stringify({target,nodes:data.result.nodeUpgrades},null,2),'application/json')
    }
  }
  active.postMessage({bytes},[bytes])
}
onBeforeUnmount(release)
</script>

<template>
  <section class="migration-tool" :aria-busy="busy" aria-labelledby="migration-heading">
    <div class="tool-heading">
      <h2 id="migration-heading">{{copy.heading}}</h2>
      <span class="local-note">{{copy.local}}</span>
    </div>
    <p class="target-note">{{copy.target}}: {{target.target}} · {{target.source_commit.slice(0,7)}}<span v-if="target.source_dirty"> + workspace schema</span></p>
    <div class="file-picker">
      <label for="migration-file">{{copy.choose}}</label>
      <input id="migration-file" type="file" accept=".db,.sqlite,.sqlite3,application/vnd.sqlite3" @change="selectFile" aria-describedby="migration-file-hint" />
      <small id="migration-file-hint">{{copy.hint}}</small>
      <p v-if="filename" class="filename">{{filename}}</p>
    </div>
    <div class="status" role="status" aria-live="polite">
      <p v-if="failure" class="error">{{failure}}</p>
      <p v-else-if="stage">{{stage}}</p>
      <button v-if="busy" type="button" @click="cancel">{{copy.cancel}}</button>
    </div>
    <template v-if="result">
      <div v-if="result.report.errors.length" class="issues error" role="alert">
        <strong>{{copy.errors}}</strong>
        <ul><li v-for="(issue,index) in result.report.errors" :key="index"><code>{{issue.path}}</code> — {{issueText(issue)}}</li></ul>
      </div>
      <template v-else>
        <dl class="counts">
          <div v-for="(label,key) in copy.counts" :key="key"><dt>{{label}}</dt><dd>{{result.report.counts[key] ?? 0}}</dd></div>
        </dl>
        <div v-if="result.report.warnings.length" class="issues warning">
          <strong>{{copy.warning}}</strong>
          <ul><li v-for="(issue,index) in result.report.warnings" :key="index"><code>{{issue.path}}</code> — {{issueText(issue)}}</li></ul>
        </div>
        <details><summary>{{copy.details}}</summary><dl class="all-counts"><div v-for="(count,table) in result.report.counts" :key="table"><dt>{{table}}</dt><dd>{{count}}</dd></div></dl></details>
      </template>
      <div class="downloads">
        <a v-if="downloads.database" class="primary" :href="downloads.database" download="frp-panel-v2.db">{{copy.download}}</a>
        <a v-if="downloads.report" :href="downloads.report" download="migration-report.json">{{copy.report}}</a>
        <a v-if="downloads.upgrades" :href="downloads.upgrades" download="agent-upgrades-sensitive.json">{{copy.upgrades}}</a>
      </div>
      <p v-if="downloads.database" class="sensitive">{{copy.sensitive}}</p>
    </template>
  </section>
</template>

<style scoped>
.migration-tool { margin: 24px 0; padding: 24px; border: 1px solid var(--vp-c-divider); border-radius: 8px; background: var(--vp-c-bg-soft); }
.tool-heading h2 { border: 0; margin: 0 0 8px; padding: 0; font-size: 22px; }
.local-note,.target-note,.file-picker small,.sensitive { color: var(--vp-c-text-2); font-size: 13px; }
.target-note { overflow-wrap: anywhere; margin: 8px 0 20px; }
.file-picker { display: grid; gap: 8px; }
.file-picker label { font-weight: 600; }
.file-picker input { width: 100%; color: var(--vp-c-text-1); font: inherit; }
.file-picker input::file-selector-button,.status button { padding: 8px 12px; margin-right: 12px; border: 1px solid var(--vp-c-divider); border-radius: 4px; background: var(--vp-c-bg); color: var(--vp-c-text-1); cursor: pointer; font: inherit; }
.filename { margin: 0; font-size: 13px; overflow-wrap: anywhere; }
.status p { margin: 16px 0; font-weight: 500; }
.counts { display: grid; grid-template-columns: repeat(3,minmax(0,1fr)); gap: 16px; padding: 16px 0; border-block: 1px solid var(--vp-c-divider); }
.counts dt { color: var(--vp-c-text-2); font-size: 13px; }
.counts dd { margin: 4px 0 0; font-size: 24px; font-weight: 600; font-variant-numeric: tabular-nums; }
.issues { margin: 20px 0; padding: 16px; border-radius: 4px; overflow-wrap: anywhere; }
.issues ul { margin-bottom: 0; padding-left: 20px; }
.issues li { font-size: 14px; }
.warning { background: var(--vp-c-warning-soft); }
.error { color: var(--vp-c-danger-1); }
.issues.error { background: var(--vp-c-danger-soft); }
.all-counts > div { display: flex; justify-content: space-between; gap: 12px; font-size: 13px; }
.all-counts dd { margin: 0; }
details { margin: 16px 0; }
summary { cursor: pointer; }
.downloads { display: flex; flex-wrap: wrap; gap: 12px; margin-top: 24px; }
.downloads a { display: inline-block; padding: 8px 14px; border: 1px solid var(--vp-c-divider); border-radius: 4px; font-size: 14px; text-decoration: none; }
.downloads .primary { background: var(--vp-c-brand-1); border-color: var(--vp-c-brand-1); color: var(--vp-c-white); }
.downloads a:hover,.status button:hover { border-color: var(--vp-c-brand-1); }
:is(a,button,input,summary):focus-visible { outline: 2px solid var(--vp-c-brand-1); outline-offset: 3px; }
.sensitive { margin: 12px 0 0; }
@media (max-width: 480px) { .migration-tool { padding: 16px; } .counts { grid-template-columns: repeat(2,minmax(0,1fr)); } .downloads { flex-direction: column; } .downloads a { text-align: center; } }
</style>

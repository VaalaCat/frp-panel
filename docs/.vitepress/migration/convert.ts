import type { SqlValue } from 'sql.js'
import fields from './frp-fields.json'
import target from './target-schema.json'

export type Row = Record<string, SqlValue>
export type Issue = { code: string; path: string; message: string }
export type NodeUpgrade = { legacyID: string; agentID: string; role: 'client' | 'server'; secret: string }
export type ConversionReport = {
  target: typeof target; counts: Record<string, number>; excluded: Record<string, number>
  warnings: Issue[]; errors: Issue[]; idMappings: { kind: string; oldID: string; newID: string }[]
}
export type ConversionResult = { database?: Uint8Array; report: ConversionReport; nodeUpgrades: NodeUpgrade[] }
export const MAX_BYTES = 64 * 1024 * 1024
export const MAX_RECORDS = 100000
export class MigrationError extends Error {
  constructor(public code: string, public path: string, message: string) { super(message) }
}
export function reject(path: string, message: string, code = 'invalid-data'): never { throw new MigrationError(code,path,message) }
export function emptyReport(): ConversionReport {
  return { target, counts: {}, excluded: {}, warnings: [], errors: [], idMappings: [] }
}

const decoder = new TextDecoder('utf-8', { fatal: true })
const encoder = new TextEncoder()
export function text(value: SqlValue, path: string, required = false): string {
  let result: string
  try { result = value === null ? '' : value instanceof Uint8Array ? decoder.decode(value) : typeof value === 'string' ? value : reject(path,'Expected text.') }
  catch { return reject(path,'Expected valid UTF-8 text.') }
  if (required && !result.trim()) reject(path,'Required value is empty.')
  if (result.includes('\0')) reject(path,'Text contains a NUL character.')
  return result
}
function integer(value: SqlValue, path: string, min = 0, max = Number.MAX_SAFE_INTEGER): number {
  if (typeof value !== 'number' || !Number.isSafeInteger(value) || value < min || value > max) reject(path,'Invalid or unsafe integer.')
  return value
}
function boolean(value: SqlValue, path: string): number { return integer(value ?? 0,path,0,1) }
export function json(value: SqlValue, path: string, fallback?: unknown): any {
  const content = text(value,path)
  if (!content && fallback !== undefined) return structuredClone(fallback)
  let parsed: any
  try { parsed = JSON.parse(content) } catch { return reject(path,'Configuration must be valid JSON; external configuration files cannot be recovered.','unsupported-config') }
  let nodes = 0
  const visit = (v: any, depth: number) => {
    if (++nodes > 1000000 || depth > 64) reject(path,'JSON complexity limit exceeded.','limit')
    if (typeof v === 'number' && (!Number.isFinite(v) || (Number.isInteger(v) && !Number.isSafeInteger(v)))) reject(path,'JSON contains an unsafe number.')
    if (v && typeof v === 'object') for (const [k,child] of Object.entries(v)) {
      if (['__proto__','constructor','prototype'].includes(k)) reject(path,'Unsafe JSON member.')
      visit(child,depth+1)
    }
  }
  visit(parsed,0)
  return parsed
}
function object(v: any, path: string): Record<string, any> {
  if (!v || typeof v !== 'object' || Array.isArray(v)) reject(path,'Expected a JSON object.')
  return v
}
function array(v: any, path: string): any[] {
  if (!Array.isArray(v)) reject(path,'Expected a JSON array.')
  return v
}
function unknownFields(v: any, shape: any, prefix = ''): string[] {
  if (shape === null || v == null) return []
  if (typeof shape === 'string') {
    if (shape==='bandwidth') {
      const s=typeof v==='string' ? v.trim() : null
      if (s===null || (s!=='' && (!/^[+-]?(\d+(\.\d*)?|\.\d+)([eE][+-]?\d+)?(KB|MB)$/.test(s) || Math.abs(Number(s.slice(0,-2)))>Number.MAX_SAFE_INTEGER/(s.endsWith('MB')?1048576:1024)))) reject(prefix,'Expected an FRP bandwidth quantity such as 1MB.','unsupported-config')
    } else if (shape==='integer') {
      if (typeof v!=='number' || !Number.isSafeInteger(v)) reject(prefix,'Configuration field requires a safe integer.','unsupported-config')
      if (/Port$|\.port$/.test(prefix)) integer(v,prefix,0,65535)
    } else if (typeof v !== shape) reject(prefix,'Configuration field has the wrong value type.','unsupported-config')
    return []
  }
  if (Array.isArray(shape)) {
    if (!Array.isArray(v)) reject(prefix,'Configuration field requires an array.','unsupported-config')
    return v.flatMap((item,i) => unknownFields(item,shape[0],`${prefix}[${i}]`))
  }
  if (typeof v !== 'object' || Array.isArray(v)) reject(prefix,'Configuration field requires an object.','unsupported-config')
  if (Object.hasOwn(shape,'$map')) return Object.entries(v).flatMap(([k,val])=>unknownFields(val,shape.$map,`${prefix}.${k}`))
  return Object.entries(v).flatMap(([k,val]) => Object.hasOwn(shape,k) ? unknownFields(val,shape[k],`${prefix}.${k}`) : [`${prefix}.${k}`])
}
const serialized = (v: unknown) => JSON.stringify(v)
const canonical = (v: unknown) => JSON.stringify(v,(_,value)=>value && typeof value==='object' && !Array.isArray(value) ? Object.fromEntries(Object.keys(value).sort().map(k=>[k,value[k]])) : value)
const blob = (v: unknown) => encoder.encode(serialized(v))
const times = (r: Row) => ({ created_at: r.created_at, updated_at: r.updated_at })
const scope = (r: Row) => ({ tenant_id: r.tenant_id, owner_user_id: r.user_id })
function uuid() { return crypto.randomUUID() }
function name(v: SqlValue, path: string): string {
  const s = text(v,path,true)
  if ([...s].length > 255) reject(path,'Name exceeds 255 characters.')
  return s
}
function uniqueMap(rows: Row[], key: string, path: string): Map<SqlValue,Row> {
  const out = new Map<SqlValue,Row>()
  for (const r of rows) {
    if (out.has(r[key])) reject(path,'Duplicate identity.')
    out.set(r[key],r)
  }
  return out
}
function sameOwner(a: Row, b: Row, path: string) {
  if (a.user_id !== b.user_id || a.tenant_id !== b.tenant_id) reject(path,'Resource ownership or tenant does not match its reference.','ownership')
}
function ref(map: Map<SqlValue,Row>, id: SqlValue, path: string): Row {
  const r = map.get(id)
  if (!r) reject(path,'Referenced active resource is missing.','missing-reference')
  return r
}
function configMember(config: any, path: string, types: string[]) {
  object(config,path); name(config.name,path+'.name')
  if (!types.includes(config.type)) reject(path,'Unsupported FRP member type.','unsupported-config')
  unknownFields(config,(types.length===3 ? fields.visitor : fields.proxy as any)[config.type],path)
  if (config.plugin!=null) {
    const plugin=object(config.plugin,path+'.plugin')
    const shapes=types.length===3 ? fields.visitorPlugin : fields.plugin
    if (!Object.hasOwn(shapes,plugin.type)) reject(path+'.plugin','Unsupported FRP plugin type.','unsupported-config')
    const unknown=unknownFields(plugin,(shapes as any)[plugin.type],path+'.plugin')
    if (types.length===3 && unknown.length) reject(path+'.plugin','Unfamiliar Visitor plugin fields cannot be migrated losslessly.','unsupported-config')
  }
  for (const key of ['localPort','remotePort','bindPort']) if (config[key] !== undefined) integer(config[key],path+'.'+key,0,65535)
}
function connectionURL(value: any, path: string): URL {
  if (typeof value!=='string') reject(path,'Expected a connection URL.')
  const parts=/^(tcp|kcp|quic|websocket|wss):\/\/(\[[0-9a-fA-F:.]+\]|[^:/?#@\s\\]+):([0-9]+)$/.exec(value)
  if (!parts) reject(path,'Connection URL requires a host and port without credentials, path, query or fragment.')
  integer(Number(parts[3]),path+'.port',1,65535)
  try { return new URL(value) } catch { return reject(path,'Invalid FRPS connection URL.') }
}
function prefix(value: SqlValue, path: string) {
  const parts=text(value,path,true).split('/')
  if (parts.length!==2 || !/^\d{1,3}$/.test(parts[1])) reject(path,'Expected a valid IP address and prefix length.')
  const address=parts[0], ipv6=address.includes(':')
  if (ipv6) {
    if (!/^[0-9a-fA-F:.]+$/.test(address)) reject(path,'Invalid IPv6 address.')
    try { new URL(`http://[${address}]/`) } catch { reject(path,'Invalid IPv6 address.') }
  } else if (!/^(0|[1-9]\d{0,2})(\.(0|[1-9]\d{0,2})){3}$/.test(address) || address.split('.').some(n=>Number(n)>255)) reject(path,'Invalid IPv4 address.')
  integer(Number(parts[1]),path+'.prefix',0,ipv6?128:32)
}
function stringArray(value: SqlValue, path: string) {
  const values=array(json(value,path,[]) ?? [],path)
  if (values.some(v=>typeof v!=='string')) reject(path,'Expected an array of strings.')
  return values
}

export function convert(source: Record<string,Row[]>, report: ConversionReport) {
  const tables: Record<string,Row[]> = {}
  const nodeUpgrades: NodeUpgrade[] = []
  let records = 0
  const put = (table: string, row: Row) => {
    if (++records > MAX_RECORDS) reject(table,'Output record limit exceeded.','limit')
    ;(tables[table] ??= []).push(row)
  }
  const warn = (code: string,path: string,message: string) => report.warnings.push({code,path,message})
  const exclude = (path: string,count=1) => { if (count) report.excluded[path]=(report.excluded[path] ?? 0)+count }
  const users = uniqueMap(source.users,'user_id','users')
  const groups = uniqueMap(source.user_groups,'group_id','user_groups')
  const clients = uniqueMap(source.clients,'client_id','clients')
  const servers = uniqueMap(source.servers,'server_id','servers')
  const workers = uniqueMap(source.workers,'id','workers')
  const networks = uniqueMap(source.networks,'id','networks')
  const wireguards = uniqueMap(source.wireguards,'id','wireguards')
  const endpoints = uniqueMap(source.endpoints,'id','endpoints')
  const owner = (r: Row, path: string) => {
    integer(r.tenant_id,path+'.tenant_id')
    const user = ref(users,r.user_id,path+'.user_id')
    if (user.tenant_id !== r.tenant_id) reject(path,'Owner is in another tenant.','ownership')
    return user
  }
  const usernames = new Set<string>(), emails = new Set<string>()
  for (const r of source.users) {
    integer(r.user_id,'users.user_id',1); integer(r.tenant_id,'users.tenant_id')
    const username=name(r.user_name,'users.user_name'), email=text(r.email,'users.email',true)
    if (usernames.has(username) || emails.has(email)) reject('users','Duplicate username or email.')
    usernames.add(username); emails.add(email)
    if (!/^\$2[aby]\$\d{2}\$[./A-Za-z0-9]{53}$/.test(text(r.password,'users.password'))) reject('users.password','Expected a bcrypt password hash.')
    if (!['admin','normal'].includes(text(r.role,'users.role'))) reject('users.role','Unsupported user role.')
    integer(r.status,'users.status',0,2)
    put('users',r)
  }
  if (!source.users.length) reject('users','No active accounts found.')
  for (const r of source.user_groups) { name(r.group_id,'groups.group_id'); name(r.group_name,'groups.group_name'); integer(r.tenant_id,'groups.tenant_id'); put('user_groups',r) }
  for (const r of source.user_group_memberships) {
    const user=ref(users,r.user_user_id,'memberships.user'), group=ref(groups,r.user_group_group_id,'memberships.group')
    if (user.tenant_id!==group.tenant_id) reject('memberships','User and group belong to different tenants.')
    put('user_group_memberships',r)
    put('casbin_rule',{ptype:'g',v0:`user:${user.user_id}`,v1:`group:${group.group_id}`,v2:`tenant:${group.tenant_id}`,v3:'',v4:'',v5:''})
  }
  const agentIDs = new Map<SqlValue,string>(), serverIDs = new Map<SqlValue,string>()
  const assign = (kind: string,oldID: SqlValue) => { const id=uuid(); report.idMappings.push({kind,oldID:String(oldID),newID:id}); return id }
  const addAgent = (r: Row, legacyID: string, role: 'client'|'server') => {
    owner(r,role); const secret=text(r.connect_secret,role+'.secret',true)
    if (secret.length>64) reject(role+'.secret','Agent secret exceeds 64 characters.')
    const agentID=assign('agent',`${role}:${legacyID}`)
    put('agents',{agent_id:agentID,name:name(legacyID,role+'.id'),...scope(r),secret,desired_state:1,version:1,ephemeral:role==='client'?boolean(r.ephemeral,'clients.ephemeral'):0,...times(r),last_seen_at:null})
    nodeUpgrades.push({legacyID,agentID,role,secret})
    return agentID
  }
  for (const r of source.clients) {
    name(r.client_id,'clients.client_id'); owner(r,'clients'); boolean(r.is_shadow,'clients.is_shadow'); boolean(r.stopped,'clients.stopped')
    if (!text(r.origin_client_id,'clients.origin_client_id')) agentIDs.set(r.client_id,addAgent(r,String(r.client_id),'client'))
  }
  const root = (r: Row): Row => {
    const parent=text(r.origin_client_id,'clients.origin_client_id')
    if (!parent) return r
    const result=ref(clients,parent,'clients.origin_client_id')
    if (text(result.origin_client_id,'clients.origin_client_id') || result.is_shadow!==1 || r.is_shadow===1) reject('clients','Invalid Shadow root hierarchy.')
    sameOwner(r,result,'clients.origin_client_id')
    if (r.connect_secret !== result.connect_secret) reject('clients.connect_secret','Shadow child credentials differ from the root.')
    return result
  }
  const clientAgent = (id: SqlValue,path: string) => {
    const client=ref(clients,id,path), parent=root(client)
    const agentID=agentIDs.get(parent.client_id)
    if (!agentID) reject(path,'No real root Agent found.')
    return {agentID,client,parent}
  }
  for (const r of source.servers) {
    name(r.server_id,'servers.server_id')
    if (r.user_id===0 && r.server_id==='default') {
      const admin=source.users.find(u=>u.role==='admin' && u.status===1)
      if (!admin) reject('servers.default','Default server has no creator and no active administrator.')
      r.user_id=admin.user_id; r.tenant_id=admin.tenant_id
      warn('default-owner','servers.default','The unowned default server is assigned to the first active administrator.')
    }
    owner(r,'servers')
    if (!text(r.config_content,'servers.config_content')) {
      if (source.clients.some(c=>c.server_id===r.server_id)) reject(`servers.${r.server_id}`,'The referenced server has no stored configuration; configure it in the old panel before creating a new snapshot.','unsupported-config')
      addAgent(r,String(r.server_id),'server')
      warn('empty-server',`servers.${r.server_id}`,'This server has no stored FRPS configuration or Client references. It becomes an empty Agent with its existing owner and secret, without an FRPS instance.')
      continue
    }
    const config=object(json(r.config_content,'servers.config_content'),'servers.config_content')
    const originalPlugins=array(config.httpPlugins ?? [],'servers.httpPlugins')
    config.httpPlugins=originalPlugins.filter(p=>!(p.name==='multiuser' && /^(127\.0\.0\.1|localhost|\[::1\]):\d+$/.test(p.addr) && p.path==='/auth' && Array.isArray(p.ops) && p.ops.length===1 && p.ops[0]==='Login'))
    if (config.httpPlugins.length !== originalPlugins.length) warn('auth-plugin','servers','The legacy platform login plugin is replaced by creator-only platform authentication.')
    const urls=stringArray(r.frps_urls,'servers.frps_urls')
    for (const value of urls) connectionURL(value,'servers.frps_urls')
    if (new Set(urls).size!==urls.length) reject('servers.frps_urls','Duplicate connection URL.')
    const agentID=addAgent(r,String(r.server_id),'server'), id=assign('frp_server',r.server_id)
    serverIDs.set(r.server_id,id)
    const unfamiliar=unknownFields(config,fields.server).length>0
    if (unfamiliar) warn('raw-server','servers','Unfamiliar server fields are preserved in raw JSON mode.')
    put('frp_servers',{frp_server_id:id,name:String(r.server_id),...scope(r),agent_id:agentID,config_mode:unfamiliar?'raw':'structured',server_config:unfamiliar?'{}':serialized(config),raw_config:unfamiliar?blob(config):null,config_format:1,desired_state:1,version:1,platform_auth:1,connect_urls:serialized(urls),access_hosts:serialized(config.subDomainHost?[config.subDomainHost]:[]),...times(r)})
  }
  for (const r of source.workers) {
    name(r.id,'workers.id'); owner(r,'workers')
    json(r.socket,'workers.socket'); put('workers',{...r,version:1})
  }
  const bindings=new Set<string>()
  for (const r of source.worker_clients) {
    if (!workers.has(r.worker_id)) {
      exclude('worker_clients.missing-worker')
      warn('missing-worker-binding',`worker_clients.${r.worker_id}`,'The Worker no longer exists. This stale deployment binding is skipped.')
      continue
    }
    const worker=ref(workers,r.worker_id,'worker_clients.worker_id'), {agentID,client}=clientAgent(r.client_client_id,'worker_clients.client_id')
    sameOwner(worker,client,'worker_clients')
    const key=`${r.worker_id}/${agentID}`
    if (!bindings.has(key)) { bindings.add(key); put('worker_agents',{worker_id:r.worker_id,agent_agent_id:agentID}) }
  }
  const proxiesByClient = new Map<SqlValue,Row[]>()
  for (const r of source.proxy_config) {
    const c=ref(clients,r.client_id,'proxy_config.client_id')
    sameOwner(r,c,'proxy_config'); if (r.server_id!==c.server_id) reject('proxy_config.server_id','Proxy and client server references differ.')
    const parent=root(c)
    if (r.origin_client_id && r.origin_client_id!==parent.client_id) reject('proxy_config.origin_client_id','Proxy root does not match its client.')
    ;(proxiesByClient.get(r.client_id) ?? (proxiesByClient.set(r.client_id,[]),proxiesByClient.get(r.client_id)!)).push(r)
  }
  for (const r of source.clients) {
    const {agentID,parent}=clientAgent(r.client_id,'clients')
    if (r.is_shadow===1) {
      if (r.config_content || proxiesByClient.has(r.client_id)) reject('clients','Shadow root contains a configuration that cannot be assigned losslessly.')
      continue
    }
    if (r.server_id && !servers.has(r.server_id)) {
      exclude('clients.missing-server')
      exclude('proxy_config.missing-server',proxiesByClient.get(r.client_id)?.length ?? 0)
      warn('missing-server-client',`clients.${r.client_id}`,'The referenced Server no longer exists. This FRPC configuration and its proxies/visitors are skipped; its root Agent and other business relations are retained.')
      continue
    }
    if (!r.config_content && !r.server_id && !proxiesByClient.has(r.client_id)) continue
    const config=object(json(r.config_content,'clients.config_content',{}),'clients.config_content')
    const active=array(config.proxies ?? [],'clients.proxies'), visitors=array(config.visitors ?? [],'clients.visitors')
    delete config.proxies; delete config.visitors
    if (array(config.includes ?? [],'clients.includes').length) reject('clients.includes','External configuration files are absent from this SQLite snapshot.','unsupported-config')
    if (unknownFields(config,fields.common).length) reject('clients.config_content','Unfamiliar common configuration cannot be migrated losslessly.','unsupported-config')
    if (Object.keys(config.featureGates ?? {}).length || config.dnsServer || config.virtualNet?.address || config.webServer?.port) reject('clients.config_content','This configuration uses a setting unsupported by managed Agents.','unsupported-config')
    let selectedServer: string|null=null
    if (r.server_id) {
      const server=ref(servers,r.server_id,'clients.server_id')
      if (server.user_id===r.user_id && server.tenant_id===r.tenant_id) selectedServer=serverIDs.get(r.server_id)!
      else warn('shared-frps',`clients.${r.client_id}`,'Shared FRPS will authenticate only its creator. This client keeps its owner and connection configuration; its formal server association is removed.')
    }
    if (!config.serverAddr && r.frps_url) {
      const u=connectionURL(r.frps_url,'clients.frps_url')
      config.serverAddr=u.hostname.replace(/^\[|\]$/g,''); config.serverPort=Number(String(r.frps_url).match(/:(\d+)$/)![1]); config.transport={...config.transport,protocol:u.protocol.slice(0,-1)}
    }
    const id=assign('frp_client',r.client_id)
    if (selectedServer) {
      const account=ref(users,r.user_id,'clients.user_id'), server=ref(servers,r.server_id,'clients.server_id')
      const auth=object(json(server.config_content,'servers.config_content'),'servers.config_content').auth ?? {}
      if (auth.tokenSource) reject('servers.auth','A server-side token file cannot be copied into the client.','unsupported-config')
      if (!auth.method || auth.method==='token') config.auth={method:'token',token:auth.token ?? '',additionalScopes:auth.additionalScopes ?? []}
      config.user=text(account.user_name,'users.user_name',true)
      config.metadatas={...config.metadatas,token:text(account.token,'users.token',true),'x-vaala-frp-client-id':id}
    }
    put('frp_clients',{frp_client_id:id,name:String(r.client_id),...scope(r),agent_id:agentID,frp_server_id:selectedServer,config_mode:'structured',common_config:serialized(config),raw_config:null,config_format:1,desired_state:r.stopped||parent.stopped?2:1,version:1,created_by_service:0,...times(r)})
    const configs=new Map<string,{config:any;row?:Row}>()
    for (const p of active) {
      configMember(p,'clients.proxies',Object.keys(fields.proxy))
      if (configs.has(p.name)) reject('clients.proxies','Duplicate proxy name.')
      configs.set(p.name,{config:p})
    }
    const authoritative=new Set<string>()
    for (const p of proxiesByClient.get(r.client_id) ?? []) {
      const config=object(json(p.content,'proxy_config.content'),'proxy_config.content')
      configMember(config,'proxy_config.content',Object.keys(fields.proxy))
      if (config.name!==p.name || config.type!==p.type || authoritative.has(config.name)) reject('proxy_config','Proxy identity is inconsistent or duplicated.')
      const cached=configs.get(config.name)
      if (cached && canonical(cached.config)!==canonical(config)) reject('proxy_config','Proxy record differs from cached Client configuration; save this proxy in the old panel and create a new snapshot.','unsupported-config')
      authoritative.add(config.name); configs.set(config.name,{config,row:p})
    }
    const memberNames=new Set<string>()
    for (const [proxyName,{config:p,row}] of configs) {
      memberNames.add(proxyName)
      const workerID=text(row?.worker_id ?? p.annotations?.worker_id ?? null,'proxies.worker_id') || null
      if (workerID) {
        const worker=ref(workers,workerID,'proxies.worker_id'); sameOwner(worker,r,'proxies.worker_id')
        if (!bindings.has(`${workerID}/${agentID}`)) reject('proxies.worker_id','Worker is not deployed to this root Agent.')
        if (!['http','tcp'].includes(p.type)) reject('proxies.worker_id','Worker ingress supports HTTP or TCP only.')
        const socket=object(json(worker.socket,'workers.socket'),'workers.socket')
        const address=socket.Data?.address
        if (typeof address!=='string' || !address.startsWith('unix-abstract:') || address.length<=14) reject('workers.socket','Worker ingress requires an abstract Unix socket.')
        p.plugin={type:'unix_domain_socket',unixPath:'@'+address.slice(14)}; p.localIP=''; p.localPort=0
        p.annotations={...p.annotations,ingress:'true',worker_id:workerID}
      }
      put('frp_client_proxies',{frp_client_proxy_id:assign('proxy',row?.id ?? `${r.client_id}:${proxyName}`),tenant_id:r.tenant_id,frp_client_id:id,worker_id:workerID,name:proxyName,proxy_type:p.type,public_url:'',stopped:boolean(row?.stopped ?? 0,'proxies.stopped'),typed_config:serialized(p),raw_config:blob({proxies:[p]}),config_format:1,...times(row ?? r)})
    }
    for (const v of visitors) {
      configMember(v,'clients.visitors',Object.keys(fields.visitor))
      if (unknownFields(v,(fields.visitor as any)[v.type]).length) reject('clients.visitors','Unfamiliar visitor fields cannot be migrated losslessly.','unsupported-config')
      if (memberNames.has(v.name)) reject('clients.visitors','Duplicate proxy or visitor name.')
      memberNames.add(v.name)
      put('frp_client_visitors',{frp_client_visitor_id:assign('visitor',`${r.client_id}:${v.name}`),tenant_id:r.tenant_id,frp_client_id:id,name:v.name,visitor_type:v.type,typed_config:serialized(v),...times(r)})
    }
    for (const value of array(config.start ?? [],'clients.start')) if (!memberNames.has(value)) reject('clients.start','Start list refers to a missing service.')
  }
  for (const r of source.networks) {
    integer(r.id,'networks.id',1); owner(r,'networks'); json(r.acl,'networks.acl',{})
    prefix(r.c_id_r,'networks.c_id_r')
    put('networks',{...r,uuid:assign('network',r.id)})
  }
  const wgAgentIDs=new Map<SqlValue,string>()
  for (const r of source.wireguards) {
    integer(r.id,'wireguards.id',1); owner(r,'wireguards'); sameOwner(r,ref(networks,r.network_id,'wireguards.network_id'),'wireguards.network_id')
    const {agentID,client}=clientAgent(r.client_id,'wireguards.client_id'); sameOwner(r,client,'wireguards.client_id'); wgAgentIDs.set(r.id,agentID)
    if (!/^[A-Za-z0-9+/]{43}=$/.test(text(r.private_key,'wireguards.private_key')) || r.private_key==='AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=') reject('wireguards.private_key','Invalid WireGuard private key.')
    prefix(r.local_address,'wireguards.local_address')
    integer(r.listen_port,'wireguards.listen_port',0,65535); integer(r.ws_listen_port,'wireguards.ws_listen_port',0,65535); integer(r.interface_mtu,'wireguards.interface_mtu',0,65535)
    const dns=stringArray(r.dns_servers,'wireguards.dns_servers'), tags=stringArray(r.tags,'wireguards.tags')
    const {client_id,...rest}=r
    const displayName=[...`${text(r.name,'wireguards.name')} (${client.client_id}, #${r.id})`].slice(0,255).join('')
    put('wireguards',{...rest,uuid:assign('wireguard',r.id),display_name:displayName,agent_id:agentID,backend_type:'embedded',member_kind:'managed',public_key:'',access_point_wg_id:null,dns_servers:blob(dns),tags:blob(tags),advertised_routes:blob([]),advertised_routes_masquerade:0})
  }
  for (const r of source.endpoints) {
    integer(r.id,'endpoints.id',1); integer(r.port,'endpoints.port',0,65535)
    const {agentID,client}=clientAgent(r.client_id,'endpoints.client_id')
    if (r.wire_guard_id) {
      if (!wireguards.has(r.wire_guard_id)) {
        exclude('endpoints.missing-wireguard')
        warn('missing-wireguard-endpoint',`endpoints.${r.id}`,'The WireGuard member no longer exists. This endpoint was skipped; its Agent and other live network resources are preserved.')
        continue
      }
      const wg=ref(wireguards,r.wire_guard_id,'endpoints.wire_guard_id')
      sameOwner(wg,client,'endpoints.client_id')
      if (wgAgentIDs.get(wg.id)!==agentID) reject('endpoints','Endpoint Agent does not match its WireGuard member.')
    }
    const {client_id,...rest}=r
    put('endpoints',{...rest,uuid:assign('endpoint',r.id),wire_guard_id:r.wire_guard_id||null,agent_id:agentID,tenant_id:client.tenant_id,user_id:client.user_id})
  }
  const directions=new Set<string>()
  for (const r of source.wireguard_links) {
    integer(r.id,'links.id',1); owner(r,'links')
    const from=ref(wireguards,r.from_wire_guard_id,'links.from'), to=ref(wireguards,r.to_wire_guard_id,'links.to')
    sameOwner(r,from,'links.from'); sameOwner(r,to,'links.to')
    if (from.id===to.id || from.network_id!==r.network_id || to.network_id!==r.network_id) reject('links','Invalid network or self link.')
    const direction=`${r.network_id}/${from.id}/${to.id}`
    if (directions.has(direction)) reject('links','Duplicate directed link.')
    directions.add(direction)
    if (r.to_endpoint_id && ref(endpoints,r.to_endpoint_id,'links.endpoint').wire_guard_id!==to.id) reject('links.endpoint','Endpoint is not owned by the destination member.')
    for (const key of ['up_bandwidth_mbps','down_bandwidth_mbps','latency_ms']) integer(r[key],`links.${key}`)
    put('wireguard_links',{...r,uuid:assign('link',r.id),to_endpoint_id:r.to_endpoint_id||null,active:boolean(r.active,'links.active'),dial_mode:1})
  }
  const outputLinks=uniqueMap(tables.wireguard_links ?? [],'id','links')
  const byDirection=new Map((tables.wireguard_links ?? []).map(r=>[`${r.from_wire_guard_id}/${r.to_wire_guard_id}`,r]))
  for (const r of outputLinks.values()) {
    const reverse=byDirection.get(`${r.to_wire_guard_id}/${r.from_wire_guard_id}`)
    if (!reverse) reject('links','New WireGuard requires a reverse link record; repair this pair in the source before converting.','unsupported-config')
    if (r.from_wire_guard_id!<r.to_wire_guard_id!) {
      if (r.active!==reverse.active) warn('wg-link-state',`links.${r.id}/${reverse.id}`,'Legacy link activation differs between directions. Values are preserved; this network cannot sync until the pair is saved with matching activation in the new WireGuard UI.')
      if (r.to_endpoint_id && reverse.to_endpoint_id) reject('links','Both directions pin endpoints; choose one dialing direction in the source before converting.','unsupported-config')
    }
    if (r.to_endpoint_id) {r.dial_mode=2;reverse.dial_mode=3}
  }
  report.counts=Object.fromEntries(Object.entries(tables).map(([table,rows])=>[table,rows.length]))
  return {tables,nodeUpgrades}
}

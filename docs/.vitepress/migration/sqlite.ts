import initSqlJs, { type Database } from 'sql.js'
import manifest from './target-schema.json'
import { convert, emptyReport, MAX_BYTES, MAX_RECORDS, MigrationError, reject, type ConversionResult, type Row } from './convert'

// These identifiers are fixed; no source SQL or source-provided table name is executed.
const columns: Record<string,string> = {
  users: 'user_id,user_name,password,email,status,role,tenant_id,token,created_at,updated_at,deleted_at',
  user_groups: 'group_id,group_name,tenant_id,comment,created_at,updated_at',
  user_group_memberships: 'user_group_group_id,user_user_id',
  clients: 'client_id,server_id,tenant_id,user_id,config_content,connect_secret,stopped,comment,is_shadow,origin_client_id,frps_url,ephemeral,last_seen_at,created_at,updated_at,deleted_at',
  servers: 'server_id,tenant_id,user_id,server_ip,config_content,connect_secret,comment,frps_urls,created_at,updated_at,deleted_at',
  proxy_config: 'id,created_at,updated_at,deleted_at,server_id,client_id,name,type,user_id,tenant_id,origin_client_id,content,stopped,worker_id',
  workers: 'created_at,updated_at,deleted_at,id,name,user_id,tenant_id,socket,code_entry,code,config_template',
  worker_clients: 'worker_id,client_client_id',
  networks: 'id,created_at,updated_at,deleted_at,name,user_id,tenant_id,c_id_r,acl',
  wireguards: 'id,created_at,updated_at,deleted_at,name,user_id,tenant_id,private_key,local_address,listen_port,interface_mtu,dns_servers,client_id,network_id,tags,ws_listen_port,use_gvisor_net',
  endpoints: 'id,created_at,updated_at,deleted_at,host,port,uri,type,wire_guard_id,client_id',
  wireguard_links: 'id,created_at,updated_at,deleted_at,user_id,tenant_id,network_id,from_wire_guard_id,to_wire_guard_id,to_endpoint_id,up_bandwidth_mbps,down_bandwidth_mbps,latency_ms,active',
}
function checkSQLite(db: Database) {
  if (db.exec('PRAGMA integrity_check')[0]?.values[0]?.[0] !== 'ok') reject('database','SQLite integrity check failed.','corrupt')
}
function checkHeader(bytes: Uint8Array) {
  if (bytes.length>MAX_BYTES) reject('database','Database exceeds the 64 MiB limit.','limit')
  if (new TextDecoder().decode(bytes.subarray(0,16)) !== 'SQLite format 3\0') reject('database','Select a SQLite database snapshot.','corrupt')
}

export async function convertSQLite(sourceBytes: Uint8Array, templateBytes: Uint8Array, wasmUrl: string): Promise<ConversionResult> {
  const report=emptyReport()
  let source: Database|undefined, target: Database|undefined
  try {
    checkHeader(sourceBytes); checkHeader(templateBytes)
    const digest=new Uint8Array(await crypto.subtle.digest('SHA-256',new Uint8Array(templateBytes)))
    if (Array.from(digest,b=>b.toString(16).padStart(2,'0')).join('')!==manifest.sqlite_sha256) reject('template','Target template and metadata do not match. Reload the page or rebuild the documentation.','schema')
    const SQL=await initSqlJs({locateFile:()=>wasmUrl})
    source=new SQL.Database(sourceBytes)
    source.run('PRAGMA trusted_schema=OFF; PRAGMA query_only=ON')
    checkSQLite(source)
    const tableNames=new Set(source.exec("SELECT name FROM sqlite_master WHERE type='table'")[0]?.values.map(v=>String(v[0])))
    if (tableNames.has('agents') || tableNames.has('frp_clients')) reject('database','This is already a new-version database.','schema')
    const rows: Record<string,Row[]>={}
    let total=0
    for (const [table,names] of Object.entries(columns)) {
      if (!tableNames.has(table)) reject(table,'Required legacy table is missing.','schema')
      const actual=new Set(source.exec(`PRAGMA table_info("${table}")`)[0].values.map(v=>v[1]))
      if (names.split(',').some(n=>!actual.has(n))) reject(table,'Legacy table columns do not match the supported schema.','schema')
      rows[table]=[]
      const statement=source.prepare(`SELECT ${names} FROM "${table}"`)
      let excluded=0
      try {
        while (statement.step()) {
          // sql.js supports bigint reads; its DefinitelyTyped signature omits the options argument.
          const values=(statement.getAsObject as unknown as (params: undefined, options: {useBigInt: boolean}) => Record<string, Row[string] | bigint>)(undefined,{useBigInt:true})
          if (values.deleted_at != null) { excluded++; continue }
          if (++total>MAX_RECORDS) reject(table,'Input record limit exceeded.','limit')
          const row: Row={}
          for (const [key,value] of Object.entries(values)) {
            if (typeof value==='bigint') {
              if (value>BigInt(Number.MAX_SAFE_INTEGER) || value<BigInt(Number.MIN_SAFE_INTEGER)) reject(`${table}.${key}`,'SQLite integer cannot be represented safely.')
              row[key]=Number(value)
            } else row[key]=value
          }
          rows[table].push(row)
        }
      } finally { statement.free() }
      if (excluded) report.excluded[`${table}.deleted`]=excluded
    }
    for (const table of ['certs','proxy_stats','history_proxy_stats','wg_route_events','casbin_rule']) if (tableNames.has(table)) {
      report.excluded[table]=Number(source.exec(`SELECT count(*) FROM "${table}"`)[0].values[0][0])
    }
    const result=convert(rows,report)
    target=new SQL.Database(templateBytes)
    target.run('PRAGMA trusted_schema=OFF; PRAGMA foreign_keys=ON')
    checkSQLite(target)
    const targetTables=target.exec("SELECT name FROM sqlite_master WHERE type='table'")[0].values.map(v=>String(v[0]))
    for (const table of targetTables) {
      if (!/^[a-z_]+$/.test(table)) reject('template','Invalid template table.')
      if (Number(target.exec(`SELECT count(*) FROM "${table}"`)[0].values[0][0])!==0) reject('template','Target template must contain no records.')
    }
    const order=['users','user_groups','user_group_memberships','casbin_rule','agents','workers','worker_agents','networks','frp_servers','frp_clients','frp_client_proxies','frp_client_visitors','wireguards','endpoints','wireguard_links']
    target.run('BEGIN')
    for (const table of order) for (const row of result.tables[table] ?? []) {
      const names=Object.keys(row)
      const statement=target.prepare(`INSERT INTO "${table}" (${names.map(n=>`"${n}"`).join(',')}) VALUES (${names.map(()=>'?').join(',')})`)
      try { statement.run(names.map(n=>row[n])) } finally { statement.free() }
    }
    if (target.exec('PRAGMA foreign_key_check').length) reject('output','Output contains invalid foreign keys.')
    checkSQLite(target)
    target.run('COMMIT')
    const database=target.export()
    if (database.length>MAX_BYTES) reject('output','Output exceeds the 64 MiB limit.','limit')
    return {database,report,nodeUpgrades:result.nodeUpgrades}
  } catch (error) {
    report.errors.push(error instanceof MigrationError ? {code:error.code,path:error.path,message:error.message} : {code:'conversion-failed',path:'database',message:'Unable to read or convert this database. Check its integrity and supported schema.'})
    report.counts={}; report.idMappings=[]
    return {report,nodeUpgrades:[]}
  } finally { source?.close(); target?.close() }
}

import assert from 'node:assert/strict'
import { createHash } from 'node:crypto'
import { readFileSync, writeFileSync } from 'node:fs'
import { createRequire } from 'node:module'
import test from 'node:test'
import initSqlJs from 'sql.js'
import { convertSQLite } from './sqlite'

const require = createRequire(import.meta.url)
const wasm = require.resolve('sql.js/dist/sql-wasm.wasm')
const SQL = await initSqlJs({ locateFile: () => wasm })
const source = new Uint8Array(readFileSync(new URL('./fixtures/legacy-main.sqlite', import.meta.url)))
const template = new Uint8Array(readFileSync(new URL('./target.sqlite', import.meta.url)))
const hash = (bytes: Uint8Array) => createHash('sha256').update(bytes).digest('hex')
function changed(sql: string, params?: any[]) {
  const db = new SQL.Database(source)
  try { db.run('PRAGMA foreign_keys=OFF'); db.run(sql, params); return db.export() }
  finally { db.close() }
}

test('exports a new database with preserved accounts, Shadow roots, stopped services and business relations', async () => {
  const before = hash(source)
  const result = await convertSQLite(source, template, wasm)
  assert.deepEqual(result.report.errors, [])
  assert.ok(result.database)
  assert.equal(hash(source), before)
  assert.equal(hash(template), hash(readFileSync(new URL('./target.sqlite', import.meta.url))))
  const db = new SQL.Database(result.database)
  const values = (sql: string) => db.exec(sql)[0]?.values ?? []
  try {
    assert.deepEqual(values('PRAGMA integrity_check'), [['ok']])
    assert.deepEqual(values('PRAGMA foreign_key_check'), [])
    assert.deepEqual(values('SELECT user_id,user_name FROM users ORDER BY user_id'), [[7,'fixture-admin'],[42,'fixture-user']])
    assert.equal(values('SELECT password FROM users WHERE user_id=7')[0][0], new SQL.Database(source).exec('SELECT password FROM users WHERE user_id=7')[0].values[0][0])
    assert.equal(values('SELECT count(*) FROM agents')[0][0], 5)
    assert.equal(values('SELECT count(*) FROM frp_clients')[0][0], 4)
    assert.equal(values("SELECT count(DISTINCT agent_id) FROM frp_clients WHERE name LIKE 'shadow-root-1@%' ")[0][0], 1)
    assert.deepEqual(values("SELECT stopped FROM frp_client_proxies WHERE name='stopped-tcp'"), [[1]])
    assert.deepEqual(values('SELECT count(*) FROM frp_client_visitors'), [[1]])
    assert.deepEqual(values('SELECT owner_user_id,frp_server_id FROM frp_clients WHERE owner_user_id=42'), [[42,null]])
    assert.deepEqual(values('SELECT platform_auth FROM frp_servers ORDER BY name'), [[1],[1]])
    const ownerConfig=JSON.parse(values("SELECT common_config FROM frp_clients WHERE name='normal-root'")[0][0] as string)
    assert.equal(ownerConfig.metadatas.token,'synthetic-admin-frp-token')
    assert.equal(ownerConfig.auth.token,'')
    assert.equal(ownerConfig.metadatas['x-vaala-frp-client-id'],values("SELECT frp_client_id FROM frp_clients WHERE name='normal-root'")[0][0])
    assert.equal(values('SELECT count(*) FROM worker_agents')[0][0], 2)
    assert.deepEqual(values('SELECT id,network_id,interface_mtu FROM wireguards ORDER BY id'), [[20,10,0],[21,10,0]])
    assert.deepEqual(values('SELECT DISTINCT typeof(advertised_routes),typeof(dns_servers),typeof(tags) FROM wireguards'), [['blob','blob','blob']])
    assert.deepEqual(values('SELECT id,to_endpoint_id,active FROM wireguard_links ORDER BY id'), [[40,31,1],[41,null,0]])
    assert.deepEqual(values('SELECT dial_mode FROM wireguard_links ORDER BY id'), [[2],[3]])
    assert.ok(result.report.warnings.some(w=>w.code==='wg-link-state'))
    assert.deepEqual(values('SELECT count(*) FROM certs'), [[0]])
    assert.deepEqual(values("SELECT ptype,count(*) FROM casbin_rule GROUP BY ptype"), [['g',2]])
    assert.ok(result.report.warnings.some(w => w.code === 'shared-frps'))
    assert.equal(result.nodeUpgrades.length, 5)
    assert.equal(result.nodeUpgrades.find(n => n.legacyID === 'shadow-root-1')?.secret, 'synthetic-shadow-secret')
    const report = JSON.stringify(result.report)
    for (const secret of ['synthetic-normal-secret','synthetic-admin-frp-token','synthetic-stcp-key','$2a$']) assert.ok(!report.includes(secret))
    db.run("INSERT INTO users(user_name,email) VALUES('next-user','next@example.invalid')")
    assert.equal(values('SELECT max(user_id) FROM users')[0][0], 43)
    if (process.env.MIGRATION_DB_OUT) writeFileSync(process.env.MIGRATION_DB_OUT, result.database)
  } finally { db.close() }
})

for (const [label, urls] of [
  ['JSON null', 'null'],
  ['JSON null in a BLOB', new TextEncoder().encode('null')],
  ['an empty string', ''],
  ['an empty JSON array', '[]'],
  ['SQL NULL', null],
] as const) test(`converts FRPS URLs stored as ${label} to an empty list`, async () => {
  const result = await convertSQLite(changed("UPDATE servers SET frps_urls=? WHERE server_id='private-frps'", [urls]), template, wasm)
  assert.deepEqual(result.report.errors, [])
  assert.ok(result.database)
  const db = new SQL.Database(result.database)
  try {
    assert.deepEqual(db.exec("SELECT connect_urls FROM frp_servers WHERE name='private-frps'")[0].values, [['[]']])
  } finally { db.close() }
})

const invalidCases: [string,string,any[]?][] = [
  ['missing Shadow root', "DELETE FROM clients WHERE client_id='shadow-root-1'"],
  ['orphan proxy', "UPDATE proxy_config SET client_id='missing' WHERE id=102"],
  ['cross tenant', 'UPDATE workers SET tenant_id=2'],
  ['unsafe integer', "UPDATE users SET user_id=9007199254740993 WHERE user_id=42"],
  ['duplicate direction', 'UPDATE wireguard_links SET from_wire_guard_id=20,to_wire_guard_id=21 WHERE id=41'],
  ['invalid key', "UPDATE wireguards SET private_key='broken' WHERE id=20"],
  ['schema mismatch', 'DROP TABLE proxy_config'],
  ['unknown visitor type', "UPDATE clients SET config_content=? WHERE client_id='shadow-root-1@2'", [JSON.stringify({serverAddr:'127.0.0.1',visitors:[{name:'v',type:'unknown'}]})]],
  ['external includes', "UPDATE clients SET config_content=? WHERE client_id='normal-root'", [JSON.stringify({includes:['/missing.toml']})]],
  ['invalid configuration', "UPDATE clients SET config_content=? WHERE client_id='normal-root'", ['not JSON']],
  ['unknown common field', "UPDATE clients SET config_content=? WHERE client_id='normal-root'", [JSON.stringify({serverAddr:'localhost',futureOption:1})]],
  ['invalid nested config', "UPDATE clients SET config_content=? WHERE client_id='normal-root'", [JSON.stringify({serverAddr:'localhost',transport:{tls:{futureOption:1}}})]],
  ['wrong config field type', "UPDATE clients SET config_content=? WHERE client_id='normal-root'", [JSON.stringify({serverAddr:['localhost'],transport:{tcpMux:'yes'}})]],
  ['unsupported Agent setting', "UPDATE clients SET config_content=? WHERE client_id='normal-root'", [JSON.stringify({serverAddr:'localhost',dnsServer:'1.1.1.1'})]],
  ['wrong proxy field type', 'UPDATE proxy_config SET content=? WHERE id=102', [JSON.stringify({name:'stopped-tcp',type:'tcp',localPort:9000,transport:{useEncryption:'true'}})]],
  ['wrong proxy object', 'UPDATE proxy_config SET content=? WHERE id=102', [JSON.stringify({name:'stopped-tcp',type:'tcp',transport:'broken'})]],
  ['wrong proxy array', 'UPDATE proxy_config SET content=? WHERE id=102', [JSON.stringify({name:'stopped-tcp',type:'http',customDomains:'example.com'})]],
  ['fractional FRP integer', "UPDATE clients SET config_content=json_set(config_content,'$.serverPort',7000.5) WHERE client_id='normal-root'"],
  ['invalid FRP port', "UPDATE clients SET config_content=json_set(config_content,'$.serverPort',70000) WHERE client_id='normal-root'"],
  ['invalid server port', "UPDATE servers SET config_content=json_set(config_content,'$.bindPort',70000)"],
  ['malformed FRPS URLs JSON', 'UPDATE servers SET frps_urls=?', ['[']],
  ['non-array FRPS URLs JSON', 'UPDATE servers SET frps_urls=?', ['{}']],
  ['a non-string FRPS URL', 'UPDATE servers SET frps_urls=?', ['[null]']],
  ['connection URL credentials or path', 'UPDATE servers SET frps_urls=?', [JSON.stringify(['tcp://u:p@localhost:7000/path?query=x'])]],
  ['connection URL empty query', 'UPDATE servers SET frps_urls=?', [JSON.stringify(['tcp://localhost:7000?'])]],
  ['connection URL zero port', 'UPDATE servers SET frps_urls=?', [JSON.stringify(['tcp://localhost:0'])]],
  ['invalid network prefix', "UPDATE networks SET c_id_r='not-ip/24'"],
  ['invalid interface prefix', "UPDATE wireguards SET local_address='not-ip/90'"],
  ['invalid IPv4 prefix length', "UPDATE wireguards SET local_address='10.0.0.1/33'"],
  ['invalid IPv6 prefix length', "UPDATE wireguards SET local_address='fd00::1/129'"],
  ['invalid IPv6 address', "UPDATE wireguards SET local_address='fd00:::1/64'"],
  ['non-string DNS', "UPDATE wireguards SET dns_servers='[1]'"],
  ['non-string tags', "UPDATE wireguards SET tags='[{}]'"],
  ['wrong plugin option', 'UPDATE proxy_config SET content=? WHERE id=102', [JSON.stringify({name:'stopped-tcp',type:'tcp',plugin:{type:'unix_domain_socket',unixPath:42}})]],
  ['unknown plugin type', 'UPDATE proxy_config SET content=? WHERE id=102', [JSON.stringify({name:'stopped-tcp',type:'tcp',plugin:{type:'future_plugin'}})]],
  ['wrong bandwidth type', 'UPDATE proxy_config SET content=? WHERE id=102', [JSON.stringify({name:'stopped-tcp',type:'tcp',transport:{bandwidthLimit:5}})]],
  ['conflicting proxy snapshots', "UPDATE clients SET config_content=json_set(config_content,'$.proxies[0].futureOption',true) WHERE client_id='normal-root'"],
  ['invalid bandwidth quantity', 'UPDATE proxy_config SET content=? WHERE id=102', [JSON.stringify({name:'stopped-tcp',type:'tcp',transport:{bandwidthLimit:'invalid'}})]],
  ['missing reverse link','DELETE FROM wireguard_links WHERE id=41'],
  ['ambiguous pinned link pair','UPDATE wireguard_links SET to_endpoint_id=30 WHERE id=41'],
]
for (const [name,sql,params] of invalidCases) test(`rejects ${name} without exporting a partial database`, async () => {
  const result = await convertSQLite(changed(sql,params), template, wasm)
  assert.ok(result.report.errors.length, name)
  assert.equal(result.database, undefined)
  assert.deepEqual(result.nodeUpgrades, [])
})

test('preserves tenant zero and banned accounts from ordinary legacy registration', async () => {
  const db = new SQL.Database(source)
  try {
    db.run('PRAGMA foreign_keys=OFF')
    for (const table of ['users','user_groups','clients','servers','workers','proxy_config','networks','wireguards','wireguard_links']) db.run(`UPDATE ${table} SET tenant_id=0`)
    db.run('UPDATE users SET status=2 WHERE user_id=42')
    const result = await convertSQLite(db.export(),template,wasm)
    assert.deepEqual(result.report.errors,[])
    const output = new SQL.Database(result.database!)
    try {
      assert.deepEqual(output.exec('SELECT tenant_id,status FROM users ORDER BY user_id')[0].values,[[0,1],[0,2]])
      assert.deepEqual(output.exec('SELECT DISTINCT tenant_id FROM agents')[0].values,[[0]])
      assert.deepEqual(output.exec('SELECT DISTINCT v2 FROM casbin_rule')[0].values,[['tenant:0']])
    } finally { output.close() }
  } finally { db.close() }
})

test('accepts IPv6 prefixes and explicit WSS default ports', async () => {
  const db = new SQL.Database(source)
  try {
    db.run('PRAGMA foreign_keys=OFF')
    db.run("UPDATE networks SET c_id_r='fd00::/64'")
    db.run("UPDATE wireguards SET local_address='fd00::1/64' WHERE id=20")
    db.run("UPDATE wireguards SET local_address='::ffff:192.0.2.1/128' WHERE id=21")
    db.run('UPDATE servers SET frps_urls=?',[JSON.stringify(['wss://localhost:443'])])
    assert.deepEqual((await convertSQLite(db.export(),template,wasm)).report.errors,[])
  } finally { db.close() }
})

for (const [serverID,userID,tenantID] of [['default',0,0],['unconfigured-server',7,1]]) test(`converts unused configless ${serverID} into an empty Agent`, async () => {
  const result=await convertSQLite(changed('INSERT INTO servers(server_id,tenant_id,user_id,connect_secret) VALUES(?,?,?,?)',[serverID,tenantID,userID,'synthetic-empty-server-secret']),template,wasm)
  assert.deepEqual(result.report.errors,[])
  assert.equal(result.report.counts.agents,6)
  assert.equal(result.report.counts.frp_servers,2)
  const output=new SQL.Database(result.database!)
  try {
    assert.deepEqual(output.exec("SELECT owner_user_id,tenant_id,secret FROM agents WHERE name='"+serverID+"'")[0].values,[[7,1,'synthetic-empty-server-secret']])
    assert.deepEqual(output.exec("SELECT count(*) FROM frp_servers s JOIN agents a ON s.agent_id=a.agent_id WHERE a.name='"+serverID+"'")[0].values,[[0]])
  } finally { output.close() }
  assert.ok(result.report.warnings.some(w=>w.code==='empty-server'))
  assert.equal(result.nodeUpgrades.find(n=>n.legacyID===serverID)?.secret,'synthetic-empty-server-secret')
})

test('skips orphan Worker deployment bindings with a warning and retains live deployments', async () => {
  const result=await convertSQLite(changed("INSERT INTO worker_clients(worker_id,client_client_id) VALUES('deleted-worker','normal-root')"),template,wasm)
  assert.deepEqual(result.report.errors,[])
  assert.equal(result.report.counts.worker_agents,2)
  assert.equal(result.report.excluded['worker_clients.missing-worker'],1)
  assert.ok(result.report.warnings.some(w=>w.code==='missing-worker-binding'))
})

test('skips missing-server FRPC and proxies while preserving its Agent, Worker and WireGuard relations', async () => {
  const db=new SQL.Database(source)
  try {
    db.run('PRAGMA foreign_keys=OFF')
    db.run("UPDATE clients SET server_id='missing-server',config_content='unrecoverable config' WHERE client_id='normal-root'")
    db.run("UPDATE proxy_config SET server_id='missing-server' WHERE client_id='normal-root'")
    const result=await convertSQLite(db.export(),template,wasm)
    assert.deepEqual(result.report.errors,[])
    assert.equal(result.report.counts.agents,5)
    assert.equal(result.report.counts.frp_clients,3)
    assert.equal(result.report.counts.frp_client_proxies,2)
    assert.equal(result.report.excluded['clients.missing-server'],1)
    assert.equal(result.report.excluded['proxy_config.missing-server'],2)
    assert.ok(result.report.warnings.some(w=>w.code==='missing-server-client'))
    const output=new SQL.Database(result.database!)
    try {
      assert.deepEqual(output.exec("SELECT count(*) FROM frp_clients WHERE name='normal-root'")[0].values,[[0]])
      assert.deepEqual(output.exec("SELECT count(*) FROM wireguards w JOIN agents a ON w.agent_id=a.agent_id WHERE a.name='normal-root'")[0].values,[[1]])
      assert.deepEqual(output.exec("SELECT count(*) FROM worker_agents w JOIN agents a ON w.agent_agent_id=a.agent_id WHERE a.name='normal-root'")[0].values,[[1]])
      assert.equal(output.exec('PRAGMA foreign_key_check').length,0)
    } finally { output.close() }
  } finally { db.close() }
})

test('blocks a referenced default placeholder whose runtime config is absent from the snapshot', async () => {
  const db=new SQL.Database(source)
  try {
    db.run('PRAGMA foreign_keys=OFF')
    db.run("INSERT INTO servers(server_id,tenant_id,user_id,connect_secret) VALUES('default',0,0,'synthetic-default-secret')")
    db.run("UPDATE clients SET server_id='default' WHERE client_id='normal-root'")
    const result=await convertSQLite(db.export(),template,wasm)
    assert.equal(result.report.errors[0].path,'servers.default')
    assert.equal(result.database,undefined)
  } finally { db.close() }
})

test('preserves standalone endpoints with nullable WireGuard references and root ownership', async () => {
  const result=await convertSQLite(changed("INSERT INTO endpoints(id,host,port,type,wire_guard_id,client_id) VALUES(32,'127.0.0.1',51900,'udp',0,'normal-root'),(33,'127.0.0.1',51901,'udp',NULL,'shadow-root-1@2')"),template,wasm)
  assert.deepEqual(result.report.errors,[])
  const output=new SQL.Database(result.database!)
  try {
    assert.deepEqual(output.exec('SELECT wire_guard_id,tenant_id,user_id FROM endpoints WHERE id IN (32,33) ORDER BY id')[0].values,[[null,1,7],[null,1,7]])
    assert.deepEqual(output.exec("SELECT count(*) FROM endpoints e JOIN agents a ON e.agent_id=a.agent_id WHERE e.id IN (32,33) AND a.name IN ('normal-root','shadow-root-1')")[0].values,[[2]])
  } finally { output.close() }
})

test('accepts legacy nil WireGuard DNS and tag slices serialized as JSON null', async () => {
  const result=await convertSQLite(changed("UPDATE wireguards SET dns_servers='null',tags='null'"),template,wasm)
  assert.deepEqual(result.report.errors,[])
  const output=new SQL.Database(result.database!)
  try {
    const rows=output.exec('SELECT dns_servers,tags FROM wireguards')[0].values
    for (const row of rows) for (const value of row) assert.deepEqual(JSON.parse(new TextDecoder().decode(value as Uint8Array)),[])
  } finally { output.close() }
})

test('skips endpoints referencing missing WireGuard members with notices and preserves live endpoints and links', async () => {
  const result=await convertSQLite(changed("INSERT INTO endpoints(id,host,port,type,wire_guard_id,client_id) VALUES(32,'127.0.0.1',51900,'udp',999,'normal-root'),(33,'127.0.0.1',51901,'udp',999,'shadow-root-1@2')"),template,wasm)
  assert.deepEqual(result.report.errors,[])
  assert.equal(result.report.excluded['endpoints.missing-wireguard'],2)
  assert.equal(result.report.warnings.filter(w=>w.code==='missing-wireguard-endpoint').length,2)
  assert.equal(result.report.counts.agents,5)
  assert.equal(result.report.counts.wireguards,2)
  assert.equal(result.report.counts.wireguard_links,2)
  const output=new SQL.Database(result.database!)
  try {
    assert.deepEqual(output.exec('SELECT id FROM endpoints ORDER BY id')[0].values,[[30],[31]])
    assert.equal(output.exec('PRAGMA foreign_key_check').length,0)
  } finally { output.close() }
})

test('keeps every FRPC under a stopped Shadow root stopped', async () => {
  const result=await convertSQLite(changed("UPDATE clients SET stopped=1 WHERE client_id='shadow-root-1'"),template,wasm)
  assert.deepEqual(result.report.errors,[])
  const output=new SQL.Database(result.database!)
  try { assert.deepEqual(output.exec("SELECT desired_state FROM frp_clients WHERE name LIKE 'shadow-root-1@%' ORDER BY name")[0].values,[[2],[2]]) }
  finally { output.close() }
})
test('rejects corrupt input, populated target templates and file size limits', async () => {
  const populated = new SQL.Database(template)
  populated.run("INSERT INTO users(user_name,email) VALUES('existing','existing@example.invalid')")
  const drifted = new SQL.Database(template)
  drifted.run('ALTER TABLE users ADD COLUMN incompatible TEXT')
  for (const [input,target] of [[new Uint8Array([1,2,3]),template],[source,populated.export()],[source,drifted.export()],[new Uint8Array(64*1024*1024+1),template]]) {
    const result = await convertSQLite(input,target,wasm)
    assert.ok(result.report.errors.length)
    assert.equal(result.database,undefined)
  }
  populated.close()
  drifted.close()
})

test('retains unfamiliar proxy JSON fields in raw source', async () => {
  const db = new SQL.Database(source)
  const config = JSON.parse(new TextDecoder().decode(db.exec('SELECT content FROM proxy_config WHERE id=102')[0].values[0][0] as Uint8Array))
  db.close()
  config.futureOption = { nested: true }
  const result = await convertSQLite(changed('UPDATE proxy_config SET content=? WHERE id=102',[new TextEncoder().encode(JSON.stringify(config))]),template,wasm)
  assert.deepEqual(result.report.errors,[])
  const output = new SQL.Database(result.database!)
  assert.equal(JSON.parse(new TextDecoder().decode(output.exec("SELECT raw_config FROM frp_client_proxies WHERE name='stopped-tcp'")[0].values[0][0] as Uint8Array)).proxies[0].futureOption.nested,true)
  output.close()
})

import assert from 'node:assert/strict'
import { test } from 'node:test'
import { getAgentLogURL, getAgentPTYURL, getAgentTunnelURL } from './agent'

test('Agent stream URLs encode identity and keep current query and transport contracts', () => {
  Object.assign(globalThis, { window: { location: { origin: 'https://panel.example.test' } } })
  const logs = getAgentLogURL('agent /中文', { packages: ['frps', 'frpc'] })
  assert.equal(logs.pathname, '/api/v2/agent/agent%20%2F%E4%B8%AD%E6%96%87/log')
  assert.equal(logs.searchParams.get('pkgs'), 'frps,frpc')
  const pty = getAgentPTYURL('device', { width: 100, height: 30 })
  assert.equal(pty.protocol, 'wss:')
  assert.equal(pty.searchParams.get('width'), '100')
  assert.equal(pty.searchParams.get('height'), '30')
  const tunnel = getAgentTunnelURL('device', { host: '::1', port: 8080, net: 'tcp' })
  assert.equal(tunnel.pathname, '/api/v2/agent/device/tunnel/dial')
  assert.equal(tunnel.searchParams.get('host'), '::1')
  assert.equal(tunnel.searchParams.get('port'), '8080')
})

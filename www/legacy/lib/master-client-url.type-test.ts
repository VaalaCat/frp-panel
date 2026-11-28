import { parseStreaming } from './stream'
import { terminalWebsocketUrl } from './terminal'
import { ClientType } from './pb/common'

export function verifyMasterClientURLContracts(controller: AbortController) {
  void terminalWebsocketUrl('server-a', ClientType.FRPS, 20, 80)
  void parseStreaming(controller, 'server-a', ClientType.FRPS, ['frp'], () => undefined)
}

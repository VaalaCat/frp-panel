import fs from 'node:fs'
import path from 'node:path'

const localeDir = process.env.WIREGUARD_I18N_DIR || path.join('i18n', 'locales')
const locales = ['zh', 'en'].map((locale) => ({
  name: locale,
  data: JSON.parse(fs.readFileSync(path.join(localeDir, `${locale}.json`), 'utf8')),
}))

const lookup = (value, key) => key.split('.').reduce((current, part) => current?.[part], value)

const wireGuardKeys = [
  'wg.display.unnamedMember',
  'wg.display.deletedMember',
  'wg.display.nameUnavailable',
  'wg.display.technicalInfo',
  'wg.display.displayName',
  'wg.joinWizard.displayName',
  'wg.joinWizard.addressMode',
  'wg.joinWizard.addressAuto',
  'wg.joinWizard.addressManual',
  'wg.form.displayNameConflict',
  'wg.form.addressConflict',
  'wg.form.networkExhausted',
  'wg.networkDetail.memberSummary',
  'wg.routeEvents.added',
  'wg.routeEvents.removed',
  'wg.routeEvents.rawEdgeIds',
  'wg.wireguardList.displayName',
  'wg.wireguardList.interfaceAndAddress',
  'wg.wireguardList.network',
  'wg.wireguardDetail.basicInfo',
  'wg.endpointTable.address',
  'wg.endpointTable.owner',
  'wg.endpointDetail.basicInfo',
  'wg.endpointDetail.owner',
  'wg.link.missingMember',
  'wg.link.dialMode',
  'wg.link.dialModeAuto',
  'wg.link.dialModeActive',
  'wg.link.dialModePassive',
  'wg.link.autoEndpoint',
  'wg.link.passiveEndpoint',
  'wg.linkForm.endpointRequired',
  'wg.linkActions.title',
]

let missing = 0
for (const key of wireGuardKeys) {
  for (const { name, data } of locales) {
    const value = lookup(data, key)
    if (typeof value !== 'string' || value.trim().length === 0) {
      console.error(`MISSING [${name}] ${key}`)
      missing++
    }
  }
}

if (missing > 0) process.exit(1)

console.log(`OK: ${wireGuardKeys.length} WireGuard keys verified in zh+en`)

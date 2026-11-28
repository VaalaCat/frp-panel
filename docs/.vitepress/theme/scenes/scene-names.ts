// 场景名清单：config.mts 的 Markdown 插件与 Scene.vue、DocPage.vue 共用。

export const sceneNames = [
  // 首页三用途场景
  'service-publishing',
  'wireguard-mesh',
  'worker-deploy',
  // 18 篇 v2 文档页头专属等轴测场景
  'iso-overview',
  'iso-install',
  'iso-quickstart',
  'iso-migration',
  'iso-services',
  'iso-ports',
  'iso-private-access',
  'iso-wireguard',
  'iso-wireguard-clients',
  'iso-subnets',
  'iso-workers',
  'iso-console',
  'iso-operations',
  'iso-configuration',
  'iso-master',
  'iso-agent',
  'iso-cli',
  'iso-architecture',
] as const

export type SceneName = (typeof sceneNames)[number]

export const narrowLayoutSceneNames: readonly SceneName[] = [
  'service-publishing',
  'wireguard-mesh',
  'worker-deploy',
]

const sceneNameSet = new Set<string>(sceneNames)

export function isSceneName(value: string): value is SceneName {
  return sceneNameSet.has(value)
}

const pageSceneByPath: Record<string, SceneName> = {
  'getting-started/overview': 'iso-overview',
  'getting-started/install': 'iso-install',
  'getting-started/quickstart': 'iso-quickstart',
  'getting-started/migration': 'iso-migration',
  'guides/services': 'iso-services',
  'guides/ports': 'iso-ports',
  'guides/private-access': 'iso-private-access',
  'guides/wireguard': 'iso-wireguard',
  'guides/wireguard-clients': 'iso-wireguard-clients',
  'guides/subnets': 'iso-subnets',
  'guides/workers': 'iso-workers',
  'guides/console': 'iso-console',
  'guides/operations': 'iso-operations',
  'configuration/overview': 'iso-configuration',
  'configuration/master': 'iso-master',
  'configuration/agent': 'iso-agent',
  'reference/cli': 'iso-cli',
  'reference/architecture': 'iso-architecture',
}

// getPageSceneName 返回 v2 文档页顶部插图的场景名；v1 归档页返回 undefined。
export function getPageSceneName(relativePath: string): SceneName | undefined {
  const match = relativePath.replace(/\\/g, '/').match(/^(?:en\/)?v2\/(.+)\.md$/)
  if (!match) return undefined
  return pageSceneByPath[match[1]]
}

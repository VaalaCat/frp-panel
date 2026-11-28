<script setup lang="ts">
import { computed, type Component } from 'vue'
import IsoAgentScene from './iso/IsoAgentScene.vue'
import IsoArchitectureScene from './iso/IsoArchitectureScene.vue'
import IsoCliScene from './iso/IsoCliScene.vue'
import IsoConfigurationScene from './iso/IsoConfigurationScene.vue'
import IsoConsoleScene from './iso/IsoConsoleScene.vue'
import IsoInstallScene from './iso/IsoInstallScene.vue'
import IsoMasterScene from './iso/IsoMasterScene.vue'
import IsoMigrationScene from './iso/IsoMigrationScene.vue'
import IsoOperationsScene from './iso/IsoOperationsScene.vue'
import IsoOverviewScene from './iso/IsoOverviewScene.vue'
import IsoPortsScene from './iso/IsoPortsScene.vue'
import IsoPrivateAccessScene from './iso/IsoPrivateAccessScene.vue'
import IsoQuickstartScene from './iso/IsoQuickstartScene.vue'
import IsoServicesScene from './iso/IsoServicesScene.vue'
import IsoSubnetsScene from './iso/IsoSubnetsScene.vue'
import IsoWireguardClientsScene from './iso/IsoWireguardClientsScene.vue'
import IsoWireguardScene from './iso/IsoWireguardScene.vue'
import IsoWorkersScene from './iso/IsoWorkersScene.vue'
import ServicePublishingScene from './pillars/ServicePublishingScene.vue'
import WireGuardMeshScene from './pillars/WireGuardMeshScene.vue'
import WorkerDeployScene from './pillars/WorkerDeployScene.vue'
import { isSceneName, narrowLayoutSceneNames, type SceneName } from './scene-names'

const props = withDefaults(
  defineProps<{
    name: SceneName | string
    variant?: 'inline' | 'pillar' | 'band'
  }>(),
  {
    variant: 'inline',
  },
)

const scenes: Record<SceneName, Component> = {
  'service-publishing': ServicePublishingScene,
  'wireguard-mesh': WireGuardMeshScene,
  'worker-deploy': WorkerDeployScene,
  'iso-overview': IsoOverviewScene,
  'iso-install': IsoInstallScene,
  'iso-quickstart': IsoQuickstartScene,
  'iso-migration': IsoMigrationScene,
  'iso-services': IsoServicesScene,
  'iso-ports': IsoPortsScene,
  'iso-private-access': IsoPrivateAccessScene,
  'iso-wireguard': IsoWireguardScene,
  'iso-wireguard-clients': IsoWireguardClientsScene,
  'iso-subnets': IsoSubnetsScene,
  'iso-workers': IsoWorkersScene,
  'iso-console': IsoConsoleScene,
  'iso-operations': IsoOperationsScene,
  'iso-configuration': IsoConfigurationScene,
  'iso-master': IsoMasterScene,
  'iso-agent': IsoAgentScene,
  'iso-cli': IsoCliScene,
  'iso-architecture': IsoArchitectureScene,
}

const activeScene = computed<Component | null>(() => {
  if (!isSceneName(props.name)) return null
  return scenes[props.name]
})

const hasNarrowLayout = computed(() => isSceneName(props.name) && narrowLayoutSceneNames.includes(props.name))
</script>

<template>
  <figure
    v-if="activeScene"
    class="scene-figure"
    :class="`scene-figure--${variant}`"
    :data-scene="name"
  >
    <template v-if="hasNarrowLayout">
      <component :is="activeScene" class="scene-layout--wide" layout="wide" />
      <component :is="activeScene" class="scene-layout--narrow" layout="narrow" />
    </template>
    <component :is="activeScene" v-else />
  </figure>
</template>

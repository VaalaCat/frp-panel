<script setup lang="ts">
// 等轴测立方体勾勒出三个外围节点，中心蓝点与三根辐条组成星形网络。
</script>

<template>
  <svg class="logo-mark" viewBox="0 0 1024 1024" aria-hidden="true" focusable="false">
    <rect class="logo-mark-plate" width="1024" height="1024" rx="232" />
    <g transform="translate(512 530) scale(.86) translate(-512 -512)">
      <path
        d="M252 362L512 212L772 362M252 362V662L512 812L772 662V362"
        class="logo-mark-frame"
        stroke-width="60"
        stroke-linejoin="round"
        stroke-linecap="round"
        fill="none"
      />
      <path
        d="M512 512V812M512 512L252 362M512 512L772 362"
        class="logo-mark-spokes"
        stroke-width="80"
        stroke-linecap="round"
      />
      <circle class="logo-mark-hub" cx="512" cy="512" r="120" />
    </g>
  </svg>
</template>

<style scoped>
.logo-mark {
  display: block;
  width: 28px;
  height: 28px;
  border-radius: 22.65625%;
  --logo-plate: #1c1917;
  --logo-frame: #57534e;
  --logo-spokes: #fafaf9;
  --logo-hub: #60a5fa;
}

.dark .logo-mark {
  --logo-plate: #fafaf9;
  --logo-frame: #c4c0bc;
  --logo-spokes: #1c1917;
  --logo-hub: #3b82f6;
}

.logo-mark-plate {
  fill: var(--logo-plate);
}

.logo-mark-frame {
  stroke: var(--logo-frame);
}

.logo-mark-spokes {
  stroke: var(--logo-spokes);
}

.logo-mark-hub {
  fill: var(--logo-hub);
}
</style>

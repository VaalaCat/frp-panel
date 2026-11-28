<script setup lang="ts">
import { computed, nextTick, onUnmounted, ref, watch } from "vue"
import { useData } from "vitepress"

export interface LightboxImage {
  src: string
  alt: string
  caption?: string
}

const props = defineProps<{ image: LightboxImage | null }>()
const emit = defineEmits<{ (e: "close"): void }>()

const { localeIndex } = useData()
const isEn = computed(() => localeIndex.value === "en")

const dialogEl = ref<HTMLDialogElement>()
const closeButtonEl = ref<HTMLButtonElement>()
const isActualSize = ref(false)
let previousFocus: HTMLElement | null = null

const labels = computed(() =>
  isEn.value
    ? {
        dialog: "Image preview",
        close: "Close",
        actual: "1:1 Zoom",
        fit: "Fit screen",
      }
    : {
        dialog: "放大查看截图",
        close: "关闭",
        actual: "1:1 原图",
        fit: "适应屏幕",
      },
)

function handleBackdropClick(event: MouseEvent) {
  if (event.target === dialogEl.value) emit("close")
}

function handleDialogKeydown(event: KeyboardEvent) {
  if (event.key !== "Tab" || !dialogEl.value) return
  const focusables = Array.from(dialogEl.value.querySelectorAll<HTMLElement>("button:not([disabled])"))
  if (focusables.length === 0) return
  const first = focusables[0]
  const last = focusables[focusables.length - 1]
  if (event.shiftKey && document.activeElement === first) {
    event.preventDefault()
    last.focus()
  } else if (!event.shiftKey && document.activeElement === last) {
    event.preventDefault()
    first.focus()
  }
}

watch(
  () => props.image,
  async (nextImage) => {
    isActualSize.value = false
    if (typeof document === "undefined") return
    if (nextImage) {
      previousFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null
      document.documentElement.classList.add("is-lightbox-open")
      await nextTick()
      if (dialogEl.value && !dialogEl.value.open) {
        dialogEl.value.showModal()
      }
      closeButtonEl.value?.focus()
    } else {
      if (dialogEl.value?.open) {
        dialogEl.value.close()
      }
      document.documentElement.classList.remove("is-lightbox-open")
      await nextTick()
      previousFocus?.focus()
      previousFocus = null
    }
  },
)

onUnmounted(() => {
  if (typeof document !== "undefined") {
    if (dialogEl.value?.open) dialogEl.value.close()
    document.documentElement.classList.remove("is-lightbox-open")
  }
})
</script>

<template>
  <Teleport to="body">
    <dialog
      v-if="image"
      ref="dialogEl"
      class="lightbox-dialog"
      :aria-label="image.alt || labels.dialog"
      @cancel.prevent="emit('close')"
      @click="handleBackdropClick"
      @keydown="handleDialogKeydown"
    >
      <div class="lightbox-shell">
        <div class="lightbox-toolbar">
          <p class="lightbox-title">{{ image.caption || image.alt }}</p>
          <div class="lightbox-actions">
            <button
              class="lightbox-btn"
              type="button"
              :aria-pressed="isActualSize"
              @click="isActualSize = !isActualSize"
            >
              {{ isActualSize ? labels.fit : labels.actual }}
            </button>
            <button ref="closeButtonEl" class="lightbox-btn lightbox-btn--close" type="button" @click="emit('close')">
              {{ labels.close }} · Esc
            </button>
          </div>
        </div>

        <div class="lightbox-stage" :class="{ 'is-actual': isActualSize }" @click.self="emit('close')">
          <img
            class="lightbox-img"
            :class="{ 'is-actual': isActualSize }"
            :src="image.src"
            :alt="image.alt"
            @click="isActualSize = !isActualSize"
          />
        </div>
      </div>
    </dialog>
  </Teleport>
</template>

<style scoped>
.lightbox-dialog {
  position: fixed;
  inset: 0;
  width: 100vw;
  height: 100dvh;
  max-width: none;
  max-height: none;
  margin: 0;
  padding: 0;
  border: 0;
  background: transparent;
  color: inherit;
}

.lightbox-dialog::backdrop {
  background: color-mix(in srgb, var(--paper) 92%, var(--ink));
  backdrop-filter: blur(8px);
  -webkit-backdrop-filter: blur(8px);
}

.lightbox-shell {
  display: flex;
  flex-direction: column;
  width: 100%;
  height: 100%;
}

.lightbox-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  flex: none;
  padding: 12px 20px;
  border-bottom: 1px solid var(--rule);
  background: var(--paper-raised);
}

.lightbox-title {
  margin: 0;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--ink);
  font-size: 0.875rem;
  font-weight: 500;
}

.lightbox-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  flex: none;
}

.lightbox-btn {
  height: 32px;
  padding: 0 12px;
  border: 1px solid var(--rule-strong);
  border-radius: 8px;
  background: var(--paper);
  color: var(--ink);
  font-family: var(--font-code);
  font-size: 0.75rem;
  cursor: pointer;
}

.lightbox-btn:hover {
  border-color: var(--signal);
  color: var(--signal);
}

.lightbox-btn--close {
  background: var(--ink);
  border-color: var(--ink);
  color: var(--paper);
}

.lightbox-btn--close:hover {
  background: var(--ink-soft);
  border-color: var(--ink-soft);
  color: var(--paper);
}

.lightbox-stage {
  flex: 1;
  min-height: 0;
  display: grid;
  place-items: center;
  padding: 20px;
  overflow: auto;
}

.lightbox-stage.is-actual {
  display: block;
  text-align: center;
}

.lightbox-img {
  display: block;
  max-width: min(94vw, 1440px);
  max-height: calc(100dvh - 104px);
  width: auto;
  height: auto;
  border: 1px solid var(--rule-strong);
  border-radius: 10px;
  background: var(--paper-raised);
  box-shadow: 0 20px 60px -20px color-mix(in srgb, var(--ink) 35%, transparent);
  cursor: zoom-in;
}

.lightbox-img.is-actual {
  display: inline-block;
  max-width: none;
  max-height: none;
  cursor: zoom-out;
}

@media (max-width: 719px) {
  .lightbox-toolbar {
    padding: 10px 14px;
  }

  .lightbox-stage {
    padding: 12px;
  }
}
</style>

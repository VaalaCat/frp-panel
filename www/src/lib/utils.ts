import { createCn } from "cn/config"

// 排版和链接角色不属于文字颜色，合并时必须保留组件的主题对比色。
export const cn = createCn({
  extend: {
    classGroups: {
      "font-size": [
        { text: ["title", "section", "body", "ui", "table", "metric"] },
      ],
      "project-link": ["text-link", "text-help"],
    },
  },
})

// 只有被省略的文字需要完整文本提示；已完整显示时不重复弹出相同内容。
export function updateOverflowTitle({
  currentTarget,
}: {
  currentTarget: HTMLElement
}) {
  if (currentTarget.scrollWidth > currentTarget.clientWidth)
    currentTarget.title = currentTarget.textContent?.trim() ?? ""
  else currentTarget.removeAttribute("title")
}

// 点击一个指向对象 URL 的下载链接；立即释放 URL 时部分浏览器还没开始下载，所以 1 秒后再释放。
export function downloadBlob(blob: Blob, filename: string) {
  const url = URL.createObjectURL(blob)
  const link = document.createElement("a")
  link.href = url
  link.download = filename
  document.body.append(link)
  link.click()
  link.remove()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

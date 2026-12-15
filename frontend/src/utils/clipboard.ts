/**
 * 复制文本到剪贴板。
 * Clipboard API 仅在安全上下文（HTTPS / localhost）可用，管理台常经
 * http://局域网IP 访问时 navigator.clipboard 为 undefined，需回退到
 * execCommand（依赖用户点击手势，在点击回调里调用即可生效）。
 */
export async function copyText(text: string): Promise<boolean> {
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text)
      return true
    }
  } catch {
    // 权限被拒或上下文受限，走下方回退
  }
  return legacyCopy(text)
}

/**
 * execCommand 回退。
 *
 * 不在 JS 层按 UA 区分 iOS：切到「桌面版网站」时手机 UA 会伪装成 Mac，
 * 按 UA 分支会导致移动版与桌面版走不同选区逻辑。旧实现给 iOS 的 textarea
 * 调 Range.selectNodeContents，反而会破坏选区，使 execCommand('copy') 返回 false。
 * 这里统一使用 focus + select + setSelectionRange；若浏览器仍拒绝，再用
 * contenteditable 选区兜底。
 */
function legacyCopy(text: string): boolean {
  if (typeof document.execCommand !== 'function') return false
  return copyFromTextarea(text) || copyFromContentEditable(text)
}

function copyFromTextarea(text: string): boolean {
  const ta = document.createElement('textarea')
  ta.value = text
  ta.readOnly = true
  ta.tabIndex = -1
  ta.setAttribute('aria-hidden', 'true')
  ta.setAttribute('inputmode', 'none')
  // 保留在视口内并设为透明，避免部分移动浏览器跳过视口外节点的选区。
  ta.style.position = 'fixed'
  ta.style.top = '0'
  ta.style.left = '0'
  ta.style.width = '1px'
  ta.style.height = '1px'
  ta.style.padding = '0'
  ta.style.border = '0'
  ta.style.outline = '0'
  ta.style.background = 'transparent'
  ta.style.color = 'transparent'
  ta.style.opacity = '0'
  ta.style.fontSize = '16px'
  document.body.appendChild(ta)
  try {
    ta.focus({ preventScroll: true })
    ta.select()
    ta.setSelectionRange(0, text.length)
    return document.execCommand('copy')
  } catch {
    return false
  } finally {
    cleanupCopyNode(ta)
  }
}

function copyFromContentEditable(text: string): boolean {
  if (typeof document.createRange !== 'function' || typeof window.getSelection !== 'function') return false

  const holder = document.createElement('div')
  holder.contentEditable = 'true'
  holder.textContent = text
  holder.tabIndex = -1
  holder.setAttribute('aria-hidden', 'true')
  holder.setAttribute('inputmode', 'none')
  holder.style.position = 'fixed'
  holder.style.top = '0'
  holder.style.left = '0'
  holder.style.width = '1px'
  holder.style.height = '1px'
  holder.style.overflow = 'hidden'
  holder.style.whiteSpace = 'pre'
  holder.style.opacity = '0'
  holder.style.fontSize = '16px'
  document.body.appendChild(holder)

  const sel = window.getSelection()
  try {
    const range = document.createRange()
    range.selectNodeContents(holder)
    sel?.removeAllRanges()
    sel?.addRange(range)
    return document.execCommand('copy')
  } catch {
    return false
  } finally {
    sel?.removeAllRanges()
    cleanupCopyNode(holder)
  }
}

function cleanupCopyNode(node: HTMLElement): void {
  if (document.activeElement === node && typeof node.blur === 'function') node.blur()
  node.remove()
}

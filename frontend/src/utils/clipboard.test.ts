import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { copyText } from './clipboard'

const originalClipboard = Object.getOwnPropertyDescriptor(navigator, 'clipboard')
const originalExecCommand = Object.getOwnPropertyDescriptor(document, 'execCommand')

function setClipboard(value: unknown) {
  Object.defineProperty(navigator, 'clipboard', {
    configurable: true,
    value,
  })
}

function setExecCommand(fn: ((command: string) => boolean) | undefined) {
  Object.defineProperty(document, 'execCommand', {
    configurable: true,
    value: fn,
  })
}

beforeEach(() => {
  document.body.innerHTML = ''
})

afterEach(() => {
  if (originalClipboard) Object.defineProperty(navigator, 'clipboard', originalClipboard)
  else Reflect.deleteProperty(navigator, 'clipboard')
  if (originalExecCommand) Object.defineProperty(document, 'execCommand', originalExecCommand)
  else Reflect.deleteProperty(document, 'execCommand')
  vi.restoreAllMocks()
})

describe('copyText', () => {
  it('安全上下文优先使用 Clipboard API', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    setClipboard({ writeText })

    await expect(copyText('sk-xt-demo')).resolves.toBe(true)
    expect(writeText).toHaveBeenCalledWith('sk-xt-demo')
  })

  it('Clipboard API 不可用时通过 textarea 选区回退', async () => {
    setClipboard(undefined)
    const execCommand = vi.fn((command: string) => command === 'copy')
    setExecCommand(execCommand)
    const select = vi.spyOn(HTMLTextAreaElement.prototype, 'select')
    const setSelectionRange = vi.spyOn(HTMLTextAreaElement.prototype, 'setSelectionRange')

    await expect(copyText('sk-xt-mobile')).resolves.toBe(true)

    expect(execCommand).toHaveBeenCalledWith('copy')
    expect(select).toHaveBeenCalledOnce()
    expect(setSelectionRange).toHaveBeenCalledWith(0, 'sk-xt-mobile'.length)
    expect(document.querySelector('textarea')).toBeNull()
  })

  it('手机 UA 不再进入不同的 Range 分支，桌面模式与移动模式行为一致', async () => {
    setClipboard(undefined)
    setExecCommand(vi.fn(() => true))
    const select = vi.spyOn(HTMLTextAreaElement.prototype, 'select')
    const originalUA = Object.getOwnPropertyDescriptor(Navigator.prototype, 'userAgent')

    try {
      Object.defineProperty(navigator, 'userAgent', {
        configurable: true,
        value: 'Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 Version/18.0 Mobile/15E148 Safari/604.1',
      })

      await expect(copyText('mobile-copy')).resolves.toBe(true)
      expect(select).toHaveBeenCalledOnce()
    } finally {
      if (originalUA) Object.defineProperty(Navigator.prototype, 'userAgent', originalUA)
      else Reflect.deleteProperty(navigator, 'userAgent')
    }
  })

  it('Clipboard API 拒绝后回到同步回退路径', async () => {
    setClipboard({ writeText: vi.fn().mockRejectedValue(new Error('NotAllowedError')) })
    const execCommand = vi.fn(() => true)
    setExecCommand(execCommand)

    await expect(copyText('fallback')).resolves.toBe(true)
    expect(execCommand).toHaveBeenCalledWith('copy')
  })

  it('textarea 回退失败时尝试 contenteditable 兜底', async () => {
    setClipboard(undefined)
    let calls = 0
    setExecCommand(
      vi.fn(() => {
        calls += 1
        return calls > 1
      }),
    )

    await expect(copyText('contenteditable-fallback')).resolves.toBe(true)

    expect(calls).toBe(2)
    expect(document.body.children).toHaveLength(0)
  })

  it('所有复制方式均不可用时返回 false 且不遗留临时节点', async () => {
    setClipboard(undefined)
    setExecCommand(undefined)

    await expect(copyText('cannot-copy')).resolves.toBe(false)
    expect(document.body.children).toHaveLength(0)
  })
})

/**
 * jsdom 没有 canvas 实现（`getContext('2d')` 返回 null），而 ECharts 的渲染器
 * 启动时就会 `getContext('2d')` 并直接抛错。
 *
 * 这里给出一个只够 ECharts 跑通渲染/销毁测试的 2D 上下文桩：
 * - 未知方法通过 Proxy 一律返回 noop，避免升级后炸；
 * - 只有 `measureText` / 渐变 / `getImageData` 返回可用的结构，因为图表会读它们的字段。
 */

const NOOP = () => undefined

type Ctx = Record<string, unknown> & {
  measureText: (t: string) => { width: number }
  createLinearGradient: () => { addColorStop: (offset: number, color: string) => void }
  createRadialGradient: () => { addColorStop: (offset: number, color: string) => void }
  createPattern: () => unknown
  getImageData: (x: number, y: number, w: number, h: number) => { data: Uint8ClampedArray; width: number; height: number }
  createImageData: (w: number, h: number) => { data: Uint8ClampedArray; width: number; height: number }
  getLineDash: () => number[]
  canvas: HTMLCanvasElement
}

const gradient = () => ({ addColorStop: NOOP })
const imageData = (w: number, h: number) => ({ data: new Uint8ClampedArray(Math.max(0, w * h * 4)), width: w, height: h })

function measure(text: string): { width: number } {
  return { width: String(text).length * 6.2 }
}

function makeContext(canvas: HTMLCanvasElement): Ctx {
  const base: Record<string, unknown> = {
    canvas,
    fillStyle: '#000',
    strokeStyle: '#000',
    lineWidth: 1,
    globalAlpha: 1,
    globalCompositeOperation: 'source-over',
    font: '12px sans-serif',
    textAlign: 'center',
    textBaseline: 'middle',
    lineCap: 'butt',
    lineJoin: 'miter',
    miterLimit: 10,
    shadowBlur: 0,
    shadowColor: 'transparent',
    lineDashOffset: 0,
    measureText: measure,
    createLinearGradient: gradient,
    createRadialGradient: gradient,
    createPattern: () => null,
    getImageData: (_x: number, _y: number, w: number, h: number) => imageData(w, h),
    createImageData: (w: number, h: number) => imageData(w, h),
    getLineDash: () => [],
    isPointInPath: () => false,
    getTransform: () => ({ a: 1, b: 0, c: 0, d: 1, e: 0, f: 0 }),
  }
  return new Proxy(base, {
    get: (t, k: string) => (k in t ? t[k] : NOOP),
    set: (t, k: string, v) => {
      t[k] = v
      return true
    },
  }) as Ctx
}

/** 给 jsdom 打上 canvas 补丁（幂等）。 */
export function installCanvasStub(): void {
  const proto = globalThis.HTMLCanvasElement?.prototype
  if (!proto || (proto as { __xtkStub?: boolean }).__xtkStub) return
  ;(proto as { __xtkStub?: boolean }).__xtkStub = true
  proto.getContext = function getContext(this: HTMLCanvasElement, kind: string) {
    return kind === '2d' ? makeContext(this) : null
  } as HTMLCanvasElement['getContext']
  proto.toDataURL = () => 'data:image/png;base64,'
  proto.getBoundingClientRect = function getBoundingClientRect(this: HTMLCanvasElement) {
    const w = Number.parseFloat(this.style.width) || this.width || 300
    const h = Number.parseFloat(this.style.height) || this.height || 150
    return { x: 0, y: 0, left: 0, top: 0, right: w, bottom: h, width: w, height: h, toJSON: () => ({}) } as DOMRect
  }
}

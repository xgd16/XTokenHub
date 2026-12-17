import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
} from 'react'
import type {
  KeyboardEvent as ReactKeyboardEvent,
  PointerEvent as ReactPointerEvent,
} from 'react'
import { Button, Tooltip } from 'antd'
import {
  CompressOutlined,
  FullscreenExitOutlined,
  FullscreenOutlined,
  MinusOutlined,
  PlusOutlined,
  ReloadOutlined,
} from '@ant-design/icons'
import {
  forceCollide,
  forceLink,
  forceManyBody,
  forceSimulation,
  forceX,
  forceY,
  type SimulationLinkDatum,
  type SimulationNodeDatum,
} from 'd3-force'
import type {
  MemoryGraph as GraphData,
  MemoryGraphNode,
  MemoryKind,
  MemoryLinkRelation,
} from '../api/memory'
import { kindLabel, namespaceColor } from '../utils/memoryMeta'
import { useChartPalette, type ChartPalette } from '../theme'
import '../styles/memory-graph.css'

// 节点/图例着色与星图卡片同源（utils/memoryMeta），从此处再导出以保持既有引用。
export { namespaceColor }

/** 画布中每张记忆卡片的统一尺寸（SVG 用户坐标）。 */
export const NODE_WIDTH = 168
export const NODE_HEIGHT = 44

const NODE_GAP_X = 12
const NODE_GAP_Y = 14
const NODE_PITCH_X = NODE_WIDTH + NODE_GAP_X
const NODE_PITCH_Y = NODE_HEIGHT + NODE_GAP_Y
const MIN_ZOOM = 0.28
const MAX_ZOOM = 2.6

interface RelationStyle {
  label: string
  color: (pal: ChartPalette) => string
  dash: boolean
  directed: boolean
}

const RELATION_STYLE: Record<MemoryLinkRelation, RelationStyle> = {
  related: { label: '相关', color: (p) => p.accent, dash: false, directed: false },
  supersedes: { label: '替代', color: (p) => p.amber, dash: true, directed: true },
  conflicts: { label: '冲突', color: (p) => p.coral, dash: true, directed: true },
  derived_from: { label: '派生自', color: (p) => p.violet, dash: true, directed: true },
}
const RELATIONS = Object.keys(RELATION_STYLE) as MemoryLinkRelation[]

/** 后端新增的关系类型兜底为「相关」样式。 */
function relationStyle(rel: string): RelationStyle {
  return RELATION_STYLE[rel as MemoryLinkRelation] ?? RELATION_STYLE.related
}

function clamp(v: number, lo: number, hi: number): number {
  return Math.min(hi, Math.max(lo, v))
}

/** 节点视觉权重：重要度为主、关联度为辅，置顶略微加权（只影响相对大小）。 */
function rawWeight(n: MemoryGraphNode): number {
  return n.importance * 2 + Math.min(n.degree, 8) * 1.2 + (n.pinned ? 3 : 0)
}

// ---- 数据准备 ----

export interface PreparedNode {
  id: number
  title: string
  namespace: string
  kind: MemoryKind
  importance: number
  pinned: boolean
  degree: number
  /** 归一化到 0~100，用于描边强调。 */
  weight: number
  nsColor: string
  orphan: boolean
}

export interface PreparedEdge {
  id: number
  from_id: number
  to_id: number
  relation: MemoryLinkRelation
  note: string
}

export interface PreparedGraph {
  nodes: PreparedNode[]
  edges: PreparedEdge[]
  /** 按名称排序的命名空间（顺序稳定 → 颜色跨刷新不跳），附出现次数。 */
  namespaces: { name: string; color: string; count: number }[]
  /** 图例上展示的关系类型与数量。 */
  relCounts: { rel: MemoryLinkRelation; count: number }[]
  /** 当前图内没有任何可见关系的节点数。 */
  orphanCount: number
}

/** 图数据 → 可渲染节点/边与图例统计（纯函数，便于测试）。 */
export function prepareGraph(graph: GraphData): PreparedGraph {
  const nodeIds = new Set(graph.nodes.map((n) => n.id))
  const validEdges: PreparedEdge[] = graph.edges
    .filter((e) => nodeIds.has(e.from_id) && nodeIds.has(e.to_id))
    .map((e) => ({
      id: e.id,
      from_id: e.from_id,
      to_id: e.to_id,
      relation: e.relation,
      note: e.note ?? '',
    }))

  const actualDegree = new Map<number, number>()
  validEdges.forEach((e) => {
    actualDegree.set(e.from_id, (actualDegree.get(e.from_id) ?? 0) + 1)
    actualDegree.set(e.to_id, (actualDegree.get(e.to_id) ?? 0) + 1)
  })

  // 取色按名字排序而不是按数量，否则节点增减会让颜色整片跳变。
  const nsCount = new Map<string, number>()
  graph.nodes.forEach((n) => nsCount.set(n.namespace, (nsCount.get(n.namespace) ?? 0) + 1))
  const namespaces = Array.from(nsCount, ([name, count]) => ({ name, color: namespaceColor(name), count }))
    .sort((a, b) => a.name.localeCompare(b.name, 'zh-Hans-CN'))

  const raws = graph.nodes.map(rawWeight)
  const lo = raws.length ? Math.min(...raws) : 0
  const hi = raws.length ? Math.max(...raws) : 0
  const span = hi - lo || 1

  const nodes: PreparedNode[] = graph.nodes.map((n, i) => {
    const degree = actualDegree.get(n.id) ?? 0
    return {
      id: n.id,
      title: n.title || '（无标题）',
      namespace: n.namespace,
      kind: n.kind,
      importance: n.importance,
      pinned: n.pinned,
      degree,
      weight: Math.round(((raws[i] - lo) / span) * 100),
      nsColor: namespaceColor(n.namespace),
      orphan: degree === 0,
    }
  })

  const relCount = new Map<MemoryLinkRelation, number>()
  validEdges.forEach((e) => relCount.set(e.relation, (relCount.get(e.relation) ?? 0) + 1))

  return {
    nodes,
    edges: validEdges,
    namespaces,
    relCounts: RELATIONS
      .map((rel) => ({ rel, count: relCount.get(rel) ?? 0 }))
      .filter((r) => r.count > 0),
    orphanCount: nodes.filter((n) => n.orphan).length,
  }
}

// ---- 宽屏力导向布局 ----

export interface Point {
  x: number
  y: number
}

export interface OrphanRegion {
  x: number
  y: number
  width: number
  height: number
  count: number
}

export interface GraphLayout {
  positions: Record<number, Point>
  orphanRegion: OrphanRegion | null
}

interface ForceNode extends SimulationNodeDatum {
  id: number
  namespace: string
  x: number
  y: number
  anchorX: number
  anchorY: number
  anchorStrength: number
}

interface ForceLink extends SimulationLinkDatum<ForceNode> {
  relation: MemoryLinkRelation
}

function seededRandom(seed: number): () => number {
  let a = seed >>> 0
  return () => {
    a += 0x6d2b79f5
    let t = a
    t = Math.imul(t ^ (t >>> 15), t | 1)
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61)
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296
  }
}

function connectedComponents(nodes: PreparedNode[], edges: PreparedEdge[]): PreparedNode[][] {
  const byId = new Map(nodes.map((n) => [n.id, n]))
  const adj = new Map<number, number[]>()
  nodes.forEach((n) => adj.set(n.id, []))
  edges.forEach((e) => {
    adj.get(e.from_id)?.push(e.to_id)
    adj.get(e.to_id)?.push(e.from_id)
  })

  const seen = new Set<number>()
  const components: PreparedNode[][] = []
  nodes.forEach((start) => {
    if (seen.has(start.id)) return
    const stack = [start.id]
    const comp: PreparedNode[] = []
    seen.add(start.id)
    while (stack.length > 0) {
      const id = stack.pop()!
      const n = byId.get(id)
      if (n) comp.push(n)
      for (const next of adj.get(id) ?? []) {
        if (!seen.has(next)) {
          seen.add(next)
          stack.push(next)
        }
      }
    }
    comp.sort((a, b) => a.namespace.localeCompare(b.namespace, 'zh-Hans-CN') || a.id - b.id)
    components.push(comp)
  })
  components.sort((a, b) => b.length - a.length || a[0].id - b[0].id)
  return components
}

function resolveNodeCollisions(nodes: ForceNode[], bounds: { x: number; y: number; w: number; h: number }): void {
  const minX = bounds.x + NODE_WIDTH / 2
  const maxX = bounds.x + bounds.w - NODE_WIDTH / 2
  const minY = bounds.y + NODE_HEIGHT / 2
  const maxY = bounds.y + bounds.h - NODE_HEIGHT / 2

  for (let iter = 0; iter < 120; iter += 1) {
    let moved = false
    for (let i = 0; i < nodes.length; i += 1) {
      const a = nodes[i]
      for (let j = i + 1; j < nodes.length; j += 1) {
        const b = nodes[j]
        let dx = b.x - a.x
        let dy = b.y - a.y
        if (Math.abs(dx) >= NODE_PITCH_X || Math.abs(dy) >= NODE_PITCH_Y) continue

        if (dx === 0 && dy === 0) {
          dx = ((i + j) % 2 === 0 ? 1 : -1) * 0.01
          dy = ((i * 3 + j) % 2 === 0 ? 1 : -1) * 0.01
        }
        const overlapX = NODE_PITCH_X - Math.abs(dx)
        const overlapY = NODE_PITCH_Y - Math.abs(dy)
        if (overlapX <= 0 || overlapY <= 0) continue

        moved = true
        if (overlapX < overlapY) {
          const push = overlapX * 0.52
          const dir = dx >= 0 ? 1 : -1
          a.x -= dir * push
          b.x += dir * push
        } else {
          const push = overlapY * 0.52
          const dir = dy >= 0 ? 1 : -1
          a.y -= dir * push
          b.y += dir * push
        }
      }
    }

    nodes.forEach((n) => {
      n.x = maxX >= minX ? clamp(n.x, minX, maxX) : bounds.x + bounds.w / 2
      n.y = maxY >= minY ? clamp(n.y, minY, maxY) : bounds.y + bounds.h / 2
    })
    if (!moved) break
  }
}

/**
 * 将图布局到与画布同宽高比的横向空间，并返回每个节点的世界坐标。
 * - 连通块用 d3-force 保留拓扑接近性；
 * - 最终归一化到宽屏工作区，避免力导向图缩成中间一小团；
 * - 无关系节点单独放进底部虚线区域，避免堆在圆心；
 * - 卡片矩形碰撞收敛，尽量保证标题互不遮挡。
 */
export function layoutGraph(
  prep: PreparedGraph,
  width: number,
  height: number,
  seed = 0,
): GraphLayout {
  const safeW = Math.max(360, width)
  const safeH = Math.max(300, height)
  const padX = 34
  const padY = 26
  const contentX = padX
  const contentY = padY
  const contentW = Math.max(292, safeW - padX * 2)
  const contentH = Math.max(248, safeH - padY * 2)

  const linked = prep.nodes.filter((n) => !n.orphan)
  const orphans = prep.nodes.filter((n) => n.orphan)
  const positions: Record<number, Point> = {}

  let linkedBox = { x: contentX, y: contentY, w: contentW, h: 0 }
  if (linked.length > 0) {
    const maxOrphanCols = Math.max(
      1,
      Math.min(orphans.length || 1, Math.floor((contentW + NODE_GAP_X) / NODE_PITCH_X)),
    )
    const orphanColsGuess = orphans.length > 0
      ? Math.min(maxOrphanCols, Math.max(1, Math.ceil(Math.sqrt(orphans.length * 1.5))))
      : 0
    const orphanRowsGuess = orphanColsGuess > 0 ? Math.ceil(orphans.length / orphanColsGuess) : 0
    const orphanBandGuess = orphanRowsGuess > 0
      ? 28 + orphanRowsGuess * NODE_HEIGHT + (orphanRowsGuess - 1) * NODE_GAP_Y + 16
      : 0
    const linkedH = Math.max(
      170,
      contentH - orphanBandGuess - (orphans.length > 0 ? 20 : 0),
    )

    // 节点过多时扩展世界范围再交给视口 fit；不硬挤成重叠卡片。
    const density = (linked.length * NODE_PITCH_X * NODE_PITCH_Y) / Math.max(1, contentW * linkedH)
    const expand = density > 0.62 ? Math.min(1.9, Math.sqrt(density / 0.62)) : 1
    const layoutW = contentW * expand
    const layoutH = linkedH * expand
    linkedBox = {
      x: safeW / 2 - layoutW / 2,
      y: contentY,
      w: layoutW,
      h: layoutH,
    }

    const components = connectedComponents(linked, prep.edges)
    const compCount = components.length
    const compCols = compCount === 1
      ? 1
      : Math.max(1, Math.ceil(Math.sqrt(compCount * linkedBox.w / linkedBox.h)))
    const compRows = Math.ceil(compCount / compCols)
    const cellW = linkedBox.w / compCols
    const cellH = linkedBox.h / compRows

    const simNodes: ForceNode[] = []
    components.forEach((comp, ci) => {
      const col = ci % compCols
      const row = Math.floor(ci / compCols)
      const rect = compCount === 1
        ? linkedBox
        : {
            x: linkedBox.x + col * cellW + 12,
            y: linkedBox.y + row * cellH + 12,
            w: Math.max(NODE_WIDTH, cellW - 24),
            h: Math.max(NODE_HEIGHT, cellH - 24),
          }
      const cx = rect.x + rect.w / 2
      const cy = rect.y + rect.h / 2
      const maxRx = Math.max(0, rect.w / 2 - NODE_WIDTH / 2 - 8)
      const maxRy = Math.max(0, rect.h / 2 - NODE_HEIGHT / 2 - 8)
      const angleOffset = (seededRandom(seed * 997 + ci * 53 + 11)() * Math.PI * 2)

      comp.forEach((n, ni) => {
        const ratio = comp.length === 1 ? 0 : Math.sqrt((ni + 0.6) / comp.length)
        const angle = ni * 2.399963229728653 + angleOffset
        simNodes.push({
          id: n.id,
          namespace: n.namespace,
          x: cx + Math.cos(angle) * maxRx * ratio,
          y: cy + Math.sin(angle) * maxRy * ratio,
          anchorX: cx,
          anchorY: cy,
          anchorStrength: compCount > 1 ? 0.07 : 0.006,
        })
      })
    })

    const simLinks: ForceLink[] = prep.edges.map((e) => ({
      source: e.from_id,
      target: e.to_id,
      relation: e.relation,
    }))

    const maxDist = Math.max(360, Math.min(760, Math.max(linkedBox.w, linkedBox.h) * 0.5))
    const sim = forceSimulation<ForceNode>(simNodes)
      .randomSource(seededRandom(seed * 131 + 7))
      .force(
        'link',
        forceLink<ForceNode, ForceLink>(simLinks)
          .id((d) => d.id)
          .distance((d) => (d.relation === 'related' ? 152 : 184))
          .strength((d) => (d.relation === 'related' ? 0.52 : 0.78)),
      )
      .force('charge', forceManyBody<ForceNode>().strength(-185).distanceMax(maxDist))
      .force('collide', forceCollide<ForceNode>().radius(46).strength(0.86).iterations(2))
      .force(
        'x',
        forceX<ForceNode>((d) => d.anchorX).strength((d) => d.anchorStrength),
      )
      .force(
        'y',
        forceY<ForceNode>((d) => d.anchorY).strength((d) => d.anchorStrength),
      )
      .stop()
    sim.tick(280)

    // 归一化到工作区：单连通块按节点数控制铺陈比例，大图几乎吃满整张画布。
    const minX = Math.min(...simNodes.map((n) => n.x))
    const maxX = Math.max(...simNodes.map((n) => n.x))
    const minY = Math.min(...simNodes.map((n) => n.y))
    const maxY = Math.max(...simNodes.map((n) => n.y))
    const spanX = maxX - minX
    const spanY = maxY - minY
    const fill = compCount > 1
      ? 0.9
      : linked.length >= 24
        ? 1
        : linked.length >= 8
          ? 0.86
          : linked.length >= 4
            ? 0.7
            : linked.length === 2
              ? 0.5
              : 0.2
    const targetW = Math.max(
      NODE_WIDTH,
      linkedBox.w * fill,
    )
    const targetH = Math.max(
      NODE_HEIGHT,
      linkedBox.h * Math.min(1, fill + (linked.length >= 8 ? 0.12 : 0.05)),
    )
    const centerX = linkedBox.x + linkedBox.w / 2
    const centerY = linkedBox.y + linkedBox.h / 2
    const targetMinX = centerX - targetW / 2 + NODE_WIDTH / 2
    const targetMaxX = centerX + targetW / 2 - NODE_WIDTH / 2
    const targetMinY = centerY - targetH / 2 + NODE_HEIGHT / 2
    const targetMaxY = centerY + targetH / 2 - NODE_HEIGHT / 2

    simNodes.forEach((n) => {
      if (spanX > 0.01) {
        n.x = targetMinX + ((n.x - minX) / spanX) * (targetMaxX - targetMinX)
      } else {
        n.x = centerX
      }
      if (spanY > 0.01) {
        n.y = targetMinY + ((n.y - minY) / spanY) * (targetMaxY - targetMinY)
      } else {
        n.y = centerY
      }
    })

    resolveNodeCollisions(simNodes, linkedBox)
    simNodes.forEach((n) => {
      positions[n.id] = { x: n.x, y: n.y }
    })
  }

  let orphanRegion: OrphanRegion | null = null
  if (orphans.length > 0) {
    const linkedBottom = linked.length > 0 ? linkedBox.y + linkedBox.h : contentY
    const regionX = linked.length > 0 ? linkedBox.x : contentX
    const regionW = linked.length > 0 ? linkedBox.w : contentW
    const maxCols = Math.max(1, Math.floor((regionW + NODE_GAP_X) / NODE_PITCH_X))
    const cols = Math.min(maxCols, Math.max(1, Math.ceil(Math.sqrt(orphans.length * 1.5))))
    const rows = Math.ceil(orphans.length / cols)
    const gridW = cols * NODE_WIDTH + (cols - 1) * NODE_GAP_X
    const gridH = rows * NODE_HEIGHT + (rows - 1) * NODE_GAP_Y
    const orphanTop = linked.length > 0
      ? linkedBottom + 26
      : contentY + Math.max(0, (contentH - gridH - 24) / 2)
    const startX = regionX + (regionW - gridW) / 2 + NODE_WIDTH / 2
    const contentTop = orphanTop + 22

    orphans.forEach((n, i) => {
      const col = i % cols
      const row = Math.floor(i / cols)
      positions[n.id] = {
        x: startX + col * NODE_PITCH_X,
        y: contentTop + NODE_HEIGHT / 2 + row * NODE_PITCH_Y,
      }
    })
    orphanRegion = {
      x: regionX,
      y: orphanTop,
      width: regionW,
      height: 28 + gridH,
      count: orphans.length,
    }
  }

  // 所有节点都按 id 写一份，防止极端数据缺坐标。
  prep.nodes.forEach((n) => {
    if (!positions[n.id]) positions[n.id] = { x: safeW / 2, y: safeH / 2 }
  })
  return { positions, orphanRegion }
}

function boundsOfPositions(positions: Record<number, Point>, nodes: PreparedNode[]) {
  let minX = Infinity
  let minY = Infinity
  let maxX = -Infinity
  let maxY = -Infinity
  nodes.forEach((n) => {
    const p = positions[n.id]
    if (!p) return
    minX = Math.min(minX, p.x - NODE_WIDTH / 2)
    maxX = Math.max(maxX, p.x + NODE_WIDTH / 2)
    minY = Math.min(minY, p.y - NODE_HEIGHT / 2)
    maxY = Math.max(maxY, p.y + NODE_HEIGHT / 2)
  })
  if (!Number.isFinite(minX)) return { minX: 0, minY: 0, maxX: 0, maxY: 0, width: 0, height: 0 }
  return { minX, minY, maxX, maxY, width: maxX - minX, height: maxY - minY }
}

function fitViewport(
  positions: Record<number, Point>,
  nodes: PreparedNode[],
  width: number,
  height: number,
): Viewport {
  const b = boundsOfPositions(positions, nodes)
  if (b.width === 0 || b.height === 0) return { x: width / 2, y: height / 2, k: 1 }
  const padding = width < 560 ? 18 : 34
  const fitK = Math.min((width - padding * 2) / b.width, (height - padding * 2) / b.height)
  // 节点多且视口窄时，宁可让用户平移查看，也不把标题缩到看不清。
  const readableFloor = nodes.length >= 20
    ? (width < 720 ? 0.82 : width < 1000 ? 0.72 : 0.56)
    : 0.5
  const k = clamp(Math.max(fitK, readableFloor), MIN_ZOOM, 1.15)
  return {
    k,
    x: width / 2 - ((b.minX + b.maxX) / 2) * k,
    y: height / 2 - ((b.minY + b.maxY) / 2) * k,
  }
}

// ---- 文本与路径辅助 ----

function charUnits(ch: string): number {
  if (/[\u2e80-\u9fff\uff00-\uffef]/.test(ch)) return 1
  if (/[MW@#%&]/.test(ch)) return 0.86
  if (/[ilI1.,:;'|!]/.test(ch)) return 0.32
  return 0.56
}

function textUnits(text: string): number {
  return Array.from(text).reduce((sum, ch) => sum + charUnits(ch), 0)
}

/** 把连续英文/数字保留成词，避免「Markdown」被硬拆成「Ma / rkdown」。 */
function titleTokens(clean: string): string[] {
  const raw = clean.match(/[A-Za-z0-9_./:@+~%=?&;#-]+|\s+|./gu) ?? []
  const tokens: string[] = []
  raw.forEach((token) => {
    if (/^\s+$/.test(token)) {
      if (tokens.length > 0 && tokens[tokens.length - 1] !== ' ') tokens.push(' ')
      return
    }
    if (textUnits(token) > 18) {
      Array.from(token).forEach((ch) => tokens.push(ch))
      return
    }
    tokens.push(token)
  })
  if (tokens[tokens.length - 1] === ' ') tokens.pop()
  return tokens
}

/** 两行标题：CJK 约 12 字/行，英文单词优先整词换行，超出后省略。 */
export function wrapTitle(title: string, maxUnits = 12): string[] {
  const clean = (title || '（无标题）').replace(/\s+/g, ' ').trim()
  const tokens = titleTokens(clean)
  const lines: string[] = []
  let current = ''
  let units = 0
  let overflow = false

  for (let i = 0; i < tokens.length; i += 1) {
    const token = tokens[i]
    if (token === ' ') continue
    const space = current && i > 0 && tokens[i - 1] === ' ' ? ' ' : ''
    const u = textUnits(token) + (space ? 0.35 : 0)
    if (units + u > maxUnits && current) {
      lines.push(current.trimEnd())
      if (lines.length === 2) {
        overflow = true
        break
      }
      current = token
      units = textUnits(token)
      continue
    }
    current += space + token
    units += u
  }
  if (!overflow && current) lines.push(current.trimEnd())

  if (lines.length > 0) {
    lines.forEach((line, index) => {
      const shouldEllipsis = (overflow && index === lines.length - 1) || textUnits(line) > maxUnits
      if (!shouldEllipsis) return
      let chars = Array.from(line)
      let used = textUnits(chars.join(''))
      while (chars.length > 0 && used + 1 > maxUnits) {
        used -= charUnits(chars[chars.length - 1])
        chars = chars.slice(0, -1)
      }
      lines[index] = `${chars.join('').trimEnd()}…`
    })
  }
  return lines.length > 0 ? lines : ['（无标题）']
}

interface CurveGeometry {
  d: string
  midX: number
  midY: number
}

/** 从矩形边界出发，给细线留 2px 呼吸空间。 */
function edgeGeometry(a: Point, b: Point, offset: number): CurveGeometry {
  const dx = b.x - a.x
  const dy = b.y - a.y
  const len = Math.hypot(dx, dy) || 1
  const ux = dx / len
  const uy = dy / len
  const halfW = NODE_WIDTH / 2 + 2
  const halfH = NODE_HEIGHT / 2 + 2
  const sourceFactor = Math.min(
    Math.abs(ux) > 0.0001 ? halfW / Math.abs(ux) : Infinity,
    Math.abs(uy) > 0.0001 ? halfH / Math.abs(uy) : Infinity,
  )
  const targetFactor = sourceFactor
  const sx = a.x + ux * sourceFactor
  const sy = a.y + uy * sourceFactor
  const tx = b.x - ux * targetFactor
  const ty = b.y - uy * targetFactor
  const midX = (sx + tx) / 2
  const midY = (sy + ty) / 2
  if (Math.abs(offset) < 0.01) {
    return {
      d: `M ${sx.toFixed(1)} ${sy.toFixed(1)} L ${tx.toFixed(1)} ${ty.toFixed(1)}`,
      midX,
      midY,
    }
  }
  const cx = midX - uy * offset
  const cy = midY + ux * offset
  return {
    d: `M ${sx.toFixed(1)} ${sy.toFixed(1)} Q ${cx.toFixed(1)} ${cy.toFixed(1)} ${tx.toFixed(1)} ${ty.toFixed(1)}`,
    midX: 0.25 * sx + 0.5 * cx + 0.25 * tx,
    midY: 0.25 * sy + 0.5 * cy + 0.25 * ty,
  }
}

// ---- 交互状态 ----

interface Viewport {
  x: number
  y: number
  k: number
}

interface NodeDrag {
  id: number
  startX: number
  startY: number
  origin: Point
  moved: boolean
}

interface PanDrag {
  startX: number
  startY: number
  origin: Viewport
}

interface Neighbor {
  id: number
  title: string
  rel: MemoryLinkRelation
}

interface Props {
  graph: GraphData
  /** 点击节点回调（打开详情）。 */
  onSelect?: (id: number) => void
  /** 当前选中节点（高亮描边）。 */
  selectedId?: number | null
  /** 画布高度（容器宽度自适应填充）；传 "100%" 时跟随父容器。 */
  height?: number | string
}

/**
 * 记忆关系图：宽屏 D3 力导向布局 + 清晰 DOM/SVG 卡片节点。
 * 卡片在任意缩放下保持网页级清晰度，节点标签始终可见；悬停或选中时聚焦邻接，
 * 其余节点自动退场，关系名只在相关边上出现。
 */
export default function MemoryGraph({
  graph,
  onSelect,
  selectedId,
  height = 640,
}: Props) {
  const pal = useChartPalette()
  const shellRef = useRef<HTMLDivElement | null>(null)
  const stageRef = useRef<HTMLDivElement | null>(null)
  const svgRef = useRef<SVGSVGElement | null>(null)

  const fallbackHeight = typeof height === 'number' ? height : 640
  const [size, setSize] = useState({ w: 1180, h: fallbackHeight })
  const [layoutSeed, setLayoutSeed] = useState(0)
  const [hoverId, setHoverId] = useState<number | null>(null)
  const [hoverEdgeId, setHoverEdgeId] = useState<number | null>(null)
  const [focusNs, setFocusNs] = useState<string | null>(null)
  const [focusRel, setFocusRel] = useState<MemoryLinkRelation | null>(null)
  const [draggingId, setDraggingId] = useState<number | null>(null)
  const [panning, setPanning] = useState(false)
  const [draggedVersion, setDraggedVersion] = useState(0)
  const [fullscreen, setFullscreen] = useState(false)

  const prep = useMemo(() => prepareGraph(graph), [graph])
  const nodeKey = useMemo(
    () => prep.nodes.map((n) => `${n.id}:${n.orphan ? 1 : 0}`).join('|'),
    [prep.nodes],
  )
  const topologyKey = useMemo(
    () => prep.edges.map((e) => `${e.from_id}>${e.to_id}`).sort().join('|'),
    [prep.edges],
  )
  const layout = useMemo(
    () => layoutGraph(prep, size.w, size.h, layoutSeed),
    // 仅拓扑/尺寸/重排种子变化时重算；只改关系类型不移动节点。
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [nodeKey, topologyKey, size.w, size.h, layoutSeed],
  )

  const [positions, setPositions] = useState<Record<number, Point>>(
    () => ({ ...layout.positions }),
  )
  const initialFitRef = useRef(false)
  const [view, setView] = useState<Viewport>(() => (
    fitViewport(layout.positions, prep.nodes, size.w, size.h)
  ))

  const positionsRef = useRef(positions)
  const viewRef = useRef(view)
  const sizeRef = useRef(size)
  const prepRef = useRef(prep)
  const onSelectRef = useRef(onSelect)
  const nodeDragRef = useRef<NodeDrag | null>(null)
  const panDragRef = useRef<PanDrag | null>(null)
  const pointerCaptureRef = useRef<HTMLElement | SVGSVGElement | null>(null)
  const suppressClickRef = useRef(false)
  const leaveTimerRef = useRef<number | null>(null)
  positionsRef.current = positions
  viewRef.current = view
  sizeRef.current = size
  prepRef.current = prep
  onSelectRef.current = onSelect

  // 容器尺寸：真实浏览器里让图撑满可用空间，jsdom 下保留稳定回退值。
  useLayoutEffect(() => {
    const stage = stageRef.current
    if (!stage) return
    const measure = () => {
      const rect = stage.getBoundingClientRect()
      const w = rect.width > 0 ? Math.round(rect.width) : 1180
      const h = rect.height > 0 ? Math.round(rect.height) : fallbackHeight
      setSize((prev) => (prev.w === w && prev.h === h ? prev : { w, h }))
    }
    measure()
    if (typeof ResizeObserver === 'undefined') return
    const ro = new ResizeObserver(measure)
    ro.observe(stage)
    return () => ro.disconnect()
  }, [fallbackHeight])

  // 布局或尺寸变化：同步节点坐标并把整张图适配进当前视口。
  useEffect(() => {
    const next = { ...layout.positions }
    positionsRef.current = next
    setPositions(next)
    setView(fitViewport(next, prepRef.current.nodes, sizeRef.current.w, sizeRef.current.h))
    setHoverEdgeId(null)
    initialFitRef.current = true
  }, [layout])

  useEffect(() => {
    const onFsChange = () => setFullscreen(document.fullscreenElement === shellRef.current)
    document.addEventListener('fullscreenchange', onFsChange)
    return () => document.removeEventListener('fullscreenchange', onFsChange)
  }, [])

  useEffect(() => () => {
    if (leaveTimerRef.current != null) window.clearTimeout(leaveTimerRef.current)
  }, [])

  const zoomAt = useCallback((factor: number, clientX?: number, clientY?: number) => {
    const currentSize = sizeRef.current
    const px = clientX ?? currentSize.w / 2
    const py = clientY ?? currentSize.h / 2
    setView((prev) => {
      const nextK = clamp(prev.k * factor, MIN_ZOOM, MAX_ZOOM)
      if (nextK === prev.k) return prev
      const ratio = nextK / prev.k
      return {
        k: nextK,
        x: px - (px - prev.x) * ratio,
        y: py - (py - prev.y) * ratio,
      }
    })
  }, [])

  // 滚轮缩放要阻止页面跟着滚；React 合成事件可能被浏览器当 passive，因此直接绑原生监听。
  useEffect(() => {
    const svg = svgRef.current
    if (!svg) return
    const onWheel = (e: WheelEvent) => {
      e.preventDefault()
      const rect = svg.getBoundingClientRect()
      const prev = viewRef.current
      const factor = Math.exp(-e.deltaY * 0.0014)
      const nextK = clamp(prev.k * factor, MIN_ZOOM, MAX_ZOOM)
      if (nextK === prev.k) return
      const px = e.clientX - rect.left
      const py = e.clientY - rect.top
      const ratio = nextK / prev.k
      setView({
        k: nextK,
        x: px - (px - prev.x) * ratio,
        y: py - (py - prev.y) * ratio,
      })
    }
    svg.addEventListener('wheel', onWheel, { passive: false })
    return () => svg.removeEventListener('wheel', onWheel)
  }, [])

  const fit = useCallback(() => {
    setView(
      fitViewport(positionsRef.current, prepRef.current.nodes, sizeRef.current.w, sizeRef.current.h),
    )
  }, [])

  const relayout = useCallback(() => {
    setLayoutSeed((s) => s + 1)
  }, [])

  const toggleFullscreen = useCallback(async () => {
    const shell = shellRef.current
    if (!shell) return
    try {
      if (document.fullscreenElement === shell) {
        await document.exitFullscreen?.()
      } else {
        await shell.requestFullscreen?.()
      }
    } catch {
      // 全屏被浏览器策略拒绝时保持普通视图，不影响其余交互。
    }
  }, [])

  // ---- 图例/聚焦辅助 ----

  const nodeById = useMemo(
    () => new Map(prep.nodes.map((n) => [n.id, n])),
    [prep.nodes],
  )
  const adjacency = useMemo(() => {
    const map = new Map<number, Neighbor[]>()
    prep.nodes.forEach((n) => map.set(n.id, []))
    prep.edges.forEach((e) => {
      const a = nodeById.get(e.from_id)
      const b = nodeById.get(e.to_id)
      if (!a || !b) return
      map.get(a.id)?.push({ id: b.id, title: b.title, rel: e.relation })
      map.get(b.id)?.push({ id: a.id, title: a.title, rel: e.relation })
    })
    map.forEach((list) => list.sort((a, b) => a.rel.localeCompare(b.rel) || a.id - b.id))
    return map
  }, [nodeById, prep.edges, prep.nodes])

  const activeId = hoverId ?? selectedId ?? null
  const activeNodeIds = useMemo(() => {
    const set = new Set<number>()
    if (activeId == null) return set
    set.add(activeId)
    adjacency.get(activeId)?.forEach((n) => set.add(n.id))
    return set
  }, [activeId, adjacency])

  const activeEdgeIds = useMemo(() => {
    const set = new Set<number>()
    if (activeId == null) return set
    prep.edges.forEach((e) => {
      if (e.from_id === activeId || e.to_id === activeId) set.add(e.id)
    })
    return set
  }, [activeId, prep.edges])

  const edgeOffsets = useMemo(() => {
    const groups = new Map<string, PreparedEdge[]>()
    prep.edges.forEach((e) => {
      const key = e.from_id < e.to_id
        ? `${e.from_id}:${e.to_id}`
        : `${e.to_id}:${e.from_id}`
      const list = groups.get(key) ?? []
      list.push(e)
      groups.set(key, list)
    })
    const offsets = new Map<number, number>()
    groups.forEach((list) => {
      if (list.length < 2) return
      list.forEach((e, i) => offsets.set(e.id, (i - (list.length - 1) / 2) * 24))
    })
    return offsets
  }, [prep.edges])

  const visibleEdges = useMemo(() => {
    return prep.edges.map((e) => {
      const from = positions[e.from_id]
      const to = positions[e.to_id]
      if (!from || !to) return null
      return { edge: e, geometry: edgeGeometry(from, to, edgeOffsets.get(e.id) ?? 0) }
    }).filter((item): item is NonNullable<typeof item> => item !== null)
  }, [prep.edges, positions, edgeOffsets])

  const orderedNodes = useMemo(() => {
    return [...prep.nodes].sort((a, b) => {
      if (a.id === activeId) return 1
      if (b.id === activeId) return -1
      return a.weight - b.weight || a.id - b.id
    })
  }, [prep.nodes, activeId])

  const hoverNode = hoverId != null ? nodeById.get(hoverId) : undefined
  const hoverNeighbors = hoverId != null ? adjacency.get(hoverId) ?? [] : []
  const activeNeighborCount = activeId != null ? adjacency.get(activeId)?.length ?? 0 : 0

  // ---- 指针交互 ----

  const clearHoverTimer = useCallback(() => {
    if (leaveTimerRef.current != null) {
      window.clearTimeout(leaveTimerRef.current)
      leaveTimerRef.current = null
    }
  }, [])

  const openHover = useCallback((id: number) => {
    clearHoverTimer()
    setHoverEdgeId(null)
    setHoverId(id)
  }, [clearHoverTimer])

  const closeHoverSoon = useCallback(() => {
    clearHoverTimer()
    leaveTimerRef.current = window.setTimeout(() => {
      setHoverId(null)
      leaveTimerRef.current = null
    }, 120)
  }, [clearHoverTimer])

  const onNodePointerDown = (e: ReactPointerEvent<SVGGElement>, id: number) => {
    if (e.button !== 0) return
    e.stopPropagation()
    const origin = positionsRef.current[id]
    if (!origin) return
    nodeDragRef.current = {
      id,
      startX: e.clientX,
      startY: e.clientY,
      origin,
      moved: false,
    }
    suppressClickRef.current = false
    setDraggingId(id)
    const target = e.currentTarget as unknown as HTMLElement | SVGSVGElement
    pointerCaptureRef.current = target
    target.setPointerCapture?.(e.pointerId)
  }

  const onStagePointerDown = (e: ReactPointerEvent<SVGSVGElement>) => {
    if (e.button !== 0) return
    const target = e.target as Element | null
    if (target?.closest('.mg-node')) return
    panDragRef.current = {
      startX: e.clientX,
      startY: e.clientY,
      origin: { ...viewRef.current },
    }
    setPanning(true)
    pointerCaptureRef.current = e.currentTarget
    e.currentTarget.setPointerCapture?.(e.pointerId)
  }

  const onStagePointerMove = (e: ReactPointerEvent<SVGSVGElement>) => {
    const nodeDrag = nodeDragRef.current
    if (nodeDrag) {
      const dxScreen = e.clientX - nodeDrag.startX
      const dyScreen = e.clientY - nodeDrag.startY
      if (!nodeDrag.moved && Math.hypot(dxScreen, dyScreen) > 4) nodeDrag.moved = true
      if (nodeDrag.moved) {
        const k = viewRef.current.k
        const nextPoint = {
          x: nodeDrag.origin.x + dxScreen / k,
          y: nodeDrag.origin.y + dyScreen / k,
        }
        setPositions((prev) => ({ ...prev, [nodeDrag.id]: nextPoint }))
      }
      return
    }
    const pan = panDragRef.current
    if (!pan) return
    setView({
      ...pan.origin,
      x: pan.origin.x + (e.clientX - pan.startX),
      y: pan.origin.y + (e.clientY - pan.startY),
    })
  }

  const finishPointer = (e: ReactPointerEvent<SVGSVGElement>) => {
    if (nodeDragRef.current) {
      const moved = nodeDragRef.current.moved
      nodeDragRef.current = null
      suppressClickRef.current = moved
      setDraggingId(null)
      if (moved) setDraggedVersion((v) => v + 1)
    }
    if (panDragRef.current) {
      panDragRef.current = null
      setPanning(false)
    }
    const capture = pointerCaptureRef.current
    pointerCaptureRef.current = null
    if (capture && (!capture.hasPointerCapture || capture.hasPointerCapture(e.pointerId))) {
      capture.releasePointerCapture?.(e.pointerId)
    }
  }

  const selectNode = (id: number) => {
    if (suppressClickRef.current) {
      suppressClickRef.current = false
      return
    }
    onSelectRef.current?.(id)
  }

  const onNodeKeyDown = (e: ReactKeyboardEvent<SVGGElement>, id: number) => {
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault()
      onSelectRef.current?.(id)
    }
  }

  const popoverStyle = (() => {
    if (!hoverNode) return undefined
    const p = positions[hoverNode.id]
    if (!p) return undefined
    const sx = p.x * view.k + view.x
    const sy = p.y * view.k + view.y
    const popW = 292
    const left = clamp(sx - popW / 2, 10, Math.max(10, size.w - popW - 10))
    const below = sy < 230
    return {
      left,
      top: below
        ? sy + (NODE_HEIGHT / 2) * view.k + 12
        : sy - (NODE_HEIGHT / 2) * view.k - 12,
      transform: below ? undefined : 'translateY(-100%)',
    }
  })()

  const a11yLabel = `记忆关系图：${graph.nodes.length} 条记忆、${graph.edges.length} 条关系。`
    + '可拖拽平移、滚轮缩放、拖拽节点、点击查看详情；同样的数据可在「列表」视图逐条浏览。'

  return (
    <div
      ref={shellRef}
      className="mg-shell"
      style={{ height }}
      role="region"
      aria-label={a11yLabel}
      data-dragged-version={draggedVersion}
    >
      {/* 顶部：命名空间聚焦 + 统计 */}
      <div className="mg-toolbar">
        <div className="mg-ns-list" aria-label="按命名空间聚焦">
          {prep.namespaces.map((s) => {
            const active = focusNs === s.name
            return (
              <button
                key={s.name || '未分类'}
                type="button"
                className={`mg-chip${active ? ' is-active' : ''}`}
                onClick={() => {
                  setHoverId(null)
                  setFocusNs(active ? null : s.name)
                }}
                aria-pressed={active}
                title={active ? '取消聚焦' : `只看「${s.name || '未分类'}」`}
              >
                <span
                  className="mg-chip-dot"
                  style={{ background: s.color }}
                  aria-hidden="true"
                />
                {s.name || '未分类'}({s.count})
              </button>
            )
          })}
        </div>
        <div className="mg-toolbar-meta">
          {graph.truncated && (
            <span className="mg-truncated">节点过多已裁剪，可按命名空间过滤查看</span>
          )}
          <span className="mg-summary">
            {graph.nodes.length} 节点 / {graph.edges.length} 关系
            {prep.orphanCount > 0 && ` · ${prep.orphanCount} 条无关联已单列`}
          </span>
        </div>
      </div>

      {/* 主画布 */}
      <div
        ref={stageRef}
        className={`mg-stage${panning ? ' is-panning' : ''}`}
      >
        {graph.nodes.length === 0 ? (
          <div className="mg-empty">当前筛选条件下没有可显示的节点</div>
        ) : (
          <svg
            ref={svgRef}
            className="mg-canvas"
            width="100%"
            height="100%"
            onPointerDown={onStagePointerDown}
            onPointerMove={onStagePointerMove}
            onPointerUp={finishPointer}
            onPointerCancel={finishPointer}
          >
            <defs>
              {RELATIONS.filter((rel) => RELATION_STYLE[rel].directed).map((rel) => {
                const color = relationStyle(rel).color(pal)
                return (
                  <marker
                    key={rel}
                    id={`mg-arrow-${rel}`}
                    viewBox="0 0 10 10"
                    refX="8.5"
                    refY="5"
                    markerWidth="8"
                    markerHeight="8"
                    markerUnits="userSpaceOnUse"
                    orient="auto"
                  >
                    <path d="M 0 0.8 L 9.5 5 L 0 9.2 Z" fill={color} />
                  </marker>
                )
              })}
            </defs>

            <g transform={`translate(${view.x} ${view.y}) scale(${view.k})`}>
              {layout.orphanRegion && (
                <g className="mg-orphan-zone" aria-hidden="true">
                  <rect
                    x={layout.orphanRegion.x}
                    y={layout.orphanRegion.y}
                    width={layout.orphanRegion.width}
                    height={layout.orphanRegion.height}
                    rx={12}
                  />
                  <text
                    x={layout.orphanRegion.x + 12}
                    y={layout.orphanRegion.y + 16}
                  >
                    无可见关系 · {layout.orphanRegion.count}
                  </text>
                </g>
              )}

              {/* 连线 */}
              <g className="mg-edges" aria-hidden="true">
                {visibleEdges.map(({ edge, geometry }) => {
                  const style = relationStyle(edge.relation)
                  const from = nodeById.get(edge.from_id)
                  const to = nodeById.get(edge.to_id)
                  const activeEdge = activeEdgeIds.has(edge.id)
                  const hoveredEdge = hoverEdgeId === edge.id
                  const edgeFocusedByRel = focusRel != null && edge.relation === focusRel
                  const matchesNs = !focusNs
                    || (from?.namespace === focusNs && to?.namespace === focusNs)
                  let keep = true
                  if (focusRel && !edgeFocusedByRel) keep = false
                  if (focusNs && !matchesNs && !activeEdge) keep = false
                  if (activeId != null && !activeEdge) keep = false
                  const dim = !keep
                  const highlighted = !dim && (activeEdge || hoveredEdge || edgeFocusedByRel)
                  const color = style.color(pal)
                  const width = highlighted ? 2.6 : style.directed ? 1.75 : 1.35
                  const opacity = dim
                    ? 0.045
                    : activeEdge || hoveredEdge
                      ? 0.96
                      : edgeFocusedByRel
                        ? 0.78
                        : style.directed
                          ? 0.48
                          : 0.32
                  const showLabel = !dim && (
                    hoveredEdge
                    || (activeEdge && activeNeighborCount <= 8)
                  )
                  return (
                    <g
                      key={edge.id}
                      className={`mg-edge${dim ? ' is-dim' : ''}${highlighted ? ' is-highlighted' : ''}`}
                      data-edge-id={edge.id}
                      data-rel={edge.relation}
                      style={{ opacity }}
                    >
                      <path
                        className="mg-edge-line"
                        d={geometry.d}
                        stroke={color}
                        strokeWidth={width}
                        strokeDasharray={style.dash ? '6 5' : undefined}
                        markerEnd={style.directed ? `url(#mg-arrow-${edge.relation})` : undefined}
                      />
                      <path
                        className="mg-edge-hit"
                        d={geometry.d}
                        data-edge-hit={edge.id}
                        onMouseEnter={() => setHoverEdgeId(edge.id)}
                        onMouseLeave={() => setHoverEdgeId((cur) => (cur === edge.id ? null : cur))}
                      />
                      {showLabel && (
                        <g
                          className="mg-edge-label"
                          transform={`translate(${geometry.midX} ${geometry.midY})`}
                          pointerEvents="none"
                        >
                          <rect x={-20} y={-10} width={40} height={20} rx={10} />
                          <text textAnchor="middle" dominantBaseline="central">
                            {style.label}
                          </text>
                        </g>
                      )}
                    </g>
                  )
                })}
              </g>

              {/* 记忆卡片节点 */}
              <g className="mg-nodes">
                {orderedNodes.map((n) => {
                  const p = positions[n.id]
                  if (!p) return null
                  const selected = selectedId === n.id
                  const hovered = hoverId === n.id
                  const activeNode = activeId != null && activeNodeIds.has(n.id)
                  const matchesNs = !focusNs || n.namespace === focusNs
                  const kept = (focusNs != null && matchesNs)
                    || (activeId != null && activeNode)
                    || (focusNs == null && activeId == null)
                  const dim = (focusNs != null || activeId != null) && !kept
                  const lines = wrapTitle(n.title)
                  const lineOneY = lines.length > 1 ? 18 : 27
                  const lineTwoY = 34
                  const pinnedPath = `M ${NODE_WIDTH - 11} 7 L ${NODE_WIDTH - 6.5} 11.5 L ${NODE_WIDTH - 11} 16 L ${NODE_WIDTH - 15.5} 11.5 Z`
                  return (
                    <g
                      key={n.id}
                      className={[
                        'mg-node',
                        selected ? 'is-selected' : '',
                        hovered ? 'is-hovered' : '',
                        dim ? 'is-dim' : '',
                        n.orphan ? 'is-orphan' : '',
                        n.pinned ? 'is-pinned' : '',
                        draggingId === n.id ? 'is-dragging' : '',
                      ].filter(Boolean).join(' ')}
                      data-node-id={n.id}
                      transform={`translate(${p.x - NODE_WIDTH / 2} ${p.y - NODE_HEIGHT / 2})`}
                      role="button"
                      tabIndex={0}
                      aria-label={`${n.title}，${n.namespace || '未分类'}，${kindLabel(n.kind)}，${n.degree} 条关系`}
                      aria-pressed={selected}
                      onPointerDown={(e) => onNodePointerDown(e, n.id)}
                      onClick={(e) => {
                        e.stopPropagation()
                        selectNode(n.id)
                      }}
                      onKeyDown={(e) => onNodeKeyDown(e, n.id)}
                      onMouseEnter={() => openHover(n.id)}
                      onMouseLeave={closeHoverSoon}
                      onFocus={() => openHover(n.id)}
                      onBlur={closeHoverSoon}
                    >
                      {(selected || hovered) && (
                        <rect
                          className="mg-node-glow"
                          x={-3}
                          y={-3}
                          width={NODE_WIDTH + 6}
                          height={NODE_HEIGHT + 6}
                          rx={13}
                        />
                      )}
                      <rect
                        className="mg-node-bg"
                        width={NODE_WIDTH}
                        height={NODE_HEIGHT}
                        rx={10}
                        stroke={n.nsColor}
                        strokeOpacity={n.orphan ? 0.62 : 0.6 + (n.weight / 100) * 0.35}
                        strokeWidth={n.weight > 72 ? 1.9 : 1.5}
                        strokeDasharray={n.orphan ? '4 4' : undefined}
                      />
                      <rect
                        className="mg-node-accent"
                        x={1}
                        y={1}
                        width={4}
                        height={NODE_HEIGHT - 2}
                        rx={2}
                        fill={n.nsColor}
                      />
                      <text className="mg-node-title">
                        <tspan x={14} y={lineOneY}>{lines[0]}</tspan>
                        {lines[1] && <tspan x={14} y={lineTwoY}>{lines[1]}</tspan>}
                      </text>
                      {n.pinned && (
                        <path className="mg-node-pin" d={pinnedPath} />
                      )}
                    </g>
                  )
                })}
              </g>
            </g>
          </svg>
        )}

        {/* 悬浮详情：完整标题、属性与相邻记忆 */}
        {hoverNode && popoverStyle && (
          <div
            className="mg-popover"
            style={popoverStyle}
            onMouseEnter={clearHoverTimer}
            onMouseLeave={closeHoverSoon}
          >
            <div className="mg-popover-title">
              <span
                className="mg-chip-dot"
                style={{ background: hoverNode.nsColor }}
                aria-hidden="true"
              />
              <span>{hoverNode.title}</span>
            </div>
            <div className="mg-popover-meta">
              <span>{hoverNode.namespace || '未分类'}</span>
              <span>{kindLabel(hoverNode.kind)}</span>
              <span>重要度 {hoverNode.importance}</span>
              {hoverNode.pinned && <span className="mg-popover-pin">置顶</span>}
              <span>{hoverNode.orphan ? '暂无关联' : `${hoverNode.degree} 条关系`}</span>
            </div>
            {hoverNeighbors.length > 0 && (
              <div className="mg-popover-neighbors">
                {hoverNeighbors.slice(0, 8).map((nb) => (
                  <button
                    key={`${nb.rel}-${nb.id}`}
                    type="button"
                    onClick={() => {
                      setHoverId(null)
                      onSelectRef.current?.(nb.id)
                    }}
                  >
                    <span className={`mg-rel-tag rel-${nb.rel}`}>
                      {relationStyle(nb.rel).label}
                    </span>
                    <span>{nb.title}</span>
                  </button>
                ))}
                {hoverNeighbors.length > 8 && (
                  <div className="mg-popover-more">还有 {hoverNeighbors.length - 8} 条关系未展开</div>
                )}
              </div>
            )}
          </div>
        )}
      </div>

      {/* 底部：关系图例 + 操作 */}
      <div className="mg-footer">
        <div className="mg-rel-legend" aria-label="按关系类型筛选">
          {prep.relCounts.map(({ rel, count }) => {
            const r = relationStyle(rel)
            const active = focusRel === rel
            return (
              <button
                key={rel}
                type="button"
                className={`mg-rel-item${active ? ' is-active' : ''}`}
                onClick={() => setFocusRel(active ? null : rel)}
                aria-pressed={active}
                title={active ? '取消关系筛选' : `只看「${r.label}」`}
              >
                <svg width="26" height="8" aria-hidden="true">
                  <line
                    x1="1"
                    y1="4"
                    x2="25"
                    y2="4"
                    stroke={r.color(pal)}
                    strokeWidth="1.6"
                    strokeDasharray={r.dash ? '4 3' : undefined}
                  />
                  {r.directed && <path d="M25 1 L20 4 L25 7 Z" fill={r.color(pal)} />}
                </svg>
                {r.label}({count})
              </button>
            )
          })}
        </div>

        <div className="mg-footer-right">
          <span className="mg-hint">拖拽平移 · 滚轮缩放 · 点击节点查看详情</span>
          <span className="mg-zoom-readout" aria-label={`当前缩放 ${Math.round(view.k * 100)}%`}>
            {Math.round(view.k * 100)}%
          </span>
          <div className="mg-controls">
            <Tooltip title="放大">
              <Button
                size="small"
                type="text"
                icon={<PlusOutlined />}
                onClick={() => zoomAt(1.22)}
                aria-label="放大"
              />
            </Tooltip>
            <Tooltip title="缩小">
              <Button
                size="small"
                type="text"
                icon={<MinusOutlined />}
                onClick={() => zoomAt(1 / 1.22)}
                aria-label="缩小"
              />
            </Tooltip>
            <Tooltip title="适应画布">
              <Button
                size="small"
                type="text"
                icon={<CompressOutlined />}
                onClick={fit}
                aria-label="适应画布"
              />
            </Tooltip>
            <Tooltip title="重新布局">
              <Button
                size="small"
                type="text"
                icon={<ReloadOutlined />}
                onClick={relayout}
                aria-label="重新布局"
              />
            </Tooltip>
            <Tooltip title={fullscreen ? '退出全屏' : '全屏查看'}>
              <Button
                size="small"
                type="text"
                icon={fullscreen ? <FullscreenExitOutlined /> : <FullscreenOutlined />}
                onClick={() => void toggleFullscreen()}
                aria-label={fullscreen ? '退出全屏' : '全屏查看'}
              />
            </Tooltip>
          </div>
        </div>
      </div>
    </div>
  )
}

import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import MemoryGraph, {
  NODE_HEIGHT,
  NODE_WIDTH,
  layoutGraph,
  namespaceColor,
  prepareGraph,
  wrapTitle,
} from './MemoryGraph'
import type { MemoryGraph as GraphData } from '../api/memory'
import { chartPalette } from '../theme'

const node = (id: number, over: Partial<GraphData['nodes'][number]> = {}): GraphData['nodes'][number] => ({
  id,
  title: `记忆 ${id}`,
  namespace: '支付',
  kind: 'convention',
  importance: 3,
  pinned: false,
  access_count: 0,
  degree: 1,
  updated_at: '',
  ...over,
})

const graph: GraphData = {
  nodes: [
    node(1, { title: '支付回调幂等', pinned: true }),
    node(2, { title: '数据库连接池', namespace: '配置' }),
  ],
  edges: [{ id: 10, from_id: 1, to_id: 2, relation: 'related', note: '' }],
  truncated: false,
}

const nodeEl = (container: HTMLElement, id: number): SVGGElement =>
  container.querySelector<SVGGElement>(`.mg-node[data-node-id="${id}"]`)!

describe('namespaceColor', () => {
  it('同名稳定取色', () => {
    expect(namespaceColor('支付')).toBe(namespaceColor('支付'))
    expect(namespaceColor('支付')).not.toBe(namespaceColor('配置'))
  })

  it('未分类用中性灰', () => {
    expect(namespaceColor('')).toBe('#8b98a9')
  })
})

describe('prepareGraph', () => {
  it('把节点与有效关系转成可渲染数据', () => {
    const prep = prepareGraph(graph)
    expect(prep.nodes).toHaveLength(2)
    expect(prep.nodes[0]).toMatchObject({
      id: 1,
      title: '支付回调幂等',
      pinned: true,
      degree: 1,
      orphan: false,
    })
    expect(prep.edges).toHaveLength(1)
    expect(prep.edges[0]).toMatchObject({ id: 10, from_id: 1, to_id: 2, relation: 'related' })
  })

  it('边引用不存在的节点时被丢弃', () => {
    const prep = prepareGraph({
      ...graph,
      edges: [...graph.edges, { id: 11, from_id: 1, to_id: 999, relation: 'related', note: '' }],
    })
    expect(prep.edges).toHaveLength(1)
  })

  it('命名空间取色只取决于名字，与出现顺序/数量无关', () => {
    const a = prepareGraph({ ...graph, nodes: [node(1, { namespace: '乙' }), node(2, { namespace: '甲' })] })
    const b = prepareGraph({
      ...graph,
      nodes: [node(1, { namespace: '甲' }), node(2, { namespace: '乙' }), node(3, { namespace: '乙' })],
    })
    expect(new Set(a.namespaces.map((n) => n.color)).size).toBe(2)
    expect(b.namespaces.find((n) => n.name === '甲')!.color)
      .toBe(a.namespaces.find((n) => n.name === '甲')!.color)
  })

  it('权重归一化到 0~100，孤立状态按当前可见关系计算', () => {
    const prep = prepareGraph({
      nodes: [
        node(1, { importance: 5 }),
        node(2, { importance: 1 }),
        node(3, { importance: 3 }),
      ],
      edges: [{ id: 10, from_id: 1, to_id: 2, relation: 'related', note: '' }],
      truncated: false,
    })
    const weights = prep.nodes.map((n) => n.weight)
    expect(Math.min(...weights)).toBe(0)
    expect(Math.max(...weights)).toBe(100)
    expect(prep.nodes.find((n) => n.id === 3)!.orphan).toBe(true)
    expect(prep.orphanCount).toBe(1)
  })

  it('统计关系类型与数量（供图例）', () => {
    const prep = prepareGraph({
      ...graph,
      edges: [
        ...graph.edges,
        { id: 11, from_id: 1, to_id: 2, relation: 'conflicts', note: '' },
        { id: 12, from_id: 1, to_id: 2, relation: 'conflicts', note: '' },
      ],
    })
    expect(prep.relCounts).toEqual([
      { rel: 'related', count: 1 },
      { rel: 'conflicts', count: 2 },
    ])
  })
})

describe('layoutGraph', () => {
  it('大图横向铺开工作区，而不是缩成中间一小团', () => {
    const nodes = Array.from({ length: 30 }, (_, i) => node(i + 1, { importance: (i % 5) + 1 }))
    const edges = nodes.slice(1).map<GraphData['edges'][number]>((n, i) => ({
      id: i + 100,
      from_id: i + 1,
      to_id: n.id,
      relation: i % 4 === 0 ? 'derived_from' : 'related',
      note: '',
    }))
    const layout = layoutGraph(
      prepareGraph({ nodes, edges, truncated: false }),
      1320,
      700,
    )
    const points = Object.values(layout.positions)
    const xs = points.map((p) => p.x)
    const ys = points.map((p) => p.y)
    expect(Math.max(...xs) - Math.min(...xs)).toBeGreaterThan(760)
    expect(Math.max(...ys) - Math.min(...ys)).toBeGreaterThan(360)
  })

  it('卡片矩形互相避让，标题不会被相邻节点盖住', () => {
    const nodes = Array.from({ length: 24 }, (_, i) => node(i + 1, {
      title: `较长的记忆标题 ${i + 1}`,
      importance: (i % 5) + 1,
    }))
    const edges = nodes.slice(1).map((n, i) => ({
      id: i + 200,
      from_id: i + 1,
      to_id: n.id,
      relation: 'related' as const,
      note: '',
    }))
    const layout = layoutGraph(prepareGraph({ nodes, edges, truncated: false }), 1400, 820)
    const points = Object.values(layout.positions)
    for (let i = 0; i < points.length; i += 1) {
      for (let j = i + 1; j < points.length; j += 1) {
        const dx = Math.abs(points[i].x - points[j].x)
        const dy = Math.abs(points[i].y - points[j].y)
        expect(dx >= NODE_WIDTH || dy >= NODE_HEIGHT).toBe(true)
      }
    }
  })

  it('孤立节点单列在主图下方', () => {
    const prep = prepareGraph({
      nodes: [node(1), node(2), node(3, { degree: 0 }), node(4, { degree: 0 })],
      edges: [{ id: 10, from_id: 1, to_id: 2, relation: 'related', note: '' }],
      truncated: false,
    })
    const layout = layoutGraph(prep, 1000, 520)
    const linkedBottom = Math.max(layout.positions[1].y, layout.positions[2].y)
    expect(layout.positions[3].y).toBeGreaterThan(linkedBottom)
    expect(layout.positions[4].y).toBeGreaterThan(linkedBottom)
    expect(layout.orphanRegion).toMatchObject({ count: 2 })
  })

  it('相同数据与种子布局稳定', () => {
    const prep = prepareGraph(graph)
    const a = layoutGraph(prep, 1200, 640, 3)
    const b = layoutGraph(prep, 1200, 640, 3)
    expect(a.positions).toEqual(b.positions)
  })
})

describe('wrapTitle', () => {
  it('长标题最多两行，超出后省略', () => {
    const lines = wrapTitle('这是一个非常非常长的记忆标题需要被安全截断显示并且继续补上更多文字')
    expect(lines).toHaveLength(2)
    expect(lines.join('')).toContain('…')
  })

  it('短标题保持一行', () => {
    expect(wrapTitle('支付回调幂等')).toEqual(['支付回调幂等'])
  })

  it('英文单词优先整词换到下一行，不被硬拆开', () => {
    expect(wrapTitle('记忆正文约定：一律用 Markdown 记录并可渲染')).toEqual([
      '记忆正文约定：一律用',
      'Markdown 记录并可渲染',
    ])
  })
})

describe('MemoryGraph', () => {
  it('渲染清晰卡片节点、连线和统计', () => {
    const { container } = render(<MemoryGraph graph={graph} height={400} />)
    expect(container.querySelectorAll('.mg-node')).toHaveLength(2)
    expect(container.querySelectorAll('.mg-edge')).toHaveLength(1)
    expect(screen.getByText('支付回调幂等')).toBeTruthy()
    expect(screen.getByText('数据库连接池')).toBeTruthy()
    expect(screen.getByText(/2 节点 \/ 1 关系/)).toBeTruthy()
  })

  it('点击节点与键盘回车都把业务主键交给详情回调', () => {
    const onSelect = vi.fn()
    render(<MemoryGraph graph={graph} onSelect={onSelect} height={400} />)
    const target = screen.getByRole('button', { name: /支付回调幂等/ })
    fireEvent.click(target)
    fireEvent.keyDown(target, { key: 'Enter' })
    expect(onSelect).toHaveBeenNthCalledWith(1, 1)
    expect(onSelect).toHaveBeenNthCalledWith(2, 1)
  })

  it('选中态同步到卡片（只保留一个 selected）', () => {
    const { container, rerender } = render(<MemoryGraph graph={graph} height={400} selectedId={null} />)
    rerender(<MemoryGraph graph={graph} height={400} selectedId={1} />)
    expect(container.querySelectorAll('.mg-node.is-selected')).toHaveLength(1)
    expect(nodeEl(container, 1).classList.contains('is-selected')).toBe(true)
    expect(nodeEl(container, 1).getAttribute('aria-pressed')).toBe('true')

    rerender(<MemoryGraph graph={graph} height={400} selectedId={2} />)
    expect(container.querySelectorAll('.mg-node.is-selected')).toHaveLength(1)
    expect(nodeEl(container, 2).classList.contains('is-selected')).toBe(true)
  })

  it('图数据变化时移除旧节点并加入新节点', () => {
    const { container, rerender } = render(<MemoryGraph graph={graph} height={400} />)
    rerender(
      <MemoryGraph
        graph={{ nodes: [graph.nodes[0], node(3, { title: '新增记忆' })], edges: [], truncated: false }}
        height={400}
      />,
    )
    expect(container.querySelector('.mg-node[data-node-id="2"]')).toBeNull()
    expect(container.querySelector('.mg-node[data-node-id="3"]')).not.toBeNull()
    expect(container.querySelectorAll('.mg-edge')).toHaveLength(0)
  })

  it('只改关系类型时不重排，保留节点已有坐标', () => {
    const { container, rerender } = render(<MemoryGraph graph={graph} height={400} />)
    const before1 = nodeEl(container, 1).getAttribute('transform')
    const before2 = nodeEl(container, 2).getAttribute('transform')
    rerender(
      <MemoryGraph
        graph={{ ...graph, edges: [{ id: 10, from_id: 1, to_id: 2, relation: 'conflicts', note: '' }] }}
        height={400}
      />,
    )
    expect(nodeEl(container, 1).getAttribute('transform')).toBe(before1)
    expect(nodeEl(container, 2).getAttribute('transform')).toBe(before2)
    expect(container.querySelector('.mg-edge')!.getAttribute('data-rel')).toBe('conflicts')
  })

  it('拖拽节点只更新坐标，不会误触详情回调', () => {
    const onSelect = vi.fn()
    const { container } = render(<MemoryGraph graph={graph} onSelect={onSelect} height={400} />)
    const svg = container.querySelector<SVGSVGElement>('.mg-canvas')!
    const target = nodeEl(container, 1)
    const before = target.getAttribute('transform')
    fireEvent.pointerDown(target, { button: 0, clientX: 100, clientY: 100, pointerId: 1 })
    fireEvent.pointerMove(svg, { clientX: 150, clientY: 132, pointerId: 1 })
    fireEvent.pointerUp(svg, { clientX: 150, clientY: 132, pointerId: 1 })
    fireEvent.click(target)
    expect(target.getAttribute('transform')).not.toBe(before)
    expect(onSelect).not.toHaveBeenCalled()
  })

  it('拖拽空白画布可平移视图', () => {
    const { container } = render(<MemoryGraph graph={graph} height={400} />)
    const svg = container.querySelector<SVGSVGElement>('.mg-canvas')!
    const viewport = svg.querySelector('svg > g, :scope > g')!
    const before = viewport.getAttribute('transform')
    fireEvent.pointerDown(svg, { button: 0, clientX: 20, clientY: 20, pointerId: 2 })
    fireEvent.pointerMove(svg, { clientX: 70, clientY: 52, pointerId: 2 })
    fireEvent.pointerUp(svg, { clientX: 70, clientY: 52, pointerId: 2 })
    expect(viewport.getAttribute('transform')).not.toBe(before)
  })

  it('命名空间筛选按钮可聚焦并淡出其余节点', () => {
    const { container } = render(<MemoryGraph graph={graph} height={400} />)
    const pay = screen.getByRole('button', { name: /支付\(1\)/ })
    expect(pay.getAttribute('aria-pressed')).toBe('false')
    fireEvent.click(pay)
    expect(pay.getAttribute('aria-pressed')).toBe('true')
    expect(nodeEl(container, 1).classList.contains('is-dim')).toBe(false)
    expect(nodeEl(container, 2).classList.contains('is-dim')).toBe(true)

    fireEvent.click(pay)
    expect(nodeEl(container, 2).classList.contains('is-dim')).toBe(false)
  })

  it('悬停节点只点亮邻接并显示完整悬浮详情，移出后恢复', async () => {
    const { container } = render(
      <MemoryGraph
        graph={{
          nodes: [...graph.nodes, node(3, { title: '无关记忆', degree: 0 })],
          edges: graph.edges,
          truncated: false,
        }}
        height={400}
      />,
    )
    fireEvent.mouseEnter(nodeEl(container, 2))
    expect(nodeEl(container, 3).classList.contains('is-dim')).toBe(true)
    expect(container.querySelector('.mg-edge')!.classList.contains('is-highlighted')).toBe(true)
    const popover = container.querySelector<HTMLElement>('.mg-popover')!
    expect(within(popover).getByText('数据库连接池')).toBeTruthy()
    expect(within(popover).getByText('支付回调幂等')).toBeTruthy()

    fireEvent.mouseLeave(nodeEl(container, 2))
    await waitFor(() => {
      expect(nodeEl(container, 3).classList.contains('is-dim')).toBe(false)
    }, { timeout: 600 })
    expect(container.querySelector('.mg-edge')!.classList.contains('is-dim')).toBe(false)
  })

  it('悬停连线时显示关系名称', () => {
    const { container } = render(<MemoryGraph graph={graph} height={400} />)
    fireEvent.mouseEnter(container.querySelector('.mg-edge-hit')!)
    expect(screen.getByText('相关')).toBeTruthy()
  })

  it('关系图例按语义着色，并区分箭头和虚线', () => {
    const pal = chartPalette('dark')
    const { container } = render(
      <MemoryGraph
        graph={{
          ...graph,
          edges: [
            { id: 10, from_id: 1, to_id: 2, relation: 'supersedes', note: '' },
            { id: 11, from_id: 1, to_id: 2, relation: 'conflicts', note: '' },
          ],
        }}
        height={400}
      />,
    )
    const svgs = Array.from(container.querySelectorAll('.mg-rel-legend svg'))
    expect(svgs.map((s) => s.querySelector('line')!.getAttribute('stroke-dasharray'))).toEqual(['4 3', '4 3'])
    expect(svgs.map((s) => s.querySelector('path')!.getAttribute('fill'))).toEqual([pal.amber, pal.coral])
    expect(screen.getByText('替代(1)')).toBeTruthy()
    expect(screen.getByText('冲突(1)')).toBeTruthy()
  })

  it('点击关系图例可只看某一类关系', () => {
    const { container } = render(
      <MemoryGraph
        graph={{
          ...graph,
          edges: [
            { id: 10, from_id: 1, to_id: 2, relation: 'supersedes', note: '' },
            { id: 11, from_id: 1, to_id: 2, relation: 'conflicts', note: '' },
          ],
        }}
        height={400}
      />,
    )
    const btn = screen.getByRole('button', { name: /替代\(1\)/ })
    fireEvent.click(btn)
    expect(btn.getAttribute('aria-pressed')).toBe('true')
    expect(container.querySelector('.mg-edge[data-edge-id="10"]')!.classList.contains('is-highlighted')).toBe(true)
    expect(container.querySelector('.mg-edge[data-edge-id="11"]')!.classList.contains('is-dim')).toBe(true)
  })

  it('孤立节点在统计与画布区域里明确单列', () => {
    const { container } = render(
      <MemoryGraph
        graph={{
          nodes: [node(1, { degree: 0 }), node(2, { namespace: '配置', degree: 0 })],
          edges: [],
          truncated: false,
        }}
        height={400}
      />,
    )
    expect(screen.getByText(/2 条无关联已单列/)).toBeTruthy()
    expect(container.querySelector('.mg-orphan-zone')).not.toBeNull()
    expect(screen.getByText(/无可见关系 · 2/)).toBeTruthy()
  })

  it('提供缩放、适应、重排与全屏控制，缩放读数随操作更新', () => {
    render(<MemoryGraph graph={graph} height={400} />)
    for (const name of ['放大', '缩小', '适应画布', '重新布局', '全屏查看']) {
      expect(screen.getByLabelText(name)).toBeTruthy()
    }
    const readout = screen.getByLabelText(/当前缩放/)
    const before = readout.textContent
    fireEvent.click(screen.getByLabelText('放大'))
    expect(readout.textContent).not.toBe(before)
  })

  it('裁剪提示在 truncated 时出现', () => {
    render(<MemoryGraph graph={{ ...graph, truncated: true }} height={400} />)
    expect(screen.getByText(/节点过多已裁剪/)).toBeTruthy()
  })

  it('关系图容器带完整无障碍描述', () => {
    render(<MemoryGraph graph={graph} height={400} />)
    const region = screen.getByRole('region', { name: /2 条记忆、1 条关系/ })
    expect(region.getAttribute('aria-label')).toContain('列表')
    expect(within(region).getByText('支付回调幂等')).toBeTruthy()
  })

  it('空图显示明确空态', () => {
    render(<MemoryGraph graph={{ nodes: [], edges: [], truncated: false }} height={400} />)
    expect(screen.getByText('当前筛选条件下没有可显示的节点')).toBeTruthy()
  })
})

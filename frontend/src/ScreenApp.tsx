import { useQuery } from '@tanstack/react-query'
import { Button, DatePicker, Select, Spin } from 'antd'
import dayjs from 'dayjs'
import { BarChart, HeatmapChart } from 'echarts/charts'
import { GridComponent, LegendComponent, TooltipComponent, VisualMapComponent } from 'echarts/components'
import { init, use, type EChartsCoreOption, type EChartsType } from 'echarts/core'
import { CanvasRenderer } from 'echarts/renderers'
import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import {
  APIError,
  readCatalog,
  readContext,
  readScreen,
  type AppContext,
  type Catalog,
  type ScreenBlock,
  type ScreenBuilding,
  type ScreenHeatmapCell,
  type ScreenRunSummary,
  type ScreenSummary,
} from './api'
import './screen.css'

use([BarChart, HeatmapChart, GridComponent, LegendComponent, TooltipComponent, VisualMapComponent, CanvasRenderer])

const refreshInterval = 30_000
const buildingLimit = 8
const dateFormat = 'YYYY-MM-DD'

function shanghaiToday() {
  const parts = new Intl.DateTimeFormat('en', {
    timeZone: 'Asia/Shanghai', year: 'numeric', month: '2-digit', day: '2-digit',
  }).formatToParts(new Date())
  const part = (type: string) => parts.find((item) => item.type === type)?.value
  return `${part('year')}-${part('month')}-${part('day')}`
}

function formatShanghai(value: string | number, seconds = false) {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return '—'
  const parts = new Intl.DateTimeFormat('en', {
    timeZone: 'Asia/Shanghai', year: 'numeric', month: '2-digit', day: '2-digit',
    hour: '2-digit', minute: '2-digit', ...(seconds ? { second: '2-digit' as const } : {}),
    hourCycle: 'h23',
  }).formatToParts(date)
  const part = (type: string) => parts.find((item) => item.type === type)?.value
  return `${part('year')}-${part('month')}-${part('day')} ${part('hour')}:${part('minute')}${seconds ? `:${part('second')}` : ''}`
}

function formatClock(value: number) {
  if (!value) return '—'
  return new Intl.DateTimeFormat('zh-CN', {
    timeZone: 'Asia/Shanghai', hour: '2-digit', minute: '2-digit', second: '2-digit', hourCycle: 'h23',
  }).format(new Date(value))
}

function shortID(value: string) {
  return value.length > 13 ? `${value.slice(0, 8)}…${value.slice(-4)}` : value
}

function blockLabel(block: Pick<ScreenBlock, 'code' | 'sections'>) {
  const first = block.sections[0]?.toString().padStart(2, '0')
  const last = block.sections.at(-1)?.toString().padStart(2, '0')
  return first === last ? first ?? block.code : `${first}-${last}`
}

function weekdayOf(date: string) {
  return new Date(`${date}T00:00:00Z`).getUTCDay() || 7
}

function runStateLabel(state: string) {
  return {
    running: '运行中', succeeded: '成功', partial: '部分完成',
    failed: '失败', cancelled: '已取消', interrupted: '已中断',
  }[state] ?? state
}

function phaseLabel(phase: string) {
  return {
    login: '登录', matrices: '矩阵采集', details: '详情采集', published: '已发布',
  }[phase] ?? phase
}

function usePageVisible() {
  const [visible, setVisible] = useState(() => document.visibilityState === 'visible')
  useEffect(() => {
    const update = () => setVisible(document.visibilityState === 'visible')
    document.addEventListener('visibilitychange', update)
    return () => document.removeEventListener('visibilitychange', update)
  }, [])
  return visible
}

function useOnline() {
  const [online, setOnline] = useState(() => navigator.onLine)
  useEffect(() => {
    const connected = () => setOnline(true)
    const disconnected = () => setOnline(false)
    window.addEventListener('online', connected)
    window.addEventListener('offline', disconnected)
    return () => {
      window.removeEventListener('online', connected)
      window.removeEventListener('offline', disconnected)
    }
  }, [])
  return online
}

function errorMessage(error: Error) {
  return error instanceof APIError ? error.message : '请检查服务连接后重试。'
}

export default function ScreenApp() {
  const visible = usePageVisible()
  const online = useOnline()
  const context = useQuery({
    queryKey: ['screen-context'],
    queryFn: ({ signal }) => readContext(signal),
    refetchInterval: visible && online ? refreshInterval : false,
    refetchIntervalInBackground: false,
  })
  const wasActive = useRef(visible && online)
  useEffect(() => {
    const active = visible && online
    if (active && !wasActive.current) void context.refetch()
    wasActive.current = active
  }, [visible, online])

  if (context.isPending && !context.data) return <ScreenLoading>正在读取数据上下文…</ScreenLoading>
  if (context.isError && !context.data) {
    return <ScreenFailure title="无法读取数据上下文" description={errorMessage(context.error)}
      action={<Button onClick={() => void context.refetch()}>重试</Button>} />
  }
  if (context.data === null) {
    return <ScreenFailure title="暂无已发布的数据" description="同步任务发布新快照后，这里会自动显示数据。"
      action={<Button onClick={() => void context.refetch()}>刷新</Button>} />
  }
  if (!context.data) return <ScreenLoading>正在读取数据上下文…</ScreenLoading>

  return <ScreenDashboard key={context.data.snapshot_id} context={context.data}
    visible={visible} online={online} onRefreshContext={() => void context.refetch()} />
}

function ScreenDashboard({ context, visible, online, onRefreshContext }: {
  context: AppContext
  visible: boolean
  online: boolean
  onRefreshContext: () => void
}) {
  const catalog = useQuery({
    queryKey: ['catalog', context.snapshot_id],
    queryFn: ({ signal }) => readCatalog(context.snapshot_id, signal),
  })
  if (catalog.isPending && !catalog.data) return <ScreenLoading>正在读取日期与大节目录…</ScreenLoading>
  if (catalog.isError && !catalog.data) {
    return <ScreenFailure title="无法读取目录" description={errorMessage(catalog.error)}
      action={<Button onClick={() => void catalog.refetch()}>重试</Button>} />
  }
  if (!catalog.data) return <ScreenLoading>正在读取日期与大节目录…</ScreenLoading>
  return <ScreenBoard context={context} catalog={catalog.data} visible={visible} online={online}
    onRefreshContext={onRefreshContext} />
}

function initialDate(catalog: Catalog) {
  const today = shanghaiToday()
  return today >= catalog.coverage_start && today <= catalog.coverage_end ? today : ''
}

function firstBlock(catalog: Catalog, date: string) {
  if (!date) return ''
  return catalog.blocks.find((block) => block.weekday === weekdayOf(date))?.code ?? ''
}

function ScreenBoard({ context, catalog, visible, online, onRefreshContext }: {
  context: AppContext
  catalog: Catalog
  visible: boolean
  online: boolean
  onRefreshContext: () => void
}) {
  const [date, setDate] = useState(() => initialDate(catalog))
  const [block, setBlock] = useState(() => firstBlock(catalog, initialDate(catalog)))
  const [campus, setCampus] = useState('')
  const campuses = useMemo(
    () => Array.from(new Map(catalog.buildings.map((building) => [building.campus_id, building.campus_name]))),
    [catalog.buildings],
  )
  const blocks = useMemo(
    () => date ? catalog.blocks.filter((item) => item.weekday === weekdayOf(date)) : [],
    [catalog.blocks, date],
  )
  const hasSelection = date !== '' && block !== ''
  const screen = useQuery({
    queryKey: ['screen', context.snapshot_id, date, block, campus],
    enabled: hasSelection,
    queryFn: ({ signal }) => readScreen({
      snapshot_id: context.snapshot_id, date, block, ...(campus ? { campus_id: campus } : {}),
    }, signal),
    refetchInterval: visible && online ? refreshInterval : false,
    refetchIntervalInBackground: false,
    gcTime: 0,
  })
  const wasActive = useRef(visible && online && hasSelection)
  useEffect(() => {
    const active = visible && online && hasSelection
    if (active && !wasActive.current) void screen.refetch()
    wasActive.current = active
  }, [visible, online, hasSelection])

  function changeDate(value: string) {
    setDate(value)
    setBlock(firstBlock(catalog, value))
  }

  const data = screen.data
  const criticalError = screen.error instanceof APIError && (screen.error.status === 410 || screen.error.status === 409)
  const showData = !!data && !criticalError
  const initialToday = shanghaiToday()
  const todayCovered = initialToday >= catalog.coverage_start && initialToday <= catalog.coverage_end
  const syncedAt = data?.selection.synced_at ?? context.synced_at
  const coverageStart = data?.selection.coverage_start ?? catalog.coverage_start
  const coverageEnd = data?.selection.coverage_end ?? catalog.coverage_end
  const warning = !online
    ? `网络已断开，保留 ${formatClock(screen.dataUpdatedAt)} 的最后成功数据。`
    : screen.isError && data && !criticalError
      ? `刷新失败，显示 ${formatClock(screen.dataUpdatedAt)} 的最后成功数据：${errorMessage(screen.error)}`
      : ''

  return <main className="screen-page">
    <header className="screen-header">
      <div className="screen-brand">
        <span className="screen-eyebrow">曲奇查空教室助手</span>
        <h1>数据大屏</h1>
      </div>
      <div className="screen-snapshot">
        <span>快照 {shortID(context.snapshot_id)}</span>
        <span>{data?.selection.term ?? '—'}</span>
        <span>覆盖 {coverageStart} 至 {coverageEnd}</span>
        <span>发布 {formatShanghai(syncedAt)}</span>
        {context.is_stale && <span className="screen-badge screen-badge--warning">数据较旧</span>}
        {!context.details_complete && <span className="screen-badge screen-badge--warning">详情不完整</span>}
      </div>
    </header>

    <section className="screen-toolbar" aria-label="大屏筛选">
      <div className="screen-filters">
        <label className="screen-field">
          <span>日期</span>
          <DatePicker value={date ? dayjs(date) : null} inputReadOnly format={dateFormat}
            aria-label="统计日期" placeholder="选择覆盖范围内日期"
            minDate={dayjs(catalog.coverage_start)} maxDate={dayjs(catalog.coverage_end)}
            defaultPickerValue={dayjs(date || catalog.coverage_start)}
            onChange={(value) => changeDate(value?.format(dateFormat) ?? '')} />
        </label>
        <label className="screen-field">
          <span>大节</span>
          <Select value={block || undefined} aria-label="统计大节" placeholder="选择大节"
            options={blocks.map((item) => ({
              value: item.code, label: `${blockLabel(item)} · ${item.start_time}–${item.end_time}`,
            }))}
            onChange={setBlock} />
        </label>
        <label className="screen-field">
          <span>来源校区</span>
          <Select value={campus} aria-label="来源校区"
            options={[{ value: '', label: '全部校区' }, ...campuses.map(([id, name]) => ({ value: id, label: name }))]}
            onChange={setCampus} />
        </label>
      </div>
      <div className="screen-toolbar-actions">
        <span className="screen-refresh-note">
          {visible ? (online ? '每 30 秒自动刷新' : '离线，已暂停刷新') : '页面隐藏，已暂停刷新'}
          {screen.isFetching && <span className="screen-updating">更新中</span>}
        </span>
        <Button onClick={() => void screen.refetch()} disabled={!hasSelection} loading={screen.isFetching}>刷新</Button>
      </div>
    </section>

    {!todayCovered && date === '' && <div className="screen-notice screen-notice--warning">
      今天（{initialToday}）不在数据覆盖范围（{catalog.coverage_start} 至 {catalog.coverage_end}）内，请选择日期。
    </div>}
    {date && blocks.length === 0 && <div className="screen-notice screen-notice--warning">所选日期没有可用大节。</div>}
    {warning && <div className="screen-notice screen-notice--warning">{warning}</div>}

    {hasSelection && screen.isPending && !data && <section className="screen-state-panel" role="status">
      <Spin size="small" /><span>正在汇总大屏数据…</span>
    </section>}
    {hasSelection && screen.isError && (!data || criticalError) && <section className="screen-state-panel">
      <h2>{criticalError ? '数据快照已更新' : '无法读取大屏数据'}</h2>
      <p>{criticalError ? '当前快照已失效，请刷新上下文以读取最新已发布快照。' : errorMessage(screen.error)}</p>
      <Button type="primary" onClick={criticalError
        ? () => {
          onRefreshContext()
          void screen.refetch()
        }
        : () => void screen.refetch()}>
        {criticalError ? '刷新数据上下文' : '重试'}
      </Button>
    </section>}

    {showData && data && <ScreenContent data={data} />}
  </main>
}

function ScreenContent({ data }: { data: ScreenSummary }) {
  return <>
    <RunStrip run={data.run_summary} />
    <Kpis data={data} />
    <div className="screen-charts">
      <section className="screen-panel" aria-labelledby="screen-buildings-title">
        <div className="screen-panel-head">
          <h2 id="screen-buildings-title">来源楼空闲分布</h2>
          <span>按空闲数降序</span>
        </div>
        <ScreenBuildingChart buildings={data.buildings} />
        <div className="screen-panel-foot">
          {data.buildings.length > buildingLimit
            ? `展示空闲数前 ${buildingLimit} 栋，共 ${data.buildings.length} 栋`
            : `共 ${data.buildings.length} 栋来源楼`}
          <span>未知与缺观测不视为空闲</span>
        </div>
      </section>
      <section className="screen-panel" aria-labelledby="screen-heatmap-title">
        <div className="screen-panel-head">
          <h2 id="screen-heatmap-title">本周占用热力</h2>
          <span>已识别观测中的占用比例</span>
        </div>
        <ScreenHeatmapChart cells={data.heatmap} />
        <div className="screen-panel-foot">
          <span>占用率 =（占用 + 复合）/（空闲 + 占用 + 复合）</span>
          <span>未知与缺观测不进入分母</span>
        </div>
      </section>
      <section className="screen-panel" aria-labelledby="screen-query-buildings-title">
        <div className="screen-panel-head">
          <h2 id="screen-query-buildings-title">近 7 天热门查询楼栋</h2>
          <span>共 {data.query_insights.total_searches.toLocaleString('zh-CN')} 次空教室查询</span>
        </div>
        <RankingBarChart items={data.query_insights.top_buildings.map((building) => ({
          label: `${building.campus_name} · ${building.building_name}`,
          value: building.query_count,
        }))} color="#c89570" ariaLabel="近七天被查询最多的楼栋" empty="近 7 天暂无指定楼栋的查询记录。"
        />
        <div className="screen-panel-foot">
          <span>按指定单栋楼的查询次数排序</span>
          <span>全校区查询不归入具体楼栋</span>
        </div>
      </section>
      <section className="screen-panel" aria-labelledby="screen-query-times-title">
        <div className="screen-panel-head">
          <h2 id="screen-query-times-title">近 7 天热门查询时段</h2>
          <span>按查询条件中的起止时间统计</span>
        </div>
        <RankingBarChart items={data.query_insights.top_time_ranges.map((range) => ({
          label: `${range.start_time}–${range.end_time}`,
          value: range.query_count,
        }))} color="#9c6644" ariaLabel="近七天被查询最多的时间段" empty="近 7 天暂无空教室查询时段记录。"
        />
        <div className="screen-panel-foot">
          <span>仅统计用户主动发起的成功查询</span>
          <span>不含翻页、失败请求与自动刷新</span>
        </div>
      </section>
    </div>
  </>
}

function Kpis({ data }: { data: ScreenSummary }) {
  const items = [
    { label: '范围内房间', value: data.totals.rooms_in_scope, hint: `快照共 ${data.totals.snapshot_rooms} 条`, tone: 'neutral' },
    { label: '空闲', value: data.totals.free, hint: '明确空闲', tone: 'primary' },
    { label: '占用', value: data.totals.occupied, hint: '单一已知占用', tone: 'dark' },
    { label: '复合状态', value: data.totals.composite, hint: '独立计数', tone: 'tan' },
    { label: '未知', value: data.totals.unknown, hint: '存在观测但未识别', tone: 'unknown' },
    { label: '缺观测', value: data.totals.missing, hint: '房间无观测行', tone: 'missing' },
    { label: '详情缺失', value: data.totals.details_unavailable, hint: '附加指标', tone: 'unknown' },
  ]
  return <section className="screen-kpis" aria-label="当前范围状态汇总">
    {items.map((item) => <div key={item.label} className={`screen-kpi screen-kpi--${item.tone}`}>
      <span className="screen-kpi-label">{item.label}</span>
      <strong className="screen-kpi-value">{item.value.toLocaleString('zh-CN')}</strong>
      <span className="screen-kpi-hint">{item.hint}</span>
    </div>)}
  </section>
}

function RunStrip({ run }: { run: ScreenRunSummary | null }) {
  if (!run) return <div className="screen-sync"><span className="screen-sync-label">同步运行</span>
    <span className="screen-sync-empty">暂无同步运行记录</span></div>
  const matrixPercent = run.matrices_total > 0 ? Math.min(100, Math.round(run.matrices_done / run.matrices_total * 100)) : 0
  const detailPercent = run.details_total > 0 ? Math.min(100, Math.round(run.details_done / run.details_total * 100)) : 0
  return <div className="screen-sync">
    <span className="screen-sync-label">同步运行</span>
    <code>{shortID(run.run_id)}</code>
    <span className={`screen-run-state screen-run-state--${run.state}`}>{runStateLabel(run.state)}</span>
    <span>{phaseLabel(run.phase)}</span>
    <div className="screen-run-progress">
      <span>矩阵</span>
      <div className="screen-progress-track"><i style={{ width: `${matrixPercent}%` }} /></div>
      <strong>{run.matrices_done}/{run.matrices_total}</strong>
    </div>
    <div className="screen-run-progress">
      <span>详情</span>
      <div className="screen-progress-track"><i style={{ width: `${detailPercent}%` }} /></div>
      <strong>{run.details_done}/{run.details_total}</strong>
    </div>
    <span className="screen-sync-updated">更新 {formatShanghai(run.updated_at)}</span>
  </div>
}

type ChartOption = EChartsCoreOption

function EChart({ option, label, className }: { option: ChartOption; label: string; className: string }) {
  const elementRef = useRef<HTMLDivElement>(null)
  const chartRef = useRef<EChartsType | null>(null)
  useEffect(() => {
    const element = elementRef.current
    if (!element) return
    const chart = init(element, undefined, { renderer: 'canvas' })
    chartRef.current = chart
    const observer = new ResizeObserver(() => chart.resize())
    observer.observe(element)
    return () => {
      observer.disconnect()
      chart.dispose()
      chartRef.current = null
    }
  }, [])
  useEffect(() => {
    chartRef.current?.setOption(option, { notMerge: true })
  }, [option])
  return <div ref={elementRef} className={className} role="img" aria-label={label} />
}

const statusSeries = [
  { key: 'free' as const, name: '空闲', color: '#9c6644' },
  { key: 'occupied' as const, name: '占用', color: '#403a35' },
  { key: 'composite' as const, name: '复合', color: '#c89570' },
  { key: 'unknown' as const, name: '未知', color: '#dfcdbd' },
  { key: 'missing' as const, name: '缺观测', color: '#d1cbc5' },
]

function ScreenBuildingChart({ buildings }: { buildings: ScreenBuilding[] }) {
  const visibleBuildings = useMemo(() => buildings.slice(0, buildingLimit), [buildings])
  const option = useMemo<ChartOption>(() => {
    const labels = visibleBuildings.map((building) => `${building.campus_name} · ${building.building_name}`)
    return {
      animationDuration: 250,
      color: statusSeries.map((item) => item.color),
      legend: {
        top: 0, left: 0, itemWidth: 10, itemHeight: 8,
        textStyle: { color: '#78716c', fontSize: 11 },
      },
      tooltip: {
        trigger: 'axis', axisPointer: { type: 'shadow' }, renderMode: 'richText',
        formatter: (params: unknown) => {
          const list = Array.isArray(params) ? params : [params]
          const index = Number((list[0] as { dataIndex?: number } | undefined)?.dataIndex ?? 0)
          const building = visibleBuildings[index]
          if (!building) return ''
          return [
            `${building.campus_name} · ${building.building_name}`,
            `范围内 ${building.rooms_in_scope} 间`,
            `空闲 ${building.free} · 占用 ${building.occupied} · 复合 ${building.composite}`,
            `未知 ${building.unknown} · 缺观测 ${building.missing}`,
          ].join('\n')
        },
      },
      grid: { left: 130, right: 18, top: 42, bottom: 10 },
      xAxis: {
        type: 'value', minInterval: 1,
        axisLabel: { color: '#78716c', fontSize: 10 },
        splitLine: { lineStyle: { color: '#f0ece8' } },
      },
      yAxis: {
        type: 'category', inverse: true, data: labels,
        axisTick: { show: false }, axisLine: { show: false },
        axisLabel: { color: '#57534e', fontSize: 11, width: 118, overflow: 'truncate' },
      },
      series: statusSeries.map((item) => ({
        name: item.name, type: 'bar', stack: 'rooms', barWidth: 14,
        emphasis: { focus: 'series' },
        itemStyle: { borderRadius: item.key === 'missing' ? [0, 4, 4, 0] : 0 },
        data: visibleBuildings.map((building) => building[item.key]),
      })),
    }
  }, [visibleBuildings])
  if (visibleBuildings.length === 0) return <div className="screen-chart-empty">当前范围没有来源楼数据。</div>
  return <EChart option={option} className="screen-chart" label="各来源楼房间状态堆叠条形图" />
}

type HeatmapDatum = {
  value: [number, number, number]
  date: string
  blockName: string
  rate: number | null
  rooms: number
  free: number
  occupied: number
  composite: number
  unknown: number
  missing: number
}

function ScreenHeatmapChart({ cells }: { cells: ScreenHeatmapCell[] }) {
  const option = useMemo<ChartOption>(() => {
    const dates = Array.from(new Set(cells.map((cell) => cell.date))).sort()
    const blockMap = new Map<string, ScreenBlock>()
    for (const cell of cells) blockMap.set(cell.block.code, cell.block)
    const blocks = Array.from(blockMap.values()).sort((left, right) =>
      left.start_time.localeCompare(right.start_time) || left.code.localeCompare(right.code))
    const xLabels = dates.map((date) => `${date.slice(5)} 周${'一二三四五六日'[weekdayOf(date) - 1]}`)
    const yLabels = blocks.map(blockLabel)
    const data: HeatmapDatum[] = cells.map((cell) => ({
      value: [dates.indexOf(cell.date), blocks.findIndex((block) => block.code === cell.block.code),
        cell.occupancy_rate === null ? -1 : cell.occupancy_rate],
      date: cell.date, blockName: blockLabel(cell.block), rate: cell.occupancy_rate,
      rooms: cell.rooms_in_scope, free: cell.free, occupied: cell.occupied,
      composite: cell.composite, unknown: cell.unknown, missing: cell.missing,
    }))
    return {
      animationDuration: 250,
      tooltip: {
        trigger: 'item', renderMode: 'richText',
        formatter: (params: unknown) => {
          const datum = (params as { data?: HeatmapDatum }).data
          if (!datum || !Array.isArray(datum.value)) return ''
          return [
            `${datum.date} · ${datum.blockName}`,
            `占用率 ${datum.rate === null ? '—（无有效观测）' : `${Math.round(datum.rate * 100)}%`}`,
            `空闲 ${datum.free} · 占用 ${datum.occupied} · 复合 ${datum.composite}`,
            `未知 ${datum.unknown} · 缺观测 ${datum.missing} · 范围内 ${datum.rooms}`,
          ].join('\n')
        },
      },
      grid: { left: 54, right: 18, top: 12, bottom: 66 },
      xAxis: {
        type: 'category', data: xLabels, splitArea: { show: false },
        axisTick: { show: false }, axisLine: { lineStyle: { color: '#ded8d2' } },
        axisLabel: { color: '#78716c', fontSize: 10, interval: 0 },
      },
      yAxis: {
        type: 'category', inverse: true, data: yLabels, splitArea: { show: false },
        axisTick: { show: false }, axisLine: { show: false },
        axisLabel: { color: '#57534e', fontSize: 11 },
      },
      visualMap: {
        min: 0, max: 1, calculable: false, orient: 'horizontal',
        left: 'center', bottom: 2,
        text: ['占用高', '占用低'], textStyle: { color: '#78716c', fontSize: 10 },
        inRange: { color: ['#f0e8e1', '#cda98d', '#9c6644'] },
        outOfRange: { color: '#ebe6e1' },
      },
      series: [{
        type: 'heatmap', data,
        itemStyle: { borderColor: '#ffffff', borderWidth: 3, borderRadius: 4 },
        label: {
          show: true, color: '#3f3a35', fontSize: 10,
          formatter: (params: unknown) => {
            const datum = (params as { data?: HeatmapDatum }).data
            return !datum || datum.rate === null ? '—' : `${Math.round(datum.rate * 100)}%`
          },
        },
        emphasis: { itemStyle: { borderColor: '#6f462b', borderWidth: 2 } },
      }],
    }
  }, [cells])
  if (cells.length === 0) return <div className="screen-chart-empty">当前周没有可展示的大节数据。</div>
  return <EChart option={option} className="screen-chart" label="所选教学周各大节占用率热力图" />
}

function RankingBarChart({ items, color, ariaLabel, empty }: {
  items: { label: string; value: number }[]
  color: string
  ariaLabel: string
  empty: string
}) {
  const option = useMemo<ChartOption>(() => {
    const labels = items.map((item) => item.label)
    const values = items.map((item) => item.value)
    return {
      animationDuration: 250,
      tooltip: {
        trigger: 'axis', axisPointer: { type: 'shadow' }, renderMode: 'richText',
        formatter: (params: unknown) => {
          const list = Array.isArray(params) ? params : [params]
          const index = Number((list[0] as { dataIndex?: number } | undefined)?.dataIndex ?? 0)
          const item = items[index]
          return item ? `${item.label}\n查询 ${item.value} 次` : ''
        },
      },
      grid: { left: 132, right: 34, top: 4, bottom: 18 },
      xAxis: {
        type: 'value', minInterval: 1,
        axisLabel: { color: '#8a827b', fontSize: 9 },
        splitLine: { lineStyle: { color: '#f1ede9' } },
      },
      yAxis: {
        type: 'category', inverse: true, data: labels,
        axisTick: { show: false }, axisLine: { show: false },
        axisLabel: { color: '#57534e', fontSize: 10, width: 120, overflow: 'truncate' },
      },
      series: [{
        type: 'bar', data: values, barWidth: 10,
        itemStyle: { color, borderRadius: [0, 4, 4, 0] },
        label: { show: true, position: 'right', color: '#57534e', fontSize: 10, formatter: '{c} 次' },
      }],
    }
  }, [items, color])
  if (items.length === 0) return <div className="screen-chart-empty">{empty}</div>
  return <EChart option={option} className="screen-chart" label={ariaLabel} />
}

function ScreenLoading({ children }: { children: string }) {
  return <main className="screen-page screen-page--center">
    <div className="screen-state-panel" role="status"><Spin size="small" /><span>{children}</span></div>
  </main>
}

function ScreenFailure({ title, description, action }: {
  title: string
  description: string
  action: ReactNode
}) {
  return <main className="screen-page screen-page--center">
    <section className="screen-state-panel">
      <h2>{title}</h2><p>{description}</p><div>{action}</div>
    </section>
  </main>
}

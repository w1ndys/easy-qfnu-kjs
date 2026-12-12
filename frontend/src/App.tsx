import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Alert, Button, Spin } from 'antd'
import { useId, useState, type FormEvent } from 'react'
import { APIError, readCatalog, readContext, readRooms, type Catalog, type Selection } from './api'

function shanghaiToday() {
  const parts = new Intl.DateTimeFormat('en', {
    timeZone: 'Asia/Shanghai', year: 'numeric', month: '2-digit', day: '2-digit',
  }).formatToParts(new Date())
  const part = (type: string) => parts.find((item) => item.type === type)?.value
  return `${part('year')}-${part('month')}-${part('day')}`
}

function ErrorNotice({ error, onRetry, reload }: { error: Error; onRetry: () => void; reload: () => void }) {
  const needsNewSnapshot = error instanceof APIError && (error.status === 410 || error.status === 409)
  return <Alert showIcon type="error" title="读取数据失败"
    description={error instanceof APIError ? error.message : '请检查服务连接后重试。'}
    action={<Button onClick={needsNewSnapshot ? reload : onRetry}>{needsNewSnapshot ? '刷新数据' : '重试'}</Button>} />
}

export function App() {
  const client = useQueryClient()
  const [revision, setRevision] = useState(0)
  const context = useQuery({ queryKey: ['context', revision], queryFn: ({ signal }) => readContext(signal) })
  function reload() {
    client.removeQueries({ queryKey: ['context', revision] })
    client.removeQueries({ queryKey: ['catalog'] })
    setRevision((value) => value + 1)
  }

  return (
    <main className="page">
      <header className="intro">
        <p className="university">曲阜师范大学</p>
        <h1>空教室查询</h1>
        <p className="intro-description">按教学楼、日期和大节查看空闲教室。</p>
      </header>
      {context.isPending && <div className="panel state-panel" role="status"><Spin size="small" /> 正在读取数据</div>}
      {context.isError && <ErrorNotice error={context.error} onRetry={() => void context.refetch()} reload={reload} />}
      {context.isSuccess && (context.data
        ? <Snapshot key={`${context.data}-${revision}`} id={context.data} reload={reload} />
        : <section className="panel state-panel">
          <h2>暂无已发布的数据</h2>
          <p>数据发布后即可查询空闲教室。</p>
          <Button onClick={reload}>刷新数据</Button>
        </section>)}
    </main>
  )
}

function Snapshot({ id, reload }: { id: string; reload: () => void }) {
  const catalog = useQuery({ queryKey: ['catalog', id], queryFn: ({ signal }) => readCatalog(id, signal) })
  if (catalog.isPending) return <div className="panel state-panel" role="status"><Spin size="small" /> 正在读取查询选项</div>
  if (catalog.isError) return <ErrorNotice error={catalog.error} onRetry={() => void catalog.refetch()} reload={reload} />
  return <AvailabilityForm snapshot={id} catalog={catalog.data} reload={reload} />
}

function AvailabilityForm({ snapshot, catalog, reload }: { snapshot: string; catalog: Catalog; reload: () => void }) {
  const dateHintId = useId()
  const today = shanghaiToday()
  const [date, setDate] = useState(() => today >= catalog.coverage_start && today <= catalog.coverage_end ? today : '')
  const [campus, setCampus] = useState('')
  const [buildingID, setBuildingID] = useState('')
  const [blockCode, setBlockCode] = useState('')
  const [request, setRequest] = useState<{ selection: Selection; attempt: number } | null>(null)

  const campuses = Array.from(new Map(catalog.buildings.map((building) => [building.campus_id, building.campus_name])))
  const buildings = campus ? catalog.buildings.filter((building) => building.campus_id === campus) : catalog.buildings
  const building = buildings.find((item) => item.building_id === buildingID)
  const dateCovered = date !== '' && date >= catalog.coverage_start && date <= catalog.coverage_end
  // Interpret a business date as a calendar day, independent of the device timezone.
  const weekday = dateCovered ? new Date(`${date}T00:00:00Z`).getUTCDay() || 7 : 0
  const blocks = catalog.blocks.filter((item) => item.weekday === weekday)
  const block = blocks.find((item) => item.code === blockCode)
  const rooms = useQuery({
    queryKey: ['available-rooms', request],
    enabled: request !== null,
    queryFn: ({ signal }) => readRooms(request!.selection, signal),
    gcTime: 0,
  })

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!building || !block || !dateCovered) return
    setRequest((previous) => ({
      selection: { snapshot_id: snapshot, building_id: building.building_id, date, block: block.code },
      attempt: (previous?.attempt ?? 0) + 1,
    }))
  }

  return (
    <>
      <section className="panel filters" aria-labelledby="filter-title">
        <div className="section-heading">
          <h2 id="filter-title">查询条件</h2>
          <p id={dateHintId}>数据覆盖 <time>{catalog.coverage_start}</time> 至 <time>{catalog.coverage_end}</time></p>
        </div>
        <form onSubmit={submit}>
          <div className="field-grid">
            <label>校区
              <select value={campus} onChange={(event) => {
                setCampus(event.target.value)
                setBuildingID('')
                setRequest(null)
              }}>
                <option value="">全部校区</option>
                {campuses.map(([id, name]) => <option key={id} value={id}>{name}</option>)}
              </select>
            </label>
            <label>教学楼
              <select required value={buildingID} onChange={(event) => {
                setBuildingID(event.target.value)
                setRequest(null)
              }}>
                <option value="">请选择教学楼</option>
                {buildings.map((item) => <option key={item.building_id} value={item.building_id}>
                  {campus ? item.building_name : `${item.building_name} · ${item.campus_name}`}
                </option>)}
              </select>
            </label>
            <label>日期
              <input type="date" required value={date} min={catalog.coverage_start} max={catalog.coverage_end}
                aria-describedby={dateHintId} onChange={(event) => {
                  setDate(event.target.value)
                  setBlockCode('')
                  setRequest(null)
                }} />
            </label>
            <label>大节
              <select required disabled={blocks.length === 0} value={blockCode} onChange={(event) => {
                setBlockCode(event.target.value)
                setRequest(null)
              }}>
                <option value="">{dateCovered && blocks.length === 0 ? '当日没有可选大节' : '请选择大节'}</option>
                {blocks.map((item) => <option key={item.code} value={item.code}>
                  {item.sections.join('、')} 节（{item.start_time}–{item.end_time}）
                </option>)}
              </select>
            </label>
          </div>
          {!dateCovered && <p className="field-hint">{!date && (today < catalog.coverage_start || today > catalog.coverage_end)
            ? '今天不在数据覆盖范围内，请选择覆盖范围内的日期。' : '请选择覆盖范围内的日期。'}</p>}
          <Button type="primary" htmlType="submit" size="large" loading={request !== null && rooms.isFetching}
            disabled={!building || !dateCovered || !block}>查询空教室</Button>
        </form>
      </section>
      {request && <section className="panel results" aria-labelledby="results-title" aria-live="polite" aria-busy={rooms.isFetching}>
        <div className="section-heading">
          <h2 id="results-title">空闲教室</h2>
          {rooms.isSuccess && <p className="count">{rooms.data.length} 间</p>}
        </div>
        {rooms.isPending && <p role="status">正在查询空闲教室…</p>}
        {rooms.isError && <ErrorNotice error={rooms.error} onRetry={() => void rooms.refetch()} reload={reload} />}
        {rooms.isSuccess && <>
          <p className="result-summary">{building?.building_name} · {date} · {block?.start_time}–{block?.end_time}</p>
          {rooms.data.length === 0 ? <p className="empty-result">这个时段没有空闲教室。</p>
            : <ul className="room-list">{rooms.data.map((room) => <li key={room.upstream_room_id}>{room.room_name}</li>)}</ul>}
        </>}
      </section>}
    </>
  )
}

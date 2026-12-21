import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Alert, Button, DatePicker, Drawer, Form, Input, Pagination, Segmented, Select, Spin, Typography } from 'antd'
import dayjs from 'dayjs'
import { useEffect, useId, useState } from 'react'
import { APIError, readCatalog, readContext, readRoomDay, readRoomDetails, readRooms, type Catalog, type Room, type RoomDetails, type Selection } from './api'

const { Text, Title } = Typography
const dateFormat = 'YYYY-MM-DD'
const pageSize = 20
const dateModes = [
  { value: 'today', label: '今天' },
  { value: 'tomorrow', label: '明天' },
  { value: 'custom', label: '自定义' },
] as const
type DateMode = (typeof dateModes)[number]['value']

function shanghaiToday() {
  const parts = new Intl.DateTimeFormat('en', {
    timeZone: 'Asia/Shanghai', year: 'numeric', month: '2-digit', day: '2-digit',
  }).formatToParts(new Date())
  const part = (type: string) => parts.find((item) => item.type === type)?.value
  return `${part('year')}-${part('month')}-${part('day')}`
}

function formatSyncedAt(value: string) {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return ''
  const parts = new Intl.DateTimeFormat('en', {
    timeZone: 'Asia/Shanghai', year: 'numeric', month: '2-digit', day: '2-digit',
    hour: '2-digit', minute: '2-digit', hourCycle: 'h23',
  }).formatToParts(date)
  const part = (type: string) => parts.find((item) => item.type === type)?.value
  return `${part('year')}-${part('month')}-${part('day')} ${part('hour')}:${part('minute')}`
}

function blockLabel(code: string, sections: number[]) {
  const first = sections[0]?.toString().padStart(2, '0')
  const last = sections.at(-1)?.toString().padStart(2, '0')
  return first === last ? first ?? code : `${first}-${last}`
}

function dayState(state: string) {
  if (state === 'free') return { label: '空闲', kind: 'free' }
  if (state === 'unknown') return { label: '未知', kind: 'unknown' }
  if (state === 'missing') return { label: '缺观测', kind: 'missing' }
  return { label: '占用', kind: 'occupied' }
}

function ErrorNotice({ error, onRetry, reload }: { error: Error; onRetry: () => void; reload: () => void }) {
  const initialWait = error instanceof APIError && error.status === 429 ? Math.max(0, Math.ceil(error.retryAfter ?? 0)) : 0
  const [waitSeconds, setWaitSeconds] = useState(initialWait)
  useEffect(() => {
    const seconds = error instanceof APIError && error.status === 429 ? Math.max(0, Math.ceil(error.retryAfter ?? 0)) : 0
    setWaitSeconds(seconds)
    if (seconds <= 0) return
    let remaining = seconds
    const timer = window.setInterval(() => {
      remaining -= 1
      setWaitSeconds(Math.max(0, remaining))
      if (remaining <= 0) window.clearInterval(timer)
    }, 1000)
    return () => window.clearInterval(timer)
  }, [error])
  const needsNewSnapshot = error instanceof APIError && (error.status === 410 || error.status === 409)
  const rateLimited = error instanceof APIError && error.status === 429
  const waiting = waitSeconds > 0
  const description = waiting ? `请求过于频繁，请在 ${waitSeconds} 秒后重试。`
    : error instanceof APIError ? error.message : '请检查服务连接后重试。'
  const actionLabel = waiting ? `${waitSeconds} 秒后可重试` : needsNewSnapshot ? '刷新数据' : '重试'
  return <Alert showIcon type="error" title={rateLimited ? '请求过于频繁' : '读取数据失败'}
    description={description}
    action={<Button disabled={waiting} onClick={needsNewSnapshot ? reload : onRetry}>{actionLabel}</Button>} />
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
  const stale = context.data?.is_stale === true
  const detailsIncomplete = context.data ? !context.data.details_complete : false
  const syncedAt = formatSyncedAt(context.data?.synced_at ?? '')

  return (
    <main className="page">
      <header className="topbar">
        <Title className="page-title">曲奇查空教室助手</Title>
        <Text className="page-subtitle">本服务由微信公众号「曲奇味卷卷」提供技术支持</Text>
        {stale && <Text className="status-note">数据较旧{syncedAt ? `：上次同步于 ${syncedAt}（北京时间）` : ''}</Text>}
        {detailsIncomplete && <Text className="status-note">占用详情不完整：部分占用说明未采集</Text>}
      </header>
      {context.isPending && <LoadingPanel>正在读取数据</LoadingPanel>}
      {context.isError && <section className="panel">
        <ErrorNotice error={context.error} onRetry={() => void context.refetch()} reload={reload} />
      </section>}
      {context.isSuccess && (context.data
        ? <Snapshot key={`${context.data.snapshot_id}-${revision}`} id={context.data.snapshot_id} reload={reload} />
        : <section className="panel state-panel state-panel--stack">
          <Text>暂无已发布的数据</Text>
          <Button onClick={reload}>刷新数据</Button>
        </section>)}
    </main>
  )
}

function LoadingPanel({ children }: { children: string }) {
  return <section className="panel state-panel" role="status">
    <Spin size="small" /> <Text>{children}</Text>
  </section>
}

function Snapshot({ id, reload }: { id: string; reload: () => void }) {
  const catalog = useQuery({ queryKey: ['catalog', id], queryFn: ({ signal }) => readCatalog(id, signal) })
  if (catalog.isPending) return <LoadingPanel>正在读取查询选项</LoadingPanel>
  if (catalog.isError) return <section className="panel">
    <ErrorNotice error={catalog.error} onRetry={() => void catalog.refetch()} reload={reload} />
  </section>
  return <AvailabilityForm snapshot={id} catalog={catalog.data} reload={reload} />
}

function AvailabilityForm({ snapshot, catalog, reload }: { snapshot: string; catalog: Catalog; reload: () => void }) {
  const fieldId = useId()
  const [dateMode, setDateMode] = useState<DateMode>('today')
  const [date, setDate] = useState(shanghaiToday)
  const [campus, setCampus] = useState('')
  const [buildingID, setBuildingID] = useState<string>()
  const [startCode, setStartCode] = useState<string>()
  const [endCode, setEndCode] = useState<string>()
  const [request, setRequest] = useState<{ selection: Selection; attempt: number } | null>(null)
  const [selectedRoom, setSelectedRoom] = useState<Room | null>(null)
  const [keyword, setKeyword] = useState('')

  const campuses = Array.from(new Map(catalog.buildings.map((building) => [building.campus_id, building.campus_name])))
  const buildings = campus ? catalog.buildings.filter((building) => building.campus_id === campus) : catalog.buildings
  const building = buildings.find((item) => item.building_id === buildingID)
  const campusName = campuses.find(([id]) => id === campus)?.[1]
  const allBuildings = !!campusName && !buildingID
  const location = building ? { building_id: building.building_id } : allBuildings ? { campus_id: campus } : null
  const dateCovered = date !== '' && date >= catalog.coverage_start && date <= catalog.coverage_end
  // Interpret a business date as a calendar day, independent of the device timezone.
  const weekday = dateCovered ? new Date(`${date}T00:00:00Z`).getUTCDay() || 7 : 0
  const blocks = catalog.blocks.filter((item) => item.weekday === weekday)
  const startIndex = startCode === undefined ? 0 : blocks.findIndex((item) => item.code === startCode)
  const endIndex = endCode === undefined ? blocks.length - 1 : blocks.findIndex((item) => item.code === endCode)
  const startBlock = blocks[startIndex]
  const endBlock = blocks[endIndex]
  const reversed = !!startBlock && !!endBlock && startIndex > endIndex
  const canQuery = !!location && dateCovered && !!startBlock && !!endBlock && !reversed
  const blockOptions = blocks.map((item) => ({ value: item.code, label: blockLabel(item.code, item.sections) }))
  const rooms = useQuery({
    queryKey: ['available-rooms', request],
    enabled: request !== null,
    queryFn: ({ signal }) => readRooms(request!.selection, signal),
    gcTime: 0,
  })

  function resetResults() {
    setRequest(null)
    setSelectedRoom(null)
    setKeyword('')
  }

  function applyKeyword(value: string) {
    const q = value.trim()
    setKeyword(value)
    setRequest((previous) => previous && {
      selection: { ...previous.selection, q, page: 1 },
      attempt: previous.attempt + 1,
    })
  }

  function changePage(page: number) {
    if (!request || page === request.selection.page) return
    setSelectedRoom(null)
    setRequest((previous) => previous && {
      selection: { ...previous.selection, page },
      attempt: previous.attempt + 1,
    })
  }

  function changeDate(value: string) {
    setDate(value)
    setStartCode(undefined)
    setEndCode(undefined)
    resetResults()
  }

  function changeDateMode(mode: DateMode) {
    setDateMode(mode)
    if (mode === 'custom') {
      changeDate('')
      return
    }
    const today = shanghaiToday()
    const value = mode === 'tomorrow' ? dayjs(today).add(1, 'day').format(dateFormat) : today
    changeDate(value)
  }

  function submit() {
    if (!location || !canQuery) return
    setSelectedRoom(null)
    setKeyword('')
    setRequest((previous) => ({
      selection: {
        snapshot_id: snapshot, ...location, date, start_block: startCode ?? '', end_block: endCode ?? '',
        q: '', page: 1, page_size: pageSize,
      },
      attempt: (previous?.attempt ?? 0) + 1,
    }))
  }

  return (
    <div className="content-stack">
      <section className="panel" aria-label="查询条件">
        <Form layout="vertical" onFinish={submit} colon={false} className="query-form">
          <div className="filters-grid">
            <Form.Item label="校区" htmlFor={`${fieldId}-campus`}>
              <Select id={`${fieldId}-campus`} value={campus}
                options={[
                  { value: '', label: '全部校区' },
                  ...campuses.map(([id, name]) => ({ value: id, label: name })),
                ]}
                onChange={(value) => {
                  setCampus(value)
                  setBuildingID(undefined)
                  resetResults()
                }} />
            </Form.Item>
            <Form.Item label="教学楼" htmlFor={`${fieldId}-building`} required={!campus}>
              <Select id={`${fieldId}-building`} aria-required={!campus} allowClear value={buildingID}
                showSearch optionFilterProp="label"
                placeholder={campus ? '搜索教学楼，可留空' : '搜索或选择教学楼'}
                options={buildings.map((item) => ({
                  value: item.building_id,
                  label: campus ? item.building_name : `${item.building_name} · ${item.campus_name}`,
                }))}
                onChange={(value) => {
                  setBuildingID(value)
                  resetResults()
                }} />
            </Form.Item>
            <Form.Item className="date-field" label={dateMode === 'custom' ? '日期' : `日期 ${date}`} required>
              <div className="date-control">
                <Segmented<DateMode> block aria-label="日期"
                  styles={{ label: { paddingInline: 4 } }}
                  options={[...dateModes]} value={dateMode} onChange={changeDateMode} />
                {dateMode === 'custom' && <DatePicker className="full-width" aria-label="自定义日期" aria-required
                  placeholder="请选择日期" format={dateFormat} inputReadOnly showToday={false}
                  value={date ? dayjs(date) : null}
                  defaultPickerValue={dayjs(date || catalog.coverage_start)}
                  minDate={dayjs(catalog.coverage_start)} maxDate={dayjs(catalog.coverage_end)}
                  onChange={(value) => changeDate(value?.format(dateFormat) ?? '')} />}
              </div>
            </Form.Item>
            <Form.Item label="起始大节" htmlFor={`${fieldId}-start-block`}>
              <Select id={`${fieldId}-start-block`} allowClear value={startCode} disabled={blocks.length === 0}
                placeholder="默认第一大节" options={blockOptions}
                onChange={(value) => {
                  setStartCode(value)
                  resetResults()
                }} />
            </Form.Item>
            <Form.Item label="终止大节" htmlFor={`${fieldId}-end-block`}
              validateStatus={reversed ? 'error' : undefined} help={reversed ? '起始大节不能晚于终止大节' : undefined}>
              <Select id={`${fieldId}-end-block`} allowClear value={endCode} disabled={blocks.length === 0}
                aria-invalid={reversed} placeholder="默认最后大节" options={blockOptions}
                onChange={(value) => {
                  setEndCode(value)
                  resetResults()
                }} />
            </Form.Item>
            <div className="query-action">
              <Button className="submit-button" type="primary" htmlType="submit"
                loading={request !== null && rooms.isFetching} disabled={!canQuery}>
                查询空教室
              </Button>
            </div>
          </div>
          {!dateCovered && <div className="form-hint">
            {dateMode === 'custom' ? '请选择覆盖范围内的日期。' : '所选日期不在数据覆盖范围内，可用「自定义」选择日期。'}
          </div>}
          {dateCovered && blocks.length === 0 && <div className="form-hint">当日没有可选大节。</div>}
        </Form>
      </section>
      {request && <section className="panel" aria-labelledby="results-title" aria-live="polite" aria-busy={rooms.isFetching}>
        <div className="results-bar">
          <div className="results-info">
            <div className="results-title-row">
              <Title level={2} id="results-title" className="panel-title">空闲教室</Title>
              {rooms.isSuccess && <span className="count-badge">{rooms.data.total} 间</span>}
            </div>
            {rooms.isSuccess && <Text type="secondary" className="result-context">
              {allBuildings ? campusName : building?.building_name} · {date} · {startBlock?.start_time}–{endBlock?.end_time}
            </Text>}
          </div>
          <Input.Search className="room-keyword" aria-label="按房名筛选" placeholder="按房名筛选" allowClear
            enterButton="搜索" value={keyword}
            onChange={(event) => {
              const value = event.target.value
              setKeyword(value)
              if (value === '' && request.selection.q) applyKeyword('')
            }}
            onSearch={applyKeyword} />
        </div>
        {rooms.isPending && <div className="state-inline" role="status"><Spin size="small" /> <Text>正在查询空闲教室…</Text></div>}
        {rooms.isError && <ErrorNotice error={rooms.error} onRetry={() => void rooms.refetch()} reload={reload} />}
        {rooms.isSuccess && (rooms.data.items.length === 0
          ? <div className="empty-state">这个时段没有空闲教室。</div>
          : allBuildings
            ? <BuildingGroups rooms={rooms.data.items} onSelect={setSelectedRoom}
              paged={rooms.data.total > rooms.data.page_size} />
            : <RoomGrid rooms={rooms.data.items} onSelect={setSelectedRoom} />)}
        {rooms.isSuccess && rooms.data.total > rooms.data.page_size && <div className="pagination-row">
          <Pagination size="small" showLessItems current={rooms.data.page} pageSize={rooms.data.page_size}
            total={rooms.data.total} onChange={changePage} />
        </div>}
      </section>}
      <RoomDayDrawer snapshot={snapshot} date={request?.selection.date ?? ''} room={selectedRoom}
        onClose={() => setSelectedRoom(null)} reload={reload} />
    </div>
  )
}

function BuildingGroups({ rooms, onSelect, paged }: { rooms: Room[]; onSelect: (room: Room) => void; paged: boolean }) {
  const buildings = new Map<string, Room[]>()
  for (const room of rooms) {
    const group = buildings.get(room.building_id)
    if (group) group.push(room)
    else buildings.set(room.building_id, [room])
  }

  return <div className="building-list">
    {Array.from(buildings, ([id, group]) => (
      <section key={id} className="building-group" aria-label={group[0].building_name}>
        <div className="building-heading">
          <h3>{group[0].building_name}</h3>
          <span>{paged ? `本页 ${group.length} 间` : `${group.length} 间`}</span>
        </div>
        <RoomGrid rooms={group} onSelect={onSelect} />
      </section>
    ))}
  </div>
}

function RoomGrid({ rooms, onSelect }: { rooms: Room[]; onSelect: (room: Room) => void }) {
  return <ul className="room-grid">
    {rooms.map((room) => <li key={`${room.building_id}-${room.upstream_room_id}`}>
      <button type="button" className="room-button" aria-label={`查看 ${room.room_name} 全天状态`}
        onClick={() => onSelect(room)}>
        {room.room_name}
      </button>
    </li>)}
  </ul>
}

function RoomDayDrawer({ snapshot, date, room, onClose, reload }: {
  snapshot: string
  date: string
  room: Room | null
  onClose: () => void
  reload: () => void
}) {
  const [expandedCode, setExpandedCode] = useState<string | null>(null)
  const day = useQuery({
    queryKey: ['room-day', snapshot, date, room?.building_id, room?.upstream_room_id],
    enabled: room !== null,
    queryFn: ({ signal }) => readRoomDay({
      snapshot_id: snapshot,
      date,
      building_id: room!.building_id,
      upstream_room_id: room!.upstream_room_id,
    }, signal),
  })
  useEffect(() => {
    setExpandedCode(null)
  }, [snapshot, date, room?.building_id, room?.upstream_room_id])

  return <Drawer open={room !== null} onClose={onClose} title="教室全天状态" size="min(420px, 100vw)"
    styles={{ body: { padding: 16 } }}>
    {room && <div className="drawer-content">
      <div className="drawer-room">
        <div className="drawer-room-name">{room.room_name}</div>
        <div className="drawer-room-meta">{room.building_name} · {room.campus_name}</div>
        <div className="drawer-room-date"><time dateTime={date}>{date}</time></div>
      </div>
      {day.isPending && <div className="state-inline" role="status"><Spin size="small" /> <Text>正在读取全天状态…</Text></div>}
      {day.isError && <ErrorNotice error={day.error} onRetry={() => void day.refetch()} reload={reload} />}
      {day.isSuccess && (day.data.blocks.length === 0
        ? <div className="empty-state">当日没有大节。</div>
        : <ul className="day-blocks">
          {day.data.blocks.map((block) => {
            const state = dayState(block.state)
            const expandable = state.kind === 'occupied'
            const expanded = expandable && expandedCode === block.code
            const row = <>
              <span className="day-block-main">
                <span className="day-block-code">{blockLabel(block.code, block.sections)}</span>
                <span className="day-block-time">{block.start_time}–{block.end_time}</span>
              </span>
              <span className="day-block-end">
                <span className={`state-tag state-tag--${state.kind}`}>{state.label}</span>
                {expandable && <span className="day-block-chevron" aria-hidden="true" />}
              </span>
            </>
            return <li key={block.code} className="day-block-item">
              {expandable
                ? <button type="button" className="day-block day-block--button" aria-expanded={expanded}
                  onClick={() => setExpandedCode(expanded ? null : block.code)}>
                  {row}
                </button>
                : <div className="day-block">{row}</div>}
              {expanded && <BlockDetails snapshot={snapshot} date={date} room={room} blockCode={block.code} reload={reload} />}
            </li>
          })}
        </ul>)}
    </div>}
  </Drawer>
}

function BlockDetails({ snapshot, date, room, blockCode, reload }: {
  snapshot: string
  date: string
  room: Room
  blockCode: string
  reload: () => void
}) {
  const details = useQuery({
    queryKey: ['room-details', snapshot, date, room.building_id, room.upstream_room_id, blockCode],
    queryFn: ({ signal }) => readRoomDetails({
      snapshot_id: snapshot,
      date,
      building_id: room.building_id,
      upstream_room_id: room.upstream_room_id,
      block: blockCode,
    }, signal),
  })

  return <div className="detail-panel" aria-live="polite">
    {details.isPending && <div className="state-inline" role="status"><Spin size="small" /> <Text>正在读取占用详情…</Text></div>}
    {details.isError && <ErrorNotice error={details.error} onRetry={() => void details.refetch()} reload={reload} />}
    {details.isSuccess && <DetailContent details={details.data} />}
  </div>
}

function DetailContent({ details }: { details: RoomDetails }) {
  const records = details.records.filter((record) => record.course || record.raw_weeks || record.time_flag)
  if (details.detail_status === 'unavailable') return <div className="detail-message">详情采集失败</div>
  if (details.detail_status !== 'ready' || records.length === 0) {
    return <div className="detail-message">上游未返回说明</div>
  }
  return <div className="detail-records">
    {records.map((record, index) => <dl key={index} className="detail-record">
      {record.course && <div className="detail-field"><dt>课程</dt><dd>{record.course}</dd></div>}
      {record.raw_weeks && <div className="detail-field"><dt>周次</dt><dd>{record.raw_weeks}</dd></div>}
      {record.time_flag && <div className="detail-field"><dt>时间标志</dt><dd>{record.time_flag}</dd></div>}
    </dl>)}
  </div>
}

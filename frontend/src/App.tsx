import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Alert, Button, Card, Col, DatePicker, Drawer, Empty, Flex, Form, Row, Segmented, Select, Spin, Tag, Typography } from 'antd'
import dayjs from 'dayjs'
import { useId, useState } from 'react'
import { APIError, readCatalog, readContext, readRoomDay, readRooms, type Catalog, type Room, type Selection } from './api'

const { Paragraph, Text, Title } = Typography
const dateFormat = 'YYYY-MM-DD'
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

function blockLabel(code: string, sections: number[]) {
  const first = sections[0]?.toString().padStart(2, '0')
  const last = sections.at(-1)?.toString().padStart(2, '0')
  return first === last ? first ?? code : `${first}-${last}`
}

function dayState(state: string) {
  if (state === 'free') return { label: '空闲', color: 'success' }
  if (state === 'unknown') return { label: '未知', color: 'warning' }
  if (state === 'missing') return { label: '缺观测', color: 'default' }
  return { label: '占用', color: 'error' }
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
        <Text className="university" strong>曲阜师范大学</Text>
        <Title className="page-title">空教室查询</Title>
        <Text type="secondary">查询指定日期和大节范围内持续空闲的教室。</Text>
      </header>
      {context.isPending && <LoadingCard>正在读取数据</LoadingCard>}
      {context.isError && <ErrorNotice error={context.error} onRetry={() => void context.refetch()} reload={reload} />}
      {context.isSuccess && (context.data
        ? <Snapshot key={`${context.data}-${revision}`} id={context.data} reload={reload} />
        : <Card>
          <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="暂无已发布的数据">
            <Button onClick={reload}>刷新数据</Button>
          </Empty>
        </Card>)}
    </main>
  )
}

function LoadingCard({ children }: { children: string }) {
  return <Card><Flex align="center" gap="small" role="status"><Spin size="small" /> <Text>{children}</Text></Flex></Card>
}

function Snapshot({ id, reload }: { id: string; reload: () => void }) {
  const catalog = useQuery({ queryKey: ['catalog', id], queryFn: ({ signal }) => readCatalog(id, signal) })
  if (catalog.isPending) return <LoadingCard>正在读取查询选项</LoadingCard>
  if (catalog.isError) return <ErrorNotice error={catalog.error} onRetry={() => void catalog.refetch()} reload={reload} />
  return <AvailabilityForm snapshot={id} catalog={catalog.data} reload={reload} />
}

function AvailabilityForm({ snapshot, catalog, reload }: { snapshot: string; catalog: Catalog; reload: () => void }) {
  const fieldId = useId()
  const dateHintId = `${fieldId}-date-hint`
  const [dateMode, setDateMode] = useState<DateMode>('today')
  const [date, setDate] = useState(shanghaiToday)
  const [campus, setCampus] = useState('')
  const [buildingID, setBuildingID] = useState<string>()
  const [startCode, setStartCode] = useState<string>()
  const [endCode, setEndCode] = useState<string>()
  const [request, setRequest] = useState<{ selection: Selection; attempt: number } | null>(null)
  const [selectedRoom, setSelectedRoom] = useState<Room | null>(null)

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
  const blockOptions = blocks.map((item) => {
    const sections = blockLabel(item.code, item.sections)
    return { value: item.code, label: `${sections} ${item.start_time}–${item.end_time}` }
  })
  const rooms = useQuery({
    queryKey: ['available-rooms', request],
    enabled: request !== null,
    queryFn: ({ signal }) => readRooms(request!.selection, signal),
    gcTime: 0,
  })

  function changeDate(value: string) {
    setDate(value)
    setStartCode(undefined)
    setEndCode(undefined)
    setRequest(null)
    setSelectedRoom(null)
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
    setRequest((previous) => ({
      selection: { snapshot_id: snapshot, ...location, date, start_block: startCode ?? '', end_block: endCode ?? '' },
      attempt: (previous?.attempt ?? 0) + 1,
    }))
  }

  return (
    <Flex vertical gap="large">
      <section aria-labelledby="filter-title">
        <Card>
          <Flex className="section-heading" align="baseline" justify="space-between" wrap gap="small">
            <Title level={2} id="filter-title">查询条件</Title>
            <Text id={dateHintId} type="secondary">
              数据覆盖 <time>{catalog.coverage_start}</time> 至 <time>{catalog.coverage_end}</time>
            </Text>
          </Flex>
          <Form layout="vertical" onFinish={submit} colon={false}>
            <Row gutter={[16, 0]}>
              <Col xs={24} sm={12} md={8} xl={4}>
                <Form.Item label="校区" htmlFor={`${fieldId}-campus`}>
                  <Select id={`${fieldId}-campus`} value={campus}
                    options={[
                      { value: '', label: '全部校区' },
                      ...campuses.map(([id, name]) => ({ value: id, label: name })),
                    ]}
                    onChange={(value) => {
                      setCampus(value)
                      setBuildingID(undefined)
                      setRequest(null)
                      setSelectedRoom(null)
                    }} />
                </Form.Item>
              </Col>
              <Col xs={24} sm={12} md={8} xl={5}>
                <Form.Item label="教学楼" htmlFor={`${fieldId}-building`} required={!campus}>
                  <Select id={`${fieldId}-building`} aria-required={!campus} allowClear value={buildingID}
                    placeholder={campus ? '留空查询全部教学楼' : '请选择教学楼'}
                    options={buildings.map((item) => ({
                      value: item.building_id,
                      label: campus ? item.building_name : `${item.building_name} · ${item.campus_name}`,
                    }))}
                    onChange={(value) => {
                      setBuildingID(value)
                      setRequest(null)
                      setSelectedRoom(null)
                    }} />
                </Form.Item>
              </Col>
              <Col xs={24} sm={12} md={8} xl={5}>
                <Form.Item label="日期" required>
                  <Flex vertical gap="small">
                    <Segmented<DateMode> block aria-label="日期" aria-describedby={dateHintId}
                      styles={{ label: { paddingInline: 6 } }}
                      options={[...dateModes]} value={dateMode} onChange={changeDateMode} />
                    {dateMode === 'custom'
                      ? <DatePicker className="full-width" aria-label="自定义日期" aria-required aria-describedby={dateHintId}
                        placeholder="请选择日期" format={dateFormat} inputReadOnly showToday={false}
                        value={date ? dayjs(date) : null}
                        defaultPickerValue={dayjs(date || catalog.coverage_start)}
                        minDate={dayjs(catalog.coverage_start)} maxDate={dayjs(catalog.coverage_end)}
                        onChange={(value) => changeDate(value?.format(dateFormat) ?? '')} />
                      : <Text type="secondary"><time dateTime={date}>{date}</time></Text>}
                  </Flex>
                </Form.Item>
              </Col>
              <Col xs={24} sm={12} md={8} xl={5}>
                <Form.Item label="起始大节" htmlFor={`${fieldId}-start-block`}>
                  <Select id={`${fieldId}-start-block`} allowClear value={startCode} disabled={blocks.length === 0}
                    placeholder="留空取当天第一大节" options={blockOptions}
                    onChange={(value) => {
                      setStartCode(value)
                      setRequest(null)
                      setSelectedRoom(null)
                    }} />
                </Form.Item>
              </Col>
              <Col xs={24} sm={12} md={8} xl={5}>
                <Form.Item label="终止大节" htmlFor={`${fieldId}-end-block`}
                  validateStatus={reversed ? 'error' : undefined} help={reversed ? '起始大节不能晚于终止大节' : undefined}>
                  <Select id={`${fieldId}-end-block`} allowClear value={endCode} disabled={blocks.length === 0}
                    aria-invalid={reversed} placeholder="留空取当天最后一大节" options={blockOptions}
                    onChange={(value) => {
                      setEndCode(value)
                      setRequest(null)
                      setSelectedRoom(null)
                    }} />
                </Form.Item>
              </Col>
            </Row>
            {!dateCovered && <Paragraph type="secondary">
              {dateMode === 'custom' ? '请选择覆盖范围内的日期。' : '所选日期不在数据覆盖范围内，可用「自定义」选择日期。'}
            </Paragraph>}
            {dateCovered && blocks.length === 0 && <Paragraph type="secondary">当日没有可选大节。</Paragraph>}
            <Button className="submit-button" type="primary" htmlType="submit" size="large"
              loading={request !== null && rooms.isFetching} disabled={!canQuery}>
              查询空教室
            </Button>
          </Form>
        </Card>
      </section>
      {request && <section aria-labelledby="results-title" aria-live="polite" aria-busy={rooms.isFetching}>
        <Card>
          <Flex className="section-heading" align="baseline" justify="space-between" wrap gap="small">
            <Title level={2} id="results-title">空闲教室</Title>
            {rooms.isSuccess && <Text strong>{rooms.data.length} 间</Text>}
          </Flex>
          {rooms.isPending && <Flex align="center" gap="small" role="status"><Spin size="small" /> <Text>正在查询空闲教室…</Text></Flex>}
          {rooms.isError && <ErrorNotice error={rooms.error} onRetry={() => void rooms.refetch()} reload={reload} />}
          {rooms.isSuccess && <>
            <Paragraph type="secondary">{allBuildings ? campusName : building?.building_name} · {date} · {startBlock?.start_time}–{endBlock?.end_time}</Paragraph>
            {rooms.data.length === 0 ? <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="这个时段没有空闲教室。" />
              : allBuildings ? <BuildingGroups rooms={rooms.data} onSelect={setSelectedRoom} />
                : <RoomGrid rooms={rooms.data} onSelect={setSelectedRoom} />}
          </>}
        </Card>
      </section>}
      <RoomDayDrawer snapshot={snapshot} date={request?.selection.date ?? ''} room={selectedRoom}
        onClose={() => setSelectedRoom(null)} reload={reload} />
    </Flex>
  )
}

function BuildingGroups({ rooms, onSelect }: { rooms: Room[]; onSelect: (room: Room) => void }) {
  const buildings = new Map<string, Room[]>()
  for (const room of rooms) {
    const group = buildings.get(room.building_id)
    if (group) group.push(room)
    else buildings.set(room.building_id, [room])
  }

  return <Flex vertical gap="large">
    {Array.from(buildings, ([id, group]) => (
      <Card key={id} size="small" title={group[0].building_name} extra={<Text type="secondary">{group.length} 间</Text>}>
        <RoomGrid rooms={group} onSelect={onSelect} />
      </Card>
    ))}
  </Flex>
}

function RoomGrid({ rooms, onSelect }: { rooms: Room[]; onSelect: (room: Room) => void }) {
  return <Row gutter={[12, 12]} role="list">
    {rooms.map((room) => <Col key={`${room.building_id}-${room.upstream_room_id}`} xs={12} md={8} lg={6} role="listitem">
      <button type="button" className="room-button" aria-label={`查看 ${room.room_name} 全天状态`}
        onClick={() => onSelect(room)}>
        <Card size="small" hoverable className="room-card"><Text strong>{room.room_name}</Text></Card>
      </button>
    </Col>)}
  </Row>
}

function RoomDayDrawer({ snapshot, date, room, onClose, reload }: {
  snapshot: string
  date: string
  room: Room | null
  onClose: () => void
  reload: () => void
}) {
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

  return <Drawer open={room !== null} onClose={onClose} title="教室全天状态" size="min(420px, 100vw)">
    {room && <Flex vertical gap="middle">
      <Flex vertical gap={4}>
        <Text strong className="drawer-room-name">{room.room_name}</Text>
        <Text>{room.building_name} · {room.campus_name}</Text>
        <Text type="secondary"><time dateTime={date}>{date}</time></Text>
      </Flex>
      {day.isPending && <Flex align="center" gap="small" role="status"><Spin size="small" /> <Text>正在读取全天状态…</Text></Flex>}
      {day.isError && <ErrorNotice error={day.error} onRetry={() => void day.refetch()} reload={reload} />}
      {day.isSuccess && (day.data.blocks.length === 0
        ? <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="当日没有大节。" />
        : <ul className="day-blocks">
          {day.data.blocks.map((block) => {
            const state = dayState(block.state)
            return <li key={block.code} className="day-block">
              <Flex justify="space-between" align="center" gap="small" wrap>
                <Flex align="baseline" gap="small" wrap>
                  <Text strong>{blockLabel(block.code, block.sections)}</Text>
                  <Text type="secondary">{block.start_time}–{block.end_time}</Text>
                </Flex>
                <Tag color={state.color}>{state.label}</Tag>
              </Flex>
            </li>
          })}
        </ul>)}
    </Flex>}
  </Drawer>
}

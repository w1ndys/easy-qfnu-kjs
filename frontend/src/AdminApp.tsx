import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Alert, Button, Card, Col, Descriptions, Empty, Flex, Form, Input, Layout, Progress, Row, Space, Spin, Statistic, Tag, Typography } from 'antd'
import { useEffect, useState } from 'react'
import { APIError, adminLogin, adminLogout, adminOverview, adminSession, type AdminOverview, type AdminRun, type AdminSession } from './api'
import './admin.css'

const { Content, Header } = Layout
const { Text, Title } = Typography
const loginPath = '/admin/login'

function formatShanghai(value: string) {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return ''
  const parts = new Intl.DateTimeFormat('en', {
    timeZone: 'Asia/Shanghai', year: 'numeric', month: '2-digit', day: '2-digit',
    hour: '2-digit', minute: '2-digit', hourCycle: 'h23',
  }).formatToParts(date)
  const part = (type: string) => parts.find((item) => item.type === type)?.value
  return `${part('year')}-${part('month')}-${part('day')} ${part('hour')}:${part('minute')}`
}

function runStateLabel(state: string) {
  const labels: Record<string, string> = {
    running: '运行中', succeeded: '成功', partial: '部分完成',
    failed: '失败', cancelled: '已取消', interrupted: '已中断',
  }
  return labels[state] ?? state
}

function runStateColor(state: string) {
  const colors: Record<string, string> = {
    running: 'processing', succeeded: 'success', partial: 'warning', failed: 'error',
    cancelled: 'default', interrupted: 'default',
  }
  return colors[state] ?? 'default'
}

function percent(done: number, total: number) {
  if (total <= 0) return 0
  return Math.min(100, Math.round((done / total) * 100))
}

export default function AdminApp() {
  const path = window.location.pathname
  const session = useQuery({
    queryKey: ['admin-session'],
    queryFn: ({ signal }) => adminSession(signal),
  })

  useEffect(() => {
    if (path === loginPath && session.isSuccess) window.location.replace('/admin')
    if (path !== loginPath && session.isError) window.location.replace(loginPath)
  }, [path, session.isSuccess, session.isError])

  if (session.isPending) return <AdminLoading>正在检查登录状态…</AdminLoading>
  if (path === loginPath) {
    if (session.isSuccess) return <AdminLoading>正在进入管理端…</AdminLoading>
    return <AdminLogin />
  }
  if (session.isError || path !== '/admin') return <AdminLoading>正在前往登录页…</AdminLoading>
  return <AdminOverviewPage session={session.data} />
}

function AdminLoading({ children }: { children: string }) {
  return <Layout className="admin-layout">
    <Content className="admin-center">
      <Card className="admin-loading-card">
        <Flex align="center" gap="small" role="status"><Spin size="small" /> <Text>{children}</Text></Flex>
      </Card>
    </Content>
  </Layout>
}

function AdminLogin() {
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')
  async function submit(values: { username: string; password: string }) {
    setPending(true)
    setError('')
    try {
      await adminLogin(values.username, values.password)
      window.location.replace('/admin')
    } catch (caught) {
      setError(caught instanceof APIError ? caught.message : '登录失败，请稍后重试。')
    } finally {
      setPending(false)
    }
  }
  return <Layout className="admin-layout">
    <Content className="admin-center">
      <Card className="admin-login-card">
        <Flex vertical align="center" className="admin-login-brand">
          <Title level={3} className="admin-brand-title">曲奇查空教室助手</Title>
          <Text type="secondary">管理端登录</Text>
        </Flex>
        <Form layout="vertical" size="large" requiredMark={false} onFinish={(values) => void submit(values)}>
          <Form.Item label="管理员账号" name="username" rules={[{ required: true, message: '请输入账号' }]}>
            <Input autoComplete="username" placeholder="请输入管理员账号" />
          </Form.Item>
          <Form.Item label="密码" name="password" rules={[{ required: true, message: '请输入密码' }]}>
            <Input.Password autoComplete="current-password" placeholder="请输入密码" />
          </Form.Item>
          {error && <Alert className="admin-login-error" showIcon type="error" title="登录失败" description={error} />}
          <Button type="primary" htmlType="submit" block loading={pending}>登录</Button>
        </Form>
      </Card>
    </Content>
  </Layout>
}

function AdminOverviewPage({ session }: { session: AdminSession }) {
  const client = useQueryClient()
  const [loggingOut, setLoggingOut] = useState(false)
  const overview = useQuery({
    queryKey: ['admin-overview'],
    queryFn: ({ signal }) => adminOverview(signal),
  })
  useEffect(() => {
    if (overview.error instanceof APIError && overview.error.status === 401) {
      client.removeQueries({ queryKey: ['admin-overview'] })
      window.location.replace(loginPath)
    }
  }, [overview.error, client])
  async function logout() {
    setLoggingOut(true)
    try {
      await adminLogout(session.csrf_token)
    } catch {
      // An expired session still leaves the admin view.
    }
    client.removeQueries({ queryKey: ['admin-overview'] })
    client.removeQueries({ queryKey: ['admin-session'] })
    window.location.replace(loginPath)
  }
  return <Layout className="admin-layout">
    <Header className="admin-header">
      <div className="admin-header-inner">
        <Title level={4} className="admin-header-title">曲奇查空教室助手 · 管理端</Title>
        <Space wrap>
          <Text type="secondary" className="admin-session-time">登录有效至 {formatShanghai(session.expires_at)}（北京时间）</Text>
          <Button onClick={() => void overview.refetch()} loading={overview.isFetching}>刷新</Button>
          <Button onClick={() => void logout()} loading={loggingOut}>退出登录</Button>
        </Space>
      </div>
    </Header>
    <Content className="admin-content">
      <Flex align="baseline" justify="space-between" wrap gap="small" className="admin-page-heading">
        <Title level={2} className="admin-page-title">运行总览</Title>
        <Text type="secondary">只读查看当前快照与最近同步状态</Text>
      </Flex>
      {overview.isPending && <Card><Flex align="center" gap="small" role="status"><Spin size="small" /> <Text>正在读取总览…</Text></Flex></Card>}
      {overview.isError && !(overview.error instanceof APIError && overview.error.status === 401) && <Card>
        <Alert showIcon type="error" title="读取总览失败"
          description={overview.error instanceof APIError ? overview.error.message : '请检查服务连接后重试。'}
          action={<Button onClick={() => void overview.refetch()}>重试</Button>} />
      </Card>}
      {overview.isSuccess && <OverviewData overview={overview.data} />}
    </Content>
  </Layout>
}

function OverviewData({ overview }: { overview: AdminOverview }) {
  const snapshot = overview.snapshot
  const run = overview.latest_run
  return <Row gutter={[16, 16]}>
    <Col xs={24} xl={11}>
      <Card className="admin-card" title="当前快照"
        extra={snapshot && <Tag color={snapshot.details_complete ? 'success' : 'warning'}>{snapshot.details_complete ? '详情完整' : '详情不完整'}</Tag>}>
        {snapshot ? <Descriptions bordered size="small" column={1} items={[
          { key: 'id', label: '快照编号', children: <Text code copyable>{snapshot.id}</Text> },
          { key: 'term', label: '学期', children: snapshot.term },
          { key: 'coverage', label: '覆盖日期', children: `${snapshot.coverage_start} 至 ${snapshot.coverage_end}` },
          { key: 'published', label: '发布时间', children: `${formatShanghai(snapshot.published_at)}（北京时间）` },
          { key: 'details', label: '详情状态', children: snapshot.details_complete ? '完整' : '不完整' },
        ]} /> : <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="暂无已发布快照" />}
      </Card>
    </Col>
    <Col xs={24} xl={13}>
      <Card className="admin-card" title="最近同步"
        extra={run && <Tag color={runStateColor(run.state)}>{runStateLabel(run.state)}</Tag>}>
        {run ? <AdminRunFacts run={run} /> : <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="暂无同步记录" />}
      </Card>
    </Col>
    <Col xs={24}>
      <Card className="admin-card" title="定时同步">
        <Descriptions size="small" column={{ xs: 1, sm: 2 }} items={[
          {
            key: 'state', label: '计划状态',
            children: <Tag color={overview.sync_enabled ? 'success' : 'default'}>{overview.sync_enabled ? '已开启' : '未开启'}</Tag>,
          },
          ...(overview.sync_enabled && overview.next_sync_at
            ? [{ key: 'next', label: '下次计划', children: `${formatShanghai(overview.next_sync_at)}（北京时间）` }]
            : []),
        ]} />
      </Card>
    </Col>
  </Row>
}

function AdminRunFacts({ run }: { run: AdminRun }) {
  const runDetails = [
    { key: 'id', label: '运行编号', children: <Text code copyable>{run.id}</Text> },
    { key: 'trigger', label: '触发方式', children: run.trigger },
    { key: 'phase', label: '当前阶段', children: run.phase },
    { key: 'started', label: '开始时间', children: `${formatShanghai(run.started_at)}（北京时间）` },
    ...(run.finished_at ? [{ key: 'finished', label: '结束时间', children: `${formatShanghai(run.finished_at)}（北京时间）` }] : []),
    ...(run.error_code ? [{ key: 'error', label: '错误码', children: run.error_code }] : []),
  ]
  return <>
    <Descriptions bordered size="small" column={{ xs: 1, sm: 2 }} items={runDetails} />
    <Row gutter={[12, 12]} className="admin-run-stats">
      <Col xs={8}>
        <Statistic title="矩阵进度" value={run.matrices_done} suffix={`/ ${run.matrices_total}`} />
      </Col>
      <Col xs={8}>
        <Statistic title="详情完成" value={run.details_done} suffix={`/ ${run.details_total}`} />
      </Col>
      <Col xs={8}>
        <Statistic title="详情失败" value={run.details_failed} />
      </Col>
    </Row>
    <div className="admin-progress-row">
      <Text type="secondary">矩阵</Text>
      <Progress percent={percent(run.matrices_done, run.matrices_total)} size="small" showInfo={false} />
    </div>
    <div className="admin-progress-row">
      <Text type="secondary">详情</Text>
      <Progress percent={percent(run.details_done, run.details_total)} size="small" showInfo={false} />
    </div>
  </>
}

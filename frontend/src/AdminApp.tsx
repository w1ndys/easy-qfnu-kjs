import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Alert, Button, Card, Col, Descriptions, Empty, Flex, Form, Input, Layout, Menu, Popconfirm, Progress, Row, Select, Space, Spin, Statistic, Switch, Table, Tag, Typography } from 'antd'
import type { ColumnsType } from 'antd/es/table'
import { useEffect, useState } from 'react'
import { APIError, adminCancelRun, adminConfig, adminLogin, adminLogout, adminOverview, adminRun, adminRunErrors, adminRuns, adminSession, adminStartRun, adminUpdateConfig, type AdminOverview, type AdminRun, type AdminRunDetail, type AdminRunError, type AdminSession, type ConfigIssue, type ConfigSource, type RuntimeConfigSettings, type RuntimeConfigView } from './api'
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

function isAdminRoute(path: string) {
  return path === '/admin' || path === '/admin/config' || path === '/admin/runs' || path.startsWith('/admin/runs/')
}

function useUnauthorizedRedirect(error: unknown) {
  const client = useQueryClient()
  useEffect(() => {
    if (error instanceof APIError && error.status === 401) {
      client.clear()
      window.location.replace(loginPath)
    }
  }, [error, client])
}

function errorDescription(error: Error) {
  return error instanceof APIError ? error.message : '请检查服务连接后重试。'
}

function caughtDescription(error: unknown) {
  return error instanceof Error ? errorDescription(error) : '操作失败，请稍后重试。'
}

const configFieldNames: (keyof RuntimeConfigSettings)[] = [
  'ocr_base_url', 'sync_buildings', 'sync_enabled', 'sync_cron', 'upstream_interval',
]

function configSourceLabel(source: ConfigSource | undefined) {
  if (source === 'webui') return 'WebUI 已保存'
  if (source === 'env') return '环境变量'
  return '默认值'
}

function configSourceColor(source: ConfigSource | undefined) {
  if (source === 'webui') return 'gold'
  if (source === 'env') return 'blue'
  return 'default'
}

function ConfigFieldLabel({ label, source }: { label: string; source: ConfigSource | undefined }) {
  return <Space size={6}>
    <span>{label}</span>
    <Tag color={configSourceColor(source)}>{configSourceLabel(source)}</Tag>
  </Space>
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
    if (path !== loginPath && session.isSuccess && !isAdminRoute(path)) window.location.replace('/admin')
  }, [path, session.isSuccess, session.isError])

  if (session.isPending) return <AdminLoading>正在检查登录状态…</AdminLoading>
  if (path === loginPath) {
    if (session.isSuccess) return <AdminLoading>正在进入管理端…</AdminLoading>
    return <AdminLogin />
  }
  if (session.isError || !isAdminRoute(path)) return <AdminLoading>正在前往登录页…</AdminLoading>
  return <AdminConsole session={session.data} path={path} />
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

function AdminConsole({ session, path }: { session: AdminSession; path: string }) {
  const client = useQueryClient()
  const [loggingOut, setLoggingOut] = useState(false)
  async function logout() {
    setLoggingOut(true)
    try {
      await adminLogout(session.csrf_token)
    } catch {
      // An expired session still leaves the admin view.
    }
    client.clear()
    window.location.replace(loginPath)
  }
  const selected = path === '/admin' ? 'overview' : path === '/admin/config' ? 'config' : 'runs'
  const runID = path.startsWith('/admin/runs/') ? decodeURIComponent(path.slice('/admin/runs/'.length)) : ''
  return <Layout className="admin-layout">
    <Header className="admin-header">
      <div className="admin-header-inner">
        <Flex align="center" wrap gap="middle" className="admin-header-left">
          <Title level={4} className="admin-header-title">曲奇查空教室助手 · 管理端</Title>
          <Menu mode="horizontal" selectedKeys={[selected]} className="admin-nav" items={[
            { key: 'overview', label: '总览' },
            { key: 'runs', label: '运行记录' },
            { key: 'config', label: '运营配置' },
          ]} onClick={({ key }) => window.location.assign(key === 'overview' ? '/admin' : key === 'config' ? '/admin/config' : '/admin/runs')} />
        </Flex>
        <Space wrap>
          <Text type="secondary" className="admin-session-time">登录有效至 {formatShanghai(session.expires_at)}（北京时间）</Text>
          <Button onClick={() => void logout()} loading={loggingOut}>退出登录</Button>
        </Space>
      </div>
    </Header>
    <Content className="admin-content">
      {path === '/admin' && <AdminOverviewPage session={session} />}
      {path === '/admin/runs' && <AdminRunsPage />}
      {runID && <AdminRunDetailPage runID={runID} session={session} />}
      {path === '/admin/config' && <AdminConfigPage session={session} />}
    </Content>
  </Layout>
}

function AdminOverviewPage({ session }: { session: AdminSession }) {
  const [starting, setStarting] = useState(false)
  const [cancelling, setCancelling] = useState(false)
  const [cancelRequestedID, setCancelRequestedID] = useState<string | null>(null)
  const [feedback, setFeedback] = useState<{ type: 'success' | 'error'; text: string } | null>(null)
  const overview = useQuery({
    queryKey: ['admin-overview'],
    queryFn: ({ signal }) => adminOverview(signal),
    refetchInterval: (query) => query.state.data?.latest_run?.state === 'running' ? 3000 : false,
  })
  useUnauthorizedRedirect(overview.error)
  async function startRun() {
    setStarting(true)
    setFeedback(null)
    try {
      const result = await adminStartRun(session.csrf_token)
      setCancelRequestedID(null)
      setFeedback({ type: 'success', text: `已开始同步，运行编号 ${result.run_id}` })
      await overview.refetch()
    } catch (error) {
      if (error instanceof APIError && error.status === 401) {
        window.location.replace(loginPath)
        return
      }
      setFeedback({ type: 'error', text: caughtDescription(error) })
    } finally {
      setStarting(false)
    }
  }
  async function cancelRun(id: string) {
    setCancelling(true)
    setFeedback(null)
    try {
      await adminCancelRun(id, session.csrf_token)
      setCancelRequestedID(id)
      setFeedback({ type: 'success', text: '已请求取消同步。' })
      await overview.refetch()
    } catch (error) {
      if (error instanceof APIError && error.status === 401) {
        window.location.replace(loginPath)
        return
      }
      setFeedback({ type: 'error', text: caughtDescription(error) })
    } finally {
      setCancelling(false)
    }
  }
  return <>
    <Flex align="baseline" justify="space-between" wrap gap="small" className="admin-page-heading">
      <Title level={2} className="admin-page-title">运行总览</Title>
      <Space>
        <Popconfirm title="立即执行一次同步？" description="同步期间其他手动或定时任务会跳过。"
          onConfirm={() => void startRun()} okText="开始同步" cancelText="取消">
          <Button type="primary" loading={starting}>立即同步</Button>
        </Popconfirm>
        <Button onClick={() => void overview.refetch()} loading={overview.isFetching}>刷新</Button>
      </Space>
    </Flex>
    {feedback && <Alert className="admin-feedback" closable showIcon type={feedback.type} title={feedback.text}
      onClose={() => setFeedback(null)} />}
    {overview.isPending && <Card><Flex align="center" gap="small" role="status"><Spin size="small" /> <Text>正在读取总览…</Text></Flex></Card>}
    {overview.isError && !(overview.error instanceof APIError && overview.error.status === 401) && <Card>
      <Alert showIcon type="error" title="读取总览失败" description={errorDescription(overview.error)}
        action={<Button onClick={() => void overview.refetch()}>重试</Button>} />
    </Card>}
    {overview.isSuccess && <OverviewData overview={overview.data} cancelling={cancelling} cancelRequestedID={cancelRequestedID} onCancel={cancelRun} />}
  </>
}

function OverviewData({ overview, cancelling, cancelRequestedID, onCancel }: {
  overview: AdminOverview
  cancelling: boolean
  cancelRequestedID: string | null
  onCancel: (id: string) => Promise<void>
}) {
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
        extra={run && <Space>
          {run.state === 'running' && (cancelRequestedID === run.id
            ? <Button danger size="small" disabled>已请求取消</Button>
            : <Popconfirm title="取消当前同步？" description="已写入的数据保留为候选，不切换已发布快照。"
              onConfirm={() => void onCancel(run.id)} okText="确认取消" cancelText="返回" okButtonProps={{ danger: true }}>
              <Button danger size="small" loading={cancelling}>取消同步</Button>
            </Popconfirm>)}
          <Tag color={runStateColor(run.state)}>{runStateLabel(run.state)}</Tag>
          <Button type="link" size="small" onClick={() => window.location.assign(`/admin/runs/${run.id}`)}>查看详情</Button>
        </Space>}>
        {run ? <AdminRunFacts run={run} /> : <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="暂无同步记录" />}
      </Card>
    </Col>
    <Col xs={24}>
      <Card className="admin-card" title="定时同步">
        <Descriptions size="small" column={{ xs: 1, sm: 2 }} items={[
          { key: 'state', label: '计划状态', children: <Tag color={overview.sync_enabled ? 'success' : 'default'}>{overview.sync_enabled ? '已开启' : '未开启'}</Tag> },
          ...(overview.sync_enabled && overview.next_sync_at
            ? [{ key: 'next', label: '下次计划', children: `${formatShanghai(overview.next_sync_at)}（北京时间）` }]
            : []),
        ]} />
      </Card>
    </Col>
  </Row>
}

function AdminConfigPage({ session }: { session: AdminSession }) {
  const client = useQueryClient()
  const [form] = Form.useForm<RuntimeConfigSettings>()
  const [saving, setSaving] = useState(false)
  const [feedback, setFeedback] = useState<{ type: 'success' | 'error'; text: string } | null>(null)
  const [issues, setIssues] = useState<ConfigIssue[]>([])
  const [saveRejected, setSaveRejected] = useState(false)
  const config = useQuery({
    queryKey: ['admin-config'],
    queryFn: ({ signal }) => adminConfig(signal),
  })
  useUnauthorizedRedirect(config.error)

  useEffect(() => {
    if (!config.data) return
    form.setFieldsValue(config.data.settings)
    setIssues(config.data.issues)
    form.setFields(configFieldNames.map((name) => ({
      name,
      errors: config.data.issues.filter((issue) => issue.field === name).map((issue) => issue.message),
    })))
  }, [config.data, form])

  function showIssues(nextIssues: ConfigIssue[], rejected: boolean) {
    setIssues(nextIssues)
    setSaveRejected(rejected)
    form.setFields(configFieldNames.map((name) => ({
      name,
      errors: nextIssues.filter((issue) => issue.field === name).map((issue) => issue.message),
    })))
  }

  function restoreSaved() {
    if (!config.data) return
    form.setFieldsValue(config.data.settings)
    showIssues(config.data.issues, false)
    setFeedback(null)
  }

  async function save(values: RuntimeConfigSettings) {
    setSaving(true)
    setFeedback(null)
    try {
      const updated = await adminUpdateConfig({
        ocr_base_url: values.ocr_base_url ?? '',
        sync_buildings: values.sync_buildings ?? [],
        sync_enabled: values.sync_enabled ?? false,
        sync_cron: values.sync_cron ?? '',
        upstream_interval: values.upstream_interval ?? '',
      }, session.csrf_token)
      client.setQueryData(['admin-config'], updated)
      form.setFieldsValue(updated.settings)
      showIssues(updated.issues, false)
      setFeedback({
        type: 'success',
        text: '配置已保存。新的同步任务将使用这些设置，运行中的任务不受影响。',
      })
      void client.invalidateQueries({ queryKey: ['admin-overview'] })
    } catch (error) {
      if (error instanceof APIError && error.status === 401) {
        window.location.replace(loginPath)
        return
      }
      if (error instanceof APIError && error.issues.length > 0) {
        showIssues(error.issues, true)
        setFeedback(null)
      } else {
        setFeedback({ type: 'error', text: caughtDescription(error) })
      }
    } finally {
      setSaving(false)
    }
  }

  return <>
    <Flex align="baseline" justify="space-between" wrap gap="small" className="admin-page-heading">
      <Title level={2} className="admin-page-title">运营配置</Title>
    </Flex>
    {feedback && <Alert className="admin-feedback" closable showIcon type={feedback.type} title={feedback.text}
      onClose={() => setFeedback(null)} />}
    {config.isPending && <Card><Flex align="center" gap="small" role="status"><Spin size="small" /> <Text>正在读取运营配置…</Text></Flex></Card>}
    {config.isError && !(config.error instanceof APIError && config.error.status === 401) && <Card>
      <Alert showIcon type="error" title="读取运营配置失败" description={errorDescription(config.error)}
        action={<Button onClick={() => void config.refetch()}>重试</Button>} />
    </Card>}
    {config.isSuccess && <>
      {issues.length > 0 && <Alert className="admin-feedback" showIcon type={saveRejected ? 'error' : 'warning'}
        title={saveRejected ? '配置校验失败，修改未保存' : '当前生效配置存在需要处理的问题'}
        description={<ul className="admin-config-issues">
          {issues.map((issue, index) => <li key={`${issue.field}-${index}`}>{issue.message}</li>)}
        </ul>} />}
      {!config.data.credentials_configured && <Alert className="admin-feedback" showIcon type="warning"
        title="教务凭据尚未配置"
        description="其他设置可以保存，但开启定时同步或开始手动同步前，需要由部署环境配置教务账号和密码。" />}
      <Row gutter={[16, 16]} align="top">
        <Col xs={24} xl={16}>
          <Card className="admin-card" title="同步配置">
            <Form<RuntimeConfigSettings> form={form} layout="vertical" requiredMark={false}
              className="admin-config-form" disabled={saving}
              onFinish={(values) => void save(values)}
              onValuesChange={(changed: Partial<RuntimeConfigSettings>) => {
                const names = Object.keys(changed) as (keyof RuntimeConfigSettings)[]
                form.setFields(names.map((name) => ({ name, errors: [] })))
                setIssues((current) => current.filter((issue) => !names.includes(issue.field as keyof RuntimeConfigSettings)))
                setSaveRejected(false)
                setFeedback(null)
              }}>
              <Row gutter={[20, 0]}>
                <Col xs={24} md={14}>
                  <Form.Item name="ocr_base_url"
                    label={<ConfigFieldLabel label="OCR Base URL" source={config.data.sources.ocr_base_url} />}
                    extra="同步时用于识别验证码，例如 http://127.0.0.1:8000。">
                    <Input placeholder="http://127.0.0.1:8000" />
                  </Form.Item>
                </Col>
                <Col xs={24} md={10}>
                  <Form.Item name="upstream_interval"
                    label={<ConfigFieldLabel label="上游请求间隔" source={config.data.sources.upstream_interval} />}
                    extra="必须大于 0，例如 1s 或 1500ms。">
                    <Input placeholder="1s" />
                  </Form.Item>
                </Col>
                <Col xs={24}>
                  <Form.Item name="sync_buildings"
                    label={<ConfigFieldLabel label="同步楼栋" source={config.data.sources.sync_buildings} />}
                    extra="输入楼名后按回车或逗号添加；留空表示同步全部已配置楼栋。">
                    <Select mode="tags" open={false} tokenSeparators={[',', '，']}
                      placeholder="留空同步全部楼栋" />
                  </Form.Item>
                </Col>
                <Col xs={24} md={7}>
                  <Form.Item name="sync_enabled" valuePropName="checked"
                    label={<ConfigFieldLabel label="定时同步" source={config.data.sources.sync_enabled} />}>
                    <Switch checkedChildren="开启" unCheckedChildren="关闭" />
                  </Form.Item>
                </Col>
                <Col xs={24} md={17}>
                  <Form.Item name="sync_cron"
                    label={<ConfigFieldLabel label="定时表达式" source={config.data.sources.sync_cron} />}
                    extra="使用 Asia/Shanghai 时区，例如每天 03:00 为 0 3 * * *。">
                    <Input placeholder="0 3 * * *" />
                  </Form.Item>
                </Col>
              </Row>
              <Space wrap>
                <Button type="primary" htmlType="submit" loading={saving}>保存配置</Button>
                <Button onClick={restoreSaved} disabled={saving}>恢复已保存值</Button>
              </Space>
            </Form>
          </Card>
        </Col>
        <Col xs={24} xl={8}>
          <Flex vertical gap="middle">
            <Card size="small" title="生效方式">
              <Flex vertical gap="small">
                <Text>保存值优先于环境变量和代码默认值。</Text>
                <Text type="secondary">保存后，新任务使用新配置，运行中的任务继续使用启动时配置；定时计划会立即重载。</Text>
              </Flex>
            </Card>
            <Card size="small" title="部署凭据"
              extra={<Tag color={config.data.credentials_configured ? 'success' : 'warning'}>
                {config.data.credentials_configured ? '已配置' : '未配置'}
              </Tag>}>
              <Text type="secondary">教务账号和密码由部署环境提供，页面只显示配置状态，不能编辑或查看。</Text>
            </Card>
          </Flex>
        </Col>
      </Row>
    </>}
  </>
}

function RunStats({ run }: { run: AdminRun }) {
  return <>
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
    <RunStats run={run} />
  </>
}

function AdminRunsPage() {
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(20)
  const runs = useQuery({
    queryKey: ['admin-runs', page, pageSize],
    queryFn: ({ signal }) => adminRuns(page, pageSize, signal),
    refetchInterval: (query) => query.state.data?.items.some((run) => run.state === 'running') ? 3000 : false,
  })
  useUnauthorizedRedirect(runs.error)
  const columns: ColumnsType<AdminRun> = [
    { title: '状态', dataIndex: 'state', width: 100, render: (state: string) => <Tag color={runStateColor(state)}>{runStateLabel(state)}</Tag> },
    { title: '阶段', dataIndex: 'phase', width: 110 },
    { title: '触发', dataIndex: 'trigger', width: 80 },
    { title: '运行编号', dataIndex: 'id', width: 170, render: (id: string) => <a href={`/admin/runs/${id}`}>{id.slice(0, 8)}…{id.slice(-4)}</a> },
    { title: '开始时间', dataIndex: 'started_at', width: 160, render: (value: string) => formatShanghai(value) },
    { title: '结束时间', dataIndex: 'finished_at', width: 160, render: (value: string | null) => value ? formatShanghai(value) : '—' },
    { title: '矩阵进度', width: 110, render: (_: unknown, run: AdminRun) => `${run.matrices_done} / ${run.matrices_total}` },
    { title: '详情进度', width: 170, render: (_: unknown, run: AdminRun) => `${run.details_done} / ${run.details_total}（失败 ${run.details_failed}）` },
    { title: '错误码', dataIndex: 'error_code', width: 180, render: (value: string | null) => value ?? '—' },
  ]
  return <>
    <Flex align="baseline" justify="space-between" wrap gap="small" className="admin-page-heading">
      <Title level={2} className="admin-page-title">运行记录</Title>
      <Button onClick={() => void runs.refetch()} loading={runs.isFetching}>刷新</Button>
    </Flex>
    {runs.isError && !(runs.error instanceof APIError && runs.error.status === 401) && <Card><Alert showIcon type="error" title="读取运行记录失败"
      description={errorDescription(runs.error)} action={<Button onClick={() => void runs.refetch()}>重试</Button>} /></Card>}
    <Card className="admin-card admin-table-card">
      <Table<AdminRun> rowKey="id" columns={columns} dataSource={runs.data?.items ?? []} loading={runs.isFetching}
        scroll={{ x: 1080 }}
        locale={{ emptyText: <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="暂无运行记录" /> }}
        pagination={{
          current: page, pageSize, total: runs.data?.total ?? 0, showSizeChanger: true,
          pageSizeOptions: [10, 20, 50, 100], showTotal: (total) => `共 ${total} 条`,
          onChange: (nextPage, nextSize) => {
            if (nextSize !== pageSize) {
              setPageSize(nextSize)
              setPage(1)
            } else {
              setPage(nextPage)
            }
          },
        }} />
    </Card>
  </>
}

function AdminRunDetailPage({ runID, session }: { runID: string; session: AdminSession }) {
  const [cancelling, setCancelling] = useState(false)
  const [feedback, setFeedback] = useState<{ type: 'success' | 'error'; text: string } | null>(null)
  const run = useQuery({
    queryKey: ['admin-run', runID],
    queryFn: ({ signal }) => adminRun(runID, signal),
    refetchInterval: (query) => query.state.data?.state === 'running' ? 3000 : false,
  })
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(20)
  const errors = useQuery({
    queryKey: ['admin-run-errors', runID, page, pageSize],
    queryFn: ({ signal }) => adminRunErrors(runID, page, pageSize, signal),
    enabled: run.isSuccess,
  })
  useUnauthorizedRedirect(run.error)
  useUnauthorizedRedirect(errors.error)
  const missing = run.error instanceof APIError && run.error.status === 404
  async function cancelRun() {
    setCancelling(true)
    setFeedback(null)
    try {
      await adminCancelRun(runID, session.csrf_token)
      setFeedback({ type: 'success', text: '已请求取消同步。' })
      await run.refetch()
      if (run.isSuccess) await errors.refetch()
    } catch (error) {
      if (error instanceof APIError && error.status === 401) {
        window.location.replace(loginPath)
        return
      }
      setFeedback({ type: 'error', text: caughtDescription(error) })
    } finally {
      setCancelling(false)
    }
  }
  const errorColumns: ColumnsType<AdminRunError> = [
    { title: '阶段', dataIndex: 'phase', width: 100 },
    { title: '校区', dataIndex: 'campus_id', width: 90, render: (value: string | null) => value ?? '—' },
    { title: '教学楼', dataIndex: 'building_id', width: 100, render: (value: string | null) => value ?? '—' },
    { title: '周次', dataIndex: 'week', width: 70, render: (value: number | null) => value ?? '—' },
    { title: '观测 ID', dataIndex: 'observation_id', width: 110, render: (value: number | null) => value ?? '—' },
    { title: '错误码', dataIndex: 'code', width: 200, render: (value: string) => <Text code>{value}</Text> },
    { title: '时间', dataIndex: 'created_at', width: 160, render: (value: string) => formatShanghai(value) },
  ]
  return <>
    <Button type="link" className="admin-back" onClick={() => window.location.assign('/admin/runs')}>← 返回运行记录</Button>
    <Flex align="baseline" justify="space-between" wrap gap="small" className="admin-page-heading">
      <Title level={2} className="admin-page-title">运行详情</Title>
      <Space>
        {run.isSuccess && run.data.state === 'running' && (run.data.cancel_requested
          ? <Button danger disabled>已请求取消</Button>
          : <Popconfirm title="取消当前同步？" description="已写入的数据保留为候选，不切换已发布快照。"
            onConfirm={() => void cancelRun()} okText="确认取消" cancelText="返回" okButtonProps={{ danger: true }}>
            <Button danger loading={cancelling}>取消同步</Button>
          </Popconfirm>)}
        <Button onClick={() => { void run.refetch(); if (run.isSuccess) void errors.refetch() }} loading={run.isFetching || errors.isFetching}>刷新</Button>
      </Space>
    </Flex>
    {feedback && <Alert className="admin-feedback" closable showIcon type={feedback.type} title={feedback.text}
      onClose={() => setFeedback(null)} />}
    {run.isPending && <Card><Flex align="center" gap="small" role="status"><Spin size="small" /> <Text>正在读取运行详情…</Text></Flex></Card>}
    {run.isError && (missing
      ? <Card><Alert showIcon type="warning" title="运行记录不存在" description="请返回运行记录列表查看其他记录。"
        action={<Button onClick={() => window.location.assign('/admin/runs')}>返回列表</Button>} /></Card>
      : !(run.error instanceof APIError && run.error.status === 401) && <Card>
        <Alert showIcon type="error" title="读取运行详情失败" description={errorDescription(run.error)}
          action={<Button onClick={() => void run.refetch()}>重试</Button>} />
      </Card>)}
    {run.isSuccess && <Flex vertical gap="middle">
      <Card className="admin-card" title="运行信息"
        extra={<Tag color={runStateColor(run.data.state)}>{runStateLabel(run.data.state)}</Tag>}>
        <AdminRunDetailFacts run={run.data} />
      </Card>
      <Card className="admin-card admin-table-card" title="错误记录"
        extra={<Text type="secondary">共 {errors.data?.total ?? 0} 条</Text>}>
        {errors.isError && !(errors.error instanceof APIError && errors.error.status === 401) && <div className="admin-table-error">
          <Alert showIcon type="error" title="读取错误记录失败" description={errorDescription(errors.error)}
            action={<Button onClick={() => void errors.refetch()}>重试</Button>} />
        </div>}
        <Table<AdminRunError> rowKey="id" columns={errorColumns} dataSource={errors.data?.items ?? []} loading={errors.isFetching}
          scroll={{ x: 830 }}
          locale={{ emptyText: <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="暂无错误记录" /> }}
          pagination={{
            current: page, pageSize, total: errors.data?.total ?? 0, showSizeChanger: true,
            pageSizeOptions: [10, 20, 50, 100], showTotal: (total) => `共 ${total} 条`,
            onChange: (nextPage, nextSize) => {
              if (nextSize !== pageSize) {
                setPageSize(nextSize)
                setPage(1)
              } else {
                setPage(nextPage)
              }
            },
          }} />
      </Card>
    </Flex>}
  </>
}

function AdminRunDetailFacts({ run }: { run: AdminRunDetail }) {
  const details = [
    { key: 'id', label: '运行编号', children: <Text code copyable>{run.id}</Text> },
    { key: 'trigger', label: '触发方式', children: run.trigger },
    { key: 'state', label: '状态', children: <Tag color={runStateColor(run.state)}>{runStateLabel(run.state)}</Tag> },
    { key: 'phase', label: '当前阶段', children: run.phase },
    { key: 'term', label: '学期', children: run.term ?? '—' },
    { key: 'buildings', label: '同步范围', children: run.buildings.length > 0 ? run.buildings.join('、') : '全部楼栋' },
    { key: 'partial', label: '允许部分发布', children: run.allow_partial ? '是' : '否' },
    { key: 'cancel', label: '取消请求', children: run.cancel_requested ? '已请求' : '未请求' },
    { key: 'started', label: '开始时间', children: `${formatShanghai(run.started_at)}（北京时间）` },
    { key: 'finished', label: '结束时间', children: run.finished_at ? `${formatShanghai(run.finished_at)}（北京时间）` : '—' },
    { key: 'error', label: '错误码', children: run.error_code ?? '—' },
  ]
  return <>
    <Descriptions bordered size="small" column={{ xs: 1, sm: 2 }} items={details} />
    <RunStats run={run} />
  </>
}

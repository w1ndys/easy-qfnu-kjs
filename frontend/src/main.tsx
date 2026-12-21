import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { ConfigProvider } from 'antd'
import zhCN from 'antd/locale/zh_CN'
import dayjs from 'dayjs'
import 'dayjs/locale/zh-cn'
import { lazy, StrictMode, Suspense } from 'react'
import { createRoot } from 'react-dom/client'
import { App } from './App'
import './styles.css'

dayjs.locale('zh-cn')
const AdminApp = lazy(() => import('./AdminApp'))
const ScreenApp = lazy(() => import('./ScreenApp'))
const pathname = window.location.pathname
const isAdmin = pathname.startsWith('/admin')
const isScreen = pathname === '/screen' || pathname === '/screen/'

const queryClient = new QueryClient({
  defaultOptions: {
    queries: { retry: false, refetchOnWindowFocus: false },
  },
})

function RoutedApp() {
  if (isAdmin) {
    return <Suspense fallback={<main className="page"><section className="panel state-panel" role="status">正在加载管理端…</section></main>}>
      <AdminApp />
    </Suspense>
  }
  if (isScreen) {
    return <Suspense fallback={<main className="page"><section className="panel state-panel" role="status">正在加载数据大屏…</section></main>}>
      <ScreenApp />
    </Suspense>
  }
  return <App />
}

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <ConfigProvider locale={zhCN} theme={{
      token: {
        colorPrimary: '#9c6644', colorPrimaryHover: '#855637', colorPrimaryActive: '#6f462b',
        colorText: '#1c1917', colorTextSecondary: '#78716c',
        colorBorder: '#d6d3d1', colorBgLayout: '#f5f5f4',
        borderRadius: 10, controlHeight: 44,
        fontFamily: 'Inter, system-ui, -apple-system, "PingFang SC", "Microsoft YaHei", sans-serif',
      },
      components: { DatePicker: { cellWidth: 32 } },
    }}>
      <QueryClientProvider client={queryClient}>
        <RoutedApp />
      </QueryClientProvider>
    </ConfigProvider>
  </StrictMode>,
)

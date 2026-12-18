import { render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import App from '../../App'
import Header from '../Header'
import { ThemeProvider } from '../../contexts/ThemeContext'
import { useAuthStore } from '../../stores/authStore'
import { usePreferencesStore } from '../../stores/preferencesStore'

vi.mock('../../api/files', async () => {
  const actual = await vi.importActual<typeof import('../../api/files')>('../../api/files')
  return {
    ...actual,
    getStorageUsage: vi.fn(() => new Promise(() => {})),
    getTrashStats: vi.fn(() => new Promise(() => {})),
    searchFiles: vi.fn().mockResolvedValue({ results: [] }),
  }
})

vi.mock('../../api/client', () => ({
  api: { get: vi.fn(() => new Promise(() => {})) },
}))

vi.mock('../../hooks/useSharedFolders', () => ({
  useSharedFolders: () => ({ sharedFolders: [] }),
}))

vi.mock('../../hooks/useExternalStorages', () => ({
  useExternalStorages: () => ({ externalStorages: [] }),
}))

vi.mock('../../hooks/useNotifications', () => ({
  useNotifications: () => ({
    notifications: [],
    unreadCount: 0,
    isLoading: false,
    handleMarkAsRead: vi.fn(),
    handleMarkAllAsRead: vi.fn(),
    handleDelete: vi.fn(),
    handleDeleteAllRead: vi.fn(),
  }),
}))

vi.mock('../SearchModal', () => ({ default: () => null }))
vi.mock('../FileList', () => ({ default: () => <div>파일 목록</div> }))
vi.mock('../Trash', () => ({ default: () => <div>휴지통</div> }))
vi.mock('../UploadModal', () => ({ default: () => null }))
vi.mock('../CreateFolderModal', () => ({ default: () => null }))
vi.mock('../UploadPanel', () => ({ default: () => null }))
vi.mock('../DuplicateModal', () => ({ default: () => null }))
vi.mock('../UserProfile', () => ({ default: () => null }))

const user = {
  id: 'user-1',
  username: 'tester',
  provider: 'local',
  isAdmin: false,
  isActive: true,
  hasSmb: false,
  has2fa: false,
  setupCompleted: true,
  storageQuota: 0,
  storageUsed: 0,
  createdAt: '2026-08-21T00:00:00Z',
}

function renderWithProviders(ui: React.ReactNode, route = '/files') {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })

  return render(
    <ThemeProvider>
      <QueryClientProvider client={queryClient}>
        <MemoryRouter initialEntries={[route]}>{ui}</MemoryRouter>
      </QueryClientProvider>
    </ThemeProvider>,
  )
}

describe('WorkspaceShell', () => {
  beforeEach(() => {
    useAuthStore.setState({
      token: 'test-token',
      user,
      refreshProfile: vi.fn(),
      refreshAuthToken: vi.fn().mockResolvedValue(false),
    })
    usePreferencesStore.setState({ fetchPreferences: vi.fn() })
  })

  afterEach(() => {
    Object.defineProperty(window, 'innerWidth', { configurable: true, value: 1024 })
  })

  it('일반 파일 경로에서 독립 헤더와 단일 본문 셸의 시맨틱 영역을 제공한다', async () => {
    renderWithProviders(<App />)

    await waitFor(() => {
      expect(screen.getByRole('banner')).toHaveClass('workspace-header')
      expect(screen.getByRole('navigation')).toBeInTheDocument()
      expect(screen.getByRole('main')).toHaveClass('workspace-main')
      // 상세 패널 영역은 파일 상세를 열기 전까지 hidden 상태로 유지된다.
      const detailsSidebar = document.getElementById('details-sidebar-root')
      expect(detailsSidebar?.tagName).toBe('ASIDE')
      expect(detailsSidebar).toHaveAttribute('aria-label', '파일 상세')
      expect(detailsSidebar).toHaveClass('details-sidebar')
      expect(detailsSidebar).toHaveAttribute('hidden')
      expect(document.querySelector('.app')).toHaveClass('app--user-workspace')
      expect(document.querySelector('.workspace-surface')).toBeInTheDocument()
    })
  })

  it('중첩된 현재 경로를 받아도 전역 헤더에는 브레드크럼을 렌더링하지 않는다', () => {
    const headerProps = {
      currentPath: '/home/projects',
      onProfileClick: vi.fn(),
      onNavigate: vi.fn(),
    }

    renderWithProviders(
      <Header {...headerProps} />,
    )

    expect(screen.getByRole('banner')).toBeInTheDocument()
    expect(screen.queryByText('내 파일')).not.toBeInTheDocument()
    expect(screen.queryByText('projects')).not.toBeInTheDocument()
  })

  it('모바일 메뉴를 열면 Sidebar drawer와 배경 overlay가 함께 열린다', async () => {
    const interaction = userEvent.setup()
    Object.defineProperty(window, 'innerWidth', { configurable: true, value: 640 })
    renderWithProviders(<App />)

    await interaction.click(screen.getByRole('button', { name: '메뉴 열기' }))

    expect(document.querySelector('.sidebar')).toHaveClass('mobile-open')
    expect(document.querySelector('.sidebar-overlay')).toHaveClass('visible')
  })

  it('헤더의 검색 확장, 알림, 프로필 버튼은 44px 터치 영역을 유지한다', async () => {
    const interaction = userEvent.setup()
    renderWithProviders(<Header onProfileClick={vi.fn()} onNavigate={vi.fn()} />)

    await interaction.type(screen.getByRole('textbox', { name: '파일 검색' }), '계약서')

    const searchExpandButton = screen.getByRole('button', { name: '전체 검색 열기' })
    const notificationButton = screen.getByRole('button', { name: '알림' })
    const profileButton = screen.getByRole('button', { name: 'tester 프로필' })

    for (const button of [searchExpandButton, notificationButton, profileButton]) {
      expect(button).toHaveClass('header-touch-target')
    }
    expect(profileButton.querySelector('.avatar')).toHaveClass('avatar')
  })

  it('관리자 센터 경로에서도 사용자 워크스페이스와 동일한 V5 플로팅 헤더 및 본문 셸을 사용한다', async () => {
    useAuthStore.setState({
      token: 'test-token',
      user: { ...user, isAdmin: true },
      refreshProfile: vi.fn(),
      refreshAuthToken: vi.fn().mockResolvedValue(false),
    })

    renderWithProviders(<App />, '/fhadmin/settings')

    await waitFor(() => {
      expect(screen.getByRole('banner')).toHaveClass('workspace-header')
      expect(screen.getByRole('main')).toHaveClass('workspace-main')
      expect(document.querySelector('.app')).toHaveClass('app--user-workspace')
      expect(document.querySelector('.workspace-surface')).toHaveClass('no-details-panel')
      expect(screen.queryByRole('complementary', { name: '파일 상세' })).not.toBeInTheDocument()
    })
  })
})

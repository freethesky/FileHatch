import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import FileList from '../FileList'

const { fetchFilesMock, downloadFileDirectMock } = vi.hoisted(() => ({
  fetchFilesMock: vi.fn(),
  downloadFileDirectMock: vi.fn(),
}))

const readonlySharedFolder = {
  id: 'shared-1',
  name: '팀',
  description: '읽기 전용 공유 폴더',
  storageQuota: 0,
  createdBy: 'owner-1',
  createdAt: '2026-08-24T00:00:00Z',
  updatedAt: '2026-08-24T00:00:00Z',
  isActive: true,
  permissionLevel: 1,
}

vi.mock('../TextEditor', () => ({ default: () => null }))
vi.mock('../FileViewer', () => ({ default: () => null }))
vi.mock('../ZipViewer', () => ({ default: () => null }))
vi.mock('../OnlyOfficeEditor', () => ({ default: () => null }))
vi.mock('../RhwpEditor', () => ({ default: () => null }))
vi.mock('../ShareModal', () => ({ default: () => null }))
vi.mock('../LinkShareModal', () => ({ default: ({ itemPath }: { itemPath: string }) => <div role="dialog">{itemPath}</div> }))
vi.mock('../FolderSelectModal', () => ({ default: () => null }))
vi.mock('../ConflictModal', () => ({ default: () => null }))
vi.mock('../ConfirmModal', () => ({ default: () => null }))
vi.mock('../MobileFAB', () => ({ default: () => null }))
vi.mock('../filelist/FileInfoPanel', () => ({ default: () => null }))

vi.mock('../../api/files', async () => {
  const actual = await vi.importActual<typeof import('../../api/files')>('../../api/files')
  return {
    ...actual,
    fetchFiles: fetchFilesMock,
    downloadFileDirect: downloadFileDirectMock,
    checkOnlyOfficeStatus: vi.fn().mockResolvedValue({ available: false }),
    getRhwpSettings: vi.fn().mockResolvedValue({ enabled: false }),
  }
})

vi.mock('../../hooks/useSharedFolders', () => ({
  useSharedFolders: () => ({ sharedFolders: [readonlySharedFolder] }),
}))

vi.mock('../../hooks/useExternalStorages', async () => {
  const actual = await vi.importActual<typeof import('../../hooks/useExternalStorages')>('../../hooks/useExternalStorages')
  return {
    ...actual,
    useExternalStorages: () => ({ externalStorages: [] }),
  }
})

vi.mock('../../hooks/useFileWatcher', () => ({
  useFileWatcher: () => ({ connectionState: 'disconnected', updateWatchPaths: vi.fn() }),
}))

vi.mock('../../hooks/useStarredAndLocked', () => ({
  useStarredAndLocked: () => ({
    starred: {},
    locks: {},
    isStarred: () => false,
    isLocked: () => false,
    isLockedByMe: () => false,
    toggleStar: vi.fn(),
    lockFile: vi.fn(),
    unlockFile: vi.fn(),
  }),
}))

vi.mock('../../stores/uploadStore', () => ({
  useUploadStore: () => ({ items: [] }),
}))

vi.mock('../../stores/transferStore', () => ({
  useTransferStore: () => ({
    loadServerJobs: vi.fn(),
    addServerTransfer: vi.fn(),
    addCompression: vi.fn(),
  }),
}))

vi.mock('../../stores/notificationStore', () => ({
  useNotificationStore: (selector: (state: { triggerRefresh: () => void }) => unknown) => selector({ triggerRefresh: vi.fn() }),
}))

function renderFileList(currentPath = '/shared/팀') {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })

  return render(
    <QueryClientProvider client={queryClient}>
      <FileList
        currentPath={currentPath}
        onNavigate={vi.fn()}
        onUploadClick={vi.fn()}
        onNewFolderClick={vi.fn()}
      />
    </QueryClientProvider>,
  )
}

describe('FileList 선택 작업 연결', () => {
  beforeEach(() => {
    fetchFilesMock.mockReset().mockResolvedValue({
      path: '/shared/팀',
      files: [{
        name: '계약서.pdf',
        path: '/shared/팀/계약서.pdf',
        size: 1024,
        isDir: false,
        modTime: '2026-08-24T00:00:00Z',
        extension: 'pdf',
      }],
      total: 1,
      totalSize: 1024,
    })
    downloadFileDirectMock.mockReset()
  })

  it('읽기 전용 공유 폴더의 더보기에서 변경 작업을 제공하지 않는다', async () => {
    const interaction = userEvent.setup()
    renderFileList()

    const fileName = await screen.findByText('계약서.pdf')
    fireEvent.click(fileName.closest('.file-row')!)
    await interaction.click(screen.getByRole('button', { name: '계약서.pdf 더보기' }))

    const menu = await waitFor(() => screen.getByRole('menu'))
    expect(within(menu).queryByRole('button', { name: '이름 변경' })).not.toBeInTheDocument()
    expect(within(menu).queryByRole('button', { name: '삭제' })).not.toBeInTheDocument()
  })

  it('일반 파일의 도구 모음에서 링크 공유 창을 연다', async () => {
    fetchFilesMock.mockResolvedValue({
      path: '/home', total: 1, totalSize: 1024,
      files: [{ name: '계약서.pdf', path: '/home/계약서.pdf', isDir: false, size: 1024, modTime: '2026-08-24T00:00:00Z' }],
    })
    renderFileList('/home')
    const name = await screen.findByText('계약서.pdf')
    fireEvent.click(name.closest('.file-row')!)
    await userEvent.click(screen.getByRole('button', { name: '링크 복사' }))
    expect(screen.getByRole('dialog')).toHaveTextContent('/home/계약서.pdf')
  })

  it('단일 선택한 폴더는 파일 직접 다운로드 대신 ZIP 다운로드 흐름을 사용한다', async () => {
    fetchFilesMock.mockResolvedValue({
      path: '/shared/팀',
      files: [{
        name: '자료',
        path: '/shared/팀/자료',
        size: 0,
        isDir: true,
        modTime: '2026-08-24T00:00:00Z',
      }],
      total: 1,
      totalSize: 0,
    })
    const interaction = userEvent.setup()
    renderFileList()

    const folderName = await screen.findByText('자료')
    fireEvent.click(folderName.closest('.file-row')!)
    await interaction.click(screen.getByRole('button', { name: '자료 다운로드' }))

    expect(downloadFileDirectMock).not.toHaveBeenCalled()
    expect(await screen.findByText('다운로드 방식 선택')).toBeInTheDocument()
  })

  it('상세 버튼을 클릭하면 상세 패널 열림 상태를 토글한다', async () => {
    const interaction = userEvent.setup()
    renderFileList()

    const fileName = await screen.findByText('계약서.pdf')
    fireEvent.click(fileName.closest('.file-row')!)

    const openBtn = screen.getByRole('button', { name: '계약서.pdf 상세 열기' })
    expect(openBtn).toHaveAttribute('aria-pressed', 'false')

    await interaction.click(openBtn)
    const closeBtn = screen.getByRole('button', { name: '계약서.pdf 상세 닫기' })
    expect(closeBtn).toHaveAttribute('aria-pressed', 'true')

    await interaction.click(closeBtn)
    expect(screen.getByRole('button', { name: '계약서.pdf 상세 열기' })).toHaveAttribute('aria-pressed', 'false')
  })

  it('통합 헤더에 폴더 이름, 항목 요약, 설명을 중복 없이 표시한다', async () => {
    renderFileList()

    await screen.findByText('계약서.pdf')
    expect(screen.getByRole('heading', { level: 1, name: '팀' })).toBeInTheDocument()
    expect(screen.getByLabelText('폴더 요약')).toHaveTextContent('1개 항목 · 1.0 KB')
    expect(screen.getByText('읽기 전용 공유 폴더')).toBeInTheDocument()
  })
})

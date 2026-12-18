import { render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import FileVersionsSection from '../FileVersionsSection'
import { listFileVersions, restoreFileVersion } from '../../../api/files'

vi.mock('../../../api/files', async () => {
  const actual = await vi.importActual<typeof import('../../../api/files')>('../../../api/files')
  return {
    ...actual,
    listFileVersions: vi.fn(),
    restoreFileVersion: vi.fn(),
  }
})

const showSuccess = vi.fn()
const showError = vi.fn()
vi.mock('../../../stores/toastStore', () => ({
  useToastStore: () => ({ showSuccess, showError }),
}))

function renderSection() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <FileVersionsSection filePath="/home/tester/doc.txt" />
    </QueryClientProvider>
  )
}

describe('FileVersionsSection', () => {
  beforeEach(() => {
    vi.mocked(listFileVersions).mockReset()
    vi.mocked(restoreFileVersion).mockReset()
    showSuccess.mockReset()
    showError.mockReset()
  })

  it('보관된 버전이 없으면 안내 문구를 표시한다', async () => {
    vi.mocked(listFileVersions).mockResolvedValue([])
    renderSection()
    expect(await screen.findByText('보관된 이전 버전이 없습니다.')).toBeInTheDocument()
    expect(listFileVersions).toHaveBeenCalledWith('/home/tester/doc.txt')
  })

  it('복원 확인 후에만 복원 API를 호출한다', async () => {
    vi.mocked(listFileVersions).mockResolvedValue([
      { id: 'v1', createdAt: '2026-12-17T01:00:00Z', size: 12 },
    ])
    vi.mocked(restoreFileVersion).mockResolvedValue({ success: true, path: '/home/tester/doc.txt', id: 'v1' })
    const user = userEvent.setup()
    renderSection()

    await user.click(await screen.findByRole('button', { name: /버전으로 복원/ }))
    expect(restoreFileVersion).not.toHaveBeenCalled()

    await user.click(screen.getByRole('button', { name: '복원 확인' }))
    await waitFor(() => expect(restoreFileVersion).toHaveBeenCalledWith('/home/tester/doc.txt', 'v1'))
    await waitFor(() => expect(showSuccess).toHaveBeenCalled())
  })

  it('취소하면 복원하지 않는다', async () => {
    vi.mocked(listFileVersions).mockResolvedValue([
      { id: 'v1', createdAt: '2026-12-17T01:00:00Z', size: 12 },
    ])
    const user = userEvent.setup()
    renderSection()

    await user.click(await screen.findByRole('button', { name: /버전으로 복원/ }))
    await user.click(screen.getByRole('button', { name: '취소' }))
    expect(screen.queryByRole('button', { name: '복원 확인' })).not.toBeInTheDocument()
    expect(restoreFileVersion).not.toHaveBeenCalled()
  })

  it('복원 실패 시 오류를 알린다', async () => {
    vi.mocked(listFileVersions).mockResolvedValue([
      { id: 'v1', createdAt: '2026-12-17T01:00:00Z', size: 12 },
    ])
    vi.mocked(restoreFileVersion).mockRejectedValue(new Error('No permission for this file'))
    const user = userEvent.setup()
    renderSection()

    await user.click(await screen.findByRole('button', { name: /버전으로 복원/ }))
    await user.click(screen.getByRole('button', { name: '복원 확인' }))
    await waitFor(() => expect(showError).toHaveBeenCalledWith(expect.stringContaining('No permission for this file')))
  })
})

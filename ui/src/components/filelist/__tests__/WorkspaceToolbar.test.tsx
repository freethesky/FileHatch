import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import WorkspaceToolbar from '../WorkspaceToolbar'

function renderToolbar(overrides: { selectedCount?: number; isReadonly?: boolean } = {}) {
  const props = {
    selectedCount: 0,
    isReadonly: false,
    onRefresh: vi.fn(),
    onNewFolder: vi.fn(),
    onUpload: vi.fn(),
    onDelete: vi.fn(),
    ...overrides,
  }

  render(<WorkspaceToolbar {...props} />)
  return props
}

describe('WorkspaceToolbar', () => {
  it('선택이 없으면 선택 작업을 실제 disabled 버튼으로 노출한다', () => {
    renderToolbar()

    expect(screen.getByRole('button', { name: '새로 만들기' })).toBeEnabled()
    expect(screen.getByRole('button', { name: '업로드' })).toBeEnabled()
    expect(screen.getByRole('button', { name: '새로고침' })).toBeEnabled()
    expect(screen.getByRole('button', { name: '새 폴더' })).toBeEnabled()
    expect(screen.getByRole('button', { name: '링크 복사' })).toBeDisabled()
    expect(screen.getByRole('button', { name: '삭제' })).toBeDisabled()
    expect(screen.getByRole('button', { name: '상세 패널 열기' })).toBeDisabled()
  })

  it('독립 상세 상태가 없으면 선택된 항목에서도 상세 패널 작업을 비활성화한다', () => {
    renderToolbar({ selectedCount: 1 })

    const detailsButton = screen.getByRole('button', { name: '상세 패널 열기' })

    expect(detailsButton).toBeDisabled()
    expect(detailsButton).toHaveAttribute('title', '상세 패널 기능은 다음 작업에서 제공됩니다.')
    expect(detailsButton).toHaveAttribute('aria-describedby', 'workspace-toolbar-details-unavailable')
  })

  it('읽기 전용 위치에서는 변경 작업을 비활성화한다', () => {
    renderToolbar({ selectedCount: 1, isReadonly: true })

    expect(screen.getByRole('button', { name: '새로 만들기' })).toBeDisabled()
    expect(screen.getByRole('button', { name: '업로드' })).toBeDisabled()
    expect(screen.getByRole('button', { name: '새 폴더' })).toBeDisabled()
    expect(screen.getByRole('button', { name: '삭제' })).toBeDisabled()
    expect(screen.getByRole('button', { name: '새로고침' })).toBeEnabled()
  })
})

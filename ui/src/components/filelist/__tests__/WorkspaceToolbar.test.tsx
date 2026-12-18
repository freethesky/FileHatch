import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import WorkspaceToolbar from '../WorkspaceToolbar'

function renderToolbar(overrides: { selectedCount?: number; isReadonly?: boolean; onDetails?: () => void; onMore?: () => void } = {}) {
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

  it('선택 항목의 상세 패널과 더보기 동작을 호출한다', () => {
    const onDetails = vi.fn()
    const onMore = vi.fn()
    renderToolbar({ selectedCount: 1, onDetails, onMore })
    fireEvent.click(screen.getByRole('button', { name: '상세 패널 열기' }))
    fireEvent.click(screen.getByRole('button', { name: '더보기' }))
    expect(onDetails).toHaveBeenCalledOnce()
    expect(onMore).toHaveBeenCalledOnce()
  })

  it('읽기 전용 위치에서는 변경 작업을 비활성화한다', () => {
    renderToolbar({ selectedCount: 1, isReadonly: true })

    expect(screen.getByRole('button', { name: '새로 만들기' })).toBeDisabled()
    expect(screen.getByRole('button', { name: '업로드' })).toBeDisabled()
    expect(screen.getByRole('button', { name: '새 폴더' })).toBeDisabled()
    expect(screen.getByRole('button', { name: '삭제' })).toBeDisabled()
    expect(screen.getByRole('button', { name: '새로고침' })).toBeEnabled()
  })

  it('새로 만들기 드롭다운에서 새 폴더와 새 파일 유형을 선택할 수 있다', () => {
    const onNewFolder = vi.fn()
    const onNewFileSelect = vi.fn()
    render(
      <WorkspaceToolbar
        selectedCount={0}
        isReadonly={false}
        onRefresh={vi.fn()}
        onNewFolder={onNewFolder}
        onUpload={vi.fn()}
        onDelete={vi.fn()}
        fileTypeOptions={[
          { type: 'txt', name: '텍스트 파일', extension: '.txt', icon: 'text' },
          { type: 'docx', name: 'Word 문서', extension: '.docx', icon: 'word' },
        ]}
        onlyOfficeAvailable={false}
        onNewFileSelect={onNewFileSelect}
      />,
    )

    fireEvent.click(screen.getByRole('button', { name: '새로 만들기' }))
    expect(screen.getByRole('menuitem', { name: '새 폴더' })).toBeInTheDocument()
    expect(screen.getByRole('menuitem', { name: /텍스트 파일/ })).toBeInTheDocument()
    expect(screen.queryByRole('menuitem', { name: /Word 문서/ })).not.toBeInTheDocument()

    fireEvent.click(screen.getByRole('menuitem', { name: /텍스트 파일/ }))
    expect(onNewFileSelect).toHaveBeenCalledWith('txt')

    fireEvent.click(screen.getByRole('button', { name: '새로 만들기' }))
    fireEvent.click(screen.getByRole('menuitem', { name: '새 폴더' }))
    expect(onNewFolder).toHaveBeenCalledOnce()
  })
})

import { act, renderHook } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { useKeyboardNavigation } from '../useKeyboardNavigation'

function renderKeyboardNavigation(overrides: Record<string, unknown> = {}) {
  const props = {
    displayFiles: [],
    focusedIndex: 0,
    setFocusedIndex: vi.fn(),
    selectedFile: null,
    setSelectedFile: vi.fn(),
    selectedFiles: new Set(['/home/분기별 계획서.pdf']),
    setSelectedFiles: vi.fn(),
    viewMode: 'list' as const,
    containerRef: { current: null },
    fileRowRefs: { current: new Map() },
    modalsOpen: false,
    isContextMenuOpen: false,
    onClearSelection: vi.fn(),
    canGoBack: false,
    onGoBack: vi.fn(),
    onDoubleClick: vi.fn(),
    onDelete: vi.fn(),
    onBulkDelete: vi.fn(),
    onRename: vi.fn(),
    onCopy: vi.fn(),
    onCut: vi.fn(),
    onPaste: vi.fn(),
    onUndo: vi.fn(),
    onRedo: vi.fn(),
    onPreview: vi.fn(),
    ...overrides,
  }

  return { props, ...renderHook(() => useKeyboardNavigation(props)) }
}

describe('useKeyboardNavigation', () => {
  it('컨텍스트 메뉴가 열린 Escape는 선택을 지우지 않는다', () => {
    const { props } = renderKeyboardNavigation({ isContextMenuOpen: true })

    act(() => {
      window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
    })

    expect(props.onClearSelection).not.toHaveBeenCalled()
    expect(props.setSelectedFiles).not.toHaveBeenCalled()
  })

  it('컨텍스트 메뉴가 닫힌 Escape는 전달받은 선택 해제 콜백을 호출한다', () => {
    const { props } = renderKeyboardNavigation()

    act(() => {
      window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
    })

    expect(props.onClearSelection).toHaveBeenCalledOnce()
  })
})

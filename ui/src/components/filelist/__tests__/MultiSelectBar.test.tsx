import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import MultiSelectBar from '../MultiSelectBar'

function renderBar(overrides: Partial<React.ComponentProps<typeof MultiSelectBar>> = {}) {
  const props = {
    selectedCount: 1,
    selectedFileName: '분기별 계획서.pdf',
    onDownload: vi.fn(),
    onCompress: vi.fn(),
    onDelete: vi.fn(),
    onShare: vi.fn(),
    onDetails: vi.fn(),
    onMore: vi.fn(),
    onClear: vi.fn(),
    ...overrides,
  }

  render(<MultiSelectBar {...props} />)
  return props
}

describe('MultiSelectBar', () => {
  it('선택이 없을 때만 렌더링하지 않는다', () => {
    renderBar({ selectedCount: 0 })

    expect(screen.queryByRole('toolbar')).not.toBeInTheDocument()
  })

  it('단일 선택 경로를 실제 파일로 해석하지 못하면 렌더링하지 않는다', () => {
    renderBar({ selectedFileName: undefined })

    expect(screen.queryByRole('toolbar')).not.toBeInTheDocument()
  })

  it('단일 선택에서는 파일명과 다운로드, 공유, 상세, 더보기 작업을 제공한다', () => {
    const props = renderBar()

    expect(screen.getByRole('toolbar', { name: '분기별 계획서.pdf 선택 작업' })).toBeInTheDocument()
    expect(screen.getByText('분기별 계획서.pdf')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '분기별 계획서.pdf 다운로드' })).toBeEnabled()
    expect(screen.getByRole('button', { name: '분기별 계획서.pdf 공유' })).toBeEnabled()
    expect(screen.getByRole('button', { name: '분기별 계획서.pdf 상세 열기' })).toBeEnabled()
    expect(screen.getByRole('button', { name: '분기별 계획서.pdf 더보기' })).toBeEnabled()

    fireEvent.click(screen.getByRole('button', { name: '분기별 계획서.pdf 다운로드' }))
    fireEvent.click(screen.getByRole('button', { name: '분기별 계획서.pdf 공유' }))
    fireEvent.click(screen.getByRole('button', { name: '분기별 계획서.pdf 상세 열기' }))
    fireEvent.click(screen.getByRole('button', { name: '분기별 계획서.pdf 더보기' }))

    expect(props.onDownload).toHaveBeenCalledOnce()
    expect(props.onShare).toHaveBeenCalledOnce()
    expect(props.onDetails).toHaveBeenCalledOnce()
    expect(props.onMore).toHaveBeenCalledOnce()
  })

  it('여러 선택에서는 연결된 다운로드, 압축, 삭제만 제공한다', () => {
    const props = renderBar({ selectedCount: 3 })

    expect(screen.getByRole('toolbar', { name: '3개 항목 선택 작업' })).toBeInTheDocument()
    expect(screen.getByText('3개 선택됨')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '3개 항목 다운로드' })).toBeEnabled()
    expect(screen.getByRole('button', { name: '3개 항목 압축' })).toBeEnabled()
    expect(screen.getByRole('button', { name: '3개 항목 삭제' })).toBeEnabled()
    expect(screen.queryByRole('button', { name: /공유/ })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /상세/ })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /더보기/ })).not.toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: '3개 항목 다운로드' }))
    fireEvent.click(screen.getByRole('button', { name: '3개 항목 압축' }))
    fireEvent.click(screen.getByRole('button', { name: '3개 항목 삭제' }))

    expect(props.onDownload).toHaveBeenCalledOnce()
    expect(props.onCompress).toHaveBeenCalledOnce()
    expect(props.onDelete).toHaveBeenCalledOnce()
  })

  it('읽기 전용 위치에서는 변경 작업을 실제 disabled 버튼으로 제공한다', () => {
    renderBar({ isReadonly: true })

    expect(screen.getByRole('button', { name: '분기별 계획서.pdf 다운로드' })).toBeEnabled()
    expect(screen.getByRole('button', { name: '분기별 계획서.pdf 공유' })).toBeDisabled()
    expect(screen.getByRole('button', { name: '분기별 계획서.pdf 상세 열기' })).toBeEnabled()
  })

  it('상세 패널이 열려 있으면 상세 버튼에 눌림 상태와 닫기 라벨을 표시한다', () => {
    renderBar({ isDetailsOpen: true })

    const detailsBtn = screen.getByRole('button', { name: '분기별 계획서.pdf 상세 닫기' })
    expect(detailsBtn).toHaveAttribute('aria-pressed', 'true')
    expect(detailsBtn).toHaveClass('active')
  })
})

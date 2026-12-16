// 선택 작업 바 컴포넌트 - 하나 이상의 파일 선택 시 하단에 표시

export interface MultiSelectBarProps {
  selectedCount: number
  selectedFileName?: string
  onDownload: () => void
  onCompress: () => void
  onDelete: () => void
  onShare: () => void
  onDetails: () => void
  isDetailsOpen?: boolean
  onMore: (event: React.MouseEvent<HTMLButtonElement>) => void
  onClear: () => void
  isReadonly?: boolean
}

function MultiSelectBar({
  selectedCount,
  selectedFileName,
  onDownload,
  onCompress,
  onDelete,
  onShare,
  onDetails,
  isDetailsOpen = false,
  onMore,
  onClear,
  isReadonly = false,
}: MultiSelectBarProps) {
  if (selectedCount === 0) return null

  const isSingleSelection = selectedCount === 1
  if (isSingleSelection && !selectedFileName) return null

  const itemLabel = isSingleSelection ? selectedFileName : `${selectedCount}개 항목`

  return (
    <div
      className="multi-select-bar"
      onClick={(e) => e.stopPropagation()}
      role="toolbar"
      aria-label={`${itemLabel} 선택 작업`}
    >
      <div className="multi-select-bar__selection">
        <span className="select-count">{isSingleSelection ? '1개 선택됨' : `${selectedCount}개 선택됨`}</span>
        {isSingleSelection && <span className="select-name" title={selectedFileName}>{selectedFileName}</span>}
      </div>

      <button
        className="multi-action-btn"
        onClick={(e) => { e.stopPropagation(); onDownload(); }}
        aria-label={`${itemLabel} 다운로드`}
      >
        <svg width="16" height="16" viewBox="0 0 24 24" fill="none" aria-hidden="true">
          <path d="M21 15v4a2 2 0 01-2 2H5a2 2 0 01-2-2v-4M7 10l5 5 5-5M12 15V3" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"/>
        </svg>
        다운로드
      </button>

      {isSingleSelection ? (
        <button
          className="multi-action-btn"
          onClick={(e) => { e.stopPropagation(); onShare(); }}
          aria-label={`${itemLabel} 공유`}
          disabled={isReadonly}
        >
          <svg width="16" height="16" viewBox="0 0 24 24" fill="none" aria-hidden="true">
            <path d="M21 8V21H3V8" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"/>
            <path d="M23 3H1V8H23V3Z" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"/>
            <path d="M10 12H14" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"/>
          </svg>
          공유
        </button>
      ) : (
        <button
          className="multi-action-btn"
          onClick={(e) => { e.stopPropagation(); onCompress(); }}
          aria-label={`${itemLabel} 압축`}
          disabled={isReadonly}
        >
          <svg width="16" height="16" viewBox="0 0 24 24" fill="none" aria-hidden="true">
            <path d="M3 6H5H21" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"/>
            <path d="M19 6V20C19 21.1046 18.1046 22 17 22H7C5.89543 22 5 21.1046 5 20V6" stroke="currentColor" strokeWidth="2"/>
          </svg>
          압축
        </button>
      )}

      {isSingleSelection ? (
        <>
          <button
            className={`multi-action-btn ${isDetailsOpen ? 'active' : ''}`}
            onClick={(e) => { e.stopPropagation(); onDetails(); }}
            aria-label={isDetailsOpen ? `${itemLabel} 상세 닫기` : `${itemLabel} 상세 열기`}
            aria-pressed={isDetailsOpen}
          >
            상세
          </button>
          <button
            className="multi-action-btn"
            onClick={(e) => { e.stopPropagation(); onMore(e); }}
            aria-label={`${itemLabel} 더보기`}
          >
            더보기
          </button>
        </>
      ) : (
        <button
          className="multi-action-btn danger"
          onClick={(e) => { e.stopPropagation(); onDelete(); }}
          aria-label={`${itemLabel} 삭제`}
          disabled={isReadonly}
        >
          삭제
        </button>
      )}

      <button className="multi-action-btn multi-select-bar__clear" onClick={onClear} aria-label="선택 취소">
        취소
      </button>
    </div>
  )
}

export default MultiSelectBar

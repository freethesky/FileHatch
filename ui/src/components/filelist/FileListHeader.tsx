// 파일 리스트 헤더 컴포넌트 - 경로 표시, 정렬, 뷰 모드 전환, 로컬 검색

import { useState, useRef, useEffect } from 'react'
import { ViewMode, GroupBy } from './types'
import { formatFileSize, type ListFilesResponse } from '../../api/files'
import type { SharedFolderWithPermission } from '../../api/sharedFolders'
import { buildPathBreadcrumbs } from './pathBreadcrumbs'

const SPECIAL_VIEW_DESCRIPTIONS: Record<string, string> = {
  '/shared-with-me': '다른 사용자가 나에게 공유한 파일과 폴더입니다.',
  '/shared-by-me': '내가 다른 사용자에게 공유한 파일과 폴더입니다.',
  '/link-shares': '링크로 공유 중인 파일과 폴더입니다.',
}

interface FileListHeaderProps {
  currentPath: string
  listResponse?: Pick<ListFilesResponse, 'path' | 'total' | 'totalSize'>
  viewMode: ViewMode
  groupBy: GroupBy
  canGoBack: boolean
  onGoBack: () => void
  onNavigate: (path: string) => void
  onViewModeChange: (mode: ViewMode) => void
  onGroupByChange: (groupBy: GroupBy) => void
  sharedFolders: SharedFolderWithPermission[]
  // 로컬 검색
  localSearchQuery: string
  onLocalSearchChange: (query: string) => void
  isSearching: boolean
  searchResultCount?: number
}

function FileListHeader({
  currentPath,
  listResponse,
  viewMode,
  groupBy,
  canGoBack,
  onGoBack,
  onNavigate,
  onViewModeChange,
  onGroupByChange,
  sharedFolders,
  localSearchQuery,
  onLocalSearchChange,
  isSearching,
  searchResultCount,
}: FileListHeaderProps) {
  const [showSearch, setShowSearch] = useState(false)
  const searchInputRef = useRef<HTMLInputElement>(null)

  // 검색창이 열릴 때 포커스
  useEffect(() => {
    if (showSearch && searchInputRef.current) {
      searchInputRef.current.focus()
    }
  }, [showSearch])

  // ESC로 검색창 닫기
  useEffect(() => {
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && showSearch) {
        setShowSearch(false)
        onLocalSearchChange('')
      }
      // Ctrl+F로 검색창 열기
      if (e.key === 'f' && (e.ctrlKey || e.metaKey)) {
        e.preventDefault()
        setShowSearch(true)
      }
    }
    window.addEventListener('keydown', handleKeyDown)
    return () => window.removeEventListener('keydown', handleKeyDown)
  }, [showSearch, onLocalSearchChange])

  const handleSearchToggle = () => {
    if (showSearch) {
      setShowSearch(false)
      onLocalSearchChange('')
    } else {
      setShowSearch(true)
    }
  }

  const handleClearSearch = () => {
    onLocalSearchChange('')
    searchInputRef.current?.focus()
  }

  const handleGroupByToggle = () => {
    const next: GroupBy = groupBy === 'folders_first' ? 'files_first' : groupBy === 'files_first' ? 'none' : 'folders_first'
    onGroupByChange(next)
  }

  const groupByLabel = groupBy === 'folders_first' ? '폴더 우선' : groupBy === 'files_first' ? '파일 우선' : '구분 없음'
  const breadcrumbs = buildPathBreadcrumbs(currentPath, sharedFolders)
  const pathParts = currentPath.split('/').filter(Boolean)
  const sharedFolder = pathParts[0] === 'shared' && pathParts[1]
    ? sharedFolders.find((folder) => folder.name === pathParts[1])
    : undefined
  const description = sharedFolder?.description || SPECIAL_VIEW_DESCRIPTIONS[currentPath]

  return (
    <div className="file-list-header">
      <div className="file-list-header-main">
        <div className="file-list-header-title-row">
          <nav className="breadcrumb" aria-label="현재 위치">
            {canGoBack && (
              <button type="button" className="back-btn" onClick={onGoBack} title="상위 폴더로 이동" aria-label="상위 폴더로 이동">
                <svg width="20" height="20" viewBox="0 0 24 24" fill="none">
                  <path d="M19 12H5M12 19L5 12L12 5" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"/>
                </svg>
              </button>
            )}
            {breadcrumbs.map((breadcrumb, index) => {
              const isCurrent = index === breadcrumbs.length - 1
              const isNavigable = breadcrumb.navigable !== false
              return (
                <span className="breadcrumb-stage" key={breadcrumb.path}>
                  {index > 0 ? <span className="breadcrumb-separator" aria-hidden="true">›</span> : null}
                  {isCurrent ? (
                    <h1 className="breadcrumb-current-title" aria-current="page">
                      {breadcrumb.label}
                    </h1>
                  ) : (
                    <button
                      type="button"
                      className="breadcrumb-link"
                      onClick={() => { if (isNavigable) onNavigate(breadcrumb.path) }}
                      disabled={!isNavigable}
                      title={!isNavigable ? '공유 드라이브 최상위로는 이동할 수 없습니다.' : undefined}
                    >
                      {breadcrumb.label}
                    </button>
                  )}
                </span>
              )
            })}
          </nav>
          {localSearchQuery ? (
            <span className="local-search-summary" aria-live="polite">
              {isSearching ? '검색 중...' : `${searchResultCount ?? 0}개 검색 결과`}
            </span>
          ) : (listResponse || typeof sharedFolder?.memberCount === 'number') ? (
            <div className="file-list-header-meta">
              {listResponse ? (
                <span className="folder-context-summary" aria-label="폴더 요약">
                  {listResponse.total}개 항목 · {formatFileSize(listResponse.totalSize)}
                </span>
              ) : null}
              {typeof sharedFolder?.memberCount === 'number' ? (
                <span className="folder-context-members">회원 {sharedFolder.memberCount}명</span>
              ) : null}
            </div>
          ) : null}
        </div>
        {description ? (
          <p className="file-list-header-description">{description}</p>
        ) : null}
      </div>

      <div className="view-options">
        {/* 로컬 검색 */}
        <div className={`local-search-container ${showSearch ? 'active' : ''}`}>
          {showSearch && (
            <div className="local-search-input-wrapper">
              <svg className="search-icon" width="16" height="16" viewBox="0 0 24 24" fill="none">
                <circle cx="11" cy="11" r="8" stroke="currentColor" strokeWidth="2"/>
                <path d="M21 21L16.65 16.65" stroke="currentColor" strokeWidth="2" strokeLinecap="round"/>
              </svg>
              <input
                ref={searchInputRef}
                type="text"
                className="local-search-input"
                placeholder="현재 폴더에서 검색..."
                value={localSearchQuery}
                onChange={(e) => onLocalSearchChange(e.target.value)}
              />
              {localSearchQuery && (
                <button className="clear-search-btn" onClick={handleClearSearch} title="검색어 지우기">
                  <svg width="14" height="14" viewBox="0 0 24 24" fill="none">
                    <path d="M18 6L6 18M6 6l12 12" stroke="currentColor" strokeWidth="2" strokeLinecap="round"/>
                  </svg>
                </button>
              )}
              {isSearching && (
                <div className="search-spinner" />
              )}
            </div>
          )}
          <button
            className={`view-btn search-toggle-btn ${showSearch ? 'active' : ''}`}
            onClick={handleSearchToggle}
            title={showSearch ? '검색 닫기 (ESC)' : '폴더 내 검색 (Ctrl+F)'}
          >
            <svg width="18" height="18" viewBox="0 0 24 24" fill="none">
              <circle cx="11" cy="11" r="8" stroke="currentColor" strokeWidth="2"/>
              <path d="M21 21L16.65 16.65" stroke="currentColor" strokeWidth="2" strokeLinecap="round"/>
            </svg>
          </button>
        </div>

        <button
          className="view-btn group-by-btn"
          onClick={handleGroupByToggle}
          title={groupByLabel}
        >
          {groupBy === 'folders_first' ? (
            <svg width="18" height="18" viewBox="0 0 24 24" fill="none">
              <rect x="3" y="3" width="18" height="8" rx="2" stroke="currentColor" strokeWidth="2"/>
              <path d="M7 7H7.01" stroke="currentColor" strokeWidth="2" strokeLinecap="round"/>
              <rect x="3" y="15" width="18" height="6" rx="1" stroke="currentColor" strokeWidth="1.5" strokeDasharray="2 2"/>
              <path d="M7 18H7.01" stroke="currentColor" strokeWidth="2" strokeLinecap="round"/>
            </svg>
          ) : groupBy === 'files_first' ? (
            <svg width="18" height="18" viewBox="0 0 24 24" fill="none">
              <rect x="3" y="3" width="18" height="8" rx="1" stroke="currentColor" strokeWidth="1.5" strokeDasharray="2 2"/>
              <path d="M7 7H7.01" stroke="currentColor" strokeWidth="2" strokeLinecap="round"/>
              <rect x="3" y="15" width="18" height="6" rx="2" stroke="currentColor" strokeWidth="2"/>
              <path d="M7 18H7.01" stroke="currentColor" strokeWidth="2" strokeLinecap="round"/>
            </svg>
          ) : (
            <svg width="18" height="18" viewBox="0 0 24 24" fill="none">
              <rect x="3" y="3" width="18" height="5" rx="1" stroke="currentColor" strokeWidth="1.5"/>
              <rect x="3" y="10" width="18" height="5" rx="1" stroke="currentColor" strokeWidth="1.5"/>
              <rect x="3" y="17" width="18" height="5" rx="1" stroke="currentColor" strokeWidth="1.5"/>
            </svg>
          )}
        </button>
        <button
          className={`view-btn ${viewMode === 'list' ? 'active' : ''}`}
          onClick={() => onViewModeChange('list')}
          title="리스트 보기"
        >
          <svg width="18" height="18" viewBox="0 0 24 24" fill="none">
            <path d="M8 6H21M8 12H21M8 18H21M3 6H3.01M3 12H3.01M3 18H3.01" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"/>
          </svg>
        </button>
        <button
          className={`view-btn ${viewMode === 'grid' ? 'active' : ''}`}
          onClick={() => onViewModeChange('grid')}
          title="그리드 보기"
        >
          <svg width="18" height="18" viewBox="0 0 24 24" fill="none">
            <rect x="3" y="3" width="7" height="7" rx="1" stroke="currentColor" strokeWidth="2"/>
            <rect x="14" y="3" width="7" height="7" rx="1" stroke="currentColor" strokeWidth="2"/>
            <rect x="3" y="14" width="7" height="7" rx="1" stroke="currentColor" strokeWidth="2"/>
            <rect x="14" y="14" width="7" height="7" rx="1" stroke="currentColor" strokeWidth="2"/>
          </svg>
        </button>
      </div>
    </div>
  )
}

export default FileListHeader

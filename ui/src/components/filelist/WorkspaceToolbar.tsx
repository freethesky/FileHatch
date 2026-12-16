interface WorkspaceToolbarProps {
  selectedCount: number
  isReadonly: boolean
  onRefresh: () => void
  onNewFolder: () => void
  onUpload: () => void
  onDelete: () => void
  onCopyLink?: () => void
  onMore?: () => void
}

function WorkspaceToolbar({
  selectedCount,
  isReadonly,
  onRefresh,
  onNewFolder,
  onUpload,
  onDelete,
  onCopyLink,
  onMore,
}: WorkspaceToolbarProps) {
  const hasSelection = selectedCount > 0
  const mutationsDisabled = isReadonly
  const copyLinkDisabled = !hasSelection || !onCopyLink
  const moreDisabled = !onMore

  return (
    <div className="workspace-toolbar" aria-label="파일 작업 도구 모음">
      <div className="workspace-toolbar-primary">
        <button className="workspace-toolbar-primary-button" onClick={onNewFolder} disabled={mutationsDisabled}>
          새로 만들기
        </button>
        <button className="workspace-toolbar-upload-button" onClick={onUpload} disabled={mutationsDisabled}>
          업로드
        </button>
      </div>
      <div className="workspace-toolbar-actions">
        <button className="workspace-toolbar-icon-button" onClick={onRefresh} aria-label="새로고침" title="새로고침">
          <svg aria-hidden="true" viewBox="0 0 24 24"><path d="M4 4v5h5M20 20v-5h-5M19 9a7 7 0 0 0-12-3L4 9m16 6-3 3a7 7 0 0 1-12-3" /></svg>
        </button>
        <button className="workspace-toolbar-icon-button" onClick={onNewFolder} disabled={mutationsDisabled} aria-label="새 폴더" title="새 폴더">
          <svg aria-hidden="true" viewBox="0 0 24 24"><path d="M3 6h7l2 2h9v10a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V6Zm9 6v5m-2.5-2.5h5" /></svg>
        </button>
        <button
          className="workspace-toolbar-icon-button"
          onClick={onCopyLink}
          disabled={copyLinkDisabled}
          aria-label="링크 복사"
          title={onCopyLink ? '링크 복사' : '선택한 항목의 링크 복사 기능은 현재 도구 모음에서 지원되지 않습니다.'}
        >
          <svg aria-hidden="true" viewBox="0 0 24 24"><path d="M10 13a5 5 0 0 0 7.1.1l2-2a5 5 0 0 0-7.1-7.1l-1.2 1.2M14 11a5 5 0 0 0-7.1-.1l-2 2A5 5 0 0 0 12 20l1.2-1.2" /></svg>
        </button>
        <button className="workspace-toolbar-icon-button workspace-toolbar-danger" onClick={onDelete} disabled={!hasSelection || mutationsDisabled} aria-label="삭제" title="삭제">
          <svg aria-hidden="true" viewBox="0 0 24 24"><path d="M4 7h16m-10 4v6m4-6v6M9 7l1-3h4l1 3m-9 0 1 13h10l1-13" /></svg>
        </button>
        <button
          className="workspace-toolbar-icon-button"
          onClick={onMore}
          disabled={moreDisabled}
          aria-label="더보기"
          title={onMore ? '더보기' : '추가 작업은 현재 도구 모음에서 지원되지 않습니다.'}
        >
          <svg aria-hidden="true" viewBox="0 0 24 24"><circle cx="5" cy="12" r="1" /><circle cx="12" cy="12" r="1" /><circle cx="19" cy="12" r="1" /></svg>
        </button>
        <button
          className="workspace-toolbar-icon-button"
          disabled
          aria-label="상세 패널 열기"
          title="상세 패널 기능은 다음 작업에서 제공됩니다."
          aria-describedby="workspace-toolbar-details-unavailable"
        >
          <svg aria-hidden="true" viewBox="0 0 24 24"><path d="M4 5h16v14H4zM9 5v14m3-9h4m-4 4h4" /></svg>
        </button>
        <span id="workspace-toolbar-details-unavailable" className="workspace-toolbar-sr-only">
          상세 패널 기능은 다음 작업에서 제공됩니다.
        </span>
      </div>
    </div>
  )
}

export default WorkspaceToolbar

// 파일 상세정보 패널의 이전 버전 목록과 복원 동작

import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { FileVersion, formatFileSize, listFileVersions, restoreFileVersion } from '../../api/files'
import { useToastStore } from '../../stores/toastStore'

interface FileVersionsSectionProps {
  filePath: string
}

function errorMessage(err: unknown): string {
  if (err instanceof Error && err.message) return err.message
  return '알 수 없는 오류'
}

function FileVersionsSection({ filePath }: FileVersionsSectionProps) {
  const queryClient = useQueryClient()
  const { showSuccess, showError } = useToastStore()
  const [confirmId, setConfirmId] = useState<string | null>(null)

  const { data: versions, isLoading, isError } = useQuery({
    queryKey: ['fileVersions', filePath],
    queryFn: () => listFileVersions(filePath),
    enabled: !!filePath,
    staleTime: 30000,
    retry: 1,
  })

  const restore = useMutation({
    mutationFn: (id: string) => restoreFileVersion(filePath, id),
    onSuccess: () => {
      setConfirmId(null)
      showSuccess('선택한 버전으로 복원했습니다. 복원 전 내용은 새 버전으로 보관됩니다.')
      queryClient.invalidateQueries({ queryKey: ['fileVersions', filePath] })
      queryClient.invalidateQueries({ queryKey: ['fileActivity', filePath] })
      queryClient.invalidateQueries({ queryKey: ['files'] })
    },
    onError: (err) => {
      setConfirmId(null)
      showError(`버전 복원에 실패했습니다: ${errorMessage(err)}`)
    },
  })

  return (
    <section className="details-versions" aria-label="이전 버전">
      <div className="versions-header">
        <span className="metadata-label">이전 버전</span>
        {versions && versions.length > 0 && (
          <span className="versions-count">{versions.length}개</span>
        )}
      </div>

      {isLoading ? (
        <p className="versions-empty">불러오는 중...</p>
      ) : isError ? (
        <p className="versions-empty">버전 목록을 불러오지 못했습니다.</p>
      ) : !versions || versions.length === 0 ? (
        <p className="versions-empty">보관된 이전 버전이 없습니다.</p>
      ) : (
        <ul className="versions-list">
          {versions.map((version: FileVersion) => {
            const confirming = confirmId === version.id
            const pending = restore.isPending && restore.variables === version.id
            return (
              <li key={version.id} className="version-item">
                <div className="version-meta">
                  <span className="version-time">{new Date(version.createdAt).toLocaleString('ko-KR')}</span>
                  <span className="version-size">{formatFileSize(version.size)}</span>
                </div>
                {confirming ? (
                  <div className="version-confirm" role="group" aria-label="복원 확인">
                    <button
                      type="button"
                      className="version-btn primary"
                      onClick={() => restore.mutate(version.id)}
                      disabled={restore.isPending}
                      autoFocus
                    >
                      {pending ? '복원 중...' : '복원 확인'}
                    </button>
                    <button
                      type="button"
                      className="version-btn"
                      onClick={() => setConfirmId(null)}
                      disabled={restore.isPending}
                    >
                      취소
                    </button>
                  </div>
                ) : (
                  <button
                    type="button"
                    className="version-btn"
                    onClick={() => setConfirmId(version.id)}
                    disabled={restore.isPending}
                    aria-label={`${new Date(version.createdAt).toLocaleString('ko-KR')} 버전으로 복원`}
                  >
                    복원
                  </button>
                )}
              </li>
            )
          })}
        </ul>
      )}
    </section>
  )
}

export default FileVersionsSection

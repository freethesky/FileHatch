import { formatFileSize, type ListFilesResponse } from '../../api/files'
import type { SharedFolderWithPermission } from '../../api/sharedFolders'
import { buildPathBreadcrumbs } from './pathBreadcrumbs'

interface FolderContextProps {
  currentPath: string
  listResponse?: Pick<ListFilesResponse, 'path' | 'total' | 'totalSize'>
  sharedFolders: SharedFolderWithPermission[]
}

const SPECIAL_VIEW_DESCRIPTIONS: Record<string, string> = {
  '/shared-with-me': '다른 사용자가 나에게 공유한 파일과 폴더입니다.',
  '/shared-by-me': '내가 다른 사용자에게 공유한 파일과 폴더입니다.',
  '/link-shares': '링크로 공유 중인 파일과 폴더입니다.',
}

function FolderContext({ currentPath, listResponse, sharedFolders }: FolderContextProps) {
  const breadcrumbs = buildPathBreadcrumbs(currentPath, sharedFolders)
  const displayName = breadcrumbs[breadcrumbs.length - 1]?.label ?? '내 파일'
  const pathParts = currentPath.split('/').filter(Boolean)
  const sharedFolder = pathParts[0] === 'shared' && pathParts[1]
    ? sharedFolders.find((folder) => folder.name === pathParts[1])
    : undefined
  const specialDescription = SPECIAL_VIEW_DESCRIPTIONS[currentPath]

  return (
    <section className="folder-context" aria-labelledby="folder-context-title">
      <div className="folder-context-copy">
        <h1 id="folder-context-title">{displayName}</h1>
        {sharedFolder?.description ? <p>{sharedFolder.description}</p> : null}
        {specialDescription ? <p>{specialDescription}</p> : null}
      </div>
      {listResponse || typeof sharedFolder?.memberCount === 'number' ? (
        <div className="folder-context-meta">
          {listResponse ? (
            <div className="folder-context-summary" aria-label="폴더 요약">
              <span>{listResponse.total}개 항목 · {formatFileSize(listResponse.totalSize)}</span>
            </div>
          ) : null}
          {typeof sharedFolder?.memberCount === 'number' ? <span className="folder-context-members">회원 {sharedFolder.memberCount}명</span> : null}
        </div>
      ) : null}
    </section>
  )
}

export default FolderContext

import type { SharedFolderWithPermission } from '../../api/sharedFolders'

export interface PathBreadcrumb {
  label: string
  path: string
  navigable?: boolean
}

const SPECIAL_PATH_LABELS: Record<string, string> = {
  '/shared-with-me': '나에게 공유됨',
  '/shared-by-me': '내가 공유함',
  '/link-shares': '링크 공유',
}

const ROOT_LABELS: Record<string, string> = {
  home: '내 파일',
  shared: '공유 드라이브',
  external: '외부 스토리지',
}

export function buildPathBreadcrumbs(
  currentPath: string,
  sharedFolders: SharedFolderWithPermission[],
): PathBreadcrumb[] {
  const specialLabel = SPECIAL_PATH_LABELS[currentPath]
  if (specialLabel) return [{ label: specialLabel, path: currentPath }]

  const segments = currentPath.split('/').filter(Boolean)
  if (segments.length === 0) return [{ label: '내 파일', path: '/home' }]

  return segments.map((segment, index) => {
    const path = `/${segments.slice(0, index + 1).join('/')}`
    const rootLabel = index === 0 ? ROOT_LABELS[segment] : undefined
    const sharedFolder = index === 1 && segments[0] === 'shared'
      ? sharedFolders.find((folder) => folder.name === segment)
      : undefined

    return {
      label: rootLabel ?? sharedFolder?.name ?? segment,
      path,
      ...(index === 0 && segment === 'shared' ? { navigable: false } : {}),
    }
  })
}

import { fireEvent, render, screen } from '@testing-library/react'
import { createElement } from 'react'
import { describe, expect, it } from 'vitest'
import { vi } from 'vitest'
import FileListHeader from '../FileListHeader'
import { buildPathBreadcrumbs } from '../pathBreadcrumbs'

describe('buildPathBreadcrumbs', () => {
  it('내 파일의 중첩 경로를 누적 탐색 경로와 함께 만든다', () => {
    expect(buildPathBreadcrumbs('/home/프로젝트/디자인', [])).toEqual([
      { label: '내 파일', path: '/home' },
      { label: '프로젝트', path: '/home/프로젝트' },
      { label: '디자인', path: '/home/프로젝트/디자인' },
    ])
  })

  it('공유·외부·특수 공유 경로를 기존 정보만으로 표시한다', () => {
    const sharedFolders = [{
      id: 'team',
      name: '디자인 팀',
      description: '팀 자료',
      storageQuota: 0,
      createdBy: 'admin',
      createdAt: '2026-01-01',
      updatedAt: '2026-01-01',
      isActive: true,
      permissionLevel: 2,
    }]

    expect(buildPathBreadcrumbs('/shared/디자인 팀/시안', sharedFolders)).toEqual([
      { label: '공유 드라이브', path: '/shared', navigable: false },
      { label: '디자인 팀', path: '/shared/디자인 팀' },
      { label: '시안', path: '/shared/디자인 팀/시안' },
    ])
    expect(buildPathBreadcrumbs('/external/nas/백업', sharedFolders)).toEqual([
      { label: '외부 스토리지', path: '/external' },
      { label: 'nas', path: '/external/nas' },
      { label: '백업', path: '/external/nas/백업' },
    ])
    expect(buildPathBreadcrumbs('/shared-with-me', sharedFolders)).toEqual([
      { label: '나에게 공유됨', path: '/shared-with-me' },
    ])
  })

  it('공유 드라이브 최상위 단계는 소비자에서 이동 불가로 렌더한다', () => {
    const onNavigate = vi.fn()
    render(createElement(FileListHeader, {
        currentPath: '/shared/디자인 팀/시안',
        viewMode: 'list',
        groupBy: 'folders_first',
        canGoBack: true,
        onGoBack: vi.fn(),
        onNavigate,
        onViewModeChange: vi.fn(),
        onGroupByChange: vi.fn(),
        sharedFolders: [{
          id: 'team',
          name: '디자인 팀',
          description: '팀 자료',
          storageQuota: 0,
          createdBy: 'admin',
          createdAt: '2026-01-01',
          updatedAt: '2026-01-01',
          isActive: true,
          permissionLevel: 2,
        }],
        localSearchQuery: '',
        onLocalSearchChange: vi.fn(),
        isSearching: false,
      }))

    const sharedRoot = screen.getByRole('button', { name: '공유 드라이브' })
    fireEvent.click(sharedRoot)

    expect(sharedRoot).toBeDisabled()
    expect(onNavigate).not.toHaveBeenCalled()
  })
})

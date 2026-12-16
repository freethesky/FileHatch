import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import FolderContext from '../FolderContext'

const sharedFolders = [{
  id: 'design',
  name: '디자인 팀',
  description: '브랜드와 제품 시안을 함께 관리합니다.',
  storageQuota: 0,
  createdBy: 'admin',
  createdAt: '2026-01-01',
  updatedAt: '2026-01-01',
  isActive: true,
  memberCount: 4,
  permissionLevel: 2,
}]

describe('FolderContext', () => {
  it('일반 폴더의 현재 이름과 목록 요약을 표시한다', () => {
    render(
      <FolderContext
        currentPath="/home/프로젝트"
        listResponse={{ path: '/home/프로젝트', total: 3, totalSize: 1536 }}
        sharedFolders={[]}
      />,
    )

    expect(screen.getByRole('heading', { name: '프로젝트' })).toBeInTheDocument()
    expect(screen.getByText('3개 항목 · 1.5 KB')).toBeInTheDocument()
  })

  it('공유 드라이브의 기존 설명과 회원 수만 표시한다', () => {
    render(
      <FolderContext
        currentPath="/shared/디자인 팀"
        listResponse={{ path: '/shared/디자인 팀', total: 1, totalSize: 0 }}
        sharedFolders={sharedFolders}
      />,
    )

    expect(screen.getByText('브랜드와 제품 시안을 함께 관리합니다.')).toBeInTheDocument()
    expect(screen.getByText('회원 4명')).toBeInTheDocument()
  })

  it('특수 공유 화면에 고정된 설명을 표시한다', () => {
    render(
      <FolderContext
        currentPath="/shared-with-me"
        listResponse={{ path: '/shared-with-me', total: 2, totalSize: 12 }}
        sharedFolders={[]}
      />,
    )

    expect(screen.getByText('다른 사용자가 나에게 공유한 파일과 폴더입니다.')).toBeInTheDocument()
  })

  it('목록 응답이 없으면 추정한 항목 수와 크기를 표시하지 않는다', () => {
    render(
      <FolderContext
        currentPath="/shared-with-me"
        sharedFolders={[]}
      />,
    )

    expect(screen.getByText('다른 사용자가 나에게 공유한 파일과 폴더입니다.')).toBeInTheDocument()
    expect(screen.queryByLabelText('폴더 요약')).not.toBeInTheDocument()
    expect(screen.queryByText('0개 항목 · 0 B')).not.toBeInTheDocument()
  })

  it('목록 응답이 없어도 알려진 공유 폴더의 설명과 회원 수는 유지한다', () => {
    render(
      <FolderContext
        currentPath="/shared/디자인 팀"
        sharedFolders={sharedFolders}
      />,
    )

    expect(screen.getByText('브랜드와 제품 시안을 함께 관리합니다.')).toBeInTheDocument()
    expect(screen.getByText('회원 4명')).toBeInTheDocument()
    expect(screen.queryByLabelText('폴더 요약')).not.toBeInTheDocument()
    expect(screen.queryByText('0개 항목 · 0 B')).not.toBeInTheDocument()
  })
})

import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { useAuthStore } from '../../stores/authStore'
import Header from '../Header'

vi.mock('../../hooks/useSharedFolders', () => ({
  useSharedFolders: () => ({ sharedFolders: [] }),
}))

vi.mock('../../contexts/ThemeContext', () => ({
  useTheme: () => ({ theme: 'light', setTheme: vi.fn() }),
}))

vi.mock('../NotificationBell', () => ({
  NotificationBell: () => <button aria-label="알림" />,
}))

vi.mock('../SearchModal', () => ({
  default: () => null,
}))

describe('Header breadcrumb', () => {
  beforeEach(() => {
    useAuthStore.setState({
      user: null,
      token: null,
    })
  })

  it('깊은 경로는 현재 폴더와 직전 두 상위 폴더만 표시한다', () => {
    render(
      <Header
        currentPath="/home/첫번째/두번째/세번째/현재폴더"
        onProfileClick={vi.fn()}
      />,
    )

    const breadcrumb = screen.getByRole('navigation', { name: '현재 폴더 경로' })

    expect(breadcrumb).toHaveTextContent('두번째')
    expect(breadcrumb).toHaveTextContent('세번째')
    expect(breadcrumb).toHaveTextContent('현재폴더')
    expect(breadcrumb).not.toHaveTextContent('내 파일')
    expect(breadcrumb).not.toHaveTextContent('첫번째')
    expect(breadcrumb).toHaveTextContent('…')
  })

  it('긴 폴더명의 전체 값과 경로를 title에 보존하고 클릭 시 해당 경로로 이동한다', async () => {
    const onNavigate = vi.fn()
    const user = userEvent.setup()
    const longFolderName = '분기별-정산자료-원본과-검토완료본을-모두-보관하는-폴더'

    render(
      <Header
        currentPath={`/home/상위/${longFolderName}`}
        onProfileClick={vi.fn()}
        onNavigate={onNavigate}
      />,
    )

    const currentFolder = screen.getByRole('button', { name: `${longFolderName} 폴더로 이동` })
    expect(currentFolder).toHaveAttribute('title', `${longFolderName} 폴더로 이동 (/home/상위/${longFolderName})`)

    await user.click(screen.getByRole('button', { name: '상위 폴더로 이동' }))
    expect(onNavigate).toHaveBeenCalledWith('/home/상위')
  })
})

import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useAuthStore } from '../../stores/authStore'
import AdminSettings from '../AdminSettings'

const adminUser = {
  id: 'admin-id',
  username: 'admin',
  provider: 'local',
  isAdmin: true,
  isActive: true,
  hasSmb: false,
  has2fa: false,
  setupCompleted: true,
  storageQuota: 0,
  storageUsed: 0,
  createdAt: '2026-08-06T00:00:00Z',
}

describe('AdminSettings 비밀번호 정책', () => {
  beforeEach(() => {
    useAuthStore.setState({ token: 'test-token', user: adminUser })
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
      ok: true,
      json: async () => ({ settings: [] }),
    }))
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('필수 문자 종류를 클릭하면 최소 문자 종류 수를 선택 개수로 동기화한다', async () => {
    const user = userEvent.setup()
    render(<AdminSettings />)

    await screen.findByRole('heading', { name: '비밀번호 정책' })
    await user.click(screen.getByRole('checkbox', { name: '대문자 필수' }))
    expect(screen.getByRole('radio', { name: '1종' })).toHaveAttribute('aria-checked', 'true')

    await user.click(screen.getByRole('checkbox', { name: '소문자 필수' }))
    await user.click(screen.getByRole('checkbox', { name: '숫자 필수' }))
    expect(screen.getByRole('radio', { name: '3종' })).toHaveAttribute('aria-checked', 'true')

    await user.click(screen.getByRole('checkbox', { name: '소문자 필수' }))
    expect(screen.getByRole('radio', { name: '2종' })).toHaveAttribute('aria-checked', 'true')
  })

  it('최소 문자 종류 수를 버튼으로 직접 선택할 수 있다', async () => {
    const user = userEvent.setup()
    render(<AdminSettings />)

    await screen.findByRole('heading', { name: '비밀번호 정책' })
    await user.click(screen.getByRole('radio', { name: '4종' }))

    expect(screen.getByRole('radio', { name: '4종' })).toHaveAttribute('aria-checked', 'true')
  })

  it('탭을 전환해도 해당 설정 섹션과 하단 저장 액션 바를 유지한다', async () => {
    const user = userEvent.setup()
    render(<AdminSettings />)

    await screen.findByRole('tablist', { name: '시스템 설정 분류' })
    expect(screen.getByRole('tab', { name: '인증 및 비밀번호' })).toHaveAttribute('aria-selected', 'true')
    expect(screen.getByRole('heading', { name: '비밀번호 정책' })).toBeInTheDocument()

    await user.click(screen.getByRole('tab', { name: '파일 및 저장소' }))
    expect(screen.getByRole('tab', { name: '파일 및 저장소' })).toHaveAttribute('aria-selected', 'true')
    expect(screen.getByRole('heading', { name: '휴지통 설정' })).toBeInTheDocument()
    expect(screen.getByRole('heading', { name: '저장소 설정' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '설정 저장' })).toBeInTheDocument()

    await user.click(screen.getByRole('tab', { name: '웹 보안' }))
    expect(screen.getByRole('heading', { name: 'Rate Limiting' })).toBeInTheDocument()
    expect(screen.getByRole('heading', { name: '보안 헤더' })).toBeInTheDocument()

    await user.click(screen.getByRole('tab', { name: '네트워크 공유' }))
    expect(screen.getByRole('heading', { name: 'SMB/CIFS 설정' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '변경 취소' })).toBeInTheDocument()
  })

  it('각 탭에 추가된 8개 시스템 설정 필드를 렌더링하고 기본값을 표시한다', async () => {
    const user = userEvent.setup()
    render(<AdminSettings />)

    await screen.findByRole('tablist', { name: '시스템 설정 분류' })

    // 인증 및 비밀번호 탭
    const auditRetentionInput = screen.getByLabelText('감사 로그 보관 기간')
    expect(auditRetentionInput).toHaveValue(365)
    expect(auditRetentionInput).toHaveAttribute('min', '1')
    expect(auditRetentionInput).toHaveAttribute('max', '3650')

    // 파일 및 저장소 탭
    await user.click(screen.getByRole('tab', { name: '파일 및 저장소' }))
    const thumbCacheInput = screen.getByLabelText('썸네일 캐시 크기')
    expect(thumbCacheInput).toHaveValue(500)
    expect(thumbCacheInput).toHaveAttribute('min', '50')
    expect(thumbCacheInput).toHaveAttribute('max', '10240')
    expect(screen.getByLabelText('OnlyOffice 외부 접속 URL')).toHaveAttribute('placeholder', 'https://office.example.com')
    expect(screen.getByLabelText('FileHatch에서 접속할 OnlyOffice URL')).toHaveAttribute('type', 'url')
    expect(screen.getByLabelText('OnlyOffice에서 접속할 FileHatch URL')).toHaveAttribute('placeholder', 'https://files.example.com')

    // 웹 보안 탭
    await user.click(screen.getByRole('tab', { name: '웹 보안' }))
    expect(screen.getByLabelText('외부 접속 URL')).toHaveAttribute('placeholder', 'https://vault.example.com')
    expect(screen.getByLabelText('CORS 허용 오리진')).toHaveAttribute('placeholder', 'https://vault.example.com')
    expect(screen.getByLabelText('WebSocket 허용 오리진')).toHaveAttribute('placeholder', 'https://vault.example.com')
    expect(screen.getByLabelText('로그 레벨')).toHaveValue('info')

    // 네트워크 공유 탭
    await user.click(screen.getByRole('tab', { name: '네트워크 공유' }))
    const smbWorkgroupInput = screen.getByLabelText('SMB 워크그룹')
    expect(smbWorkgroupInput).toHaveValue('WORKGROUP')
    expect(smbWorkgroupInput).toHaveAttribute('maxlength', '15')
  })
})

import { useState, useEffect } from 'react'
import { useAuthStore } from '../stores/authStore'
import { useToastStore } from '../stores/toastStore'
import './AdminSettings.css'

const API_BASE = '/api'

interface SystemSettings {
  trash_retention_days: string
  default_storage_quota: string
  max_file_size: string
  session_timeout_hours: string
  password_min_length: string
  password_max_length: string
  password_required_uppercase: string
  password_required_lowercase: string
  password_required_number: string
  password_required_special: string
  password_min_character_types: string
  // Security Settings
  rate_limit_enabled: string
  rate_limit_rps: string
  security_headers_enabled: string
  xss_protection_enabled: string
  hsts_enabled: string
  csp_enabled: string
  x_frame_options: string
  // SMB Settings
  smb_enabled: string
  smb_workgroup: string
  // Storage & Office Settings
  thumbnail_cache_size_mb: string
  onlyoffice_enabled: string
  onlyoffice_mode: string
  onlyoffice_internal_url: string
  onlyoffice_callback_base_url: string
  onlyoffice_public_url: string
  onlyoffice_lang: string
  onlyoffice_autosave: string
  onlyoffice_forcesave: string
  onlyoffice_coediting_mode: string
  rhwp_enabled: string
  rhwp_studio_url: string
  // Audit Settings
  audit_log_retention_days: string
  // Web & Logging Settings
  external_url: string
  cors_allowed_origins: string
  allowed_origins: string
  log_level: string
  [key: string]: string
}

const PASSWORD_CHARACTER_TYPE_OPTIONS = [
  { key: 'password_required_uppercase', label: '대문자' },
  { key: 'password_required_lowercase', label: '소문자' },
  { key: 'password_required_number', label: '숫자' },
  { key: 'password_required_special', label: '특수문자' },
] as const

type SettingsTab = 'auth' | 'storage' | 'security' | 'network'

const SETTINGS_TABS: { id: SettingsTab; label: string }[] = [
  { id: 'auth', label: '인증 및 비밀번호' },
  { id: 'storage', label: '파일 및 저장소' },
  { id: 'security', label: '웹 보안' },
  { id: 'network', label: '네트워크 공유' },
]

function AdminSettings() {
  const { user: currentUser, token } = useAuthStore()
  const { showSuccess, showError } = useToastStore()
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  const [activeTab, setActiveTab] = useState<SettingsTab>('auth')

  const [settings, setSettings] = useState<SystemSettings>({
    trash_retention_days: '30',
    default_storage_quota: '10737418240',
    max_file_size: '10737418240',
    session_timeout_hours: '24',
    password_min_length: '8',
    password_max_length: '72',
    password_required_uppercase: 'false',
    password_required_lowercase: 'false',
    password_required_number: 'false',
    password_required_special: 'false',
    password_min_character_types: '3',
    // Security Settings
    rate_limit_enabled: 'true',
    rate_limit_rps: '100',
    security_headers_enabled: 'true',
    xss_protection_enabled: 'true',
    hsts_enabled: 'true',
    csp_enabled: 'true',
    x_frame_options: 'SAMEORIGIN',
    // SMB Settings
    smb_enabled: 'true',
    smb_workgroup: 'WORKGROUP',
    // Storage & Office Settings
    thumbnail_cache_size_mb: '500',
    onlyoffice_enabled: 'true',
    onlyoffice_mode: 'docker',
    onlyoffice_public_url: '',
    onlyoffice_internal_url: 'http://onlyoffice',
    onlyoffice_callback_base_url: 'http://api:8080',
    onlyoffice_lang: 'ko',
    onlyoffice_autosave: 'true',
    onlyoffice_forcesave: 'true',
    onlyoffice_coediting_mode: 'strict',
    rhwp_enabled: 'true',
    rhwp_studio_url: '/rhwp/',
    // Audit Settings
    audit_log_retention_days: '365',
    // Web & Logging Settings
    external_url: '',
    cors_allowed_origins: '',
    allowed_origins: '',
    log_level: 'info'
  })
  const [initialSettings, setInitialSettings] = useState<SystemSettings | null>(null)
  const [onlyOfficeStatus, setOnlyOfficeStatus] = useState<{ checked: boolean; checking: boolean; available: boolean }>({
    checked: false,
    checking: false,
    available: false,
  })
  const hasUnsavedChanges = initialSettings !== null && JSON.stringify(settings) !== JSON.stringify(initialSettings)

  const handleCheckOnlyOffice = async () => {
    setOnlyOfficeStatus((prev) => ({ ...prev, checking: true }))
    try {
      const res = await fetch(`${API_BASE}/onlyoffice/settings`)
      if (res.ok) {
        const data = await res.json()
        setOnlyOfficeStatus({ checked: true, checking: false, available: Boolean(data.available) })
      } else {
        setOnlyOfficeStatus({ checked: true, checking: false, available: false })
      }
    } catch {
      setOnlyOfficeStatus({ checked: true, checking: false, available: false })
    }
  }

  // Convert bytes to GB for display
  const bytesToGB = (bytes: string) => {
    const num = parseInt(bytes, 10)
    return isNaN(num) ? 10 : Math.round(num / (1024 * 1024 * 1024))
  }

  // Convert GB to bytes for saving
  const gbToBytes = (gb: number) => {
    return (gb * 1024 * 1024 * 1024).toString()
  }

  // Load settings on mount
  useEffect(() => {
    const loadSettings = async () => {
      try {
        const response = await fetch(`${API_BASE}/admin/settings`, {
          headers: { Authorization: `Bearer ${token}` }
        })
        if (!response.ok) {
          throw new Error('Failed to fetch settings')
        }
        const data = await response.json()
        const loadedSettings: SystemSettings = {
          trash_retention_days: '30',
          default_storage_quota: '10737418240',
          max_file_size: '10737418240',
          session_timeout_hours: '24',
          password_min_length: '8',
          password_max_length: '72',
          password_required_uppercase: 'false',
          password_required_lowercase: 'false',
          password_required_number: 'false',
          password_required_special: 'false',
          password_min_character_types: '3',
          // Security Settings
          rate_limit_enabled: 'true',
          rate_limit_rps: '100',
          security_headers_enabled: 'true',
          xss_protection_enabled: 'true',
          hsts_enabled: 'true',
          csp_enabled: 'true',
          x_frame_options: 'SAMEORIGIN',
          // SMB Settings
          smb_enabled: 'true',
          smb_workgroup: 'WORKGROUP',
          // Storage & Office Settings
          thumbnail_cache_size_mb: '500',
          onlyoffice_enabled: 'true',
          onlyoffice_mode: 'docker',
          onlyoffice_public_url: '',
          onlyoffice_internal_url: 'http://onlyoffice',
          onlyoffice_callback_base_url: 'http://api:8080',
          onlyoffice_lang: 'ko',
          onlyoffice_autosave: 'true',
          onlyoffice_forcesave: 'true',
          onlyoffice_coediting_mode: 'strict',
          rhwp_enabled: 'true',
          rhwp_studio_url: '/rhwp/',
          // Audit Settings
          audit_log_retention_days: '365',
          // Web & Logging Settings
          external_url: '',
          cors_allowed_origins: '',
          allowed_origins: '',
          log_level: 'info'
        }
        data.settings?.forEach((s: { key: string; value: string }) => {
          if (s.key in loadedSettings) {
            loadedSettings[s.key] = s.value
          }
        })
        setSettings(loadedSettings)
        setInitialSettings(loadedSettings)
      } catch (error) {
        console.error('Failed to load settings:', error)
        showError('설정을 불러오는데 실패했습니다.')
      } finally {
        setLoading(false)
      }
    }

    if (currentUser?.isAdmin) {
      loadSettings()
    } else {
      setLoading(false)
    }
  }, [currentUser?.isAdmin, token])

  const handleRequiredCharacterTypeChange = (
    key: typeof PASSWORD_CHARACTER_TYPE_OPTIONS[number]['key'],
    checked: boolean,
  ) => {
    setSettings((current) => {
      const next = { ...current, [key]: checked ? 'true' : 'false' }
      const requiredCount = PASSWORD_CHARACTER_TYPE_OPTIONS.reduce(
        (count, option) => count + (next[option.key] === 'true' ? 1 : 0),
        0,
      )
      return { ...next, password_min_character_types: String(requiredCount) }
    })
  }

  const handleSave = async () => {
    const minLength = Number(settings.password_min_length)
    const maxLength = Number(settings.password_max_length)
    const minTypes = Number(settings.password_min_character_types)
    if (minLength < 8 || maxLength > 72 || minLength > maxLength || minTypes < 0 || minTypes > 4) {
      showError('비밀번호 정책 범위와 최소·최대 길이를 확인해주세요.')
      return
    }
    const hasRequiredType = [
      settings.password_required_uppercase,
      settings.password_required_lowercase,
      settings.password_required_number,
      settings.password_required_special,
    ].includes('true')
    if (!hasRequiredType && minTypes === 0 && !window.confirm('문자 종류 제한을 모두 해제하면 매우 약한 비밀번호가 허용됩니다. 계속 저장할까요?')) {
      return
    }
    setSaving(true)
    try {
      const response = await fetch(`${API_BASE}/admin/settings`, {
        method: 'PUT',
        headers: {
          'Content-Type': 'application/json',
          Authorization: `Bearer ${token}`
        },
        body: JSON.stringify({ settings })
      })
      if (!response.ok) {
        throw new Error('Failed to save settings')
      }
      setInitialSettings(settings)
      showSuccess('설정이 저장되었습니다.')
    } catch (error) {
      console.error('Failed to save settings:', error)
      showError('설정 저장에 실패했습니다.')
    } finally {
      setSaving(false)
    }
  }

  const handleReset = () => {
    if (initialSettings) {
      setSettings(initialSettings)
    }
  }

  if (!currentUser?.isAdmin) {
    return (
      <div className="as-container">
        <div className="as-access-denied">
          <div className="as-denied-icon">
            <svg width="48" height="48" viewBox="0 0 24 24" fill="none">
              <path d="M12 22C12 22 20 18 20 12V5L12 2L4 5V12C4 18 12 22 12 22Z" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"/>
              <path d="M12 8V12" stroke="currentColor" strokeWidth="2" strokeLinecap="round"/>
              <circle cx="12" cy="16" r="1" fill="currentColor"/>
            </svg>
          </div>
          <h2>접근 권한이 없습니다</h2>
          <p>이 페이지는 관리자만 접근할 수 있습니다.</p>
        </div>
      </div>
    )
  }

  if (loading) {
    return (
      <div className="as-container">
        <div className="as-loading">
          <div className="as-loading-spinner"></div>
          <span>설정을 불러오는 중...</span>
        </div>
      </div>
    )
  }

  return (
    <div className="as-container">
      {/* Header */}
      <div className="as-header">
        <div className="as-header-icon">
          <svg width="28" height="28" viewBox="0 0 24 24" fill="none">
            <circle cx="12" cy="12" r="3" stroke="currentColor" strokeWidth="2"/>
            <path d="M12 1V4M12 20V23M4.22 4.22L6.34 6.34M17.66 17.66L19.78 19.78M1 12H4M20 12H23M4.22 19.78L6.34 17.66M17.66 6.34L19.78 4.22" stroke="currentColor" strokeWidth="2" strokeLinecap="round"/>
          </svg>
        </div>
        <div className="as-header-text">
          <h1>시스템 설정</h1>
          <p>FileHatch 시스템 설정을 관리합니다.</p>
        </div>
        {hasUnsavedChanges && (
          <div className="as-unsaved-badge" role="status" aria-live="polite">
            <span className="as-unsaved-dot" aria-hidden="true" />
            저장하지 않은 변경사항
          </div>
        )}
      </div>

      {/* Settings Content */}
      <div className="as-content">
        <div className="as-tabs" role="tablist" aria-label="시스템 설정 분류">
          {SETTINGS_TABS.map((tab) => (
            <button
              key={tab.id}
              id={`as-tab-${tab.id}`}
              type="button"
              role="tab"
              aria-selected={activeTab === tab.id}
              aria-controls={`as-panel-${tab.id}`}
              className={`as-tab${activeTab === tab.id ? ' active' : ''}`}
              onClick={() => setActiveTab(tab.id)}
            >
              {tab.label}
            </button>
          ))}
        </div>

        {activeTab === 'auth' && (
          <div className="as-tab-panel" role="tabpanel" id="as-panel-auth" aria-labelledby="as-tab-auth">
        <div className="as-section">
          <div className="as-section-header">
            <div className="as-section-icon security" aria-hidden="true">●</div>
            <div className="as-section-title">
              <h3>비밀번호 정책</h3>
              <p>새로 생성하거나 변경하는 웹 로그인 비밀번호에 적용됩니다.</p>
            </div>
          </div>
          <div className="as-section-content">
            <div className="as-setting-row">
              <div className="as-setting-info">
                <label htmlFor="password-min-length">길이 범위</label>
                <span className="as-setting-desc">UTF-8 기준 72바이트 상한도 서버에서 검사합니다.</span>
              </div>
              <div className="as-password-lengths">
                <label className="as-password-length-field" htmlFor="password-min-length">
                  <span>최소</span>
                  <span className="as-setting-input-group">
                    <input id="password-min-length" type="number" min="8" max="64" step="1" value={settings.password_min_length} onChange={(event) => setSettings((current) => ({ ...current, password_min_length: event.target.value }))} />
                    <span className="as-input-unit">자</span>
                  </span>
                </label>
                <span className="as-password-length-separator" aria-hidden="true">~</span>
                <label className="as-password-length-field">
                  <span>최대</span>
                  <span className="as-setting-input-group">
                    <input aria-label="비밀번호 최대 길이" type="number" min="8" max="72" step="1" value={settings.password_max_length} onChange={(event) => setSettings((current) => ({ ...current, password_max_length: event.target.value }))} />
                    <span className="as-input-unit">자</span>
                  </span>
                </label>
              </div>
            </div>
            <div className="as-divider"></div>
            <div className="as-policy-checks" role="group" aria-label="필수 문자 종류">
              {PASSWORD_CHARACTER_TYPE_OPTIONS.map(({ key, label }) => (
                <label key={key} className={`as-policy-check${settings[key] === 'true' ? ' active' : ''}`}>
                  <input type="checkbox" checked={settings[key] === 'true'} onChange={(event) => handleRequiredCharacterTypeChange(key, event.target.checked)} />
                  <span>{label} 필수</span>
                </label>
              ))}
            </div>
            <div className="as-divider"></div>
            <div className="as-setting-row">
              <div className="as-setting-info">
                <span id="password-min-types-label" className="as-setting-label">최소 문자 종류 수</span>
                <span className="as-setting-desc">대문자·소문자·숫자·특수문자 중 충족할 종류 수입니다. 필수 항목을 클릭하면 선택 개수로 자동 조정됩니다.</span>
              </div>
              <div className="as-character-type-count" role="radiogroup" aria-labelledby="password-min-types-label">
                {[0, 1, 2, 3, 4].map((count) => (
                  <button
                    key={count}
                    type="button"
                    role="radio"
                    aria-checked={settings.password_min_character_types === String(count)}
                    className={settings.password_min_character_types === String(count) ? 'active' : ''}
                    onClick={() => setSettings((current) => ({ ...current, password_min_character_types: String(count) }))}
                  >
                    {count}종
                  </button>
                ))}
              </div>
            </div>
            <p className="as-policy-note">정책 변경은 기존 비밀번호 해시에는 소급 적용되지 않습니다.</p>
          </div>
        </div>

        {/* Security Settings */}
        <div className="as-section">
          <div className="as-section-header">
            <div className="as-section-icon security">
              <svg width="22" height="22" viewBox="0 0 24 24" fill="none">
                <path d="M12 22C12 22 20 18 20 12V5L12 2L4 5V12C4 18 12 22 12 22Z" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"/>
                <path d="M9 12L11 14L15 10" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"/>
              </svg>
            </div>
            <div className="as-section-title">
              <h3>보안 설정</h3>
              <p>인증 및 보안 관련 설정을 관리합니다.</p>
            </div>
          </div>
          <div className="as-section-content">
            <div className="as-setting-row">
              <div className="as-setting-info">
                <label>세션 만료 시간</label>
                <span className="as-setting-desc">로그인 세션이 유지되는 시간입니다. (최대 30일)</span>
              </div>
              <div className="as-setting-input-group">
                <input
                  type="number"
                  value={settings.session_timeout_hours}
                  onChange={(e) => setSettings({ ...settings, session_timeout_hours: e.target.value })}
                  min="1"
                  max="720"
                />
                <span className="as-input-unit">시간</span>
              </div>
            </div>
            <div className="as-divider"></div>
            <div className="as-setting-row">
              <div className="as-setting-info">
                <label htmlFor="audit-log-retention-days">감사 로그 보관 기간</label>
                <span className="as-setting-desc">감사 로그를 보관하는 일수입니다. (1~3650일)</span>
              </div>
              <div className="as-setting-input-group">
                <input
                  id="audit-log-retention-days"
                  type="number"
                  value={settings.audit_log_retention_days}
                  onChange={(e) => setSettings({ ...settings, audit_log_retention_days: e.target.value })}
                  min="1"
                  max="3650"
                />
                <span className="as-input-unit">일</span>
              </div>
            </div>
          </div>
        </div>
          </div>
        )}

        {activeTab === 'storage' && (
          <div className="as-tab-panel" role="tabpanel" id="as-panel-storage" aria-labelledby="as-tab-storage">
        {/* Trash Settings */}
        <div className="as-section">
          <div className="as-section-header">
            <div className="as-section-icon trash">
              <svg width="22" height="22" viewBox="0 0 24 24" fill="none">
                <path d="M3 6H5H21" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"/>
                <path d="M8 6V4C8 3.46957 8.21071 2.96086 8.58579 2.58579C8.96086 2.21071 9.46957 2 10 2H14C14.5304 2 15.0391 2.21071 15.4142 2.58579C15.7893 2.96086 16 3.46957 16 4V6M19 6V20C19 20.5304 18.7893 21.0391 18.4142 21.4142C18.0391 21.7893 17.5304 22 17 22H7C6.46957 22 5.96086 21.7893 5.58579 21.4142C5.21071 21.0391 5 20.5304 5 20V6H19Z" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"/>
              </svg>
            </div>
            <div className="as-section-title">
              <h3>휴지통 설정</h3>
              <p>휴지통 자동 비우기 설정을 관리합니다.</p>
            </div>
          </div>
          <div className="as-section-content">
            <div className="as-setting-row">
              <div className="as-setting-info">
                <label>자동 삭제 기간</label>
                <span className="as-setting-desc">휴지통에 있는 항목이 지정된 일수가 지나면 자동으로 삭제됩니다.</span>
              </div>
              <div className="as-setting-input-group">
                <input
                  type="number"
                  value={settings.trash_retention_days}
                  onChange={(e) => setSettings({ ...settings, trash_retention_days: e.target.value })}
                  min="1"
                  max="365"
                />
                <span className="as-input-unit">일</span>
              </div>
            </div>
          </div>
        </div>

        {/* Storage Settings */}
        <div className="as-section">
          <div className="as-section-header">
            <div className="as-section-icon storage">
              <svg width="22" height="22" viewBox="0 0 24 24" fill="none">
                <path d="M22 12H2" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"/>
                <path d="M5.45 5.11L2 12V18C2 18.5304 2.21071 19.0391 2.58579 19.4142C2.96086 19.7893 3.46957 20 4 20H20C20.5304 20 21.0391 19.7893 21.4142 19.4142C21.7893 19.0391 22 18.5304 22 18V12L18.55 5.11C18.3844 4.77679 18.1292 4.49637 17.813 4.30028C17.4967 4.10419 17.1321 4.0002 16.76 4H7.24C6.86792 4.0002 6.50326 4.10419 6.18704 4.30028C5.87083 4.49637 5.61558 4.77679 5.45 5.11Z" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"/>
                <path d="M6 16H6.01" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"/>
                <path d="M10 16H10.01" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"/>
              </svg>
            </div>
            <div className="as-section-title">
              <h3>저장소 설정</h3>
              <p>사용자별 저장 공간 할당량을 설정합니다.</p>
            </div>
          </div>
          <div className="as-section-content">
            <div className="as-setting-row">
              <div className="as-setting-info">
                <label>기본 할당량</label>
                <span className="as-setting-desc">새로운 사용자에게 할당되는 기본 저장 공간입니다.</span>
              </div>
              <div className="as-setting-input-group">
                <input
                  type="number"
                  value={bytesToGB(settings.default_storage_quota)}
                  onChange={(e) => setSettings({ ...settings, default_storage_quota: gbToBytes(parseInt(e.target.value, 10) || 10) })}
                  min="1"
                />
                <span className="as-input-unit">GB</span>
              </div>
            </div>
            <div className="as-divider"></div>
            <div className="as-setting-row">
              <div className="as-setting-info">
                <label>최대 파일 크기</label>
                <span className="as-setting-desc">업로드 가능한 최대 파일 크기입니다.</span>
              </div>
              <div className="as-setting-input-group">
                <input
                  type="number"
                  value={bytesToGB(settings.max_file_size)}
                  onChange={(e) => setSettings({ ...settings, max_file_size: gbToBytes(parseInt(e.target.value, 10) || 10) })}
                  min="1"
                />
                <span className="as-input-unit">GB</span>
              </div>
            </div>
            <div className="as-divider"></div>
            <div className="as-setting-row">
              <div className="as-setting-info">
                <label htmlFor="thumbnail-cache-size-mb">썸네일 캐시 크기</label>
                <span className="as-setting-desc">이미지 및 동영상 썸네일 캐시 최대 용량입니다. (50~10240 MB)</span>
              </div>
              <div className="as-setting-input-group">
                <input
                  id="thumbnail-cache-size-mb"
                  type="number"
                  value={settings.thumbnail_cache_size_mb}
                  onChange={(e) => setSettings({ ...settings, thumbnail_cache_size_mb: e.target.value })}
                  min="50"
                  max="10240"
                />
                <span className="as-input-unit">MB</span>
              </div>
            </div>
          </div>
        </div>

        {/* OnlyOffice Document Server Settings */}
        <div className="as-section">
          <div className="as-section-header">
            <div className="as-section-icon storage">
              <svg width="22" height="22" viewBox="0 0 24 24" fill="none">
                <rect x="3" y="4" width="18" height="16" rx="2" stroke="currentColor" strokeWidth="2"/>
                <path d="M7 9H17M7 13H14M7 17H11" stroke="currentColor" strokeWidth="2" strokeLinecap="round"/>
              </svg>
            </div>
            <div className="as-section-title">
              <div className="as-section-title-row">
                <h3>OnlyOffice 문서 서버</h3>
                {settings.onlyoffice_enabled !== 'true' ? (
                  <span className="as-status-badge muted">비활성화</span>
                ) : onlyOfficeStatus.checked ? (
                  <span className={`as-status-badge ${onlyOfficeStatus.available ? 'success' : 'error'}`}>
                    {onlyOfficeStatus.available ? '연결됨' : '연결 안 됨'}
                  </span>
                ) : null}
              </div>
              <p>Word, Excel, PowerPoint 문서의 웹 미리보기 및 편집 서버를 구성합니다.</p>
            </div>
            <button
              type="button"
              className="as-check-btn"
              onClick={handleCheckOnlyOffice}
              disabled={onlyOfficeStatus.checking || settings.onlyoffice_enabled !== 'true'}
            >
              {onlyOfficeStatus.checking ? '확인 중...' : '연결 확인'}
            </button>
          </div>
          <div className="as-section-content">
            <div className="as-setting-row">
              <div className="as-setting-info">
                <label htmlFor="onlyoffice-enabled">OnlyOffice 활성화</label>
                <span className="as-setting-desc">비활성화하면 Office 문서 편집 메뉴와 신규 Office 문서 생성이 숨겨집니다.</span>
              </div>
              <label className="as-toggle">
                <input
                  id="onlyoffice-enabled"
                  type="checkbox"
                  checked={settings.onlyoffice_enabled === 'true'}
                  onChange={(e) => setSettings({ ...settings, onlyoffice_enabled: e.target.checked ? 'true' : 'false' })}
                />
                <span className="as-toggle-slider"></span>
              </label>
            </div>
            <div className="as-divider"></div>
            <div className="as-setting-row">
              <div className="as-setting-info">
                <label>실행 방식</label>
                <span className="as-setting-desc">자체 Docker 컨테이너(--profile office) 또는 별도 외부 OnlyOffice 서버 연동을 선택합니다.</span>
              </div>
              <div className="as-mode-segment" role="radiogroup" aria-label="OnlyOffice 실행 방식">
                <button
                  type="button"
                  role="radio"
                  aria-checked={settings.onlyoffice_mode !== 'external'}
                  className={`as-mode-btn ${settings.onlyoffice_mode !== 'external' ? 'active' : ''}`}
                  disabled={settings.onlyoffice_enabled !== 'true'}
                  onClick={() => setSettings({
                    ...settings,
                    onlyoffice_mode: 'docker',
                    onlyoffice_internal_url: settings.onlyoffice_internal_url || 'http://onlyoffice',
                    onlyoffice_callback_base_url: settings.onlyoffice_callback_base_url || 'http://api:8080',
                  })}
                >
                  자체 도커 실행
                </button>
                <button
                  type="button"
                  role="radio"
                  aria-checked={settings.onlyoffice_mode === 'external'}
                  className={`as-mode-btn ${settings.onlyoffice_mode === 'external' ? 'active' : ''}`}
                  disabled={settings.onlyoffice_enabled !== 'true'}
                  onClick={() => setSettings({ ...settings, onlyoffice_mode: 'external' })}
                >
                  외부 URL 연동
                </button>
              </div>
            </div>
            {settings.onlyoffice_mode !== 'external' ? (
              <div className="as-mode-note">
                <strong>자체 도커 모드:</strong> <code>docker compose --profile office up -d</code>로 실행된 <code>fh-onlyoffice</code> 컨테이너를 사용합니다. 내부 통신 주소는 기본값(<code>http://onlyoffice</code> / <code>http://api:8080</code>)을 사용하며, 리버스 프록시 환경일 때만 아래 외부 접속 URL을 입력하세요.
              </div>
            ) : (
              <div className="as-mode-note">
                <strong>외부 URL 모드:</strong> 별도로 호스팅 중인 OnlyOffice Document Server에 연결합니다. 외부 서버가 문서를 저장할 수 있도록 OnlyOffice에서 FileHatch로 접근 가능한 콜백 URL을 정확히 입력하세요.
              </div>
            )}
            <div className="as-divider"></div>
            <div className="as-setting-row">
              <div className="as-setting-info">
                <label htmlFor="onlyoffice-public-url">OnlyOffice 외부 접속 URL</label>
                <span className="as-setting-desc">
                  {settings.onlyoffice_mode !== 'external'
                    ? '선택 사항 — 리버스 프록시로 외부 노출 시 브라우저가 접속할 URL입니다. 비워두면 기본 프록시(/onlyoffice)를 사용합니다.'
                    : '필수 — 브라우저에서 외부 OnlyOffice 문서 서버에 접속할 URL입니다.'}
                </span>
              </div>
              <input
                id="onlyoffice-public-url"
                type="text"
                className="as-text-input as-setting-text-input"
                value={settings.onlyoffice_public_url}
                onChange={(e) => setSettings({ ...settings, onlyoffice_public_url: e.target.value })}
                placeholder="https://office.example.com"
                disabled={settings.onlyoffice_enabled !== 'true'}
              />
            </div>
            {([
              ['onlyoffice_internal_url', 'FileHatch에서 접속할 OnlyOffice URL', 'FileHatch API가 상태 확인 및 저장 파일 다운로드 시 접근할 OnlyOffice 주소입니다.', 'https://office.example.com'],
              ['onlyoffice_callback_base_url', 'OnlyOffice에서 접속할 FileHatch URL', '문서 다운로드와 저장 콜백 수신에 사용합니다. OnlyOffice 서버에서 접근 가능한 FileHatch 기본 주소를 입력하세요.', 'https://files.example.com'],
            ] as const).map(([key, label, description, placeholder]) => (
              <div className="as-setting-row" key={key}>
                <div className="as-setting-info">
                  <label htmlFor={key}>{label}</label>
                  <span className="as-setting-desc">{description}</span>
                </div>
                <input
                  id={key}
                  type="url"
                  className="as-text-input as-setting-text-input"
                  value={settings[key]}
                  placeholder={placeholder}
                  disabled={settings.onlyoffice_enabled !== 'true' || settings.onlyoffice_mode !== 'external'}
                  onChange={e => setSettings({ ...settings, [key]: e.target.value })}
                />
              </div>
            ))}
            <div className="as-divider"></div>
            <div className="as-setting-row">
              <div className="as-setting-info">
                <label htmlFor="onlyoffice-lang">편집기 표시 언어</label>
                <span className="as-setting-desc">OnlyOffice 웹 편집기 UI에 적용할 기본 언어입니다.</span>
              </div>
              <select
                id="onlyoffice-lang"
                className="as-select-input"
                value={settings.onlyoffice_lang}
                disabled={settings.onlyoffice_enabled !== 'true'}
                onChange={(e) => setSettings({ ...settings, onlyoffice_lang: e.target.value })}
              >
                <option value="ko">한국어 (ko)</option>
                <option value="en">English (en)</option>
                <option value="ja">日本語 (ja)</option>
                <option value="zh">中文 (zh)</option>
              </select>
            </div>
            <div className="as-setting-row">
              <div className="as-setting-info">
                <label htmlFor="onlyoffice-coediting-mode">공동 편집 모드</label>
                <span className="as-setting-desc">엄격(Strict)은 단락 잠금 후 저장 반영, 빠름(Fast)은 실시간 동시 편집을 지원합니다.</span>
              </div>
              <select
                id="onlyoffice-coediting-mode"
                className="as-select-input"
                value={settings.onlyoffice_coediting_mode}
                disabled={settings.onlyoffice_enabled !== 'true'}
                onChange={(e) => setSettings({ ...settings, onlyoffice_coediting_mode: e.target.value })}
              >
                <option value="strict">엄격 (Strict · 권장)</option>
                <option value="fast">빠름 (Fast · 실시간)</option>
              </select>
            </div>
            <div className="as-setting-row">
              <div className="as-setting-info">
                <label htmlFor="onlyoffice-autosave">자동 저장 (AutoSave)</label>
                <span className="as-setting-desc">편집 내용을 주기적으로 자동 저장합니다.</span>
              </div>
              <label className="as-toggle">
                <input
                  id="onlyoffice-autosave"
                  type="checkbox"
                  checked={settings.onlyoffice_autosave === 'true'}
                  disabled={settings.onlyoffice_enabled !== 'true'}
                  onChange={(e) => setSettings({ ...settings, onlyoffice_autosave: e.target.checked ? 'true' : 'false' })}
                />
                <span className="as-toggle-slider"></span>
              </label>
            </div>
            <div className="as-setting-row">
              <div className="as-setting-info">
                <label htmlFor="onlyoffice-forcesave">강제 저장 (ForceSave)</label>
                <span className="as-setting-desc">편집기 상단 저장 버튼(Ctrl+S) 클릭 시 즉시 FileHatch에 반영합니다.</span>
              </div>
              <label className="as-toggle">
                <input
                  id="onlyoffice-forcesave"
                  type="checkbox"
                  checked={settings.onlyoffice_forcesave === 'true'}
                  disabled={settings.onlyoffice_enabled !== 'true'}
                  onChange={(e) => setSettings({ ...settings, onlyoffice_forcesave: e.target.checked ? 'true' : 'false' })}
                />
                <span className="as-toggle-slider"></span>
              </label>
            </div>
          </div>
        </div>

        {/* HWP/HWPX (rhwp) Settings */}
        <div className="as-section">
          <div className="as-section-header">
            <div className="as-section-icon storage">
              <svg width="22" height="22" viewBox="0 0 24 24" fill="none">
                <path d="M14 2H6C4.89543 2 4 2.89543 4 4V20C4 21.1046 4.89543 22 6 22H18C19.1046 22 20 21.1046 20 20V8L14 2Z" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"/>
                <path d="M14 2V8H20" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"/>
                <path d="M8 13H16M8 17H13" stroke="currentColor" strokeWidth="2" strokeLinecap="round"/>
              </svg>
            </div>
            <div className="as-section-title">
              <h3>한글 문서 (HWP / HWPX) 뷰어·편집기</h3>
              <p>내장 rhwp(WebAssembly)를 이용한 한글 문서 미리보기 및 편집 기능을 관리합니다.</p>
            </div>
          </div>
          <div className="as-section-content">
            <div className="as-setting-row">
              <div className="as-setting-info">
                <label htmlFor="rhwp-enabled">HWP/HWPX 미리보기 및 편집 활성화</label>
                <span className="as-setting-desc">활성화하면 브라우저에서 .hwp/.hwpx 파일을 바로 미리보기·수정하고 새 한글 문서를 생성할 수 있습니다.</span>
              </div>
              <label className="as-toggle">
                <input
                  id="rhwp-enabled"
                  type="checkbox"
                  checked={settings.rhwp_enabled === 'true'}
                  onChange={(e) => setSettings({ ...settings, rhwp_enabled: e.target.checked ? 'true' : 'false' })}
                />
                <span className="as-toggle-slider"></span>
              </label>
            </div>
            <div className="as-divider"></div>
            <div className="as-setting-row">
              <div className="as-setting-info">
                <label htmlFor="rhwp-studio-url">rhwp Studio URL</label>
                <span className="as-setting-desc">비워두면 내장 자체 호스팅 경로(/rhwp/)를 사용합니다. 별도 사내 미러나 외부 URL을 지정할 수 있습니다.</span>
              </div>
              <input
                id="rhwp-studio-url"
                type="text"
                className="as-text-input as-setting-text-input"
                value={settings.rhwp_studio_url}
                onChange={(e) => setSettings({ ...settings, rhwp_studio_url: e.target.value })}
                placeholder="/rhwp/"
                disabled={settings.rhwp_enabled !== 'true'}
              />
            </div>
          </div>
        </div>
          </div>
        )}

        {activeTab === 'security' && (
          <div className="as-tab-panel" role="tabpanel" id="as-panel-security" aria-labelledby="as-tab-security">
        {/* Rate Limiting Settings */}
        <div className="as-section">
          <div className="as-section-header">
            <div className="as-section-icon ratelimit">
              <svg width="22" height="22" viewBox="0 0 24 24" fill="none">
                <circle cx="12" cy="12" r="10" stroke="currentColor" strokeWidth="2"/>
                <polyline points="12,6 12,12 16,14" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"/>
              </svg>
            </div>
            <div className="as-section-title">
              <div className="as-section-title-row">
                <h3>Rate Limiting</h3>
                <span className="as-restart-badge">재시작 필요</span>
              </div>
              <p>API 요청 제한 설정입니다. 서버 재시작 시 적용됩니다.</p>
            </div>
          </div>
          <div className="as-section-content">
            <div className="as-setting-row">
              <div className="as-setting-info">
                <label>Rate Limiting 활성화</label>
                <span className="as-setting-desc">IP별 초당 요청 수를 제한하여 과도한 요청을 방지합니다.</span>
              </div>
              <label className="as-toggle">
                <input
                  type="checkbox"
                  checked={settings.rate_limit_enabled === 'true'}
                  onChange={(e) => setSettings({ ...settings, rate_limit_enabled: e.target.checked ? 'true' : 'false' })}
                />
                <span className="as-toggle-slider"></span>
              </label>
            </div>
            {settings.rate_limit_enabled === 'true' && (
              <>
                <div className="as-divider"></div>
                <div className="as-setting-row">
                  <div className="as-setting-info">
                    <label>초당 요청 제한</label>
                    <span className="as-setting-desc">IP당 초당 허용되는 최대 요청 수입니다.</span>
                  </div>
                  <div className="as-setting-input-group">
                    <input
                      type="number"
                      value={settings.rate_limit_rps}
                      onChange={(e) => setSettings({ ...settings, rate_limit_rps: e.target.value })}
                      min="1"
                      max="10000"
                    />
                    <span className="as-input-unit">req/s</span>
                  </div>
                </div>
              </>
            )}
          </div>
        </div>

        {/* Security Headers Settings */}
        <div className="as-section">
          <div className="as-section-header">
            <div className="as-section-icon headers">
              <svg width="22" height="22" viewBox="0 0 24 24" fill="none">
                <path d="M4 4H20C21.1 4 22 4.9 22 6V18C22 19.1 21.1 20 20 20H4C2.9 20 2 19.1 2 18V6C2 4.9 2.9 4 4 4Z" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"/>
                <path d="M2 10H22" stroke="currentColor" strokeWidth="2"/>
              </svg>
            </div>
            <div className="as-section-title">
              <div className="as-section-title-row">
                <h3>보안 헤더</h3>
                <span className="as-restart-badge">재시작 필요</span>
              </div>
              <p>HTTP 보안 헤더 설정입니다. 서버 재시작 시 적용됩니다.</p>
            </div>
          </div>
          <div className="as-section-content">
            <div className="as-setting-row">
              <div className="as-setting-info">
                <label>보안 헤더 활성화</label>
                <span className="as-setting-desc">XSS, HSTS, CSP 등 보안 헤더를 전체적으로 활성화합니다.</span>
              </div>
              <label className="as-toggle">
                <input
                  type="checkbox"
                  checked={settings.security_headers_enabled === 'true'}
                  onChange={(e) => setSettings({ ...settings, security_headers_enabled: e.target.checked ? 'true' : 'false' })}
                />
                <span className="as-toggle-slider"></span>
              </label>
            </div>
            {settings.security_headers_enabled === 'true' && (
              <>
                <div className="as-divider"></div>
                <div className="as-setting-row">
                  <div className="as-setting-info">
                    <label>XSS Protection</label>
                    <span className="as-setting-desc">브라우저의 XSS 필터를 활성화합니다.</span>
                  </div>
                  <label className="as-toggle">
                    <input
                      type="checkbox"
                      checked={settings.xss_protection_enabled === 'true'}
                      onChange={(e) => setSettings({ ...settings, xss_protection_enabled: e.target.checked ? 'true' : 'false' })}
                    />
                    <span className="as-toggle-slider"></span>
                  </label>
                </div>
                <div className="as-divider"></div>
                <div className="as-setting-row">
                  <div className="as-setting-info">
                    <label>HSTS (HTTP Strict Transport Security)</label>
                    <span className="as-setting-desc">HTTPS 강제 사용을 브라우저에 알립니다.</span>
                  </div>
                  <label className="as-toggle">
                    <input
                      type="checkbox"
                      checked={settings.hsts_enabled === 'true'}
                      onChange={(e) => setSettings({ ...settings, hsts_enabled: e.target.checked ? 'true' : 'false' })}
                    />
                    <span className="as-toggle-slider"></span>
                  </label>
                </div>
                <div className="as-divider"></div>
                <div className="as-setting-row">
                  <div className="as-setting-info">
                    <label>Content Security Policy (CSP)</label>
                    <span className="as-setting-desc">콘텐츠 로드 정책을 설정하여 XSS 공격을 방지합니다.</span>
                  </div>
                  <label className="as-toggle">
                    <input
                      type="checkbox"
                      checked={settings.csp_enabled === 'true'}
                      onChange={(e) => setSettings({ ...settings, csp_enabled: e.target.checked ? 'true' : 'false' })}
                    />
                    <span className="as-toggle-slider"></span>
                  </label>
                </div>
                <div className="as-divider"></div>
                <div className="as-setting-row">
                  <div className="as-setting-info">
                    <label>X-Frame-Options</label>
                    <span className="as-setting-desc">iframe 임베딩 허용 정책입니다.</span>
                  </div>
                  <select
                    className="as-select"
                    value={settings.x_frame_options}
                    onChange={(e) => setSettings({ ...settings, x_frame_options: e.target.value })}
                  >
                    <option value="DENY">DENY (완전 차단)</option>
                    <option value="SAMEORIGIN">SAMEORIGIN (동일 도메인만 허용)</option>
                  </select>
                </div>
              </>
            )}
          </div>
        </div>

        {/* External Access & Logging Settings */}
        <div className="as-section">
          <div className="as-section-header">
            <div className="as-section-icon security">
              <svg width="22" height="22" viewBox="0 0 24 24" fill="none">
                <circle cx="12" cy="12" r="10" stroke="currentColor" strokeWidth="2"/>
                <path d="M2 12H22" stroke="currentColor" strokeWidth="2"/>
                <path d="M12 2C14.5013 4.73835 15.9228 8.29203 16 12C15.9228 15.708 14.5013 19.2616 12 22C9.49872 19.2616 8.07725 15.708 8 12C8.07725 8.29203 9.49872 4.73835 12 2Z" stroke="currentColor" strokeWidth="2"/>
              </svg>
            </div>
            <div className="as-section-title">
              <h3>접속 및 로그 설정</h3>
              <p>외부 접속 주소, 오리진 허용 목록 및 서버 로그 레벨을 관리합니다.</p>
            </div>
          </div>
          <div className="as-section-content">
            <div className="as-setting-row">
              <div className="as-setting-info">
                <label htmlFor="external-url">외부 접속 URL</label>
                <span className="as-setting-desc">공유 링크 및 외부 알림에 사용되는 기본 접속 URL입니다.</span>
              </div>
              <input
                id="external-url"
                type="text"
                className="as-text-input as-setting-text-input"
                value={settings.external_url}
                onChange={(e) => setSettings({ ...settings, external_url: e.target.value })}
                placeholder="https://vault.example.com"
              />
            </div>
            <div className="as-divider"></div>
            <div className="as-setting-row">
              <div className="as-setting-info">
                <div className="as-setting-label-row">
                  <label htmlFor="cors-allowed-origins">CORS 허용 오리진</label>
                  <span className="as-restart-badge">재시작 필요</span>
                </div>
                <span className="as-setting-desc">교차 출처 요청을 허용할 오리진 목록입니다. (쉼표로 구분)</span>
              </div>
              <input
                id="cors-allowed-origins"
                type="text"
                className="as-text-input as-setting-text-input"
                value={settings.cors_allowed_origins}
                onChange={(e) => setSettings({ ...settings, cors_allowed_origins: e.target.value })}
                placeholder="https://vault.example.com"
              />
            </div>
            <div className="as-divider"></div>
            <div className="as-setting-row">
              <div className="as-setting-info">
                <label htmlFor="allowed-origins">WebSocket 허용 오리진</label>
                <span className="as-setting-desc">WebSocket 연결을 허용할 오리진 목록입니다. (쉼표로 구분)</span>
              </div>
              <input
                id="allowed-origins"
                type="text"
                className="as-text-input as-setting-text-input"
                value={settings.allowed_origins}
                onChange={(e) => setSettings({ ...settings, allowed_origins: e.target.value })}
                placeholder="https://vault.example.com"
              />
            </div>
            <div className="as-divider"></div>
            <div className="as-setting-row">
              <div className="as-setting-info">
                <label htmlFor="log-level">로그 레벨</label>
                <span className="as-setting-desc">서버 로그 출력 상세 수준을 선택합니다.</span>
              </div>
              <select
                id="log-level"
                className="as-select"
                value={settings.log_level}
                onChange={(e) => setSettings({ ...settings, log_level: e.target.value })}
              >
                <option value="debug">debug</option>
                <option value="info">info</option>
                <option value="warn">warn</option>
                <option value="error">error</option>
              </select>
            </div>
          </div>
        </div>
          </div>
        )}

        {activeTab === 'network' && (
          <div className="as-tab-panel" role="tabpanel" id="as-panel-network" aria-labelledby="as-tab-network">
        {/* SMB Settings */}
        <div className="as-section">
          <div className="as-section-header">
            <div className="as-section-icon smb">
              <svg width="22" height="22" viewBox="0 0 24 24" fill="none">
                <rect x="2" y="3" width="20" height="14" rx="2" stroke="currentColor" strokeWidth="2"/>
                <path d="M8 21H16" stroke="currentColor" strokeWidth="2" strokeLinecap="round"/>
                <path d="M12 17V21" stroke="currentColor" strokeWidth="2" strokeLinecap="round"/>
                <circle cx="7" cy="10" r="1.5" fill="currentColor"/>
                <circle cx="12" cy="10" r="1.5" fill="currentColor"/>
                <circle cx="17" cy="10" r="1.5" fill="currentColor"/>
              </svg>
            </div>
            <div className="as-section-title">
              <h3>SMB/CIFS 설정</h3>
              <p>네트워크 드라이브 접근 설정입니다.</p>
            </div>
          </div>
          <div className="as-section-content">
            <div className="as-setting-row">
              <div className="as-setting-info">
                <label>SMB 서버 활성화</label>
                <span className="as-setting-desc">Samba 서버를 활성화하여 네트워크 드라이브 접근을 허용합니다.</span>
              </div>
              <label className="as-toggle">
                <input
                  type="checkbox"
                  checked={settings.smb_enabled === 'true'}
                  onChange={(e) => setSettings({ ...settings, smb_enabled: e.target.checked ? 'true' : 'false' })}
                />
                <span className="as-toggle-slider"></span>
              </label>
            </div>
            {settings.smb_enabled === 'true' && (
              <>
                <div className="as-divider"></div>
                <div className="as-setting-row">
                  <div className="as-setting-info">
                    <div className="as-setting-label-row">
                      <label htmlFor="smb-workgroup">SMB 워크그룹</label>
                      <span className="as-restart-badge">재시작 필요</span>
                    </div>
                    <span className="as-setting-desc">Windows 네트워크 작업 그룹 이름입니다. (최대 15자)</span>
                  </div>
                  <input
                    id="smb-workgroup"
                    type="text"
                    className="as-text-input as-setting-text-input"
                    value={settings.smb_workgroup}
                    onChange={(e) => setSettings({ ...settings, smb_workgroup: e.target.value })}
                    maxLength={15}
                  />
                </div>
                <div className="as-divider"></div>
                <div className="as-setting-row">
                  <div className="as-setting-info">
                    <label>프로토콜 버전</label>
                    <span className="as-setting-desc">지원되는 SMB 프로토콜 버전입니다.</span>
                  </div>
                  <div className="as-readonly-value">SMB2 / SMB3</div>
                </div>
              </>
            )}
          </div>
        </div>
          </div>
        )}

        {/* Save Actions */}
        <div className="as-actions">
          <button
            type="button"
            className="as-btn-cancel"
            onClick={handleReset}
            disabled={!hasUnsavedChanges || saving}
          >
            변경 취소
          </button>
          <button
            type="button"
            className="as-btn-save"
            onClick={handleSave}
            disabled={saving}
          >
            {saving ? (
              <>
                <span className="as-btn-spinner"></span>
                저장 중...
              </>
            ) : (
              <>
                <svg width="18" height="18" viewBox="0 0 24 24" fill="none">
                  <path d="M19 21H5C3.89543 21 3 20.1046 3 19V5C3 3.89543 3.89543 3 5 3H16L21 8V19C21 20.1046 20.1046 21 19 21Z" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"/>
                  <path d="M17 21V13H7V21" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"/>
                  <path d="M7 3V8H15" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"/>
                </svg>
                설정 저장
              </>
            )}
          </button>
        </div>
      </div>

    </div>
  )
}

export default AdminSettings

import { useState, useEffect, useCallback } from 'react'
import { useAuthStore } from '../stores/authStore'
import './AdminSessions.css'

const API_BASE = '/api'

interface AdminSessionItem {
  id: string
  tokenId: string
  userId: string
  username: string
  isAdmin: boolean
  ipAddress: string
  userAgent: string
  loginMethod: string
  rememberMe: boolean
  createdAt: string
  lastActivityAt: string
  expiresAt: string
  revokedAt?: string
  revokeReason?: string
  status: 'active' | 'expired' | 'revoked'
  durationSeconds: number
  isCurrent: boolean
}

interface AdminSessionSummary {
  activeSessions: number
  todayLogins: number
  avgSessionSeconds: number
  expiredSessions: number
  revokedSessions: number
}

interface SMBSessionInfo {
  sessionId: string
  pid: string
  username: string
  groupname: string
  clientIp: string
  hostname: string
  protocol: string
  encryption: string
  signing: string
  shares: string[]
  connectedAt?: string
}

interface SMBOpenFileInfo {
  pid: string
  username?: string
  clientIp?: string
  servicePath: string
  filename: string
  accessMask: string
  denyMode: string
  openedAt?: string
}

interface SMBSessionsResponse {
  running: boolean
  version?: string
  timestamp: string
  summary: {
    activeSessions: number
    uniqueClients: number
    openFiles: number
  }
  sessions: SMBSessionInfo[]
  openFiles: SMBOpenFileInfo[]
  message?: string
}

type SessionTab = 'web' | 'smb'
type StatusFilter = 'all' | 'active' | 'today' | 'ended' | 'expired' | 'revoked'
type RoleFilter = 'all' | 'admin' | 'user'
type PollMode = 'realtime' | '1m' | '5m' | 'manual'

const POLL_MS: Record<PollMode, number | null> = {
  realtime: 5000,
  '1m': 60000,
  '5m': 300000,
  manual: null,
}

function formatDuration(seconds: number): string {
  if (!Number.isFinite(seconds) || seconds < 0) return '0초'
  const total = Math.floor(seconds)
  const days = Math.floor(total / 86400)
  const hours = Math.floor((total % 86400) / 3600)
  const mins = Math.floor((total % 3600) / 60)
  const secs = total % 60
  if (days > 0) return `${days}일 ${hours}시간`
  if (hours > 0) return `${hours}시간 ${mins}분`
  if (mins > 0) return `${mins}분 ${secs}초`
  return `${secs}초`
}

function formatDateTime(iso: string): string {
  if (!iso) return '-'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toLocaleString('ko-KR', {
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    hour12: false,
  })
}

function parseUserAgentInfo(ua: string): { device: 'mobile' | 'tablet' | 'desktop'; browser: string; os: string } {
  if (!ua) return { device: 'desktop', browser: '알 수 없음', os: '-' }
  const lower = ua.toLowerCase()
  let device: 'mobile' | 'tablet' | 'desktop' = 'desktop'
  if (lower.includes('ipad') || (lower.includes('android') && !lower.includes('mobile'))) {
    device = 'tablet'
  } else if (lower.includes('iphone') || lower.includes('mobile') || lower.includes('android')) {
    device = 'mobile'
  }

  let browser = '브라우저'
  if (ua.includes('Edg/')) browser = 'Edge'
  else if (ua.includes('Whale/')) browser = 'Whale'
  else if (ua.includes('OPR/') || ua.includes('Opera')) browser = 'Opera'
  else if (ua.includes('Chrome/')) browser = 'Chrome'
  else if (ua.includes('Firefox/')) browser = 'Firefox'
  else if (ua.includes('Safari/') && !ua.includes('Chrome')) browser = 'Safari'

  let os = '기타 OS'
  if (ua.includes('Windows NT 10.0')) os = 'Windows 10/11'
  else if (ua.includes('Windows')) os = 'Windows'
  else if (ua.includes('Mac OS X')) os = 'macOS'
  else if (ua.includes('Android')) os = 'Android'
  else if (ua.includes('iPhone')) os = 'iOS (iPhone)'
  else if (ua.includes('iPad')) os = 'iPadOS'
  else if (ua.includes('Linux')) os = 'Linux'

  return { device, browser, os }
}

function AdminSessions() {
  const { user: currentUser, token } = useAuthStore()
  const [activeTab, setActiveTab] = useState<SessionTab>('web')
  const [pollMode, setPollMode] = useState<PollMode>('realtime')

  // Web sessions state
  const [loading, setLoading] = useState(true)
  const [sessions, setSessions] = useState<AdminSessionItem[]>([])
  const [summary, setSummary] = useState<AdminSessionSummary>({
    activeSessions: 0,
    todayLogins: 0,
    avgSessionSeconds: 0,
    expiredSessions: 0,
    revokedSessions: 0,
  })
  const [total, setTotal] = useState(0)
  const [statusFilter, setStatusFilter] = useState<StatusFilter>('all')
  const [roleFilter, setRoleFilter] = useState<RoleFilter>('all')
  const [searchInput, setSearchInput] = useState('')
  const [searchQuery, setSearchQuery] = useState('')
  const [busyKey, setBusyKey] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [notice, setNotice] = useState<string | null>(null)

  // SMB sessions state
  const [smbData, setSmbData] = useState<SMBSessionsResponse | null>(null)
  const [smbLoading, setSmbLoading] = useState(false)
  const [smbError, setSmbError] = useState<string | null>(null)
  const [smbNotice, setSmbNotice] = useState<string | null>(null)
  const [disconnectingPid, setDisconnectingPid] = useState<string | null>(null)

  // Debounce search input
  useEffect(() => {
    const t = setTimeout(() => setSearchQuery(searchInput.trim()), 250)
    return () => clearTimeout(t)
  }, [searchInput])

  const loadWebSessions = useCallback(async (showSpinner = false) => {
    if (!token) return
    if (showSpinner) setLoading(true)
    try {
      const params = new URLSearchParams()
      if (statusFilter !== 'all') params.set('status', statusFilter)
      if (roleFilter !== 'all') params.set('role', roleFilter)
      if (searchQuery) params.set('search', searchQuery)
      params.set('limit', '100')

      const res = await fetch(`${API_BASE}/admin/sessions?${params.toString()}`, {
        headers: { Authorization: `Bearer ${token}` },
      })
      const data = await res.json()
      if (!res.ok) {
        setError(data?.error || '세션 목록을 불러오지 못했습니다.')
      } else {
        setError(null)
        setSessions(data.sessions || [])
        setTotal(data.total || 0)
        if (data.summary) setSummary(data.summary)
      }
    } catch {
      setError('세션 목록을 불러오는 중 오류가 발생했습니다.')
    } finally {
      if (showSpinner) setLoading(false)
    }
  }, [token, statusFilter, roleFilter, searchQuery])

  const loadSMBSessions = useCallback(async (showSpinner = false) => {
    if (!token) return
    if (showSpinner) setSmbLoading(true)
    try {
      const res = await fetch(`${API_BASE}/admin/smb/sessions`, {
        headers: { Authorization: `Bearer ${token}` },
      })
      const data = await res.json()
      if (!res.ok && data?.error) {
        setSmbError(data.error)
      } else {
        setSmbError(null)
        setSmbData(data)
      }
    } catch {
      setSmbError('SMB 세션 정보를 불러오지 못했습니다.')
    } finally {
      if (showSpinner) setSmbLoading(false)
    }
  }, [token])

  useEffect(() => {
    if (activeTab === 'web') {
      loadWebSessions(true)
      const ms = POLL_MS[pollMode]
      if (!ms) return
      const timer = setInterval(() => loadWebSessions(false), ms)
      return () => clearInterval(timer)
    } else {
      loadSMBSessions(true)
      const ms = POLL_MS[pollMode]
      if (!ms) return
      const timer = setInterval(() => loadSMBSessions(false), ms)
      return () => clearInterval(timer)
    }
  }, [activeTab, pollMode, loadWebSessions, loadSMBSessions])

  const handleRevokeSession = async (sess: AdminSessionItem) => {
    if (!token) return
    const warning = sess.isCurrent
      ? '현재 로그인된 본인의 세션입니다. 종료하면 즉시 로그아웃됩니다. 계속하시겠습니까?'
      : `${sess.username} (${sess.ipAddress || 'IP 없음'}) 세션을 강제 종료하시겠습니까?`
    if (!window.confirm(warning)) return

    setBusyKey(sess.id)
    setError(null)
    setNotice(null)
    try {
      const res = await fetch(`${API_BASE}/admin/sessions/${encodeURIComponent(sess.id)}/revoke`, {
        method: 'POST',
        headers: { Authorization: `Bearer ${token}` },
      })
      const data = await res.json()
      if (!res.ok) {
        setError(data?.error || '세션 종료에 실패했습니다.')
      } else {
        setNotice(`${sess.username} 세션을 강제 종료했습니다.`)
        await loadWebSessions(false)
      }
    } catch {
      setError('세션 종료 요청 중 오류가 발생했습니다.')
    } finally {
      setBusyKey(null)
    }
  }

  const handleRevokeUserSessions = async (sess: AdminSessionItem) => {
    if (!token) return
    if (!window.confirm(`${sess.username} 사용자의 모든 활성 세션을 강제 종료하시겠습니까?`)) return

    setBusyKey(`user-${sess.userId}`)
    setError(null)
    setNotice(null)
    try {
      const res = await fetch(`${API_BASE}/admin/sessions/revoke-user`, {
        method: 'POST',
        headers: {
          Authorization: `Bearer ${token}`,
          'Content-Type': 'application/json',
        },
        body: JSON.stringify({ userId: sess.userId }),
      })
      const data = await res.json()
      if (!res.ok) {
        setError(data?.error || '사용자 전체 세션 종료에 실패했습니다.')
      } else {
        setNotice(`${sess.username}의 활성 세션 ${data.revoked ?? 0}건을 종료했습니다.`)
        await loadWebSessions(false)
      }
    } catch {
      setError('사용자 전체 세션 종료 중 오류가 발생했습니다.')
    } finally {
      setBusyKey(null)
    }
  }

  const handleRevokeOthers = async () => {
    if (!token) return
    if (!window.confirm('현재 본인의 세션을 제외한 모든 활성 웹 세션을 강제 종료하시겠습니까?')) return

    setBusyKey('revoke-others')
    setError(null)
    setNotice(null)
    try {
      const res = await fetch(`${API_BASE}/admin/sessions/revoke-others`, {
        method: 'POST',
        headers: { Authorization: `Bearer ${token}` },
      })
      const data = await res.json()
      if (!res.ok) {
        setError(data?.error || '일괄 세션 종료에 실패했습니다.')
      } else {
        setNotice(`내 세션을 제외한 활성 세션 ${data.revoked ?? 0}건을 강제 종료했습니다.`)
        await loadWebSessions(false)
      }
    } catch {
      setError('일괄 세션 종료 중 오류가 발생했습니다.')
    } finally {
      setBusyKey(null)
    }
  }

  const handleCleanupExpired = async () => {
    if (!token) return
    if (!window.confirm('만료되거나 강제 종료된 세션 기록을 모두 정리하시겠습니까?')) return

    setBusyKey('cleanup')
    setError(null)
    setNotice(null)
    try {
      const res = await fetch(`${API_BASE}/admin/sessions/cleanup`, {
        method: 'DELETE',
        headers: { Authorization: `Bearer ${token}` },
      })
      const data = await res.json()
      if (!res.ok) {
        setError(data?.error || '만료 세션 정리에 실패했습니다.')
      } else {
        setNotice(`만료/종료 세션 기록 ${data.deleted ?? 0}건을 정리했습니다.`)
        await loadWebSessions(false)
      }
    } catch {
      setError('만료 세션 정리 중 오류가 발생했습니다.')
    } finally {
      setBusyKey(null)
    }
  }

  const handleDisconnectSMB = async (sess: SMBSessionInfo) => {
    if (!token) return
    const label = `${sess.username || '-'} (${sess.clientIp || '-'})`
    if (!window.confirm(`${label}의 SMB 연결을 강제 종료하시겠습니까?`)) return

    setDisconnectingPid(sess.pid)
    setSmbError(null)
    setSmbNotice(null)
    try {
      const res = await fetch(`${API_BASE}/admin/smb/sessions/disconnect`, {
        method: 'POST',
        headers: {
          Authorization: `Bearer ${token}`,
          'Content-Type': 'application/json',
        },
        body: JSON.stringify({ pid: sess.pid }),
      })
      const data = await res.json()
      if (!res.ok) {
        setSmbError(data?.error || 'SMB 세션 종료에 실패했습니다.')
      } else {
        setSmbNotice(`${label} SMB 연결을 종료했습니다.`)
        await loadSMBSessions(false)
      }
    } catch {
      setSmbError('SMB 세션 종료 중 오류가 발생했습니다.')
    } finally {
      setDisconnectingPid(null)
    }
  }

  if (!currentUser?.isAdmin) {
    return (
      <div className="admin-sessions-page">
        <div className="sessions-empty">관리자 권한이 필요합니다.</div>
      </div>
    )
  }

  const endedCount = summary.expiredSessions + summary.revokedSessions
  const isRefreshing = activeTab === 'web' ? loading : smbLoading

  return (
    <div className="admin-sessions-page">
      {/* Page Header (matching AdminLogs style) */}
      <div className="sessions-page-header">
        <div className="header-content">
          <div className="header-icon">
            <svg width="28" height="28" viewBox="0 0 24 24" fill="none" aria-hidden="true">
              <rect x="2" y="3" width="20" height="14" rx="2" stroke="currentColor" strokeWidth="2"/>
              <path d="M8 21H16M12 17V21" stroke="currentColor" strokeWidth="2" strokeLinecap="round"/>
              <circle cx="12" cy="10" r="2.5" stroke="currentColor" strokeWidth="2"/>
            </svg>
          </div>
          <div>
            <h1>세션 관리</h1>
            <p>웹 로그인 세션과 SMB 네트워크 공유 연결을 실시간으로 모니터링하고 관리합니다.</p>
          </div>
        </div>
        <div className="header-actions">
          <div className="sessions-poll-pills" role="group" aria-label="갱신 주기">
            {([
              ['realtime', '실시간'],
              ['1m', '1분'],
              ['5m', '5분'],
              ['manual', '수동'],
            ] as const).map(([mode, label]) => (
              <button
                key={mode}
                type="button"
                className={`poll-pill ${pollMode === mode ? 'active' : ''}`}
                onClick={() => setPollMode(mode)}
              >
                {mode === 'realtime' && <span className="live-dot" aria-hidden="true" />}
                <span>{label}</span>
              </button>
            ))}
          </div>
          <button
            type="button"
            className="refresh-btn"
            onClick={() => activeTab === 'web' ? loadWebSessions(true) : loadSMBSessions(true)}
            disabled={isRefreshing}
          >
            <svg width="16" height="16" viewBox="0 0 24 24" fill="none" className={isRefreshing ? 'spinning' : ''}>
              <path d="M23 4V10H17M1 20V14H7" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"/>
              <path d="M3.51 9A9 9 0 0 1 18.36 5.64L23 10M1 14L5.64 18.36A9 9 0 0 0 20.49 15" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"/>
            </svg>
            새로고침
          </button>
        </div>
      </div>

      {/* Mode Tabs: Web Sessions / SMB Sessions (matching AdminLogs .logs-tabs) */}
      <div className="sessions-tabs" role="tablist" aria-label="세션 유형">
        <button
          id="sessions-tab-web"
          type="button"
          role="tab"
          aria-selected={activeTab === 'web'}
          className={`tab-btn ${activeTab === 'web' ? 'active' : ''}`}
          onClick={() => setActiveTab('web')}
        >
          <svg width="18" height="18" viewBox="0 0 24 24" fill="none" aria-hidden="true">
            <rect x="2" y="3" width="20" height="14" rx="2" stroke="currentColor" strokeWidth="2"/>
            <path d="M8 21H16" stroke="currentColor" strokeWidth="2" strokeLinecap="round"/>
            <path d="M12 17V21" stroke="currentColor" strokeWidth="2" strokeLinecap="round"/>
          </svg>
          <span>웹 세션 ({summary.activeSessions})</span>
        </button>
        <button
          id="sessions-tab-smb"
          type="button"
          role="tab"
          aria-selected={activeTab === 'smb'}
          className={`tab-btn ${activeTab === 'smb' ? 'active' : ''}`}
          onClick={() => setActiveTab('smb')}
        >
          <svg width="18" height="18" viewBox="0 0 24 24" fill="none" aria-hidden="true">
            <rect x="2" y="4" width="20" height="6" rx="2" stroke="currentColor" strokeWidth="2"/>
            <rect x="2" y="14" width="20" height="6" rx="2" stroke="currentColor" strokeWidth="2"/>
            <circle cx="6" cy="7" r="1" fill="currentColor"/>
            <circle cx="6" cy="17" r="1" fill="currentColor"/>
          </svg>
          <span>SMB 세션{smbData ? ` (${smbData.summary?.activeSessions ?? 0})` : ''}</span>
        </button>
      </div>

      {activeTab === 'web' && (
        <div role="tabpanel" aria-labelledby="sessions-tab-web">
          {/* 4 Interactive Stat Cards */}
          <div className="sessions-stats">
            <button
              type="button"
              className={`stat-card ${statusFilter === 'active' ? 'selected' : ''}`}
              onClick={() => setStatusFilter(statusFilter === 'active' ? 'all' : 'active')}
            >
              <div className="stat-icon active">
                <svg width="22" height="22" viewBox="0 0 24 24" fill="none">
                  <path d="M22 11.08V12A10 10 0 1 1 16.07 2.94" stroke="currentColor" strokeWidth="2" strokeLinecap="round"/>
                  <polyline points="22 4 12 14.01 9 11.01" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"/>
                </svg>
              </div>
              <div className="stat-info">
                <span className="stat-value">{summary.activeSessions}</span>
                <span className="stat-label">활성 세션</span>
              </div>
            </button>

            <button
              type="button"
              className={`stat-card ${statusFilter === 'today' ? 'selected' : ''}`}
              onClick={() => setStatusFilter(statusFilter === 'today' ? 'all' : 'today')}
            >
              <div className="stat-icon today">
                <svg width="22" height="22" viewBox="0 0 24 24" fill="none">
                  <path d="M15 3H19A2 2 0 0 1 21 5V19A2 2 0 0 1 19 21H15" stroke="currentColor" strokeWidth="2" strokeLinecap="round"/>
                  <polyline points="10 17 15 12 10 7" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"/>
                  <line x1="15" y1="12" x2="3" y2="12" stroke="currentColor" strokeWidth="2" strokeLinecap="round"/>
                </svg>
              </div>
              <div className="stat-info">
                <span className="stat-value">{summary.todayLogins}</span>
                <span className="stat-label">오늘 로그인</span>
              </div>
            </button>

            <button
              type="button"
              className={`stat-card ${statusFilter === 'all' ? 'selected' : ''}`}
              onClick={() => setStatusFilter('all')}
            >
              <div className="stat-icon average">
                <svg width="22" height="22" viewBox="0 0 24 24" fill="none">
                  <circle cx="12" cy="12" r="10" stroke="currentColor" strokeWidth="2"/>
                  <polyline points="12 6 12 12 16 14" stroke="currentColor" strokeWidth="2" strokeLinecap="round"/>
                </svg>
              </div>
              <div className="stat-info">
                <span className="stat-value">{formatDuration(summary.avgSessionSeconds)}</span>
                <span className="stat-label">평균 세션 시간</span>
              </div>
            </button>

            <button
              type="button"
              className={`stat-card ${statusFilter === 'ended' || statusFilter === 'expired' || statusFilter === 'revoked' ? 'selected' : ''}`}
              onClick={() => setStatusFilter(statusFilter === 'ended' ? 'all' : 'ended')}
            >
              <div className="stat-icon expired">
                <svg width="22" height="22" viewBox="0 0 24 24" fill="none">
                  <circle cx="12" cy="12" r="10" stroke="currentColor" strokeWidth="2"/>
                  <line x1="15" y1="9" x2="9" y2="15" stroke="currentColor" strokeWidth="2" strokeLinecap="round"/>
                  <line x1="9" y1="9" x2="15" y2="15" stroke="currentColor" strokeWidth="2" strokeLinecap="round"/>
                </svg>
              </div>
              <div className="stat-info">
                <span className="stat-value">{endedCount}</span>
                <span className="stat-label">만료된 세션</span>
              </div>
            </button>
          </div>

          {error && <div className="sessions-alert error">{error}</div>}
          {notice && <div className="sessions-alert success">{notice}</div>}

          {/* Filters & Bulk Actions Toolbar */}
          <div className="sessions-toolbar">
            <div className="sessions-search-box">
              <svg width="16" height="16" viewBox="0 0 24 24" fill="none" aria-hidden="true">
                <circle cx="11" cy="11" r="8" stroke="currentColor" strokeWidth="2"/>
                <path d="M21 21L16.65 16.65" stroke="currentColor" strokeWidth="2" strokeLinecap="round"/>
              </svg>
              <input
                type="text"
                value={searchInput}
                onChange={(e) => setSearchInput(e.target.value)}
                placeholder="사용자명 또는 IP 주소 검색..."
                aria-label="사용자명 또는 IP 주소 검색"
              />
            </div>

            <div className="sessions-filters">
              <select
                value={statusFilter}
                onChange={(e) => setStatusFilter(e.target.value as StatusFilter)}
                aria-label="세션 상태 필터"
              >
                <option value="all">전체 상태 ({total})</option>
                <option value="active">활성 ({summary.activeSessions})</option>
                <option value="today">오늘 로그인 ({summary.todayLogins})</option>
                <option value="ended">만료/종료 ({endedCount})</option>
                <option value="expired">만료 ({summary.expiredSessions})</option>
                <option value="revoked">강제 종료 ({summary.revokedSessions})</option>
              </select>

              <select
                value={roleFilter}
                onChange={(e) => setRoleFilter(e.target.value as RoleFilter)}
                aria-label="권한 필터"
              >
                <option value="all">전체 권한</option>
                <option value="admin">관리자</option>
                <option value="user">일반 사용자</option>
              </select>

              <button
                type="button"
                className="sessions-bulk-btn danger"
                onClick={handleRevokeOthers}
                disabled={busyKey === 'revoke-others' || summary.activeSessions <= 1}
              >
                내 세션 외 전체 종료
              </button>

              <button
                type="button"
                className="sessions-bulk-btn"
                onClick={handleCleanupExpired}
                disabled={busyKey === 'cleanup' || endedCount === 0}
              >
                만료 세션 정리
              </button>
            </div>
          </div>

          {/* Web Sessions Table */}
          <div className="sessions-table-card">
            {loading && sessions.length === 0 ? (
              <div className="sessions-empty">세션 정보를 불러오는 중...</div>
            ) : sessions.length === 0 ? (
              <div className="sessions-empty">표시할 세션이 없습니다.</div>
            ) : (
              <div className="sessions-table-wrap">
                <table className="sessions-table">
                  <thead>
                    <tr>
                      <th>사용자</th>
                      <th>장비 / OS</th>
                      <th>로그인 시간</th>
                      <th>세션 시간</th>
                      <th>IP 주소</th>
                      <th>상태</th>
                      <th>액션</th>
                    </tr>
                  </thead>
                  <tbody>
                    {sessions.map((sess) => {
                      const uaInfo = parseUserAgentInfo(sess.userAgent)
                      return (
                      <tr key={sess.id} className={sess.status !== 'active' ? 'row-inactive' : ''}>
                        <td>
                          <div className="session-user-head">
                            <span className="session-username">{sess.username}</span>
                            {sess.isCurrent && <span className="session-tag current">현재</span>}
                            {sess.rememberMe && <span className="session-tag remember">30일 유지</span>}
                          </div>
                        </td>
                        <td>
                          <div className="session-device-cell" title={sess.userAgent || undefined}>
                            <span className="session-device-icon" aria-hidden="true">
                              {uaInfo.device === 'mobile' ? (
                                <svg width="16" height="16" viewBox="0 0 24 24" fill="none">
                                  <rect x="6" y="2" width="12" height="20" rx="2" stroke="currentColor" strokeWidth="2"/>
                                  <circle cx="12" cy="18" r="1" fill="currentColor"/>
                                </svg>
                              ) : uaInfo.device === 'tablet' ? (
                                <svg width="16" height="16" viewBox="0 0 24 24" fill="none">
                                  <rect x="4" y="2" width="16" height="20" rx="2" stroke="currentColor" strokeWidth="2"/>
                                  <circle cx="12" cy="18" r="1" fill="currentColor"/>
                                </svg>
                              ) : (
                                <svg width="16" height="16" viewBox="0 0 24 24" fill="none">
                                  <rect x="2" y="3" width="20" height="14" rx="2" stroke="currentColor" strokeWidth="2"/>
                                  <path d="M8 21H16M12 17V21" stroke="currentColor" strokeWidth="2" strokeLinecap="round"/>
                                </svg>
                              )}
                            </span>
                            <span className="session-device-text">
                              <strong>{uaInfo.browser}</strong>
                              <span>{uaInfo.os}</span>
                            </span>
                          </div>
                        </td>
                        <td className="tabular-cell">{formatDateTime(sess.createdAt)}</td>
                        <td className="tabular-cell">{formatDuration(sess.durationSeconds)}</td>
                        <td>
                          <code className="ip-code">{sess.ipAddress || '-'}</code>
                        </td>
                        <td>
                          <span className={`status-badge ${sess.status}`}>
                            {sess.status === 'active' ? '활성' : sess.status === 'expired' ? '만료' : '강제 종료'}
                          </span>
                        </td>
                        <td>
                          {sess.status === 'active' ? (
                            <div className="session-row-actions">
                              <button
                                type="button"
                                className="action-revoke-btn"
                                disabled={busyKey === sess.id}
                                onClick={() => handleRevokeSession(sess)}
                              >
                                {busyKey === sess.id ? '종료 중...' : '강제 종료'}
                              </button>
                              <button
                                type="button"
                                className="action-revoke-all-btn"
                                disabled={busyKey === `user-${sess.userId}`}
                                title={`${sess.username}의 모든 활성 세션 종료`}
                                onClick={() => handleRevokeUserSessions(sess)}
                              >
                                전체
                              </button>
                            </div>
                          ) : (
                            <span className="session-end-reason">
                              {sess.revokeReason || (sess.status === 'expired' ? '유효기간 만료' : '-')}
                            </span>
                          )}
                        </td>
                      </tr>
                      )
                    })}
                  </tbody>
                </table>
              </div>
            )}
          </div>
        </div>
      )}

      {activeTab === 'smb' && (
        <div role="tabpanel" aria-labelledby="sessions-tab-smb">
          <div className="sessions-stats">
            <div className="stat-card static">
              <div className={`stat-icon ${smbData?.running ? 'active' : 'expired'}`}>
                <svg width="22" height="22" viewBox="0 0 24 24" fill="none">
                  <rect x="2" y="4" width="20" height="6" rx="2" stroke="currentColor" strokeWidth="2"/>
                  <rect x="2" y="14" width="20" height="6" rx="2" stroke="currentColor" strokeWidth="2"/>
                </svg>
              </div>
              <div className="stat-info">
                <span className="stat-value">{smbData?.running ? '실행 중' : '중지됨'}</span>
                <span className="stat-label">{smbData?.version ? `Samba ${smbData.version}` : 'SMB 서비스'}</span>
              </div>
            </div>

            <div className="stat-card static">
              <div className="stat-icon today">
                <svg width="22" height="22" viewBox="0 0 24 24" fill="none">
                  <path d="M17 21V19C17 16.79 15.21 15 13 15H5C2.79 15 1 16.79 1 19V21" stroke="currentColor" strokeWidth="2"/>
                  <circle cx="9" cy="7" r="4" stroke="currentColor" strokeWidth="2"/>
                </svg>
              </div>
              <div className="stat-info">
                <span className="stat-value">{smbData?.summary?.activeSessions ?? 0}</span>
                <span className="stat-label">활성 SMB 세션</span>
              </div>
            </div>

            <div className="stat-card static">
              <div className="stat-icon average">
                <svg width="22" height="22" viewBox="0 0 24 24" fill="none">
                  <circle cx="12" cy="12" r="10" stroke="currentColor" strokeWidth="2"/>
                  <line x1="2" y1="12" x2="22" y2="12" stroke="currentColor" strokeWidth="2"/>
                </svg>
              </div>
              <div className="stat-info">
                <span className="stat-value">{smbData?.summary?.uniqueClients ?? 0}</span>
                <span className="stat-label">접속 IP</span>
              </div>
            </div>

            <div className="stat-card static">
              <div className="stat-icon expired">
                <svg width="22" height="22" viewBox="0 0 24 24" fill="none">
                  <path d="M14 2H6A2 2 0 0 0 4 4V20A2 2 0 0 0 6 22H18A2 2 0 0 0 20 20V8L14 2Z" stroke="currentColor" strokeWidth="2"/>
                </svg>
              </div>
              <div className="stat-info">
                <span className="stat-value">{smbData?.summary?.openFiles ?? 0}</span>
                <span className="stat-label">열린 파일</span>
              </div>
            </div>
          </div>

          {smbError && <div className="sessions-alert error">{smbError}</div>}
          {smbNotice && <div className="sessions-alert success">{smbNotice}</div>}

          <div className="sessions-table-card">
            <div className="sessions-card-header">
              <h2>활성 SMB 접속 세션</h2>
              <p>네트워크 드라이브(SMB/CIFS)로 접속 중인 클라이언트 목록입니다.</p>
            </div>
            {!smbData?.sessions?.length ? (
              <div className="sessions-empty">
                {smbData?.running ? '현재 접속 중인 SMB 세션이 없습니다.' : (smbData?.message || 'SMB 서비스가 중지되어 있습니다.')}
              </div>
            ) : (
              <div className="sessions-table-wrap">
                <table className="sessions-table">
                  <thead>
                    <tr>
                      <th>사용자</th>
                      <th>클라이언트 IP</th>
                      <th>공유</th>
                      <th>프로토콜 / 암호화</th>
                      <th>PID</th>
                      <th>액션</th>
                    </tr>
                  </thead>
                  <tbody>
                    {smbData.sessions.map((sess) => (
                      <tr key={`${sess.sessionId}-${sess.pid}`}>
                        <td><span className="session-username">{sess.username || '-'}</span></td>
                        <td><code className="ip-code">{sess.clientIp || '-'}</code></td>
                        <td>{sess.shares?.length ? sess.shares.join(', ') : '-'}</td>
                        <td>{sess.protocol || '-'}{sess.encryption && sess.encryption !== '-' ? ` (${sess.encryption})` : ''}</td>
                        <td><code className="ip-code">{sess.pid}</code></td>
                        <td>
                          <button
                            type="button"
                            className="action-revoke-btn"
                            disabled={disconnectingPid === sess.pid}
                            onClick={() => handleDisconnectSMB(sess)}
                          >
                            {disconnectingPid === sess.pid ? '종료 중...' : '연결 종료'}
                          </button>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </div>

          <div className="sessions-table-card">
            <div className="sessions-card-header">
              <h2>열린 파일 (잠금 현황)</h2>
              <p>현재 SMB 클라이언트가 열어두고 있는 파일 및 잠금 상태입니다.</p>
            </div>
            {!smbData?.openFiles?.length ? (
              <div className="sessions-empty">현재 SMB로 열려 있는 파일이 없습니다.</div>
            ) : (
              <div className="sessions-table-wrap">
                <table className="sessions-table">
                  <thead>
                    <tr>
                      <th>파일 경로</th>
                      <th>사용자 / IP</th>
                      <th>액세스 모드</th>
                      <th>잠금(Deny)</th>
                      <th>PID</th>
                    </tr>
                  </thead>
                  <tbody>
                    {smbData.openFiles.map((file, idx) => (
                      <tr key={`${file.pid}-${file.filename}-${idx}`}>
                        <td className="smb-path-cell">{file.filename}</td>
                        <td>{file.username || '-'}{file.clientIp ? ` (${file.clientIp})` : ''}</td>
                        <td><code className="ip-code">{file.accessMask || '-'}</code></td>
                        <td>{file.denyMode || '-'}</td>
                        <td><code className="ip-code">{file.pid}</code></td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </div>
        </div>
      )}
    </div>
  )
}

export default AdminSessions

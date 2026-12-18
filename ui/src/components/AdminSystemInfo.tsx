import { useState, useEffect, useCallback } from 'react'
import { useAuthStore } from '../stores/authStore'
import './AdminSettings.css'
import './AdminSystemInfo.css'

const API_BASE = '/api'

interface CPUInfo {
  cores: number
  usedPct: number
  load1: string
  load5: string
  load15: string
}

interface MemoryInfo {
  total: number
  used: number
  free: number
  usedPct: number
  formatted: {
    total: string
    used: string
    free: string
  }
}

interface DiskInfo {
  total: number
  used: number
  free: number
  usedPct: number
  formatted: {
    total: string
    used: string
    free: string
  }
}

interface NetworkInfo {
  rxBytes: number
  txBytes: number
  interfaces: number
  formatted: {
    rx: string
    tx: string
    total: string
  }
}

interface ProjectInfo {
  totalSize: number
  totalFiles: number
  totalFolders: number
  usersCount: number
  sharedFolders: number
  formatted: string
}

interface FolderStat {
  name: string
  path: string
  size: number
  formatted: string
  fileCount: number
  isDir: boolean
  children?: FolderStat[]
  expanded?: boolean
}

interface SystemInfo {
  hostname: string
  os: string
  arch: string
  cpus: number
  goVersion: string
  cpu?: CPUInfo
  memory: MemoryInfo
  disk: DiskInfo
  network?: NetworkInfo
  uptime: string
  serverTime: string
  dataPath: string
  projectInfo: ProjectInfo
  folderTree: FolderStat[]
}

type PollInterval = 'realtime' | '1m' | '5m' | '10m'

interface ResourceSample {
  ts: number
  cpuPct: number
  memPct: number
  diskPct: number
  rxBytes: number
  txBytes: number
  rxRateBps: number
  txRateBps: number
}

const POLL_INTERVAL_MS: Record<PollInterval, number> = {
  realtime: 3000,
  '1m': 60000,
  '5m': 300000,
  '10m': 600000,
}

const POLL_INTERVAL_OPTIONS: { value: PollInterval; label: string }[] = [
  { value: 'realtime', label: '실시간' },
  { value: '1m', label: '1분' },
  { value: '5m', label: '5분' },
  { value: '10m', label: '10분' },
]

const MAX_HISTORY_SAMPLES = 30

function formatRate(bps: number): string {
  if (!Number.isFinite(bps) || bps <= 0) return '0 B/s'
  if (bps < 1024) return `${Math.round(bps)} B/s`
  if (bps < 1024 * 1024) return `${(bps / 1024).toFixed(1)} KB/s`
  if (bps < 1024 * 1024 * 1024) return `${(bps / (1024 * 1024)).toFixed(1)} MB/s`
  return `${(bps / (1024 * 1024 * 1024)).toFixed(2)} GB/s`
}

function formatTimeHHMMSS(ts: number): string {
  const d = new Date(ts)
  const hh = String(d.getHours()).padStart(2, '0')
  const mm = String(d.getMinutes()).padStart(2, '0')
  const ss = String(d.getSeconds()).padStart(2, '0')
  return `${hh}:${mm}:${ss}`
}

interface SeriesStats {
  current: number
  avg: number
  max: number
}

function calcSeriesStats(values: number[]): SeriesStats {
  if (values.length === 0) return { current: 0, avg: 0, max: 0 }
  let sum = 0
  let max = values[0]
  for (const v of values) {
    sum += v
    if (v > max) max = v
  }
  return {
    current: values[values.length - 1],
    avg: sum / values.length,
    max,
  }
}

function buildMrtgPaths(
  values: number[],
  maxVal: number,
  plotX: number,
  plotY: number,
  plotW: number,
  plotH: number
): { linePath: string; areaPath: string } {
  const safeMax = maxVal > 0 ? maxVal : 1
  const bottomY = plotY + plotH
  const coords = values.map((v, idx) => {
    const x = plotX + (idx / (values.length - 1)) * plotW
    const clamped = Math.min(Math.max(v, 0), safeMax)
    const y = bottomY - (clamped / safeMax) * plotH
    return { x: x.toFixed(1), y: y.toFixed(1) }
  })
  const linePath = coords.map((c, i) => `${i === 0 ? 'M' : 'L'}${c.x},${c.y}`).join(' ')
  const areaPath = `M${coords[0].x},${bottomY.toFixed(1)} ${coords.map(c => `L${c.x},${c.y}`).join(' ')} L${coords[coords.length - 1].x},${bottomY.toFixed(1)} Z`
  return { linePath, areaPath }
}

function MrtgGraphsSection({ history }: { history: ResourceSample[] }) {
  const hasEnoughSamples = history.length >= 2

  // SVG coordinate system
  const svgW = 520
  const svgH = 180
  const padLeft = 58
  const padRight = 14
  const padTop = 14
  const padBottom = 26
  const plotW = svgW - padLeft - padRight
  const plotH = svgH - padTop - padBottom

  const gridRatios = [0, 0.25, 0.5, 0.75, 1]

  const startTs = hasEnoughSamples ? formatTimeHHMMSS(history[0].ts) : ''
  const midTs = hasEnoughSamples ? formatTimeHHMMSS(history[Math.floor((history.length - 1) / 2)].ts) : ''
  const endTs = hasEnoughSamples ? formatTimeHHMMSS(history[history.length - 1].ts) : ''

  // Chart 1: System resources (0% - 100%)
  const cpuValues = history.map(s => s.cpuPct)
  const memValues = history.map(s => s.memPct)
  const diskValues = history.map(s => s.diskPct)
  const cpuStats = calcSeriesStats(cpuValues)
  const memStats = calcSeriesStats(memValues)

  const cpuPaths = hasEnoughSamples ? buildMrtgPaths(cpuValues, 100, padLeft, padTop, plotW, plotH) : null
  const memPaths = hasEnoughSamples ? buildMrtgPaths(memValues, 100, padLeft, padTop, plotW, plotH) : null
  const diskPaths = hasEnoughSamples ? buildMrtgPaths(diskValues, 100, padLeft, padTop, plotW, plotH) : null

  // Chart 2: Network traffic (RX / TX in B/s)
  const rxValues = history.map(s => s.rxRateBps)
  const txValues = history.map(s => s.txRateBps)
  const rxStats = calcSeriesStats(rxValues)
  const txStats = calcSeriesStats(txValues)
  const maxNetRate = Math.max(rxStats.max, txStats.max, 1024)

  const rxPaths = hasEnoughSamples ? buildMrtgPaths(rxValues, maxNetRate, padLeft, padTop, plotW, plotH) : null
  const txPaths = hasEnoughSamples ? buildMrtgPaths(txValues, maxNetRate, padLeft, padTop, plotW, plotH) : null

  return (
    <div className="si-mrtg-grid">
      {/* Chart 1: System Resource Trend */}
      <div className="si-mrtg-card">
        <div className="si-mrtg-header">
          <div className="si-mrtg-title-group">
            <h3 className="si-mrtg-title">시스템 리소스 추이</h3>
            <span className="si-mrtg-subtitle">CPU / 메모리 / 디스크 (%)</span>
          </div>
          <span className="si-mrtg-samples">{history.length}/{MAX_HISTORY_SAMPLES} 샘플</span>
        </div>

        {hasEnoughSamples && cpuPaths && memPaths && diskPaths ? (
          <div className="si-mrtg-chart-wrap">
            <svg
              className="si-mrtg-svg"
              viewBox={`0 0 ${svgW} ${svgH}`}
              role="img"
              aria-label="시스템 리소스 추이 그래프"
            >
              {/* Horizontal gridlines & Y-axis labels */}
              {gridRatios.map(r => {
                const y = padTop + plotH - r * plotH
                const pctLabel = `${Math.round(r * 100)}%`
                return (
                  <g key={r}>
                    <line
                      className="si-mrtg-gridline"
                      x1={padLeft}
                      y1={y}
                      x2={padLeft + plotW}
                      y2={y}
                    />
                    <text
                      className="si-mrtg-axis-label"
                      x={padLeft - 8}
                      y={y + 3.5}
                      textAnchor="end"
                    >
                      {pctLabel}
                    </text>
                  </g>
                )
              })}

              {/* Series: CPU filled area + line, Memory crisp line, Disk subtle dashed line */}
              <path className="si-mrtg-area-success" d={cpuPaths.areaPath} />
              <path className="si-mrtg-line-success" d={cpuPaths.linePath} />
              <path className="si-mrtg-line-warning" d={diskPaths.linePath} />
              <path className="si-mrtg-line-primary" d={memPaths.linePath} />

              {/* X-axis timestamps */}
              <text className="si-mrtg-axis-label" x={padLeft} y={svgH - 6} textAnchor="start">
                {startTs}
              </text>
              <text className="si-mrtg-axis-label" x={padLeft + plotW / 2} y={svgH - 6} textAnchor="middle">
                {midTs}
              </text>
              <text className="si-mrtg-axis-label" x={padLeft + plotW} y={svgH - 6} textAnchor="end">
                {endTs}
              </text>
            </svg>
          </div>
        ) : (
          <div className="si-mrtg-empty">
            <span className="si-live-dot" aria-hidden="true" />
            <span>실시간 데이터 수집 중...</span>
          </div>
        )}

        <div className="si-mrtg-legend">
          <span className="si-mrtg-legend-item">
            <span className="si-mrtg-swatch area-success" aria-hidden="true" />
            <span>CPU</span>
          </span>
          <span className="si-mrtg-legend-item">
            <span className="si-mrtg-swatch line-primary" aria-hidden="true" />
            <span>메모리</span>
          </span>
          <span className="si-mrtg-legend-item">
            <span className="si-mrtg-swatch dashed-warning" aria-hidden="true" />
            <span>디스크</span>
          </span>
        </div>

        <div className="si-mrtg-stats">
          <div className="si-mrtg-stat-row">
            <span className="si-mrtg-stat-name success">CPU</span>
            <span className="si-mrtg-stat-cell">
              <span className="si-mrtg-stat-label">현재</span>
              <span className="si-mrtg-stat-value">{cpuStats.current.toFixed(1)}%</span>
            </span>
            <span className="si-mrtg-stat-cell">
              <span className="si-mrtg-stat-label">평균</span>
              <span className="si-mrtg-stat-value">{cpuStats.avg.toFixed(1)}%</span>
            </span>
            <span className="si-mrtg-stat-cell">
              <span className="si-mrtg-stat-label">최대</span>
              <span className="si-mrtg-stat-value">{cpuStats.max.toFixed(1)}%</span>
            </span>
          </div>
          <div className="si-mrtg-stat-row">
            <span className="si-mrtg-stat-name primary">메모리</span>
            <span className="si-mrtg-stat-cell">
              <span className="si-mrtg-stat-label">현재</span>
              <span className="si-mrtg-stat-value">{memStats.current.toFixed(1)}%</span>
            </span>
            <span className="si-mrtg-stat-cell">
              <span className="si-mrtg-stat-label">평균</span>
              <span className="si-mrtg-stat-value">{memStats.avg.toFixed(1)}%</span>
            </span>
            <span className="si-mrtg-stat-cell">
              <span className="si-mrtg-stat-label">최대</span>
              <span className="si-mrtg-stat-value">{memStats.max.toFixed(1)}%</span>
            </span>
          </div>
        </div>
      </div>

      {/* Chart 2: Network Traffic (MRTG RX / TX) */}
      <div className="si-mrtg-card">
        <div className="si-mrtg-header">
          <div className="si-mrtg-title-group">
            <h3 className="si-mrtg-title">네트워크 트래픽</h3>
            <span className="si-mrtg-subtitle">MRTG RX / TX</span>
          </div>
          <span className="si-mrtg-samples">{history.length}/{MAX_HISTORY_SAMPLES} 샘플</span>
        </div>

        {hasEnoughSamples && rxPaths && txPaths ? (
          <div className="si-mrtg-chart-wrap">
            <svg
              className="si-mrtg-svg"
              viewBox={`0 0 ${svgW} ${svgH}`}
              role="img"
              aria-label="네트워크 트래픽 MRTG 그래프"
            >
              {/* Horizontal gridlines & dynamic Y-axis labels */}
              {gridRatios.map(r => {
                const y = padTop + plotH - r * plotH
                const rateLabel = r === 0 ? '0 B/s' : formatRate(maxNetRate * r)
                return (
                  <g key={r}>
                    <line
                      className="si-mrtg-gridline"
                      x1={padLeft}
                      y1={y}
                      x2={padLeft + plotW}
                      y2={y}
                    />
                    <text
                      className="si-mrtg-axis-label"
                      x={padLeft - 8}
                      y={y + 3.5}
                      textAnchor="end"
                    >
                      {rateLabel}
                    </text>
                  </g>
                )
              })}

              {/* Classic MRTG: Green filled area for RX (In), Blue crisp line for TX (Out) */}
              <path className="si-mrtg-area-success" d={rxPaths.areaPath} />
              <path className="si-mrtg-line-success" d={rxPaths.linePath} />
              <path className="si-mrtg-line-primary" d={txPaths.linePath} />

              {/* X-axis timestamps */}
              <text className="si-mrtg-axis-label" x={padLeft} y={svgH - 6} textAnchor="start">
                {startTs}
              </text>
              <text className="si-mrtg-axis-label" x={padLeft + plotW / 2} y={svgH - 6} textAnchor="middle">
                {midTs}
              </text>
              <text className="si-mrtg-axis-label" x={padLeft + plotW} y={svgH - 6} textAnchor="end">
                {endTs}
              </text>
            </svg>
          </div>
        ) : (
          <div className="si-mrtg-empty">
            <span className="si-live-dot" aria-hidden="true" />
            <span>실시간 데이터 수집 중...</span>
          </div>
        )}

        <div className="si-mrtg-legend">
          <span className="si-mrtg-legend-item">
            <span className="si-mrtg-swatch area-success" aria-hidden="true" />
            <span>수신 (RX / In)</span>
          </span>
          <span className="si-mrtg-legend-item">
            <span className="si-mrtg-swatch line-primary" aria-hidden="true" />
            <span>송신 (TX / Out)</span>
          </span>
        </div>

        <div className="si-mrtg-stats">
          <div className="si-mrtg-stat-row">
            <span className="si-mrtg-stat-name success">수신 (RX)</span>
            <span className="si-mrtg-stat-cell">
              <span className="si-mrtg-stat-label">현재</span>
              <span className="si-mrtg-stat-value">{formatRate(rxStats.current)}</span>
            </span>
            <span className="si-mrtg-stat-cell">
              <span className="si-mrtg-stat-label">평균</span>
              <span className="si-mrtg-stat-value">{formatRate(rxStats.avg)}</span>
            </span>
            <span className="si-mrtg-stat-cell">
              <span className="si-mrtg-stat-label">최대</span>
              <span className="si-mrtg-stat-value">{formatRate(rxStats.max)}</span>
            </span>
          </div>
          <div className="si-mrtg-stat-row">
            <span className="si-mrtg-stat-name primary">송신 (TX)</span>
            <span className="si-mrtg-stat-cell">
              <span className="si-mrtg-stat-label">현재</span>
              <span className="si-mrtg-stat-value">{formatRate(txStats.current)}</span>
            </span>
            <span className="si-mrtg-stat-cell">
              <span className="si-mrtg-stat-label">평균</span>
              <span className="si-mrtg-stat-value">{formatRate(txStats.avg)}</span>
            </span>
            <span className="si-mrtg-stat-cell">
              <span className="si-mrtg-stat-label">최대</span>
              <span className="si-mrtg-stat-value">{formatRate(txStats.max)}</span>
            </span>
          </div>
        </div>
      </div>
    </div>
  )
}

function AdminSystemInfo() {
  const { user: currentUser, token } = useAuthStore()
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [systemInfo, setSystemInfo] = useState<SystemInfo | null>(null)
  const [expandedPaths, setExpandedPaths] = useState<Set<string>>(new Set())
  const [loadingPaths, setLoadingPaths] = useState<Set<string>>(new Set())
  const [activeTab, setActiveTab] = useState<'overview' | 'resources' | 'stats' | 'storage'>('overview')
  const [pollInterval, setPollInterval] = useState<PollInterval>('realtime')
  const [lastUpdatedTs, setLastUpdatedTs] = useState<number | null>(null)
  const [resourceHistory, setResourceHistory] = useState<ResourceSample[]>([])

  const loadSystemInfo = useCallback(async () => {
    if (!token) return

    try {
      const response = await fetch(`${API_BASE}/admin/system-info`, {
        headers: { Authorization: `Bearer ${token}` }
      })

      if (!response.ok) {
        throw new Error('Failed to fetch system info')
      }

      const result = await response.json()
      const data: SystemInfo = result.data
      const now = Date.now()
      setSystemInfo(data)
      setLastUpdatedTs(now)
      setResourceHistory(prev => {
        const last = prev.length > 0 ? prev[prev.length - 1] : null
        const rxBytes = data.network?.rxBytes ?? 0
        const txBytes = data.network?.txBytes ?? 0
        const elapsedSec = last ? Math.max((now - last.ts) / 1000, 0.1) : 0
        const rxRateBps = last && elapsedSec > 0 ? Math.max(0, (rxBytes - last.rxBytes) / elapsedSec) : 0
        const txRateBps = last && elapsedSec > 0 ? Math.max(0, (txBytes - last.txBytes) / elapsedSec) : 0
        const sample: ResourceSample = {
          ts: now,
          cpuPct: data.cpu?.usedPct ?? 0,
          memPct: data.memory.usedPct,
          diskPct: data.disk.usedPct,
          rxBytes,
          txBytes,
          rxRateBps,
          txRateBps,
        }
        const next = [...prev, sample]
        return next.length > MAX_HISTORY_SAMPLES ? next.slice(next.length - MAX_HISTORY_SAMPLES) : next
      })
      setError(null)
    } catch (err) {
      setError('시스템 정보를 불러오는데 실패했습니다.')
      console.error(err)
    } finally {
      setLoading(false)
    }
  }, [token])

  useEffect(() => {
    loadSystemInfo()
    const intervalMs = activeTab === 'resources' ? POLL_INTERVAL_MS[pollInterval] : 30000
    const interval = setInterval(loadSystemInfo, intervalMs)
    return () => clearInterval(interval)
  }, [loadSystemInfo, activeTab, pollInterval])

  // ESC key to close expanded folders
  useEffect(() => {
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setExpandedPaths(new Set())
      }
    }
    document.addEventListener('keydown', handleKeyDown)
    return () => document.removeEventListener('keydown', handleKeyDown)
  }, [])

  const toggleFolder = async (path: string) => {
    const newExpanded = new Set(expandedPaths)

    if (newExpanded.has(path)) {
      newExpanded.delete(path)
      setExpandedPaths(newExpanded)
    } else {
      // Load children if not already loaded
      newExpanded.add(path)
      setExpandedPaths(newExpanded)

      // Fetch children for this folder
      setLoadingPaths(prev => new Set([...prev, path]))
      try {
        const response = await fetch(`${API_BASE}/admin/system-info/tree?path=${encodeURIComponent(path)}&depth=1`, {
          headers: { Authorization: `Bearer ${token}` }
        })
        if (response.ok) {
          const result = await response.json()
          setSystemInfo(prev => {
            if (!prev) return prev
            return {
              ...prev,
              folderTree: updateFolderChildren(prev.folderTree, path, result.data)
            }
          })
        }
      } catch (err) {
        console.error('Failed to load folder children:', err)
      } finally {
        setLoadingPaths(prev => {
          const newSet = new Set(prev)
          newSet.delete(path)
          return newSet
        })
      }
    }
  }

  const updateFolderChildren = (folders: FolderStat[], path: string, children: FolderStat[]): FolderStat[] => {
    return folders.map(folder => {
      if (folder.path === path) {
        return { ...folder, children }
      }
      if (folder.children) {
        return { ...folder, children: updateFolderChildren(folder.children, path, children) }
      }
      return folder
    })
  }

  const renderFolderTree = (folders: FolderStat[], depth: number = 0) => {
    return folders.map(folder => {
      const isExpanded = expandedPaths.has(folder.path)
      const isLoading = loadingPaths.has(folder.path)

      return (
        <div key={folder.path} className="folder-tree-item" style={{ paddingLeft: depth * 20 }}>
          <div
            className={`folder-tree-row ${folder.isDir ? 'is-dir' : ''} ${isExpanded ? 'expanded' : ''}`}
            onClick={() => folder.isDir && toggleFolder(folder.path)}
          >
            <span className="folder-icon">
              {folder.isDir ? (
                isLoading ? (
                  <div className="folder-spinner" />
                ) : (
                  <svg width="16" height="16" viewBox="0 0 24 24" fill="none">
                    <path
                      d={isExpanded
                        ? "M19 9L12 16L5 9"
                        : "M9 5L16 12L9 19"
                      }
                      stroke="currentColor"
                      strokeWidth="2"
                      strokeLinecap="round"
                      strokeLinejoin="round"
                    />
                  </svg>
                )
              ) : (
                <svg width="16" height="16" viewBox="0 0 24 24" fill="none">
                  <path
                    d="M14 2H6C4.89543 2 4 2.89543 4 4V20C4 21.1046 4.89543 22 6 22H18C19.1046 22 20 21.1046 20 20V8L14 2Z"
                    stroke="currentColor"
                    strokeWidth="2"
                    strokeLinecap="round"
                    strokeLinejoin="round"
                  />
                </svg>
              )}
            </span>
            <span className="folder-name">{folder.name}</span>
            <span className="folder-size">{folder.formatted}</span>
            <span className="folder-count">{folder.fileCount.toLocaleString()} files</span>
          </div>
          {isExpanded && folder.children && folder.children.length > 0 && (
            <div className="folder-children">
              {renderFolderTree(folder.children, depth + 1)}
            </div>
          )}
        </div>
      )
    })
  }

  if (!currentUser?.isAdmin) {
    return (
      <div className="si-container">
        <div className="si-access-denied">
          <div className="si-denied-icon">
            <svg width="40" height="40" viewBox="0 0 24 24" fill="none">
              <circle cx="12" cy="12" r="10" stroke="currentColor" strokeWidth="2"/>
              <path d="M15 9L9 15M9 9L15 15" stroke="currentColor" strokeWidth="2" strokeLinecap="round"/>
            </svg>
          </div>
          <h2>접근 권한 없음</h2>
          <p>시스템 정보는 관리자만 확인할 수 있습니다.</p>
        </div>
      </div>
    )
  }

  if (loading) {
    return (
      <div className="si-container">
        <div className="si-loading">
          <div className="si-loading-spinner" />
          <span>시스템 정보를 불러오는 중...</span>
        </div>
      </div>
    )
  }

  if (error || !systemInfo) {
    return (
      <div className="si-container">
        <div className="si-error">
          <div className="si-error-icon">
            <svg width="40" height="40" viewBox="0 0 24 24" fill="none">
              <circle cx="12" cy="12" r="10" stroke="currentColor" strokeWidth="2"/>
              <path d="M12 8V12M12 16H12.01" stroke="currentColor" strokeWidth="2" strokeLinecap="round"/>
            </svg>
          </div>
          <h2>오류 발생</h2>
          <p>{error}</p>
          <button onClick={loadSystemInfo} className="si-retry-btn">다시 시도</button>
        </div>
      </div>
    )
  }

  return (
    <div className="si-container">
      {/* Header */}
      <div className="si-header">
        <div className="si-header-icon">
          <svg width="28" height="28" viewBox="0 0 24 24" fill="none">
            <rect x="2" y="3" width="20" height="14" rx="2" stroke="currentColor" strokeWidth="2"/>
            <path d="M8 21H16M12 17V21" stroke="currentColor" strokeWidth="2" strokeLinecap="round"/>
          </svg>
        </div>
        <div className="si-header-text">
          <h1>서버 정보</h1>
          <p>시스템 상태 및 리소스 사용량을 확인합니다</p>
        </div>
        <button onClick={loadSystemInfo} className="si-refresh-btn" title="새로고침">
          <svg width="20" height="20" viewBox="0 0 24 24" fill="none">
            <path d="M1 4V10H7" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"/>
            <path d="M23 20V14H17" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"/>
            <path d="M20.49 9A9 9 0 005.64 5.64L1 10M23 14L18.36 18.36A9 9 0 013.51 15" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"/>
          </svg>
        </button>
      </div>

      <div className="si-content">
        <div className="as-tabs" role="tablist" aria-label="서버 정보 분류">
          <button
            id="si-tab-overview"
            type="button"
            role="tab"
            aria-selected={activeTab === 'overview'}
            aria-controls="si-panel-overview"
            className={`as-tab ${activeTab === 'overview' ? 'active' : ''}`}
            onClick={() => setActiveTab('overview')}
          >
            서버 개요
          </button>
          <button
            id="si-tab-resources"
            type="button"
            role="tab"
            aria-selected={activeTab === 'resources'}
            aria-controls="si-panel-resources"
            className={`as-tab ${activeTab === 'resources' ? 'active' : ''}`}
            onClick={() => setActiveTab('resources')}
          >
            리소스 사용량
          </button>
          <button
            id="si-tab-stats"
            type="button"
            role="tab"
            aria-selected={activeTab === 'stats'}
            aria-controls="si-panel-stats"
            className={`as-tab ${activeTab === 'stats' ? 'active' : ''}`}
            onClick={() => setActiveTab('stats')}
          >
            프로젝트 통계
          </button>
          <button
            id="si-tab-storage"
            type="button"
            role="tab"
            aria-selected={activeTab === 'storage'}
            aria-controls="si-panel-storage"
            className={`as-tab ${activeTab === 'storage' ? 'active' : ''}`}
            onClick={() => setActiveTab('storage')}
          >
            폴더별 용량
          </button>
        </div>

        {/* Server Overview */}
        {activeTab === 'overview' && (
        <div className="as-tab-panel" role="tabpanel" id="si-panel-overview" aria-labelledby="si-tab-overview">
        <div className="si-section">
          <div className="si-section-header">
            <div className="si-section-icon server">
              <svg width="24" height="24" viewBox="0 0 24 24" fill="none">
                <rect x="2" y="2" width="20" height="8" rx="2" stroke="currentColor" strokeWidth="2"/>
                <rect x="2" y="14" width="20" height="8" rx="2" stroke="currentColor" strokeWidth="2"/>
                <circle cx="6" cy="6" r="1" fill="currentColor"/>
                <circle cx="6" cy="18" r="1" fill="currentColor"/>
              </svg>
            </div>
            <div className="si-section-text">
              <h2>서버 개요</h2>
              <p>현재 서버의 기본 정보</p>
            </div>
          </div>
          <div className="si-section-content">
            <div className="si-info-grid">
              <div className="si-info-item">
                <span className="si-info-label">호스트명</span>
                <span className="si-info-value">{systemInfo.hostname}</span>
              </div>
              <div className="si-info-item">
                <span className="si-info-label">운영체제</span>
                <span className="si-info-value">{systemInfo.os} / {systemInfo.arch}</span>
              </div>
              <div className="si-info-item">
                <span className="si-info-label">CPU 코어</span>
                <span className="si-info-value">{systemInfo.cpus}개</span>
              </div>
              <div className="si-info-item">
                <span className="si-info-label">Go 버전</span>
                <span className="si-info-value">{systemInfo.goVersion}</span>
              </div>
              <div className="si-info-item">
                <span className="si-info-label">서버 가동 시간</span>
                <span className="si-info-value">{systemInfo.uptime}</span>
              </div>
              <div className="si-info-item">
                <span className="si-info-label">서버 시간</span>
                <span className="si-info-value">{systemInfo.serverTime}</span>
              </div>
            </div>
          </div>
        </div>

        </div>
        )}

        {/* Resource Usage */}
        {activeTab === 'resources' && (
        <div className="as-tab-panel" role="tabpanel" id="si-panel-resources" aria-labelledby="si-tab-resources">
        <div className="si-section">
          <div className="si-section-header">
            <div className="si-section-icon resource">
              <svg width="24" height="24" viewBox="0 0 24 24" fill="none">
                <path d="M18 20V10M12 20V4M6 20V14" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"/>
              </svg>
            </div>
            <div className="si-section-text">
              <h2>리소스 사용량</h2>
              <p>CPU, 메모리, 디스크 및 네트워크 사용 현황</p>
            </div>
            <div className="si-interval-controls">
              {lastUpdatedTs !== null && (
                <span className="si-last-updated" title="마지막 갱신 시각">
                  {formatTimeHHMMSS(lastUpdatedTs)}
                </span>
              )}
              <div className="si-interval-pills" role="group" aria-label="갱신 주기">
                {POLL_INTERVAL_OPTIONS.map(opt => (
                  <button
                    key={opt.value}
                    type="button"
                    className={`si-interval-pill ${pollInterval === opt.value ? 'active' : ''}`}
                    aria-pressed={pollInterval === opt.value}
                    onClick={() => setPollInterval(opt.value)}
                  >
                    {opt.value === 'realtime' && <span className="si-live-dot" aria-hidden="true" />}
                    <span>{opt.label}</span>
                  </button>
                ))}
              </div>
            </div>
          </div>
          <div className="si-section-content">
            <div className="si-resource-cards">
              {/* CPU */}
              {systemInfo.cpu && (
                <div className="si-resource-card">
                  <div className="si-resource-header">
                    <div className="si-resource-icon cpu">
                      <svg width="20" height="20" viewBox="0 0 24 24" fill="none">
                        <rect x="4" y="4" width="16" height="16" rx="2" stroke="currentColor" strokeWidth="2"/>
                        <rect x="9" y="9" width="6" height="6" stroke="currentColor" strokeWidth="2"/>
                        <path d="M9 1V4M15 1V4M9 20V23M15 20V23M20 9H23M20 14H23M1 9H4M1 14H4" stroke="currentColor" strokeWidth="2" strokeLinecap="round"/>
                      </svg>
                    </div>
                    <span className="si-resource-title">CPU ({systemInfo.cpu.cores} 코어)</span>
                  </div>
                  <div className="si-resource-bar">
                    <div
                      className="si-resource-bar-fill cpu"
                      style={{ width: `${Math.min(systemInfo.cpu.usedPct, 100)}%` }}
                    />
                  </div>
                  <div className="si-resource-stats">
                    <div className="si-resource-stat">
                      <span className="stat-label">1분 로드</span>
                      <span className="stat-value">{systemInfo.cpu.load1}</span>
                    </div>
                    <div className="si-resource-stat">
                      <span className="stat-label">5분 로드</span>
                      <span className="stat-value">{systemInfo.cpu.load5}</span>
                    </div>
                    <div className="si-resource-stat">
                      <span className="stat-label">15분 로드</span>
                      <span className="stat-value">{systemInfo.cpu.load15}</span>
                    </div>
                  </div>
                  <div className="si-resource-pct">{systemInfo.cpu.usedPct.toFixed(1)}% 사용</div>
                </div>
              )}

              {/* Memory */}
              <div className="si-resource-card">
                <div className="si-resource-header">
                  <div className="si-resource-icon memory">
                    <svg width="20" height="20" viewBox="0 0 24 24" fill="none">
                      <rect x="4" y="4" width="16" height="16" rx="2" stroke="currentColor" strokeWidth="2"/>
                      <path d="M9 9H15M9 12H15M9 15H12" stroke="currentColor" strokeWidth="2" strokeLinecap="round"/>
                    </svg>
                  </div>
                  <span className="si-resource-title">메모리 (RAM)</span>
                </div>
                <div className="si-resource-bar">
                  <div
                    className="si-resource-bar-fill memory"
                    style={{ width: `${Math.min(systemInfo.memory.usedPct, 100)}%` }}
                  />
                </div>
                <div className="si-resource-stats">
                  <div className="si-resource-stat">
                    <span className="stat-label">사용</span>
                    <span className="stat-value">{systemInfo.memory.formatted.used}</span>
                  </div>
                  <div className="si-resource-stat">
                    <span className="stat-label">여유</span>
                    <span className="stat-value">{systemInfo.memory.formatted.free}</span>
                  </div>
                  <div className="si-resource-stat">
                    <span className="stat-label">전체</span>
                    <span className="stat-value">{systemInfo.memory.formatted.total}</span>
                  </div>
                </div>
                <div className="si-resource-pct">{systemInfo.memory.usedPct.toFixed(1)}% 사용</div>
              </div>

              {/* Disk */}
              <div className="si-resource-card">
                <div className="si-resource-header">
                  <div className="si-resource-icon disk">
                    <svg width="20" height="20" viewBox="0 0 24 24" fill="none">
                      <ellipse cx="12" cy="5" rx="9" ry="3" stroke="currentColor" strokeWidth="2"/>
                      <path d="M21 12C21 13.6569 16.9706 15 12 15C7.02944 15 3 13.6569 3 12" stroke="currentColor" strokeWidth="2"/>
                      <path d="M3 5V19C3 20.6569 7.02944 22 12 22C16.9706 22 21 20.6569 21 19V5" stroke="currentColor" strokeWidth="2"/>
                    </svg>
                  </div>
                  <span className="si-resource-title">디스크</span>
                </div>
                <div className="si-resource-bar">
                  <div
                    className="si-resource-bar-fill disk"
                    style={{ width: `${Math.min(systemInfo.disk.usedPct, 100)}%` }}
                  />
                </div>
                <div className="si-resource-stats">
                  <div className="si-resource-stat">
                    <span className="stat-label">사용</span>
                    <span className="stat-value">{systemInfo.disk.formatted.used}</span>
                  </div>
                  <div className="si-resource-stat">
                    <span className="stat-label">여유</span>
                    <span className="stat-value">{systemInfo.disk.formatted.free}</span>
                  </div>
                  <div className="si-resource-stat">
                    <span className="stat-label">전체</span>
                    <span className="stat-value">{systemInfo.disk.formatted.total}</span>
                  </div>
                </div>
                <div className="si-resource-pct">{systemInfo.disk.usedPct.toFixed(1)}% 사용</div>
              </div>

              {/* Network */}
              {systemInfo.network && (() => {
                const latestSample = resourceHistory.length > 0 ? resourceHistory[resourceHistory.length - 1] : null
                return (
                <div className="si-resource-card">
                  <div className="si-resource-header">
                    <div className="si-resource-icon network">
                      <svg width="20" height="20" viewBox="0 0 24 24" fill="none">
                        <path d="M12 20V10M12 10L8 14M12 10L16 14" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"/>
                        <path d="M5 10C3.89543 10 3 9.10457 3 8V6C3 4.89543 3.89543 4 5 4H19C20.1046 4 21 4.89543 21 6V8C21 9.10457 20.1046 10 19 10" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"/>
                      </svg>
                    </div>
                    <span className="si-resource-title">네트워크</span>
                  </div>
                  <div className="si-resource-bar">
                    <div
                      className="si-resource-bar-fill network"
                      style={{
                        width: `${systemInfo.network.rxBytes + systemInfo.network.txBytes > 0
                          ? Math.min(Math.round((systemInfo.network.rxBytes / (systemInfo.network.rxBytes + systemInfo.network.txBytes)) * 100), 100)
                          : 0}%`,
                      }}
                    />
                  </div>
                  <div className="si-resource-stats">
                    <div className="si-resource-stat">
                      <span className="stat-label">수신 (RX)</span>
                      <span className="stat-value">{systemInfo.network.formatted.rx}</span>
                    </div>
                    <div className="si-resource-stat">
                      <span className="stat-label">송신 (TX)</span>
                      <span className="stat-value">{systemInfo.network.formatted.tx}</span>
                    </div>
                    <div className="si-resource-stat">
                      <span className="stat-label">합계</span>
                      <span className="stat-value">{systemInfo.network.formatted.total}</span>
                    </div>
                  </div>
                  <div className="si-resource-pct">
                    {latestSample && resourceHistory.length >= 2
                      ? `RX ${formatRate(latestSample.rxRateBps)} · TX ${formatRate(latestSample.txRateBps)} · 인터페이스 ${systemInfo.network.interfaces}개`
                      : `활성 인터페이스 ${systemInfo.network.interfaces}개`}
                  </div>
                </div>
                )
              })()}
            </div>
          </div>
        </div>

        {/* MRTG Graphs Section (separate card below the 4 resource cards) */}
        <div className="si-section">
          <div className="si-section-header">
            <div className="si-section-icon resource">
              <svg width="24" height="24" viewBox="0 0 24 24" fill="none">
                <path d="M3 3V21H21" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"/>
                <path d="M7 15L11 10L15 13L20 7" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"/>
              </svg>
            </div>
            <div className="si-section-text">
              <h2>실시간 추이 그래프 (MRTG)</h2>
              <p>시스템 리소스 추이 및 네트워크 트래픽 현황</p>
            </div>
          </div>
          <div className="si-section-content">
            <MrtgGraphsSection history={resourceHistory} />
          </div>
        </div>

        </div>
        )}

        {/* Project Statistics */}
        {activeTab === 'stats' && (
        <div className="as-tab-panel" role="tabpanel" id="si-panel-stats" aria-labelledby="si-tab-stats">
        <div className="si-section">
          <div className="si-section-header">
            <div className="si-section-icon project">
              <svg width="24" height="24" viewBox="0 0 24 24" fill="none">
                <path d="M22 19C22 20.1046 21.1046 21 20 21H4C2.89543 21 2 20.1046 2 19V5C2 3.89543 2.89543 3 4 3H9L11 6H20C21.1046 6 22 6.89543 22 8V19Z" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"/>
              </svg>
            </div>
            <div className="si-section-text">
              <h2>프로젝트 통계</h2>
              <p>FileHatch 사용 현황</p>
            </div>
          </div>
          <div className="si-section-content">
            <div className="si-stats-grid">
              <div className="si-stat-card">
                <div className="si-stat-icon files">
                  <svg width="24" height="24" viewBox="0 0 24 24" fill="none">
                    <path d="M14 2H6C4.89543 2 4 2.89543 4 4V20C4 21.1046 4.89543 22 6 22H18C19.1046 22 20 21.1046 20 20V8L14 2Z" stroke="currentColor" strokeWidth="2"/>
                    <path d="M14 2V8H20" stroke="currentColor" strokeWidth="2"/>
                  </svg>
                </div>
                <div className="si-stat-value">{systemInfo.projectInfo.totalFiles.toLocaleString()}</div>
                <div className="si-stat-label">전체 파일</div>
              </div>
              <div className="si-stat-card">
                <div className="si-stat-icon folders">
                  <svg width="24" height="24" viewBox="0 0 24 24" fill="none">
                    <path d="M22 19C22 20.1046 21.1046 21 20 21H4C2.89543 21 2 20.1046 2 19V5C2 3.89543 2.89543 3 4 3H9L11 6H20C21.1046 6 22 6.89543 22 8V19Z" stroke="currentColor" strokeWidth="2"/>
                  </svg>
                </div>
                <div className="si-stat-value">{systemInfo.projectInfo.totalFolders.toLocaleString()}</div>
                <div className="si-stat-label">전체 폴더</div>
              </div>
              <div className="si-stat-card">
                <div className="si-stat-icon storage">
                  <svg width="24" height="24" viewBox="0 0 24 24" fill="none">
                    <ellipse cx="12" cy="5" rx="9" ry="3" stroke="currentColor" strokeWidth="2"/>
                    <path d="M3 5V19C3 20.6569 7.02944 22 12 22C16.9706 22 21 20.6569 21 19V5" stroke="currentColor" strokeWidth="2"/>
                  </svg>
                </div>
                <div className="si-stat-value">{systemInfo.projectInfo.formatted}</div>
                <div className="si-stat-label">총 사용량</div>
              </div>
              <div className="si-stat-card">
                <div className="si-stat-icon users">
                  <svg width="24" height="24" viewBox="0 0 24 24" fill="none">
                    <path d="M17 21V19C17 16.7909 15.2091 15 13 15H5C2.79086 15 1 16.7909 1 19V21" stroke="currentColor" strokeWidth="2"/>
                    <circle cx="9" cy="7" r="4" stroke="currentColor" strokeWidth="2"/>
                    <path d="M23 21V19C22.9986 17.1771 21.765 15.5857 20 15.13" stroke="currentColor" strokeWidth="2"/>
                    <path d="M16 3.13C17.7699 3.58317 19.0078 5.17799 19.0078 7.005C19.0078 8.83201 17.7699 10.4268 16 10.88" stroke="currentColor" strokeWidth="2"/>
                  </svg>
                </div>
                <div className="si-stat-value">{systemInfo.projectInfo.usersCount}</div>
                <div className="si-stat-label">등록 사용자</div>
              </div>
              <div className="si-stat-card">
                <div className="si-stat-icon shared">
                  <svg width="24" height="24" viewBox="0 0 24 24" fill="none">
                    <circle cx="18" cy="5" r="3" stroke="currentColor" strokeWidth="2"/>
                    <circle cx="6" cy="12" r="3" stroke="currentColor" strokeWidth="2"/>
                    <circle cx="18" cy="19" r="3" stroke="currentColor" strokeWidth="2"/>
                    <path d="M8.59 13.51L15.42 17.49M15.41 6.51L8.59 10.49" stroke="currentColor" strokeWidth="2"/>
                  </svg>
                </div>
                <div className="si-stat-value">{systemInfo.projectInfo.sharedFolders}</div>
                <div className="si-stat-label">공유 폴더</div>
              </div>
            </div>
          </div>
        </div>

        </div>
        )}

        {/* Folder Tree */}
        {activeTab === 'storage' && (
        <div className="as-tab-panel" role="tabpanel" id="si-panel-storage" aria-labelledby="si-tab-storage">
        <div className="si-section">
          <div className="si-section-header">
            <div className="si-section-icon tree">
              <svg width="24" height="24" viewBox="0 0 24 24" fill="none">
                <path d="M3 3V21H21" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"/>
                <path d="M7 14L11 10L15 14L21 8" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"/>
              </svg>
            </div>
            <div className="si-section-text">
              <h2>폴더별 용량</h2>
              <p>데이터 폴더 사용량 분석 (클릭하여 하위 폴더 확인)</p>
            </div>
          </div>
          <div className="si-section-content">
            <div className="si-folder-tree">
              <div className="folder-tree-header">
                <span className="folder-tree-col name">이름</span>
                <span className="folder-tree-col size">크기</span>
                <span className="folder-tree-col count">파일 수</span>
              </div>
              <div className="folder-tree-body">
                {renderFolderTree(systemInfo.folderTree)}
              </div>
            </div>
          </div>
        </div>
        </div>
        )}
      </div>
    </div>
  )
}

export default AdminSystemInfo

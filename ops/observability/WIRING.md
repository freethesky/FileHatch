# api/main.go 배선 안내 (코디네이터용)

`api/observability`는 새 Go 의존성을 추가하지 않습니다(echo, 표준 라이브러리만 사용).

## 1. import

```go
"github.com/svrforum/FileHatch/api/observability"
```

## 2. `e := echo.New()` 직후 (첫 번째 e.Use, Secure·RateLimiter·Recover보다 먼저)

```go
obsCfg := observability.ConfigFromEnv()
obsCfg.Version = Version
obsCfg.Collectors = []observability.Collector{
	observability.FileVersionCollector(func() observability.FileVersionStats {
		return observability.FileVersionStats(handlers.FileVersionMetricsSnapshot())
	}),
}
obs, err := observability.New(obsCfg)
if err != nil {
	log.Fatalf("observability: %v", err)
}
e.Use(obs.Middleware) // 가장 바깥: 429, panic(Recover가 안쪽에서 500으로 변환), 오류 모두 측정
```

`Middleware`는 오류를 `c.Error`로 직접 처리하고 nil을 반환하므로 가장 바깥에 두어야 합니다. `X-Request-Id` 응답 헤더와 `c.Get("request_id")`를 설정합니다.

## 3. 모든 라우트 등록 뒤, 서버 시작 전 (`combinedHandler` 생성 직전)

```go
obs.SetRoutes(e.Routes())
obs.StartShipping(shutdownCtx)            // FH_REQUEST_EVENT_URL 없으면 아무 일도 안 함
if err := obs.ServeMetrics(shutdownCtx); err != nil { // FH_METRICS_ADDR 없으면 아무 일도 안 함
	log.Printf("Warning: metrics listener disabled: %v", err)
}
if err := h.StartSearchIndex(shutdownCtx); err != nil { // 기능 4, 아직 main에서 호출하지 않음
	log.Printf("Warning: search index disabled: %v", err)
}
```

WebDAV는 Echo를 거치지 않으므로 고정 레이블로 감쌉니다.

```go
webdavMetrics := obs.WrapHandler("/webdav", webdavHandler)
// combinedHandler 안: webdavHandler.ServeHTTP(w, r) -> webdavMetrics.ServeHTTP(w, r)
```

`/metrics` 라우트를 Echo(공개 8080)에 추가하지 마십시오. 내부 리스너만 제공하며 Compose의 internal `metrics` 네트워크로 보호합니다(선택: `FH_METRICS_TOKEN` Bearer).

## 4. 환경변수 (.env.example 추가 후보, 모두 선택)

| 변수 | 기본 | 소비자 |
| --- | --- | --- |
| `FH_METRICS_ADDR` | 비어 있음(끔). 모니터링 오버레이가 `api-metrics:9108` 설정 | API |
| `FH_METRICS_TOKEN` | 비어 있음 | API, Prometheus(credentials_file) |
| `FH_REQUEST_EVENT_URL` | 비어 있음(끔). 로깅 오버레이가 `http://logstash:8080` 설정 | API |
| `FH_REQUEST_EVENT_QUEUE` / `FH_REQUEST_EVENT_BATCH` | 1024 / 100 | API |
| `FH_GRAFANA_PASSWORD` (필수), `FH_GRAFANA_USER`, `FH_GRAFANA_PORT`(3300), `FH_GRAFANA_ROOT_URL` | | 모니터링 오버레이 |
| `FH_PROMETHEUS_PASSWORD` (필수, 12자 이상), `FH_PROMETHEUS_USER`(filehatch_prometheus) | | Prometheus 기본 인증, Grafana 데이터소스 |
| `FH_METRICS_RETENTION`(15d), `FH_METRICS_RETENTION_SIZE`(5GB) | | Prometheus |
| `FH_KIBANA_HTPASSWD` (필수), `FH_KIBANA_PORT`(5601), `FH_KIBANA_PUBLIC_URL`, `FH_LOG_RETENTION_DAYS`(14), `FH_LOGS_ES_HEAP`, `FH_LOGS_ES_MEM_LIMIT` | | 로깅 오버레이 |
| `FH_LOGS_ELASTIC_PASSWORD`, `FH_LOGS_WRITER_PASSWORD`, `FH_LOGS_KIBANA_PASSWORD`, `FH_LOGS_READER_PASSWORD` (모두 필수, 12자 이상), `FH_KIBANA_ENCRYPTION_KEY` (필수, 32자 이상), `FH_LOGS_WRITER_USER`(filehatch_logstash), `FH_LOGS_READER_USER`(filehatch_logs_viewer) | | 로깅 오버레이 보안 |
| `FH_SEARCH_PASSWORD` (필수), `FH_SEARCH_ELASTIC_PASSWORD` (필수), `FH_SEARCH_USER`(filehatch_search), `FH_SEARCH_ES_HEAP`, `FH_SEARCH_ES_MEM_LIMIT` | | 검색 오버레이 → API `FILEHATCH_SEARCH_*` |

기본 compose 파일은 수정할 필요가 없습니다. 오버레이가 API에 네트워크와 환경변수를 추가합니다.

## 5. 배선 후 확인

```sh
cd api && gofmt -l . && go vet ./... && go test ./observability ./handlers
docker compose -f docker-compose-dev.yaml -f docker-compose-monitoring.yaml up -d --build api prometheus grafana
docker compose -f docker-compose-dev.yaml -f docker-compose-monitoring.yaml exec prometheus wget -qO- http://api-metrics:9108/metrics | head
```

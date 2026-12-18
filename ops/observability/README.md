# FileHatch 관측성 구성 (기능 2·4·5)

선택 오버레이 세 개로 구성합니다. 운영(`docker-compose.yml`)과 개발(`docker-compose-dev.yaml`) 기본 파일 모두에 그대로 겹쳐 쓸 수 있습니다.

| 오버레이 | 서비스 | 게시 포트 | 필수 변수 |
| --- | --- | --- | --- |
| `docker-compose-monitoring.yaml` | prometheus-auth-init, prometheus, grafana | `127.0.0.1:${FH_GRAFANA_PORT:-3300}` | `FH_GRAFANA_PASSWORD`, `FH_PROMETHEUS_PASSWORD` |
| `docker-compose-logging.yaml` | logs-es, logs-init, logstash, kibana, kibana-init, logs-gateway | `127.0.0.1:${FH_KIBANA_PORT:-5601}` | `FH_KIBANA_HTPASSWD`, `FH_LOGS_ELASTIC_PASSWORD`, `FH_LOGS_WRITER_PASSWORD`, `FH_LOGS_KIBANA_PASSWORD`, `FH_LOGS_READER_PASSWORD`, `FH_KIBANA_ENCRYPTION_KEY` |
| `docker-compose-search.yaml` | search-es, search-init | 없음 | `FH_SEARCH_PASSWORD`, `FH_SEARCH_ELASTIC_PASSWORD` |

```sh
# 운영 예시 (필요한 오버레이만 선택)
docker compose -f docker-compose.yml -f docker-compose-monitoring.yaml -f docker-compose-logging.yaml up -d
# 개발 예시
docker compose -f docker-compose-dev.yaml -f docker-compose-monitoring.yaml up -d --build
# 렌더링 확인
docker compose -f docker-compose.yml -f docker-compose-monitoring.yaml config -q
```

SSO 오버레이와도 함께 쓸 수 있습니다: `-f docker-compose.yml -f docker-compose-sso.yaml -f docker-compose-monitoring.yaml`.

## 비밀 변수 (.env에만 저장)

| 변수 | 오버레이 | 필수 | 규칙·기본값 |
| --- | --- | --- | --- |
| `FH_GRAFANA_PASSWORD` | monitoring | 예 | Grafana admin 비밀번호 |
| `FH_PROMETHEUS_PASSWORD` | monitoring | 예 | Prometheus 기본 인증. 12자 이상, `A-Z a-z 0-9 . _ ~ -` |
| `FH_PROMETHEUS_USER` | monitoring | 아니요 | 기본 `filehatch_prometheus`, 같은 문자 규칙 |
| `FH_KIBANA_HTPASSWD` | logging | 예 | 게이트웨이 bcrypt htpasswd 파일 경로 |
| `FH_LOGS_ELASTIC_PASSWORD` | logging | 예 | 로그 ES `elastic` 관리자. 12자 이상, `A-Z a-z 0-9 . _ ~ -` |
| `FH_LOGS_WRITER_PASSWORD` | logging | 예 | Logstash 쓰기 전용 사용자, 같은 규칙 |
| `FH_LOGS_KIBANA_PASSWORD` | logging | 예 | `kibana_system` 비밀번호, 같은 규칙 |
| `FH_LOGS_READER_PASSWORD` | logging | 예 | 읽기 전용 열람 사용자(Kibana anonymous 제공자), 같은 규칙 |
| `FH_KIBANA_ENCRYPTION_KEY` | logging | 예 | 32자 이상. Kibana 암호화 키 3종(security, encryptedSavedObjects, reporting)에 같은 값을 씁니다. 한 번 정한 뒤 바꾸지 마십시오(저장 객체 복호화 불가) |
| `FH_LOGS_WRITER_USER` / `FH_LOGS_READER_USER` | logging | 아니요 | 기본 `filehatch_logstash` / `filehatch_logs_viewer` |

무작위 값 예: `openssl rand -base64 36 | tr -d '/+=' | cut -c1-32`

## 수집 데이터와 개인정보

- 지표 레이블과 요청 이벤트에는 등록된 Echo 경로 템플릿(예: `/api/files/*`)과 고정 레이블(`unmatched`, `/webdav`), 허용 목록 HTTP 메서드(그 밖은 `OTHER`), 상태 코드, 지연 시간, 서버가 만든 `request_id`만 들어갑니다.
- 원본 URL, 쿼리, 헤더(Authorization·Cookie), 본문, 사용자명, 클라이언트 IP는 기록하지 않습니다. Logstash도 허용 필드만 남기고 형식이 틀린 이벤트는 버리며, 인덱스 매핑은 `dynamic: strict`입니다.
- 파일 버전 지표는 레이블 없는 전체 합계만 제공합니다.

## 지표 (내부 리스너 `FH_METRICS_ADDR`, 기본 `api-metrics:9108`)

| 지표 | 설명 |
| --- | --- |
| `filehatch_http_request_duration_seconds{route}` | 요청 지연 히스토그램 |
| `filehatch_http_request_errors_total{route,class}` | 4xx·5xx 응답 수 |
| `filehatch_request_events_{shipped,dropped}_total`, `_queued` | 이벤트 전송·누락·대기 |
| `filehatch_file_versions_*` | 활성화 여부, 저장 파일·버전 수, `stored_bytes`, 저장·복원·정리 횟수와 실패(`prune_failures_total`가 정리 실패) |
| `filehatch_collector_success{collector}` | 수집기 성공 여부 |
| `filehatch_build_info{version}` | 버전 |

- `/metrics`는 공개 API 포트(8080)에 없습니다. internal 네트워크 `metrics`의 별칭 주소에만 바인딩되며 같은 네트워크에는 API와 Prometheus만 있습니다.
- Grafana는 별도 internal 네트워크 `metrics_query`로 Prometheus에만 접근합니다(`metrics`에는 없음).
- Prometheus는 모든 HTTP 경로(`/`, `/-/ready`, `/api/v1/*`, `/federate`)에 기본 인증을 요구합니다. `prometheus-auth-init`(httpd:2.4.72-alpine)이 `FH_PROMETHEUS_PASSWORD`를 표준 입력으로 `htpasswd -niBC 10`에 넘겨 bcrypt `web.yml`과 healthcheck용 헤더 파일을 볼륨 `prometheus_auth`에 만들고(uid 65534 소유, 0440), Prometheus는 이 작업이 성공한 뒤에만 기동합니다. 비밀번호는 로그에 출력하지 않습니다. 비밀번호를 바꾸면 `docker compose ... up -d prometheus-auth-init grafana`로 다시 적용합니다(Prometheus는 요청마다 `web.yml`을 다시 읽음).
- Grafana 데이터소스는 같은 사용자·비밀번호로 basicAuth를 씁니다(grafana 서비스 환경변수 `FH_PROMETHEUS_USER`, `FH_PROMETHEUS_PASSWORD`).
- 추가 보호가 필요하면 API에 `FH_METRICS_TOKEN`을 설정하고 `prometheus/prometheus.yml`의 `authorization` 주석을 해제한 뒤 같은 토큰을 파일로 마운트합니다.
- 경보 규칙: `prometheus/rules.yml` (수집 중단, 5xx 비율, 지연, 버전 정리·저장 실패, 이벤트 누락). Alertmanager는 포함하지 않습니다.
- 보관 기간: `FH_METRICS_RETENTION`(기본 15d), `FH_METRICS_RETENTION_SIZE`(기본 5GB).

## 요청 이벤트 로그 (ELK)

- API가 `FH_REQUEST_EVENT_URL`(기본 `http://logstash:8080`)로 JSON 배열을 비동기 전송합니다. 큐 크기 `FH_REQUEST_EVENT_QUEUE`(기본 1024), 배치 `FH_REQUEST_EVENT_BATCH`(기본 100).
- Logstash가 중단되거나 느리면 이벤트를 버리고 `filehatch_request_events_dropped_total`만 증가하며, 요청 처리는 막히지 않습니다. Logstash 기동에 약 1~2분이 걸리므로 시작 직후 누락은 정상입니다.
- 보관 기간: `FH_LOG_RETENTION_DAYS`(기본 14). `logs-init`이 ILM 정책과 인덱스 템플릿을 설치하며, 값을 바꾼 뒤 `docker compose ... up -d logs-init`으로 다시 적용합니다. 이미 생성된 인덱스에도 새 정책이 적용됩니다.
- 로그용 Elasticsearch는 internal 네트워크 `logs_db`에만 있고 API는 접근할 수 없습니다. 보안(인증)이 켜져 있고 TLS는 끕니다(검색 오버레이와 같은 방식). 인증 없는 요청은 401입니다.
- `logs-init`(재실행 가능)이 ILM·템플릿과 함께 다음을 만듭니다. 자격증명은 tmpfs의 netrc·본문 파일로만 curl에 전달하며 명령줄과 로그에 남기지 않습니다.
  - `filehatch_logs_writer` 역할 + `FH_LOGS_WRITER_USER`: 클러스터 `monitor`, `filehatch-events-*`에 `create_doc`·`create_index`·`auto_configure`만. 보안 API, 다른 인덱스 쓰기, 읽기·덮어쓰기·삭제는 403. Logstash는 `action => "create"`로 이 사용자를 씁니다(`logstash.conf`의 `${FH_LOGS_WRITER_*}` 치환).
  - `kibana_system` 비밀번호(`FH_LOGS_KIBANA_PASSWORD`).
  - `filehatch_logs_viewer` 역할 + `FH_LOGS_READER_USER`: `filehatch-events-*` read·view_index_metadata, Kibana Discover 읽기(기본 스페이스).
- `kibana-init`이 Kibana API로 데이터 뷰 `filehatch-events-*`(시간 필드 `@timestamp`)를 만들고 기본 데이터 뷰로 지정합니다(재실행 가능).
- Kibana 설정은 `kibana/kibana.yml`(읽기 전용 마운트, 비밀은 `${...}` 환경 치환)에 있습니다. Kibana는 `logs-init` 완료 후 기동합니다.

### Kibana 로그인 (단일 로그인)

- 열람자: 게이트웨이(htpasswd)에서 한 번만 로그인합니다. 게이트웨이는 Authorization 헤더를 지우고, `/login`에 `auth_provider_hint=gateway`를 붙여 Kibana anonymous 제공자가 읽기 전용 사용자로 자동 로그인하게 합니다. Kibana 로그인 화면이 다시 나오지 않습니다.
- 관리자: `http://127.0.0.1:${FH_KIBANA_PORT:-5601}/login?auth_provider_hint=admin`에서 `elastic` 계정(`FH_LOGS_ELASTIC_PASSWORD`)으로 로그인합니다(게이트웨이 로그인 후).
- 게이트웨이 계정 만들기(bcrypt, 비밀번호는 표준 입력):

```sh
printf '%s' '<비밀번호>' | docker run --rm -i httpd:2.4.72-alpine htpasswd -niB <사용자> > ./config/kibana.htpasswd
# .env: FH_KIBANA_HTPASSWD=./config/kibana.htpasswd
```

### 기존 설치(보안 꺼진 logs_data)에서 전환

- 이전 버전 오버레이로 쌓인 `logs_data` 볼륨을 그대로 씁니다. `.security` 인덱스가 없으므로 첫 기동 시 `FH_LOGS_ELASTIC_PASSWORD`가 `elastic` 비밀번호로 부트스트랩되고, `logs-init`이 나머지 사용자를 만듭니다. 기존 이벤트는 그대로 조회됩니다(검증: 기존 41건 유지).
- `.security` 인덱스가 생긴 뒤에는 `FH_LOGS_ELASTIC_PASSWORD`를 바꿔도 `elastic` 비밀번호가 바뀌지 않습니다. 바꾸려면 Elasticsearch 보안 API로 먼저 변경한 뒤 `.env`를 맞춥니다. 다른 세 비밀번호는 `.env` 변경 후 `up -d logs-init logstash kibana`로 다시 적용됩니다.
- 롤백(보안 끈 이전 오버레이로 복귀) 시 이벤트는 그대로 읽히지만 `.security-7`, `.security-profile-8` 인덱스가 남습니다. 다시 보안을 켜면 그 인덱스의 사용자·비밀번호가 쓰입니다.

## 파일명 검색 인덱스 (기능 4)

- API는 `FILEHATCH_SEARCH_URL`, `FILEHATCH_SEARCH_USERNAME`, `FILEHATCH_SEARCH_PASSWORD`를 읽습니다. 오버레이가 `http://search-es:9200`와 `FH_SEARCH_USER`(기본 `filehatch_search`)를 넣습니다.
- `search-init`이 `filehatch-search-v1` 인덱스에만 권한이 있는 역할·사용자와 인덱스 템플릿(복제본 0, `name.keyword`·`scope.keyword` 유지)을 만듭니다. 다른 인덱스와 보안 API에는 403이 납니다.
- 비밀번호는 `A-Z a-z 0-9 . _ ~ -` 문자만 쓸 수 있고 앱 비밀번호는 12자 이상이어야 합니다.
- 검색용 Elasticsearch는 로그용과 분리되어 있으며 포트를 게시하지 않습니다.

## 운영 주의

- 각 Elasticsearch는 힙 512MB, 메모리 제한 1.5GB가 기본입니다(`FH_LOGS_ES_HEAP`, `FH_SEARCH_ES_HEAP`, `*_MEM_LIMIT`). Linux 호스트에서 데이터가 많아지면 `vm.max_map_count=262144`를 권장합니다.
- 오버레이를 내릴 때도 `down -v`는 쓰지 마십시오. 지표·로그·검색 볼륨(`prometheus_data`, `grafana_data`, `logs_data`, `search_data`)이 삭제됩니다. 검색 인덱스는 다시 만들 수 있지만 로그와 지표는 복구할 수 없습니다.
- API는 `metrics` 네트워크에서 Prometheus(9090)에 연결할 수 있지만 기본 인증 없이는 모든 경로가 401입니다. Grafana에는 연결할 수 없습니다.
- 오버레이를 제거하면 API 환경변수가 빠지므로 지표 리스너·이벤트 전송·검색 인덱스가 자동으로 꺼집니다.

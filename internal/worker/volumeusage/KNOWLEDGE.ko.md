# worker 의 volume 사용량 작업

worker 는 Storage Proxy 가 제공하는 volume 의 quota scope 사용량을 저장한다.

## worker 가 사용량을 계산하게 하고 저장한다

| 결정 | 정해진 곳 |
|---|---|
| Storage Proxy 가 설정되면 worker 는 그 volume 들의 quota scope 사용량을 계산시켜 저장한다. vfolder 의 lease 아래에서 `-volume-usage-interval`(기본 5분)마다 volume 마다 하나를 요청하고, 계산 결과는 Storage Proxy 가 서명한 파일을 읽어 `storage_volume_quota_scope_usages` 에 바뀐 값만 저장한다. 계산 시각은 `storage_volumes.usage_computed_at` 이다. 이름이 같은 volume row 가 여럿이면 id 가 가장 작은 ready row 에 저장한다. 다시 요청할 계산은 같은 작업 id 로 요청하고(`superseded` 는 새 id), 현재 시각보다 1분 넘게 앞선 결과는 저장하지 않는다 | `internal/worker/volumeusage`, `internal/store/worker/volumeusage` |

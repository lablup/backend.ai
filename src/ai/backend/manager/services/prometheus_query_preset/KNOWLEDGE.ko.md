# Prometheus query preset service: 배경

> 규칙: `../AGENTS.md`. adapter 시나리오: [../../api/adapters/prometheus_query_preset/KNOWLEDGE.ko.md](../../api/adapters/prometheus_query_preset/KNOWLEDGE.ko.md).

prometheus query preset 은 배포의 오토스케일링 규칙과 모니터링 도구가 Prometheus 에 실행하는 query template 을 저장한다. 저장된 catalog 와 그 query 의 실행은 필요한 권한이 다르므로 이 패키지는 둘을 나눈다.

## processor 필드

`backend.ai mgr ops list --concern metric --entity prometheus_query_preset` 는 연결된 목록을 출력한다. 그 출력은 엔티티 유형, shape, 연산, gate, backing 을 반환한다.

| processor 필드 | 권한 검사 대상 | 실패 방식 |
|---|---|---|
| `global_create_preset`, `global_preview_preset`, `global_execute_preset` | global gate | atomic |
| `get_preset`, `update_preset`, `purge_preset` | 프리셋 | atomic |
| `scoped_search_presets` | 요청의 scope | atomic |
| `partial_bulk_update_presets`, `partial_bulk_purge_presets` | 각 프리셋 | partial bulk |

## 실행과 preview 는 global gate 를 거친다

- 프리셋 query 에는 사용자 label 이 없으므로 결과에 모든 사용자의 series 가 들어 있다.
- 모든 계정이 public 을 통해 프리셋을 읽으므로, 프리셋의 READ 로 검사하면 모든 사용자가 모든 사용자의 지표를 읽을 수 있다.
- global gate 는 superadmin 을 통과시키고, 이 읽기에서는 monitor 역할도 통과시킨다. 도메인 관리자와 일반 사용자는 거부된다.
- preview 는 API 층에서도 superadmin 을 요구하므로(`check_admin_only()`, `superadmin_required`) monitor 역할이 실제로 사용할 수 있는 것은 실행뿐이다.
- global action 의 감사 로그 row 에는 프리셋 id 가 아니라 global 엔티티 유형이 기록된다.

## template 검사와 Prometheus 호출만 service 메서드를 유지한다

- 생성, 변경, partial bulk 변경은 기록하기 전에 renderer 로 query template 을 검사한다.
- preview 와 실행은 Prometheus 를 호출한다.
- 조회, scoped search, purge, partial bulk purge 는 repository 스펙을 그대로 넘기므로 generic service 에 연결된다.

## 실행 action 이름은 기존 값을 유지한다

- `ExecutePresetAction` 은 프리셋 gate 에서 global gate 로 변경했지만 클래스와 `action_name()` 에 `Global` 접두사를 붙이지 않았다.
- `action_name()` 은 `execute_prometheus_query_preset` 으로 유지하므로 실행의 감사 기록이 나뉘지 않는다.
- `PreviewPresetAction` 이 이 선례를 남겼다. 접두사는 processor 필드에만 붙는다.

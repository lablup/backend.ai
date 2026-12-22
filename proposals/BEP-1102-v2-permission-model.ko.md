# v2 권한 모델 정리

## 목표

v2 의 권한 타입이 scope 관리자를 `scope_admin` 으로 나타내고, field 는 권한 타입 없이 상위 entity 의 권한으로 판단하며, 시스템 역할에서 ADMIN 이 제거됩니다.

| 목표 | 현재 | 완료 기준 | 관련 이슈 |
|---|---|---|---|
| `scope_admin` 권한 타입 | 완료(`internal/domain/permission/matrix.go`) | `domain_admin`, `project_admin` 프리셋의 역할이 보유 | BAI-2521 |
| 관리자 판단 규칙 | 완료(`internal/KNOWLEDGE.md`) | scope 에 직접 부여된 역할의 `scope_admin` 으로 판단 | BAI-2521 |
| entity 만의 목록과 owner 있는 field | 완료(`entityTypes()`, `PermissionTypes()`) | `entityTypes` 응답이 entity 종류만 포함, owner 있는 field 는 타입 없음 | BAI-2521 |
| dangling field 의 판단 | `audit_log`, `transition_history`, 지표가 READ 권한 타입(`internal/domain/permission/matrix.go`) | 권한 타입 목록에 없고, 상위 entity 의 READ(노드 로그는 superadmin, monitor)로 조회됨 | (이슈 미정) |
| ADMIN 없는 시스템 역할 | 완료(`internal/store/api/login/authenticate.go`) | `users.role` 에 `admin` 이 없고 API 가 deprecated 로 표기 | BAI-2521 |

## 목표가 아닌 것

- WebUI 의 판단 코드 변경: WebUI 작업에서 다룹니다.
- 손으로 만든 기존 역할의 `scope_admin` 자동 부여: 하지 않습니다.
- `app_config`, `global`, `service_catalog` 권한 타입: 계속 두지 않습니다.
- main(Python) 의 `UserRole.ADMIN`: main 은 버그 수정만 받습니다.
- monitor 역할: 그대로 둡니다.

## 설계

### scope_admin 권한 타입

![scope_admin 으로 관리자를 판단하는 흐름](BEP-1102/scope-admin.ko.svg)

`scope_admin` 은 역할이 scope 의 관리자임을 나타내는 권한 타입이고, project admin 과 domain admin 은 그 scope 에 직접 부여된 역할의 `scope_admin` 으로만 판단합니다. 어느 gate 도 `scope_admin` 으로 통과를 정하지 않습니다. 역할 이름과 프리셋 이름은 판단에 사용하지 않습니다.

| 항목 | 규칙 |
|---|---|
| 비트 | UPDATE 하나 |
| scope 타입 | domain, project 역할만. user, global scope 역할에 추가하면 invalid input |
| 권한 조합 | `scopeEntityCombinations` 와 `permissionMatrix` 에 domain, project 만 |
| 부여 | `domain_admin`, `project_admin` 프리셋. 기존 시드 프리셋은 이름으로 찾는 migration 한 번에만 추가하고, 프리셋 row 와 그 프리셋으로 만든 기존 역할의 `permissions` row 에 모두 추가(역할은 권한 row 를 복사해 가짐). 손으로 만든 역할은 그 역할의 UPDATE 권한자가 추가 |
| 판단 | domain scope 역할의 보유는 domain admin, project scope 역할의 보유는 project admin |
| `myHeldPermissions` | `scope_admin` 은 그 scope 에 직접 부여된 역할의 비트만 반환. superadmin, monitor 의 전체 통과와 상위 scope 역할은 제외 |
| 역할 검색 | `permissions` 필터(`entityType`)와 역할의 scope 타입으로 관리자 역할을 조회 |

### field 종류와 권한 타입

![entity, field, 권한 타입의 구분](BEP-1102/fields.ko.svg)

entity 목록(`entityTypes`)은 entity 패키지에 선언한 entity 종류만 담고, field 는 권한 타입이 없습니다. owner 가 있는 field 는 owner 의 비트로, dangling field 는 상위 entity 의 READ 로 판단하며, 다른 project 의 내용이 섞인 노드 로그만 superadmin, monitor 로 판단합니다. 권한 타입 목록은 entity 종류(`storage_backend_type` 제외)와 `scope_admin` 이고, dangling field 는 DB 밖(지표 저장소, 로그 저장소)에 있어도 같은 규칙을 따릅니다.

| 종류 | 분류 | 권한 타입 | 판단 |
|---|---|---|---|
| `error_log`, `entity_label`, `kernel_group`, `metric_chart` | owner 있는 field(보고한 사용자, 붙은 entity, 세션, 만든 사용자) | 없음 | owner 의 비트 |
| `audit_log`, `transition_history` | dangling field(기록한 entity) | 없음 | 후보 owner 의 entity 종류의 READ |
| `session_metric`, `session_log` | dangling field(session, BEP-1097, BEP-1103) | 없음 | session READ. agent, resource group, global scope 는 superadmin, monitor |
| `agent_metric` | dangling field(agent, BEP-1097) | 없음 | agent READ |
| `agent_log` | dangling field(agent, BEP-1103) | 없음 | superadmin, monitor(global 연산과 같음) |
| `entity_extension`, `metric_preset`, `metric_preset_category`, `data_source` | field 도 entity 도 아님(global 연산, BEP-1097) | 없음 | superadmin 이 관리. 목록 READ 는 `entity_extension` 은 monitor 도, 그 밖은 인증한 사용자 |
| `scope_admin` | 권한 전용 타입(entity 도 field 도 아님) | UPDATE | 관리자 표식 |

### 권한 API 출력

![권한 타입 목록과 응답](BEP-1102/outputs.ko.svg)

권한 타입 목록이 바뀌어 아래 응답이 바뀌고 응답 스키마는 그대로입니다. 제거한 (타입, 비트) 는 권한 추가와 교체 요청에서 invalid input 이고, migration 이 그 쌍의 `permissions` 와 권한 프리셋 row 를 삭제합니다. field 의 전체 조회는 역할이 비트를 가질 수 없어 superadmin 과 monitor(READ) 만 통과합니다.

| 응답(GraphQL, REST) | 변경 |
|---|---|
| `entityTypes`, `GET /v2/entity-types` | `audit_log`, `entity_label`, `error_log`, `kernel_group`, `metric_preset`, `metric_preset_category` 제거 |
| `rbacEntityOperationCombinations`, `GET /v2/permissions/entity-operation-combinations` | `scope_admin` UPDATE 추가. `error_log`, `entity_label`, `entity_extension`, `audit_log`, `transition_history`, `session_metric`, `agent_metric`, `metric_preset`, `metric_preset_category` 의 쌍 제거 |
| `rbacScopeEntityCombinations`, `permissionMatrix` | domain, project 에 `scope_admin` 추가. 위와 같은 쌍 제거 |

### ADMIN 역할 deprecation

![admin 사용자의 변환과 API 표기](BEP-1102/admin-role.ko.svg)

시스템 역할은 superadmin, monitor, user 가 남습니다. admin 사용자는 user 가 되고 자기 domain 의 `domain_admin` 역할을 부여받습니다. API 는 값을 삭제하지 않고 deprecated 로 표기하며 출력에는 admin 이 나오지 않습니다.

| 대상 | 변경 |
|---|---|
| `users.role` | migration 이 `admin` 을 `user` 로 변경하고 제약에서 `admin` 을 제거. `domain_admin` 역할 부여는 `scope_admin` 추가 뒤에 실행. 부여하는 역할은 도메인의 preset 에서 만든 `domain_admin` 역할 |
| 시스템 역할 판단 | `admin` 은 알 수 없는 값으로 에러 |
| API enum | GraphQL `UserRole.ADMIN` 은 `@deprecated`, REST `UserRole` 의 `admin` 은 description 에 표기. 생성과 수정은 invalid input, 필터는 받아 빈 결과를 반환 |
| 로그인 방식 인스턴스 | `role_cap`, `create_role` 제거. 만들거나 연결하는 사용자는 `user`. 출시 전 기능(`changes/unreleased`)이라 breaking 이 아님 |

## 영향

- `internal/KNOWLEDGE.md`: 권한 타입과 dangling field 의 READ 서술을 en, ko 함께 수정
- API 사용자: 권한 응답에서 항목이 빠지고 `scope_admin` 이 추가되며 `UserRole.ADMIN` 은 deprecated
- 기존 데이터: admin 사용자는 user 와 `domain_admin` 역할을 받고 제거한 쌍의 권한 row 는 삭제
- 권한: 기본 역할의 결과는 그대로. 지표, 감사 로그, transition history 의 READ 만 있는 역할은 조회를 잃음
- WebUI: 역할 화면의 권한 타입 목록에서 dangling field 가 빠짐
- BEP-1101: 인스턴스의 "역할 상한" 항목을 같은 구현 PR 에서 수정

## 구현 순서

1. 권한 타입 정리: entity 목록과 field 분류, 응답 변경, 제거한 권한 row 삭제로 목표 3 을 해소
2. `scope_admin`: 권한 타입, 시드 프리셋 yaml, 기존 프리셋 row 추가로 목표 1, 2 를 해소
3. ADMIN deprecation: migration, 시스템 역할 판단, API 표기, 로그인 방식 정리로 목표 5 를 해소
4. dangling field: 권한 타입과 시드 정리, preset 권한 row 삭제, 상위 READ 조회로 목표 4 를 해소

## 참고

- BEP-1012 RBAC
- BEP-1048 RBAC entity relationship model
- BEP-1085 v2 Go code (row 분류: entity, field, dangling field)
- BEP-1095 v2 Transition History
- BEP-1097 v2 Metrics
- BEP-1101 v2 Login Methods
- BEP-1103 v2 Logs

# v2 권한 모델 정리

## 목표

v2 의 권한 타입이 scope 관리자를 `scope_admin` 으로 나타내고, entity 와 field 를 구분하며, 시스템 역할에서 ADMIN 이 빠집니다.

| 목표 | 현재 | 완료 기준 | 관련 이슈 |
|---|---|---|---|
| `scope_admin` 권한 타입 | 권한 타입에 없음(`internal/domain/permission/matrix.go`) | `domain_admin`, `project_admin` 프리셋의 역할이 보유 | BAI-2511 |
| 관리자 판단 규칙 | 관리자를 구분하는 값이 없음(`internal/KNOWLEDGE.md`) | `scope_admin` 보유와 역할의 scope 타입으로 판단 | BAI-2511 |
| entity 목록 | field 종류 4개가 섞임(`entityTypes()`) | `entityTypes` 응답이 entity 종류만 포함 | BAI-2511 |
| field 의 권한 타입 | field 종류 3개가 다섯 비트로 나옴(`PermissionTypes()`) | owner 있는 field 는 타입 없음, dangling field 는 READ 만 | BAI-2511 |
| ADMIN 없는 시스템 역할 | ADMIN 이 USER 와 같음(`internal/store/api/login/authenticate.go`) | `users.role` 에 `admin` 이 없고 API 가 deprecated 로 표기 | BAI-2511 |

## 목표가 아닌 것

- WebUI 의 판단 코드 변경: WebUI 작업에서 다룹니다.
- 손으로 만든 역할의 `scope_admin` 부여: 프리셋에서 만든 역할만 변경합니다.
- `app_config`, `global`, `service_catalog` 권한 타입: 계속 두지 않습니다.
- main(Python) 의 `UserRole.ADMIN`: main 은 버그 수정만 받습니다.
- monitor 역할: 그대로 둡니다.

## 설계

### scope_admin 권한 타입

`scope_admin` 은 역할이 scope 의 관리자임을 나타내는 권한 타입입니다. 관리자인지는 역할의 권한과 scope 타입으로 정하고 역할 이름, 프리셋 이름으로 정하지 않습니다. 어느 gate 도 `scope_admin` 으로 통과를 정하지 않고, 접근 범위는 역할의 다른 권한이 정합니다.

| 항목 | 규칙 |
|---|---|
| 비트 | READ 만(`session_metric`, `agent_metric` 과 같음) |
| scope 타입 | domain, project. `scopeEntityCombinations` 와 `permissionMatrix` 의 user scope 에는 없음 |
| 프리셋 | `domain_admin`, `project_admin` 의 권한 프리셋에 `scope_admin` READ 를 더함. 다른 프리셋은 부여하지 않음 |
| domain admin | scope 타입이 domain 인 역할이 `scope_admin` 을 보유 |
| project admin | scope 타입이 project 인 역할이 `scope_admin` 을 보유 |
| 조회 | 역할 검색의 `permissions` 필터(`entityType`)와 `myHeldPermissions`. 새 API 없음 |
| 기존 역할 | migration 이 이름이 `domain_admin`, `project_admin` 인 프리셋과 그 프리셋으로 만든 역할(`roles.role_preset_id`)에 더함 |

기각한 대안: 프리셋 이름으로 판단. 역할 이름은 사용자가 정하는 값이라 판단 근거가 아닙니다.

### field 종류와 권한 타입

entity 목록(`entityTypes`)은 entity 패키지에 선언한 entity 종류만 담고, field 종류는 담지 않습니다. owner 가 있는 field 는 권한 타입이 없고 owner 의 비트로 판단하며, dangling field 는 owner 가 사라질 수 있어 global READ 를 위한 권한 타입을 READ 만 둡니다. entity 패키지는 dangling field 를 entity 종류와 구분해 선언하고, 테스트가 entity 목록과 권한 타입 목록을 이 선언에서 유도한 값과 맞춥니다.

| 종류 | 분류 | 권한 타입 | 판단 |
|---|---|---|---|
| `error_log` | owner 있는 field(보고한 사용자) | 없음 | owner 의 비트 |
| `entity_label` | owner 있는 field(붙은 entity) | 없음 | owner 의 비트 |
| `kernel_group` | owner 있는 field(세션) | 없음(지금도 제외) | owner 의 비트 |
| `audit_log` | dangling field | READ | 후보 owner 의 비트 또는 global READ |
| `transition_history` | dangling field | READ | 후보 owner 의 비트 또는 global READ |
| `entity_extension` | field 도 entity 도 아님(row 에 id, owner, 그래프 node 가 없는 global 연산) | READ, UPDATE | global 판단 |

기각한 대안: field 종류에도 다섯 비트의 권한 타입을 둠. 판단이 owner 의 비트나 global READ 로 정해져 있어 다른 비트를 사용하는 곳이 없습니다.

### 권한 API 출력

권한 타입 목록이 바뀌어 아래 응답이 바뀌고 응답 스키마는 그대로입니다. 제거한 (타입, 비트) 를 권한 추가나 교체 요청에 사용하면 기존 검증(`permission.ValidateItem`)이 invalid input 으로 거부하고, migration 은 그 쌍의 `permissions`, `role_permission_presets` row 를 삭제합니다.

| 응답(GraphQL, REST) | 변경 |
|---|---|
| `entityTypes`, `GET /v2/entity-types` | `audit_log`, `entity_label`, `error_log`, `kernel_group` 제외 |
| `rbacEntityOperationCombinations`, `GET /v2/permissions/entity-operation-combinations` | `scope_admin` READ 추가. `error_log`, `entity_label` 의 다섯 쌍 제거. `audit_log`, `transition_history` 는 READ 만, `entity_extension` 은 READ, UPDATE 만 |
| `rbacScopeEntityCombinations`, `permissionMatrix` | domain, project 에 `scope_admin` 추가. 위와 같은 쌍 제거 |

owner 있는 field 의 전체 조회(`GlobalOp`)는 그대로 두고, 역할이 그 타입의 비트를 보유할 수 없으므로 superadmin 과 monitor(READ) 만 통과합니다.

### ADMIN 역할 deprecation

시스템 역할은 superadmin, monitor, user 가 남고, admin 은 권한이 user 와 같으므로 user 로 합칩니다. API 에서는 값을 삭제하지 않고 deprecated 로 표기하며, 서버는 admin 값을 출력하지 않고 입력에 사용하면 변환 없이 invalid input 으로 거부합니다.

| 대상 | 변경 |
|---|---|
| `users.role` | migration 이 `admin` 을 `user` 로 변경하고 `ck_users_role` 에서 `admin` 을 뺌 |
| 시스템 역할 매핑 | `loginstore.Store.SystemRole`, `usertokenstore.Store.SystemRole`, `user.Role` 에서 admin 을 뺌 |
| API enum | GraphQL `UserRole.ADMIN` 에 `@deprecated`, REST `UserRole` 의 `admin` 은 description 에 deprecated 표기. 필터에 사용하면 invalid input |
| 로그인 방식 인스턴스 | `auth_providers.role_cap`, `create_role` column과 API 필드를 제거. 로그인이 만들거나 연결하는 사용자는 `user` |
| 로그인 방식 규칙 | `authprovider.CheckTemplate` 의 역할 검사와 `useridentity.Role.AtMost` 를 제거 |

## 영향

- `internal/KNOWLEDGE.md`: "`scope_admin` 권한 타입이 없다" 서술을 en, ko 함께 수정
- API 사용자: 권한 응답에서 항목이 빠지고 `scope_admin` 이 늘며 `UserRole.ADMIN` 은 deprecated
- 기존 데이터: `admin` 사용자는 `user` 로 변경되고 제거한 쌍의 권한 row 는 삭제
- BEP-1101: 인스턴스의 "역할 상한" 이 없어지고 생성하는 사용자는 `user`
- field 의 전체 조회: `error_log`, `entity_label` 은 superadmin 과 monitor(READ) 만 통과

## 구현 순서

1. 권한 타입 정리: entity 목록과 field 종류 분류, 응답 변경, 제거한 권한 row 삭제로 목표 3, 4 를 해소
2. `scope_admin`: 권한 타입, 프리셋 시드, migration 으로 목표 1, 2 를 해소. 1 과 같은 파일을 고치므로 1 이후
3. ADMIN deprecation: migration, 시스템 역할 매핑, API 표기, 로그인 방식 정리로 목표 5 를 해소

## 참고

- BEP-1012 RBAC
- BEP-1048 RBAC entity relationship model
- BEP-1085 v2 Go code (row 분류: entity, field, dangling field)
- BEP-1095 v2 Transition History
- BEP-1101 v2 Login Methods

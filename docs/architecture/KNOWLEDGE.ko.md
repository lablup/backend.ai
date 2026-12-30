# v2 구조 가이드

v2 의 엔티티가 어떤 영역으로 나뉘어 이어지고 요청이 어떤 순서로 처리되는지 그림으로 보여 줍니다. 구조를 변경하거나 리뷰할 때 어디를 보고 확인하는지도 정합니다.

## 문서마다 답하는 질문이 다르다

| 질문 | 보는 곳 | 바뀌는 때 |
|---|---|---|
| 지금 전체 구조는 어떤가 | 이 가이드 | 구조가 바뀌는 코드와 같은 PR |
| 어떤 구조로 변경하고 이유는 무엇인가 | BEP([목록](../../proposals/README.md)) | 구현 전 설계 합의 |
| 이 디렉터리의 코드는 어떤 규칙을 지키는가 | 그 디렉터리와 상위의 `AGENTS.md` | 규칙이 바뀌는 PR |
| 앞에서 정한 세부 결정은 무엇인가 | 패키지의 `KNOWLEDGE.md`([internal](../../internal/KNOWLEDGE.ko.md), [store](../../internal/store/KNOWLEDGE.ko.md)) | 결정이 정해지는 PR |

내용이 서로 다르면 다음과 같이 처리합니다.

- 가이드와 코드가 다르면 코드의 변경이 합의된 것인지 BEP 에서 확인합니다. 합의된 변경이면 가이드를 수정하고, 아니면 코드를 수정합니다.
- 코드가 BEP 와 다르게 가야 하면 BEP 를 먼저 수정합니다.
- BEP 끼리 다르면 앞 BEP 를 변경한다고 적은 뒤의 BEP 를 따릅니다. 예를 들어 [BEP-1099](../../proposals/BEP-1099-v2-kubernetes-runtime.ko.md) 는 BEP-1089 의 cluster gateway 를 삭제합니다.

## 모든 엔티티는 묶음 하나에 속한다

![엔티티의 묶음](overview.ko.svg)

| 묶음 | 판단하는 질문 | 의존할 수 있는 묶음 |
|---|---|---|
| 작업(`work`) | 프로젝트에 속하고 자원을 차지하는가 | 조직, 카탈로그, 자원 |
| 카탈로그(`catalog`) | 작업을 생성할 때 필요한 값을 대신 채우는가 | 조직, 자원 |
| 조직(`organization`) | 누가 얼마나 쓸 수 있는지 정하는가 | 없음 |
| 자원(`resource`) | 관리자가 등록하고 나눠서 작업에 제공하는가 | 외부 접속 정보 |
| 외부 접속 정보(`credential`) | 서비스가 외부 시스템에 접속할 때 사용하는 값인가 | 없음 |

- 사용자는 카탈로그의 레시피로 작업을 시작하거나 직접 작업을 시작합니다. 점선 화살표가 이 시작점입니다.
- 실선 화살표는 의존하는 방향이고 아래나 바로 옆으로만 갑니다. 위에 있을수록 많은 엔티티에 의존하고, 아래에 있을수록 변경의 영향이 큽니다.
- 카탈로그와 작업은 모두 조직과 자원에 의존하므로 테두리 하나로 묶고 선을 한 번만 그립니다.
- 조직과 자원은 서로 의존하지 않습니다. 둘을 잇는 허용과 배분은 연결(`link`)로 두고, 연결에 의존하는 엔티티는 없습니다.
- 외부 접속 정보는 작업에 나눠 주지 않으므로 자원이 아닙니다. 사용자의 로그인 정보와 SSH 키는 사용자를 확인하는 값이므로 조직에 둡니다.
- 기록과 설정(`record`)은 묶음 밖에 둡니다. 모든 묶음을 참조할 수 있습니다. 아래의 지표 프리셋 참조 두 개를 빼면 기록에 의존하는 엔티티는 없습니다.
- 같은 묶음 안에서는 묶는 쪽이 묶이는 쪽에 의존합니다. 자원 그룹은 agent 에, 스토리지 그룹은 볼륨에 의존합니다.

새 엔티티는 위의 질문으로 묶음을 정합니다. 질문 두 개에 해당하면 엔티티를 둘로 나눌 수 있는지 먼저 확인합니다. 원칙에 맞지 않는 참조가 필요하면 BEP 에서 합의하고 `overview.yaml` 의 `exceptions` 에 이유와 함께 적습니다. 지금의 예외는 다음과 같습니다.

| 참조 | 이유 |
|---|---|
| 프로젝트, 사용자, 자원 그룹 → 세션 기본값. 프로젝트, 사용자 → 저장 기본값 | 기본값 지정. 성격은 연결이고 필드로 저장 |
| 모델 카드 → vfolder | 레시피로 통합할 때 정리 |
| vfolder 자동 마운트, 세션 기본값의 마운트, 세션 템플릿의 마운트 → vfolder | 마운트할 vfolder 를 가리킴 |
| 레시피의 입력 항목 → vfolder | 입력 항목의 기본 vfolder 를 가리킴 |
| idle checker, 배포의 자동 확장 규칙 → 지표 프리셋 | 판단에 사용하는 쿼리 |
| credential → 컨테이너 레지스트리 | 별도 테이블(`container_registry_credentials`)에 있는 연결을 credential 에서 조회 |

### 상태 표시

| 표시 | 뜻 |
|---|---|
| 있음 | API 로 사용할 수 있습니다 |
| 일부 | API 에 있고, 상자에 적은 부분이 아직 없습니다 |
| 예정 | API 에 없습니다. 이름과 모양은 BEP 에서 정합니다 |

## 엔티티는 실체가 있는 위치로 나눈다

| 구분 | 그림의 표시 | 예 | 엔티티를 영구 삭제하면 |
|---|---|---|---|
| Backend.AI 안에만 있음 | 표시 없음 | 프로젝트, 정책, 자원 그룹, 스토리지 그룹 | 기록만 삭제 |
| Backend.AI 가 외부에 실체를 만듦 | "외부에 생성" | 세션, vfolder, 네트워크 | 외부의 실체도 삭제. 이미 있는 경로로 등록한 vfolder(`unmanaged_path`)의 디렉터리는 유지 |
| 외부에 있고 등록만 함 | "외부" 칸 | 클러스터, agent, 스토리지 볼륨, 이미지, 컨테이너 레지스트리 | 등록 기록만 삭제하고 외부의 실체는 유지 |

## 데이터는 엔티티, field, dangling field, 연결로 나눈다

| 종류 | 판단하는 질문 | 권한 | 엔티티를 영구 삭제하면 | 그림의 모양 |
|---|---|---|---|---|
| 엔티티 | 권한을 따로 부여하는가 | 자기 권한 | 삭제 | 둥근 상자 |
| field | 엔티티 하나에 속하는가 | 속한 엔티티의 권한 | 함께 삭제 | 각진 상자 |
| dangling field | 대상 엔티티가 삭제돼도 남아야 하는가 | 대상 엔티티의 READ | 유지 | 왼쪽에 굵은 선이 있는 각진 상자 |
| 연결 | 두 엔티티를 잇기만 하는가 | 양쪽 엔티티의 권한 | 함께 삭제 | 두 줄 상자 |

field 와 dangling field 는 권한 타입이 없습니다([BEP-1102](../../proposals/BEP-1102-v2-permission-model.ko.md)). 스토리지 장비 종류, 지표 프리셋, 지표 프리셋 분류, data source 는 다른 엔티티에 속하지 않아 그림에 엔티티로 그리지만, 예외로 권한 타입이 없고 전역 권한으로 관리합니다. 새 엔티티는 권한 타입을 가집니다. field 중 `metric_chart` 의 조회, 수정, 삭제는 만든 사용자 본인과 superadmin 만 통과합니다. dangling field 는 다음과 같습니다.

| dangling field | 대상 | 저장하는 곳 | 상태 |
|---|---|---|---|
| 감사 로그 | 모든 엔티티 | Manager DB | 있음 |
| 상태 변경 기록 | 상태가 있는 모든 엔티티 | Manager DB | 있음 |
| 기간별 사용량 | 자원 그룹 | Manager DB | 있음. 코드의 선언은 아직 field |
| 세션 지표, 노드 지표 | 세션, agent | 지표 저장소 | 일부. 조회 API 는 있고 Kubernetes 의 수집이 없음([BEP-1097](../../proposals/BEP-1097-v2-metrics.ko.md)) |
| 세션 로그, 노드 로그 | 세션, agent | 로그 저장소 | 예정([BEP-1103](../../proposals/BEP-1103-v2-logs.ko.md)) |

- 엔티티를 영구 삭제한 뒤의 감사 로그, 상태 변경 기록, 기간별 사용량은 superadmin 과 monitor 가 전역 검색으로 조회합니다. 감사 로그는 함께 적힌 다른 엔티티의 READ 로도 조회합니다.
- 영구 삭제한 세션의 지표는 그 세션이 속한 사용자, 프로젝트, 도메인 범위에서 그 범위의 세션 READ 로도 조회합니다.
- 지표와 로그 저장소는 data source 로 등록하고, 데이터는 Manager DB 에 복사하지 않습니다.
- 노드 로그는 예외로 superadmin 과 monitor 만 조회합니다. 다른 프로젝트의 정보가 섞이기 때문입니다.
- 커널의 지표와 로그는 세션의 dangling field 이고, 커널은 조회 조건입니다.

## 묶음별 그림에는 모든 엔티티와 field 가 있다

API 에 있는 엔티티와 field 를 모두 그립니다. 세션 기본값의 마운트처럼 API 에서 따로 식별하지 않는 엔티티의 일부는 그리지 않습니다. 같은 영역의 field 는 속한 엔티티의 아래에 들여서 그리고, 다른 영역이나 그림에 있는 field 는 엔티티 상자 안에 작은 상자로 표시합니다. 모든 엔티티에 있는 field(label, 감사 로그, 상태 변경 기록)는 상자마다 표시하지 않습니다.

`go run ./tools/figure structure` 는 이 상자를 table, 그 사이의 외래 키, 두 API 의 연산과 함께 JSON 으로 출력합니다.
연산은 이름으로 엔티티와 동작에 잇고, 이름 규칙에 맞지 않는 연산은 `api/operations.yaml` 에 작성합니다. 어느 쪽에도 없는 연산은 `unclassified` 에 나옵니다.
집계는 `search`, 활성화와 비활성화는 `update` 입니다.

`roles` 는 기본 역할마다 엔티티별 권한 비트다. 역할 프리셋 seed(`seeds/manager/role_preset/`)의 값이며, 권한 타입이 있는 엔티티에는 `superadmin` 은 그 타입의 모든 비트, `monitor` 는 READ 를 넣는다.
비트가 없는 쌍은 내지 않는다. 권한 타입이 아닌 seed 의 타입은 `unclassified` 에 낸다.
model deployment 는 권한 타입이 없고 `deployment` 의 비트로 판단한다.
앱의 사용인 USE 비트는 `session` 과 `deployment` 에만 있다. `domain_admin` 과 `project_admin` 은 `session` 의 USE 를 갖지 않는다.
`domain_admin` 과 `project_admin` 은 `scope_admin` 의 UPDATE 를 가지며, 이것이 그 scope 의 관리자임을 나타낸다([BEP-1102](../../proposals/BEP-1102-v2-permission-model.ko.md)).

`operations` 의 `permissions` 는 모든 요청에서 검사하는 `<엔티티 타입>:<비트 이름>` 이다. 비트 이름은 `read`, `update`, `create`, `soft_delete`, `hard_delete`, `use` 다.
resolver 와 REST handler 가 호출하는 store 메서드의 `Requirement()` 를 코드에서 읽는다. 입력에 따라 달라지는 `References()` 는 넣지 않는다.
gate 를 거치는 호출도 있는 store 메서드의 `ReadPublic` 은 그 호출에 필요한 값을 읽는 것이라 빼고, gate 호출이 없는 메서드는 "권한 비트가 필요 없음" 으로 남긴다.
store 를 embed 한 타입과 service 를 거치는 호출은 그 안에서 호출하는 store 메서드까지 따라가며, 그 검사가 서로 다르거나 `References()` 를 읽지 못하면 `unknown` 이다.
행의 권한을 함께 판정하는 store 동작(`ReadNested`, `ReadNestedSessions`, `ReadReadable`)은 확정하지 않습니다.
`candidate` 는 실제 요청으로 확인한 값이 아니다. 권한을 정할 수 없으면 `unknown` 과 이유를 낸다. `ScopeRequirement` 와 `ScopeEachRequirement` 의 `candidate` 는 `Op` 하나로 정합니다.
store 를 직접 호출하는 연산의 `candidate` 에는 코드에서 읽지 못한 `References()` 가 빠질 수 있다.
모든 요청에 검사하는 권한인데 그런 코드만 검사하는 것은 write 의 `AlwaysReferenced()` 메서드가 선언한다(`createSession`: 이미지의 READ).

`requirements` 는 `permissions` 의 권한마다 그 비트를 어디에서 요구하는지 같은 순서로 낸다.

| `on` | 뜻 |
|---|---|
| `global` | 전체(`GlobalRequirement`) |
| `scope` | 요구에 지정된 scope(`ScopeRequirement`, `ScopeEachRequirement`, `MembershipRequirement`). 요청에서 지정한 것이거나 store 가 정하는 것(공용 scope, 개인 프로젝트) |
| `target` | 대상 엔티티(`SingleRequirement`, `RelationRequirement`, `BulkRequirement`) |
| 빈 값 | 한 권한의 요구 범위가 요구나 호출마다 다르다 |

`scope_type` 은 `scope` 의 엔티티 타입이다. 코드에서 정할 수 없으면 비우고, `scope` 가 아닌 경우도 비운다.

### 작업

![작업](work.ko.svg)

### 카탈로그

![카탈로그](catalog.ko.svg)

레시피는 GraphQL 과 REST 로 생성, 단건 조회, 범위별 검색, 이름 변경, 삭제(soft delete), 복원, 영구 삭제를 하고, 실행 구성의 장치에 검증됨을 표시하고 해제하며, 리비전 추가, 현재 리비전 지정, 리비전 목록 조회를 합니다. 전체 그림의 "레시피" 상자는 지금의 배포 프리셋과 모델 카드를 묶어 그린 것이고, 둘은 각각 별도의 엔티티입니다.

### 조직

![조직](organization.ko.svg)

- 도메인이 가장 바깥이고, 그 안에 여러 프로젝트와 여러 사용자가 있습니다. 프로젝트와 사용자는 도메인 하나에 속합니다.
- 사용자는 프로젝트의 멤버가 됩니다. 한 사용자가 여러 프로젝트의 멤버가 될 수 있고, 프로젝트에 포함되지는 않습니다.
- 역할은 도메인, 프로젝트, 사용자마다 따로 만들고, 만든 범위 안에서만 적용합니다. 공용 역할은 공용으로 공개한 대상에 적용합니다.

### 자원과 허용

![자원과 허용](resource.ko.svg)

볼륨과 ingress 는 자원 그룹의 클러스터에 연결돼 있어야 세션이 사용할 수 있습니다. agent 가 자원 그룹에 속하는 것처럼 ingress 는 클러스터 하나(`executionEnvironmentId`)와 ingress group 하나(`ingressGroupId`)에 속합니다. 볼륨의 연결을 기록하는 위치는 BEP 에서 정합니다.

### 기록과 설정

![기록과 설정](record.ko.svg)

## 엔티티 사이에서 지키는 관계는 다섯 가지다

구조를 변경하는 PR 이 아래 관계를 깨면 BEP 에서 먼저 합의합니다.

| 관계 | 확인하는 곳 |
|---|---|
| 세션, vfolder, 네트워크, 배포는 프로젝트에 속합니다. 이미지는 레지스트리 namespace 에 속합니다 | 그림의 "참조", `api/graphql/` |
| 세션과 배포는 자원 그룹에 속하고, 클러스터를 직접 참조하지 않습니다. vfolder 는 스토리지 볼륨을 직접 참조합니다 | 그림의 "참조", `api/graphql/` |
| 자원 그룹은 클러스터 하나까지만 가지고, 클러스터 하나는 여러 자원 그룹으로 나뉩니다. 클러스터와 label 값의 짝은 자원 그룹 하나만 가집니다 | [BEP-1099](../../proposals/BEP-1099-v2-kubernetes-runtime.ko.md), `migrations/0094_resource_group_clusters.sql`, `internal/store/common/groupcluster` |
| 커널 Pod 는 label 값이 맞아도 agent 의 자원 그룹이 다른 노드를 이름으로 제외합니다 | [BEP-1099](../../proposals/BEP-1099-v2-kubernetes-runtime.ko.md), `internal/runtime/kubernetes` |
| 자원 한도와 기본값은 자원 그룹의 사용 허용을 주지 않습니다. 허용은 자원 그룹과의 연결로만 줍니다 | [BEP-1098](../../proposals/BEP-1098-v2-resource-policies.ko.md) |
| Manager api 는 클러스터에 요청하지 않습니다. 클러스터에는 Manager worker 만 요청합니다 | [BEP-1099](../../proposals/BEP-1099-v2-kubernetes-runtime.ko.md) |
| 클러스터의 GPU, Pod 설정은 장치 속성 이름을 포함해 실행 환경에 둡니다 | [BEP-1099](../../proposals/BEP-1099-v2-kubernetes-runtime.ko.md) |
| 인증 용도 Gateway 의 ext_authz 설정과 컴포넌트 토큰은 Kubernetes 구현이 클러스터에 씁니다. Envoy Gateway API 는 Kubernetes 구현만 import 합니다 | [BEP-1099](../../proposals/BEP-1099-v2-kubernetes-runtime.ko.md), `internal/runtime/kubernetes`, `depguard` |
| Manager worker 의 주기 작업이 인증 용도 ingress 의 ext_authz 설정을 관측해 유지합니다. 컴포넌트 토큰의 hash 를 DB 에 먼저 저장한 뒤 클러스터에 작성하고, 설정을 삭제하기 직전에 lease 를 확인합니다 | [BEP-1092](../../proposals/BEP-1092-v2-app-access.ko.md), `internal/worker/periodic/gatewayauth` |
| 배포 앱의 주소(route 와 Service)와 replica 의 label 은 실행 환경의 앱 주소 런타임으로 씁니다. Gateway API 는 Kubernetes 구현만 import 합니다 | [BEP-1092](../../proposals/BEP-1092-v2-app-access.ko.md), `internal/worker/environment`, `internal/runtime/kubernetes`, `depguard` |

## 들어오는 연결은 지점으로, 나가는 연결은 정책으로 다룬다

ingress group 의 생성, 조회, 검색, 수정, 삭제, 도메인과 프로젝트에 ingress group 연결과 해제, 도메인과 프로젝트에 허용된 ingress group 의 조회, ingress group 에 허용된 도메인과 프로젝트의 검색, ingress 의 생성, 조회, 검색, 수정, 삭제, deployment 의 ingress frontend 생성, ingress frontend 의 조회, ingress frontend 의 접근 토큰의 생성, 조회, purge 는 API 에 있습니다. deployment 의 쓰기도 그 ingress frontend 를 만들고 제거합니다. 세션이 끝나면 worker 가 그 ingress frontend 를 삭제하거나 해제 대기로 변경합니다. session 앱의 ingress frontend 를 만드는 API 는 아직 없습니다. 그 밖은 예정인 구조입니다. 세부는 BEP 에서 정합니다.

| 구분 | 두는 곳 | 정하는 내용 |
|---|---|---|
| ingress | 자원 | 외부의 앱 요청이 클러스터로 들어오는 지점. 구현체는 ingress 의 종류로 선택 |
| ingress group | 자원 | 외부 공개, 사내 전용처럼 같은 용도의 ingress. 도메인과 프로젝트의 사용 허용은 여기에 연결 |
| route | 작업. 세션과 배포의 속성 | ingress 에서 세션이나 배포 하나로 가는 경로 |
| egress 정책 | 조직 | 도메인, 프로젝트, 사용자의 세션이 접속할 수 있는 외부 범위 |

- 클러스터 하나에 ingress 가 여럿일 수 있습니다. ingress group 하나는 클러스터마다 ingress 를 하나까지 가지므로, 자원 그룹의 클러스터와 ingress group 이 정해지면 ingress 가 하나로 정해집니다.
- 구현체의 이름(Envoy, Cilium 등)은 엔티티 이름으로 쓰지 않습니다.
- egress 정책이 여럿이면 모두 허용한 범위만 접속할 수 있습니다. 세션은 범위를 좁히기만 합니다.
- egress 를 제한하는 수준은 클러스터마다 다릅니다. 클러스터가 지원하는 수준을 표시하고, 정책이 요구하는 수준을 지원하는 클러스터에만 세션을 배치합니다.

## 세션은 볼륨을 확인한 뒤에 이미지를 받는다

![세션 실행 흐름](session.ko.svg)

- 배치는 한도, 남은 자원, 아키텍처로 agent 를 고르고(`FindAgents`), GPU 요청은 장치 종류마다 남은 수도 봅니다. vfolder 의 볼륨이 그 클러스터에 준비됐는지는 보지 않습니다.
- 준비 단계는 PVC 가 `Bound` 일 때까지 기다립니다. 기본 10분(`DefaultWaitTimeout`)이 지나면 세션은 이유를 남기고 종료됩니다.
- 이미지는 Pod 를 만든 뒤에 클러스터가 받습니다.

## 코드는 다섯 층으로 나눈다

![API 서버의 코드 계층](code/api-server.ko.svg)

![worker 의 코드 계층](code/worker.ko.svg)

층마다의 상자와 선은 [조립](code/assembly.ko.svg), [진입](code/entry.ko.svg), [동작](code/operation.ko.svg), [구현](code/implementation.ko.svg), [공용](code/shared.ko.svg), [Storage Proxy](code/storage-proxy.ko.svg), [테스트 도구](code/test-tools.ko.svg) 그림에 있습니다. 층의 규칙은 [BEP-1107](../../proposals/BEP-1107-v2-code-layers.ko.md) 를 따릅니다. 실선은 코드 파일의 import 만 나타내고, 테스트 파일에만 있는 import 는 선으로 두지 않습니다. 점선은 진입 층과 동작 층 상자의 포트 호출만 나타내며, 호출 대상은 조립 코드가 지금 포트에 넣는 구현입니다. 구현 층의 포트 호출과, 이미 실선이 있는 상자로의 호출은 그리지 않습니다. 상자에 적는 패키지는 `code/<layer>.yaml` 에 있습니다. 커널 컨테이너의 정적 바이너리인 kernel entrypoint 는 어느 서버도 쓰지 않는 조립 층 상자입니다.

kernel entrypoint 를 위해 이미지의 service-def 를 읽는 `internal/servicedef` 는 세 서버 어디에도 속하지 않아 box 에 서버가 없습니다.

## 변경하는 부분마다 확인할 문서와 검사가 있다

변경하는 부분의 행을 왼쪽부터 확인합니다. 설계와 다르지 않은지, 코드 규칙을 지켰는지, 자동 검사가 통과하는지의 순서입니다.

| 변경하는 부분 | 설계 | 코드 규칙 | 자동 검사 |
|---|---|---|---|
| 엔티티나 관계 | 묶음의 원칙과 관계 표 | [domain](../../internal/domain/AGENTS.md), [migrations](../../migrations/AGENTS.md) | `tools/figure`, `siblingimport` |
| 컴포넌트와 연결 | [BEP-1084](../../proposals/BEP-1084-v2-architecture.ko.md), [BEP-1099](../../proposals/BEP-1099-v2-kubernetes-runtime.ko.md) | [internal](../../internal/AGENTS.md) | `depguard` |
| 코드 계층과 import | [BEP-1107](../../proposals/BEP-1107-v2-code-layers.ko.md), `code/*.yaml` 의 구조도 | [internal](../../internal/AGENTS.md) 의 "Layers" | `depguard`, `layerimport`, `siblingimport` |
| API | [BEP-1086](../../proposals/BEP-1086-v2-api.ko.md) | [api](../../api/AGENTS.md), [graphql](../../api/graphql/AGENTS.md) | `tools/apischema` |
| 권한 | [BEP-1102](../../proposals/BEP-1102-v2-permission-model.ko.md) | [rbac](../../internal/store/api/rbac/AGENTS.md) | 권한 타입의 테스트(`internal/domain/permission`). 누가 무엇을 할 수 있는지는 리뷰에서 확인 |
| 상태 전이와 worker | [BEP-1087](../../proposals/BEP-1087-v2-worker.ko.md), [BEP-1095](../../proposals/BEP-1095-v2-transition-history.ko.md) | [reconcile](../../internal/reconcile/AGENTS.md) | `depguard`, `goroutine` |
| 배포 | [BEP-1104](../../proposals/BEP-1104-v2-deployment-layers.ko.md) | [reconcile](../../internal/reconcile/AGENTS.md) | 없음. 리뷰에서 확인 |
| 스토리지 | [BEP-1100](../../proposals/BEP-1100-v2-storage-proxy.ko.md) | [internal](../../internal/AGENTS.md) 의 "Storage proxy" | `depguard` |
| 앱 접근 | [BEP-1092](../../proposals/BEP-1092-v2-app-access.ko.md) | 없음 | 없음. 리뷰에서 확인 |

리뷰에서 지적하는 기준은 [REVIEW.md](../../REVIEW.md) 입니다.

## 자동 검사가 찾지 못하는 차이는 사람이 확인한다

| 차이 | 찾는 방법 |
|---|---|
| `Node` 를 구현한 API 타입이 어느 그림에도 없음 | `go run ./tools/figure` 가 실패 |
| 그림의 타입, 참조 필드, 상태 이름이 스키마에 없음 | `go run ./tools/figure` 가 실패 |
| "예정"인 타입이 스키마에 생김. 데이터에 `type` 을 적은 상자만 해당 | `go run ./tools/figure` 가 실패 |
| 화살표가 위로 가거나, 바로 옆이 아닌 묶음으로 감 | `go run ./tools/figure` 가 실패 |
| 타입 하나가 두 묶음에 있거나, 상태나 종류가 둘임 | `go run ./tools/figure` 가 실패 |
| 의존할 수 없는 묶음을 참조하는 참조가 API 에 생김. 데이터에 적은 타입 사이에서, 객체 하나를 참조하는 필드와 이름이 타입과 같은 `XId` 만 해당 | `go run ./tools/figure` 가 실패 |
| `fieldId` 가 있는 타입을 field 로 그리지 않음 | `go run ./tools/figure` 가 실패 |
| 엔티티가 판단하는 질문과 맞지 않는 묶음에 있음 | 리뷰에서 위의 질문과 대조 |
| dangling field 를 다른 종류로 그림 | 리뷰에서 위의 종류 표와 대조 |
| 상자의 table 이 migration 에 없음 | `go run ./tools/figure` 가 실패 |
| `api/operations.yaml` 의 연산이 스키마에 없거나, 이름 규칙의 결과와 같음 | `go run ./tools/figure` 가 실패 |
| 데이터만 변경하고 이미 커밋한 그림을 다시 만들지 않음 | CI 의 `go generate` 뒤 차이 검사가 실패 |
| 새 그림의 SVG 를 커밋하지 않았거나, 없앤 그림의 SVG 가 남음 | 리뷰에서 PR 의 파일을 확인 |
| 새 관계나 REST API 에만 있는 엔티티가 그림에 없음 | 리뷰에서 PR 의 API 와 대조 |
| 흐름의 순서나 설명 글이 코드와 다름 | 리뷰에서 코드와 대조 |
| BEP-1107 목표 표의 "현재" 칸이 코드와 다름 | 리뷰에서 코드와 대조 |

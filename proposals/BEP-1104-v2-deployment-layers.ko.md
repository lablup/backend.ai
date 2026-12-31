# v2 배포 계층

## 목표

모델을 참조하지 않는 deployment 위에 model deployment 와 deployment group 을 두어, 모델과 모델이 아닌 서비스를 같은 배포 기능으로 배포합니다.

| 목표 | 현재 | 완료 기준 | 관련 이슈 |
|---|---|---|---|
| 일반 deployment | 아직 없음. revision 이 runtime variant 와 모델 칸을 요구(`migrations/0051_deployments.sql`) | 모델 칸 없이 image, 명령, 포트, health check 로 `createDeployment` | (이슈 미정) |
| model deployment | 아직 없음. deployment 가 겸함(`api/graphql/deployment_revision.graphqls`) | `createModelDeployment` 로 생성하면 같은 id 의 deployment 와 revision 이 생성됨 | (이슈 미정) |
| deployment group | 아직 없음(`api/graphql/`) | group 의 web component 가 environ 의 주소와 접근 토큰으로 llm component 를 호출하고, group 을 종료하면 component 가 모두 종료 | (이슈 미정) |

## 목표가 아닌 것

- 모델 이름의 게시, 분할 비율, 모델 API 키: BEP-1053 에서 다룹니다. 게시 대상은 model deployment 입니다.
- group template 과 template 카탈로그: group 의 입력을 저장하는 후속 BEP 에서 다룹니다.
- 배포 전략(rolling, blue-green)의 동작: BEP-1006, BEP-1049 를 따릅니다.
- 지표 수집과 조회: BEP-1097 에서 다룹니다.

## 설계

### deployment

![배포 계층](BEP-1104/layers.ko.svg)

deployment 는 모델을 참조하지 않는 장기 실행 workload 입니다. revision 이 image, 자원, 명령, environ, mount, 포트, health check, 지표 주소를 가지고, 모델 vfolder 는 mount 하나입니다. model deployment 가 소유한 deployment 는 `managed_by` 가 `model_deployment` 이고, 그 revision 과 배포 설정은 model deployment API 로만 수정합니다(revision 활성화는 예외, 권한과 이관의 쓰기 규칙).

| revision 칸 | 의미 |
|---|---|
| `ports` | 컨테이너가 받는 포트와 protocol 의 목록. ingress backend 는 replica 마다 그 replica 의 revision 의 포트를 사용하고, `port` 를 비운 경우 그 revision 의 첫 항목 |
| `healthCheck` | 포트, 경로, 주기, 실패 횟수, 처음 대기, 최대 대기, 기대 status code. 없으면 프로세스 실행 여부로 판단 |
| `metricsEndpoint` | 지표 포트와 경로. 있으면 지표 수집 대상(BEP-1097) |
| `mounts` | vfolder, 대상 경로, 권한, subpath |

| deployment 칸 | owned deployment 의 수정 |
|---|---|
| revision, 배포 전략과 설정, `deployingTimeoutSeconds`, `revisionHistoryLimit`, 이름 | model deployment API. deployment API 는 409(revision 활성화는 예외, 권한과 이관의 쓰기 규칙) |
| replica 수, 오토스케일링 규칙, tag, 배포 에이전트 지정 | deployment API 그대로. `openToPublic` 과 `url` 은 조회 전용이고 사용 중단(BEP-1092) |
| ingress, ingress frontend, 접근 토큰 | ingress API 와 ingress 의 권한(BEP-1092). group 이 발급한 토큰의 purge 는 409 |
| 공개할 포트 | 주소의 입력은 ingress gateway group 과 선택 값인 이름, 포트의 목록이고, 포트마다 ingress 하나와 group 별 ingress frontend 를 생성하거나 두지 않음(BEP-1092). model deployment 는 backend 의 `port` 를 비우는 것이 기본이라 새 model revision 의 첫 포트를 따름. 활성 revision 에 없는 포트는 400. `ports` 가 빈 revision 의 deployment 에는 ingress 를 만들지 않으며, 주소를 요청하면 400. ingress frontend 의 포트가 없는 revision 의 활성화와, ingress 가 있는 deployment 에서 `ports` 가 빈 revision 의 활성화는 409. worker 가 포트를 아직 채우지 않은 기존 revision 은 예외이며 backend 의 기존 포트를 유지 |

기각한 대안: 모델 칸 삭제 후에도 deployment revision 에 모델 칸을 nullable 로 남김. 일반 deployment 의 revision 에 빈 칸이 남고, runtime variant 와 preset 값의 검증이 deployment 에 남습니다.

### model deployment

![model deployment 가 deployment revision 을 생성하는 흐름](BEP-1104/model-deployment.ko.svg)

model deployment 는 같은 id 의 deployment 하나를 소유하고, model revision 마다 deployment revision 하나를 생성하고, 활성화를 요청한 model revision 만 활성화합니다. runtime variant 의 `default_model_definition`, 배포 프리셋의 model definition, 파일, override 를 차례로 우선 적용해 칸을 채우고, preset 값은 environ 과 명령 인자로 전달합니다. 지금 model revision 은 deployment 의 `currentRevisionId` 로 정하므로 rollback 도 deployment 를 따릅니다.

| model definition | deployment revision |
|---|---|
| `models[].service.port` | `ports` |
| `models[].service.health_check` | `healthCheck` 의 같은 이름 칸. 첫 model 의 값 |
| `models[].service.start_command`, `shell` | 명령 |
| `models[].service.pre_start_actions` | `bootstrapScript` |
| `models[].model_path` | 모델 vfolder 의 mount 대상 경로 |
| runtime variant 의 지표 포트와 경로(새 칸) | `metricsEndpoint` |

| 항목 | 규칙 |
|---|---|
| model revision | image, 자원, cluster, environ, 추가 mount, 모델 vfolder 와 mount, runtime variant, preset 값, model definition 경로와 override, 배포 프리셋. 배포 프리셋의 replica 수, ingress gateway group, `revisionHistoryLimit`, 전략은 생성할 때 deployment 에 적용 |
| model definition 파일 | deployment revision 을 생성할 때 Manager 가 storage proxy 로 읽음. `definitionPath` 로 지정한 파일이 없거나, 파일 형식이 틀리거나, 파일 없이 합친 정의에 포트가 없으면 400, storage proxy 장애는 503 |
| revision 정리 | `revisionHistoryLimit` 이 deployment revision 을 삭제하면 model revision 의 참조는 null |
| 종료 | model deployment 를 종료하면 소유한 deployment 를 종료 |
| purge | 소유한 deployment 가 `terminated` 가 아니면 409. 두 table 의 row 와 `deployment` 의 권한 그래프 node 를 함께 삭제 |
| model card 배포 | main 의 `deployModelCardV2` 는 model card 를 입력으로 한 `createModelDeployment` 로 대체 |

기각한 대안: model deployment 가 resource group 별 deployment 여럿과 분할 비율을 소유. 분할과 여러 배포의 묶음이 BEP-1053 의 모델 게시와 겹칩니다.

기각한 대안: owned deployment 의 직접 수정을 받고 다음 활성화 때 우선 적용. 그때 조정이 사라지고, 화면에서 어느 값이 맞는지 구분하기 어렵습니다.

### deployment group

![group 의 component 와 주소](BEP-1104/group.ko.svg)

deployment group 은 서비스 하나를 이루는 component(model deployment, deployment)의 relation 과 순서를 가지고, 권한은 component 마다 따로 판단합니다. component 는 다른 component 의 ingress frontend 주소와 접근 토큰을 environ 으로 받아 호출하므로 bare-metal 과 Kubernetes 에서 같게 동작합니다. group 을 생성하면 의존 순서대로 component 를 생성하고, 종료하면 역순으로 종료합니다.

| 항목 | 규칙 |
|---|---|
| group | 이름(project 안에서 고유), desired state, state(`creating`, `ready`, `failed`, `terminating`, `terminated`), 의존 대기 시간 |
| component | 이름(소문자, 숫자, `-`, group 안에서 고유), 종류, 그 생성 입력, 의존하는 component 이름 |
| 주소 전달 | 의존하는 component 마다 `BACKENDAI_COMPONENT_<이름>_URL`, `_TOKEN`. 이름은 대문자로, `-` 는 `_` 로 변환. 값은 접근 토큰과 그 ingress 의 주소이고 인증 group 이 먼저. 토큰은 발급 때 첫 포트의 ingress 에 생성(BEP-1092). 의존 대상은 ingress frontend 가 있어야 함 |
| 접근 토큰 | group 이 의존마다 의존 대상의 ingress 에 발급하고 만료 없음. 의존 관계 row 가 발급한 토큰을 참조하고, 참조된 토큰의 purge 는 409. group 의 암호화 칼럼에 두고 세션을 생성할 때 environ 에 추가. component 를 삭제하면 group 이 그 component 에 발급한 토큰과 그 component 를 대상으로 발급한 토큰을 purge. 교체는 의존하는 component 를 group 에서 삭제하고 다시 추가(새 토큰 발급). 사용자가 만든 토큰은 ingress 의 UPDATE 로 purge |
| 순서 | 의존하는 component 의 replica 가 health check 를 통과하고 주소가 생긴 후 생성. group 생성 중(`creating`)에 대기 시간을 넘으면 group 은 `failed`. 만들어진 component 는 그대로 두고, `failed` 인 group 은 종료만 가능(component 추가와 삭제는 409)하며 만들어진 component 를 역순으로 종료. `ready` 인 group 에 추가한 component 가 대기 시간을 넘으면 group 은 `ready` 를 유지하고, 그 component 만 실패로 표시하며 삭제 가능. 한 번 통과한 component 가 다시 통과하지 못해도 group 은 `ready` 로 전환됨. 순환 의존은 400 |
| 외부 공개 | component 의 입력은 주소의 ingress gateway group 만 지정. HTTP 앱은 `public` 용도 group 의 주소를 가진 component 만 토큰 없이 호출하고, 인증 group 의 주소는 접근 토큰이나 로그인이 필요. TCP 앱의 주소는 모든 group 에서 토큰을 확인하지 않음(BEP-1092) |
| component 수정 | 각 component 의 API. group 은 component 의 추가와 삭제만. group 에서 삭제한 component 는 종료. group 에 속한 component 를 그 component 의 API 로 종료, purge 하면 409 이고, group 에서의 삭제나 group 종료로만 종료. purge 는 group 이 `terminated` 가 된 후 component 의 API 로 허용. 다른 component 가 의존하는 component 의 삭제는 409. component 는 group 하나에만 속하고, group 밖에서 만든 배포는 추가하지 않음 |

기각한 대안: group 이 template 과 변수까지 가짐. template 문법, 변수 검증, 버전 관리가 범위에 들어오고, 묶음의 계약이 정해지기 전에 template 의 모양을 정하게 됩니다.

기각한 대안: group 안에서만 풀리는 이름(`<component>.<group>`)으로 호출. bare-metal 의 replica 는 세션마다 network 가 따로 있고 그 이름을 풀 DNS 가 없습니다.

### 권한과 이관

![권한 판단과 이관](BEP-1104/permission.ko.svg)

권한을 판단하는 entity 종류는 `deployment` 와 `deployment_group` 이고, group 의 component 는 자기 권한으로 판단합니다. model deployment 는 deployment 의 한 형태라서 같은 id 의 `deployment` 의 비트로 판단하고, 역할, 공유, label, 감사 기록도 `deployment` 에 둡니다. 기존 deployment 는 모두 같은 id 의 model deployment 가 됩니다.

| 대상 | 판단 |
|---|---|
| model deployment 의 조회와 수정 | 그 `deployment` 의 READ, UPDATE. deployment API 와 model deployment API 의 판단이 같음 |
| model deployment 의 생성, 종료, purge | `deployment` 의 CREATE(project scope), SOFT_DELETE, HARD_DELETE. 생성에는 project scope 의 ingress CREATE 도 필요(`ingressFrontends` 를 적지 않은 요청 포함, 빈 목록을 적은 요청만 예외). deployment API 로 요청한 종료와 purge 는 아래 쓰기 규칙을 따름 |
| 검색(`scopedDeployments`, `scopedModelDeployments`) | `deployment` 의 READ. deployment 검색은 `managedBy` 필터로 구분 |
| group 의 생성 | component 가 아직 없으므로 project scope 의 `deployment_group` CREATE 와 `deployment` CREATE, ingress CREATE(`ingressFrontends` 를 적지 않은 경우 포함, 모든 component 가 빈 목록을 적은 요청만 예외) |
| group 의 종료 | group 의 SOFT_DELETE 와 각 component 의 SOFT_DELETE |
| group 의 component 추가 | group 의 UPDATE 와 project scope 의 `deployment` CREATE, ingress CREATE(`ingressFrontends` 를 적지 않은 요청 포함, 빈 목록을 적은 요청만 예외) |
| group 의 component 삭제 | component 를 종료하므로 group 의 UPDATE 와 그 component 의 SOFT_DELETE |

| 이관 대상 | 규칙 |
|---|---|
| 모델 칸 | `model_vfolder_id`, `model_mount_*`, `model_definition_path`, `model_definition`, `model_definition_override`, `runtime_variant_id`, `revision_preset_id`, `deployment_revision_runtime_variant_preset_values` 의 값을 업그레이드의 SQL migration `0111_migrate_model_values.sql` 이 model revision 으로 옮김. 모델 vfolder 는 `0112_model_folder_mounts.sql` 이 deployment revision 의 mount 로 추가. table 의 옛 칼럼과 preset 값 table 은 `0120_drop_revision_model_columns.sql` 이 삭제 |
| 조회 | deployment API 의 revision 조회와 필터에는 모델 칸이 없음. 모델 값은 model deployment API 로 조회. |
| 쓰기 | deployment API 의 생성과 revision 추가는 모델 칸을 받지 않으며, model deployment 가 소유한 deployment 의 revision 추가는 409. owned deployment 의 revision 활성화는 deployment API 로도 받아 model deployment 의 활성화로 처리. deployment API 로 요청한 owned deployment 의 종료와 purge 는 model deployment 의 종료와 purge 로 처리(권한은 `deployment` 의 SOFT_DELETE, HARD_DELETE). 기존 모델 deployment(모델 칸이 있는 revision 을 가진 deployment)는 `0111` 이 모두 model deployment 로 이관하므로 deployment API 는 이관하지 않음. 나머지 수정은 위의 "owned deployment 의 수정" 표를 따름 |
| 포트, health check, 명령 | override 와 runtime variant 의 기본값으로 채움. 파일만 있는 revision 은 worker 의 포트 채우기 작업이 storage proxy 로 읽어 채움. 같은 작업이 새 model revision 과 같은 계산으로 model definition 의 시작 명령, bootstrap script, environ(preset 값 포함), 지표 주소를 함께 채워 main 에서 실행되던 그대로 실행. 저장된 startup command 는 main 이 model deployment 에서 실행하지 않았으므로 비우고, 정의에 명령이 없으면 image 의 명령을 실행. `BACKEND_MODEL_PATH` 는 정의의 마지막 model 의 `model_path`, `max_retries` 0 은 1. 모델 vfolder 의 mount 대상 경로는 저장된 값 유지. 이 계산이 거절하는 model definition 은 시작 명령 없이 포트와 health check 만 채움. 채우기 전에는 기존 ingress frontend 와 replica 를 유지하고 그 revision 의 새 replica 를 생성하지 않으며(target 이 그런 revision 이면 current revision 의 replica 를 replica 수보다 적게 줄이지 않음), 그 revision 의 활성화(rollback)를 허용 |
| 권한 | `0114_model_deployments_as_deployments.sql` 이 앞 migration 이 만든 `model_deployment` 의 역할, 역할 프리셋, 공유, label, 감사 기록을 같은 id 의 `deployment` 로 옮기고 그 종류를 삭제. 역할과 프리셋은 두 종류의 비트를 합침. 받는 쪽 하나가 한 deployment 를 두 종류로 공유받은 경우 업그레이드를 멈춤 |
| API 이름 | main 의 `ModelDeployment`, `ModelRevision` 과 같은 이름의 v2 타입은 새 모양. `apischema compat` 의 보고에 나옴 |

기각한 대안: `model_deployment` 를 별도 권한 종류로 둠. deployment 하나에 권한 node 가 둘이 되어 역할과 공유를 양쪽에 맞춰야 하고, 어느 API 로 요청하는지에 따라 판단이 달라질 수 있습니다.

기각한 대안: group 을 deployment 의 relation 으로만 둠. group 을 따로 공유하거나 역할을 줄 수 없습니다.

## 영향

- API: revision 의 모델 칸이 model revision 으로 옮겨 갑니다. v2 는 출시 전이라 breaking 이 아닙니다.
- runtime variant: 지표 포트와 경로 칸이 추가됩니다.
- 권한: entity 종류 `deployment_group` 이 추가됩니다(BEP-1102).
- 권한: model deployment 에만 역할을 줄 수 없고, 비트를 합친 역할은 권한이 넓어질 수 있습니다.
- 용어집: deployment 의 정의를 수정하고 model deployment, deployment group 을 추가합니다.
- WebUI: v2 배포 화면이 model deployment API 를 사용합니다.
- 운영자: 배포 토큰은 접근 토큰으로, 오토스케일링 규칙은 그대로 유지하고 앱 주소는 바뀝니다.

## 구현 순서

1. deployment 일반화: 포트, health check, 지표 주소, `managed_by` 로 일반 deployment 목표를 해소
2. model deployment: entity, model revision, 이관으로 model deployment 목표를 해소
3. WebUI 와 CLI: v2 배포 화면과 명령을 model deployment API 로 전환
4. 모델 칸 삭제: deployment API 와 table 에서 deprecated 칸을 삭제
5. deployment group: component, 주소 전달, 순서, 종료로 deployment group 목표를 해소

## 참고

- [BEP-1006](BEP-1006-service-deployment-strategy.ko.md): 배포 전략
- [BEP-1049](BEP-1049-deployment-strategy-handler.ko.md): 배포 전략 handler
- [BEP-1053](BEP-1053-router-frontend-mode.ko.md): 모델 게시와 모델 API 키
- [BEP-1092](BEP-1092-v2-app-access.ko.md): ingress, 주소, 접근 토큰
- [BEP-1097](BEP-1097-v2-metrics.ko.md): 지표 주소와 수집
- [BEP-1102](BEP-1102-v2-permission-model.ko.md): entity 종류와 owner 있는 field

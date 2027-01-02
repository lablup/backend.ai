# 메시지 큐와 worker 를 가진 v2 deployment group

## 목표

메시지 큐, api, worker 로 된 서비스를 정의 파일 하나로 배포하고, 같은 파일을 수정해 다시 적용합니다. 교체와 종료 중에도 메시지 큐의 데이터와 실행 중인 작업을 보호합니다.

| 목표 | 현재 | 완료 기준 | 관련 이슈 |
|---|---|---|---|
| 정의 파일의 재적용 | component 의 추가와 삭제만 있음(`api/openapi/deployment-groups.yaml`) | 파일에서 worker 의 이미지만 변경해 적용하면 worker 만 교체됨 | (이슈 미정) |
| 겹치지 않는 교체 | rolling, blue-green, canary 만 있음(`internal/domain/deployment/strategy.go`) | 메시지 큐를 교체하고 노드를 비워도 replica 가 겹치지 않고 작업이 남음 | (이슈 미정) |
| 작업을 끝내고 종료 | 신호 후 10초로 고정(`internal/domain/kernelentrypoint/contract.go`) | 60초 걸리는 작업을 실행하던 worker 가 작업을 끝내고 종료됨 | (이슈 미정) |
| 다른 component 의 지표로 조정 | 규칙이 자기 deployment 만 조회(`internal/store/worker/deployment`) | 쌓인 작업이 늘면 worker 가 늘고, 처리하면 줄어듦 | (이슈 미정) |
| 비밀값의 참조 | `environ` 에 값을 적음(`api/openapi/deployments.yaml`) | 정의 파일과 모든 조회에 메시지 큐의 비밀번호가 없음 | (이슈 미정) |

## 목표가 아닌 것

- 정의 파일의 변수와 카탈로그: group template 의 후속 BEP 에서 다룹니다(BEP-1104).
- replica 여럿으로 된 메시지 큐 cluster: replica 마다 다른 폴더가 필요해 후속에서 다룹니다.
- 다른 deployment 나 세션이 같은 vfolder 에 쓰는 것의 방지: 다루지 않습니다.
- vfolder 의 백업과 복원: 다루지 않습니다.
- TCP 주소: BEP-1092 에서 다룹니다.
- 비밀값의 저장 형식과 버전: BEP-1065, BEP-1074 를 따릅니다.
- bare-metal 의 replica 실행: BEP-1110 의 후속에서 다룹니다.

## 설계

### 정의 파일과 재적용

![정의 파일을 적용하는 순서](BEP-1112/apply.ko.svg)

정의 파일은 group 전체의 입력을 YAML 로 적은 것입니다. 서버가 지금 값과 비교해 적용 계획을 만들고, 사용자가 확인한 계획만 worker 가 의존 순서대로 적용합니다.

```yaml
name: jobs
components:
  - name: queue
    deployment:
      resource_group: default
      replica_count: 1
      strategy: recreate
      revision:
        image: nats:2.11-alpine
        startup_command: exec nats-server -c /home/work/config/nats.conf
        secret_environ:
          - {name: API_PASSWORD, secret: queue-api}
          - {name: WORKER_PASSWORD, secret: queue-worker}
        ports: [{port: 8080, protocol: http}, {port: 8222, protocol: http}]
        health_check: {port: 8222, path: /healthz}
        mounts:
          - {vfolder: queue-config, mount_destination: /home/work/config, mount_permission: read_only}
          - {vfolder: queue-data, mount_destination: /home/work/data, mount_permission: read_write}
    ingress_frontends: [{ingress_gateway_group: internal-auth, target_port: 8080}]
  - name: api
    depends_on: [queue]
    deployment:
      resource_group: default
      replica_count: 1
      revision:
        image: jobs-api:1.4
        secret_environ: [{name: QUEUE_PASSWORD, secret: queue-api}]
        ports: [{port: 8000, protocol: http}]
        metrics_endpoint: {port: 8000, path: /metrics}
  - name: worker
    depends_on: [queue]
    deployment:
      resource_group: default
      auto_scaling:
        min_replicas: 1
        max_replicas: 8
        rules:
          - {source_component: api, query: max(jobs_pending), target_per_replica: 20}
      revision:
        image: jobs-worker:1.4
        secret_environ: [{name: QUEUE_PASSWORD, secret: queue-worker}]
        stop_timeout: 60
```

| 정의 | 규칙 |
|---|---|
| 칸 | group 의 생성 입력과 같고, `initial_revision` 은 `revision` 으로 적음. 배포 이름을 생략하면 `<group>-<component>`. 프로젝트는 파일이 아니라 요청에서 받음 |
| 참조 | 이미지, vfolder, 비밀값, 자원 그룹은 이름이나 id 로 적고 서버가 계획을 생성할 때 id 로 변환. 이름이 없거나 둘 이상이면 400 이고, 둘 이상이면 id 로 적음 |
| 비교 | 파일을 전체 정의로 보고 목표 리비전과 비교. 적지 않은 칸은 기본값. component 의 API 로 수정한 값도 파일과 다르면 계획에 표시하고 파일의 값으로 변경 |
| 교체하는 변경 | 리비전의 칸, 의존 관계, `recreate` 와 다른 전략 사이의 변경, 종료 대기의 기본값이 달라지는 주소의 추가와 삭제. 수, 규칙, 그 밖의 전략 설정만 다르면 replica 를 교체하지 않음 |
| 의존 관계 | 추가한 의존은 교체 전에 접근 토큰을 발급. 뺀 의존의 토큰은 이전 replica 가 모두 끝난 후 purge |
| `auto_scaling` | 있으면 `replica_count` 를 비교하지 않음. 둘 다 적으면 400 |
| 이름, 종류 | 이름이 다르면 삭제와 추가. 삭제하거나 종료 중인 component 와 같은 vfolder 를 쓰기로 mount 하는 추가와 수정은 400. 같은 이름의 종류 변경은 400 |

| 적용 | 규칙 |
|---|---|
| 계획과 확인 | 계획은 추가, 교체, 수정, 삭제할 component 와 바뀌는 칸을 반환하고 아무것도 변경하지 않음. 적용 요청은 계획의 식별자를 포함하고, 그 후 다른 요청이 정의나 목표 값을 변경했으면 409. worker 가 진행 중인 적용을 반영한 변경은 제외 |
| 첫 적용 | 같은 이름의 group 이 프로젝트에 없으면 생성 |
| 다시 적용 | `creating`, `ready`, `failed` 에서 허용. 종료 중이거나 종료된 group 은 409 이고, purge 한 후 적용하면 새로 생성. `failed` 는 `creating` 으로 돌아감. 진행 중인 적용의 남은 변경은 취소하고 새 적용으로 대체 |
| 삭제와 순서 | 적용 요청에 삭제할 component 를 모두 적고, 계획과 다르면 409. 의존 대상부터 적용해 준비된 후 다음으로 진행하며, 삭제는 마지막에 역순 |
| 실패 | 실패한 component 에서 멈추고 사유를 표시. 적용을 마친 component 는 유지하고, 다시 적용하면 남은 차이만 처리 |
| 권한 | 첫 적용은 group 생성의 권한(BEP-1104), 그 후는 group 의 UPDATE 와 변경마다 component API 가 요구하는 권한. 하나라도 없으면 아무것도 적용하지 않음 |
| bare-metal | 정의와 적용 규칙이 같음. 지원하지 않는 칸은 계획에서 거부 |

기각한 대안: 파일에 없는 component 를 확인 없이 삭제. 이름을 잘못 적으면 메시지 큐가 종료됩니다.

기각한 대안: CLI 가 component 의 API 를 차례로 호출. 중간에 끊기면 적용이 멈추고, WebUI 와 다른 client 가 같은 규칙을 다시 구현합니다.

### 데이터와 교체

![recreate 전략의 교체와 노드 장애](BEP-1112/recreate.ko.svg)

데이터는 사용자가 만든 vfolder 에 두고, 배포 전략 `recreate` 를 추가합니다. `recreate` 는 이전 replica 가 끝난 것을 확인한 후에만 새 replica 를 시작합니다. 기본 rolling 으로 교체한 확인에서는 이전과 새 메시지 큐가 약 39초 겹쳤고, 저장에 성공했다고 응답한 작업이 회차마다 27~28건 사라졌습니다.

| `recreate` | 규칙 |
|---|---|
| 적용 범위 | 리비전 교체, 되돌리기, replica 삭제, 노드 비우기, 노드 장애에서 모두 같음 |
| 수 | replica 는 0 또는 1. 더 크거나 자동 조정 규칙이 있으면 400 |
| 종료 대기 | 요청을 전달할 다른 replica 가 없으므로 신호 전에 기다리지 않음. `termination_grace_period` 는 0 이고 다른 값을 적으면 400 |
| 시작 실패 | 제한 시간은 이전 replica 가 끝난 후부터 계산. 되돌리거나 다음 리비전을 적용할 때 준비되지 않은 replica 를 정상 종료하고, 끝난 것을 확인한 후 시작. 강제로 삭제하지 않음 |
| Kubernetes | replica 가 하나인 StatefulSet 으로 실행. 다른 전략은 지금처럼 Deployment |
| 전략의 변경 | 이전 객체의 replica 가 끝난 것을 확인한 후 새 객체를 생성. 시작하지 못하면 같은 순서로 이전 객체와 전략의 값을 되돌림 |
| bare-metal | node agent 가 이전 컨테이너의 종료를 보고한 후 새 replica 의 노드를 정함 |

| 데이터와 장애 | 규칙 |
|---|---|
| component 삭제, group 종료 | vfolder 를 삭제하지 않음. 계획과 종료 결과에 남는 vfolder 를 표시 |
| 다시 추가 | 같은 vfolder 를 mount 하면 남은 데이터로 시작 |
| 쓰기 mount 와 다른 전략 | 허용하고, 이전과 새 replica 가 함께 쓸 수 있음을 계획에 표시 |
| 노드와 연결이 끊김 | 새 replica 를 시작하지 않고 사유를 표시. 노드가 돌아오면 이어서 진행 |
| 노드가 꺼짐 | superadmin 이 전원이 꺼진 것을 확인해 기록하면 다른 노드에서 시작. 자동으로 판단하지 않음 |
| 확인의 적용과 해제 | Kubernetes 는 노드에 `node.kubernetes.io/out-of-service` taint 를 추가하며, 그 노드의 모든 Pod 가 삭제됨. bare-metal 은 그 노드의 replica 를 끝난 것으로 기록. 노드를 다시 사용하기 전에 superadmin 이 확인을 해제하고 worker 가 taint 를 제거 |
| Node 객체의 삭제 | 삭제하면 확인 없이 새 replica 가 시작됨. 클러스터 관리자가 전원이 꺼진 노드만 삭제 |

기각한 대안: `max_surge` 0 과 `max_unavailable` 1. 종료 중인 replica 를 기다리지 않아 약 28초 겹쳤고 회차마다 22~23건이 사라졌습니다. 종료 대기를 0 으로 두면 겹치지 않았지만, 종료가 느린 프로그램에는 보장되지 않습니다.

기각한 대안: Kubernetes Deployment 의 `Recreate`. 리비전을 교체할 때만 기다리고, 삭제되거나 노드에서 비워진 Pod 는 끝나기 전에 새 Pod 가 생성됩니다.

기각한 대안: 폴더의 잠금 파일. 저장소마다 잠금의 동작이 다르고, 노드를 잃으면 잠금을 풀 시점을 정할 수 없습니다.

### worker 의 종료와 자동 조정

![worker 의 수 조정과 종료](BEP-1112/worker.ko.svg)

종료 신호(SIGTERM)가 새 작업을 받지 말라는 알림이고, 신호 후 `stop_timeout` 동안 실행 중인 작업을 기다립니다. 지금은 신호 전에 30초를 기다려 그동안 worker 가 새 작업을 15건 더 받았으므로, 주소가 없는 component 에는 바로 신호를 보냅니다. 자동 조정은 배포의 자동 조정 설계를 따르고 값을 읽을 component 의 지정만 추가합니다.

| 종료 | 규칙 |
|---|---|
| `termination_grace_period` | 신호 전에 요청이 빠지기를 기다리는 시간. 생략하면 리비전을 생성할 때 주소(ingress frontend)가 있으면 30초, 없으면 0 으로 정해 리비전에 저장. 정의를 거치지 않고 주소만 변경하면 다음 리비전이나 재적용까지 저장된 값을 사용하므로, 필요하면 값을 직접 적음 |
| `stop_timeout` | 신호 후 프로세스가 끝나기를 기다리는 시간. 기본값 10초, 1초 이상 24시간 이하 |
| 시간 초과 | 프로세스를 강제로 종료. 끝나지 않은 작업의 재전달은 메시지 큐의 설정을 따름 |
| 적용 시점 | 종료되는 replica 의 리비전에 적힌 값을 사용 |
| 수를 줄일 때 | 종료할 worker 는 실행 환경이 선택. 작업 중인지 확인하지 않음 |
| 사용량 한도 | 끝날 때까지 종료 중인 replica 를 사용량에 포함(BEP-1110) |
| bare-metal | 같은 두 값을 node agent 가 적용 |

| 자동 조정 | 규칙 |
|---|---|
| `source_component` | 같은 group 의 component. 생략하면 자기 자신. 지표 주소가 없으면 400 |
| 조회 범위 | 지정한 component 의 deployment 로 제한. 지표는 메시지 큐가 아닌 component 가 내도 됨 |
| 권한 | 규칙을 쓸 때 조정할 deployment 의 UPDATE 와 source 의 READ. 판정할 때마다 만든 사용자의 source READ 를 확인 |
| 값을 읽지 못함 | 수를 유지하고 사유를 표시. 메시지 큐에 연결하지 못하는 동안 앱은 이전 값이나 0 을 내지 않고 지표를 빼야 함 |
| 최소 수 | 1. 0 까지 줄이지 않음 |
| source 의 삭제 | 규칙이 참조하는 component 의 삭제는 409 |
| bare-metal | 임계값 규칙만 지원. 목표 값 규칙(`target_per_replica`)은 400 |

기각한 대안: 종료 전에 앱의 HTTP 주소를 호출. 포트가 없는 worker 에 주소를 요구하고, 앱마다 호출의 의미가 달라집니다.

기각한 대안: 메시지 큐의 길이를 읽는 전용 기능. 제품마다 연결 방법이 달라 API 가 특정 메시지 큐에 의존합니다.

### 연결과 비밀값

![component 의 연결과 비밀값의 전달](BEP-1112/connect.ko.svg)

component 는 BEP-1104 의 주소와 접근 토큰으로 gateway 를 거쳐 메시지 큐에 연결합니다. 접근 토큰은 gateway 를 통과할 권한만 확인하고, 연결한 쪽의 구분은 메시지 큐가 자체 인증으로 합니다. 비밀값은 이름으로 참조하고 리비전에는 값 대신 비밀값의 버전을 저장합니다.

| 연결 | 규칙 |
|---|---|
| 주소 | WebSocket 은 `_URL` 의 scheme 을 `wss` 로 변경해 사용. WebSocket 이 없는 메시지 큐는 TCP 주소(BEP-1092)가 필요 |
| 재연결 | client 가 다시 연결. 메시지 큐의 교체와 gateway 의 재시작 때 연결이 끊김 |
| 끊긴 동안의 게시 | 실패로 보인 게시도 저장될 수 있음. 앱이 작업마다 고유한 id 로 중복을 제거 |
| 연결한 쪽의 구분 | component 마다 다른 사용자와 비밀값을 메시지 큐에 설정. 인증 group 의 HTTP 주소는 접근 토큰을 확인한 후 앱에 전달하지 않음. TCP 주소는 토큰을 확인하지 않아 메시지 큐의 인증과 IP 허용 목록으로 제한 |
| bare-metal | 사이트 Envoy 의 주소로 같게 동작 |

| 비밀값 | 규칙 |
|---|---|
| `secret_environ` | 환경 변수 이름(`name`)과 비밀값 이름(`secret`)의 목록. 목록 안이나 `environ` 과 이름이 겹치면 400 |
| 버전 | 계획을 생성할 때의 마지막 버전으로 고정. 비밀값이 바뀐 후 다시 적용하면 참조하는 component 가 계획에 교체로 표시됨 |
| 권한 | 리비전을 생성하는 사용자에게 비밀값의 READ 가 필요 |
| 조회 | 리비전, kernel, 계획, 이력은 비밀값의 이름과 버전만 반환 |
| `environ` | 값을 그대로 반환. 비밀값은 `secret_environ` 에 적음 |
| 컨테이너 안 | 환경 변수로 보임. replica 에서 명령을 실행할 수 있는 사용자는 값을 읽을 수 있음 |
| 예약한 이름 | `secret_environ` 은 `BACKENDAI_` 로(BEP-1074), `environ` 은 `BACKENDAI_COMPONENT_` 로 시작하면 400. 리비전을 추가할 때도 같음 |

기각한 대안: group 안에서만 쓰는 이름. gateway 주소로 연결이 11분 유지됐고 gateway 를 재시작하면 정상 절차에서 0.04초, 강제 종료에서 약 13초 안에 작업 손실 없이 다시 연결되어, BEP-1104 의 결정을 변경할 근거가 없습니다.

기각한 대안: 조회에서 `environ` 의 모든 값을 숨김. 비밀이 아닌 설정도 확인할 수 없고, DB 에는 평문이 남습니다.

기각한 대안: gateway 가 연결한 component 의 이름을 header 로 전달. 메시지 큐는 자체 protocol 로 인증하므로 이 header 를 읽지 않습니다.

## 영향

- BEP-1104: 재적용을 추가하고 `failed` 인 group 과 의존 관계의 수정을 허용합니다.
- BEP-1110: `recreate` 는 StatefulSet 으로 실행하고 되돌리기와 노드 장애의 처리가 다릅니다.
- BEP-1097: 자동 조정 규칙의 조회 대상에 같은 group 의 component 를 추가합니다.
- 종료: 주소가 없는 배포의 신호 전 대기가 30초에서 0 으로 바뀝니다.
- 가용성: `recreate` 는 교체하는 동안 메시지 큐에 연결할 수 없습니다.
- 권한: worker 에 StatefulSet 의 변경과 노드 taint 의 변경을 추가합니다.

## 구현 순서

1. 종료 시간: `stop_timeout` 과 신호 전 대기의 기본값으로 작업을 끝내고 종료하는 목표를 해소
2. `recreate`: StatefulSet 실행과 노드 꺼짐의 확인으로 겹치지 않는 교체 목표를 해소
3. 비밀값: 저장, 버전, `secret_environ` 으로 비밀값의 참조 목표를 해소
4. 재적용 API: 계획과 적용으로 정의 파일의 목표를 해소. 1, 2, 3 이 선행
5. CLI: 정의 파일을 읽고 계획을 보여 준 후 적용. 4 가 선행
6. 다른 component 의 지표: `source_component` 로 조정 목표를 해소. 자동 조정의 구현과 4 가 선행

## 참고

- [BEP-1074](BEP-1074-container-secret-references.ko.md): 비밀값의 버전과 참조
- [BEP-1092](BEP-1092-v2-app-access.ko.md): 주소와 접근 토큰
- [BEP-1097](BEP-1097-v2-metrics.ko.md): 지표와 규칙의 권한
- [BEP-1104](BEP-1104-v2-deployment-layers.ko.md): deployment group
- [BEP-1110](BEP-1110-v2-runtime-interface.ko.md): 배포 실행
- 자동 조정 설계: "v2 배포의 자동 조정과 유휴 판정"(BEP 번호 미정)
- BAI-4233: 지금의 group 으로 배포하고 연결한 결과
- BAI-4234: 교체, 종료, 재연결의 측정(NATS 2.11, 초당 1.5건 게시, 3회)
- Kubernetes: [Recreate][k8s-recreate], [StatefulSet 의 Pod 삭제][k8s-delete]

[k8s-recreate]: https://kubernetes.io/docs/concepts/workloads/controllers/deployment/#recreate-deployment
[k8s-delete]: https://kubernetes.io/docs/tasks/run-application/force-delete-stateful-set-pod/

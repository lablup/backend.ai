# Gateway ext_authz 작업

worker 작업은 인증 용도 ingress gateway 의 Gateway 에 인증 설정을 유지한다.

## Gateway 의 ext_authz 설정은 worker 의 주기 작업이 유지한다

| 결정 | 고정된 위치 |
|---|---|
| lease `ingress_gateway_auth` 의 작업이 15초마다 인증 용도 ingress gateway 의 Gateway 를 관측한다. 새 토큰은 hash 를 DB 에 저장한 뒤 클러스터에 작성하고, 클러스터의 토큰 hash 가 저장한 hash 와 같고 Gateway 가 설정을 적용한 경우에만 `applied` 로 저장한다. 공개 용도 ingress gateway 에는 작성하지 않는다 | `internal/worker/periodic/gatewayauth/job.go` |
| 설정의 spec 이나 토큰이 다르면 적용되지 않음으로 낮추고 다시 작성한다. spec 과 토큰이 같고 적용되지 않았으면 작성하지도 발급하지도 않는다. 관측에 실패하면 저장한 상태를 변경하지 않고, 실행 환경을 사용할 수 없으면 `applied` 인 상태를 변경하지 않는다. 요청이 시간 초과된 실행 환경의 나머지 Gateway 는 다음 주기에 처리한다 | `internal/worker/periodic/gatewayauth/job.go` |
| 토큰 원문은 메모리에만 있다. 재시작한 worker 는 설정이 그대로면 토큰을 교체하지 않고, 다시 작성해야 하는 경우에 새로 발급한다. 적용된 토큰은 7일이 지나면 교체하고, 이전 hash 는 새 토큰이 적용되고 1분 뒤 삭제한다 | `internal/worker/periodic/gatewayauth/job.go` |
| 인증 용도 ingress gateway 가 1분 넘게 사용하지 않은 Gateway 의 설정은 삭제 직전에 lease 와 사용 여부를 확인하고 삭제한다. 지금 그 Gateway 를 사용하는 공개 group 의 frontend 의 route 가 그 공개 주소의 host 만 가진 경우를 빼고, route 가 남아 있으면 삭제하지 않는다 | `internal/worker/periodic/gatewayauth/unused.go` |
| Manager api 의 Service 와 WebUI 의 출처는 `-gateway-auth-file` 의 JSON 이다. 없으면 인증 용도 ingress gateway 를 `failed` 와 사유로 저장하고 worker 는 계속 실행한다 | `internal/worker/app/gatewayauth.go`, `deploy/k8s/worker-gateway-auth.example.json` |

한계는 다음과 같다.

- 누가 정책을 수정하면 다음 주기까지 인증 없이 열릴 수 있다.
- 설정이 남는 동안 같은 Gateway 의 공개 앱은 401 이다.
- 공개 group 의 도메인을 삭제하면 다시 입력할 때까지 이전 인증 설정이 남아 그 Gateway 의 공개 앱은 401 이다.
- 다른 namespace 의 HTTPRoute 는 보지 못한다. 그 route 가 있어도 설정을 삭제한다.
- 정책을 삭제한 직후 새 route 가 생기는 틈은 작업이 차단하지 않는다. route 를 작성하는 쪽이 `applied` 를 다시 확인해야 한다.
- 토큰을 교체하는 동안과 설정을 다시 작성하는 동안에는 `applied` 가 아니다.
- 실행 환경의 namespace 를 변경한 경우 이전 namespace 의 설정은 삭제하지 않고 기록을 남긴다.
- 이전 namespace 의 기록이나 route 가 남아 삭제하지 못한 Gateway 가 `applied` 가 아닌 동안에는 그 실행 환경 전체의 이전 hash 삭제가 멈추고 이전 토큰이 계속 유효하다.
  - 이전 namespace 의 기록은 아래 순서로 해소한다. 순서를 지키지 않으면 앱이 인증 없이 열릴 수 있다.
    1. 그 Gateway 를 사용하는 인증 용도 ingress gateway 를 먼저 다른 Gateway 로 옮기거나 삭제한다.
    2. 모든 namespace 에서 `parentRefs` 로 그 Gateway 나 그 ListenerSet 을 지정한 HTTPRoute 가 없는지 확인한다. 하나라도 있으면 아래를 진행하지 않는다.
    3. 그 namespace 의 ClientTrafficPolicy `bai-auth-<Gateway>` 를 삭제한 뒤 SecurityPolicy `bai-auth-<Gateway>` 를 삭제한다.
    4. `ingress_gateway_auths` 에서 그 row 를 삭제한다.
  - route 가 남은 Gateway 는 그 HTTPRoute 를 삭제하면 작업이 설정과 row 를 삭제한다.

## Gateway 의 설정은 Gateway 를 key 로 둔다

- `ingress_gateway_auths` 의 key 는 ingress gateway 가 아니라 Gateway 다. worker 가 작성한 설정을 삭제할 수 있도록 row 는 ingress gateway 가 삭제되거나 Gateway 가 바뀐 뒤에도 남는다. ingress gateway 의 컴포넌트 토큰 hash 는 그 ingress gateway 를 참조하는 다른 Gateway 의 row 가 없을 때만 삭제한다.
- ingress gateway 의 ext_authz 설정은 그 ingress gateway 가 지금 사용하는 Gateway 의 `ingress_gateway_auths` row 가 그 `ingress_gateway_id` 이고 상태가 `applied` 인 경우에만 적용됨이다. `ingress_gateway_id` 와 `state` 만 읽으면 Gateway 를 변경한 직후 떠난 Gateway 의 row 를 적용됨으로 본다.
- API 서버는 인증 용도 ingress gateway 를 답할 때마다 위 조건의 row 를 읽어 `authState`, `authFailureReason` 으로 내보내고, 그 row 가 없으면 `pending` 이다. 저장한 사유가 API 로 나가므로 worker 는 클러스터의 에러 원문을 log 에만 남기고, Envoy Gateway 의 condition 은 message 를 빼고 저장한다. 클러스터 주소, 계정 이름, 토큰이 섞일 수 있기 때문이다.
- 실행 환경을 purge 하면 `ingress_gateway_auths` row 도 삭제한다. 연결할 수 없는 클러스터의 실행 환경도 purge 할 수 있어야 하기 때문이다. 정책 두 개는 클러스터에 남을 수 있다. ingress gateway 가 삭제된 뒤에는 그 토큰의 hash 가 없어 요청을 거부하므로, 같은 클러스터를 다시 등록해 그 Gateway 를 공개 용도 ingress gateway group 에 사용하는 경우에는 두 정책을 직접 삭제한다.

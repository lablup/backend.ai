<!-- context-for-ai
type: detail-doc
parent: BEP-1088 (v2 확장 지점)
scope: webhook 호출의 timeout, 실패 정책, 서명, 재시도
depends-on: [mechanisms.ko.md]
-->

# BEP-1088: webhook 정책

## 설계

### 호출 정책

![webhook 호출 정책](ext-webhook.ko.svg)

인증 webhook 은 요청 단위로 동기 호출하고 실패하면 거부하며, 로그인 webhook 은 `failure_policy` 와 무관하게 항상 거부합니다. 이벤트와 알림 webhook 은 worker 가 `transition_history`(BEP-1095)를 읽어 비동기로 전달하고 실패해도 호스트 동작에 영향을 주지 않습니다.

| 항목 | 인증 webhook | 이벤트, 알림 webhook |
|---|---|---|
| 호출 | 인증 요청 하나마다 동기 | 상태가 바뀐 history row 마다 비동기. 상태가 그대로인 row 는 보내지 않음 |
| 전달 위치 | 없음 | webhook 마다 기록. 늦게 커밋된 row 를 놓치지 않도록 최근 구간을 겹쳐 읽음 |
| `timeout` | 설정값 | 설정값 |
| `failure_policy` | 인증(로그인) webhook: 항상 거부, `failure_policy` 무시(BEP-1101). 그 밖의 인증 webhook: `deny`(기본) 또는 `allow` | 재시도 후 포기, 기록만 남김 |
| 재시도 | 없음 | 호스트가 횟수 상한까지 간격을 늘려 재시도 |
| 서명 | 요청 본문에 HMAC, entity extension 의 `secret`(BEP-1096)으로 검증 | 같음 |
| 순서 | 설정한 순서대로 호출하고 첫 결정을 씀 | 순서 보장 없음, 서비스가 중복 전달을 처리 |

기각한 대안: 인증 webhook 의 기본 실패 정책을 `allow` 로 둠. 인증 서비스가 멈추면 인증이 열립니다.

## 참고

- Kubernetes admission webhook: `failurePolicy`, `admissionReviewVersions` 의 선례
- Envoy ext_authz: `failure_mode_allow` 의 선례

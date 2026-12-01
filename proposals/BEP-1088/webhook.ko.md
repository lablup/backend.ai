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

인증 webhook 은 요청 단위로 동기 호출하고 실패하면 거부합니다. 이벤트와 알림 webhook 은 이벤트 row 에서 비동기로 전달하고 실패해도 호스트 동작에 영향을 주지 않습니다.

| 항목 | 인증 webhook | 이벤트, 알림 webhook |
|---|---|---|
| 호출 | 인증 요청 하나마다 동기 | 이벤트 row 마다 비동기 |
| `timeout` | 설정값 | 설정값 |
| `failure_policy` | `deny`(기본) 또는 `allow` | 재시도 후 포기, 기록만 남김 |
| 재시도 | 없음 | 호스트가 횟수 상한까지 간격을 늘려 재시도 |
| 서명 | 요청 본문에 HMAC, 설정의 비밀로 검증 | 같음 |
| 순서 | 설정한 순서대로 호출하고 첫 결정을 씀 | 순서 보장 없음, 서비스가 중복 전달을 처리 |

기각한 대안: 인증 webhook 의 기본 실패 정책을 `allow` 로 둠. 인증 서비스가 멈추면 인증이 열립니다.

## 참고

- Kubernetes admission webhook: `failurePolicy`, `admissionReviewVersions` 의 선례
- Envoy ext_authz: `failure_mode_allow` 의 선례

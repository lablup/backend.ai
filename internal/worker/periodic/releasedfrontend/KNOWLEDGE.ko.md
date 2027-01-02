# 해제 대기 ingress frontend 작업

worker 작업은 frontend, session, deployment 가 끝난 뒤 ingress 가 남기는 것을 삭제한다.

## 해제 대기인 ingress frontend 는 worker 의 주기 작업이 삭제한다

| 결정 | 고정된 위치 |
|---|---|
| lease `released_ingress_frontend` 의 작업이 15초마다, 해제 대기가 된 지 1분이 지난 frontend 의 route 를 삭제한 뒤 row 를 삭제한다. 1분은 해제 전에 읽은 값으로 route 를 작성하는 호출(제한 10초)이 끝나는 시간이다. 대상의 종류와 상태는 보지 않는다 | `internal/worker/periodic/releasedfrontend/job.go` |
| 이름과 포트의 확보 row 는 route 를 삭제한 뒤에 frontend 와 함께 삭제한다. frontend 가 남지 않은 backend 는 ingress 삭제를 요청했거나(`desired_state` 가 `purged`) 대상이 끝난 경우에만 그 ingress 와 함께 삭제하고, 그 deployment 의 나머지 frontend 를 반영 대기로 변경한다. 그 밖에는 backend, ingress, 토큰을 남기고 같은 앱에 다시 추가한 frontend 가 사용한다. | `internal/store/common/ingressclaim/change.go` |
| 실행 환경이 없고 worker 에 기본 실행 환경도 없으면 route 가 없는 것으로 본다 | `internal/worker/environment/router.go` 의 `AppAddressRouter.DeleteRoute` |
| 세션이나 deployment 에 ingress frontend 가 남은 자원 그룹에 지정된 실행 환경의 변경과 비우기, 그런 자원 그룹이 있는 실행 환경의 namespace 변경은 conflict 이다(해제 대기 포함). 실행 환경이 없는 그룹은 frontend 가 있어도 처음 지정할 수 있다. frontend 가 남은 그룹은 비울 수 없고 기본 실행 환경이 없는 worker 는 그 그룹의 route 를 만들지 않으므로, 그 frontend 는 클러스터에 route 가 없다. 처음 지정하는 쓰기는 그 frontend 를 반영 대기로 변경한다. frontend 를 생성하는 쓰기는 대상의 자원 그룹 row 를 `FOR SHARE` 로 잠근다. 실행 환경의 API 주소와 자격 증명 변경은 거부하지 않으므로, 다른 클러스터를 참조하게 변경하면 이전 클러스터의 route 가 남는다. 클러스터가 없어져 frontend 가 남으면 두 변경이 모두 conflict 다. `api_address` 와 `credential_id` 를 접근할 수 있는 클러스터로 변경하면 없는 route 의 삭제가 성공으로 처리되어 해제 대기 frontend 가 삭제된다. `ca_bundle` 이 있으면 그것도 새 클러스터의 값으로 바꾸거나 비운다. 해제 대기가 아닌 frontend 는 먼저 purge 하거나 세션을 종료한다 | `internal/store/common/groupcluster` |
| route 삭제에 실패한 frontend 는 남기고 다음 주기에 다시 시도한다. 실행 환경에 접근할 수 없거나 그 환경이 등록되지 않았으면 그동안 frontend 와 이름, 포트가 남는다. 요청이 시간 초과된 실행 환경의 나머지 frontend 는 다음 주기에 처리한다. 그동안 그 deployment 의 purge 는 conflict 다 | `internal/worker/periodic/releasedfrontend/job.go` |
| 같은 작업이 terminating, terminated replica group 의 Service 를 삭제한다. 그 state 가 된 지 1분이 지나고, deployment 의 frontend 가 모두 `applied` 여야 한다(종료할 deployment 는 frontend 가 없어야 한다). terminating 인 group 은 다시 사용되지 않는다. 결과는 `runtime_objects`(종류 `app_service`)에 기록하고, 실패는 다시 시도하며 없는 Service 의 삭제는 성공이다 | `internal/store/worker/releasedfrontend` |
| 같은 작업이 끝난 세션의 Service 를 삭제한다. 끝난 지 1분이 지나고 세션의 ingress frontend 가 없어야 한다. 삭제하면 `runtime_objects` 의 등록(종류 `session_app_service`)을 삭제하고, 그 뒤에 보존 정리가 세션을 purge 한다. 실패는 그 등록에 기록하고 다음 주기에 시도하지 않은 것 뒤에 다시 시도한다. 끝난 세션은 다시 실행되지 않고 frontend 가 생기지 않는다 | `internal/store/worker/releasedfrontend` |
| deployment 의 purge 는 group row 를 삭제하기 전에 삭제가 기록되지 않은 Service 의 실행 환경을 `runtime_objects` 에 남긴다. 작업이 삭제한 뒤 그 row 도 삭제한다 | `KeepGroupServices` (`internal/store/api/deployment/queries.sql`) |
| 한계: 이 기록이 생기기 전에 purge 된 deployment 의 Service 는 남는다. group 이 끝난 뒤 삭제하기 전에 자원 그룹의 실행 환경이 변경되면 이전 클러스터의 Service 는 남는다. 세션의 frontend 가 모두 없어진 뒤 Service 를 삭제하기 전에 변경된 경우의 세션 Service 도 같다 | `internal/store/worker/releasedfrontend` |
| 늦은 쓰기의 한계: group 이 끝나기 전에 읽은 값으로 시작한 주소 쓰기가 Service 삭제보다 늦게 클러스터에 도착하면 Service 가 다시 생겨 남는다. 세션이 끝나기 전에 시작한 쓰기도 같다 | `internal/worker/appwrite/write.go` |
| 실행 환경이 삭제된 purge 된 group 의 기록은 클러스터를 호출하지 않고 삭제한다. 그 클러스터의 Service 는 남는다. 등록돼 있고 접근할 수 없는 환경은 계속 재시도한다 | `internal/store/worker/releasedfrontend` |

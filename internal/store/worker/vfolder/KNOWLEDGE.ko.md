# vfolder worker store

vfolder 의 user directory 를 다룹니다. 여러 package 에 걸친 배경은 [store 배치](../../KNOWLEDGE.ko.md) 에 있습니다.

## user directory 는 별도 Machine 을 가진다

- 사용자 디렉터리(`vfolder_user_directories`)는 vfolder 의 field 이다. vfolder 와 사용자마다 한 행이고 worker 에 자체 Machine 이 있다. API 서버는 vfolder 의 상태와 무관하게 세션 생성 트랜잭션에서 행을 `creating` 으로 기록하고, `failure_code` 가 `owner_mismatch` 나 `vfolder_failed` 가 아닌 `failed` 행은 `creating` 으로 되돌린다(`reset`). reset 은 이전 작업의 관측(`runtime_objects`)도 삭제한다. API 서버는 `storage_proxy_attempts` 를 변경하지 않는다. Storage Proxy 클라이언트가 최종 failed 상태나 거부된 요청을 읽을 때 시도를 dead 로 표시하므로 reset 뒤의 요청은 다음 시도이다. 사용자 디렉터리의 소유자나 mode 가 기대와 달라 커널이 종료되면, worker 는 세션의 `kernel_terminated` 전이에서 `ready` 행을 `creating` 으로 되돌리고 관측을 삭제하고 그 시도를 dead 로 표시한다.

- 환경이 실행하는 replica group 에는 커널이 없으므로 worker 가 세션 생성과 같이 사용자 디렉터리를 기록한다. uid 는 종료되지 않은 세션의 커널, 종료되지 않은 배포의 group 이 사용하는 리비전(target group 이 primary group 보다 먼저이고, group 안에서는 완성된 target 리비전, 없으면 current. 여러 배포는 가장 최근 리비전), 종료된 세션의 커널, 사용자의 순서로 정한다.

## purge 는 vfolder 를 mount 하는 대상을 기다린다

- 끝나지 않은 kernel 이나 세션 없는 replica 가 mount 하는 vfolder 는 강제 purge 가 아닌 한 worker 가 삭제하지 않는다. replica 의 mount 는 그 revision 의 `deployment_revision_mounts` 와 `model_revisions` 의 model folder 이다.

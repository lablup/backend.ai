# entity share store

share offer 의 lock 을 다룹니다. 여러 package 에 걸친 배경은 [store 배치](../../KNOWLEDGE.ko.md) 에 있습니다.

## ingress 의 offer 는 row 를 잠근다

- entity share 는 ingress 를 대상으로 하는 공유를 생성할 때 ingress row 를 `FOR SHARE` 로 잠근다. `purged` 요청(`UPDATE`)과 삭제는 이 잠금을 기다리고, 삭제가 공유를 함께 삭제한다. 공유 생성은 ingress row 외에 대상, group, frontend 를 잠그지 않으므로 삭제 순서와 교착하지 않는다. 삭제를 요청한 ingress 의 공유 생성은 conflict 다. 공유의 조회는 대상 이름에 세션이나 deployment 의 이름과 앱 이름이나 포트를 조합한 값(`entityshare.IngressTargetName`)을 반환하며, 페이지마다 ingress 대상용 조회 하나를 더 실행한다.
- store 는 pool 을 가지지 않고 모든 읽기와 쓰기를 조립의 `pipeline.Env` 로 실행합니다.

## 공유 제안은 대상의 row 를 잠근다

- `deployment` 나 `ingress` 를 대상으로 한 share 생성은 대상 row 를 `FOR SHARE` 로 잠급니다. 대상의 purge 는 share 생성의 commit 을 기다린 후 share 와 node 를 함께 삭제합니다. 이미 purge 된 ingress 의 share 생성은 NotFound 입니다.

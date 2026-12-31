# ingress gateway store

ingress gateway 쓰기의 lock 을 다룹니다. 여러 package 에 걸친 배경은 [store 배치](../../KNOWLEDGE.ko.md) 에 있습니다.

## 생성은 execution environment 를 먼저 잠근다

- ingress gateway 의 생성은 실행 환경의 row 를 `FOR SHARE` 로 잠그고 Gateway namespace 를 확인하므로, 실행 환경의 수정과 삭제는 생성이 끝날 때까지 기다린다. 생성은 이 잠금을 ingress 게이트웨이 그룹 잠금보다 먼저 잡는다. frontend 생성은 자원 그룹을 잡고 그룹을 기다리고, 자원 그룹의 클러스터나 namespace 를 변경하는 쓰기는 실행 환경을 잡고 자원 그룹을 기다리므로, 순서가 반대면 셋이 교착한다. 게이트웨이 수정은 그룹을 먼저 공유 잠금으로 잡아 frontend 생성이 기다리지 않는다. `ingress_gateways.settings` 는 `sqlc.yaml` 의 override 로 `entityext.Settings` 다.

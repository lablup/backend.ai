# Sokovan deployment: 배경

> 규칙은 `../AGENTS.md`, 구조는 `README.md` 에 있다. handler 가 따르는 sokovan coordinator 모델은 [`../KNOWLEDGE.ko.md`](../KNOWLEDGE.ko.md) 에 있다.

이 패키지는 sokovan coordinator 의 배포 쪽을 담는다: 배포와 그 replica 를 tick 마다 진행시키는 handler 와 reconciler 다. 이 문서는 롤백이 첫 배포를 어떻게 처리하는지를 다룬다.

## 롤백된 첫 배포는 replica 가 serving 중이면 유지한다

- 롤백은 current revision 을 복원하는데, 첫 배포에는 복원할 current revision 이 없다.
- serving 중인 replica 가 없으면 DESTROYING 으로 가는데, 그대로 두면 아무것도 serving 하지 않는 READY 배포로 남기 때문이다.
- 배포 중인 revision 의 replica 가 하나라도 serving 중이면 rollout 을 그 revision 으로 끝내고 READY 가 되는데, 삭제하면 트래픽을 받는 replica 까지 종료되기 때문이다.
- desired replica 수는 요청한 값 그대로 두므로, 아직 뜨는 중인 replica 도 그 수에 포함되고 scaling reconcile 은 그 session 이 종료된 뒤에야 대체한다.

## replica 는 첫 health probe 를 통과해야 serving 이 된다

- route 는 warming-up probe 가 성공해야 RUNNING 이면서 traffic ACTIVE 가 된다.
- 롤백은 scaling reconcile 과 같은 쿼리로 수를 세므로, 둘이 말하는 serving 은 같은 replica 다.

## history 는 어느 쪽이든 그 수를 남긴다

- 롤백에 도달한 첫 배포는 유지되든 삭제되든 `check_serving_replicas` step 에 "N of M replicas serving" 을 기록한다.
- 삭제되는 배포는 message "Initial deployment has no serving replica" 도 함께 남긴다.

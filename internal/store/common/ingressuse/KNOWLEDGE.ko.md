# store ingressuse

default ingress gateway group 의 사용 허용을 다룹니다. 여러 package 에 걸친 배경은 [store 배치](../../KNOWLEDGE.ko.md) 에 있습니다.

## 생성은 default group 의 사용 허용을 함께 쓴다

- 도메인, 프로젝트, 개인 프로젝트를 생성하는 쓰기는 `store/common/ingressuse` 로 기본 인증 group 의 사용 허용을 같은 트랜잭션에서 쓴다. 기본 표시의 잠금을 공유 모드로 잡고 기본 group 을 읽으며, 표시를 옮기는 쓰기는 같은 잠금을 배타로 잡아 이전 group 을 읽은 생성의 commit 을 기다린다. 기본 인증 group 이 없으면 연결 없이 생성한다.

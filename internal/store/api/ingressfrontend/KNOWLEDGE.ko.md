# ingress frontend store

ingress 의 읽기와 session app 의 생성을 다룹니다. 여러 package 에 걸친 배경은 [store 배치](../../KNOWLEDGE.ko.md) 에 있습니다.

## ingress 와 frontend 는 한 store 가 읽고 만든다

- ingress 의 단건 조회와 bulk get 은 frontend 와 같은 store(`store/api/ingressfrontend`)가 ingress 의 READ 로 판정해 읽는다. frontend 의 조회 형태를 함께 사용하며, id 수와 무관하게 문장 3개다
- 이미 있는 세션의 앱에 ingress 를 생성하는 `createSessionIngress` 는 세션 row 를 `FOR NO KEY UPDATE` 로 잠그고 상태를 확인한 뒤 `ingressclaim.CreateAppIngress` 를 호출한다. 같은 앱의 두 생성은 이 잠금으로 하나만 성공한다.

# v2 채팅 연결 정보

## 목표

사용자가 채팅에 사용하는 OpenAI 호환 endpoint 의 연결 정보를 v2 서버에 저장하고, 다른 브라우저에서도 본인만 다시 사용합니다.

| 목표 | 현재 | 완료 기준 | 관련 이슈 |
|---|---|---|---|
| 연결 정보의 저장 | 일부. 생성, 조회, 검색은 있음(`api/graphql/chat-connection.graphqls`). 수정과 삭제는 없음 | 저장한 연결을 다른 브라우저에서 조회하고 수정, 삭제 | BAI-3851, BAI-3852 |
| API key 의 암호화 | 있음. 재암호화 대상(`internal/store/api/secretreencrypt/targets.go`) | 암호화를 켠 DB 에 암호문만 남고 재암호화 뒤 새 key 를 사용 | BAI-3851 |
| 본인용 원문 조회 | 있음. `revealChatConnectionApiKey` 와 REST `POST`(`internal/store/api/chatconnection/reveal.go`) | 소유자의 로그인 세션만 원문을 받고 감사 기록이 남음 | BAI-3853 |
| 채팅 화면과 도우미의 사용 | 아직 없음. 도우미는 주소만 `userConfig` 에 저장함(WebUI `webUIAssistantPrompt.ts`) | 새로고침 뒤 API key 를 다시 입력하지 않고 채팅 | (WebUI Epic) |

## 목표가 아닌 것

- WebUI 서버나 Manager 의 채팅 요청 전달, 대화 내용의 저장: 다루지 않습니다.
- 연결의 공유, 관리자의 조회와 관리: 다루지 않습니다.
- 배포의 본인용 접근 토큰 발급과 검증: BEP-1092 에서 다룹니다.
- endpoint 의 CORS 설정과 연결 확인: 지금처럼 브라우저가 직접 합니다.
- SDK, CLI 에서의 API key 원문 조회: 다루지 않습니다.
- secret 의 저장 형식, key 관리, 암호화를 켜는 설정: BEP-1065 를 따릅니다.

## 설계

### 연결 정보의 저장과 소유

![연결 정보의 소유와 권한 판정](BEP-1109/ownership.ko.svg)

연결 정보는 SSH 키, 개인 토큰처럼 user 의 field 이고, 구조 가이드의 조직 묶음에 user 의 field 하나가 추가됩니다. 권한 그래프의 node 가 없어 user 의 READ, UPDATE 를 판정한 뒤, store 가 모든 동작에서 요청자가 소유자인지 다시 확인합니다. 남의 연결은 superadmin, monitor 도 거부하고, 대리 실행 중인 요청도 거부합니다.

| `chat_connections` 의 칸(API) | 규칙 |
|---|---|
| `user_id`(`userId`) | 소유자. 만든 뒤 변경하지 않음. 사용자를 purge 하면 함께 삭제(FK `ON DELETE CASCADE`) |
| `name` | 필수, 1~64자, 사용자 안에서 유일. 겹치면 409 |
| `base_url`(`baseUrl`) | 필수, 2048자 이하의 `http`, `https` 주소. 끝의 `/` 는 제거. 사용자 정보, query, fragment, 공백이 있거나 port 가 비었거나 1~65535 밖이면 400 |
| `api_key`(`apiKey`, `hasApiKey`) | 선택, 8192 byte 이하. 조회와 검색 응답에는 `hasApiKey` 만 있고 원문은 원문 조회 동작으로만 받음 |
| `model` | 선택, 256자 이하. 비우면 화면이 endpoint 의 모델 목록에서 선택 |

| 동작(GraphQL) | 규칙 |
|---|---|
| `createMyChatConnection` | 요청자의 연결을 생성. 다른 사용자를 지정하는 입력은 없음 |
| `chatConnection(id)`, `myChatConnections` | 소유자의 조회와 검색 |
| `updateChatConnection` | `apiKey` 를 생략하면 유지, `null` 이면 삭제, 빈 문자열은 400 |
| `updateChatConnection` 의 주소 변경 | scheme, host, port 가 바뀌는데 저장한 key 가 있고 `apiKey` 를 생략하면 400 |
| `purgeChatConnection` | 소유자가 즉시 삭제. 상태 전이와 soft delete 는 없음. REST 는 `/v2/chat-connections` |

기각한 대안: 자체 entity. 공유와 관리자 관리가 없는 값에 권한 그래프, 역할, 공유가 추가됩니다.

### API key 의 암호화와 원문 조회

![API key 의 저장과 원문 조회 흐름](BEP-1109/reveal.ko.svg)

`chat_connections.api_key` 는 row id 를 associated data 에 추가하는 secret column 이라, 다른 row 에 복사한 암호문은 복호화되지 않습니다. 원문 조회는 감사 기록이 남도록 쓰기 동작으로 만듭니다(GraphQL mutation `revealChatConnectionApiKey`, REST `POST`).

| 저장 | 규칙 |
|---|---|
| 형식 | BEP-1065 의 저장 형식. 쓰기 provider 가 `plain`(기본값)이면 다른 secret 처럼 평문 |
| 재암호화 | `secretreencrypt` 의 대상 column 에 추가. 상태 조회의 개수에도 포함 |
| 로그, 에러 | 원문 타입은 출력하면 가려지고, 에러와 감사 기록에는 key, 암호문을 넣지 않음 |

| 원문 조회 | 규칙 |
|---|---|
| 요청자 | 소유자만. superadmin, monitor 를 포함해 다른 사용자는 거부 |
| 대리 실행 | 대상 사용자의 권한과 무관하게 거부(`OwnActor`, 거부 감사 기록) |
| 인증 방법 | 로그인 세션만. 개인 토큰, CLI 토큰은 403. 요청 맥락에 인증 방법을 추가 |
| 응답 | `apiKey` 하나. 저장한 key 가 없으면 `null` |
| 기록 | 성공, 거부, 실패마다 감사 기록. 요청자, 대상 사용자, 동작 이름, 연결 id |

기각한 대안: 조회 API 의 field 로 원문을 반환. 읽기는 감사 기록이 없고 목록 조회로 모든 key 가 나갑니다.

### 채팅 화면과 도우미의 사용

![WebUI 가 저장하는 위치](BEP-1109/webui.ko.svg)

WebUI 는 연결을 선택할 때 원문을 조회해 지금처럼 메모리에만 두고, endpoint 를 브라우저에서 직접 호출합니다. 도우미의 선택은 app config 와 합치지 않고, `userConfig` 의 `webuiAssistant` 가 연결 id 를 참조합니다. 배포의 접근 토큰은 저장하지 않고, 만료 1일의 BEP-1092 본인용 토큰을 브라우저 메모리에 두고 ingress 마다 하나를 다시 사용하며, 만료 5분 전이 지났거나 앱이 401 로 거부하면 새로 발급하고, 교체와 로그아웃 때 이전 토큰을 purge 합니다.

| 채팅의 대상 | 저장하는 값 | API key |
|---|---|---|
| 채팅 화면의 직접 입력 endpoint | `chat_connections`. 브라우저의 대화 기록에는 연결 id | 원문 조회 |
| 도우미의 직접 입력 endpoint | `userConfig.webuiAssistant.connectionId`(`hasApiKey` 는 없앰) | 원문 조회 |
| 배포(채팅 화면, 도우미) | 지금처럼 배포 id 와 주소. 연결은 만들지 않음 | 본인용 접근 토큰 발급 |
| 참조한 연결이 삭제됨 | id 를 조회하면 없음 | 연결을 다시 선택 |

기각한 대안: app config 의 `userConfig` 에 key 까지 저장. 암호화와 재암호화가 없고 원문 조회를 기록할 수 없습니다.

## 영향

- 권한: 관리자는 남의 연결을 조회하거나 삭제할 수 없고, 사용자 purge 로 삭제됩니다.
- 보안: 암호화를 켜지 않은 설치에서는 외부 서비스의 key 가 DB 에 평문으로 남습니다.
- 보안: 조회한 원문은 브라우저 메모리에 있어 같은 출처의 script 가 읽을 수 있습니다.
- 호환성: 도우미의 직접 입력 주소는 사용자가 한 번 다시 저장해야 연결이 됩니다.
- 배포 채팅: 삭제에 실패했거나 새로고침, 탭 닫기로 잃은 토큰은 만료까지 유효하고 목록에 남습니다.

## 구현 순서

1. 연결의 저장, 조회, 수정, 삭제(BAI-3851, BAI-3852): key 를 암호문으로 저장하고 재암호화
2. 원문 조회(1 이후, BAI-3853): 소유자의 로그인 세션만 받고 감사 기록
3. WebUI 채팅 화면(2 이후, WebUI Epic): 다른 브라우저에서 저장한 연결로 채팅
4. WebUI 도우미(3 이후, WebUI Epic): 새로고침 뒤 key 를 다시 입력하지 않음

## 참고

- [BEP-1065](BEP-1065-encrypted-secret-key-storage.ko.md): secret 저장 형식과 재암호화
- [BEP-1092](BEP-1092-v2-app-access.ko.md): ingress 의 접근 토큰
- [BEP-1093](BEP-1093-v2-credentials.ko.md): 로그인 세션, 토큰, 대리 실행
- [v2 구조 가이드](../docs/architecture/KNOWLEDGE.ko.md)

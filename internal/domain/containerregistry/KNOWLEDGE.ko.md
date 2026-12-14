# container registry entity extension 의 settings 와 자격증명

container registry 는 docker, harbor, github, ecr 처럼 entity extension 마다 값과 규칙이 다릅니다. 이 패키지는 BEP-1096 을 container registry 에 처음 적용하며 정한 결정을 담습니다. 다른 엔티티의 entity extension 을 옮길 때도 같은 기준을 따릅니다.

## 공통 값은 column 이고 entity extension 만 읽는 값은 `settings` 다

| column | 뜻 |
|---|---|
| `url`, `registry_name`, `ssl_verify`, `is_global` | 모든 entity extension 이 쓰는 값 |
| `type` | entity extension 이름. `varchar NOT NULL`, 기본값 없음. DB 는 이름과 `settings` 모양을 검사하지 않는다 |
| `namespace` | 이미지를 찾는 범위(main 의 `project`). `NULL` 가능. `(registry_name, namespace)` 는 `NULLS NOT DISTINCT` unique |
| `settings` | entity extension 만 읽는 값. `jsonb NOT NULL DEFAULT '{}'`, 객체와 8KB CHECK, `jsonb_path_ops` GIN 인덱스 하나 |
| `credential_id` | 자격증명 FK. `NULL` 은 익명 접근 |
| `webhook_secret_hash` | webhook 확인 값의 SHA-256 hash. `bytea NULL`, 32바이트 CHECK |

- registry 에는 `secret` column, `username`, `password`, `extra`, `project` 가 없다.
- `namespace` 가 필수인지와 허용하는 값은 entity extension 검증이 정한다. 필수는 `harbor`, `harbor2`, `github`, `gitlab`, `ecr`, `ecr-public`, `docker`, `ocp` 이고 `local` 은 값이 있으면 거부한다. 빈 문자열은 값이 없는 것으로 받지 않는다(`null` 을 보낸다).
- registry API 는 entity extension 의 secret 필드 이름 `secretFields` 를 보인다. container registry entity extension 은 `secret` 을 받지 않아 비어 있다. 로그인은 자격증명이다.

## 로그인은 자격증명이다

| 종류 | `principal` | `secret` | 쓰는 entity extension |
|---|---|---|---|
| `basic` | username | password | `docker`, `harbor`, `harbor2`, `ocp` |
| `token` | 계정 이름(비어도 됨) | access token | `github`, `gitlab` |
| `aws_key` | access key | secret access key | `ecr`, `ecr-public` |

- `credentials` table 은 `type`, `principal`, `secret text` 를 둔다. `secret` 은 BEP-1065 형식(`bai-enc:1:...`)이고 main 과 호환된다. aad 는 `credentials.secret` 이고 `internal/store/common/secretcol` 이 쓰고 읽는다.
- 한 entity extension 은 위 종류 하나만 받고, 자격증명 없는 익명 registry 는 모든 entity extension 이 받는다. `local` 은 자격증명을 받지 않는다.
- 자격증명이 쓰이는 동안 삭제할 수 없다(`ON DELETE RESTRICT`).

## entity extension 마다 settings, 조회 키, namespace 규칙이 다르다

| entity extension | `settings` | 조회 키 | 자격증명 | namespace 일치 | webhook |
|---|---|---|---|---|---|
| `docker` | 없음 | 없음 | `basic` | 앞부분(선언은 하나). Docker Hub 은 main 이 username 의 저장소를 나열하고, migration 이 그 값을 namespace 에 넣는다 | 없음 |
| `harbor` (API v1) | 없음 | 없음 | `basic` | 정확히, 형식 `^[a-z0-9]+(?:[._-][a-z0-9]+)*$`, 255바이트 이하 | 없음 |
| `harbor2` | 없음 | 없음 | `basic` | `harbor` 와 같음 | 수신. quota 관리 지원 |
| `github` | `owner_kind`(`users`, `orgs`) 필수 | `owner_kind` | `token` | 정확히(owner) | 없음 |
| `gitlab` | `api_endpoint` 필수(http 또는 https URL) | 없음 | `token` | 정확히(project 경로) | 없음 |
| `ecr` | `region` 선택 | `region` | `aws_key` | 앞부분(저장소 접두어) | 없음 |
| `ecr-public` | `region` 선택 | `region` | `aws_key` | 정확히(registry alias) | 없음 |
| `local` | 없음 | 없음 | 없음 | namespace 없음 | 없음 |
| `ocp` | 없음 | 없음 | `basic` | 앞부분 | 없음 |

- `ecr` 와 `ecr-public` 은 같은 settings 모양을 이름 두 개로 등록한다. 일치 방식만 다르다.
- `harbor`(API v1)는 이전 대상 row 가 있을 수 있어 entity extension 으로 남긴다. 제거는 사용 현황을 확인한 후 정한다.
- main 의 `extra.entity_type` 은 v2 RBAC 의 entity type 과 겹쳐 `owner_kind` 로 이름을 변경했다.
- entity extension 선언은 `Register`(`extensions.go`)가 하고 `internal/manager/app` 이 container registry 의 `entityext.Registry` 에 등록해 enabled 상태를 적재한다. 쓰기 검사는 `Validate` 가 한다. `Spec` 은 자격증명 종류, namespace 규칙, webhook 수신 여부를 담은 데이터다.
- 운영자가 끈 entity extension 은 목록에서 빠지고 새 registry 를 만들 수 없다. 이미 있는 row 는 남는다.

## webhook 확인 값은 hash 로만 저장한다

- `harbor2` 만 webhook 을 받는다. main 은 평문 `extra.webhook_auth_header` 를 헤더와 비교했다.
- v2 는 BEP-1093 토큰과 같은 규칙이다. Backend.AI 가 256비트 임의 값을 만들어 한 번 보이고 SHA-256 hash 만 `webhook_secret_hash` 에 둔다. 운영자가 그 값을 harbor 에 넣는다.
- 확인은 요청 값의 SHA-256 을 상수 시간으로 비교한다(`VerifyWebhook`). hash 가 없는 registry 와 빈 값은 모두 거부한다.
- 다시 발급하면 값이 바뀐다. webhook 을 받지 않는 entity extension 에 발급하면 API 가 거부한다.

## main 의 row 는 정해진 규칙으로 옮긴다

`migrations/0012_container_registry_extensions.sql` 이 한 트랜잭션으로 옮긴다. 실패하면 아무것도 바뀌지 않는다.

| main | v2 |
|---|---|
| `project` | `namespace`. 빈 문자열은 `NULL` |
| Docker Hub(`*.docker.io` 호스트의 `docker`) 의 `project` 가 비어 있음 | `username` 을 `namespace` 에 넣는다. main 은 자격증명의 username 으로 찾았다 |
| `password` 가 있는 `username`, `password` | 자격증명 하나. `github`, `gitlab` 은 `token`, 그 밖은 `basic`. 값은 표식 없는 평문으로 옮기고 BEP-1065 재암호화가 변경한다 |
| `password` 없이 `username` 만 있음 | 로그인이 아니라 익명으로 둔다 |
| `ecr`, `ecr-public` 의 `username` 이나 `password`(AWS 키 유무와 관계없음) | migration 이 실패하고 registry 를 알린다. main 은 이 로그인을 스캔에 보낸다(`container_registry/base.py:213-218`, `387-392`). v2 의 로그인은 `extra` 의 AWS 키 하나다 |
| `local` 의 `project` | migration 이 실패하고 registry 를 알린다. main 은 `project` 를 이미지 이름에 쓴다(`container_registry/base.py:293-317`, `common/docker.py` `ImageRef.from_image_str`). v2 의 `local` 은 namespace 를 받지 않는다 |
| `local` 의 `username`, `password` | 버린다. main 의 `local` 은 이 값을 쓰지 않는다(`container_registry/local.py` 의 `prepare_client_session`, `_scan_image`) |
| `ecr`, `ecr-public` 의 `extra.access_key`, `extra.secret_access_key` | 자격증명(`aws_key`). 둘 중 하나만 있으면 실패 |
| `extra.region`, `extra.entity_type`, `extra.api_endpoint` | `settings` 의 `region`, `owner_kind`, `api_endpoint`. 그 entity extension 이 쓰는 키만 옮기고, main 이 읽지 않는 entity extension 의 키는 버린다 |
| `harbor2` 의 `extra.webhook_auth_header` | SHA-256 hash 로 `webhook_secret_hash` |
| `extra` 의 그 밖의 키, 문자열이 아닌 값, 객체가 아닌 `extra` | migration 이 실패하고 registry 와 키를 알린다 |
| 같은 `(registry_name, namespace)` | migration 이 실패하고 중복 목록을 알린다 |

## legacy API 는 이름만 옛것을 쓴다

| legacy | v2 |
|---|---|
| `project` | `namespace` |
| `type` enum(`ECR_PUBLIC`) | 문자열 `type`(`ecr-public`) |
| `username`, `password`, `extra` | `credentialId` 가 참조하는 자격증명과 `settings` |
| `extra.entity_type` | `settings.owner_kind` |

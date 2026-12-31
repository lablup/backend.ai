# image 의 결정

image 는 registry namespace 에서 scan 되며 alias 와 자원 제한을 가진다. 이 문서는 그 이관에서 정한 결정이다.

images table 의 쓰기는 [image store](../../store/api/image/KNOWLEDGE.ko.md) 문서에서 다룹니다.

## image 이관에서 정한 것

| 결정 | 정해 둔 곳 |
|---|---|
| image 는 자식 table(`image_resource_limits`)이 있다. 전역 검색은 `standard.GlobalSearch` 에 한 page 의 limit 을 문장 하나로 더 읽는 `standard.Filler` 를 쓰고, scope, public, namespace 아래 검색은 같은 방식으로 limit 을 읽는 `pipeline` read 타입이다 | `internal/store/api/image/search.go`, `internal/store/api/image/rows.go`, `internal/store/api/image/store.go` (`fillLimits`) |
| namespace 아래 image 는 namespace 를 부모 scope 로 하는 `ReadScopeEach` 이고, image 아래 alias 는 image 의 READ 로 정하는 `ReadNested` 이다. 부모 아래 GraphQL field 는 부모와 인자를 key 로 하는 loader(`listLoader`)로 읽는다. `Image.aliases` 와 `ContainerRegistryNamespace.images` 의 loader 는 `requestLoaders` 의 `imageAliases`, `namespaceImages` 이고, `ArtifactStorage.namespaces` 와 `StorageBackend.storageVolumes` 의 loader 는 `storageNamespaces`, `storageVolumes` 이다 | `internal/store/api/image/search.go`, `internal/api/graphql/resolver/image.go` |
| `ImageAlias` 의 Relay id 는 image uuid 와 alias uuid 의 쌍(`EncodePairID`)이고, `ImageAlias` loader 는 쌍들을 alias 목록 하나로 읽는다 | `internal/api/graphql/resolver/image.go` |
| update 는 `type`, `label_overrides`, 자원 제한을 변경한다. 스캔이 정한 값(주소, digest, `is_local`, `labels`)은 입력이 없다. `accelerators` 는 update 마다 스캔한 label `ai.backend.accelerators` 와 같은 key 의 override 로 다시 계산하고 override 가 먼저이며, `null` override 는 없음이다 | `internal/domain/image/labels.go`, `internal/store/api/image/specs.go` |
| `labelOverrides` 의 label `ai.backend.service-ports` 는 형식, protocol, 1025 이상 65534 이하, 예약 port 2000~2003, 2200, 7681, 두 서비스가 같은 port 를 쓰는 경우를 검사한다. `pty` 는 건너뛴다 | `internal/domain/image/labels.go` |
| purge 요청이 있거나 진행 중인 image 는 update 와 alias 추가를 받지 않고, restore 는 namespace 가 ready 여야 한다. deployment revision preset 이 참조하는 image 의 purge 요청도 conflict 이다. 제한 FK 때문에 purging 에 머물기 때문이다. 모두 conflict 이다 | `internal/domain/image/rules.go`, `internal/store/api/image/rows.go` |
| alias 추가와 삭제는 image entity type 전체에 대한 쓰기(UPDATE, superadmin)이고 감사 기록은 image 를 참조한다 | `internal/store/api/image/alias.go` |
| worker purge 는 row 를 alias, 제한, graph node 와 함께 삭제한다. registry 의 tag 는 삭제하지 않고(UntagImage 는 후속), namespace 의 purge(`owner_purge`)는 이 Machine 이 다루지 않는다 | `internal/store/worker/image/image.go`, `internal/worker/machines/image` |
| `Image.namespace`, `Image.installedAgents`, `Image.sessions`, `Image.entityLabels` 는 스캔, agent, session, label 이슈를 기다리며 구현 안 됨 응답을 유지한다 | `internal/api/rest/images/handler.go`, `internal/api/graphql/resolver/image.resolvers.go` |


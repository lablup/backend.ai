# store ingressaddress

ingress frontend 주소의 읽기를 다룹니다. 여러 package 에 걸친 배경은 [store 배치](../../KNOWLEDGE.ko.md) 에 있습니다.

## ingress frontend 의 주소는 한 곳에서 읽는다

| 패키지 | 하는 일 | api | worker |
|---|---|---|---|
| `ingressaddress` | 공개 주소 규칙(`ingressfrontend.PublicAddressOf`)을 위해 deployment 의 ingress frontend 를 읽음. 여러 개를 문장 하나로 읽음. deployment 나 session 의 frontend 하나를 cluster 에 쓰는 데 필요한 값도 읽음. `domain/<entity>` 를 import 하지 않아 row 는 호출한 쪽이 규칙에 넘김 | 조회 | 조회 |

- deployment 조회의 `openToPublic` 과 그 필터는 frontend 의 현재 group 의 공개 용도와, frontend 에 URL 이 있는 동안 이전 group 의 공개 용도를 함께 셉니다(`store/common/ingressaddress` 가 둘을 읽습니다).

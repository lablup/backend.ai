# v2 자원 정책과 프로필

## 목표

사용자, project, domain 에 같은 종류의 정책과 프로필을 연결하고, resource group 과 storage group 마다 다른 값을 적용합니다.

| 목표 | 현재 | 완료 기준 | 관련 이슈 |
|---|---|---|---|
| 공통 자원 정책 | keypair, user, project 정책이 따로 있고 domain 은 정책이 없음(`migrations/0001_initial_schema.sql`) | 정책 하나를 세 대상에 연결 | (이슈 미정) |
| 그룹별 정책 | resource group 마다 한도를 다르게 정할 수 없음(같은 파일의 `keypair_resource_policies`) | 같은 사용자의 한도가 그룹마다 다르게 적용됨 | (이슈 미정) |
| 세션 기본값 | resource group 에만 기본값을 둠(같은 파일의 `scaling_groups`) | project, 사용자, domain 의 기본값이 순서대로 적용됨 | (이슈 미정) |
| 스케줄링 설정의 공유 | 설정이 resource group 의 값(같은 파일의 `scheduler_opts`) | 여러 그룹이 프로필 하나를 함께 씀 | (이슈 미정) |
| vfolder 정책 | 허용 동작이 host 이름을 key 로 둔 JSON(같은 파일의 `allowed_vfolder_hosts`) | storage group 마다 한도와 허용 동작을 정함 | (이슈 미정) |

## 목표가 아닌 것

- 각 entity 의 field 와 column 목록: API 정의와 migration 이 가집니다.
- resource group 의 사용 허용: 지금처럼 relation 이 정합니다.
- fair share 의 계산식: BEP-1026 을 따릅니다.
- v2 Storage Proxy 의 quota 적용 방법
- 사용자의 로그인과 API 키: BEP-1093 에서 다룹니다.

## 설계

### 정책과 프로필

![정책과 프로필의 구분](BEP-1098/kinds.ko.svg)

정책은 넘을 수 없는 한도와 허용 범위이고, 프로필은 생성할 때 적용할 값입니다. 다섯 종류 모두 소유자가 없는 entity 이고, 내용의 변경과 대상, 그룹에 연결하는 일은 superadmin 만 합니다. 한도의 제한 없음은 null 하나로 나타냅니다.

| entity | 내용 | 연결하는 곳 |
|---|---|---|
| `ResourcePolicy` | 자원 한도, 동시 세션 수, tier, sudo 허용, uid 범위 | 사용자, project, domain |
| `StoragePolicy` | vfolder 수, 용량, 허용 동작 | 사용자, project, domain |
| `SessionProfile` | 실행 계정, image, 자원, 환경 변수, mount 의 기본값 | 사용자, project, domain, resource group |
| `StorageProfile` | 기본 volume, 기본 mount 권한 | 사용자, project, domain |
| `SchedulingProfile` | scheduler, agent 선택, 선점, fair share, 배포의 기본값 | resource group |

기각한 대안: scheduler, 선점, fair share 를 entity 셋으로 나눔. 선점은 scheduler 의 순서를 이어받고 fair share 는 scheduler 의 입력이라, 맞지 않는 조합을 따로 거부해야 합니다.

기각한 대안: 유휴 시간과 세션 수명을 자원 정책에도 유지. BEP-1054 가 두 값을 idle checker 에서만 읽기로 했습니다.

기각한 대안: keypair 에 자원 정책을 유지. 한도를 사용자마다 세므로 키마다 다른 정책을 둘 곳이 없습니다.

### 그룹별 연결

![대상의 기본 연결과 그룹별 연결](BEP-1098/assignments.ko.svg)

대상은 정책과 프로필을 하나씩 직접 참조하고, 그룹마다 다른 값이 필요한 경우만 그룹별 연결을 추가합니다. 그룹별 연결은 대상과 그룹의 쌍마다 하나입니다. 연결이 있어도 그룹의 사용 권한은 생기지 않습니다.

| 연결 | 담는 값 |
|---|---|
| 대상과 resource group | resource policy, session profile |
| 대상과 storage group | storage policy, storage profile |
| resource group | session profile, scheduling profile |
| storage group 과 volume | volume 은 storage group 하나에만 속함 |

기각한 대안: 사용 허용 relation 에 정책 column 을 추가. relation 의 row 가 곧 사용 허용이므로, 제한하려고 추가한 row 가 권한을 넓힙니다.

### 한도의 적용

![한도의 검사 범위](BEP-1098/limits.ko.svg)

직접 연결한 정책은 모든 그룹을 합친 사용량에, 그룹별 정책은 그 그룹 안의 사용량에 적용합니다. 세션은 사용자, project, domain 의 정책을 모두 통과해야 합니다. vfolder 수와 용량은 소유한 project 와 domain 의 정책으로 검사하고, 개인 project 는 사용자의 정책을 씁니다.

| 값 | 여러 정책이 해당할 때 |
|---|---|
| 자원 한도, 동시 세션 수 | 모두 통과해야 함. 넘는 세션은 `pending` 에서 기다림 |
| vfolder 수, 용량 | 모두 통과해야 함. 넘으면 거부 |
| 세션 하나의 값(tier, 컨테이너 수) | 가장 작은 값. 넘으면 생성을 거부 |
| sudo 허용 | 하나라도 금지하면 거부 |
| uid 범위 | 모든 범위 안이어야 함 |
| vfolder의 허용 동작 | 요청한 사용자, project, domain 의 직접 연결과 그룹별 연결을 모두 합침. 어디에도 없으면 거부 |
| 한도가 없는 대상, 정책에 없는 slot | 정책이 없는 대상은 검사하지 않음. 정책에 없는 slot 은 그 정책의 설정에 따라 0 또는 제한 없음 |

### 값을 정하는 순서

![세션의 값을 정하는 순서](BEP-1098/resolve.ko.svg)

세션을 생성할 때 값을 정해 저장하며, 이후 프로필을 변경해도 실행 중인 세션은 바뀌지 않습니다. 대상마다 그룹별 프로필을 먼저 보고 없으면 직접 연결한 프로필을 봅니다. 정한 값이 tier, 컨테이너 수, sudo, uid 의 정책을 벗어나면 생성을 거부합니다.

| 값 | 순서 |
|---|---|
| image, 자원, mount 등 세션의 기본값 | 요청, project, 사용자, domain, resource group |
| uid, 기본 gid | project, 사용자의 개인 값, 사용자, domain, resource group, agent 의 기본값 |
| 추가 gid | project, 사용자, domain, resource group 의 값을 모두 합침 |
| sudo | project, 사용자, domain, resource group 중 처음 정한 값 |
| 기본 volume | project(개인 project 는 사용자), domain, 서버 설정. 직접 연결한 프로필만 봄 |
| 기본 mount 권한 | project(개인 project 는 사용자), domain 의 순서로 storage group 별 프로필, 직접 연결한 프로필 |

기각한 대안: 자원과 mount 목록을 여러 프로필에서 합침. 값 하나를 빼려면 모든 프로필을 수정해야 하므로 비어 있지 않은 첫 목록을 씁니다.

## 영향

- API: 기존 정책 세 종류가 `ResourcePolicy` 와 `StoragePolicy` 로 바뀝니다.
- keypair: 사용자의 기본 keypair 의 자원 정책이 사용자로 옮겨집니다.
- resource group: 스케줄링 설정과 세션 기본값이 프로필로 옮겨집니다.
- 이관: 쓰고 있는 정책의 조합마다 새 정책 하나를 만들어 지금의 한도를 유지합니다.
- 이관: 0, 음수, 무한대로 적은 제한 없음을 null 로 변경합니다.
- 이관: 유휴 시간과 세션 수명은 idle checker 와 사용자의 연결로 옮깁니다.
- 이관: volume 마다 storage group 하나를 만들어 지금의 허용 동작을 유지합니다.

## 구현 순서

1. 정책과 프로필: 다섯 entity 와 storage group 의 API, 기존 값의 이관
2. 대상의 연결: 사용자, project, domain 의 직접 연결과 그룹별 연결
3. 세션의 적용: 한도 검사와 값을 정하는 순서
4. vfolder의 적용: vfolder 한도와 허용 동작, 기본 volume

## 참고

- [BEP-1026](BEP-1026-fair-share-scheduler.ko.md): fair share 의 계산
- [BEP-1015](BEP-1015-keypair-user-project-resource-policy-reorg.ko.md): 대체됨
- [BEP-1054](BEP-1054-reconciler-based-idle-checker.ko.md): 유휴 시간과 세션 수명
- [BEP-1055](BEP-1055-preemption-scheduler-mechanics.ko.md): 세션의 우선순위와 선점
- [BEP-1077](BEP-1077-project-scoped-ownership.ko.md): vfolder의 project 소유
- [BEP-1093](BEP-1093-v2-credentials.ko.md): 사용자의 자격 증명
- [BEP-1096](BEP-1096-v2-pluggable-implementations.ko.md): scheduler 구현의 등록

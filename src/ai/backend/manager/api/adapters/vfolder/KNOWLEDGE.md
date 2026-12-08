---
name: vfolder-adapter-scenarios
type: reference
description: what the vfolder adapter guarantees, as scenarios; the tests in tests/scenario/bai_scenario/manager/vfolder match these
scope: src/ai/backend/manager/api/adapters/vfolder
keywords: [vfolder, scenario, adapter, rbac, ownership]
generated:
  by: claude-code/opus-5
  at: 2026-09-10
status: draft
---
# 폴더 어댑터 — 시나리오

규칙은 상위 디렉터리의 `AGENTS.md`에 있다.

개인 폴더는 만든 사람의 스코프에 생긴다. 그래서 폴더를 만들 권한은 그 사용자 자신에게
걸린다. 폴더가 놓일 스토리지 호스트는 도메인과 키페어 정책이 함께 허용해야 한다.

<<<<<<< HEAD
## 만들기
=======
A personal vfolder is created in the scope of the user who created it. The permission to create a vfolder therefore applies to that user. The storage host the vfolder is placed on must be allowed by at least one of the domain, a project the user belongs to and the keypair policy.
>>>>>>> 2fe9e6f1 (fix(BAI-2012): apply a project's allowed hosts to its members' vfolders (#17624))

| 시나리오 | 상황 | 요청 | 결과 |
|---|---|---|---|
| 권한을 받은 사용자가 만든다 | 자기 스코프에 폴더 생성 권한 | 만들기 | 소유가 그 사용자에게 있음 |
| 아무 권한도 받지 않은 사용자가 만든다 | 권한 없음 | 만들기 | 권한 부족으로 거부 |

## 조회

| 시나리오 | 상황 | 요청 | 결과 |
|---|---|---|---|
| 폴더를 만든 적 없는 사용자가 자기 것을 본다 | 폴더 없음 | 자기 폴더 조회 | 비어 있음 |

## 누구의 폴더에 닿는가

폴더는 프로젝트 아래에 있다. 개인 폴더는 그 사람의 개인 프로젝트에, 프로젝트 폴더는 그
프로젝트에 있다. 공유는 다른 스코프가 폴더를 제한을 두고 빌려 받는 것이다. 폴더에 닿는지는
폴더를 가진 스코프에 역할이 폴더 읽기를 허용하는지로 정해진다.

| 시나리오 | 상황 | 요청 | 결과 |
|---|---|---|---|
| 자기 폴더를 읽는다 | 자기 개인 폴더 하나, 자기 개인 프로젝트에 폴더 읽기 권한 | 한 폴더 읽기 | 그 폴더 |
| 권한 없이 자기 폴더를 읽는다 | 자기 개인 폴더 하나, 권한 없음 | 한 폴더 읽기 | 권한 부족으로 거부 |
| 프로젝트 역할로 프로젝트 폴더를 훑는다 | 프로젝트에 폴더 하나, 그 프로젝트에 폴더 읽기 권한 | 프로젝트 폴더 조회 | 그 폴더 |
| 권한 없이 프로젝트 폴더를 훑는다 | 프로젝트에 폴더 하나, 권한 없음 | 프로젝트 폴더 조회 | 권한 부족으로 거부 |
| 받아들인 공유로 남의 폴더를 읽는다 | 남의 개인 폴더가 읽기로 공유 제안되어 받아들임, 자기 개인 프로젝트에 폴더 읽기 권한 | 한 폴더 읽기 | 그 폴더 |
| 받아들이지 않은 공유로 남의 폴더를 읽는다 | 남의 개인 폴더가 읽기로 공유 제안만 됨, 자기 개인 프로젝트에 폴더 읽기 권한 | 한 폴더 읽기 | 권한 부족으로 거부 |

## 여러 폴더를 한 번에 읽기

다른 엔티티가 가리키는 폴더들을 id 목록으로 한 번에 읽는다. 답은 id마다 한 자리씩 입력 순서대로
오고, 호출 전체가 거부되지는 않는다. 자리마다 한 폴더 읽기와 같은 기준으로 따로 판정한다.

| 시나리오 | 상황 | 요청 | 결과 |
|---|---|---|---|
| 자기 폴더를 id로 읽는다 | 자기 개인 폴더 하나, 자기 개인 프로젝트에 폴더 읽기 권한 | 그 폴더 id 하나 | 그 폴더 |
| 권한 없이 자기 폴더를 id로 읽는다 | 자기 개인 폴더 하나, 권한 없음 | 그 폴더 id 하나 | 그 자리는 권한 부족 거부 |
| 읽을 수 있는 폴더, 읽을 수 없는 폴더, 없는 id를 함께 읽는다 | 자기 개인 폴더 하나, 남의 개인 폴더 하나, 자기 개인 프로젝트에 폴더 읽기 권한 | 자기 폴더, 남의 폴더, 없는 id 순 | 순서대로 그 폴더, 권한 부족 거부, 권한 부족 거부 |
| 받아들인 공유로 남의 폴더를 id로 읽는다 | 남의 개인 폴더가 읽기로 공유 제안되어 받아들임, 자기 개인 프로젝트에 폴더 읽기 권한 | 그 폴더 id 하나 | 그 폴더 |
| 받아들이지 않은 공유로 남의 폴더를 id로 읽는다 | 남의 개인 폴더가 읽기로 공유 제안만 됨, 자기 개인 프로젝트에 폴더 읽기 권한 | 그 폴더 id 하나 | 그 자리는 권한 부족 거부 |
| 슈퍼관리자가 있는 폴더와 없는 id를 함께 읽는다 | 남의 개인 폴더 하나, 행위자는 슈퍼관리자 | 그 폴더 id와 없는 id | 그 폴더, 없는 id 자리는 빈 값 |
| 빈 목록으로 읽는다 | 권한 없음 | 빈 id 목록 | 빈 목록 |

슈퍼관리자가 아닌 사용자에게는 없는 id도 권한 부족으로 거부된다. 폴더가 없다는 사실은 권한 없는
사용자에게 드러나지 않는다. 빈 값은 슈퍼관리자만 본다.

## 아직 적지 않은 것

`admin_search`, `batch_load_fields`, `bulk_delete`, `bulk_purge`, `clone`,
`create_download_session`, `create_in_project`, `create_upload_session`, `delete`,
`delete_files`, `deploy`, `get_folder_usage`, `list_files`, `mkdir`, `move_file`, `purge`,
`restore`.

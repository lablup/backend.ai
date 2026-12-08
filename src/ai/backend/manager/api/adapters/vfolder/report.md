## vfolder

[무엇을 보장하는가](/src/ai/backend/manager/api/adapters/vfolder/KNOWLEDGE.md) · [어댑터](/src/ai/backend/manager/api/adapters/vfolder/adapter.py)

Not exercised by any scenario: admin_search, batch_load_fields, batch_load_permissions, bulk_delete, bulk_purge, clone, create_download_session, create_in_project, create_upload_session, delete, delete_files, deploy, get_folder_usage, list_files, list_mount_policies, mkdir, move_file, purge, restore, scoped_search, set_mount_policy, unset_mount_policy.

<<<<<<< HEAD
### batch_loading
=======
- built from ops (4)
  - admin_search: representative success ✓ · representative rejection ✓
  - batch_load_by_ids: representative success ✓ · representative rejection ✓
  - project_search: representative success ✓ · representative rejection ✓
  - scoped_search: representative success ✓ · representative rejection ✓
- direct implementation (26)
  - batch_load_mount_permissions: success present 1 · rejection present 1 (partial_bulk)
  - batch_load_permissions: success present 1 · rejection present 1 (partial_bulk)
  - bulk_delete: success absent · rejection absent (partial_bulk): SCENARIO-GAP
  - bulk_purge: success absent · rejection absent (single_entity): SCENARIO-GAP
  - clone: success present 1 · rejection present 2 (single_entity)
  - create: success present 2 · rejection present 2 (scope)
  - create_download_session: success present 1 · rejection present 1 (single_entity)
  - create_in_project: success present 1 · rejection present 1 (scope)
  - create_upload_session: success present 1 · rejection present 1 (single_entity)
  - delete: success present 1 · rejection present 1 (single_entity)
  - delete_files: success present 1 · rejection present 1 (single_entity)
  - deploy: success present 1 · rejection present 2 (scope, single_entity)
  - get: success present 2 · rejection present 2 (single_entity)
  - get_folder_usage: success present 2 · rejection present 1 (single_entity)
  - list_files: success present 1 · rejection present 1 (single_entity)
  - list_mount_policies: success present 1 · rejection present 1 (single_entity)
  - mkdir: success present 1 · rejection present 1 (single_entity)
  - move_file: success present 1 · rejection present 1 (single_entity)
  - partial_bulk_delete: success present 2 · rejection absent (partial_bulk): SCENARIO-GAP
  - partial_bulk_restore: success present 3 · rejection absent (partial_bulk): SCENARIO-GAP
  - partial_bulk_update: success present 2 · rejection absent (partial_bulk): SCENARIO-GAP
  - purge: success present 1 · rejection present 2 (single_entity)
  - restore: success present 1 · rejection present 1 (single_entity)
  - set_mount_policy: success present 1 · rejection present 2 (single_entity)
  - unset_mount_policy: success present 1 · rejection present 1 (single_entity)
  - update: success present 1 · rejection present 2 (single_entity)
>>>>>>> 2fe9e6f1 (fix(BAI-2012): apply a project's allowed hosts to its members' vfolders (#17624))

#### [a-batch-load-answers-a-node-or-a-refusal-for-each-id-in-order](/tests/scenario/bai_scenario/manager/vfolder/test_batch_loading.py) — pass

<<<<<<< HEAD
자기 폴더만 읽을 수 있는 사용자가 자기 폴더, 공유받지 않은 남의 폴더, 없는 id를 한 번에 요청하면, 입력 순서대로 그 폴더, 거부, 거부가 온다
=======
| scenario | verdict |
|---|---|
| [when a superadmin holding no role searches every vfolder, the vfolder seeded in advance comes back](#searching-a-superadmin-searches-every-folder) | answered |
| [when a regular user tries to search every vfolder, it is rejected for lack of permission](#searching-a-regular-user-may-not-search-every-folder) | rejected |

**batch_load_by_ids**

| scenario | verdict |
|---|---|
| [when a user granted nothing gives an empty id list, an empty list comes back without a permission check](#batch_loading-a-batch-load-of-no-ids-answers-an-empty-list) | answered |
| [when a user granted vfolder read in their personal project loads their own vfolder by id, that vfolder comes back](#batch_loading-a-user-granted-folder-read-loads-their-own-folder-by-id) | answered |
| [when a user who accepted a read share of someone else's vfolder loads it by id, that vfolder comes back](#batch_loading-an-accepted-share-loads-someone-elses-folder-by-id) | answered |
| [when the superadmin asks for someone else's vfolder and a missing id together, the vfolder comes back as a node and the missing id entry as an empty value](#batch_loading-the-superadmin-batch-load-leaves-a-missing-id-empty) | answered |
| [when a user who can read only their own vfolder asks for their vfolder, someone else's unshared vfolder and a missing id in one call, their vfolder, a rejection and a rejection come back in input order](#batch_loading-a-batch-load-answers-a-node-or-a-rejection-for-each-id-in-order) | rejected |
| [when a user granted nothing loads their own vfolder by id, the call succeeds but that entry is rejected for lack of permission](#batch_loading-a-user-granted-nothing-gets-a-rejection-in-place-of-their-own-folder) | rejected |
| [when a user who was offered someone else's vfolder but did not accept loads it by id, the call succeeds but that entry is rejected for lack of permission](#batch_loading-an-unanswered-offer-gets-a-rejection-in-place-of-someone-elses-folder) | rejected |

**project_search**

| scenario | verdict |
|---|---|
| [when a user granted vfolder read in a project lists the vfolders of that project, the vfolders of that project come back](#reaching-a-user-granted-folder-read-in-a-project-lists-its-folder) | answered |
| [when a user granted nothing tries to list the vfolders of a project, it is rejected for lack of permission](#reaching-a-user-granted-nothing-may-not-list-a-projects-folders) | rejected |

**scoped_search**

| scenario | verdict |
|---|---|
| [when a user granted vfolder read in their own scope searches by a name fragment, ordered by name ascending and limited to one page, one page holding only their two matching vfolders in name order comes back](#searching-a-search-narrows-to-the-matching-folder-in-order-and-page) | answered |
| [when a user who has created no vfolder lists their own vfolders, the answer is empty](#vfolder-a-user-who-has-made-no-folder-lists-none) | answered |
| [when a user granted nothing tries to search the vfolders of their own scope, it is rejected for lack of permission](#searching-a-user-granted-nothing-may-not-search-their-own-scope) | rejected |

**batch_load_mount_permissions**

| scenario | verdict |
|---|---|
| [when the user who can read their own personal vfolder loads the mount level they get, an answer holding the read-write level comes back](#batch_permissions-the-owner-of-a-personal-folder-loads-the-read-write-mount-level) | answered |
| [when a user granted nothing loads the mount level they get, the call succeeds but that entry is rejected for lack of permission](#batch_permissions-a-user-granted-nothing-gets-a-rejection-in-place-of-a-mount-level) | rejected |

**batch_load_permissions**

| scenario | verdict |
|---|---|
| [when a user granted vfolder read loads the permissions they hold, an answer holding only the read permission comes back](#batch_permissions-a-user-granted-folder-read-loads-their-permissions) | answered |
| [when a user granted nothing loads the permissions they hold, the call succeeds but that entry is rejected for lack of permission](#batch_permissions-a-user-granted-nothing-gets-a-rejection-in-place-of-permissions) | rejected |

**clone**

| scenario | verdict |
|---|---|
| [when a user granted clone on a cloneable vfolder of their own clones it under a new name, the cloned vfolder comes back](#cloning-a-user-granted-clone-copies-a-cloneable-folder) | answered |
| [when a user granted nothing tries to clone their own vfolder, it is rejected for lack of permission](#cloning-a-user-granted-nothing-may-not-clone-their-folder) | rejected |
| [when a user tries to clone a vfolder not marked cloneable, it is rejected](#cloning-cloning-a-folder-not-marked-cloneable-is-refused) | rejected |

**create**

| scenario | verdict |
|---|---|
| [a user can create their own vfolder on a host that a project they belong to allows, even when neither the domain nor the keypair policy allows it](#storage_hosts-a-project-member-makes-their-own-folder-on-a-host-only-the-project-allows) | answered |
| [when a user granted vfolder create in their own scope creates a vfolder, its ownership belongs to that user](#vfolder-a-user-granted-folder-create-makes-one-of-their-own) | answered |
| [when a user granted nothing tries to create a vfolder, it is rejected for lack of permission](#vfolder-a-user-granted-nothing-may-not-make-a-folder) | rejected |
| [when a user tries to create their own vfolder on a host that none of the domain, the keypair policy and the projects they belong to allows, it is rejected](#storage_hosts-a-user-outside-the-project-may-not-make-their-own-folder-on-its-host) | rejected |

**create_download_session**

| scenario | verdict |
|---|---|
| [when a user granted vfolder read opens a download session for the folder, the token and address to download from come back](#files-a-user-granted-folder-read-opens-a-download-session) | answered |
| [when a user granted nothing tries to open a download session for a folder, it is rejected for lack of permission](#files-a-user-granted-nothing-may-not-open-a-download-session) | rejected |

**create_in_project**

| scenario | verdict |
|---|---|
| [when a user granted vfolder create in a project creates a folder owned by that project, the folder belongs to the project](#creating-a-user-granted-folder-create-in-a-project-makes-a-project-folder) | answered |
| [when a user granted nothing tries to create a project-owned vfolder, it is rejected for lack of permission](#creating-a-user-granted-nothing-may-not-make-a-project-folder) | rejected |

**create_upload_session**

| scenario | verdict |
|---|---|
| [when a user granted vfolder update opens an upload session for the folder, the token and address to upload to come back](#files-a-user-granted-folder-update-opens-an-upload-session) | answered |
| [when a user granted nothing tries to open an upload session for a folder, it is rejected for lack of permission](#files-a-user-granted-nothing-may-not-open-an-upload-session) | rejected |

**delete**

| scenario | verdict |
|---|---|
| [when a user granted vfolder soft delete in their personal project soft deletes their own vfolder, that vfolder comes back delete-pending](#deleting-a-user-granted-soft-delete-soft-deletes-their-folder) | answered |
| [when a user granted nothing tries to soft delete their own vfolder, it is rejected for lack of permission](#deleting-a-user-granted-nothing-may-not-soft-delete-their-folder) | rejected |

**delete_files**

| scenario | verdict |
|---|---|
| [when a user granted vfolder update deletes files inside the folder, the id of the background task doing it comes back](#files-a-user-granted-folder-update-deletes-files) | answered |
| [when a user granted nothing tries to delete files inside a folder, it is rejected for lack of permission](#files-a-user-granted-nothing-may-not-delete-files) | rejected |

**deploy**

| scenario | verdict |
|---|---|
| [when a user granted deployment create in a project deploys a model vfolder they can read, the id and name of the deployment made come back](#deploying-a-user-granted-deployment-create-deploys-a-model-folder) | answered |
| [when a user granted folder read but not deployment create tries to deploy a model vfolder, it is rejected for lack of permission](#deploying-a-user-without-deployment-create-may-not-deploy-a-model-folder) | rejected |
| [when a user tries to deploy a vfolder not used as a model, it is rejected as not a model folder](#deploying-deploying-a-folder-not-used-as-a-model-is-refused) | rejected |

**get**

| scenario | verdict |
|---|---|
| [when a user granted vfolder read in their personal project reads their own vfolder, that vfolder comes back](#reaching-a-user-granted-folder-read-reads-their-own-folder) | answered |
| [when a user who accepted a read share of someone else's vfolder reads it, that vfolder comes back](#reaching-an-accepted-share-reads-someone-elses-folder) | answered |
| [when a user granted nothing tries to read their own vfolder, it is rejected for lack of permission](#reaching-a-user-granted-nothing-may-not-read-their-own-folder) | rejected |
| [when a user who was offered someone else's vfolder but did not accept tries to read it, it is rejected for lack of permission](#reaching-an-unanswered-offer-may-not-read-someone-elses-folder) | rejected |

**get_folder_usage**

| scenario | verdict |
|---|---|
| [when a user granted vfolder read reads the usage of a folder pointing at a path the manager does not own, the call answers no usage](#usage-a-user-granted-folder-read-reads-no-usage-for-an-unmanaged-folder) | answered |
| [when a user granted vfolder read in their personal project reads their folder's usage, the usage the storage answered comes back](#usage-a-user-granted-folder-read-reads-the-folder-usage) | answered |
| [when a user granted nothing tries to read a folder's usage, it is rejected for lack of permission](#usage-a-user-granted-nothing-may-not-read-the-folder-usage) | rejected |

**list_files**

| scenario | verdict |
|---|---|
| [when a user granted vfolder read lists the files of the folder, the list the storage answered comes back](#files-a-user-granted-folder-read-lists-the-files) | answered |
| [when a user granted nothing tries to list the files of a folder, it is rejected for lack of permission](#files-a-user-granted-nothing-may-not-list-the-files) | rejected |

**list_mount_policies**

| scenario | verdict |
|---|---|
| [when a user granted vfolder read lists the mount levels set on the folder, the list holding them comes back](#mount_policies-a-user-granted-folder-read-lists-the-mount-levels) | answered |
| [when a user granted vfolder update sets another user's mount level and then a user holding no permission tries to list the levels set on the folder, it is rejected for lack of permission](#mount_policies-a-user-granted-nothing-may-not-list-the-mount-levels) | rejected |

**mkdir**

| scenario | verdict |
|---|---|
| [when a user granted vfolder update makes directories inside the folder, the paths made come back](#files-a-user-granted-folder-update-makes-directories) | answered |
| [when a user granted nothing tries to make directories inside a folder, it is rejected for lack of permission](#files-a-user-granted-nothing-may-not-make-directories) | rejected |

**move_file**

| scenario | verdict |
|---|---|
| [when a user granted vfolder update moves a file inside the folder, where it came from and went to comes back](#files-a-user-granted-folder-update-moves-a-file) | answered |
| [when a user granted nothing tries to move a file inside a folder, it is rejected for lack of permission](#files-a-user-granted-nothing-may-not-move-a-file) | rejected |

**partial_bulk_delete**

| scenario | verdict |
|---|---|
| [when a user granted vfolder soft delete in their personal project soft deletes their two vfolders and someone else's vfolder in one call, their two vfolders come back delete-pending and the other user's vfolder comes back in the failed list for lack of permission](#partial_bulk-a-user-granted-folder-soft-delete-soft-deletes-their-folders-of-several) | answered |
| [when a user granted nothing tries to soft delete several vfolders in one call, none is soft deleted and all come back in the failed list for lack of permission](#partial_bulk-a-user-granted-nothing-soft-deletes-none-of-several-folders) | answered |

**partial_bulk_restore**

| scenario | verdict |
|---|---|
| [when a user granted vfolder soft delete restores their two soft-deleted vfolders in one call, both come back ready for use](#partial_bulk-restoring-several-folders-brings-them-back) | answered |
| [when a user granted vfolder soft delete restores their trashed folder and another user's folder in one call, only their folder comes back and the other user's folder comes back in the failed list for lack of permission](#partial_bulk-restoring-several-folders-leaves-anothers-out) | answered |
| [when a user granted vfolder soft delete restores a trashed vfolder and a folder whose deletion is in progress in one call, only the trashed folder comes back and the other comes back in the failed list](#partial_bulk-restoring-several-folders-leaves-the-purging-one-out) | answered |

**partial_bulk_update**

| scenario | verdict |
|---|---|
| [when a user granted vfolder update in their personal project updates their two vfolders and someone else's vfolder in one call, their two vfolders come back updated and the other user's vfolder comes back in the failed list for lack of permission](#partial_bulk-a-user-granted-folder-update-updates-their-folders-of-several) | answered |
| [when a user granted nothing tries to update several vfolders in one call, none is updated and all come back in the failed list for lack of permission](#partial_bulk-a-user-granted-nothing-updates-none-of-several-folders) | answered |

**purge**

| scenario | verdict |
|---|---|
| [when a user granted vfolder hard delete purges their trashed vfolder, that vfolder comes back delete-ongoing](#purging-a-user-granted-hard-delete-purges-a-trashed-folder) | answered |
| [when a user granted nothing tries to purge their trashed vfolder, it is rejected for lack of permission](#purging-a-user-granted-nothing-may-not-purge-their-folder) | rejected |
| [when a user tries to purge a vfolder that is not in the trash, it is rejected as the status does not allow it](#purging-purging-a-folder-outside-the-trash-is-refused) | rejected |

**restore**

| scenario | verdict |
|---|---|
| [when a user granted vfolder soft delete restores their trashed vfolder, the id of that vfolder comes back](#restoring-a-user-granted-soft-delete-restores-their-trashed-folder) | answered |
| [when a user granted nothing tries to restore their trashed vfolder, it is rejected for lack of permission](#restoring-a-user-granted-nothing-may-not-restore-their-folder) | rejected |

**set_mount_policy**

| scenario | verdict |
|---|---|
| [when a user granted vfolder update sets another user's mount level to read-only, the level now set comes back](#mount_policies-a-user-granted-folder-update-sets-another-users-mount-level) | answered |
| [when a user granted nothing tries to set a mount level, it is rejected for lack of permission](#mount_policies-a-user-granted-nothing-may-not-set-a-mount-level) | rejected |
| [when a user tries to set the folder owner's mount level, it is rejected](#mount_policies-setting-the-owners-own-mount-level-is-refused) | rejected |

**unset_mount_policy**

| scenario | verdict |
|---|---|
| [when a user granted vfolder update takes back another user's mount level, its place and that the row is gone come back](#mount_policies-a-user-granted-folder-update-takes-another-users-level-back) | answered |
| [when a user granted vfolder update sets another user's mount level and then a user holding no permission tries to take it back, it is rejected for lack of permission](#mount_policies-a-user-granted-nothing-may-not-take-a-mount-level-back) | rejected |

**update**

| scenario | verdict |
|---|---|
| [when a user granted vfolder update in their personal project changes the name and options of their own vfolder, the changed vfolder comes back](#editing-a-user-granted-folder-update-renames-their-folder) | answered |
| [when a user granted nothing tries to change their own vfolder, it is rejected for lack of permission](#editing-a-user-granted-nothing-may-not-update-their-folder) | rejected |
| [when the user tries to rename it to a name their other vfolder already uses, it is rejected as an invalid value](#editing-renaming-to-a-name-the-owner-already-uses-is-refused) | rejected |

### admin_search

<a id="searching-a-superadmin-searches-every-folder"></a>

#### [a-superadmin-searches-every-folder](/tests/scenario/bai_scenario/manager/vfolder/test_searching.py): pass

when a superadmin holding no role searches every vfolder, the vfolder seeded in advance comes back
>>>>>>> 2fe9e6f1 (fix(BAI-2012): apply a project's allowed hosts to its members' vfolders (#17624))

Given

- 자기 개인 폴더 하나를 가진, 자기 개인 프로젝트에서 폴더를 읽을 수 있는 사용자 한 명과, 그 사람에게 공유되지 않은 남의 개인 폴더 하나
  - 도메인 home-1: 이 도메인의 폴더는 local:volume1에 놓을 수 있다
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 정책 default: 사용자를 만들 때 딸려 만들어지는 개인 프로젝트가 이 이름으로 찾는다
    - 사용자 정책 user-policy-1: 사용자 한 명당 폴더 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지, 폴더는 local:volume1에 놓을 수 있다
    - 일반 사용자 user-1: 자기 키와 개인 프로젝트를 갖는다
    - 사용자 정책 user-policy-2: 사용자 한 명당 폴더 10개까지
    - 키페어 정책 keypair-policy-2: 동시 세션 5개까지, 폴더는 local:volume1에 놓을 수 있다
    - 일반 사용자 user-2: 자기 키와 개인 프로젝트를 갖는다
  - 개인 폴더 folder-1: 그 사람의 개인 프로젝트에 놓이고, 쓸 수 있는 상태다
  - 개인 폴더 folder-2: 그 사람의 개인 프로젝트에 놓이고, 쓸 수 있는 상태다
  - 폴더 읽기 권한 부여
    - 역할 folder-reader-1: 이 역할이 앉은 스코프 안에서만 통한다
    - 역할 folder-reader-1: vfolder 전체에 READ 허용
    - 일반 사용자 user-1: 역할 folder-reader-1 보유

When

- VFolderAdapter.batch_load_by_ids — user-1이 folder-1, folder-2, 없는 id 순으로 일괄 읽음

Then

- 입력 순서대로 자리마다 폴더 또는 거부가 온다
  - length = 3
  - [0].id: 심은 폴더와 같다
  - [0].host = 'local:volume1'
  - [0].status = 'ready'
  - [0].metadata.name = 'folder-1'
  - [0].metadata.cloneable = False
  - [0].metadata.last_used = None
  - [0].access_control.ownership_type = 'user'
  - [0].ownership.user_id: 폴더 주인와 같다
  - [0].ownership.project_id: 폴더가 놓인 프로젝트와 같다
  - [0].ownership.creator_id: 만든 사람와 같다
  - [0].ownership.creator_email = 'user-1@scenario.local'
  - [0].unmanaged_path = None
  - [0].metadata.usage_mode: 무시함 — 타입이 이미 값을 못박는다
  - [0].metadata.quota_scope_id: 무시함 — 주인의 id로 만들어져 실행마다 다르다
  - [0].access_control.permission: 무시함 — 마운트 권한이라 이 표가 묻는 것이 아니다
  - [0].quota: 무시함 — 저장소가 답하는 값이라 여기서 말할 수 없다
  - [0].metadata.created_at: 이 실행이 쓴 시각
  - 거부: NotEnoughPermission
  - 거부: NotEnoughPermission

#### [a-batch-load-of-no-ids-answers-an-empty-list](/tests/scenario/bai_scenario/manager/vfolder/test_batch_loading.py) — pass

아무 권한도 받지 않은 사용자가 빈 id 목록을 주면, 권한 검사 없이 빈 목록이 온다

Given

- 폴더를 놓을 수 있는 도메인과, 아무 권한도 받지 않은 사용자 한 명
  - 도메인 home-1: 이 도메인의 폴더는 local:volume1에 놓을 수 있다
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 정책 default: 사용자를 만들 때 딸려 만들어지는 개인 프로젝트가 이 이름으로 찾는다
    - 사용자 정책 user-policy-1: 사용자 한 명당 폴더 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지, 폴더는 local:volume1에 놓을 수 있다
    - 일반 사용자 user-1: 자기 키와 개인 프로젝트를 갖는다

When

- VFolderAdapter.batch_load_by_ids — user-1이 빈 목록으로 일괄 읽음

Then

- 빈 목록이 온다
  - loaded = []

#### [a-user-granted-folder-read-loads-their-own-folder-by-id](/tests/scenario/bai_scenario/manager/vfolder/test_batch_loading.py) — pass

자기 개인 프로젝트에서 폴더 읽기 권한을 받은 사용자가 자기 폴더 id로 일괄 읽기를 하면, 그 폴더가 온다

Given

- 자기 개인 폴더 하나를 가진, 자기 개인 프로젝트에서 폴더를 읽을 수 있는 사용자 한 명
  - 도메인 home-1: 이 도메인의 폴더는 local:volume1에 놓을 수 있다
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 정책 default: 사용자를 만들 때 딸려 만들어지는 개인 프로젝트가 이 이름으로 찾는다
    - 사용자 정책 user-policy-1: 사용자 한 명당 폴더 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지, 폴더는 local:volume1에 놓을 수 있다
    - 일반 사용자 user-1: 자기 키와 개인 프로젝트를 갖는다
  - 개인 폴더 folder-1: 그 사람의 개인 프로젝트에 놓이고, 쓸 수 있는 상태다
  - 폴더 읽기 권한 부여
    - 역할 folder-reader-1: 이 역할이 앉은 스코프 안에서만 통한다
    - 역할 folder-reader-1: vfolder 전체에 READ 허용
    - 일반 사용자 user-1: 역할 folder-reader-1 보유

When

- VFolderAdapter.batch_load_by_ids — user-1이 folder-1 폴더 id로 일괄 읽음

Then

- 심은 폴더 하나가 통째로 온다
  - length = 1
  - [0].id: 심은 폴더와 같다
  - [0].host = 'local:volume1'
  - [0].status = 'ready'
  - [0].metadata.name = 'folder-1'
  - [0].metadata.cloneable = False
  - [0].metadata.last_used = None
  - [0].access_control.ownership_type = 'user'
  - [0].ownership.user_id: 폴더 주인와 같다
  - [0].ownership.project_id: 폴더가 놓인 프로젝트와 같다
  - [0].ownership.creator_id: 만든 사람와 같다
  - [0].ownership.creator_email = 'user-1@scenario.local'
  - [0].unmanaged_path = None
  - [0].metadata.usage_mode: 무시함 — 타입이 이미 값을 못박는다
  - [0].metadata.quota_scope_id: 무시함 — 주인의 id로 만들어져 실행마다 다르다
  - [0].access_control.permission: 무시함 — 마운트 권한이라 이 표가 묻는 것이 아니다
  - [0].quota: 무시함 — 저장소가 답하는 값이라 여기서 말할 수 없다
  - [0].metadata.created_at: 이 실행이 쓴 시각

#### [a-user-granted-nothing-gets-a-refusal-in-place-of-their-own-folder](/tests/scenario/bai_scenario/manager/vfolder/test_batch_loading.py) — pass

아무 권한도 받지 않은 사용자가 자기 폴더 id로 일괄 읽기를 하면, 호출은 성공하되 그 자리는 권한 부족으로 거부된다

Given

- 자기 개인 폴더 하나를 가진, 아무 권한도 받지 않은 사용자 한 명
  - 도메인 home-1: 이 도메인의 폴더는 local:volume1에 놓을 수 있다
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 정책 default: 사용자를 만들 때 딸려 만들어지는 개인 프로젝트가 이 이름으로 찾는다
    - 사용자 정책 user-policy-1: 사용자 한 명당 폴더 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지, 폴더는 local:volume1에 놓을 수 있다
    - 일반 사용자 user-1: 자기 키와 개인 프로젝트를 갖는다
  - 개인 폴더 folder-1: 그 사람의 개인 프로젝트에 놓이고, 쓸 수 있는 상태다

When

- VFolderAdapter.batch_load_by_ids — user-1이 folder-1 폴더 id로 일괄 읽음

Then

- 그 자리는 권한 부족으로 거부된다
  - length = 1
  - 거부: NotEnoughPermission

#### [an-accepted-share-loads-someone-elses-folder-by-id](/tests/scenario/bai_scenario/manager/vfolder/test_batch_loading.py) — pass

남의 폴더를 읽기로 공유받아 받아들인 사용자가 그 폴더 id로 일괄 읽기를 하면, 그 폴더가 온다

Given

- 남의 개인 폴더를 읽기로 공유 제안받아 받아들인, 자기 개인 프로젝트에서 폴더를 읽을 수 있는 사용자 한 명
  - 도메인 home-1: 이 도메인의 폴더는 local:volume1에 놓을 수 있다
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 정책 default: 사용자를 만들 때 딸려 만들어지는 개인 프로젝트가 이 이름으로 찾는다
    - 사용자 정책 user-policy-1: 사용자 한 명당 폴더 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지, 폴더는 local:volume1에 놓을 수 있다
    - 일반 사용자 user-1: 자기 키와 개인 프로젝트를 갖는다
    - 사용자 정책 user-policy-2: 사용자 한 명당 폴더 10개까지
    - 키페어 정책 keypair-policy-2: 동시 세션 5개까지, 폴더는 local:volume1에 놓을 수 있다
    - 일반 사용자 user-2: 자기 키와 개인 프로젝트를 갖는다
  - 개인 폴더 folder-1: 그 사람의 개인 프로젝트에 놓이고, 쓸 수 있는 상태다
  - 폴더 공유 제안 share-1: READ 권한으로 제안되고, 아직 답하지 않았다
  - 폴더 공유 제안 share-1: 받는 사람이 받아들임
  - 폴더 읽기 권한 부여
    - 역할 folder-reader-1: 이 역할이 앉은 스코프 안에서만 통한다
    - 역할 folder-reader-1: vfolder 전체에 READ 허용
    - 일반 사용자 user-2: 역할 folder-reader-1 보유

When

- VFolderAdapter.batch_load_by_ids — user-2이 folder-1 폴더 id로 일괄 읽음

Then

- 심은 폴더 하나가 통째로 온다
  - length = 1
  - [0].id: 심은 폴더와 같다
  - [0].host = 'local:volume1'
  - [0].status = 'ready'
  - [0].metadata.name = 'folder-1'
  - [0].metadata.cloneable = False
  - [0].metadata.last_used = None
  - [0].access_control.ownership_type = 'user'
  - [0].ownership.user_id: 폴더 주인와 같다
  - [0].ownership.project_id: 폴더가 놓인 프로젝트와 같다
  - [0].ownership.creator_id: 만든 사람와 같다
  - [0].ownership.creator_email = 'user-1@scenario.local'
  - [0].unmanaged_path = None
  - [0].metadata.usage_mode: 무시함 — 타입이 이미 값을 못박는다
  - [0].metadata.quota_scope_id: 무시함 — 주인의 id로 만들어져 실행마다 다르다
  - [0].access_control.permission: 무시함 — 마운트 권한이라 이 표가 묻는 것이 아니다
  - [0].quota: 무시함 — 저장소가 답하는 값이라 여기서 말할 수 없다
  - [0].metadata.created_at: 이 실행이 쓴 시각

#### [an-unanswered-offer-gets-a-refusal-in-place-of-someone-elses-folder](/tests/scenario/bai_scenario/manager/vfolder/test_batch_loading.py) — pass

남의 폴더를 공유 제안만 받고 받아들이지 않은 사용자가 그 폴더 id로 일괄 읽기를 하면, 호출은 성공하되 그 자리는 권한 부족으로 거부된다

Given

- 남의 개인 폴더를 읽기로 공유 제안받아 아직 답하지 않은, 자기 개인 프로젝트에서 폴더를 읽을 수 있는 사용자 한 명
  - 도메인 home-1: 이 도메인의 폴더는 local:volume1에 놓을 수 있다
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 정책 default: 사용자를 만들 때 딸려 만들어지는 개인 프로젝트가 이 이름으로 찾는다
    - 사용자 정책 user-policy-1: 사용자 한 명당 폴더 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지, 폴더는 local:volume1에 놓을 수 있다
    - 일반 사용자 user-1: 자기 키와 개인 프로젝트를 갖는다
    - 사용자 정책 user-policy-2: 사용자 한 명당 폴더 10개까지
    - 키페어 정책 keypair-policy-2: 동시 세션 5개까지, 폴더는 local:volume1에 놓을 수 있다
    - 일반 사용자 user-2: 자기 키와 개인 프로젝트를 갖는다
  - 개인 폴더 folder-1: 그 사람의 개인 프로젝트에 놓이고, 쓸 수 있는 상태다
  - 폴더 공유 제안 share-1: READ 권한으로 제안되고, 아직 답하지 않았다
  - 폴더 읽기 권한 부여
    - 역할 folder-reader-1: 이 역할이 앉은 스코프 안에서만 통한다
    - 역할 folder-reader-1: vfolder 전체에 READ 허용
    - 일반 사용자 user-2: 역할 folder-reader-1 보유

When

- VFolderAdapter.batch_load_by_ids — user-2이 folder-1 폴더 id로 일괄 읽음

Then

- 그 자리는 권한 부족으로 거부된다
  - length = 1
  - 거부: NotEnoughPermission

#### [the-superadmin-batch-load-leaves-a-missing-id-empty](/tests/scenario/bai_scenario/manager/vfolder/test_batch_loading.py) — pass

슈퍼관리자가 남의 폴더와 없는 id를 함께 요청하면, 그 폴더는 노드로, 없는 id 자리는 빈 값으로 온다

Given

- 남의 개인 폴더 하나와, 아무 역할도 받지 않은 슈퍼관리자 한 명
  - 도메인 home-1: 이 도메인의 폴더는 local:volume1에 놓을 수 있다
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 정책 default: 사용자를 만들 때 딸려 만들어지는 개인 프로젝트가 이 이름으로 찾는다
    - 사용자 정책 user-policy-1: 사용자 한 명당 폴더 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지, 폴더는 local:volume1에 놓을 수 있다
    - 일반 사용자 user-1: 자기 키와 개인 프로젝트를 갖는다
    - 사용자 정책 user-policy-2: 사용자 한 명당 폴더 10개까지
    - 키페어 정책 keypair-policy-2: 동시 세션 5개까지
    - 슈퍼관리자 user-2: 자기 키와 개인 프로젝트를 갖는다
  - 개인 폴더 folder-1: 그 사람의 개인 프로젝트에 놓이고, 쓸 수 있는 상태다

When

- VFolderAdapter.batch_load_by_ids — user-2이 folder-1 폴더와 없는 id를 일괄 읽음

Then

- 있는 폴더는 노드로, 없는 id 자리는 빈 값으로 온다
  - length = 2
  - [0].id: 심은 폴더와 같다
  - [0].host = 'local:volume1'
  - [0].status = 'ready'
  - [0].metadata.name = 'folder-1'
  - [0].metadata.cloneable = False
  - [0].metadata.last_used = None
  - [0].access_control.ownership_type = 'user'
  - [0].ownership.user_id: 폴더 주인와 같다
  - [0].ownership.project_id: 폴더가 놓인 프로젝트와 같다
  - [0].ownership.creator_id: 만든 사람와 같다
  - [0].ownership.creator_email = 'user-1@scenario.local'
  - [0].unmanaged_path = None
  - [0].metadata.usage_mode: 무시함 — 타입이 이미 값을 못박는다
  - [0].metadata.quota_scope_id: 무시함 — 주인의 id로 만들어져 실행마다 다르다
  - [0].access_control.permission: 무시함 — 마운트 권한이라 이 표가 묻는 것이 아니다
  - [0].quota: 무시함 — 저장소가 답하는 값이라 여기서 말할 수 없다
  - [0].metadata.created_at: 이 실행이 쓴 시각
  - [1] = None

### reaching

#### [a-user-granted-folder-read-in-a-project-lists-its-folder](/tests/scenario/bai_scenario/manager/vfolder/test_reaching.py) — pass

프로젝트에서 폴더 읽기 권한을 받은 사용자가 그 프로젝트의 폴더를 조회하면, 그 프로젝트의 폴더가 온다

Given

- 폴더 하나를 가진 프로젝트와, 그 프로젝트에서 폴더를 읽을 수 있는 사용자 한 명
  - 도메인 home-1: 이 도메인의 폴더는 local:volume1에 놓을 수 있다
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 정책 default: 사용자를 만들 때 딸려 만들어지는 개인 프로젝트가 이 이름으로 찾는다
    - 사용자 정책 user-policy-1: 사용자 한 명당 폴더 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지, 폴더는 local:volume1에 놓을 수 있다
    - 일반 사용자 user-1: 자기 키와 개인 프로젝트를 갖는다
  - 프로젝트 project-1
  - 프로젝트 폴더 folder-1: 프로젝트에 놓이고, 쓸 수 있는 상태다
  - 폴더 읽기 권한 부여
    - 역할 folder-reader-1: 이 역할이 앉은 스코프 안에서만 통한다
    - 역할 folder-reader-1: vfolder 전체에 READ 허용
    - 일반 사용자 user-1: 역할 folder-reader-1 보유

When

- VFolderAdapter.project_search — user-1이 folder-1 폴더가 놓인 프로젝트의 폴더를 조회

Then

- 심은 폴더 전체가 온다
  - total_count = 1
  - has_next_page = False
  - has_previous_page = False
  - items.length = 1
  - items[0].id: 심은 폴더와 같다
  - items[0].host = 'local:volume1'
  - items[0].status = 'ready'
  - items[0].metadata.name = 'folder-1'
  - items[0].metadata.cloneable = False
  - items[0].metadata.last_used = None
  - items[0].access_control.ownership_type = 'group'
  - items[0].ownership.user_id: 폴더 주인와 같다
  - items[0].ownership.project_id: 폴더가 놓인 프로젝트와 같다
  - items[0].ownership.creator_id: 만든 사람와 같다
  - items[0].ownership.creator_email = 'user-1@scenario.local'
  - items[0].unmanaged_path = None
  - items[0].metadata.usage_mode: 무시함 — 타입이 이미 값을 못박는다
  - items[0].metadata.quota_scope_id: 무시함 — 주인의 id로 만들어져 실행마다 다르다
  - items[0].access_control.permission: 무시함 — 마운트 권한이라 이 표가 묻는 것이 아니다
  - items[0].quota: 무시함 — 저장소가 답하는 값이라 여기서 말할 수 없다
  - items[0].metadata.created_at: 이 실행이 쓴 시각

#### [a-user-granted-folder-read-reads-their-own-folder](/tests/scenario/bai_scenario/manager/vfolder/test_reaching.py) — pass

자기 개인 프로젝트에서 폴더 읽기 권한을 받은 사용자가 자기 폴더를 읽으면, 그 폴더가 온다

Given

- 자기 개인 폴더 하나를 가진, 자기 개인 프로젝트에서 폴더를 읽을 수 있는 사용자 한 명
  - 도메인 home-1: 이 도메인의 폴더는 local:volume1에 놓을 수 있다
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 정책 default: 사용자를 만들 때 딸려 만들어지는 개인 프로젝트가 이 이름으로 찾는다
    - 사용자 정책 user-policy-1: 사용자 한 명당 폴더 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지, 폴더는 local:volume1에 놓을 수 있다
    - 일반 사용자 user-1: 자기 키와 개인 프로젝트를 갖는다
  - 개인 폴더 folder-1: 그 사람의 개인 프로젝트에 놓이고, 쓸 수 있는 상태다
  - 폴더 읽기 권한 부여
    - 역할 folder-reader-1: 이 역할이 앉은 스코프 안에서만 통한다
    - 역할 folder-reader-1: vfolder 전체에 READ 허용
    - 일반 사용자 user-1: 역할 folder-reader-1 보유

When

- VFolderAdapter.get — user-1이 folder-1 폴더를 읽음

Then

- 심은 폴더 전체가 온다
  - id: 심은 폴더와 같다
  - host = 'local:volume1'
  - status = 'ready'
  - metadata.name = 'folder-1'
  - metadata.cloneable = False
  - metadata.last_used = None
  - access_control.ownership_type = 'user'
  - ownership.user_id: 폴더 주인와 같다
  - ownership.project_id: 폴더가 놓인 프로젝트와 같다
  - ownership.creator_id: 만든 사람와 같다
  - ownership.creator_email = 'user-1@scenario.local'
  - unmanaged_path = None
  - metadata.usage_mode: 무시함 — 타입이 이미 값을 못박는다
  - metadata.quota_scope_id: 무시함 — 주인의 id로 만들어져 실행마다 다르다
  - access_control.permission: 무시함 — 마운트 권한이라 이 표가 묻는 것이 아니다
  - quota: 무시함 — 저장소가 답하는 값이라 여기서 말할 수 없다
  - metadata.created_at: 이 실행이 쓴 시각

#### [a-user-granted-nothing-may-not-list-a-projects-folders](/tests/scenario/bai_scenario/manager/vfolder/test_reaching.py) — pass

아무 권한도 받지 않은 사용자가 프로젝트의 폴더를 조회하려 하면 권한 부족으로 거부된다

Given

- 폴더 하나를 가진 프로젝트와, 아무 권한도 받지 않은 사용자 한 명
  - 도메인 home-1: 이 도메인의 폴더는 local:volume1에 놓을 수 있다
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 정책 default: 사용자를 만들 때 딸려 만들어지는 개인 프로젝트가 이 이름으로 찾는다
    - 사용자 정책 user-policy-1: 사용자 한 명당 폴더 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지, 폴더는 local:volume1에 놓을 수 있다
    - 일반 사용자 user-1: 자기 키와 개인 프로젝트를 갖는다
  - 프로젝트 project-1
  - 프로젝트 폴더 folder-1: 프로젝트에 놓이고, 쓸 수 있는 상태다

When

- VFolderAdapter.project_search — user-1이 folder-1 폴더가 놓인 프로젝트의 폴더를 조회

Then

- 거부된다
  - 거부: NotEnoughPermission

#### [a-user-granted-nothing-may-not-read-their-own-folder](/tests/scenario/bai_scenario/manager/vfolder/test_reaching.py) — pass

아무 권한도 받지 않은 사용자가 자기 폴더를 읽으려 하면 권한 부족으로 거부된다

Given

- 자기 개인 폴더 하나를 가진, 아무 권한도 받지 않은 사용자 한 명
  - 도메인 home-1: 이 도메인의 폴더는 local:volume1에 놓을 수 있다
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 정책 default: 사용자를 만들 때 딸려 만들어지는 개인 프로젝트가 이 이름으로 찾는다
    - 사용자 정책 user-policy-1: 사용자 한 명당 폴더 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지, 폴더는 local:volume1에 놓을 수 있다
    - 일반 사용자 user-1: 자기 키와 개인 프로젝트를 갖는다
  - 개인 폴더 folder-1: 그 사람의 개인 프로젝트에 놓이고, 쓸 수 있는 상태다

When

- VFolderAdapter.get — user-1이 folder-1 폴더를 읽음

Then

- 거부된다
  - 거부: NotEnoughPermission

#### [an-accepted-share-reads-someone-elses-folder](/tests/scenario/bai_scenario/manager/vfolder/test_reaching.py) — pass

남의 폴더를 읽기로 공유받아 받아들인 사용자가 그 폴더를 읽으면, 그 폴더가 온다

Given

- 남의 개인 폴더를 읽기로 공유 제안받아 받아들인, 자기 개인 프로젝트에서 폴더를 읽을 수 있는 사용자 한 명
  - 도메인 home-1: 이 도메인의 폴더는 local:volume1에 놓을 수 있다
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 정책 default: 사용자를 만들 때 딸려 만들어지는 개인 프로젝트가 이 이름으로 찾는다
    - 사용자 정책 user-policy-1: 사용자 한 명당 폴더 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지, 폴더는 local:volume1에 놓을 수 있다
    - 일반 사용자 user-1: 자기 키와 개인 프로젝트를 갖는다
    - 사용자 정책 user-policy-2: 사용자 한 명당 폴더 10개까지
    - 키페어 정책 keypair-policy-2: 동시 세션 5개까지, 폴더는 local:volume1에 놓을 수 있다
    - 일반 사용자 user-2: 자기 키와 개인 프로젝트를 갖는다
  - 개인 폴더 folder-1: 그 사람의 개인 프로젝트에 놓이고, 쓸 수 있는 상태다
  - 폴더 공유 제안 share-1: READ 권한으로 제안되고, 아직 답하지 않았다
  - 폴더 공유 제안 share-1: 받는 사람이 받아들임
  - 폴더 읽기 권한 부여
    - 역할 folder-reader-1: 이 역할이 앉은 스코프 안에서만 통한다
    - 역할 folder-reader-1: vfolder 전체에 READ 허용
    - 일반 사용자 user-2: 역할 folder-reader-1 보유

When

- VFolderAdapter.get — user-2이 folder-1 폴더를 읽음

Then

- 심은 폴더 전체가 온다
  - id: 심은 폴더와 같다
  - host = 'local:volume1'
  - status = 'ready'
  - metadata.name = 'folder-1'
  - metadata.cloneable = False
  - metadata.last_used = None
  - access_control.ownership_type = 'user'
  - ownership.user_id: 폴더 주인와 같다
  - ownership.project_id: 폴더가 놓인 프로젝트와 같다
  - ownership.creator_id: 만든 사람와 같다
  - ownership.creator_email = 'user-1@scenario.local'
  - unmanaged_path = None
  - metadata.usage_mode: 무시함 — 타입이 이미 값을 못박는다
  - metadata.quota_scope_id: 무시함 — 주인의 id로 만들어져 실행마다 다르다
  - access_control.permission: 무시함 — 마운트 권한이라 이 표가 묻는 것이 아니다
  - quota: 무시함 — 저장소가 답하는 값이라 여기서 말할 수 없다
  - metadata.created_at: 이 실행이 쓴 시각

#### [an-unanswered-offer-may-not-read-someone-elses-folder](/tests/scenario/bai_scenario/manager/vfolder/test_reaching.py) — pass

남의 폴더를 공유 제안만 받고 받아들이지 않은 사용자가 그 폴더를 읽으려 하면 권한 부족으로 거부된다

Given

- 남의 개인 폴더를 읽기로 공유 제안받아 아직 답하지 않은, 자기 개인 프로젝트에서 폴더를 읽을 수 있는 사용자 한 명
  - 도메인 home-1: 이 도메인의 폴더는 local:volume1에 놓을 수 있다
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 정책 default: 사용자를 만들 때 딸려 만들어지는 개인 프로젝트가 이 이름으로 찾는다
    - 사용자 정책 user-policy-1: 사용자 한 명당 폴더 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지, 폴더는 local:volume1에 놓을 수 있다
    - 일반 사용자 user-1: 자기 키와 개인 프로젝트를 갖는다
    - 사용자 정책 user-policy-2: 사용자 한 명당 폴더 10개까지
    - 키페어 정책 keypair-policy-2: 동시 세션 5개까지, 폴더는 local:volume1에 놓을 수 있다
    - 일반 사용자 user-2: 자기 키와 개인 프로젝트를 갖는다
  - 개인 폴더 folder-1: 그 사람의 개인 프로젝트에 놓이고, 쓸 수 있는 상태다
  - 폴더 공유 제안 share-1: READ 권한으로 제안되고, 아직 답하지 않았다
  - 폴더 읽기 권한 부여
    - 역할 folder-reader-1: 이 역할이 앉은 스코프 안에서만 통한다
    - 역할 folder-reader-1: vfolder 전체에 READ 허용
    - 일반 사용자 user-2: 역할 folder-reader-1 보유

When

- VFolderAdapter.get — user-2이 folder-1 폴더를 읽음

Then

- 거부된다
  - 거부: NotEnoughPermission

### vfolder

#### [a-user-granted-folder-create-makes-one-of-their-own](/tests/scenario/bai_scenario/manager/vfolder/test_vfolder.py) — pass

자기 스코프에서 폴더 생성 권한을 받은 사용자가 폴더를 만들면, 그 폴더의 소유는 그 사용자에게 있다

Given

- 폴더를 놓을 수 있는 도메인과, 거기서 폴더를 만들 수 있는 사용자 한 명
  - 도메인 home-1: 이 도메인의 폴더는 local:volume1에 놓을 수 있다
  - 폴더를 만들 수 있는 사용자 준비
    - 도메인에 속한 사용자 한 명 준비
      - 프로젝트 정책 default: 사용자를 만들 때 딸려 만들어지는 개인 프로젝트가 이 이름으로 찾는다
      - 사용자 정책 user-policy-1: 사용자 한 명당 폴더 10개까지
      - 키페어 정책 keypair-policy-1: 동시 세션 5개까지, 폴더는 local:volume1에 놓을 수 있다
      - 일반 사용자 user-1: 자기 키와 개인 프로젝트를 갖는다
    - 역할 folder-owner-1: 이 역할이 앉은 스코프 안에서만 통한다
    - 역할 folder-owner-1: vfolder 전체에 CREATE 허용
    - 역할 folder-owner-1: vfolder 전체에 READ 허용
    - 일반 사용자 user-1: 역할 folder-owner-1 보유

When

- VFolderAdapter.create — user-1이 work이라는 폴더를 만듦

Then

<<<<<<< HEAD
- 만든 폴더 전체가 오고, 소유는 만든 사람에게 있다
=======
- that entry is rejected for lack of permission
  - length = 1
  - rejected: NotEnoughPermission

### batch_load_permissions

<a id="batch_permissions-a-user-granted-folder-read-loads-their-permissions"></a>

#### [a-user-granted-folder-read-loads-their-permissions](/tests/scenario/bai_scenario/manager/vfolder/test_batch_permissions.py): pass

when a user granted vfolder read loads the permissions they hold, an answer holding only the read permission comes back

Given

- one user with one personal vfolder of their own, who can read vfolders in their personal project
  - Domain home-1: vfolders of this domain can be placed on local:volume1
  - Prepare one user in the domain
    - Project resource policy default: the personal project created along with a user looks it up by this name
    - User resource policy user-policy-1: up to 10 folders per user
    - Keypair policy keypair-policy-1: up to 5 concurrent sessions, folders can be placed on local:volume1
    - regular user user-1: has their own keypair and personal project
  - Personal vfolder folder-1: is placed in that person's personal project and is ready to use
  - Grant permission to read vfolders
    - Role folder-reader-1: applies only within the scope it is granted in
    - Role folder-reader-1: READ allowed on every vfolder
    - regular user user-1: holds Role folder-reader-1

When

- VFolderAdapter.batch_load_permissions: user-1 loads the permissions they hold on the folder-1 vfolder in one call

Then

- an answer holding only the read permission comes back
  - length = 1
  - [0] = [<PermissionBitDTO.READ: 'read'>]

<a id="batch_permissions-a-user-granted-nothing-gets-a-rejection-in-place-of-permissions"></a>

#### [a-user-granted-nothing-gets-a-rejection-in-place-of-permissions](/tests/scenario/bai_scenario/manager/vfolder/test_batch_permissions.py): pass

when a user granted nothing loads the permissions they hold, the call succeeds but that entry is rejected for lack of permission

Given

- one user with one personal vfolder of their own, holding no permission
  - Domain home-1: vfolders of this domain can be placed on local:volume1
  - Prepare one user in the domain
    - Project resource policy default: the personal project created along with a user looks it up by this name
    - User resource policy user-policy-1: up to 10 folders per user
    - Keypair policy keypair-policy-1: up to 5 concurrent sessions, folders can be placed on local:volume1
    - regular user user-1: has their own keypair and personal project
  - Personal vfolder folder-1: is placed in that person's personal project and is ready to use

When

- VFolderAdapter.batch_load_permissions: user-1 loads the permissions they hold on the folder-1 vfolder in one call

Then

- that entry is rejected for lack of permission
  - length = 1
  - rejected: NotEnoughPermission

### clone

<a id="cloning-a-user-granted-clone-copies-a-cloneable-folder"></a>

#### [a-user-granted-clone-copies-a-cloneable-folder](/tests/scenario/bai_scenario/manager/vfolder/test_cloning.py): pass

when a user granted clone on a cloneable vfolder of their own clones it under a new name, the cloned vfolder comes back

Given

- one user with one ready personal vfolder, granted the CREATE, READ permission on their personal folder
  - Domain home-1: vfolders of this domain can be placed on local:volume1
  - Prepare one user in the domain
    - Project resource policy default: the personal project created along with a user looks it up by this name
    - User resource policy user-policy-1: up to 10 folders per user
    - Keypair policy keypair-policy-1: up to 5 concurrent sessions, folders can be placed on local:volume1
    - regular user user-1: has their own keypair and personal project
  - Personal vfolder folder-1: is placed in that person's personal project, is ready, may be cloned
  - Grant vfolder permissions
    - Role folder-writer-1: applies only within the scope it is granted in
    - Role folder-writer-1: CREATE allowed on every vfolder
    - Role folder-writer-1: READ allowed on every vfolder
    - regular user user-1: holds Role folder-writer-1

When

- VFolderAdapter.clone: user-1 clones the folder-1 vfolder under the name copy

Then

- the whole cloned vfolder comes back
  - bgtask_id = '00000000-0000-0000-0000-000000000001'
  - vfolder.id: same as the entity_id
  - vfolder.host = 'local:volume1'
  - vfolder.status = 'ready'
  - vfolder.metadata.name = 'copy'
  - vfolder.metadata.cloneable = False
  - vfolder.metadata.last_used = None
  - vfolder.access_control.ownership_type = 'user'
  - vfolder.ownership.user_id: same as the cloner
  - vfolder.ownership.project_id: same as the cloner's personal project the source vfolder is placed in
  - vfolder.ownership.creator_id: same as the cloner
  - vfolder.ownership.creator_email = 'user-1@scenario.local'
  - vfolder.unmanaged_path = None
  - vfolder.metadata.usage_mode = 'general'
  - vfolder.metadata.quota_scope_id: same as the quota scope of the cloner
  - vfolder.access_control.permission = 'none'
  - vfolder.quota.max_size = None
  - vfolder.quota.max_files = 1000
  - vfolder.metadata.created_at: the time this run wrote

<a id="cloning-a-user-granted-nothing-may-not-clone-their-folder"></a>

#### [a-user-granted-nothing-may-not-clone-their-folder](/tests/scenario/bai_scenario/manager/vfolder/test_cloning.py): pass

when a user granted nothing tries to clone their own vfolder, it is rejected for lack of permission

Given

- one user with one ready personal vfolder, holding no permission
  - Domain home-1: vfolders of this domain can be placed on local:volume1
  - Prepare one user in the domain
    - Project resource policy default: the personal project created along with a user looks it up by this name
    - User resource policy user-policy-1: up to 10 folders per user
    - Keypair policy keypair-policy-1: up to 5 concurrent sessions, folders can be placed on local:volume1
    - regular user user-1: has their own keypair and personal project
  - Personal vfolder folder-1: is placed in that person's personal project, is ready, may be cloned

When

- VFolderAdapter.clone: user-1 clones the folder-1 vfolder under the name copy

Then

- the call is rejected
  - rejected: NotEnoughPermission

<a id="cloning-cloning-a-folder-not-marked-cloneable-is-refused"></a>

#### [cloning-a-folder-not-marked-cloneable-is-refused](/tests/scenario/bai_scenario/manager/vfolder/test_cloning.py): pass

when a user tries to clone a vfolder not marked cloneable, it is rejected

Given

- one user with one ready personal vfolder, granted the CREATE, READ permission on their personal folder
  - Domain home-1: vfolders of this domain can be placed on local:volume1
  - Prepare one user in the domain
    - Project resource policy default: the personal project created along with a user looks it up by this name
    - User resource policy user-policy-1: up to 10 folders per user
    - Keypair policy keypair-policy-1: up to 5 concurrent sessions, folders can be placed on local:volume1
    - regular user user-1: has their own keypair and personal project
  - Personal vfolder folder-1: is placed in that person's personal project and is ready to use
  - Grant vfolder permissions
    - Role folder-writer-1: applies only within the scope it is granted in
    - Role folder-writer-1: CREATE allowed on every vfolder
    - Role folder-writer-1: READ allowed on every vfolder
    - regular user user-1: holds Role folder-writer-1

When

- VFolderAdapter.clone: user-1 clones the folder-1 vfolder under the name copy

Then

- the call is rejected
  - rejected: Forbidden

### create

<a id="storage_hosts-a-project-member-makes-their-own-folder-on-a-host-only-the-project-allows"></a>

#### [a-project-member-makes-their-own-folder-on-a-host-only-the-project-allows](/tests/scenario/bai_scenario/manager/vfolder/test_storage_hosts.py): pass

a user can create their own vfolder on a host that a project they belong to allows, even when neither the domain nor the keypair policy allows it

Given

- neither the domain nor the keypair policy allows local:volume1, only one project does, and one user who can create their own vfolders is a member of that project
  - Domain home-1
  - Prepare a user who can create vfolders
    - Prepare one user in the domain
      - Project resource policy default: the personal project created along with a user looks it up by this name
      - User resource policy user-policy-1: up to 10 folders per user
      - Keypair policy keypair-policy-1: up to 5 concurrent sessions
      - regular user user-1: has their own keypair and personal project
    - Role folder-owner-1: applies only within the scope it is granted in
    - Role folder-owner-1: CREATE allowed on every vfolder
    - Role folder-owner-1: READ allowed on every vfolder
    - regular user user-1: holds Role folder-owner-1
  - Project team-1: vfolders of this project can be placed on local:volume1
  - regular user user-1: added to the member list of Project team-1

When

- VFolderAdapter.create: user-1 creates a vfolder named team-work on local:volume1

Then

- the whole vfolder just created comes back and its ownership belongs to the creator
  - host = 'local:volume1'
  - metadata.name = 'team-work'
  - metadata.cloneable = False
  - metadata.last_used = None
  - access_control.ownership_type = 'user'
  - ownership.user_id: same as the creator
  - ownership.project_id: skipped: a personal vfolder belongs to the user's personal project. That id is made when the user is created
  - ownership.creator_id: same as the creator
  - ownership.creator_email = 'user-1@scenario.local'
  - unmanaged_path = None
  - id: skipped: the database generates it
  - status: skipped: a value that moves while the vfolder is being created
  - metadata.usage_mode: skipped: the type already fixes the value
  - metadata.quota_scope_id: skipped: the storage decides it
  - access_control.permission: skipped: there is nothing to check for the creator
  - quota: skipped: the storage answers it, so it cannot be stated here
  - metadata.created_at: the time this run wrote

<a id="vfolder-a-user-granted-folder-create-makes-one-of-their-own"></a>

#### [a-user-granted-folder-create-makes-one-of-their-own](/tests/scenario/bai_scenario/manager/vfolder/test_vfolder.py): pass

when a user granted vfolder create in their own scope creates a vfolder, its ownership belongs to that user

Given

- a domain that can hold vfolders and one user who can create a vfolder there
  - Domain home-1: vfolders of this domain can be placed on local:volume1
  - Prepare a user who can create vfolders
    - Prepare one user in the domain
      - Project resource policy default: the personal project created along with a user looks it up by this name
      - User resource policy user-policy-1: up to 10 folders per user
      - Keypair policy keypair-policy-1: up to 5 concurrent sessions, folders can be placed on local:volume1
      - regular user user-1: has their own keypair and personal project
    - Role folder-owner-1: applies only within the scope it is granted in
    - Role folder-owner-1: CREATE allowed on every vfolder
    - Role folder-owner-1: READ allowed on every vfolder
    - regular user user-1: holds Role folder-owner-1

When

- VFolderAdapter.create: user-1 creates a vfolder named work

Then

- the whole vfolder just created comes back and its ownership belongs to the creator
>>>>>>> 2fe9e6f1 (fix(BAI-2012): apply a project's allowed hosts to its members' vfolders (#17624))
  - host = 'local:volume1'
  - metadata.name = 'work'
  - metadata.cloneable = False
  - metadata.last_used = None
  - access_control.ownership_type = 'user'
  - ownership.user_id: 만든 사람와 같다
  - ownership.project_id: 무시함 — 개인 폴더는 그 사람의 개인 프로젝트에 붙는다. 그 id는 사용자를 만들 때 생긴다
  - ownership.creator_id: 만든 사람와 같다
  - ownership.creator_email = 'user-1@scenario.local'
  - unmanaged_path = None
  - id: 무시함 — 데이터베이스가 만든다
  - status: 무시함 — 폴더가 만들어지는 동안 오가는 값이다
  - metadata.usage_mode: 무시함 — 타입이 이미 값을 못박는다
  - metadata.quota_scope_id: 무시함 — 저장소가 정한다
  - access_control.permission: 무시함 — 만든 사람에게는 물어볼 것이 없다
  - quota: 무시함 — 저장소가 답하는 값이라 여기서 말할 수 없다
  - metadata.created_at: 이 실행이 쓴 시각

#### [a-user-granted-nothing-may-not-make-a-folder](/tests/scenario/bai_scenario/manager/vfolder/test_vfolder.py) — pass

아무 권한도 받지 않은 사용자가 폴더를 만들려 하면 권한 부족으로 거부된다

Given

- 폴더를 놓을 수 있는 도메인과, 아무 권한도 받지 않은 사용자 한 명
  - 도메인 home-1: 이 도메인의 폴더는 local:volume1에 놓을 수 있다
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 정책 default: 사용자를 만들 때 딸려 만들어지는 개인 프로젝트가 이 이름으로 찾는다
    - 사용자 정책 user-policy-1: 사용자 한 명당 폴더 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지, 폴더는 local:volume1에 놓을 수 있다
    - 일반 사용자 user-1: 자기 키와 개인 프로젝트를 갖는다

When

- VFolderAdapter.create — user-1이 denied이라는 폴더를 만듦

Then

- 거부된다
  - 거부: NotEnoughPermission

<<<<<<< HEAD
#### [a-user-who-has-made-no-folder-lists-none](/tests/scenario/bai_scenario/manager/vfolder/test_vfolder.py) — pass
=======
<a id="storage_hosts-a-user-outside-the-project-may-not-make-their-own-folder-on-its-host"></a>

#### [a-user-outside-the-project-may-not-make-their-own-folder-on-its-host](/tests/scenario/bai_scenario/manager/vfolder/test_storage_hosts.py): pass

when a user tries to create their own vfolder on a host that none of the domain, the keypair policy and the projects they belong to allows, it is rejected

Given

- neither the domain nor the keypair policy allows local:volume1, only one project does, and one user who can create their own vfolders is not a member of that project
  - Domain home-1
  - Prepare a user who can create vfolders
    - Prepare one user in the domain
      - Project resource policy default: the personal project created along with a user looks it up by this name
      - User resource policy user-policy-1: up to 10 folders per user
      - Keypair policy keypair-policy-1: up to 5 concurrent sessions
      - regular user user-1: has their own keypair and personal project
    - Role folder-owner-1: applies only within the scope it is granted in
    - Role folder-owner-1: CREATE allowed on every vfolder
    - Role folder-owner-1: READ allowed on every vfolder
    - regular user user-1: holds Role folder-owner-1
  - Project team-1: vfolders of this project can be placed on local:volume1

When

- VFolderAdapter.create: user-1 creates a vfolder named team-work on local:volume1

Then

- the call is rejected
  - rejected: InsufficientStoragePermission

### create_download_session
>>>>>>> 2fe9e6f1 (fix(BAI-2012): apply a project's allowed hosts to its members' vfolders (#17624))

폴더를 하나도 만들지 않은 사용자가 자기 폴더를 조회하면, 답은 비어 있다

Given

- 폴더를 놓을 수 있는 도메인과, 거기서 폴더를 만들 수 있는 사용자 한 명
  - 도메인 home-1: 이 도메인의 폴더는 local:volume1에 놓을 수 있다
  - 폴더를 만들 수 있는 사용자 준비
    - 도메인에 속한 사용자 한 명 준비
      - 프로젝트 정책 default: 사용자를 만들 때 딸려 만들어지는 개인 프로젝트가 이 이름으로 찾는다
      - 사용자 정책 user-policy-1: 사용자 한 명당 폴더 10개까지
      - 키페어 정책 keypair-policy-1: 동시 세션 5개까지, 폴더는 local:volume1에 놓을 수 있다
      - 일반 사용자 user-1: 자기 키와 개인 프로젝트를 갖는다
    - 역할 folder-owner-1: 이 역할이 앉은 스코프 안에서만 통한다
    - 역할 folder-owner-1: vfolder 전체에 CREATE 허용
    - 역할 folder-owner-1: vfolder 전체에 READ 허용
    - 일반 사용자 user-1: 역할 folder-owner-1 보유

When

- VFolderAdapter.my_search — user-1이 자기 폴더를 조회

Then

- 답이 비어 있다
  - items = []
  - total_count = 0
  - has_next_page = False
  - has_previous_page = False


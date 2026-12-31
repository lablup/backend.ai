# recipe store

recipe store 와 purge 후 recipe 에 남는 것을 다룹니다. 여러 package 에 걸친 배경은 [store 배치](../../KNOWLEDGE.ko.md) 에 있습니다.

## recipe 생성은 참조하는 것을 잠근다

- 프로젝트와 사용자 레시피의 생성은 생성자 row 를 `FOR KEY SHARE` 로 잠근 후 프로젝트나 사용자의 state 를 `row.Precondition` 에서 `FOR SHARE` 로 읽습니다. scope 의 soft delete 와 생성은 순서대로 처리됩니다. 그다음 모든 레시피 생성은 리비전이 참조하는 row 를, 그 row 의 id 를 담는 row 를 저장하기 전에 table 별로 id 순서대로 `FOR KEY SHARE` 로 잠급니다(실행 엔진, 실행 엔진 옵션, 이미지, vfolder, 장치 종류). 없는 row 는 그것을 적은 항목과 함께 거부합니다.

## purge 후에도 recipe 의 남는 값은 유지한다

- recipe 의 범위는 `public`, `project`, `user`(`scope_type`)이다. 사용자 purge 는 사용자 범위의 recipe 를 삭제하고, 그 사용자가 만든 공용, 프로젝트 recipe 는 `creator_id` 가 빈 채로 남는다(`migrations/0101_recipes.sql`).
- purge 는 recipe 의 참조를 이유로 거부하지 않는다. `recipe_references` 의 외래 키가 `ON DELETE SET NULL` 이라 이미지, runtime variant, preset, vfolder 를 삭제하면 row 와 종류가 남고 참조만 비며, recipe 의 `updated_at` 과 device 지원 상태는 그대로다. 빈 참조는 삭제된 참조이고, vfolder 는 기본값 없는 input 이다.
- 작업(`sessions`, `deployment_revisions`, `model_revisions`)은 시작한 recipe 의 revision, 실행 구성, 사용자가 변경한 필드의 이름을 저장한다(`migrations/0104_workload_recipe.sql`).
- 두 참조는 함께 있거나 함께 빈다(`MATCH FULL`). recipe 를 purge 하면 두 참조만 비고 이름은 남는다. 배포를 model deployment 로 이관하면 셋을 함께 복사하고, replica 의 session 에는 복사하지 않는다.


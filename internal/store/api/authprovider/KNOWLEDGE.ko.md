# auth provider store

login method instance 의 store 입니다. 여러 package 에 걸친 배경은 [store 배치](../../KNOWLEDGE.ko.md) 에 있습니다.

## settings column 의 type 은 override 로 정한다

- `auth_providers` 의 `settings` column 은 `sqlc.yaml` 의 override 로 `entityext.Settings` 이며, notification channel 과 같고 `store/common/schema/tables.go` 는 이를 따라 생성한다.
- store 는 조립의 `pipeline.Env` 를 받고 secret column 은 `Deps.Secrets` 로 만듭니다.

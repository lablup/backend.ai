# store migrate

`store/common/migrate` 가 migration 을 적용하고 main 의 DB 를 이어받는 방식입니다. 여러 package 에 걸친 배경은 [store 배치](../../KNOWLEDGE.ko.md) 에 있습니다.

## Up 은 migration 의 NOTICE 를 남긴다

- `common/migrate.Open` 은 `Up` 용 연결을 열고 migration 의 NOTICE 를 info 로 남긴다. 내용은 `detail` field 에 둔다. 로그는 `slog.Default()` 로 나간다.

## migration 적용 시각에는 TimeZone 이 없다

- `public.goose_db_version.tstamp` 는 migration 을 적용한 session 의 TimeZone 으로 적힌 `timestamp` 다. 뒤의 migration 이 row 의 시각과 비교할 때는 UTC 로 읽고 14시간(UTC 동쪽의 가장 큰 offset)을 뺀다. 그래야 그 migration 뒤에 쓴 row 를 빠뜨리지 않는다(`0143_drop_deployment_access_tokens.sql`).

## main 의 DB 를 이어받는 판정은 goose 앞에서 실행

- goose 는 version 표를 session 잠금 밖에서 만들므로(`HasPending`), `store/common/migrate` 가 같은 잠금을 잡고 goose 를 호출하기 전에 판정합니다. 거부한 실행은 goose 표를 남기지 않습니다.
- 이어받기와 goose 가 각각 잠금을 잡습니다. 두 대기가 `--lock-wait` 를 나눠 사용합니다. 잠금을 5초마다 다시 시도하므로 합이 `--lock-wait` 를 5초까지, 5초의 배수가 아닌 값은 10초 미만까지 넘을 수 있습니다.

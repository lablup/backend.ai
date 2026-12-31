# storage proxy worker store

Storage Proxy 의 worker store 입니다. 여러 package 에 걸친 배경은 [store 배치](../../KNOWLEDGE.ko.md) 에 있습니다.

## Storage Proxy 의 key 와 attempt 는 worker 쪽이다

- Storage Proxy 의 worker 키(`storage_proxy_worker_keys`)는 worker store 만 읽는다. 키는 `domain/secret` 의 암호화 형태로 저장하고 키 암호화 키는 worker 설정(`-storage-proxy-key-encryption-file`)에만 있으며, migration 은 이 table 을 어느 role 에도 주지 않는다. 운영자가 worker role 에만 `SELECT`, `INSERT` 를 주므로 API 서버는 읽지 못한다. 볼륨의 Storage Proxy 는 worker 설정(`-storage-proxies-file`)에서 오고, 설정하지 않은 경우 vfolder Machine 은 가짜 `StorageProxy` 를 그대로 사용하고, 하나 이상 설정한 경우 어느 것도 담당하지 않는 볼륨은 오류이다. 요청의 시도 상태(`storage_proxy_attempts`)는 작업마다 runtime object 에 붙는 한 행이고(`ON DELETE CASCADE` 외래 키이므로 vfolder 를 purge 하면 함께 삭제), worker role 은 이 table 에 `SELECT`, `INSERT`, `UPDATE` 가 필요하며, 시도의 첫 기록(`StartAttempt`)은 저장된 시도가 더 오래된 경우에만 성공하므로 두 기록자 중 하나만 만료를 기록하고, 시도의 갱신(`SaveAttempt`)은 만료를 변경하지 않는다.

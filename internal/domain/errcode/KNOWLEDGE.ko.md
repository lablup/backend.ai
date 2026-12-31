# errcode

store 가 응답하는 `domain/errcode` 의 코드입니다. 여러 package 에 걸친 배경은 [store 배치](../../store/KNOWLEDGE.ko.md) 에 있습니다.

## 오류는 실패의 종류를 나타낸다

- `errcode.Unavailable`(503)은 설치에 설정되지 않은 기능(metric data source 없이 지표 조회)이거나, 요청이 그것 없이는 처리되지 않는 외부 service 를 지금 사용할 수 없는 경우(model deployment 생성에서 Storage Proxy 로 모델 정의 파일 읽기 실패, BEP-1104)이고, `errcode.BadGateway`(502)는 그 밖의 외부 service 가 응답하지 않거나 실패한 경우이다.
- `errcode.Reason` 은 code 를 뺀 error 의 message 이고, 여러 후보의 error 를 나열하는 답(레시피 시작이 제외한 구성)에 쓴다.
- `errcode.During` 은 error 에 요청의 operation 을 넣고, 여러 operation 이 같이 쓰는 검사에 쓴다.

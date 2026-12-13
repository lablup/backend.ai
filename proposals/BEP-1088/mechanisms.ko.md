<!-- context-for-ai
type: detail-doc
parent: BEP-1088 (v2 확장 지점)
scope: 네 방식의 격리와 호출, 배포, 버전
depends-on: []
-->

# BEP-1088: 방식별 계약

## 설계

### 방식별 격리와 호출

![방식별 계약](ext-mechanisms.ko.svg)

네 방식은 같은 Go interface 를 구현하고, 호스트는 방식을 모르고 interface 만 호출합니다. go-plugin 과 WASM 의 호스트 쪽 어댑터가 interface 호출을 RPC 나 WASM 호출로 변환합니다.

| 방식 | 격리와 호출 | 호스트 능력 접근 |
|---|---|---|
| 내장 Go | 같은 프로세스, 함수 호출. 격리 없음 | 프로세스 권한 그대로 |
| go-plugin | 서브프로세스, 로컬 gRPC. 패닉이 호스트를 죽이지 않음 | 프로세스가 자기 권한으로 장치, 파일, 네트워크에 접근 |
| webhook | 별도 서비스, HTTP 요청. 호출 정책은 webhook 정책 문서를 따름 | 요청 본문에 담은 정보만 |
| WASM(파일럿) | 같은 프로세스의 샌드박스(wazero). 호스트가 허용한 함수만 호출 | 호스트 함수로만 노출, 장치와 파일 접근 없음 |

기각한 대안: Go `plugin` 패키지(.so). 호스트와 같은 툴체인, 빌드 태그, 의존 소스가 아니면 실행 때 실패하고 언로드할 수 없습니다.

### 배포와 버전

![plugin 배포와 버전](ext-ship.ko.svg)

go-plugin 은 `dir` 의 바이너리와 설정의 `sha256` 로 로드하고, Kubernetes 는 이미지에 포함하거나 사이드카로 둡니다. 버전이 맞지 않으면 plugin 을 로드하지 않고 호스트 기동을 멈춥니다. plugin 은 로드 때 이름과 `settings`, `secret` 의 JSON Schema 를 전달하고 호스트는 그것으로 BEP-1096 의 등록표에 넣습니다.

| 방식 | 배포 | 버전 |
|---|---|---|
| 내장 Go | 호스트 바이너리에 포함 | Go 모듈 버전, interface 변경은 컴파일 오류 |
| go-plugin | 노드에 바이너리 배치, 체크섬 검증, 핸드셰이크 뒤 RPC 로 JSON Schema 를 받음 | 핸드셰이크의 프로토콜 번호, interface 가 깨지면 올림 |
| webhook | 서비스 배포, URL 과 TLS 설정 | 요청 본문의 `apiVersion` |
| WASM(파일럿) | `.wasm` 파일과 manifest(이름, 확장점, ABI 버전, JSON Schema)를 `dir` 에 배치 | manifest 의 ABI 버전 |

## 참고

- HashiCorp go-plugin: 프로토콜 번호와 체크섬 검증
- Go `plugin`, wazero, Extism, proxy-wasm, OPA WASM: 방식 비교의 근거

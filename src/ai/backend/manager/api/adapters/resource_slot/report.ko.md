## resource_slot

[배경](/src/ai/backend/manager/api/adapters/resource_slot/KNOWLEDGE.md) · [어댑터](/src/ai/backend/manager/api/adapters/resource_slot/adapter.py)

시나리오: 미완성 1 / 14

- ops 구성 (10)
  - admin_create_slot_type: 대표 성공 ✓ · 대표 거부 ✓
  - admin_update_slot_type: 대표 성공 ✓ · 대표 거부 ✓
  - get_slot_type: 대표 성공 ✓ · 대표 거부 ✓
  - lookup_slot_type: 대표 성공 ✓ · 대표 거부 ✓
  - partial_bulk_purge_slot_types: 대표 성공 ✓ · 대표 거부 ✗: SCENARIO-GAP
  - purge_slot_type: 대표 성공 ✓ · 대표 거부 ✓
  - scoped_search_agent_resources: 대표 성공 ✓ · 대표 거부 ✓
  - search_agent_resources: 대표 성공 ✓ · 대표 거부 ✓
  - search_allocations: 대표 성공 ✓ · 대표 거부 ✓
  - search_slot_types: 대표 성공 ✓ · 대표 거부 ✓
- 직접 구현 (4)
  - get_agent_resource: 성공 있음 2 · 거부 있음 6 (single_entity)
  - get_domain_resource_overview: 성공 있음 3 · 거부 있음 3 (scope)
  - get_kernel_allocation: 성공 있음 3 · 거부 있음 4 (single_entity)
  - get_project_resource_overview: 성공 있음 5 · 거부 있음 1 (scope)

**admin_create_slot_type**

| 시나리오 | 판정 |
|---|---|
| [superadmin 이 표시 이름, 설명, 단위, 아이콘, 서식, 순위까지 지정해 생성하면, 지정한 값이 그대로 담긴 노드가 반환됩니다](#creating-a-slot-type-made-with-every-display-value-carries-them-back) | 성공 |
| [superadmin 이 bytes 종류로 생성하면 그 종류가 담긴 노드가 반환됩니다](#creating-a-slot-type-of-the-bytes-kind-is-made) | 성공 |
| [superadmin 이 count 종류로 생성하면 그 종류가 담긴 노드가 반환됩니다](#creating-a-slot-type-of-the-count-kind-is-made) | 성공 |
| [superadmin 이 unified 종류로 생성하면 그 종류가 담긴 노드가 반환됩니다](#creating-a-slot-type-of-the-unified-kind-is-made) | 성공 |
| [superadmin 이 unique 종류로 생성하면 그 종류가 담긴 노드가 반환됩니다](#creating-a-slot-type-of-the-unique-kind-is-made) | 성공 |
| [superadmin 이 슬롯 이름과 종류만 지정해 생성하면, 표시용 문자열은 모두 비고 필수 여부는 거짓, 사용 여부는 참, 순위는 0, 숫자 서식은 십진에 반올림 없음인 노드가 반환됩니다](#creating-the-superadmin-makes-a-slot-type-with-a-name-and-a-kind-alone) | 성공 |
| [같은 이름의 자원 슬롯 유형이 있을 때 그 이름으로 다시 생성하면, 이름 중복으로 거부됩니다. 이 시나리오는 에이전트 자원, 커널 할당, 모델 카드 자원 요구, 배포 preset 자원 슬롯, 배포 리비전 자원 슬롯 테이블이 참조하므로 덮어쓰지 않습니다](#creating-a-slot-name-already-taken-is-refused) | 거부 |
| [superadmin 이 아닌 사용자가 자원 슬롯 유형을 생성하면 역할 부족으로 거부됩니다](#creating-a-user-who-is-not-the-superadmin-may-not-create-a-slot-type) | 거부 |
| [권한 검사를 꺼도 superadmin 이 아니면 자원 슬롯 유형을 생성하지 못합니다](#creating-turning-enforcement-off-does-not-let-a-user-create-a-slot-type) | 거부 |

**admin_update_slot_type**

| 시나리오 | 판정 |
|---|---|
| [슬롯 이름만 지정하고 나머지를 모두 생략해 수정하면 아무것도 바뀌지 않은 노드가 반환됩니다](#editing-a-slot-type-edit-giving-no-value-changes-nothing) | 성공 |
| [사용 중인 자원 슬롯 유형의 사용 여부를 끄면, 사용하지 않는 상태가 담긴 노드가 반환됩니다](#editing-disabling-a-slot-type-answers-it-disabled) | 성공 |
| [superadmin 이 이름으로 지정해 표시 이름만 수정하면, 표시 이름은 새 값이 되고 나머지는 그대로 유지됩니다](#editing-editing-a-slot-type-display-name-leaves-the-rest-alone) | 성공 |
| [superadmin 이 아닌 사용자가 자원 슬롯 유형을 수정하면 역할 부족으로 거부됩니다](#editing-a-user-who-is-not-the-superadmin-may-not-edit-a-slot-type) | 거부 |
| [superadmin 이 존재하지 않는 이름을 수정하면 대상을 찾을 수 없다는 이유로 거부됩니다](#editing-the-superadmin-editing-a-slot-name-nothing-answers-to-is-not-found) | 거부 |
| [권한 검사를 꺼도 superadmin 이 아니면 자원 슬롯 유형을 수정하지 못합니다](#editing-turning-enforcement-off-does-not-let-a-user-edit-a-slot-type) | 거부 |

**get_slot_type**

| 시나리오 | 판정 |
|---|---|
| [아무 권한도 없는 사용자가 이름으로 조회하면 그 자원 슬롯 유형 전체가 반환됩니다. 이름을 풀어내는 단계도 그 뒤의 조회도 인증만 확인합니다](#reading-a-user-granted-nothing-reads-a-slot-type-by-name) | 성공 |
| [존재하지 않는 이름으로 조회하면 거부됩니다. 변환한 대상에 권한 검사가 뒤따르므로 존재하지 않는 이름과 접근하지 못하는 이름이 같은 이유로 거부됩니다](#reading-reading-a-slot-name-nothing-answers-to-is-refused) | 거부 |

**lookup_slot_type**

| 시나리오 | 판정 |
|---|---|
| [아무 권한도 없는 사용자가 이름으로 id 를 찾으면 그 자원 슬롯 유형의 id 가 반환됩니다](#looking_up-a-user-granted-nothing-looks-up-a-slot-type-by-name) | 성공 |
| [존재하지 않는 이름으로 id 를 찾으면 잘못된 요청으로 거부됩니다](#looking_up-looking-up-a-slot-name-nothing-answers-to-is-refused) | 거부 |

**partial_bulk_purge_slot_types**

| 시나리오 | 판정 |
|---|---|
| [아무 권한도 없는 사용자가 자원 슬롯 유형 여럿을 한 번에 영구 삭제하려 하면, 삭제된 것 없이 모두 권한이 없다는 이유로 실패 목록에 옵니다](#partial_bulk_purging-a-user-granted-nothing-purges-none-of-several-slot-types) | 성공 |
| [아무것도 참조하지 않는 자원 슬롯 유형 둘과 없는 id 하나를 superadmin 이 한 번에 영구 삭제하면, 둘은 삭제되기 전 모습으로 오고 없는 id 는 대상이 없다는 이유로 실패 목록에 옵니다](#partial_bulk_purging-purging-several-slot-types-answers-for-the-missing-one) | 성공 |

**purge_slot_type**

| 시나리오 | 판정 |
|---|---|
| [아무것도 참조하지 않는 자원 슬롯 유형을 superadmin 이 id 로 영구 삭제하면 삭제한 이름을 담은 응답이 반환됩니다](#retiring-the-superadmin-purges-a-slot-type-nothing-refers-to) | 성공 |
| [권한 검사를 끄면 아무 권한도 없는 사용자도 자원 슬롯 유형을 영구 삭제할 수 있습니다](#retiring-turning-enforcement-off-lets-a-user-purge-a-slot-type) | 성공 |
| [배포 리비전이 아직 사용하는 자원 슬롯 유형을 superadmin 이 영구 삭제하면 아직 사용 중이라는 이유로 거부됩니다](#retiring-a-slot-type-a-deployment-revision-still-uses-may-not-be-purged) | 거부 |
| [커널이 아직 할당받은 자원 슬롯 유형을 superadmin 이 영구 삭제하면 아직 사용 중이라는 이유로 거부됩니다](#retiring-a-slot-type-a-kernel-still-asks-for-may-not-be-purged) | 거부 |
| [아무 권한도 없는 사용자가 자원 슬롯 유형을 영구 삭제하면 권한 부족으로 거부됩니다. 수정이 역할 부족으로 거부되는 것과는 다른 검사입니다](#retiring-a-user-granted-nothing-may-not-purge-a-slot-type) | 거부 |
| [아무 권한도 없는 사용자가 존재하지 않는 id 를 영구 삭제하면 대상 없음이 아니라 권한 부족으로 거부됩니다. 호출한 사용자가 쓸 수 있는지를 대상을 찾기 전에 검사하기 때문입니다](#retiring-a-user-granted-nothing-purging-an-unknown-slot-type-id-is-refused-by-permission) | 거부 |
| [superadmin 이 존재하지 않는 id 를 영구 삭제하면 대상을 찾을 수 없다는 이유로 거부됩니다](#retiring-purging-a-slot-type-id-nothing-answers-to-is-not-found) | 거부 |

**scoped_search_agent_resources**

| 시나리오 | 판정 |
|---|---|
| [resource group 의 에이전트를 읽을 수 있는 사용자가 슬롯 둘을 보고한 에이전트를 지정해 조회하면 그 에이전트가 보고한 슬롯이 모두 반환됩니다](#scoped_searching_agent_resources-a-user-reading-agents-in-the-group-finds-every-slot-the-agent-reports) | 성공 |
| [resource group 의 에이전트를 읽을 수 있는 사용자가 아직 슬롯을 보고하지 않은 그 에이전트를 지정해 조회하면 응답이 비어 있습니다](#scoped_searching_agent_resources-a-user-reading-agents-in-the-group-searches-the-agent-and-finds-no-slot) | 성공 |
| [superadmin 이 아직 슬롯을 보고하지 않은 에이전트를 지정해 조회하면 응답이 비어 있습니다](#scoped_searching_agent_resources-the-superadmin-searches-the-agent-and-finds-no-slot) | 성공 |
| [권한 검사를 끄면 아무 권한도 없는 사용자도 에이전트를 지정해 조회할 수 있습니다](#scoped_searching_agent_resources-turning-enforcement-off-lets-a-user-search-an-agent-s-resources) | 성공 |
| [아무 권한도 없는 사용자가 에이전트를 지정해 조회하면 권한 부족으로 거부됩니다](#scoped_searching_agent_resources-a-user-granted-nothing-may-not-search-an-agent-s-resources) | 거부 |
| [둘 중 한 에이전트만 읽을 수 있는 사용자가 둘을 함께 지정해 조회하면 전체가 권한 부족으로 거부됩니다. 읽을 수 있는 쪽만 골라 응답하지 않습니다](#scoped_searching_agent_resources-one-agent-the-caller-may-not-read-refuses-the-whole-search) | 거부 |

**search_agent_resources**

| 시나리오 | 판정 |
|---|---|
| [모니터가 필터 없이 조회하면 응답이 반환됩니다. superadmin 인지 검사하는 조회는 모니터도 통과합니다](#searching_agent_resources-a-monitor-may-search-agent-resources) | 성공 |
| [슬롯 둘을 보고한 에이전트 하나가 있을 때 한 슬롯의 이름을 필터로 조회하면, 응답에는 그 슬롯의 row 만 남습니다](#searching_agent_resources-a-slot-name-filter-narrows-the-answer-to-that-slot) | 성공 |
| [슬롯을 보고한 에이전트 둘이 있을 때 한 에이전트를 필터로 조회하면, 응답에는 그 에이전트의 row 만 남습니다](#searching_agent_resources-an-agent-filter-narrows-the-answer-to-that-agent-s-slots) | 성공 |
| [아직 슬롯을 보고하지 않은 에이전트만 있을 때 superadmin 이 필터 없이 조회하면 응답이 비어 있습니다](#searching_agent_resources-an-agent-reporting-no-slot-means-none-is-found) | 성공 |
| [보고된 슬롯 둘이 있을 때 앞에서 1건만 요청해 조회하면 슬롯 이름 순서로 앞선 한 건이 반환되고 다음 페이지가 있다고 응답합니다](#searching_agent_resources-asking-for-the-first-slot-answers-one-and-a-next-page) | 성공 |
| [보고된 슬롯 11개가 있을 때 크기 없이 조회하면 슬롯 이름 순서로 앞선 10건까지 반환되고 다음 페이지가 있다고 응답합니다](#searching_agent_resources-omitting-the-page-size-answers-ten-slots-and-a-next-page) | 성공 |
| [슬롯을 보고한 에이전트 둘이 있을 때 superadmin 이 필터 없이 조회하면 보고된 슬롯이 모두 반환됩니다](#searching_agent_resources-the-superadmin-finds-every-slot-the-agents-report) | 성공 |
| [아무 권한도 없는 사용자가 조회하면 역할 부족으로 거부됩니다](#searching_agent_resources-a-user-granted-nothing-may-not-search-agent-resources) | 거부 |
| [권한 검사를 꺼도 superadmin 이나 모니터가 아니면 조회할 수 없습니다. superadmin 검사는 그 설정을 읽지 않습니다](#searching_agent_resources-turning-enforcement-off-still-refuses-a-user-searching-agent-resources) | 거부 |

**search_allocations**

| 시나리오 | 판정 |
|---|---|
| [슬롯 하나씩 요구하는 커널 둘이 있을 때 한 커널의 id 를 필터로 조회하면, 응답에는 그 커널의 할당만 남습니다](#searching_allocations-a-kernel-id-filter-narrows-the-answer-to-that-kernel-s-allocations) | 성공 |
| [모니터가 필터 없이 조회하면 할당이 다 집계됩니다. superadmin 인지 검사하는 조회는 모니터도 통과합니다](#searching_allocations-a-monitor-counts-every-allocation-laid) | 성공 |
| [슬롯 둘을 요구하는 커널 하나가 있을 때 한 슬롯의 이름을 필터로 조회하면, 응답에는 그 슬롯의 할당만 남습니다](#searching_allocations-a-slot-name-filter-narrows-the-answer-to-that-slot-s-allocation) | 성공 |
| [할당 11건이 있을 때 크기 없이 조회하면 10건까지 반환되고 다음 페이지가 있다고 응답합니다](#searching_allocations-omitting-the-page-size-answers-ten-allocations-and-a-next-page) | 성공 |
| [슬롯 둘을 요구하는 커널 하나가 있을 때 superadmin 이 필터 없이 조회하면 할당 둘이 다 집계됩니다](#searching_allocations-the-superadmin-counts-every-allocation-laid) | 성공 |
| [아무 권한도 없는 사용자가 조회하면 역할 부족으로 거부됩니다](#searching_allocations-a-user-granted-nothing-may-not-search-allocations) | 거부 |
| [권한 검사를 꺼도 superadmin 이나 모니터가 아니면 조회할 수 없습니다. superadmin 검사는 그 설정을 읽지 않습니다](#searching_allocations-turning-enforcement-off-still-refuses-a-user-searching-allocations) | 거부 |

**search_slot_types**

| 시나리오 | 판정 |
|---|---|
| [자원 슬롯 유형 여럿 중 하나의 이름을 필터로 조회하면, 응답에는 그 이름의 자원 슬롯 유형만 남습니다](#searching-a-name-filter-narrows-the-answer-to-the-slot-type-it-names) | 성공 |
| [자원 슬롯 유형 둘이 있을 때 아무 권한도 없는 사용자가 필터 없이 조회하면 둘 다 집계됩니다](#searching-a-user-granted-nothing-counts-every-slot-type-laid) | 성공 |
| [자원 슬롯 유형 11개가 있을 때 크기 없이 조회하면 10건까지 반환되고 다음 페이지가 있다고 응답합니다](#searching-omitting-the-page-size-answers-ten-slot-types-and-a-next-page) | 성공 |
| [로그인 문맥 없이 자원 슬롯 유형을 조회하면 거부됩니다](#searching-searching-slot-types-without-login-is-refused) | 거부 |

**get_agent_resource**

| 시나리오 | 판정 |
|---|---|
| [resource group 의 에이전트를 읽을 수 있는 사용자가 에이전트가 보고한 슬롯을 조회하면 그 슬롯에 보고된 용량과 사용량이 반환됩니다](#reading_agent_resources-a-user-reading-agents-in-the-group-reads-a-slot-the-agent-reports) | 성공 |
| [superadmin 이 에이전트가 보고한 슬롯을 조회하면 그 슬롯에 보고된 용량과 사용량이 반환됩니다](#reading_agent_resources-the-superadmin-reads-a-slot-the-agent-reports) | 성공 |
| [아무 권한도 없는 사용자가 조회하면 권한 부족으로 거부됩니다. 에이전트에 대한 권한을 슬롯을 찾기 전에 검사합니다](#reading_agent_resources-a-user-granted-nothing-may-not-read-an-agent-slot) | 거부 |
| [아무 권한도 없는 사용자가 존재하지 않는 에이전트 이름으로 조회하면 대상을 찾을 수 없다는 이유로 거부됩니다. 이름을 풀어내는 단계는 인증만 확인하고, 권한은 풀어낸 에이전트에 대해 검사합니다](#reading_agent_resources-a-user-granted-nothing-reading-an-unknown-agent-name-is-not-found) | 거부 |
| [resource group 의 에이전트를 읽을 수 있는 사용자가 에이전트가 보고하지 않는 슬롯을 조회하면 권한 검사를 통과한 뒤 대상을 찾을 수 없다는 이유로 거부됩니다](#reading_agent_resources-a-user-reading-agents-in-the-group-reaches-the-slot-the-agent-does-not-report) | 거부 |
| [superadmin 이 에이전트가 보고하지 않는 슬롯을 조회하면 대상을 찾을 수 없다는 이유로 거부됩니다](#reading_agent_resources-reading-a-slot-the-agent-does-not-report-is-not-found) | 거부 |
| [superadmin 이 존재하지 않는 에이전트 이름으로 조회하면 대상을 찾을 수 없다는 이유로 거부됩니다](#reading_agent_resources-reading-an-agent-name-nothing-answers-to-is-not-found) | 거부 |
| [권한 검사를 끄면 아무 권한도 없는 사용자도 권한 검사를 통과하고, 에이전트가 보고하지 않는 슬롯이므로 대상을 찾을 수 없다는 이유로 거부됩니다](#reading_agent_resources-turning-enforcement-off-lets-a-user-pass-the-gate-to-the-slot-the-agent-does-not-report) | 거부 |

**get_domain_resource_overview**

| 시나리오 | 판정 |
|---|---|
| [도메인 범위에서 세션을 읽을 수 있는 사용자가 그 도메인의 개요를 조회하면 개요가 반환됩니다](#reading_domain_overview-a-user-reading-sessions-in-the-domain-reads-its-overview) | 성공 |
| [대기 중인 커널만 있는 도메인의 개요를 superadmin 이 조회하면 점유된 슬롯이 없고 세션 수가 0입니다. 개요는 자원을 점유했거나 배정받은 커널만 세고, 요구만 한 커널은 세지 않습니다](#reading_domain_overview-the-superadmin-reads-a-domain-overview-that-counts-no-pending-kernel) | 성공 |
| [권한 검사를 끄면 아무 권한도 없는 사용자도 도메인의 개요를 조회할 수 있습니다](#reading_domain_overview-turning-enforcement-off-lets-a-user-read-a-domain-overview) | 성공 |
| [아무 권한도 없는 사용자가 조회하면 권한 부족으로 거부됩니다](#reading_domain_overview-a-user-granted-nothing-may-not-read-a-domain-overview) | 거부 |
| [프로젝트 범위에서만 세션을 읽을 수 있는 사용자가 그 프로젝트가 속한 도메인의 개요를 조회하면 권한 부족으로 거부됩니다. 도메인 개요는 도메인 범위의 권한을 검사합니다](#reading_domain_overview-a-user-reading-sessions-in-the-project-may-not-read-the-domain-overview) | 거부 |
| [존재하지 않는 도메인 이름으로 조회하면 대상을 찾을 수 없다는 이유로 거부됩니다](#reading_domain_overview-reading-the-overview-of-a-domain-name-nothing-answers-to-is-not-found) | 거부 |

**get_kernel_allocation**

| 시나리오 | 판정 |
|---|---|
| [프로젝트 범위에서 세션을 읽을 수 있는 사용자가 조회하면 그 할당 전체가 반환됩니다. 할당은 커널이 속한 세션의 것이므로, 세션에 대한 권한이 할당을 읽게 합니다](#reading_allocations-a-user-reading-sessions-in-the-project-reads-a-kernel-slot-allocation) | 성공 |
| [superadmin 이 커널 id 와 슬롯 이름으로 조회하면 그 할당 전체가 반환됩니다. 커널은 아직 스케줄링되지 않았으므로 요구한 양만 있고 실제 사용량은 없습니다](#reading_allocations-the-superadmin-reads-a-kernel-slot-allocation) | 성공 |
| [권한 검사를 끄면 아무 권한도 없는 사용자도 할당을 조회할 수 있습니다](#reading_allocations-turning-enforcement-off-lets-a-user-read-a-kernel-slot-allocation) | 성공 |
| [아무 권한도 없는 사용자가 조회하면 커널 id 를 풀어낼 수 없다는 이유로 거부됩니다. 커널 id 를 세션으로 풀어내는 단계가 그 세션에 대한 권한을 검사하고, 권한이 없을 때와 커널이 없을 때 같은 응답을 합니다](#reading_allocations-a-user-granted-nothing-may-not-read-a-kernel-slot-allocation) | 거부 |
| [아무 권한도 없는 사용자가 존재하지 않는 커널 id 로 조회해도 커널 id 를 풀어낼 수 없다는 같은 이유로 거부됩니다. 응답으로는 그 커널이 있는지 알 수 없습니다](#reading_allocations-a-user-granted-nothing-reading-an-unknown-kernel-id-is-refused-the-same-way) | 거부 |
| [superadmin 이 존재하지 않는 커널 id 로 조회하면 대상을 찾을 수 없다는 이유로 거부됩니다. 모든 검사를 통과하는 superadmin 에게는 없다는 사실을 그대로 응답합니다](#reading_allocations-reading-a-kernel-id-nothing-answers-to-is-not-found) | 거부 |
| [superadmin 이 그 커널이 요구하지 않은 슬롯 이름으로 조회하면 대상을 찾을 수 없다는 이유로 거부됩니다](#reading_allocations-reading-a-slot-the-kernel-did-not-ask-for-is-not-found) | 거부 |

**get_project_resource_overview**

| 시나리오 | 판정 |
|---|---|
| [도메인 범위에서 세션을 읽을 수 있는 사용자가 그 도메인에 속한 프로젝트의 개요를 조회하면 개요가 반환됩니다. 도메인 범위의 권한은 그 안의 프로젝트에도 미칩니다](#reading_project_overview-a-user-reading-sessions-in-the-domain-reads-a-project-overview-in-it) | 성공 |
| [프로젝트 범위에서 세션을 읽을 수 있는 사용자가 그 프로젝트의 개요를 조회하면 개요가 반환됩니다](#reading_project_overview-a-user-reading-sessions-in-the-project-reads-its-overview) | 성공 |
| [superadmin 이 존재하지 않는 프로젝트 id 로 조회하면 점유된 슬롯이 없고 세션 수가 0인 개요가 반환됩니다. 도메인 개요와 달리 프로젝트는 id 로 지정하므로 풀어내는 단계가 없고, 프로젝트가 있는지 확인하지 않습니다](#reading_project_overview-reading-the-overview-of-a-project-id-nothing-answers-to-answers-an-empty-overview) | 성공 |
| [대기 중인 커널만 있는 프로젝트의 개요를 superadmin 이 조회하면 점유된 슬롯이 없고 세션 수가 0입니다. 개요는 자원을 점유했거나 배정받은 커널만 세고, 요구만 한 커널은 세지 않습니다](#reading_project_overview-the-superadmin-reads-a-project-overview-that-counts-no-pending-kernel) | 성공 |
| [권한 검사를 끄면 아무 권한도 없는 사용자도 프로젝트의 개요를 조회할 수 있습니다](#reading_project_overview-turning-enforcement-off-lets-a-user-read-a-project-overview) | 성공 |
| [아무 권한도 없는 사용자가 조회하면 권한 부족으로 거부됩니다](#reading_project_overview-a-user-granted-nothing-may-not-read-a-project-overview) | 거부 |

### admin_create_slot_type

<a id="creating-a-slot-type-made-with-every-display-value-carries-them-back"></a>

#### [a-slot-type-made-with-every-display-value-carries-them-back](/tests/scenario/bai_scenario/manager/resource_slot/test_creating.py): pass

superadmin 이 표시 이름, 설명, 단위, 아이콘, 서식, 순위까지 지정해 생성하면, 지정한 값이 그대로 담긴 노드가 반환됩니다

Given

- superadmin 한 명
  - 도메인 home-1
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - superadmin user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ResourceSlotAdapter.admin_create_slot_type: user-1 이 count 종류 슬롯 cuda.shares 을 표시 항목까지 지정해 생성합니다

Then

- 생성한 슬롯 종류 전체가 반환됩니다
  - id = 'cuda.shares'
  - uuid: 건너뜀: 데이터베이스가 생성합니다
  - slot_name = 'cuda.shares'
  - slot_type = 'count'
  - required = True
  - enabled = False
  - display_name = 'GPU shares'
  - description = 'fractional GPU'
  - display_unit = 'share'
  - display_icon = 'gpu'
  - number_format = NumberFormatInfo(binary=True, round_length=2)
  - rank = 3

<a id="creating-a-slot-type-of-the-bytes-kind-is-made"></a>

#### [a-slot-type-of-the-bytes-kind-is-made](/tests/scenario/bai_scenario/manager/resource_slot/test_creating.py): pass

superadmin 이 bytes 종류로 생성하면 그 종류가 담긴 노드가 반환됩니다

Given

- superadmin 한 명
  - 도메인 home-1
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - superadmin user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ResourceSlotAdapter.admin_create_slot_type: user-1 이 bytes 종류 슬롯 cuda.shares 을 이름과 종류만 지정해 생성합니다

Then

- 생성한 슬롯 종류 전체가 반환됩니다
  - id = 'cuda.shares'
  - uuid: 건너뜀: 데이터베이스가 생성합니다
  - slot_name = 'cuda.shares'
  - slot_type = 'bytes'
  - required = False
  - enabled = True
  - display_name = ''
  - description = ''
  - display_unit = ''
  - display_icon = ''
  - number_format = NumberFormatInfo(binary=False, round_length=0)
  - rank = 0

<a id="creating-a-slot-type-of-the-count-kind-is-made"></a>

#### [a-slot-type-of-the-count-kind-is-made](/tests/scenario/bai_scenario/manager/resource_slot/test_creating.py): pass

superadmin 이 count 종류로 생성하면 그 종류가 담긴 노드가 반환됩니다

Given

- superadmin 한 명
  - 도메인 home-1
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - superadmin user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ResourceSlotAdapter.admin_create_slot_type: user-1 이 count 종류 슬롯 cuda.shares 을 이름과 종류만 지정해 생성합니다

Then

- 생성한 슬롯 종류 전체가 반환됩니다
  - id = 'cuda.shares'
  - uuid: 건너뜀: 데이터베이스가 생성합니다
  - slot_name = 'cuda.shares'
  - slot_type = 'count'
  - required = False
  - enabled = True
  - display_name = ''
  - description = ''
  - display_unit = ''
  - display_icon = ''
  - number_format = NumberFormatInfo(binary=False, round_length=0)
  - rank = 0

<a id="creating-a-slot-type-of-the-unified-kind-is-made"></a>

#### [a-slot-type-of-the-unified-kind-is-made](/tests/scenario/bai_scenario/manager/resource_slot/test_creating.py): pass

superadmin 이 unified 종류로 생성하면 그 종류가 담긴 노드가 반환됩니다

Given

- superadmin 한 명
  - 도메인 home-1
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - superadmin user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ResourceSlotAdapter.admin_create_slot_type: user-1 이 unified 종류 슬롯 cuda.shares 을 이름과 종류만 지정해 생성합니다

Then

- 생성한 슬롯 종류 전체가 반환됩니다
  - id = 'cuda.shares'
  - uuid: 건너뜀: 데이터베이스가 생성합니다
  - slot_name = 'cuda.shares'
  - slot_type = 'unified'
  - required = False
  - enabled = True
  - display_name = ''
  - description = ''
  - display_unit = ''
  - display_icon = ''
  - number_format = NumberFormatInfo(binary=False, round_length=0)
  - rank = 0

<a id="creating-a-slot-type-of-the-unique-kind-is-made"></a>

#### [a-slot-type-of-the-unique-kind-is-made](/tests/scenario/bai_scenario/manager/resource_slot/test_creating.py): pass

superadmin 이 unique 종류로 생성하면 그 종류가 담긴 노드가 반환됩니다

Given

- superadmin 한 명
  - 도메인 home-1
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - superadmin user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ResourceSlotAdapter.admin_create_slot_type: user-1 이 unique 종류 슬롯 cuda.shares 을 이름과 종류만 지정해 생성합니다

Then

- 생성한 슬롯 종류 전체가 반환됩니다
  - id = 'cuda.shares'
  - uuid: 건너뜀: 데이터베이스가 생성합니다
  - slot_name = 'cuda.shares'
  - slot_type = 'unique'
  - required = False
  - enabled = True
  - display_name = ''
  - description = ''
  - display_unit = ''
  - display_icon = ''
  - number_format = NumberFormatInfo(binary=False, round_length=0)
  - rank = 0

<a id="creating-the-superadmin-makes-a-slot-type-with-a-name-and-a-kind-alone"></a>

#### [the-superadmin-makes-a-slot-type-with-a-name-and-a-kind-alone](/tests/scenario/bai_scenario/manager/resource_slot/test_creating.py): pass

superadmin 이 슬롯 이름과 종류만 지정해 생성하면, 표시용 문자열은 모두 비고 필수 여부는 거짓, 사용 여부는 참, 순위는 0, 숫자 서식은 십진에 반올림 없음인 노드가 반환됩니다

Given

- superadmin 한 명
  - 도메인 home-1
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - superadmin user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ResourceSlotAdapter.admin_create_slot_type: user-1 이 count 종류 슬롯 cuda.shares 을 이름과 종류만 지정해 생성합니다

Then

- 생성한 슬롯 종류 전체가 반환됩니다
  - id = 'cuda.shares'
  - uuid: 건너뜀: 데이터베이스가 생성합니다
  - slot_name = 'cuda.shares'
  - slot_type = 'count'
  - required = False
  - enabled = True
  - display_name = ''
  - description = ''
  - display_unit = ''
  - display_icon = ''
  - number_format = NumberFormatInfo(binary=False, round_length=0)
  - rank = 0

<a id="creating-a-slot-name-already-taken-is-refused"></a>

#### [a-slot-name-already-taken-is-refused](/tests/scenario/bai_scenario/manager/resource_slot/test_creating.py): pass

같은 이름의 자원 슬롯 유형이 있을 때 그 이름으로 다시 생성하면, 이름 중복으로 거부됩니다. 이 시나리오는 에이전트 자원, 커널 할당, 모델 카드 자원 요구, 배포 preset 자원 슬롯, 배포 리비전 자원 슬롯 테이블이 참조하므로 덮어쓰지 않습니다

Given

- 자원 슬롯 종류 하나와, superadmin 한 명
  - 자원 슬롯 유형 slot-1: count 유형
  - 도메인 home-1
  - public 에서 resource_slot_type 조회 권한을 받은 사용자 준비
    - 도메인에 속한 사용자 한 명 준비
      - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
      - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
      - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
      - superadmin user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 역할 public-reader-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 public-reader-1: resource_slot_type 전체에 READ 허용
    - superadmin user-1: 역할 public-reader-1 보유

When

- ResourceSlotAdapter.admin_create_slot_type: user-1 이 이미 있는 이름 slot-1으로 다시 생성합니다

Then

- 거부됩니다
  - 거부: ResourceSlotTypeAlreadyExists

<a id="creating-a-user-who-is-not-the-superadmin-may-not-create-a-slot-type"></a>

#### [a-user-who-is-not-the-superadmin-may-not-create-a-slot-type](/tests/scenario/bai_scenario/manager/resource_slot/test_creating.py): pass

superadmin 이 아닌 사용자가 자원 슬롯 유형을 생성하면 역할 부족으로 거부됩니다

Given

- 일반 사용자 한 명
  - 도메인 home-1
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ResourceSlotAdapter.admin_create_slot_type: user-1 이 count 종류 슬롯 cuda.shares 을 이름과 종류만 지정해 생성합니다

Then

- 거부됩니다
  - 거부: InsufficientPrivilege

<a id="creating-turning-enforcement-off-does-not-let-a-user-create-a-slot-type"></a>

#### [turning-enforcement-off-does-not-let-a-user-create-a-slot-type](/tests/scenario/bai_scenario/manager/resource_slot/test_creating.py): pass

권한 검사를 꺼도 superadmin 이 아니면 자원 슬롯 유형을 생성하지 못합니다

Given

- 일반 사용자 한 명
  - 도메인 home-1
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ResourceSlotAdapter.admin_create_slot_type: user-1 이 count 종류 슬롯 cuda.shares 을 이름과 종류만 지정해 생성합니다

Then

- 거부됩니다
  - 거부: InsufficientPrivilege

### admin_update_slot_type

<a id="editing-a-slot-type-edit-giving-no-value-changes-nothing"></a>

#### [a-slot-type-edit-giving-no-value-changes-nothing](/tests/scenario/bai_scenario/manager/resource_slot/test_editing.py): pass

슬롯 이름만 지정하고 나머지를 모두 생략해 수정하면 아무것도 바뀌지 않은 노드가 반환됩니다

Given

- 자원 슬롯 종류 하나와, superadmin 한 명
  - 자원 슬롯 유형 slot-1: count 유형
  - 도메인 home-1
  - public 에서 resource_slot_type 조회 권한을 받은 사용자 준비
    - 도메인에 속한 사용자 한 명 준비
      - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
      - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
      - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
      - superadmin user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 역할 public-reader-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 public-reader-1: resource_slot_type 전체에 READ 허용
    - superadmin user-1: 역할 public-reader-1 보유

When

- ResourceSlotAdapter.admin_update_slot_type: user-1 이 slot-1에서 값을 지정하지 않고 수정합니다

Then

- 미리 저장한 슬롯 종류 전체가 반환됩니다
  - id = 'slot-1'
  - uuid: 건너뜀: 데이터베이스가 생성합니다
  - slot_name = 'slot-1'
  - slot_type = 'count'
  - required = False
  - enabled = True
  - display_name = '미리 저장한 슬롯'
  - description = '미리 저장한 슬롯 종류'
  - display_unit = ''
  - display_icon = ''
  - number_format = NumberFormatInfo(binary=False, round_length=0)
  - rank = 0

<a id="editing-disabling-a-slot-type-answers-it-disabled"></a>

#### [disabling-a-slot-type-answers-it-disabled](/tests/scenario/bai_scenario/manager/resource_slot/test_editing.py): pass

사용 중인 자원 슬롯 유형의 사용 여부를 끄면, 사용하지 않는 상태가 담긴 노드가 반환됩니다

Given

- 자원 슬롯 종류 하나와, superadmin 한 명
  - 자원 슬롯 유형 slot-1: count 유형
  - 도메인 home-1
  - public 에서 resource_slot_type 조회 권한을 받은 사용자 준비
    - 도메인에 속한 사용자 한 명 준비
      - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
      - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
      - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
      - superadmin user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 역할 public-reader-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 public-reader-1: resource_slot_type 전체에 READ 허용
    - superadmin user-1: 역할 public-reader-1 보유

When

- ResourceSlotAdapter.admin_update_slot_type: user-1 이 slot-1의 사용 여부 변경을 요청합니다

Then

- 미리 저장한 슬롯 종류 전체가 반환됩니다
  - id = 'slot-1'
  - uuid: 건너뜀: 데이터베이스가 생성합니다
  - slot_name = 'slot-1'
  - slot_type = 'count'
  - required = False
  - enabled = False
  - display_name = '미리 저장한 슬롯'
  - description = '미리 저장한 슬롯 종류'
  - display_unit = ''
  - display_icon = ''
  - number_format = NumberFormatInfo(binary=False, round_length=0)
  - rank = 0

<a id="editing-editing-a-slot-type-display-name-leaves-the-rest-alone"></a>

#### [editing-a-slot-type-display-name-leaves-the-rest-alone](/tests/scenario/bai_scenario/manager/resource_slot/test_editing.py): pass

superadmin 이 이름으로 지정해 표시 이름만 수정하면, 표시 이름은 새 값이 되고 나머지는 그대로 유지됩니다

Given

- 자원 슬롯 종류 하나와, superadmin 한 명
  - 자원 슬롯 유형 slot-1: count 유형
  - 도메인 home-1
  - public 에서 resource_slot_type 조회 권한을 받은 사용자 준비
    - 도메인에 속한 사용자 한 명 준비
      - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
      - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
      - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
      - superadmin user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 역할 public-reader-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 public-reader-1: resource_slot_type 전체에 READ 허용
    - superadmin user-1: 역할 public-reader-1 보유

When

- ResourceSlotAdapter.admin_update_slot_type: user-1 이 slot-1의 표시 이름 변경을 요청합니다

Then

- 미리 저장한 슬롯 종류 전체가 반환됩니다
  - id = 'slot-1'
  - uuid: 건너뜀: 데이터베이스가 생성합니다
  - slot_name = 'slot-1'
  - slot_type = 'count'
  - required = False
  - enabled = True
  - display_name = 'GPU shares'
  - description = '미리 저장한 슬롯 종류'
  - display_unit = ''
  - display_icon = ''
  - number_format = NumberFormatInfo(binary=False, round_length=0)
  - rank = 0

<a id="editing-a-user-who-is-not-the-superadmin-may-not-edit-a-slot-type"></a>

#### [a-user-who-is-not-the-superadmin-may-not-edit-a-slot-type](/tests/scenario/bai_scenario/manager/resource_slot/test_editing.py): pass

superadmin 이 아닌 사용자가 자원 슬롯 유형을 수정하면 역할 부족으로 거부됩니다

Given

- 자원 슬롯 종류 하나와, 일반 사용자 한 명
  - 자원 슬롯 유형 slot-1: count 유형
  - 도메인 home-1
  - public 에서 resource_slot_type 조회 권한을 받은 사용자 준비
    - 도메인에 속한 사용자 한 명 준비
      - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
      - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
      - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
      - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 역할 public-reader-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 public-reader-1: resource_slot_type 전체에 READ 허용
    - 일반 사용자 user-1: 역할 public-reader-1 보유

When

- ResourceSlotAdapter.admin_update_slot_type: user-1 이 slot-1의 표시 이름 변경을 요청합니다

Then

- 거부됩니다
  - 거부: InsufficientPrivilege

<a id="editing-the-superadmin-editing-a-slot-name-nothing-answers-to-is-not-found"></a>

#### [the-superadmin-editing-a-slot-name-nothing-answers-to-is-not-found](/tests/scenario/bai_scenario/manager/resource_slot/test_editing.py): pass

superadmin 이 존재하지 않는 이름을 수정하면 대상을 찾을 수 없다는 이유로 거부됩니다

Given

- 자원 슬롯 종류 하나와, superadmin 한 명
  - 자원 슬롯 유형 slot-1: count 유형
  - 도메인 home-1
  - public 에서 resource_slot_type 조회 권한을 받은 사용자 준비
    - 도메인에 속한 사용자 한 명 준비
      - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
      - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
      - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
      - superadmin user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 역할 public-reader-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 public-reader-1: resource_slot_type 전체에 READ 허용
    - superadmin user-1: 역할 public-reader-1 보유

When

- ResourceSlotAdapter.admin_update_slot_type: user-1 이 no-such-slot 의 표시 이름 변경을 요청합니다

Then

- 거부됩니다
  - 거부: EntityNotFoundError

<a id="editing-turning-enforcement-off-does-not-let-a-user-edit-a-slot-type"></a>

#### [turning-enforcement-off-does-not-let-a-user-edit-a-slot-type](/tests/scenario/bai_scenario/manager/resource_slot/test_editing.py): pass

권한 검사를 꺼도 superadmin 이 아니면 자원 슬롯 유형을 수정하지 못합니다

Given

- 자원 슬롯 종류 하나와, 일반 사용자 한 명
  - 자원 슬롯 유형 slot-1: count 유형
  - 도메인 home-1
  - public 에서 resource_slot_type 조회 권한을 받은 사용자 준비
    - 도메인에 속한 사용자 한 명 준비
      - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
      - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
      - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
      - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 역할 public-reader-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 public-reader-1: resource_slot_type 전체에 READ 허용
    - 일반 사용자 user-1: 역할 public-reader-1 보유

When

- ResourceSlotAdapter.admin_update_slot_type: user-1 이 slot-1의 표시 이름 변경을 요청합니다

Then

- 거부됩니다
  - 거부: InsufficientPrivilege

### get_slot_type

<a id="reading-a-user-granted-nothing-reads-a-slot-type-by-name"></a>

#### [a-user-granted-nothing-reads-a-slot-type-by-name](/tests/scenario/bai_scenario/manager/resource_slot/test_reading.py): pass

아무 권한도 없는 사용자가 이름으로 조회하면 그 자원 슬롯 유형 전체가 반환됩니다. 이름을 풀어내는 단계도 그 뒤의 조회도 인증만 확인합니다

Given

- 자원 슬롯 종류 하나와, 일반 사용자 한 명
  - 자원 슬롯 유형 slot-1: count 유형
  - 도메인 home-1
  - public 에서 resource_slot_type 조회 권한을 받은 사용자 준비
    - 도메인에 속한 사용자 한 명 준비
      - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
      - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
      - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
      - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 역할 public-reader-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 public-reader-1: resource_slot_type 전체에 READ 허용
    - 일반 사용자 user-1: 역할 public-reader-1 보유

When

- ResourceSlotAdapter.get_slot_type: user-1 이 slot-1 이름으로 조회합니다

Then

- 미리 저장한 슬롯 종류 전체가 반환됩니다
  - id = 'slot-1'
  - uuid: 건너뜀: 데이터베이스가 생성합니다
  - slot_name = 'slot-1'
  - slot_type = 'count'
  - required = False
  - enabled = True
  - display_name = '미리 저장한 슬롯'
  - description = '미리 저장한 슬롯 종류'
  - display_unit = ''
  - display_icon = ''
  - number_format = NumberFormatInfo(binary=False, round_length=0)
  - rank = 0

<a id="reading-reading-a-slot-name-nothing-answers-to-is-refused"></a>

#### [reading-a-slot-name-nothing-answers-to-is-refused](/tests/scenario/bai_scenario/manager/resource_slot/test_reading.py): pass

존재하지 않는 이름으로 조회하면 거부됩니다. 변환한 대상에 권한 검사가 뒤따르므로 존재하지 않는 이름과 접근하지 못하는 이름이 같은 이유로 거부됩니다

Given

- 자원 슬롯 종류 하나와, 일반 사용자 한 명
  - 자원 슬롯 유형 slot-1: count 유형
  - 도메인 home-1
  - public 에서 resource_slot_type 조회 권한을 받은 사용자 준비
    - 도메인에 속한 사용자 한 명 준비
      - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
      - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
      - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
      - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 역할 public-reader-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 public-reader-1: resource_slot_type 전체에 READ 허용
    - 일반 사용자 user-1: 역할 public-reader-1 보유

When

- ResourceSlotAdapter.get_slot_type: user-1 이 no-such-slot 이름으로 조회합니다

Then

- 거부됩니다
  - 거부: GenericBadRequest

### lookup_slot_type

<a id="looking_up-a-user-granted-nothing-looks-up-a-slot-type-by-name"></a>

#### [a-user-granted-nothing-looks-up-a-slot-type-by-name](/tests/scenario/bai_scenario/manager/resource_slot/test_looking_up.py): pass

아무 권한도 없는 사용자가 이름으로 id 를 찾으면 그 자원 슬롯 유형의 id 가 반환됩니다

Given

- 자원 슬롯 종류 하나와, 일반 사용자 한 명
  - 자원 슬롯 유형 slot-1: count 유형
  - 도메인 home-1
  - public 에서 resource_slot_type 조회 권한을 받은 사용자 준비
    - 도메인에 속한 사용자 한 명 준비
      - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
      - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
      - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
      - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 역할 public-reader-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 public-reader-1: resource_slot_type 전체에 READ 허용
    - 일반 사용자 user-1: 역할 public-reader-1 보유

When

- ResourceSlotAdapter.lookup_slot_type: user-1 이 slot-1 이름으로 id 를 찾습니다

Then

- 미리 저장한 자원 슬롯 유형의 id 가 반환됩니다
  - id: 미리 저장한 자원 슬롯 유형의 id 와 같다

<a id="looking_up-looking-up-a-slot-name-nothing-answers-to-is-refused"></a>

#### [looking-up-a-slot-name-nothing-answers-to-is-refused](/tests/scenario/bai_scenario/manager/resource_slot/test_looking_up.py): pass

존재하지 않는 이름으로 id 를 찾으면 잘못된 요청으로 거부됩니다

Given

- 자원 슬롯 종류 하나와, 일반 사용자 한 명
  - 자원 슬롯 유형 slot-1: count 유형
  - 도메인 home-1
  - public 에서 resource_slot_type 조회 권한을 받은 사용자 준비
    - 도메인에 속한 사용자 한 명 준비
      - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
      - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
      - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
      - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 역할 public-reader-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 public-reader-1: resource_slot_type 전체에 READ 허용
    - 일반 사용자 user-1: 역할 public-reader-1 보유

When

- ResourceSlotAdapter.lookup_slot_type: user-1 이 no-such-slot 이름으로 id 를 찾습니다

Then

- 거부됩니다
  - 거부: GenericBadRequest

### partial_bulk_purge_slot_types

<a id="partial_bulk_purging-a-user-granted-nothing-purges-none-of-several-slot-types"></a>

#### [a-user-granted-nothing-purges-none-of-several-slot-types](/tests/scenario/bai_scenario/manager/resource_slot/test_partial_bulk_purging.py): pass

아무 권한도 없는 사용자가 자원 슬롯 유형 여럿을 한 번에 영구 삭제하려 하면, 삭제된 것 없이 모두 권한이 없다는 이유로 실패 목록에 옵니다

Given

- 자원 슬롯 종류 2개와, 일반 사용자 한 명
  - 자원 슬롯 유형 wanted-1: count 유형
  - 자원 슬롯 유형 other-1: count 유형
  - 도메인 home-1
  - public 에서 resource_slot_type 조회 권한을 받은 사용자 준비
    - 도메인에 속한 사용자 한 명 준비
      - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
      - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
      - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
      - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 역할 public-reader-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 public-reader-1: resource_slot_type 전체에 READ 허용
    - 일반 사용자 user-1: 역할 public-reader-1 보유

When

- ResourceSlotAdapter.partial_bulk_purge_slot_types: user-1 이 자원 슬롯 유형 2개를 한 번에 영구 삭제합니다

Then

- 처리된 자원 슬롯 유형 없이 대상이 모두 실패 목록에 옵니다
  - successes = []
  - failed count = 2
  - failed[0].id: 미리 저장한 자원 슬롯 유형의 id 와 같다
  - failed[0].message: 'Insufficient permission'를 담은 이유
  - failed[1].id: 미리 저장한 자원 슬롯 유형의 id 와 같다
  - failed[1].message: 'Insufficient permission'를 담은 이유

<a id="partial_bulk_purging-purging-several-slot-types-answers-for-the-missing-one"></a>

#### [purging-several-slot-types-answers-for-the-missing-one](/tests/scenario/bai_scenario/manager/resource_slot/test_partial_bulk_purging.py): pass

아무것도 참조하지 않는 자원 슬롯 유형 둘과 없는 id 하나를 superadmin 이 한 번에 영구 삭제하면, 둘은 삭제되기 전 모습으로 오고 없는 id 는 대상이 없다는 이유로 실패 목록에 옵니다

Given

- 자원 슬롯 종류 2개와, superadmin 한 명
  - 자원 슬롯 유형 wanted-1: count 유형
  - 자원 슬롯 유형 other-1: count 유형
  - 도메인 home-1
  - public 에서 resource_slot_type 조회 권한을 받은 사용자 준비
    - 도메인에 속한 사용자 한 명 준비
      - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
      - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
      - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
      - superadmin user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 역할 public-reader-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 public-reader-1: resource_slot_type 전체에 READ 허용
    - superadmin user-1: 역할 public-reader-1 보유

When

- ResourceSlotAdapter.partial_bulk_purge_slot_types: user-1 이 자원 슬롯 유형 2개와 없는 id 하나를 한 번에 영구 삭제합니다

Then

- 미리 저장한 자원 슬롯 유형이 모두 삭제되기 전 모습으로 오고, 없는 id 는 대상이 없다는 이유로 실패 목록에 옵니다
  - successes count = 2
  - successes[0].id = 'wanted-1'
  - successes[0].uuid: 건너뜀: 데이터베이스가 생성합니다
  - successes[0].slot_name = 'wanted-1'
  - successes[0].slot_type = 'count'
  - successes[0].required = False
  - successes[0].enabled = True
  - successes[0].display_name = '미리 저장한 슬롯'
  - successes[0].description = '미리 저장한 슬롯 종류'
  - successes[0].display_unit = ''
  - successes[0].display_icon = ''
  - successes[0].number_format = NumberFormatInfo(binary=False, round_length=0)
  - successes[0].rank = 0
  - successes[1].id = 'other-1'
  - successes[1].uuid: 건너뜀: 데이터베이스가 생성합니다
  - successes[1].slot_name = 'other-1'
  - successes[1].slot_type = 'count'
  - successes[1].required = False
  - successes[1].enabled = True
  - successes[1].display_name = '미리 저장한 슬롯'
  - successes[1].description = '미리 저장한 슬롯 종류'
  - successes[1].display_unit = ''
  - successes[1].display_icon = ''
  - successes[1].number_format = NumberFormatInfo(binary=False, round_length=0)
  - successes[1].rank = 0
  - failed count = 1
  - failed[0].id: 요청에 넣은 없는 id 와 같다
  - failed[0].message: 'not found'를 담은 이유

### purge_slot_type

<a id="retiring-the-superadmin-purges-a-slot-type-nothing-refers-to"></a>

#### [the-superadmin-purges-a-slot-type-nothing-refers-to](/tests/scenario/bai_scenario/manager/resource_slot/test_retiring.py): pass

아무것도 참조하지 않는 자원 슬롯 유형을 superadmin 이 id 로 영구 삭제하면 삭제한 이름을 담은 응답이 반환됩니다

Given

- 자원 슬롯 종류 하나와, superadmin 한 명
  - 자원 슬롯 유형 slot-1: count 유형
  - 도메인 home-1
  - public 에서 resource_slot_type 조회 권한을 받은 사용자 준비
    - 도메인에 속한 사용자 한 명 준비
      - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
      - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
      - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
      - superadmin user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 역할 public-reader-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 public-reader-1: resource_slot_type 전체에 READ 허용
    - superadmin user-1: 역할 public-reader-1 보유

When

- ResourceSlotAdapter.purge_slot_type: user-1 이 slot-1 를 영구 삭제합니다

Then

- 삭제한 슬롯 종류의 이름이 반환됩니다
  - slot_name = 'slot-1'

<a id="retiring-turning-enforcement-off-lets-a-user-purge-a-slot-type"></a>

#### [turning-enforcement-off-lets-a-user-purge-a-slot-type](/tests/scenario/bai_scenario/manager/resource_slot/test_retiring.py): pass

권한 검사를 끄면 아무 권한도 없는 사용자도 자원 슬롯 유형을 영구 삭제할 수 있습니다

Given

- 자원 슬롯 종류 하나와, 일반 사용자 한 명
  - 자원 슬롯 유형 slot-1: count 유형
  - 도메인 home-1
  - public 에서 resource_slot_type 조회 권한을 받은 사용자 준비
    - 도메인에 속한 사용자 한 명 준비
      - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
      - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
      - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
      - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 역할 public-reader-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 public-reader-1: resource_slot_type 전체에 READ 허용
    - 일반 사용자 user-1: 역할 public-reader-1 보유

When

- ResourceSlotAdapter.purge_slot_type: user-1 이 slot-1 를 영구 삭제합니다

Then

- 삭제한 슬롯 종류의 이름이 반환됩니다
  - slot_name = 'slot-1'

<a id="retiring-a-slot-type-a-deployment-revision-still-uses-may-not-be-purged"></a>

#### [a-slot-type-a-deployment-revision-still-uses-may-not-be-purged](/tests/scenario/bai_scenario/manager/resource_slot/test_retiring.py): pass

배포 리비전이 아직 사용하는 자원 슬롯 유형을 superadmin 이 영구 삭제하면 아직 사용 중이라는 이유로 거부됩니다

Given

- 배포 리비전 하나가 사용하는 자원 슬롯 종류 하나와, superadmin 한 명
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 team-1
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 배포 권한을 하나도 받지 않은 사용자 준비
    - 도메인에 속한 사용자 한 명 준비
      - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
      - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
      - superadmin user-1: 자기 키페어와 개인 프로젝트를 갖습니다
  - 배포 deployment-1: 복제본 1개를 두려 한다, 아직 리비전이 없다
  - 리비전이 딛는 이미지, 모델 vfolder, 인퍼런스 런타임 종류, 자원 슬롯 유형 준비
    - 컨테이너 레지스트리 registry-1: 이미지를 가져오는 곳
    - 이미지 image-1: x86_64 이미지
    - 개인 vfolder folder-1: 그 사람의 개인 프로젝트에 놓이고, 사용할 수 있는 상태입니다
    - vfolder 읽기 권한 부여
      - 역할 folder-reader-1: 부여된 스코프 안에서만 적용됩니다
      - 역할 folder-reader-1: vfolder 전체에 READ 허용
      - superadmin user-1: 역할 folder-reader-1 보유
    - 인퍼런스 런타임 종류 runtime-1: 기본 모델 정의가 비어 있고, 모델 vfolder 의 설정 파일을 읽지 않습니다
    - 자원 슬롯 유형 cpu: 리비전이 채우지 않아도 됩니다
    - 자원 슬롯 유형 mem: 리비전이 채우지 않아도 됩니다
  - 배포 deployment-1: 리비전 하나를 갖는다

When

- ResourceSlotAdapter.purge_slot_type: user-1 이 cpu 를 영구 삭제합니다

Then

- 거부됩니다
  - 거부: ResourceSlotTypeInUse

<a id="retiring-a-slot-type-a-kernel-still-asks-for-may-not-be-purged"></a>

#### [a-slot-type-a-kernel-still-asks-for-may-not-be-purged](/tests/scenario/bai_scenario/manager/resource_slot/test_retiring.py): pass

커널이 아직 할당받은 자원 슬롯 유형을 superadmin 이 영구 삭제하면 아직 사용 중이라는 이유로 거부됩니다

Given

- 대기 중인 커널 하나가 요구하는 자원 슬롯 종류 하나와, superadmin 한 명
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 team-1
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 사용자 자원 정책 user-policy-2: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-3: 동시 세션 5개까지
    - superadmin user-2: 자기 키페어와 개인 프로젝트를 갖습니다
  - 키페어 정책 keypair-policy-2: 동시 세션 5개까지
  - 일반 사용자 user-1: 기본이 아닌 활성 키페어 하나를 더 갖습니다
  - 컨테이너 레지스트리 registry-1: 이미지를 가져오는 곳
  - 도메인 home-1 가 허용한 컨테이너 레지스트리 registry-1
  - 이미지 image-1: x86_64 이미지
  - 자원 슬롯 유형 slot-1: count 유형
  - 세션 session-1: 스케줄링을 기다립니다
  - 세션 session-1: main 커널 그룹 하나를 갖습니다
  - 세션 session-1: 요구량이 slot-1 1인 커널 하나를 갖습니다

When

- ResourceSlotAdapter.purge_slot_type: user-2 이 slot-1 를 영구 삭제합니다

Then

- 거부됩니다
  - 거부: ResourceSlotTypeInUse

<a id="retiring-a-user-granted-nothing-may-not-purge-a-slot-type"></a>

#### [a-user-granted-nothing-may-not-purge-a-slot-type](/tests/scenario/bai_scenario/manager/resource_slot/test_retiring.py): pass

아무 권한도 없는 사용자가 자원 슬롯 유형을 영구 삭제하면 권한 부족으로 거부됩니다. 수정이 역할 부족으로 거부되는 것과는 다른 검사입니다

Given

- 자원 슬롯 종류 하나와, 일반 사용자 한 명
  - 자원 슬롯 유형 slot-1: count 유형
  - 도메인 home-1
  - public 에서 resource_slot_type 조회 권한을 받은 사용자 준비
    - 도메인에 속한 사용자 한 명 준비
      - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
      - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
      - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
      - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 역할 public-reader-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 public-reader-1: resource_slot_type 전체에 READ 허용
    - 일반 사용자 user-1: 역할 public-reader-1 보유

When

- ResourceSlotAdapter.purge_slot_type: user-1 이 slot-1 를 영구 삭제합니다

Then

- 거부됩니다
  - 거부: NotEnoughPermission

<a id="retiring-a-user-granted-nothing-purging-an-unknown-slot-type-id-is-refused-by-permission"></a>

#### [a-user-granted-nothing-purging-an-unknown-slot-type-id-is-refused-by-permission](/tests/scenario/bai_scenario/manager/resource_slot/test_retiring.py): pass

아무 권한도 없는 사용자가 존재하지 않는 id 를 영구 삭제하면 대상 없음이 아니라 권한 부족으로 거부됩니다. 호출한 사용자가 쓸 수 있는지를 대상을 찾기 전에 검사하기 때문입니다

Given

- 자원 슬롯 종류 하나와, 일반 사용자 한 명
  - 자원 슬롯 유형 slot-1: count 유형
  - 도메인 home-1
  - public 에서 resource_slot_type 조회 권한을 받은 사용자 준비
    - 도메인에 속한 사용자 한 명 준비
      - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
      - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
      - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
      - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 역할 public-reader-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 public-reader-1: resource_slot_type 전체에 READ 허용
    - 일반 사용자 user-1: 역할 public-reader-1 보유

When

- ResourceSlotAdapter.purge_slot_type: user-1 이 존재하지 않는 id 를 영구 삭제합니다

Then

- 거부됩니다
  - 거부: NotEnoughPermission

<a id="retiring-purging-a-slot-type-id-nothing-answers-to-is-not-found"></a>

#### [purging-a-slot-type-id-nothing-answers-to-is-not-found](/tests/scenario/bai_scenario/manager/resource_slot/test_retiring.py): pass

superadmin 이 존재하지 않는 id 를 영구 삭제하면 대상을 찾을 수 없다는 이유로 거부됩니다

Given

- 자원 슬롯 종류 하나와, superadmin 한 명
  - 자원 슬롯 유형 slot-1: count 유형
  - 도메인 home-1
  - public 에서 resource_slot_type 조회 권한을 받은 사용자 준비
    - 도메인에 속한 사용자 한 명 준비
      - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
      - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
      - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
      - superadmin user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 역할 public-reader-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 public-reader-1: resource_slot_type 전체에 READ 허용
    - superadmin user-1: 역할 public-reader-1 보유

When

- ResourceSlotAdapter.purge_slot_type: user-1 이 존재하지 않는 id 를 영구 삭제합니다

Then

- 거부됩니다
  - 거부: EntityNotFoundError

### scoped_search_agent_resources

<a id="scoped_searching_agent_resources-a-user-reading-agents-in-the-group-finds-every-slot-the-agent-reports"></a>

#### [a-user-reading-agents-in-the-group-finds-every-slot-the-agent-reports](/tests/scenario/bai_scenario/manager/resource_slot/test_scoped_searching_agent_resources.py): pass

resource group 의 에이전트를 읽을 수 있는 사용자가 슬롯 둘을 보고한 에이전트를 지정해 조회하면 그 에이전트가 보고한 슬롯이 모두 반환됩니다

Given

- 슬롯 2개를 보고한 에이전트 1개와, 에이전트를 읽을 수 있는 일반 사용자 한 명
  - 자원 슬롯 유형 slot-1: count 유형
  - 자원 슬롯 유형 slot-2: count 유형
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 에이전트 agent-1: 살아 있고, 아직 보고한 슬롯이 없습니다
  - 에이전트 agent-1: slot-1 슬롯 용량 10 보고, 1 사용 중
  - 에이전트 agent-1: slot-2 슬롯 용량 20 보고, 1 사용 중
  - 도메인 home-1
  - 리소스 그룹의 에이전트 조회 권한을 받은 사용자 준비
    - 도메인에 속한 사용자 한 명 준비
      - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
      - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
      - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
      - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 역할 agent-reader-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 agent-reader-1: agent 전체에 READ 허용
    - 일반 사용자 user-1: 역할 agent-reader-1 보유

When

- ResourceSlotAdapter.scoped_search_agent_resources: user-1 이 agent-1 에이전트를 지정해 조회합니다

Then

- 보고된 슬롯 행 전체가 반환됩니다
  - len(items) = 2
  - items[0].id = 'agent-1:slot-1'
  - items[0].field_id: 건너뜀: 데이터베이스가 생성합니다
  - items[0].agent_id = 'agent-1'
  - items[0].slot_name = 'slot-1'
  - items[0].capacity: 수로 보아 10
  - items[0].used: 수로 보아 1
  - items[1].id = 'agent-1:slot-2'
  - items[1].field_id: 건너뜀: 데이터베이스가 생성합니다
  - items[1].agent_id = 'agent-1'
  - items[1].slot_name = 'slot-2'
  - items[1].capacity: 수로 보아 20
  - items[1].used: 수로 보아 1
  - total_count = 2
  - has_next_page = False
  - has_previous_page = False

<a id="scoped_searching_agent_resources-a-user-reading-agents-in-the-group-searches-the-agent-and-finds-no-slot"></a>

#### [a-user-reading-agents-in-the-group-searches-the-agent-and-finds-no-slot](/tests/scenario/bai_scenario/manager/resource_slot/test_scoped_searching_agent_resources.py): pass

resource group 의 에이전트를 읽을 수 있는 사용자가 아직 슬롯을 보고하지 않은 그 에이전트를 지정해 조회하면 응답이 비어 있습니다

Given

- 에이전트 하나와, 그것을 읽을 수 있는 일반 사용자 한 명
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 에이전트 agent-1: 살아 있고, 아직 보고한 슬롯이 없습니다
  - 도메인 home-1
  - 리소스 그룹의 에이전트 조회 권한을 받은 사용자 준비
    - 도메인에 속한 사용자 한 명 준비
      - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
      - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
      - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
      - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 역할 agent-reader-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 agent-reader-1: agent 전체에 READ 허용
    - 일반 사용자 user-1: 역할 agent-reader-1 보유

When

- ResourceSlotAdapter.scoped_search_agent_resources: user-1 이 agent-1 에이전트를 지정해 조회합니다

Then

- 응답이 비어 있습니다
  - items = []
  - total_count = 0
  - has_next_page = False
  - has_previous_page = False

<a id="scoped_searching_agent_resources-the-superadmin-searches-the-agent-and-finds-no-slot"></a>

#### [the-superadmin-searches-the-agent-and-finds-no-slot](/tests/scenario/bai_scenario/manager/resource_slot/test_scoped_searching_agent_resources.py): pass

superadmin 이 아직 슬롯을 보고하지 않은 에이전트를 지정해 조회하면 응답이 비어 있습니다

Given

- 에이전트 하나와, superadmin 한 명
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 에이전트 agent-1: 살아 있고, 아직 보고한 슬롯이 없습니다
  - 도메인 home-1
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - superadmin user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ResourceSlotAdapter.scoped_search_agent_resources: user-1 이 agent-1 에이전트를 지정해 조회합니다

Then

- 응답이 비어 있습니다
  - items = []
  - total_count = 0
  - has_next_page = False
  - has_previous_page = False

<a id="scoped_searching_agent_resources-turning-enforcement-off-lets-a-user-search-an-agent-s-resources"></a>

#### [turning-enforcement-off-lets-a-user-search-an-agent-s-resources](/tests/scenario/bai_scenario/manager/resource_slot/test_scoped_searching_agent_resources.py): pass

권한 검사를 끄면 아무 권한도 없는 사용자도 에이전트를 지정해 조회할 수 있습니다

Given

- 에이전트 하나와, 일반 사용자 한 명
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 에이전트 agent-1: 살아 있고, 아직 보고한 슬롯이 없습니다
  - 도메인 home-1
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ResourceSlotAdapter.scoped_search_agent_resources: user-1 이 agent-1 에이전트를 지정해 조회합니다

Then

- 응답이 비어 있습니다
  - items = []
  - total_count = 0
  - has_next_page = False
  - has_previous_page = False

<a id="scoped_searching_agent_resources-a-user-granted-nothing-may-not-search-an-agent-s-resources"></a>

#### [a-user-granted-nothing-may-not-search-an-agent-s-resources](/tests/scenario/bai_scenario/manager/resource_slot/test_scoped_searching_agent_resources.py): pass

아무 권한도 없는 사용자가 에이전트를 지정해 조회하면 권한 부족으로 거부됩니다

Given

- 에이전트 하나와, 일반 사용자 한 명
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 에이전트 agent-1: 살아 있고, 아직 보고한 슬롯이 없습니다
  - 도메인 home-1
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ResourceSlotAdapter.scoped_search_agent_resources: user-1 이 agent-1 에이전트를 지정해 조회합니다

Then

- 거부됩니다
  - 거부: NotEnoughPermission

<a id="scoped_searching_agent_resources-one-agent-the-caller-may-not-read-refuses-the-whole-search"></a>

#### [one-agent-the-caller-may-not-read-refuses-the-whole-search](/tests/scenario/bai_scenario/manager/resource_slot/test_scoped_searching_agent_resources.py): pass

둘 중 한 에이전트만 읽을 수 있는 사용자가 둘을 함께 지정해 조회하면 전체가 권한 부족으로 거부됩니다. 읽을 수 있는 쪽만 골라 응답하지 않습니다

Given

- 리소스 그룹이 다른 에이전트 둘과, 한쪽 그룹의 에이전트만 읽을 수 있는 일반 사용자 한 명
  - 자원 그룹 mine-1: fifo 스케줄러를 사용합니다
  - 에이전트 readable-1: 살아 있고, 아직 보고한 슬롯이 없습니다
  - 자원 그룹 elsewhere-1: fifo 스케줄러를 사용합니다
  - 에이전트 other-1: 살아 있고, 아직 보고한 슬롯이 없습니다
  - 도메인 home-1
  - 리소스 그룹의 에이전트 조회 권한을 받은 사용자 준비
    - 도메인에 속한 사용자 한 명 준비
      - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
      - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
      - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
      - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 역할 agent-reader-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 agent-reader-1: agent 전체에 READ 허용
    - 일반 사용자 user-1: 역할 agent-reader-1 보유

When

- ResourceSlotAdapter.scoped_search_agent_resources: user-1 이 readable-1와 other-1 에이전트를 함께 지정해 조회합니다

Then

- 거부됩니다
  - 거부: NotEnoughPermission

### search_agent_resources

<a id="searching_agent_resources-a-monitor-may-search-agent-resources"></a>

#### [a-monitor-may-search-agent-resources](/tests/scenario/bai_scenario/manager/resource_slot/test_searching_agent_resources.py): pass

모니터가 필터 없이 조회하면 응답이 반환됩니다. superadmin 인지 검사하는 조회는 모니터도 통과합니다

Given

- 에이전트 하나와, 모니터 한 명
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 에이전트 agent-1: 살아 있고, 아직 보고한 슬롯이 없습니다
  - 도메인 home-1
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 모니터 user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ResourceSlotAdapter.search_agent_resources: user-1 이 필터 없이 전체를 조회합니다

Then

- 응답이 비어 있습니다
  - items = []
  - total_count = 0
  - has_next_page = False
  - has_previous_page = False

<a id="searching_agent_resources-a-slot-name-filter-narrows-the-answer-to-that-slot"></a>

#### [a-slot-name-filter-narrows-the-answer-to-that-slot](/tests/scenario/bai_scenario/manager/resource_slot/test_searching_agent_resources.py): pass

슬롯 둘을 보고한 에이전트 하나가 있을 때 한 슬롯의 이름을 필터로 조회하면, 응답에는 그 슬롯의 row 만 남습니다

Given

- 슬롯 2개를 보고한 에이전트 1개와, superadmin 한 명
  - 자원 슬롯 유형 slot-1: count 유형
  - 자원 슬롯 유형 slot-2: count 유형
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 에이전트 agent-1: 살아 있고, 아직 보고한 슬롯이 없습니다
  - 에이전트 agent-1: slot-1 슬롯 용량 10 보고, 1 사용 중
  - 에이전트 agent-1: slot-2 슬롯 용량 20 보고, 1 사용 중
  - 도메인 home-1
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - superadmin user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ResourceSlotAdapter.search_agent_resources: user-1 이 slot-2 슬롯 이름 필터로 조회합니다

Then

- 보고된 슬롯 행 전체가 이 순서대로 반환됩니다
  - len(items) = 1
  - items[0].id = 'agent-1:slot-2'
  - items[0].field_id: 건너뜀: 데이터베이스가 생성합니다
  - items[0].agent_id = 'agent-1'
  - items[0].slot_name = 'slot-2'
  - items[0].capacity: 수로 보아 20
  - items[0].used: 수로 보아 1
  - total_count = 1
  - has_next_page = False
  - has_previous_page = False

<a id="searching_agent_resources-an-agent-filter-narrows-the-answer-to-that-agent-s-slots"></a>

#### [an-agent-filter-narrows-the-answer-to-that-agent-s-slots](/tests/scenario/bai_scenario/manager/resource_slot/test_searching_agent_resources.py): pass

슬롯을 보고한 에이전트 둘이 있을 때 한 에이전트를 필터로 조회하면, 응답에는 그 에이전트의 row 만 남습니다

Given

- 슬롯 1개씩 보고한 에이전트 2개와, superadmin 한 명
  - 자원 슬롯 유형 slot-1: count 유형
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 에이전트 agent-1: 살아 있고, 아직 보고한 슬롯이 없습니다
  - 에이전트 agent-1: slot-1 슬롯 용량 10 보고, 1 사용 중
  - 에이전트 agent-2: 살아 있고, 아직 보고한 슬롯이 없습니다
  - 에이전트 agent-2: slot-1 슬롯 용량 10 보고, 1 사용 중
  - 도메인 home-1
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - superadmin user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ResourceSlotAdapter.search_agent_resources: user-1 이 agent-2 에이전트 필터로 조회합니다

Then

- 보고된 슬롯 행 전체가 이 순서대로 반환됩니다
  - len(items) = 1
  - items[0].id = 'agent-2:slot-1'
  - items[0].field_id: 건너뜀: 데이터베이스가 생성합니다
  - items[0].agent_id = 'agent-2'
  - items[0].slot_name = 'slot-1'
  - items[0].capacity: 수로 보아 10
  - items[0].used: 수로 보아 1
  - total_count = 1
  - has_next_page = False
  - has_previous_page = False

<a id="searching_agent_resources-an-agent-reporting-no-slot-means-none-is-found"></a>

#### [an-agent-reporting-no-slot-means-none-is-found](/tests/scenario/bai_scenario/manager/resource_slot/test_searching_agent_resources.py): pass

아직 슬롯을 보고하지 않은 에이전트만 있을 때 superadmin 이 필터 없이 조회하면 응답이 비어 있습니다

Given

- 에이전트 하나와, superadmin 한 명
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 에이전트 agent-1: 살아 있고, 아직 보고한 슬롯이 없습니다
  - 도메인 home-1
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - superadmin user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ResourceSlotAdapter.search_agent_resources: user-1 이 필터 없이 전체를 조회합니다

Then

- 응답이 비어 있습니다
  - items = []
  - total_count = 0
  - has_next_page = False
  - has_previous_page = False

<a id="searching_agent_resources-asking-for-the-first-slot-answers-one-and-a-next-page"></a>

#### [asking-for-the-first-slot-answers-one-and-a-next-page](/tests/scenario/bai_scenario/manager/resource_slot/test_searching_agent_resources.py): pass

보고된 슬롯 둘이 있을 때 앞에서 1건만 요청해 조회하면 슬롯 이름 순서로 앞선 한 건이 반환되고 다음 페이지가 있다고 응답합니다

Given

- 슬롯 2개를 보고한 에이전트 1개와, superadmin 한 명
  - 자원 슬롯 유형 slot-1: count 유형
  - 자원 슬롯 유형 slot-2: count 유형
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 에이전트 agent-1: 살아 있고, 아직 보고한 슬롯이 없습니다
  - 에이전트 agent-1: slot-1 슬롯 용량 10 보고, 1 사용 중
  - 에이전트 agent-1: slot-2 슬롯 용량 20 보고, 1 사용 중
  - 도메인 home-1
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - superadmin user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ResourceSlotAdapter.search_agent_resources: user-1 이 앞에서 1건만 요청해 조회합니다

Then

- 슬롯 이름 순서로 앞선 행 전체가 반환되고 다음 페이지가 있다고 응답합니다
  - len(items) = 1
  - items[0].id = 'agent-1:slot-1'
  - items[0].field_id: 건너뜀: 데이터베이스가 생성합니다
  - items[0].agent_id = 'agent-1'
  - items[0].slot_name = 'slot-1'
  - items[0].capacity: 수로 보아 10
  - items[0].used: 수로 보아 1
  - total_count = 2
  - has_next_page = True
  - has_previous_page = False

<a id="searching_agent_resources-omitting-the-page-size-answers-ten-slots-and-a-next-page"></a>

#### [omitting-the-page-size-answers-ten-slots-and-a-next-page](/tests/scenario/bai_scenario/manager/resource_slot/test_searching_agent_resources.py): pass

보고된 슬롯 11개가 있을 때 크기 없이 조회하면 슬롯 이름 순서로 앞선 10건까지 반환되고 다음 페이지가 있다고 응답합니다

Given

- 슬롯 11개를 보고한 에이전트 1개와, superadmin 한 명
  - 자원 슬롯 유형 slot-1: count 유형
  - 자원 슬롯 유형 slot-2: count 유형
  - 자원 슬롯 유형 slot-3: count 유형
  - 자원 슬롯 유형 slot-4: count 유형
  - 자원 슬롯 유형 slot-5: count 유형
  - 자원 슬롯 유형 slot-6: count 유형
  - 자원 슬롯 유형 slot-7: count 유형
  - 자원 슬롯 유형 slot-8: count 유형
  - 자원 슬롯 유형 slot-9: count 유형
  - 자원 슬롯 유형 slot-10: count 유형
  - 자원 슬롯 유형 slot-11: count 유형
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 에이전트 agent-1: 살아 있고, 아직 보고한 슬롯이 없습니다
  - 에이전트 agent-1: slot-1 슬롯 용량 10 보고, 1 사용 중
  - 에이전트 agent-1: slot-2 슬롯 용량 20 보고, 1 사용 중
  - 에이전트 agent-1: slot-3 슬롯 용량 30 보고, 1 사용 중
  - 에이전트 agent-1: slot-4 슬롯 용량 40 보고, 1 사용 중
  - 에이전트 agent-1: slot-5 슬롯 용량 50 보고, 1 사용 중
  - 에이전트 agent-1: slot-6 슬롯 용량 60 보고, 1 사용 중
  - 에이전트 agent-1: slot-7 슬롯 용량 70 보고, 1 사용 중
  - 에이전트 agent-1: slot-8 슬롯 용량 80 보고, 1 사용 중
  - 에이전트 agent-1: slot-9 슬롯 용량 90 보고, 1 사용 중
  - 에이전트 agent-1: slot-10 슬롯 용량 100 보고, 1 사용 중
  - 에이전트 agent-1: slot-11 슬롯 용량 110 보고, 1 사용 중
  - 도메인 home-1
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - superadmin user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ResourceSlotAdapter.search_agent_resources: user-1 이 필터 없이 전체를 조회합니다

Then

- 슬롯 이름 순서로 앞선 행 전체가 반환되고 다음 페이지가 있다고 응답합니다
  - len(items) = 10
  - items[0].id = 'agent-1:slot-1'
  - items[0].field_id: 건너뜀: 데이터베이스가 생성합니다
  - items[0].agent_id = 'agent-1'
  - items[0].slot_name = 'slot-1'
  - items[0].capacity: 수로 보아 10
  - items[0].used: 수로 보아 1
  - items[1].id = 'agent-1:slot-10'
  - items[1].field_id: 건너뜀: 데이터베이스가 생성합니다
  - items[1].agent_id = 'agent-1'
  - items[1].slot_name = 'slot-10'
  - items[1].capacity: 수로 보아 100
  - items[1].used: 수로 보아 1
  - items[2].id = 'agent-1:slot-11'
  - items[2].field_id: 건너뜀: 데이터베이스가 생성합니다
  - items[2].agent_id = 'agent-1'
  - items[2].slot_name = 'slot-11'
  - items[2].capacity: 수로 보아 110
  - items[2].used: 수로 보아 1
  - items[3].id = 'agent-1:slot-2'
  - items[3].field_id: 건너뜀: 데이터베이스가 생성합니다
  - items[3].agent_id = 'agent-1'
  - items[3].slot_name = 'slot-2'
  - items[3].capacity: 수로 보아 20
  - items[3].used: 수로 보아 1
  - items[4].id = 'agent-1:slot-3'
  - items[4].field_id: 건너뜀: 데이터베이스가 생성합니다
  - items[4].agent_id = 'agent-1'
  - items[4].slot_name = 'slot-3'
  - items[4].capacity: 수로 보아 30
  - items[4].used: 수로 보아 1
  - items[5].id = 'agent-1:slot-4'
  - items[5].field_id: 건너뜀: 데이터베이스가 생성합니다
  - items[5].agent_id = 'agent-1'
  - items[5].slot_name = 'slot-4'
  - items[5].capacity: 수로 보아 40
  - items[5].used: 수로 보아 1
  - items[6].id = 'agent-1:slot-5'
  - items[6].field_id: 건너뜀: 데이터베이스가 생성합니다
  - items[6].agent_id = 'agent-1'
  - items[6].slot_name = 'slot-5'
  - items[6].capacity: 수로 보아 50
  - items[6].used: 수로 보아 1
  - items[7].id = 'agent-1:slot-6'
  - items[7].field_id: 건너뜀: 데이터베이스가 생성합니다
  - items[7].agent_id = 'agent-1'
  - items[7].slot_name = 'slot-6'
  - items[7].capacity: 수로 보아 60
  - items[7].used: 수로 보아 1
  - items[8].id = 'agent-1:slot-7'
  - items[8].field_id: 건너뜀: 데이터베이스가 생성합니다
  - items[8].agent_id = 'agent-1'
  - items[8].slot_name = 'slot-7'
  - items[8].capacity: 수로 보아 70
  - items[8].used: 수로 보아 1
  - items[9].id = 'agent-1:slot-8'
  - items[9].field_id: 건너뜀: 데이터베이스가 생성합니다
  - items[9].agent_id = 'agent-1'
  - items[9].slot_name = 'slot-8'
  - items[9].capacity: 수로 보아 80
  - items[9].used: 수로 보아 1
  - total_count = 11
  - has_next_page = True
  - has_previous_page = False

<a id="searching_agent_resources-the-superadmin-finds-every-slot-the-agents-report"></a>

#### [the-superadmin-finds-every-slot-the-agents-report](/tests/scenario/bai_scenario/manager/resource_slot/test_searching_agent_resources.py): pass

슬롯을 보고한 에이전트 둘이 있을 때 superadmin 이 필터 없이 조회하면 보고된 슬롯이 모두 반환됩니다

Given

- 슬롯 1개씩 보고한 에이전트 2개와, superadmin 한 명
  - 자원 슬롯 유형 slot-1: count 유형
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 에이전트 agent-1: 살아 있고, 아직 보고한 슬롯이 없습니다
  - 에이전트 agent-1: slot-1 슬롯 용량 10 보고, 1 사용 중
  - 에이전트 agent-2: 살아 있고, 아직 보고한 슬롯이 없습니다
  - 에이전트 agent-2: slot-1 슬롯 용량 10 보고, 1 사용 중
  - 도메인 home-1
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - superadmin user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ResourceSlotAdapter.search_agent_resources: user-1 이 필터 없이 전체를 조회합니다

Then

- 보고된 슬롯 행 전체가 반환됩니다
  - len(items) = 2
  - items[0].id = 'agent-1:slot-1'
  - items[0].field_id: 건너뜀: 데이터베이스가 생성합니다
  - items[0].agent_id = 'agent-1'
  - items[0].slot_name = 'slot-1'
  - items[0].capacity: 수로 보아 10
  - items[0].used: 수로 보아 1
  - items[1].id = 'agent-2:slot-1'
  - items[1].field_id: 건너뜀: 데이터베이스가 생성합니다
  - items[1].agent_id = 'agent-2'
  - items[1].slot_name = 'slot-1'
  - items[1].capacity: 수로 보아 10
  - items[1].used: 수로 보아 1
  - total_count = 2
  - has_next_page = False
  - has_previous_page = False

<a id="searching_agent_resources-a-user-granted-nothing-may-not-search-agent-resources"></a>

#### [a-user-granted-nothing-may-not-search-agent-resources](/tests/scenario/bai_scenario/manager/resource_slot/test_searching_agent_resources.py): pass

아무 권한도 없는 사용자가 조회하면 역할 부족으로 거부됩니다

Given

- 에이전트 하나와, 일반 사용자 한 명
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 에이전트 agent-1: 살아 있고, 아직 보고한 슬롯이 없습니다
  - 도메인 home-1
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ResourceSlotAdapter.search_agent_resources: user-1 이 필터 없이 전체를 조회합니다

Then

- 거부됩니다
  - 거부: InsufficientPrivilege

<a id="searching_agent_resources-turning-enforcement-off-still-refuses-a-user-searching-agent-resources"></a>

#### [turning-enforcement-off-still-refuses-a-user-searching-agent-resources](/tests/scenario/bai_scenario/manager/resource_slot/test_searching_agent_resources.py): pass

권한 검사를 꺼도 superadmin 이나 모니터가 아니면 조회할 수 없습니다. superadmin 검사는 그 설정을 읽지 않습니다

Given

- 에이전트 하나와, 일반 사용자 한 명
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 에이전트 agent-1: 살아 있고, 아직 보고한 슬롯이 없습니다
  - 도메인 home-1
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ResourceSlotAdapter.search_agent_resources: user-1 이 필터 없이 전체를 조회합니다

Then

- 거부됩니다
  - 거부: InsufficientPrivilege

### search_allocations

<a id="searching_allocations-a-kernel-id-filter-narrows-the-answer-to-that-kernel-s-allocations"></a>

#### [a-kernel-id-filter-narrows-the-answer-to-that-kernel-s-allocations](/tests/scenario/bai_scenario/manager/resource_slot/test_searching_allocations.py): pass

슬롯 하나씩 요구하는 커널 둘이 있을 때 한 커널의 id 를 필터로 조회하면, 응답에는 그 커널의 할당만 남습니다

Given

- 슬롯 1개씩 요구하는 커널 2개와, superadmin 한 명
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 team-1
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 사용자 자원 정책 user-policy-2: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-3: 동시 세션 5개까지
    - superadmin user-2: 자기 키페어와 개인 프로젝트를 갖습니다
  - 키페어 정책 keypair-policy-2: 동시 세션 5개까지
  - 일반 사용자 user-1: 기본이 아닌 활성 키페어 하나를 더 갖습니다
  - 컨테이너 레지스트리 registry-1: 이미지를 가져오는 곳
  - 도메인 home-1 가 허용한 컨테이너 레지스트리 registry-1
  - 이미지 image-1: x86_64 이미지
  - 자원 슬롯 유형 slot-1: count 유형
  - 세션 session-1: 스케줄링을 기다립니다
  - 세션 session-1: main 커널 그룹 하나를 갖습니다
  - 세션 session-1: 요구량이 slot-1 1인 커널 하나를 갖습니다
  - 세션 session-2: 스케줄링을 기다립니다
  - 세션 session-2: main 커널 그룹 하나를 갖습니다
  - 세션 session-2: 요구량이 slot-1 1인 커널 하나를 갖습니다

When

- ResourceSlotAdapter.search_allocations: user-2 이 미리 저장한 커널 중 하나의 id 필터로 조회합니다

Then

- 필터에 맞는 커널의 할당만 반환됩니다
  - items: 골라낼 커널의 id 와 그 슬롯 이름와 같다
  - total_count = 1
  - has_next_page = False
  - has_previous_page = False

<a id="searching_allocations-a-monitor-counts-every-allocation-laid"></a>

#### [a-monitor-counts-every-allocation-laid](/tests/scenario/bai_scenario/manager/resource_slot/test_searching_allocations.py): pass

모니터가 필터 없이 조회하면 할당이 다 집계됩니다. superadmin 인지 검사하는 조회는 모니터도 통과합니다

Given

- 슬롯 2개씩 요구하는 커널 1개와, 모니터 한 명
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 team-1
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 사용자 자원 정책 user-policy-2: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-3: 동시 세션 5개까지
    - 모니터 user-2: 자기 키페어와 개인 프로젝트를 갖습니다
  - 키페어 정책 keypair-policy-2: 동시 세션 5개까지
  - 일반 사용자 user-1: 기본이 아닌 활성 키페어 하나를 더 갖습니다
  - 컨테이너 레지스트리 registry-1: 이미지를 가져오는 곳
  - 도메인 home-1 가 허용한 컨테이너 레지스트리 registry-1
  - 이미지 image-1: x86_64 이미지
  - 자원 슬롯 유형 slot-1: count 유형
  - 자원 슬롯 유형 slot-2: count 유형
  - 세션 session-1: 스케줄링을 기다립니다
  - 세션 session-1: main 커널 그룹 하나를 갖습니다
  - 세션 session-1: 요구량이 slot-1 1, slot-2 2인 커널 하나를 갖습니다

When

- ResourceSlotAdapter.search_allocations: user-2 이 필터 없이 전체를 조회합니다

Then

- 미리 저장한 할당이 모두 집계됩니다
  - items: 미리 저장한 커널들의 id 와 슬롯 이름와 같다
  - total_count = 2
  - has_next_page = False
  - has_previous_page = False

<a id="searching_allocations-a-slot-name-filter-narrows-the-answer-to-that-slot-s-allocation"></a>

#### [a-slot-name-filter-narrows-the-answer-to-that-slot-s-allocation](/tests/scenario/bai_scenario/manager/resource_slot/test_searching_allocations.py): pass

슬롯 둘을 요구하는 커널 하나가 있을 때 한 슬롯의 이름을 필터로 조회하면, 응답에는 그 슬롯의 할당만 남습니다

Given

- 슬롯 2개씩 요구하는 커널 1개와, superadmin 한 명
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 team-1
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 사용자 자원 정책 user-policy-2: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-3: 동시 세션 5개까지
    - superadmin user-2: 자기 키페어와 개인 프로젝트를 갖습니다
  - 키페어 정책 keypair-policy-2: 동시 세션 5개까지
  - 일반 사용자 user-1: 기본이 아닌 활성 키페어 하나를 더 갖습니다
  - 컨테이너 레지스트리 registry-1: 이미지를 가져오는 곳
  - 도메인 home-1 가 허용한 컨테이너 레지스트리 registry-1
  - 이미지 image-1: x86_64 이미지
  - 자원 슬롯 유형 slot-1: count 유형
  - 자원 슬롯 유형 slot-2: count 유형
  - 세션 session-1: 스케줄링을 기다립니다
  - 세션 session-1: main 커널 그룹 하나를 갖습니다
  - 세션 session-1: 요구량이 slot-1 1, slot-2 2인 커널 하나를 갖습니다

When

- ResourceSlotAdapter.search_allocations: user-2 이 slot-1 슬롯 이름 필터로 조회합니다

Then

- 필터에 맞는 슬롯의 할당 하나만 반환됩니다
  - items = ['slot-1']
  - items[0].kernel_id: 골라낼 커널의 id 와 같다
  - total_count = 1
  - has_next_page = False
  - has_previous_page = False

<a id="searching_allocations-omitting-the-page-size-answers-ten-allocations-and-a-next-page"></a>

#### [omitting-the-page-size-answers-ten-allocations-and-a-next-page](/tests/scenario/bai_scenario/manager/resource_slot/test_searching_allocations.py): pass

할당 11건이 있을 때 크기 없이 조회하면 10건까지 반환되고 다음 페이지가 있다고 응답합니다

Given

- 슬롯 11개씩 요구하는 커널 1개와, superadmin 한 명
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 team-1
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 사용자 자원 정책 user-policy-2: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-3: 동시 세션 5개까지
    - superadmin user-2: 자기 키페어와 개인 프로젝트를 갖습니다
  - 키페어 정책 keypair-policy-2: 동시 세션 5개까지
  - 일반 사용자 user-1: 기본이 아닌 활성 키페어 하나를 더 갖습니다
  - 컨테이너 레지스트리 registry-1: 이미지를 가져오는 곳
  - 도메인 home-1 가 허용한 컨테이너 레지스트리 registry-1
  - 이미지 image-1: x86_64 이미지
  - 자원 슬롯 유형 slot-1: count 유형
  - 자원 슬롯 유형 slot-2: count 유형
  - 자원 슬롯 유형 slot-3: count 유형
  - 자원 슬롯 유형 slot-4: count 유형
  - 자원 슬롯 유형 slot-5: count 유형
  - 자원 슬롯 유형 slot-6: count 유형
  - 자원 슬롯 유형 slot-7: count 유형
  - 자원 슬롯 유형 slot-8: count 유형
  - 자원 슬롯 유형 slot-9: count 유형
  - 자원 슬롯 유형 slot-10: count 유형
  - 자원 슬롯 유형 slot-11: count 유형
  - 세션 session-1: 스케줄링을 기다립니다
  - 세션 session-1: main 커널 그룹 하나를 갖습니다
  - 세션 session-1: 요구량이 slot-1 1, slot-2 2, slot-3 3, slot-4 4, slot-5 5, slot-6 6, slot-7 7, slot-8 8, slot-9 9, slot-10 10, slot-11 11인 커널 하나를 갖습니다

When

- ResourceSlotAdapter.search_allocations: user-2 이 필터 없이 전체를 조회합니다

Then

- 기본 크기의 첫 페이지가 반환됩니다
  - len(items) = 10
  - total_count = 11
  - has_next_page = True
  - has_previous_page = False

<a id="searching_allocations-the-superadmin-counts-every-allocation-laid"></a>

#### [the-superadmin-counts-every-allocation-laid](/tests/scenario/bai_scenario/manager/resource_slot/test_searching_allocations.py): pass

슬롯 둘을 요구하는 커널 하나가 있을 때 superadmin 이 필터 없이 조회하면 할당 둘이 다 집계됩니다

Given

- 슬롯 2개씩 요구하는 커널 1개와, superadmin 한 명
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 team-1
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 사용자 자원 정책 user-policy-2: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-3: 동시 세션 5개까지
    - superadmin user-2: 자기 키페어와 개인 프로젝트를 갖습니다
  - 키페어 정책 keypair-policy-2: 동시 세션 5개까지
  - 일반 사용자 user-1: 기본이 아닌 활성 키페어 하나를 더 갖습니다
  - 컨테이너 레지스트리 registry-1: 이미지를 가져오는 곳
  - 도메인 home-1 가 허용한 컨테이너 레지스트리 registry-1
  - 이미지 image-1: x86_64 이미지
  - 자원 슬롯 유형 slot-1: count 유형
  - 자원 슬롯 유형 slot-2: count 유형
  - 세션 session-1: 스케줄링을 기다립니다
  - 세션 session-1: main 커널 그룹 하나를 갖습니다
  - 세션 session-1: 요구량이 slot-1 1, slot-2 2인 커널 하나를 갖습니다

When

- ResourceSlotAdapter.search_allocations: user-2 이 필터 없이 전체를 조회합니다

Then

- 미리 저장한 할당이 모두 집계됩니다
  - items: 미리 저장한 커널들의 id 와 슬롯 이름와 같다
  - total_count = 2
  - has_next_page = False
  - has_previous_page = False

<a id="searching_allocations-a-user-granted-nothing-may-not-search-allocations"></a>

#### [a-user-granted-nothing-may-not-search-allocations](/tests/scenario/bai_scenario/manager/resource_slot/test_searching_allocations.py): pass

아무 권한도 없는 사용자가 조회하면 역할 부족으로 거부됩니다

Given

- 슬롯 2개씩 요구하는 커널 1개와, 일반 사용자 한 명
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 team-1
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 사용자 자원 정책 user-policy-2: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-3: 동시 세션 5개까지
    - 일반 사용자 user-2: 자기 키페어와 개인 프로젝트를 갖습니다
  - 키페어 정책 keypair-policy-2: 동시 세션 5개까지
  - 일반 사용자 user-1: 기본이 아닌 활성 키페어 하나를 더 갖습니다
  - 컨테이너 레지스트리 registry-1: 이미지를 가져오는 곳
  - 도메인 home-1 가 허용한 컨테이너 레지스트리 registry-1
  - 이미지 image-1: x86_64 이미지
  - 자원 슬롯 유형 slot-1: count 유형
  - 자원 슬롯 유형 slot-2: count 유형
  - 세션 session-1: 스케줄링을 기다립니다
  - 세션 session-1: main 커널 그룹 하나를 갖습니다
  - 세션 session-1: 요구량이 slot-1 1, slot-2 2인 커널 하나를 갖습니다

When

- ResourceSlotAdapter.search_allocations: user-2 이 필터 없이 전체를 조회합니다

Then

- 거부됩니다
  - 거부: InsufficientPrivilege

<a id="searching_allocations-turning-enforcement-off-still-refuses-a-user-searching-allocations"></a>

#### [turning-enforcement-off-still-refuses-a-user-searching-allocations](/tests/scenario/bai_scenario/manager/resource_slot/test_searching_allocations.py): pass

권한 검사를 꺼도 superadmin 이나 모니터가 아니면 조회할 수 없습니다. superadmin 검사는 그 설정을 읽지 않습니다

Given

- 슬롯 2개씩 요구하는 커널 1개와, 일반 사용자 한 명
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 team-1
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 사용자 자원 정책 user-policy-2: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-3: 동시 세션 5개까지
    - 일반 사용자 user-2: 자기 키페어와 개인 프로젝트를 갖습니다
  - 키페어 정책 keypair-policy-2: 동시 세션 5개까지
  - 일반 사용자 user-1: 기본이 아닌 활성 키페어 하나를 더 갖습니다
  - 컨테이너 레지스트리 registry-1: 이미지를 가져오는 곳
  - 도메인 home-1 가 허용한 컨테이너 레지스트리 registry-1
  - 이미지 image-1: x86_64 이미지
  - 자원 슬롯 유형 slot-1: count 유형
  - 자원 슬롯 유형 slot-2: count 유형
  - 세션 session-1: 스케줄링을 기다립니다
  - 세션 session-1: main 커널 그룹 하나를 갖습니다
  - 세션 session-1: 요구량이 slot-1 1, slot-2 2인 커널 하나를 갖습니다

When

- ResourceSlotAdapter.search_allocations: user-2 이 필터 없이 전체를 조회합니다

Then

- 거부됩니다
  - 거부: InsufficientPrivilege

### search_slot_types

<a id="searching-a-name-filter-narrows-the-answer-to-the-slot-type-it-names"></a>

#### [a-name-filter-narrows-the-answer-to-the-slot-type-it-names](/tests/scenario/bai_scenario/manager/resource_slot/test_searching.py): pass

자원 슬롯 유형 여럿 중 하나의 이름을 필터로 조회하면, 응답에는 그 이름의 자원 슬롯 유형만 남습니다

Given

- 자원 슬롯 종류 3개와, 일반 사용자 한 명
  - 자원 슬롯 유형 wanted-1: count 유형
  - 자원 슬롯 유형 other-1: count 유형
  - 자원 슬롯 유형 other-2: count 유형
  - 도메인 home-1
  - public 에서 resource_slot_type 조회 권한을 받은 사용자 준비
    - 도메인에 속한 사용자 한 명 준비
      - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
      - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
      - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
      - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 역할 public-reader-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 public-reader-1: resource_slot_type 전체에 READ 허용
    - 일반 사용자 user-1: 역할 public-reader-1 보유

When

- ResourceSlotAdapter.search_slot_types: user-1 이 wanted-1 이름 필터로 조회합니다

Then

- 필터에 맞는 슬롯 종류 하나만 반환됩니다
  - items = ['wanted-1']
  - total_count = 1
  - has_next_page = False
  - has_previous_page = False

<a id="searching-a-user-granted-nothing-counts-every-slot-type-laid"></a>

#### [a-user-granted-nothing-counts-every-slot-type-laid](/tests/scenario/bai_scenario/manager/resource_slot/test_searching.py): pass

자원 슬롯 유형 둘이 있을 때 아무 권한도 없는 사용자가 필터 없이 조회하면 둘 다 집계됩니다

Given

- 자원 슬롯 종류 2개와, 일반 사용자 한 명
  - 자원 슬롯 유형 wanted-1: count 유형
  - 자원 슬롯 유형 other-1: count 유형
  - 도메인 home-1
  - public 에서 resource_slot_type 조회 권한을 받은 사용자 준비
    - 도메인에 속한 사용자 한 명 준비
      - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
      - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
      - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
      - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 역할 public-reader-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 public-reader-1: resource_slot_type 전체에 READ 허용
    - 일반 사용자 user-1: 역할 public-reader-1 보유

When

- ResourceSlotAdapter.search_slot_types: user-1 이 필터 없이 전체를 조회합니다

Then

- 미리 저장한 슬롯 종류가 모두 집계됩니다
  - items = ['other-1', 'wanted-1']
  - total_count = 2
  - has_next_page = False
  - has_previous_page = False

<a id="searching-omitting-the-page-size-answers-ten-slot-types-and-a-next-page"></a>

#### [omitting-the-page-size-answers-ten-slot-types-and-a-next-page](/tests/scenario/bai_scenario/manager/resource_slot/test_searching.py): pass

자원 슬롯 유형 11개가 있을 때 크기 없이 조회하면 10건까지 반환되고 다음 페이지가 있다고 응답합니다

Given

- 자원 슬롯 종류 11개와, 일반 사용자 한 명
  - 자원 슬롯 유형 wanted-1: count 유형
  - 자원 슬롯 유형 other-1: count 유형
  - 자원 슬롯 유형 other-2: count 유형
  - 자원 슬롯 유형 other-3: count 유형
  - 자원 슬롯 유형 other-4: count 유형
  - 자원 슬롯 유형 other-5: count 유형
  - 자원 슬롯 유형 other-6: count 유형
  - 자원 슬롯 유형 other-7: count 유형
  - 자원 슬롯 유형 other-8: count 유형
  - 자원 슬롯 유형 other-9: count 유형
  - 자원 슬롯 유형 other-10: count 유형
  - 도메인 home-1
  - public 에서 resource_slot_type 조회 권한을 받은 사용자 준비
    - 도메인에 속한 사용자 한 명 준비
      - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
      - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
      - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
      - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 역할 public-reader-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 public-reader-1: resource_slot_type 전체에 READ 허용
    - 일반 사용자 user-1: 역할 public-reader-1 보유

When

- ResourceSlotAdapter.search_slot_types: user-1 이 필터 없이 전체를 조회합니다

Then

- 기본 크기의 첫 페이지가 반환됩니다
  - len(items) = 10
  - total_count = 11
  - has_next_page = True
  - has_previous_page = False

<a id="searching-searching-slot-types-without-login-is-refused"></a>

#### [searching-slot-types-without-login-is-refused](/tests/scenario/bai_scenario/manager/resource_slot/test_searching.py): pass

로그인 문맥 없이 자원 슬롯 유형을 조회하면 거부됩니다

Given

- 자원 슬롯 종류 2개와, 일반 사용자 한 명
  - 자원 슬롯 유형 wanted-1: count 유형
  - 자원 슬롯 유형 other-1: count 유형
  - 도메인 home-1
  - public 에서 resource_slot_type 조회 권한을 받은 사용자 준비
    - 도메인에 속한 사용자 한 명 준비
      - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
      - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
      - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
      - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 역할 public-reader-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 public-reader-1: resource_slot_type 전체에 READ 허용
    - 일반 사용자 user-1: 역할 public-reader-1 보유

When

- ResourceSlotAdapter.search_slot_types: 로그인 문맥 없이 전체를 조회합니다

Then

- 거부됩니다
  - 거부: UnreachableError

### get_agent_resource

<a id="reading_agent_resources-a-user-reading-agents-in-the-group-reads-a-slot-the-agent-reports"></a>

#### [a-user-reading-agents-in-the-group-reads-a-slot-the-agent-reports](/tests/scenario/bai_scenario/manager/resource_slot/test_reading_agent_resources.py): pass

resource group 의 에이전트를 읽을 수 있는 사용자가 에이전트가 보고한 슬롯을 조회하면 그 슬롯에 보고된 용량과 사용량이 반환됩니다

Given

- 슬롯 1개를 보고한 에이전트 1개와, 에이전트를 읽을 수 있는 일반 사용자 한 명
  - 자원 슬롯 유형 slot-1: count 유형
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 에이전트 agent-1: 살아 있고, 아직 보고한 슬롯이 없습니다
  - 에이전트 agent-1: slot-1 슬롯 용량 10 보고, 1 사용 중
  - 도메인 home-1
  - 리소스 그룹의 에이전트 조회 권한을 받은 사용자 준비
    - 도메인에 속한 사용자 한 명 준비
      - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
      - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
      - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
      - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 역할 agent-reader-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 agent-reader-1: agent 전체에 READ 허용
    - 일반 사용자 user-1: 역할 agent-reader-1 보유

When

- ResourceSlotAdapter.get_agent_resource: user-1 이 agent-1 에이전트의 slot-1 슬롯을 조회합니다

Then

- 보고된 슬롯 행 전체가 반환됩니다
  - id = 'agent-1:slot-1'
  - field_id: 건너뜀: 데이터베이스가 생성합니다
  - agent_id = 'agent-1'
  - slot_name = 'slot-1'
  - capacity: 수로 보아 10
  - used: 수로 보아 1

<a id="reading_agent_resources-the-superadmin-reads-a-slot-the-agent-reports"></a>

#### [the-superadmin-reads-a-slot-the-agent-reports](/tests/scenario/bai_scenario/manager/resource_slot/test_reading_agent_resources.py): pass

superadmin 이 에이전트가 보고한 슬롯을 조회하면 그 슬롯에 보고된 용량과 사용량이 반환됩니다

Given

- 슬롯 1개를 보고한 에이전트 1개와, superadmin 한 명
  - 자원 슬롯 유형 slot-1: count 유형
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 에이전트 agent-1: 살아 있고, 아직 보고한 슬롯이 없습니다
  - 에이전트 agent-1: slot-1 슬롯 용량 10 보고, 1 사용 중
  - 도메인 home-1
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - superadmin user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ResourceSlotAdapter.get_agent_resource: user-1 이 agent-1 에이전트의 slot-1 슬롯을 조회합니다

Then

- 보고된 슬롯 행 전체가 반환됩니다
  - id = 'agent-1:slot-1'
  - field_id: 건너뜀: 데이터베이스가 생성합니다
  - agent_id = 'agent-1'
  - slot_name = 'slot-1'
  - capacity: 수로 보아 10
  - used: 수로 보아 1

<a id="reading_agent_resources-a-user-granted-nothing-may-not-read-an-agent-slot"></a>

#### [a-user-granted-nothing-may-not-read-an-agent-slot](/tests/scenario/bai_scenario/manager/resource_slot/test_reading_agent_resources.py): pass

아무 권한도 없는 사용자가 조회하면 권한 부족으로 거부됩니다. 에이전트에 대한 권한을 슬롯을 찾기 전에 검사합니다

Given

- 에이전트 하나와, 일반 사용자 한 명
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 에이전트 agent-1: 살아 있고, 아직 보고한 슬롯이 없습니다
  - 도메인 home-1
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ResourceSlotAdapter.get_agent_resource: user-1 이 agent-1 에이전트의 cpu 슬롯을 조회합니다

Then

- 거부됩니다
  - 거부: NotEnoughPermission

<a id="reading_agent_resources-a-user-granted-nothing-reading-an-unknown-agent-name-is-not-found"></a>

#### [a-user-granted-nothing-reading-an-unknown-agent-name-is-not-found](/tests/scenario/bai_scenario/manager/resource_slot/test_reading_agent_resources.py): pass

아무 권한도 없는 사용자가 존재하지 않는 에이전트 이름으로 조회하면 대상을 찾을 수 없다는 이유로 거부됩니다. 이름을 풀어내는 단계는 인증만 확인하고, 권한은 풀어낸 에이전트에 대해 검사합니다

Given

- 에이전트 하나와, 일반 사용자 한 명
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 에이전트 agent-1: 살아 있고, 아직 보고한 슬롯이 없습니다
  - 도메인 home-1
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ResourceSlotAdapter.get_agent_resource: user-1 이 no-such-agent 에이전트의 cpu 슬롯을 조회합니다

Then

- 거부됩니다
  - 거부: EntityNotFoundError

<a id="reading_agent_resources-a-user-reading-agents-in-the-group-reaches-the-slot-the-agent-does-not-report"></a>

#### [a-user-reading-agents-in-the-group-reaches-the-slot-the-agent-does-not-report](/tests/scenario/bai_scenario/manager/resource_slot/test_reading_agent_resources.py): pass

resource group 의 에이전트를 읽을 수 있는 사용자가 에이전트가 보고하지 않는 슬롯을 조회하면 권한 검사를 통과한 뒤 대상을 찾을 수 없다는 이유로 거부됩니다

Given

- 에이전트 하나와, 그것을 읽을 수 있는 일반 사용자 한 명
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 에이전트 agent-1: 살아 있고, 아직 보고한 슬롯이 없습니다
  - 도메인 home-1
  - 리소스 그룹의 에이전트 조회 권한을 받은 사용자 준비
    - 도메인에 속한 사용자 한 명 준비
      - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
      - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
      - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
      - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 역할 agent-reader-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 agent-reader-1: agent 전체에 READ 허용
    - 일반 사용자 user-1: 역할 agent-reader-1 보유

When

- ResourceSlotAdapter.get_agent_resource: user-1 이 agent-1 에이전트의 cpu 슬롯을 조회합니다

Then

- 거부됩니다
  - 거부: AgentResourceNotFound

<a id="reading_agent_resources-reading-a-slot-the-agent-does-not-report-is-not-found"></a>

#### [reading-a-slot-the-agent-does-not-report-is-not-found](/tests/scenario/bai_scenario/manager/resource_slot/test_reading_agent_resources.py): pass

superadmin 이 에이전트가 보고하지 않는 슬롯을 조회하면 대상을 찾을 수 없다는 이유로 거부됩니다

Given

- 에이전트 하나와, superadmin 한 명
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 에이전트 agent-1: 살아 있고, 아직 보고한 슬롯이 없습니다
  - 도메인 home-1
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - superadmin user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ResourceSlotAdapter.get_agent_resource: user-1 이 agent-1 에이전트의 cpu 슬롯을 조회합니다

Then

- 거부됩니다
  - 거부: AgentResourceNotFound

<a id="reading_agent_resources-reading-an-agent-name-nothing-answers-to-is-not-found"></a>

#### [reading-an-agent-name-nothing-answers-to-is-not-found](/tests/scenario/bai_scenario/manager/resource_slot/test_reading_agent_resources.py): pass

superadmin 이 존재하지 않는 에이전트 이름으로 조회하면 대상을 찾을 수 없다는 이유로 거부됩니다

Given

- 에이전트 하나와, superadmin 한 명
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 에이전트 agent-1: 살아 있고, 아직 보고한 슬롯이 없습니다
  - 도메인 home-1
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - superadmin user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ResourceSlotAdapter.get_agent_resource: user-1 이 no-such-agent 에이전트의 cpu 슬롯을 조회합니다

Then

- 거부됩니다
  - 거부: EntityNotFoundError

<a id="reading_agent_resources-turning-enforcement-off-lets-a-user-pass-the-gate-to-the-slot-the-agent-does-not-report"></a>

#### [turning-enforcement-off-lets-a-user-pass-the-gate-to-the-slot-the-agent-does-not-report](/tests/scenario/bai_scenario/manager/resource_slot/test_reading_agent_resources.py): pass

권한 검사를 끄면 아무 권한도 없는 사용자도 권한 검사를 통과하고, 에이전트가 보고하지 않는 슬롯이므로 대상을 찾을 수 없다는 이유로 거부됩니다

Given

- 에이전트 하나와, 일반 사용자 한 명
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 에이전트 agent-1: 살아 있고, 아직 보고한 슬롯이 없습니다
  - 도메인 home-1
  - 도메인에 속한 사용자 한 명 준비
    - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다

When

- ResourceSlotAdapter.get_agent_resource: user-1 이 agent-1 에이전트의 cpu 슬롯을 조회합니다

Then

- 거부됩니다
  - 거부: AgentResourceNotFound

### get_domain_resource_overview

<a id="reading_domain_overview-a-user-reading-sessions-in-the-domain-reads-its-overview"></a>

#### [a-user-reading-sessions-in-the-domain-reads-its-overview](/tests/scenario/bai_scenario/manager/resource_slot/test_reading_domain_overview.py): pass

도메인 범위에서 세션을 읽을 수 있는 사용자가 그 도메인의 개요를 조회하면 개요가 반환됩니다

Given

- 슬롯 둘을 요구하며 대기 중인 커널 하나와, 도메인 범위에서 세션을 읽을 수 있는 일반 사용자 한 명
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 team-1
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
  - 키페어 정책 keypair-policy-2: 동시 세션 5개까지
  - 일반 사용자 user-1: 기본이 아닌 활성 키페어 하나를 더 갖습니다
  - 컨테이너 레지스트리 registry-1: 이미지를 가져오는 곳
  - 도메인 home-1 가 허용한 컨테이너 레지스트리 registry-1
  - 이미지 image-1: x86_64 이미지
  - 자원 슬롯 유형 slot-1: count 유형
  - 자원 슬롯 유형 slot-2: count 유형
  - 세션 session-1: 스케줄링을 기다립니다
  - 세션 session-1: main 커널 그룹 하나를 갖습니다
  - 세션 session-1: 요구량이 slot-1 1, slot-2 2인 커널 하나를 갖습니다
  - 도메인 범위의 세션 조회 권한을 받은 사용자 준비
    - 도메인에 속한 사용자 한 명 준비
      - 사용자 자원 정책 user-policy-2: 사용자 한 명당 vfolder 10개까지
      - 키페어 정책 keypair-policy-3: 동시 세션 5개까지
      - 일반 사용자 user-2: 자기 키페어와 개인 프로젝트를 갖습니다
    - 역할 session-reader-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 session-reader-1: session 전체에 READ 허용
    - 일반 사용자 user-2: 역할 session-reader-1 보유

When

- ResourceSlotAdapter.get_domain_resource_overview: user-2 이 home-1 도메인의 개요를 조회합니다

Then

- 점유된 슬롯이 없고 세션 수가 0인 개요가 반환됩니다
  - slots.entries = []
  - session_count = 0

<a id="reading_domain_overview-the-superadmin-reads-a-domain-overview-that-counts-no-pending-kernel"></a>

#### [the-superadmin-reads-a-domain-overview-that-counts-no-pending-kernel](/tests/scenario/bai_scenario/manager/resource_slot/test_reading_domain_overview.py): pass

대기 중인 커널만 있는 도메인의 개요를 superadmin 이 조회하면 점유된 슬롯이 없고 세션 수가 0입니다. 개요는 자원을 점유했거나 배정받은 커널만 세고, 요구만 한 커널은 세지 않습니다

Given

- 슬롯 둘을 요구하며 대기 중인 커널 하나와, superadmin 한 명
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 team-1
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 사용자 자원 정책 user-policy-2: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-3: 동시 세션 5개까지
    - superadmin user-2: 자기 키페어와 개인 프로젝트를 갖습니다
  - 키페어 정책 keypair-policy-2: 동시 세션 5개까지
  - 일반 사용자 user-1: 기본이 아닌 활성 키페어 하나를 더 갖습니다
  - 컨테이너 레지스트리 registry-1: 이미지를 가져오는 곳
  - 도메인 home-1 가 허용한 컨테이너 레지스트리 registry-1
  - 이미지 image-1: x86_64 이미지
  - 자원 슬롯 유형 slot-1: count 유형
  - 자원 슬롯 유형 slot-2: count 유형
  - 세션 session-1: 스케줄링을 기다립니다
  - 세션 session-1: main 커널 그룹 하나를 갖습니다
  - 세션 session-1: 요구량이 slot-1 1, slot-2 2인 커널 하나를 갖습니다

When

- ResourceSlotAdapter.get_domain_resource_overview: user-2 이 home-1 도메인의 개요를 조회합니다

Then

- 점유된 슬롯이 없고 세션 수가 0인 개요가 반환됩니다
  - slots.entries = []
  - session_count = 0

<a id="reading_domain_overview-turning-enforcement-off-lets-a-user-read-a-domain-overview"></a>

#### [turning-enforcement-off-lets-a-user-read-a-domain-overview](/tests/scenario/bai_scenario/manager/resource_slot/test_reading_domain_overview.py): pass

권한 검사를 끄면 아무 권한도 없는 사용자도 도메인의 개요를 조회할 수 있습니다

Given

- 슬롯 둘을 요구하며 대기 중인 커널 하나와, 일반 사용자 한 명
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 team-1
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 사용자 자원 정책 user-policy-2: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-3: 동시 세션 5개까지
    - 일반 사용자 user-2: 자기 키페어와 개인 프로젝트를 갖습니다
  - 키페어 정책 keypair-policy-2: 동시 세션 5개까지
  - 일반 사용자 user-1: 기본이 아닌 활성 키페어 하나를 더 갖습니다
  - 컨테이너 레지스트리 registry-1: 이미지를 가져오는 곳
  - 도메인 home-1 가 허용한 컨테이너 레지스트리 registry-1
  - 이미지 image-1: x86_64 이미지
  - 자원 슬롯 유형 slot-1: count 유형
  - 자원 슬롯 유형 slot-2: count 유형
  - 세션 session-1: 스케줄링을 기다립니다
  - 세션 session-1: main 커널 그룹 하나를 갖습니다
  - 세션 session-1: 요구량이 slot-1 1, slot-2 2인 커널 하나를 갖습니다

When

- ResourceSlotAdapter.get_domain_resource_overview: user-2 이 home-1 도메인의 개요를 조회합니다

Then

- 점유된 슬롯이 없고 세션 수가 0인 개요가 반환됩니다
  - slots.entries = []
  - session_count = 0

<a id="reading_domain_overview-a-user-granted-nothing-may-not-read-a-domain-overview"></a>

#### [a-user-granted-nothing-may-not-read-a-domain-overview](/tests/scenario/bai_scenario/manager/resource_slot/test_reading_domain_overview.py): pass

아무 권한도 없는 사용자가 조회하면 권한 부족으로 거부됩니다

Given

- 슬롯 둘을 요구하며 대기 중인 커널 하나와, 일반 사용자 한 명
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 team-1
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 사용자 자원 정책 user-policy-2: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-3: 동시 세션 5개까지
    - 일반 사용자 user-2: 자기 키페어와 개인 프로젝트를 갖습니다
  - 키페어 정책 keypair-policy-2: 동시 세션 5개까지
  - 일반 사용자 user-1: 기본이 아닌 활성 키페어 하나를 더 갖습니다
  - 컨테이너 레지스트리 registry-1: 이미지를 가져오는 곳
  - 도메인 home-1 가 허용한 컨테이너 레지스트리 registry-1
  - 이미지 image-1: x86_64 이미지
  - 자원 슬롯 유형 slot-1: count 유형
  - 자원 슬롯 유형 slot-2: count 유형
  - 세션 session-1: 스케줄링을 기다립니다
  - 세션 session-1: main 커널 그룹 하나를 갖습니다
  - 세션 session-1: 요구량이 slot-1 1, slot-2 2인 커널 하나를 갖습니다

When

- ResourceSlotAdapter.get_domain_resource_overview: user-2 이 home-1 도메인의 개요를 조회합니다

Then

- 거부됩니다
  - 거부: NotEnoughPermission

<a id="reading_domain_overview-a-user-reading-sessions-in-the-project-may-not-read-the-domain-overview"></a>

#### [a-user-reading-sessions-in-the-project-may-not-read-the-domain-overview](/tests/scenario/bai_scenario/manager/resource_slot/test_reading_domain_overview.py): pass

프로젝트 범위에서만 세션을 읽을 수 있는 사용자가 그 프로젝트가 속한 도메인의 개요를 조회하면 권한 부족으로 거부됩니다. 도메인 개요는 도메인 범위의 권한을 검사합니다

Given

- 슬롯 둘을 요구하며 대기 중인 커널 하나와, 프로젝트 범위에서 세션을 읽을 수 있는 일반 사용자 한 명
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 team-1
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
  - 키페어 정책 keypair-policy-2: 동시 세션 5개까지
  - 일반 사용자 user-1: 기본이 아닌 활성 키페어 하나를 더 갖습니다
  - 컨테이너 레지스트리 registry-1: 이미지를 가져오는 곳
  - 도메인 home-1 가 허용한 컨테이너 레지스트리 registry-1
  - 이미지 image-1: x86_64 이미지
  - 자원 슬롯 유형 slot-1: count 유형
  - 자원 슬롯 유형 slot-2: count 유형
  - 세션 session-1: 스케줄링을 기다립니다
  - 세션 session-1: main 커널 그룹 하나를 갖습니다
  - 세션 session-1: 요구량이 slot-1 1, slot-2 2인 커널 하나를 갖습니다
  - 프로젝트 범위의 세션 조회 권한을 받은 사용자 준비
    - 도메인에 속한 사용자 한 명 준비
      - 사용자 자원 정책 user-policy-2: 사용자 한 명당 vfolder 10개까지
      - 키페어 정책 keypair-policy-3: 동시 세션 5개까지
      - 일반 사용자 user-2: 자기 키페어와 개인 프로젝트를 갖습니다
    - 역할 session-reader-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 session-reader-1: session 전체에 READ 허용
    - 일반 사용자 user-2: 역할 session-reader-1 보유

When

- ResourceSlotAdapter.get_domain_resource_overview: user-2 이 home-1 도메인의 개요를 조회합니다

Then

- 거부됩니다
  - 거부: NotEnoughPermission

<a id="reading_domain_overview-reading-the-overview-of-a-domain-name-nothing-answers-to-is-not-found"></a>

#### [reading-the-overview-of-a-domain-name-nothing-answers-to-is-not-found](/tests/scenario/bai_scenario/manager/resource_slot/test_reading_domain_overview.py): pass

존재하지 않는 도메인 이름으로 조회하면 대상을 찾을 수 없다는 이유로 거부됩니다

Given

- 슬롯 둘을 요구하며 대기 중인 커널 하나와, superadmin 한 명
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 team-1
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 사용자 자원 정책 user-policy-2: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-3: 동시 세션 5개까지
    - superadmin user-2: 자기 키페어와 개인 프로젝트를 갖습니다
  - 키페어 정책 keypair-policy-2: 동시 세션 5개까지
  - 일반 사용자 user-1: 기본이 아닌 활성 키페어 하나를 더 갖습니다
  - 컨테이너 레지스트리 registry-1: 이미지를 가져오는 곳
  - 도메인 home-1 가 허용한 컨테이너 레지스트리 registry-1
  - 이미지 image-1: x86_64 이미지
  - 자원 슬롯 유형 slot-1: count 유형
  - 자원 슬롯 유형 slot-2: count 유형
  - 세션 session-1: 스케줄링을 기다립니다
  - 세션 session-1: main 커널 그룹 하나를 갖습니다
  - 세션 session-1: 요구량이 slot-1 1, slot-2 2인 커널 하나를 갖습니다

When

- ResourceSlotAdapter.get_domain_resource_overview: user-2 이 no-such-domain 도메인의 개요를 조회합니다

Then

- 거부됩니다
  - 거부: EntityNotFoundError

### get_kernel_allocation

<a id="reading_allocations-a-user-reading-sessions-in-the-project-reads-a-kernel-slot-allocation"></a>

#### [a-user-reading-sessions-in-the-project-reads-a-kernel-slot-allocation](/tests/scenario/bai_scenario/manager/resource_slot/test_reading_allocations.py): pass

프로젝트 범위에서 세션을 읽을 수 있는 사용자가 조회하면 그 할당 전체가 반환됩니다. 할당은 커널이 속한 세션의 것이므로, 세션에 대한 권한이 할당을 읽게 합니다

Given

- 슬롯 둘을 요구하며 대기 중인 커널 하나와, 프로젝트 범위에서 세션을 읽을 수 있는 일반 사용자 한 명
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 team-1
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
  - 키페어 정책 keypair-policy-2: 동시 세션 5개까지
  - 일반 사용자 user-1: 기본이 아닌 활성 키페어 하나를 더 갖습니다
  - 컨테이너 레지스트리 registry-1: 이미지를 가져오는 곳
  - 도메인 home-1 가 허용한 컨테이너 레지스트리 registry-1
  - 이미지 image-1: x86_64 이미지
  - 자원 슬롯 유형 slot-1: count 유형
  - 자원 슬롯 유형 slot-2: count 유형
  - 세션 session-1: 스케줄링을 기다립니다
  - 세션 session-1: main 커널 그룹 하나를 갖습니다
  - 세션 session-1: 요구량이 slot-1 1, slot-2 2인 커널 하나를 갖습니다
  - 프로젝트 범위의 세션 조회 권한을 받은 사용자 준비
    - 도메인에 속한 사용자 한 명 준비
      - 사용자 자원 정책 user-policy-2: 사용자 한 명당 vfolder 10개까지
      - 키페어 정책 keypair-policy-3: 동시 세션 5개까지
      - 일반 사용자 user-2: 자기 키페어와 개인 프로젝트를 갖습니다
    - 역할 session-reader-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 session-reader-1: session 전체에 READ 허용
    - 일반 사용자 user-2: 역할 session-reader-1 보유

When

- ResourceSlotAdapter.get_kernel_allocation: user-2 이 미리 저장한 커널의 id 와 slot-1 슬롯 이름으로 조회합니다

Then

- 그 커널의 할당 전체가 반환됩니다
  - id: 미리 저장한 커널의 id 와 슬롯 이름와 같다
  - kernel_id: 미리 저장한 커널의 id 와 같다
  - slot_name = 'slot-1'
  - requested: 수로 보아 1
  - used = None

<a id="reading_allocations-the-superadmin-reads-a-kernel-slot-allocation"></a>

#### [the-superadmin-reads-a-kernel-slot-allocation](/tests/scenario/bai_scenario/manager/resource_slot/test_reading_allocations.py): pass

superadmin 이 커널 id 와 슬롯 이름으로 조회하면 그 할당 전체가 반환됩니다. 커널은 아직 스케줄링되지 않았으므로 요구한 양만 있고 실제 사용량은 없습니다

Given

- 슬롯 둘을 요구하며 대기 중인 커널 하나와, superadmin 한 명
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 team-1
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 사용자 자원 정책 user-policy-2: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-3: 동시 세션 5개까지
    - superadmin user-2: 자기 키페어와 개인 프로젝트를 갖습니다
  - 키페어 정책 keypair-policy-2: 동시 세션 5개까지
  - 일반 사용자 user-1: 기본이 아닌 활성 키페어 하나를 더 갖습니다
  - 컨테이너 레지스트리 registry-1: 이미지를 가져오는 곳
  - 도메인 home-1 가 허용한 컨테이너 레지스트리 registry-1
  - 이미지 image-1: x86_64 이미지
  - 자원 슬롯 유형 slot-1: count 유형
  - 자원 슬롯 유형 slot-2: count 유형
  - 세션 session-1: 스케줄링을 기다립니다
  - 세션 session-1: main 커널 그룹 하나를 갖습니다
  - 세션 session-1: 요구량이 slot-1 1, slot-2 2인 커널 하나를 갖습니다

When

- ResourceSlotAdapter.get_kernel_allocation: user-2 이 미리 저장한 커널의 id 와 slot-1 슬롯 이름으로 조회합니다

Then

- 그 커널의 할당 전체가 반환됩니다
  - id: 미리 저장한 커널의 id 와 슬롯 이름와 같다
  - kernel_id: 미리 저장한 커널의 id 와 같다
  - slot_name = 'slot-1'
  - requested: 수로 보아 1
  - used = None

<a id="reading_allocations-turning-enforcement-off-lets-a-user-read-a-kernel-slot-allocation"></a>

#### [turning-enforcement-off-lets-a-user-read-a-kernel-slot-allocation](/tests/scenario/bai_scenario/manager/resource_slot/test_reading_allocations.py): pass

권한 검사를 끄면 아무 권한도 없는 사용자도 할당을 조회할 수 있습니다

Given

- 슬롯 둘을 요구하며 대기 중인 커널 하나와, 일반 사용자 한 명
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 team-1
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 사용자 자원 정책 user-policy-2: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-3: 동시 세션 5개까지
    - 일반 사용자 user-2: 자기 키페어와 개인 프로젝트를 갖습니다
  - 키페어 정책 keypair-policy-2: 동시 세션 5개까지
  - 일반 사용자 user-1: 기본이 아닌 활성 키페어 하나를 더 갖습니다
  - 컨테이너 레지스트리 registry-1: 이미지를 가져오는 곳
  - 도메인 home-1 가 허용한 컨테이너 레지스트리 registry-1
  - 이미지 image-1: x86_64 이미지
  - 자원 슬롯 유형 slot-1: count 유형
  - 자원 슬롯 유형 slot-2: count 유형
  - 세션 session-1: 스케줄링을 기다립니다
  - 세션 session-1: main 커널 그룹 하나를 갖습니다
  - 세션 session-1: 요구량이 slot-1 1, slot-2 2인 커널 하나를 갖습니다

When

- ResourceSlotAdapter.get_kernel_allocation: user-2 이 미리 저장한 커널의 id 와 slot-1 슬롯 이름으로 조회합니다

Then

- 그 커널의 할당 전체가 반환됩니다
  - id: 미리 저장한 커널의 id 와 슬롯 이름와 같다
  - kernel_id: 미리 저장한 커널의 id 와 같다
  - slot_name = 'slot-1'
  - requested: 수로 보아 1
  - used = None

<a id="reading_allocations-a-user-granted-nothing-may-not-read-a-kernel-slot-allocation"></a>

#### [a-user-granted-nothing-may-not-read-a-kernel-slot-allocation](/tests/scenario/bai_scenario/manager/resource_slot/test_reading_allocations.py): pass

아무 권한도 없는 사용자가 조회하면 커널 id 를 풀어낼 수 없다는 이유로 거부됩니다. 커널 id 를 세션으로 풀어내는 단계가 그 세션에 대한 권한을 검사하고, 권한이 없을 때와 커널이 없을 때 같은 응답을 합니다

Given

- 슬롯 둘을 요구하며 대기 중인 커널 하나와, 일반 사용자 한 명
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 team-1
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 사용자 자원 정책 user-policy-2: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-3: 동시 세션 5개까지
    - 일반 사용자 user-2: 자기 키페어와 개인 프로젝트를 갖습니다
  - 키페어 정책 keypair-policy-2: 동시 세션 5개까지
  - 일반 사용자 user-1: 기본이 아닌 활성 키페어 하나를 더 갖습니다
  - 컨테이너 레지스트리 registry-1: 이미지를 가져오는 곳
  - 도메인 home-1 가 허용한 컨테이너 레지스트리 registry-1
  - 이미지 image-1: x86_64 이미지
  - 자원 슬롯 유형 slot-1: count 유형
  - 자원 슬롯 유형 slot-2: count 유형
  - 세션 session-1: 스케줄링을 기다립니다
  - 세션 session-1: main 커널 그룹 하나를 갖습니다
  - 세션 session-1: 요구량이 slot-1 1, slot-2 2인 커널 하나를 갖습니다

When

- ResourceSlotAdapter.get_kernel_allocation: user-2 이 미리 저장한 커널의 id 와 slot-1 슬롯 이름으로 조회합니다

Then

- 거부됩니다
  - 거부: GenericBadRequest

<a id="reading_allocations-a-user-granted-nothing-reading-an-unknown-kernel-id-is-refused-the-same-way"></a>

#### [a-user-granted-nothing-reading-an-unknown-kernel-id-is-refused-the-same-way](/tests/scenario/bai_scenario/manager/resource_slot/test_reading_allocations.py): pass

아무 권한도 없는 사용자가 존재하지 않는 커널 id 로 조회해도 커널 id 를 풀어낼 수 없다는 같은 이유로 거부됩니다. 응답으로는 그 커널이 있는지 알 수 없습니다

Given

- 슬롯 둘을 요구하며 대기 중인 커널 하나와, 일반 사용자 한 명
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 team-1
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 사용자 자원 정책 user-policy-2: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-3: 동시 세션 5개까지
    - 일반 사용자 user-2: 자기 키페어와 개인 프로젝트를 갖습니다
  - 키페어 정책 keypair-policy-2: 동시 세션 5개까지
  - 일반 사용자 user-1: 기본이 아닌 활성 키페어 하나를 더 갖습니다
  - 컨테이너 레지스트리 registry-1: 이미지를 가져오는 곳
  - 도메인 home-1 가 허용한 컨테이너 레지스트리 registry-1
  - 이미지 image-1: x86_64 이미지
  - 자원 슬롯 유형 slot-1: count 유형
  - 자원 슬롯 유형 slot-2: count 유형
  - 세션 session-1: 스케줄링을 기다립니다
  - 세션 session-1: main 커널 그룹 하나를 갖습니다
  - 세션 session-1: 요구량이 slot-1 1, slot-2 2인 커널 하나를 갖습니다

When

- ResourceSlotAdapter.get_kernel_allocation: user-2 이 존재하지 않는 커널 id 와 slot-1 슬롯 이름으로 조회합니다

Then

- 거부됩니다
  - 거부: GenericBadRequest

<a id="reading_allocations-reading-a-kernel-id-nothing-answers-to-is-not-found"></a>

#### [reading-a-kernel-id-nothing-answers-to-is-not-found](/tests/scenario/bai_scenario/manager/resource_slot/test_reading_allocations.py): pass

superadmin 이 존재하지 않는 커널 id 로 조회하면 대상을 찾을 수 없다는 이유로 거부됩니다. 모든 검사를 통과하는 superadmin 에게는 없다는 사실을 그대로 응답합니다

Given

- 슬롯 둘을 요구하며 대기 중인 커널 하나와, superadmin 한 명
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 team-1
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 사용자 자원 정책 user-policy-2: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-3: 동시 세션 5개까지
    - superadmin user-2: 자기 키페어와 개인 프로젝트를 갖습니다
  - 키페어 정책 keypair-policy-2: 동시 세션 5개까지
  - 일반 사용자 user-1: 기본이 아닌 활성 키페어 하나를 더 갖습니다
  - 컨테이너 레지스트리 registry-1: 이미지를 가져오는 곳
  - 도메인 home-1 가 허용한 컨테이너 레지스트리 registry-1
  - 이미지 image-1: x86_64 이미지
  - 자원 슬롯 유형 slot-1: count 유형
  - 자원 슬롯 유형 slot-2: count 유형
  - 세션 session-1: 스케줄링을 기다립니다
  - 세션 session-1: main 커널 그룹 하나를 갖습니다
  - 세션 session-1: 요구량이 slot-1 1, slot-2 2인 커널 하나를 갖습니다

When

- ResourceSlotAdapter.get_kernel_allocation: user-2 이 존재하지 않는 커널 id 와 slot-1 슬롯 이름으로 조회합니다

Then

- 거부됩니다
  - 거부: FieldNotFoundError

<a id="reading_allocations-reading-a-slot-the-kernel-did-not-ask-for-is-not-found"></a>

#### [reading-a-slot-the-kernel-did-not-ask-for-is-not-found](/tests/scenario/bai_scenario/manager/resource_slot/test_reading_allocations.py): pass

superadmin 이 그 커널이 요구하지 않은 슬롯 이름으로 조회하면 대상을 찾을 수 없다는 이유로 거부됩니다

Given

- 슬롯 둘을 요구하며 대기 중인 커널 하나와, superadmin 한 명
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 team-1
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 사용자 자원 정책 user-policy-2: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-3: 동시 세션 5개까지
    - superadmin user-2: 자기 키페어와 개인 프로젝트를 갖습니다
  - 키페어 정책 keypair-policy-2: 동시 세션 5개까지
  - 일반 사용자 user-1: 기본이 아닌 활성 키페어 하나를 더 갖습니다
  - 컨테이너 레지스트리 registry-1: 이미지를 가져오는 곳
  - 도메인 home-1 가 허용한 컨테이너 레지스트리 registry-1
  - 이미지 image-1: x86_64 이미지
  - 자원 슬롯 유형 slot-1: count 유형
  - 자원 슬롯 유형 slot-2: count 유형
  - 세션 session-1: 스케줄링을 기다립니다
  - 세션 session-1: main 커널 그룹 하나를 갖습니다
  - 세션 session-1: 요구량이 slot-1 1, slot-2 2인 커널 하나를 갖습니다

When

- ResourceSlotAdapter.get_kernel_allocation: user-2 이 미리 저장한 커널의 id 와 no-such-slot 슬롯 이름으로 조회합니다

Then

- 거부됩니다
  - 거부: ResourceAllocationNotFound

### get_project_resource_overview

<a id="reading_project_overview-a-user-reading-sessions-in-the-domain-reads-a-project-overview-in-it"></a>

#### [a-user-reading-sessions-in-the-domain-reads-a-project-overview-in-it](/tests/scenario/bai_scenario/manager/resource_slot/test_reading_project_overview.py): pass

도메인 범위에서 세션을 읽을 수 있는 사용자가 그 도메인에 속한 프로젝트의 개요를 조회하면 개요가 반환됩니다. 도메인 범위의 권한은 그 안의 프로젝트에도 미칩니다

Given

- 슬롯 둘을 요구하며 대기 중인 커널 하나와, 도메인 범위에서 세션을 읽을 수 있는 일반 사용자 한 명
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 team-1
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
  - 키페어 정책 keypair-policy-2: 동시 세션 5개까지
  - 일반 사용자 user-1: 기본이 아닌 활성 키페어 하나를 더 갖습니다
  - 컨테이너 레지스트리 registry-1: 이미지를 가져오는 곳
  - 도메인 home-1 가 허용한 컨테이너 레지스트리 registry-1
  - 이미지 image-1: x86_64 이미지
  - 자원 슬롯 유형 slot-1: count 유형
  - 자원 슬롯 유형 slot-2: count 유형
  - 세션 session-1: 스케줄링을 기다립니다
  - 세션 session-1: main 커널 그룹 하나를 갖습니다
  - 세션 session-1: 요구량이 slot-1 1, slot-2 2인 커널 하나를 갖습니다
  - 도메인 범위의 세션 조회 권한을 받은 사용자 준비
    - 도메인에 속한 사용자 한 명 준비
      - 사용자 자원 정책 user-policy-2: 사용자 한 명당 vfolder 10개까지
      - 키페어 정책 keypair-policy-3: 동시 세션 5개까지
      - 일반 사용자 user-2: 자기 키페어와 개인 프로젝트를 갖습니다
    - 역할 session-reader-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 session-reader-1: session 전체에 READ 허용
    - 일반 사용자 user-2: 역할 session-reader-1 보유

When

- ResourceSlotAdapter.get_project_resource_overview: user-2 이 team-1 프로젝트의 id 로 개요를 조회합니다

Then

- 점유된 슬롯이 없고 세션 수가 0인 개요가 반환됩니다
  - slots.entries = []
  - session_count = 0

<a id="reading_project_overview-a-user-reading-sessions-in-the-project-reads-its-overview"></a>

#### [a-user-reading-sessions-in-the-project-reads-its-overview](/tests/scenario/bai_scenario/manager/resource_slot/test_reading_project_overview.py): pass

프로젝트 범위에서 세션을 읽을 수 있는 사용자가 그 프로젝트의 개요를 조회하면 개요가 반환됩니다

Given

- 슬롯 둘을 요구하며 대기 중인 커널 하나와, 프로젝트 범위에서 세션을 읽을 수 있는 일반 사용자 한 명
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 team-1
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
  - 키페어 정책 keypair-policy-2: 동시 세션 5개까지
  - 일반 사용자 user-1: 기본이 아닌 활성 키페어 하나를 더 갖습니다
  - 컨테이너 레지스트리 registry-1: 이미지를 가져오는 곳
  - 도메인 home-1 가 허용한 컨테이너 레지스트리 registry-1
  - 이미지 image-1: x86_64 이미지
  - 자원 슬롯 유형 slot-1: count 유형
  - 자원 슬롯 유형 slot-2: count 유형
  - 세션 session-1: 스케줄링을 기다립니다
  - 세션 session-1: main 커널 그룹 하나를 갖습니다
  - 세션 session-1: 요구량이 slot-1 1, slot-2 2인 커널 하나를 갖습니다
  - 프로젝트 범위의 세션 조회 권한을 받은 사용자 준비
    - 도메인에 속한 사용자 한 명 준비
      - 사용자 자원 정책 user-policy-2: 사용자 한 명당 vfolder 10개까지
      - 키페어 정책 keypair-policy-3: 동시 세션 5개까지
      - 일반 사용자 user-2: 자기 키페어와 개인 프로젝트를 갖습니다
    - 역할 session-reader-1: 부여된 스코프 안에서만 적용됩니다
    - 역할 session-reader-1: session 전체에 READ 허용
    - 일반 사용자 user-2: 역할 session-reader-1 보유

When

- ResourceSlotAdapter.get_project_resource_overview: user-2 이 team-1 프로젝트의 id 로 개요를 조회합니다

Then

- 점유된 슬롯이 없고 세션 수가 0인 개요가 반환됩니다
  - slots.entries = []
  - session_count = 0

<a id="reading_project_overview-reading-the-overview-of-a-project-id-nothing-answers-to-answers-an-empty-overview"></a>

#### [reading-the-overview-of-a-project-id-nothing-answers-to-answers-an-empty-overview](/tests/scenario/bai_scenario/manager/resource_slot/test_reading_project_overview.py): pass

superadmin 이 존재하지 않는 프로젝트 id 로 조회하면 점유된 슬롯이 없고 세션 수가 0인 개요가 반환됩니다. 도메인 개요와 달리 프로젝트는 id 로 지정하므로 풀어내는 단계가 없고, 프로젝트가 있는지 확인하지 않습니다

Given

- 슬롯 둘을 요구하며 대기 중인 커널 하나와, superadmin 한 명
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 team-1
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 사용자 자원 정책 user-policy-2: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-3: 동시 세션 5개까지
    - superadmin user-2: 자기 키페어와 개인 프로젝트를 갖습니다
  - 키페어 정책 keypair-policy-2: 동시 세션 5개까지
  - 일반 사용자 user-1: 기본이 아닌 활성 키페어 하나를 더 갖습니다
  - 컨테이너 레지스트리 registry-1: 이미지를 가져오는 곳
  - 도메인 home-1 가 허용한 컨테이너 레지스트리 registry-1
  - 이미지 image-1: x86_64 이미지
  - 자원 슬롯 유형 slot-1: count 유형
  - 자원 슬롯 유형 slot-2: count 유형
  - 세션 session-1: 스케줄링을 기다립니다
  - 세션 session-1: main 커널 그룹 하나를 갖습니다
  - 세션 session-1: 요구량이 slot-1 1, slot-2 2인 커널 하나를 갖습니다

When

- ResourceSlotAdapter.get_project_resource_overview: user-2 이 존재하지 않는 프로젝트 id 로 개요를 조회합니다

Then

- 점유된 슬롯이 없고 세션 수가 0인 개요가 반환됩니다
  - slots.entries = []
  - session_count = 0

<a id="reading_project_overview-the-superadmin-reads-a-project-overview-that-counts-no-pending-kernel"></a>

#### [the-superadmin-reads-a-project-overview-that-counts-no-pending-kernel](/tests/scenario/bai_scenario/manager/resource_slot/test_reading_project_overview.py): pass

대기 중인 커널만 있는 프로젝트의 개요를 superadmin 이 조회하면 점유된 슬롯이 없고 세션 수가 0입니다. 개요는 자원을 점유했거나 배정받은 커널만 세고, 요구만 한 커널은 세지 않습니다

Given

- 슬롯 둘을 요구하며 대기 중인 커널 하나와, superadmin 한 명
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 team-1
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 사용자 자원 정책 user-policy-2: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-3: 동시 세션 5개까지
    - superadmin user-2: 자기 키페어와 개인 프로젝트를 갖습니다
  - 키페어 정책 keypair-policy-2: 동시 세션 5개까지
  - 일반 사용자 user-1: 기본이 아닌 활성 키페어 하나를 더 갖습니다
  - 컨테이너 레지스트리 registry-1: 이미지를 가져오는 곳
  - 도메인 home-1 가 허용한 컨테이너 레지스트리 registry-1
  - 이미지 image-1: x86_64 이미지
  - 자원 슬롯 유형 slot-1: count 유형
  - 자원 슬롯 유형 slot-2: count 유형
  - 세션 session-1: 스케줄링을 기다립니다
  - 세션 session-1: main 커널 그룹 하나를 갖습니다
  - 세션 session-1: 요구량이 slot-1 1, slot-2 2인 커널 하나를 갖습니다

When

- ResourceSlotAdapter.get_project_resource_overview: user-2 이 team-1 프로젝트의 id 로 개요를 조회합니다

Then

- 점유된 슬롯이 없고 세션 수가 0인 개요가 반환됩니다
  - slots.entries = []
  - session_count = 0

<a id="reading_project_overview-turning-enforcement-off-lets-a-user-read-a-project-overview"></a>

#### [turning-enforcement-off-lets-a-user-read-a-project-overview](/tests/scenario/bai_scenario/manager/resource_slot/test_reading_project_overview.py): pass

권한 검사를 끄면 아무 권한도 없는 사용자도 프로젝트의 개요를 조회할 수 있습니다

Given

- 슬롯 둘을 요구하며 대기 중인 커널 하나와, 일반 사용자 한 명
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 team-1
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 사용자 자원 정책 user-policy-2: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-3: 동시 세션 5개까지
    - 일반 사용자 user-2: 자기 키페어와 개인 프로젝트를 갖습니다
  - 키페어 정책 keypair-policy-2: 동시 세션 5개까지
  - 일반 사용자 user-1: 기본이 아닌 활성 키페어 하나를 더 갖습니다
  - 컨테이너 레지스트리 registry-1: 이미지를 가져오는 곳
  - 도메인 home-1 가 허용한 컨테이너 레지스트리 registry-1
  - 이미지 image-1: x86_64 이미지
  - 자원 슬롯 유형 slot-1: count 유형
  - 자원 슬롯 유형 slot-2: count 유형
  - 세션 session-1: 스케줄링을 기다립니다
  - 세션 session-1: main 커널 그룹 하나를 갖습니다
  - 세션 session-1: 요구량이 slot-1 1, slot-2 2인 커널 하나를 갖습니다

When

- ResourceSlotAdapter.get_project_resource_overview: user-2 이 team-1 프로젝트의 id 로 개요를 조회합니다

Then

- 점유된 슬롯이 없고 세션 수가 0인 개요가 반환됩니다
  - slots.entries = []
  - session_count = 0

<a id="reading_project_overview-a-user-granted-nothing-may-not-read-a-project-overview"></a>

#### [a-user-granted-nothing-may-not-read-a-project-overview](/tests/scenario/bai_scenario/manager/resource_slot/test_reading_project_overview.py): pass

아무 권한도 없는 사용자가 조회하면 권한 부족으로 거부됩니다

Given

- 슬롯 둘을 요구하며 대기 중인 커널 하나와, 일반 사용자 한 명
  - 도메인 home-1
  - 프로젝트 자원 정책 default: 사용자를 생성할 때 함께 생성되는 개인 프로젝트가 이 이름으로 조회합니다
  - 프로젝트 team-1
  - 자원 그룹 resource-group-1: fifo 스케줄러를 사용합니다
  - 도메인에 속한 사용자 한 명 준비
    - 사용자 자원 정책 user-policy-1: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-1: 동시 세션 5개까지
    - 일반 사용자 user-1: 자기 키페어와 개인 프로젝트를 갖습니다
    - 사용자 자원 정책 user-policy-2: 사용자 한 명당 vfolder 10개까지
    - 키페어 정책 keypair-policy-3: 동시 세션 5개까지
    - 일반 사용자 user-2: 자기 키페어와 개인 프로젝트를 갖습니다
  - 키페어 정책 keypair-policy-2: 동시 세션 5개까지
  - 일반 사용자 user-1: 기본이 아닌 활성 키페어 하나를 더 갖습니다
  - 컨테이너 레지스트리 registry-1: 이미지를 가져오는 곳
  - 도메인 home-1 가 허용한 컨테이너 레지스트리 registry-1
  - 이미지 image-1: x86_64 이미지
  - 자원 슬롯 유형 slot-1: count 유형
  - 자원 슬롯 유형 slot-2: count 유형
  - 세션 session-1: 스케줄링을 기다립니다
  - 세션 session-1: main 커널 그룹 하나를 갖습니다
  - 세션 session-1: 요구량이 slot-1 1, slot-2 2인 커널 하나를 갖습니다

When

- ResourceSlotAdapter.get_project_resource_overview: user-2 이 team-1 프로젝트의 id 로 개요를 조회합니다

Then

- 거부됩니다
  - 거부: NotEnoughPermission


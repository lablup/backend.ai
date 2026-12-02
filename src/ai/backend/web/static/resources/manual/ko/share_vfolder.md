---
navTitle: 스토리지 폴더 공유
---

# 스토리지 폴더 공유 및 접근 제어

스토리지 폴더의 내용을 다른 사용자 또는 프로젝트 멤버와 공유해 공동으로 작업해야 할 때가 있습니다. 이를 위해 Backend.AI에서는 유연한 폴더 공유 기능을 제공합니다.

<a id="share-storage-folders-with-other-users"></a>

## 개인 스토리지 폴더를 다른 사용자와 공유하기

개인 스토리지 폴더를 다른 사용자와 공유하는 방법을 알아보겠습니다. 먼저 사용자 A의 계정으로 로그인하여 데이터 페이지로 이동합니다. 여러 폴더가 있으며, 그 중 `tests`라는 폴더를 사용자 B에게 공유하려고 합니다.

![](../images/list_of_vfolders_A.png)

`tests` 폴더 내부에는 `hello.txt`와 `myfolder` 같은 파일과 디렉토리가 있습니다.

![](../images/test_vfolder_explorer_A.png)

사용자 B의 계정으로 로그인했을 때 `tests` 폴더가 목록에 표시되지 않는 것을 확인합니다.

![](../images/no_test_vfolder_in_B.png)

:::note
사용자 B의 계정에 이미 `tests`라는 이름의 폴더가 존재하는 경우, 사용자 A의
`tests` 폴더를 사용자 B와 공유할 수 없습니다.
:::

사용자 A의 계정으로 돌아가서, 목록에 있는 `tests` 폴더 이름 옆의 공유 버튼을 클릭합니다.

![](../images/share_button_on_list.png)

폴더 공유 모달이 열립니다. **사용자 초대** 섹션에서 사용자 선택기로 사용자 B를 선택하고, **권한**과 **마운트 권한**을 설정한 뒤 **초대**를 클릭합니다. **권한**은 공유를 통해 사용자가 폴더에 대해 수행할 수 있는 작업이고, **마운트 권한**은 해당 폴더가 사용자의 세션에 마운트되는 방식입니다. 아직 계정이 없는 주소는 **이메일로 초대**로 초대합니다.

폴더를 프로젝트 전체에 공유할 수도 있습니다. **프로젝트로 공유**를 선택하고 프로젝트를 선택한 뒤 **권한**을 설정하고 **초대**를 클릭하면, 프로젝트 구성원은 폴더의 **기본 마운트 권한**으로 해당 폴더를 마운트합니다.

![=720px](../images/send_vfolder_invitation.png)

사용자 B의 계정으로 전환한 후 데이터 페이지로 이동합니다. 응답을 기다리는 초대가 있으면 폴더 목록 상단 오른쪽의 **응답 대기 중인 초대** 링크가 표시되며, 대기 중인 초대 개수가 표시됩니다.

![](../images/vfolder_invitation_badge.png)

링크를 클릭하면 **초대된 폴더** 모달이 열리며, 대기 중인 폴더 초대를 승낙하거나 거절할 수 있습니다.

![=520px](../images/invitation_accept.png)

데이터 페이지로 이동하여 `tests` 폴더가 목록에 표시되는지 확인합니다. 목록에 보이지 않으면 브라우저 페이지를 새로고침해 보세요. 초대를 승낙했으므로, 이제 사용자 B의 계정에서 사용자 A의 `tests` 폴더 내용을 확인할 수 있습니다. 사용자 B가 직접 생성한 폴더와 달리, 공유된 폴더는 소유자 열에 사용자 A의 이메일 주소가 표시됩니다.

![](../images/test_vfolder_listed_in_B.png)
<!-- TODO(screenshot): User B's /data after accepting - the folder list as the invitee, with User A in the Owner column and no Mount Permission column. Not captured: the capture backend admits no second (non-admin) account, so this image still shows the retired Mount Permission column. -->

목록에서 `tests` 폴더 이름을 클릭하여 폴더 내부로 이동해 봅니다. 사용자 A의 계정에서 확인했던 `hello.txt`와 `myfolder`를 다시 확인할 수 있습니다. 사용자 A가 `읽기 전용`으로 공유했기 때문에 폴더 탐색기에서 쓰기 관련 작업은 비활성화됩니다. **업로드**, **폴더 생성**, **삭제** 버튼과 각 항목 옆의 **Rename** 버튼은 사용할 수 없으며, 사용자 B는 폴더 내용을 조회하고 다운로드만 할 수 있습니다.

![](../images/folder_explorer_in_B.png)

이 스토리지 폴더를 사용자 B의 계정으로 마운트하여 연산 세션을 생성해 보겠습니다.

![](../images/launch_session_with_test_mounted_B.png)

세션을 생성한 후, 웹 터미널을 열어 `tests` 폴더가 홈 폴더에 마운트되어 있는지 확인합니다. `tests` 폴더의 내용은 표시되지만, 파일을 생성하거나 삭제하려고 하면 허용되지 않습니다. 이는 사용자 A가 읽기 전용으로 공유했기 때문입니다. 쓰기 권한이 포함된 상태로 공유된 경우에는 사용자 B도 `tests` 폴더에 파일을 생성할 수 있습니다.

![=480px](../images/file_operations_on_shared_test_folder.png)

이렇게 Backend.AI 이메일 계정을 기반으로 개인 스토리지 폴더를 다른 사용자와 공유할 수 있습니다.

:::note
Backend.AI는 프로젝트 멤버에게 프로젝트 폴더를 공유하는 기능도 제공합니다.
자세한 내용은 [프로젝트 멤버와 프로젝트 스토리지 폴더 공유](#share-project-storage-folders-with-project-members) 섹션을 참고하세요.
:::

<a id="adjust-permission-for-shared-folders"></a>

## 공유 폴더 권한 조정

폴더 공유 모달에서 공유된 사용자의 권한을 수정할 수 있습니다. **공유된 사용자** 테이블에는 초대를 승낙한 사용자와 아직 응답을 기다리는 초대가 함께 표시됩니다. 사용자 행에서 **권한** 또는 **마운트 권한**을 변경합니다.

![=760px](../images/modify_perm.png)

모달의 **폴더 정보** 섹션에는 폴더의 **기본 마운트 권한**이 표시됩니다. **수정**을 클릭하여 값을 변경할 수 있습니다.

:::note
읽기 및 쓰기 권한이 부여된 경우에도 폴더 자체의 이름 변경은 소유자만 할 수 있습니다.
읽기 및 쓰기 권한에는 폴더 이름 변경 기능이 포함되지 않습니다.
:::

<a id="stop-sharing-a-folder"></a>

## 공유 중지

초대자가 폴더 공유를 중단하려면, 폴더 목록에서 해당 폴더 이름 옆의 공유 버튼을 클릭하여 폴더 공유 모달을 엽니다. **공유된 사용자** 테이블에서 접근을 해제할 사용자 행의 **공유 중지** 작업을 클릭합니다. 확인 대화상자가 표시되면 `확인` 버튼을 클릭하여 해당 사용자의 접근을 해제합니다. 아직 응답을 기다리는 초대는 **초대 취소**로 철회합니다.

![=760px](../images/modify_permission_and_stop_sharing.png)

초대받은 사용자가 더 이상 공유 폴더에 대한 접근이 필요하지 않은 경우, 폴더 목록에서 해당 폴더의 공유 버튼을 클릭하여 공유 폴더 권한 모달을 엽니다. 권한 테이블의 **제어** 열에 있는 나가기 아이콘을 클릭하여 공유 폴더에서 나갑니다. 작업이 완료되기 전에 확인 대화상자가 표시됩니다.

![=650px](../images/leave_shared_folder.png)


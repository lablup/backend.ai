from collections.abc import Callable, Mapping
from pathlib import Path
from typing import Literal
from unittest.mock import AsyncMock, patch

import pytest

from ai.backend.common.cgroup import (
    CgroupController,
    CgroupResolutionFailed,
    CgroupVersion,
    get_cgroup_of_pid,
    get_cgroup_path_of_pid,
    get_container_cgroup_path,
    get_container_id_of_cgroup,
    get_container_pids,
)
from ai.backend.common.types import PID, ContainerId

CONTAINER_ID = "cd458569541d4a337965ba2be53c3685a0eea188e3c362e9c8fd5de499e4d62d"


class TestGetContainerIdOfCgroup:
    @pytest.mark.parametrize(
        ("cgroup", "description"),
        [
            (f"docker/{CONTAINER_ID}", "docker with the cgroupfs driver"),
            (f"system.slice/docker-{CONTAINER_ID}.scope", "docker with the systemd driver"),
            (f"machine.slice/libpod-{CONTAINER_ID}.scope", "rootful podman"),
            (
                f"machine.slice/libpod-{CONTAINER_ID}.scope/container",
                "podman with a container leaf",
            ),
            (f"machine.slice/libpod-{CONTAINER_ID}.scope/conmon", "podman with a conmon leaf"),
            (
                f"user.slice/user-1000.slice/session-1.scope/libpod-payload-{CONTAINER_ID}",
                "podman with split cgroups",
            ),
            (f"/system.slice/docker-{CONTAINER_ID}.scope", "a leading slash"),
            (f"crio-{CONTAINER_ID}.scope", "cri-o"),
        ],
    )
    def test_extracts_container_id(self, cgroup: str, description: str) -> None:
        assert get_container_id_of_cgroup(cgroup) == CONTAINER_ID

    @pytest.mark.parametrize(
        ("cgroup", "description"),
        [
            ("system.slice/sshd.service", "a cgroup owned by a host service"),
            ("/", "the root cgroup"),
            ("", "an empty cgroup path"),
            ("machine.slice/libpod-not-a-hex-id.scope", "a non-hexadecimal identifier"),
            ("machine.slice/libpod-abc.scope", "an identifier shorter than 12 characters"),
            ("container", "only an interposed leaf name"),
        ],
    )
    def test_returns_none_for_non_container_cgroup(self, cgroup: str, description: str) -> None:
        assert get_container_id_of_cgroup(cgroup) is None


type ProcFilesWriter = Callable[[Mapping[str, str]], None]


@pytest.fixture
def write_proc_files(monkeypatch: pytest.MonkeyPatch) -> ProcFilesWriter:
    """Serve the given /proc files; reading any other path raises FileNotFoundError."""

    def write(files: Mapping[str, str]) -> None:
        def read_text(self: Path, encoding: str | None = None, errors: str | None = None) -> str:
            try:
                return files[str(self)]
            except KeyError:
                raise FileNotFoundError(str(self)) from None

        monkeypatch.setattr(Path, "read_text", read_text)

    return write


class TestGetCgroupOfPid:
    @pytest.fixture
    def v2_without_v1_controllers(self, write_proc_files: ProcFilesWriter) -> None:
        # Linux 6.12+ built without CONFIG_MEMCG_V1 and CONFIG_CPUSETS_V1
        write_proc_files({
            "/proc/cgroups": (
                "#subsys_name\thierarchy\tnum_cgroups\tenabled\n"
                "cpu\t0\t100\t1\n"
                "cpuacct\t0\t100\t1\n"
                "blkio\t0\t100\t1\n"
                "pids\t0\t100\t1\n"
            ),
            "/proc/mounts": "cgroup2 /sys/fs/cgroup cgroup2 rw,nosuid,nodev,noexec 0 0\n",
            "/proc/1234/cgroup": f"0::/docker/{CONTAINER_ID}\n",
        })

    @pytest.fixture
    def v1_hybrid(self, write_proc_files: ProcFilesWriter) -> None:
        write_proc_files({
            "/proc/cgroups": (
                "#subsys_name\thierarchy\tnum_cgroups\tenabled\n"
                "cpuset\t3\t10\t1\n"
                "cpu\t4\t10\t1\n"
                "cpuacct\t4\t10\t1\n"
                "blkio\t5\t10\t1\n"
                "memory\t6\t10\t1\n"
                "pids\t7\t10\t1\n"
            ),
            "/proc/1234/cgroup": (
                "7:pids:/on-pids\n"
                "6:memory:/on-memory\n"
                "5:blkio:/on-blkio\n"
                "4:cpu,cpuacct:/on-cpuacct\n"
                "3:cpuset:/on-cpuset\n"
                "1:name=systemd:/on-systemd\n"
                "0::/on-unified\n"
            ),
        })

    @pytest.fixture
    def v1_without_memory(self, write_proc_files: ProcFilesWriter) -> None:
        write_proc_files({
            "/proc/cgroups": ("#subsys_name\thierarchy\tnum_cgroups\tenabled\ncpuacct\t4\t10\t1\n"),
            "/proc/1234/cgroup": "4:cpu,cpuacct:/on-cpuacct\n1:name=systemd:/on-systemd\n",
        })

    @pytest.mark.parametrize("controller", list(CgroupController))
    def test_v2_resolves_controllers_absent_from_proc_cgroups(
        self, v2_without_v1_controllers: None, controller: CgroupController
    ) -> None:
        assert get_cgroup_of_pid(controller, PID(1234)) == f"docker/{CONTAINER_ID}"

    @pytest.mark.parametrize("controller", list(CgroupController))
    def test_v2_path_is_under_the_unified_mount_point(
        self, v2_without_v1_controllers: None, controller: CgroupController
    ) -> None:
        resolved = get_cgroup_path_of_pid("2", controller, PID(1234))

        assert resolved == Path(f"/sys/fs/cgroup/docker/{CONTAINER_ID}")

    @pytest.mark.parametrize("controller", list(CgroupController))
    def test_v1_resolves_the_hierarchy_of_the_controller(
        self, v1_hybrid: None, controller: CgroupController
    ) -> None:
        assert get_cgroup_of_pid(controller, PID(1234)) == f"on-{controller.value}"

    def test_raises_when_no_hierarchy_has_the_controller(self, v1_without_memory: None) -> None:
        with pytest.raises(CgroupResolutionFailed):
            get_cgroup_of_pid(CgroupController.MEMORY, PID(1234))


class TestGetContainerCgroupPath:
    async def test_joins_mount_point_with_the_cgroup_of_the_main_process(self) -> None:
        with (
            patch(
                "ai.backend.common.cgroup.get_container_main_pid",
                AsyncMock(return_value=PID(1234)),
            ),
            patch(
                "ai.backend.common.cgroup.get_cgroup_mount_point",
                return_value=Path("/sys/fs/cgroup"),
            ),
            patch(
                "ai.backend.common.cgroup.get_cgroup_of_pid",
                return_value=f"machine.slice/libpod-{CONTAINER_ID}.scope",
            ),
        ):
            resolved = await get_container_cgroup_path(
                "2", CgroupController.MEMORY, ContainerId(CONTAINER_ID)
            )

        assert resolved == Path(f"/sys/fs/cgroup/machine.slice/libpod-{CONTAINER_ID}.scope")

    async def test_passes_the_controller_through_to_both_lookups(self) -> None:
        with (
            patch(
                "ai.backend.common.cgroup.get_container_main_pid",
                AsyncMock(return_value=PID(1234)),
            ),
            patch(
                "ai.backend.common.cgroup.get_cgroup_mount_point",
                return_value=Path("/sys/fs/cgroup"),
            ) as mount_point_mock,
            patch("ai.backend.common.cgroup.get_cgroup_of_pid", return_value="docker/x") as of_pid,
        ):
            await get_container_cgroup_path("1", CgroupController.BLKIO, ContainerId(CONTAINER_ID))

        mount_point_mock.assert_called_once_with("1", CgroupController.BLKIO)
        of_pid.assert_called_once_with(CgroupController.BLKIO, PID(1234))

    async def test_propagates_resolution_failure(self) -> None:
        with patch(
            "ai.backend.common.cgroup.get_container_main_pid",
            AsyncMock(side_effect=CgroupResolutionFailed("no running process")),
        ):
            with pytest.raises(CgroupResolutionFailed):
                await get_container_cgroup_path(
                    "2", CgroupController.MEMORY, ContainerId(CONTAINER_ID)
                )


class TestGetContainerPids:
    @pytest.mark.parametrize(
        ("version", "driver", "procs_filename"),
        [
            ("2", "systemd", "cgroup.procs"),
            ("2", "cgroupfs", "cgroup.procs"),
            ("1", "systemd", "tasks"),
            ("1", "cgroupfs", "tasks"),
        ],
    )
    async def test_reads_the_pid_list_of_the_resolved_cgroup(
        self,
        tmp_path: Path,
        version: Literal["1", "2"],
        driver: Literal["systemd", "cgroupfs"],
        procs_filename: str,
    ) -> None:
        (tmp_path / procs_filename).write_text("101\n202\n303\n")
        with (
            patch(
                "ai.backend.common.cgroup.get_docker_cgroup_version",
                AsyncMock(return_value=CgroupVersion(version, driver)),
            ),
            patch(
                "ai.backend.common.cgroup.get_container_cgroup_path",
                AsyncMock(return_value=tmp_path),
            ),
        ):
            pids = await get_container_pids(ContainerId(CONTAINER_ID))

        assert pids == [101, 202, 303]

    async def test_resolves_the_cgroup_with_the_pids_controller(self, tmp_path: Path) -> None:
        (tmp_path / "cgroup.procs").write_text("")
        with (
            patch(
                "ai.backend.common.cgroup.get_docker_cgroup_version",
                AsyncMock(return_value=CgroupVersion("2", "systemd")),
            ),
            patch(
                "ai.backend.common.cgroup.get_container_cgroup_path",
                AsyncMock(return_value=tmp_path),
            ) as cgroup_path_mock,
        ):
            await get_container_pids(ContainerId(CONTAINER_ID))

        cgroup_path_mock.assert_called_once_with(
            "2", CgroupController.PIDS, ContainerId(CONTAINER_ID)
        )

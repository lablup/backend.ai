"""Run ty as a checker of `pants check`.

CI and the documented local workflow run `ty check` directly; this backend keeps
`pants check` working with the same `[tool.ty]` configuration of `pyproject.toml`.
"""

from __future__ import annotations

import tomllib
from collections.abc import Iterable
from dataclasses import dataclass

from pants.backend.python.subsystems.setup import PythonSetup
from pants.backend.python.target_types import (
    InterpreterConstraintsField,
    PythonResolveField,
    PythonSourceField,
)
from pants.backend.python.util_rules import pex_from_targets
from pants.backend.python.util_rules.interpreter_constraints import InterpreterConstraints
from pants.backend.python.util_rules.partition import (
    _partition_by_interpreter_constraints_and_resolve,
)
from pants.backend.python.util_rules.pex import (
    PexRequest,
    VenvPexProcess,
    VenvPexRequest,
    create_pex,
    create_venv_pex,
)
from pants.backend.python.util_rules.pex_environment import PexEnvironment
from pants.backend.python.util_rules.pex_from_targets import RequirementsPexRequest
from pants.backend.python.util_rules.python_sources import (
    PythonSourceFilesRequest,
    prepare_python_sources,
)
from pants.core.goals.check import CheckRequest, CheckResult, CheckResults, CheckSubsystem
from pants.core.util_rules import config_files, external_tool
from pants.core.util_rules.config_files import ConfigFilesRequest, find_config_file
from pants.core.util_rules.external_tool import TemplatedExternalTool, download_external_tool
from pants.core.util_rules.source_files import SourceFilesRequest, determine_source_files
from pants.engine.collection import Collection
from pants.engine.fs import CreateDigest, Directory, MergeDigests
from pants.engine.internals.graph import resolve_coarsened_targets
from pants.engine.internals.native_engine import Digest
from pants.engine.internals.selectors import concurrently
from pants.engine.intrinsics import (
    create_digest,
    execute_process,
    get_digest_contents,
    merge_digests,
)
from pants.engine.platform import Platform
from pants.engine.process import Process, ProcessCacheScope, execute_process_or_raise
from pants.engine.rules import Rule, collect_rules, implicitly, rule
from pants.engine.target import CoarsenedTargets, CoarsenedTargetsRequest, FieldSet
from pants.engine.unions import UnionRule
from pants.option.option_types import ArgsListOption, SkipOption
from pants.util.logging import LogLevel
from pants.util.ordered_set import FrozenOrderedSet, OrderedSet
from pants.util.strutil import pluralize


class Ty(TemplatedExternalTool):
    options_scope = "ty"
    name = "ty"
    help = "The ty Python type checker (https://github.com/astral-sh/ty)."

    # Keep in step with the `typecheck` dependency group of pyproject.toml.
    default_version = "1.2.0"
    default_known_versions = [
        "1.2.0|linux_arm64 |54ff3bf523f798b4204606bd43ca31dccec21eddfa4b36a7da0c7caa8eb36c5f|14577689",
        "1.2.0|linux_x86_64|3be5556dde298328e670db4f4088618e8e1a5666acb67ba1c4f48c7c8ffcb6bf|15874564",
        "1.2.0|macos_arm64 |69872f78b5d4ec7c3dfe081108f03c1aeb3e53ca4f2a8c5225c2bc75d1eabf87|14787518",
        "1.2.0|macos_x86_64|25734908d4b673fc5ea3f838221cea272a604a1dc0aae8d5517a73b55bc67d26|15309579",
        "1.1.0|linux_arm64 |8e9a2c5d24f5b307cf147d27e395949b1763078963ccfda6184b6c53deb44dba|14464538",
        "1.1.0|linux_x86_64|8e509dbf97207fa1cf58641b7ab521e82d94c4577e64c2c2fab78001c5f85a70|15684431",
        "1.1.0|macos_arm64 |851da936d2215a7337607d92bff755d54f31064c1aabd14493b09f520b00306b|14816091",
        "1.1.0|macos_x86_64|ca55cda4d53fbc120570770d09533aca2bffe21a95f0ca4a0a6674fb09f08381|15142690",
        "1.0.0|linux_arm64 |ef31bd8c1835723344305e889fc05d233283a6bc379e70e406486687afe5fae2|14371168",
        "1.0.0|linux_x86_64|7a934359c6a7115f0e4ca2c3634b385ec1ef087ba6d7f07b84d2e6ab2240a884|15583375",
        "1.0.0|macos_arm64 |128f11704f9619b6db0521f8f848e88cdb0f17ad0d55b20351a0a8bbd54fbe8d|14649954",
        "1.0.0|macos_x86_64|59a992476f2b784d414023d8d2f6eaf05572c8d0a1d9b79857fb606566358851|15015523",
    ]
    default_url_template = (
        "https://github.com/astral-sh/ty/releases/download/{version}/ty-{platform}.tar.gz"
    )
    default_url_platform_mapping = {
        "linux_arm64": "aarch64-unknown-linux-musl",
        "linux_x86_64": "x86_64-unknown-linux-musl",
        "macos_arm64": "aarch64-apple-darwin",
        "macos_x86_64": "x86_64-apple-darwin",
    }

    skip = SkipOption("check")
    args = ArgsListOption(example="--output-format concise")

    def generate_exe(self, plat: Platform) -> str:
        return f"ty-{self.default_url_platform_mapping[plat.value]}/ty"

    def config_request(self) -> ConfigFilesRequest:
        return ConfigFilesRequest(
            discovery=True,
            check_existence=["ty.toml"],
            check_content={"pyproject.toml": b"[tool.ty"},
        )


@dataclass(frozen=True)
class TyFieldSet(FieldSet):
    required_fields = (PythonSourceField,)

    sources: PythonSourceField
    resolve: PythonResolveField
    interpreter_constraints: InterpreterConstraintsField


class TyRequest(CheckRequest):
    field_set_type = TyFieldSet
    tool_name = Ty.options_scope


@dataclass(frozen=True)
class TyPartition:
    field_sets: FrozenOrderedSet[TyFieldSet]
    root_targets: CoarsenedTargets
    resolve_description: str | None
    interpreter_constraints: InterpreterConstraints

    def description(self) -> str:
        ics = str(sorted(str(c) for c in self.interpreter_constraints))
        return f"{self.resolve_description}, {ics}" if self.resolve_description else ics


class TyPartitions(Collection[TyPartition]):
    pass


@rule(
    desc="Determine the ty partitions (resolves and interpreter constraints)", level=LogLevel.DEBUG
)
async def ty_determine_partitions(request: TyRequest, python_setup: PythonSetup) -> TyPartitions:
    by_resolve_and_ics = _partition_by_interpreter_constraints_and_resolve(
        request.field_sets, python_setup
    )
    coarsened_targets = await resolve_coarsened_targets(
        CoarsenedTargetsRequest(field_set.address for field_set in request.field_sets),
        **implicitly(),
    )
    coarsened_by_address = coarsened_targets.by_address()
    return TyPartitions(
        TyPartition(
            FrozenOrderedSet(field_sets),
            CoarsenedTargets(
                OrderedSet(coarsened_by_address[field_set.address] for field_set in field_sets)
            ),
            resolve if len(python_setup.resolves) > 1 else None,
            interpreter_constraints or InterpreterConstraints(python_setup.interpreter_constraints),
        )
        for (resolve, interpreter_constraints), field_sets in sorted(by_resolve_and_ics.items())
    )


async def _environment_roots(config_digest: Digest) -> list[str]:
    roots: list[str] = []
    for file in await get_digest_contents(config_digest):
        config = tomllib.loads(file.content.decode())
        if file.path == "pyproject.toml":
            config = config.get("tool", {}).get("ty", {})
        roots.extend(r for r in config.get("environment", {}).get("root", []) if r != ".")
    return roots


@rule(desc="Typecheck a partition with ty", level=LogLevel.DEBUG)
async def ty_typecheck_partition(
    partition: TyPartition,
    ty: Ty,
    platform: Platform,
    check_subsystem: CheckSubsystem,
    pex_environment: PexEnvironment,
) -> CheckResult:
    root_sources, transitive_sources, requirements_pex, config, tool = await concurrently(
        determine_source_files(SourceFilesRequest(fs.sources for fs in partition.field_sets)),
        prepare_python_sources(
            PythonSourceFilesRequest(partition.root_targets.closure()), **implicitly()
        ),
        create_pex(
            **implicitly(
                RequirementsPexRequest(
                    (fs.address for fs in partition.field_sets),
                    hardcoded_interpreter_constraints=partition.interpreter_constraints,
                )
            )
        ),
        find_config_file(ty.config_request()),
        download_external_tool(ty.get_request(platform)),
    )

    # ty reads the third-party packages from a venv given by `--python`. The venv lives in the
    # pex root of the named caches, outside the sandbox, as in the Pants pyright backend.
    complete_pex_env = pex_environment.in_workspace()
    requirements_venv_pex = await create_venv_pex(
        VenvPexRequest(
            PexRequest(
                output_filename="requirements_venv.pex",
                internal_only=True,
                pex_path=[requirements_pex],
                interpreter_constraints=partition.interpreter_constraints,
            ),
            complete_pex_env,
        ),
        **implicitly(),
    )
    # Materialize the venv on every run, since a cached no-op would skip creating it.
    await execute_process_or_raise(
        **implicitly(
            VenvPexProcess(
                requirements_venv_pex,
                description="Materialize the requirements venv for ty",
                argv=["-c", "''"],
                cache_scope=ProcessCacheScope.PER_SESSION,
            )
        )
    )
    venv_dir = complete_pex_env.pex_root / requirements_venv_pex.venv_rel_dir

    # ty fails when a directory of `[tool.ty.environment] root` is missing, and the sandbox
    # holds only the source roots of this partition.
    root_dirs = await create_digest(
        CreateDigest(Directory(path) for path in await _environment_roots(config.snapshot.digest))
    )
    input_digest = await merge_digests(
        MergeDigests([
            transitive_sources.source_files.snapshot.digest,
            config.snapshot.digest,
            tool.digest,
            root_dirs,
        ])
    )
    result = await execute_process(
        Process(
            argv=(
                tool.exe,
                "check",
                "--python",
                str(venv_dir),
                "--force-exclude",
                "--no-progress",
                "--color",
                "never",
                *ty.args,
                *root_sources.snapshot.files,
            ),
            input_digest=input_digest,
            description=f"Run ty on {pluralize(len(root_sources.snapshot.files), 'file')}.",
            level=LogLevel.DEBUG,
            cache_scope=check_subsystem.default_process_cache_scope,
        ),
        **implicitly(),
    )
    return CheckResult.from_fallible_process_result(
        result, partition_description=partition.description()
    )


@rule(desc="Typecheck using ty", level=LogLevel.DEBUG)
async def ty_typecheck(request: TyRequest, ty: Ty) -> CheckResults:
    if ty.skip:
        return CheckResults([], checker_name=request.tool_name)
    partitions = await ty_determine_partitions(request, **implicitly())
    results = await concurrently(
        ty_typecheck_partition(partition, **implicitly()) for partition in partitions
    )
    return CheckResults(results, checker_name=request.tool_name)


def rules() -> Iterable[Rule | UnionRule]:
    return (
        *collect_rules(),
        *config_files.rules(),
        *external_tool.rules(),
        *pex_from_targets.rules(),
        UnionRule(CheckRequest, TyRequest),
    )

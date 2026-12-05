from __future__ import annotations

import copy
import logging
import urllib.parse
from collections.abc import AsyncIterator, Mapping
from typing import Any, cast, override

import aiohttp
import aiohttp.client_exceptions
import aiotools
import yarl

from ai.backend.common.docker import ImageRef, arch_name_aliases
from ai.backend.common.docker import login as registry_login
from ai.backend.common.exception import ErrorDomain, ErrorOperation, PassthroughError
from ai.backend.common.json import read_json
from ai.backend.logging.structured import StructuredLogger
from ai.backend.manager.exceptions import (
    ContainerRegistryProjectEmpty,
    ScanImageError,
    ScanTagError,
)

from .base import (
    BaseContainerRegistry,
    concurrency_sema,
    progress_reporter,
)

log = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]


class HarborRegistry_v1(BaseContainerRegistry):
    @override
    async def fetch_repositories(
        self,
        sess: aiohttp.ClientSession,
    ) -> AsyncIterator[str]:
        if not self.registry_info.project:
            raise ContainerRegistryProjectEmpty(self.registry_info.type, self.registry_info.project)  # ty: ignore[invalid-argument-type]

        api_url = self.registry_url / "api"

        rqst_args: dict[str, Any] = {}
        if self.credentials:
            rqst_args["auth"] = aiohttp.BasicAuth(
                self.credentials["username"],
                self.credentials["password"],
            )
        project_list_url: yarl.URL | None
        project_list_url = (api_url / "projects").with_query(
            {"page_size": "30"},
        )
        project_ids = []
        while project_list_url is not None:
            async with sess.get(project_list_url, allow_redirects=False, **rqst_args) as resp:
                projects = await resp.json()
                for item in projects:
                    if item["name"] == self.registry_info.project:
                        project_ids.append(item["project_id"])
                project_list_url = None
                next_page_link = resp.links.get("next")
                if next_page_link:
                    next_page_url = cast(yarl.URL, next_page_link["url"])
                    project_list_url = self.registry_url.with_path(next_page_url.path).with_query(
                        next_page_url.query
                    )
        if not project_ids:
            log.warning("registry project not given", registry_name=self.registry_name)
            return
        repo_list_url: yarl.URL | None
        for project_id in project_ids:
            repo_list_url = (api_url / "repositories").with_query(
                {"project_id": project_id, "page_size": "30"},
            )
            while repo_list_url is not None:
                async with sess.get(repo_list_url, allow_redirects=False, **rqst_args) as resp:
                    items = await resp.json()
                    repos = [item["name"] for item in items]
                    for item in repos:
                        yield item
                    repo_list_url = None
                    next_page_link = resp.links.get("next")
                    if next_page_link:
                        next_page_url = cast(yarl.URL, next_page_link["url"])
                        repo_list_url = self.registry_url.with_path(next_page_url.path).with_query(
                            next_page_url.query
                        )

    @override
    async def _scan_tag(
        self,
        sess: aiohttp.ClientSession,
        rqst_args: dict[str, Any],
        image: str,
        tag: str,
    ) -> None:
        async with concurrency_sema.get():
            async with sess.get(
                self.registry_url / f"v2/{image}/manifests/{tag}", **rqst_args
            ) as resp:
                if resp.status == 404:
                    # ignore missing tags
                    # (may occur after deleting an image from the docker hub)
                    return
                resp.raise_for_status()
                data = await resp.json()

                config_digest = data["config"]["digest"]
                size_bytes = sum(layer["size"] for layer in data["layers"]) + data["config"]["size"]
                async with sess.get(
                    self.registry_url / f"v2/{image}/blobs/{config_digest}", **rqst_args
                ) as resp:
                    resp.raise_for_status()
                    data = await read_json(resp)
                    architecture = arch_name_aliases.get(data["architecture"], data["architecture"])
                    labels = {}

                    # we should favor `config` instead of `container_config` since `config` can contain additional datas
                    # set when commiting image via `--change` flag
                    if _config_labels := (data.get("config") or {}).get("Labels"):
                        labels = _config_labels
                    elif _container_config_labels := (data.get("container_config") or {}).get(
                        "Labels"
                    ):
                        labels = _container_config_labels

                    if not labels:
                        log.trace(
                            "image has no metadata labels, treating as vanilla image",
                            image_name=image,
                            image_tag=tag,
                            architecture=architecture,
                        )
                        labels = {}
                    manifest = {
                        architecture: {
                            "size": size_bytes,
                            "labels": labels,
                            "digest": config_digest,
                        },
                    }
        await self._read_manifest(image, tag, manifest)


class HarborRegistry_v2(BaseContainerRegistry):
    async def untag(
        self,
        image: ImageRef,
    ) -> None:
        project = image.project
        if not project:
            raise ContainerRegistryProjectEmpty(self.registry_info.type, project)  # ty: ignore[invalid-argument-type]

        # Harbor takes the repository as a single path segment with its slashes encoded twice:
        # once here, and once more when yarl encodes the percent sign.
        repository = urllib.parse.quote(image.name, safe="")
        artifact_url = (
            self.registry_url
            / "api"
            / "v2.0"
            / "projects"
            / project
            / "repositories"
            / repository
            / "artifacts"
            / image.tag
        )
        username = self.registry_info.username
        if username is not None:
            self.credentials["username"] = username
        password = self.registry_info.password
        if password is not None:
            self.credentials["password"] = password

        async with self.prepare_client_session() as (_url, sess):
            rqst_args: dict[str, Any] = {}
            if self.credentials:
                rqst_args["auth"] = aiohttp.BasicAuth(
                    self.credentials["username"],
                    self.credentials["password"],
                )

            async with sess.delete(artifact_url, allow_redirects=False, **rqst_args) as resp:
                try:
                    resp.raise_for_status()
                except aiohttp.ClientResponseError as e:
                    if (
                        e.status != 404
                    ):  #  404 means image is already removed from harbor so we can just safely ignore the exception
                        raise PassthroughError.from_http_status(
                            e.status,
                            domain=ErrorDomain.CONTAINER_REGISTRY,
                            operation=ErrorOperation.HARD_DELETE,
                            error_message=f"Failed to untag {image}: {e.message}",
                        ) from e

    @override
    async def fetch_repositories(
        self,
        sess: aiohttp.ClientSession,
    ) -> AsyncIterator[str]:
        if not self.registry_info.project:
            raise ContainerRegistryProjectEmpty(self.registry_info.type, self.registry_info.project)  # ty: ignore[invalid-argument-type]

        api_url = self.registry_url / "api" / "v2.0"

        rqst_args: dict[str, Any] = {}
        if self.credentials:
            rqst_args["auth"] = aiohttp.BasicAuth(
                self.credentials["username"],
                self.credentials["password"],
            )

        repo_list_url: yarl.URL | None
        repo_list_url = (
            api_url / "projects" / self.registry_info.project / "repositories"
        ).with_query(
            {"page_size": "30"},
        )
        while repo_list_url is not None:
            async with sess.get(repo_list_url, allow_redirects=False, **rqst_args) as resp:
                items = await resp.json()
                if isinstance(items, dict) and (errors := items.get("errors", [])):
                    code = errors[0].get("code")
                    message = errors[0].get("message")
                    raise PassthroughError.from_http_status(
                        resp.status,
                        domain=ErrorDomain.CONTAINER_REGISTRY,
                        operation=ErrorOperation.UPDATE,
                        error_message=f"failed to fetch repositories in project "
                        f"{self.registry_info.project} (code={code}): {message}",
                    )
                repos = [item["name"] for item in items]
                for item in repos:
                    yield item
                repo_list_url = None
                next_page_link = resp.links.get("next")
                if next_page_link:
                    next_page_url = cast(yarl.URL, next_page_link["url"])
                    repo_list_url = self.registry_url.with_path(next_page_url.path).with_query(
                        next_page_url.query
                    )

    @override
    async def _scan_image(
        self,
        sess: aiohttp.ClientSession,
        image: str,
    ) -> None:
        api_url = self.registry_url / "api" / "v2.0"
        rqst_args = await registry_login(
            sess,
            self.registry_url,
            self.credentials,
            f"repository:{image}:pull",
        )
        if self.credentials:
            rqst_args["auth"] = aiohttp.BasicAuth(
                self.credentials["username"],
                self.credentials["password"],
            )
        project, _, repository = image.partition("/")
        project, repository = [urllib.parse.urlencode({"": x})[1:] for x in [project, repository]]

        try:
            async with aiotools.TaskGroup() as tg:
                artifact_url: yarl.URL | None = (
                    api_url / "projects" / project / "repositories" / repository / "artifacts"
                ).with_query(
                    {"page_size": "30"},
                )
                while artifact_url is not None:
                    async with sess.get(artifact_url, allow_redirects=False, **rqst_args) as resp:
                        resp.raise_for_status()
                        body = await resp.json()
                        for image_info in body:
                            skip_reason: str | None = None
                            tag = image_info["digest"]
                            try:
                                if not image_info["tags"] or len(image_info["tags"]) == 0:
                                    skip_reason = "no tag"
                                    continue
                                tags = [item["name"] for item in image_info["tags"]]

                                for tag in tags:
                                    match image_info["manifest_media_type"]:
                                        case self.MEDIA_TYPE_OCI_INDEX:
                                            await self._process_oci_index(
                                                tg, sess, rqst_args, image, tag, image_info
                                            )
                                        case self.MEDIA_TYPE_OCI_MANIFEST:
                                            await self._process_oci_manifest(
                                                tg,
                                                sess,
                                                rqst_args,
                                                image,
                                                tag,
                                                image_info,
                                            )
                                        case self.MEDIA_TYPE_DOCKER_MANIFEST_LIST:
                                            await self._process_docker_v2_multiplatform_image(
                                                tg, sess, rqst_args, image, tag, image_info
                                            )
                                        case self.MEDIA_TYPE_DOCKER_MANIFEST:
                                            await self._process_docker_v2_image(
                                                tg, sess, rqst_args, image, tag, image_info
                                            )
                                        case _ as media_type:
                                            raise RuntimeError(
                                                f"Unsupported artifact media-type: {media_type}"
                                            )
                            finally:
                                if skip_reason:  # ty: ignore[redundant-condition]
                                    log.trace(
                                        "image skipped",
                                        image_name=image,
                                        image_tag=tag,
                                        skip_reason=skip_reason,
                                    )
                        artifact_url = None
                        next_page_link = resp.links.get("next")
                        if next_page_link:
                            next_page_url = cast(yarl.URL, next_page_link["url"])
                            artifact_url = self.registry_url.with_path(
                                next_page_url.path
                            ).with_query(next_page_url.query)
        except aiotools.TaskGroupError as e:
            raise ScanImageError(
                f"Image scan failed, Details: {cast(ExceptionGroup, e).exceptions}"
            ) from e

    @override
    async def _scan_tag(
        self,
        sess: aiohttp.ClientSession,
        rqst_args: dict[str, Any],
        image: str,
        tag: str,
    ) -> None:
        project, _, repository = image.partition("/")
        project, repository, tag = [
            urllib.parse.urlencode({"": x})[1:] for x in [project, repository, tag]
        ]
        api_url = self.registry_url / "api" / "v2.0"
        async with sess.get(
            api_url / "projects" / project / "repositories" / repository / "artifacts" / tag,
            **rqst_args,
        ) as resp:
            if resp.status == 404:
                # ignore missing tags
                # (may occur after deleting an image from the docker hub)
                return
            resp.raise_for_status()
            resp_json = await resp.json()

            try:
                async with aiotools.TaskGroup() as tg:
                    match resp_json["manifest_media_type"]:
                        case self.MEDIA_TYPE_OCI_INDEX:
                            await self._process_oci_index(
                                tg, sess, rqst_args, image, tag, resp_json
                            )
                        case self.MEDIA_TYPE_OCI_MANIFEST:
                            await self._process_oci_manifest(
                                tg,
                                sess,
                                rqst_args,
                                image,
                                tag,
                                resp_json,
                            )
                        case self.MEDIA_TYPE_DOCKER_MANIFEST_LIST:
                            await self._process_docker_v2_multiplatform_image(
                                tg, sess, rqst_args, image, tag, resp_json
                            )
                        case self.MEDIA_TYPE_DOCKER_MANIFEST:
                            await self._process_docker_v2_image(
                                tg, sess, rqst_args, image, tag, resp_json
                            )
                        case _ as media_type:
                            raise RuntimeError(f"Unsupported artifact media-type: {media_type}")
            except aiotools.TaskGroupError as e:
                raise ScanTagError(
                    f"Tag scan failed, Details: {cast(ExceptionGroup, e).exceptions}"
                ) from e

    @override
    async def _process_oci_index(  # ty: ignore[lost-keyword-for-regular-parameter]
        self,
        tg: aiotools.TaskGroup,
        sess: aiohttp.ClientSession,
        rqst_args: dict[str, Any],
        image: str,
        tag: str,
        image_info: Mapping[str, Any],
    ) -> None:
        rqst_args = copy.deepcopy(rqst_args)
        rqst_args["headers"] = rqst_args.get("headers") or {}
        rqst_args["headers"].update({
            "Accept": ", ".join([self.MEDIA_TYPE_OCI_INDEX, self.MEDIA_TYPE_OCI_MANIFEST])
        })

        digests: list[tuple[str, str]] = []
        for reference in image_info["references"]:
            if (
                reference["platform"]["os"] == "unknown"
                or reference["platform"]["architecture"] == "unknown"
            ):
                continue
            digests.append((reference["child_digest"], reference["platform"]["architecture"]))
        if (reporter := progress_reporter.get()) is not None:
            reporter.total_progress += len(digests)

        for digest, architecture in digests:
            tg.create_task(
                self._harbor_scan_tag_per_arch(
                    sess,
                    rqst_args,
                    image,
                    digest=digest,
                    tag=tag,
                    architecture=architecture,
                )
            )

    @override
    async def _process_oci_manifest(  # ty: ignore[lost-keyword-for-regular-parameter]
        self,
        tg: aiotools.TaskGroup,
        sess: aiohttp.ClientSession,
        rqst_args: dict[str, Any],
        image: str,
        tag: str,
        image_info: Mapping[str, Any],
    ) -> None:
        rqst_args = copy.deepcopy(rqst_args)
        rqst_args["headers"] = rqst_args.get("headers") or {}
        rqst_args["headers"].update({"Accept": self.MEDIA_TYPE_OCI_MANIFEST})

        if (reporter := progress_reporter.get()) is not None:
            reporter.total_progress += 1

        async with concurrency_sema.get():
            async with sess.get(
                self.registry_url / f"v2/{image}/manifests/{tag}", **rqst_args
            ) as resp:
                resp.raise_for_status()
                manifest_data = await resp.json()

            config_digest = manifest_data["config"]["digest"]
            size_bytes = (
                sum(layer["size"] for layer in manifest_data["layers"])
                + manifest_data["config"]["size"]
            )

            async with sess.get(
                self.registry_url / f"v2/{image}/blobs/{config_digest}", **rqst_args
            ) as resp:
                resp.raise_for_status()
                config_data = await read_json(resp)

        labels = {}
        if _config_labels := (config_data.get("config") or {}).get("Labels"):
            labels = _config_labels
        elif _container_config_labels := (config_data.get("container_config") or {}).get("Labels"):
            labels = _container_config_labels

        if not labels:
            log.trace(
                "image has no metadata labels, treating as vanilla image",
                image_name=image,
                image_tag=tag,
            )
            labels = {}

        architecture = config_data.get("architecture")
        if architecture:
            architecture = arch_name_aliases.get(architecture, architecture)
        elif tag.endswith(("-arm64", "-aarch64")):
            architecture = "aarch64"
        else:
            architecture = "x86_64"

        manifests = {
            architecture: {
                "size": size_bytes,
                "labels": labels,
                "digest": config_digest,
            }
        }
        await self._read_manifest(image, tag, manifests)

    @override
    async def _process_docker_v2_multiplatform_image(  # ty: ignore[lost-keyword-for-regular-parameter]
        self,
        tg: aiotools.TaskGroup,
        sess: aiohttp.ClientSession,
        rqst_args: dict[str, Any],
        image: str,
        tag: str,
        image_info: Mapping[str, Any],
    ) -> None:
        rqst_args = copy.deepcopy(rqst_args)
        rqst_args["headers"] = rqst_args.get("headers") or {}
        rqst_args["headers"].update({"Accept": self.MEDIA_TYPE_DOCKER_MANIFEST_LIST})

        digests: list[tuple[str, str]] = []
        for reference in image_info["references"]:
            if (
                reference["platform"]["os"] == "unknown"
                or reference["platform"]["architecture"] == "unknown"
            ):
                continue
            digests.append((reference["child_digest"], reference["platform"]["architecture"]))
        if (reporter := progress_reporter.get()) is not None:
            reporter.total_progress += len(digests)

        for digest, architecture in digests:
            tg.create_task(
                self._harbor_scan_tag_per_arch(
                    sess,
                    rqst_args,
                    image,
                    digest=digest,
                    tag=tag,
                    architecture=architecture,
                )
            )

    @override
    async def _process_docker_v2_image(  # ty: ignore[lost-keyword-for-regular-parameter]
        self,
        tg: aiotools.TaskGroup,
        sess: aiohttp.ClientSession,
        rqst_args: dict[str, Any],
        image: str,
        tag: str,
        image_info: Mapping[str, Any],
    ) -> None:
        rqst_args = copy.deepcopy(rqst_args)
        rqst_args["headers"] = rqst_args.get("headers") or {}
        rqst_args["headers"].update({"Accept": self.MEDIA_TYPE_DOCKER_MANIFEST})

        if (reporter := progress_reporter.get()) is not None:
            reporter.total_progress += 1
        tg.create_task(
            self._harbor_scan_tag_single_arch(
                sess,
                rqst_args,
                image,
                tag=tag,
            )
        )

    async def _harbor_scan_tag_per_arch(
        self,
        sess: aiohttp.ClientSession,
        rqst_args: dict[str, Any],
        image: str,
        *,
        digest: str,
        tag: str,
        architecture: str,
    ) -> None:
        """
        Scan 'image:tag' when there are explicitly known values of digest and architecture.
        """
        manifests = {}
        async with concurrency_sema.get():
            async with sess.get(
                self.registry_url / f"v2/{image}/manifests/{digest}", **rqst_args
            ) as resp:
                if resp.status == 404:
                    # ignore missing tags
                    # (may occur after deleting an image from the docker hub)
                    return
                resp.raise_for_status()
                top_manifest = await resp.json()
            architecture = arch_name_aliases.get(architecture, architecture)
            config_digest = top_manifest["config"]["digest"]
            size_bytes = (
                sum(layer["size"] for layer in top_manifest["layers"])
                + top_manifest["config"]["size"]
            )
            async with sess.get(
                self.registry_url / f"v2/{image}/blobs/{config_digest}", **rqst_args
            ) as resp:
                resp.raise_for_status()
                data = await read_json(resp)
            labels = {}
            if _config_labels := (data.get("config") or {}).get("Labels"):
                labels = _config_labels
            elif _container_config_labels := (data.get("container_config") or {}).get("Labels"):
                labels = _container_config_labels

            if not labels:
                log.trace(
                    "image has no metadata labels, treating as vanilla image",
                    image_name=image,
                    image_tag=tag,
                    architecture=architecture,
                )
                labels = {}

            manifests[architecture] = {
                "size": size_bytes,
                "labels": labels,
                "digest": config_digest,
            }
            await self._read_manifest(image, tag, manifests)

    async def _harbor_scan_tag_single_arch(
        self,
        sess: aiohttp.ClientSession,
        rqst_args: dict[str, Any],
        image: str,
        tag: str,
    ) -> None:
        """
        Scan 'image:tag' which has been pushed as a single architecture tag.
        In this case, Harbor does not provide explicit methods to determine the architecture.
        We infer the architecture from the tag naming patterns ("-arm64" for instance).
        """
        manifests = {}
        async with concurrency_sema.get():
            # Harbor does not provide architecture information for a single-arch tag reference.
            # We heuristically detect the architecture using the tag name pattern.
            if tag.endswith(("-arm64", "-aarch64")):
                architecture = "aarch64"
            else:
                architecture = "x86_64"
            async with sess.get(
                self.registry_url / f"v2/{image}/manifests/{tag}", **rqst_args
            ) as resp:
                data = await resp.json()
                config_digest = data["config"]["digest"]
                size_bytes = sum(layer["size"] for layer in data["layers"]) + data["config"]["size"]
            async with sess.get(
                self.registry_url / f"v2/{image}/blobs/{config_digest}", **rqst_args
            ) as resp:
                resp.raise_for_status()
                data = await read_json(resp)
            labels = {}
            if _config_labels := (data.get("config") or {}).get("Labels"):
                labels = _config_labels
            elif _container_config_labels := (data.get("container_config") or {}).get("Labels"):
                labels = _container_config_labels

            if not labels:
                log.trace(
                    "image has no metadata labels, treating as vanilla image",
                    image_name=image,
                    image_tag=tag,
                    architecture=architecture,
                )
                labels = {}
            manifests[architecture] = {
                "size": size_bytes,
                "labels": labels,
                "digest": config_digest,
            }
            await self._read_manifest(image, tag, manifests)

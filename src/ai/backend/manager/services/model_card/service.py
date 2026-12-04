import logging
from uuid import UUID

from ruamel.yaml import YAML

from ai.backend.common.config import ModelDefinition
from ai.backend.common.data.entity.model_card import ModelCardID
from ai.backend.common.exception import BackendAIError
from ai.backend.common.types import VFolderID
from ai.backend.logging.structured import StructuredLogger
from ai.backend.manager.actions.v2.bulk.result import (
    PartialBulkEntityResult,
    PartialBulkResult,
)
from ai.backend.manager.clients.storage_proxy.session_manager import StorageSessionManager
from ai.backend.manager.data.model_card.types import (
    ModelCardData,
    ResourceRequirementEntry,
    VFolderScanData,
)
from ai.backend.manager.errors.resource import ModelCardNotFound
from ai.backend.manager.errors.storage import ModelCardParseError
from ai.backend.manager.models.model_card.purgers import ModelCardPurger
from ai.backend.manager.models.model_card.upserters import ModelCardScanUpserter
from ai.backend.manager.repositories.model_card.repository import ModelCardRepository
from ai.backend.manager.services.model_card.actions.delete import (
    DeleteModelCardAction,
    DeleteModelCardActionResult,
)
from ai.backend.manager.services.model_card.actions.partial_bulk_purge_model_cards import (
    PartialBulkPurgeModelCardsAction,
)
from ai.backend.manager.services.model_card.actions.partial_bulk_update_model_cards import (
    PartialBulkUpdateModelCardsAction,
)
from ai.backend.manager.services.model_card.actions.scan import (
    ScanProjectModelCardsAction,
    ScanProjectModelCardsActionResult,
)
from ai.backend.manager.services.model_card.actions.update import (
    UpdateModelCardAction,
    UpdateModelCardActionResult,
)

log = StructuredLogger(logging.getLogger(__spec__.name))  # ty: ignore[missing-union-attribute]


def _is_unmanaged(path: str | None) -> bool:
    return bool(path)


class ModelCardService:
    _repository: ModelCardRepository
    _storage_manager: StorageSessionManager

    def __init__(
        self,
        repository: ModelCardRepository,
        storage_manager: StorageSessionManager,
    ) -> None:
        self._repository = repository
        self._storage_manager = storage_manager

    async def update(self, action: UpdateModelCardAction) -> UpdateModelCardActionResult:
        data = await self._repository.update(action.updater)
        return UpdateModelCardActionResult(model_card=data)

    async def delete(self, action: DeleteModelCardAction) -> DeleteModelCardActionResult:
        deleted_id = await self._repository.delete(action.purger, action.options)
        return DeleteModelCardActionResult(id=deleted_id)

    async def partial_bulk_update(
        self, action: PartialBulkUpdateModelCardsAction
    ) -> PartialBulkResult[ModelCardData]:
        items: list[PartialBulkEntityResult[ModelCardData]] = []
        for updater in action.updaters:
            try:
                data = await self._repository.update(updater)
            except BackendAIError as e:
                items.append(PartialBulkEntityResult[ModelCardData].failed(updater.card_id, e))
                continue
            items.append(
                PartialBulkEntityResult[ModelCardData].succeeded(
                    updater.card_id, data, description="updated"
                )
            )
        return PartialBulkResult(items=items)

    async def partial_bulk_purge(
        self, action: PartialBulkPurgeModelCardsAction
    ) -> PartialBulkResult[ModelCardData]:
        purgers = [ModelCardPurger(card_id=card_id) for card_id in action.ids]
        data = await self._repository.bulk_delete(purgers, action.options)
        purged = {ModelCardID(card.id): card for card in data.successes}
        errors = {ModelCardID(failure.card_id): failure.error for failure in data.failures}
        return PartialBulkResult(
            items=[
                PartialBulkEntityResult[ModelCardData].succeeded(
                    card_id, purged[card_id], description="purged"
                )
                if card_id in purged
                else PartialBulkEntityResult[ModelCardData].failed(
                    card_id, errors.get(card_id, ModelCardNotFound())
                )
                for card_id in action.ids
            ]
        )

    async def scan(self, action: ScanProjectModelCardsAction) -> ScanProjectModelCardsActionResult:
        vfolders = await self._repository.get_scan_target_vfolders(action.project_id)
        if not vfolders:
            return ScanProjectModelCardsActionResult(created_count=0, updated_count=0, errors=[])

        specs: list[ModelCardScanUpserter] = []
        errors: list[str] = []
        seen_names: dict[str, VFolderScanData] = {}

        for vf in vfolders:
            try:
                spec = await self._scan_vfolder(vf, action.requester_id)
                if spec is None:
                    continue
                if spec.name in seen_names:
                    prev = seen_names[spec.name]
                    errors.append(
                        f"vfolder '{vf.name}' ({vf.id}): duplicate model name "
                        f"'{spec.name}' already seen from vfolder '{prev.name}' ({prev.id})"
                    )
                    continue
                seen_names[spec.name] = vf
                specs.append(spec)
            except Exception as e:
                errors.append(f"vfolder '{vf.name}' ({vf.id}): {e}")

        if not specs:
            return ScanProjectModelCardsActionResult(
                created_count=0, updated_count=0, errors=errors
            )

        domain = vfolders[0].domain_name
        existing_names = await self._repository.get_existing_card_names(action.project_id, domain)
        created, updated = await self._repository.bulk_upsert_scan(specs, existing_names)
        return ScanProjectModelCardsActionResult(
            created_count=created, updated_count=updated, errors=errors
        )

    async def _scan_vfolder(
        self, vf: VFolderScanData, requester_id: UUID
    ) -> ModelCardScanUpserter | None:
        vfolder_id = VFolderID(vf.quota_scope_id, vf.id)
        proxy_name, volume_name = StorageSessionManager.get_proxy_and_volume(
            vf.host, _is_unmanaged(vf.unmanaged_path)
        )
        manager_client = self._storage_manager.get_manager_facing_client(proxy_name)

        result = await manager_client.list_files(volume_name, str(vfolder_id), ".")
        vfolder_files = result["items"]

        model_def_filename: str | None = None
        readme_idx: int | None = None
        for idx, item in enumerate(vfolder_files):
            if item["name"] in ("model-definition.yml", "model-definition.yaml"):
                if model_def_filename is None:
                    model_def_filename = item["name"]
            if item["name"].lower().startswith("readme."):
                readme_idx = idx

        if model_def_filename is None:
            return None

        raw_bytes = await manager_client.fetch_file_content(
            volume_name, str(vfolder_id), f"./{model_def_filename}"
        )
        yaml = YAML()
        try:
            parsed = yaml.load(raw_bytes.decode("utf-8"))
        except Exception as e:
            raise ModelCardParseError(extra_msg=f"invalid YAML in {model_def_filename}: {e}") from e

        model_def = ModelDefinition.model_validate(parsed)
        if not model_def.models:
            raise ModelCardParseError(extra_msg=f"no models defined in {model_def_filename}")

        first_model = model_def.models[0]
        metadata = first_model.metadata
        name = first_model.name

        readme: str | None = None
        if readme_idx is not None:
            readme_filename = vfolder_files[readme_idx]["name"]
            try:
                readme_bytes = await manager_client.fetch_file_content(
                    volume_name, str(vfolder_id), f"./{readme_filename}"
                )
                readme = readme_bytes.decode("utf-8")
            except Exception:
                log.warning("model card readme fetch failed", vfolder_id=vf.id, exc_info=True)

        min_resource: list[ResourceRequirementEntry] = []
        if metadata and metadata.min_resource:
            min_resource = [
                ResourceRequirementEntry(slot_name=k, min_quantity=str(v))
                for k, v in metadata.min_resource.items()
            ]

        return ModelCardScanUpserter(
            name=name,
            vfolder_id=vf.id,
            domain=vf.domain_name,
            project_id=vf.project_id,
            creator_id=requester_id,
            author=metadata.author if metadata else None,
            title=metadata.title if metadata else None,
            model_version=str(metadata.version)
            if metadata and metadata.version is not None
            else None,
            description=metadata.description if metadata else None,
            task=metadata.task if metadata else None,
            category=metadata.category if metadata else None,
            architecture=metadata.architecture if metadata else None,
            framework=metadata.framework or [] if metadata else [],
            label=metadata.label or [] if metadata else [],
            license=metadata.license if metadata else None,
            min_resource=min_resource,
            readme=readme,
            access_level="internal",
        )

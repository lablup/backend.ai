// Removals decided deliberately. graphql-inspector reports every removal as BREAKING,
// so an element taken out on purpose needs an entry here naming why it went.
// Drop an entry once the removal is on main: the base schema no longer carries the
// element, so the change stops being reported.
// Every `usedBy` element the `usage` rename took out shares one reason.
const USAGE_RENAME =
  "The `usedBy` search input became `usage`, which splits the relation into `usedBy` and `uses` so a condition says which side uses which. It was added in this same unreleased cycle and went out in no release tag.";
// Both service catalog endpoint elements share one reason.
const SERVICE_CATALOG_ENDPOINTS =
  "A service catalog node carries only the values of the `service_catalog` table. The endpoints will return in a follow-up as a connection on the node, searched within that service catalog. The web UI does not read them.";

const ACCEPTED_REMOVALS = {
  "AccessTokenFilter.token":
    "The token value is the credential itself, so no search condition may take it: a partial match narrows the value one character at a time even when the response never carries it.",
  "AdminRegisterSSHKeypairInput.sshPrivateKey":
    "The server keeps no SSH private key a client sends: registering takes only the public key and leaves the stored private key as it is.",
  "DeploymentUsedBy": USAGE_RENAME,
  "ModelCardUsedBy": USAGE_RENAME,
  "RoleUsedBy": USAGE_RENAME,
  "Query.adminDeployments.usedBy": USAGE_RENAME,
  "Query.projectDeployments.usedBy": USAGE_RENAME,
  "Query.scopedDeployments.usedBy": USAGE_RENAME,
  "Query.myDeployments.usedBy": USAGE_RENAME,
  "Query.adminImagesV2.usedBy": USAGE_RENAME,
  "Query.scopedImagesV2.usedBy": USAGE_RENAME,
  "Query.adminSessionsV2.usedBy": USAGE_RENAME,
  "Query.projectSessionsV2.usedBy": USAGE_RENAME,
  "Query.scopedSessionsV2.usedBy": USAGE_RENAME,
  "Query.adminRoles.usedBy": USAGE_RENAME,
  "Query.myRolesV2.usedBy": USAGE_RENAME,
  "Query.projectRoles.usedBy": USAGE_RENAME,
  "Query.runtimeVariants.usedBy": USAGE_RENAME,
  "Query.deploymentRevisionPresets.usedBy": USAGE_RENAME,
  "Query.adminModelCardsV2.usedBy": USAGE_RENAME,
  "Query.projectModelCardsV2.usedBy": USAGE_RENAME,
  "Query.scopedModelCardsV2.usedBy": USAGE_RENAME,
  "Query.adminVfoldersV2.usedBy": USAGE_RENAME,
  "Query.projectVfolders.usedBy": USAGE_RENAME,
  "Query.scopedVFoldersV2.usedBy": USAGE_RENAME,
  "Query.myVfolders.usedBy": USAGE_RENAME,
  "SessionUsedBy.agent": USAGE_RENAME,
  "SessionUsedBy.resourceGroup": USAGE_RENAME,
  "ServiceCatalogEndpoint": SERVICE_CATALOG_ENDPOINTS,
  "ServiceCatalog.endpoints": SERVICE_CATALOG_ENDPOINTS,
  "ScalingGroupNode.wsproxy_api_token":
    "The token is the App Proxy API credential, and every domain member could read it through `domain_nodes { scaling_groups }`. Superadmins still read it on `ScalingGroup`.",
};

// Type changes decided deliberately, keyed and dropped the same way as ACCEPTED_REMOVALS.
const ENTITY_SHARE_FILTER_RETYPE =
  "The old type failed DTO validation for every value, so no client could use the field.";
const NULLABLE_MUTATION_PAYLOAD =
  "The payload became nullable so a failed mutation leaves the other fields of the response. It was added in this same unreleased cycle and went out in no release tag.";

const SPEC_INTERFACE_TO_OBJECT =
  "The interface had no implementor in the schema, so no client could spread a fragment on it; `spec { channelType }` and `strategySpec { strategy }` still work on the object, which now carries the concrete spec as a oneOf-shaped field.";

const ACCEPTED_TYPE_CHANGES = {
  "DeploymentStrategySpec": SPEC_INTERFACE_TO_OBJECT,
  "NotificationChannelSpec": SPEC_INTERFACE_TO_OBJECT,
  "EntityShareFilter.status": ENTITY_SHARE_FILTER_RETYPE,
  "EntityShareFilter.recipientEntityId": ENTITY_SHARE_FILTER_RETYPE,
  "EntityShareFilter.recipientEmail": ENTITY_SHARE_FILTER_RETYPE,
  "Mutation.purgeSessionGroup": NULLABLE_MUTATION_PAYLOAD,
  "ModelRevision.imageId":
    "The image row can be deleted while its revisions remain, so imageId is null for those revisions. image and imageV2 return null in that case.",
  "Query.myAppConfigs":
    "The list became nullable so a failed read, such as a 401 before login, leaves the other fields of the response. The field is null only where the whole response was null before.",
};

const TYPE_CHANGES = [
  "INPUT_FIELD_TYPE_CHANGED",
  "FIELD_TYPE_CHANGED",
  "TYPE_KIND_CHANGED",
];

const REMOVAL_CHANGES = [
  "INPUT_FIELD_REMOVED",
  "FIELD_REMOVED",
  "FIELD_ARGUMENT_REMOVED",
  "TYPE_REMOVED",
  "ENUM_VALUE_REMOVED",
];

module.exports = (props) => {
  const { changes, newSchema, oldSchema } = props;
  const oldTypes = oldSchema.getTypeMap();

  // An element that arrived with its owner needs no version note: the owner's dates it.
  // graphql-inspector reports one such change per field and per argument regardless.
  const typeIsNew = (typeName) => oldTypes[typeName] === undefined;
  const fieldIsNew = (typeName, fieldName) =>
    typeIsNew(typeName) ||
    oldTypes[typeName].getFields()[fieldName] === undefined;

  // NON_BREAKING changes are dropped: each would only add a notice annotation on the PR diff.
  return changes.map((change) => {
    // Allowed version notations: 'XX.XX.X', 'XX.X.X'
    const deprecateNotationRegex = /Deprecated since (\d{2}\.\d{1,2}\.\d{1})/;
    const addNotationRegex = /Added in (\d{2}\.\d{1,2}\.\d{1})/;
    const acceptedRemovalReason = ACCEPTED_REMOVALS[change.path];
    if (REMOVAL_CHANGES.includes(change.type) && acceptedRemovalReason !== undefined) {
      change.criticality.level = "DANGEROUS";
      change.criticality.reason = acceptedRemovalReason;
      change.message = `${change.message} (accepted: ${acceptedRemovalReason})`;
      return change;
    }
    const acceptedTypeChangeReason = ACCEPTED_TYPE_CHANGES[change.path];
    if (TYPE_CHANGES.includes(change.type) && acceptedTypeChangeReason !== undefined) {
      change.criticality.level = "DANGEROUS";
      change.criticality.reason = acceptedTypeChangeReason;
      change.message = `${change.message} (accepted: ${acceptedTypeChangeReason})`;
      return change;
    }
    if (
      [
        "FIELD_DEPRECATION_REASON_ADDED",
        "FIELD_DEPRECATION_REASON_CHANGED",
      ].includes(change.type) &&
      change.criticality.level !== "BREAKING"
    ) {
      const newReason =
        change.meta?.addedDeprecationReason ?? change.meta?.newDeprecationReason;
      if (newReason && !newReason.match(deprecateNotationRegex)) {
        change.criticality.level = "BREAKING";
        change.criticality.reason =
          'Deprecation reason must include a version number in the format "Deprecated since XX.XX.X." or "Deprecated since XX.X.X."';
        change.message =
          'Deprecation reason must include a version number in the format "Deprecated since XX.XX.X." or "Deprecated since XX.X.X.", ' +
          change.message;
      }
    } else if (
      ["FIELD_ADDED", "INPUT_FIELD_ADDED"].includes(change.type) &&
      change.criticality.level !== "BREAKING"
    ) {
      const [typeName, fieldName] = change.path.split(".");
      if (typeIsNew(typeName)) {
        return change;
      }
      const description = newSchema.getTypeMap()[typeName].getFields()[
        fieldName
      ].astNode.description?.value;
      if (!description || (description && !description.match(addNotationRegex))) {
        change.criticality.level = "BREAKING";
        change.criticality.reason =
          'New fields must include a description with a version number in the format "Added in XX.XX.X." or "Added in XX.X.X."';
        change.message =
          'New fields must include a description with a version number in the format "Added in XX.XX.X." or "Added in XX.X.X.", ' +
          change.message;
      }
    } else if (
      change.type === "TYPE_ADDED" &&
      change.criticality.level !== "BREAKING"
    ) {
      const typeName = change.path.split(".")[0];
      const description =
        newSchema.getTypeMap()[typeName].astNode.description?.value;
      if (!description || (description && !description.match(addNotationRegex))) {
        change.criticality.level = "BREAKING";
        change.criticality.reason =
          'New types must include a description with a version number in the format "Added in XX.XX.X." or "Added in XX.X.X."';
        change.message =
          'New types must include a description with a version number in the format "Added in XX.XX.X." or "Added in XX.X.X.", ' +
          change.message;
      }
    } else if (
      ["FIELD_ARGUMENT_ADDED", "FIELD_ARGUMENT_DESCRIPTION_CHANGED"].includes(
        change.type
      )
    ) {
      const [type, fieldName, argumentName] = change.path.split(".");
      if (fieldIsNew(type, fieldName)) {
        return change;
      }
      const field = newSchema.getTypeMap()[type].getFields()[fieldName];
      const description = field.args.find(
        (arg) => arg.name === argumentName
      )?.description;

      if (!description || (description && !description.match(addNotationRegex))) {
        change.criticality.level = "BREAKING";
        change.criticality.reason =
          'New arguments must include a description with a version number in the format "Added in XX.XX.X." or "Added in XX.X.X."';
        change.message =
          'New arguments must include a description with a version number in the format "Added in XX.XX.X." or "Added in XX.X.X.", ' +
          change.message;
      } else {
        change.criticality.level = "DANGEROUS";
      }
    }
    return change;
  }).filter((change) => change.criticality.level !== "NON_BREAKING");
};
// TODO: update the rule to check for the version number in the description.

// Removals decided deliberately. graphql-inspector reports every removal as BREAKING,
// so an element taken out on purpose needs an entry here naming why it went.
// Drop an entry once the removal is on this branch: the base schema no longer carries it.
const ACCEPTED_REMOVALS = {
  "AdminRegisterSSHKeypairInput.sshPrivateKey":
    "The server keeps no SSH private key a client sends: registering takes only the public key and leaves the stored private key as it is.",
  "ScalingGroupNode.wsproxy_api_token":
    "The token is the App Proxy API credential, and every domain member could read it through `domain_nodes { scaling_groups }`. Superadmins still read it on `ScalingGroup`.",
};

// Type changes decided deliberately, keyed and dropped the same way as ACCEPTED_REMOVALS.
const BYTE_SIZE_OVER_INT =
  "Int is 32-bit, so a size over 2 GiB failed the whole field. BigInt is sent as the same JSON number and a query that selects the field stays valid.";

const ACCEPTED_TYPE_CHANGES = {
  "ImageV2MetadataInfo.sizeBytes": BYTE_SIZE_OVER_INT,
  "VFolderFileEntryV2.size": BYTE_SIZE_OVER_INT,
  "ModelRevision.imageId":
    "The image row can be deleted while its revisions remain, so imageId is null for those revisions. image and imageV2 return null in that case.",
};

const TYPE_CHANGES = ["INPUT_FIELD_TYPE_CHANGED", "FIELD_TYPE_CHANGED"];

const REMOVAL_CHANGES = [
  "INPUT_FIELD_REMOVED",
  "FIELD_REMOVED",
  "FIELD_ARGUMENT_REMOVED",
  "TYPE_REMOVED",
  "ENUM_VALUE_REMOVED",
];

module.exports = (props) => {
  const { changes, newSchema, oldSchema } = props;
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
  });
};
// TODO: update the rule to check for the version number in the description.

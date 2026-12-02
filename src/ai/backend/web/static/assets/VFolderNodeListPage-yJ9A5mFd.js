import{a as e}from"./rolldown-runtime-BWaJ3C7D.js";import{R as t,d as n,pr as r}from"./icons-Cm6SihIr.js";import{t as i}from"./compiler-runtime-B6mv2hSz.js";import{j as a,m as o,st as s}from"./DefaultProviders-BjEaWL4q.js";import{d as c}from"./useWebUIConfig-CaemH3-D.js";import{d as l,ht as u,y as d}from"./helper-CWEq2B-F.js";import{t as f}from"./jsx-runtime-BapUIyWk.js";import{St as p,_t as m,lt as h,tt as g}from"./lodash-DTqlnsfv.js";/* empty css            */import{t as _}from"./Button-DLHLqFcE.js";import{t as v}from"./IconButton-BR_hRh5S.js";import{n as y}from"./Skeleton-7NiiG1nY.js";import{t as b}from"./VStack-eC8llNC6.js";import{t as x}from"./useTranslation-CYXq39wS.js";import{t as ee}from"./BAITabCountBadge-DW8iSZj_.js";import{r as te}from"./hooks-Bw9Y422o.js";import{t as S}from"./react-relay-B0k9xlR3.js";import{t as ne}from"./useToggle-lMQatHNm.js";import{l as re,o as ie,u as ae}from"./helper-C9nxObhH.js";import{t as oe}from"./BAIGraphQLPropertyFilter-DHfsOX1H.js";import{t as se}from"./BAISkeleton-B3n6wMtr.js";import{t as ce}from"./BAISelectionLabel-DWau-F_a.js";import{c as le,l as ue,o as de,s as fe,u as pe}from"./FolderExplorerOpener-BMrOM8wp.js";import{i as me}from"./BAIEntityLabelCell-BVuEQurv.js";import{t as he}from"./BAIEntityLabelBulkEditButton-aCtDec15.js";import{t as ge}from"./useAccessibleProjects-BDrAnJhR.js";import{t as _e}from"./useCurrentProject-BAa25MM-.js";import{Ft as C,It as ve,Wt as ye,fn as be,t as xe,un as Se}from"./index-D9lMgafb.js";import{t as Ce}from"./AutoUpdateFetchKeyButton-C01KnxgK.js";import{t as we}from"./BAITabs-B-4mE8aD.js";import{n as Te}from"./reactPaginationQueryOptions-XzZ4vp-4.js";import{a as Ee,c as De,i as Oe,n as ke,s as Ae,t as je}from"./VFolderNodesV2-BerPCOFg.js";import{t as Me}from"./useVFolderInvitations-DdAj4bYy.js";import{n as Ne}from"./useCreateActionArrival-DBDC9wSH.js";import{t as Pe}from"./FolderCreateModal-D56vS1JQ.js";import{a as Fe,i as w,n as Ie,o as Le,s as T}from"./webmcpPageTools-CPNVbZun.js";import{n as Re,t as ze}from"./RestoreVFolderModalV2-D65nwM4W.js";var Be=i(),Ve=(function(){var e={defaultValue:null,kind:`LocalArgument`,name:`filter`},t={defaultValue:null,kind:`LocalArgument`,name:`filterForActiveCount`},n={defaultValue:null,kind:`LocalArgument`,name:`filterForDeletedCount`},r={defaultValue:null,kind:`LocalArgument`,name:`limit`},i={defaultValue:null,kind:`LocalArgument`,name:`offset`},a={defaultValue:null,kind:`LocalArgument`,name:`orderBy`},o={defaultValue:null,kind:`LocalArgument`,name:`scope`},s={kind:`Variable`,name:`scope`,variableName:`scope`},c=[{kind:`Variable`,name:`filter`,variableName:`filter`},{kind:`Variable`,name:`limit`,variableName:`limit`},{kind:`Variable`,name:`offset`,variableName:`offset`},{kind:`Variable`,name:`orderBy`,variableName:`orderBy`},s],l={alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},u={alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},d={alias:`vfolderStatus`,args:null,kind:`ScalarField`,name:`status`,storageKey:null},f={alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null},p=[f],m={alias:null,args:null,kind:`ScalarField`,name:`count`,storageKey:null},h=[m],g={alias:`active`,args:[{kind:`Variable`,name:`filter`,variableName:`filterForActiveCount`},s],concreteType:`VFolderConnection`,kind:`LinkedField`,name:`scopedVFoldersV2`,plural:!1,selections:h,storageKey:null},_={alias:`deleted`,args:[{kind:`Variable`,name:`filter`,variableName:`filterForDeletedCount`},s],concreteType:`VFolderConnection`,kind:`LinkedField`,name:`scopedVFoldersV2`,plural:!1,selections:h,storageKey:null},v=[{alias:null,args:null,kind:`ScalarField`,name:`expr`,storageKey:null}],y={alias:null,args:null,kind:`ScalarField`,name:`__typename`,storageKey:null},b={alias:null,args:null,kind:`ScalarField`,name:`status`,storageKey:null},x={alias:null,args:null,kind:`ScalarField`,name:`row_id`,storageKey:null};return{fragment:{argumentDefinitions:[e,t,n,r,i,a,o],kind:`Fragment`,metadata:null,name:`VFolderNodeListPageQuery`,selections:[{alias:null,args:c,concreteType:`VFolderConnection`,kind:`LinkedField`,name:`scopedVFoldersV2`,plural:!1,selections:[{kind:`RequiredField`,field:{alias:null,args:null,concreteType:`VFolderEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{kind:`RequiredField`,field:{alias:null,args:null,concreteType:`VFolder`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{kind:`RequiredField`,field:l,action:`THROW`},u,d,{alias:null,args:null,concreteType:`VFolderMetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:p,storageKey:null},{args:null,kind:`FragmentSpread`,name:`VFolderNodesV2Fragment`},{args:null,kind:`FragmentSpread`,name:`WebMCPVFolderListToolsFragment`},{args:null,kind:`FragmentSpread`,name:`DeleteVFolderModalV2Fragment`},{args:null,kind:`FragmentSpread`,name:`DeleteForeverVFolderModalV2Fragment`},{args:null,kind:`FragmentSpread`,name:`RestoreVFolderModalV2Fragment`}],storageKey:null},action:`THROW`}],storageKey:null},action:`THROW`},m],storageKey:null},g,_],type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[o,i,r,e,a,t,n],kind:`Operation`,name:`VFolderNodeListPageQuery`,selections:[{alias:null,args:c,concreteType:`VFolderConnection`,kind:`LinkedField`,name:`scopedVFoldersV2`,plural:!1,selections:[{alias:null,args:null,concreteType:`VFolderEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`VFolder`,kind:`LinkedField`,name:`node`,plural:!1,selections:[l,u,d,{alias:null,args:null,concreteType:`VFolderMetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[f,{alias:null,args:null,kind:`ScalarField`,name:`usageMode`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`quotaScopeId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`createdAt`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`lastUsed`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cloneable`,storageKey:null}],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`host`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`unmanagedPath`,storageKey:null},{alias:null,args:null,concreteType:`VFolderUsageInfo`,kind:`LinkedField`,name:`usage`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`numFiles`,storageKey:null},{alias:null,args:null,concreteType:`BinarySizeInfo`,kind:`LinkedField`,name:`usedBytes`,plural:!1,selections:v,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`VFolderAccessControlInfo`,kind:`LinkedField`,name:`accessControl`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`permission`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`ownershipType`,storageKey:null}],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`permissions`,storageKey:null},{alias:null,args:null,concreteType:`VFolderQuotaInfo`,kind:`LinkedField`,name:`quota`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`maxFiles`,storageKey:null},{alias:null,args:null,concreteType:`BinarySizeInfo`,kind:`LinkedField`,name:`maxSize`,plural:!1,selections:v,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`VFolderOwnershipInfo`,kind:`LinkedField`,name:`ownership`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`userId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`projectId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`creatorEmail`,storageKey:null},{alias:null,args:null,concreteType:`UserV2`,kind:`LinkedField`,name:`user`,plural:!1,selections:[{alias:null,args:null,concreteType:`UserV2BasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`email`,storageKey:null}],storageKey:null},l],storageKey:null},{alias:null,args:null,concreteType:`ProjectV2`,kind:`LinkedField`,name:`project`,plural:!1,selections:[{alias:null,args:null,concreteType:`ProjectBasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:p,storageKey:null},l],storageKey:null}],storageKey:null},{alias:null,args:[{kind:`Literal`,name:`limit`,value:100}],concreteType:`EntityLabelConnection`,kind:`LinkedField`,name:`entityLabels`,plural:!1,selections:[{alias:null,args:null,concreteType:`EntityLabelEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`EntityLabel`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`key`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`value`,storageKey:null},l,{alias:null,args:null,kind:`ScalarField`,name:`fieldId`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:`entityLabels(limit:100)`},{alias:null,args:[{kind:`Literal`,name:`limit`,value:1}],concreteType:`VFolderAutoMountConnection`,kind:`LinkedField`,name:`vfolderAutoMounts`,plural:!1,selections:[{alias:null,args:null,concreteType:`VFolderAutoMountEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`VFolderAutoMount`,kind:`LinkedField`,name:`node`,plural:!1,selections:[l,u,{alias:null,args:null,kind:`ScalarField`,name:`scopeType`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`scopeId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`mountDestination`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`subpath`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`mountPermission`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:`vfolderAutoMounts(limit:1)`},{kind:`InlineFragment`,selections:[{kind:`InlineFragment`,selections:[y,b,f,x,{alias:null,args:null,kind:`ScalarField`,name:`status_info`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`status_data`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`type`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`access_key`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`service_ports`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`commit_status`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`user_id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`scaling_group`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`project_id`,storageKey:null},{alias:null,args:null,concreteType:`KernelConnection`,kind:`LinkedField`,name:`kernel_nodes`,plural:!1,selections:[{alias:null,args:null,concreteType:`KernelEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`KernelNode`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`container_id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`agent_id`,storageKey:null},l,x,{alias:null,args:null,kind:`ScalarField`,name:`cluster_idx`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_role`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_hostname`,storageKey:null},b],storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`vfolder_mounts`,storageKey:null},{alias:null,args:null,concreteType:`VirtualFolderConnection`,kind:`LinkedField`,name:`vfolder_nodes`,plural:!1,selections:[{alias:null,args:null,concreteType:`VirtualFolderEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`VirtualFolderNode`,kind:`LinkedField`,name:`node`,plural:!1,selections:[f,l],storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`queue_position`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_size`,storageKey:null}],type:`ComputeSessionNode`,abstractKey:null},{kind:`InlineFragment`,selections:[y],type:`VFolder`,abstractKey:null},{kind:`InlineFragment`,selections:[y,b,x,f],type:`VirtualFolderNode`,abstractKey:null}],type:`Node`,abstractKey:`__isNode`}],storageKey:null}],storageKey:null},m],storageKey:null},g,_]},params:{cacheID:`2a4134de1d795626f3a5d84401eb9e0b`,id:null,metadata:{},name:`VFolderNodeListPageQuery`,operationKind:`query`,text:`query VFolderNodeListPageQuery(
  $scope: VFolderScope!
  $offset: Int
  $limit: Int
  $filter: VFolderFilter
  $orderBy: [VFolderOrderBy!]
  $filterForActiveCount: VFolderFilter
  $filterForDeletedCount: VFolderFilter
) {
  scopedVFoldersV2(scope: $scope, offset: $offset, limit: $limit, filter: $filter, orderBy: $orderBy) @since(version: "26.9.0rc1") {
    edges {
      node {
        id
        entityId
        vfolderStatus: status
        metadata {
          name
        }
        ...VFolderNodesV2Fragment
        ...WebMCPVFolderListToolsFragment
        ...DeleteVFolderModalV2Fragment
        ...DeleteForeverVFolderModalV2Fragment
        ...RestoreVFolderModalV2Fragment
      }
    }
    count
  }
  active: scopedVFoldersV2(scope: $scope, filter: $filterForActiveCount) @since(version: "26.9.0rc1") {
    count
  }
  deleted: scopedVFoldersV2(scope: $scope, filter: $filterForDeletedCount) @since(version: "26.9.0rc1") {
    count
  }
}

fragment AppLaunchConfirmationModalFragment on ComputeSessionNode {
  id
  row_id
  name
  ...useBackendAIAppLauncherFragment
}

fragment AppLauncherModalFragment on ComputeSessionNode {
  id
  row_id
  name
  service_ports
  access_key
  ...useBackendAIAppLauncherFragment
  ...SFTPConnectionInfoModalFragment
  ...TensorboardPathModalFragment
  ...AppLaunchConfirmationModalFragment
}

fragment BAIComputeSessionNodeNotificationItemFragment on ComputeSessionNode {
  id
  name
  status
  status_info
  status_data
  ...SessionActionButtonsFragment
  ...SessionStatusBadgeFragment
}

fragment BAIEntityLabelSettingModalFragment on EntityLabelConnection {
  edges {
    node {
      fieldId
      key
      value
      id
    }
  }
}

fragment BAIEntityLabelTokensFragment on EntityLabelConnection {
  edges {
    node {
      key
      value
      id
    }
  }
}

fragment BAINodeNotificationItemFragment on Node {
  __isNode: __typename
  ... on ComputeSessionNode {
    __typename
    status
    name
    row_id
    ...BAIComputeSessionNodeNotificationItemFragment
  }
  ... on VFolder {
    __typename
    ...BAIVirtualFolderNodeNotificationItemV2Fragment
  }
  ... on VirtualFolderNode {
    __typename
    status
    ...BAIVirtualFolderNodeNotificationItemFragment
  }
  id
}

fragment BAIVirtualFolderNodeNotificationItemFragment on VirtualFolderNode {
  row_id
  id
  name
  status
}

fragment BAIVirtualFolderNodeNotificationItemV2Fragment on VFolder {
  id
  entityId
  metadata {
    name
  }
}

fragment ContainerCommitModalFragment on ComputeSessionNode {
  id
  name
  row_id
}

fragment ContainerLogModalFragment on ComputeSessionNode {
  id
  row_id
  name
  status
  access_key
  kernel_nodes {
    edges {
      node {
        id
        row_id
        container_id
        cluster_idx
        cluster_role
        cluster_hostname
      }
    }
  }
}

fragment DeleteForeverVFolderModalV2Fragment on VFolder {
  id
  entityId
  metadata {
    name
  }
}

fragment DeleteVFolderModalV2Fragment on VFolder {
  id
  entityId
  metadata {
    name
  }
  permissions @since(version: "26.9.0rc1")
}

fragment InviteFolderSettingModalFragment on VFolder {
  id
  entityId
  metadata {
    name
    usageMode
  }
  accessControl {
    permission
    ownershipType
  }
  ownership {
    userId
    projectId
  }
}

fragment RestoreVFolderModalV2Fragment on VFolder {
  id
  entityId
  metadata {
    name
  }
}

fragment SFTPConnectionInfoModalFragment on ComputeSessionNode {
  row_id
  vfolder_nodes {
    edges {
      node {
        name
        id
      }
    }
  }
}

fragment SessionActionButtonsFragment on ComputeSessionNode {
  id
  name
  row_id
  type
  status
  access_key
  service_ports
  commit_status
  user_id
  ...TerminateSessionModalFragment
  ...ContainerLogModalFragment
  ...ContainerCommitModalFragment
  ...AppLauncherModalFragment
  ...SFTPConnectionInfoModalFragment
  ...useBackendAIAppLauncherFragment
}

fragment SessionStatusBadgeFragment on ComputeSessionNode {
  id
  status
  status_info
  queue_position
  cluster_size
  kernel_nodes {
    edges {
      node {
        id
        status
      }
    }
  }
}

fragment SharedFolderPermissionInfoModalV2Fragment on VFolder {
  id
  entityId
  metadata {
    name
  }
  accessControl {
    ownershipType
  }
  ownership {
    creatorEmail
    user {
      basicInfo {
        email
      }
      id
    }
  }
  ...VFolderPermissionCellV2Fragment
}

fragment TensorboardPathModalFragment on ComputeSessionNode {
  id
  row_id
  name
  ...useBackendAIAppLauncherFragment
}

fragment TerminateSessionModalFragment on ComputeSessionNode {
  id
  row_id
  name
  scaling_group
  access_key
  project_id
  kernel_nodes {
    edges {
      node {
        container_id
        agent_id
        id
      }
    }
  }
}

fragment VFolderAutoMountSettingModalFragment on VFolderAutoMount {
  entityId
  mountDestination
  subpath
  mountPermission
}

fragment VFolderNodeIdenticonV2Fragment on VFolder {
  id
}

fragment VFolderNodesV2AutoMountCellFragment on VFolder {
  vfolderAutoMounts(limit: 1) {
    edges {
      node {
        id
        entityId
        scopeType
        scopeId
        mountDestination
        subpath
        mountPermission
        ...VFolderAutoMountSettingModalFragment
      }
    }
  }
}

fragment VFolderNodesV2Fragment on VFolder {
  id
  entityId
  vfolderStatus: status
  host
  unmanagedPath
  usage {
    numFiles
    usedBytes {
      expr @since(version: "26.8.0")
    }
  }
  metadata {
    name
    usageMode
    quotaScopeId
    createdAt
    lastUsed
    cloneable
  }
  accessControl {
    permission
    ownershipType
  }
  permissions @since(version: "26.9.0rc1")
  quota {
    maxFiles
    maxSize {
      expr @since(version: "26.8.0")
    }
  }
  ownership {
    userId
    projectId
    creatorEmail
    user {
      basicInfo {
        email
      }
      id
    }
    project {
      basicInfo {
        name
      }
      id
    }
  }
  entityLabels(limit: 100) {
    ...BAIEntityLabelTokensFragment
    ...BAIEntityLabelSettingModalFragment
  }
  ...VFolderNodesV2AutoMountCellFragment
  ...VFolderNodeIdenticonV2Fragment
  ...SharedFolderPermissionInfoModalV2Fragment
  ...InviteFolderSettingModalFragment
  ...DeleteForeverVFolderModalV2Fragment
  ...BAINodeNotificationItemFragment
}

fragment VFolderPermissionCellV2Fragment on VFolder {
  accessControl {
    permission
  }
}

fragment WebMCPVFolderListToolsFragment on VFolder {
  entityId
  vfolderStatus: status
  host
  usage {
    numFiles
    usedBytes {
      expr @since(version: "26.8.0")
    }
  }
  metadata {
    name
    usageMode
    createdAt
    lastUsed
    cloneable
  }
  accessControl {
    ownershipType
  }
  ownership {
    user {
      basicInfo {
        email
      }
      id
    }
    project {
      basicInfo {
        name
      }
      id
    }
  }
}

fragment useBackendAIAppLauncherFragment on ComputeSessionNode {
  name
  row_id
  vfolder_mounts
  scaling_group
  project_id
  service_ports
}
`}}})();Ve.hash=`be1bd74ffffaaacd8623ee623748c0d6`;var E=(function(){var e={alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null};return{argumentDefinitions:[],kind:`Fragment`,metadata:{plural:!0},name:`WebMCPVFolderListToolsFragment`,selections:[{alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},{alias:`vfolderStatus`,args:null,kind:`ScalarField`,name:`status`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`host`,storageKey:null},{alias:null,args:null,concreteType:`VFolderUsageInfo`,kind:`LinkedField`,name:`usage`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`numFiles`,storageKey:null},{alias:null,args:null,concreteType:`BinarySizeInfo`,kind:`LinkedField`,name:`usedBytes`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`expr`,storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`VFolderMetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[e,{alias:null,args:null,kind:`ScalarField`,name:`usageMode`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`createdAt`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`lastUsed`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cloneable`,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`VFolderAccessControlInfo`,kind:`LinkedField`,name:`accessControl`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`ownershipType`,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`VFolderOwnershipInfo`,kind:`LinkedField`,name:`ownership`,plural:!1,selections:[{alias:null,args:null,concreteType:`UserV2`,kind:`LinkedField`,name:`user`,plural:!1,selections:[{alias:null,args:null,concreteType:`UserV2BasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`email`,storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`ProjectV2`,kind:`LinkedField`,name:`project`,plural:!1,selections:[{alias:null,args:null,concreteType:`ProjectBasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:[e],storageKey:null}],storageKey:null}],storageKey:null}],type:`VFolder`,abstractKey:null}})();E.hash=`13dc2202728cbda4bf684786bba2e834`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var He=S(),D=f(),Ue=`folder`,O=`path`,We=[{key:`name`,fields:[`name`],required:!0},{key:`status`,fields:[`status`]},{key:`host`,fields:[`host`]},{key:`ownership_type`,fields:[`ownershipType`]},{key:`owner`,fields:[`owner`]},{key:`usage_mode`,fields:[`usageMode`],defaultHidden:!0},{key:`num_files`,fields:[`numFiles`],defaultHidden:!0},{key:`cur_size`,fields:[`usageBytes`],defaultHidden:!0},{key:`cloneable`,fields:[`cloneable`],defaultHidden:!0},{key:`last_used`,fields:[`lastUsed`],defaultHidden:!0},{key:`created_at`,fields:[`createdAt`],defaultHidden:!0}],Ge=e=>{"use memo";let t=(0,Be.c)(28),{vfoldersFrgmt:n,columnOverrides:r,page:i,pageSize:a,total:o,pending:s,viewParams:c}=e,{pathname:l,search:d}=u(),f=(0,He.useFragment)(E,n),p;if(t[0]!==r||t[1]!==i||t[2]!==a||t[3]!==s||t[4]!==o||t[5]!==f){let e=m(ae(f),k);p=T({rows:e,columns:We,columnOverrides:r,page:i,pageSize:a,total:o,pending:s}),t[0]=r,t[1]=i,t[2]=a,t[3]=s,t[4]=o,t[5]=f,t[6]=p}else p=t[6];let h=p,g,_;if(t[7]!==d){let e=new URLSearchParams(d);g=e.get(Ue),_=e.get(O),t[7]=d,t[8]=g,t[9]=_}else g=t[8],_=t[9];let v=_,y;t[10]===h?y=t[11]:(y=()=>h,t[10]=h,t[11]=y);let b;t[12]!==i||t[13]!==a||t[14]!==l||t[15]!==s||t[16]!==c?(b=()=>Le(l,{...c,current:i,pageSize:a},s),t[12]=i,t[13]=a,t[14]=l,t[15]=s,t[16]=c,t[17]=b):b=t[17];let x;t[18]!==v||t[19]!==h||t[20]!==g||t[21]!==l||t[22]!==d?(x=()=>{let e=Ie(h.rows,g&&ie(g).toLowerCase(),w(l,d,Ue,g??``));return e&&{...e,folderPath:v??null}},t[18]=v,t[19]=h,t[20]=g,t[21]=l,t[22]=d,t[23]=x):x=t[23];let ee;return t[24]!==y||t[25]!==b||t[26]!==x?(ee={noun:`vfolder`,plural:`folders`,rowFields:`Row fields: id (folder UUID), name, status, host, ownershipType (USER or GROUP), owner, usageMode, numFiles, usageBytes, cloneable, lastUsed, createdAt.`,currentMeaning:`the folder open in the file explorer, with folderPath being the directory shown inside it`,readRows:y,readViewState:b,readCurrent:x},t[24]=y,t[25]=b,t[26]=x,t[27]=ee):ee=t[27],Fe(ee),null},Ke=e=>{"use memo";let t=(0,Be.c)(3),n=ye(),r;return t[0]!==n||t[1]!==e?(r=n?(0,D.jsx)(Ge,{...e}):null,t[0]=n,t[1]=e,t[2]=r):r=t[2],r};function k(e){var t,n,r,i,a,o,s,c,l,u,d;return{id:e.entityId,name:((t=e.metadata)==null?void 0:t.name)??null,status:e.vfolderStatus??null,host:e.host??null,ownershipType:((n=e.accessControl)==null?void 0:n.ownershipType)??null,owner:(((r=e.accessControl)==null?void 0:r.ownershipType)===`USER`?(i=e.ownership)==null||(i=i.user)==null||(i=i.basicInfo)==null?void 0:i.email:(a=e.ownership)==null||(a=a.project)==null||(a=a.basicInfo)==null?void 0:a.name)??null,usageMode:((o=e.metadata)==null?void 0:o.usageMode)??null,numFiles:((s=e.usage)==null?void 0:s.numFiles)??null,usageBytes:((c=e.usage)==null||(c=c.usedBytes)==null?void 0:c.expr)??null,cloneable:((l=e.metadata)==null?void 0:l.cloneable)??null,lastUsed:((u=e.metadata)==null?void 0:u.lastUsed)??null,createdAt:((d=e.metadata)==null?void 0:d.createdAt)??null}}
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var A=e(r(),1),qe=`-created_at`,Je=[`active`,`deleted`],Ye=[`all`,`general`,`data`,`model`],Xe=[`READY`,`CLONING`,`DELETE_PENDING`,`DELETE_ONGOING`,`DELETE_COMPLETE`,`DELETE_ERROR`],Ze={general:{usageMode:{equals:`GENERAL`}},data:{usageMode:{equals:`DATA`}},model:{usageMode:{equals:`MODEL`}}},j=e=>{"use memo";let r=(0,Be.c)(272),i;r[0]===e?i=r[1]:({...i}=e,r[0]=e,r[1]=i);let{t:u}=x(),f=Se(`vfolder`),S=_e(),ie;r[2]===S?ie=r[3]:(ie=xe(S),r[2]=S,r[3]=ie);let C=ie,{personalProject:ye}=ge(),[Fe]=o(),w=c(),Ie=(0,A.useDeferredValue)((C==null?void 0:C.id)??null),Le;r[4]===Ie?Le=r[5]:(Le=Ie?{id:Ie}:null,r[4]=Ie,r[5]=Le);let[T]=Me(Le),E;r[6]===Symbol.for(`react.memo_cache_sentinel`)?(E=fe.withOptions({history:`replace`}),r[6]=E):E=r[6];let[,Ue]=ue(`invitation`,E),[O,We]=a(`table_column_overrides.VFolderNodeListPage`),Ge;r[7]===Symbol.for(`react.memo_cache_sentinel`)?(Ge=[],r[7]=Ge):Ge=r[7];let[k,j]=(0,A.useState)(Ge),[rt,it]=(0,A.useState)(S.id);rt!==S.id&&(it(S.id),j([]));let[at,ot]=ne(!1),{toggle:M,setRight:st}=ot,[ct,lt]=ne(!1),{toggle:N}=lt,[ut,dt]=ne(!1),{toggle:P}=dt,[ft,pt]=ne(!1),{toggle:F}=pt,mt;r[8]===Symbol.for(`react.memo_cache_sentinel`)?(mt={current:1,pageSize:10},r[8]=mt):mt=r[8];let{baiPaginationOption:I,tablePaginationOption:L,setTablePaginationOption:R}=Te(mt),ht,gt;r[9]===Symbol.for(`react.memo_cache_sentinel`)?(ht={order:le(ke),filter:de(Qe),statusCategory:le(Je).withDefault(`active`),mode:le(Ye).withDefault(`all`)},gt={history:`replace`},r[9]=ht,r[10]=gt):(ht=r[9],gt=r[10]);let[z,B]=pe(ht,gt),V;r[11]!==z||r[12]!==L?(V={queryParams:z,tablePaginationOption:L},r[11]=z,r[12]=L,r[13]=V):V=r[13];let _t;r[14]!==z.statusCategory||r[15]!==V?(_t={[z.statusCategory]:V},r[14]=z.statusCategory,r[15]=V,r[16]=_t):_t=r[16];let vt=(0,A.useRef)(_t),yt,bt;r[17]!==z||r[18]!==L?(yt=()=>{vt.current[z.statusCategory]={queryParams:z,tablePaginationOption:L}},bt=[z,L],r[17]=z,r[18]=L,r[19]=yt,r[20]=bt):(yt=r[19],bt=r[20]),(0,A.useEffect)(yt,bt);let xt=Ze[z.mode],[St,H]=te(),Ct=z.statusCategory===`deleted`?Ae:Ee,U;r[21]===xt?U=r[22]:(U=xt?[xt]:[],r[21]=xt,r[22]=U);let W;r[23]===z.filter?W=r[24]:(W=z.filter?[z.filter]:[],r[23]=z.filter,r[24]=W);let wt;r[25]!==Ct||r[26]!==U||r[27]!==W?(wt={AND:[Ct,...U,...W]},r[25]=Ct,r[26]=U,r[27]=W,r[28]=wt):wt=r[28];let Tt=wt,Et;r[29]===H?Et=r[30]:(Et=()=>{H()},r[29]=H,r[30]=Et);let Dt=(0,A.useEffectEvent)(Et),Ot;r[31]===Dt?Ot=r[32]:(Ot=()=>{Dt()},r[31]=Dt,r[32]=Ot);let kt;r[33]===T.length?kt=r[34]:(kt=[T.length],r[33]=T.length,r[34]=kt),(0,A.useEffect)(Ot,kt),Ne(st);let At;r[35]!==Fe||r[36]!==C?(At=C?{project:[{value:C.id}]}:{user:[{value:Fe.uuid}]},r[35]=Fe,r[36]=C,r[37]=At):At=r[37];let jt=At,Mt=I.offset,Nt=I.limit,Pt=z.order||qe,G;r[38]===Pt?G=r[39]:(G=l(Pt),r[38]=Pt,r[39]=G);let Ft;r[40]!==I.limit||r[41]!==I.offset||r[42]!==Tt||r[43]!==G||r[44]!==jt?(Ft={scope:jt,offset:Mt,limit:Nt,filter:Tt,orderBy:G,filterForActiveCount:Ee,filterForDeletedCount:Ae},r[40]=I.limit,r[41]=I.offset,r[42]=Tt,r[43]=G,r[44]=jt,r[45]=Ft):Ft=r[45];let It=Ft,Lt=(0,A.useDeferredValue)(It),Rt=(0,A.useDeferredValue)(St),zt=Rt===`first`?`store-and-network`:`network-only`,Bt;r[46]!==Rt||r[47]!==zt?(Bt={fetchPolicy:zt,fetchKey:Rt},r[46]=Rt,r[47]=zt,r[48]=Bt):Bt=r[48];let Vt=(0,He.useLazyLoadQuery)(Ve,Lt,Bt),K,q;r[49]===Vt?(K=r[50],q=r[51]):({scopedVFoldersV2:q,...K}=Vt,r[49]=Vt,r[50]=K,r[51]=q);let Ht;r[52]===(q==null?void 0:q.edges)?Ht=r[53]:(Ht=ae(m(q==null?void 0:q.edges,`node`)),r[52]=q==null?void 0:q.edges,r[53]=Ht);let J=Ht,Y;r[54]===u?Y=r[55]:(Y=u(`data.Folders`),r[54]=u,r[55]=Y);let X;r[56]===u?X=r[57]:(X=u(`data.CreateFolder`),r[56]=u,r[57]=X);let Z;r[58]===M?Z=r[59]:(Z=()=>{M()},r[58]=M,r[59]=Z);let Ut;r[60]!==X||r[61]!==Z?(Ut=(0,D.jsx)(_,{variant:`primary`,label:X,onClick:Z}),r[60]=X,r[61]=Z,r[62]=Ut):Ut=r[62];let Wt=z.statusCategory,Gt;r[63]!==B||r[64]!==R?(Gt=e=>{let t=vt.current[e]||{mode:`all`};B(null),B({...t.queryParams,statusCategory:e}),R(t.tablePaginationOption||{current:1}),j([])},r[63]=B,r[64]=R,r[65]=Gt):Gt=r[65];let Kt;r[66]!==T.length||r[67]!==Ue||r[68]!==u?(Kt=T.length>0?(0,D.jsx)(s,{href:`#`,onClick:e=>{e.preventDefault(),Ue(`true`)},children:`${u(`data.invitation.PendingInvitations`)} (${T.length})`}):void 0,r[66]=T.length,r[67]=Ue,r[68]=u,r[69]=Kt):Kt=r[69];let qt;r[70]===u?qt=r[71]:(qt=u(`data.Active`),r[70]=u,r[71]=qt);let Jt;r[72]===qt?Jt=r[73]:(Jt=[`active`,qt],r[72]=qt,r[73]=Jt);let Yt;r[74]===u?Yt=r[75]:(Yt=u(`data.folders.TrashBin`),r[74]=u,r[75]=Yt);let Xt;r[76]===Yt?Xt=r[77]:(Xt=[`deleted`,Yt],r[76]=Yt,r[77]=Xt);let Zt;r[78]!==Jt||r[79]!==Xt?(Zt=[Jt,Xt],r[78]=Jt,r[79]=Xt,r[80]=Zt):Zt=r[80];let Qt=Zt,$t;r[81]!==K||r[82]!==z.statusCategory||r[83]!==Qt?($t=Qt.map(e=>{var t;let[n,r]=e;return{key:n,label:r,endContent:(0,D.jsx)(ee,{count:(t=K[n])==null?void 0:t.count,selected:z.statusCategory===n})}}),r[81]=K,r[82]=z.statusCategory,r[83]=Qt,r[84]=$t):$t=r[84];let en;r[85]!==z.statusCategory||r[86]!==Gt||r[87]!==Kt||r[88]!==$t?(en=(0,D.jsx)(we,{activeKey:Wt,onChange:Gt,tabBarExtraContent:Kt,items:$t}),r[85]=z.statusCategory,r[86]=Gt,r[87]=Kt,r[88]=$t,r[89]=en):en=r[89];let tn;r[90]===Symbol.for(`react.memo_cache_sentinel`)?(tn={flexShrink:1},r[90]=tn):tn=r[90];let nn=z.mode,rn;r[91]!==B||r[92]!==R?(rn=e=>{B({mode:e}),R({current:1}),j([])},r[91]=B,r[92]=R,r[93]=rn):rn=r[93];let an;if(r[94]!==w.enableModelFolders||r[95]!==w.fasttrackEndpoint||r[96]!==u){let e;r[98]!==w.fasttrackEndpoint||r[99]!==u?(e=w.fasttrackEndpoint&&{label:u(`data.Pipeline`),value:`data`},r[98]=w.fasttrackEndpoint,r[99]=u,r[100]=e):e=r[100];let t;r[101]!==w.enableModelFolders||r[102]!==u?(t=w.enableModelFolders&&{label:u(`data.Models`),value:`model`},r[101]=w.enableModelFolders,r[102]=u,r[103]=t):t=r[103],an=re([{label:u(`data.All`),value:`all`},{label:u(`data.General`),value:`general`},e,t]).map($e),r[94]=w.enableModelFolders,r[95]=w.fasttrackEndpoint,r[96]=u,r[97]=an}else an=r[97];let on;r[104]!==z.mode||r[105]!==rn||r[106]!==an?(on=(0,D.jsx)(ve,{value:nn,onChange:rn,children:an}),r[104]=z.mode,r[105]=rn,r[106]=an,r[107]=on):on=r[107];let sn;r[108]===u?sn=r[109]:(sn=u(`data.folders.Name`),r[108]=u,r[109]=sn);let cn;r[110]===sn?cn=r[111]:(cn={key:`name`,propertyLabel:sn,type:`string`},r[110]=sn,r[111]=cn);let ln;r[112]===u?ln=r[113]:(ln=u(`data.folders.Status`),r[112]=u,r[113]=ln);let un;r[114]===Symbol.for(`react.memo_cache_sentinel`)?(un=m([...Xe],et),r[114]=un):un=r[114];let dn;r[115]===ln?dn=r[116]:(dn={key:`status`,propertyLabel:ln,type:`enum`,strictSelection:!0,defaultOperator:`equals`,options:un},r[115]=ln,r[116]=dn);let fn;r[117]===u?fn=r[118]:(fn=u(`data.folders.Location`),r[117]=u,r[118]=fn);let pn;r[119]===fn?pn=r[120]:(pn={key:`host`,propertyLabel:fn,type:`string`},r[119]=fn,r[120]=pn);let mn;r[121]===u?mn=r[122]:(mn=u(`data.folders.Cloneable`),r[121]=u,r[122]=mn);let hn;r[123]===mn?hn=r[124]:(hn={key:`cloneable`,propertyLabel:mn,type:`boolean`},r[123]=mn,r[124]=hn);let gn;r[125]===u?gn=r[126]:(gn=u(`autoMount.AutoMount`),r[125]=u,r[126]=gn);let _n;r[127]===gn?_n=r[128]:(_n={key:`autoMounts.exists`,propertyLabel:gn,type:`boolean`},r[127]=gn,r[128]=_n);let vn;r[129]!==f||r[130]!==u?(vn=f?[{key:`labels.some.key`,propertyLabel:u(`entityLabel.LabelKey`),type:`string`},{key:`labels.some.value`,propertyLabel:u(`entityLabel.LabelValue`),type:`string`}]:[],r[129]=f,r[130]=u,r[131]=vn):vn=r[131];let yn;r[132]!==cn||r[133]!==dn||r[134]!==pn||r[135]!==hn||r[136]!==_n||r[137]!==vn?(yn=[cn,dn,pn,hn,_n,...vn],r[132]=cn,r[133]=dn,r[134]=pn,r[135]=hn,r[136]=_n,r[137]=vn,r[138]=yn):yn=r[138];let bn=z.filter??void 0,xn;r[139]!==B||r[140]!==R?(xn=e=>{B({filter:e??null}),R({current:1}),j([])},r[139]=B,r[140]=R,r[141]=xn):xn=r[141];let Sn;r[142]!==yn||r[143]!==bn||r[144]!==xn?(Sn=(0,D.jsx)(oe,{"data-testid":`vfolder-filter`,filterProperties:yn,value:bn,onChange:xn}),r[142]=yn,r[143]=bn,r[144]=xn,r[145]=Sn):Sn=r[145];let Cn;r[146]!==on||r[147]!==Sn?(Cn=(0,D.jsxs)(y,{gap:3,align:`start`,style:tn,wrap:`wrap`,children:[on,Sn]}),r[146]=on,r[147]=Sn,r[148]=Cn):Cn=r[148];let wn;r[149]!==z.statusCategory||r[150]!==k||r[151]!==u||r[152]!==N||r[153]!==H?(wn=k.length>0&&z.statusCategory===`active`&&(0,D.jsxs)(y,{gap:1,align:`center`,children:[(0,D.jsx)(ce,{count:k.length,onClearSelection:()=>j([])}),(0,D.jsx)(he,{entityType:`vfolder`,targets:k.map(tt),onLabelsChanged:()=>H()}),(0,D.jsx)(v,{label:u(`data.folders.MoveToTrash`),tooltip:u(`data.folders.MoveToTrash`),icon:(0,D.jsx)(n,{color:`var(--color-error)`}),variant:`ghost`,onClick:()=>{N()}})]}),r[149]=z.statusCategory,r[150]=k,r[151]=u,r[152]=N,r[153]=H,r[154]=wn):wn=r[154];let Tn;r[155]!==z.statusCategory||r[156]!==k.length||r[157]!==u||r[158]!==F||r[159]!==P?(Tn=k.length>0&&z.statusCategory===`deleted`&&(0,D.jsxs)(y,{gap:1,align:`center`,children:[(0,D.jsx)(ce,{count:k.length,onClearSelection:()=>j([])}),(0,D.jsx)(v,{label:u(`data.folders.Restore`),tooltip:u(`data.folders.Restore`),icon:(0,D.jsx)(t,{}),variant:`ghost`,onClick:()=>{P()}}),(0,D.jsx)(v,{label:u(`data.folders.Delete`),tooltip:u(`data.folders.Delete`),icon:(0,D.jsx)(n,{color:`var(--color-error)`}),variant:`ghost`,onClick:()=>{F()}})]}),r[155]=z.statusCategory,r[156]=k.length,r[157]=u,r[158]=F,r[159]=P,r[160]=Tn):Tn=r[160];let En=Lt!==It||Rt!==St,Dn;r[161]===H?Dn=r[162]:(Dn=e=>{H(e)},r[161]=H,r[162]=Dn);let On;r[163]!==St||r[164]!==En||r[165]!==Dn?(On=(0,D.jsx)(Ce,{settingId:`vfolder-list`,loading:En,value:St,onChange:Dn}),r[163]=St,r[164]=En,r[165]=Dn,r[166]=On):On=r[166];let kn;r[167]!==wn||r[168]!==Tn||r[169]!==On?(kn=(0,D.jsxs)(y,{gap:2,children:[wn,Tn,On]}),r[167]=wn,r[168]=Tn,r[169]=On,r[170]=kn):kn=r[170];let Q;r[171]!==Cn||r[172]!==kn?(Q=(0,D.jsxs)(y,{justify:`between`,wrap:`wrap`,gap:3,children:[Cn,kn]}),r[171]=Cn,r[172]=kn,r[173]=Q):Q=r[173];let An=q==null?void 0:q.count,jn=Lt!==It,Mn;r[174]===z.filter?Mn=r[175]:(Mn=z.filter?JSON.stringify(z.filter):null,r[174]=z.filter,r[175]=Mn);let Nn;r[176]!==z||r[177]!==Mn?(Nn={...z,filter:Mn},r[176]=z,r[177]=Mn,r[178]=Nn):Nn=r[178];let Pn;r[179]!==O||r[180]!==An||r[181]!==jn||r[182]!==Nn||r[183]!==L.current||r[184]!==L.pageSize||r[185]!==J?(Pn=(0,D.jsx)(Ke,{vfoldersFrgmt:J,columnOverrides:O,page:L.current,pageSize:L.pageSize,total:An,pending:jn,viewParams:Nn}),r[179]=O,r[180]=An,r[181]=jn,r[182]=Nn,r[183]=L.current,r[184]=L.pageSize,r[185]=J,r[186]=Pn):Pn=r[186];let Fn;r[187]===Symbol.for(`react.memo_cache_sentinel`)?(Fn=(0,D.jsx)(se,{rows:4}),r[187]=Fn):Fn=r[187];let In=z.order,Ln=Lt!==It,Rn;if(r[188]!==k||r[189]!==J){let e;r[191]===J?e=r[192]:(e=e=>{d(e,J,j)},r[191]=J,r[192]=e);let t;r[193]===k?t=r[194]:(t=m(k,nt),r[193]=k,r[194]=t),Rn={type:`checkbox`,preserveSelectedRowKeys:!0,getCheckboxProps(e){return{disabled:De(e.vfolderStatus)&&e.vfolderStatus!==`DELETE_PENDING`}},onChange:e,selectedRowKeys:t},r[188]=k,r[189]=J,r[190]=Rn}else Rn=r[190];let zn=(q==null?void 0:q.count)??0,Bn;r[195]!==R||r[196]!==zn||r[197]!==L.current||r[198]!==L.pageSize?(Bn={pageSize:L.pageSize,current:L.current,total:zn,onChange(e,t){g(e)&&g(t)&&R({current:e,pageSize:t})}},r[195]=R,r[196]=zn,r[197]=L.current,r[198]=L.pageSize,r[199]=Bn):Bn=r[199];let Vn;r[200]===B?Vn=r[201]:(Vn=e=>{B({order:e??null})},r[200]=B,r[201]=Vn);let Hn;r[202]===H?Hn=r[203]:(Hn=()=>H(),r[202]=H,r[203]=Hn);let Un;r[204]!==B||r[205]!==R?(Un=e=>{B({filter:me(e)}),R({current:1}),j([])},r[204]=B,r[205]=R,r[206]=Un):Un=r[206];let Wn;r[207]===H?Wn=r[208]:(Wn=e=>{j(t=>p(t,t=>t.id!==e)),H()},r[207]=H,r[208]=Wn);let Gn;r[209]!==O||r[210]!==We?(Gn={columnOverrides:O,onColumnOverridesChange:We},r[209]=O,r[210]=We,r[211]=Gn):Gn=r[211];let Kn;r[212]!==C||r[213]!==z.order||r[214]!==Ln||r[215]!==Rn||r[216]!==Bn||r[217]!==Vn||r[218]!==Hn||r[219]!==Un||r[220]!==Wn||r[221]!==Gn||r[222]!==J?(Kn=(0,D.jsx)(A.Suspense,{fallback:Fn,children:(0,D.jsx)(je,{order:In,loading:Ln,project:C,vfoldersFrgmt:J,rowSelection:Rn,pagination:Bn,onChangeOrder:Vn,onLabelsChanged:Hn,onLabelClick:Un,onRemoveRow:Wn,tableSettings:Gn})}),r[212]=C,r[213]=z.order,r[214]=Ln,r[215]=Rn,r[216]=Bn,r[217]=Vn,r[218]=Hn,r[219]=Un,r[220]=Wn,r[221]=Gn,r[222]=J,r[223]=Kn):Kn=r[223];let qn;r[224]!==Q||r[225]!==Pn||r[226]!==Kn?(qn=(0,D.jsxs)(b,{align:`stretch`,gap:3,children:[Q,Pn,Kn]}),r[224]=Q,r[225]=Pn,r[226]=Kn,r[227]=qn):qn=r[227];let Jn;r[228]!==Y||r[229]!==Ut||r[230]!==en||r[231]!==qn?(Jn=(0,D.jsxs)(be,{title:Y,extra:Ut,children:[en,qn]}),r[228]=Y,r[229]=Ut,r[230]=en,r[231]=qn,r[232]=Jn):Jn=r[232];let Yn=S.id===(ye==null?void 0:ye.id)?`USER`:`PROJECT`,Xn=z.mode===`model`?`model`:`general`,Zn;r[233]===Xn?Zn=r[234]:(Zn={usage_mode:Xn},r[233]=Xn,r[234]=Zn);let Qn;r[235]!==M||r[236]!==H?(Qn=e=>{e&&H(),M()},r[235]=M,r[236]=H,r[237]=Qn):Qn=r[237];let $n;r[238]!==at||r[239]!==C||r[240]!==Yn||r[241]!==Zn||r[242]!==Qn?($n=(0,D.jsx)(Pe,{open:at,project:C,autoMountScopeType:Yn,initialValues:Zn,onRequestClose:Qn}),r[238]=at,r[239]=C,r[240]=Yn,r[241]=Zn,r[242]=Qn,r[243]=$n):$n=r[243];let er;r[244]!==N||r[245]!==H?(er=(e,t)=>{e&&H(),t&&j(e=>p(e,e=>h(t,e.id))),N()},r[244]=N,r[245]=H,r[246]=er):er=r[246];let tr;r[247]!==ct||r[248]!==k||r[249]!==er?(tr=(0,D.jsx)(Re,{vfolderFrgmts:k,open:ct,onRequestClose:er}),r[247]=ct,r[248]=k,r[249]=er,r[250]=tr):tr=r[250];let nr;r[251]!==P||r[252]!==H?(nr=e=>{e&&(H(),j([])),P()},r[251]=P,r[252]=H,r[253]=nr):nr=r[253];let rr;r[254]!==ut||r[255]!==k||r[256]!==nr?(rr=(0,D.jsx)(ze,{vfolderFrgmts:k,open:ut,onRequestClose:nr}),r[254]=ut,r[255]=k,r[256]=nr,r[257]=rr):rr=r[257];let $;r[258]!==F||r[259]!==H?($=e=>{e&&(H(),j([])),F()},r[258]=F,r[259]=H,r[260]=$):$=r[260];let ir;r[261]!==ft||r[262]!==k||r[263]!==$?(ir=(0,D.jsx)(Oe,{vfolderFrgmts:k,open:ft,onRequestClose:$}),r[261]=ft,r[262]=k,r[263]=$,r[264]=ir):ir=r[264];let ar;return r[265]!==i||r[266]!==tr||r[267]!==rr||r[268]!==ir||r[269]!==Jn||r[270]!==$n?(ar=(0,D.jsxs)(b,{align:`stretch`,gap:5,...i,children:[Jn,$n,tr,rr,ir]}),r[265]=i,r[266]=tr,r[267]=rr,r[268]=ir,r[269]=Jn,r[270]=$n,r[271]=ar):ar=r[271],ar};function Qe(e){return e}function $e(e){return(0,D.jsx)(C,{value:e.value,label:e.label},e.value)}function et(e){return{label:e,value:e}}function tt(e){var t;return{entityId:e.entityId,name:((t=e.metadata)==null?void 0:t.name)??void 0}}function nt(e){return e.id}export{j as default};

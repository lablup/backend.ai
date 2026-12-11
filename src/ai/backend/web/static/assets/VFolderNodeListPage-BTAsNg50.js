import{a as e}from"./rolldown-runtime-BWaJ3C7D.js";import{a as t,i as n,r}from"./framework-CVPMN6D0.js";import{a as i,c as a,l as o,o as s,s as c,x as l}from"./router-D2WCgla4.js";import{d as u,y as d}from"./helper-dmSoRLWa.js";import{F as f,Lt as p,cr as m,en as h,ir as g,lr as _,ot as v,rt as y,st as ee,tr as b,wn as x,wt as S}from"./ui-DN0-KC5t.js";import{d as te}from"./useWebUIConfig-DWsdo99Q.js";import{Ii as ne,Ir as re,Li as ie,_i as ae,gi as oe}from"./astryx-Bz8_Hhsn.js";import{M as se,s as ce}from"./icons-qWF6-uW3.js";import{t as le}from"./i18n-tvR15jpE.js";import{t as ue}from"./BAITabCountBadge-DMB0JUQj.js";import{t as de}from"./relay-B3Lw2zIC.js";import{t as fe}from"./BAIGraphQLPropertyFilter-F-V4i5yq.js";import{t as pe}from"./BAISelectionLabel-CIgUxYUQ.js";import{t as C}from"./useWebMCPTool-H6w-ZPri.js";import{n as me,t as he}from"./BAISegmentedControlItem-DTbPH-_x.js";import{i as ge}from"./BAIEntityLabelCell-BiOhV_u-.js";import{t as _e}from"./BAIEntityLabelBulkEditButton-4LYj7hcx.js";import{f as ve,k as ye}from"./DefaultProviders-B9kjq-ae.js";import{D as be,g as xe,t as Se}from"./index-Ddeuh2Hd.js";import{t as Ce}from"./AutoUpdateFetchKeyButton-BForqOFW.js";import{t as we}from"./BAITabs-Bmr3XNHi.js";import{n as Te}from"./reactPaginationQueryOptions-Dd9V6P1a.js";import{a as Ee,c as De,i as Oe,n as ke,s as Ae,t as je}from"./VFolderNodesV2-7A_7tFc1.js";import{t as Me}from"./useVFolderInvitations-D5XUHsno.js";import{n as Ne}from"./useCreateActionArrival-CgByP0kp.js";import{t as Pe}from"./FolderCreateModal-COxrYzFf.js";import{a as Fe,i as w,n as Ie,o as Le,s as T}from"./webmcpPageTools-BHyKa4ya.js";import{n as Re,t as ze}from"./RestoreVFolderModalV2-z5dvxqej.js";var Be=n(),Ve=(function(){var e={defaultValue:null,kind:`LocalArgument`,name:`filter`},t={defaultValue:null,kind:`LocalArgument`,name:`filterForActiveCount`},n={defaultValue:null,kind:`LocalArgument`,name:`filterForDeletedCount`},r={defaultValue:null,kind:`LocalArgument`,name:`limit`},i={defaultValue:null,kind:`LocalArgument`,name:`offset`},a={defaultValue:null,kind:`LocalArgument`,name:`orderBy`},o={defaultValue:null,kind:`LocalArgument`,name:`scope`},s={kind:`Variable`,name:`scope`,variableName:`scope`},c=[{kind:`Variable`,name:`filter`,variableName:`filter`},{kind:`Variable`,name:`limit`,variableName:`limit`},{kind:`Variable`,name:`offset`,variableName:`offset`},{kind:`Variable`,name:`orderBy`,variableName:`orderBy`},s],l={alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},u={alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},d={alias:`vfolderStatus`,args:null,kind:`ScalarField`,name:`status`,storageKey:null},f={alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null},p=[f],m={alias:null,args:null,kind:`ScalarField`,name:`count`,storageKey:null},h=[m],g={alias:`active`,args:[{kind:`Variable`,name:`filter`,variableName:`filterForActiveCount`},s],concreteType:`VFolderConnection`,kind:`LinkedField`,name:`scopedVFoldersV2`,plural:!1,selections:h,storageKey:null},_={alias:`deleted`,args:[{kind:`Variable`,name:`filter`,variableName:`filterForDeletedCount`},s],concreteType:`VFolderConnection`,kind:`LinkedField`,name:`scopedVFoldersV2`,plural:!1,selections:h,storageKey:null},v=[{alias:null,args:null,kind:`ScalarField`,name:`expr`,storageKey:null}],y={alias:null,args:null,kind:`ScalarField`,name:`__typename`,storageKey:null},ee={alias:null,args:null,kind:`ScalarField`,name:`status`,storageKey:null},b={alias:null,args:null,kind:`ScalarField`,name:`row_id`,storageKey:null};return{fragment:{argumentDefinitions:[e,t,n,r,i,a,o],kind:`Fragment`,metadata:null,name:`VFolderNodeListPageQuery`,selections:[{alias:null,args:c,concreteType:`VFolderConnection`,kind:`LinkedField`,name:`scopedVFoldersV2`,plural:!1,selections:[{kind:`RequiredField`,field:{alias:null,args:null,concreteType:`VFolderEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{kind:`RequiredField`,field:{alias:null,args:null,concreteType:`VFolder`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{kind:`RequiredField`,field:l,action:`THROW`},u,d,{alias:null,args:null,concreteType:`VFolderMetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:p,storageKey:null},{args:null,kind:`FragmentSpread`,name:`VFolderNodesV2Fragment`},{args:null,kind:`FragmentSpread`,name:`WebMCPVFolderListToolsFragment`},{args:null,kind:`FragmentSpread`,name:`DeleteVFolderModalV2Fragment`},{args:null,kind:`FragmentSpread`,name:`DeleteForeverVFolderModalV2Fragment`},{args:null,kind:`FragmentSpread`,name:`RestoreVFolderModalV2Fragment`}],storageKey:null},action:`THROW`}],storageKey:null},action:`THROW`},m],storageKey:null},g,_],type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[o,i,r,e,a,t,n],kind:`Operation`,name:`VFolderNodeListPageQuery`,selections:[{alias:null,args:c,concreteType:`VFolderConnection`,kind:`LinkedField`,name:`scopedVFoldersV2`,plural:!1,selections:[{alias:null,args:null,concreteType:`VFolderEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`VFolder`,kind:`LinkedField`,name:`node`,plural:!1,selections:[l,u,d,{alias:null,args:null,concreteType:`VFolderMetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[f,{alias:null,args:null,kind:`ScalarField`,name:`usageMode`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`quotaScopeId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`createdAt`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`lastUsed`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cloneable`,storageKey:null}],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`host`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`unmanagedPath`,storageKey:null},{alias:null,args:null,concreteType:`VFolderUsageInfo`,kind:`LinkedField`,name:`usage`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`numFiles`,storageKey:null},{alias:null,args:null,concreteType:`BinarySizeInfo`,kind:`LinkedField`,name:`usedBytes`,plural:!1,selections:v,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`VFolderAccessControlInfo`,kind:`LinkedField`,name:`accessControl`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`permission`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`ownershipType`,storageKey:null}],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`permissions`,storageKey:null},{alias:null,args:null,concreteType:`VFolderQuotaInfo`,kind:`LinkedField`,name:`quota`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`maxFiles`,storageKey:null},{alias:null,args:null,concreteType:`BinarySizeInfo`,kind:`LinkedField`,name:`maxSize`,plural:!1,selections:v,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`VFolderOwnershipInfo`,kind:`LinkedField`,name:`ownership`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`userId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`projectId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`creatorEmail`,storageKey:null},{alias:null,args:null,concreteType:`UserV2`,kind:`LinkedField`,name:`user`,plural:!1,selections:[{alias:null,args:null,concreteType:`UserV2BasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`email`,storageKey:null}],storageKey:null},l],storageKey:null},{alias:null,args:null,concreteType:`ProjectV2`,kind:`LinkedField`,name:`project`,plural:!1,selections:[{alias:null,args:null,concreteType:`ProjectBasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:p,storageKey:null},l],storageKey:null}],storageKey:null},{alias:null,args:[{kind:`Literal`,name:`limit`,value:100}],concreteType:`EntityLabelConnection`,kind:`LinkedField`,name:`entityLabels`,plural:!1,selections:[{alias:null,args:null,concreteType:`EntityLabelEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`EntityLabel`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`key`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`value`,storageKey:null},l,{alias:null,args:null,kind:`ScalarField`,name:`fieldId`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:`entityLabels(limit:100)`},{alias:null,args:[{kind:`Literal`,name:`limit`,value:1}],concreteType:`VFolderAutoMountConnection`,kind:`LinkedField`,name:`vfolderAutoMounts`,plural:!1,selections:[{alias:null,args:null,concreteType:`VFolderAutoMountEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`VFolderAutoMount`,kind:`LinkedField`,name:`node`,plural:!1,selections:[l,u,{alias:null,args:null,kind:`ScalarField`,name:`scopeType`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`scopeId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`mountDestination`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`subpath`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`mountPermission`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:`vfolderAutoMounts(limit:1)`},{kind:`InlineFragment`,selections:[{kind:`InlineFragment`,selections:[y,ee,f,b,{alias:null,args:null,kind:`ScalarField`,name:`status_info`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`status_data`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`type`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`access_key`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`service_ports`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`commit_status`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`user_id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`scaling_group`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`project_id`,storageKey:null},{alias:null,args:null,concreteType:`KernelConnection`,kind:`LinkedField`,name:`kernel_nodes`,plural:!1,selections:[{alias:null,args:null,concreteType:`KernelEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`KernelNode`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`container_id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`agent_id`,storageKey:null},l,b,{alias:null,args:null,kind:`ScalarField`,name:`cluster_idx`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_role`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_hostname`,storageKey:null},ee],storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`vfolder_mounts`,storageKey:null},{alias:null,args:null,concreteType:`VirtualFolderConnection`,kind:`LinkedField`,name:`vfolder_nodes`,plural:!1,selections:[{alias:null,args:null,concreteType:`VirtualFolderEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`VirtualFolderNode`,kind:`LinkedField`,name:`node`,plural:!1,selections:[f,l],storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`queue_position`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_size`,storageKey:null}],type:`ComputeSessionNode`,abstractKey:null},{kind:`InlineFragment`,selections:[y],type:`VFolder`,abstractKey:null},{kind:`InlineFragment`,selections:[y,ee,b,f],type:`VirtualFolderNode`,abstractKey:null}],type:`Node`,abstractKey:`__isNode`}],storageKey:null}],storageKey:null},m],storageKey:null},g,_]},params:{cacheID:`2a4134de1d795626f3a5d84401eb9e0b`,id:null,metadata:{},name:`VFolderNodeListPageQuery`,operationKind:`query`,text:`query VFolderNodeListPageQuery(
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
var He=de(),D=r(),Ue=`folder`,O=`path`,We=[{key:`name`,fields:[`name`],required:!0},{key:`status`,fields:[`status`]},{key:`host`,fields:[`host`]},{key:`ownership_type`,fields:[`ownershipType`]},{key:`owner`,fields:[`owner`]},{key:`usage_mode`,fields:[`usageMode`],defaultHidden:!0},{key:`num_files`,fields:[`numFiles`],defaultHidden:!0},{key:`cur_size`,fields:[`usageBytes`],defaultHidden:!0},{key:`cloneable`,fields:[`cloneable`],defaultHidden:!0},{key:`last_used`,fields:[`lastUsed`],defaultHidden:!0},{key:`created_at`,fields:[`createdAt`],defaultHidden:!0}],Ge=e=>{"use memo";let t=(0,Be.c)(28),{vfoldersFrgmt:n,columnOverrides:r,page:i,pageSize:a,total:o,pending:s,viewParams:c}=e,{pathname:u,search:d}=l(),f=(0,He.useFragment)(E,n),p;if(t[0]!==r||t[1]!==i||t[2]!==a||t[3]!==s||t[4]!==o||t[5]!==f){let e=m(ee(f),k);p=T({rows:e,columns:We,columnOverrides:r,page:i,pageSize:a,total:o,pending:s}),t[0]=r,t[1]=i,t[2]=a,t[3]=s,t[4]=o,t[5]=f,t[6]=p}else p=t[6];let h=p,g,_;if(t[7]!==d){let e=new URLSearchParams(d);g=e.get(Ue),_=e.get(O),t[7]=d,t[8]=g,t[9]=_}else g=t[8],_=t[9];let v=_,b;t[10]===h?b=t[11]:(b=()=>h,t[10]=h,t[11]=b);let x;t[12]!==i||t[13]!==a||t[14]!==u||t[15]!==s||t[16]!==c?(x=()=>Le(u,{...c,current:i,pageSize:a},s),t[12]=i,t[13]=a,t[14]=u,t[15]=s,t[16]=c,t[17]=x):x=t[17];let S;t[18]!==v||t[19]!==h||t[20]!==g||t[21]!==u||t[22]!==d?(S=()=>{let e=Ie(h.rows,g&&y(g).toLowerCase(),w(u,d,Ue,g??``));return e&&{...e,folderPath:v??null}},t[18]=v,t[19]=h,t[20]=g,t[21]=u,t[22]=d,t[23]=S):S=t[23];let te;return t[24]!==b||t[25]!==x||t[26]!==S?(te={noun:`vfolder`,plural:`folders`,rowFields:`Row fields: id (folder UUID), name, status, host, ownershipType (USER or GROUP), owner, usageMode, numFiles, usageBytes, cloneable, lastUsed, createdAt.`,currentMeaning:`the folder open in the file explorer, with folderPath being the directory shown inside it`,readRows:b,readViewState:x,readCurrent:S},t[24]=b,t[25]=x,t[26]=S,t[27]=te):te=t[27],Fe(te),null},Ke=e=>{"use memo";let t=(0,Be.c)(3),n=C(),r;return t[0]!==n||t[1]!==e?(r=n?(0,D.jsx)(Ge,{...e}):null,t[0]=n,t[1]=e,t[2]=r):r=t[2],r};function k(e){var t,n,r,i,a,o,s,c,l,u,d;return{id:e.entityId,name:((t=e.metadata)==null?void 0:t.name)??null,status:e.vfolderStatus??null,host:e.host??null,ownershipType:((n=e.accessControl)==null?void 0:n.ownershipType)??null,owner:(((r=e.accessControl)==null?void 0:r.ownershipType)===`USER`?(i=e.ownership)==null||(i=i.user)==null||(i=i.basicInfo)==null?void 0:i.email:(a=e.ownership)==null||(a=a.project)==null||(a=a.basicInfo)==null?void 0:a.name)??null,usageMode:((o=e.metadata)==null?void 0:o.usageMode)??null,numFiles:((s=e.usage)==null?void 0:s.numFiles)??null,usageBytes:((c=e.usage)==null||(c=c.usedBytes)==null?void 0:c.expr)??null,cloneable:((l=e.metadata)==null?void 0:l.cloneable)??null,lastUsed:((u=e.metadata)==null?void 0:u.lastUsed)??null,createdAt:((d=e.metadata)==null?void 0:d.createdAt)??null}}
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var A=e(t(),1),qe=`-created_at`,Je=[`active`,`deleted`],Ye=[`all`,`general`,`data`,`model`],Xe=[`READY`,`CLONING`,`DELETE_PENDING`,`DELETE_ONGOING`,`DELETE_COMPLETE`,`DELETE_ERROR`],Ze={general:{usageMode:{equals:`GENERAL`}},data:{usageMode:{equals:`DATA`}},model:{usageMode:{equals:`MODEL`}}},j=e=>{"use memo";let t=(0,Be.c)(272),n;t[0]===e?n=t[1]:({...n}=e,t[0]=e,t[1]=n);let{t:r}=le(),l=h(`vfolder`),y=be(),de;t[2]===y?de=t[3]:(de=Se(y),t[2]=y,t[3]=de);let C=de,{personalProject:he}=xe(),[Fe]=ve(),w=te(),Ie=(0,A.useDeferredValue)((C==null?void 0:C.id)??null),Le;t[4]===Ie?Le=t[5]:(Le=Ie?{id:Ie}:null,t[4]=Ie,t[5]=Le);let[T]=Me(Le),E;t[6]===Symbol.for(`react.memo_cache_sentinel`)?(E=s.withOptions({history:`replace`}),t[6]=E):E=t[6];let[,Ue]=a(`invitation`,E),[O,We]=ye(`table_column_overrides.VFolderNodeListPage`),Ge;t[7]===Symbol.for(`react.memo_cache_sentinel`)?(Ge=[],t[7]=Ge):Ge=t[7];let[k,j]=(0,A.useState)(Ge),[rt,it]=(0,A.useState)(y.id);rt!==y.id&&(it(y.id),j([]));let[at,ot]=p(!1),{toggle:M,setRight:st}=ot,[ct,lt]=p(!1),{toggle:N}=lt,[ut,dt]=p(!1),{toggle:P}=dt,[ft,pt]=p(!1),{toggle:F}=pt,mt;t[8]===Symbol.for(`react.memo_cache_sentinel`)?(mt={current:1,pageSize:10},t[8]=mt):mt=t[8];let{baiPaginationOption:I,tablePaginationOption:L,setTablePaginationOption:R}=Te(mt),ht,gt;t[9]===Symbol.for(`react.memo_cache_sentinel`)?(ht={order:c(ke),filter:i(Qe),statusCategory:c(Je).withDefault(`active`),mode:c(Ye).withDefault(`all`)},gt={history:`replace`},t[9]=ht,t[10]=gt):(ht=t[9],gt=t[10]);let[z,B]=o(ht,gt),V;t[11]!==z||t[12]!==L?(V={queryParams:z,tablePaginationOption:L},t[11]=z,t[12]=L,t[13]=V):V=t[13];let _t;t[14]!==z.statusCategory||t[15]!==V?(_t={[z.statusCategory]:V},t[14]=z.statusCategory,t[15]=V,t[16]=_t):_t=t[16];let vt=(0,A.useRef)(_t),yt,bt;t[17]!==z||t[18]!==L?(yt=()=>{vt.current[z.statusCategory]={queryParams:z,tablePaginationOption:L}},bt=[z,L],t[17]=z,t[18]=L,t[19]=yt,t[20]=bt):(yt=t[19],bt=t[20]),(0,A.useEffect)(yt,bt);let xt=Ze[z.mode],[St,H]=S(),Ct=z.statusCategory===`deleted`?Ae:Ee,U;t[21]===xt?U=t[22]:(U=xt?[xt]:[],t[21]=xt,t[22]=U);let W;t[23]===z.filter?W=t[24]:(W=z.filter?[z.filter]:[],t[23]=z.filter,t[24]=W);let wt;t[25]!==Ct||t[26]!==U||t[27]!==W?(wt={AND:[Ct,...U,...W]},t[25]=Ct,t[26]=U,t[27]=W,t[28]=wt):wt=t[28];let Tt=wt,Et;t[29]===H?Et=t[30]:(Et=()=>{H()},t[29]=H,t[30]=Et);let Dt=(0,A.useEffectEvent)(Et),Ot;t[31]===Dt?Ot=t[32]:(Ot=()=>{Dt()},t[31]=Dt,t[32]=Ot);let kt;t[33]===T.length?kt=t[34]:(kt=[T.length],t[33]=T.length,t[34]=kt),(0,A.useEffect)(Ot,kt),Ne(st);let At;t[35]!==Fe||t[36]!==C?(At=C?{project:[{value:C.id}]}:{user:[{value:Fe.uuid}]},t[35]=Fe,t[36]=C,t[37]=At):At=t[37];let jt=At,Mt=I.offset,Nt=I.limit,Pt=z.order||qe,G;t[38]===Pt?G=t[39]:(G=u(Pt),t[38]=Pt,t[39]=G);let Ft;t[40]!==I.limit||t[41]!==I.offset||t[42]!==Tt||t[43]!==G||t[44]!==jt?(Ft={scope:jt,offset:Mt,limit:Nt,filter:Tt,orderBy:G,filterForActiveCount:Ee,filterForDeletedCount:Ae},t[40]=I.limit,t[41]=I.offset,t[42]=Tt,t[43]=G,t[44]=jt,t[45]=Ft):Ft=t[45];let It=Ft,Lt=(0,A.useDeferredValue)(It),Rt=(0,A.useDeferredValue)(St),zt=Rt===`first`?`store-and-network`:`network-only`,Bt;t[46]!==Rt||t[47]!==zt?(Bt={fetchPolicy:zt,fetchKey:Rt},t[46]=Rt,t[47]=zt,t[48]=Bt):Bt=t[48];let Vt=(0,He.useLazyLoadQuery)(Ve,Lt,Bt),K,q;t[49]===Vt?(K=t[50],q=t[51]):({scopedVFoldersV2:q,...K}=Vt,t[49]=Vt,t[50]=K,t[51]=q);let Ht;t[52]===(q==null?void 0:q.edges)?Ht=t[53]:(Ht=ee(m(q==null?void 0:q.edges,`node`)),t[52]=q==null?void 0:q.edges,t[53]=Ht);let J=Ht,Y;t[54]===r?Y=t[55]:(Y=r(`data.Folders`),t[54]=r,t[55]=Y);let X;t[56]===r?X=t[57]:(X=r(`data.CreateFolder`),t[56]=r,t[57]=X);let Z;t[58]===M?Z=t[59]:(Z=()=>{M()},t[58]=M,t[59]=Z);let Q;t[60]!==X||t[61]!==Z?(Q=(0,D.jsx)(ie,{variant:`primary`,label:X,onClick:Z}),t[60]=X,t[61]=Z,t[62]=Q):Q=t[62];let Ut=z.statusCategory,Wt;t[63]!==B||t[64]!==R?(Wt=e=>{let t=vt.current[e]||{mode:`all`};B(null),B({...t.queryParams,statusCategory:e}),R(t.tablePaginationOption||{current:1}),j([])},t[63]=B,t[64]=R,t[65]=Wt):Wt=t[65];let Gt;t[66]!==T.length||t[67]!==Ue||t[68]!==r?(Gt=T.length>0?(0,D.jsx)(re,{href:`#`,onClick:e=>{e.preventDefault(),Ue(`true`)},children:`${r(`data.invitation.PendingInvitations`)} (${T.length})`}):void 0,t[66]=T.length,t[67]=Ue,t[68]=r,t[69]=Gt):Gt=t[69];let Kt;t[70]===r?Kt=t[71]:(Kt=r(`data.Active`),t[70]=r,t[71]=Kt);let qt;t[72]===Kt?qt=t[73]:(qt=[`active`,Kt],t[72]=Kt,t[73]=qt);let Jt;t[74]===r?Jt=t[75]:(Jt=r(`data.folders.TrashBin`),t[74]=r,t[75]=Jt);let Yt;t[76]===Jt?Yt=t[77]:(Yt=[`deleted`,Jt],t[76]=Jt,t[77]=Yt);let Xt;t[78]!==qt||t[79]!==Yt?(Xt=[qt,Yt],t[78]=qt,t[79]=Yt,t[80]=Xt):Xt=t[80];let Zt=Xt,Qt;t[81]!==K||t[82]!==z.statusCategory||t[83]!==Zt?(Qt=Zt.map(e=>{var t;let[n,r]=e;return{key:n,label:r,endContent:(0,D.jsx)(ue,{count:(t=K[n])==null?void 0:t.count,selected:z.statusCategory===n})}}),t[81]=K,t[82]=z.statusCategory,t[83]=Zt,t[84]=Qt):Qt=t[84];let $t;t[85]!==z.statusCategory||t[86]!==Wt||t[87]!==Gt||t[88]!==Qt?($t=(0,D.jsx)(we,{activeKey:Ut,onChange:Wt,tabBarExtraContent:Gt,items:Qt}),t[85]=z.statusCategory,t[86]=Wt,t[87]=Gt,t[88]=Qt,t[89]=$t):$t=t[89];let en;t[90]===Symbol.for(`react.memo_cache_sentinel`)?(en={flexShrink:1},t[90]=en):en=t[90];let tn=z.mode,nn;t[91]!==B||t[92]!==R?(nn=e=>{B({mode:e}),R({current:1}),j([])},t[91]=B,t[92]=R,t[93]=nn):nn=t[93];let rn;if(t[94]!==w.enableModelFolders||t[95]!==w.fasttrackEndpoint||t[96]!==r){let e;t[98]!==w.fasttrackEndpoint||t[99]!==r?(e=w.fasttrackEndpoint&&{label:r(`data.Pipeline`),value:`data`},t[98]=w.fasttrackEndpoint,t[99]=r,t[100]=e):e=t[100];let n;t[101]!==w.enableModelFolders||t[102]!==r?(n=w.enableModelFolders&&{label:r(`data.Models`),value:`model`},t[101]=w.enableModelFolders,t[102]=r,t[103]=n):n=t[103],rn=v([{label:r(`data.All`),value:`all`},{label:r(`data.General`),value:`general`},e,n]).map($e),t[94]=w.enableModelFolders,t[95]=w.fasttrackEndpoint,t[96]=r,t[97]=rn}else rn=t[97];let an;t[104]!==z.mode||t[105]!==nn||t[106]!==rn?(an=(0,D.jsx)(me,{value:tn,onChange:nn,children:rn}),t[104]=z.mode,t[105]=nn,t[106]=rn,t[107]=an):an=t[107];let on;t[108]===r?on=t[109]:(on=r(`data.folders.Name`),t[108]=r,t[109]=on);let sn;t[110]===on?sn=t[111]:(sn={key:`name`,propertyLabel:on,type:`string`},t[110]=on,t[111]=sn);let cn;t[112]===r?cn=t[113]:(cn=r(`data.folders.Status`),t[112]=r,t[113]=cn);let ln;t[114]===Symbol.for(`react.memo_cache_sentinel`)?(ln=m([...Xe],et),t[114]=ln):ln=t[114];let un;t[115]===cn?un=t[116]:(un={key:`status`,propertyLabel:cn,type:`enum`,strictSelection:!0,defaultOperator:`equals`,options:ln},t[115]=cn,t[116]=un);let dn;t[117]===r?dn=t[118]:(dn=r(`data.folders.Location`),t[117]=r,t[118]=dn);let fn;t[119]===dn?fn=t[120]:(fn={key:`host`,propertyLabel:dn,type:`string`},t[119]=dn,t[120]=fn);let pn;t[121]===r?pn=t[122]:(pn=r(`data.folders.Cloneable`),t[121]=r,t[122]=pn);let mn;t[123]===pn?mn=t[124]:(mn={key:`cloneable`,propertyLabel:pn,type:`boolean`},t[123]=pn,t[124]=mn);let hn;t[125]===r?hn=t[126]:(hn=r(`autoMount.AutoMount`),t[125]=r,t[126]=hn);let gn;t[127]===hn?gn=t[128]:(gn={key:`autoMounts.exists`,propertyLabel:hn,type:`boolean`},t[127]=hn,t[128]=gn);let _n;t[129]!==l||t[130]!==r?(_n=l?[{key:`labels.some.key`,propertyLabel:r(`entityLabel.LabelKey`),type:`string`},{key:`labels.some.value`,propertyLabel:r(`entityLabel.LabelValue`),type:`string`}]:[],t[129]=l,t[130]=r,t[131]=_n):_n=t[131];let vn;t[132]!==sn||t[133]!==un||t[134]!==fn||t[135]!==mn||t[136]!==gn||t[137]!==_n?(vn=[sn,un,fn,mn,gn,..._n],t[132]=sn,t[133]=un,t[134]=fn,t[135]=mn,t[136]=gn,t[137]=_n,t[138]=vn):vn=t[138];let yn=z.filter??void 0,bn;t[139]!==B||t[140]!==R?(bn=e=>{B({filter:e??null}),R({current:1}),j([])},t[139]=B,t[140]=R,t[141]=bn):bn=t[141];let xn;t[142]!==vn||t[143]!==yn||t[144]!==bn?(xn=(0,D.jsx)(fe,{"data-testid":`vfolder-filter`,filterProperties:vn,value:yn,onChange:bn}),t[142]=vn,t[143]=yn,t[144]=bn,t[145]=xn):xn=t[145];let Sn;t[146]!==an||t[147]!==xn?(Sn=(0,D.jsxs)(ae,{gap:3,align:`start`,style:en,wrap:`wrap`,children:[an,xn]}),t[146]=an,t[147]=xn,t[148]=Sn):Sn=t[148];let Cn;t[149]!==z.statusCategory||t[150]!==k||t[151]!==r||t[152]!==N||t[153]!==H?(Cn=k.length>0&&z.statusCategory===`active`&&(0,D.jsxs)(ae,{gap:1,align:`center`,children:[(0,D.jsx)(pe,{count:k.length,onClearSelection:()=>j([])}),(0,D.jsx)(_e,{entityType:`vfolder`,targets:k.map(tt),onLabelsChanged:()=>H()}),(0,D.jsx)(ne,{label:r(`data.folders.MoveToTrash`),tooltip:r(`data.folders.MoveToTrash`),icon:(0,D.jsx)(ce,{color:`var(--color-error)`}),variant:`ghost`,onClick:()=>{N()}})]}),t[149]=z.statusCategory,t[150]=k,t[151]=r,t[152]=N,t[153]=H,t[154]=Cn):Cn=t[154];let wn;t[155]!==z.statusCategory||t[156]!==k.length||t[157]!==r||t[158]!==F||t[159]!==P?(wn=k.length>0&&z.statusCategory===`deleted`&&(0,D.jsxs)(ae,{gap:1,align:`center`,children:[(0,D.jsx)(pe,{count:k.length,onClearSelection:()=>j([])}),(0,D.jsx)(ne,{label:r(`data.folders.Restore`),tooltip:r(`data.folders.Restore`),icon:(0,D.jsx)(se,{}),variant:`ghost`,onClick:()=>{P()}}),(0,D.jsx)(ne,{label:r(`data.folders.Delete`),tooltip:r(`data.folders.Delete`),icon:(0,D.jsx)(ce,{color:`var(--color-error)`}),variant:`ghost`,onClick:()=>{F()}})]}),t[155]=z.statusCategory,t[156]=k.length,t[157]=r,t[158]=F,t[159]=P,t[160]=wn):wn=t[160];let Tn=Lt!==It||Rt!==St,En;t[161]===H?En=t[162]:(En=e=>{H(e)},t[161]=H,t[162]=En);let Dn;t[163]!==St||t[164]!==Tn||t[165]!==En?(Dn=(0,D.jsx)(Ce,{settingId:`vfolder-list`,loading:Tn,value:St,onChange:En}),t[163]=St,t[164]=Tn,t[165]=En,t[166]=Dn):Dn=t[166];let On;t[167]!==Cn||t[168]!==wn||t[169]!==Dn?(On=(0,D.jsxs)(ae,{gap:2,children:[Cn,wn,Dn]}),t[167]=Cn,t[168]=wn,t[169]=Dn,t[170]=On):On=t[170];let $;t[171]!==Sn||t[172]!==On?($=(0,D.jsxs)(ae,{justify:`between`,wrap:`wrap`,gap:3,children:[Sn,On]}),t[171]=Sn,t[172]=On,t[173]=$):$=t[173];let kn=q==null?void 0:q.count,An=Lt!==It,jn;t[174]===z.filter?jn=t[175]:(jn=z.filter?JSON.stringify(z.filter):null,t[174]=z.filter,t[175]=jn);let Mn;t[176]!==z||t[177]!==jn?(Mn={...z,filter:jn},t[176]=z,t[177]=jn,t[178]=Mn):Mn=t[178];let Nn;t[179]!==O||t[180]!==kn||t[181]!==An||t[182]!==Mn||t[183]!==L.current||t[184]!==L.pageSize||t[185]!==J?(Nn=(0,D.jsx)(Ke,{vfoldersFrgmt:J,columnOverrides:O,page:L.current,pageSize:L.pageSize,total:kn,pending:An,viewParams:Mn}),t[179]=O,t[180]=kn,t[181]=An,t[182]=Mn,t[183]=L.current,t[184]=L.pageSize,t[185]=J,t[186]=Nn):Nn=t[186];let Pn;t[187]===Symbol.for(`react.memo_cache_sentinel`)?(Pn=(0,D.jsx)(f,{rows:4}),t[187]=Pn):Pn=t[187];let Fn=z.order,In=Lt!==It,Ln;if(t[188]!==k||t[189]!==J){let e;t[191]===J?e=t[192]:(e=e=>{d(e,J,j)},t[191]=J,t[192]=e);let n;t[193]===k?n=t[194]:(n=m(k,nt),t[193]=k,t[194]=n),Ln={type:`checkbox`,preserveSelectedRowKeys:!0,getCheckboxProps(e){return{disabled:De(e.vfolderStatus)&&e.vfolderStatus!==`DELETE_PENDING`}},onChange:e,selectedRowKeys:n},t[188]=k,t[189]=J,t[190]=Ln}else Ln=t[190];let Rn=(q==null?void 0:q.count)??0,zn;t[195]!==R||t[196]!==Rn||t[197]!==L.current||t[198]!==L.pageSize?(zn={pageSize:L.pageSize,current:L.current,total:Rn,onChange(e,t){b(e)&&b(t)&&R({current:e,pageSize:t})}},t[195]=R,t[196]=Rn,t[197]=L.current,t[198]=L.pageSize,t[199]=zn):zn=t[199];let Bn;t[200]===B?Bn=t[201]:(Bn=e=>{B({order:e??null})},t[200]=B,t[201]=Bn);let Vn;t[202]===H?Vn=t[203]:(Vn=()=>H(),t[202]=H,t[203]=Vn);let Hn;t[204]!==B||t[205]!==R?(Hn=e=>{B({filter:ge(e)}),R({current:1}),j([])},t[204]=B,t[205]=R,t[206]=Hn):Hn=t[206];let Un;t[207]===H?Un=t[208]:(Un=e=>{j(t=>_(t,t=>t.id!==e)),H()},t[207]=H,t[208]=Un);let Wn;t[209]!==O||t[210]!==We?(Wn={columnOverrides:O,onColumnOverridesChange:We},t[209]=O,t[210]=We,t[211]=Wn):Wn=t[211];let Gn;t[212]!==C||t[213]!==z.order||t[214]!==In||t[215]!==Ln||t[216]!==zn||t[217]!==Bn||t[218]!==Vn||t[219]!==Hn||t[220]!==Un||t[221]!==Wn||t[222]!==J?(Gn=(0,D.jsx)(A.Suspense,{fallback:Pn,children:(0,D.jsx)(je,{order:Fn,loading:In,project:C,vfoldersFrgmt:J,rowSelection:Ln,pagination:zn,onChangeOrder:Bn,onLabelsChanged:Vn,onLabelClick:Hn,onRemoveRow:Un,tableSettings:Wn})}),t[212]=C,t[213]=z.order,t[214]=In,t[215]=Ln,t[216]=zn,t[217]=Bn,t[218]=Vn,t[219]=Hn,t[220]=Un,t[221]=Wn,t[222]=J,t[223]=Gn):Gn=t[223];let Kn;t[224]!==$||t[225]!==Nn||t[226]!==Gn?(Kn=(0,D.jsxs)(oe,{align:`stretch`,gap:3,children:[$,Nn,Gn]}),t[224]=$,t[225]=Nn,t[226]=Gn,t[227]=Kn):Kn=t[227];let qn;t[228]!==Y||t[229]!==Q||t[230]!==$t||t[231]!==Kn?(qn=(0,D.jsxs)(x,{title:Y,extra:Q,children:[$t,Kn]}),t[228]=Y,t[229]=Q,t[230]=$t,t[231]=Kn,t[232]=qn):qn=t[232];let Jn=y.id===(he==null?void 0:he.id)?`USER`:`PROJECT`,Yn=z.mode===`model`?`model`:`general`,Xn;t[233]===Yn?Xn=t[234]:(Xn={usage_mode:Yn},t[233]=Yn,t[234]=Xn);let Zn;t[235]!==M||t[236]!==H?(Zn=e=>{e&&H(),M()},t[235]=M,t[236]=H,t[237]=Zn):Zn=t[237];let Qn;t[238]!==at||t[239]!==C||t[240]!==Jn||t[241]!==Xn||t[242]!==Zn?(Qn=(0,D.jsx)(Pe,{open:at,project:C,autoMountScopeType:Jn,initialValues:Xn,onRequestClose:Zn}),t[238]=at,t[239]=C,t[240]=Jn,t[241]=Xn,t[242]=Zn,t[243]=Qn):Qn=t[243];let $n;t[244]!==N||t[245]!==H?($n=(e,t)=>{e&&H(),t&&j(e=>_(e,e=>g(t,e.id))),N()},t[244]=N,t[245]=H,t[246]=$n):$n=t[246];let er;t[247]!==ct||t[248]!==k||t[249]!==$n?(er=(0,D.jsx)(Re,{vfolderFrgmts:k,open:ct,onRequestClose:$n}),t[247]=ct,t[248]=k,t[249]=$n,t[250]=er):er=t[250];let tr;t[251]!==P||t[252]!==H?(tr=e=>{e&&(H(),j([])),P()},t[251]=P,t[252]=H,t[253]=tr):tr=t[253];let nr;t[254]!==ut||t[255]!==k||t[256]!==tr?(nr=(0,D.jsx)(ze,{vfolderFrgmts:k,open:ut,onRequestClose:tr}),t[254]=ut,t[255]=k,t[256]=tr,t[257]=nr):nr=t[257];let rr;t[258]!==F||t[259]!==H?(rr=e=>{e&&(H(),j([])),F()},t[258]=F,t[259]=H,t[260]=rr):rr=t[260];let ir;t[261]!==ft||t[262]!==k||t[263]!==rr?(ir=(0,D.jsx)(Oe,{vfolderFrgmts:k,open:ft,onRequestClose:rr}),t[261]=ft,t[262]=k,t[263]=rr,t[264]=ir):ir=t[264];let ar;return t[265]!==n||t[266]!==er||t[267]!==nr||t[268]!==ir||t[269]!==qn||t[270]!==Qn?(ar=(0,D.jsxs)(oe,{align:`stretch`,gap:5,...n,children:[qn,Qn,er,nr,ir]}),t[265]=n,t[266]=er,t[267]=nr,t[268]=ir,t[269]=qn,t[270]=Qn,t[271]=ar):ar=t[271],ar};function Qe(e){return e}function $e(e){return(0,D.jsx)(he,{value:e.value,label:e.label},e.value)}function et(e){return{label:e,value:e}}function tt(e){var t;return{entityId:e.entityId,name:((t=e.metadata)==null?void 0:t.name)??void 0}}function nt(e){return e.id}export{j as default};

import{a as e}from"./rolldown-runtime-BWaJ3C7D.js";import{a as t,i as n,r}from"./framework-CVPMN6D0.js";import{S as i,c as a,l as o,o as s,s as c,u as l}from"./router-BAVgsFoR.js";import{d as u,y as d}from"./helper-DVZEHe3d.js";import{En as f,F as p,Lt as m,Qn as h,Wn as g,dr as _,or as v,ot as y,rr as b,rt as x,st as ee,tn as te,ur as ne,wt as re}from"./ui-Cg3KFr3t.js";import{d as ie}from"./useWebUIConfig-CecnOIvh.js";import{Ii as ae,Ir as oe,Li as se,_i as ce,ca as le,gi as ue}from"./astryx-DnmuxL1V.js";import{M as de,s as fe}from"./icons-B-SagFF4.js";import{t as pe}from"./i18n-tvR15jpE.js";import{t as me}from"./BAITabCountBadge-Bn_THbhj.js";import{t as he}from"./relay-B3Lw2zIC.js";import{t as ge}from"./BAIGraphQLPropertyFilter-B_go_SoC.js";import{t as _e}from"./BAIQuestionIconWithTooltip-etZcS6QL.js";import{t as ve}from"./BAISelectionLabel-DekTTcZp.js";import{t as S}from"./useWebMCPTool-1Y3IXswX.js";import{n as ye,t as be}from"./BAISegmentedControlItem-bJJvzY5i.js";import{i as xe}from"./BAIEntityLabelCell-DIq80DOT.js";import{t as Se}from"./BAIEntityLabelBulkEditButton-DiRyiuVY.js";import{f as Ce,k as we}from"./DefaultProviders-CzhMJg0D.js";import{A as Te,D as Ee,g as De,t as Oe}from"./index-DaK1R0r2.js";import{t as ke}from"./AutoUpdateFetchKeyButton--Ebw5nWT.js";import{t as Ae}from"./BAITabs-C3xXb0jo.js";import{n as je}from"./reactPaginationQueryOptions-lEmUyH_X.js";import{a as Me,c as Ne,i as Pe,n as Fe,s as Ie,t as Le}from"./VFolderNodesV2-Cu-fgG68.js";import{t as Re}from"./useVFolderInvitations-5Cs3k-Ss.js";import{n as ze}from"./useCreateActionArrival-C2TwJjUn.js";import{t as Be}from"./FolderCreateModal-XZjS2VRb.js";import{a as Ve,i as He,n as C,o as w,s as Ue}from"./webmcpPageTools-DrjHRAoj.js";import{n as We,t as Ge}from"./RestoreVFolderModalV2-BRxWGiyG.js";var Ke=n(),qe=(function(){var e={defaultValue:null,kind:`LocalArgument`,name:`filter`},t={defaultValue:null,kind:`LocalArgument`,name:`filterForActiveCount`},n={defaultValue:null,kind:`LocalArgument`,name:`filterForDeletedCount`},r={defaultValue:null,kind:`LocalArgument`,name:`limit`},i={defaultValue:null,kind:`LocalArgument`,name:`offset`},a={defaultValue:null,kind:`LocalArgument`,name:`orderBy`},o={defaultValue:null,kind:`LocalArgument`,name:`scope`},s={kind:`Variable`,name:`scope`,variableName:`scope`},c=[{kind:`Variable`,name:`filter`,variableName:`filter`},{kind:`Variable`,name:`limit`,variableName:`limit`},{kind:`Variable`,name:`offset`,variableName:`offset`},{kind:`Variable`,name:`orderBy`,variableName:`orderBy`},s],l={alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},u={alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},d={alias:`vfolderStatus`,args:null,kind:`ScalarField`,name:`status`,storageKey:null},f={alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null},p=[f],m={alias:null,args:null,kind:`ScalarField`,name:`count`,storageKey:null},h=[m],g={alias:`active`,args:[{kind:`Variable`,name:`filter`,variableName:`filterForActiveCount`},s],concreteType:`VFolderConnection`,kind:`LinkedField`,name:`scopedVFoldersV2`,plural:!1,selections:h,storageKey:null},_={alias:`deleted`,args:[{kind:`Variable`,name:`filter`,variableName:`filterForDeletedCount`},s],concreteType:`VFolderConnection`,kind:`LinkedField`,name:`scopedVFoldersV2`,plural:!1,selections:h,storageKey:null},v={alias:null,args:null,kind:`ScalarField`,name:`__typename`,storageKey:null},y={alias:null,args:null,kind:`ScalarField`,name:`status`,storageKey:null},b={alias:null,args:null,kind:`ScalarField`,name:`row_id`,storageKey:null};return{fragment:{argumentDefinitions:[e,t,n,r,i,a,o],kind:`Fragment`,metadata:null,name:`VFolderNodeListPageQuery`,selections:[{alias:null,args:c,concreteType:`VFolderConnection`,kind:`LinkedField`,name:`scopedVFoldersV2`,plural:!1,selections:[{kind:`RequiredField`,field:{alias:null,args:null,concreteType:`VFolderEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{kind:`RequiredField`,field:{alias:null,args:null,concreteType:`VFolder`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{kind:`RequiredField`,field:l,action:`THROW`},u,d,{alias:null,args:null,concreteType:`VFolderMetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:p,storageKey:null},{args:null,kind:`FragmentSpread`,name:`VFolderNodesV2Fragment`},{args:null,kind:`FragmentSpread`,name:`WebMCPVFolderListToolsFragment`},{args:null,kind:`FragmentSpread`,name:`DeleteVFolderModalV2Fragment`},{args:null,kind:`FragmentSpread`,name:`DeleteForeverVFolderModalV2Fragment`},{args:null,kind:`FragmentSpread`,name:`RestoreVFolderModalV2Fragment`}],storageKey:null},action:`THROW`}],storageKey:null},action:`THROW`},m],storageKey:null},g,_],type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[o,i,r,e,a,t,n],kind:`Operation`,name:`VFolderNodeListPageQuery`,selections:[{alias:null,args:c,concreteType:`VFolderConnection`,kind:`LinkedField`,name:`scopedVFoldersV2`,plural:!1,selections:[{alias:null,args:null,concreteType:`VFolderEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`VFolder`,kind:`LinkedField`,name:`node`,plural:!1,selections:[l,u,d,{alias:null,args:null,concreteType:`VFolderMetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[f,{alias:null,args:null,kind:`ScalarField`,name:`usageMode`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`quotaScopeId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`createdAt`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`lastUsed`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cloneable`,storageKey:null}],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`host`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`unmanagedPath`,storageKey:null},{alias:null,args:null,concreteType:`VFolderAccessControlInfo`,kind:`LinkedField`,name:`accessControl`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`permission`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`ownershipType`,storageKey:null}],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`permissions`,storageKey:null},{alias:null,args:null,concreteType:`VFolderQuotaInfo`,kind:`LinkedField`,name:`quota`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`maxFiles`,storageKey:null},{alias:null,args:null,concreteType:`BinarySizeInfo`,kind:`LinkedField`,name:`maxSize`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`expr`,storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`VFolderOwnershipInfo`,kind:`LinkedField`,name:`ownership`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`userId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`projectId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`creatorEmail`,storageKey:null},{alias:null,args:null,concreteType:`UserV2`,kind:`LinkedField`,name:`user`,plural:!1,selections:[{alias:null,args:null,concreteType:`UserV2BasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`email`,storageKey:null}],storageKey:null},l],storageKey:null},{alias:null,args:null,concreteType:`ProjectV2`,kind:`LinkedField`,name:`project`,plural:!1,selections:[{alias:null,args:null,concreteType:`ProjectBasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:p,storageKey:null},l],storageKey:null}],storageKey:null},{alias:null,args:[{kind:`Literal`,name:`limit`,value:100}],concreteType:`EntityLabelConnection`,kind:`LinkedField`,name:`entityLabels`,plural:!1,selections:[{alias:null,args:null,concreteType:`EntityLabelEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`EntityLabel`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`key`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`value`,storageKey:null},l,{alias:null,args:null,kind:`ScalarField`,name:`fieldId`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:`entityLabels(limit:100)`},{alias:null,args:[{kind:`Literal`,name:`limit`,value:1}],concreteType:`VFolderAutoMountConnection`,kind:`LinkedField`,name:`vfolderAutoMounts`,plural:!1,selections:[{alias:null,args:null,concreteType:`VFolderAutoMountEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`VFolderAutoMount`,kind:`LinkedField`,name:`node`,plural:!1,selections:[l,u,{alias:null,args:null,kind:`ScalarField`,name:`scopeType`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`scopeId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`mountDestination`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`subpath`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`mountPermission`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:`vfolderAutoMounts(limit:1)`},{kind:`InlineFragment`,selections:[{kind:`InlineFragment`,selections:[v,y,f,b,{alias:null,args:null,kind:`ScalarField`,name:`status_info`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`status_data`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`type`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`access_key`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`service_ports`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`commit_status`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`user_id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`scaling_group`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`project_id`,storageKey:null},{alias:null,args:null,concreteType:`KernelConnection`,kind:`LinkedField`,name:`kernel_nodes`,plural:!1,selections:[{alias:null,args:null,concreteType:`KernelEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`KernelNode`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`container_id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`agent_id`,storageKey:null},l,b,{alias:null,args:null,kind:`ScalarField`,name:`cluster_idx`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_role`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_hostname`,storageKey:null},y],storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`vfolder_mounts`,storageKey:null},{alias:null,args:null,concreteType:`VirtualFolderConnection`,kind:`LinkedField`,name:`vfolder_nodes`,plural:!1,selections:[{alias:null,args:null,concreteType:`VirtualFolderEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`VirtualFolderNode`,kind:`LinkedField`,name:`node`,plural:!1,selections:[f,l],storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`queue_position`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_size`,storageKey:null}],type:`ComputeSessionNode`,abstractKey:null},{kind:`InlineFragment`,selections:[v],type:`VFolder`,abstractKey:null},{kind:`InlineFragment`,selections:[v,y,b,f],type:`VirtualFolderNode`,abstractKey:null}],type:`Node`,abstractKey:`__isNode`}],storageKey:null}],storageKey:null},m],storageKey:null},g,_]},params:{cacheID:`0a998f5764cb6859a253c99aa3df5417`,id:null,metadata:{},name:`VFolderNodeListPageQuery`,operationKind:`query`,text:`query VFolderNodeListPageQuery(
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
`}}})();qe.hash=`be1bd74ffffaaacd8623ee623748c0d6`;var T=(function(){var e={alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null};return{argumentDefinitions:[],kind:`Fragment`,metadata:{plural:!0},name:`WebMCPVFolderListToolsFragment`,selections:[{alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},{alias:`vfolderStatus`,args:null,kind:`ScalarField`,name:`status`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`host`,storageKey:null},{alias:null,args:null,concreteType:`VFolderMetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[e,{alias:null,args:null,kind:`ScalarField`,name:`usageMode`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`createdAt`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`lastUsed`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cloneable`,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`VFolderAccessControlInfo`,kind:`LinkedField`,name:`accessControl`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`ownershipType`,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`VFolderOwnershipInfo`,kind:`LinkedField`,name:`ownership`,plural:!1,selections:[{alias:null,args:null,concreteType:`UserV2`,kind:`LinkedField`,name:`user`,plural:!1,selections:[{alias:null,args:null,concreteType:`UserV2BasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`email`,storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`ProjectV2`,kind:`LinkedField`,name:`project`,plural:!1,selections:[{alias:null,args:null,concreteType:`ProjectBasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:[e],storageKey:null}],storageKey:null}],storageKey:null}],type:`VFolder`,abstractKey:null}})();T.hash=`9724cd514da18bb3e9dc2a929960eaa0`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var Je=he(),E=r(),D=`folder`,Ye=`path`,Xe=[{key:`name`,fields:[`name`],required:!0},{key:`status`,fields:[`status`]},{key:`host`,fields:[`host`]},{key:`ownership_type`,fields:[`ownershipType`]},{key:`owner`,fields:[`owner`]},{key:`project`,fields:[`project`]},{key:`usage_mode`,fields:[`usageMode`]},{key:`cloneable`,fields:[`cloneable`],defaultHidden:!0},{key:`last_used`,fields:[`lastUsed`],defaultHidden:!0},{key:`created_at`,fields:[`createdAt`],defaultHidden:!0}],O=e=>{"use memo";let t=(0,Ke.c)(28),{vfoldersFrgmt:n,columnOverrides:r,page:a,pageSize:o,total:s,pending:c,viewParams:l}=e,{pathname:u,search:d}=i(),f=(0,Je.useFragment)(T,n),p;if(t[0]!==r||t[1]!==a||t[2]!==o||t[3]!==c||t[4]!==s||t[5]!==f){let e=ne(ee(f),Qe);p=Ue({rows:e,columns:Xe,columnOverrides:r,page:a,pageSize:o,total:s,pending:c}),t[0]=r,t[1]=a,t[2]=o,t[3]=c,t[4]=s,t[5]=f,t[6]=p}else p=t[6];let m=p,h,g;if(t[7]!==d){let e=new URLSearchParams(d);h=e.get(D),g=e.get(Ye),t[7]=d,t[8]=h,t[9]=g}else h=t[8],g=t[9];let _=g,v;t[10]===m?v=t[11]:(v=()=>m,t[10]=m,t[11]=v);let y;t[12]!==a||t[13]!==o||t[14]!==u||t[15]!==c||t[16]!==l?(y=()=>w(u,{...l,current:a,pageSize:o},c),t[12]=a,t[13]=o,t[14]=u,t[15]=c,t[16]=l,t[17]=y):y=t[17];let b;t[18]!==_||t[19]!==m||t[20]!==h||t[21]!==u||t[22]!==d?(b=()=>{let e=C(m.rows,h&&x(h).toLowerCase(),He(u,d,D,h??``));return e&&{...e,folderPath:_??null}},t[18]=_,t[19]=m,t[20]=h,t[21]=u,t[22]=d,t[23]=b):b=t[23];let te;return t[24]!==v||t[25]!==y||t[26]!==b?(te={noun:`vfolder`,plural:`folders`,rowFields:`Row fields: id (folder UUID), name, status, host, ownershipType (USER or GROUP), owner, project (name of the owning project), usageMode, cloneable, lastUsed, createdAt.`,currentMeaning:`the folder open in the file explorer, with folderPath being the directory shown inside it`,readRows:v,readViewState:y,readCurrent:b},t[24]=v,t[25]=y,t[26]=b,t[27]=te):te=t[27],Ve(te),null},Ze=e=>{"use memo";let t=(0,Ke.c)(3),n=S(),r;return t[0]!==n||t[1]!==e?(r=n?(0,E.jsx)(O,{...e}):null,t[0]=n,t[1]=e,t[2]=r):r=t[2],r};function Qe(e){var t,n,r,i,a,o,s,c,l,u;return{id:e.entityId,name:((t=e.metadata)==null?void 0:t.name)??null,status:e.vfolderStatus??null,host:e.host??null,ownershipType:((n=e.accessControl)==null?void 0:n.ownershipType)??null,owner:(((r=e.accessControl)==null?void 0:r.ownershipType)===`USER`?(i=e.ownership)==null||(i=i.user)==null||(i=i.basicInfo)==null?void 0:i.email:(a=e.ownership)==null||(a=a.project)==null||(a=a.basicInfo)==null?void 0:a.name)??null,project:((o=e.ownership)==null||(o=o.project)==null||(o=o.basicInfo)==null?void 0:o.name)??null,usageMode:((s=e.metadata)==null?void 0:s.usageMode)??null,cloneable:((c=e.metadata)==null?void 0:c.cloneable)??null,lastUsed:((l=e.metadata)==null?void 0:l.lastUsed)??null,createdAt:((u=e.metadata)==null?void 0:u.createdAt)??null}}
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var k=e(t(),1),$e=`-created_at`,et=[`active`,`deleted`],tt=[`all`,`current`,`personal`],nt=[`READY`,`CLONING`,`DELETE_PENDING`,`DELETE_ONGOING`,`DELETE_COMPLETE`,`DELETE_ERROR`],rt=e=>{"use memo";var t,n;let r=(0,Ke.c)(297),i;r[0]===e?i=r[1]:({...i}=e,r[0]=e,r[1]=i);let{t:x}=pe(),he=te(`vfolder`),S=Ee(),Ve=Te().isMissing,He;r[2]===S?He=r[3]:(He=Oe(S),r[2]=S,r[3]=He);let C=He,{personalProject:w}=De(),[Ue]=Ce(),T=ie(),D=(0,k.useId)(),Ye=(0,k.useDeferredValue)((C==null?void 0:C.id)??null),Xe;r[4]===Ye?Xe=r[5]:(Xe=Ye?{id:Ye}:null,r[4]=Ye,r[5]=Xe);let[O]=Re(Xe),Qe;r[6]===Symbol.for(`react.memo_cache_sentinel`)?(Qe=c.withOptions({history:`replace`}),r[6]=Qe):Qe=r[6];let[,rt]=o(`invitation`,Qe),[A,lt]=we(`table_column_overrides.VFolderNodeListPage`),ut;r[7]===Symbol.for(`react.memo_cache_sentinel`)?(ut=[],r[7]=ut):ut=r[7];let[j,M]=(0,k.useState)(ut),[dt,ft]=(0,k.useState)(S.id);dt!==S.id&&(ft(S.id),M([]));let[pt,mt]=m(!1),{toggle:N,setRight:ht}=mt,[gt,_t]=m(!1),{toggle:P}=_t,[vt,yt]=m(!1),{toggle:F}=yt,[bt,xt]=m(!1),{toggle:St}=xt,Ct;r[8]===Symbol.for(`react.memo_cache_sentinel`)?(Ct={current:1,pageSize:10},r[8]=Ct):Ct=r[8];let{baiPaginationOption:wt,tablePaginationOption:I,setTablePaginationOption:L}=je(Ct),Tt,Et;r[9]===Symbol.for(`react.memo_cache_sentinel`)?(Tt={order:a(Fe),filter:s(it),statusCategory:a(et).withDefault(`active`),scope:a(tt).withDefault(`all`)},Et={history:`replace`},r[9]=Tt,r[10]=Et):(Tt=r[9],Et=r[10]);let[R,z]=l(Tt,Et),B;r[11]!==R||r[12]!==I?(B={queryParams:R,tablePaginationOption:I},r[11]=R,r[12]=I,r[13]=B):B=r[13];let Dt;r[14]!==R.statusCategory||r[15]!==B?(Dt={[R.statusCategory]:B},r[14]=R.statusCategory,r[15]=B,r[16]=Dt):Dt=r[16];let Ot=(0,k.useRef)(Dt),kt,At;r[17]!==R||r[18]!==I?(kt=()=>{Ot.current[R.statusCategory]={queryParams:R,tablePaginationOption:I}},At=[R,I],r[17]=R,r[18]=I,r[19]=kt,r[20]=At):(kt=r[19],At=r[20]),(0,k.useEffect)(kt,At);let[jt,V]=re(),Mt=R.statusCategory===`deleted`?Ie:Me,H;r[21]===R.filter?H=r[22]:(H=R.filter?[R.filter]:[],r[21]=R.filter,r[22]=H);let Nt;r[23]!==Mt||r[24]!==H?(Nt={AND:[Mt,...H]},r[23]=Mt,r[24]=H,r[25]=Nt):Nt=r[25];let Pt=Nt,Ft;r[26]===V?Ft=r[27]:(Ft=()=>{V()},r[26]=V,r[27]=Ft);let It=(0,k.useEffectEvent)(Ft),Lt;r[28]===It?Lt=r[29]:(Lt=()=>{It()},r[28]=It,r[29]=Lt);let Rt;r[30]===O.length?Rt=r[31]:(Rt=[O.length],r[30]=O.length,r[31]=Rt),(0,k.useEffect)(Lt,Rt),ze(ht);let U=!!C&&!!w&&C.id!==w.id,W=U?R.scope:`current`,zt;r[32]!==Ue||r[33]!==w||r[34]!==C||r[35]!==W?(zt=C?W===`personal`&&w?{project:[{value:w.id}]}:W===`all`&&w?{project:[{value:C.id},{value:w.id}]}:{project:[{value:C.id}]}:{user:[{value:Ue.uuid}]},r[32]=Ue,r[33]=w,r[34]=C,r[35]=W,r[36]=zt):zt=r[36];let Bt=zt,Vt=wt.offset,Ht=wt.limit,Ut=R.order||$e,G;r[37]===Ut?G=r[38]:(G=u(Ut),r[37]=Ut,r[38]=G);let Wt;r[39]!==wt.limit||r[40]!==wt.offset||r[41]!==Pt||r[42]!==G||r[43]!==Bt?(Wt={scope:Bt,offset:Vt,limit:Ht,filter:Pt,orderBy:G,filterForActiveCount:Me,filterForDeletedCount:Ie},r[39]=wt.limit,r[40]=wt.offset,r[41]=Pt,r[42]=G,r[43]=Bt,r[44]=Wt):Wt=r[44];let Gt=Wt,Kt=(0,k.useDeferredValue)(Gt),qt=(0,k.useDeferredValue)(jt),Jt=qt===`first`?`store-and-network`:`network-only`,Yt;r[45]!==qt||r[46]!==Jt?(Yt={fetchPolicy:Jt,fetchKey:qt},r[45]=qt,r[46]=Jt,r[47]=Yt):Yt=r[47];let Xt=(0,Je.useLazyLoadQuery)(qe,Kt,Yt),K,q;r[48]===Xt?(K=r[49],q=r[50]):({scopedVFoldersV2:q,...K}=Xt,r[48]=Xt,r[49]=K,r[50]=q);let Zt;r[51]===(q==null?void 0:q.edges)?Zt=r[52]:(Zt=ee(ne(q==null?void 0:q.edges,`node`)),r[51]=q==null?void 0:q.edges,r[52]=Zt);let J=Zt,Y;r[53]===x?Y=r[54]:(Y=x(`data.Folders`),r[53]=x,r[54]=Y);let X;r[55]===x?X=r[56]:(X=x(`data.CreateFolder`),r[55]=x,r[56]=X);let Z;r[57]===N?Z=r[58]:(Z=()=>{N()},r[57]=N,r[58]=Z);let Qt;r[59]!==X||r[60]!==Z?(Qt=(0,E.jsx)(se,{variant:`primary`,label:X,onClick:Z}),r[59]=X,r[60]=Z,r[61]=Qt):Qt=r[61];let $t=R.statusCategory,en;r[62]!==R.scope||r[63]!==z||r[64]!==L?(en=e=>{let t=Ot.current[e]||{scope:`all`};z(null),z({...t.queryParams,scope:R.scope,statusCategory:e}),L(t.tablePaginationOption||{current:1}),M([])},r[62]=R.scope,r[63]=z,r[64]=L,r[65]=en):en=r[65];let tn;r[66]!==O.length||r[67]!==rt||r[68]!==x?(tn=O.length>0?(0,E.jsx)(oe,{href:`#`,onClick:e=>{e.preventDefault(),rt(`true`)},children:`${x(`data.invitation.PendingInvitations`)} (${O.length})`}):void 0,r[66]=O.length,r[67]=rt,r[68]=x,r[69]=tn):tn=r[69];let nn;r[70]===x?nn=r[71]:(nn=x(`data.Active`),r[70]=x,r[71]=nn);let rn;r[72]===nn?rn=r[73]:(rn=[`active`,nn],r[72]=nn,r[73]=rn);let an;r[74]===x?an=r[75]:(an=x(`data.folders.TrashBin`),r[74]=x,r[75]=an);let on;r[76]===an?on=r[77]:(on=[`deleted`,an],r[76]=an,r[77]=on);let sn;r[78]!==rn||r[79]!==on?(sn=[rn,on],r[78]=rn,r[79]=on,r[80]=sn):sn=r[80];let cn=sn,ln;r[81]!==K||r[82]!==R.statusCategory||r[83]!==cn?(ln=cn.map(e=>{var t;let[n,r]=e;return{key:n,label:r,endContent:(0,E.jsx)(me,{count:(t=K[n])==null?void 0:t.count,selected:R.statusCategory===n})}}),r[81]=K,r[82]=R.statusCategory,r[83]=cn,r[84]=ln):ln=r[84];let un;r[85]!==R.statusCategory||r[86]!==en||r[87]!==tn||r[88]!==ln?(un=(0,E.jsx)(Ae,{activeKey:$t,onChange:en,tabBarExtraContent:tn,items:ln}),r[85]=R.statusCategory,r[86]=en,r[87]=tn,r[88]=ln,r[89]=un):un=r[89];let dn;r[90]===Symbol.for(`react.memo_cache_sentinel`)?(dn={flexShrink:1},r[90]=dn):dn=r[90];let fn;r[91]!==U||r[92]!==W||r[93]!==D||r[94]!==z||r[95]!==L||r[96]!==x?(fn=U&&(0,E.jsxs)(ye,{"data-testid":`vfolder-project-scope`,value:W,onChange:e=>{z({scope:e}),L({current:1}),M([])},children:[(0,E.jsx)(be,{value:`all`,label:x(`data.All`)}),(0,E.jsx)(be,{value:`current`,"aria-labelledby":`${D}-current-label`,"aria-describedby":`${D}-current-help`,label:(0,E.jsxs)(g,{gap:`xxs`,align:`center`,children:[(0,E.jsx)(g,{id:`${D}-current-label`,children:x(`data.CurrentProject`)}),(0,E.jsx)(_e,{title:x(`data.ProjectScopeHelpCurrent`),focusable:!1}),(0,E.jsx)(le,{id:`${D}-current-help`,children:x(`data.ProjectScopeHelpCurrent`)})]})}),(0,E.jsx)(be,{value:`personal`,"aria-labelledby":`${D}-personal-label`,"aria-describedby":`${D}-personal-help`,label:(0,E.jsxs)(g,{gap:`xxs`,align:`center`,children:[(0,E.jsx)(g,{id:`${D}-personal-label`,children:x(`projectSelect.MyProject`)}),(0,E.jsx)(_e,{title:x(`data.ProjectScopeHelpPersonal`),focusable:!1}),(0,E.jsx)(le,{id:`${D}-personal-help`,children:x(`data.ProjectScopeHelpPersonal`)})]})})]}),r[91]=U,r[92]=W,r[93]=D,r[94]=z,r[95]=L,r[96]=x,r[97]=fn):fn=r[97];let pn;r[98]===x?pn=r[99]:(pn=x(`data.folders.Name`),r[98]=x,r[99]=pn);let mn;r[100]===pn?mn=r[101]:(mn={key:`name`,propertyLabel:pn,type:`string`},r[100]=pn,r[101]=mn);let hn;r[102]===x?hn=r[103]:(hn=x(`data.folders.Status`),r[102]=x,r[103]=hn);let gn;r[104]===Symbol.for(`react.memo_cache_sentinel`)?(gn=ne([...nt],at),r[104]=gn):gn=r[104];let _n;r[105]===hn?_n=r[106]:(_n={key:`status`,propertyLabel:hn,type:`enum`,strictSelection:!0,defaultOperator:`equals`,options:gn},r[105]=hn,r[106]=_n);let vn;r[107]===x?vn=r[108]:(vn=x(`data.folders.Location`),r[107]=x,r[108]=vn);let yn;r[109]===vn?yn=r[110]:(yn={key:`host`,propertyLabel:vn,type:`string`},r[109]=vn,r[110]=yn);let bn;r[111]===x?bn=r[112]:(bn=x(`data.UsageMode`),r[111]=x,r[112]=bn);let xn;if(r[113]!==T.enableModelFolders||r[114]!==T.fasttrackEndpoint||r[115]!==x){let e;r[117]!==T.fasttrackEndpoint||r[118]!==x?(e=T.fasttrackEndpoint&&{label:x(`data.Pipeline`),value:`DATA`},r[117]=T.fasttrackEndpoint,r[118]=x,r[119]=e):e=r[119];let t;r[120]!==T.enableModelFolders||r[121]!==x?(t=T.enableModelFolders&&{label:x(`data.Models`),value:`MODEL`},r[120]=T.enableModelFolders,r[121]=x,r[122]=t):t=r[122],xn=y([{label:x(`data.General`),value:`GENERAL`},e,t]),r[113]=T.enableModelFolders,r[114]=T.fasttrackEndpoint,r[115]=x,r[116]=xn}else xn=r[116];let Sn;r[123]!==bn||r[124]!==xn?(Sn={key:`usageMode`,propertyLabel:bn,type:`enum`,strictSelection:!0,defaultOperator:`equals`,options:xn},r[123]=bn,r[124]=xn,r[125]=Sn):Sn=r[125];let Cn;r[126]===x?Cn=r[127]:(Cn=x(`data.folders.Cloneable`),r[126]=x,r[127]=Cn);let wn;r[128]===Cn?wn=r[129]:(wn={key:`cloneable`,propertyLabel:Cn,type:`boolean`},r[128]=Cn,r[129]=wn);let Tn;r[130]===x?Tn=r[131]:(Tn=x(`autoMount.AutoMount`),r[130]=x,r[131]=Tn);let En;r[132]===Tn?En=r[133]:(En={key:`autoMounts.exists`,propertyLabel:Tn,type:`boolean`},r[132]=Tn,r[133]=En);let Dn;r[134]!==he||r[135]!==x?(Dn=he?[{key:`labels.some.key`,propertyLabel:x(`entityLabel.LabelKey`),type:`string`},{key:`labels.some.value`,propertyLabel:x(`entityLabel.LabelValue`),type:`string`}]:[],r[134]=he,r[135]=x,r[136]=Dn):Dn=r[136];let On;r[137]!==mn||r[138]!==_n||r[139]!==yn||r[140]!==Sn||r[141]!==wn||r[142]!==En||r[143]!==Dn?(On=[mn,_n,yn,Sn,wn,En,...Dn],r[137]=mn,r[138]=_n,r[139]=yn,r[140]=Sn,r[141]=wn,r[142]=En,r[143]=Dn,r[144]=On):On=r[144];let kn=R.filter??void 0,An;r[145]!==z||r[146]!==L?(An=e=>{z({filter:e??null}),L({current:1}),M([])},r[145]=z,r[146]=L,r[147]=An):An=r[147];let jn;r[148]!==On||r[149]!==kn||r[150]!==An?(jn=(0,E.jsx)(ge,{"data-testid":`vfolder-filter`,filterProperties:On,value:kn,onChange:An}),r[148]=On,r[149]=kn,r[150]=An,r[151]=jn):jn=r[151];let Mn;r[152]!==fn||r[153]!==jn?(Mn=(0,E.jsxs)(ce,{gap:3,align:`start`,style:dn,wrap:`wrap`,children:[fn,jn]}),r[152]=fn,r[153]=jn,r[154]=Mn):Mn=r[154];let Nn;r[155]!==R.statusCategory||r[156]!==j||r[157]!==x||r[158]!==P||r[159]!==V?(Nn=j.length>0&&R.statusCategory===`active`&&(0,E.jsxs)(ce,{gap:1,align:`center`,children:[(0,E.jsx)(ve,{count:j.length,onClearSelection:()=>M([])}),(0,E.jsx)(Se,{entityType:`vfolder`,targets:j.map(ot),onLabelsChanged:()=>V()}),(0,E.jsx)(ae,{label:x(`data.folders.MoveToTrash`),tooltip:x(`data.folders.MoveToTrash`),icon:(0,E.jsx)(fe,{color:`var(--color-error)`}),variant:`ghost`,onClick:()=>{P()}})]}),r[155]=R.statusCategory,r[156]=j,r[157]=x,r[158]=P,r[159]=V,r[160]=Nn):Nn=r[160];let Pn;r[161]!==R.statusCategory||r[162]!==j.length||r[163]!==x||r[164]!==St||r[165]!==F?(Pn=j.length>0&&R.statusCategory===`deleted`&&(0,E.jsxs)(ce,{gap:1,align:`center`,children:[(0,E.jsx)(ve,{count:j.length,onClearSelection:()=>M([])}),(0,E.jsx)(ae,{label:x(`data.folders.Restore`),tooltip:x(`data.folders.Restore`),icon:(0,E.jsx)(de,{}),variant:`ghost`,onClick:()=>{F()}}),(0,E.jsx)(ae,{label:x(`data.folders.Delete`),tooltip:x(`data.folders.Delete`),icon:(0,E.jsx)(fe,{color:`var(--color-error)`}),variant:`ghost`,onClick:()=>{St()}})]}),r[161]=R.statusCategory,r[162]=j.length,r[163]=x,r[164]=St,r[165]=F,r[166]=Pn):Pn=r[166];let Fn=Kt!==Gt||qt!==jt,In;r[167]===V?In=r[168]:(In=e=>{V(e)},r[167]=V,r[168]=In);let Ln;r[169]!==jt||r[170]!==Fn||r[171]!==In?(Ln=(0,E.jsx)(ke,{settingId:`vfolder-list`,loading:Fn,value:jt,onChange:In}),r[169]=jt,r[170]=Fn,r[171]=In,r[172]=Ln):Ln=r[172];let Rn;r[173]!==Nn||r[174]!==Pn||r[175]!==Ln?(Rn=(0,E.jsxs)(ce,{gap:2,children:[Nn,Pn,Ln]}),r[173]=Nn,r[174]=Pn,r[175]=Ln,r[176]=Rn):Rn=r[176];let zn;r[177]!==Mn||r[178]!==Rn?(zn=(0,E.jsxs)(ce,{justify:`between`,wrap:`wrap`,gap:3,children:[Mn,Rn]}),r[177]=Mn,r[178]=Rn,r[179]=zn):zn=r[179];let Bn=q==null?void 0:q.count,Vn=Kt!==Gt,Hn=U?W:null,Un;r[180]===R.filter?Un=r[181]:(Un=R.filter?JSON.stringify(R.filter):null,r[180]=R.filter,r[181]=Un);let Wn;r[182]!==R||r[183]!==Hn||r[184]!==Un?(Wn={...R,scope:Hn,filter:Un},r[182]=R,r[183]=Hn,r[184]=Un,r[185]=Wn):Wn=r[185];let Gn;r[186]!==A||r[187]!==Bn||r[188]!==Vn||r[189]!==Wn||r[190]!==I.current||r[191]!==I.pageSize||r[192]!==J?(Gn=(0,E.jsx)(Ze,{vfoldersFrgmt:J,columnOverrides:A,page:I.current,pageSize:I.pageSize,total:Bn,pending:Vn,viewParams:Wn}),r[186]=A,r[187]=Bn,r[188]=Vn,r[189]=Wn,r[190]=I.current,r[191]=I.pageSize,r[192]=J,r[193]=Gn):Gn=r[193];let Kn;r[194]===Symbol.for(`react.memo_cache_sentinel`)?(Kn=(0,E.jsx)(p,{rows:4}),r[194]=Kn):Kn=r[194];let qn=R.order,Jn=Kt!==Gt,Yn;r[195]!==Ve||r[196]!==x?(Yn=Ve?x(`resourceGroup.UnavailableWithoutResourceGroup`):void 0,r[195]=Ve,r[196]=x,r[197]=Yn):Yn=r[197];let Xn=w==null?void 0:w.id,Zn=!U||W===`current`?`project`:W===`personal`?`user`:`either`,Qn;if(r[198]!==j||r[199]!==J){let e;r[201]===J?e=r[202]:(e=e=>{d(e,J,M)},r[201]=J,r[202]=e);let t;r[203]===j?t=r[204]:(t=ne(j,st),r[203]=j,r[204]=t),Qn={type:`checkbox`,preserveSelectedRowKeys:!0,getCheckboxProps(e){return{disabled:Ne(e.vfolderStatus)&&e.vfolderStatus!==`DELETE_PENDING`}},onChange:e,selectedRowKeys:t},r[198]=j,r[199]=J,r[200]=Qn}else Qn=r[200];let $n=(q==null?void 0:q.count)??0,er;r[205]!==L||r[206]!==$n||r[207]!==I.current||r[208]!==I.pageSize?(er={pageSize:I.pageSize,current:I.current,total:$n,onChange(e,t){b(e)&&b(t)&&L({current:e,pageSize:t})}},r[205]=L,r[206]=$n,r[207]=I.current,r[208]=I.pageSize,r[209]=er):er=r[209];let tr;r[210]===z?tr=r[211]:(tr=e=>{z({order:e??null})},r[210]=z,r[211]=tr);let nr;r[212]===V?nr=r[213]:(nr=()=>V(),r[212]=V,r[213]=nr);let rr;r[214]!==z||r[215]!==L?(rr=e=>{z({filter:xe(e)}),L({current:1}),M([])},r[214]=z,r[215]=L,r[216]=rr):rr=r[216];let ir;r[217]===V?ir=r[218]:(ir=e=>{M(t=>_(t,t=>t.id!==e)),V()},r[217]=V,r[218]=ir);let ar;r[219]!==A||r[220]!==lt?(ar={columnOverrides:A,onColumnOverridesChange:lt},r[219]=A,r[220]=lt,r[221]=ar):ar=r[221];let or;r[222]!==C||r[223]!==R.order||r[224]!==Jn||r[225]!==Yn||r[226]!==Xn||r[227]!==Zn||r[228]!==Qn||r[229]!==er||r[230]!==tr||r[231]!==nr||r[232]!==rr||r[233]!==ir||r[234]!==ar||r[235]!==J?(or=(0,E.jsx)(k.Suspense,{fallback:Kn,children:(0,E.jsx)(Le,{order:qn,loading:Jn,project:C,noDeployTooltip:Yn,personalProjectId:Xn,shareRecipient:Zn,vfoldersFrgmt:J,rowSelection:Qn,pagination:er,onChangeOrder:tr,onLabelsChanged:nr,onLabelClick:rr,onRemoveRow:ir,tableSettings:ar})}),r[222]=C,r[223]=R.order,r[224]=Jn,r[225]=Yn,r[226]=Xn,r[227]=Zn,r[228]=Qn,r[229]=er,r[230]=tr,r[231]=nr,r[232]=rr,r[233]=ir,r[234]=ar,r[235]=J,r[236]=or):or=r[236];let sr;r[237]!==zn||r[238]!==Gn||r[239]!==or?(sr=(0,E.jsxs)(ue,{align:`stretch`,gap:3,children:[zn,Gn,or]}),r[237]=zn,r[238]=Gn,r[239]=or,r[240]=sr):sr=r[240];let cr;r[241]!==Y||r[242]!==Qt||r[243]!==un||r[244]!==sr?(cr=(0,E.jsxs)(f,{title:Y,extra:Qt,children:[un,sr]}),r[241]=Y,r[242]=Qt,r[243]=un,r[244]=sr,r[245]=cr):cr=r[245];let lr=U&&W===`personal`?w:C,Q;r[246]!==U||r[247]!==w||r[248]!==C||r[249]!==x?(Q=U&&C&&w?[{...C,label:`${x(`data.CurrentProject`)} (${C.name})`},{...w,label:x(`projectSelect.MyProject`)}]:void 0,r[246]=U,r[247]=w,r[248]=C,r[249]=x,r[250]=Q):Q=r[250];let ur=S.id===(w==null?void 0:w.id)||U&&W===`personal`?`USER`:`PROJECT`,dr=((t=R.filter)==null||(t=t.usageMode)==null?void 0:t.equals)===`MODEL`||h((n=R.filter)==null?void 0:n.AND,ct)?`model`:`general`,fr;r[251]===dr?fr=r[252]:(fr={usage_mode:dr},r[251]=dr,r[252]=fr);let pr;r[253]!==U||r[254]!==(w==null?void 0:w.id)||r[255]!==(C==null?void 0:C.id)||r[256]!==W||r[257]!==z||r[258]!==L||r[259]!==N||r[260]!==V?(pr=e=>{if(e){var t;let n=(t=e.ownership)==null?void 0:t.projectId;U&&(W===`current`&&n===(w==null?void 0:w.id)||W===`personal`&&n===(C==null?void 0:C.id))&&(z({scope:`all`}),L({current:1})),V()}N()},r[253]=U,r[254]=w==null?void 0:w.id,r[255]=C==null?void 0:C.id,r[256]=W,r[257]=z,r[258]=L,r[259]=N,r[260]=V,r[261]=pr):pr=r[261];let mr;r[262]!==pt||r[263]!==ur||r[264]!==fr||r[265]!==pr||r[266]!==lr||r[267]!==Q?(mr=(0,E.jsx)(Be,{open:pt,project:lr,projectOptions:Q,autoMountScopeType:ur,initialValues:fr,onRequestClose:pr}),r[262]=pt,r[263]=ur,r[264]=fr,r[265]=pr,r[266]=lr,r[267]=Q,r[268]=mr):mr=r[268];let hr;r[269]!==P||r[270]!==V?(hr=(e,t)=>{e&&V(),t&&M(e=>_(e,e=>v(t,e.id))),P()},r[269]=P,r[270]=V,r[271]=hr):hr=r[271];let gr;r[272]!==gt||r[273]!==j||r[274]!==hr?(gr=(0,E.jsx)(We,{vfolderFrgmts:j,open:gt,onRequestClose:hr}),r[272]=gt,r[273]=j,r[274]=hr,r[275]=gr):gr=r[275];let _r;r[276]!==F||r[277]!==V?(_r=e=>{e&&(V(),M([])),F()},r[276]=F,r[277]=V,r[278]=_r):_r=r[278];let vr;r[279]!==vt||r[280]!==j||r[281]!==_r?(vr=(0,E.jsx)(Ge,{vfolderFrgmts:j,open:vt,onRequestClose:_r}),r[279]=vt,r[280]=j,r[281]=_r,r[282]=vr):vr=r[282];let yr;r[283]!==St||r[284]!==V?(yr=e=>{e&&(V(),M([])),St()},r[283]=St,r[284]=V,r[285]=yr):yr=r[285];let $;r[286]!==bt||r[287]!==j||r[288]!==yr?($=(0,E.jsx)(Pe,{vfolderFrgmts:j,open:bt,onRequestClose:yr}),r[286]=bt,r[287]=j,r[288]=yr,r[289]=$):$=r[289];let br;return r[290]!==i||r[291]!==mr||r[292]!==gr||r[293]!==vr||r[294]!==$||r[295]!==cr?(br=(0,E.jsxs)(ue,{align:`stretch`,gap:5,...i,children:[cr,mr,gr,vr,$]}),r[290]=i,r[291]=mr,r[292]=gr,r[293]=vr,r[294]=$,r[295]=cr,r[296]=br):br=r[296],br};function it(e){return e}function at(e){return{label:e,value:e}}function ot(e){var t;return{entityId:e.entityId,name:((t=e.metadata)==null?void 0:t.name)??void 0}}function st(e){return e.id}function ct(e){var t;return((t=e.usageMode)==null?void 0:t.equals)===`MODEL`}export{rt as default};

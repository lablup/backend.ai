import{a as e}from"./rolldown-runtime-BWaJ3C7D.js";import{a as t,i as n,r}from"./framework-CVPMN6D0.js";import{a as ee,l as te,s as ne}from"./router-D2WCgla4.js";import{d as re,y as i}from"./helper-D7yU-Rze.js";import{F as ie,Lt as a,cr as o,en as ae,ir as oe,lr as se,ot as ce,st as le,tr as ue,wn as de,wt as fe}from"./ui-DN0-KC5t.js";import{d as pe}from"./useWebUIConfig-B2nW2rV8.js";import{Ii as s,Li as me,_i as he,an as ge,gi as _e}from"./astryx-Bz8_Hhsn.js";import{M as ve,V as ye,s as be}from"./icons-qWF6-uW3.js";import{t as xe}from"./i18n-tvR15jpE.js";import{t as Se}from"./relay-B3Lw2zIC.js";import{t as Ce}from"./BAIGraphQLPropertyFilter-F-V4i5yq.js";import{t as we}from"./BAISelectionLabel-CIgUxYUQ.js";import{n as Te,t as c}from"./BAISegmentedControlItem-DTbPH-_x.js";import{i as Ee}from"./BAIEntityLabelCell-BiOhV_u-.js";import{t as De}from"./BAIEntityLabelBulkEditButton-4LYj7hcx.js";import{C as Oe,S as ke,k as Ae}from"./DefaultProviders-CA85cwHm.js";import{t as je}from"./AutoUpdateFetchKeyButton-UoAC3D-9.js";import{t as Me}from"./BAITabs-Bmr3XNHi.js";import{n as Ne}from"./reactPaginationQueryOptions-Dd9V6P1a.js";import{a as Pe,c as Fe,i as Ie,n as Le,o as Re,s as ze,t as Be}from"./VFolderNodesV2-zXII9a3B.js";import{t as Ve}from"./FolderCreateModal-CJskPYeq.js";import{n as He,t as Ue}from"./RestoreVFolderModalV2-BbWJVUkW.js";var We=n(),Ge=(function(){var e={defaultValue:null,kind:`LocalArgument`,name:`filter`},t={defaultValue:null,kind:`LocalArgument`,name:`filterForActiveCount`},n={defaultValue:null,kind:`LocalArgument`,name:`filterForDeleteCompleteCount`},r={defaultValue:null,kind:`LocalArgument`,name:`filterForDeletedCount`},ee={defaultValue:null,kind:`LocalArgument`,name:`limit`},te={defaultValue:null,kind:`LocalArgument`,name:`offset`},ne={defaultValue:null,kind:`LocalArgument`,name:`orderBy`},re=[{kind:`Variable`,name:`filter`,variableName:`filter`},{kind:`Variable`,name:`limit`,variableName:`limit`},{kind:`Variable`,name:`offset`,variableName:`offset`},{kind:`Variable`,name:`orderBy`,variableName:`orderBy`}],i={alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},ie={alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},a={alias:`vfolderStatus`,args:null,kind:`ScalarField`,name:`status`,storageKey:null},o={alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null},ae=[o],oe={alias:null,args:null,kind:`ScalarField`,name:`count`,storageKey:null},se=[oe],ce={alias:`active`,args:[{kind:`Variable`,name:`filter`,variableName:`filterForActiveCount`}],concreteType:`VFolderConnection`,kind:`LinkedField`,name:`adminVfoldersV2`,plural:!1,selections:se,storageKey:null},le={alias:`deleted`,args:[{kind:`Variable`,name:`filter`,variableName:`filterForDeletedCount`}],concreteType:`VFolderConnection`,kind:`LinkedField`,name:`adminVfoldersV2`,plural:!1,selections:se,storageKey:null},ue={alias:`deleteComplete`,args:[{kind:`Variable`,name:`filter`,variableName:`filterForDeleteCompleteCount`}],concreteType:`VFolderConnection`,kind:`LinkedField`,name:`adminVfoldersV2`,plural:!1,selections:se,storageKey:null},de=[{alias:null,args:null,kind:`ScalarField`,name:`expr`,storageKey:null}],fe={alias:null,args:null,kind:`ScalarField`,name:`__typename`,storageKey:null},pe={alias:null,args:null,kind:`ScalarField`,name:`status`,storageKey:null},s={alias:null,args:null,kind:`ScalarField`,name:`row_id`,storageKey:null};return{fragment:{argumentDefinitions:[e,t,n,r,ee,te,ne],kind:`Fragment`,metadata:null,name:`AdminVFolderNodeListPageQuery`,selections:[{alias:null,args:re,concreteType:`VFolderConnection`,kind:`LinkedField`,name:`adminVfoldersV2`,plural:!1,selections:[{kind:`RequiredField`,field:{alias:null,args:null,concreteType:`VFolderEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{kind:`RequiredField`,field:{alias:null,args:null,concreteType:`VFolder`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{kind:`RequiredField`,field:i,action:`THROW`},ie,a,{alias:null,args:null,concreteType:`VFolderMetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:ae,storageKey:null},{args:null,kind:`FragmentSpread`,name:`VFolderNodesV2Fragment`},{args:null,kind:`FragmentSpread`,name:`DeleteVFolderModalV2Fragment`},{args:null,kind:`FragmentSpread`,name:`DeleteForeverVFolderModalV2Fragment`},{args:null,kind:`FragmentSpread`,name:`RestoreVFolderModalV2Fragment`}],storageKey:null},action:`THROW`}],storageKey:null},action:`THROW`},oe],storageKey:null},ce,le,ue],type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[te,ee,e,ne,t,r,n],kind:`Operation`,name:`AdminVFolderNodeListPageQuery`,selections:[{alias:null,args:re,concreteType:`VFolderConnection`,kind:`LinkedField`,name:`adminVfoldersV2`,plural:!1,selections:[{alias:null,args:null,concreteType:`VFolderEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`VFolder`,kind:`LinkedField`,name:`node`,plural:!1,selections:[i,ie,a,{alias:null,args:null,concreteType:`VFolderMetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[o,{alias:null,args:null,kind:`ScalarField`,name:`usageMode`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`quotaScopeId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`createdAt`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`lastUsed`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cloneable`,storageKey:null}],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`host`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`unmanagedPath`,storageKey:null},{alias:null,args:null,concreteType:`VFolderUsageInfo`,kind:`LinkedField`,name:`usage`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`numFiles`,storageKey:null},{alias:null,args:null,concreteType:`BinarySizeInfo`,kind:`LinkedField`,name:`usedBytes`,plural:!1,selections:de,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`VFolderAccessControlInfo`,kind:`LinkedField`,name:`accessControl`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`permission`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`ownershipType`,storageKey:null}],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`permissions`,storageKey:null},{alias:null,args:null,concreteType:`VFolderQuotaInfo`,kind:`LinkedField`,name:`quota`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`maxFiles`,storageKey:null},{alias:null,args:null,concreteType:`BinarySizeInfo`,kind:`LinkedField`,name:`maxSize`,plural:!1,selections:de,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`VFolderOwnershipInfo`,kind:`LinkedField`,name:`ownership`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`userId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`projectId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`creatorEmail`,storageKey:null},{alias:null,args:null,concreteType:`UserV2`,kind:`LinkedField`,name:`user`,plural:!1,selections:[{alias:null,args:null,concreteType:`UserV2BasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`email`,storageKey:null}],storageKey:null},i],storageKey:null},{alias:null,args:null,concreteType:`ProjectV2`,kind:`LinkedField`,name:`project`,plural:!1,selections:[{alias:null,args:null,concreteType:`ProjectBasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:ae,storageKey:null},i],storageKey:null}],storageKey:null},{alias:null,args:[{kind:`Literal`,name:`limit`,value:100}],concreteType:`EntityLabelConnection`,kind:`LinkedField`,name:`entityLabels`,plural:!1,selections:[{alias:null,args:null,concreteType:`EntityLabelEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`EntityLabel`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`key`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`value`,storageKey:null},i,{alias:null,args:null,kind:`ScalarField`,name:`fieldId`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:`entityLabels(limit:100)`},{alias:null,args:[{kind:`Literal`,name:`limit`,value:1}],concreteType:`VFolderAutoMountConnection`,kind:`LinkedField`,name:`vfolderAutoMounts`,plural:!1,selections:[{alias:null,args:null,concreteType:`VFolderAutoMountEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`VFolderAutoMount`,kind:`LinkedField`,name:`node`,plural:!1,selections:[i,ie,{alias:null,args:null,kind:`ScalarField`,name:`scopeType`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`scopeId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`mountDestination`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`subpath`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`mountPermission`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:`vfolderAutoMounts(limit:1)`},{kind:`InlineFragment`,selections:[{kind:`InlineFragment`,selections:[fe,pe,o,s,{alias:null,args:null,kind:`ScalarField`,name:`status_info`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`status_data`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`type`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`access_key`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`service_ports`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`commit_status`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`user_id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`scaling_group`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`project_id`,storageKey:null},{alias:null,args:null,concreteType:`KernelConnection`,kind:`LinkedField`,name:`kernel_nodes`,plural:!1,selections:[{alias:null,args:null,concreteType:`KernelEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`KernelNode`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`container_id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`agent_id`,storageKey:null},i,s,{alias:null,args:null,kind:`ScalarField`,name:`cluster_idx`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_role`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_hostname`,storageKey:null},pe],storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`vfolder_mounts`,storageKey:null},{alias:null,args:null,concreteType:`VirtualFolderConnection`,kind:`LinkedField`,name:`vfolder_nodes`,plural:!1,selections:[{alias:null,args:null,concreteType:`VirtualFolderEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`VirtualFolderNode`,kind:`LinkedField`,name:`node`,plural:!1,selections:[o,i],storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`queue_position`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_size`,storageKey:null}],type:`ComputeSessionNode`,abstractKey:null},{kind:`InlineFragment`,selections:[fe],type:`VFolder`,abstractKey:null},{kind:`InlineFragment`,selections:[fe,pe,s,o],type:`VirtualFolderNode`,abstractKey:null}],type:`Node`,abstractKey:`__isNode`}],storageKey:null}],storageKey:null},oe],storageKey:null},ce,le,ue]},params:{cacheID:`358e8b0d6b1e525b98242747dfdb189e`,id:null,metadata:{},name:`AdminVFolderNodeListPageQuery`,operationKind:`query`,text:`query AdminVFolderNodeListPageQuery(
  $offset: Int
  $limit: Int
  $filter: VFolderFilter
  $orderBy: [VFolderOrderBy!]
  $filterForActiveCount: VFolderFilter
  $filterForDeletedCount: VFolderFilter
  $filterForDeleteCompleteCount: VFolderFilter
) {
  adminVfoldersV2(offset: $offset, limit: $limit, filter: $filter, orderBy: $orderBy) {
    edges {
      node {
        id
        entityId
        vfolderStatus: status
        metadata {
          name
        }
        ...VFolderNodesV2Fragment
        ...DeleteVFolderModalV2Fragment
        ...DeleteForeverVFolderModalV2Fragment
        ...RestoreVFolderModalV2Fragment
      }
    }
    count
  }
  active: adminVfoldersV2(filter: $filterForActiveCount) {
    count
  }
  deleted: adminVfoldersV2(filter: $filterForDeletedCount) {
    count
  }
  deleteComplete: adminVfoldersV2(filter: $filterForDeleteCompleteCount) {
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

fragment useBackendAIAppLauncherFragment on ComputeSessionNode {
  name
  row_id
  vfolder_mounts
  scaling_group
  project_id
  service_ports
}
`}}})();Ge.hash=`6dd6cb704e0b0acbf637acf75980200d`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var l=e(t(),1),Ke=Se(),u=r(),qe=`-created_at`,Je=[`active`,`deleted`,`deleteComplete`],Ye={active:Pe,deleted:ze,deleteComplete:Re},Xe=[`all`,`general`,`data`,`automount`,`model`],Ze={general:{usageMode:{equals:`GENERAL`}},data:{usageMode:{equals:`DATA`}},model:{usageMode:{equals:`MODEL`}}},Qe=[`READY`,`CLONING`,`DELETE_PENDING`,`DELETE_ONGOING`,`DELETE_COMPLETE`,`DELETE_ERROR`],d=e=>{"use memo";let t=(0,We.c)(235),{t:n}=xe(),{admin:r}=Oe(),Se=ae(`vfolder`),c=pe(),[Pe,Re]=Ae(`table_column_overrides.AdminVFolderNodeListPage`),ze;t[0]===Symbol.for(`react.memo_cache_sentinel`)?(ze=[],t[0]=ze):ze=t[0];let[d,f]=(0,l.useState)(ze),[it,at]=a(!1),{toggle:p}=at,[ot,st]=a(!1),{toggle:m}=st,[ct,lt]=a(!1),{toggle:h}=lt,[ut,dt]=a(!1),{toggle:g}=dt,ft;t[1]===Symbol.for(`react.memo_cache_sentinel`)?(ft={current:1,pageSize:10},t[1]=ft):ft=t[1];let{baiPaginationOption:_,tablePaginationOption:v,setTablePaginationOption:y}=Ne(ft),pt,mt;t[2]===Symbol.for(`react.memo_cache_sentinel`)?(pt={order:ne(Le),filter:ee($e),statusCategory:ne(Je).withDefault(`active`),mode:ne(Xe).withDefault(`all`)},mt={history:`replace`},t[2]=pt,t[3]=mt):(pt=t[2],mt=t[3]);let[b,x]=te(pt,mt),S;t[4]!==b||t[5]!==v?(S={queryParams:b,tablePaginationOption:v},t[4]=b,t[5]=v,t[6]=S):S=t[6];let ht;t[7]!==b.statusCategory||t[8]!==S?(ht={[b.statusCategory]:S},t[7]=b.statusCategory,t[8]=S,t[9]=ht):ht=t[9];let gt=(0,l.useRef)(ht),_t,vt;t[10]!==b||t[11]!==v?(_t=()=>{gt.current[b.statusCategory]={queryParams:b,tablePaginationOption:v}},vt=[b,v],t[10]=b,t[11]=v,t[12]=_t,t[13]=vt):(_t=t[12],vt=t[13]),(0,l.useEffect)(_t,vt);let yt=Ze[b.mode],[bt,C]=fe(),xt=Ye[b.statusCategory],w;t[14]===yt?w=t[15]:(w=yt?[yt]:[],t[14]=yt,t[15]=w);let T;t[16]===b.filter?T=t[17]:(T=b.filter?[b.filter]:[],t[16]=b.filter,t[17]=T);let St;t[18]!==xt||t[19]!==w||t[20]!==T?(St={AND:[xt,...w,...T]},t[18]=xt,t[19]=w,t[20]=T,t[21]=St):St=t[21];let Ct=St,wt=_.offset,Tt=_.limit,Et=b.order||qe,E;t[22]===Et?E=t[23]:(E=re(Et),t[22]=Et,t[23]=E);let Dt;t[24]!==_.limit||t[25]!==_.offset||t[26]!==Ct||t[27]!==E?(Dt={offset:wt,limit:Tt,filter:Ct,orderBy:E,filterForActiveCount:Ye.active,filterForDeletedCount:Ye.deleted,filterForDeleteCompleteCount:Ye.deleteComplete},t[24]=_.limit,t[25]=_.offset,t[26]=Ct,t[27]=E,t[28]=Dt):Dt=t[28];let Ot=Dt,kt=(0,l.useDeferredValue)(Ot),At=(0,l.useDeferredValue)(bt),jt=At===`first`?`store-and-network`:`network-only`,Mt;t[29]!==At||t[30]!==jt?(Mt={fetchPolicy:jt,fetchKey:At},t[29]=At,t[30]=jt,t[31]=Mt):Mt=t[31];let Nt=(0,Ke.useLazyLoadQuery)(Ge,kt,Mt),D,O;t[32]===Nt?(D=t[33],O=t[34]):({adminVfoldersV2:D,...O}=Nt,t[32]=Nt,t[33]=D,t[34]=O);let k;t[35]===n?k=t[36]:(k=n(`data.Folders`),t[35]=n,t[36]=k);let Pt=b.statusCategory,A;t[37]!==x||t[38]!==y?(A=e=>{let t=gt.current[e]||{mode:`all`};x(null),x({...t.queryParams,statusCategory:e},{history:`replace`}),y(t.tablePaginationOption||{current:1}),f([])},t[37]=x,t[38]=y,t[39]=A):A=t[39];let j;if(t[40]!==O||t[41]!==b.statusCategory||t[42]!==n){let e;t[44]!==O||t[45]!==b.statusCategory?(e=(e,t)=>{var n;let r=((n=O[t])==null?void 0:n.count)??0;return{key:t,label:e,endContent:r>0?(0,u.jsx)(ge,{label:r,variant:b.statusCategory===t?`info`:`neutral`}):void 0}},t[44]=O,t[45]=b.statusCategory,t[46]=e):e=t[46],j=o({active:n(`data.Active`),deleted:n(`data.folders.TrashBin`),deleteComplete:n(`data.folders.DeleteCompleted`)},e),t[40]=O,t[41]=b.statusCategory,t[42]=n,t[43]=j}else j=t[43];let M;t[47]!==b.statusCategory||t[48]!==A||t[49]!==j?(M=(0,u.jsx)(Me,{activeKey:Pt,onChange:A,items:j}),t[47]=b.statusCategory,t[48]=A,t[49]=j,t[50]=M):M=t[50];let Ft;t[51]===Symbol.for(`react.memo_cache_sentinel`)?(Ft={flexShrink:1},t[51]=Ft):Ft=t[51];let It=b.mode,N;t[52]!==x||t[53]!==y?(N=e=>{x({mode:e}),y({current:1}),f([])},t[52]=x,t[53]=y,t[54]=N):N=t[54];let P;if(t[55]!==c.enableModelFolders||t[56]!==c.fasttrackEndpoint||t[57]!==n){let e;t[59]!==c.fasttrackEndpoint||t[60]!==n?(e=c.fasttrackEndpoint&&{label:n(`data.Pipeline`),value:`data`},t[59]=c.fasttrackEndpoint,t[60]=n,t[61]=e):e=t[61];let r;t[62]!==c.enableModelFolders||t[63]!==n?(r=c.enableModelFolders&&{label:n(`data.Models`),value:`model`},t[62]=c.enableModelFolders,t[63]=n,t[64]=r):r=t[64],P=ce([{label:n(`data.All`),value:`all`},{label:n(`data.General`),value:`general`},e,r]).map(et),t[55]=c.enableModelFolders,t[56]=c.fasttrackEndpoint,t[57]=n,t[58]=P}else P=t[58];let F;t[65]!==b.mode||t[66]!==N||t[67]!==P?(F=(0,u.jsx)(Te,{value:It,onChange:N,children:P}),t[65]=b.mode,t[66]=N,t[67]=P,t[68]=F):F=t[68];let I;t[69]===n?I=t[70]:(I=n(`data.folders.Name`),t[69]=n,t[70]=I);let L;t[71]===I?L=t[72]:(L={key:`name`,propertyLabel:I,type:`string`},t[71]=I,t[72]=L);let R;t[73]===n?R=t[74]:(R=n(`data.folders.Location`),t[73]=n,t[74]=R);let z;t[75]===R?z=t[76]:(z={key:`host`,propertyLabel:R,type:`string`},t[75]=R,t[76]=z);let B;t[77]===n?B=t[78]:(B=n(`data.folders.Status`),t[77]=n,t[78]=B);let Lt;t[79]===Symbol.for(`react.memo_cache_sentinel`)?(Lt=o([...Qe],tt),t[79]=Lt):Lt=t[79];let V;t[80]===B?V=t[81]:(V={key:`status`,propertyLabel:B,type:`enum`,strictSelection:!0,options:Lt},t[80]=B,t[81]=V);let Rt;t[82]===n?Rt=t[83]:(Rt=n(`data.folders.CreatedAt`),t[82]=n,t[83]=Rt);let H;t[84]===Rt?H=t[85]:(H={key:`createdAt`,propertyLabel:Rt,type:`datetime`},t[84]=Rt,t[85]=H);let U;t[86]===n?U=t[87]:(U=n(`data.folders.Cloneable`),t[86]=n,t[87]=U);let W;t[88]===U?W=t[89]:(W={key:`cloneable`,propertyLabel:U,type:`boolean`},t[88]=U,t[89]=W);let G;t[90]===n?G=t[91]:(G=n(`autoMount.AutoMount`),t[90]=n,t[91]=G);let K;t[92]===G?K=t[93]:(K={key:`autoMounts.exists`,propertyLabel:G,type:`boolean`},t[92]=G,t[93]=K);let q;t[94]!==Se||t[95]!==n?(q=Se?[{key:`labels.some.key`,propertyLabel:n(`entityLabel.LabelKey`),type:`string`},{key:`labels.some.value`,propertyLabel:n(`entityLabel.LabelValue`),type:`string`}]:[],t[94]=Se,t[95]=n,t[96]=q):q=t[96];let J;t[97]!==L||t[98]!==z||t[99]!==V||t[100]!==H||t[101]!==W||t[102]!==K||t[103]!==q?(J=[L,z,V,H,W,K,...q],t[97]=L,t[98]=z,t[99]=V,t[100]=H,t[101]=W,t[102]=K,t[103]=q,t[104]=J):J=t[104];let zt=b.filter??void 0,Y;t[105]!==x||t[106]!==y?(Y=e=>{x({filter:e??null}),y({current:1}),f([])},t[105]=x,t[106]=y,t[107]=Y):Y=t[107];let X;t[108]!==J||t[109]!==zt||t[110]!==Y?(X=(0,u.jsx)(Ce,{"data-testid":`vfolder-filter`,filterProperties:J,value:zt,onChange:Y}),t[108]=J,t[109]=zt,t[110]=Y,t[111]=X):X=t[111];let Z;t[112]!==F||t[113]!==X?(Z=(0,u.jsxs)(he,{gap:3,align:`start`,style:Ft,wrap:`wrap`,children:[F,X]}),t[112]=F,t[113]=X,t[114]=Z):Z=t[114];let Bt;t[115]!==b.statusCategory||t[116]!==d||t[117]!==n||t[118]!==p||t[119]!==C?(Bt=d.length>0&&b.statusCategory===`active`&&(0,u.jsxs)(he,{gap:1,align:`center`,children:[(0,u.jsx)(we,{count:d.length,onClearSelection:()=>f([])}),(0,u.jsx)(De,{entityType:`vfolder`,targets:d.map(nt),onLabelsChanged:()=>C()}),(0,u.jsx)(s,{label:n(`data.folders.MoveToTrash`),tooltip:n(`data.folders.MoveToTrash`),icon:(0,u.jsx)(be,{color:`var(--color-error)`}),variant:`ghost`,onClick:()=>{p()}})]}),t[115]=b.statusCategory,t[116]=d,t[117]=n,t[118]=p,t[119]=C,t[120]=Bt):Bt=t[120];let Vt;t[121]!==b.statusCategory||t[122]!==d.length||t[123]!==n||t[124]!==g||t[125]!==m?(Vt=d.length>0&&b.statusCategory===`deleted`&&(0,u.jsxs)(he,{gap:1,align:`center`,children:[(0,u.jsx)(we,{count:d.length,onClearSelection:()=>f([])}),(0,u.jsx)(s,{label:n(`data.folders.Restore`),tooltip:n(`data.folders.Restore`),icon:(0,u.jsx)(ve,{}),variant:`ghost`,onClick:()=>{m()}}),(0,u.jsx)(s,{label:n(`data.folders.Delete`),tooltip:n(`data.folders.Delete`),icon:(0,u.jsx)(be,{color:`var(--color-error)`}),variant:`ghost`,onClick:()=>{g()}})]}),t[121]=b.statusCategory,t[122]=d.length,t[123]=n,t[124]=g,t[125]=m,t[126]=Vt):Vt=t[126];let Ht=kt!==Ot||At!==bt,Ut;t[127]===C?Ut=t[128]:(Ut=e=>{C(e)},t[127]=C,t[128]=Ut);let Wt;t[129]!==bt||t[130]!==Ht||t[131]!==Ut?(Wt=(0,u.jsx)(je,{settingId:`admin-vfolder-list`,loading:Ht,value:bt,onChange:Ut}),t[129]=bt,t[130]=Ht,t[131]=Ut,t[132]=Wt):Wt=t[132];let Gt;t[133]===Symbol.for(`react.memo_cache_sentinel`)?(Gt=(0,u.jsx)(ye,{}),t[133]=Gt):Gt=t[133];let Kt;t[134]===n?Kt=t[135]:(Kt=n(`data.CreateFolder`),t[134]=n,t[135]=Kt);let qt;t[136]===h?qt=t[137]:(qt=()=>{h()},t[136]=h,t[137]=qt);let Jt;t[138]!==Kt||t[139]!==qt?(Jt=(0,u.jsx)(me,{variant:`primary`,icon:Gt,label:Kt,onClick:qt}),t[138]=Kt,t[139]=qt,t[140]=Jt):Jt=t[140];let Yt;t[141]!==Bt||t[142]!==Vt||t[143]!==Wt||t[144]!==Jt?(Yt=(0,u.jsxs)(he,{gap:2,children:[Bt,Vt,Wt,Jt]}),t[141]=Bt,t[142]=Vt,t[143]=Wt,t[144]=Jt,t[145]=Yt):Yt=t[145];let Xt;t[146]!==Z||t[147]!==Yt?(Xt=(0,u.jsxs)(he,{justify:`between`,wrap:`wrap`,gap:3,children:[Z,Yt]}),t[146]=Z,t[147]=Yt,t[148]=Xt):Xt=t[148];let Zt;t[149]===Symbol.for(`react.memo_cache_sentinel`)?(Zt=(0,u.jsx)(ie,{rows:4}),t[149]=Zt):Zt=t[149];let Qt=b.order,$t=kt!==Ot,en;t[150]===n?en=t[151]:(en=n(`data.folders.CannotDeployFromAdminMenu`),t[150]=n,t[151]=en);let Q;t[152]===(D==null?void 0:D.edges)?Q=t[153]:(Q=le(o(D==null?void 0:D.edges,`node`)),t[152]=D==null?void 0:D.edges,t[153]=Q);let tn;t[154]!==(D==null?void 0:D.edges)||t[155]!==b.statusCategory||t[156]!==d?(tn=b.statusCategory===`deleteComplete`?void 0:{type:`checkbox`,preserveSelectedRowKeys:!0,getCheckboxProps(e){return{disabled:Fe(e.vfolderStatus)&&e.vfolderStatus!==`DELETE_PENDING`}},onChange:e=>{i(e,le(o(D==null?void 0:D.edges,`node`)),f)},selectedRowKeys:o(d,rt)},t[154]=D==null?void 0:D.edges,t[155]=b.statusCategory,t[156]=d,t[157]=tn):tn=t[157];let nn=(D==null?void 0:D.count)??0,rn;t[158]!==y||t[159]!==nn||t[160]!==v.current||t[161]!==v.pageSize?(rn={pageSize:v.pageSize,current:v.current,total:nn,onChange(e,t){ue(e)&&ue(t)&&y({current:e,pageSize:t})}},t[158]=y,t[159]=nn,t[160]=v.current,t[161]=v.pageSize,t[162]=rn):rn=t[162];let an;t[163]===x?an=t[164]:(an=e=>{x({order:e??null})},t[163]=x,t[164]=an);let on;t[165]===C?on=t[166]:(on=()=>C(),t[165]=C,t[166]=on);let sn;t[167]!==x||t[168]!==y?(sn=e=>{x({filter:Ee(e)}),y({current:1}),f([])},t[167]=x,t[168]=y,t[169]=sn):sn=t[169];let cn;t[170]===C?cn=t[171]:(cn=e=>{f(t=>se(t,t=>t.id!==e)),C()},t[170]=C,t[171]=cn);let ln;t[172]===Symbol.for(`react.memo_cache_sentinel`)?(ln={cur_size:{hidden:!1},max_size:{hidden:!1},created_at:{hidden:!1}},t[172]=ln):ln=t[172];let un;t[173]!==Pe||t[174]!==Re?(un={columnOverrides:Pe,defaultColumnOverrides:ln,onColumnOverridesChange:Re},t[173]=Pe,t[174]=Re,t[175]=un):un=t[175];let dn;t[176]!==b.order||t[177]!==$t||t[178]!==en||t[179]!==Q||t[180]!==tn||t[181]!==rn||t[182]!==an||t[183]!==on||t[184]!==sn||t[185]!==cn||t[186]!==un?(dn=(0,u.jsx)(l.Suspense,{fallback:Zt,children:(0,u.jsx)(Be,{order:Qt,loading:$t,project:null,noDeployTooltip:en,vfoldersFrgmt:Q,rowSelection:tn,pagination:rn,onChangeOrder:an,onLabelsChanged:on,showLabelsByDefault:!0,onLabelClick:sn,onRemoveRow:cn,tableSettings:un})}),t[176]=b.order,t[177]=$t,t[178]=en,t[179]=Q,t[180]=tn,t[181]=rn,t[182]=an,t[183]=on,t[184]=sn,t[185]=cn,t[186]=un,t[187]=dn):dn=t[187];let fn;t[188]!==Xt||t[189]!==dn?(fn=(0,u.jsxs)(_e,{align:`stretch`,gap:3,children:[Xt,dn]}),t[188]=Xt,t[189]=dn,t[190]=fn):fn=t[190];let pn;t[191]!==k||t[192]!==M||t[193]!==fn?(pn=(0,u.jsxs)(de,{title:k,children:[M,fn]}),t[191]=k,t[192]=M,t[193]=fn,t[194]=pn):pn=t[194];let mn;t[195]!==p||t[196]!==C?(mn=(e,t)=>{e&&C(),t&&f(e=>se(e,e=>oe(t,e.id))),p()},t[195]=p,t[196]=C,t[197]=mn):mn=t[197];let hn;t[198]!==it||t[199]!==d||t[200]!==mn?(hn=(0,u.jsx)(He,{vfolderFrgmts:d,open:it,onRequestClose:mn}),t[198]=it,t[199]=d,t[200]=mn,t[201]=hn):hn=t[201];let gn;t[202]!==m||t[203]!==C?(gn=e=>{e&&(C(),f([])),m()},t[202]=m,t[203]=C,t[204]=gn):gn=t[204];let _n;t[205]!==ot||t[206]!==d||t[207]!==gn?(_n=(0,u.jsx)(Ue,{vfolderFrgmts:d,open:ot,onRequestClose:gn}),t[205]=ot,t[206]=d,t[207]=gn,t[208]=_n):_n=t[208];let vn;t[209]!==g||t[210]!==C?(vn=e=>{e&&(C(),f([])),g()},t[209]=g,t[210]=C,t[211]=vn):vn=t[211];let yn;t[212]!==ut||t[213]!==d||t[214]!==vn?(yn=(0,u.jsx)(Ie,{vfolderFrgmts:d,open:ut,onRequestClose:vn}),t[212]=ut,t[213]=d,t[214]=vn,t[215]=yn):yn=t[215];let bn;t[216]===n?bn=t[217]:(bn=n(`data.folders.AdminDataPageAlert`),t[216]=n,t[217]=bn);let xn;t[218]!==h||t[219]!==C?(xn=e=>{h(),e&&C()},t[218]=h,t[219]=C,t[220]=xn):xn=t[220];let Sn;t[221]!==ct||t[222]!==bn||t[223]!==xn?(Sn=(0,u.jsx)(Ve,{open:ct,autoMountScopeType:`PROJECT`,project:null,alertMessage:bn,onRequestClose:xn}),t[221]=ct,t[222]=bn,t[223]=xn,t[224]=Sn):Sn=t[224];let $;t[225]!==e||t[226]!==pn||t[227]!==hn||t[228]!==_n||t[229]!==yn||t[230]!==Sn?($=(0,u.jsxs)(_e,{align:`stretch`,gap:5,...e,children:[pn,hn,_n,yn,Sn]}),t[225]=e,t[226]=pn,t[227]=hn,t[228]=_n,t[229]=yn,t[230]=Sn,t[231]=$):$=t[231];let Cn;return t[232]!==r||t[233]!==$?(Cn=(0,u.jsx)(ke,{theme:r,children:$}),t[232]=r,t[233]=$,t[234]=Cn):Cn=t[234],Cn};function $e(e){return e}function et(e){return(0,u.jsx)(c,{value:e.value,label:e.label},e.value)}function tt(e){return{label:e,value:e}}function nt(e){var t;return{entityId:e.entityId,name:((t=e.metadata)==null?void 0:t.name)??void 0}}function rt(e){return e.id}export{d as default};

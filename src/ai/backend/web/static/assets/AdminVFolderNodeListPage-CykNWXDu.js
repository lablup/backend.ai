import{a as e}from"./rolldown-runtime-BWaJ3C7D.js";import{R as t,d as n,pr as r,q as ee}from"./icons-Cm6SihIr.js";import{t as i}from"./compiler-runtime-B6mv2hSz.js";import{j as te}from"./DefaultProviders-BjEaWL4q.js";import{d as ne}from"./useWebUIConfig-CaemH3-D.js";import{d as a,y as re}from"./helper-CWEq2B-F.js";import{t as o}from"./jsx-runtime-BapUIyWk.js";import{St as s,_t as c,lt as ie,tt as ae}from"./lodash-DTqlnsfv.js";/* empty css            */import{t as oe}from"./Button-DLHLqFcE.js";import{t as se}from"./IconButton-BR_hRh5S.js";import{n as l}from"./Skeleton-7NiiG1nY.js";import{t as ce}from"./VStack-eC8llNC6.js";import{t as le}from"./useTranslation-CYXq39wS.js";import{t as ue}from"./Badge-DV3o-0I6.js";import{r as de}from"./hooks-Bw9Y422o.js";import{t as u}from"./react-relay-B0k9xlR3.js";import{t as fe}from"./useToggle-lMQatHNm.js";import{l as pe,u as me}from"./helper-C9nxObhH.js";import{t as he}from"./BAIGraphQLPropertyFilter-DHfsOX1H.js";import{t as ge}from"./BAISkeleton-B3n6wMtr.js";import{t as _e}from"./BAISelectionLabel-DWau-F_a.js";import{c as ve,o as ye,u as be}from"./FolderExplorerOpener-BMrOM8wp.js";import{i as xe}from"./BAIEntityLabelCell-BVuEQurv.js";import{t as Se}from"./BAIEntityLabelBulkEditButton-aCtDec15.js";import{n as Ce}from"./AstryxSecondaryTheme-B6Bn8HOB.js";import{Ft as we,It as Te,fn as Ee,un as De}from"./index-D9lMgafb.js";import{t as Oe}from"./AutoUpdateFetchKeyButton-C01KnxgK.js";import{t as ke}from"./BAITabs-B-4mE8aD.js";import{n as Ae}from"./reactPaginationQueryOptions-XzZ4vp-4.js";import{a as je,c as Me,i as Ne,n as Pe,o as Fe,s as d,t as Ie}from"./VFolderNodesV2-BerPCOFg.js";import{t as Le}from"./FolderCreateModal-D56vS1JQ.js";import{n as Re,t as ze}from"./RestoreVFolderModalV2-D65nwM4W.js";var Be=i(),Ve=(function(){var e={defaultValue:null,kind:`LocalArgument`,name:`filter`},t={defaultValue:null,kind:`LocalArgument`,name:`filterForActiveCount`},n={defaultValue:null,kind:`LocalArgument`,name:`filterForDeleteCompleteCount`},r={defaultValue:null,kind:`LocalArgument`,name:`filterForDeletedCount`},ee={defaultValue:null,kind:`LocalArgument`,name:`limit`},i={defaultValue:null,kind:`LocalArgument`,name:`offset`},te={defaultValue:null,kind:`LocalArgument`,name:`orderBy`},ne=[{kind:`Variable`,name:`filter`,variableName:`filter`},{kind:`Variable`,name:`limit`,variableName:`limit`},{kind:`Variable`,name:`offset`,variableName:`offset`},{kind:`Variable`,name:`orderBy`,variableName:`orderBy`}],a={alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},re={alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},o={alias:`vfolderStatus`,args:null,kind:`ScalarField`,name:`status`,storageKey:null},s={alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null},c=[s],ie={alias:null,args:null,kind:`ScalarField`,name:`count`,storageKey:null},ae=[ie],oe={alias:`active`,args:[{kind:`Variable`,name:`filter`,variableName:`filterForActiveCount`}],concreteType:`VFolderConnection`,kind:`LinkedField`,name:`adminVfoldersV2`,plural:!1,selections:ae,storageKey:null},se={alias:`deleted`,args:[{kind:`Variable`,name:`filter`,variableName:`filterForDeletedCount`}],concreteType:`VFolderConnection`,kind:`LinkedField`,name:`adminVfoldersV2`,plural:!1,selections:ae,storageKey:null},l={alias:`deleteComplete`,args:[{kind:`Variable`,name:`filter`,variableName:`filterForDeleteCompleteCount`}],concreteType:`VFolderConnection`,kind:`LinkedField`,name:`adminVfoldersV2`,plural:!1,selections:ae,storageKey:null},ce=[{alias:null,args:null,kind:`ScalarField`,name:`expr`,storageKey:null}],le={alias:null,args:null,kind:`ScalarField`,name:`__typename`,storageKey:null},ue={alias:null,args:null,kind:`ScalarField`,name:`status`,storageKey:null},de={alias:null,args:null,kind:`ScalarField`,name:`row_id`,storageKey:null};return{fragment:{argumentDefinitions:[e,t,n,r,ee,i,te],kind:`Fragment`,metadata:null,name:`AdminVFolderNodeListPageQuery`,selections:[{alias:null,args:ne,concreteType:`VFolderConnection`,kind:`LinkedField`,name:`adminVfoldersV2`,plural:!1,selections:[{kind:`RequiredField`,field:{alias:null,args:null,concreteType:`VFolderEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{kind:`RequiredField`,field:{alias:null,args:null,concreteType:`VFolder`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{kind:`RequiredField`,field:a,action:`THROW`},re,o,{alias:null,args:null,concreteType:`VFolderMetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:c,storageKey:null},{args:null,kind:`FragmentSpread`,name:`VFolderNodesV2Fragment`},{args:null,kind:`FragmentSpread`,name:`DeleteVFolderModalV2Fragment`},{args:null,kind:`FragmentSpread`,name:`DeleteForeverVFolderModalV2Fragment`},{args:null,kind:`FragmentSpread`,name:`RestoreVFolderModalV2Fragment`}],storageKey:null},action:`THROW`}],storageKey:null},action:`THROW`},ie],storageKey:null},oe,se,l],type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[i,ee,e,te,t,r,n],kind:`Operation`,name:`AdminVFolderNodeListPageQuery`,selections:[{alias:null,args:ne,concreteType:`VFolderConnection`,kind:`LinkedField`,name:`adminVfoldersV2`,plural:!1,selections:[{alias:null,args:null,concreteType:`VFolderEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`VFolder`,kind:`LinkedField`,name:`node`,plural:!1,selections:[a,re,o,{alias:null,args:null,concreteType:`VFolderMetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[s,{alias:null,args:null,kind:`ScalarField`,name:`usageMode`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`quotaScopeId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`createdAt`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`lastUsed`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cloneable`,storageKey:null}],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`host`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`unmanagedPath`,storageKey:null},{alias:null,args:null,concreteType:`VFolderUsageInfo`,kind:`LinkedField`,name:`usage`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`numFiles`,storageKey:null},{alias:null,args:null,concreteType:`BinarySizeInfo`,kind:`LinkedField`,name:`usedBytes`,plural:!1,selections:ce,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`VFolderAccessControlInfo`,kind:`LinkedField`,name:`accessControl`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`permission`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`ownershipType`,storageKey:null}],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`permissions`,storageKey:null},{alias:null,args:null,concreteType:`VFolderQuotaInfo`,kind:`LinkedField`,name:`quota`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`maxFiles`,storageKey:null},{alias:null,args:null,concreteType:`BinarySizeInfo`,kind:`LinkedField`,name:`maxSize`,plural:!1,selections:ce,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`VFolderOwnershipInfo`,kind:`LinkedField`,name:`ownership`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`userId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`projectId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`creatorEmail`,storageKey:null},{alias:null,args:null,concreteType:`UserV2`,kind:`LinkedField`,name:`user`,plural:!1,selections:[{alias:null,args:null,concreteType:`UserV2BasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`email`,storageKey:null}],storageKey:null},a],storageKey:null},{alias:null,args:null,concreteType:`ProjectV2`,kind:`LinkedField`,name:`project`,plural:!1,selections:[{alias:null,args:null,concreteType:`ProjectBasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:c,storageKey:null},a],storageKey:null}],storageKey:null},{alias:null,args:[{kind:`Literal`,name:`limit`,value:100}],concreteType:`EntityLabelConnection`,kind:`LinkedField`,name:`entityLabels`,plural:!1,selections:[{alias:null,args:null,concreteType:`EntityLabelEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`EntityLabel`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`key`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`value`,storageKey:null},a,{alias:null,args:null,kind:`ScalarField`,name:`fieldId`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:`entityLabels(limit:100)`},{alias:null,args:[{kind:`Literal`,name:`limit`,value:1}],concreteType:`VFolderAutoMountConnection`,kind:`LinkedField`,name:`vfolderAutoMounts`,plural:!1,selections:[{alias:null,args:null,concreteType:`VFolderAutoMountEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`VFolderAutoMount`,kind:`LinkedField`,name:`node`,plural:!1,selections:[a,re,{alias:null,args:null,kind:`ScalarField`,name:`scopeType`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`scopeId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`mountDestination`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`subpath`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`mountPermission`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:`vfolderAutoMounts(limit:1)`},{kind:`InlineFragment`,selections:[{kind:`InlineFragment`,selections:[le,ue,s,de,{alias:null,args:null,kind:`ScalarField`,name:`status_info`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`status_data`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`type`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`access_key`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`service_ports`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`commit_status`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`user_id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`scaling_group`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`project_id`,storageKey:null},{alias:null,args:null,concreteType:`KernelConnection`,kind:`LinkedField`,name:`kernel_nodes`,plural:!1,selections:[{alias:null,args:null,concreteType:`KernelEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`KernelNode`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`container_id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`agent_id`,storageKey:null},a,de,{alias:null,args:null,kind:`ScalarField`,name:`cluster_idx`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_role`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_hostname`,storageKey:null},ue],storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`vfolder_mounts`,storageKey:null},{alias:null,args:null,concreteType:`VirtualFolderConnection`,kind:`LinkedField`,name:`vfolder_nodes`,plural:!1,selections:[{alias:null,args:null,concreteType:`VirtualFolderEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`VirtualFolderNode`,kind:`LinkedField`,name:`node`,plural:!1,selections:[s,a],storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`queue_position`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_size`,storageKey:null}],type:`ComputeSessionNode`,abstractKey:null},{kind:`InlineFragment`,selections:[le],type:`VFolder`,abstractKey:null},{kind:`InlineFragment`,selections:[le,ue,de,s],type:`VirtualFolderNode`,abstractKey:null}],type:`Node`,abstractKey:`__isNode`}],storageKey:null}],storageKey:null},ie],storageKey:null},oe,se,l]},params:{cacheID:`358e8b0d6b1e525b98242747dfdb189e`,id:null,metadata:{},name:`AdminVFolderNodeListPageQuery`,operationKind:`query`,text:`query AdminVFolderNodeListPageQuery(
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
`}}})();Ve.hash=`6dd6cb704e0b0acbf637acf75980200d`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var f=e(r(),1),He=u(),p=o(),Ue=`-created_at`,We=[`active`,`deleted`,`deleteComplete`],Ge={active:je,deleted:d,deleteComplete:Fe},Ke=[`all`,`general`,`data`,`automount`,`model`],qe={general:{usageMode:{equals:`GENERAL`}},data:{usageMode:{equals:`DATA`}},model:{usageMode:{equals:`MODEL`}}},Je=[`READY`,`CLONING`,`DELETE_PENDING`,`DELETE_ONGOING`,`DELETE_COMPLETE`,`DELETE_ERROR`],m=e=>{"use memo";let r=(0,Be.c)(232),{t:i}=le(),o=De(`vfolder`),u=ne(),[we,je]=te(`table_column_overrides.AdminVFolderNodeListPage`),Fe;r[0]===Symbol.for(`react.memo_cache_sentinel`)?(Fe=[],r[0]=Fe):Fe=r[0];let[d,m]=(0,f.useState)(Fe),[et,tt]=fe(!1),{toggle:h}=tt,[nt,rt]=fe(!1),{toggle:it}=rt,[at,ot]=fe(!1),{toggle:g}=ot,[st,ct]=fe(!1),{toggle:_}=ct,lt;r[1]===Symbol.for(`react.memo_cache_sentinel`)?(lt={current:1,pageSize:10},r[1]=lt):lt=r[1];let{baiPaginationOption:v,tablePaginationOption:y,setTablePaginationOption:b}=Ae(lt),ut,dt;r[2]===Symbol.for(`react.memo_cache_sentinel`)?(ut={order:ve(Pe),filter:ye(Ye),statusCategory:ve(We).withDefault(`active`),mode:ve(Ke).withDefault(`all`)},dt={history:`replace`},r[2]=ut,r[3]=dt):(ut=r[2],dt=r[3]);let[x,S]=be(ut,dt),C;r[4]!==x||r[5]!==y?(C={queryParams:x,tablePaginationOption:y},r[4]=x,r[5]=y,r[6]=C):C=r[6];let ft;r[7]!==x.statusCategory||r[8]!==C?(ft={[x.statusCategory]:C},r[7]=x.statusCategory,r[8]=C,r[9]=ft):ft=r[9];let pt=(0,f.useRef)(ft),mt,ht;r[10]!==x||r[11]!==y?(mt=()=>{pt.current[x.statusCategory]={queryParams:x,tablePaginationOption:y}},ht=[x,y],r[10]=x,r[11]=y,r[12]=mt,r[13]=ht):(mt=r[12],ht=r[13]),(0,f.useEffect)(mt,ht);let gt=qe[x.mode],[_t,w]=de(),vt=Ge[x.statusCategory],T;r[14]===gt?T=r[15]:(T=gt?[gt]:[],r[14]=gt,r[15]=T);let E;r[16]===x.filter?E=r[17]:(E=x.filter?[x.filter]:[],r[16]=x.filter,r[17]=E);let yt;r[18]!==vt||r[19]!==T||r[20]!==E?(yt={AND:[vt,...T,...E]},r[18]=vt,r[19]=T,r[20]=E,r[21]=yt):yt=r[21];let bt=yt,xt=v.offset,St=v.limit,Ct=x.order||Ue,D;r[22]===Ct?D=r[23]:(D=a(Ct),r[22]=Ct,r[23]=D);let wt;r[24]!==v.limit||r[25]!==v.offset||r[26]!==bt||r[27]!==D?(wt={offset:xt,limit:St,filter:bt,orderBy:D,filterForActiveCount:Ge.active,filterForDeletedCount:Ge.deleted,filterForDeleteCompleteCount:Ge.deleteComplete},r[24]=v.limit,r[25]=v.offset,r[26]=bt,r[27]=D,r[28]=wt):wt=r[28];let Tt=wt,Et=(0,f.useDeferredValue)(Tt),Dt=(0,f.useDeferredValue)(_t),Ot=Dt===`first`?`store-and-network`:`network-only`,kt;r[29]!==Dt||r[30]!==Ot?(kt={fetchPolicy:Ot,fetchKey:Dt},r[29]=Dt,r[30]=Ot,r[31]=kt):kt=r[31];let At=(0,He.useLazyLoadQuery)(Ve,Et,kt),O,k;r[32]===At?(O=r[33],k=r[34]):({adminVfoldersV2:O,...k}=At,r[32]=At,r[33]=O,r[34]=k);let A;r[35]===i?A=r[36]:(A=i(`data.Folders`),r[35]=i,r[36]=A);let jt=x.statusCategory,j;r[37]!==S||r[38]!==b?(j=e=>{let t=pt.current[e]||{mode:`all`};S(null),S({...t.queryParams,statusCategory:e},{history:`replace`}),b(t.tablePaginationOption||{current:1}),m([])},r[37]=S,r[38]=b,r[39]=j):j=r[39];let M;if(r[40]!==k||r[41]!==x.statusCategory||r[42]!==i){let e;r[44]!==k||r[45]!==x.statusCategory?(e=(e,t)=>{var n;let r=((n=k[t])==null?void 0:n.count)??0;return{key:t,label:e,endContent:r>0?(0,p.jsx)(ue,{label:r,variant:x.statusCategory===t?`info`:`neutral`}):void 0}},r[44]=k,r[45]=x.statusCategory,r[46]=e):e=r[46],M=c({active:i(`data.Active`),deleted:i(`data.folders.TrashBin`),deleteComplete:i(`data.folders.DeleteCompleted`)},e),r[40]=k,r[41]=x.statusCategory,r[42]=i,r[43]=M}else M=r[43];let N;r[47]!==x.statusCategory||r[48]!==j||r[49]!==M?(N=(0,p.jsx)(ke,{activeKey:jt,onChange:j,items:M}),r[47]=x.statusCategory,r[48]=j,r[49]=M,r[50]=N):N=r[50];let Mt;r[51]===Symbol.for(`react.memo_cache_sentinel`)?(Mt={flexShrink:1},r[51]=Mt):Mt=r[51];let Nt=x.mode,P;r[52]!==S||r[53]!==b?(P=e=>{S({mode:e}),b({current:1}),m([])},r[52]=S,r[53]=b,r[54]=P):P=r[54];let F;if(r[55]!==u.enableModelFolders||r[56]!==u.fasttrackEndpoint||r[57]!==i){let e;r[59]!==u.fasttrackEndpoint||r[60]!==i?(e=u.fasttrackEndpoint&&{label:i(`data.Pipeline`),value:`data`},r[59]=u.fasttrackEndpoint,r[60]=i,r[61]=e):e=r[61];let t;r[62]!==u.enableModelFolders||r[63]!==i?(t=u.enableModelFolders&&{label:i(`data.Models`),value:`model`},r[62]=u.enableModelFolders,r[63]=i,r[64]=t):t=r[64],F=pe([{label:i(`data.All`),value:`all`},{label:i(`data.General`),value:`general`},e,t]).map(Xe),r[55]=u.enableModelFolders,r[56]=u.fasttrackEndpoint,r[57]=i,r[58]=F}else F=r[58];let I;r[65]!==x.mode||r[66]!==P||r[67]!==F?(I=(0,p.jsx)(Te,{value:Nt,onChange:P,children:F}),r[65]=x.mode,r[66]=P,r[67]=F,r[68]=I):I=r[68];let L;r[69]===i?L=r[70]:(L=i(`data.folders.Name`),r[69]=i,r[70]=L);let R;r[71]===L?R=r[72]:(R={key:`name`,propertyLabel:L,type:`string`},r[71]=L,r[72]=R);let z;r[73]===i?z=r[74]:(z=i(`data.folders.Location`),r[73]=i,r[74]=z);let B;r[75]===z?B=r[76]:(B={key:`host`,propertyLabel:z,type:`string`},r[75]=z,r[76]=B);let V;r[77]===i?V=r[78]:(V=i(`data.folders.Status`),r[77]=i,r[78]=V);let Pt;r[79]===Symbol.for(`react.memo_cache_sentinel`)?(Pt=c([...Je],Ze),r[79]=Pt):Pt=r[79];let H;r[80]===V?H=r[81]:(H={key:`status`,propertyLabel:V,type:`enum`,strictSelection:!0,options:Pt},r[80]=V,r[81]=H);let U;r[82]===i?U=r[83]:(U=i(`data.folders.CreatedAt`),r[82]=i,r[83]=U);let W;r[84]===U?W=r[85]:(W={key:`createdAt`,propertyLabel:U,type:`datetime`},r[84]=U,r[85]=W);let G;r[86]===i?G=r[87]:(G=i(`data.folders.Cloneable`),r[86]=i,r[87]=G);let K;r[88]===G?K=r[89]:(K={key:`cloneable`,propertyLabel:G,type:`boolean`},r[88]=G,r[89]=K);let q;r[90]===i?q=r[91]:(q=i(`autoMount.AutoMount`),r[90]=i,r[91]=q);let J;r[92]===q?J=r[93]:(J={key:`autoMounts.exists`,propertyLabel:q,type:`boolean`},r[92]=q,r[93]=J);let Y;r[94]!==o||r[95]!==i?(Y=o?[{key:`labels.some.key`,propertyLabel:i(`entityLabel.LabelKey`),type:`string`},{key:`labels.some.value`,propertyLabel:i(`entityLabel.LabelValue`),type:`string`}]:[],r[94]=o,r[95]=i,r[96]=Y):Y=r[96];let X;r[97]!==R||r[98]!==B||r[99]!==H||r[100]!==W||r[101]!==K||r[102]!==J||r[103]!==Y?(X=[R,B,H,W,K,J,...Y],r[97]=R,r[98]=B,r[99]=H,r[100]=W,r[101]=K,r[102]=J,r[103]=Y,r[104]=X):X=r[104];let Ft=x.filter??void 0,Z;r[105]!==S||r[106]!==b?(Z=e=>{S({filter:e??null}),b({current:1}),m([])},r[105]=S,r[106]=b,r[107]=Z):Z=r[107];let Q;r[108]!==X||r[109]!==Ft||r[110]!==Z?(Q=(0,p.jsx)(he,{"data-testid":`vfolder-filter`,filterProperties:X,value:Ft,onChange:Z}),r[108]=X,r[109]=Ft,r[110]=Z,r[111]=Q):Q=r[111];let It;r[112]!==I||r[113]!==Q?(It=(0,p.jsxs)(l,{gap:3,align:`start`,style:Mt,wrap:`wrap`,children:[I,Q]}),r[112]=I,r[113]=Q,r[114]=It):It=r[114];let Lt;r[115]!==x.statusCategory||r[116]!==d||r[117]!==i||r[118]!==h||r[119]!==w?(Lt=d.length>0&&x.statusCategory===`active`&&(0,p.jsxs)(l,{gap:1,align:`center`,children:[(0,p.jsx)(_e,{count:d.length,onClearSelection:()=>m([])}),(0,p.jsx)(Se,{entityType:`vfolder`,targets:d.map(Qe),onLabelsChanged:()=>w()}),(0,p.jsx)(se,{label:i(`data.folders.MoveToTrash`),tooltip:i(`data.folders.MoveToTrash`),icon:(0,p.jsx)(n,{color:`var(--color-error)`}),variant:`ghost`,onClick:()=>{h()}})]}),r[115]=x.statusCategory,r[116]=d,r[117]=i,r[118]=h,r[119]=w,r[120]=Lt):Lt=r[120];let Rt;r[121]!==x.statusCategory||r[122]!==d.length||r[123]!==i||r[124]!==_||r[125]!==it?(Rt=d.length>0&&x.statusCategory===`deleted`&&(0,p.jsxs)(l,{gap:1,align:`center`,children:[(0,p.jsx)(_e,{count:d.length,onClearSelection:()=>m([])}),(0,p.jsx)(se,{label:i(`data.folders.Restore`),tooltip:i(`data.folders.Restore`),icon:(0,p.jsx)(t,{}),variant:`ghost`,onClick:()=>{it()}}),(0,p.jsx)(se,{label:i(`data.folders.Delete`),tooltip:i(`data.folders.Delete`),icon:(0,p.jsx)(n,{color:`var(--color-error)`}),variant:`ghost`,onClick:()=>{_()}})]}),r[121]=x.statusCategory,r[122]=d.length,r[123]=i,r[124]=_,r[125]=it,r[126]=Rt):Rt=r[126];let zt=Et!==Tt||Dt!==_t,Bt;r[127]===w?Bt=r[128]:(Bt=e=>{w(e)},r[127]=w,r[128]=Bt);let Vt;r[129]!==_t||r[130]!==zt||r[131]!==Bt?(Vt=(0,p.jsx)(Oe,{settingId:`admin-vfolder-list`,loading:zt,value:_t,onChange:Bt}),r[129]=_t,r[130]=zt,r[131]=Bt,r[132]=Vt):Vt=r[132];let Ht;r[133]===Symbol.for(`react.memo_cache_sentinel`)?(Ht=(0,p.jsx)(ee,{}),r[133]=Ht):Ht=r[133];let Ut;r[134]===i?Ut=r[135]:(Ut=i(`data.CreateFolder`),r[134]=i,r[135]=Ut);let Wt;r[136]===g?Wt=r[137]:(Wt=()=>{g()},r[136]=g,r[137]=Wt);let Gt;r[138]!==Ut||r[139]!==Wt?(Gt=(0,p.jsx)(oe,{variant:`primary`,icon:Ht,label:Ut,onClick:Wt}),r[138]=Ut,r[139]=Wt,r[140]=Gt):Gt=r[140];let Kt;r[141]!==Lt||r[142]!==Rt||r[143]!==Vt||r[144]!==Gt?(Kt=(0,p.jsxs)(l,{gap:2,children:[Lt,Rt,Vt,Gt]}),r[141]=Lt,r[142]=Rt,r[143]=Vt,r[144]=Gt,r[145]=Kt):Kt=r[145];let qt;r[146]!==It||r[147]!==Kt?(qt=(0,p.jsxs)(l,{justify:`between`,wrap:`wrap`,gap:3,children:[It,Kt]}),r[146]=It,r[147]=Kt,r[148]=qt):qt=r[148];let Jt;r[149]===Symbol.for(`react.memo_cache_sentinel`)?(Jt=(0,p.jsx)(ge,{rows:4}),r[149]=Jt):Jt=r[149];let Yt=x.order,Xt=Et!==Tt,Zt;r[150]===i?Zt=r[151]:(Zt=i(`data.folders.CannotDeployFromAdminMenu`),r[150]=i,r[151]=Zt);let Qt;r[152]===(O==null?void 0:O.edges)?Qt=r[153]:(Qt=me(c(O==null?void 0:O.edges,`node`)),r[152]=O==null?void 0:O.edges,r[153]=Qt);let $t;r[154]!==(O==null?void 0:O.edges)||r[155]!==x.statusCategory||r[156]!==d?($t=x.statusCategory===`deleteComplete`?void 0:{type:`checkbox`,preserveSelectedRowKeys:!0,getCheckboxProps(e){return{disabled:Me(e.vfolderStatus)&&e.vfolderStatus!==`DELETE_PENDING`}},onChange:e=>{re(e,me(c(O==null?void 0:O.edges,`node`)),m)},selectedRowKeys:c(d,$e)},r[154]=O==null?void 0:O.edges,r[155]=x.statusCategory,r[156]=d,r[157]=$t):$t=r[157];let en=(O==null?void 0:O.count)??0,tn;r[158]!==b||r[159]!==en||r[160]!==y.current||r[161]!==y.pageSize?(tn={pageSize:y.pageSize,current:y.current,total:en,onChange(e,t){ae(e)&&ae(t)&&b({current:e,pageSize:t})}},r[158]=b,r[159]=en,r[160]=y.current,r[161]=y.pageSize,r[162]=tn):tn=r[162];let nn;r[163]===S?nn=r[164]:(nn=e=>{S({order:e??null})},r[163]=S,r[164]=nn);let rn;r[165]===w?rn=r[166]:(rn=()=>w(),r[165]=w,r[166]=rn);let an;r[167]!==S||r[168]!==b?(an=e=>{S({filter:xe(e)}),b({current:1}),m([])},r[167]=S,r[168]=b,r[169]=an):an=r[169];let on;r[170]===w?on=r[171]:(on=e=>{m(t=>s(t,t=>t.id!==e)),w()},r[170]=w,r[171]=on);let sn;r[172]===Symbol.for(`react.memo_cache_sentinel`)?(sn={cur_size:{hidden:!1},max_size:{hidden:!1},created_at:{hidden:!1}},r[172]=sn):sn=r[172];let cn;r[173]!==we||r[174]!==je?(cn={columnOverrides:we,defaultColumnOverrides:sn,onColumnOverridesChange:je},r[173]=we,r[174]=je,r[175]=cn):cn=r[175];let ln;r[176]!==x.order||r[177]!==Xt||r[178]!==Zt||r[179]!==Qt||r[180]!==$t||r[181]!==tn||r[182]!==nn||r[183]!==rn||r[184]!==an||r[185]!==on||r[186]!==cn?(ln=(0,p.jsx)(f.Suspense,{fallback:Jt,children:(0,p.jsx)(Ie,{order:Yt,loading:Xt,project:null,noDeployTooltip:Zt,vfoldersFrgmt:Qt,rowSelection:$t,pagination:tn,onChangeOrder:nn,onLabelsChanged:rn,showLabelsByDefault:!0,onLabelClick:an,onRemoveRow:on,tableSettings:cn})}),r[176]=x.order,r[177]=Xt,r[178]=Zt,r[179]=Qt,r[180]=$t,r[181]=tn,r[182]=nn,r[183]=rn,r[184]=an,r[185]=on,r[186]=cn,r[187]=ln):ln=r[187];let un;r[188]!==qt||r[189]!==ln?(un=(0,p.jsxs)(ce,{align:`stretch`,gap:3,children:[qt,ln]}),r[188]=qt,r[189]=ln,r[190]=un):un=r[190];let dn;r[191]!==A||r[192]!==N||r[193]!==un?(dn=(0,p.jsxs)(Ee,{title:A,children:[N,un]}),r[191]=A,r[192]=N,r[193]=un,r[194]=dn):dn=r[194];let fn;r[195]!==h||r[196]!==w?(fn=(e,t)=>{e&&w(),t&&m(e=>s(e,e=>ie(t,e.id))),h()},r[195]=h,r[196]=w,r[197]=fn):fn=r[197];let pn;r[198]!==et||r[199]!==d||r[200]!==fn?(pn=(0,p.jsx)(Re,{vfolderFrgmts:d,open:et,onRequestClose:fn}),r[198]=et,r[199]=d,r[200]=fn,r[201]=pn):pn=r[201];let mn;r[202]!==it||r[203]!==w?(mn=e=>{e&&(w(),m([])),it()},r[202]=it,r[203]=w,r[204]=mn):mn=r[204];let hn;r[205]!==nt||r[206]!==d||r[207]!==mn?(hn=(0,p.jsx)(ze,{vfolderFrgmts:d,open:nt,onRequestClose:mn}),r[205]=nt,r[206]=d,r[207]=mn,r[208]=hn):hn=r[208];let gn;r[209]!==_||r[210]!==w?(gn=e=>{e&&(w(),m([])),_()},r[209]=_,r[210]=w,r[211]=gn):gn=r[211];let _n;r[212]!==st||r[213]!==d||r[214]!==gn?(_n=(0,p.jsx)(Ne,{vfolderFrgmts:d,open:st,onRequestClose:gn}),r[212]=st,r[213]=d,r[214]=gn,r[215]=_n):_n=r[215];let vn;r[216]===i?vn=r[217]:(vn=i(`data.folders.AdminDataPageAlert`),r[216]=i,r[217]=vn);let yn;r[218]!==g||r[219]!==w?(yn=e=>{g(),e&&w()},r[218]=g,r[219]=w,r[220]=yn):yn=r[220];let $;r[221]!==at||r[222]!==vn||r[223]!==yn?($=(0,p.jsx)(Le,{open:at,autoMountScopeType:`PROJECT`,project:null,alertMessage:vn,onRequestClose:yn}),r[221]=at,r[222]=vn,r[223]=yn,r[224]=$):$=r[224];let bn;return r[225]!==e||r[226]!==dn||r[227]!==pn||r[228]!==hn||r[229]!==_n||r[230]!==$?(bn=(0,p.jsx)(Ce,{children:(0,p.jsxs)(ce,{align:`stretch`,gap:5,...e,children:[dn,pn,hn,_n,$]})}),r[225]=e,r[226]=dn,r[227]=pn,r[228]=hn,r[229]=_n,r[230]=$,r[231]=bn):bn=r[231],bn};function Ye(e){return e}function Xe(e){return(0,p.jsx)(we,{value:e.value,label:e.label},e.value)}function Ze(e){return{label:e,value:e}}function Qe(e){var t;return{entityId:e.entityId,name:((t=e.metadata)==null?void 0:t.name)??void 0}}function $e(e){return e.id}export{m as default};

import{a as e}from"./rolldown-runtime-BWaJ3C7D.js";import{a as t,i as n,r}from"./framework-CVPMN6D0.js";import{c as ee,o as te,u as ne}from"./router-BAVgsFoR.js";import{d as re,y as i}from"./helper-DVZEHe3d.js";import{En as ie,F as ae,Lt as a,dr as oe,or as se,ot as ce,rr as le,st as ue,tn as de,ur as o,wt as fe}from"./ui-Cg3KFr3t.js";import{d as pe}from"./useWebUIConfig-CecnOIvh.js";import{Ii as me,Li as he,_i as ge,an as _e,gi as ve}from"./astryx-DnmuxL1V.js";import{M as ye,V as be,s as xe}from"./icons-B-SagFF4.js";import{t as Se}from"./i18n-tvR15jpE.js";import{t as Ce}from"./relay-B3Lw2zIC.js";import{t as we}from"./BAIGraphQLPropertyFilter-B_go_SoC.js";import{t as Te}from"./BAISelectionLabel-DekTTcZp.js";import{n as Ee,t as s}from"./BAISegmentedControlItem-bJJvzY5i.js";import{i as De}from"./BAIEntityLabelCell-DIq80DOT.js";import{t as Oe}from"./BAIEntityLabelBulkEditButton-DiRyiuVY.js";import{C as ke,S as Ae,k as je}from"./DefaultProviders-CzhMJg0D.js";import{t as Me}from"./AutoUpdateFetchKeyButton--Ebw5nWT.js";import{t as Ne}from"./BAITabs-C3xXb0jo.js";import{n as Pe}from"./reactPaginationQueryOptions-lEmUyH_X.js";import{a as Fe,c as Ie,i as Le,n as Re,o as ze,s as Be,t as Ve}from"./VFolderNodesV2-Cu-fgG68.js";import{t as He}from"./FolderCreateModal-XZjS2VRb.js";import{n as Ue,t as We}from"./RestoreVFolderModalV2-BRxWGiyG.js";var Ge=n(),Ke=(function(){var e={defaultValue:null,kind:`LocalArgument`,name:`filter`},t={defaultValue:null,kind:`LocalArgument`,name:`filterForActiveCount`},n={defaultValue:null,kind:`LocalArgument`,name:`filterForDeleteCompleteCount`},r={defaultValue:null,kind:`LocalArgument`,name:`filterForDeletedCount`},ee={defaultValue:null,kind:`LocalArgument`,name:`limit`},te={defaultValue:null,kind:`LocalArgument`,name:`offset`},ne={defaultValue:null,kind:`LocalArgument`,name:`orderBy`},re=[{kind:`Variable`,name:`filter`,variableName:`filter`},{kind:`Variable`,name:`limit`,variableName:`limit`},{kind:`Variable`,name:`offset`,variableName:`offset`},{kind:`Variable`,name:`orderBy`,variableName:`orderBy`}],i={alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},ie={alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},ae={alias:`vfolderStatus`,args:null,kind:`ScalarField`,name:`status`,storageKey:null},a={alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null},oe=[a],se={alias:null,args:null,kind:`ScalarField`,name:`count`,storageKey:null},ce=[se],le={alias:`active`,args:[{kind:`Variable`,name:`filter`,variableName:`filterForActiveCount`}],concreteType:`VFolderConnection`,kind:`LinkedField`,name:`adminVfoldersV2`,plural:!1,selections:ce,storageKey:null},ue={alias:`deleted`,args:[{kind:`Variable`,name:`filter`,variableName:`filterForDeletedCount`}],concreteType:`VFolderConnection`,kind:`LinkedField`,name:`adminVfoldersV2`,plural:!1,selections:ce,storageKey:null},de={alias:`deleteComplete`,args:[{kind:`Variable`,name:`filter`,variableName:`filterForDeleteCompleteCount`}],concreteType:`VFolderConnection`,kind:`LinkedField`,name:`adminVfoldersV2`,plural:!1,selections:ce,storageKey:null},o={alias:null,args:null,kind:`ScalarField`,name:`__typename`,storageKey:null},fe={alias:null,args:null,kind:`ScalarField`,name:`status`,storageKey:null},pe={alias:null,args:null,kind:`ScalarField`,name:`row_id`,storageKey:null};return{fragment:{argumentDefinitions:[e,t,n,r,ee,te,ne],kind:`Fragment`,metadata:null,name:`AdminVFolderNodeListPageQuery`,selections:[{alias:null,args:re,concreteType:`VFolderConnection`,kind:`LinkedField`,name:`adminVfoldersV2`,plural:!1,selections:[{kind:`RequiredField`,field:{alias:null,args:null,concreteType:`VFolderEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{kind:`RequiredField`,field:{alias:null,args:null,concreteType:`VFolder`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{kind:`RequiredField`,field:i,action:`THROW`},ie,ae,{alias:null,args:null,concreteType:`VFolderMetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:oe,storageKey:null},{args:null,kind:`FragmentSpread`,name:`VFolderNodesV2Fragment`},{args:null,kind:`FragmentSpread`,name:`DeleteVFolderModalV2Fragment`},{args:null,kind:`FragmentSpread`,name:`DeleteForeverVFolderModalV2Fragment`},{args:null,kind:`FragmentSpread`,name:`RestoreVFolderModalV2Fragment`}],storageKey:null},action:`THROW`}],storageKey:null},action:`THROW`},se],storageKey:null},le,ue,de],type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[te,ee,e,ne,t,r,n],kind:`Operation`,name:`AdminVFolderNodeListPageQuery`,selections:[{alias:null,args:re,concreteType:`VFolderConnection`,kind:`LinkedField`,name:`adminVfoldersV2`,plural:!1,selections:[{alias:null,args:null,concreteType:`VFolderEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`VFolder`,kind:`LinkedField`,name:`node`,plural:!1,selections:[i,ie,ae,{alias:null,args:null,concreteType:`VFolderMetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[a,{alias:null,args:null,kind:`ScalarField`,name:`usageMode`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`quotaScopeId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`createdAt`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`lastUsed`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cloneable`,storageKey:null}],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`host`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`unmanagedPath`,storageKey:null},{alias:null,args:null,concreteType:`VFolderAccessControlInfo`,kind:`LinkedField`,name:`accessControl`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`permission`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`ownershipType`,storageKey:null}],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`permissions`,storageKey:null},{alias:null,args:null,concreteType:`VFolderQuotaInfo`,kind:`LinkedField`,name:`quota`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`maxFiles`,storageKey:null},{alias:null,args:null,concreteType:`BinarySizeInfo`,kind:`LinkedField`,name:`maxSize`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`expr`,storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`VFolderOwnershipInfo`,kind:`LinkedField`,name:`ownership`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`userId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`projectId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`creatorEmail`,storageKey:null},{alias:null,args:null,concreteType:`UserV2`,kind:`LinkedField`,name:`user`,plural:!1,selections:[{alias:null,args:null,concreteType:`UserV2BasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`email`,storageKey:null}],storageKey:null},i],storageKey:null},{alias:null,args:null,concreteType:`ProjectV2`,kind:`LinkedField`,name:`project`,plural:!1,selections:[{alias:null,args:null,concreteType:`ProjectBasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:oe,storageKey:null},i],storageKey:null}],storageKey:null},{alias:null,args:[{kind:`Literal`,name:`limit`,value:100}],concreteType:`EntityLabelConnection`,kind:`LinkedField`,name:`entityLabels`,plural:!1,selections:[{alias:null,args:null,concreteType:`EntityLabelEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`EntityLabel`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`key`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`value`,storageKey:null},i,{alias:null,args:null,kind:`ScalarField`,name:`fieldId`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:`entityLabels(limit:100)`},{alias:null,args:[{kind:`Literal`,name:`limit`,value:1}],concreteType:`VFolderAutoMountConnection`,kind:`LinkedField`,name:`vfolderAutoMounts`,plural:!1,selections:[{alias:null,args:null,concreteType:`VFolderAutoMountEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`VFolderAutoMount`,kind:`LinkedField`,name:`node`,plural:!1,selections:[i,ie,{alias:null,args:null,kind:`ScalarField`,name:`scopeType`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`scopeId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`mountDestination`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`subpath`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`mountPermission`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:`vfolderAutoMounts(limit:1)`},{kind:`InlineFragment`,selections:[{kind:`InlineFragment`,selections:[o,fe,a,pe,{alias:null,args:null,kind:`ScalarField`,name:`status_info`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`status_data`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`type`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`access_key`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`service_ports`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`commit_status`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`user_id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`scaling_group`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`project_id`,storageKey:null},{alias:null,args:null,concreteType:`KernelConnection`,kind:`LinkedField`,name:`kernel_nodes`,plural:!1,selections:[{alias:null,args:null,concreteType:`KernelEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`KernelNode`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`container_id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`agent_id`,storageKey:null},i,pe,{alias:null,args:null,kind:`ScalarField`,name:`cluster_idx`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_role`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_hostname`,storageKey:null},fe],storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`vfolder_mounts`,storageKey:null},{alias:null,args:null,concreteType:`VirtualFolderConnection`,kind:`LinkedField`,name:`vfolder_nodes`,plural:!1,selections:[{alias:null,args:null,concreteType:`VirtualFolderEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`VirtualFolderNode`,kind:`LinkedField`,name:`node`,plural:!1,selections:[a,i],storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`queue_position`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_size`,storageKey:null}],type:`ComputeSessionNode`,abstractKey:null},{kind:`InlineFragment`,selections:[o],type:`VFolder`,abstractKey:null},{kind:`InlineFragment`,selections:[o,fe,pe,a],type:`VirtualFolderNode`,abstractKey:null}],type:`Node`,abstractKey:`__isNode`}],storageKey:null}],storageKey:null},se],storageKey:null},le,ue,de]},params:{cacheID:`ccd8cf53d84b61ff117e0db2be8f9f6d`,id:null,metadata:{},name:`AdminVFolderNodeListPageQuery`,operationKind:`query`,text:`query AdminVFolderNodeListPageQuery(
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
`}}})();Ke.hash=`6dd6cb704e0b0acbf637acf75980200d`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var c=e(t(),1),qe=Ce(),l=r(),Je=`-created_at`,Ye=[`active`,`deleted`,`deleteComplete`],Xe={active:Fe,deleted:Be,deleteComplete:ze},Ze=[`all`,`general`,`data`,`automount`,`model`],Qe={general:{usageMode:{equals:`GENERAL`}},data:{usageMode:{equals:`DATA`}},model:{usageMode:{equals:`MODEL`}}},$e=[`READY`,`CLONING`,`DELETE_PENDING`,`DELETE_ONGOING`,`DELETE_COMPLETE`,`DELETE_ERROR`],u=e=>{"use memo";let t=(0,Ge.c)(235),{t:n}=Se(),{admin:r}=ke(),Ce=de(`vfolder`),s=pe(),[Fe,ze]=je(`table_column_overrides.AdminVFolderNodeListPage`),Be;t[0]===Symbol.for(`react.memo_cache_sentinel`)?(Be=[],t[0]=Be):Be=t[0];let[u,d]=(0,c.useState)(Be),[at,ot]=a(!1),{toggle:f}=ot,[st,ct]=a(!1),{toggle:p}=ct,[lt,ut]=a(!1),{toggle:m}=ut,[dt,ft]=a(!1),{toggle:h}=ft,pt;t[1]===Symbol.for(`react.memo_cache_sentinel`)?(pt={current:1,pageSize:10},t[1]=pt):pt=t[1];let{baiPaginationOption:g,tablePaginationOption:_,setTablePaginationOption:v}=Pe(pt),mt,ht;t[2]===Symbol.for(`react.memo_cache_sentinel`)?(mt={order:ee(Re),filter:te(et),statusCategory:ee(Ye).withDefault(`active`),mode:ee(Ze).withDefault(`all`)},ht={history:`replace`},t[2]=mt,t[3]=ht):(mt=t[2],ht=t[3]);let[y,b]=ne(mt,ht),x;t[4]!==y||t[5]!==_?(x={queryParams:y,tablePaginationOption:_},t[4]=y,t[5]=_,t[6]=x):x=t[6];let gt;t[7]!==y.statusCategory||t[8]!==x?(gt={[y.statusCategory]:x},t[7]=y.statusCategory,t[8]=x,t[9]=gt):gt=t[9];let _t=(0,c.useRef)(gt),vt,yt;t[10]!==y||t[11]!==_?(vt=()=>{_t.current[y.statusCategory]={queryParams:y,tablePaginationOption:_}},yt=[y,_],t[10]=y,t[11]=_,t[12]=vt,t[13]=yt):(vt=t[12],yt=t[13]),(0,c.useEffect)(vt,yt);let bt=Qe[y.mode],[xt,S]=fe(),St=Xe[y.statusCategory],C;t[14]===bt?C=t[15]:(C=bt?[bt]:[],t[14]=bt,t[15]=C);let w;t[16]===y.filter?w=t[17]:(w=y.filter?[y.filter]:[],t[16]=y.filter,t[17]=w);let Ct;t[18]!==St||t[19]!==C||t[20]!==w?(Ct={AND:[St,...C,...w]},t[18]=St,t[19]=C,t[20]=w,t[21]=Ct):Ct=t[21];let wt=Ct,Tt=g.offset,Et=g.limit,Dt=y.order||Je,T;t[22]===Dt?T=t[23]:(T=re(Dt),t[22]=Dt,t[23]=T);let Ot;t[24]!==g.limit||t[25]!==g.offset||t[26]!==wt||t[27]!==T?(Ot={offset:Tt,limit:Et,filter:wt,orderBy:T,filterForActiveCount:Xe.active,filterForDeletedCount:Xe.deleted,filterForDeleteCompleteCount:Xe.deleteComplete},t[24]=g.limit,t[25]=g.offset,t[26]=wt,t[27]=T,t[28]=Ot):Ot=t[28];let kt=Ot,At=(0,c.useDeferredValue)(kt),jt=(0,c.useDeferredValue)(xt),Mt=jt===`first`?`store-and-network`:`network-only`,Nt;t[29]!==jt||t[30]!==Mt?(Nt={fetchPolicy:Mt,fetchKey:jt},t[29]=jt,t[30]=Mt,t[31]=Nt):Nt=t[31];let Pt=(0,qe.useLazyLoadQuery)(Ke,At,Nt),E,D;t[32]===Pt?(E=t[33],D=t[34]):({adminVfoldersV2:E,...D}=Pt,t[32]=Pt,t[33]=E,t[34]=D);let O;t[35]===n?O=t[36]:(O=n(`data.Folders`),t[35]=n,t[36]=O);let Ft=y.statusCategory,k;t[37]!==b||t[38]!==v?(k=e=>{let t=_t.current[e]||{mode:`all`};b(null),b({...t.queryParams,statusCategory:e},{history:`replace`}),v(t.tablePaginationOption||{current:1}),d([])},t[37]=b,t[38]=v,t[39]=k):k=t[39];let A;if(t[40]!==D||t[41]!==y.statusCategory||t[42]!==n){let e;t[44]!==D||t[45]!==y.statusCategory?(e=(e,t)=>{var n;let r=((n=D[t])==null?void 0:n.count)??0;return{key:t,label:e,endContent:r>0?(0,l.jsx)(_e,{label:r,variant:y.statusCategory===t?`info`:`neutral`}):void 0}},t[44]=D,t[45]=y.statusCategory,t[46]=e):e=t[46],A=o({active:n(`data.Active`),deleted:n(`data.folders.TrashBin`),deleteComplete:n(`data.folders.DeleteCompleted`)},e),t[40]=D,t[41]=y.statusCategory,t[42]=n,t[43]=A}else A=t[43];let j;t[47]!==y.statusCategory||t[48]!==k||t[49]!==A?(j=(0,l.jsx)(Ne,{activeKey:Ft,onChange:k,items:A}),t[47]=y.statusCategory,t[48]=k,t[49]=A,t[50]=j):j=t[50];let It;t[51]===Symbol.for(`react.memo_cache_sentinel`)?(It={flexShrink:1},t[51]=It):It=t[51];let Lt=y.mode,M;t[52]!==b||t[53]!==v?(M=e=>{b({mode:e}),v({current:1}),d([])},t[52]=b,t[53]=v,t[54]=M):M=t[54];let N;if(t[55]!==s.enableModelFolders||t[56]!==s.fasttrackEndpoint||t[57]!==n){let e;t[59]!==s.fasttrackEndpoint||t[60]!==n?(e=s.fasttrackEndpoint&&{label:n(`data.Pipeline`),value:`data`},t[59]=s.fasttrackEndpoint,t[60]=n,t[61]=e):e=t[61];let r;t[62]!==s.enableModelFolders||t[63]!==n?(r=s.enableModelFolders&&{label:n(`data.Models`),value:`model`},t[62]=s.enableModelFolders,t[63]=n,t[64]=r):r=t[64],N=ce([{label:n(`data.All`),value:`all`},{label:n(`data.General`),value:`general`},e,r]).map(tt),t[55]=s.enableModelFolders,t[56]=s.fasttrackEndpoint,t[57]=n,t[58]=N}else N=t[58];let P;t[65]!==y.mode||t[66]!==M||t[67]!==N?(P=(0,l.jsx)(Ee,{value:Lt,onChange:M,children:N}),t[65]=y.mode,t[66]=M,t[67]=N,t[68]=P):P=t[68];let F;t[69]===n?F=t[70]:(F=n(`data.folders.Name`),t[69]=n,t[70]=F);let I;t[71]===F?I=t[72]:(I={key:`name`,propertyLabel:F,type:`string`},t[71]=F,t[72]=I);let L;t[73]===n?L=t[74]:(L=n(`data.folders.Location`),t[73]=n,t[74]=L);let R;t[75]===L?R=t[76]:(R={key:`host`,propertyLabel:L,type:`string`},t[75]=L,t[76]=R);let z;t[77]===n?z=t[78]:(z=n(`data.folders.Status`),t[77]=n,t[78]=z);let Rt;t[79]===Symbol.for(`react.memo_cache_sentinel`)?(Rt=o([...$e],nt),t[79]=Rt):Rt=t[79];let B;t[80]===z?B=t[81]:(B={key:`status`,propertyLabel:z,type:`enum`,strictSelection:!0,options:Rt},t[80]=z,t[81]=B);let V;t[82]===n?V=t[83]:(V=n(`data.folders.CreatedAt`),t[82]=n,t[83]=V);let H;t[84]===V?H=t[85]:(H={key:`createdAt`,propertyLabel:V,type:`datetime`},t[84]=V,t[85]=H);let U;t[86]===n?U=t[87]:(U=n(`data.folders.Cloneable`),t[86]=n,t[87]=U);let W;t[88]===U?W=t[89]:(W={key:`cloneable`,propertyLabel:U,type:`boolean`},t[88]=U,t[89]=W);let G;t[90]===n?G=t[91]:(G=n(`autoMount.AutoMount`),t[90]=n,t[91]=G);let K;t[92]===G?K=t[93]:(K={key:`autoMounts.exists`,propertyLabel:G,type:`boolean`},t[92]=G,t[93]=K);let q;t[94]!==Ce||t[95]!==n?(q=Ce?[{key:`labels.some.key`,propertyLabel:n(`entityLabel.LabelKey`),type:`string`},{key:`labels.some.value`,propertyLabel:n(`entityLabel.LabelValue`),type:`string`}]:[],t[94]=Ce,t[95]=n,t[96]=q):q=t[96];let zt;t[97]!==I||t[98]!==R||t[99]!==B||t[100]!==H||t[101]!==W||t[102]!==K||t[103]!==q?(zt=[I,R,B,H,W,K,...q],t[97]=I,t[98]=R,t[99]=B,t[100]=H,t[101]=W,t[102]=K,t[103]=q,t[104]=zt):zt=t[104];let Bt=y.filter??void 0,J;t[105]!==b||t[106]!==v?(J=e=>{b({filter:e??null}),v({current:1}),d([])},t[105]=b,t[106]=v,t[107]=J):J=t[107];let Y;t[108]!==zt||t[109]!==Bt||t[110]!==J?(Y=(0,l.jsx)(we,{"data-testid":`vfolder-filter`,filterProperties:zt,value:Bt,onChange:J}),t[108]=zt,t[109]=Bt,t[110]=J,t[111]=Y):Y=t[111];let X;t[112]!==P||t[113]!==Y?(X=(0,l.jsxs)(ge,{gap:3,align:`start`,style:It,wrap:`wrap`,children:[P,Y]}),t[112]=P,t[113]=Y,t[114]=X):X=t[114];let Vt;t[115]!==y.statusCategory||t[116]!==u||t[117]!==n||t[118]!==f||t[119]!==S?(Vt=u.length>0&&y.statusCategory===`active`&&(0,l.jsxs)(ge,{gap:1,align:`center`,children:[(0,l.jsx)(Te,{count:u.length,onClearSelection:()=>d([])}),(0,l.jsx)(Oe,{entityType:`vfolder`,targets:u.map(rt),onLabelsChanged:()=>S()}),(0,l.jsx)(me,{label:n(`data.folders.MoveToTrash`),tooltip:n(`data.folders.MoveToTrash`),icon:(0,l.jsx)(xe,{color:`var(--color-error)`}),variant:`ghost`,onClick:()=>{f()}})]}),t[115]=y.statusCategory,t[116]=u,t[117]=n,t[118]=f,t[119]=S,t[120]=Vt):Vt=t[120];let Ht;t[121]!==y.statusCategory||t[122]!==u.length||t[123]!==n||t[124]!==h||t[125]!==p?(Ht=u.length>0&&y.statusCategory===`deleted`&&(0,l.jsxs)(ge,{gap:1,align:`center`,children:[(0,l.jsx)(Te,{count:u.length,onClearSelection:()=>d([])}),(0,l.jsx)(me,{label:n(`data.folders.Restore`),tooltip:n(`data.folders.Restore`),icon:(0,l.jsx)(ye,{}),variant:`ghost`,onClick:()=>{p()}}),(0,l.jsx)(me,{label:n(`data.folders.Delete`),tooltip:n(`data.folders.Delete`),icon:(0,l.jsx)(xe,{color:`var(--color-error)`}),variant:`ghost`,onClick:()=>{h()}})]}),t[121]=y.statusCategory,t[122]=u.length,t[123]=n,t[124]=h,t[125]=p,t[126]=Ht):Ht=t[126];let Ut=At!==kt||jt!==xt,Wt;t[127]===S?Wt=t[128]:(Wt=e=>{S(e)},t[127]=S,t[128]=Wt);let Gt;t[129]!==xt||t[130]!==Ut||t[131]!==Wt?(Gt=(0,l.jsx)(Me,{settingId:`admin-vfolder-list`,loading:Ut,value:xt,onChange:Wt}),t[129]=xt,t[130]=Ut,t[131]=Wt,t[132]=Gt):Gt=t[132];let Kt;t[133]===Symbol.for(`react.memo_cache_sentinel`)?(Kt=(0,l.jsx)(be,{}),t[133]=Kt):Kt=t[133];let qt;t[134]===n?qt=t[135]:(qt=n(`data.CreateFolder`),t[134]=n,t[135]=qt);let Jt;t[136]===m?Jt=t[137]:(Jt=()=>{m()},t[136]=m,t[137]=Jt);let Yt;t[138]!==qt||t[139]!==Jt?(Yt=(0,l.jsx)(he,{variant:`primary`,icon:Kt,label:qt,onClick:Jt}),t[138]=qt,t[139]=Jt,t[140]=Yt):Yt=t[140];let Xt;t[141]!==Vt||t[142]!==Ht||t[143]!==Gt||t[144]!==Yt?(Xt=(0,l.jsxs)(ge,{gap:2,children:[Vt,Ht,Gt,Yt]}),t[141]=Vt,t[142]=Ht,t[143]=Gt,t[144]=Yt,t[145]=Xt):Xt=t[145];let Zt;t[146]!==X||t[147]!==Xt?(Zt=(0,l.jsxs)(ge,{justify:`between`,wrap:`wrap`,gap:3,children:[X,Xt]}),t[146]=X,t[147]=Xt,t[148]=Zt):Zt=t[148];let Qt;t[149]===Symbol.for(`react.memo_cache_sentinel`)?(Qt=(0,l.jsx)(ae,{rows:4}),t[149]=Qt):Qt=t[149];let $t=y.order,en=At!==kt,tn;t[150]===n?tn=t[151]:(tn=n(`data.folders.CannotDeployFromAdminMenu`),t[150]=n,t[151]=tn);let Z;t[152]===(E==null?void 0:E.edges)?Z=t[153]:(Z=ue(o(E==null?void 0:E.edges,`node`)),t[152]=E==null?void 0:E.edges,t[153]=Z);let nn;t[154]!==(E==null?void 0:E.edges)||t[155]!==y.statusCategory||t[156]!==u?(nn=y.statusCategory===`deleteComplete`?void 0:{type:`checkbox`,preserveSelectedRowKeys:!0,getCheckboxProps(e){return{disabled:Ie(e.vfolderStatus)&&e.vfolderStatus!==`DELETE_PENDING`}},onChange:e=>{i(e,ue(o(E==null?void 0:E.edges,`node`)),d)},selectedRowKeys:o(u,it)},t[154]=E==null?void 0:E.edges,t[155]=y.statusCategory,t[156]=u,t[157]=nn):nn=t[157];let rn=(E==null?void 0:E.count)??0,an;t[158]!==v||t[159]!==rn||t[160]!==_.current||t[161]!==_.pageSize?(an={pageSize:_.pageSize,current:_.current,total:rn,onChange(e,t){le(e)&&le(t)&&v({current:e,pageSize:t})}},t[158]=v,t[159]=rn,t[160]=_.current,t[161]=_.pageSize,t[162]=an):an=t[162];let on;t[163]===b?on=t[164]:(on=e=>{b({order:e??null})},t[163]=b,t[164]=on);let sn;t[165]===S?sn=t[166]:(sn=()=>S(),t[165]=S,t[166]=sn);let cn;t[167]!==b||t[168]!==v?(cn=e=>{b({filter:De(e)}),v({current:1}),d([])},t[167]=b,t[168]=v,t[169]=cn):cn=t[169];let ln;t[170]===S?ln=t[171]:(ln=e=>{d(t=>oe(t,t=>t.id!==e)),S()},t[170]=S,t[171]=ln);let un;t[172]===Symbol.for(`react.memo_cache_sentinel`)?(un={max_size:{hidden:!1},created_at:{hidden:!1}},t[172]=un):un=t[172];let dn;t[173]!==Fe||t[174]!==ze?(dn={columnOverrides:Fe,defaultColumnOverrides:un,onColumnOverridesChange:ze},t[173]=Fe,t[174]=ze,t[175]=dn):dn=t[175];let fn;t[176]!==y.order||t[177]!==en||t[178]!==tn||t[179]!==Z||t[180]!==nn||t[181]!==an||t[182]!==on||t[183]!==sn||t[184]!==cn||t[185]!==ln||t[186]!==dn?(fn=(0,l.jsx)(c.Suspense,{fallback:Qt,children:(0,l.jsx)(Ve,{order:$t,loading:en,project:null,noDeployTooltip:tn,vfoldersFrgmt:Z,rowSelection:nn,pagination:an,onChangeOrder:on,onLabelsChanged:sn,showLabelsByDefault:!0,onLabelClick:cn,onRemoveRow:ln,tableSettings:dn})}),t[176]=y.order,t[177]=en,t[178]=tn,t[179]=Z,t[180]=nn,t[181]=an,t[182]=on,t[183]=sn,t[184]=cn,t[185]=ln,t[186]=dn,t[187]=fn):fn=t[187];let pn;t[188]!==Zt||t[189]!==fn?(pn=(0,l.jsxs)(ve,{align:`stretch`,gap:3,children:[Zt,fn]}),t[188]=Zt,t[189]=fn,t[190]=pn):pn=t[190];let mn;t[191]!==O||t[192]!==j||t[193]!==pn?(mn=(0,l.jsxs)(ie,{title:O,children:[j,pn]}),t[191]=O,t[192]=j,t[193]=pn,t[194]=mn):mn=t[194];let hn;t[195]!==f||t[196]!==S?(hn=(e,t)=>{e&&S(),t&&d(e=>oe(e,e=>se(t,e.id))),f()},t[195]=f,t[196]=S,t[197]=hn):hn=t[197];let gn;t[198]!==at||t[199]!==u||t[200]!==hn?(gn=(0,l.jsx)(Ue,{vfolderFrgmts:u,open:at,onRequestClose:hn}),t[198]=at,t[199]=u,t[200]=hn,t[201]=gn):gn=t[201];let _n;t[202]!==p||t[203]!==S?(_n=e=>{e&&(S(),d([])),p()},t[202]=p,t[203]=S,t[204]=_n):_n=t[204];let vn;t[205]!==st||t[206]!==u||t[207]!==_n?(vn=(0,l.jsx)(We,{vfolderFrgmts:u,open:st,onRequestClose:_n}),t[205]=st,t[206]=u,t[207]=_n,t[208]=vn):vn=t[208];let yn;t[209]!==h||t[210]!==S?(yn=e=>{e&&(S(),d([])),h()},t[209]=h,t[210]=S,t[211]=yn):yn=t[211];let bn;t[212]!==dt||t[213]!==u||t[214]!==yn?(bn=(0,l.jsx)(Le,{vfolderFrgmts:u,open:dt,onRequestClose:yn}),t[212]=dt,t[213]=u,t[214]=yn,t[215]=bn):bn=t[215];let xn;t[216]===n?xn=t[217]:(xn=n(`data.folders.AdminDataPageAlert`),t[216]=n,t[217]=xn);let Sn;t[218]!==m||t[219]!==S?(Sn=e=>{m(),e&&S()},t[218]=m,t[219]=S,t[220]=Sn):Sn=t[220];let Q;t[221]!==lt||t[222]!==xn||t[223]!==Sn?(Q=(0,l.jsx)(He,{open:lt,autoMountScopeType:`PROJECT`,project:null,alertMessage:xn,onRequestClose:Sn}),t[221]=lt,t[222]=xn,t[223]=Sn,t[224]=Q):Q=t[224];let $;t[225]!==e||t[226]!==mn||t[227]!==gn||t[228]!==vn||t[229]!==bn||t[230]!==Q?($=(0,l.jsxs)(ve,{align:`stretch`,gap:5,...e,children:[mn,gn,vn,bn,Q]}),t[225]=e,t[226]=mn,t[227]=gn,t[228]=vn,t[229]=bn,t[230]=Q,t[231]=$):$=t[231];let Cn;return t[232]!==r||t[233]!==$?(Cn=(0,l.jsx)(Ae,{theme:r,children:$}),t[232]=r,t[233]=$,t[234]=Cn):Cn=t[234],Cn};function et(e){return e}function tt(e){return(0,l.jsx)(s,{value:e.value,label:e.label},e.value)}function nt(e){return{label:e,value:e}}function rt(e){var t;return{entityId:e.entityId,name:((t=e.metadata)==null?void 0:t.name)??void 0}}function it(e){return e.id}export{u as default};

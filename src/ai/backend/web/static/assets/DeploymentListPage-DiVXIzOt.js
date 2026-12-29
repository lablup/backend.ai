import{a as e}from"./rolldown-runtime-BWaJ3C7D.js";import{a as t,i as n,r}from"./framework-CVPMN6D0.js";import{a as i,l as a,s as o}from"./router-D2WCgla4.js";import{G as s,d as c}from"./helper-D7yU-Rze.js";import{F as l,Hn as u,Lt as d,Z as f,Zt as p,cr as m,en as ee,rr as te,s as ne,st as re,wn as h,wt as ie}from"./ui-DN0-KC5t.js";import{Aa as ae,Ir as oe,Li as g}from"./astryx-Bz8_Hhsn.js";import{_ as se,s as ce}from"./icons-qWF6-uW3.js";import{t as le}from"./i18n-tvR15jpE.js";import{t as ue}from"./relay-B3Lw2zIC.js";import{t as de}from"./BAIGraphQLPropertyFilter-F-V4i5yq.js";import{t as fe}from"./BAIDeleteConfirmModal-BD0UBhpl.js";import{i as pe,t as me}from"./DeploymentSettingModal-DAaGESiT.js";import{t as he}from"./BAINameActionCell-BoqGXqK6.js";import{t as ge}from"./BAIEntityLabelSettingModal-DXdgROiC.js";import{i as _e}from"./BAIEntityLabelCell-BiOhV_u-.js";import{r as ve,t as ye}from"./BAIModelDeploymentNodes-CexAnbwh.js";import"./app-shim-BJJUl0LT.js";import{f as be,k as xe}from"./DefaultProviders-CA85cwHm.js";import{D as Se,t as Ce,w as we}from"./index-DmgHpAuW.js";import{t as Te}from"./AutoUpdateFetchKeyButton-UoAC3D-9.js";import{n as Ee}from"./reactPaginationQueryOptions-Dd9V6P1a.js";import{n as De}from"./useCreateActionArrival-D-SGISdq.js";import{n as Oe,r as ke,t as Ae}from"./DeploymentStatusCategoryControl-D6bheIht.js";import{t as je}from"./DeploymentRevisionDetailDrawer-BEEh8B7u.js";import{n as Me}from"./WebMCPDeploymentTools-ZklrgW9A.js";var Ne=n(),Pe=(function(){var e={defaultValue:null,kind:`LocalArgument`,name:`filter`},t={defaultValue:null,kind:`LocalArgument`,name:`limit`},n={defaultValue:null,kind:`LocalArgument`,name:`offset`},r={defaultValue:null,kind:`LocalArgument`,name:`orderBy`},i={defaultValue:null,kind:`LocalArgument`,name:`scope`},a=[{kind:`Variable`,name:`filter`,variableName:`filter`},{kind:`Variable`,name:`limit`,variableName:`limit`},{kind:`Variable`,name:`offset`,variableName:`offset`},{kind:`Variable`,name:`orderBy`,variableName:`orderBy`},{kind:`Variable`,name:`scope`,variableName:`scope`}],o={alias:null,args:null,kind:`ScalarField`,name:`count`,storageKey:null},s={alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},c={alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},l={alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null},u={alias:null,args:null,kind:`ScalarField`,name:`status`,storageKey:null},d={alias:null,args:null,kind:`ScalarField`,name:`revisionNumber`,storageKey:null},f={alias:null,args:null,kind:`ScalarField`,name:`createdAt`,storageKey:null},p={alias:null,args:null,concreteType:`VirtualFolderNode`,kind:`LinkedField`,name:`vfolder`,plural:!1,selections:[s,l,{alias:null,args:null,kind:`ScalarField`,name:`row_id`,storageKey:null}],storageKey:null},m={alias:null,args:null,kind:`ScalarField`,name:`vfolderId`,storageKey:null},ee={alias:null,args:null,kind:`ScalarField`,name:`mountDestination`,storageKey:null},te={alias:null,args:null,kind:`ScalarField`,name:`fieldId`,storageKey:null},ne={alias:null,args:null,kind:`ScalarField`,name:`value`,storageKey:null},re=[l,ne],h={alias:null,args:null,kind:`ScalarField`,name:`key`,storageKey:null},ie=[h,ne];return{fragment:{argumentDefinitions:[e,t,n,r,i],kind:`Fragment`,metadata:null,name:`DeploymentListPageQuery`,selections:[{alias:null,args:a,concreteType:`ModelDeploymentConnection`,kind:`LinkedField`,name:`scopedDeployments`,plural:!1,selections:[o,{alias:null,args:null,concreteType:`ModelDeploymentEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`ModelDeployment`,kind:`LinkedField`,name:`node`,plural:!1,selections:[s,c,{args:null,kind:`FragmentSpread`,name:`BAIModelDeploymentNodesFragment`},{args:null,kind:`FragmentSpread`,name:`DeploymentSettingModal_deployment`},{args:null,kind:`FragmentSpread`,name:`WebMCPDeploymentTools_deployments`},{alias:null,args:null,concreteType:`ModelDeploymentMetadata`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[l,u],storageKey:null},{alias:null,args:null,concreteType:`ModelRevision`,kind:`LinkedField`,name:`currentRevision`,plural:!1,selections:[s,d,{args:null,kind:`FragmentSpread`,name:`DeploymentRevisionDetail_revision`}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[i,e,r,t,n],kind:`Operation`,name:`DeploymentListPageQuery`,selections:[{alias:null,args:a,concreteType:`ModelDeploymentConnection`,kind:`LinkedField`,name:`scopedDeployments`,plural:!1,selections:[o,{alias:null,args:null,concreteType:`ModelDeploymentEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`ModelDeployment`,kind:`LinkedField`,name:`node`,plural:!1,selections:[s,c,{alias:null,args:null,kind:`ScalarField`,name:`currentRevisionId`,storageKey:null},{alias:null,args:null,concreteType:`ModelDeploymentMetadata`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`projectId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`domainName`,storageKey:null},l,u,f,{alias:null,args:null,kind:`ScalarField`,name:`updatedAt`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`resourceGroupName`,storageKey:null},{alias:null,args:null,concreteType:`ProjectV2`,kind:`LinkedField`,name:`projectV2`,plural:!1,selections:[{alias:null,args:null,concreteType:`ProjectBasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:[l],storageKey:null},s],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`tags`,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`ModelDeploymentNetworkAccess`,kind:`LinkedField`,name:`networkAccess`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`endpointUrl`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`preferredDomainName`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`openToPublic`,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`DeploymentStrategy`,kind:`LinkedField`,name:`defaultDeploymentStrategy`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`type`,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`ReplicaState`,kind:`LinkedField`,name:`replicaState`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`replicaCount`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`desiredReplicaCount`,storageKey:null}],storageKey:null},{alias:`runningReplicas`,args:[{kind:`Literal`,name:`filter`,value:{status:{equals:`RUNNING`}}}],concreteType:`ModelReplicaConnection`,kind:`LinkedField`,name:`replicas`,plural:!1,selections:[o],storageKey:`replicas(filter:{"status":{"equals":"RUNNING"}})`},{alias:null,args:null,concreteType:`ModelRevision`,kind:`LinkedField`,name:`currentRevision`,plural:!1,selections:[s,d,{alias:null,args:null,concreteType:`ModelMountConfig`,kind:`LinkedField`,name:`modelMountConfig`,plural:!1,selections:[p,m,ee,{alias:null,args:null,kind:`ScalarField`,name:`definitionPath`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`subpath`,storageKey:null}],storageKey:null},te,f,{alias:null,args:null,concreteType:`ClusterConfig`,kind:`LinkedField`,name:`clusterConfig`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`mode`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`size`,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`AllocatedResourceSlot`,kind:`LinkedField`,name:`resourceSlots`,plural:!0,selections:[{alias:null,args:null,kind:`ScalarField`,name:`slotName`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`quantity`,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`ResourceConfig`,kind:`LinkedField`,name:`resourceConfig`,plural:!1,selections:[{alias:null,args:null,concreteType:`ResourceOpts`,kind:`LinkedField`,name:`resourceOpts`,plural:!1,selections:[{alias:null,args:null,concreteType:`ResourceOptsEntry`,kind:`LinkedField`,name:`entries`,plural:!0,selections:re,storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`ModelRuntimeConfig`,kind:`LinkedField`,name:`modelRuntimeConfig`,plural:!1,selections:[{alias:null,args:null,concreteType:`RuntimeVariant`,kind:`LinkedField`,name:`runtimeVariant`,plural:!1,selections:[l,s],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`inferenceRuntimeConfig`,storageKey:null},{alias:null,args:null,concreteType:`EnvironmentVariables`,kind:`LinkedField`,name:`environ`,plural:!1,selections:[{alias:null,args:null,concreteType:`EnvironmentVariableEntry`,kind:`LinkedField`,name:`entries`,plural:!0,selections:re,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`RuntimeVariantPresetValue`,kind:`LinkedField`,name:`runtimeVariantPresetValues`,plural:!0,selections:[{alias:null,args:null,kind:`ScalarField`,name:`presetId`,storageKey:null},ne,{alias:null,args:null,concreteType:`RuntimeVariantPreset`,kind:`LinkedField`,name:`preset`,plural:!1,selections:[l,{alias:null,args:null,kind:`ScalarField`,name:`displayName`,storageKey:null},{alias:null,args:null,concreteType:`PresetTargetSpec`,kind:`LinkedField`,name:`targetSpec`,plural:!1,selections:[h],storageKey:null},s],storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`ExtraVFolderMountInfo`,kind:`LinkedField`,name:`extraMounts`,plural:!0,selections:[m,ee,{alias:null,args:null,kind:`ScalarField`,name:`mountPerm`,storageKey:null},p],storageKey:null},{alias:null,args:null,concreteType:`ImageV2`,kind:`LinkedField`,name:`imageV2`,plural:!1,selections:[s,{alias:null,args:null,concreteType:`ImageV2IdentityInfo`,kind:`LinkedField`,name:`identity`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`canonicalName`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`architecture`,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`ImageV2MetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[{alias:null,args:null,concreteType:`ImageV2TagEntry`,kind:`LinkedField`,name:`tags`,plural:!0,selections:ie,storageKey:null},{alias:null,args:null,concreteType:`ImageV2LabelEntry`,kind:`LinkedField`,name:`labels`,plural:!0,selections:ie,storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`ModelDefinition`,kind:`LinkedField`,name:`modelDefinition`,plural:!1,selections:[{alias:null,args:null,concreteType:`ModelConfig`,kind:`LinkedField`,name:`models`,plural:!0,selections:[l,{alias:null,args:null,kind:`ScalarField`,name:`modelPath`,storageKey:null},{alias:null,args:null,concreteType:`ModelServiceConfig`,kind:`LinkedField`,name:`service`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`command`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`startCommand`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`shell`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`port`,storageKey:null},{alias:null,args:null,concreteType:`PreStartAction`,kind:`LinkedField`,name:`preStartActions`,plural:!0,selections:[{alias:null,args:null,kind:`ScalarField`,name:`action`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`args`,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`ModelHealthCheck`,kind:`LinkedField`,name:`healthCheck`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`path`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`initialDelay`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`maxRetries`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`interval`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`maxWaitTime`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`expectedStatusCode`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:[{kind:`Literal`,name:`limit`,value:100}],concreteType:`EntityLabelConnection`,kind:`LinkedField`,name:`entityLabels`,plural:!1,selections:[{alias:null,args:null,concreteType:`EntityLabelEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`EntityLabel`,kind:`LinkedField`,name:`node`,plural:!1,selections:[h,ne,s,te],storageKey:null}],storageKey:null}],storageKey:`entityLabels(limit:100)`},{alias:null,args:null,concreteType:`UserV2`,kind:`LinkedField`,name:`creator`,plural:!1,selections:[s,{alias:null,args:null,concreteType:`UserV2BasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`email`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`username`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`fullName`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}]},params:{cacheID:`6235c334e7bc8cdeb1b618cc542bf143`,id:null,metadata:{},name:`DeploymentListPageQuery`,operationKind:`query`,text:`query DeploymentListPageQuery(
  $scope: DeploymentSearchScope!
  $filter: DeploymentFilter
  $orderBy: [DeploymentOrderBy!]
  $limit: Int
  $offset: Int
) {
  scopedDeployments(scope: $scope, filter: $filter, orderBy: $orderBy, limit: $limit, offset: $offset) {
    count
    edges {
      node {
        id
        entityId
        ...BAIModelDeploymentNodesFragment
        ...DeploymentSettingModal_deployment
        ...WebMCPDeploymentTools_deployments
        metadata {
          name
          status
        }
        currentRevision {
          id
          revisionNumber
          ...DeploymentRevisionDetail_revision
        }
      }
    }
  }
}

fragment BAIDeploymentOwnerInfo_deployment on ModelDeployment {
  id
  creator {
    id
    basicInfo {
      email
      username
      fullName
    }
  }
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

fragment BAIImageNodeSimpleTagV2Fragment on ImageV2 {
  identity {
    canonicalName
    architecture
  }
  metadata {
    tags {
      key
      value
    }
    labels {
      key
      value
    }
  }
}

fragment BAIModelDeploymentNodesFragment on ModelDeployment {
  id
  entityId
  currentRevisionId
  metadata {
    projectId
    domainName
    name
    status
    createdAt
    updatedAt
    resourceGroupName
    projectV2 {
      basicInfo {
        name
      }
      id
    }
  }
  networkAccess {
    endpointUrl
    preferredDomainName
    openToPublic
  }
  defaultDeploymentStrategy {
    type
  }
  replicaState {
    replicaCount
    desiredReplicaCount
  }
  runningReplicas: replicas(filter: {status: {equals: RUNNING}}) {
    count
  }
  currentRevision {
    id
    revisionNumber
    modelMountConfig {
      vfolder {
        id
        name
      }
    }
  }
  entityLabels(limit: 100) {
    ...BAIEntityLabelTokensFragment
    ...BAIEntityLabelSettingModalFragment
  }
  ...BAIDeploymentOwnerInfo_deployment
}

fragment DeploymentRevisionDetail_revision on ModelRevision {
  id
  fieldId
  revisionNumber
  createdAt
  clusterConfig {
    mode
    size
  }
  resourceSlots {
    slotName
    quantity
  }
  resourceConfig {
    resourceOpts {
      entries {
        name
        value
      }
    }
  }
  modelRuntimeConfig {
    runtimeVariant {
      name
      id
    }
    inferenceRuntimeConfig
    environ {
      entries {
        name
        value
      }
    }
    runtimeVariantPresetValues {
      presetId
      value
      preset {
        name
        displayName
        targetSpec {
          key
        }
        id
      }
    }
  }
  modelMountConfig {
    vfolderId
    mountDestination
    definitionPath
    subpath
    vfolder {
      id
      name
      ...FolderLink_vfolderNode
    }
  }
  extraMounts {
    vfolderId
    mountDestination
    mountPerm
    vfolder {
      id
      name
      ...FolderLink_vfolderNode
    }
  }
  imageV2 {
    id
    identity {
      canonicalName
      architecture
    }
    ...BAIImageNodeSimpleTagV2Fragment
  }
  modelDefinition {
    models {
      name
      modelPath
      service {
        command @since(version: "26.7.0")
        startCommand
        shell
        port
        preStartActions {
          action
          args
        }
        healthCheck {
          path
          initialDelay
          maxRetries
          interval
          maxWaitTime
          expectedStatusCode
        }
      }
    }
  }
}

fragment DeploymentSettingModal_deployment on ModelDeployment {
  id
  entityId
  metadata {
    name
    tags
    resourceGroupName
  }
  networkAccess {
    openToPublic
  }
  replicaState {
    replicaCount
    desiredReplicaCount
  }
}

fragment FolderLink_vfolderNode on VirtualFolderNode {
  row_id
  name
  ...VFolderNodeIdenticonFragment
}

fragment VFolderNodeIdenticonFragment on VirtualFolderNode {
  id
}

fragment WebMCPDeploymentTools_deployments on ModelDeployment {
  id
  metadata {
    name
    status
    createdAt
    updatedAt
    resourceGroupName
  }
  networkAccess {
    endpointUrl
    openToPublic
  }
  replicaState {
    desiredReplicaCount
  }
  runningReplicas: replicas(filter: {status: {equals: RUNNING}}) {
    count
  }
  currentRevision {
    revisionNumber
    modelMountConfig {
      vfolder {
        name
        id
      }
    }
    id
  }
}
`}}})();Pe.hash=`857549ed5e47533c78d5fbbe3571740d`;var Fe=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`input`}],t=[{alias:null,args:[{kind:`Variable`,name:`input`,variableName:`input`}],concreteType:`DeleteDeploymentPayload`,kind:`LinkedField`,name:`deleteModelDeployment`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`DeploymentListPageDeleteMutation`,selections:t,type:`Mutation`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`DeploymentListPageDeleteMutation`,selections:t},params:{cacheID:`4639cd2572faeb586296319d8202e23a`,id:null,metadata:{},name:`DeploymentListPageDeleteMutation`,operationKind:`mutation`,text:`mutation DeploymentListPageDeleteMutation(
  $input: DeleteDeploymentInput!
) {
  deleteModelDeployment(input: $input) {
    id
  }
}
`}}})();Fe.hash=`867cc2a31d2fc3342a0bafe7502c0483`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var _=e(t(),1),Ie=ue(),v=r(),Le=e=>{"use memo";var t,n;let r=(0,Ne.c)(181),{isCreating:l,onCloseCreate:d}=e,{t:h}=le(),{message:g}=ne.useApp(),{logger:ue}=p(),De=s(),Le=we(),[Re,Be]=(0,_.useState)(null),[Ve,He]=(0,_.useState)(null),Ue=ee(`deployment`),[y,We]=(0,_.useState)(null),[Ge,Ke]=(0,_.useState)(null),qe;r[0]===Symbol.for(`react.memo_cache_sentinel`)?(qe={current:1,pageSize:10},r[0]=qe):qe=r[0];let{baiPaginationOption:b,tablePaginationOption:x,setTablePaginationOption:S}=Ee(qe),Je,Ye;r[1]===Symbol.for(`react.memo_cache_sentinel`)?(Je={filter:i(ze),order:o(ve),statusCategory:o(Ae).withDefault(`serving`)},Ye={history:`replace`},r[1]=Je,r[2]=Ye):(Je=r[1],Ye=r[2]);let[C,w]=a(Je,Ye),[T,Xe]=xe(`table_column_overrides.DeploymentListPage`),[Ze,E]=ie(),[Qe]=be(),D=Se(),$e;r[3]===D?$e=r[4]:($e=Ce(D),r[3]=D,r[4]=$e);let et=$e,tt;r[5]===C.order?tt=r[6]:(tt=c(C.order),r[5]=C.order,r[6]=tt);let nt=tt,rt;r[7]===C.statusCategory?rt=r[8]:(rt=ke(C.statusCategory),r[7]=C.statusCategory,r[8]=rt);let it=rt,at;r[9]===D.id?at=r[10]:(at=D.id?{projectId:{equals:D.id}}:{},r[9]=D.id,r[10]=at);let ot=at,O;r[11]===Qe.uuid?O=r[12]:(O={user:[{value:Qe.uuid}]},r[11]=Qe.uuid,r[12]=O);let k;r[13]===C.filter?k=r[14]:(k=C.filter??{},r[13]=C.filter,r[14]=k);let A;r[15]!==ot||r[16]!==it||r[17]!==k?(A={...k,...it,...ot},r[15]=ot,r[16]=it,r[17]=k,r[18]=A):A=r[18];let st;r[19]!==b.limit||r[20]!==b.offset||r[21]!==nt||r[22]!==A||r[23]!==O?(st={scope:O,filter:A,orderBy:nt,limit:b.limit,offset:b.offset},r[19]=b.limit,r[20]=b.offset,r[21]=nt,r[22]=A,r[23]=O,r[24]=st):st=r[24];let ct=st,lt=(0,_.useDeferredValue)(ct),ut=(0,_.useDeferredValue)(Ze),dt=ut===`first`?`store-and-network`:`network-only`,ft;r[25]!==ut||r[26]!==dt?(ft={fetchPolicy:dt,fetchKey:ut},r[25]=ut,r[26]=dt,r[27]=ft):ft=r[27];let{scopedDeployments:j}=(0,Ie.useLazyLoadQuery)(Pe,lt,ft),M,N,pt,P;r[28]!==Ve||r[29]!==Re||r[30]!==(j==null?void 0:j.count)||r[31]!==(j==null?void 0:j.edges)?(M=re(m(j==null?void 0:j.edges,`node`)),P=(j==null?void 0:j.count)??0,N=Re==null?null:M.find(e=>e.id===Re)??null,pt=Ve==null?null:M.find(e=>e.id===Ve)??null,r[28]=Ve,r[29]=Re,r[30]=j==null?void 0:j.count,r[31]=j==null?void 0:j.edges,r[32]=M,r[33]=N,r[34]=pt,r[35]=P):(M=r[32],N=r[33],pt=r[34],P=r[35]);let F=pt,I=lt!==ct||ut!==Ze,[mt,ht]=(0,Ie.useMutation)(Fe),L;r[36]===h?L=r[37]:(L=h(`deployment.filter.Name`),r[36]=h,r[37]=L);let R;r[38]===L?R=r[39]:(R={key:`name`,propertyLabel:L,type:`string`},r[38]=L,r[39]=R);let z;r[40]===h?z=r[41]:(z=h(`deployment.filter.EndpointUrl`),r[40]=h,r[41]=z);let B;r[42]===z?B=r[43]:(B={key:`endpointUrl`,propertyLabel:z,type:`string`},r[42]=z,r[43]=B);let V;r[44]===h?V=r[45]:(V=h(`deployment.filter.OpenToPublic`),r[44]=h,r[45]=V);let H;r[46]===V?H=r[47]:(H={key:`openToPublic`,propertyLabel:V,type:`boolean`},r[46]=V,r[47]=H);let gt;r[48]!==Ue||r[49]!==h?(gt=Ue?[{key:`labels.some.key`,propertyLabel:h(`entityLabel.LabelKey`),type:`string`},{key:`labels.some.value`,propertyLabel:h(`entityLabel.LabelValue`),type:`string`}]:[],r[48]=Ue,r[49]=h,r[50]=gt):gt=r[50];let _t;r[51]!==R||r[52]!==B||r[53]!==H||r[54]!==gt?(_t=[R,B,H,...gt],r[51]=R,r[52]=B,r[53]=H,r[54]=gt,r[55]=_t):_t=r[55];let vt=_t,yt;r[56]===Symbol.for(`react.memo_cache_sentinel`)?(yt={flexShrink:1},r[56]=yt):yt=r[56];let U;r[57]!==w||r[58]!==S?(U=e=>{w({statusCategory:e}),S({current:1})},r[57]=w,r[58]=S,r[59]=U):U=r[59];let W;r[60]!==C.statusCategory||r[61]!==U?(W=(0,v.jsx)(Oe,{value:C.statusCategory,onChange:U}),r[60]=C.statusCategory,r[61]=U,r[62]=W):W=r[62];let bt=C.filter??void 0,G;r[63]!==w||r[64]!==S?(G=e=>{w({filter:e??null}),S({current:1})},r[63]=w,r[64]=S,r[65]=G):G=r[65];let K;r[66]!==vt||r[67]!==bt||r[68]!==G?(K=(0,v.jsx)(de,{filterProperties:vt,value:bt,onChange:G}),r[66]=vt,r[67]=bt,r[68]=G,r[69]=K):K=r[69];let q;r[70]!==W||r[71]!==K?(q=(0,v.jsxs)(u,{gap:`sm`,align:`start`,wrap:`wrap`,style:yt,children:[W,K]}),r[70]=W,r[71]=K,r[72]=q):q=r[72];let J;r[73]!==Ze||r[74]!==I||r[75]!==E?(J=(0,v.jsx)(u,{gap:`xs`,align:`center`,children:(0,v.jsx)(Te,{settingId:`deployment-list`,defaultAutoUpdateDelay:15e3,value:Ze,onChange:E,loading:I})}),r[73]=Ze,r[74]=I,r[75]=E,r[76]=J):J=r[76];let Y;r[77]!==q||r[78]!==J?(Y=(0,v.jsxs)(u,{justify:`between`,wrap:`wrap`,gap:`sm`,children:[q,J]}),r[77]=q,r[78]=J,r[79]=Y):Y=r[79];let xt=lt!==ct,X;r[80]===C.filter?X=r[81]:(X=te(C.filter)?null:JSON.stringify(C.filter),r[80]=C.filter,r[81]=X);let Z;r[82]!==C.order||r[83]!==C.statusCategory||r[84]!==X?(Z={statusCategory:C.statusCategory,filter:X,order:C.order},r[82]=C.order,r[83]=C.statusCategory,r[84]=X,r[85]=Z):Z=r[85];let St=et?N==null?void 0:N.id:null,Ct;r[86]!==T||r[87]!==M||r[88]!==xt||r[89]!==Z||r[90]!==St||r[91]!==x.current||r[92]!==x.pageSize||r[93]!==P?(Ct=(0,v.jsx)(Me,{deploymentsFrgmt:M,columnOverrides:T,page:x.current,pageSize:x.pageSize,total:P,pending:xt,viewParams:Z,editingDeploymentId:St}),r[86]=T,r[87]=M,r[88]=xt,r[89]=Z,r[90]=St,r[91]=x.current,r[92]=x.pageSize,r[93]=P,r[94]=Ct):Ct=r[94];let wt=Ue?We:void 0,Tt;r[95]!==w||r[96]!==S?(Tt=e=>{w({filter:_e(e)}),S({current:1})},r[95]=w,r[96]=S,r[97]=Tt):Tt=r[97];let Et;r[98]===w?Et=r[99]:(Et=e=>{w({order:e??null})},r[98]=w,r[99]=Et);let Dt;r[100]===S?Dt=r[101]:(Dt=(e,t)=>{S({current:e,pageSize:t})},r[100]=S,r[101]=Dt);let Ot;r[102]!==Dt||r[103]!==x.current||r[104]!==x.pageSize||r[105]!==P?(Ot={current:x.current,pageSize:x.pageSize,total:P,onChange:Dt},r[102]=Dt,r[103]=x.current,r[104]=x.pageSize,r[105]=P,r[106]=Ot):Ot=r[106];let kt;r[107]!==T||r[108]!==Xe?(kt={columnOverrides:T,onColumnOverridesChange:Xe},r[107]=T,r[108]=Xe,r[109]=kt):kt=r[109];let At;r[110]!==Le||r[111]!==M||r[112]!==h||r[113]!==De?(At=e=>{let t=[`name`,`status`,`endpointUrl`,`openToPublic`,`replicaSummary`,`model`,`currentRevisionNumber`,`createdAt`,`labels`,`id`,`updatedAt`,`resourceGroup`],n=new Set([`name`,`status`,`endpointUrl`,`openToPublic`,`replicaSummary`,`model`,`currentRevisionNumber`,`createdAt`]);return t.flatMap(t=>e.filter(e=>e.key===t)).map(e=>{let t=e;return e.key===`name`?t={...e,render:(e,t)=>{var n,r;let i=pe((n=t.metadata)==null?void 0:n.status);return(0,v.jsx)(he,{title:((r=t.metadata)==null?void 0:r.name)??`-`,onTitleClick:()=>De(`${Le(`deployments`)}/${t.entityId}`),copyable:!0,showActions:`always`,actions:[{key:`edit`,title:h(`deployment.EditDeployment`),icon:(0,v.jsx)(se,{}),disabled:i,onClick:()=>Be(t.id)},{key:`delete`,title:h(`deployment.DeleteDeployment`),icon:(0,v.jsx)(ce,{size:`1em`}),type:`danger`,disabled:i,onClick:()=>He(t.id)}]})}}:e.key===`currentRevisionNumber`&&(t={...e,render:(e,t)=>{let n=M.find(e=>e.id===t.id),r=n==null?void 0:n.currentRevision;return(r==null?void 0:r.revisionNumber)==null?(0,v.jsx)(ae,{color:`secondary`,children:`-`}):(0,v.jsx)(oe,{onClick:()=>Ke(r),children:`#${r.revisionNumber}`})}}),e.key===`name`?t:{...t,defaultHidden:!n.has(e.key)}})},r[110]=Le,r[111]=M,r[112]=h,r[113]=De,r[114]=At):At=r[114];let jt;r[115]!==M||r[116]!==I||r[117]!==C.order||r[118]!==wt||r[119]!==Tt||r[120]!==Et||r[121]!==Ot||r[122]!==kt||r[123]!==At?(jt=(0,v.jsx)(ye,{onEditLabels:wt,onLabelClick:Tt,deploymentsFrgmt:M,loading:I,order:C.order,onChangeOrder:Et,pagination:Ot,tableSettings:kt,customizeColumns:At}),r[115]=M,r[116]=I,r[117]=C.order,r[118]=wt,r[119]=Tt,r[120]=Et,r[121]=Ot,r[122]=kt,r[123]=At,r[124]=jt):jt=r[124];let Mt;r[125]!==Y||r[126]!==Ct||r[127]!==jt?(Mt=(0,v.jsxs)(u,{direction:`column`,align:`stretch`,gap:`sm`,children:[Y,Ct,jt]}),r[125]=Y,r[126]=Ct,r[127]=jt,r[128]=Mt):Mt=r[128];let Nt=!!y,Pt;if(r[129]!==y){var Ft;Pt=y?[{entityId:y.entityId,name:((Ft=y.metadata)==null?void 0:Ft.name)??void 0}]:[],r[129]=y,r[130]=Pt}else Pt=r[130];let It=y==null?void 0:y.entityLabels,Lt;r[131]===E?Lt=r[132]:(Lt=e=>{We(null),e&&E()},r[131]=E,r[132]=Lt);let Rt;r[133]!==Nt||r[134]!==Pt||r[135]!==It||r[136]!==Lt?(Rt=(0,v.jsx)(ge,{open:Nt,entityType:`deployment`,targets:Pt,entityLabelsFrgmt:It,onRequestClose:Lt}),r[133]=Nt,r[134]=Pt,r[135]=It,r[136]=Lt,r[137]=Rt):Rt=r[137];let zt;r[138]!==N||r[139]!==l||r[140]!==d||r[141]!==et||r[142]!==E?(zt=et!=null&&(0,v.jsx)(f,{children:(0,v.jsx)(me,{open:l||!!N,deploymentFrgmt:N??null,project:et,onRequestClose:e=>{d(),Be(null),e&&!N&&E()}})}),r[138]=N,r[139]=l,r[140]=d,r[141]=et,r[142]=E,r[143]=zt):zt=r[143];let Bt=!!F,Vt;r[144]===h?Vt=r[145]:(Vt=h(`deployment.DeleteDeployment`),r[144]=h,r[145]=Vt);let Q;r[146]===h?Q=r[147]:(Q=h(`deployment.Deployment`),r[146]=h,r[147]=Q);let Ht;if(r[148]!==F){var Ut;Ht=F?[{key:F.id,label:((Ut=F.metadata)==null?void 0:Ut.name)??``}]:[],r[148]=F,r[149]=Ht}else Ht=r[149];let Wt=(F==null||(t=F.metadata)==null?void 0:t.name)??``,Gt=(F==null||(n=F.metadata)==null?void 0:n.name)??``,Kt;r[150]===Gt?Kt=r[151]:(Kt={placeholder:Gt},r[150]=Gt,r[151]=Kt);let qt;r[152]===ht?qt=r[153]:(qt={loading:ht},r[152]=ht,r[153]=qt);let Jt;r[154]!==mt||r[155]!==F||r[156]!==ue||r[157]!==g||r[158]!==h||r[159]!==E?(Jt=()=>{F&&mt({variables:{input:{id:F.entityId}},onCompleted:(e,t)=>{t&&t.length>0?(ue.error(`Failed to delete deployment`,t),g.error(h(`deployment.FailedToDeleteDeployment`))):(g.success(h(`deployment.DeploymentDeleted`)),He(null),E())},onError:e=>{ue.error(`Failed to delete deployment`,e),g.error(h(`deployment.FailedToDeleteDeployment`))}})},r[154]=mt,r[155]=F,r[156]=ue,r[157]=g,r[158]=h,r[159]=E,r[160]=Jt):Jt=r[160];let Yt;r[161]===Symbol.for(`react.memo_cache_sentinel`)?(Yt=()=>He(null),r[161]=Yt):Yt=r[161];let Xt;r[162]!==Bt||r[163]!==Vt||r[164]!==Q||r[165]!==Ht||r[166]!==Wt||r[167]!==Kt||r[168]!==qt||r[169]!==Jt?(Xt=(0,v.jsx)(fe,{open:Bt,title:Vt,target:Q,items:Ht,confirmText:Wt,requireConfirmInput:!0,inputProps:Kt,okButtonProps:qt,onOk:Jt,onCancel:Yt}),r[162]=Bt,r[163]=Vt,r[164]=Q,r[165]=Ht,r[166]=Wt,r[167]=Kt,r[168]=qt,r[169]=Jt,r[170]=Xt):Xt=r[170];let Zt=!!Ge,Qt;r[171]===Symbol.for(`react.memo_cache_sentinel`)?(Qt=()=>Ke(null),r[171]=Qt):Qt=r[171];let $;r[172]!==Ge||r[173]!==Zt?($=(0,v.jsx)(f,{children:(0,v.jsx)(je,{open:Zt,revisionFrgmt:Ge,onClose:Qt})}),r[172]=Ge,r[173]=Zt,r[174]=$):$=r[174];let $t;return r[175]!==Mt||r[176]!==Rt||r[177]!==zt||r[178]!==Xt||r[179]!==$?($t=(0,v.jsxs)(v.Fragment,{children:[Mt,Rt,zt,Xt,$]}),r[175]=Mt,r[176]=Rt,r[177]=zt,r[178]=Xt,r[179]=$,r[180]=$t):$t=r[180],$t},Re=()=>{"use memo";let e=(0,Ne.c)(15),{t}=le(),[n,r]=d(!1),{setLeft:i,setRight:a}=r;De(a);let o;e[0]===t?o=e[1]:(o=t(`webui.menu.Deployments`),e[0]=t,e[1]=o);let s;e[2]===t?s=e[3]:(s=t(`deployment.CreateDeployment`),e[2]=t,e[3]=s);let c;e[4]!==a||e[5]!==s?(c=(0,v.jsx)(g,{variant:`primary`,label:s,onClick:a}),e[4]=a,e[5]=s,e[6]=c):c=e[6];let f;e[7]===Symbol.for(`react.memo_cache_sentinel`)?(f=(0,v.jsx)(l,{}),e[7]=f):f=e[7];let p;e[8]!==i||e[9]!==n?(p=(0,v.jsx)(_.Suspense,{fallback:f,children:(0,v.jsx)(Le,{isCreating:n,onCloseCreate:i})}),e[8]=i,e[9]=n,e[10]=p):p=e[10];let m;return e[11]!==o||e[12]!==c||e[13]!==p?(m=(0,v.jsx)(u,{direction:`column`,align:`stretch`,gap:`md`,children:(0,v.jsx)(h,{variant:`borderless`,title:o,extra:c,children:p})}),e[11]=o,e[12]=c,e[13]=p,e[14]=m):m=e[14],m};function ze(e){return typeof e==`object`&&e&&!Array.isArray(e)?e:{}}export{Re as default};

import{a as e}from"./rolldown-runtime-BWaJ3C7D.js";import{a as t,i as n,r}from"./framework-CVPMN6D0.js";import{c as i,o as a,u as o}from"./router-BAVgsFoR.js";import{G as s,d as c}from"./helper-DVZEHe3d.js";import{En as l,F as u,Lt as d,Qt as f,Wn as p,Z as m,ar as h,s as g,st as _,tn as v,ur as y,wt as b}from"./ui-Cg3KFr3t.js";import{Aa as ee,Ir as te,Li as x}from"./astryx-DnmuxL1V.js";import{_ as ne,s as re}from"./icons-B-SagFF4.js";import{t as ie}from"./i18n-tvR15jpE.js";import{t as ae}from"./relay-B3Lw2zIC.js";import{t as oe}from"./BAIGraphQLPropertyFilter-B_go_SoC.js";import{t as se}from"./BAIDeleteConfirmModal-CdMytaUJ.js";import{i as ce,t as le}from"./DeploymentSettingModal-c2nIZtdE.js";import{t as ue}from"./BAINameActionCell-f6ZMXuis.js";import{t as de}from"./BAIEntityLabelSettingModal-CM3mefVc.js";import{i as fe}from"./BAIEntityLabelCell-DIq80DOT.js";import{r as pe,t as me}from"./BAIModelDeploymentNodes-DS4-SfOn.js";import"./app-shim-D5p9X1KG.js";import{f as he,k as ge}from"./DefaultProviders-CzhMJg0D.js";import{A as _e,D as ve,t as ye,w as be}from"./index-DaK1R0r2.js";import{t as xe}from"./AutoUpdateFetchKeyButton--Ebw5nWT.js";import{n as Se}from"./reactPaginationQueryOptions-lEmUyH_X.js";import{n as Ce}from"./useCreateActionArrival-C2TwJjUn.js";import{n as we,r as Te,t as Ee}from"./DeploymentStatusCategoryControl-Dj5hsp0W.js";import{t as De}from"./DeploymentRevisionDetailDrawer-Dt_MRvBJ.js";import{n as Oe}from"./WebMCPDeploymentTools-CWBFifps.js";var ke=n(),Ae=(function(){var e={defaultValue:null,kind:`LocalArgument`,name:`filter`},t={defaultValue:null,kind:`LocalArgument`,name:`limit`},n={defaultValue:null,kind:`LocalArgument`,name:`offset`},r={defaultValue:null,kind:`LocalArgument`,name:`orderBy`},i={defaultValue:null,kind:`LocalArgument`,name:`scope`},a=[{kind:`Variable`,name:`filter`,variableName:`filter`},{kind:`Variable`,name:`limit`,variableName:`limit`},{kind:`Variable`,name:`offset`,variableName:`offset`},{kind:`Variable`,name:`orderBy`,variableName:`orderBy`},{kind:`Variable`,name:`scope`,variableName:`scope`}],o={alias:null,args:null,kind:`ScalarField`,name:`count`,storageKey:null},s={alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},c={alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},l={alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null},u={alias:null,args:null,kind:`ScalarField`,name:`status`,storageKey:null},d={alias:null,args:null,kind:`ScalarField`,name:`revisionNumber`,storageKey:null},f={alias:null,args:null,kind:`ScalarField`,name:`createdAt`,storageKey:null},p={alias:null,args:null,concreteType:`VirtualFolderNode`,kind:`LinkedField`,name:`vfolder`,plural:!1,selections:[s,l,{alias:null,args:null,kind:`ScalarField`,name:`row_id`,storageKey:null}],storageKey:null},m={alias:null,args:null,kind:`ScalarField`,name:`vfolderId`,storageKey:null},h={alias:null,args:null,kind:`ScalarField`,name:`mountDestination`,storageKey:null},g={alias:null,args:null,kind:`ScalarField`,name:`fieldId`,storageKey:null},_={alias:null,args:null,kind:`ScalarField`,name:`value`,storageKey:null},v=[l,_],y={alias:null,args:null,kind:`ScalarField`,name:`key`,storageKey:null},b=[y,_];return{fragment:{argumentDefinitions:[e,t,n,r,i],kind:`Fragment`,metadata:null,name:`DeploymentListPageQuery`,selections:[{alias:null,args:a,concreteType:`ModelDeploymentConnection`,kind:`LinkedField`,name:`scopedDeployments`,plural:!1,selections:[o,{alias:null,args:null,concreteType:`ModelDeploymentEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`ModelDeployment`,kind:`LinkedField`,name:`node`,plural:!1,selections:[s,c,{args:null,kind:`FragmentSpread`,name:`BAIModelDeploymentNodesFragment`},{args:null,kind:`FragmentSpread`,name:`DeploymentSettingModal_deployment`},{args:null,kind:`FragmentSpread`,name:`WebMCPDeploymentTools_deployments`},{alias:null,args:null,concreteType:`ModelDeploymentMetadata`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[l,u],storageKey:null},{alias:null,args:null,concreteType:`ModelRevision`,kind:`LinkedField`,name:`currentRevision`,plural:!1,selections:[s,d,{args:null,kind:`FragmentSpread`,name:`DeploymentRevisionDetail_revision`}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[i,e,r,t,n],kind:`Operation`,name:`DeploymentListPageQuery`,selections:[{alias:null,args:a,concreteType:`ModelDeploymentConnection`,kind:`LinkedField`,name:`scopedDeployments`,plural:!1,selections:[o,{alias:null,args:null,concreteType:`ModelDeploymentEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`ModelDeployment`,kind:`LinkedField`,name:`node`,plural:!1,selections:[s,c,{alias:null,args:null,kind:`ScalarField`,name:`currentRevisionId`,storageKey:null},{alias:null,args:null,concreteType:`ModelDeploymentMetadata`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`projectId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`domainName`,storageKey:null},l,u,f,{alias:null,args:null,kind:`ScalarField`,name:`updatedAt`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`resourceGroupName`,storageKey:null},{alias:null,args:null,concreteType:`ProjectV2`,kind:`LinkedField`,name:`projectV2`,plural:!1,selections:[{alias:null,args:null,concreteType:`ProjectBasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:[l],storageKey:null},s],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`tags`,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`ModelDeploymentNetworkAccess`,kind:`LinkedField`,name:`networkAccess`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`endpointUrl`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`preferredDomainName`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`openToPublic`,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`DeploymentStrategy`,kind:`LinkedField`,name:`defaultDeploymentStrategy`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`type`,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`ReplicaState`,kind:`LinkedField`,name:`replicaState`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`replicaCount`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`desiredReplicaCount`,storageKey:null}],storageKey:null},{alias:`runningReplicas`,args:[{kind:`Literal`,name:`filter`,value:{status:{equals:`RUNNING`}}}],concreteType:`ModelReplicaConnection`,kind:`LinkedField`,name:`replicas`,plural:!1,selections:[o],storageKey:`replicas(filter:{"status":{"equals":"RUNNING"}})`},{alias:null,args:null,concreteType:`ModelRevision`,kind:`LinkedField`,name:`currentRevision`,plural:!1,selections:[s,d,{alias:null,args:null,concreteType:`ModelMountConfig`,kind:`LinkedField`,name:`modelMountConfig`,plural:!1,selections:[p,m,h,{alias:null,args:null,kind:`ScalarField`,name:`definitionPath`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`subpath`,storageKey:null}],storageKey:null},g,f,{alias:null,args:null,concreteType:`ClusterConfig`,kind:`LinkedField`,name:`clusterConfig`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`mode`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`size`,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`AllocatedResourceSlot`,kind:`LinkedField`,name:`resourceSlots`,plural:!0,selections:[{alias:null,args:null,kind:`ScalarField`,name:`slotName`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`quantity`,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`ResourceConfig`,kind:`LinkedField`,name:`resourceConfig`,plural:!1,selections:[{alias:null,args:null,concreteType:`ResourceOpts`,kind:`LinkedField`,name:`resourceOpts`,plural:!1,selections:[{alias:null,args:null,concreteType:`ResourceOptsEntry`,kind:`LinkedField`,name:`entries`,plural:!0,selections:v,storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`ModelRuntimeConfig`,kind:`LinkedField`,name:`modelRuntimeConfig`,plural:!1,selections:[{alias:null,args:null,concreteType:`RuntimeVariant`,kind:`LinkedField`,name:`runtimeVariant`,plural:!1,selections:[l,s],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`inferenceRuntimeConfig`,storageKey:null},{alias:null,args:null,concreteType:`EnvironmentVariables`,kind:`LinkedField`,name:`environ`,plural:!1,selections:[{alias:null,args:null,concreteType:`EnvironmentVariableEntry`,kind:`LinkedField`,name:`entries`,plural:!0,selections:v,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`RuntimeVariantPresetValue`,kind:`LinkedField`,name:`runtimeVariantPresetValues`,plural:!0,selections:[{alias:null,args:null,kind:`ScalarField`,name:`presetId`,storageKey:null},_,{alias:null,args:null,concreteType:`RuntimeVariantPreset`,kind:`LinkedField`,name:`preset`,plural:!1,selections:[l,{alias:null,args:null,kind:`ScalarField`,name:`displayName`,storageKey:null},{alias:null,args:null,concreteType:`PresetTargetSpec`,kind:`LinkedField`,name:`targetSpec`,plural:!1,selections:[y],storageKey:null},s],storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`ExtraVFolderMountInfo`,kind:`LinkedField`,name:`extraMounts`,plural:!0,selections:[m,h,{alias:null,args:null,kind:`ScalarField`,name:`mountPerm`,storageKey:null},p],storageKey:null},{alias:null,args:null,concreteType:`ImageV2`,kind:`LinkedField`,name:`imageV2`,plural:!1,selections:[s,{alias:null,args:null,concreteType:`ImageV2IdentityInfo`,kind:`LinkedField`,name:`identity`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`canonicalName`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`architecture`,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`ImageV2MetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[{alias:null,args:null,concreteType:`ImageV2TagEntry`,kind:`LinkedField`,name:`tags`,plural:!0,selections:b,storageKey:null},{alias:null,args:null,concreteType:`ImageV2LabelEntry`,kind:`LinkedField`,name:`labels`,plural:!0,selections:b,storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`ModelDefinition`,kind:`LinkedField`,name:`modelDefinition`,plural:!1,selections:[{alias:null,args:null,concreteType:`ModelConfig`,kind:`LinkedField`,name:`models`,plural:!0,selections:[l,{alias:null,args:null,kind:`ScalarField`,name:`modelPath`,storageKey:null},{alias:null,args:null,concreteType:`ModelServiceConfig`,kind:`LinkedField`,name:`service`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`command`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`startCommand`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`shell`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`port`,storageKey:null},{alias:null,args:null,concreteType:`PreStartAction`,kind:`LinkedField`,name:`preStartActions`,plural:!0,selections:[{alias:null,args:null,kind:`ScalarField`,name:`action`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`args`,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`ModelHealthCheck`,kind:`LinkedField`,name:`healthCheck`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`path`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`initialDelay`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`maxRetries`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`interval`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`maxWaitTime`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`expectedStatusCode`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:[{kind:`Literal`,name:`limit`,value:100}],concreteType:`EntityLabelConnection`,kind:`LinkedField`,name:`entityLabels`,plural:!1,selections:[{alias:null,args:null,concreteType:`EntityLabelEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`EntityLabel`,kind:`LinkedField`,name:`node`,plural:!1,selections:[y,_,s,g],storageKey:null}],storageKey:null}],storageKey:`entityLabels(limit:100)`},{alias:null,args:null,concreteType:`UserV2`,kind:`LinkedField`,name:`creator`,plural:!1,selections:[s,{alias:null,args:null,concreteType:`UserV2BasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`email`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`username`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`fullName`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}]},params:{cacheID:`6235c334e7bc8cdeb1b618cc542bf143`,id:null,metadata:{},name:`DeploymentListPageQuery`,operationKind:`query`,text:`query DeploymentListPageQuery(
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
`}}})();Ae.hash=`857549ed5e47533c78d5fbbe3571740d`;var je=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`input`}],t=[{alias:null,args:[{kind:`Variable`,name:`input`,variableName:`input`}],concreteType:`DeleteDeploymentPayload`,kind:`LinkedField`,name:`deleteModelDeployment`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`DeploymentListPageDeleteMutation`,selections:t,type:`Mutation`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`DeploymentListPageDeleteMutation`,selections:t},params:{cacheID:`4639cd2572faeb586296319d8202e23a`,id:null,metadata:{},name:`DeploymentListPageDeleteMutation`,operationKind:`mutation`,text:`mutation DeploymentListPageDeleteMutation(
  $input: DeleteDeploymentInput!
) {
  deleteModelDeployment(input: $input) {
    id
  }
}
`}}})();je.hash=`867cc2a31d2fc3342a0bafe7502c0483`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var S=e(t(),1),Me=ae(),C=r(),Ne=e=>{"use memo";var t,n;let r=(0,ke.c)(181),{isCreating:l,onCloseCreate:u}=e,{t:d}=ie(),{message:x}=g.useApp(),{logger:ae}=f(),_e=s(),Ce=be(),[Ne,Pe]=(0,S.useState)(null),[Ie,Le]=(0,S.useState)(null),Re=v(`deployment`),[w,ze]=(0,S.useState)(null),[Be,Ve]=(0,S.useState)(null),He;r[0]===Symbol.for(`react.memo_cache_sentinel`)?(He={current:1,pageSize:10},r[0]=He):He=r[0];let{baiPaginationOption:T,tablePaginationOption:E,setTablePaginationOption:D}=Se(He),Ue,We;r[1]===Symbol.for(`react.memo_cache_sentinel`)?(Ue={filter:a(Fe),order:i(pe),statusCategory:i(Ee).withDefault(`serving`)},We={history:`replace`},r[1]=Ue,r[2]=We):(Ue=r[1],We=r[2]);let[O,k]=o(Ue,We),[A,Ge]=ge(`table_column_overrides.DeploymentListPage`),[Ke,j]=b(),[qe]=he(),M=ve(),Je;r[3]===M?Je=r[4]:(Je=ye(M),r[3]=M,r[4]=Je);let Ye=Je,Xe;r[5]===O.order?Xe=r[6]:(Xe=c(O.order),r[5]=O.order,r[6]=Xe);let Ze=Xe,Qe;r[7]===O.statusCategory?Qe=r[8]:(Qe=Te(O.statusCategory),r[7]=O.statusCategory,r[8]=Qe);let $e=Qe,et;r[9]===M.id?et=r[10]:(et=M.id?{projectId:{equals:M.id}}:{},r[9]=M.id,r[10]=et);let tt=et,N;r[11]===qe.uuid?N=r[12]:(N={user:[{value:qe.uuid}]},r[11]=qe.uuid,r[12]=N);let P;r[13]===O.filter?P=r[14]:(P=O.filter??{},r[13]=O.filter,r[14]=P);let F;r[15]!==tt||r[16]!==$e||r[17]!==P?(F={...P,...$e,...tt},r[15]=tt,r[16]=$e,r[17]=P,r[18]=F):F=r[18];let nt;r[19]!==T.limit||r[20]!==T.offset||r[21]!==Ze||r[22]!==F||r[23]!==N?(nt={scope:N,filter:F,orderBy:Ze,limit:T.limit,offset:T.offset},r[19]=T.limit,r[20]=T.offset,r[21]=Ze,r[22]=F,r[23]=N,r[24]=nt):nt=r[24];let rt=nt,it=(0,S.useDeferredValue)(rt),at=(0,S.useDeferredValue)(Ke),ot=at===`first`?`store-and-network`:`network-only`,st;r[25]!==at||r[26]!==ot?(st={fetchPolicy:ot,fetchKey:at},r[25]=at,r[26]=ot,r[27]=st):st=r[27];let{scopedDeployments:I}=(0,Me.useLazyLoadQuery)(Ae,it,st),L,R,ct,z;r[28]!==Ie||r[29]!==Ne||r[30]!==(I==null?void 0:I.count)||r[31]!==(I==null?void 0:I.edges)?(L=_(y(I==null?void 0:I.edges,`node`)),z=(I==null?void 0:I.count)??0,R=Ne==null?null:L.find(e=>e.id===Ne)??null,ct=Ie==null?null:L.find(e=>e.id===Ie)??null,r[28]=Ie,r[29]=Ne,r[30]=I==null?void 0:I.count,r[31]=I==null?void 0:I.edges,r[32]=L,r[33]=R,r[34]=ct,r[35]=z):(L=r[32],R=r[33],ct=r[34],z=r[35]);let B=ct,V=it!==rt||at!==Ke,[lt,ut]=(0,Me.useMutation)(je),H;r[36]===d?H=r[37]:(H=d(`deployment.filter.Name`),r[36]=d,r[37]=H);let U;r[38]===H?U=r[39]:(U={key:`name`,propertyLabel:H,type:`string`},r[38]=H,r[39]=U);let W;r[40]===d?W=r[41]:(W=d(`deployment.filter.EndpointUrl`),r[40]=d,r[41]=W);let G;r[42]===W?G=r[43]:(G={key:`endpointUrl`,propertyLabel:W,type:`string`},r[42]=W,r[43]=G);let K;r[44]===d?K=r[45]:(K=d(`deployment.filter.OpenToPublic`),r[44]=d,r[45]=K);let q;r[46]===K?q=r[47]:(q={key:`openToPublic`,propertyLabel:K,type:`boolean`},r[46]=K,r[47]=q);let dt;r[48]!==Re||r[49]!==d?(dt=Re?[{key:`labels.some.key`,propertyLabel:d(`entityLabel.LabelKey`),type:`string`},{key:`labels.some.value`,propertyLabel:d(`entityLabel.LabelValue`),type:`string`}]:[],r[48]=Re,r[49]=d,r[50]=dt):dt=r[50];let ft;r[51]!==U||r[52]!==G||r[53]!==q||r[54]!==dt?(ft=[U,G,q,...dt],r[51]=U,r[52]=G,r[53]=q,r[54]=dt,r[55]=ft):ft=r[55];let pt=ft,mt;r[56]===Symbol.for(`react.memo_cache_sentinel`)?(mt={flexShrink:1},r[56]=mt):mt=r[56];let J;r[57]!==k||r[58]!==D?(J=e=>{k({statusCategory:e}),D({current:1})},r[57]=k,r[58]=D,r[59]=J):J=r[59];let Y;r[60]!==O.statusCategory||r[61]!==J?(Y=(0,C.jsx)(we,{value:O.statusCategory,onChange:J}),r[60]=O.statusCategory,r[61]=J,r[62]=Y):Y=r[62];let ht=O.filter??void 0,X;r[63]!==k||r[64]!==D?(X=e=>{k({filter:e??null}),D({current:1})},r[63]=k,r[64]=D,r[65]=X):X=r[65];let Z;r[66]!==pt||r[67]!==ht||r[68]!==X?(Z=(0,C.jsx)(oe,{filterProperties:pt,value:ht,onChange:X}),r[66]=pt,r[67]=ht,r[68]=X,r[69]=Z):Z=r[69];let gt;r[70]!==Y||r[71]!==Z?(gt=(0,C.jsxs)(p,{gap:`sm`,align:`start`,wrap:`wrap`,style:mt,children:[Y,Z]}),r[70]=Y,r[71]=Z,r[72]=gt):gt=r[72];let _t;r[73]!==Ke||r[74]!==V||r[75]!==j?(_t=(0,C.jsx)(p,{gap:`xs`,align:`center`,children:(0,C.jsx)(xe,{settingId:`deployment-list`,defaultAutoUpdateDelay:15e3,value:Ke,onChange:j,loading:V})}),r[73]=Ke,r[74]=V,r[75]=j,r[76]=_t):_t=r[76];let vt;r[77]!==gt||r[78]!==_t?(vt=(0,C.jsxs)(p,{justify:`between`,wrap:`wrap`,gap:`sm`,children:[gt,_t]}),r[77]=gt,r[78]=_t,r[79]=vt):vt=r[79];let yt=it!==rt,bt;r[80]===O.filter?bt=r[81]:(bt=h(O.filter)?null:JSON.stringify(O.filter),r[80]=O.filter,r[81]=bt);let xt;r[82]!==O.order||r[83]!==O.statusCategory||r[84]!==bt?(xt={statusCategory:O.statusCategory,filter:bt,order:O.order},r[82]=O.order,r[83]=O.statusCategory,r[84]=bt,r[85]=xt):xt=r[85];let St=Ye?R==null?void 0:R.id:null,Ct;r[86]!==A||r[87]!==L||r[88]!==yt||r[89]!==xt||r[90]!==St||r[91]!==E.current||r[92]!==E.pageSize||r[93]!==z?(Ct=(0,C.jsx)(Oe,{deploymentsFrgmt:L,columnOverrides:A,page:E.current,pageSize:E.pageSize,total:z,pending:yt,viewParams:xt,editingDeploymentId:St}),r[86]=A,r[87]=L,r[88]=yt,r[89]=xt,r[90]=St,r[91]=E.current,r[92]=E.pageSize,r[93]=z,r[94]=Ct):Ct=r[94];let wt=Re?ze:void 0,Tt;r[95]!==k||r[96]!==D?(Tt=e=>{k({filter:fe(e)}),D({current:1})},r[95]=k,r[96]=D,r[97]=Tt):Tt=r[97];let Et;r[98]===k?Et=r[99]:(Et=e=>{k({order:e??null})},r[98]=k,r[99]=Et);let Dt;r[100]===D?Dt=r[101]:(Dt=(e,t)=>{D({current:e,pageSize:t})},r[100]=D,r[101]=Dt);let Ot;r[102]!==Dt||r[103]!==E.current||r[104]!==E.pageSize||r[105]!==z?(Ot={current:E.current,pageSize:E.pageSize,total:z,onChange:Dt},r[102]=Dt,r[103]=E.current,r[104]=E.pageSize,r[105]=z,r[106]=Ot):Ot=r[106];let kt;r[107]!==A||r[108]!==Ge?(kt={columnOverrides:A,onColumnOverridesChange:Ge},r[107]=A,r[108]=Ge,r[109]=kt):kt=r[109];let At;r[110]!==Ce||r[111]!==L||r[112]!==d||r[113]!==_e?(At=e=>{let t=[`name`,`status`,`endpointUrl`,`openToPublic`,`replicaSummary`,`model`,`currentRevisionNumber`,`createdAt`,`labels`,`id`,`updatedAt`,`resourceGroup`],n=new Set([`name`,`status`,`endpointUrl`,`openToPublic`,`replicaSummary`,`model`,`currentRevisionNumber`,`createdAt`]);return t.flatMap(t=>e.filter(e=>e.key===t)).map(e=>{let t=e;return e.key===`name`?t={...e,render:(e,t)=>{var n,r;let i=ce((n=t.metadata)==null?void 0:n.status);return(0,C.jsx)(ue,{title:((r=t.metadata)==null?void 0:r.name)??`-`,onTitleClick:()=>_e(`${Ce(`deployments`)}/${t.entityId}`),copyable:!0,showActions:`always`,actions:[{key:`edit`,title:d(`deployment.EditDeployment`),icon:(0,C.jsx)(ne,{}),disabled:i,onClick:()=>Pe(t.id)},{key:`delete`,title:d(`deployment.DeleteDeployment`),icon:(0,C.jsx)(re,{size:`1em`}),type:`danger`,disabled:i,onClick:()=>Le(t.id)}]})}}:e.key===`currentRevisionNumber`&&(t={...e,render:(e,t)=>{let n=L.find(e=>e.id===t.id),r=n==null?void 0:n.currentRevision;return(r==null?void 0:r.revisionNumber)==null?(0,C.jsx)(ee,{color:`secondary`,children:`-`}):(0,C.jsx)(te,{onClick:()=>Ve(r),children:`#${r.revisionNumber}`})}}),e.key===`name`?t:{...t,defaultHidden:!n.has(e.key)}})},r[110]=Ce,r[111]=L,r[112]=d,r[113]=_e,r[114]=At):At=r[114];let jt;r[115]!==L||r[116]!==V||r[117]!==O.order||r[118]!==wt||r[119]!==Tt||r[120]!==Et||r[121]!==Ot||r[122]!==kt||r[123]!==At?(jt=(0,C.jsx)(me,{onEditLabels:wt,onLabelClick:Tt,deploymentsFrgmt:L,loading:V,order:O.order,onChangeOrder:Et,pagination:Ot,tableSettings:kt,customizeColumns:At}),r[115]=L,r[116]=V,r[117]=O.order,r[118]=wt,r[119]=Tt,r[120]=Et,r[121]=Ot,r[122]=kt,r[123]=At,r[124]=jt):jt=r[124];let Mt;r[125]!==vt||r[126]!==Ct||r[127]!==jt?(Mt=(0,C.jsxs)(p,{direction:`column`,align:`stretch`,gap:`sm`,children:[vt,Ct,jt]}),r[125]=vt,r[126]=Ct,r[127]=jt,r[128]=Mt):Mt=r[128];let Nt=!!w,Pt;if(r[129]!==w){var Ft;Pt=w?[{entityId:w.entityId,name:((Ft=w.metadata)==null?void 0:Ft.name)??void 0}]:[],r[129]=w,r[130]=Pt}else Pt=r[130];let It=w==null?void 0:w.entityLabels,Lt;r[131]===j?Lt=r[132]:(Lt=e=>{ze(null),e&&j()},r[131]=j,r[132]=Lt);let Rt;r[133]!==Nt||r[134]!==Pt||r[135]!==It||r[136]!==Lt?(Rt=(0,C.jsx)(de,{open:Nt,entityType:`deployment`,targets:Pt,entityLabelsFrgmt:It,onRequestClose:Lt}),r[133]=Nt,r[134]=Pt,r[135]=It,r[136]=Lt,r[137]=Rt):Rt=r[137];let zt;r[138]!==R||r[139]!==l||r[140]!==u||r[141]!==Ye||r[142]!==j?(zt=Ye!=null&&(0,C.jsx)(m,{children:(0,C.jsx)(le,{open:l||!!R,deploymentFrgmt:R??null,project:Ye,onRequestClose:e=>{u(),Pe(null),e&&!R&&j()}})}),r[138]=R,r[139]=l,r[140]=u,r[141]=Ye,r[142]=j,r[143]=zt):zt=r[143];let Bt=!!B,Vt;r[144]===d?Vt=r[145]:(Vt=d(`deployment.DeleteDeployment`),r[144]=d,r[145]=Vt);let Q;r[146]===d?Q=r[147]:(Q=d(`deployment.Deployment`),r[146]=d,r[147]=Q);let Ht;if(r[148]!==B){var Ut;Ht=B?[{key:B.id,label:((Ut=B.metadata)==null?void 0:Ut.name)??``}]:[],r[148]=B,r[149]=Ht}else Ht=r[149];let Wt=(B==null||(t=B.metadata)==null?void 0:t.name)??``,Gt=(B==null||(n=B.metadata)==null?void 0:n.name)??``,Kt;r[150]===Gt?Kt=r[151]:(Kt={placeholder:Gt},r[150]=Gt,r[151]=Kt);let qt;r[152]===ut?qt=r[153]:(qt={loading:ut},r[152]=ut,r[153]=qt);let Jt;r[154]!==lt||r[155]!==B||r[156]!==ae||r[157]!==x||r[158]!==d||r[159]!==j?(Jt=()=>{B&&lt({variables:{input:{id:B.entityId}},onCompleted:(e,t)=>{t&&t.length>0?(ae.error(`Failed to delete deployment`,t),x.error(d(`deployment.FailedToDeleteDeployment`))):(x.success(d(`deployment.DeploymentDeleted`)),Le(null),j())},onError:e=>{ae.error(`Failed to delete deployment`,e),x.error(d(`deployment.FailedToDeleteDeployment`))}})},r[154]=lt,r[155]=B,r[156]=ae,r[157]=x,r[158]=d,r[159]=j,r[160]=Jt):Jt=r[160];let Yt;r[161]===Symbol.for(`react.memo_cache_sentinel`)?(Yt=()=>Le(null),r[161]=Yt):Yt=r[161];let Xt;r[162]!==Bt||r[163]!==Vt||r[164]!==Q||r[165]!==Ht||r[166]!==Wt||r[167]!==Kt||r[168]!==qt||r[169]!==Jt?(Xt=(0,C.jsx)(se,{open:Bt,title:Vt,target:Q,items:Ht,confirmText:Wt,requireConfirmInput:!0,inputProps:Kt,okButtonProps:qt,onOk:Jt,onCancel:Yt}),r[162]=Bt,r[163]=Vt,r[164]=Q,r[165]=Ht,r[166]=Wt,r[167]=Kt,r[168]=qt,r[169]=Jt,r[170]=Xt):Xt=r[170];let Zt=!!Be,Qt;r[171]===Symbol.for(`react.memo_cache_sentinel`)?(Qt=()=>Ve(null),r[171]=Qt):Qt=r[171];let $;r[172]!==Be||r[173]!==Zt?($=(0,C.jsx)(m,{children:(0,C.jsx)(De,{open:Zt,revisionFrgmt:Be,onClose:Qt})}),r[172]=Be,r[173]=Zt,r[174]=$):$=r[174];let $t;return r[175]!==Mt||r[176]!==Rt||r[177]!==zt||r[178]!==Xt||r[179]!==$?($t=(0,C.jsxs)(C.Fragment,{children:[Mt,Rt,zt,Xt,$]}),r[175]=Mt,r[176]=Rt,r[177]=zt,r[178]=Xt,r[179]=$,r[180]=$t):$t=r[180],$t},Pe=()=>{"use memo";let e=(0,ke.c)(23),{t}=ie(),[n,r]=d(!1),{setLeft:i,setRight:a}=r,o=_e(),s=o.isMissing,c=o.isLoading||o.isMissing,f;e[0]!==s||e[1]!==a?(f=()=>{s||a()},e[0]=s,e[1]=a,e[2]=f):f=e[2],Ce(f,!o.isLoading);let m;e[3]===t?m=e[4]:(m=t(`webui.menu.Deployments`),e[3]=t,e[4]=m);let h;e[5]===t?h=e[6]:(h=t(`deployment.CreateDeployment`),e[5]=t,e[6]=h);let g;e[7]!==s||e[8]!==t?(g=s?t(`resourceGroup.UnavailableWithoutResourceGroup`):void 0,e[7]=s,e[8]=t,e[9]=g):g=e[9];let _;e[10]!==c||e[11]!==a||e[12]!==h||e[13]!==g?(_=(0,C.jsx)(x,{variant:`primary`,label:h,onClick:a,isDisabled:c,tooltip:g}),e[10]=c,e[11]=a,e[12]=h,e[13]=g,e[14]=_):_=e[14];let v;e[15]===Symbol.for(`react.memo_cache_sentinel`)?(v=(0,C.jsx)(u,{}),e[15]=v):v=e[15];let y;e[16]!==i||e[17]!==n?(y=(0,C.jsx)(S.Suspense,{fallback:v,children:(0,C.jsx)(Ne,{isCreating:n,onCloseCreate:i})}),e[16]=i,e[17]=n,e[18]=y):y=e[18];let b;return e[19]!==m||e[20]!==_||e[21]!==y?(b=(0,C.jsx)(p,{direction:`column`,align:`stretch`,gap:`md`,children:(0,C.jsx)(l,{variant:`borderless`,title:m,extra:_,children:y})}),e[19]=m,e[20]=_,e[21]=y,e[22]=b):b=e[22],b};function Fe(e){return typeof e==`object`&&e&&!Array.isArray(e)?e:{}}export{Pe as default};

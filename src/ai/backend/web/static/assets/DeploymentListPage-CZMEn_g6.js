import{a as e}from"./rolldown-runtime-BWaJ3C7D.js";import{S as t,d as n,pr as r}from"./icons-Cm6SihIr.js";import{t as i}from"./compiler-runtime-B6mv2hSz.js";import{j as a,m as o,st as s}from"./DefaultProviders-BjEaWL4q.js";import{G as c,d as l}from"./helper-CWEq2B-F.js";import{t as u}from"./jsx-runtime-BapUIyWk.js";import{_t as d,at as ee}from"./lodash-DTqlnsfv.js";/* empty css            */import{N as te}from"./usePressFeedback-2iW1mmwP.js";import{t as ne}from"./app-shim-BUe1BTDg.js";import{t as f}from"./Button-DLHLqFcE.js";import{t as p}from"./BAIFlex-BfQDEWcp.js";import{t as m}from"./useTranslation-CYXq39wS.js";import{r as re}from"./hooks-Bw9Y422o.js";import{t as h}from"./react-relay-B0k9xlR3.js";import{n as ie}from"./useBAILogger-BIImp-Rv.js";import{t as g}from"./useToggle-lMQatHNm.js";import{u as ae}from"./helper-C9nxObhH.js";import{t as oe}from"./BAIGraphQLPropertyFilter-DHfsOX1H.js";import{t as _}from"./BAISkeleton-B3n6wMtr.js";import{t as se}from"./BAIDeleteConfirmModal-iz381m80.js";import{i as ce,t as le}from"./DeploymentSettingModal-BxGvEfZw.js";import{c as ue,o as de,u as fe}from"./FolderExplorerOpener-BMrOM8wp.js";import{t as pe}from"./BAINameActionCell-rpXY7VrF.js";import{t as me}from"./BAIEntityLabelSettingModal-DNiE_0tw.js";import{i as he}from"./BAIEntityLabelCell-BVuEQurv.js";import{r as ge,t as _e}from"./BAIModelDeploymentNodes-CSIEiE0x.js";import{t as ve}from"./useCurrentProject-BAa25MM-.js";import{o as ye}from"./useRouteScope-D-lqQtJM.js";import{en as be,fn as xe,t as Se,un as Ce}from"./index-D9lMgafb.js";import{t as we}from"./AutoUpdateFetchKeyButton-C01KnxgK.js";import{n as Te}from"./reactPaginationQueryOptions-XzZ4vp-4.js";import{n as Ee}from"./useCreateActionArrival-DBDC9wSH.js";import{n as De,r as Oe,t as ke}from"./DeploymentStatusCategoryControl-Df24MD_a.js";import{t as Ae}from"./DeploymentRevisionDetailDrawer-CEM5JpGg.js";import{n as je}from"./WebMCPDeploymentTools-Dx7HFNXJ.js";var Me=i(),Ne=(function(){var e={defaultValue:null,kind:`LocalArgument`,name:`filter`},t={defaultValue:null,kind:`LocalArgument`,name:`limit`},n={defaultValue:null,kind:`LocalArgument`,name:`offset`},r={defaultValue:null,kind:`LocalArgument`,name:`orderBy`},i={defaultValue:null,kind:`LocalArgument`,name:`scope`},a=[{kind:`Variable`,name:`filter`,variableName:`filter`},{kind:`Variable`,name:`limit`,variableName:`limit`},{kind:`Variable`,name:`offset`,variableName:`offset`},{kind:`Variable`,name:`orderBy`,variableName:`orderBy`},{kind:`Variable`,name:`scope`,variableName:`scope`}],o={alias:null,args:null,kind:`ScalarField`,name:`count`,storageKey:null},s={alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},c={alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},l={alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null},u={alias:null,args:null,kind:`ScalarField`,name:`status`,storageKey:null},d={alias:null,args:null,kind:`ScalarField`,name:`revisionNumber`,storageKey:null},ee={alias:null,args:null,kind:`ScalarField`,name:`createdAt`,storageKey:null},te={alias:null,args:null,concreteType:`VirtualFolderNode`,kind:`LinkedField`,name:`vfolder`,plural:!1,selections:[s,l,{alias:null,args:null,kind:`ScalarField`,name:`row_id`,storageKey:null}],storageKey:null},ne={alias:null,args:null,kind:`ScalarField`,name:`vfolderId`,storageKey:null},f={alias:null,args:null,kind:`ScalarField`,name:`mountDestination`,storageKey:null},p={alias:null,args:null,kind:`ScalarField`,name:`fieldId`,storageKey:null},m={alias:null,args:null,kind:`ScalarField`,name:`value`,storageKey:null},re=[l,m],h={alias:null,args:null,kind:`ScalarField`,name:`key`,storageKey:null},ie=[h,m];return{fragment:{argumentDefinitions:[e,t,n,r,i],kind:`Fragment`,metadata:null,name:`DeploymentListPageQuery`,selections:[{alias:null,args:a,concreteType:`ModelDeploymentConnection`,kind:`LinkedField`,name:`scopedDeployments`,plural:!1,selections:[o,{alias:null,args:null,concreteType:`ModelDeploymentEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`ModelDeployment`,kind:`LinkedField`,name:`node`,plural:!1,selections:[s,c,{args:null,kind:`FragmentSpread`,name:`BAIModelDeploymentNodesFragment`},{args:null,kind:`FragmentSpread`,name:`DeploymentSettingModal_deployment`},{args:null,kind:`FragmentSpread`,name:`WebMCPDeploymentTools_deployments`},{alias:null,args:null,concreteType:`ModelDeploymentMetadata`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[l,u],storageKey:null},{alias:null,args:null,concreteType:`ModelRevision`,kind:`LinkedField`,name:`currentRevision`,plural:!1,selections:[s,d,{args:null,kind:`FragmentSpread`,name:`DeploymentRevisionDetail_revision`}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[i,e,r,t,n],kind:`Operation`,name:`DeploymentListPageQuery`,selections:[{alias:null,args:a,concreteType:`ModelDeploymentConnection`,kind:`LinkedField`,name:`scopedDeployments`,plural:!1,selections:[o,{alias:null,args:null,concreteType:`ModelDeploymentEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`ModelDeployment`,kind:`LinkedField`,name:`node`,plural:!1,selections:[s,c,{alias:null,args:null,kind:`ScalarField`,name:`currentRevisionId`,storageKey:null},{alias:null,args:null,concreteType:`ModelDeploymentMetadata`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`projectId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`domainName`,storageKey:null},l,u,ee,{alias:null,args:null,kind:`ScalarField`,name:`updatedAt`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`resourceGroupName`,storageKey:null},{alias:null,args:null,concreteType:`ProjectV2`,kind:`LinkedField`,name:`projectV2`,plural:!1,selections:[{alias:null,args:null,concreteType:`ProjectBasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:[l],storageKey:null},s],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`tags`,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`ModelDeploymentNetworkAccess`,kind:`LinkedField`,name:`networkAccess`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`endpointUrl`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`preferredDomainName`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`openToPublic`,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`DeploymentStrategy`,kind:`LinkedField`,name:`defaultDeploymentStrategy`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`type`,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`ReplicaState`,kind:`LinkedField`,name:`replicaState`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`replicaCount`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`desiredReplicaCount`,storageKey:null}],storageKey:null},{alias:`runningReplicas`,args:[{kind:`Literal`,name:`filter`,value:{status:{equals:`RUNNING`}}}],concreteType:`ModelReplicaConnection`,kind:`LinkedField`,name:`replicas`,plural:!1,selections:[o],storageKey:`replicas(filter:{"status":{"equals":"RUNNING"}})`},{alias:null,args:null,concreteType:`ModelRevision`,kind:`LinkedField`,name:`currentRevision`,plural:!1,selections:[s,d,{alias:null,args:null,concreteType:`ModelMountConfig`,kind:`LinkedField`,name:`modelMountConfig`,plural:!1,selections:[te,ne,f,{alias:null,args:null,kind:`ScalarField`,name:`definitionPath`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`subpath`,storageKey:null}],storageKey:null},p,ee,{alias:null,args:null,concreteType:`ClusterConfig`,kind:`LinkedField`,name:`clusterConfig`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`mode`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`size`,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`AllocatedResourceSlot`,kind:`LinkedField`,name:`resourceSlots`,plural:!0,selections:[{alias:null,args:null,kind:`ScalarField`,name:`slotName`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`quantity`,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`ResourceConfig`,kind:`LinkedField`,name:`resourceConfig`,plural:!1,selections:[{alias:null,args:null,concreteType:`ResourceOpts`,kind:`LinkedField`,name:`resourceOpts`,plural:!1,selections:[{alias:null,args:null,concreteType:`ResourceOptsEntry`,kind:`LinkedField`,name:`entries`,plural:!0,selections:re,storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`ModelRuntimeConfig`,kind:`LinkedField`,name:`modelRuntimeConfig`,plural:!1,selections:[{alias:null,args:null,concreteType:`RuntimeVariant`,kind:`LinkedField`,name:`runtimeVariant`,plural:!1,selections:[l,s],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`inferenceRuntimeConfig`,storageKey:null},{alias:null,args:null,concreteType:`EnvironmentVariables`,kind:`LinkedField`,name:`environ`,plural:!1,selections:[{alias:null,args:null,concreteType:`EnvironmentVariableEntry`,kind:`LinkedField`,name:`entries`,plural:!0,selections:re,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`RuntimeVariantPresetValue`,kind:`LinkedField`,name:`runtimeVariantPresetValues`,plural:!0,selections:[{alias:null,args:null,kind:`ScalarField`,name:`presetId`,storageKey:null},m,{alias:null,args:null,concreteType:`RuntimeVariantPreset`,kind:`LinkedField`,name:`preset`,plural:!1,selections:[l,{alias:null,args:null,kind:`ScalarField`,name:`displayName`,storageKey:null},{alias:null,args:null,concreteType:`PresetTargetSpec`,kind:`LinkedField`,name:`targetSpec`,plural:!1,selections:[h],storageKey:null},s],storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`ExtraVFolderMountInfo`,kind:`LinkedField`,name:`extraMounts`,plural:!0,selections:[ne,f,{alias:null,args:null,kind:`ScalarField`,name:`mountPerm`,storageKey:null},te],storageKey:null},{alias:null,args:null,concreteType:`ImageV2`,kind:`LinkedField`,name:`imageV2`,plural:!1,selections:[s,{alias:null,args:null,concreteType:`ImageV2IdentityInfo`,kind:`LinkedField`,name:`identity`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`canonicalName`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`architecture`,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`ImageV2MetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[{alias:null,args:null,concreteType:`ImageV2TagEntry`,kind:`LinkedField`,name:`tags`,plural:!0,selections:ie,storageKey:null},{alias:null,args:null,concreteType:`ImageV2LabelEntry`,kind:`LinkedField`,name:`labels`,plural:!0,selections:ie,storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`ModelDefinition`,kind:`LinkedField`,name:`modelDefinition`,plural:!1,selections:[{alias:null,args:null,concreteType:`ModelConfig`,kind:`LinkedField`,name:`models`,plural:!0,selections:[l,{alias:null,args:null,kind:`ScalarField`,name:`modelPath`,storageKey:null},{alias:null,args:null,concreteType:`ModelServiceConfig`,kind:`LinkedField`,name:`service`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`command`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`startCommand`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`shell`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`port`,storageKey:null},{alias:null,args:null,concreteType:`PreStartAction`,kind:`LinkedField`,name:`preStartActions`,plural:!0,selections:[{alias:null,args:null,kind:`ScalarField`,name:`action`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`args`,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`ModelHealthCheck`,kind:`LinkedField`,name:`healthCheck`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`path`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`initialDelay`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`maxRetries`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`interval`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`maxWaitTime`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`expectedStatusCode`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:[{kind:`Literal`,name:`limit`,value:100}],concreteType:`EntityLabelConnection`,kind:`LinkedField`,name:`entityLabels`,plural:!1,selections:[{alias:null,args:null,concreteType:`EntityLabelEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`EntityLabel`,kind:`LinkedField`,name:`node`,plural:!1,selections:[h,m,s,p],storageKey:null}],storageKey:null}],storageKey:`entityLabels(limit:100)`},{alias:null,args:null,concreteType:`UserV2`,kind:`LinkedField`,name:`creator`,plural:!1,selections:[s,{alias:null,args:null,concreteType:`UserV2BasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`email`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`username`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`fullName`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}]},params:{cacheID:`6235c334e7bc8cdeb1b618cc542bf143`,id:null,metadata:{},name:`DeploymentListPageQuery`,operationKind:`query`,text:`query DeploymentListPageQuery(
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
`}}})();Ne.hash=`857549ed5e47533c78d5fbbe3571740d`;var Pe=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`input`}],t=[{alias:null,args:[{kind:`Variable`,name:`input`,variableName:`input`}],concreteType:`DeleteDeploymentPayload`,kind:`LinkedField`,name:`deleteModelDeployment`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`DeploymentListPageDeleteMutation`,selections:t,type:`Mutation`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`DeploymentListPageDeleteMutation`,selections:t},params:{cacheID:`4639cd2572faeb586296319d8202e23a`,id:null,metadata:{},name:`DeploymentListPageDeleteMutation`,operationKind:`mutation`,text:`mutation DeploymentListPageDeleteMutation(
  $input: DeleteDeploymentInput!
) {
  deleteModelDeployment(input: $input) {
    id
  }
}
`}}})();Pe.hash=`867cc2a31d2fc3342a0bafe7502c0483`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var v=e(r(),1),Fe=h(),y=u(),Ie=e=>{"use memo";var r,i;let u=(0,Me.c)(181),{isCreating:f,onCloseCreate:h}=e,{t:g}=m(),{message:_}=ne.useApp(),{logger:xe}=ie(),Ee=c(),Ie=ye(),[Le,ze]=(0,v.useState)(null),[Be,Ve]=(0,v.useState)(null),He=Ce(`deployment`),[b,Ue]=(0,v.useState)(null),[We,Ge]=(0,v.useState)(null),Ke;u[0]===Symbol.for(`react.memo_cache_sentinel`)?(Ke={current:1,pageSize:10},u[0]=Ke):Ke=u[0];let{baiPaginationOption:x,tablePaginationOption:S,setTablePaginationOption:C}=Te(Ke),qe,Je;u[1]===Symbol.for(`react.memo_cache_sentinel`)?(qe={filter:de(Re),order:ue(ge),statusCategory:ue(ke).withDefault(`serving`)},Je={history:`replace`},u[1]=qe,u[2]=Je):(qe=u[1],Je=u[2]);let[w,T]=fe(qe,Je),[E,Ye]=a(`table_column_overrides.DeploymentListPage`),[Xe,D]=re(),[Ze]=o(),O=ve(),Qe;u[3]===O?Qe=u[4]:(Qe=Se(O),u[3]=O,u[4]=Qe);let $e=Qe,et;u[5]===w.order?et=u[6]:(et=l(w.order),u[5]=w.order,u[6]=et);let tt=et,nt;u[7]===w.statusCategory?nt=u[8]:(nt=Oe(w.statusCategory),u[7]=w.statusCategory,u[8]=nt);let rt=nt,it;u[9]===O.id?it=u[10]:(it=O.id?{projectId:{equals:O.id}}:{},u[9]=O.id,u[10]=it);let at=it,k;u[11]===Ze.uuid?k=u[12]:(k={user:[{value:Ze.uuid}]},u[11]=Ze.uuid,u[12]=k);let A;u[13]===w.filter?A=u[14]:(A=w.filter??{},u[13]=w.filter,u[14]=A);let j;u[15]!==at||u[16]!==rt||u[17]!==A?(j={...A,...rt,...at},u[15]=at,u[16]=rt,u[17]=A,u[18]=j):j=u[18];let ot;u[19]!==x.limit||u[20]!==x.offset||u[21]!==tt||u[22]!==j||u[23]!==k?(ot={scope:k,filter:j,orderBy:tt,limit:x.limit,offset:x.offset},u[19]=x.limit,u[20]=x.offset,u[21]=tt,u[22]=j,u[23]=k,u[24]=ot):ot=u[24];let st=ot,ct=(0,v.useDeferredValue)(st),lt=(0,v.useDeferredValue)(Xe),ut=lt===`first`?`store-and-network`:`network-only`,dt;u[25]!==lt||u[26]!==ut?(dt={fetchPolicy:ut,fetchKey:lt},u[25]=lt,u[26]=ut,u[27]=dt):dt=u[27];let{scopedDeployments:M}=(0,Fe.useLazyLoadQuery)(Ne,ct,dt),N,P,ft,F;u[28]!==Be||u[29]!==Le||u[30]!==(M==null?void 0:M.count)||u[31]!==(M==null?void 0:M.edges)?(N=ae(d(M==null?void 0:M.edges,`node`)),F=(M==null?void 0:M.count)??0,P=Le==null?null:N.find(e=>e.id===Le)??null,ft=Be==null?null:N.find(e=>e.id===Be)??null,u[28]=Be,u[29]=Le,u[30]=M==null?void 0:M.count,u[31]=M==null?void 0:M.edges,u[32]=N,u[33]=P,u[34]=ft,u[35]=F):(N=u[32],P=u[33],ft=u[34],F=u[35]);let I=ft,L=ct!==st||lt!==Xe,[pt,mt]=(0,Fe.useMutation)(Pe),R;u[36]===g?R=u[37]:(R=g(`deployment.filter.Name`),u[36]=g,u[37]=R);let z;u[38]===R?z=u[39]:(z={key:`name`,propertyLabel:R,type:`string`},u[38]=R,u[39]=z);let B;u[40]===g?B=u[41]:(B=g(`deployment.filter.EndpointUrl`),u[40]=g,u[41]=B);let V;u[42]===B?V=u[43]:(V={key:`endpointUrl`,propertyLabel:B,type:`string`},u[42]=B,u[43]=V);let H;u[44]===g?H=u[45]:(H=g(`deployment.filter.OpenToPublic`),u[44]=g,u[45]=H);let U;u[46]===H?U=u[47]:(U={key:`openToPublic`,propertyLabel:H,type:`boolean`},u[46]=H,u[47]=U);let ht;u[48]!==He||u[49]!==g?(ht=He?[{key:`labels.some.key`,propertyLabel:g(`entityLabel.LabelKey`),type:`string`},{key:`labels.some.value`,propertyLabel:g(`entityLabel.LabelValue`),type:`string`}]:[],u[48]=He,u[49]=g,u[50]=ht):ht=u[50];let gt;u[51]!==z||u[52]!==V||u[53]!==U||u[54]!==ht?(gt=[z,V,U,...ht],u[51]=z,u[52]=V,u[53]=U,u[54]=ht,u[55]=gt):gt=u[55];let _t=gt,vt;u[56]===Symbol.for(`react.memo_cache_sentinel`)?(vt={flexShrink:1},u[56]=vt):vt=u[56];let W;u[57]!==T||u[58]!==C?(W=e=>{T({statusCategory:e}),C({current:1})},u[57]=T,u[58]=C,u[59]=W):W=u[59];let G;u[60]!==w.statusCategory||u[61]!==W?(G=(0,y.jsx)(De,{value:w.statusCategory,onChange:W}),u[60]=w.statusCategory,u[61]=W,u[62]=G):G=u[62];let yt=w.filter??void 0,K;u[63]!==T||u[64]!==C?(K=e=>{T({filter:e??null}),C({current:1})},u[63]=T,u[64]=C,u[65]=K):K=u[65];let q;u[66]!==_t||u[67]!==yt||u[68]!==K?(q=(0,y.jsx)(oe,{filterProperties:_t,value:yt,onChange:K}),u[66]=_t,u[67]=yt,u[68]=K,u[69]=q):q=u[69];let J;u[70]!==G||u[71]!==q?(J=(0,y.jsxs)(p,{gap:`sm`,align:`start`,wrap:`wrap`,style:vt,children:[G,q]}),u[70]=G,u[71]=q,u[72]=J):J=u[72];let Y;u[73]!==Xe||u[74]!==L||u[75]!==D?(Y=(0,y.jsx)(p,{gap:`xs`,align:`center`,children:(0,y.jsx)(we,{settingId:`deployment-list`,defaultAutoUpdateDelay:15e3,value:Xe,onChange:D,loading:L})}),u[73]=Xe,u[74]=L,u[75]=D,u[76]=Y):Y=u[76];let X;u[77]!==J||u[78]!==Y?(X=(0,y.jsxs)(p,{justify:`between`,wrap:`wrap`,gap:`sm`,children:[J,Y]}),u[77]=J,u[78]=Y,u[79]=X):X=u[79];let bt=ct!==st,Z;u[80]===w.filter?Z=u[81]:(Z=ee(w.filter)?null:JSON.stringify(w.filter),u[80]=w.filter,u[81]=Z);let xt;u[82]!==w.order||u[83]!==w.statusCategory||u[84]!==Z?(xt={statusCategory:w.statusCategory,filter:Z,order:w.order},u[82]=w.order,u[83]=w.statusCategory,u[84]=Z,u[85]=xt):xt=u[85];let St=$e?P==null?void 0:P.id:null,Ct;u[86]!==E||u[87]!==N||u[88]!==bt||u[89]!==xt||u[90]!==St||u[91]!==S.current||u[92]!==S.pageSize||u[93]!==F?(Ct=(0,y.jsx)(je,{deploymentsFrgmt:N,columnOverrides:E,page:S.current,pageSize:S.pageSize,total:F,pending:bt,viewParams:xt,editingDeploymentId:St}),u[86]=E,u[87]=N,u[88]=bt,u[89]=xt,u[90]=St,u[91]=S.current,u[92]=S.pageSize,u[93]=F,u[94]=Ct):Ct=u[94];let wt=He?Ue:void 0,Tt;u[95]!==T||u[96]!==C?(Tt=e=>{T({filter:he(e)}),C({current:1})},u[95]=T,u[96]=C,u[97]=Tt):Tt=u[97];let Et;u[98]===T?Et=u[99]:(Et=e=>{T({order:e??null})},u[98]=T,u[99]=Et);let Dt;u[100]===C?Dt=u[101]:(Dt=(e,t)=>{C({current:e,pageSize:t})},u[100]=C,u[101]=Dt);let Ot;u[102]!==Dt||u[103]!==S.current||u[104]!==S.pageSize||u[105]!==F?(Ot={current:S.current,pageSize:S.pageSize,total:F,onChange:Dt},u[102]=Dt,u[103]=S.current,u[104]=S.pageSize,u[105]=F,u[106]=Ot):Ot=u[106];let kt;u[107]!==E||u[108]!==Ye?(kt={columnOverrides:E,onColumnOverridesChange:Ye},u[107]=E,u[108]=Ye,u[109]=kt):kt=u[109];let At;u[110]!==Ie||u[111]!==N||u[112]!==g||u[113]!==Ee?(At=e=>{let r=[`name`,`currentRevisionNumber`,`status`,`labels`,`replicaSummary`,`model`,`createdAt`,`id`,`endpointUrl`,`updatedAt`,`openToPublic`,`resourceGroup`],i=new Set([`name`,`currentRevisionNumber`,`status`,`replicaSummary`,`model`,`createdAt`]);return e.filter(e=>r.includes(e.key)).map(e=>{let r=e;return e.key===`name`?r={...e,render:(e,r)=>{var i,a;let o=ce((i=r.metadata)==null?void 0:i.status);return(0,y.jsx)(pe,{title:((a=r.metadata)==null?void 0:a.name)??`-`,onTitleClick:()=>Ee(`${Ie(`deployments`)}/${r.entityId}`),copyable:!0,showActions:`always`,actions:[{key:`edit`,title:g(`deployment.EditDeployment`),icon:(0,y.jsx)(t,{}),disabled:o,onClick:()=>ze(r.id)},{key:`delete`,title:g(`deployment.DeleteDeployment`),icon:(0,y.jsx)(n,{size:`1em`}),type:`danger`,disabled:o,onClick:()=>Ve(r.id)}]})}}:e.key===`currentRevisionNumber`&&(r={...e,render:(e,t)=>{let n=N.find(e=>e.id===t.id),r=n==null?void 0:n.currentRevision;return(r==null?void 0:r.revisionNumber)==null?(0,y.jsx)(te,{color:`secondary`,children:`-`}):(0,y.jsx)(s,{onClick:()=>Ge(r),children:`#${r.revisionNumber}`})}}),e.key===`name`?r:{...r,defaultHidden:!i.has(e.key)}})},u[110]=Ie,u[111]=N,u[112]=g,u[113]=Ee,u[114]=At):At=u[114];let jt;u[115]!==N||u[116]!==L||u[117]!==w.order||u[118]!==wt||u[119]!==Tt||u[120]!==Et||u[121]!==Ot||u[122]!==kt||u[123]!==At?(jt=(0,y.jsx)(_e,{onEditLabels:wt,onLabelClick:Tt,deploymentsFrgmt:N,loading:L,order:w.order,onChangeOrder:Et,pagination:Ot,tableSettings:kt,customizeColumns:At}),u[115]=N,u[116]=L,u[117]=w.order,u[118]=wt,u[119]=Tt,u[120]=Et,u[121]=Ot,u[122]=kt,u[123]=At,u[124]=jt):jt=u[124];let Mt;u[125]!==X||u[126]!==Ct||u[127]!==jt?(Mt=(0,y.jsxs)(p,{direction:`column`,align:`stretch`,gap:`sm`,children:[X,Ct,jt]}),u[125]=X,u[126]=Ct,u[127]=jt,u[128]=Mt):Mt=u[128];let Nt=!!b,Pt;if(u[129]!==b){var Ft;Pt=b?[{entityId:b.entityId,name:((Ft=b.metadata)==null?void 0:Ft.name)??void 0}]:[],u[129]=b,u[130]=Pt}else Pt=u[130];let It=b==null?void 0:b.entityLabels,Lt;u[131]===D?Lt=u[132]:(Lt=e=>{Ue(null),e&&D()},u[131]=D,u[132]=Lt);let Rt;u[133]!==Nt||u[134]!==Pt||u[135]!==It||u[136]!==Lt?(Rt=(0,y.jsx)(me,{open:Nt,entityType:`deployment`,targets:Pt,entityLabelsFrgmt:It,onRequestClose:Lt}),u[133]=Nt,u[134]=Pt,u[135]=It,u[136]=Lt,u[137]=Rt):Rt=u[137];let zt;u[138]!==P||u[139]!==f||u[140]!==h||u[141]!==$e||u[142]!==D?(zt=$e!=null&&(0,y.jsx)(be,{children:(0,y.jsx)(le,{open:f||!!P,deploymentFrgmt:P??null,project:$e,onRequestClose:e=>{h(),ze(null),e&&!P&&D()}})}),u[138]=P,u[139]=f,u[140]=h,u[141]=$e,u[142]=D,u[143]=zt):zt=u[143];let Bt=!!I,Vt;u[144]===g?Vt=u[145]:(Vt=g(`deployment.DeleteDeployment`),u[144]=g,u[145]=Vt);let Q;u[146]===g?Q=u[147]:(Q=g(`deployment.Deployment`),u[146]=g,u[147]=Q);let Ht;if(u[148]!==I){var Ut;Ht=I?[{key:I.id,label:((Ut=I.metadata)==null?void 0:Ut.name)??``}]:[],u[148]=I,u[149]=Ht}else Ht=u[149];let Wt=(I==null||(r=I.metadata)==null?void 0:r.name)??``,Gt=(I==null||(i=I.metadata)==null?void 0:i.name)??``,Kt;u[150]===Gt?Kt=u[151]:(Kt={placeholder:Gt},u[150]=Gt,u[151]=Kt);let qt;u[152]===mt?qt=u[153]:(qt={loading:mt},u[152]=mt,u[153]=qt);let Jt;u[154]!==pt||u[155]!==I||u[156]!==xe||u[157]!==_||u[158]!==g||u[159]!==D?(Jt=()=>{I&&pt({variables:{input:{id:I.entityId}},onCompleted:(e,t)=>{t&&t.length>0?(xe.error(`Failed to delete deployment`,t),_.error(g(`deployment.FailedToDeleteDeployment`))):(_.success(g(`deployment.DeploymentDeleted`)),Ve(null),D())},onError:e=>{xe.error(`Failed to delete deployment`,e),_.error(g(`deployment.FailedToDeleteDeployment`))}})},u[154]=pt,u[155]=I,u[156]=xe,u[157]=_,u[158]=g,u[159]=D,u[160]=Jt):Jt=u[160];let Yt;u[161]===Symbol.for(`react.memo_cache_sentinel`)?(Yt=()=>Ve(null),u[161]=Yt):Yt=u[161];let Xt;u[162]!==Bt||u[163]!==Vt||u[164]!==Q||u[165]!==Ht||u[166]!==Wt||u[167]!==Kt||u[168]!==qt||u[169]!==Jt?(Xt=(0,y.jsx)(se,{open:Bt,title:Vt,target:Q,items:Ht,confirmText:Wt,requireConfirmInput:!0,inputProps:Kt,okButtonProps:qt,onOk:Jt,onCancel:Yt}),u[162]=Bt,u[163]=Vt,u[164]=Q,u[165]=Ht,u[166]=Wt,u[167]=Kt,u[168]=qt,u[169]=Jt,u[170]=Xt):Xt=u[170];let Zt=!!We,Qt;u[171]===Symbol.for(`react.memo_cache_sentinel`)?(Qt=()=>Ge(null),u[171]=Qt):Qt=u[171];let $;u[172]!==We||u[173]!==Zt?($=(0,y.jsx)(be,{children:(0,y.jsx)(Ae,{open:Zt,revisionFrgmt:We,onClose:Qt})}),u[172]=We,u[173]=Zt,u[174]=$):$=u[174];let $t;return u[175]!==Mt||u[176]!==Rt||u[177]!==zt||u[178]!==Xt||u[179]!==$?($t=(0,y.jsxs)(y.Fragment,{children:[Mt,Rt,zt,Xt,$]}),u[175]=Mt,u[176]=Rt,u[177]=zt,u[178]=Xt,u[179]=$,u[180]=$t):$t=u[180],$t},Le=()=>{"use memo";let e=(0,Me.c)(15),{t}=m(),[n,r]=g(!1),{setLeft:i,setRight:a}=r;Ee(a);let o;e[0]===t?o=e[1]:(o=t(`webui.menu.Deployments`),e[0]=t,e[1]=o);let s;e[2]===t?s=e[3]:(s=t(`deployment.CreateDeployment`),e[2]=t,e[3]=s);let c;e[4]!==a||e[5]!==s?(c=(0,y.jsx)(f,{variant:`primary`,label:s,onClick:a}),e[4]=a,e[5]=s,e[6]=c):c=e[6];let l;e[7]===Symbol.for(`react.memo_cache_sentinel`)?(l=(0,y.jsx)(_,{}),e[7]=l):l=e[7];let u;e[8]!==i||e[9]!==n?(u=(0,y.jsx)(v.Suspense,{fallback:l,children:(0,y.jsx)(Ie,{isCreating:n,onCloseCreate:i})}),e[8]=i,e[9]=n,e[10]=u):u=e[10];let d;return e[11]!==o||e[12]!==c||e[13]!==u?(d=(0,y.jsx)(p,{direction:`column`,align:`stretch`,gap:`md`,children:(0,y.jsx)(xe,{variant:`borderless`,title:o,extra:c,children:u})}),e[11]=o,e[12]=c,e[13]=u,e[14]=d):d=e[14],d};function Re(e){return typeof e==`object`&&e&&!Array.isArray(e)?e:{}}export{Le as default};

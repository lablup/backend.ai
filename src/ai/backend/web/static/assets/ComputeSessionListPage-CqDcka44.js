import{a as e}from"./rolldown-runtime-BWaJ3C7D.js";import{a as t,i as n,r}from"./framework-CVPMN6D0.js";import{S as i,c as a,s as o,u as s}from"./router-BAVgsFoR.js";import{G as c,y as l}from"./helper-DVZEHe3d.js";import{Dt as u,En as d,F as f,Hn as p,O as m,Qt as h,Vn as g,Wn as _,Y as v,ar as ee,ir as y,ot as b,rr as x,s as S,st as C,ur as w,wt as te}from"./ui-Cg3KFr3t.js";import{P as T}from"./lodash-LTQY_IKb.js";import{Aa as E,Da as D,Ii as O,Li as k,b as A,ln as j,oi as M,xs as N}from"./astryx-DnmuxL1V.js";import{n as P}from"./BAIBoard-DWvGeP0e.js";import{f as ne}from"./misc-BNc0QFgL.js";import{t as F}from"./BAIIconWithTooltip-Ba3in-Gm.js";import{t as I}from"./BAIBoardItemTitle-DGjjIzuH.js";import{T as L,_t as R,f as z,z as B}from"./icons-B-SagFF4.js";import{r as re,t as ie}from"./i18n-tvR15jpE.js";import{t as ae}from"./BAITabCountBadge-Bn_THbhj.js";import{t as V}from"./relay-B3Lw2zIC.js";import{n as H,t as oe}from"./BAIPropertyFilter-CdbQK9rS.js";import{t as U}from"./ResourceStatistics-QFm1RFIK.js";import{t as se}from"./BAIAlertIconWithTooltip-Deokswrg.js";import{t as ce}from"./DropdownMenu-D1NaQtXv.js";import{t as le}from"./BAIFetchKeyButton-BvXEujl7.js";import{t as ue}from"./BAISelectionLabel-DekTTcZp.js";import{t as de}from"./TerminateSessionModal-BpU8B1G8.js";import{i as fe,n as pe,o as me,r as W,t as G}from"./TotalResourceWithinResourceGroup-CH2Fwj4Q.js";import{t as he}from"./SessionResourceGrid-DNsIfyeQ.js";import{t as ge}from"./BAIResourceUnitGridSkeleton-DFV-oIEi.js";import{n as _e,t as ve}from"./BAISegmentedControlItem-bJJvzY5i.js";import"./app-shim-D5p9X1KG.js";import{f as ye,k as be,p as xe}from"./DefaultProviders-CzhMJg0D.js";import{A as Se,D as Ce,k as we,w as Te}from"./index-DaK1R0r2.js";import{t as Ee}from"./Grid-BHZa9mtp.js";import{t as De}from"./GridSpan-BB7d91MI.js";import{t as Oe}from"./AutoUpdateFetchKeyButton--Ebw5nWT.js";import{t as ke}from"./BAITabs-C3xXb0jo.js";import{n as Ae}from"./reactPaginationQueryOptions-lEmUyH_X.js";import{t as K}from"./WebUILink-Bwtqv1iF.js";import{n as je,t as Me}from"./SessionNodes-CL820jws.js";import{t as Ne}from"./useCSVExport-B19Vhexg.js";import{t as Pe}from"./WebMCPSessionListTools-8h4E-1gJ.js";var Fe=n(),Ie=(function(){var e={defaultValue:null,kind:`LocalArgument`,name:`allFilter`},t={defaultValue:null,kind:`LocalArgument`,name:`batchFilter`},n={defaultValue:null,kind:`LocalArgument`,name:`filter`},r={defaultValue:20,kind:`LocalArgument`,name:`first`},i={defaultValue:null,kind:`LocalArgument`,name:`inferenceFilter`},a={defaultValue:null,kind:`LocalArgument`,name:`interactiveFilter`},o={defaultValue:0,kind:`LocalArgument`,name:`offset`},s={defaultValue:null,kind:`LocalArgument`,name:`order`},c={defaultValue:null,kind:`LocalArgument`,name:`scopeId`},l={defaultValue:null,kind:`LocalArgument`,name:`systemFilter`},u={kind:`Variable`,name:`scope_id`,variableName:`scopeId`},d=[{kind:`Variable`,name:`filter`,variableName:`filter`},{kind:`Variable`,name:`first`,variableName:`first`},{kind:`Variable`,name:`offset`,variableName:`offset`},{kind:`Variable`,name:`order`,variableName:`order`},u],f={alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},p={alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null},m={alias:null,args:null,kind:`ScalarField`,name:`count`,storageKey:null},h={kind:`Literal`,name:`first`,value:0},g={kind:`Literal`,name:`offset`,value:0},_=[m],v={alias:`all`,args:[{kind:`Variable`,name:`filter`,variableName:`allFilter`},h,g,u],concreteType:`ComputeSessionConnection`,kind:`LinkedField`,name:`compute_session_nodes`,plural:!1,selections:_,storageKey:null},ee={alias:`interactive`,args:[{kind:`Variable`,name:`filter`,variableName:`interactiveFilter`},h,g,u],concreteType:`ComputeSessionConnection`,kind:`LinkedField`,name:`compute_session_nodes`,plural:!1,selections:_,storageKey:null},y={alias:`inference`,args:[{kind:`Variable`,name:`filter`,variableName:`inferenceFilter`},h,g,u],concreteType:`ComputeSessionConnection`,kind:`LinkedField`,name:`compute_session_nodes`,plural:!1,selections:_,storageKey:null},b={alias:`batch`,args:[{kind:`Variable`,name:`filter`,variableName:`batchFilter`},h,g,u],concreteType:`ComputeSessionConnection`,kind:`LinkedField`,name:`compute_session_nodes`,plural:!1,selections:_,storageKey:null},x={alias:`system`,args:[{kind:`Variable`,name:`filter`,variableName:`systemFilter`},h,g,u],concreteType:`ComputeSessionConnection`,kind:`LinkedField`,name:`compute_session_nodes`,plural:!1,selections:_,storageKey:null},S={alias:null,args:null,kind:`ScalarField`,name:`row_id`,storageKey:null},C={alias:null,args:null,kind:`ScalarField`,name:`status`,storageKey:null},w={alias:null,args:null,kind:`ScalarField`,name:`status_info`,storageKey:null},te=[{alias:null,args:null,kind:`ScalarField`,name:`key`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`value`,storageKey:null}],T={alias:null,args:null,kind:`ScalarField`,name:`tag`,storageKey:null},E=[{alias:null,args:null,concreteType:`ComputeSessionEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`ComputeSessionNode`,kind:`LinkedField`,name:`node`,plural:!1,selections:[f,S,p,C],storageKey:null}],storageKey:null},m];return{fragment:{argumentDefinitions:[e,t,n,r,i,a,o,s,c,l],kind:`Fragment`,metadata:null,name:`ComputeSessionListPageQuery`,selections:[{kind:`CatchField`,field:{alias:`computeSessionNodeResult`,args:d,concreteType:`ComputeSessionConnection`,kind:`LinkedField`,name:`compute_session_nodes`,plural:!1,selections:[{kind:`RequiredField`,field:{alias:null,args:null,concreteType:`ComputeSessionEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{kind:`RequiredField`,field:{alias:null,args:null,concreteType:`ComputeSessionNode`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{kind:`RequiredField`,field:f,action:`THROW`},{kind:`RequiredField`,field:p,action:`THROW`},{args:null,kind:`FragmentSpread`,name:`SessionNodesFragment`},{args:null,kind:`FragmentSpread`,name:`TerminateSessionModalFragment`},{args:null,kind:`FragmentSpread`,name:`WebMCPSessionListToolsFragment`}],storageKey:null},action:`THROW`}],storageKey:null},action:`THROW`},m],storageKey:null},to:`RESULT`},v,ee,y,b,x],type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[c,r,o,n,s,e,a,i,t,l],kind:`Operation`,name:`ComputeSessionListPageQuery`,selections:[{alias:`computeSessionNodeResult`,args:d,concreteType:`ComputeSessionConnection`,kind:`LinkedField`,name:`compute_session_nodes`,plural:!1,selections:[{alias:null,args:null,concreteType:`ComputeSessionEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`ComputeSessionNode`,kind:`LinkedField`,name:`node`,plural:!1,selections:[f,p,S,C,{alias:null,args:null,kind:`ScalarField`,name:`type`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`service_ports`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`user_id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`agent_ids`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`priority`,storageKey:null},w,{alias:null,args:null,kind:`ScalarField`,name:`queue_position`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_size`,storageKey:null},{alias:null,args:null,concreteType:`KernelConnection`,kind:`LinkedField`,name:`kernel_nodes`,plural:!1,selections:[{alias:null,args:null,concreteType:`KernelEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`KernelNode`,kind:`LinkedField`,name:`node`,plural:!1,selections:[f,C,{alias:null,args:null,kind:`ScalarField`,name:`live_stat`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_role`,storageKey:null},{alias:null,args:null,concreteType:`ImageNode`,kind:`LinkedField`,name:`image`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`base_image_name`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`version`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`architecture`,storageKey:null},{alias:null,args:null,concreteType:`KVPair`,kind:`LinkedField`,name:`tags`,plural:!0,selections:te,storageKey:null},{alias:null,args:null,concreteType:`KVPair`,kind:`LinkedField`,name:`labels`,plural:!0,selections:te,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`registry`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`namespace`,storageKey:null},T,f],storageKey:null},S,{alias:null,args:null,kind:`ScalarField`,name:`cluster_hostname`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_idx`,storageKey:null},w,{alias:null,args:null,kind:`ScalarField`,name:`agent_id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`container_id`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`created_at`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`starts_at`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`terminated_at`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`occupied_slots`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`requested_slots`,storageKey:null},T,{alias:null,args:null,kind:`ScalarField`,name:`idle_checks`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`project_id`,storageKey:null},{alias:null,args:null,concreteType:`UserNode`,kind:`LinkedField`,name:`owner`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`email`,storageKey:null},f],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`resource_opts`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`vfolder_mounts`,storageKey:null},{alias:null,args:null,concreteType:`VirtualFolderConnection`,kind:`LinkedField`,name:`vfolder_nodes`,plural:!1,selections:[{alias:null,args:null,concreteType:`VirtualFolderEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`VirtualFolderNode`,kind:`LinkedField`,name:`node`,plural:!1,selections:[S,p,f],storageKey:null}],storageKey:null},m],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`scaling_group`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`startup_command`,storageKey:null},{alias:null,args:null,concreteType:`ComputeSessionConnection`,kind:`LinkedField`,name:`dependees`,plural:!1,selections:E,storageKey:null},{alias:null,args:null,concreteType:`ComputeSessionConnection`,kind:`LinkedField`,name:`dependents`,plural:!1,selections:E,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`access_key`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`commit_status`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_mode`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`result`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`domain_name`,storageKey:null}],storageKey:null}],storageKey:null},m],storageKey:null},v,ee,y,b,x]},params:{cacheID:`78d35ebedf775ae8bbaf660502996823`,id:null,metadata:{},name:`ComputeSessionListPageQuery`,operationKind:`query`,text:`query ComputeSessionListPageQuery(
  $scopeId: ScopeField
  $first: Int = 20
  $offset: Int = 0
  $filter: String
  $order: String
  $allFilter: String
  $interactiveFilter: String
  $inferenceFilter: String
  $batchFilter: String
  $systemFilter: String
) {
  computeSessionNodeResult: compute_session_nodes(scope_id: $scopeId, first: $first, offset: $offset, filter: $filter, order: $order) {
    edges {
      node {
        id
        name
        ...SessionNodesFragment
        ...TerminateSessionModalFragment
        ...WebMCPSessionListToolsFragment
      }
    }
    count
  }
  all: compute_session_nodes(scope_id: $scopeId, first: 0, offset: 0, filter: $allFilter) {
    count
  }
  interactive: compute_session_nodes(scope_id: $scopeId, first: 0, offset: 0, filter: $interactiveFilter) {
    count
  }
  inference: compute_session_nodes(scope_id: $scopeId, first: 0, offset: 0, filter: $inferenceFilter) {
    count
  }
  batch: compute_session_nodes(scope_id: $scopeId, first: 0, offset: 0, filter: $batchFilter) {
    count
  }
  system: compute_session_nodes(scope_id: $scopeId, first: 0, offset: 0, filter: $systemFilter) {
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

fragment BAIImageNodeSimpleTagFragment on ImageNode {
  base_image_name
  version
  architecture
  tags {
    key
    value
  }
  labels {
    key
    value
  }
  registry
  namespace
  tag
}

fragment BAISessionAgentIdsFragment on ComputeSessionNode {
  agent_ids
}

fragment BAISessionClusterModeFragment on ComputeSessionNode {
  cluster_mode
  cluster_size
}

fragment BAISessionTypeTokenFragment on ComputeSessionNode {
  type
}

fragment ConnectedKernelListFragment on KernelNode {
  id
  row_id
  cluster_hostname
  cluster_idx
  cluster_role
  status
  status_info
  agent_id
  container_id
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

fragment EditSessionPriorityModalFragment on ComputeSessionNode {
  id
  name
  priority
}

fragment EditableSessionNameFragment on ComputeSessionNode {
  id
  row_id
  name
  priority
  user_id
  status
  project_id
}

fragment FolderLink_vfolderNode on VirtualFolderNode {
  row_id
  name
  ...VFolderNodeIdenticonFragment
}

fragment MountedVFolderLinksFragment on ComputeSessionNode {
  vfolder_nodes {
    edges {
      node {
        ...FolderLink_vfolderNode
        id
      }
    }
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

fragment SessionAccessKeyFragment on ComputeSessionNode {
  access_key
  user_id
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

fragment SessionDetailContentFragment on ComputeSessionNode {
  id
  row_id
  name
  project_id
  user_id
  owner {
    email
    id
  }
  resource_opts
  status
  vfolder_mounts
  vfolder_nodes {
    edges {
      node {
        ...FolderLink_vfolderNode
        id
      }
    }
    count
  }
  created_at
  terminated_at
  scaling_group
  agent_ids
  requested_slots
  occupied_slots
  tag
  idle_checks
  type
  startup_command
  kernel_nodes {
    edges {
      node {
        image {
          ...BAIImageNodeSimpleTagFragment
          id
        }
        ...ConnectedKernelListFragment
        id
      }
    }
  }
  dependees {
    edges {
      node {
        id
        row_id
        name
        status
      }
    }
    count
  }
  dependents {
    edges {
      node {
        id
        row_id
        name
        status
      }
    }
    count
  }
  ...SessionStatusBadgeFragment
  ...SessionActionButtonsFragment
  ...BAISessionTypeTokenFragment
  ...EditableSessionNameFragment
  ...SessionReservationFragment
  ...ContainerLogModalFragment
  ...SessionUsageMonitorFragment
  ...ContainerCommitModalFragment
  ...SessionIdleChecksNodeFragment
  ...AppLauncherModalFragment
  ...MountedVFolderLinksFragment
  ...BAISessionAgentIdsFragment
  ...BAISessionClusterModeFragment
  ...SessionAccessKeyFragment
}

fragment SessionDetailDrawerFragment on ComputeSessionNode {
  id
  project_id
  ...SessionDetailContentFragment
}

fragment SessionIdleChecksNodeFragment on ComputeSessionNode {
  id
  idle_checks
  ...SessionReclamationStatusCellFragment
}

fragment SessionNodesFragment on ComputeSessionNode {
  id
  row_id
  name
  status
  type
  service_ports
  user_id
  agent_ids
  priority
  ...SessionStatusBadgeFragment
  ...SessionReservationFragment
  ...SessionSlotCellFragment
  ...SessionReclamationStatusCellFragment
  ...SessionUsageMonitorFragment
  ...SessionDetailDrawerFragment
  ...BAISessionAgentIdsFragment
  ...BAISessionTypeTokenFragment
  ...BAISessionClusterModeFragment
  ...AppLauncherModalFragment
  ...TerminateSessionModalFragment
  ...EditSessionPriorityModalFragment
  ...SessionAccessKeyFragment
  kernel_nodes {
    edges {
      node {
        image {
          ...BAIImageNodeSimpleTagFragment
          id
        }
        id
      }
    }
  }
  created_at
  terminated_at
  status_info
  result
  domain_name
  scaling_group
  project_id
  owner {
    email
    id
  }
  dependees {
    edges {
      node {
        row_id
        name
        id
      }
    }
    count
  }
  dependents {
    edges {
      node {
        row_id
        name
        id
      }
    }
    count
  }
}

fragment SessionReclamationStatusCellFragment on ComputeSessionNode {
  id
  idle_checks
  ...SessionReclamationStatusPopoverFragment
}

fragment SessionReclamationStatusPopoverFragment on ComputeSessionNode {
  id
  idle_checks
}

fragment SessionReservationFragment on ComputeSessionNode {
  id
  created_at
  starts_at
  terminated_at
}

fragment SessionSlotCellFragment on ComputeSessionNode {
  id
  status
  occupied_slots
  requested_slots
  tag
  ...useSessionNodeLiveStatSessionFragment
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

fragment SessionUsageMonitorFragment on ComputeSessionNode {
  occupied_slots
  ...useSessionNodeLiveStatSessionFragment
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

fragment VFolderNodeIdenticonFragment on VirtualFolderNode {
  id
}

fragment WebMCPSessionListToolsFragment on ComputeSessionNode {
  row_id
  name
  status
  status_info
  result
  type
  scaling_group
  created_at
  terminated_at
  domain_name
  project_id
  agent_ids
  owner {
    email
    id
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

fragment useSessionNodeLiveStatSessionFragment on ComputeSessionNode {
  id
  kernel_nodes {
    edges {
      node {
        live_stat
        cluster_role
        id
      }
    }
  }
}
`}}})();Ie.hash=`5d4a9570f9cde2c3c09d6020b01a1550`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var q=e(t(),1),J=r(),Le=e=>{"use memo";let t=(0,Fe.c)(67),{title:n,description:r,icon:i,buttonText:a,onClick:o,to:s,isDisabled:c,disabledReason:l,themeColor:u,type:d,style:f}=e,p=d===void 0?`default`:d,{token:m}=N(),h=(0,q.useRef)(null),g;t[0]!==u||t[1]!==m?(g=u??m(`--color-accent`),t[0]=u,t[1]=m,t[2]=g):g=t[2];let v=g,ee;t[3]===v?ee=t[4]:(ee=v.slice(1,3),t[3]=v,t[4]=ee);let y=parseInt(ee,16),b;t[5]===v?b=t[6]:(b=v.slice(3,5),t[5]=v,t[6]=b);let x=parseInt(b,16),S;t[7]===v?S=t[8]:(S=v.slice(5,7),t[7]=v,t[8]=S);let C=`rgba(${y}, ${x}, ${parseInt(S,16)}, 0.15)`,w=c?l:void 0,te;t[9]!==a||t[10]!==c||t[11]!==o||t[12]!==w?(te=(0,J.jsx)(k,{variant:`primary`,size:`lg`,width:`100%`,onClick:o,label:a,isDisabled:c,tooltip:w}),t[9]=a,t[10]=c,t[11]=o,t[12]=w,t[13]=te):te=t[13];let T=te,D;t[14]===f?D=t[15]:(D={height:328,textAlign:`center`,overflowY:`auto`,...f},t[14]=f,t[15]=D);let O=p==="default"?`sm`:`xxs`,A;t[16]===m?A=t[17]:(A=m(`--spacing-5`),t[16]=m,t[17]=A);let M;t[18]===A?M=t[19]:(M={overflow:`hidden`,padding:A,paddingBottom:0},t[18]=A,t[19]=M);let P;t[20]===m?P=t[21]:(P=m(`--font-size-2xl`),t[20]=m,t[21]=P);let ne;t[22]!==v||t[23]!==C||t[24]!==P?(ne={borderRadius:25,width:50,height:50,fontSize:P,color:v,backgroundColor:C},t[22]=v,t[23]=C,t[24]=P,t[25]=ne):ne=t[25];let F;t[26]!==i||t[27]!==ne?(F=(0,J.jsx)(_,{align:`center`,justify:`center`,style:ne,children:i}),t[26]=i,t[27]=ne,t[28]=F):F=t[28];let I;t[29]===Symbol.for(`react.memo_cache_sentinel`)?(I={minHeight:60},t[29]=I):I=t[29];let L;t[30]!==v||t[31]!==n?(L=typeof n==`string`?(0,J.jsx)(E,{type:`large`,size:`xl`,weight:`semibold`,style:{color:v},children:n}):n,t[30]=v,t[31]=n,t[32]=L):L=t[32];let R;t[33]===L?R=t[34]:(R=(0,J.jsx)(_,{style:I,children:L}),t[33]=L,t[34]=R);let z;t[35]===r?z=t[36]:(z=(0,J.jsx)(E,{type:`supporting`,children:r}),t[35]=r,t[36]=z);let B;t[37]!==O||t[38]!==M||t[39]!==F||t[40]!==R||t[41]!==z?(B=(0,J.jsxs)(_,{direction:`column`,gap:O,style:M,children:[F,R,z]}),t[37]=O,t[38]=M,t[39]=F,t[40]=R,t[41]=z,t[42]=B):B=t[42];let re;t[43]!==m||t[44]!==p?(re=p==="default"?m(`--color-background-surface`):void 0,t[43]=m,t[44]=p,t[45]=re):re=t[45];let ie;t[46]!==m||t[47]!==p?(ie=p==="default"?m(`--spacing-5`):void 0,t[46]=m,t[47]=p,t[48]=ie):ie=t[48];let ae;t[49]!==re||t[50]!==ie?(ae={width:`100%`,position:`sticky`,bottom:0,backgroundColor:re,padding:ie,paddingTop:0},t[49]=re,t[50]=ie,t[51]=ae):ae=t[51];let V;t[52]!==r||t[53]!==m?(V=r&&(0,J.jsx)(j,{style:{marginBottom:m(`--spacing-5`)}}),t[52]=r,t[53]=m,t[54]=V):V=t[54];let H;t[55]!==T||t[56]!==c||t[57]!==s?(H=s&&!c?(0,J.jsx)(K,{to:s,children:T}):T,t[55]=T,t[56]=c,t[57]=s,t[58]=H):H=t[58];let oe;t[59]!==ae||t[60]!==V||t[61]!==H?(oe=(0,J.jsxs)(_,{direction:`column`,align:`stretch`,style:ae,children:[V,H]}),t[59]=ae,t[60]=V,t[61]=H,t[62]=oe):oe=t[62];let U;return t[63]!==D||t[64]!==B||t[65]!==oe?(U=(0,J.jsxs)(_,{ref:h,align:`center`,justify:`between`,direction:`column`,style:D,children:[B,oe]}),t[63]=D,t[64]=B,t[65]=oe,t[66]=U):U=t[66],U},Y=(function(){var e={defaultValue:null,kind:`LocalArgument`,name:`isSuperAdmin`},t={defaultValue:null,kind:`LocalArgument`,name:`resourceGroup`},n={kind:`Literal`,name:`limit`,value:100},r={kind:`Literal`,name:`offset`,value:0},i={alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null};return{fragment:{argumentDefinitions:[e,t],kind:`Fragment`,metadata:null,name:`ConfigurableResourceCardQuery`,selections:[{args:[{kind:`Variable`,name:`isSuperAdmin`,variableName:`isSuperAdmin`},{kind:`Variable`,name:`resourceGroup`,variableName:`resourceGroup`}],kind:`FragmentSpread`,name:`TotalResourceWithinResourceGroupFragment`}],type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[t,e],kind:`Operation`,name:`ConfigurableResourceCardQuery`,selections:[{condition:`isSuperAdmin`,kind:`Condition`,passingValue:!1,selections:[{alias:null,args:[{kind:`Literal`,name:`filter`,value:`schedulable == true`},n,r,{kind:`Variable`,name:`scaling_group`,variableName:`resourceGroup`},{kind:`Literal`,name:`status`,value:`ALIVE`}],concreteType:`AgentSummaryList`,kind:`LinkedField`,name:`agent_summary_list`,plural:!1,selections:[{alias:null,args:null,concreteType:`AgentSummary`,kind:`LinkedField`,name:`items`,plural:!0,selections:[i,{alias:null,args:null,kind:`ScalarField`,name:`status`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`available_slots`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`occupied_slots`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`scaling_group`,storageKey:null}],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`total_count`,storageKey:null}],storageKey:null}]},{condition:`isSuperAdmin`,kind:`Condition`,passingValue:!0,selections:[{alias:null,args:[{fields:[{fields:[{kind:`Variable`,name:`equals`,variableName:`resourceGroup`}],kind:`ObjectValue`,name:`scalingGroup`},{kind:`Literal`,name:`schedulable`,value:!0},{kind:`Literal`,name:`status`,value:{equals:`ALIVE`}}],kind:`ObjectValue`,name:`filter`},n,r,{kind:`Literal`,name:`orderBy`,value:[{field:`ID`}]}],concreteType:`AgentV2Connection`,kind:`LinkedField`,name:`agentsV2`,plural:!1,selections:[{alias:null,args:null,concreteType:`AgentV2Edge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`AgentV2`,kind:`LinkedField`,name:`node`,plural:!1,selections:[i,{alias:null,args:null,concreteType:`AgentResource`,kind:`LinkedField`,name:`resourceInfo`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`capacity`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`used`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`count`,storageKey:null}],storageKey:null}]}]},params:{cacheID:`9288f0e2f38eb0bf964607a4967b47f7`,id:null,metadata:{},name:`ConfigurableResourceCardQuery`,operationKind:`query`,text:`query ConfigurableResourceCardQuery(
  $resourceGroup: String
  $isSuperAdmin: Boolean!
) {
  ...TotalResourceWithinResourceGroupFragment_48CZqz
}

fragment TotalResourceWithinResourceGroupFragment_48CZqz on Query {
  agent_summary_list(limit: 100, offset: 0, status: "ALIVE", scaling_group: $resourceGroup, filter: "schedulable == true") @skip(if: $isSuperAdmin) {
    items {
      id
      status
      available_slots
      occupied_slots
      scaling_group
    }
    total_count
  }
  agentsV2(filter: {status: {equals: ALIVE}, schedulable: true, scalingGroup: {equals: $resourceGroup}}, orderBy: [{field: ID}], limit: 100, offset: 0) @include(if: $isSuperAdmin) {
    edges {
      node {
        id
        resourceInfo {
          capacity
          used
        }
      }
    }
    count
  }
}
`}}})();Y.hash=`e697e42e373a207a6b6154dde2abf900`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var Re=e=>{"use memo";let t=(0,Fe.c)(33),{fetchKey:n,refetching:r,hideRefreshButton:i,extra:a,...o}=e,{t:s}=ie(),{token:c}=N(),l=P(),u=Ce(),d=we(),[p,m]=te(),[h,v]=(0,q.useTransition)(),ee=T(o,[`style`]),y;t[0]===s?y=t[1]:(y=s(`webui.menu.MyResourcesInResourceGroup`),t[0]=s,t[1]=y);let b;t[2]===y?b=t[3]:(b=(0,J.jsx)(D,{level:5,children:y}),t[2]=y,t[3]=b);let x,S;t[4]===Symbol.for(`react.memo_cache_sentinel`)?(x=(0,J.jsx)(F,{icon:(0,J.jsx)(g,{size:`1em`}),content:(0,J.jsx)(re,{i18nKey:`webui.menu.MyResourcesInResourceGroupDescription`})}),S=(0,J.jsx)(W,{}),t[4]=x,t[5]=S):(x=t[4],S=t[5]);let C;t[6]===b?C=t[7]:(C=(0,J.jsxs)(_,{gap:`xs`,wrap:`wrap`,align:`center`,children:[b,x,S]}),t[6]=b,t[7]=C);let w=h||r,E;t[8]!==v||t[9]!==m?(E=()=>{v(()=>{m()})},t[8]=v,t[9]=m,t[10]=E):E=t[10];let O;t[11]!==i||t[12]!==w||t[13]!==E?(O=(0,J.jsx)(le,{hidden:i,size:`small`,loading:w,value:``,onChange:E,variant:`link`,color:`default`}),t[11]=i,t[12]=w,t[13]=E,t[14]=O):O=t[14];let k;t[15]!==a||t[16]!==O?(k=(0,J.jsxs)(_,{gap:`xs`,children:[O,a]}),t[15]=a,t[16]=O,t[17]=k):k=t[17];let A;t[18]!==k||t[19]!==C?(A=(0,J.jsx)(I,{title:C,extra:k}),t[18]=k,t[19]=C,t[20]=A):A=t[20];let j;t[21]===Symbol.for(`react.memo_cache_sentinel`)?(j={flex:1},t[21]=j):j=t[21];let M;t[22]!==u.id||t[23]!==d||t[24]!==n||t[25]!==p?(M=[n,p,u.id,d],t[22]=u.id,t[23]=d,t[24]=n,t[25]=p,t[26]=M):M=t[26];let L;t[27]===Symbol.for(`react.memo_cache_sentinel`)?(L=(0,J.jsx)(f,{}),t[27]=L):L=t[27];let R=`${n}${p}`,z;t[28]===R?z=t[29]:(z=(0,J.jsx)(q.Suspense,{fallback:L,children:(0,J.jsx)(Be,{fetchKey:R})}),t[28]=R,t[29]=z);let B;return t[30]!==M||t[31]!==z?(B=(0,J.jsx)(_,{direction:`column`,align:`stretch`,justify:`center`,style:j,children:(0,J.jsx)(ne,{resetKeys:M,fallbackRender:Ve,children:z})}),t[30]=M,t[31]=z,t[32]=B):B=t[32],(0,J.jsxs)(_,{direction:`column`,align:`stretch`,style:{...l?{}:{paddingBlock:c(`--spacing-4`),paddingInline:c(`--spacing-8`),flex:1,rowGap:c(`--spacing-4`)},...o.style},...ee,children:[A,B]})},ze={cpu:null,memory:null,accelerators:[]},Be=e=>{"use memo";let t=(0,Fe.c)(5),{fetchKey:n}=e,r=Ce(),i=we();if(!r.id)throw Error(`Project id is required for MyResourceWithinResourceGroup`);if(!i){let e;return t[0]===Symbol.for(`react.memo_cache_sentinel`)?(e=(0,J.jsx)(U,{resourceData:ze,displayType:`used`,progressMode:`normal`}),t[0]=e):e=t[0],e}let a;return t[1]!==r.id||t[2]!==i||t[3]!==n?(a=(0,J.jsx)(me,{projectId:r.id,resourceGroupName:i,fetchKey:n}),t[1]=r.id,t[2]=i,t[3]=n,t[4]=a):a=t[4],a};function Ve(){return(0,J.jsx)(U,{resourceData:ze,displayType:`used`,progressMode:`normal`})}
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var He=V(),Ue=({fetchKey:e,...t})=>{let{token:n}=N(),{t:r}=ie(),[i,a]=be(`resource_panel_type`),o=xe(),s=pe(),c=we(),l=i??`MyResource`,u=(0,He.useLazyLoadQuery)(Y,{resourceGroup:c||`default`,isSuperAdmin:y(o,`superadmin`)},{fetchPolicy:s&&l===`TotalResourceWithinResourceGroup`?`network-only`:`store-only`,fetchKey:e}),p=b([{label:r(`webui.menu.MyResources`),value:`MyResource`},{label:r(`webui.menu.MyResourcesInResourceGroup`),value:`MyResourceWithinResourceGroup`},s&&{label:r(`webui.menu.TotalResourcesInResourceGroup`),value:`TotalResourceWithinResourceGroup`}]);(0,q.useEffect)(()=>{!s&&l===`TotalResourceWithinResourceGroup`&&a(`MyResource`)},[]);let m=[{type:`section`,title:r(`session.PanelSettings`),items:w(p,e=>({label:e.label,onClick:()=>a(e.value),endContent:e.value===l?(0,J.jsx)(M,{size:`1em`,"aria-hidden":!0}):void 0}))}],h=(0,J.jsx)(ce,{button:{label:r(`session.PanelSettings`),icon:(0,J.jsx)(L,{size:`1em`}),isIconOnly:!0,variant:`ghost`},hasChevron:!1,alignment:`end`,items:m}),g=()=>{let n={fetchKey:e,style:{border:`none`,...t.style},extra:h,...T(t,[`style`,`title`])};switch(l){case`TotalResourceWithinResourceGroup`:return s&&(0,J.jsx)(G,{...n,queryRef:u});case`MyResourceWithinResourceGroup`:return(0,J.jsx)(Re,{...n});default:return(0,J.jsx)(fe,{...n})}};return(0,J.jsx)(d,{padding:0,className:`session-resource-card`,...T(t,[`style`]),style:{...t.style},children:(0,J.jsx)(q.Suspense,{fallback:(0,J.jsx)(f,{style:{padding:`0px ${n(`--spacing-5`)}`}}),children:g()})})},We=[`all`,`interactive`,`batch`,`inference`,`system`],Ge=200,Ke=`status != "TERMINATED" & status != "CANCELLED"`,qe={actionCardTitle:{ks0D6T:`webui2aouup`,$$css:!0}},Je=()=>{"use memo";
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
let e=(0,Fe.c)(202),t=Ce(),[n]=ye(),{t:r}=ie(),{message:f}=S.useApp(),{logger:g}=h(),y=c(),b=Te(),D=Se(),j=D.isMissing,M=D.isLoading||D.isMissing,N=i(),P;e[0]===Symbol.for(`react.memo_cache_sentinel`)?(P=[],e[0]=P):P=e[0];let[F,I]=(0,q.useState)(P),[L,re]=(0,q.useState)(!1),[V,U]=be(`table_column_overrides.ComputeSessionListPage`),ce;e[1]===Symbol.for(`react.memo_cache_sentinel`)?(ce={scope:`my`},e[1]=ce):ce=e[1];let{supportedFields:le,exportCSV:fe}=Ne(`sessions`,ce),pe;e[2]===Symbol.for(`react.memo_cache_sentinel`)?(pe={current:1,pageSize:10},e[2]=pe):pe=e[2];let{baiPaginationOption:me,tablePaginationOption:W,setTablePaginationOption:G}=Ae(pe),xe,we;e[3]===Symbol.for(`react.memo_cache_sentinel`)?(xe={order:a(je),filter:o.withDefault(``),type:a(We).withDefault(`all`),statusCategory:a([`running`,`finished`]).withDefault(`running`),view:a([`table`,`grid`]).withDefault(`table`)},we={history:`replace`},e[3]=xe,e[4]=we):(xe=e[3],we=e[4]);let[K,Y]=s(xe,we),[Re]=be(`experimental_session_resource_grid`),ze=Re?K.view:`table`,Be=K.type,Ve;e[5]===K?Ve=e[6]:(Ve=T(K,[`view`]),e[5]=K,e[6]=Ve);let Je;e[7]!==Ve||e[8]!==W?(Je={queryParams:Ve,tablePaginationOption:W},e[7]=Ve,e[8]=W,e[9]=Je):Je=e[9];let Qe;e[10]!==K.type||e[11]!==Je?(Qe={[Be]:Je},e[10]=K.type,e[11]=Je,e[12]=Qe):Qe=e[12];let $e=(0,q.useRef)(Qe),et,tt;e[13]!==K||e[14]!==W?(tt=()=>{$e.current[K.type]={queryParams:T(K,[`view`]),tablePaginationOption:W}},et=[K,W],e[13]=K,e[14]=W,e[15]=et,e[16]=tt):(et=e[15],tt=e[16]),(0,q.useEffect)(tt,et);let nt=K.type===`all`||K.type===void 0?void 0:`type == "${K.type}"`,rt=K.statusCategory===`running`||K.statusCategory===void 0?Ke:`status == "TERMINATED" | status == "CANCELLED"`,it=Ye,[at,ot]=te(),X=`user_id == "${n.uuid}"`,st=`project:${t.id}`,ct=me.offset,lt=me.first,ut;e[17]!==X||e[18]!==K.filter||e[19]!==rt||e[20]!==nt?(ut=H([rt,K.filter,nt,X]),e[17]=X,e[18]=K.filter,e[19]=rt,e[20]=nt,e[21]=ut):ut=e[21];let dt=K.order||`-created_at`,ft;e[22]===X?ft=e[23]:(ft=H([Ke,X]),e[22]=X,e[23]=ft);let pt;e[24]===X?pt=e[25]:(pt=H([Ke,`type == "interactive"`,X]),e[24]=X,e[25]=pt);let mt;e[26]===X?mt=e[27]:(mt=H([Ke,`type == "inference"`,X]),e[26]=X,e[27]=mt);let ht;e[28]===X?ht=e[29]:(ht=H([Ke,`type == "batch"`,X]),e[28]=X,e[29]=ht);let gt;e[30]===X?gt=e[31]:(gt=H([Ke,`type == "system"`,X]),e[30]=X,e[31]=gt);let _t;e[32]!==me.first||e[33]!==me.offset||e[34]!==st||e[35]!==ut||e[36]!==dt||e[37]!==ft||e[38]!==pt||e[39]!==mt||e[40]!==ht||e[41]!==gt?(_t={scopeId:st,offset:ct,first:lt,filter:ut,order:dt,allFilter:ft,interactiveFilter:pt,inferenceFilter:mt,batchFilter:ht,systemFilter:gt},e[32]=me.first,e[33]=me.offset,e[34]=st,e[35]=ut,e[36]=dt,e[37]=ft,e[38]=pt,e[39]=mt,e[40]=ht,e[41]=gt,e[42]=_t):_t=e[42];let Z=_t,vt=(0,q.useDeferredValue)(Z),Q=(0,q.useDeferredValue)(at),yt=Q===`first`?`store-and-network`:`network-only`,bt;e[43]!==Q||e[44]!==yt?(bt={fetchPolicy:yt,fetchKey:Q},e[43]=Q,e[44]=yt,e[45]=bt):bt=e[45];let xt=(0,He.useLazyLoadQuery)(Ie,vt,bt),St,Ct;e[46]===xt?(St=e[47],Ct=e[48]):({computeSessionNodeResult:St,...Ct}=xt,e[46]=xt,e[47]=St,e[48]=Ct);let $=St.ok?St.value:null,wt;e[49]===($==null?void 0:$.edges)?wt=e[50]:(wt=C($==null?void 0:$.edges.map(Xe)),e[49]=$==null?void 0:$.edges,e[50]=wt);let Tt=wt,{lg:Et,xl:Dt}=u(),Ot;e[51]!==b||e[52]!==M||e[53]!==j||e[54]!==Et||e[55]!==r||e[56]!==Dt?(Ot=Et&&(0,J.jsx)(De,{columns:Dt?4:8,children:(0,J.jsx)(d,{style:{width:`100%`,height:`100%`},children:(0,J.jsx)(Le,{title:(0,J.jsx)(E,{xstyle:qe.actionCardTitle,children:r(`start.CreateASession`)}),buttonText:r(`start.button.StartSession`),icon:(0,J.jsx)(m,{}),type:`simple`,to:b(`session/start`),isDisabled:M,disabledReason:j?r(`resourceGroup.UnavailableWithoutResourceGroup`):void 0,style:{height:`100%`}})})}),e[51]=b,e[52]=M,e[53]=j,e[54]=Et,e[55]=r,e[56]=Dt,e[57]=Ot):Ot=e[57];let kt=Et?Dt?20:16:24,At;e[58]===r?At=e[59]:(At=()=>(0,J.jsx)(d,{style:{width:`100%`},status:`error`,extra:(0,J.jsx)(se,{title:r(`error.UnexpectedError`)})}),e[58]=r,e[59]=At);let jt;e[60]===Symbol.for(`react.memo_cache_sentinel`)?(jt=(0,J.jsx)(d,{style:{width:`100%`},loading:!0}),e[60]=jt):jt=e[60];let Mt=Et?Ge:void 0,Nt;e[61]===Mt?Nt=e[62]:(Nt={width:`100%`,height:`100%`,minHeight:Mt},e[61]=Mt,e[62]=Nt);let Pt;e[63]!==Q||e[64]!==Nt?(Pt=(0,J.jsx)(q.Suspense,{fallback:jt,children:(0,J.jsx)(Ue,{style:Nt,fetchKey:Q})}),e[63]=Q,e[64]=Nt,e[65]=Pt):Pt=e[65];let Ft;e[66]!==At||e[67]!==Pt?(Ft=(0,J.jsx)(ne,{fallbackRender:At,children:Pt}),e[66]=At,e[67]=Pt,e[68]=Ft):Ft=e[68];let It;e[69]!==kt||e[70]!==Ft?(It=(0,J.jsx)(De,{columns:kt,children:Ft}),e[69]=kt,e[70]=Ft,e[71]=It):It=e[71];let Lt;e[72]!==Ot||e[73]!==It?(Lt=(0,J.jsxs)(Ee,{columns:24,gap:4,children:[Ot,It]}),e[72]=Ot,e[73]=It,e[74]=Lt):Lt=e[74];let Rt;e[75]===r?Rt=e[76]:(Rt=r(`webui.menu.Sessions`),e[75]=r,e[76]=Rt);let zt;e[77]!==b||e[78]!==M||e[79]!==j||e[80]!==r?(zt=M?(0,J.jsx)(k,{variant:`primary`,label:r(`start.button.StartSession`),isDisabled:!0,tooltip:j?r(`resourceGroup.UnavailableWithoutResourceGroup`):void 0}):(0,J.jsx)(v,{to:b(`session/start`),children:(0,J.jsx)(k,{variant:`primary`,label:r(`start.button.StartSession`)})}),e[77]=b,e[78]=M,e[79]=j,e[80]=r,e[81]=zt):zt=e[81];let Bt;e[82]===Symbol.for(`react.memo_cache_sentinel`)?(Bt={header:{borderBottom:`none`},body:{paddingTop:0}},e[82]=Bt):Bt=e[82];let Vt=K.type,Ht;e[83]!==K.view||e[84]!==Y||e[85]!==G?(Ht=e=>{let t=$e.current[e]||{queryParams:{statusCategory:`running`}};Y(null),Y({...t.queryParams,type:e,view:K.view}),G(t.tablePaginationOption||{current:1}),I([])},e[83]=K.view,e[84]=Y,e[85]=G,e[86]=Ht):Ht=e[86];let Ut;if(e[87]!==K.type||e[88]!==Ct||e[89]!==r){let t;e[91]!==K.type||e[92]!==Ct?(t=(e,t)=>{var n;return{key:t,label:e,endContent:(0,J.jsx)(ae,{count:(n=Ct[t])==null?void 0:n.count,selected:K.type===t})}},e[91]=K.type,e[92]=Ct,e[93]=t):t=e[93],Ut=w({all:r(`general.All`),interactive:r(`session.Interactive`),batch:r(`session.Batch`),inference:r(`session.Inference`),system:r(`session.System`)},t),e[87]=K.type,e[88]=Ct,e[89]=r,e[90]=Ut}else Ut=e[90];let Wt;e[94]!==K.type||e[95]!==Ht||e[96]!==Ut?(Wt=(0,J.jsx)(ke,{activeKey:Vt,onChange:Ht,items:Ut}),e[94]=K.type,e[95]=Ht,e[96]=Ut,e[97]=Wt):Wt=e[97];let Gt;e[98]===Symbol.for(`react.memo_cache_sentinel`)?(Gt={flexShrink:1},e[98]=Gt):Gt=e[98];let Kt=K.statusCategory,qt;e[99]!==Y||e[100]!==G?(qt=e=>{Y({statusCategory:e}),G({current:1}),I([])},e[99]=Y,e[100]=G,e[101]=qt):qt=e[101];let Jt;e[102]===r?Jt=e[103]:(Jt=r(`session.Running`),e[102]=r,e[103]=Jt);let Yt;e[104]===Jt?Yt=e[105]:(Yt=(0,J.jsx)(ve,{value:`running`,label:Jt}),e[104]=Jt,e[105]=Yt);let Xt;e[106]===r?Xt=e[107]:(Xt=r(`session.Finished`),e[106]=r,e[107]=Xt);let Zt;e[108]===Xt?Zt=e[109]:(Zt=(0,J.jsx)(ve,{value:`finished`,label:Xt}),e[108]=Xt,e[109]=Zt);let Qt;e[110]!==K.statusCategory||e[111]!==qt||e[112]!==Yt||e[113]!==Zt?(Qt=(0,J.jsxs)(_e,{value:Kt,onChange:qt,children:[Yt,Zt]}),e[110]=K.statusCategory,e[111]=qt,e[112]=Yt,e[113]=Zt,e[114]=Qt):Qt=e[114];let $t;e[115]===r?$t=e[116]:($t=r(`session.SessionName`),e[115]=r,e[116]=$t);let en;e[117]===$t?en=e[118]:(en={key:`name`,propertyLabel:$t,type:`string`},e[117]=$t,e[118]=en);let tn;e[119]===r?tn=e[120]:(tn=r(`session.ResourceGroup`),e[119]=r,e[120]=tn);let nn;e[121]===tn?nn=e[122]:(nn={key:`scaling_group`,propertyLabel:tn,type:`string`},e[121]=tn,e[122]=nn);let rn;e[123]===r?rn=e[124]:(rn=r(`session.Agent`),e[123]=r,e[124]=rn);let an;e[125]===rn?an=e[126]:(an={key:`agent_ids`,propertyLabel:rn,type:`string`},e[125]=rn,e[126]=an);let on;e[127]!==en||e[128]!==nn||e[129]!==an?(on=[en,nn,an],e[127]=en,e[128]=nn,e[129]=an,e[130]=on):on=e[130];let sn=K.filter||void 0,cn;e[131]!==Y||e[132]!==G?(cn=e=>{Y({filter:e||``}),G({current:1}),I([])},e[131]=Y,e[132]=G,e[133]=cn):cn=e[133];let ln;e[134]!==on||e[135]!==sn||e[136]!==cn?(ln=(0,J.jsx)(oe,{filterProperties:on,value:sn,onChange:cn}),e[134]=on,e[135]=sn,e[136]=cn,e[137]=ln):ln=e[137];let un;e[138]!==Qt||e[139]!==ln?(un=(0,J.jsxs)(_,{gap:`sm`,align:`start`,style:Gt,wrap:`wrap`,children:[Qt,ln]}),e[138]=Qt,e[139]=ln,e[140]=un):un=e[140];let dn;e[141]!==F.length||e[142]!==r?(dn=F.length>0&&(0,J.jsxs)(J.Fragment,{children:[(0,J.jsx)(ue,{count:F.length,onClearSelection:()=>I([])}),(0,J.jsx)(O,{label:r(`session.TerminateSession`),tooltip:r(`session.TerminateSession`),icon:(0,J.jsx)(B,{color:`var(--color-error)`}),onClick:()=>{re(!0)}})]}),e[141]=F.length,e[142]=r,e[143]=dn):dn=e[143];let fn;e[144]!==Re||e[145]!==K.view||e[146]!==Y||e[147]!==r?(fn=Re&&(0,J.jsxs)(_e,{"aria-label":r(`session.resourceGrid.ViewMode`),value:K.view,onChange:e=>Y({view:e}),children:[(0,J.jsx)(p,{content:r(`session.resourceGrid.TableView`),children:(0,J.jsx)(ve,{value:`table`,label:r(`session.resourceGrid.TableView`),isLabelHidden:!0,icon:(0,J.jsx)(z,{size:`1em`})})}),(0,J.jsx)(p,{content:r(`session.resourceGrid.GridView`),children:(0,J.jsx)(ve,{value:`grid`,label:r(`session.resourceGrid.GridView`),isLabelHidden:!0,icon:(0,J.jsx)(R,{size:`1em`})})})]}),e[144]=Re,e[145]=K.view,e[146]=Y,e[147]=r,e[148]=fn):fn=e[148];let pn=vt!==Z||Q!==at,mn;e[149]===ot?mn=e[150]:(mn=e=>{ot(e)},e[149]=ot,e[150]=mn);let hn;e[151]!==at||e[152]!==pn||e[153]!==mn?(hn=(0,J.jsx)(Oe,{settingId:`session-list`,defaultAutoUpdateDelay:15e3,loading:pn,value:at,onChange:mn}),e[151]=at,e[152]=pn,e[153]=mn,e[154]=hn):hn=e[154];let gn;e[155]!==dn||e[156]!==fn||e[157]!==hn?(gn=(0,J.jsxs)(_,{gap:`xs`,children:[dn,fn,hn]}),e[155]=dn,e[156]=fn,e[157]=hn,e[158]=gn):gn=e[158];let _n;e[159]!==un||e[160]!==gn?(_n=(0,J.jsxs)(_,{justify:`between`,wrap:`wrap`,gap:`sm`,children:[un,gn]}),e[159]=un,e[160]=gn,e[161]=_n):_n=e[161];let vn;e[162]!==V||e[163]!==St.ok||e[164]!==($==null?void 0:$.count)||e[165]!==t.id||e[166]!==n.email||e[167]!==Q||e[168]!==vt||e[169]!==ze||e[170]!==fe||e[171]!==N||e[172]!==g||e[173]!==f||e[174]!==K||e[175]!==Z||e[176]!==F||e[177]!==Tt||e[178]!==U||e[179]!==Y||e[180]!==G||e[181]!==le||e[182]!==r||e[183]!==W||e[184]!==y?(vn=ze===`grid`?(0,J.jsx)(q.Suspense,{fallback:(0,J.jsx)(ge,{}),children:(0,J.jsx)(he,{filter:Z.filter,order:Z.order??void 0,projectId:t.id,fetchKey:Q,onClickSession:e=>{let t=new URLSearchParams(N.search);t.set(`sessionDetail`,e),y({pathname:N.pathname,hash:N.hash,search:t.toString()})}})},`${Z.filter??``}:${Z.order??``}`):St.ok?(0,J.jsxs)(J.Fragment,{children:[(0,J.jsx)(Pe,{sessionsFrgmt:Tt,columnOverrides:V,page:W.current,pageSize:W.pageSize,total:$==null?void 0:$.count,pending:vt!==Z,viewParams:T(K,`view`)}),(0,J.jsx)(Me,{order:K.order,onClickSessionName:e=>{let t=new URLSearchParams(N.search);t.set(`sessionDetail`,e.row_id),y({pathname:N.pathname,hash:N.hash,search:t.toString()},{state:{sessionDetailDrawerFrgmt:e,createdAt:new Date().toISOString()}})},loading:vt!==Z,rowSelection:{type:`checkbox`,preserveSelectedRowKeys:!0,getCheckboxProps(e){return{disabled:it(e.status)}},onChange:e=>{l(e,Tt,I)},selectedRowKeys:w(F,Ze)},sessionsFrgmt:Tt,pagination:{pageSize:W.pageSize,current:W.current,total:($==null?void 0:$.count)??0,onChange:(e,t)=>{x(e)&&x(t)&&G({current:e,pageSize:t})}},onChangeOrder:e=>{Y({order:e})},tableSettings:{columnOverrides:V,onColumnOverridesChange:U},exportSettings:ee(le)?void 0:{supportedFields:le,onExport:async e=>{let t={};t.status=K.statusCategory===`finished`?[`TERMINATED`,`CANCELLED`]:[`PENDING`,`SCHEDULED`,`PREPARING`,`PREPARED`,`CREATING`,`PULLING`,`RESTARTING`,`RUNNING`,`TERMINATING`,`ERROR`],K.type&&K.type!==`all`&&(t.session_type=[K.type]),n.email&&(t.user={email:{equals:n.email}}),await fe(e,t).catch(e=>{f.error(r(`general.ErrorOccurred`)),g.error(e)})}}})]}):(0,J.jsx)(A,{role:`alert`,status:`error`,title:r(`error.FailedToLoadTableData`)}),e[162]=V,e[163]=St.ok,e[164]=$==null?void 0:$.count,e[165]=t.id,e[166]=n.email,e[167]=Q,e[168]=vt,e[169]=ze,e[170]=fe,e[171]=N,e[172]=g,e[173]=f,e[174]=K,e[175]=Z,e[176]=F,e[177]=Tt,e[178]=U,e[179]=Y,e[180]=G,e[181]=le,e[182]=r,e[183]=W,e[184]=y,e[185]=vn):vn=e[185];let yn;e[186]!==_n||e[187]!==vn?(yn=(0,J.jsxs)(_,{direction:`column`,align:`stretch`,gap:`sm`,children:[_n,vn]}),e[186]=_n,e[187]=vn,e[188]=yn):yn=e[188];let bn;e[189]!==Rt||e[190]!==zt||e[191]!==Wt||e[192]!==yn?(bn=(0,J.jsxs)(d,{variant:`borderless`,title:Rt,extra:zt,styles:Bt,children:[Wt,yn]}),e[189]=Rt,e[190]=zt,e[191]=Wt,e[192]=yn,e[193]=bn):bn=e[193];let xn;e[194]===Symbol.for(`react.memo_cache_sentinel`)?(xn=e=>{re(!1),e&&I([])},e[194]=xn):xn=e[194];let Sn;e[195]!==L||e[196]!==F?(Sn=(0,J.jsx)(de,{open:L,sessionFrgmts:F,onRequestClose:xn}),e[195]=L,e[196]=F,e[197]=Sn):Sn=e[197];let Cn;return e[198]!==Lt||e[199]!==bn||e[200]!==Sn?(Cn=(0,J.jsxs)(_,{direction:`column`,align:`stretch`,gap:`md`,children:[Lt,bn,Sn]}),e[198]=Lt,e[199]=bn,e[200]=Sn,e[201]=Cn):Cn=e[201],Cn};function Ye(e){return e===`TERMINATED`||e===`CANCELLED`}function Xe(e){return e==null?void 0:e.node}function Ze(e){return e.id}export{Je as default};

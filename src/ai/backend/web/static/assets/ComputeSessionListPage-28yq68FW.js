import{a as e}from"./rolldown-runtime-BWaJ3C7D.js";import{a as t,i as n,r}from"./framework-CVPMN6D0.js";import{l as i,o as a,s as o,x as s}from"./router-D2WCgla4.js";import{G as c,y as l}from"./helper-dmSoRLWa.js";import{Bn as u,Dt as d,F as f,Hn as p,O as m,Y as h,Zt as g,cr as _,nr as v,ot as y,rr as b,s as x,st as S,tr as C,wn as w,wt as ee,zn as T}from"./ui-DN0-KC5t.js";import{P as E}from"./lodash-sjKXaic9.js";import{Aa as D,Da as O,Ii as k,Li as A,b as te,ln as j,oi as M,xs as N}from"./astryx-Bz8_Hhsn.js";import{n as ne}from"./BAIBoard-B_rVJH0r.js";import{d as re}from"./misc-C85qb8Vi.js";import{t as ie}from"./BAIIconWithTooltip-BUOE8hWx.js";import{t as ae}from"./BAIBoardItemTitle-BhA8ezcn.js";import{T as P,_t as oe,f as F,z as se}from"./icons-qWF6-uW3.js";import{r as ce,t as le}from"./i18n-tvR15jpE.js";import{t as ue}from"./BAITabCountBadge-DMB0JUQj.js";import{t as de}from"./relay-B3Lw2zIC.js";import{n as fe,t as pe}from"./BAIPropertyFilter-CN2eWAxX.js";import{t as me}from"./ResourceStatistics-DeZ0Gy81.js";import{t as he}from"./BAIAlertIconWithTooltip-B1usR19m.js";import{t as ge}from"./DropdownMenu-Dca4A1Q2.js";import{t as I}from"./BAIFetchKeyButton-BT_mMz98.js";import{t as _e}from"./BAISelectionLabel-CIgUxYUQ.js";import{t as ve}from"./TerminateSessionModal-SPPEg8bd.js";import{i as L,n as R,o as ye,r as be,t as z}from"./TotalResourceWithinResourceGroup-Cnb7qxjN.js";import{t as xe}from"./SessionResourceGrid-X1qXkUEK.js";import{t as Se}from"./BAIResourceUnitGridSkeleton-CFZJ6RQx.js";import{n as Ce,t as we}from"./BAISegmentedControlItem-DTbPH-_x.js";import"./app-shim-BJJUl0LT.js";import{f as Te,k as Ee,p as B}from"./DefaultProviders-B9kjq-ae.js";import{D as De,k as V,w as Oe}from"./index-Ddeuh2Hd.js";import{t as ke}from"./Grid-CvKNDSnm.js";import{t as Ae}from"./GridSpan-6A0noBWy.js";import{t as je}from"./AutoUpdateFetchKeyButton-BForqOFW.js";import{t as Me}from"./BAITabs-Bmr3XNHi.js";import{n as Ne}from"./reactPaginationQueryOptions-Dd9V6P1a.js";import{t as Pe}from"./WebUILink-D5cfbs68.js";import{n as Fe,t as Ie}from"./SessionNodes-DdDbYVAa.js";import{t as Le}from"./useCSVExport-Df7Mbz_1.js";import{t as Re}from"./WebMCPSessionListTools-BZLtCc6C.js";var ze=n(),Be=(function(){var e={defaultValue:null,kind:`LocalArgument`,name:`allFilter`},t={defaultValue:null,kind:`LocalArgument`,name:`batchFilter`},n={defaultValue:null,kind:`LocalArgument`,name:`filter`},r={defaultValue:20,kind:`LocalArgument`,name:`first`},i={defaultValue:null,kind:`LocalArgument`,name:`inferenceFilter`},a={defaultValue:null,kind:`LocalArgument`,name:`interactiveFilter`},o={defaultValue:0,kind:`LocalArgument`,name:`offset`},s={defaultValue:null,kind:`LocalArgument`,name:`order`},c={defaultValue:null,kind:`LocalArgument`,name:`scopeId`},l={defaultValue:null,kind:`LocalArgument`,name:`systemFilter`},u={kind:`Variable`,name:`scope_id`,variableName:`scopeId`},d=[{kind:`Variable`,name:`filter`,variableName:`filter`},{kind:`Variable`,name:`first`,variableName:`first`},{kind:`Variable`,name:`offset`,variableName:`offset`},{kind:`Variable`,name:`order`,variableName:`order`},u],f={alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},p={alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null},m={alias:null,args:null,kind:`ScalarField`,name:`count`,storageKey:null},h={kind:`Literal`,name:`first`,value:0},g={kind:`Literal`,name:`offset`,value:0},_=[m],v={alias:`all`,args:[{kind:`Variable`,name:`filter`,variableName:`allFilter`},h,g,u],concreteType:`ComputeSessionConnection`,kind:`LinkedField`,name:`compute_session_nodes`,plural:!1,selections:_,storageKey:null},y={alias:`interactive`,args:[{kind:`Variable`,name:`filter`,variableName:`interactiveFilter`},h,g,u],concreteType:`ComputeSessionConnection`,kind:`LinkedField`,name:`compute_session_nodes`,plural:!1,selections:_,storageKey:null},b={alias:`inference`,args:[{kind:`Variable`,name:`filter`,variableName:`inferenceFilter`},h,g,u],concreteType:`ComputeSessionConnection`,kind:`LinkedField`,name:`compute_session_nodes`,plural:!1,selections:_,storageKey:null},x={alias:`batch`,args:[{kind:`Variable`,name:`filter`,variableName:`batchFilter`},h,g,u],concreteType:`ComputeSessionConnection`,kind:`LinkedField`,name:`compute_session_nodes`,plural:!1,selections:_,storageKey:null},S={alias:`system`,args:[{kind:`Variable`,name:`filter`,variableName:`systemFilter`},h,g,u],concreteType:`ComputeSessionConnection`,kind:`LinkedField`,name:`compute_session_nodes`,plural:!1,selections:_,storageKey:null},C={alias:null,args:null,kind:`ScalarField`,name:`row_id`,storageKey:null},w={alias:null,args:null,kind:`ScalarField`,name:`status`,storageKey:null},ee={alias:null,args:null,kind:`ScalarField`,name:`status_info`,storageKey:null},T=[{alias:null,args:null,kind:`ScalarField`,name:`key`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`value`,storageKey:null}],E={alias:null,args:null,kind:`ScalarField`,name:`tag`,storageKey:null},D=[{alias:null,args:null,concreteType:`ComputeSessionEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`ComputeSessionNode`,kind:`LinkedField`,name:`node`,plural:!1,selections:[f,C,p,w],storageKey:null}],storageKey:null},m];return{fragment:{argumentDefinitions:[e,t,n,r,i,a,o,s,c,l],kind:`Fragment`,metadata:null,name:`ComputeSessionListPageQuery`,selections:[{kind:`CatchField`,field:{alias:`computeSessionNodeResult`,args:d,concreteType:`ComputeSessionConnection`,kind:`LinkedField`,name:`compute_session_nodes`,plural:!1,selections:[{kind:`RequiredField`,field:{alias:null,args:null,concreteType:`ComputeSessionEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{kind:`RequiredField`,field:{alias:null,args:null,concreteType:`ComputeSessionNode`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{kind:`RequiredField`,field:f,action:`THROW`},{kind:`RequiredField`,field:p,action:`THROW`},{args:null,kind:`FragmentSpread`,name:`SessionNodesFragment`},{args:null,kind:`FragmentSpread`,name:`TerminateSessionModalFragment`},{args:null,kind:`FragmentSpread`,name:`WebMCPSessionListToolsFragment`}],storageKey:null},action:`THROW`}],storageKey:null},action:`THROW`},m],storageKey:null},to:`RESULT`},v,y,b,x,S],type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[c,r,o,n,s,e,a,i,t,l],kind:`Operation`,name:`ComputeSessionListPageQuery`,selections:[{alias:`computeSessionNodeResult`,args:d,concreteType:`ComputeSessionConnection`,kind:`LinkedField`,name:`compute_session_nodes`,plural:!1,selections:[{alias:null,args:null,concreteType:`ComputeSessionEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`ComputeSessionNode`,kind:`LinkedField`,name:`node`,plural:!1,selections:[f,p,C,w,{alias:null,args:null,kind:`ScalarField`,name:`type`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`service_ports`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`user_id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`agent_ids`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`priority`,storageKey:null},ee,{alias:null,args:null,kind:`ScalarField`,name:`queue_position`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_size`,storageKey:null},{alias:null,args:null,concreteType:`KernelConnection`,kind:`LinkedField`,name:`kernel_nodes`,plural:!1,selections:[{alias:null,args:null,concreteType:`KernelEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`KernelNode`,kind:`LinkedField`,name:`node`,plural:!1,selections:[f,w,{alias:null,args:null,kind:`ScalarField`,name:`live_stat`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_role`,storageKey:null},{alias:null,args:null,concreteType:`ImageNode`,kind:`LinkedField`,name:`image`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`base_image_name`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`version`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`architecture`,storageKey:null},{alias:null,args:null,concreteType:`KVPair`,kind:`LinkedField`,name:`tags`,plural:!0,selections:T,storageKey:null},{alias:null,args:null,concreteType:`KVPair`,kind:`LinkedField`,name:`labels`,plural:!0,selections:T,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`registry`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`namespace`,storageKey:null},E,f],storageKey:null},C,{alias:null,args:null,kind:`ScalarField`,name:`cluster_hostname`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_idx`,storageKey:null},ee,{alias:null,args:null,kind:`ScalarField`,name:`agent_id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`container_id`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`created_at`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`starts_at`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`terminated_at`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`occupied_slots`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`requested_slots`,storageKey:null},E,{alias:null,args:null,kind:`ScalarField`,name:`idle_checks`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`project_id`,storageKey:null},{alias:null,args:null,concreteType:`UserNode`,kind:`LinkedField`,name:`owner`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`email`,storageKey:null},f],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`resource_opts`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`vfolder_mounts`,storageKey:null},{alias:null,args:null,concreteType:`VirtualFolderConnection`,kind:`LinkedField`,name:`vfolder_nodes`,plural:!1,selections:[{alias:null,args:null,concreteType:`VirtualFolderEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`VirtualFolderNode`,kind:`LinkedField`,name:`node`,plural:!1,selections:[C,p,f],storageKey:null}],storageKey:null},m],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`scaling_group`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`startup_command`,storageKey:null},{alias:null,args:null,concreteType:`ComputeSessionConnection`,kind:`LinkedField`,name:`dependees`,plural:!1,selections:D,storageKey:null},{alias:null,args:null,concreteType:`ComputeSessionConnection`,kind:`LinkedField`,name:`dependents`,plural:!1,selections:D,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`access_key`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`commit_status`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_mode`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`result`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`domain_name`,storageKey:null}],storageKey:null}],storageKey:null},m],storageKey:null},v,y,b,x,S]},params:{cacheID:`78d35ebedf775ae8bbaf660502996823`,id:null,metadata:{},name:`ComputeSessionListPageQuery`,operationKind:`query`,text:`query ComputeSessionListPageQuery(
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
`}}})();Be.hash=`5d4a9570f9cde2c3c09d6020b01a1550`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var H=e(t(),1),U=r(),Ve=({title:e,description:t,icon:n,buttonText:r,onClick:i,to:a,themeColor:o,type:s=`default`,style:c})=>{let{token:l}=N(),u=(0,H.useRef)(null),d=o??l(`--color-accent`),f=`rgba(${parseInt(d.slice(1,3),16)}, ${parseInt(d.slice(3,5),16)}, ${parseInt(d.slice(5,7),16)}, 0.15)`,m=(0,U.jsx)(A,{variant:`primary`,size:`lg`,width:`100%`,onClick:i,label:r});return(0,U.jsxs)(p,{ref:u,align:`center`,justify:`between`,direction:`column`,style:{height:328,textAlign:`center`,overflowY:`auto`,...c},children:[(0,U.jsxs)(p,{direction:`column`,gap:s==="default"?`sm`:`xxs`,style:{overflow:`hidden`,padding:l(`--spacing-5`),paddingBottom:0},children:[(0,U.jsx)(p,{align:`center`,justify:`center`,style:{borderRadius:25,width:50,height:50,fontSize:l(`--font-size-2xl`),color:d,backgroundColor:f},children:n}),(0,U.jsx)(p,{style:{minHeight:60},children:typeof e==`string`?(0,U.jsx)(D,{type:`large`,size:`xl`,weight:`semibold`,style:{color:d},children:e}):e}),(0,U.jsx)(D,{type:`supporting`,children:t})]}),(0,U.jsxs)(p,{direction:`column`,align:`stretch`,style:{width:`100%`,position:`sticky`,bottom:0,backgroundColor:s==="default"?l(`--color-background-surface`):void 0,padding:s==="default"?l(`--spacing-5`):void 0,paddingTop:0},children:[t&&(0,U.jsx)(j,{style:{marginBottom:l(`--spacing-5`)}}),a?(0,U.jsx)(Pe,{to:a,children:m}):m]})]})},He=(function(){var e={defaultValue:null,kind:`LocalArgument`,name:`isSuperAdmin`},t={defaultValue:null,kind:`LocalArgument`,name:`resourceGroup`},n={kind:`Literal`,name:`limit`,value:100},r={kind:`Literal`,name:`offset`,value:0},i={alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null};return{fragment:{argumentDefinitions:[e,t],kind:`Fragment`,metadata:null,name:`ConfigurableResourceCardQuery`,selections:[{args:[{kind:`Variable`,name:`isSuperAdmin`,variableName:`isSuperAdmin`},{kind:`Variable`,name:`resourceGroup`,variableName:`resourceGroup`}],kind:`FragmentSpread`,name:`TotalResourceWithinResourceGroupFragment`}],type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[t,e],kind:`Operation`,name:`ConfigurableResourceCardQuery`,selections:[{condition:`isSuperAdmin`,kind:`Condition`,passingValue:!1,selections:[{alias:null,args:[{kind:`Literal`,name:`filter`,value:`schedulable == true`},n,r,{kind:`Variable`,name:`scaling_group`,variableName:`resourceGroup`},{kind:`Literal`,name:`status`,value:`ALIVE`}],concreteType:`AgentSummaryList`,kind:`LinkedField`,name:`agent_summary_list`,plural:!1,selections:[{alias:null,args:null,concreteType:`AgentSummary`,kind:`LinkedField`,name:`items`,plural:!0,selections:[i,{alias:null,args:null,kind:`ScalarField`,name:`status`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`available_slots`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`occupied_slots`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`scaling_group`,storageKey:null}],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`total_count`,storageKey:null}],storageKey:null}]},{condition:`isSuperAdmin`,kind:`Condition`,passingValue:!0,selections:[{alias:null,args:[{fields:[{fields:[{kind:`Variable`,name:`equals`,variableName:`resourceGroup`}],kind:`ObjectValue`,name:`scalingGroup`},{kind:`Literal`,name:`schedulable`,value:!0},{kind:`Literal`,name:`status`,value:{equals:`ALIVE`}}],kind:`ObjectValue`,name:`filter`},n,r,{kind:`Literal`,name:`orderBy`,value:[{field:`ID`}]}],concreteType:`AgentV2Connection`,kind:`LinkedField`,name:`agentsV2`,plural:!1,selections:[{alias:null,args:null,concreteType:`AgentV2Edge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`AgentV2`,kind:`LinkedField`,name:`node`,plural:!1,selections:[i,{alias:null,args:null,concreteType:`AgentResource`,kind:`LinkedField`,name:`resourceInfo`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`capacity`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`used`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`count`,storageKey:null}],storageKey:null}]}]},params:{cacheID:`9288f0e2f38eb0bf964607a4967b47f7`,id:null,metadata:{},name:`ConfigurableResourceCardQuery`,operationKind:`query`,text:`query ConfigurableResourceCardQuery(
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
`}}})();He.hash=`e697e42e373a207a6b6154dde2abf900`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var W=e=>{"use memo";let t=(0,ze.c)(33),{fetchKey:n,refetching:r,hideRefreshButton:i,extra:a,...o}=e,{t:s}=le(),{token:c}=N(),l=ne(),u=De(),d=V(),[m,h]=ee(),[g,_]=(0,H.useTransition)(),v=E(o,[`style`]),y;t[0]===s?y=t[1]:(y=s(`webui.menu.MyResourcesInResourceGroup`),t[0]=s,t[1]=y);let b;t[2]===y?b=t[3]:(b=(0,U.jsx)(O,{level:5,children:y}),t[2]=y,t[3]=b);let x,S;t[4]===Symbol.for(`react.memo_cache_sentinel`)?(x=(0,U.jsx)(ie,{icon:(0,U.jsx)(T,{size:`1em`}),content:(0,U.jsx)(ce,{i18nKey:`webui.menu.MyResourcesInResourceGroupDescription`})}),S=(0,U.jsx)(be,{}),t[4]=x,t[5]=S):(x=t[4],S=t[5]);let C;t[6]===b?C=t[7]:(C=(0,U.jsxs)(p,{gap:`xs`,wrap:`wrap`,align:`center`,children:[b,x,S]}),t[6]=b,t[7]=C);let w=g||r,D;t[8]!==_||t[9]!==h?(D=()=>{_(()=>{h()})},t[8]=_,t[9]=h,t[10]=D):D=t[10];let k;t[11]!==i||t[12]!==w||t[13]!==D?(k=(0,U.jsx)(I,{hidden:i,size:`small`,loading:w,value:``,onChange:D,variant:`link`,color:`default`}),t[11]=i,t[12]=w,t[13]=D,t[14]=k):k=t[14];let A;t[15]!==a||t[16]!==k?(A=(0,U.jsxs)(p,{gap:`xs`,children:[k,a]}),t[15]=a,t[16]=k,t[17]=A):A=t[17];let te;t[18]!==A||t[19]!==C?(te=(0,U.jsx)(ae,{title:C,extra:A}),t[18]=A,t[19]=C,t[20]=te):te=t[20];let j;t[21]===Symbol.for(`react.memo_cache_sentinel`)?(j={flex:1},t[21]=j):j=t[21];let M;t[22]!==u.id||t[23]!==d||t[24]!==n||t[25]!==m?(M=[n,m,u.id,d],t[22]=u.id,t[23]=d,t[24]=n,t[25]=m,t[26]=M):M=t[26];let P;t[27]===Symbol.for(`react.memo_cache_sentinel`)?(P=(0,U.jsx)(f,{}),t[27]=P):P=t[27];let oe=`${n}${m}`,F;t[28]===oe?F=t[29]:(F=(0,U.jsx)(H.Suspense,{fallback:P,children:(0,U.jsx)(Ue,{fetchKey:oe})}),t[28]=oe,t[29]=F);let se;return t[30]!==M||t[31]!==F?(se=(0,U.jsx)(p,{direction:`column`,align:`stretch`,justify:`center`,style:j,children:(0,U.jsx)(re,{resetKeys:M,fallbackRender:We,children:F})}),t[30]=M,t[31]=F,t[32]=se):se=t[32],(0,U.jsxs)(p,{direction:`column`,align:`stretch`,style:{...l?{}:{paddingBlock:c(`--spacing-4`),paddingInline:c(`--spacing-8`),flex:1,rowGap:c(`--spacing-4`)},...o.style},...v,children:[te,se]})},G={cpu:null,memory:null,accelerators:[]},Ue=e=>{"use memo";let t=(0,ze.c)(5),{fetchKey:n}=e,r=De(),i=V();if(!r.id)throw Error(`Project id is required for MyResourceWithinResourceGroup`);if(!i){let e;return t[0]===Symbol.for(`react.memo_cache_sentinel`)?(e=(0,U.jsx)(me,{resourceData:G,displayType:`used`,progressMode:`normal`}),t[0]=e):e=t[0],e}let a;return t[1]!==r.id||t[2]!==i||t[3]!==n?(a=(0,U.jsx)(ye,{projectId:r.id,resourceGroupName:i,fetchKey:n}),t[1]=r.id,t[2]=i,t[3]=n,t[4]=a):a=t[4],a};function We(){return(0,U.jsx)(me,{resourceData:G,displayType:`used`,progressMode:`normal`})}
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var Ge=de(),Ke=({fetchKey:e,...t})=>{let{token:n}=N(),{t:r}=le(),[i,a]=Ee(`resource_panel_type`),o=B(),s=R(),c=V(),l=i??`MyResource`,u=(0,Ge.useLazyLoadQuery)(He,{resourceGroup:c||`default`,isSuperAdmin:v(o,`superadmin`)},{fetchPolicy:s&&l===`TotalResourceWithinResourceGroup`?`network-only`:`store-only`,fetchKey:e}),d=y([{label:r(`webui.menu.MyResources`),value:`MyResource`},{label:r(`webui.menu.MyResourcesInResourceGroup`),value:`MyResourceWithinResourceGroup`},s&&{label:r(`webui.menu.TotalResourcesInResourceGroup`),value:`TotalResourceWithinResourceGroup`}]);(0,H.useEffect)(()=>{!s&&l===`TotalResourceWithinResourceGroup`&&a(`MyResource`)},[]);let p=[{type:`section`,title:r(`session.PanelSettings`),items:_(d,e=>({label:e.label,onClick:()=>a(e.value),endContent:e.value===l?(0,U.jsx)(M,{size:`1em`,"aria-hidden":!0}):void 0}))}],m=(0,U.jsx)(ge,{button:{label:r(`session.PanelSettings`),icon:(0,U.jsx)(P,{size:`1em`}),isIconOnly:!0,variant:`ghost`},hasChevron:!1,alignment:`end`,items:p}),h=()=>{let n={fetchKey:e,style:{border:`none`,...t.style},extra:m,...E(t,[`style`,`title`])};switch(l){case`TotalResourceWithinResourceGroup`:return s&&(0,U.jsx)(z,{...n,queryRef:u});case`MyResourceWithinResourceGroup`:return(0,U.jsx)(W,{...n});default:return(0,U.jsx)(L,{...n})}};return(0,U.jsx)(w,{padding:0,className:`session-resource-card`,...E(t,[`style`]),style:{...t.style},children:(0,U.jsx)(H.Suspense,{fallback:(0,U.jsx)(f,{style:{padding:`0px ${n(`--spacing-5`)}`}}),children:h()})})},qe=[`all`,`interactive`,`batch`,`inference`,`system`],Je=200,Ye=`status != "TERMINATED" & status != "CANCELLED"`,Xe={actionCardTitle:{ks0D6T:`webui2aouup`,$$css:!0}},Ze=()=>{"use memo";
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
let e=(0,ze.c)(204),t=De(),[n]=Te(),{t:r}=le(),{message:f}=x.useApp(),{logger:v}=g(),y=c(),T=Oe(),O=s(),j;e[0]===Symbol.for(`react.memo_cache_sentinel`)?(j=[],e[0]=j):j=e[0];let[M,N]=(0,H.useState)(j),[ne,ie]=(0,H.useState)(!1),[ae,P]=Ee(`table_column_overrides.ComputeSessionListPage`),ce;e[1]===Symbol.for(`react.memo_cache_sentinel`)?(ce={scope:`my`},e[1]=ce):ce=e[1];let{supportedFields:de,exportCSV:me}=Le(`sessions`,ce),ge;e[2]===Symbol.for(`react.memo_cache_sentinel`)?(ge={current:1,pageSize:10},e[2]=ge):ge=e[2];let{baiPaginationOption:I,tablePaginationOption:L,setTablePaginationOption:R}=Ne(ge),ye,be;e[3]===Symbol.for(`react.memo_cache_sentinel`)?(ye={order:o(Fe),filter:a.withDefault(``),type:o(qe).withDefault(`all`),statusCategory:o([`running`,`finished`]).withDefault(`running`),view:o([`table`,`grid`]).withDefault(`table`)},be={history:`replace`},e[3]=ye,e[4]=be):(ye=e[3],be=e[4]);let[z,B]=i(ye,be),[V]=Ee(`experimental_session_resource_grid`),Pe=V?z.view:`table`,He=z.type,W;e[5]===z?W=e[6]:(W=E(z,[`view`]),e[5]=z,e[6]=W);let G;e[7]!==W||e[8]!==L?(G={queryParams:W,tablePaginationOption:L},e[7]=W,e[8]=L,e[9]=G):G=e[9];let Ue;e[10]!==z.type||e[11]!==G?(Ue={[He]:G},e[10]=z.type,e[11]=G,e[12]=Ue):Ue=e[12];let We=(0,H.useRef)(Ue),Ze,tt;e[13]!==z||e[14]!==L?(tt=()=>{We.current[z.type]={queryParams:E(z,[`view`]),tablePaginationOption:L}},Ze=[z,L],e[13]=z,e[14]=L,e[15]=Ze,e[16]=tt):(Ze=e[15],tt=e[16]),(0,H.useEffect)(tt,Ze);let nt=z.type===`all`||z.type===void 0?void 0:`type == "${z.type}"`,rt=z.statusCategory===`running`||z.statusCategory===void 0?Ye:`status == "TERMINATED" | status == "CANCELLED"`,it=Qe,[at,ot]=ee(),K=`user_id == "${n.uuid}"`,st=`project:${t.id}`,ct=I.offset,lt=I.first,ut;e[17]!==K||e[18]!==z.filter||e[19]!==rt||e[20]!==nt?(ut=fe([rt,z.filter,nt,K]),e[17]=K,e[18]=z.filter,e[19]=rt,e[20]=nt,e[21]=ut):ut=e[21];let dt=z.order||`-created_at`,ft;e[22]===K?ft=e[23]:(ft=fe([Ye,K]),e[22]=K,e[23]=ft);let pt;e[24]===K?pt=e[25]:(pt=fe([Ye,`type == "interactive"`,K]),e[24]=K,e[25]=pt);let mt;e[26]===K?mt=e[27]:(mt=fe([Ye,`type == "inference"`,K]),e[26]=K,e[27]=mt);let ht;e[28]===K?ht=e[29]:(ht=fe([Ye,`type == "batch"`,K]),e[28]=K,e[29]=ht);let gt;e[30]===K?gt=e[31]:(gt=fe([Ye,`type == "system"`,K]),e[30]=K,e[31]=gt);let _t;e[32]!==I.first||e[33]!==I.offset||e[34]!==st||e[35]!==ut||e[36]!==dt||e[37]!==ft||e[38]!==pt||e[39]!==mt||e[40]!==ht||e[41]!==gt?(_t={scopeId:st,offset:ct,first:lt,filter:ut,order:dt,allFilter:ft,interactiveFilter:pt,inferenceFilter:mt,batchFilter:ht,systemFilter:gt},e[32]=I.first,e[33]=I.offset,e[34]=st,e[35]=ut,e[36]=dt,e[37]=ft,e[38]=pt,e[39]=mt,e[40]=ht,e[41]=gt,e[42]=_t):_t=e[42];let q=_t,vt=(0,H.useDeferredValue)(q),J=(0,H.useDeferredValue)(at),yt=J===`first`?`store-and-network`:`network-only`,bt;e[43]!==J||e[44]!==yt?(bt={fetchPolicy:yt,fetchKey:J},e[43]=J,e[44]=yt,e[45]=bt):bt=e[45];let xt=(0,Ge.useLazyLoadQuery)(Be,vt,bt),Y,X;e[46]===xt?(Y=e[47],X=e[48]):({computeSessionNodeResult:Y,...X}=xt,e[46]=xt,e[47]=Y,e[48]=X);let Z=Y.ok?Y.value:null,St;e[49]===(Z==null?void 0:Z.edges)?St=e[50]:(St=S(Z==null?void 0:Z.edges.map($e)),e[49]=Z==null?void 0:Z.edges,e[50]=St);let Ct=St,{lg:wt,xl:Tt}=d(),Et;e[51]!==T||e[52]!==wt||e[53]!==r||e[54]!==Tt?(Et=wt&&(0,U.jsx)(Ae,{columns:Tt?4:8,children:(0,U.jsx)(w,{style:{width:`100%`,height:`100%`},children:(0,U.jsx)(Ve,{title:(0,U.jsx)(D,{xstyle:Xe.actionCardTitle,children:r(`start.CreateASession`)}),buttonText:r(`start.button.StartSession`),icon:(0,U.jsx)(m,{}),type:`simple`,to:T(`session/start`),style:{height:`100%`}})})}),e[51]=T,e[52]=wt,e[53]=r,e[54]=Tt,e[55]=Et):Et=e[55];let Dt=wt?Tt?20:16:24,Ot;e[56]===r?Ot=e[57]:(Ot=()=>(0,U.jsx)(w,{style:{width:`100%`},status:`error`,extra:(0,U.jsx)(he,{title:r(`error.UnexpectedError`)})}),e[56]=r,e[57]=Ot);let kt;e[58]===Symbol.for(`react.memo_cache_sentinel`)?(kt=(0,U.jsx)(w,{style:{width:`100%`},loading:!0}),e[58]=kt):kt=e[58];let At=wt?Je:void 0,jt;e[59]===At?jt=e[60]:(jt={width:`100%`,height:`100%`,minHeight:At},e[59]=At,e[60]=jt);let Mt;e[61]!==J||e[62]!==jt?(Mt=(0,U.jsx)(H.Suspense,{fallback:kt,children:(0,U.jsx)(Ke,{style:jt,fetchKey:J})}),e[61]=J,e[62]=jt,e[63]=Mt):Mt=e[63];let Nt;e[64]!==Ot||e[65]!==Mt?(Nt=(0,U.jsx)(re,{fallbackRender:Ot,children:Mt}),e[64]=Ot,e[65]=Mt,e[66]=Nt):Nt=e[66];let Pt;e[67]!==Dt||e[68]!==Nt?(Pt=(0,U.jsx)(Ae,{columns:Dt,children:Nt}),e[67]=Dt,e[68]=Nt,e[69]=Pt):Pt=e[69];let Ft;e[70]!==Et||e[71]!==Pt?(Ft=(0,U.jsxs)(ke,{columns:24,gap:4,children:[Et,Pt]}),e[70]=Et,e[71]=Pt,e[72]=Ft):Ft=e[72];let It;e[73]===r?It=e[74]:(It=r(`webui.menu.Sessions`),e[73]=r,e[74]=It);let Lt;e[75]===T?Lt=e[76]:(Lt=T(`session/start`),e[75]=T,e[76]=Lt);let Rt;e[77]===r?Rt=e[78]:(Rt=r(`start.button.StartSession`),e[77]=r,e[78]=Rt);let zt;e[79]===Rt?zt=e[80]:(zt=(0,U.jsx)(A,{variant:`primary`,label:Rt}),e[79]=Rt,e[80]=zt);let Bt;e[81]!==Lt||e[82]!==zt?(Bt=(0,U.jsx)(h,{to:Lt,children:zt}),e[81]=Lt,e[82]=zt,e[83]=Bt):Bt=e[83];let Vt;e[84]===Symbol.for(`react.memo_cache_sentinel`)?(Vt={header:{borderBottom:`none`},body:{paddingTop:0}},e[84]=Vt):Vt=e[84];let Ht=z.type,Ut;e[85]!==z.view||e[86]!==B||e[87]!==R?(Ut=e=>{let t=We.current[e]||{queryParams:{statusCategory:`running`}};B(null),B({...t.queryParams,type:e,view:z.view}),R(t.tablePaginationOption||{current:1}),N([])},e[85]=z.view,e[86]=B,e[87]=R,e[88]=Ut):Ut=e[88];let Wt;if(e[89]!==z.type||e[90]!==X||e[91]!==r){let t;e[93]!==z.type||e[94]!==X?(t=(e,t)=>{var n;return{key:t,label:e,endContent:(0,U.jsx)(ue,{count:(n=X[t])==null?void 0:n.count,selected:z.type===t})}},e[93]=z.type,e[94]=X,e[95]=t):t=e[95],Wt=_({all:r(`general.All`),interactive:r(`session.Interactive`),batch:r(`session.Batch`),inference:r(`session.Inference`),system:r(`session.System`)},t),e[89]=z.type,e[90]=X,e[91]=r,e[92]=Wt}else Wt=e[92];let Gt;e[96]!==z.type||e[97]!==Ut||e[98]!==Wt?(Gt=(0,U.jsx)(Me,{activeKey:Ht,onChange:Ut,items:Wt}),e[96]=z.type,e[97]=Ut,e[98]=Wt,e[99]=Gt):Gt=e[99];let Kt;e[100]===Symbol.for(`react.memo_cache_sentinel`)?(Kt={flexShrink:1},e[100]=Kt):Kt=e[100];let qt=z.statusCategory,Jt;e[101]!==B||e[102]!==R?(Jt=e=>{B({statusCategory:e}),R({current:1}),N([])},e[101]=B,e[102]=R,e[103]=Jt):Jt=e[103];let Yt;e[104]===r?Yt=e[105]:(Yt=r(`session.Running`),e[104]=r,e[105]=Yt);let Xt;e[106]===Yt?Xt=e[107]:(Xt=(0,U.jsx)(we,{value:`running`,label:Yt}),e[106]=Yt,e[107]=Xt);let Zt;e[108]===r?Zt=e[109]:(Zt=r(`session.Finished`),e[108]=r,e[109]=Zt);let Qt;e[110]===Zt?Qt=e[111]:(Qt=(0,U.jsx)(we,{value:`finished`,label:Zt}),e[110]=Zt,e[111]=Qt);let $t;e[112]!==z.statusCategory||e[113]!==Jt||e[114]!==Xt||e[115]!==Qt?($t=(0,U.jsxs)(Ce,{value:qt,onChange:Jt,children:[Xt,Qt]}),e[112]=z.statusCategory,e[113]=Jt,e[114]=Xt,e[115]=Qt,e[116]=$t):$t=e[116];let en;e[117]===r?en=e[118]:(en=r(`session.SessionName`),e[117]=r,e[118]=en);let tn;e[119]===en?tn=e[120]:(tn={key:`name`,propertyLabel:en,type:`string`},e[119]=en,e[120]=tn);let nn;e[121]===r?nn=e[122]:(nn=r(`session.ResourceGroup`),e[121]=r,e[122]=nn);let rn;e[123]===nn?rn=e[124]:(rn={key:`scaling_group`,propertyLabel:nn,type:`string`},e[123]=nn,e[124]=rn);let an;e[125]===r?an=e[126]:(an=r(`session.Agent`),e[125]=r,e[126]=an);let on;e[127]===an?on=e[128]:(on={key:`agent_ids`,propertyLabel:an,type:`string`},e[127]=an,e[128]=on);let sn;e[129]!==tn||e[130]!==rn||e[131]!==on?(sn=[tn,rn,on],e[129]=tn,e[130]=rn,e[131]=on,e[132]=sn):sn=e[132];let cn=z.filter||void 0,ln;e[133]!==B||e[134]!==R?(ln=e=>{B({filter:e||``}),R({current:1}),N([])},e[133]=B,e[134]=R,e[135]=ln):ln=e[135];let Q;e[136]!==sn||e[137]!==cn||e[138]!==ln?(Q=(0,U.jsx)(pe,{filterProperties:sn,value:cn,onChange:ln}),e[136]=sn,e[137]=cn,e[138]=ln,e[139]=Q):Q=e[139];let un;e[140]!==$t||e[141]!==Q?(un=(0,U.jsxs)(p,{gap:`sm`,align:`start`,style:Kt,wrap:`wrap`,children:[$t,Q]}),e[140]=$t,e[141]=Q,e[142]=un):un=e[142];let dn;e[143]!==M.length||e[144]!==r?(dn=M.length>0&&(0,U.jsxs)(U.Fragment,{children:[(0,U.jsx)(_e,{count:M.length,onClearSelection:()=>N([])}),(0,U.jsx)(k,{label:r(`session.TerminateSession`),tooltip:r(`session.TerminateSession`),icon:(0,U.jsx)(se,{color:`var(--color-error)`}),onClick:()=>{ie(!0)}})]}),e[143]=M.length,e[144]=r,e[145]=dn):dn=e[145];let fn;e[146]!==V||e[147]!==z.view||e[148]!==B||e[149]!==r?(fn=V&&(0,U.jsxs)(Ce,{"aria-label":r(`session.resourceGrid.ViewMode`),value:z.view,onChange:e=>B({view:e}),children:[(0,U.jsx)(u,{content:r(`session.resourceGrid.TableView`),children:(0,U.jsx)(we,{value:`table`,label:r(`session.resourceGrid.TableView`),isLabelHidden:!0,icon:(0,U.jsx)(F,{size:`1em`})})}),(0,U.jsx)(u,{content:r(`session.resourceGrid.GridView`),children:(0,U.jsx)(we,{value:`grid`,label:r(`session.resourceGrid.GridView`),isLabelHidden:!0,icon:(0,U.jsx)(oe,{size:`1em`})})})]}),e[146]=V,e[147]=z.view,e[148]=B,e[149]=r,e[150]=fn):fn=e[150];let pn=vt!==q||J!==at,mn;e[151]===ot?mn=e[152]:(mn=e=>{ot(e)},e[151]=ot,e[152]=mn);let hn;e[153]!==at||e[154]!==pn||e[155]!==mn?(hn=(0,U.jsx)(je,{settingId:`session-list`,defaultAutoUpdateDelay:15e3,loading:pn,value:at,onChange:mn}),e[153]=at,e[154]=pn,e[155]=mn,e[156]=hn):hn=e[156];let gn;e[157]!==dn||e[158]!==fn||e[159]!==hn?(gn=(0,U.jsxs)(p,{gap:`xs`,children:[dn,fn,hn]}),e[157]=dn,e[158]=fn,e[159]=hn,e[160]=gn):gn=e[160];let _n;e[161]!==un||e[162]!==gn?(_n=(0,U.jsxs)(p,{justify:`between`,wrap:`wrap`,gap:`sm`,children:[un,gn]}),e[161]=un,e[162]=gn,e[163]=_n):_n=e[163];let vn;e[164]!==ae||e[165]!==Y.ok||e[166]!==(Z==null?void 0:Z.count)||e[167]!==t.id||e[168]!==n.email||e[169]!==J||e[170]!==vt||e[171]!==Pe||e[172]!==me||e[173]!==O||e[174]!==v||e[175]!==f||e[176]!==z||e[177]!==q||e[178]!==M||e[179]!==Ct||e[180]!==P||e[181]!==B||e[182]!==R||e[183]!==de||e[184]!==r||e[185]!==L||e[186]!==y?(vn=Pe===`grid`?(0,U.jsx)(H.Suspense,{fallback:(0,U.jsx)(Se,{}),children:(0,U.jsx)(xe,{filter:q.filter,order:q.order??void 0,projectId:t.id,fetchKey:J,onClickSession:e=>{let t=new URLSearchParams(O.search);t.set(`sessionDetail`,e),y({pathname:O.pathname,hash:O.hash,search:t.toString()})}})},`${q.filter??``}:${q.order??``}`):Y.ok?(0,U.jsxs)(U.Fragment,{children:[(0,U.jsx)(Re,{sessionsFrgmt:Ct,columnOverrides:ae,page:L.current,pageSize:L.pageSize,total:Z==null?void 0:Z.count,pending:vt!==q,viewParams:E(z,`view`)}),(0,U.jsx)(Ie,{order:z.order,onClickSessionName:e=>{let t=new URLSearchParams(O.search);t.set(`sessionDetail`,e.row_id),y({pathname:O.pathname,hash:O.hash,search:t.toString()},{state:{sessionDetailDrawerFrgmt:e,createdAt:new Date().toISOString()}})},loading:vt!==q,rowSelection:{type:`checkbox`,preserveSelectedRowKeys:!0,getCheckboxProps(e){return{disabled:it(e.status)}},onChange:e=>{l(e,Ct,N)},selectedRowKeys:_(M,et)},sessionsFrgmt:Ct,pagination:{pageSize:L.pageSize,current:L.current,total:(Z==null?void 0:Z.count)??0,onChange:(e,t)=>{C(e)&&C(t)&&R({current:e,pageSize:t})}},onChangeOrder:e=>{B({order:e})},tableSettings:{columnOverrides:ae,onColumnOverridesChange:P},exportSettings:b(de)?void 0:{supportedFields:de,onExport:async e=>{let t={};t.status=z.statusCategory===`finished`?[`TERMINATED`,`CANCELLED`]:[`PENDING`,`SCHEDULED`,`PREPARING`,`PREPARED`,`CREATING`,`PULLING`,`RESTARTING`,`RUNNING`,`TERMINATING`,`ERROR`],z.type&&z.type!==`all`&&(t.session_type=[z.type]),n.email&&(t.user={email:{equals:n.email}}),await me(e,t).catch(e=>{f.error(r(`general.ErrorOccurred`)),v.error(e)})}}})]}):(0,U.jsx)(te,{role:`alert`,status:`error`,title:r(`error.FailedToLoadTableData`)}),e[164]=ae,e[165]=Y.ok,e[166]=Z==null?void 0:Z.count,e[167]=t.id,e[168]=n.email,e[169]=J,e[170]=vt,e[171]=Pe,e[172]=me,e[173]=O,e[174]=v,e[175]=f,e[176]=z,e[177]=q,e[178]=M,e[179]=Ct,e[180]=P,e[181]=B,e[182]=R,e[183]=de,e[184]=r,e[185]=L,e[186]=y,e[187]=vn):vn=e[187];let yn;e[188]!==_n||e[189]!==vn?(yn=(0,U.jsxs)(p,{direction:`column`,align:`stretch`,gap:`sm`,children:[_n,vn]}),e[188]=_n,e[189]=vn,e[190]=yn):yn=e[190];let $;e[191]!==It||e[192]!==Bt||e[193]!==Gt||e[194]!==yn?($=(0,U.jsxs)(w,{variant:`borderless`,title:It,extra:Bt,styles:Vt,children:[Gt,yn]}),e[191]=It,e[192]=Bt,e[193]=Gt,e[194]=yn,e[195]=$):$=e[195];let bn;e[196]===Symbol.for(`react.memo_cache_sentinel`)?(bn=e=>{ie(!1),e&&N([])},e[196]=bn):bn=e[196];let xn;e[197]!==ne||e[198]!==M?(xn=(0,U.jsx)(ve,{open:ne,sessionFrgmts:M,onRequestClose:bn}),e[197]=ne,e[198]=M,e[199]=xn):xn=e[199];let Sn;return e[200]!==Ft||e[201]!==$||e[202]!==xn?(Sn=(0,U.jsxs)(p,{direction:`column`,align:`stretch`,gap:`md`,children:[Ft,$,xn]}),e[200]=Ft,e[201]=$,e[202]=xn,e[203]=Sn):Sn=e[203],Sn};function Qe(e){return e===`TERMINATED`||e===`CANCELLED`}function $e(e){return e==null?void 0:e.node}function et(e){return e.id}export{Ze as default};

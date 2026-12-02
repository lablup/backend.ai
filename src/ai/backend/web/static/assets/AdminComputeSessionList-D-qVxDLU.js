import{a as e}from"./rolldown-runtime-BWaJ3C7D.js";import{G as t,Ot as n,h as r,pr as i}from"./icons-Cm6SihIr.js";import{t as a}from"./compiler-runtime-B6mv2hSz.js";import{h as ee,j as o}from"./DefaultProviders-BjEaWL4q.js";import{G as te,ht as ne,y as s}from"./helper-CWEq2B-F.js";import{t as c}from"./jsx-runtime-BapUIyWk.js";import{$ as l,B as u,Dt as d,It as f,Kt as re,_t as ie,at as ae,tt as oe}from"./lodash-DTqlnsfv.js";/* empty css            */import{t as se}from"./app-shim-BUe1BTDg.js";import{t as p}from"./Tooltip-D19T2WA4.js";import{t as ce}from"./IconButton-BR_hRh5S.js";import{t as m}from"./BAIFlex-BfQDEWcp.js";import{t as le}from"./useTranslation-CYXq39wS.js";import{t as ue}from"./BAITabCountBadge-DW8iSZj_.js";import{r as de}from"./hooks-Bw9Y422o.js";import{t as h}from"./react-relay-B0k9xlR3.js";import{n as fe}from"./useBAILogger-BIImp-Rv.js";import{l as pe,u as me}from"./helper-C9nxObhH.js";import{n as he,t as ge}from"./BAIPropertyFilter-CUSV-zpY.js";import{t as _e}from"./Banner-4AaGLXUx.js";import{t as ve}from"./BAISelectionLabel-DWau-F_a.js";import{t as ye}from"./TerminateSessionModal-In--sK3r.js";import{c as be,s as xe,u as Se}from"./FolderExplorerOpener-BMrOM8wp.js";import{t as Ce}from"./SessionResourceGrid-JWCV-UQX.js";import{t as we}from"./BAIResourceUnitGridSkeleton-C-qbF7s5.js";import{t as Te}from"./BAIAdminProjectSelect--SYXpv80.js";import{Ft as Ee,It as De}from"./index-D9lMgafb.js";import{t as Oe}from"./AutoUpdateFetchKeyButton-C01KnxgK.js";import{t as ke}from"./BAITabs-B-4mE8aD.js";import{n as Ae}from"./reactPaginationQueryOptions-XzZ4vp-4.js";import{n as je,t as Me}from"./SessionNodes-DGQ80nyu.js";import{t as Ne}from"./useCSVExport-DkgPQ-gB.js";import{t as Pe}from"./WebMCPSessionListTools-DPvf7lKv.js";var Fe=a(),Ie=(function(){var e={defaultValue:null,kind:`LocalArgument`,name:`filter`},t={defaultValue:null,kind:`LocalArgument`,name:`filterForAllCount`},n={defaultValue:null,kind:`LocalArgument`,name:`filterForBatchCount`},r={defaultValue:null,kind:`LocalArgument`,name:`filterForInferenceCount`},i={defaultValue:null,kind:`LocalArgument`,name:`filterForInteractiveCount`},a={defaultValue:null,kind:`LocalArgument`,name:`filterForSystemCount`},ee={defaultValue:20,kind:`LocalArgument`,name:`first`},o={defaultValue:0,kind:`LocalArgument`,name:`offset`},te={defaultValue:null,kind:`LocalArgument`,name:`order`},ne=[{kind:`Variable`,name:`filter`,variableName:`filter`},{kind:`Variable`,name:`first`,variableName:`first`},{kind:`Variable`,name:`offset`,variableName:`offset`},{kind:`Variable`,name:`order`,variableName:`order`}],s={alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},c={alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null},l={alias:null,args:null,kind:`ScalarField`,name:`count`,storageKey:null},u={kind:`Literal`,name:`first`,value:0},d={kind:`Literal`,name:`offset`,value:0},f=[l],re={alias:`all`,args:[{kind:`Variable`,name:`filter`,variableName:`filterForAllCount`},u,d],concreteType:`ComputeSessionConnection`,kind:`LinkedField`,name:`compute_session_nodes`,plural:!1,selections:f,storageKey:null},ie={alias:`interactive`,args:[{kind:`Variable`,name:`filter`,variableName:`filterForInteractiveCount`},u,d],concreteType:`ComputeSessionConnection`,kind:`LinkedField`,name:`compute_session_nodes`,plural:!1,selections:f,storageKey:null},ae={alias:`inference`,args:[{kind:`Variable`,name:`filter`,variableName:`filterForInferenceCount`},u,d],concreteType:`ComputeSessionConnection`,kind:`LinkedField`,name:`compute_session_nodes`,plural:!1,selections:f,storageKey:null},oe={alias:`batch`,args:[{kind:`Variable`,name:`filter`,variableName:`filterForBatchCount`},u,d],concreteType:`ComputeSessionConnection`,kind:`LinkedField`,name:`compute_session_nodes`,plural:!1,selections:f,storageKey:null},se={alias:`system`,args:[{kind:`Variable`,name:`filter`,variableName:`filterForSystemCount`},u,d],concreteType:`ComputeSessionConnection`,kind:`LinkedField`,name:`compute_session_nodes`,plural:!1,selections:f,storageKey:null},p={alias:null,args:null,kind:`ScalarField`,name:`row_id`,storageKey:null},ce={alias:null,args:null,kind:`ScalarField`,name:`status`,storageKey:null},m={alias:null,args:null,kind:`ScalarField`,name:`status_info`,storageKey:null},le=[{alias:null,args:null,kind:`ScalarField`,name:`key`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`value`,storageKey:null}],ue={alias:null,args:null,kind:`ScalarField`,name:`tag`,storageKey:null},de=[{alias:null,args:null,concreteType:`ComputeSessionEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`ComputeSessionNode`,kind:`LinkedField`,name:`node`,plural:!1,selections:[s,p,c,ce],storageKey:null}],storageKey:null},l];return{fragment:{argumentDefinitions:[e,t,n,r,i,a,ee,o,te],kind:`Fragment`,metadata:null,name:`AdminComputeSessionListQuery`,selections:[{kind:`CatchField`,field:{alias:`computeSessionNodeResult`,args:ne,concreteType:`ComputeSessionConnection`,kind:`LinkedField`,name:`compute_session_nodes`,plural:!1,selections:[{kind:`RequiredField`,field:{alias:null,args:null,concreteType:`ComputeSessionEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{kind:`RequiredField`,field:{alias:null,args:null,concreteType:`ComputeSessionNode`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{kind:`RequiredField`,field:s,action:`THROW`},{kind:`RequiredField`,field:c,action:`THROW`},{args:null,kind:`FragmentSpread`,name:`SessionNodesFragment`},{args:null,kind:`FragmentSpread`,name:`TerminateSessionModalFragment`},{args:null,kind:`FragmentSpread`,name:`WebMCPSessionListToolsFragment`}],storageKey:null},action:`THROW`}],storageKey:null},action:`THROW`},l],storageKey:null},to:`RESULT`},re,ie,ae,oe,se],type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[ee,o,e,te,t,i,r,n,a],kind:`Operation`,name:`AdminComputeSessionListQuery`,selections:[{alias:`computeSessionNodeResult`,args:ne,concreteType:`ComputeSessionConnection`,kind:`LinkedField`,name:`compute_session_nodes`,plural:!1,selections:[{alias:null,args:null,concreteType:`ComputeSessionEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`ComputeSessionNode`,kind:`LinkedField`,name:`node`,plural:!1,selections:[s,c,p,ce,{alias:null,args:null,kind:`ScalarField`,name:`type`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`service_ports`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`user_id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`agent_ids`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`priority`,storageKey:null},m,{alias:null,args:null,kind:`ScalarField`,name:`queue_position`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_size`,storageKey:null},{alias:null,args:null,concreteType:`KernelConnection`,kind:`LinkedField`,name:`kernel_nodes`,plural:!1,selections:[{alias:null,args:null,concreteType:`KernelEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`KernelNode`,kind:`LinkedField`,name:`node`,plural:!1,selections:[s,ce,{alias:null,args:null,kind:`ScalarField`,name:`live_stat`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_role`,storageKey:null},{alias:null,args:null,concreteType:`ImageNode`,kind:`LinkedField`,name:`image`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`base_image_name`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`version`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`architecture`,storageKey:null},{alias:null,args:null,concreteType:`KVPair`,kind:`LinkedField`,name:`tags`,plural:!0,selections:le,storageKey:null},{alias:null,args:null,concreteType:`KVPair`,kind:`LinkedField`,name:`labels`,plural:!0,selections:le,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`registry`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`namespace`,storageKey:null},ue,s],storageKey:null},p,{alias:null,args:null,kind:`ScalarField`,name:`cluster_hostname`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_idx`,storageKey:null},m,{alias:null,args:null,kind:`ScalarField`,name:`agent_id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`container_id`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`created_at`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`starts_at`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`terminated_at`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`occupied_slots`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`requested_slots`,storageKey:null},ue,{alias:null,args:null,kind:`ScalarField`,name:`idle_checks`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`project_id`,storageKey:null},{alias:null,args:null,concreteType:`UserNode`,kind:`LinkedField`,name:`owner`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`email`,storageKey:null},s],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`resource_opts`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`vfolder_mounts`,storageKey:null},{alias:null,args:null,concreteType:`VirtualFolderConnection`,kind:`LinkedField`,name:`vfolder_nodes`,plural:!1,selections:[{alias:null,args:null,concreteType:`VirtualFolderEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`VirtualFolderNode`,kind:`LinkedField`,name:`node`,plural:!1,selections:[p,c,s],storageKey:null}],storageKey:null},l],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`scaling_group`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`startup_command`,storageKey:null},{alias:null,args:null,concreteType:`ComputeSessionConnection`,kind:`LinkedField`,name:`dependees`,plural:!1,selections:de,storageKey:null},{alias:null,args:null,concreteType:`ComputeSessionConnection`,kind:`LinkedField`,name:`dependents`,plural:!1,selections:de,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`access_key`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`commit_status`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_mode`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`result`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`domain_name`,storageKey:null}],storageKey:null}],storageKey:null},l],storageKey:null},re,ie,ae,oe,se]},params:{cacheID:`0a29b137a83496673f20303cb5af2de9`,id:null,metadata:{},name:`AdminComputeSessionListQuery`,operationKind:`query`,text:`query AdminComputeSessionListQuery(
  $first: Int = 20
  $offset: Int = 0
  $filter: String
  $order: String
  $filterForAllCount: String
  $filterForInteractiveCount: String
  $filterForInferenceCount: String
  $filterForBatchCount: String
  $filterForSystemCount: String
) {
  computeSessionNodeResult: compute_session_nodes(first: $first, offset: $offset, filter: $filter, order: $order) {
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
  all: compute_session_nodes(first: 0, offset: 0, filter: $filterForAllCount) {
    count
  }
  interactive: compute_session_nodes(first: 0, offset: 0, filter: $filterForInteractiveCount) {
    count
  }
  inference: compute_session_nodes(first: 0, offset: 0, filter: $filterForInferenceCount) {
    count
  }
  batch: compute_session_nodes(first: 0, offset: 0, filter: $filterForBatchCount) {
    count
  }
  system: compute_session_nodes(first: 0, offset: 0, filter: $filterForSystemCount) {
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
`}}})();Ie.hash=`13eef5f38421397678d5227ad5f9df3d`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.

Lifts a project condition out of the admin session filter for the grid's
legacy `compute_session_list` query, which has no `project_id` queryfilter
field but does take a `group_id` argument (FR-3571).
*/
var g=e=>{let t=[],n=0,r=!1,i=``;for(let a of e)a===`"`?r=!r:!r&&a===`(`?n+=1:!r&&a===`)`&&--n,a===`&`&&n===0&&!r?(t.push(i),i=``):i+=a;return t.push(i),t.map(e=>e.trim()).filter(Boolean)},_=e=>{let t=0,n=!1;for(let r of e)if(r===`"`)n=!n;else if(!n&&r===`(`)t+=1;else if(!n&&r===`)`)--t;else if(r===`|`&&t===0&&!n)return!0;return!1},v=/^\(*\s*project_id\s*(?:==|ilike)\s*"%?([^"%]+)%?"\s*\)*$/,Le=e=>{var t;let n={projectId:void 0,remainder:e||void 0};if(!e||_(e))return n;let r=g(e),i=r.filter(e=>v.test(e));if(i.length!==1)return n;let a=r.filter(e=>!v.test(e));return{projectId:(t=v.exec(i[0]))==null?void 0:t[1],remainder:a.join(`&`)||void 0}},Re={name:`name`,domain_name:`domain_name`,access_key:`access_key`},ze=/^\(*\s*([a-z_]+)\s*(==|!=|>=|<=|ilike|like)\s*(?:"([^"]*)"|([^\s")]+))\s*\)*$/,y=(e,t)=>{
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.

Translates the admin session list's queryfilter minilang string into the
`POST /export/sessions/csv` filter body, so the CSV narrows to the table's
own conditions wherever the export endpoint can express them (FR-3915).
Whatever it cannot express is dropped, leaving the CSV a superset — see
`buildSessionExportFilter` for the conditions that keeps.
*/
switch(e){case`==`:return{equals:t};case`!=`:return{not_equals:t};case`ilike`:case`like`:return/^%[^%]*%$/.test(t)?{i_contains:t.slice(1,-1)}:void 0;default:return}},Be=e=>{let t={};return!e||_(e)||d(g(e),e=>{let n=ze.exec(e);if(!n)return;let[,r,i,a,ee]=n,o=a??ee;if(l(o)||o===``)return;let te=Re[r];if(te){let e=y(i,o);e&&(t[te]=e)}else if(r===`scaling_group`){let e=y(i,o);e&&(t.scaling_group_name=e)}else if(r===`user_email`){let e=y(i,o);e&&(t.user={email:e})}else if(r===`created_at`||r===`terminated_at`){let e=i===`>=`?`after`:i===`<=`?`before`:void 0;if(!e)return;t[r]={...t[r],[e]:o}}}),t},b=e(i(),1),Ve=h(),x=c(),He=[`all`,`interactive`,`batch`,`inference`,`system`],S=`status != "TERMINATED" & status != "CANCELLED"`,Ue=[`UNDEFINED`,`SUCCESS`,`FAILURE`],We={all:S,interactive:`${S} & type == "interactive"`,inference:`${S} & type == "inference"`,batch:`${S} & type == "batch"`,system:`${S} & type == "system"`},Ge=()=>{"use memo";
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
let e=(0,Fe.c)(149),i=ee(),{t:a}=le(),{message:c}=se.useApp(),{logger:l}=fe(),d=te(),h=ne(),g;e[0]===Symbol.for(`react.memo_cache_sentinel`)?(g=[],e[0]=g):g=e[0];let[_,v]=(0,b.useState)(g),[Re,ze]=(0,b.useState)(!1),[y,Ge]=o(`table_column_overrides.AdminComputeSessionListPage`),[C]=o(`experimental_session_resource_grid`),{supportedFields:Xe,exportCSV:Ze}=Ne(`sessions`),Qe;e[1]===Symbol.for(`react.memo_cache_sentinel`)?(Qe={current:1,pageSize:10},e[1]=Qe):Qe=e[1];let{baiPaginationOption:w,tablePaginationOption:T,setTablePaginationOption:E}=Ae(Qe),$e,et;e[2]===Symbol.for(`react.memo_cache_sentinel`)?($e={order:be(je),filter:xe.withDefault(``),type:be(He).withDefault(`all`),statusCategory:be([`running`,`finished`]).withDefault(`running`),view:be([`table`,`grid`]).withDefault(`table`)},et={history:`replace`},e[2]=$e,e[3]=et):($e=e[2],et=e[3]);let[D,O]=Se($e,et),tt=D.type,k;e[4]===D?k=e[5]:(k=u(D,[`view`]),e[4]=D,e[5]=k);let A;e[6]!==k||e[7]!==T?(A={queryParams:k,tablePaginationOption:T},e[6]=k,e[7]=T,e[8]=A):A=e[8];let nt;e[9]!==D.type||e[10]!==A?(nt={[tt]:A},e[9]=D.type,e[10]=A,e[11]=nt):nt=e[11];let rt=(0,b.useRef)(nt),it,at;e[12]!==D||e[13]!==T?(it=()=>{rt.current[D.type]={queryParams:u(D,[`view`]),tablePaginationOption:T}},at=[D,T],e[12]=D,e[13]=T,e[14]=it,e[15]=at):(it=e[14],at=e[15]),(0,b.useEffect)(it,at);let j=D.type===`all`||D.type===void 0?void 0:`type == "${D.type}"`,M=D.statusCategory===`running`||D.statusCategory===void 0?S:`status == "TERMINATED" | status == "CANCELLED"`,ot=Ke,[st,ct]=de(),lt=w.offset,ut=w.first,N;e[16]!==D.filter||e[17]!==M||e[18]!==j?(N=he([M,D.filter,j]),e[16]=D.filter,e[17]=M,e[18]=j,e[19]=N):N=e[19];let dt=D.order||`-created_at`,ft;e[20]!==w.first||e[21]!==w.offset||e[22]!==N||e[23]!==dt?(ft={offset:lt,first:ut,filter:N,order:dt,filterForAllCount:We.all,filterForInteractiveCount:We.interactive,filterForInferenceCount:We.inference,filterForBatchCount:We.batch,filterForSystemCount:We.system},e[20]=w.first,e[21]=w.offset,e[22]=N,e[23]=dt,e[24]=ft):ft=e[24];let P=ft,F,pt;if(e[25]!==D.filter||e[26]!==M||e[27]!==j){let{projectId:t,remainder:n}=Le(D.filter??``);F=t,pt=he([M,n,j]),e[25]=D.filter,e[26]=M,e[27]=j,e[28]=F,e[29]=pt}else F=e[28],pt=e[29];let mt=pt,ht=(0,b.useDeferredValue)(P),I=(0,b.useDeferredValue)(st),gt=I===`first`?`store-and-network`:`network-only`,_t;e[30]!==I||e[31]!==gt?(_t={fetchPolicy:gt,fetchKey:I},e[30]=I,e[31]=gt,e[32]=_t):_t=e[32];let vt=(0,Ve.useLazyLoadQuery)(Ie,ht,_t),L,R;e[33]===vt?(L=e[34],R=e[35]):({computeSessionNodeResult:L,...R}=vt,e[33]=vt,e[34]=L,e[35]=R);let z=L.ok?L.value:null,yt;e[36]===(z==null?void 0:z.edges)?yt=e[37]:(yt=me(z==null?void 0:z.edges.map(qe)),e[36]=z==null?void 0:z.edges,e[37]=yt);let bt=yt,xt,St,Ct,wt,Tt,Et,Dt;e[38]===Symbol.for(`react.memo_cache_sentinel`)?(xt={hidden:!1},St={hidden:!1},Ct={hidden:!1},wt={hidden:!1},Tt={hidden:!1},Et={hidden:!1},Dt={hidden:!1},e[38]=xt,e[39]=St,e[40]=Ct,e[41]=wt,e[42]=Tt,e[43]=Et,e[44]=Dt):(xt=e[38],St=e[39],Ct=e[40],wt=e[41],Tt=e[42],Et=e[43],Dt=e[44]);let Ot;e[45]===D.statusCategory?Ot=e[46]:(Ot={sessionId:xt,environment:St,resourceGroup:Ct,type:wt,cluster_mode:Tt,created_at:Et,project_id:Dt,...D.statusCategory===`finished`?{terminated_at:{hidden:!1}}:{}},e[45]=D.statusCategory,e[46]=Ot);let kt=Ot,At=D.type,B;e[47]!==D.view||e[48]!==O||e[49]!==E?(B=e=>{let t=rt.current[e]||{queryParams:{statusCategory:`running`}};O(null),O({...t.queryParams,type:e,view:D.view}),E(t.tablePaginationOption||{current:1}),v([])},e[47]=D.view,e[48]=O,e[49]=E,e[50]=B):B=e[50];let V;if(e[51]!==D.type||e[52]!==R||e[53]!==a){let t;e[55]!==D.type||e[56]!==R?(t=(e,t)=>{var n;let r=((n=R[t])==null?void 0:n.count)??0;return{key:t,label:e,endContent:(0,x.jsx)(ue,{count:r,selected:D.type===t})}},e[55]=D.type,e[56]=R,e[57]=t):t=e[57],V=ie({all:a(`general.All`),interactive:a(`session.Interactive`),batch:a(`session.Batch`),inference:a(`session.Inference`),system:a(`session.System`)},t),e[51]=D.type,e[52]=R,e[53]=a,e[54]=V}else V=e[54];let H;e[58]!==D.type||e[59]!==B||e[60]!==V?(H=(0,x.jsx)(ke,{activeKey:At,onChange:B,items:V}),e[58]=D.type,e[59]=B,e[60]=V,e[61]=H):H=e[61];let jt;e[62]===Symbol.for(`react.memo_cache_sentinel`)?(jt={flexShrink:1},e[62]=jt):jt=e[62];let Mt=D.statusCategory,U;e[63]!==O||e[64]!==E?(U=e=>{O({statusCategory:e}),E({current:1}),v([])},e[63]=O,e[64]=E,e[65]=U):U=e[65];let W;e[66]===a?W=e[67]:(W=a(`session.Running`),e[66]=a,e[67]=W);let G;e[68]===W?G=e[69]:(G=(0,x.jsx)(Ee,{value:`running`,label:W}),e[68]=W,e[69]=G);let K;e[70]===a?K=e[71]:(K=a(`session.Finished`),e[70]=a,e[71]=K);let q;e[72]===K?q=e[73]:(q=(0,x.jsx)(Ee,{value:`finished`,label:K}),e[72]=K,e[73]=q);let J;e[74]!==D.statusCategory||e[75]!==U||e[76]!==G||e[77]!==q?(J=(0,x.jsxs)(De,{value:Mt,onChange:U,children:[G,q]}),e[74]=D.statusCategory,e[75]=U,e[76]=G,e[77]=q,e[78]=J):J=e[78];let Y;e[79]===a?Y=e[80]:(Y=pe([{key:`id`,propertyLabel:a(`session.SessionId`),type:`uuid`},{key:`project_id`,propertyLabel:a(`data.Project`),type:`string`,defaultOperator:`==`,renderInput:e=>{let{onAddCondition:t,value:n,isDisabled:r}=e;return(0,x.jsx)(Te,{label:a(`data.Project`),isLabelHidden:!0,value:n,isDisabled:r,onChange:(e,n)=>{var r;t(e,(r=f(n??[])[0])==null?void 0:r.label)}})}},{key:`name`,propertyLabel:a(`session.SessionName`),type:`string`},{key:`scaling_group`,propertyLabel:a(`session.ResourceGroup`),type:`string`},{key:`agent_ids`,propertyLabel:a(`session.Agent`),type:`string`},{key:`user_email`,propertyLabel:a(`session.launcher.OwnerEmail`),type:`string`},{key:`full_name`,propertyLabel:a(`credential.FullName`),type:`string`},{key:`group_name`,propertyLabel:a(`session.ProjectName`),type:`string`},{key:`access_key`,propertyLabel:a(`general.AccessKey`),type:`string`},{key:`images`,propertyLabel:a(`session.launcher.Environments`),type:`string`},{key:`status_info`,propertyLabel:a(`session.StatusInfo`),type:`string`},{key:`result`,propertyLabel:a(`session.Result`),type:`string`,strictSelection:!0,defaultOperator:`==`,options:ie(Ue,Je)},{key:`cluster_mode`,propertyLabel:a(`session.ClusterMode`),type:`string`,strictSelection:!0,defaultOperator:`==`,options:[{label:a(`session.launcher.SingleNode`),value:`single-node`},{label:a(`session.launcher.MultiNode`),value:`multi-node`}]},{key:`priority`,propertyLabel:a(`session.Priority`),type:`number`},{key:`created_at`,propertyLabel:a(`session.CreatedAt`),type:`datetime`},{key:`terminated_at`,propertyLabel:a(`session.TerminatedAt`),type:`datetime`}]),e[79]=a,e[80]=Y);let Nt=D.filter||void 0,X;e[81]!==O||e[82]!==E?(X=e=>{O({filter:e||``}),E({current:1}),v([])},e[81]=O,e[82]=E,e[83]=X):X=e[83];let Z;e[84]!==Y||e[85]!==Nt||e[86]!==X?(Z=(0,x.jsx)(ge,{filterProperties:Y,value:Nt,onChange:X}),e[84]=Y,e[85]=Nt,e[86]=X,e[87]=Z):Z=e[87];let Pt;e[88]!==J||e[89]!==Z?(Pt=(0,x.jsxs)(m,{gap:`sm`,align:`start`,style:jt,wrap:`wrap`,children:[J,Z]}),e[88]=J,e[89]=Z,e[90]=Pt):Pt=e[90];let Q;e[91]!==_.length||e[92]!==a?(Q=_.length>0&&(0,x.jsxs)(x.Fragment,{children:[(0,x.jsx)(ve,{count:_.length,onClearSelection:()=>v([])}),(0,x.jsx)(ce,{label:a(`session.TerminateSession`),tooltip:a(`session.TerminateSession`),icon:(0,x.jsx)(t,{color:`var(--color-error)`}),onClick:()=>{ze(!0)}})]}),e[91]=_.length,e[92]=a,e[93]=Q):Q=e[93];let Ft;e[94]!==C||e[95]!==D.view||e[96]!==O||e[97]!==a?(Ft=C&&(0,x.jsxs)(De,{"aria-label":a(`session.resourceGrid.ViewMode`),value:D.view,onChange:e=>O({view:e}),children:[(0,x.jsx)(p,{content:a(`session.resourceGrid.TableView`),children:(0,x.jsx)(Ee,{value:`table`,label:a(`session.resourceGrid.TableView`),isLabelHidden:!0,icon:(0,x.jsx)(r,{size:`1em`})})}),(0,x.jsx)(p,{content:a(`session.resourceGrid.GridView`),children:(0,x.jsx)(Ee,{value:`grid`,label:a(`session.resourceGrid.GridView`),isLabelHidden:!0,icon:(0,x.jsx)(n,{size:`1em`})})})]}),e[94]=C,e[95]=D.view,e[96]=O,e[97]=a,e[98]=Ft):Ft=e[98];let It=ht!==P||I!==st,Lt;e[99]===ct?Lt=e[100]:(Lt=e=>{ct(e)},e[99]=ct,e[100]=Lt);let Rt;e[101]!==st||e[102]!==It||e[103]!==Lt?(Rt=(0,x.jsx)(Oe,{settingId:`admin-session-list`,defaultAutoUpdateDelay:15e3,loading:It,value:st,onChange:Lt}),e[101]=st,e[102]=It,e[103]=Lt,e[104]=Rt):Rt=e[104];let zt;e[105]!==Q||e[106]!==Ft||e[107]!==Rt?(zt=(0,x.jsxs)(m,{gap:`xs`,children:[Q,Ft,Rt]}),e[105]=Q,e[106]=Ft,e[107]=Rt,e[108]=zt):zt=e[108];let Bt;e[109]!==Pt||e[110]!==zt?(Bt=(0,x.jsxs)(m,{justify:`between`,wrap:`wrap`,gap:`sm`,children:[Pt,zt]}),e[109]=Pt,e[110]=zt,e[111]=Bt):Bt=e[111];let Vt;e[112]!==y||e[113]!==L.ok||e[114]!==(z==null?void 0:z.count)||e[115]!==kt||e[116]!==I||e[117]!==ht||e[118]!==C||e[119]!==Ze||e[120]!==mt||e[121]!==F||e[122]!==h||e[123]!==l||e[124]!==c||e[125]!==D||e[126]!==P||e[127]!==_||e[128]!==bt||e[129]!==Ge||e[130]!==O||e[131]!==E||e[132]!==Xe||e[133]!==a||e[134]!==T||e[135]!==i||e[136]!==d?(Vt=C&&D.view===`grid`?(0,x.jsx)(b.Suspense,{fallback:(0,x.jsx)(we,{}),children:(0,x.jsx)(Ce,{filter:mt,projectId:F,order:P.order??void 0,fetchKey:I,onClickSession:e=>{let t=new URLSearchParams(h.search);t.set(`sessionDetail`,e),d({pathname:h.pathname,hash:h.hash,search:t.toString()})}})},`${mt??``}:${F??``}:${P.order??``}`):L.ok?(0,x.jsxs)(x.Fragment,{children:[(0,x.jsx)(Pe,{sessionsFrgmt:bt,columnOverrides:{...kt,...y},page:T.current,pageSize:T.pageSize,total:z==null?void 0:z.count,pending:ht!==P,viewParams:u(D,`view`)}),(0,x.jsx)(Me,{order:D.order,onClickSessionName:e=>{let t=new URLSearchParams(h.search);t.set(`sessionDetail`,e.row_id),d({pathname:h.pathname,hash:h.hash,search:t.toString()},{state:{sessionDetailDrawerFrgmt:e,createdAt:new Date().toISOString()}})},loading:ht!==P,rowSelection:{type:`checkbox`,preserveSelectedRowKeys:!0,getCheckboxProps(e){return{disabled:ot(e.status)}},onChange:e=>{s(e,bt,v)},selectedRowKeys:ie(_,Ye)},sessionsFrgmt:bt,pagination:{pageSize:T.pageSize,current:T.current,total:(z==null?void 0:z.count)??0,onChange:(e,t)=>{oe(e)&&oe(t)&&E({current:e,pageSize:t})}},onChangeOrder:e=>{O({order:e})},tableSettings:{columnOverrides:y,defaultColumnOverrides:kt,onColumnOverridesChange:Ge},exportSettings:!ae(Xe)&&(i===`superadmin`||i===`admin`)?{supportedFields:Xe,onExport:async e=>{let t={};t.status=D.statusCategory===`finished`?[`TERMINATED`,`CANCELLED`]:[`PENDING`,`SCHEDULED`,`PREPARING`,`PREPARED`,`CREATING`,`PULLING`,`RESTARTING`,`RUNNING`,`TERMINATING`,`ERROR`],D.type&&D.type!==`all`&&(t.session_type=[D.type]),re(t,Be(D.filter)),await Ze(e,t).catch(e=>{c.error(a(`general.ErrorOccurred`)),l.error(e)})}}:void 0})]}):(0,x.jsx)(_e,{role:`alert`,status:`error`,title:a(`error.FailedToLoadTableData`)}),e[112]=y,e[113]=L.ok,e[114]=z==null?void 0:z.count,e[115]=kt,e[116]=I,e[117]=ht,e[118]=C,e[119]=Ze,e[120]=mt,e[121]=F,e[122]=h,e[123]=l,e[124]=c,e[125]=D,e[126]=P,e[127]=_,e[128]=bt,e[129]=Ge,e[130]=O,e[131]=E,e[132]=Xe,e[133]=a,e[134]=T,e[135]=i,e[136]=d,e[137]=Vt):Vt=e[137];let Ht;e[138]!==Bt||e[139]!==Vt?(Ht=(0,x.jsxs)(m,{direction:`column`,align:`stretch`,gap:`sm`,children:[Bt,Vt]}),e[138]=Bt,e[139]=Vt,e[140]=Ht):Ht=e[140];let Ut;e[141]===Symbol.for(`react.memo_cache_sentinel`)?(Ut=e=>{ze(!1),e&&v([])},e[141]=Ut):Ut=e[141];let $;e[142]!==Re||e[143]!==_?($=(0,x.jsx)(ye,{open:Re,sessionFrgmts:_,onRequestClose:Ut}),e[142]=Re,e[143]=_,e[144]=$):$=e[144];let Wt;return e[145]!==H||e[146]!==Ht||e[147]!==$?(Wt=(0,x.jsxs)(m,{direction:`column`,align:`stretch`,gap:`sm`,children:[H,Ht,$]}),e[145]=H,e[146]=Ht,e[147]=$,e[148]=Wt):Wt=e[148],Wt};function Ke(e){return e===`TERMINATED`||e===`CANCELLED`}function qe(e){return e==null?void 0:e.node}function Je(e){return{label:e,value:e}}function Ye(e){return e.id}export{Ge as default};

import{a as e}from"./rolldown-runtime-BWaJ3C7D.js";import{a as t,i as n,r}from"./framework-CVPMN6D0.js";import{l as i,o as a,s as o,x as s}from"./router-D2WCgla4.js";import{G as ee,y as te}from"./helper-dmSoRLWa.js";import{Bn as c,Hn as l,Zt as u,cr as d,ot as f,rr as p,s as ne,st as re,tr as ie,wt as ae}from"./ui-DN0-KC5t.js";import{G as m,P as h,Tt as oe,ut as g,vt as se}from"./lodash-sjKXaic9.js";import{Ii as ce,b as le}from"./astryx-Bz8_Hhsn.js";import{_t as ue,f as de,z as fe}from"./icons-qWF6-uW3.js";import{t as pe}from"./i18n-tvR15jpE.js";import{t as me}from"./BAITabCountBadge-DMB0JUQj.js";import{t as _}from"./relay-B3Lw2zIC.js";import{n as he,t as ge}from"./BAIPropertyFilter-CN2eWAxX.js";import{t as _e}from"./BAISelectionLabel-CIgUxYUQ.js";import{t as ve}from"./TerminateSessionModal-SPPEg8bd.js";import{t as ye}from"./SessionResourceGrid-X1qXkUEK.js";import{t as be}from"./BAIResourceUnitGridSkeleton-CFZJ6RQx.js";import{n as xe,t as Se}from"./BAISegmentedControlItem-DTbPH-_x.js";import{t as Ce}from"./BAIAdminProjectSelect-Cu4FNpbD.js";import"./app-shim-BJJUl0LT.js";import{k as we,p as Te}from"./DefaultProviders-B9kjq-ae.js";import{t as Ee}from"./AutoUpdateFetchKeyButton-BForqOFW.js";import{t as De}from"./BAITabs-Bmr3XNHi.js";import{n as Oe}from"./reactPaginationQueryOptions-Dd9V6P1a.js";import{n as ke,t as Ae}from"./SessionNodes-DdDbYVAa.js";import{t as je}from"./useCSVExport-Df7Mbz_1.js";import{t as Me}from"./WebMCPSessionListTools-BZLtCc6C.js";var Ne=n(),Pe=(function(){var e={defaultValue:null,kind:`LocalArgument`,name:`filter`},t={defaultValue:null,kind:`LocalArgument`,name:`filterForAllCount`},n={defaultValue:null,kind:`LocalArgument`,name:`filterForBatchCount`},r={defaultValue:null,kind:`LocalArgument`,name:`filterForInferenceCount`},i={defaultValue:null,kind:`LocalArgument`,name:`filterForInteractiveCount`},a={defaultValue:null,kind:`LocalArgument`,name:`filterForSystemCount`},o={defaultValue:20,kind:`LocalArgument`,name:`first`},s={defaultValue:0,kind:`LocalArgument`,name:`offset`},ee={defaultValue:null,kind:`LocalArgument`,name:`order`},te=[{kind:`Variable`,name:`filter`,variableName:`filter`},{kind:`Variable`,name:`first`,variableName:`first`},{kind:`Variable`,name:`offset`,variableName:`offset`},{kind:`Variable`,name:`order`,variableName:`order`}],c={alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},l={alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null},u={alias:null,args:null,kind:`ScalarField`,name:`count`,storageKey:null},d={kind:`Literal`,name:`first`,value:0},f={kind:`Literal`,name:`offset`,value:0},p=[u],ne={alias:`all`,args:[{kind:`Variable`,name:`filter`,variableName:`filterForAllCount`},d,f],concreteType:`ComputeSessionConnection`,kind:`LinkedField`,name:`compute_session_nodes`,plural:!1,selections:p,storageKey:null},re={alias:`interactive`,args:[{kind:`Variable`,name:`filter`,variableName:`filterForInteractiveCount`},d,f],concreteType:`ComputeSessionConnection`,kind:`LinkedField`,name:`compute_session_nodes`,plural:!1,selections:p,storageKey:null},ie={alias:`inference`,args:[{kind:`Variable`,name:`filter`,variableName:`filterForInferenceCount`},d,f],concreteType:`ComputeSessionConnection`,kind:`LinkedField`,name:`compute_session_nodes`,plural:!1,selections:p,storageKey:null},ae={alias:`batch`,args:[{kind:`Variable`,name:`filter`,variableName:`filterForBatchCount`},d,f],concreteType:`ComputeSessionConnection`,kind:`LinkedField`,name:`compute_session_nodes`,plural:!1,selections:p,storageKey:null},m={alias:`system`,args:[{kind:`Variable`,name:`filter`,variableName:`filterForSystemCount`},d,f],concreteType:`ComputeSessionConnection`,kind:`LinkedField`,name:`compute_session_nodes`,plural:!1,selections:p,storageKey:null},h={alias:null,args:null,kind:`ScalarField`,name:`row_id`,storageKey:null},oe={alias:null,args:null,kind:`ScalarField`,name:`status`,storageKey:null},g={alias:null,args:null,kind:`ScalarField`,name:`status_info`,storageKey:null},se=[{alias:null,args:null,kind:`ScalarField`,name:`key`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`value`,storageKey:null}],ce={alias:null,args:null,kind:`ScalarField`,name:`tag`,storageKey:null},le=[{alias:null,args:null,concreteType:`ComputeSessionEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`ComputeSessionNode`,kind:`LinkedField`,name:`node`,plural:!1,selections:[c,h,l,oe],storageKey:null}],storageKey:null},u];return{fragment:{argumentDefinitions:[e,t,n,r,i,a,o,s,ee],kind:`Fragment`,metadata:null,name:`AdminComputeSessionListQuery`,selections:[{kind:`CatchField`,field:{alias:`computeSessionNodeResult`,args:te,concreteType:`ComputeSessionConnection`,kind:`LinkedField`,name:`compute_session_nodes`,plural:!1,selections:[{kind:`RequiredField`,field:{alias:null,args:null,concreteType:`ComputeSessionEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{kind:`RequiredField`,field:{alias:null,args:null,concreteType:`ComputeSessionNode`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{kind:`RequiredField`,field:c,action:`THROW`},{kind:`RequiredField`,field:l,action:`THROW`},{args:null,kind:`FragmentSpread`,name:`SessionNodesFragment`},{args:null,kind:`FragmentSpread`,name:`TerminateSessionModalFragment`},{args:null,kind:`FragmentSpread`,name:`WebMCPSessionListToolsFragment`}],storageKey:null},action:`THROW`}],storageKey:null},action:`THROW`},u],storageKey:null},to:`RESULT`},ne,re,ie,ae,m],type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[o,s,e,ee,t,i,r,n,a],kind:`Operation`,name:`AdminComputeSessionListQuery`,selections:[{alias:`computeSessionNodeResult`,args:te,concreteType:`ComputeSessionConnection`,kind:`LinkedField`,name:`compute_session_nodes`,plural:!1,selections:[{alias:null,args:null,concreteType:`ComputeSessionEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`ComputeSessionNode`,kind:`LinkedField`,name:`node`,plural:!1,selections:[c,l,h,oe,{alias:null,args:null,kind:`ScalarField`,name:`type`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`service_ports`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`user_id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`agent_ids`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`priority`,storageKey:null},g,{alias:null,args:null,kind:`ScalarField`,name:`queue_position`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_size`,storageKey:null},{alias:null,args:null,concreteType:`KernelConnection`,kind:`LinkedField`,name:`kernel_nodes`,plural:!1,selections:[{alias:null,args:null,concreteType:`KernelEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`KernelNode`,kind:`LinkedField`,name:`node`,plural:!1,selections:[c,oe,{alias:null,args:null,kind:`ScalarField`,name:`live_stat`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_role`,storageKey:null},{alias:null,args:null,concreteType:`ImageNode`,kind:`LinkedField`,name:`image`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`base_image_name`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`version`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`architecture`,storageKey:null},{alias:null,args:null,concreteType:`KVPair`,kind:`LinkedField`,name:`tags`,plural:!0,selections:se,storageKey:null},{alias:null,args:null,concreteType:`KVPair`,kind:`LinkedField`,name:`labels`,plural:!0,selections:se,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`registry`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`namespace`,storageKey:null},ce,c],storageKey:null},h,{alias:null,args:null,kind:`ScalarField`,name:`cluster_hostname`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_idx`,storageKey:null},g,{alias:null,args:null,kind:`ScalarField`,name:`agent_id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`container_id`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`created_at`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`starts_at`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`terminated_at`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`occupied_slots`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`requested_slots`,storageKey:null},ce,{alias:null,args:null,kind:`ScalarField`,name:`idle_checks`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`project_id`,storageKey:null},{alias:null,args:null,concreteType:`UserNode`,kind:`LinkedField`,name:`owner`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`email`,storageKey:null},c],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`resource_opts`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`vfolder_mounts`,storageKey:null},{alias:null,args:null,concreteType:`VirtualFolderConnection`,kind:`LinkedField`,name:`vfolder_nodes`,plural:!1,selections:[{alias:null,args:null,concreteType:`VirtualFolderEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`VirtualFolderNode`,kind:`LinkedField`,name:`node`,plural:!1,selections:[h,l,c],storageKey:null}],storageKey:null},u],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`scaling_group`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`startup_command`,storageKey:null},{alias:null,args:null,concreteType:`ComputeSessionConnection`,kind:`LinkedField`,name:`dependees`,plural:!1,selections:le,storageKey:null},{alias:null,args:null,concreteType:`ComputeSessionConnection`,kind:`LinkedField`,name:`dependents`,plural:!1,selections:le,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`access_key`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`commit_status`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_mode`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`result`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`domain_name`,storageKey:null}],storageKey:null}],storageKey:null},u],storageKey:null},ne,re,ie,ae,m]},params:{cacheID:`0a29b137a83496673f20303cb5af2de9`,id:null,metadata:{},name:`AdminComputeSessionListQuery`,operationKind:`query`,text:`query AdminComputeSessionListQuery(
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
`}}})();Pe.hash=`13eef5f38421397678d5227ad5f9df3d`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.

Lifts a project condition out of the admin session filter for the grid's
legacy `compute_session_list` query, which has no `project_id` queryfilter
field but does take a `group_id` argument (FR-3571).
*/
var v=e=>{let t=[],n=0,r=!1,i=``;for(let a of e)a===`"`?r=!r:!r&&a===`(`?n+=1:!r&&a===`)`&&--n,a===`&`&&n===0&&!r?(t.push(i),i=``):i+=a;return t.push(i),t.map(e=>e.trim()).filter(Boolean)},y=e=>{let t=0,n=!1;for(let r of e)if(r===`"`)n=!n;else if(!n&&r===`(`)t+=1;else if(!n&&r===`)`)--t;else if(r===`|`&&t===0&&!n)return!0;return!1},b=/^\(*\s*project_id\s*(?:==|ilike)\s*"%?([^"%]+)%?"\s*\)*$/,Fe=e=>{var t;let n={projectId:void 0,remainder:e||void 0};if(!e||y(e))return n;let r=v(e),i=r.filter(e=>b.test(e));if(i.length!==1)return n;let a=r.filter(e=>!b.test(e));return{projectId:(t=b.exec(i[0]))==null?void 0:t[1],remainder:a.join(`&`)||void 0}},Ie={name:`name`,domain_name:`domain_name`,access_key:`access_key`},Le=/^\(*\s*([a-z_]+)\s*(==|!=|>=|<=|ilike|like)\s*(?:"([^"]*)"|([^\s")]+))\s*\)*$/,x=(e,t)=>{
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.

Translates the admin session list's queryfilter minilang string into the
`POST /export/sessions/csv` filter body, so the CSV narrows to the table's
own conditions wherever the export endpoint can express them (FR-3915).
Whatever it cannot express is dropped, leaving the CSV a superset — see
`buildSessionExportFilter` for the conditions that keeps.
*/
switch(e){case`==`:return{equals:t};case`!=`:return{not_equals:t};case`ilike`:case`like`:return/^%[^%]*%$/.test(t)?{i_contains:t.slice(1,-1)}:void 0;default:return}},Re=e=>{let t={};return!e||y(e)||g(v(e),e=>{let n=Le.exec(e);if(!n)return;let[,r,i,a,o]=n,s=a??o;if(m(s)||s===``)return;let ee=Ie[r];if(ee){let e=x(i,s);e&&(t[ee]=e)}else if(r===`scaling_group`){let e=x(i,s);e&&(t.scaling_group_name=e)}else if(r===`user_email`){let e=x(i,s);e&&(t.user={email:e})}else if(r===`created_at`||r===`terminated_at`){let e=i===`>=`?`after`:i===`<=`?`before`:void 0;if(!e)return;t[r]={...t[r],[e]:s}}}),t},S=e(t(),1),ze=_(),C=r(),Be=[`all`,`interactive`,`batch`,`inference`,`system`],w=`status != "TERMINATED" & status != "CANCELLED"`,Ve=[`UNDEFINED`,`SUCCESS`,`FAILURE`],He={all:w,interactive:`${w} & type == "interactive"`,inference:`${w} & type == "inference"`,batch:`${w} & type == "batch"`,system:`${w} & type == "system"`},Ue=()=>{"use memo";
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
let e=(0,Ne.c)(149),t=Te(),{t:n}=pe(),{message:r}=ne.useApp(),{logger:m}=u(),g=ee(),_=s(),v;e[0]===Symbol.for(`react.memo_cache_sentinel`)?(v=[],e[0]=v):v=e[0];let[y,b]=(0,S.useState)(v),[Ie,Le]=(0,S.useState)(!1),[x,Ue]=we(`table_column_overrides.AdminComputeSessionListPage`),[T]=we(`experimental_session_resource_grid`),{supportedFields:Je,exportCSV:Ye}=je(`sessions`),Xe;e[1]===Symbol.for(`react.memo_cache_sentinel`)?(Xe={current:1,pageSize:10},e[1]=Xe):Xe=e[1];let{baiPaginationOption:E,tablePaginationOption:D,setTablePaginationOption:O}=Oe(Xe),Ze,Qe;e[2]===Symbol.for(`react.memo_cache_sentinel`)?(Ze={order:o(ke),filter:a.withDefault(``),type:o(Be).withDefault(`all`),statusCategory:o([`running`,`finished`]).withDefault(`running`),view:o([`table`,`grid`]).withDefault(`table`)},Qe={history:`replace`},e[2]=Ze,e[3]=Qe):(Ze=e[2],Qe=e[3]);let[k,A]=i(Ze,Qe),$e=k.type,j;e[4]===k?j=e[5]:(j=h(k,[`view`]),e[4]=k,e[5]=j);let M;e[6]!==j||e[7]!==D?(M={queryParams:j,tablePaginationOption:D},e[6]=j,e[7]=D,e[8]=M):M=e[8];let et;e[9]!==k.type||e[10]!==M?(et={[$e]:M},e[9]=k.type,e[10]=M,e[11]=et):et=e[11];let tt=(0,S.useRef)(et),nt,rt;e[12]!==k||e[13]!==D?(nt=()=>{tt.current[k.type]={queryParams:h(k,[`view`]),tablePaginationOption:D}},rt=[k,D],e[12]=k,e[13]=D,e[14]=nt,e[15]=rt):(nt=e[14],rt=e[15]),(0,S.useEffect)(nt,rt);let N=k.type===`all`||k.type===void 0?void 0:`type == "${k.type}"`,P=k.statusCategory===`running`||k.statusCategory===void 0?w:`status == "TERMINATED" | status == "CANCELLED"`,it=We,[at,ot]=ae(),st=E.offset,ct=E.first,F;e[16]!==k.filter||e[17]!==P||e[18]!==N?(F=he([P,k.filter,N]),e[16]=k.filter,e[17]=P,e[18]=N,e[19]=F):F=e[19];let lt=k.order||`-created_at`,ut;e[20]!==E.first||e[21]!==E.offset||e[22]!==F||e[23]!==lt?(ut={offset:st,first:ct,filter:F,order:lt,filterForAllCount:He.all,filterForInteractiveCount:He.interactive,filterForInferenceCount:He.inference,filterForBatchCount:He.batch,filterForSystemCount:He.system},e[20]=E.first,e[21]=E.offset,e[22]=F,e[23]=lt,e[24]=ut):ut=e[24];let I=ut,L,dt;if(e[25]!==k.filter||e[26]!==P||e[27]!==N){let{projectId:t,remainder:n}=Fe(k.filter??``);L=t,dt=he([P,n,N]),e[25]=k.filter,e[26]=P,e[27]=N,e[28]=L,e[29]=dt}else L=e[28],dt=e[29];let ft=dt,pt=(0,S.useDeferredValue)(I),R=(0,S.useDeferredValue)(at),mt=R===`first`?`store-and-network`:`network-only`,ht;e[30]!==R||e[31]!==mt?(ht={fetchPolicy:mt,fetchKey:R},e[30]=R,e[31]=mt,e[32]=ht):ht=e[32];let gt=(0,ze.useLazyLoadQuery)(Pe,pt,ht),z,B;e[33]===gt?(z=e[34],B=e[35]):({computeSessionNodeResult:z,...B}=gt,e[33]=gt,e[34]=z,e[35]=B);let V=z.ok?z.value:null,_t;e[36]===(V==null?void 0:V.edges)?_t=e[37]:(_t=re(V==null?void 0:V.edges.map(Ge)),e[36]=V==null?void 0:V.edges,e[37]=_t);let vt=_t,yt,bt,xt,St,Ct,wt,Tt;e[38]===Symbol.for(`react.memo_cache_sentinel`)?(yt={hidden:!1},bt={hidden:!1},xt={hidden:!1},St={hidden:!1},Ct={hidden:!1},wt={hidden:!1},Tt={hidden:!1},e[38]=yt,e[39]=bt,e[40]=xt,e[41]=St,e[42]=Ct,e[43]=wt,e[44]=Tt):(yt=e[38],bt=e[39],xt=e[40],St=e[41],Ct=e[42],wt=e[43],Tt=e[44]);let Et;e[45]===k.statusCategory?Et=e[46]:(Et={sessionId:yt,environment:bt,resourceGroup:xt,type:St,cluster_mode:Ct,created_at:wt,project_id:Tt,...k.statusCategory===`finished`?{terminated_at:{hidden:!1}}:{}},e[45]=k.statusCategory,e[46]=Et);let Dt=Et,Ot=k.type,H;e[47]!==k.view||e[48]!==A||e[49]!==O?(H=e=>{let t=tt.current[e]||{queryParams:{statusCategory:`running`}};A(null),A({...t.queryParams,type:e,view:k.view}),O(t.tablePaginationOption||{current:1}),b([])},e[47]=k.view,e[48]=A,e[49]=O,e[50]=H):H=e[50];let U;if(e[51]!==k.type||e[52]!==B||e[53]!==n){let t;e[55]!==k.type||e[56]!==B?(t=(e,t)=>{var n;let r=((n=B[t])==null?void 0:n.count)??0;return{key:t,label:e,endContent:(0,C.jsx)(me,{count:r,selected:k.type===t})}},e[55]=k.type,e[56]=B,e[57]=t):t=e[57],U=d({all:n(`general.All`),interactive:n(`session.Interactive`),batch:n(`session.Batch`),inference:n(`session.Inference`),system:n(`session.System`)},t),e[51]=k.type,e[52]=B,e[53]=n,e[54]=U}else U=e[54];let W;e[58]!==k.type||e[59]!==H||e[60]!==U?(W=(0,C.jsx)(De,{activeKey:Ot,onChange:H,items:U}),e[58]=k.type,e[59]=H,e[60]=U,e[61]=W):W=e[61];let kt;e[62]===Symbol.for(`react.memo_cache_sentinel`)?(kt={flexShrink:1},e[62]=kt):kt=e[62];let At=k.statusCategory,G;e[63]!==A||e[64]!==O?(G=e=>{A({statusCategory:e}),O({current:1}),b([])},e[63]=A,e[64]=O,e[65]=G):G=e[65];let K;e[66]===n?K=e[67]:(K=n(`session.Running`),e[66]=n,e[67]=K);let q;e[68]===K?q=e[69]:(q=(0,C.jsx)(Se,{value:`running`,label:K}),e[68]=K,e[69]=q);let J;e[70]===n?J=e[71]:(J=n(`session.Finished`),e[70]=n,e[71]=J);let Y;e[72]===J?Y=e[73]:(Y=(0,C.jsx)(Se,{value:`finished`,label:J}),e[72]=J,e[73]=Y);let X;e[74]!==k.statusCategory||e[75]!==G||e[76]!==q||e[77]!==Y?(X=(0,C.jsxs)(xe,{value:At,onChange:G,children:[q,Y]}),e[74]=k.statusCategory,e[75]=G,e[76]=q,e[77]=Y,e[78]=X):X=e[78];let Z;e[79]===n?Z=e[80]:(Z=f([{key:`id`,propertyLabel:n(`session.SessionId`),type:`uuid`},{key:`project_id`,propertyLabel:n(`data.Project`),type:`string`,defaultOperator:`==`,renderInput:e=>{let{onAddCondition:t,value:r,isDisabled:i}=e;return(0,C.jsx)(Ce,{label:n(`data.Project`),isLabelHidden:!0,value:r,isDisabled:i,onChange:(e,n)=>{var r;t(e,(r=se(n??[])[0])==null?void 0:r.label)}})}},{key:`name`,propertyLabel:n(`session.SessionName`),type:`string`},{key:`scaling_group`,propertyLabel:n(`session.ResourceGroup`),type:`string`},{key:`agent_ids`,propertyLabel:n(`session.Agent`),type:`string`},{key:`user_email`,propertyLabel:n(`session.launcher.OwnerEmail`),type:`string`},{key:`full_name`,propertyLabel:n(`credential.FullName`),type:`string`},{key:`group_name`,propertyLabel:n(`session.ProjectName`),type:`string`},{key:`access_key`,propertyLabel:n(`general.AccessKey`),type:`string`},{key:`images`,propertyLabel:n(`session.launcher.Environments`),type:`string`},{key:`status_info`,propertyLabel:n(`session.StatusInfo`),type:`string`},{key:`result`,propertyLabel:n(`session.Result`),type:`string`,strictSelection:!0,defaultOperator:`==`,options:d(Ve,Ke)},{key:`cluster_mode`,propertyLabel:n(`session.ClusterMode`),type:`string`,strictSelection:!0,defaultOperator:`==`,options:[{label:n(`session.launcher.SingleNode`),value:`single-node`},{label:n(`session.launcher.MultiNode`),value:`multi-node`}]},{key:`priority`,propertyLabel:n(`session.Priority`),type:`number`},{key:`created_at`,propertyLabel:n(`session.CreatedAt`),type:`datetime`},{key:`terminated_at`,propertyLabel:n(`session.TerminatedAt`),type:`datetime`}]),e[79]=n,e[80]=Z);let jt=k.filter||void 0,Q;e[81]!==A||e[82]!==O?(Q=e=>{A({filter:e||``}),O({current:1}),b([])},e[81]=A,e[82]=O,e[83]=Q):Q=e[83];let Mt;e[84]!==Z||e[85]!==jt||e[86]!==Q?(Mt=(0,C.jsx)(ge,{filterProperties:Z,value:jt,onChange:Q}),e[84]=Z,e[85]=jt,e[86]=Q,e[87]=Mt):Mt=e[87];let Nt;e[88]!==X||e[89]!==Mt?(Nt=(0,C.jsxs)(l,{gap:`sm`,align:`start`,style:kt,wrap:`wrap`,children:[X,Mt]}),e[88]=X,e[89]=Mt,e[90]=Nt):Nt=e[90];let Pt;e[91]!==y.length||e[92]!==n?(Pt=y.length>0&&(0,C.jsxs)(C.Fragment,{children:[(0,C.jsx)(_e,{count:y.length,onClearSelection:()=>b([])}),(0,C.jsx)(ce,{label:n(`session.TerminateSession`),tooltip:n(`session.TerminateSession`),icon:(0,C.jsx)(fe,{color:`var(--color-error)`}),onClick:()=>{Le(!0)}})]}),e[91]=y.length,e[92]=n,e[93]=Pt):Pt=e[93];let Ft;e[94]!==T||e[95]!==k.view||e[96]!==A||e[97]!==n?(Ft=T&&(0,C.jsxs)(xe,{"aria-label":n(`session.resourceGrid.ViewMode`),value:k.view,onChange:e=>A({view:e}),children:[(0,C.jsx)(c,{content:n(`session.resourceGrid.TableView`),children:(0,C.jsx)(Se,{value:`table`,label:n(`session.resourceGrid.TableView`),isLabelHidden:!0,icon:(0,C.jsx)(de,{size:`1em`})})}),(0,C.jsx)(c,{content:n(`session.resourceGrid.GridView`),children:(0,C.jsx)(Se,{value:`grid`,label:n(`session.resourceGrid.GridView`),isLabelHidden:!0,icon:(0,C.jsx)(ue,{size:`1em`})})})]}),e[94]=T,e[95]=k.view,e[96]=A,e[97]=n,e[98]=Ft):Ft=e[98];let It=pt!==I||R!==at,Lt;e[99]===ot?Lt=e[100]:(Lt=e=>{ot(e)},e[99]=ot,e[100]=Lt);let Rt;e[101]!==at||e[102]!==It||e[103]!==Lt?(Rt=(0,C.jsx)(Ee,{settingId:`admin-session-list`,defaultAutoUpdateDelay:15e3,loading:It,value:at,onChange:Lt}),e[101]=at,e[102]=It,e[103]=Lt,e[104]=Rt):Rt=e[104];let zt;e[105]!==Pt||e[106]!==Ft||e[107]!==Rt?(zt=(0,C.jsxs)(l,{gap:`xs`,children:[Pt,Ft,Rt]}),e[105]=Pt,e[106]=Ft,e[107]=Rt,e[108]=zt):zt=e[108];let Bt;e[109]!==Nt||e[110]!==zt?(Bt=(0,C.jsxs)(l,{justify:`between`,wrap:`wrap`,gap:`sm`,children:[Nt,zt]}),e[109]=Nt,e[110]=zt,e[111]=Bt):Bt=e[111];let Vt;e[112]!==x||e[113]!==z.ok||e[114]!==(V==null?void 0:V.count)||e[115]!==Dt||e[116]!==R||e[117]!==pt||e[118]!==T||e[119]!==Ye||e[120]!==ft||e[121]!==L||e[122]!==_||e[123]!==m||e[124]!==r||e[125]!==k||e[126]!==I||e[127]!==y||e[128]!==vt||e[129]!==Ue||e[130]!==A||e[131]!==O||e[132]!==Je||e[133]!==n||e[134]!==D||e[135]!==t||e[136]!==g?(Vt=T&&k.view===`grid`?(0,C.jsx)(S.Suspense,{fallback:(0,C.jsx)(be,{}),children:(0,C.jsx)(ye,{filter:ft,projectId:L,order:I.order??void 0,fetchKey:R,onClickSession:e=>{let t=new URLSearchParams(_.search);t.set(`sessionDetail`,e),g({pathname:_.pathname,hash:_.hash,search:t.toString()})}})},`${ft??``}:${L??``}:${I.order??``}`):z.ok?(0,C.jsxs)(C.Fragment,{children:[(0,C.jsx)(Me,{sessionsFrgmt:vt,columnOverrides:{...Dt,...x},page:D.current,pageSize:D.pageSize,total:V==null?void 0:V.count,pending:pt!==I,viewParams:h(k,`view`)}),(0,C.jsx)(Ae,{order:k.order,onClickSessionName:e=>{let t=new URLSearchParams(_.search);t.set(`sessionDetail`,e.row_id),g({pathname:_.pathname,hash:_.hash,search:t.toString()},{state:{sessionDetailDrawerFrgmt:e,createdAt:new Date().toISOString()}})},loading:pt!==I,rowSelection:{type:`checkbox`,preserveSelectedRowKeys:!0,getCheckboxProps(e){return{disabled:it(e.status)}},onChange:e=>{te(e,vt,b)},selectedRowKeys:d(y,qe)},sessionsFrgmt:vt,pagination:{pageSize:D.pageSize,current:D.current,total:(V==null?void 0:V.count)??0,onChange:(e,t)=>{ie(e)&&ie(t)&&O({current:e,pageSize:t})}},onChangeOrder:e=>{A({order:e})},tableSettings:{columnOverrides:x,defaultColumnOverrides:Dt,onColumnOverridesChange:Ue},exportSettings:!p(Je)&&(t===`superadmin`||t===`admin`)?{supportedFields:Je,onExport:async e=>{let t={};t.status=k.statusCategory===`finished`?[`TERMINATED`,`CANCELLED`]:[`PENDING`,`SCHEDULED`,`PREPARING`,`PREPARED`,`CREATING`,`PULLING`,`RESTARTING`,`RUNNING`,`TERMINATING`,`ERROR`],k.type&&k.type!==`all`&&(t.session_type=[k.type]),oe(t,Re(k.filter)),await Ye(e,t).catch(e=>{r.error(n(`general.ErrorOccurred`)),m.error(e)})}}:void 0})]}):(0,C.jsx)(le,{role:`alert`,status:`error`,title:n(`error.FailedToLoadTableData`)}),e[112]=x,e[113]=z.ok,e[114]=V==null?void 0:V.count,e[115]=Dt,e[116]=R,e[117]=pt,e[118]=T,e[119]=Ye,e[120]=ft,e[121]=L,e[122]=_,e[123]=m,e[124]=r,e[125]=k,e[126]=I,e[127]=y,e[128]=vt,e[129]=Ue,e[130]=A,e[131]=O,e[132]=Je,e[133]=n,e[134]=D,e[135]=t,e[136]=g,e[137]=Vt):Vt=e[137];let Ht;e[138]!==Bt||e[139]!==Vt?(Ht=(0,C.jsxs)(l,{direction:`column`,align:`stretch`,gap:`sm`,children:[Bt,Vt]}),e[138]=Bt,e[139]=Vt,e[140]=Ht):Ht=e[140];let Ut;e[141]===Symbol.for(`react.memo_cache_sentinel`)?(Ut=e=>{Le(!1),e&&b([])},e[141]=Ut):Ut=e[141];let $;e[142]!==Ie||e[143]!==y?($=(0,C.jsx)(ve,{open:Ie,sessionFrgmts:y,onRequestClose:Ut}),e[142]=Ie,e[143]=y,e[144]=$):$=e[144];let Wt;return e[145]!==W||e[146]!==Ht||e[147]!==$?(Wt=(0,C.jsxs)(l,{direction:`column`,align:`stretch`,gap:`sm`,children:[W,Ht,$]}),e[145]=W,e[146]=Ht,e[147]=$,e[148]=Wt):Wt=e[148],Wt};function We(e){return e===`TERMINATED`||e===`CANCELLED`}function Ge(e){return e==null?void 0:e.node}function Ke(e){return{label:e,value:e}}function qe(e){return e.id}export{Ue as default};

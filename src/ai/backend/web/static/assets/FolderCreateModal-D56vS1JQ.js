import{a as e}from"./rolldown-runtime-BWaJ3C7D.js";import{pr as t}from"./icons-Cm6SihIr.js";import{t as n}from"./compiler-runtime-B6mv2hSz.js";import{u as r}from"./DefaultProviders-BjEaWL4q.js";import{H as i}from"./helper-CWEq2B-F.js";import{t as a}from"./jsx-runtime-BapUIyWk.js";import{_t as o,at as s,b as c,lt as l}from"./lodash-DTqlnsfv.js";/* empty css            */import{lt as u}from"./usePressFeedback-2iW1mmwP.js";import{t as d}from"./Button-DLHLqFcE.js";import{n as f}from"./Skeleton-7NiiG1nY.js";import{t as p}from"./VStack-eC8llNC6.js";import"./form-engine-BuAbx1rP.js";import{t as m}from"./useTranslation-CYXq39wS.js";import{t as ee}from"./Divider-DUGveebT.js";import{a as h}from"./hooks-Bw9Y422o.js";import{t as g}from"./react-relay-B0k9xlR3.js";import{n as te}from"./useBAILogger-BIImp-Rv.js";import{t as _}from"./BAISelect-sUvZ9Bkt.js";import{t as ne}from"./BAIQuestionIconWithTooltip-C_jmYiwl.js";import{t as re}from"./BAIText-WpGROU8L.js";import{t as ie}from"./BAIModal-Br9GAXEB.js";import{t as v}from"./Banner-4AaGLXUx.js";import{t as ae}from"./CheckboxInput-CtfIeZvG.js";import{t as oe}from"./StorageSelect-DREaRqyK.js";import{t as y}from"./RadioListItem-DW1j3fTY.js";import{t as se}from"./collapsible-section-BhOHnSYg.js";import{t as b}from"./Switch-DYon6JZ1.js";import{o as ce}from"./useAppConfig-C9TQEqh-.js";import{t as le}from"./useAccessibleProjects-BDrAnJhR.js";import{r as ue}from"./pathBuilder-BpKje1m9.js";import{Dt as x,_n as S,bn as C,dn as de}from"./index-D9lMgafb.js";import{t as fe}from"./ProjectSelectForAdminPage-DttQOHo9.js";var w=n(),pe=(function(){var e={defaultValue:null,kind:`LocalArgument`,name:`input`},t={defaultValue:null,kind:`LocalArgument`,name:`projectId`},n=[{kind:`Variable`,name:`input`,variableName:`input`},{kind:`Variable`,name:`projectId`,variableName:`projectId`}],r={alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},i={alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},a={alias:`vfolderStatus`,args:null,kind:`ScalarField`,name:`status`,storageKey:null},o={alias:null,args:null,kind:`ScalarField`,name:`host`,storageKey:null},s={alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null},c={alias:null,args:null,concreteType:`VFolderMetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[s,{alias:null,args:null,kind:`ScalarField`,name:`usageMode`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`quotaScopeId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cloneable`,storageKey:null}],storageKey:null},l={alias:null,args:null,concreteType:`VFolderAccessControlInfo`,kind:`LinkedField`,name:`accessControl`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`permission`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`ownershipType`,storageKey:null}],storageKey:null},u={alias:null,args:null,concreteType:`VFolderOwnershipInfo`,kind:`LinkedField`,name:`ownership`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`userId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`projectId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`creatorEmail`,storageKey:null}],storageKey:null},d={alias:null,args:null,kind:`ScalarField`,name:`__typename`,storageKey:null},f={alias:null,args:null,kind:`ScalarField`,name:`status`,storageKey:null},p={alias:null,args:null,kind:`ScalarField`,name:`row_id`,storageKey:null};return{fragment:{argumentDefinitions:[e,t],kind:`Fragment`,metadata:null,name:`FolderCreateModalProjectMutation`,selections:[{alias:null,args:n,concreteType:`CreateVFolderV2Payload`,kind:`LinkedField`,name:`createVFolderInProject`,plural:!1,selections:[{alias:null,args:null,concreteType:`VFolder`,kind:`LinkedField`,name:`vfolder`,plural:!1,selections:[r,i,a,o,c,l,u,{fragment:{kind:`InlineFragment`,selections:[{args:null,kind:`FragmentSpread`,name:`BAINodeNotificationItemFragment`}],type:`Node`,abstractKey:`__isNode`},kind:`AliasedInlineFragmentSpread`,name:`notificationFrgmt`}],storageKey:null}],storageKey:null}],type:`Mutation`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[t,e],kind:`Operation`,name:`FolderCreateModalProjectMutation`,selections:[{alias:null,args:n,concreteType:`CreateVFolderV2Payload`,kind:`LinkedField`,name:`createVFolderInProject`,plural:!1,selections:[{alias:null,args:null,concreteType:`VFolder`,kind:`LinkedField`,name:`vfolder`,plural:!1,selections:[r,i,a,o,c,l,u,{kind:`InlineFragment`,selections:[{kind:`InlineFragment`,selections:[d,f,s,p,{alias:null,args:null,kind:`ScalarField`,name:`status_info`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`status_data`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`type`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`access_key`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`service_ports`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`commit_status`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`user_id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`scaling_group`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`project_id`,storageKey:null},{alias:null,args:null,concreteType:`KernelConnection`,kind:`LinkedField`,name:`kernel_nodes`,plural:!1,selections:[{alias:null,args:null,concreteType:`KernelEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`KernelNode`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`container_id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`agent_id`,storageKey:null},r,p,{alias:null,args:null,kind:`ScalarField`,name:`cluster_idx`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_role`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_hostname`,storageKey:null},f],storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`vfolder_mounts`,storageKey:null},{alias:null,args:null,concreteType:`VirtualFolderConnection`,kind:`LinkedField`,name:`vfolder_nodes`,plural:!1,selections:[{alias:null,args:null,concreteType:`VirtualFolderEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`VirtualFolderNode`,kind:`LinkedField`,name:`node`,plural:!1,selections:[s,r],storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`queue_position`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_size`,storageKey:null}],type:`ComputeSessionNode`,abstractKey:null},{kind:`InlineFragment`,selections:[d],type:`VFolder`,abstractKey:null},{kind:`InlineFragment`,selections:[d,f,p,s],type:`VirtualFolderNode`,abstractKey:null}],type:`Node`,abstractKey:`__isNode`}],storageKey:null}],storageKey:null}]},params:{cacheID:`7c55826b566b7f0947031349a552a024`,id:null,metadata:{},name:`FolderCreateModalProjectMutation`,operationKind:`mutation`,text:`mutation FolderCreateModalProjectMutation(
  $projectId: UUID!
  $input: CreateVFolderInScopeInput!
) {
  createVFolderInProject(projectId: $projectId, input: $input) {
    vfolder {
      id
      entityId
      vfolderStatus: status
      host
      metadata {
        name
        usageMode
        quotaScopeId
        cloneable
      }
      accessControl {
        permission
        ownershipType
      }
      ownership {
        userId
        projectId
        creatorEmail
      }
      ...BAINodeNotificationItemFragment
    }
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

fragment useBackendAIAppLauncherFragment on ComputeSessionNode {
  name
  row_id
  vfolder_mounts
  scaling_group
  project_id
  service_ports
}
`}}})();pe.hash=`b957b5b5e9481ee28c655e04b441eb44`;var T=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`input`}],t=[{alias:null,args:[{kind:`Variable`,name:`input`,variableName:`input`}],concreteType:`CreateVFolderAutoMountPayload`,kind:`LinkedField`,name:`createVfolderAutoMount`,plural:!1,selections:[{alias:null,args:null,concreteType:`VFolderAutoMount`,kind:`LinkedField`,name:`vfolderAutoMount`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null}],storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`FolderCreateModalAutoMountMutation`,selections:t,type:`Mutation`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`FolderCreateModalAutoMountMutation`,selections:t},params:{cacheID:`2394efd0d279bb1edaf16288f39c97a9`,id:null,metadata:{},name:`FolderCreateModalAutoMountMutation`,operationKind:`mutation`,text:`mutation FolderCreateModalAutoMountMutation(
  $input: CreateVFolderAutoMountInput!
) {
  createVfolderAutoMount(input: $input) {
    vfolderAutoMount {
      id
    }
  }
}
`}}})();T.hash=`cc3bbd18629e0ddff68f4b83b9de7cce`;var E=(function(){var e={defaultValue:null,kind:`LocalArgument`,name:`scopeId`},t={defaultValue:null,kind:`LocalArgument`,name:`scopeType`},n=[{alias:null,args:[{fields:[{fields:[{kind:`Literal`,name:`entityType`,value:`vfolder_auto_mount`},{kind:`Variable`,name:`scopeId`,variableName:`scopeId`},{kind:`Variable`,name:`scopeType`,variableName:`scopeType`}],kind:`ObjectValue`,name:`target`}],kind:`ObjectValue`,name:`input`}],concreteType:`MyScopePermissionsPayload`,kind:`LinkedField`,name:`myScopePermissions`,plural:!1,selections:[{alias:null,args:null,concreteType:`ScopeEntityPermission`,kind:`LinkedField`,name:`item`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`permissions`,storageKey:null}],storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:[e,t],kind:`Fragment`,metadata:null,name:`FolderCreateModalAutoMountPermissionQuery`,selections:n,type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[t,e],kind:`Operation`,name:`FolderCreateModalAutoMountPermissionQuery`,selections:n},params:{cacheID:`5383df8f12b85b2bd83c0a6b6378fce5`,id:null,metadata:{},name:`FolderCreateModalAutoMountPermissionQuery`,operationKind:`query`,text:`query FolderCreateModalAutoMountPermissionQuery(
  $scopeType: String!
  $scopeId: UUID!
) {
  myScopePermissions(input: {target: {scopeType: $scopeType, scopeId: $scopeId, entityType: "vfolder_auto_mount"}}) {
    item {
      permissions
    }
  }
}
`}}})();E.hash=`61d6ec8eabbd270e6378712714f01140`;var D=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`projectId`}],t=[{alias:null,args:[{fields:[{fields:[{kind:`Literal`,name:`entityType`,value:`vfolder`},{kind:`Variable`,name:`scopeId`,variableName:`projectId`},{kind:`Literal`,name:`scopeType`,value:`project`}],kind:`ObjectValue`,name:`target`}],kind:`ObjectValue`,name:`input`}],concreteType:`MyScopePermissionsPayload`,kind:`LinkedField`,name:`myScopePermissions`,plural:!1,selections:[{alias:null,args:null,concreteType:`ScopeEntityPermission`,kind:`LinkedField`,name:`item`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`permissions`,storageKey:null}],storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`FolderCreateModalPermissionQuery`,selections:t,type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`FolderCreateModalPermissionQuery`,selections:t},params:{cacheID:`7eb68cf6f19d5a704d5c3384481aeb3e`,id:null,metadata:{},name:`FolderCreateModalPermissionQuery`,operationKind:`query`,text:`query FolderCreateModalPermissionQuery(
  $projectId: UUID!
) {
  myScopePermissions(input: {target: {scopeType: "project", scopeId: $projectId, entityType: "vfolder"}}) {
    item {
      permissions
    }
  }
}
`}}})();D.hash=`8067e8be7c6d01e0f19603af09d11b76`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var O=e(t(),1),k=g(),A=a(),me=`skip_project_folder_confirm`,he=64,ge=650,j=({onRequestClose:e,project:t,initialValidate:n=!1,initialValues:a={},folderType:l,alertMessage:g,autoMountScopeType:w=`PROJECT`,autoMountUser:E,...D})=>{"use memo";let{t:k}=m(),{token:j}=u(),{logger:M}=te(),{getErrorMessage:N}=de(),P=(0,O.useRef)(null),F=i(),[ye,I]=(0,O.useState)(null),L=t??ye,{personalProject:R}=le(),be=!!L&&L.id!==(R==null?void 0:R.id)&&l!==`model_project`,z=be&&!(F!=null&&F.is_superadmin),[B,xe]=(0,O.useState)(null),V=be?z?(B==null?void 0:B.projectId)===(L==null?void 0:L.id)?B==null?void 0:B.canCreate:void 0:!0:void 0,[Se,Ce]=ce(`userConfig`,me),we=!!Se,[Te,H]=(0,O.useState)(!1),[U,W]=(0,O.useState)(!1),[Ee,G]=(0,O.useState)(!1),[De,K]=(0,O.useState)(!1),{upsertNotification:q}=r(),Oe={name:``,host:void 0,group:t==null?void 0:t.id,usage_mode:`general`,cloneable:!1,auto_mount_enabled:!1,auto_mount_destination:``,auto_mount_subpath:`.`,auto_mount_permission:`READ_WRITE`},ke=l===`model_project`,J=w===`USER`,Y=L?J?{scopeType:`user`,scopeId:(E==null?void 0:E.id)??F.user_uuid}:{scopeType:`project`,scopeId:L.id}:null,X=Y?`${Y.scopeType}:${Y.scopeId}`:null,[Z,Ae]=(0,O.useState)(null),Q=Z&&Z.key===X?Z.canCreate:void 0,je=l===`model_project`?{usage_mode:`model`,cloneable:!0}:void 0,Me={...Oe,...a,...je,...t?{group:t.id}:{}},Ne=h(pe),Pe=h(T),$=async()=>{let t;try{var n;t=await((n=P.current)==null?void 0:n.validateFields())}catch(e){M.error(e);return}if(!t)return;let r=t.name,i=Q===!0&&!!t.auto_mount_enabled,a;try{a=await Ne({projectId:(L==null?void 0:L.id)??t.group??``,input:{name:r,host:t.host??null,cloneable:!!t.cloneable,usageMode:t.usage_mode===`model`?`MODEL`:`GENERAL`,permission:`READ_ONLY`}}).then(e=>{var t;return e==null||(t=e.createVFolderInProject)==null?void 0:t.vfolder})}catch(e){let t=Array.isArray(e)?o(e,`message`).join(`
`):e instanceof Error?N(e):void 0;q({key:`folder-create-failure-${r}-${Date.now()}`,type:`error`,icon:`folder`,message:`${k(`general.Folder`)}: ${r}`,description:k(`data.folders.FolderCreationFailed`),extraDescription:t,open:!0}),M.error(e);return}let s,c;if(i&&a&&Y){var l;await Pe({input:{scope:{scopeType:Y.scopeType===`user`?`USER`:`PROJECT`,scopeId:Y.scopeId},vfolderId:a.entityId,mountDestination:(t.auto_mount_destination??``).trim(),subpath:((l=t.auto_mount_subpath)==null?void 0:l.trim())||`.`,mountPermission:t.auto_mount_permission??`READ_WRITE`}}).then(e=>{var t;c=e==null||(t=e.createVfolderAutoMount)==null?void 0:t.vfolderAutoMount}).catch(e=>{M.error(e),s=N(e)})}q(a?{key:`folder-create-success-${a.entityId}`,icon:`folder`,node:a.notificationFrgmt,...s===void 0?{description:k(`data.folders.FolderCreated`)}:{type:`warning`,description:k(`autoMount.AutoMountFailedAfterCreation`),extraDescription:s},open:!0}:{key:`folder-create-success-${r}-${Date.now()}`,icon:`folder`,message:`${k(`general.Folder`)}: ${r}`,description:k(`data.folders.FolderCreated`),open:!0}),e(a,c)};return(0,A.jsxs)(A.Fragment,{children:[(0,A.jsxs)(ie,{isOpen:D.open,onOpenChange:t=>{t||e()},title:k(`data.CreateANewStorageFolder`),maskClosable:!1,unmountOnClose:!0,footer:(0,A.jsxs)(f,{justify:`end`,gap:2,children:[(0,A.jsx)(d,{variant:`secondary`,label:k(`button.Cancel`),onClick:()=>{e()}}),(0,A.jsx)(d,{variant:`primary`,label:k(`data.Create`),isDisabled:V===!1,isLoading:De,clickAction:async()=>{if(V&&!we){var e;await((e=P.current)==null?void 0:e.validateFields().then(()=>!0).catch(()=>!1))&&H(!0)}else await $()},"data-testid":`create-folder-button`})]}),width:ge,...D,afterOpenChange:e=>{if(e&&(I(null),n)){var t;(t=P.current)==null||t.validateFields()}},children:[Y&&X?(0,A.jsx)(O.Suspense,{fallback:null,children:(0,A.jsx)(_e,{scopeType:Y.scopeType,scopeId:Y.scopeId,onResolved:e=>{if(Ae({key:X,canCreate:e}),!e){var t;(t=P.current)==null||t.setFieldValue(`auto_mount_enabled`,!1)}}})}):null,z&&L?(0,A.jsx)(O.Suspense,{fallback:null,children:(0,A.jsx)(ve,{projectId:L.id,onResolved:e=>xe({projectId:L.id,canCreate:e})})}):null,V===void 0?null:(0,A.jsx)(`div`,{style:{marginBottom:j(`--spacing-5`)},children:(0,A.jsx)(v,{role:`status`,status:V?`info`:`warning`,title:k(V?`data.folders.SharedProjectFolderVisibleToMembers`:`data.folders.NoPermissionToCreateFolderInProject`),container:`section`,endContent:R!=null&&R.name?(0,A.jsx)(d,{variant:`secondary`,size:`sm`,label:k(`data.folders.FolderCreationOpenPersonalProject`),onClick:()=>{window.open(ue(`project`,`data`,R.name),`_blank`,`noopener,noreferrer`)}}):void 0})}),g?(0,A.jsx)(`div`,{style:{marginBottom:j(`--spacing-5`)},children:(0,A.jsx)(v,{role:`alert`,status:`warning`,title:g,container:`section`})}):null,(0,A.jsx)(p,{align:`stretch`,style:{paddingLeft:j(`--spacing-5`),paddingRight:j(`--spacing-5`),paddingTop:g?0:j(`--spacing-5`)},children:(0,A.jsxs)(S,{ref:P,initialValues:Me,labelCol:{span:8},labelAlign:`left`,children:[t===null&&(0,A.jsxs)(A.Fragment,{children:[(0,A.jsx)(C,{label:k(`data.folders.TargetProject`),name:`group`,layout:`horizontal`,required:!0,rules:[{required:!0,message:k(`data.folders.TargetProjectRequired`)}],children:(0,A.jsx)(O.Suspense,{fallback:(0,A.jsx)(_,{loading:!0,disabled:!0}),children:(0,A.jsx)(fe,{"data-testid":`folder-create-project-select`,domain:F._config.domainName,onSelectProject:e=>{var t,n;I({id:e.projectId,name:e.projectName}),(t=P.current)==null||t.setFieldValue(`group`,e.projectId),(n=P.current)==null||n.validateFields([`group`])}})})}),(0,A.jsx)(ee,{style:{marginBottom:j(`--spacing-6`)}})]}),(0,A.jsx)(C,{label:k(`data.Foldername`),name:`name`,layout:`horizontal`,required:!0,rules:[{pattern:/^[a-zA-Z0-9-_.]+$/,message:k(`data.AllowsLettersNumbersAnd-_Dot`)},{max:he,message:k(`data.FolderNameTooLong`)},()=>({validator(e,t){return s(t)?Promise.reject(Error(k(`data.FolderNameRequired`))):c(t,`.`)?Promise.reject(Error(k(`data.FolderNameCannotStartWithDot`))):Promise.resolve()}})],children:(0,A.jsx)(x,{"aria-label":k(`data.Foldername`),placeholder:k(`maxLength.64chars`)})}),(0,A.jsx)(C,{label:k(`data.UsageMode`),name:`usage_mode`,layout:`horizontal`,required:!0,children:(0,A.jsxs)(se,{"aria-label":k(`data.UsageMode`),disabled:ke,orientation:`horizontal`,children:[(0,A.jsx)(y,{value:`general`,label:k(`data.General`),"data-testid":`general-usage-mode`}),(0,A.jsx)(y,{value:`model`,label:k(`data.Models`),"data-testid":`model-usage-mode`})]})}),(0,A.jsx)(C,{label:k(`data.folders.Location`),name:`host`,layout:`horizontal`,required:!0,children:(0,A.jsx)(O.Suspense,{fallback:(0,A.jsx)(_,{loading:!0,disabled:!0}),children:(0,A.jsx)(oe,{onChange:e=>{var t;(t=P.current)==null||t.setFieldValue(`host`,e)},showUsageStatus:!0,autoSelectType:`usage`,showSearch:!0})})}),t!==null&&(0,A.jsx)(S.Item,{hidden:!0,name:`group`}),(0,A.jsx)(S.Item,{dependencies:[`usage_mode`],noStyle:!0,children:({getFieldValue:e})=>e(`usage_mode`)===`model`&&(0,A.jsx)(A.Fragment,{children:(0,A.jsx)(C,{label:k(`data.folders.Cloneable`),name:`cloneable`,layout:`horizontal`,children:(0,A.jsx)(b,{"aria-label":k(`data.folders.Cloneable`)})})})}),(0,A.jsxs)(p,{className:`bai-collapsible-section`,align:`stretch`,"data-testid":`folder-create-auto-mount-section`,children:[(0,A.jsxs)(f,{className:`bai-toggle-section__header`,justify:`between`,vAlign:`center`,children:[(0,A.jsxs)(f,{gap:1,vAlign:`center`,children:[(0,A.jsx)(re,{strong:!0,children:k(`autoMount.AutoMountSettings`)}),(0,A.jsx)(ne,{title:k(J?`autoMount.AutoMountInUserSessionsDesc`:`autoMount.AutoMountInSessionsDesc`)})]}),(0,A.jsx)(S.Item,{name:`auto_mount_enabled`,noStyle:!0,children:(0,A.jsx)(b,{"aria-label":k(`autoMount.AutoMountSettings`),isLoading:!!Y&&Q===void 0,disabled:Q!==!0,disabledMessage:Q===!1?k(J?`autoMount.NoPermissionToSetAutoMount`:`autoMount.NoPermissionToSetProjectAutoMount`):void 0})})]}),(0,A.jsx)(S.Item,{dependencies:[`auto_mount_enabled`],noStyle:!0,children:({getFieldValue:e})=>e(`auto_mount_enabled`)&&(0,A.jsxs)(p,{className:`bai-toggle-section__content`,align:`stretch`,children:[J&&E&&E.id!==F.user_uuid?(0,A.jsx)(v,{status:`warning`,title:k(`autoMount.SetOnOtherUserAutoMount`,{email:E.email??E.id})}):null,(0,A.jsx)(C,{label:k(`autoMount.MountDestination`),tooltip:k(`autoMount.MountDestinationDesc`),name:`auto_mount_destination`,layout:`horizontal`,required:!0,rules:[{required:!0,whitespace:!0,message:k(`autoMount.PleaseEnterMountDestination`)}],children:(0,A.jsx)(x,{"aria-label":k(`autoMount.MountDestination`),placeholder:`/home/work/data`})}),(0,A.jsx)(C,{label:k(`autoMount.Subpath`),tooltip:k(`autoMount.SubpathDesc`),name:`auto_mount_subpath`,layout:`horizontal`,children:(0,A.jsx)(x,{"aria-label":k(`autoMount.Subpath`),placeholder:`.`})}),(0,A.jsx)(C,{label:k(`autoMount.MountPermission`),name:`auto_mount_permission`,layout:`horizontal`,required:!0,children:(0,A.jsx)(_,{showSearch:!1,"aria-label":k(`autoMount.MountPermission`),options:[{value:`READ_ONLY`,label:k(`data.ReadOnly`)},{value:`READ_WRITE`,label:k(`data.ReadWrite`)},{value:`RW_DELETE`,label:k(`autoMount.ReadWriteDelete`)}]})})]})})]})]})})]}),(0,A.jsx)(ie,{open:Te,title:k(`data.CreateANewStorageFolder`),okText:k(`data.Create`),confirmLoading:Ee,unmountOnClose:!0,onCancel:()=>{H(!1),W(!1)},onOk:async()=>{G(!0);try{U&&await Ce(!0).catch(e=>M.error(e))}finally{G(!1)}H(!1),K(!0);try{await $()}finally{K(!1)}},"data-testid":`shared-folder-confirm-modal`,children:(0,A.jsxs)(p,{align:`stretch`,gap:3,children:[(0,A.jsx)(re,{children:k(`data.folders.ConfirmCreateFolderVisibleToMembers`)}),(0,A.jsx)(ae,{value:U,onChange:e=>W(!!e),children:k(`data.folders.DontAskAgain`)})]})})]})},_e=e=>{"use memo";let t=(0,w.c)(15),{scopeType:n,scopeId:r,onResolved:i}=e,a;t[0]!==r||t[1]!==n?(a={scopeType:n,scopeId:r},t[0]=r,t[1]=n,t[2]=a):a=t[2];let o;t[3]===Symbol.for(`react.memo_cache_sentinel`)?(o={fetchPolicy:`store-and-network`},t[3]=o):o=t[3];let{myScopePermissions:s}=(0,k.useLazyLoadQuery)(E,a,o),c;t[4]===(s==null?void 0:s.item.permissions)?c=t[5]:(c=l(s==null?void 0:s.item.permissions,`CREATE`),t[4]=s==null?void 0:s.item.permissions,t[5]=c);let u=c,d;t[6]!==u||t[7]!==i?(d=()=>i(u),t[6]=u,t[7]=i,t[8]=d):d=t[8];let f=(0,O.useEffectEvent)(d),p;t[9]===f?p=t[10]:(p=()=>{f()},t[9]=f,t[10]=p);let m;return t[11]!==u||t[12]!==r||t[13]!==n?(m=[n,r,u],t[11]=u,t[12]=r,t[13]=n,t[14]=m):m=t[14],(0,O.useEffect)(p,m),null},ve=e=>{"use memo";let t=(0,w.c)(13),{projectId:n,onResolved:r}=e,i;t[0]===n?i=t[1]:(i={projectId:n},t[0]=n,t[1]=i);let a;t[2]===Symbol.for(`react.memo_cache_sentinel`)?(a={fetchPolicy:`store-and-network`},t[2]=a):a=t[2];let{myScopePermissions:o}=(0,k.useLazyLoadQuery)(D,i,a),s;t[3]===(o==null?void 0:o.item.permissions)?s=t[4]:(s=l(o==null?void 0:o.item.permissions,`CREATE`),t[3]=o==null?void 0:o.item.permissions,t[4]=s);let c=s,u;t[5]!==c||t[6]!==r?(u=()=>r(c),t[5]=c,t[6]=r,t[7]=u):u=t[7];let d=(0,O.useEffectEvent)(u),f;t[8]===d?f=t[9]:(f=()=>{d()},t[8]=d,t[9]=f);let p;return t[10]!==c||t[11]!==n?(p=[n,c],t[10]=c,t[11]=n,t[12]=p):p=t[12],(0,O.useEffect)(f,p),null};export{j as t};

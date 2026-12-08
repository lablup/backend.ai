import{a as e}from"./rolldown-runtime-BWaJ3C7D.js";import{a as t,i as n,r}from"./framework-CVPMN6D0.js";import{H as i}from"./helper-D7yU-Rze.js";import{Et as a,P as o,Pn as s,X as c,Zt as l,cr as u,in as d,ir as f,jn as p,m,rr as ee}from"./ui-DN0-KC5t.js";import{v as te}from"./lodash-sjKXaic9.js";import{Li as h,_i as g,b as _,gi as v,ln as ne,xs as re}from"./astryx-Bz8_Hhsn.js";import{t as ie}from"./i18n-tvR15jpE.js";import{t as y}from"./relay-B3Lw2zIC.js";import{t as b}from"./BAISelect-BGQL7HgM.js";import{t as ae}from"./BAIQuestionIconWithTooltip-BnLpKvRC.js";import{t as oe}from"./CheckboxInput-coELvT6C.js";import{t as se}from"./StorageSelect-CGxyXQ4s.js";import{t as x}from"./RadioListItem-Cy-93d5Z.js";import{t as ce}from"./collapsible-section-CfFfBOix.js";import{t as S}from"./Switch-frytYDC2.js";import{u as le}from"./DefaultProviders-CA85cwHm.js";import{o as ue}from"./useAppConfig-oKV--KZ2.js";import"./form-engine-CTctFvnP.js";import{F as de,g as fe}from"./index-DmgHpAuW.js";import{t as pe}from"./ProjectSelectForAdminPage-BxU_foWH.js";var C=n(),w=(function(){var e={defaultValue:null,kind:`LocalArgument`,name:`input`},t={defaultValue:null,kind:`LocalArgument`,name:`projectId`},n=[{kind:`Variable`,name:`input`,variableName:`input`},{kind:`Variable`,name:`projectId`,variableName:`projectId`}],r={alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},i={alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},a={alias:`vfolderStatus`,args:null,kind:`ScalarField`,name:`status`,storageKey:null},o={alias:null,args:null,kind:`ScalarField`,name:`host`,storageKey:null},s={alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null},c={alias:null,args:null,concreteType:`VFolderMetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[s,{alias:null,args:null,kind:`ScalarField`,name:`usageMode`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`quotaScopeId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cloneable`,storageKey:null}],storageKey:null},l={alias:null,args:null,concreteType:`VFolderAccessControlInfo`,kind:`LinkedField`,name:`accessControl`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`permission`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`ownershipType`,storageKey:null}],storageKey:null},u={alias:null,args:null,concreteType:`VFolderOwnershipInfo`,kind:`LinkedField`,name:`ownership`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`userId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`projectId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`creatorEmail`,storageKey:null}],storageKey:null},d={alias:null,args:null,kind:`ScalarField`,name:`__typename`,storageKey:null},f={alias:null,args:null,kind:`ScalarField`,name:`status`,storageKey:null},p={alias:null,args:null,kind:`ScalarField`,name:`row_id`,storageKey:null};return{fragment:{argumentDefinitions:[e,t],kind:`Fragment`,metadata:null,name:`FolderCreateModalProjectMutation`,selections:[{alias:null,args:n,concreteType:`CreateVFolderV2Payload`,kind:`LinkedField`,name:`createVFolderInProject`,plural:!1,selections:[{alias:null,args:null,concreteType:`VFolder`,kind:`LinkedField`,name:`vfolder`,plural:!1,selections:[r,i,a,o,c,l,u,{fragment:{kind:`InlineFragment`,selections:[{args:null,kind:`FragmentSpread`,name:`BAINodeNotificationItemFragment`}],type:`Node`,abstractKey:`__isNode`},kind:`AliasedInlineFragmentSpread`,name:`notificationFrgmt`}],storageKey:null}],storageKey:null}],type:`Mutation`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[t,e],kind:`Operation`,name:`FolderCreateModalProjectMutation`,selections:[{alias:null,args:n,concreteType:`CreateVFolderV2Payload`,kind:`LinkedField`,name:`createVFolderInProject`,plural:!1,selections:[{alias:null,args:null,concreteType:`VFolder`,kind:`LinkedField`,name:`vfolder`,plural:!1,selections:[r,i,a,o,c,l,u,{kind:`InlineFragment`,selections:[{kind:`InlineFragment`,selections:[d,f,s,p,{alias:null,args:null,kind:`ScalarField`,name:`status_info`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`status_data`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`type`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`access_key`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`service_ports`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`commit_status`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`user_id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`scaling_group`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`project_id`,storageKey:null},{alias:null,args:null,concreteType:`KernelConnection`,kind:`LinkedField`,name:`kernel_nodes`,plural:!1,selections:[{alias:null,args:null,concreteType:`KernelEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`KernelNode`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`container_id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`agent_id`,storageKey:null},r,p,{alias:null,args:null,kind:`ScalarField`,name:`cluster_idx`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_role`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_hostname`,storageKey:null},f],storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`vfolder_mounts`,storageKey:null},{alias:null,args:null,concreteType:`VirtualFolderConnection`,kind:`LinkedField`,name:`vfolder_nodes`,plural:!1,selections:[{alias:null,args:null,concreteType:`VirtualFolderEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`VirtualFolderNode`,kind:`LinkedField`,name:`node`,plural:!1,selections:[s,r],storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`queue_position`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_size`,storageKey:null}],type:`ComputeSessionNode`,abstractKey:null},{kind:`InlineFragment`,selections:[d],type:`VFolder`,abstractKey:null},{kind:`InlineFragment`,selections:[d,f,p,s],type:`VirtualFolderNode`,abstractKey:null}],type:`Node`,abstractKey:`__isNode`}],storageKey:null}],storageKey:null}]},params:{cacheID:`7c55826b566b7f0947031349a552a024`,id:null,metadata:{},name:`FolderCreateModalProjectMutation`,operationKind:`mutation`,text:`mutation FolderCreateModalProjectMutation(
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
`}}})();w.hash=`b957b5b5e9481ee28c655e04b441eb44`;var T=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`input`}],t=[{alias:null,args:[{kind:`Variable`,name:`input`,variableName:`input`}],concreteType:`CreateVFolderAutoMountPayload`,kind:`LinkedField`,name:`createVfolderAutoMount`,plural:!1,selections:[{alias:null,args:null,concreteType:`VFolderAutoMount`,kind:`LinkedField`,name:`vfolderAutoMount`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null}],storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`FolderCreateModalAutoMountMutation`,selections:t,type:`Mutation`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`FolderCreateModalAutoMountMutation`,selections:t},params:{cacheID:`2394efd0d279bb1edaf16288f39c97a9`,id:null,metadata:{},name:`FolderCreateModalAutoMountMutation`,operationKind:`mutation`,text:`mutation FolderCreateModalAutoMountMutation(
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
var O=e(t(),1),k=y(),A=r(),me=`skip_project_folder_confirm`,he=64,ge=650,j=({onRequestClose:e,project:t,showProjectSelect:n=!1,projectSelectTooltip:r,initialValidate:f=!1,initialValues:y={},folderType:C,alertMessage:E,autoMountScopeType:D=`PROJECT`,autoMountUser:k,...j})=>{"use memo";let{t:M}=ie(),{token:ye}=re(),{logger:N}=l(),{getErrorMessage:P}=d(),F=(0,O.useRef)(null),I=i(),[be,L]=(0,O.useState)(null),R=t??be,xe=t===null||n,{personalProject:z}=fe(),B=!!R&&R.id!==(z==null?void 0:z.id)&&C!==`model_project`,V=B&&!(I!=null&&I.is_superadmin),[H,Se]=(0,O.useState)(null),U=B?V?(H==null?void 0:H.projectId)===(R==null?void 0:R.id)?H==null?void 0:H.canCreate:void 0:!0:void 0,Ce=U!==void 0||!!E,[we,Te]=ue(`userConfig`,me),Ee=!!we,[De,W]=(0,O.useState)(!1),[G,K]=(0,O.useState)(!1),[Oe,q]=(0,O.useState)(!1),[ke,Ae]=(0,O.useState)(!1),{upsertNotification:je}=le(),Me={name:``,host:void 0,group:t==null?void 0:t.id,usage_mode:`general`,cloneable:!1,auto_mount_enabled:!1,auto_mount_destination:``,auto_mount_subpath:`.`,auto_mount_permission:`READ_WRITE`},Ne=C===`model_project`,J=D===`USER`,Y=R?J?{scopeType:`user`,scopeId:(k==null?void 0:k.id)??I.user_uuid}:{scopeType:`project`,scopeId:R.id}:null,X=Y?`${Y.scopeType}:${Y.scopeId}`:null,[Z,Pe]=(0,O.useState)(null),Q=Z&&Z.key===X?Z.canCreate:void 0,Fe=C===`model_project`?{usage_mode:`model`,cloneable:!0}:void 0,Ie={...Me,...y,...Fe,...t?{group:t.id}:{}},Le=a(w),Re=a(T),$=async()=>{let t;try{var n;t=await((n=F.current)==null?void 0:n.validateFields())}catch(e){N.error(e);return}if(!t)return;let r=t.name,i=Q===!0&&!!t.auto_mount_enabled,a;try{a=await Le({projectId:(R==null?void 0:R.id)??t.group??``,input:{name:r,host:t.host??null,cloneable:!!t.cloneable,usageMode:t.usage_mode===`model`?`MODEL`:`GENERAL`,permission:`READ_ONLY`}}).then(e=>{var t;return e==null||(t=e.createVFolderInProject)==null?void 0:t.vfolder})}catch(e){let t=Array.isArray(e)?u(e,`message`).join(`
`):e instanceof Error?P(e):void 0;je({key:`folder-create-failure-${r}-${Date.now()}`,type:`error`,icon:`folder`,message:`${M(`general.Folder`)}: ${r}`,description:M(`data.folders.FolderCreationFailed`),extraDescription:t,open:!0}),N.error(e);return}let o,s;if(i&&a&&Y){var c;await Re({input:{scope:{scopeType:Y.scopeType===`user`?`USER`:`PROJECT`,scopeId:Y.scopeId},vfolderId:a.entityId,mountDestination:(t.auto_mount_destination??``).trim(),subpath:((c=t.auto_mount_subpath)==null?void 0:c.trim())||`.`,mountPermission:t.auto_mount_permission??`READ_WRITE`}}).then(e=>{var t;s=e==null||(t=e.createVfolderAutoMount)==null?void 0:t.vfolderAutoMount}).catch(e=>{N.error(e),o=P(e)})}je(a?{key:`folder-create-success-${a.entityId}`,icon:`folder`,node:a.notificationFrgmt,...o===void 0?{description:M(`data.folders.FolderCreated`)}:{type:`warning`,description:M(`autoMount.AutoMountFailedAfterCreation`),extraDescription:o},open:!0}:{key:`folder-create-success-${r}-${Date.now()}`,icon:`folder`,message:`${M(`general.Folder`)}: ${r}`,description:M(`data.folders.FolderCreated`),open:!0}),e(a,s)};return(0,A.jsxs)(A.Fragment,{children:[(0,A.jsxs)(o,{isOpen:j.open,onOpenChange:t=>{t||e()},title:M(`data.CreateANewStorageFolder`),maskClosable:!1,unmountOnClose:!0,footer:(0,A.jsxs)(g,{justify:`end`,gap:2,children:[(0,A.jsx)(h,{variant:`secondary`,label:M(`button.Cancel`),onClick:()=>{e()}}),(0,A.jsx)(h,{variant:`primary`,label:M(`data.Create`),isDisabled:U===!1,isLoading:ke,clickAction:async()=>{if(U&&!Ee){var e;await((e=F.current)==null?void 0:e.validateFields().then(()=>!0).catch(()=>!1))&&W(!0)}else await $()},"data-testid":`create-folder-button`})]}),width:ge,...j,afterOpenChange:e=>{if(e&&(L(null),f)){var t;(t=F.current)==null||t.validateFields()}},children:[Y&&X?(0,A.jsx)(O.Suspense,{fallback:null,children:(0,A.jsx)(_e,{scopeType:Y.scopeType,scopeId:Y.scopeId,onResolved:e=>{if(Pe({key:X,canCreate:e}),!e){var t;(t=F.current)==null||t.setFieldValue(`auto_mount_enabled`,!1)}}})}):null,V&&R?(0,A.jsx)(O.Suspense,{fallback:null,children:(0,A.jsx)(ve,{projectId:R.id,onResolved:e=>Se({projectId:R.id,canCreate:e})})}):null,(0,A.jsxs)(v,{align:`stretch`,gap:5,children:[Ce?(0,A.jsxs)(v,{align:`stretch`,gap:5,children:[U===void 0?null:(0,A.jsx)(_,{role:`status`,status:U?`info`:`warning`,title:U?M(`data.folders.SharedProjectFolderVisibleToMembers`,{projectName:R==null?void 0:R.name}):M(`data.folders.NoPermissionToCreateFolderInProject`),endContent:z!=null&&z.name?(0,A.jsx)(h,{variant:`secondary`,size:`sm`,label:M(`data.folders.FolderCreationOpenPersonalProject`),onClick:()=>{window.open(de(`project`,`data`,z.name),`_blank`,`noopener,noreferrer`)}}):void 0}),E?(0,A.jsx)(_,{role:`alert`,status:`warning`,title:E}):null]}):null,(0,A.jsxs)(p,{ref:F,initialValues:Ie,labelCol:{span:8},labelAlign:`left`,children:[xe&&(0,A.jsxs)(A.Fragment,{children:[(0,A.jsx)(s,{label:M(`data.folders.TargetProject`),name:t===null?`group`:void 0,layout:`horizontal`,required:!0,tooltip:r,rules:t===null?[{required:!0,message:M(`data.folders.TargetProjectRequired`)}]:void 0,children:t?(0,A.jsx)(b,{"data-testid":`folder-create-locked-project-select`,"aria-label":M(`data.folders.TargetProject`),disabled:!0,disabledMessage:typeof r==`string`?r:void 0,value:t.id,options:[{value:t.id,label:t.name}]}):(0,A.jsx)(O.Suspense,{fallback:(0,A.jsx)(b,{loading:!0,disabled:!0}),children:(0,A.jsx)(pe,{"data-testid":`folder-create-project-select`,domain:I._config.domainName,onSelectProject:e=>{var t,n;L({id:e.projectId,name:e.projectName}),(t=F.current)==null||t.setFieldValue(`group`,e.projectId),(n=F.current)==null||n.validateFields([`group`])}})})}),(0,A.jsx)(ne,{style:{marginBottom:ye(`--spacing-6`)}})]}),(0,A.jsx)(s,{label:M(`data.Foldername`),name:`name`,layout:`horizontal`,required:!0,rules:[{pattern:/^[a-zA-Z0-9-_.]+$/,message:M(`data.AllowsLettersNumbersAnd-_Dot`)},{max:he,message:M(`data.FolderNameTooLong`)},()=>({validator(e,t){return ee(t)?Promise.reject(Error(M(`data.FolderNameRequired`))):te(t,`.`)?Promise.reject(Error(M(`data.FolderNameCannotStartWithDot`))):Promise.resolve()}})],children:(0,A.jsx)(m,{"aria-label":M(`data.Foldername`),placeholder:M(`maxLength.64chars`)})}),(0,A.jsx)(s,{label:M(`data.UsageMode`),name:`usage_mode`,layout:`horizontal`,required:!0,children:(0,A.jsxs)(ce,{"aria-label":M(`data.UsageMode`),disabled:Ne,orientation:`horizontal`,children:[(0,A.jsx)(x,{value:`general`,label:M(`data.General`),"data-testid":`general-usage-mode`}),(0,A.jsx)(x,{value:`model`,label:M(`data.Models`),"data-testid":`model-usage-mode`})]})}),(0,A.jsx)(s,{label:M(`data.folders.Location`),name:`host`,layout:`horizontal`,required:!0,children:(0,A.jsx)(O.Suspense,{fallback:(0,A.jsx)(b,{loading:!0,disabled:!0}),children:(0,A.jsx)(se,{onChange:e=>{var t;(t=F.current)==null||t.setFieldValue(`host`,e)},showUsageStatus:!0,autoSelectType:`usage`,showSearch:!0})})}),t!==null&&(0,A.jsx)(p.Item,{hidden:!0,name:`group`}),(0,A.jsx)(p.Item,{dependencies:[`usage_mode`],noStyle:!0,children:({getFieldValue:e})=>e(`usage_mode`)===`model`&&(0,A.jsx)(A.Fragment,{children:(0,A.jsx)(s,{label:M(`data.folders.Cloneable`),name:`cloneable`,layout:`horizontal`,children:(0,A.jsx)(S,{"aria-label":M(`data.folders.Cloneable`)})})})}),(0,A.jsxs)(v,{className:`bai-collapsible-section`,align:`stretch`,"data-testid":`folder-create-auto-mount-section`,children:[(0,A.jsxs)(g,{className:`bai-toggle-section__header`,justify:`between`,vAlign:`center`,children:[(0,A.jsxs)(g,{gap:1,vAlign:`center`,children:[(0,A.jsx)(c,{strong:!0,children:M(`autoMount.AutoMountSettings`)}),(0,A.jsx)(ae,{title:M(J?`autoMount.AutoMountInUserSessionsDesc`:`autoMount.AutoMountInSessionsDesc`)})]}),(0,A.jsx)(p.Item,{name:`auto_mount_enabled`,noStyle:!0,children:(0,A.jsx)(S,{"aria-label":M(`autoMount.AutoMountSettings`),isLoading:!!Y&&Q===void 0,disabled:Q!==!0,disabledMessage:Q===!1?M(J?`autoMount.NoPermissionToSetAutoMount`:`autoMount.NoPermissionToSetProjectAutoMount`):void 0})})]}),(0,A.jsx)(p.Item,{dependencies:[`auto_mount_enabled`],noStyle:!0,children:({getFieldValue:e})=>e(`auto_mount_enabled`)&&(0,A.jsxs)(v,{className:`bai-toggle-section__content`,align:`stretch`,children:[J&&k&&k.id!==I.user_uuid?(0,A.jsx)(_,{status:`warning`,title:M(`autoMount.SetOnOtherUserAutoMount`,{email:k.email??k.id})}):null,(0,A.jsx)(s,{label:M(`autoMount.MountDestination`),tooltip:M(`autoMount.MountDestinationDesc`),name:`auto_mount_destination`,layout:`horizontal`,required:!0,rules:[{required:!0,whitespace:!0,message:M(`autoMount.PleaseEnterMountDestination`)}],children:(0,A.jsx)(m,{"aria-label":M(`autoMount.MountDestination`),placeholder:`/home/work/data`})}),(0,A.jsx)(s,{label:M(`autoMount.Subpath`),tooltip:M(`autoMount.SubpathDesc`),name:`auto_mount_subpath`,layout:`horizontal`,children:(0,A.jsx)(m,{"aria-label":M(`autoMount.Subpath`),placeholder:`.`})}),(0,A.jsx)(s,{label:M(`autoMount.MountPermission`),name:`auto_mount_permission`,layout:`horizontal`,required:!0,children:(0,A.jsx)(b,{showSearch:!1,"aria-label":M(`autoMount.MountPermission`),options:[{value:`READ_ONLY`,label:M(`data.ReadOnly`)},{value:`READ_WRITE`,label:M(`data.ReadWrite`)},{value:`RW_DELETE`,label:M(`autoMount.ReadWriteDelete`)}]})})]})})]})]})]})]}),(0,A.jsx)(o,{open:De,title:M(`data.CreateANewStorageFolder`),okText:M(`data.Create`),confirmLoading:Oe,unmountOnClose:!0,onCancel:()=>{W(!1),K(!1)},onOk:async()=>{q(!0);try{G&&await Te(!0).catch(e=>N.error(e))}finally{q(!1)}W(!1),Ae(!0);try{await $()}finally{Ae(!1)}},"data-testid":`shared-folder-confirm-modal`,children:(0,A.jsxs)(v,{align:`stretch`,gap:3,children:[(0,A.jsx)(c,{children:M(`data.folders.ConfirmCreateFolderVisibleToMembers`,{projectName:R==null?void 0:R.name})}),(0,A.jsx)(oe,{value:G,onChange:e=>K(!!e),children:M(`data.folders.DontAskAgain`)})]})})]})},_e=e=>{"use memo";let t=(0,C.c)(15),{scopeType:n,scopeId:r,onResolved:i}=e,a;t[0]!==r||t[1]!==n?(a={scopeType:n,scopeId:r},t[0]=r,t[1]=n,t[2]=a):a=t[2];let o;t[3]===Symbol.for(`react.memo_cache_sentinel`)?(o={fetchPolicy:`store-and-network`},t[3]=o):o=t[3];let{myScopePermissions:s}=(0,k.useLazyLoadQuery)(E,a,o),c;t[4]===(s==null?void 0:s.item.permissions)?c=t[5]:(c=f(s==null?void 0:s.item.permissions,`CREATE`),t[4]=s==null?void 0:s.item.permissions,t[5]=c);let l=c,u;t[6]!==l||t[7]!==i?(u=()=>i(l),t[6]=l,t[7]=i,t[8]=u):u=t[8];let d=(0,O.useEffectEvent)(u),p;t[9]===d?p=t[10]:(p=()=>{d()},t[9]=d,t[10]=p);let m;return t[11]!==l||t[12]!==r||t[13]!==n?(m=[n,r,l],t[11]=l,t[12]=r,t[13]=n,t[14]=m):m=t[14],(0,O.useEffect)(p,m),null},ve=e=>{"use memo";let t=(0,C.c)(13),{projectId:n,onResolved:r}=e,i;t[0]===n?i=t[1]:(i={projectId:n},t[0]=n,t[1]=i);let a;t[2]===Symbol.for(`react.memo_cache_sentinel`)?(a={fetchPolicy:`store-and-network`},t[2]=a):a=t[2];let{myScopePermissions:o}=(0,k.useLazyLoadQuery)(D,i,a),s;t[3]===(o==null?void 0:o.item.permissions)?s=t[4]:(s=f(o==null?void 0:o.item.permissions,`CREATE`),t[3]=o==null?void 0:o.item.permissions,t[4]=s);let c=s,l;t[5]!==c||t[6]!==r?(l=()=>r(c),t[5]=c,t[6]=r,t[7]=l):l=t[7];let u=(0,O.useEffectEvent)(l),d;t[8]===u?d=t[9]:(d=()=>{u()},t[8]=u,t[9]=d);let p;return t[10]!==c||t[11]!==n?(p=[n,c],t[10]=c,t[11]=n,t[12]=p):p=t[12],(0,O.useEffect)(d,p),null};export{j as t};

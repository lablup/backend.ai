import{a as e}from"./rolldown-runtime-BWaJ3C7D.js";import{a as t,i as n,r}from"./framework-CVPMN6D0.js";import{H as i}from"./helper-DVZEHe3d.js";import{Et as a,In as o,Nn as s,P as c,Qt as l,X as u,an as d,ar as f,m as p,or as m,ur as ee}from"./ui-Cg3KFr3t.js";import{it as te,v as ne}from"./lodash-LTQY_IKb.js";import{Li as h,_i as g,b as _,gi as v,ln as re,xs as ie}from"./astryx-DnmuxL1V.js";import{t as ae}from"./i18n-tvR15jpE.js";import{t as oe}from"./relay-B3Lw2zIC.js";import{t as y}from"./BAISelect-CX3MInsH.js";import{t as se}from"./BAIQuestionIconWithTooltip-etZcS6QL.js";import{t as ce}from"./CheckboxInput-DQ2LTW1K.js";import{t as le}from"./StorageSelect-7x16ar7X.js";import{t as b}from"./RadioListItem-BcdmtVzk.js";import{t as x}from"./collapsible-section-D2PeTzgl.js";import{t as S}from"./Switch-_Ma8Ljuo.js";import{u as ue}from"./DefaultProviders-CzhMJg0D.js";import{o as de}from"./useAppConfig-B4odP0k5.js";import"./form-engine-C0dmDI3A.js";import{I as fe,g as pe}from"./index-DaK1R0r2.js";import{t as me}from"./ProjectSelectForAdminPage-D0jWkGeP.js";var C=n(),he=(function(){var e={defaultValue:null,kind:`LocalArgument`,name:`input`},t={defaultValue:null,kind:`LocalArgument`,name:`projectId`},n=[{kind:`Variable`,name:`input`,variableName:`input`},{kind:`Variable`,name:`projectId`,variableName:`projectId`}],r={alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},i={alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},a={alias:`vfolderStatus`,args:null,kind:`ScalarField`,name:`status`,storageKey:null},o={alias:null,args:null,kind:`ScalarField`,name:`host`,storageKey:null},s={alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null},c={alias:null,args:null,concreteType:`VFolderMetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[s,{alias:null,args:null,kind:`ScalarField`,name:`usageMode`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`quotaScopeId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cloneable`,storageKey:null}],storageKey:null},l={alias:null,args:null,concreteType:`VFolderAccessControlInfo`,kind:`LinkedField`,name:`accessControl`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`permission`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`ownershipType`,storageKey:null}],storageKey:null},u={alias:null,args:null,concreteType:`VFolderOwnershipInfo`,kind:`LinkedField`,name:`ownership`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`userId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`projectId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`creatorEmail`,storageKey:null}],storageKey:null},d={alias:null,args:null,kind:`ScalarField`,name:`__typename`,storageKey:null},f={alias:null,args:null,kind:`ScalarField`,name:`status`,storageKey:null},p={alias:null,args:null,kind:`ScalarField`,name:`row_id`,storageKey:null};return{fragment:{argumentDefinitions:[e,t],kind:`Fragment`,metadata:null,name:`FolderCreateModalProjectMutation`,selections:[{alias:null,args:n,concreteType:`CreateVFolderV2Payload`,kind:`LinkedField`,name:`createVFolderInProject`,plural:!1,selections:[{alias:null,args:null,concreteType:`VFolder`,kind:`LinkedField`,name:`vfolder`,plural:!1,selections:[r,i,a,o,c,l,u,{fragment:{kind:`InlineFragment`,selections:[{args:null,kind:`FragmentSpread`,name:`BAINodeNotificationItemFragment`}],type:`Node`,abstractKey:`__isNode`},kind:`AliasedInlineFragmentSpread`,name:`notificationFrgmt`}],storageKey:null}],storageKey:null}],type:`Mutation`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[t,e],kind:`Operation`,name:`FolderCreateModalProjectMutation`,selections:[{alias:null,args:n,concreteType:`CreateVFolderV2Payload`,kind:`LinkedField`,name:`createVFolderInProject`,plural:!1,selections:[{alias:null,args:null,concreteType:`VFolder`,kind:`LinkedField`,name:`vfolder`,plural:!1,selections:[r,i,a,o,c,l,u,{kind:`InlineFragment`,selections:[{kind:`InlineFragment`,selections:[d,f,s,p,{alias:null,args:null,kind:`ScalarField`,name:`status_info`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`status_data`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`type`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`access_key`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`service_ports`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`commit_status`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`user_id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`scaling_group`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`project_id`,storageKey:null},{alias:null,args:null,concreteType:`KernelConnection`,kind:`LinkedField`,name:`kernel_nodes`,plural:!1,selections:[{alias:null,args:null,concreteType:`KernelEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`KernelNode`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`container_id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`agent_id`,storageKey:null},r,p,{alias:null,args:null,kind:`ScalarField`,name:`cluster_idx`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_role`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_hostname`,storageKey:null},f],storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`vfolder_mounts`,storageKey:null},{alias:null,args:null,concreteType:`VirtualFolderConnection`,kind:`LinkedField`,name:`vfolder_nodes`,plural:!1,selections:[{alias:null,args:null,concreteType:`VirtualFolderEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`VirtualFolderNode`,kind:`LinkedField`,name:`node`,plural:!1,selections:[s,r],storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`queue_position`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cluster_size`,storageKey:null}],type:`ComputeSessionNode`,abstractKey:null},{kind:`InlineFragment`,selections:[d],type:`VFolder`,abstractKey:null},{kind:`InlineFragment`,selections:[d,f,p,s],type:`VirtualFolderNode`,abstractKey:null}],type:`Node`,abstractKey:`__isNode`}],storageKey:null}],storageKey:null}]},params:{cacheID:`7c55826b566b7f0947031349a552a024`,id:null,metadata:{},name:`FolderCreateModalProjectMutation`,operationKind:`mutation`,text:`mutation FolderCreateModalProjectMutation(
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
`}}})();he.hash=`b957b5b5e9481ee28c655e04b441eb44`;var ge=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`input`}],t=[{alias:null,args:[{kind:`Variable`,name:`input`,variableName:`input`}],concreteType:`CreateVFolderAutoMountPayload`,kind:`LinkedField`,name:`createVfolderAutoMount`,plural:!1,selections:[{alias:null,args:null,concreteType:`VFolderAutoMount`,kind:`LinkedField`,name:`vfolderAutoMount`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null}],storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`FolderCreateModalAutoMountMutation`,selections:t,type:`Mutation`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`FolderCreateModalAutoMountMutation`,selections:t},params:{cacheID:`2394efd0d279bb1edaf16288f39c97a9`,id:null,metadata:{},name:`FolderCreateModalAutoMountMutation`,operationKind:`mutation`,text:`mutation FolderCreateModalAutoMountMutation(
  $input: CreateVFolderAutoMountInput!
) {
  createVfolderAutoMount(input: $input) {
    vfolderAutoMount {
      id
    }
  }
}
`}}})();ge.hash=`cc3bbd18629e0ddff68f4b83b9de7cce`;var w=(function(){var e={defaultValue:null,kind:`LocalArgument`,name:`scopeId`},t={defaultValue:null,kind:`LocalArgument`,name:`scopeType`},n=[{alias:null,args:[{fields:[{fields:[{kind:`Literal`,name:`entityType`,value:`vfolder_auto_mount`},{kind:`Variable`,name:`scopeId`,variableName:`scopeId`},{kind:`Variable`,name:`scopeType`,variableName:`scopeType`}],kind:`ObjectValue`,name:`target`}],kind:`ObjectValue`,name:`input`}],concreteType:`MyScopePermissionsPayload`,kind:`LinkedField`,name:`myScopePermissions`,plural:!1,selections:[{alias:null,args:null,concreteType:`ScopeEntityPermission`,kind:`LinkedField`,name:`item`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`permissions`,storageKey:null}],storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:[e,t],kind:`Fragment`,metadata:null,name:`FolderCreateModalAutoMountPermissionQuery`,selections:n,type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[t,e],kind:`Operation`,name:`FolderCreateModalAutoMountPermissionQuery`,selections:n},params:{cacheID:`5383df8f12b85b2bd83c0a6b6378fce5`,id:null,metadata:{},name:`FolderCreateModalAutoMountPermissionQuery`,operationKind:`query`,text:`query FolderCreateModalAutoMountPermissionQuery(
  $scopeType: String!
  $scopeId: UUID!
) {
  myScopePermissions(input: {target: {scopeType: $scopeType, scopeId: $scopeId, entityType: "vfolder_auto_mount"}}) {
    item {
      permissions
    }
  }
}
`}}})();w.hash=`61d6ec8eabbd270e6378712714f01140`;var T=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`projectId`}],t=[{alias:null,args:[{fields:[{fields:[{kind:`Literal`,name:`entityType`,value:`vfolder`},{kind:`Variable`,name:`scopeId`,variableName:`projectId`},{kind:`Literal`,name:`scopeType`,value:`project`}],kind:`ObjectValue`,name:`target`}],kind:`ObjectValue`,name:`input`}],concreteType:`MyScopePermissionsPayload`,kind:`LinkedField`,name:`myScopePermissions`,plural:!1,selections:[{alias:null,args:null,concreteType:`ScopeEntityPermission`,kind:`LinkedField`,name:`item`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`permissions`,storageKey:null}],storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`FolderCreateModalPermissionQuery`,selections:t,type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`FolderCreateModalPermissionQuery`,selections:t},params:{cacheID:`7eb68cf6f19d5a704d5c3384481aeb3e`,id:null,metadata:{},name:`FolderCreateModalPermissionQuery`,operationKind:`query`,text:`query FolderCreateModalPermissionQuery(
  $projectId: UUID!
) {
  myScopePermissions(input: {target: {scopeType: "project", scopeId: $projectId, entityType: "vfolder"}}) {
    item {
      permissions
    }
  }
}
`}}})();T.hash=`8067e8be7c6d01e0f19603af09d11b76`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var E=e(t(),1),D=oe(),O=r(),_e=`skip_project_folder_confirm`,ve=64,ye=650,k=({onRequestClose:e,project:t,showProjectSelect:n=!1,projectSelectTooltip:r,projectOptions:m,initialValidate:oe=!1,initialValues:C={},folderType:w,alertMessage:T,autoMountScopeType:D=`PROJECT`,autoMountUser:k,...A})=>{"use memo";let{t:j}=ae(),{token:M}=ie(),{logger:N}=l(),{getErrorMessage:P}=d(),F=(0,E.useRef)(null),I=i(),[Se,L]=(0,E.useState)(null),[Ce,R]=(0,E.useState)(null),z=te(m,{id:Ce??``}),B=((m==null?void 0:m.length)??0)>1,V=z??t??Se,H=t===null||n,{personalProject:U}=pe(),W=!!V&&V.id!==(U==null?void 0:U.id)&&w!==`model_project`,we=W&&!(I!=null&&I.is_superadmin),[G,Te]=(0,E.useState)(null),K=W?we?(G==null?void 0:G.projectId)===(V==null?void 0:V.id)?G==null?void 0:G.canCreate:void 0:!0:void 0,Ee=K!==void 0&&!B,De=Ee||!!T,[Oe,ke]=de(`userConfig`,_e),Ae=!!Oe,[je,q]=(0,E.useState)(!1),[Me,Ne]=(0,E.useState)(!1),[Pe,Fe]=(0,E.useState)(!1),[Ie,Le]=(0,E.useState)(!1),{upsertNotification:Re}=ue(),ze={name:``,host:void 0,group:t==null?void 0:t.id,usage_mode:`general`,cloneable:!1,auto_mount_enabled:!1,auto_mount_destination:``,auto_mount_subpath:`.`,auto_mount_permission:`READ_WRITE`},Be=w===`model_project`,J=z?z.id===(U==null?void 0:U.id):D===`USER`,Y=V?J?{scopeType:`user`,scopeId:(k==null?void 0:k.id)??I.user_uuid}:{scopeType:`project`,scopeId:V.id}:null,X=Y?`${Y.scopeType}:${Y.scopeId}`:null,[Z,Ve]=(0,E.useState)(null),Q=Z&&Z.key===X?Z.canCreate:void 0,He=w===`model_project`?{usage_mode:`model`,cloneable:!0}:void 0,Ue={...ze,...C,...He,...t?{group:t.id}:{}},We=a(he),Ge=a(ge),$=async()=>{let t;try{var n;t=await((n=F.current)==null?void 0:n.validateFields())}catch(e){N.error(e);return}if(!t)return;let r=t.name,i=Q===!0&&!!t.auto_mount_enabled,a;try{a=await We({projectId:(V==null?void 0:V.id)??t.group??``,input:{name:r,host:t.host??null,cloneable:!!t.cloneable,usageMode:t.usage_mode===`model`?`MODEL`:`GENERAL`,permission:`READ_ONLY`}}).then(e=>{var t;return e==null||(t=e.createVFolderInProject)==null?void 0:t.vfolder})}catch(e){let t=Array.isArray(e)?ee(e,`message`).join(`
`):e instanceof Error?P(e):void 0;Re({key:`folder-create-failure-${r}-${Date.now()}`,type:`error`,icon:`folder`,message:`${j(`general.Folder`)}: ${r}`,description:j(`data.folders.FolderCreationFailed`),extraDescription:t,open:!0}),N.error(e);return}let o,s;if(i&&a&&Y){var c;await Ge({input:{scope:{scopeType:Y.scopeType===`user`?`USER`:`PROJECT`,scopeId:Y.scopeId},vfolderId:a.entityId,mountDestination:(t.auto_mount_destination??``).trim(),subpath:((c=t.auto_mount_subpath)==null?void 0:c.trim())||`.`,mountPermission:t.auto_mount_permission??`READ_WRITE`}}).then(e=>{var t;s=e==null||(t=e.createVfolderAutoMount)==null?void 0:t.vfolderAutoMount}).catch(e=>{N.error(e),o=P(e)})}Re(a?{key:`folder-create-success-${a.entityId}`,icon:`folder`,node:a.notificationFrgmt,...o===void 0?{description:j(`data.folders.FolderCreated`)}:{type:`warning`,description:j(`autoMount.AutoMountFailedAfterCreation`),extraDescription:o},open:!0}:{key:`folder-create-success-${r}-${Date.now()}`,icon:`folder`,message:`${j(`general.Folder`)}: ${r}`,description:j(`data.folders.FolderCreated`),open:!0}),e(a,s)};return(0,O.jsxs)(O.Fragment,{children:[(0,O.jsxs)(c,{isOpen:A.open,onOpenChange:t=>{t||e()},title:j(`data.CreateANewStorageFolder`),maskClosable:!1,unmountOnClose:!0,footer:(0,O.jsxs)(g,{justify:`end`,gap:2,children:[(0,O.jsx)(h,{variant:`secondary`,label:j(`button.Cancel`),onClick:()=>{e()}}),(0,O.jsx)(h,{variant:`primary`,label:j(`data.Create`),isDisabled:K===!1,isLoading:Ie,clickAction:async()=>{if(K&&!Ae){var e;await((e=F.current)==null?void 0:e.validateFields().then(()=>!0).catch(()=>!1))&&q(!0)}else await $()},"data-testid":`create-folder-button`})]}),width:ye,...A,afterOpenChange:e=>{if(e&&(L(null),R(null),oe)){var t;(t=F.current)==null||t.validateFields()}},children:[Y&&X?(0,O.jsx)(E.Suspense,{fallback:null,children:(0,O.jsx)(be,{scopeType:Y.scopeType,scopeId:Y.scopeId,onResolved:e=>{if(Ve({key:X,canCreate:e}),!e){var t;(t=F.current)==null||t.setFieldValue(`auto_mount_enabled`,!1)}}})}):null,we&&V?(0,O.jsx)(E.Suspense,{fallback:null,children:(0,O.jsx)(xe,{projectId:V.id,onResolved:e=>Te({projectId:V.id,canCreate:e})})}):null,(0,O.jsxs)(v,{align:`stretch`,gap:5,children:[De?(0,O.jsxs)(v,{align:`stretch`,gap:5,children:[Ee?(0,O.jsx)(_,{role:`status`,status:K?`info`:`warning`,title:K?j(`data.folders.SharedProjectFolderVisibleToMembers`,{projectName:V==null?void 0:V.name}):j(`data.folders.NoPermissionToCreateFolderInProject`),endContent:U!=null&&U.name?(0,O.jsx)(h,{variant:`secondary`,size:`sm`,label:j(`data.folders.FolderCreationOpenPersonalProject`),onClick:()=>{window.open(fe(`project`,`data`,U.name),`_blank`,`noopener,noreferrer`)}}):void 0}):null,T?(0,O.jsx)(_,{role:`alert`,status:`warning`,title:T}):null]}):null,(0,O.jsxs)(s,{ref:F,initialValues:Ue,labelCol:{span:8},labelAlign:`left`,children:[B&&!H&&(0,O.jsxs)(O.Fragment,{children:[(0,O.jsx)(o,{label:j(`data.folders.TargetProject`),layout:`horizontal`,required:!0,validateStatus:K===!1?`warning`:void 0,help:K===!1?j(`data.folders.NoPermissionToCreateFolderPickPersonal`):W?j(`data.folders.ProjectFolderVisibleToMembers`,{projectName:V==null?void 0:V.name}):j(`data.folders.PersonalProjectFolderVisibility`),children:(0,O.jsx)(x,{"data-testid":`folder-create-target-project`,"aria-label":j(`data.folders.TargetProject`),orientation:`horizontal`,value:V==null?void 0:V.id,onChange:R,children:ee(m,e=>(0,O.jsx)(b,{value:e.id,label:e.label},e.id))})}),(0,O.jsx)(re,{style:{marginBottom:M(`--spacing-6`)}})]}),H&&(0,O.jsxs)(O.Fragment,{children:[(0,O.jsx)(o,{label:j(`data.folders.TargetProject`),name:t===null?`group`:void 0,layout:`horizontal`,required:!0,tooltip:r,rules:t===null?[{required:!0,message:j(`data.folders.TargetProjectRequired`)}]:void 0,children:t?(0,O.jsx)(y,{"data-testid":`folder-create-locked-project-select`,"aria-label":j(`data.folders.TargetProject`),disabled:!0,disabledMessage:typeof r==`string`?r:void 0,value:t.id,options:[{value:t.id,label:t.name}]}):(0,O.jsx)(E.Suspense,{fallback:(0,O.jsx)(y,{loading:!0,disabled:!0}),children:(0,O.jsx)(me,{"data-testid":`folder-create-project-select`,domain:I._config.domainName,onSelectProject:e=>{var t,n;L({id:e.projectId,name:e.projectName}),(t=F.current)==null||t.setFieldValue(`group`,e.projectId),(n=F.current)==null||n.validateFields([`group`])}})})}),(0,O.jsx)(re,{style:{marginBottom:M(`--spacing-6`)}})]}),(0,O.jsx)(o,{label:j(`data.Foldername`),name:`name`,layout:`horizontal`,required:!0,rules:[{pattern:/^[a-zA-Z0-9-_.]+$/,message:j(`data.AllowsLettersNumbersAnd-_Dot`)},{max:ve,message:j(`data.FolderNameTooLong`)},()=>({validator(e,t){return f(t)?Promise.reject(Error(j(`data.FolderNameRequired`))):ne(t,`.`)?Promise.reject(Error(j(`data.FolderNameCannotStartWithDot`))):Promise.resolve()}})],children:(0,O.jsx)(p,{"aria-label":j(`data.Foldername`),placeholder:j(`maxLength.64chars`)})}),(0,O.jsx)(o,{label:j(`data.UsageMode`),name:`usage_mode`,layout:`horizontal`,required:!0,children:(0,O.jsxs)(x,{"aria-label":j(`data.UsageMode`),disabled:Be,orientation:`horizontal`,children:[(0,O.jsx)(b,{value:`general`,label:j(`data.General`),"data-testid":`general-usage-mode`}),(0,O.jsx)(b,{value:`model`,label:j(`data.Models`),"data-testid":`model-usage-mode`})]})}),(0,O.jsx)(o,{label:j(`data.folders.Location`),name:`host`,layout:`horizontal`,required:!0,children:(0,O.jsx)(E.Suspense,{fallback:(0,O.jsx)(y,{loading:!0,disabled:!0}),children:(0,O.jsx)(le,{onChange:e=>{var t;(t=F.current)==null||t.setFieldValue(`host`,e)},showUsageStatus:!0,autoSelectType:`usage`,showSearch:!0})})}),t!==null&&(0,O.jsx)(s.Item,{hidden:!0,name:`group`}),(0,O.jsx)(s.Item,{dependencies:[`usage_mode`],noStyle:!0,children:({getFieldValue:e})=>e(`usage_mode`)===`model`&&(0,O.jsx)(O.Fragment,{children:(0,O.jsx)(o,{label:j(`data.folders.Cloneable`),name:`cloneable`,layout:`horizontal`,children:(0,O.jsx)(S,{"aria-label":j(`data.folders.Cloneable`)})})})}),(0,O.jsxs)(v,{className:`bai-collapsible-section`,align:`stretch`,"data-testid":`folder-create-auto-mount-section`,children:[(0,O.jsxs)(g,{className:`bai-toggle-section__header`,justify:`between`,vAlign:`center`,children:[(0,O.jsxs)(g,{gap:1,vAlign:`center`,children:[(0,O.jsx)(u,{strong:!0,children:j(`autoMount.AutoMountSettings`)}),(0,O.jsx)(se,{title:j(J?`autoMount.AutoMountInUserSessionsDesc`:`autoMount.AutoMountInSessionsDesc`)})]}),(0,O.jsx)(s.Item,{name:`auto_mount_enabled`,noStyle:!0,children:(0,O.jsx)(S,{"aria-label":j(`autoMount.AutoMountSettings`),isLoading:!!Y&&Q===void 0,disabled:Q!==!0,disabledMessage:Q===!1?j(J?`autoMount.NoPermissionToSetAutoMount`:`autoMount.NoPermissionToSetProjectAutoMount`):void 0})})]}),(0,O.jsx)(s.Item,{dependencies:[`auto_mount_enabled`],noStyle:!0,children:({getFieldValue:e})=>e(`auto_mount_enabled`)&&(0,O.jsxs)(v,{className:`bai-toggle-section__content`,align:`stretch`,children:[J&&k&&k.id!==I.user_uuid?(0,O.jsx)(_,{status:`warning`,title:j(`autoMount.SetOnOtherUserAutoMount`,{email:k.email??k.id})}):null,(0,O.jsx)(o,{label:j(`autoMount.MountDestination`),tooltip:j(`autoMount.MountDestinationDesc`),name:`auto_mount_destination`,layout:`horizontal`,required:!0,rules:[{required:!0,whitespace:!0,message:j(`autoMount.PleaseEnterMountDestination`)}],children:(0,O.jsx)(p,{"aria-label":j(`autoMount.MountDestination`),placeholder:`/home/work/data`})}),(0,O.jsx)(o,{label:j(`autoMount.Subpath`),tooltip:j(`autoMount.SubpathDesc`),name:`auto_mount_subpath`,layout:`horizontal`,children:(0,O.jsx)(p,{"aria-label":j(`autoMount.Subpath`),placeholder:`.`})}),(0,O.jsx)(o,{label:j(`autoMount.MountPermission`),name:`auto_mount_permission`,layout:`horizontal`,required:!0,children:(0,O.jsx)(y,{showSearch:!1,"aria-label":j(`autoMount.MountPermission`),options:[{value:`READ_ONLY`,label:j(`data.ReadOnly`)},{value:`READ_WRITE`,label:j(`data.ReadWrite`)},{value:`RW_DELETE`,label:j(`autoMount.ReadWriteDelete`)}]})})]})})]})]})]})]}),(0,O.jsx)(c,{open:je,title:j(`data.CreateANewStorageFolder`),okText:j(`data.Create`),confirmLoading:Pe,unmountOnClose:!0,onCancel:()=>{q(!1),Ne(!1)},onOk:async()=>{Fe(!0);try{Me&&await ke(!0).catch(e=>N.error(e))}finally{Fe(!1)}q(!1),Le(!0);try{await $()}finally{Le(!1)}},"data-testid":`shared-folder-confirm-modal`,children:(0,O.jsxs)(v,{align:`stretch`,gap:3,children:[(0,O.jsx)(u,{children:j(`data.folders.ConfirmCreateFolderVisibleToMembers`,{projectName:V==null?void 0:V.name})}),(0,O.jsx)(ce,{value:Me,onChange:e=>Ne(!!e),children:j(`data.folders.DontAskAgain`)})]})})]})},be=e=>{"use memo";let t=(0,C.c)(15),{scopeType:n,scopeId:r,onResolved:i}=e,a;t[0]!==r||t[1]!==n?(a={scopeType:n,scopeId:r},t[0]=r,t[1]=n,t[2]=a):a=t[2];let o;t[3]===Symbol.for(`react.memo_cache_sentinel`)?(o={fetchPolicy:`store-and-network`},t[3]=o):o=t[3];let{myScopePermissions:s}=(0,D.useLazyLoadQuery)(w,a,o),c;t[4]===(s==null?void 0:s.item.permissions)?c=t[5]:(c=m(s==null?void 0:s.item.permissions,`CREATE`),t[4]=s==null?void 0:s.item.permissions,t[5]=c);let l=c,u;t[6]!==l||t[7]!==i?(u=()=>i(l),t[6]=l,t[7]=i,t[8]=u):u=t[8];let d=(0,E.useEffectEvent)(u),f;t[9]===d?f=t[10]:(f=()=>{d()},t[9]=d,t[10]=f);let p;return t[11]!==l||t[12]!==r||t[13]!==n?(p=[n,r,l],t[11]=l,t[12]=r,t[13]=n,t[14]=p):p=t[14],(0,E.useEffect)(f,p),null},xe=e=>{"use memo";let t=(0,C.c)(13),{projectId:n,onResolved:r}=e,i;t[0]===n?i=t[1]:(i={projectId:n},t[0]=n,t[1]=i);let a;t[2]===Symbol.for(`react.memo_cache_sentinel`)?(a={fetchPolicy:`store-and-network`},t[2]=a):a=t[2];let{myScopePermissions:o}=(0,D.useLazyLoadQuery)(T,i,a),s;t[3]===(o==null?void 0:o.item.permissions)?s=t[4]:(s=m(o==null?void 0:o.item.permissions,`CREATE`),t[3]=o==null?void 0:o.item.permissions,t[4]=s);let c=s,l;t[5]!==c||t[6]!==r?(l=()=>r(c),t[5]=c,t[6]=r,t[7]=l):l=t[7];let u=(0,E.useEffectEvent)(l),d;t[8]===u?d=t[9]:(d=()=>{u()},t[8]=u,t[9]=d);let f;return t[10]!==c||t[11]!==n?(f=[n,c],t[10]=c,t[11]=n,t[12]=f):f=t[12],(0,E.useEffect)(d,f),null};export{k as t};

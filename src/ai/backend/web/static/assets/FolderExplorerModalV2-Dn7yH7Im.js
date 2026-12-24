const __vite__mapDeps=(i,m=__vite__mapDeps,d=(m.f||(m.f=["./monacoYamlValidator-Dawd4CkJ.js","./monacoSchemaValidator-DEu1L9C9.js","./rolldown-runtime-BWaJ3C7D.js","./router-BAVgsFoR.js","./framework-CVPMN6D0.js","./browser-xv8jMrnr.js","./monacoYamlCompletion-2LYqzE-8.js","./monacoTomlValidator-CPQePECJ.js","./dist-DGsGLfEd.js"])))=>i.map(i=>d[i]);
import{a as e}from"./rolldown-runtime-BWaJ3C7D.js";import{a as t,i as n,r}from"./framework-CVPMN6D0.js";import{P as i,k as a}from"./router-BAVgsFoR.js";import{B as o,G as s,H as c,J as l,K as u,g as d,q as f}from"./helper-DVZEHe3d.js";import{$t as p,Dt as m,Et as h,F as g,Hn as _,In as v,Ir as y,Nn as b,On as x,P as S,Qt as ee,Sn as C,Wn as w,X as T,Xn as E,Y as D,Z as O,an as te,ar as k,dn as A,m as j,nt as M,or as ne,ot as N,s as P,tn as F,wt as I,yt as L}from"./ui-Cg3KFr3t.js";import{f as R,it as z,l as B}from"./lodash-LTQY_IKb.js";import{d as re}from"./useWebUIConfig-CecnOIvh.js";import{Aa as V,Da as H,Ii as U,Ir as W,Li as G,Zr as ie,_i as K,an as q,b as J,ei as Y,gi as X}from"./astryx-DnmuxL1V.js";import{f as Z,x as ae}from"./misc-BNc0QFgL.js";import{G as oe,Pt as se,V as ce,_ as le,cn as ue,n as de,r as fe,s as pe}from"./icons-B-SagFF4.js";import{t as me}from"./i18n-tvR15jpE.js";import{n as he,t as ge}from"./BAIMetadataList-C1n8gazp.js";import{t as _e}from"./relay-B3Lw2zIC.js";import{t as ve}from"./BAISelect-CX3MInsH.js";import{t as ye}from"./ButtonGroup-cKhwElYN.js";import{t as be}from"./BAIQuestionIconWithTooltip-etZcS6QL.js";import{t as xe}from"./DropdownMenu-D1NaQtXv.js";import{r as Se,t as Ce}from"./ResizeHandle-CP34g_9n.js";import{t as we}from"./BAINameActionCell-f6ZMXuis.js";import{t as Te}from"./BAIEntityLabelSettingModal-CM3mefVc.js";import{t as Ee}from"./BAIEntityLabelCell-DIq80DOT.js";import{s as De}from"./BAIVFolderMountConfigInput-CGwkAOTV.js";import{n as Oe,t as ke}from"./ScopedAuditLog-BF5mgcX2.js";import"./app-shim-D5p9X1KG.js";import{f as Ae,u as je}from"./DefaultProviders-CzhMJg0D.js";import{n as Me}from"./useThemeMode-T-qG7Tjp.js";import"./form-engine-C0dmDI3A.js";import{n as Ne}from"./FolderExplorerOpener-B9GDU0BV.js";import{A as Pe,D as Fe,at as Ie,f as Le,t as Re,w as ze}from"./index-DaK1R0r2.js";import{t as Be}from"./monacoEditor-DGDqb12o.js";import{t as Ve}from"./BAITabs-C3xXb0jo.js";import{useFileUploadManager as He}from"./FileUploadManager-w2Sjdjfd.js";import{t as Ue}from"./reactPaginationQueryOptions-lEmUyH_X.js";import{t as We}from"./useIsProjectAgnosticPage-BXCCGzSI.js";import{t as Ge}from"./useMergedAllowedStorageHostPermission-U7IXl6XX.js";import{c as Ke,r as qe}from"./VFolderNodesV2-Cu-fgG68.js";import{t as Je}from"./storageHostPermission-BrNQcnsi.js";import{a as Ye,n as Xe,o as Ze}from"./useStartSession-Cm1gYzK3.js";import{t as Qe}from"./VFolderNodeIdenticonV2-DHeG2WPk.js";var $e=n(),et={argumentDefinitions:[],kind:`Fragment`,metadata:null,name:`FolderExplorerModalV2OwnershipFragment`,selections:[{alias:null,args:null,concreteType:`VFolderOwnershipInfo`,kind:`LinkedField`,name:`ownership`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`projectId`,storageKey:null},{kind:`CatchField`,field:{alias:null,args:null,concreteType:`ProjectV2`,kind:`LinkedField`,name:`project`,plural:!1,selections:[{alias:null,args:null,concreteType:`ProjectBasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null}],storageKey:null}],storageKey:null},to:`NULL`}],storageKey:null}],type:`VFolder`,abstractKey:null};et.hash=`0256b475a6756f13180b542661f5d37f`;var tt=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`projectId`}],t=[{alias:null,args:[{kind:`Variable`,name:`id`,variableName:`projectId`}],concreteType:`GroupNode`,kind:`LinkedField`,name:`group_node`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`type`,storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`FolderExplorerModalV2OwnershipProjectQuery`,selections:t,type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`FolderExplorerModalV2OwnershipProjectQuery`,selections:t},params:{cacheID:`40f7bea71386e17202f160ea4421c253`,id:null,metadata:{},name:`FolderExplorerModalV2OwnershipProjectQuery`,operationKind:`query`,text:`query FolderExplorerModalV2OwnershipProjectQuery(
  $projectId: String!
) {
  group_node(id: $projectId) {
    id
    type
  }
}
`}}})();tt.hash=`a0e3de62f6cdab6b0f3803dbb9f12587`;var nt=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`vfolderId`}],t=[{kind:`Variable`,name:`vfolderId`,variableName:`vfolderId`}],n={alias:null,args:null,kind:`ScalarField`,name:`unmanagedPath`,storageKey:null},r={alias:null,args:null,kind:`ScalarField`,name:`host`,storageKey:null},i={alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},a={alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},o={alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null},s={alias:null,args:null,kind:`ScalarField`,name:`permissions`,storageKey:null},c={alias:null,args:null,kind:`ScalarField`,name:`projectId`,storageKey:null};return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`FolderExplorerModalV2Query`,selections:[{kind:`CatchField`,field:{alias:`vfolderNode`,args:t,concreteType:`VFolder`,kind:`LinkedField`,name:`vfolderV2`,plural:!1,selections:[n,r,i,a,{alias:null,args:null,concreteType:`VFolderMetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[o],storageKey:null},s,{alias:null,args:null,concreteType:`VFolderOwnershipInfo`,kind:`LinkedField`,name:`ownership`,plural:!1,selections:[c],storageKey:null},{args:null,kind:`FragmentSpread`,name:`FolderExplorerModalV2OwnershipFragment`},{args:null,kind:`FragmentSpread`,name:`FolderExplorerHeaderV2Fragment`},{args:null,kind:`FragmentSpread`,name:`VFolderAutoMountMetadataSectionFragment`},{args:null,kind:`FragmentSpread`,name:`VFolderNodeDescriptionV2Fragment`}],storageKey:null},to:`RESULT`}],type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`FolderExplorerModalV2Query`,selections:[{alias:`vfolderNode`,args:t,concreteType:`VFolder`,kind:`LinkedField`,name:`vfolderV2`,plural:!1,selections:[n,r,i,a,{alias:null,args:null,concreteType:`VFolderMetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[o,{alias:null,args:null,kind:`ScalarField`,name:`usageMode`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cloneable`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`createdAt`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`quotaScopeId`,storageKey:null}],storageKey:null},s,{alias:null,args:null,concreteType:`VFolderOwnershipInfo`,kind:`LinkedField`,name:`ownership`,plural:!1,selections:[c,{alias:null,args:null,concreteType:`ProjectV2`,kind:`LinkedField`,name:`project`,plural:!1,selections:[{alias:null,args:null,concreteType:`ProjectBasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:[o,{alias:null,args:null,kind:`ScalarField`,name:`type`,storageKey:null}],storageKey:null},i],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`userId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`creatorId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`creatorEmail`,storageKey:null},{alias:null,args:null,concreteType:`UserV2`,kind:`LinkedField`,name:`user`,plural:!1,selections:[{alias:null,args:null,concreteType:`UserV2BasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`email`,storageKey:null}],storageKey:null},i],storageKey:null}],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`status`,storageKey:null},{alias:null,args:null,concreteType:`VFolderAccessControlInfo`,kind:`LinkedField`,name:`accessControl`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`ownershipType`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`permission`,storageKey:null}],storageKey:null},{alias:null,args:[{kind:`Literal`,name:`limit`,value:1}],concreteType:`VFolderAutoMountConnection`,kind:`LinkedField`,name:`vfolderAutoMounts`,plural:!1,selections:[{alias:null,args:null,concreteType:`VFolderAutoMountEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`VFolderAutoMount`,kind:`LinkedField`,name:`node`,plural:!1,selections:[a,{alias:null,args:null,kind:`ScalarField`,name:`scopeType`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`scopeId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`mountDestination`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`subpath`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`mountPermission`,storageKey:null},i],storageKey:null}],storageKey:null}],storageKey:`vfolderAutoMounts(limit:1)`},{alias:null,args:[{kind:`Literal`,name:`limit`,value:100}],concreteType:`EntityLabelConnection`,kind:`LinkedField`,name:`entityLabels`,plural:!1,selections:[{alias:null,args:null,concreteType:`EntityLabelEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`EntityLabel`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`key`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`value`,storageKey:null},i,{alias:null,args:null,kind:`ScalarField`,name:`fieldId`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:`entityLabels(limit:100)`},{alias:null,args:null,concreteType:`VFolderQuotaInfo`,kind:`LinkedField`,name:`quota`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`maxFiles`,storageKey:null},{alias:null,args:null,concreteType:`BinarySizeInfo`,kind:`LinkedField`,name:`maxSize`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`expr`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}]},params:{cacheID:`537453eb48974138846925b96dfa8853`,id:null,metadata:{},name:`FolderExplorerModalV2Query`,operationKind:`query`,text:`query FolderExplorerModalV2Query(
  $vfolderId: UUID!
) {
  vfolderNode: vfolderV2(vfolderId: $vfolderId) {
    unmanagedPath
    host
    id
    entityId
    metadata {
      name
    }
    permissions @since(version: "26.9.0rc1")
    ownership {
      projectId
    }
    ...FolderExplorerModalV2OwnershipFragment
    ...FolderExplorerHeaderV2Fragment
    ...VFolderAutoMountMetadataSectionFragment
    ...VFolderNodeDescriptionV2Fragment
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

fragment EditableVFolderNameV2Fragment on VFolder {
  id
  entityId
  status
  metadata {
    name
  }
  ownership {
    userId
    projectId
  }
}

fragment FileBrowserButtonV2Fragment on VFolder {
  id
  entityId
  host
  metadata {
    name
  }
}

fragment FolderExplorerHeaderV2Fragment on VFolder {
  id
  unmanagedPath
  ...VFolderNodeIdenticonV2Fragment
  ...EditableVFolderNameV2Fragment
  ...FileBrowserButtonV2Fragment
  ...SFTPServerButtonV2Fragment
}

fragment FolderExplorerModalV2OwnershipFragment on VFolder {
  ownership {
    projectId
    project {
      basicInfo {
        name
      }
      id
    }
  }
}

fragment SFTPServerButtonV2Fragment on VFolder {
  id
  entityId
  host
  metadata {
    name
  }
}

fragment VFolderAutoMountMetadataSectionFragment on VFolder {
  entityId
  metadata {
    name
  }
  accessControl {
    ownershipType
  }
  ownership {
    userId
    projectId
    creatorId
    creatorEmail
    project {
      basicInfo {
        type
      }
      id
    }
  }
  vfolderAutoMounts(limit: 1) {
    edges {
      node {
        entityId
        scopeType
        scopeId
        mountDestination
        subpath
        mountPermission
        ...VFolderAutoMountSettingModalFragment
        id
      }
    }
  }
}

fragment VFolderAutoMountSettingModalFragment on VFolderAutoMount {
  entityId
  mountDestination
  subpath
  mountPermission
}

fragment VFolderNodeDescriptionV2Fragment on VFolder {
  id
  entityId
  host
  status
  unmanagedPath
  permissions @since(version: "26.9.0rc1")
  entityLabels(limit: 100) {
    ...BAIEntityLabelTokensFragment
    ...BAIEntityLabelSettingModalFragment
  }
  metadata {
    name
    usageMode
    cloneable
    createdAt
  }
  accessControl {
    ownershipType
    permission
  }
  quota {
    maxFiles
    maxSize {
      expr @since(version: "26.8.0")
    }
  }
  ownership {
    userId
    projectId
    creatorId
    user {
      basicInfo {
        email
      }
      id
    }
    project {
      basicInfo {
        name
      }
      id
    }
  }
  ...useVirtualFolderNodePathV2Fragment
}

fragment VFolderNodeIdenticonV2Fragment on VFolder {
  id
}

fragment useVirtualFolderNodePathV2Fragment on VFolder {
  id
  entityId
  metadata {
    quotaScopeId
  }
}
`}}})();nt.hash=`4019411b753a31f0275bf40f631bbf66`;var rt={argumentDefinitions:[],kind:`Fragment`,metadata:null,name:`FolderExplorerHeaderV2Fragment`,selections:[{kind:`RequiredField`,field:{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},action:`THROW`},{alias:null,args:null,kind:`ScalarField`,name:`unmanagedPath`,storageKey:null},{args:null,kind:`FragmentSpread`,name:`VFolderNodeIdenticonV2Fragment`},{args:null,kind:`FragmentSpread`,name:`EditableVFolderNameV2Fragment`},{args:null,kind:`FragmentSpread`,name:`FileBrowserButtonV2Fragment`},{args:null,kind:`FragmentSpread`,name:`SFTPServerButtonV2Fragment`}],type:`VFolder`,abstractKey:null};rt.hash=`13f439223c6b2cfde9de7a0b44d2d296`;var it={argumentDefinitions:[],kind:`Fragment`,metadata:null,name:`EditableVFolderNameV2Fragment`,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`status`,storageKey:null},{alias:null,args:null,concreteType:`VFolderMetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`VFolderOwnershipInfo`,kind:`LinkedField`,name:`ownership`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`userId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`projectId`,storageKey:null}],storageKey:null}],type:`VFolder`,abstractKey:null};it.hash=`b22344cd9da8bf5a69dd84deac5c4954`;var at=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`vfolderId`}],t=[{alias:null,args:[{kind:`Variable`,name:`vfolderId`,variableName:`vfolderId`}],concreteType:`VFolder`,kind:`LinkedField`,name:`vfolderV2`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,concreteType:`VFolderMetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null}],storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`EditableVFolderNameV2RefetchQuery`,selections:t,type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`EditableVFolderNameV2RefetchQuery`,selections:t},params:{cacheID:`8c6dc27992d0110b8b63b5768b6b67a6`,id:null,metadata:{},name:`EditableVFolderNameV2RefetchQuery`,operationKind:`query`,text:`query EditableVFolderNameV2RefetchQuery(
  $vfolderId: UUID!
) {
  vfolderV2(vfolderId: $vfolderId) {
    id
    metadata {
      name
    }
  }
}
`}}})();at.hash=`1f530ed7e96f8426658b650d8a90f7f1`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.

Ticket 16 — rebuilt on Astryx. antd `Typography.Text/Title editable` is
verdict NONE in MAPPING.md §3.4 (`editable` ×2 → self-build), so the edit
affordance is hand-rolled: display text (Astryx `Text`/`Heading`) plus a
pencil `IconButton`, switching to the form engine (self-hosted since
ticket 34) with an Astryx `TextInput` while editing.

PILOT-DECISIONs:
- The antd `editable` config object (`triggerType`, custom icons) collapses
to a boolean `editable` prop + a pencil trigger; the only live consumer
(`FolderExplorerHeaderV2`) used `triggerType: ['icon', 'text']`, which the
pencil button covers (clicking the text itself no longer starts editing —
the affordance is the button).
- antd `Input suffix` (the corner-down-left glyph) and `count={{max, show}}`
have no Astryx `TextInput` equivalent (§3.6) and are dropped; max-length
enforcement stays in the validation rules.
- `component`/`GetProps` polymorphism is replaced by `variant: 'text'|'title'`.
*/
var Q=e(t(),1),ot=_e(),$=r(),st=e=>{"use memo";var t,n,r,i;let a=(0,$e.c)(45),{vfolderNodeFrgmt:o,project:l,enableLink:u,variant:d,editable:p,onEditEnd:m,onEditStart:h,style:g}=e,_=u===void 0||u,y=d===void 0?`text`:d,x=p!==void 0&&p,S=(0,ot.useFragment)(it,o),[ee,C]=(0,Q.useState)((t=S.metadata)==null?void 0:t.name),[w]=Ae(),{isSuperAdmin:T}=Le(),E=c(),D;a[0]!==E||a[1]!==S.entityId?(D={mutationFn:e=>E.vfolder.rename(e.name,S.entityId)},a[0]=E,a[1]=S.entityId,a[2]=D):D=a[2];let O=f(D),k=(0,ot.useRelayEnvironment)(),{t:A}=me(),{message:M}=P.useApp(),{getErrorMessage:ne}=te(),{generateFolderPath:N}=Ne(),F=s(),[I,L]=(0,Q.useState)(!1),R;if(a[3]!==x||a[4]!==T||a[5]!==l||a[6]!==w||a[7]!==S.ownership||a[8]!==S.status){var z,B;R=x&&(w.uuid===((z=S.ownership)==null?void 0:z.userId)||T||l!==null&&!!((B=S.ownership)!=null&&B.projectId)&&l.id===S.ownership.projectId)&&!Ke(S.status),a[3]=x,a[4]=T,a[5]=l,a[6]=w,a[7]=S.ownership,a[8]=S.status,a[9]=R}else R=a[9];let re=R,G=O.isPending||ee!==((n=S.metadata)==null?void 0:n.name),ie=G?ee:(r=S.metadata)==null?void 0:r.name,q;a[10]!==N||a[11]!==S.entityId?(q=N(S.entityId),a[10]=N,a[11]=S.entityId,a[12]=q):q=a[12];let J=q,Y;a[13]!==ie||a[14]!==G||a[15]!==y?(Y=y===`title`?(0,$.jsx)(H,{level:3,maxLines:1,children:ie}):(0,$.jsx)(V,{maxLines:1,hasTruncateTooltip:!0,color:G?`secondary`:void 0,children:ie}),a[13]=ie,a[14]=G,a[15]=y,a[16]=Y):Y=a[16];let X=Y,Z;a[17]===m?Z=a[18]:(Z=()=>{L(!1),m==null||m()},a[17]=m,a[18]=Z);let ae=Z,se;a[19]!==_||a[20]!==J||a[21]!==I||a[22]!==re||a[23]!==G||a[24]!==X||a[25]!==F||a[26]!==h||a[27]!==g||a[28]!==A?(se=(!I||G)&&(0,$.jsxs)(K,{gap:1,align:`center`,style:{minWidth:0,...g},children:[_?(0,$.jsx)(W,{href:`${J.pathname}?${J.search}`,onClick:e=>{e.preventDefault(),F(J)},style:{minWidth:0},children:X}):X,re&&!G?(0,$.jsx)(U,{label:A(`button.Edit`),tooltip:A(`button.Edit`),icon:(0,$.jsx)(oe,{}),size:`sm`,variant:`ghost`,onClick:()=>{L(!0),h==null||h()}}):null]}),a[19]=_,a[20]=J,a[21]=I,a[22]=re,a[23]=G,a[24]=X,a[25]=F,a[26]=h,a[27]=g,a[28]=A,a[29]=se):se=a[29];let ce;if(a[30]!==ne||a[31]!==I||a[32]!==G||a[33]!==M||a[34]!==k||a[35]!==O||a[36]!==ae||a[37]!==A||a[38]!==S.entityId||a[39]!==S.id||a[40]!==((i=S.metadata)==null?void 0:i.name)){var le,ue;ce=I&&!G&&(0,$.jsx)(b,{onFinish:e=>{var t;ae(),e.vfolderName!==((t=S.metadata)==null?void 0:t.name)&&(C(e.vfolderName),O.mutate({id:S.id,name:e.vfolderName},{onSuccess:()=>(M.success(A(`data.folders.FileRenamed`)),(0,ot.fetchQuery)(k,at,{vfolderId:S.entityId}).toPromise()),onError:e=>{var t;let n=ne(e);n.includes(`One of your accessible vfolders already has the name you requested.`)?M.error(A(`data.FolderAlreadyExists`)):M.error(n),C((t=S.metadata)==null?void 0:t.name)}}))},initialValues:{vfolderName:(le=S.metadata)==null?void 0:le.name},style:{flex:1},children:(0,$.jsx)(`span`,{onKeyDown:e=>{e.key===`Escape`&&(e.stopPropagation(),ae())},children:(0,$.jsx)(v,{name:`vfolderName`,rules:[{max:64,message:A(`data.FolderNameTooLong`),type:`string`},{required:!0,message:A(`data.FolderNameRequired`)},{pattern:/^[a-zA-Z0-9-_.]+$/,message:A(`data.AllowsLettersNumbersAnd-_Dot`)}],style:{margin:0},children:(0,$.jsx)(j,{"aria-label":A(`data.Foldername`),hasAutoFocus:!0})})})}),a[30]=ne,a[31]=I,a[32]=G,a[33]=M,a[34]=k,a[35]=O,a[36]=ae,a[37]=A,a[38]=S.entityId,a[39]=S.id,a[40]=(ue=S.metadata)==null?void 0:ue.name,a[41]=ce}else ce=a[41];let de;return a[42]!==ce||a[43]!==se?(de=(0,$.jsxs)($.Fragment,{children:[se,ce]}),a[42]=ce,a[43]=se,a[44]=de):de=a[44],de},ct={argumentDefinitions:[],kind:`Fragment`,metadata:null,name:`FileBrowserButtonV2Fragment`,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`host`,storageKey:null},{alias:null,args:null,concreteType:`VFolderMetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null}],storageKey:null}],type:`VFolder`,abstractKey:null};ct.hash=`56f325f1cdf5816d3810e60a69d45b53`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var lt=e=>{"use memo";let t=(0,$e.c)(35),n,r,i,a,o,s;t[0]===e?(n=t[1],r=t[2],i=t[3],a=t[4],o=t[5],s=t[6]):({showTitle:o,vfolderNodeFrgmt:s,project:a,noProjectTooltip:i,disabledReason:r,...n}=e,t[0]=e,t[1]=n,t[2]=r,t[3]=i,t[4]=a,t[5]=o,t[6]=s);let c=o===void 0||o,{t:l}=me();if(a===null){let e=!!i,r;t[7]===l?r=t[8]:(r=l(`data.explorer.ExecuteFileBrowser`),t[7]=l,t[8]=r);let a;t[9]===Symbol.for(`react.memo_cache_sentinel`)?(a=(0,$.jsx)(`img`,{width:`18px`,src:`/resources/icons/filebrowser.svg`,alt:`File Browser`,style:{filter:`grayscale(100%)`}}),t[9]=a):a=t[9];let o;t[10]!==c||t[11]!==l?(o=c&&l(`data.explorer.ExecuteFileBrowser`),t[10]=c,t[11]=l,t[12]=o):o=t[12];let s;t[13]!==n||t[14]!==o?(s=(0,$.jsx)(x,{icon:a,...n,disabled:!0,children:o}),t[13]=n,t[14]=o,t[15]=s):s=t[15];let u;t[16]===l?u=t[17]:(u=l(`import.StartWithOptions`),t[16]=l,t[17]=u);let d;t[18]===Symbol.for(`react.memo_cache_sentinel`)?(d=(0,$.jsx)(ie,{size:`1em`}),t[18]=d):d=t[18];let f;t[19]===u?f=t[20]:(f=(0,$.jsx)(U,{label:u,icon:d,isDisabled:!0}),t[19]=u,t[20]=f);let p;t[21]!==r||t[22]!==s||t[23]!==f?(p=(0,$.jsxs)(ye,{label:r,children:[s,f]}),t[21]=r,t[22]=s,t[23]=f,t[24]=p):p=t[24];let m;return t[25]!==i||t[26]!==p||t[27]!==e?(m=(0,$.jsx)(_,{content:i,isEnabled:e,children:p}),t[25]=i,t[26]=p,t[27]=e,t[28]=m):m=t[28],m}let u;return t[29]!==n||t[30]!==r||t[31]!==a||t[32]!==c||t[33]!==s?(u=(0,$.jsx)(ut,{showTitle:c,vfolderNodeFrgmt:s,project:a,disabledReason:r,...n}),t[29]=n,t[30]=r,t[31]=a,t[32]=c,t[33]=s,t[34]=u):u=t[34],u},ut=e=>{"use memo";var t;let n=(0,$e.c)(76),r,i,a,l,u;n[0]===e?(r=n[1],i=n[2],a=n[3],l=n[4],u=n[5]):({showTitle:l,vfolderNodeFrgmt:u,project:a,disabledReason:i,...r}=e,n[0]=e,n[1]=r,n[2]=i,n[3]=a,n[4]=l,n[5]=u);let{t:d}=me(),{message:f,modal:p}=P.useApp(),{logger:m}=ee(),h=s(),g=ze(),v=c(),y=o(),b=v==null||(t=v._config)==null?void 0:t.accessKey,{unitedAllowedPermissionByVolume:S}=Ge(y,a.id,b),{getErrorMessage:C}=te(),{startSessionWithDefault:w,upsertSessionNotification:T}=Xe(),E=Ye(),D=(0,ot.useFragment)(ct,u),O;n[6]!==S||n[7]!==D.host?(O=ne(S[(D==null?void 0:D.host)??``],Je),n[6]=S,n[7]=D.host,n[8]=O):O=n[8];let k=O,A;n[9]!==i||n[10]!==E||n[11]!==k||n[12]!==l||n[13]!==d?(A=()=>i||(k?E===null?d(`data.explorer.NoImagesSupportingFileBrowser`):!l&&E?d(`data.explorer.ExecuteFileBrowser`):``:d(`data.explorer.NoPermissionToMountFolder`)),n[9]=i,n[10]=E,n[11]=k,n[12]=l,n[13]=d,n[14]=A):A=n[14];let j=A,M;n[15]!==E||n[16]!==D.entityId||n[17]!==D.metadata.name?(M=()=>({sessionName:`filebrowser-${D.entityId}`,sessionType:`interactive`,environments:{version:E||``},allocationPreset:`minimum-required`,cluster_mode:`single-node`,cluster_size:1,vfolderMounts:[{vfolderId:D.entityId,name:D.metadata.name}],reuseIfExists:!0}),n[15]=E,n[16]=D.entityId,n[17]=D.metadata.name,n[18]=M):M=n[18];let N=M,F;n[19]===j?F=n[20]:(F=j(),n[19]=j,n[20]=F);let I=F,L=!!I,R;n[21]===d?R=n[22]:(R=d(`data.explorer.ExecuteFileBrowser`),n[21]=d,n[22]=R);let z;n[23]===E?z=n[24]:(z=E?void 0:{filter:`grayscale(100%)`},n[23]=E,n[24]=z);let B;n[25]===z?B=n[26]:(B=(0,$.jsx)(`img`,{width:`18px`,src:`/resources/icons/filebrowser.svg`,alt:`File Browser`,style:z}),n[25]=z,n[26]=B);let re=!E||!k||!!i,V;n[27]!==N||n[28]!==E||n[29]!==C||n[30]!==m||n[31]!==f||n[32]!==p||n[33]!==a.id||n[34]!==a.name||n[35]!==w||n[36]!==d||n[37]!==T||n[38]!==D.entityId?(V=async()=>{if(!E)return;let e={...N(),projectName:a.name,projectId:a.id};await w(e).then(e=>{if(e!=null&&e.fulfilled&&e.fulfilled.length>0&&T(e.fulfilled,[{key:`filebrowser-${D.entityId}`,extraData:{appName:`filebrowser`}}]),e!=null&&e.rejected&&e.rejected.length>0){let t=e.rejected[0].reason;p.error({title:t==null?void 0:t.title,content:C(t)})}}).catch(e=>{m.error(`Unexpected error during session creation:`,e),f.error(d(`error.UnexpectedError`))})},n[27]=N,n[28]=E,n[29]=C,n[30]=m,n[31]=f,n[32]=p,n[33]=a.id,n[34]=a.name,n[35]=w,n[36]=d,n[37]=T,n[38]=D.entityId,n[39]=V):V=n[39];let H;n[40]!==l||n[41]!==d?(H=l&&d(`data.explorer.ExecuteFileBrowser`),n[40]=l,n[41]=d,n[42]=H):H=n[42];let U;n[43]!==r||n[44]!==V||n[45]!==H||n[46]!==B||n[47]!==re?(U=(0,$.jsx)(x,{icon:B,disabled:re,action:V,...r,children:H}),n[43]=r,n[44]=V,n[45]=H,n[46]=B,n[47]=re,n[48]=U):U=n[48];let W;n[49]===d?W=n[50]:(W=d(`import.StartWithOptions`),n[49]=d,n[50]=W);let G;n[51]===Symbol.for(`react.memo_cache_sentinel`)?(G=(0,$.jsx)(ie,{size:`1em`}),n[51]=G):G=n[51];let K=!E||!k||!!i,q;n[52]!==W||n[53]!==K?(q={label:W,icon:G,isIconOnly:!0,isDisabled:K},n[52]=W,n[53]=K,n[54]=q):q=n[54];let J;n[55]===d?J=n[56]:(J=d(`import.StartWithOptions`),n[55]=d,n[56]=J);let Y;n[57]!==g||n[58]!==N||n[59]!==a.name||n[60]!==h?(Y=()=>{let e={...N(),projectName:a.name},t=new URLSearchParams;t.set(`formValues`,JSON.stringify(e)),t.set(`step`,`4`),h({pathname:g(`session/start`,{scope:`project`,projectName:a.name}),search:t.toString()})},n[57]=g,n[58]=N,n[59]=a.name,n[60]=h,n[61]=Y):Y=n[61];let X;n[62]!==J||n[63]!==Y?(X=[{label:J,onClick:Y}],n[62]=J,n[63]=Y,n[64]=X):X=n[64];let Z;n[65]!==q||n[66]!==X?(Z=(0,$.jsx)(xe,{button:q,hasChevron:!1,items:X}),n[65]=q,n[66]=X,n[67]=Z):Z=n[67];let ae;n[68]!==U||n[69]!==Z||n[70]!==R?(ae=(0,$.jsxs)(ye,{label:R,children:[U,Z]}),n[68]=U,n[69]=Z,n[70]=R,n[71]=ae):ae=n[71];let oe;return n[72]!==ae||n[73]!==L||n[74]!==I?(oe=(0,$.jsx)(_,{content:I,isEnabled:L,children:ae}),n[72]=ae,n[73]=L,n[74]=I,n[75]=oe):oe=n[75],oe},dt={argumentDefinitions:[],kind:`Fragment`,metadata:null,name:`SFTPServerButtonV2Fragment`,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`host`,storageKey:null},{alias:null,args:null,concreteType:`VFolderMetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null}],storageKey:null}],type:`VFolder`,abstractKey:null};dt.hash=`711e9e4a192cd5b7ec89ea2a45e7f18a`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var ft=e=>{"use memo";let t=(0,$e.c)(10),n=c(),r;t[0]===e?r=t[1]:(r=[`vhostInfo`,e],t[0]=e,t[1]=r);let i;t[2]!==n||t[3]!==e?(i=()=>n.vfolder.list_hosts(e),t[2]=n,t[3]=e,t[4]=i):i=t[4];let a;t[5]!==r||t[6]!==i?(a={queryKey:r,queryFn:i,staleTime:3e5},t[5]=r,t[6]=i,t[7]=a):a=t[7];let{data:o}=u(a),s;return t[8]===o?s=t[9]:(s={vhostInfo:o},t[8]=o,t[9]=s),s},pt=({modal:e,t,error:n,getErrorMessage:r,onGoToUploadSessions:i})=>{
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
e.confirm({title:t(`data.explorer.SFTPSessionCreationFailed`),content:(0,$.jsxs)(w,{direction:`column`,align:`start`,gap:`xs`,children:[(0,$.jsx)(T,{children:r(n,{verbosity:`detail`})}),(0,$.jsx)(T,{type:`secondary`,children:t(`data.explorer.SFTPSessionFailureHint`)})]}),okText:t(`session.GoToUploadSessionList`),cancelText:t(`button.Close`),onOk:i})},mt=e=>{"use memo";
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
let t=(0,$e.c)(35),n,r,i,a,o,s;t[0]===e?(n=t[1],r=t[2],i=t[3],a=t[4],o=t[5],s=t[6]):({showTitle:o,vfolderNodeFrgmt:s,project:a,noProjectTooltip:i,disabledReason:r,...n}=e,t[0]=e,t[1]=n,t[2]=r,t[3]=i,t[4]=a,t[5]=o,t[6]=s);let c=o===void 0||o,{t:l}=me();if(a===null){let e=!!i,r;t[7]===l?r=t[8]:(r=l(`data.explorer.RunSSH/SFTPserver`),t[7]=l,t[8]=r);let a;t[9]===Symbol.for(`react.memo_cache_sentinel`)?(a=(0,$.jsx)(`img`,{width:`18`,height:`18`,src:`/resources/icons/sftp.png`,alt:`SSH / SFTP`}),t[9]=a):a=t[9];let o;t[10]!==c||t[11]!==l?(o=c&&l(`data.explorer.RunSSH/SFTPserver`),t[10]=c,t[11]=l,t[12]=o):o=t[12];let s;t[13]!==n||t[14]!==o?(s=(0,$.jsx)(x,{icon:a,...n,disabled:!0,children:o}),t[13]=n,t[14]=o,t[15]=s):s=t[15];let u;t[16]===l?u=t[17]:(u=l(`import.StartWithOptions`),t[16]=l,t[17]=u);let d;t[18]===Symbol.for(`react.memo_cache_sentinel`)?(d=(0,$.jsx)(ie,{size:`1em`}),t[18]=d):d=t[18];let f;t[19]===u?f=t[20]:(f=(0,$.jsx)(U,{label:u,icon:d,isDisabled:!0}),t[19]=u,t[20]=f);let p;t[21]!==r||t[22]!==s||t[23]!==f?(p=(0,$.jsxs)(ye,{label:r,children:[s,f]}),t[21]=r,t[22]=s,t[23]=f,t[24]=p):p=t[24];let m;return t[25]!==i||t[26]!==p||t[27]!==e?(m=(0,$.jsx)(_,{content:i,isEnabled:e,children:p}),t[25]=i,t[26]=p,t[27]=e,t[28]=m):m=t[28],m}let u;return t[29]!==n||t[30]!==r||t[31]!==a||t[32]!==c||t[33]!==s?(u=(0,$.jsx)(ht,{showTitle:c,vfolderNodeFrgmt:s,project:a,disabledReason:r,...n}),t[29]=n,t[30]=r,t[31]=a,t[32]=c,t[33]=s,t[34]=u):u=t[34],u},ht=e=>{"use memo";var t,n;let r=(0,$e.c)(87),i,a,l,u,d;r[0]===e?(i=r[1],a=r[2],l=r[3],u=r[4],d=r[5]):({showTitle:u,vfolderNodeFrgmt:d,project:l,disabledReason:a,...i}=e,r[0]=e,r[1]=i,r[2]=a,r[3]=l,r[4]=u,r[5]=d);let{logger:f}=ee(),{t:p}=me(),{message:m,modal:h}=P.useApp(),g=s(),v=ze(),y=c(),b=re(),S=o(),C=y==null||(t=y._config)==null?void 0:t.accessKey,{unitedAllowedPermissionByVolume:w}=Ge(S,l.id,C),{vhostInfo:T}=ft(l.id),{getErrorMessage:E}=te(),{startSessionWithDefault:D,upsertSessionNotification:O}=Xe(),{systemSSHImage:A}=Ze(),j=(0,ot.useFragment)(dt,d),M=T==null||(n=T.volume_info[(j==null?void 0:j.host)||``])==null?void 0:n.sftp_scaling_groups,N;r[6]!==w||r[7]!==j.host?(N=ne(w[(j==null?void 0:j.host)??``],Je),r[6]=w,r[7]=j.host,r[8]=N):N=r[8];let F=N,I;r[9]!==a||r[10]!==F||r[11]!==M||r[12]!==u||r[13]!==A||r[14]!==p?(I=()=>a||(F?k(M)?p(`data.explorer.NoSFTPSupportingScalingGroup`):A?!u&&A?p(`data.explorer.RunSSH/SFTPserver`):``:p(`data.explorer.NoImagesSupportingSystemSession`):p(`data.explorer.NoPermissionToMountFolder`)),r[9]=a,r[10]=F,r[11]=M,r[12]=u,r[13]=A,r[14]=p,r[15]=I):I=r[15];let L=I,R;r[16]!==b.allow_manual_image_name_for_session||r[17]!==b.systemSSHImage||r[18]!==(M==null?void 0:M[0])||r[19]!==A||r[20]!==j.entityId||r[21]!==j.metadata.name?(R=()=>({sessionName:`sftp-${j.entityId}`,sessionType:`system`,...b.systemSSHImage&&b.allow_manual_image_name_for_session?{environments:{manual:b.systemSSHImage}}:{environments:{version:A||``}},cluster_mode:`single-node`,cluster_size:1,vfolderMounts:[{vfolderId:j.entityId,name:j==null?void 0:j.metadata.name}],resourceGroup:M==null?void 0:M[0],reuseIfExists:!0}),r[16]=b.allow_manual_image_name_for_session,r[17]=b.systemSSHImage,r[18]=M==null?void 0:M[0],r[19]=A,r[20]=j.entityId,r[21]=j.metadata.name,r[22]=R):R=r[22];let z=R,B;r[23]===L?B=r[24]:(B=L(),r[23]=L,r[24]=B);let V=B,H=!!V,U;r[25]===p?U=r[26]:(U=p(`data.explorer.RunSSH/SFTPserver`),r[25]=p,r[26]=U);let W;r[27]!==a||r[28]!==F||r[29]!==M||r[30]!==A?(W=k(M)||!A||!F||!!a,r[27]=a,r[28]=F,r[29]=M,r[30]=A,r[31]=W):W=r[31];let G;r[32]===Symbol.for(`react.memo_cache_sentinel`)?(G=(0,$.jsx)(`img`,{width:`18`,height:`18`,src:`/resources/icons/sftp.png`,alt:`SSH / SFTP`}),r[32]=G):G=r[32];let K;r[33]!==v||r[34]!==z||r[35]!==E||r[36]!==f||r[37]!==m||r[38]!==h||r[39]!==l.id||r[40]!==l.name||r[41]!==D||r[42]!==p||r[43]!==O||r[44]!==j.entityId||r[45]!==g?(K=async()=>{let e={...z(),projectName:l.name,projectId:l.id};await D(e).then(e=>{if(e!=null&&e.fulfilled&&e.fulfilled.length>0&&O(e.fulfilled,[{key:`sftp-${j.entityId}`}]),e!=null&&e.rejected&&e.rejected.length>0){let t=e.rejected[0].reason;pt({modal:h,t:p,error:t,getErrorMessage:E,onGoToUploadSessions:()=>{g({pathname:v(`session`,{scope:`project`,projectName:l.name}),search:`?type=system`})}})}}).catch(e=>{f.error(`Unexpected error during session creation:`,e),m.error(p(`error.UnexpectedError`))})},r[33]=v,r[34]=z,r[35]=E,r[36]=f,r[37]=m,r[38]=h,r[39]=l.id,r[40]=l.name,r[41]=D,r[42]=p,r[43]=O,r[44]=j.entityId,r[45]=g,r[46]=K):K=r[46];let q;r[47]!==u||r[48]!==p?(q=u&&p(`data.explorer.RunSSH/SFTPserver`),r[47]=u,r[48]=p,r[49]=q):q=r[49];let J;r[50]!==i||r[51]!==q||r[52]!==W||r[53]!==K?(J=(0,$.jsx)(x,{disabled:W,icon:G,action:K,...i,children:q}),r[50]=i,r[51]=q,r[52]=W,r[53]=K,r[54]=J):J=r[54];let Y;r[55]===p?Y=r[56]:(Y=p(`import.StartWithOptions`),r[55]=p,r[56]=Y);let X;r[57]===Symbol.for(`react.memo_cache_sentinel`)?(X=(0,$.jsx)(ie,{size:`1em`}),r[57]=X):X=r[57];let Z;r[58]!==a||r[59]!==F||r[60]!==M||r[61]!==A?(Z=k(M)||!A||!F||!!a,r[58]=a,r[59]=F,r[60]=M,r[61]=A,r[62]=Z):Z=r[62];let ae;r[63]!==Y||r[64]!==Z?(ae={label:Y,icon:X,isIconOnly:!0,isDisabled:Z},r[63]=Y,r[64]=Z,r[65]=ae):ae=r[65];let oe;r[66]===p?oe=r[67]:(oe=p(`import.StartWithOptions`),r[66]=p,r[67]=oe);let se;r[68]!==v||r[69]!==z||r[70]!==l.name||r[71]!==g?(se=()=>{let e={...z(),projectName:l.name},t=new URLSearchParams;t.set(`formValues`,JSON.stringify(e)),t.set(`step`,`4`),g({pathname:v(`session/start`,{scope:`project`,projectName:l.name}),search:t.toString()})},r[68]=v,r[69]=z,r[70]=l.name,r[71]=g,r[72]=se):se=r[72];let ce;r[73]!==oe||r[74]!==se?(ce=[{label:oe,onClick:se}],r[73]=oe,r[74]=se,r[75]=ce):ce=r[75];let le;r[76]!==ae||r[77]!==ce?(le=(0,$.jsx)(xe,{button:ae,hasChevron:!1,alignment:`end`,items:ce}),r[76]=ae,r[77]=ce,r[78]=le):le=r[78];let ue;r[79]!==J||r[80]!==le||r[81]!==U?(ue=(0,$.jsxs)(ye,{label:U,children:[J,le]}),r[79]=J,r[80]=le,r[81]=U,r[82]=ue):ue=r[82];let de;return r[83]!==ue||r[84]!==H||r[85]!==V?(de=(0,$.jsx)(_,{content:V,isEnabled:H,children:ue}),r[83]=ue,r[84]=H,r[85]=V,r[86]=de):de=r[86],de},gt=e=>{"use memo";
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.

Ticket 16 — converted to Astryx. `Grid.useBreakpoint` becomes
`useBAIBreakpoint` (ADR 0020 R3), `Skeleton.Button` becomes the
`BAISkeleton` button variant, and the editable title uses the rebuilt
`EditableVFolderNameV2` (`variant="title"` replaces the antd
`component={Typography.Title}` polymorphism).
*/
let t=(0,$e.c)(27),{vfolderNodeFrgmt:n,titleStyle:r,project:i,noProjectTooltip:a,fileBrowserDisabledReason:o,sftpDisabledReason:s}=e,{lg:c}=m(),l=(0,ot.useFragment)(rt,n??null),u;t[0]===Symbol.for(`react.memo_cache_sentinel`)?(u={"data-testid":`folder-explorer-header`},t[0]=u):u=t[0];let d;t[1]===r?d=t[2]:(d={flex:1,minWidth:180,fontWeight:`normal`,...r},t[1]=r,t[2]=d);let f;t[3]===Symbol.for(`react.memo_cache_sentinel`)?(f={"data-testid":`folder-explorer-title`},t[3]=f):f=t[3];let p;t[4]===l?p=t[5]:(p=l?(0,$.jsx)(Qe,{vfolderNodeIdenticonFrgmt:l,style:{fontSize:`var(--font-size-xl)`}}):(0,$.jsx)(`span`,{style:{display:`inline-flex`,borderColor:`var(--color-border)`,borderWidth:1,borderStyle:`solid`,width:`var(--font-size-2xl)`,height:`var(--font-size-2xl)`,borderRadius:`var(--radius-inner)`}}),t[4]=l,t[5]=p);let h;t[6]!==i||t[7]!==l?(h=l&&(0,$.jsx)(st,{vfolderNodeFrgmt:l,project:i,enableLink:!1,variant:`title`,style:{margin:0,width:`100%`},editable:!0}),t[6]=i,t[7]=l,t[8]=h):h=t[8];let _;t[9]!==d||t[10]!==p||t[11]!==h?(_=(0,$.jsxs)(K,{align:`center`,gap:2,style:d,...f,children:[p,h]}),t[9]=d,t[10]=p,t[11]=h,t[12]=_):_=t[12];let v,y;t[13]===Symbol.for(`react.memo_cache_sentinel`)?(v={marginLeft:`auto`},y={"data-testid":`folder-explorer-actions`},t[13]=v,t[14]=y):(v=t[13],y=t[14]);let b;t[15]!==o||t[16]!==c||t[17]!==a||t[18]!==i||t[19]!==s||t[20]!==l?(b=l&&!(l!=null&&l.unmanagedPath)?(0,$.jsxs)(Q.Suspense,{fallback:(0,$.jsx)(g,{variant:`button`}),children:[(0,$.jsx)(Z,{fallback:null,children:(0,$.jsx)(lt,{vfolderNodeFrgmt:l,showTitle:c,project:i,noProjectTooltip:a,disabledReason:o})}),(0,$.jsx)(Z,{fallback:null,children:(0,$.jsx)(mt,{vfolderNodeFrgmt:l,showTitle:c,project:i,noProjectTooltip:a,disabledReason:s})})]}):null,t[15]=o,t[16]=c,t[17]=a,t[18]=i,t[19]=s,t[20]=l,t[21]=b):b=t[21];let x;t[22]===b?x=t[23]:(x=(0,$.jsx)(K,{justify:`end`,align:`center`,gap:3,style:v,...y,children:b}),t[22]=b,t[23]=x);let S;return t[24]!==x||t[25]!==_?(S=(0,$.jsxs)(K,{justify:`between`,align:`center`,gap:4,width:`100%`,wrap:`wrap`,...u,children:[_,x]}),t[24]=x,t[25]=_,t[26]=S):S=t[26],S},_t=(function(){var e={alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null};return{argumentDefinitions:[],kind:`Fragment`,metadata:null,name:`VFolderAutoMountMetadataSectionFragment`,selections:[e,{alias:null,args:null,concreteType:`VFolderMetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`VFolderAccessControlInfo`,kind:`LinkedField`,name:`accessControl`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`ownershipType`,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`VFolderOwnershipInfo`,kind:`LinkedField`,name:`ownership`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`userId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`projectId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`creatorId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`creatorEmail`,storageKey:null},{kind:`CatchField`,field:{alias:null,args:null,concreteType:`ProjectV2`,kind:`LinkedField`,name:`project`,plural:!1,selections:[{alias:null,args:null,concreteType:`ProjectBasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`type`,storageKey:null}],storageKey:null}],storageKey:null},to:`NULL`}],storageKey:null},{alias:null,args:[{kind:`Literal`,name:`limit`,value:1}],concreteType:`VFolderAutoMountConnection`,kind:`LinkedField`,name:`vfolderAutoMounts`,plural:!1,selections:[{alias:null,args:null,concreteType:`VFolderAutoMountEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`VFolderAutoMount`,kind:`LinkedField`,name:`node`,plural:!1,selections:[e,{alias:null,args:null,kind:`ScalarField`,name:`scopeType`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`scopeId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`mountDestination`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`subpath`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`mountPermission`,storageKey:null},{args:null,kind:`FragmentSpread`,name:`VFolderAutoMountSettingModalFragment`}],storageKey:null}],storageKey:null}],storageKey:`vfolderAutoMounts(limit:1)`}],type:`VFolder`,abstractKey:null}})();_t.hash=`cf939d48b51775da1bb092e70c241ed2`;var vt=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`input`}],t=[{kind:`Variable`,name:`input`,variableName:`input`}],n={alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null};return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`VFolderAutoMountMetadataSectionDeleteMutation`,selections:[{alias:null,args:t,concreteType:`DeleteVFolderAutoMountPayload`,kind:`LinkedField`,name:`deleteVfolderAutoMount`,plural:!1,selections:[{alias:null,args:null,concreteType:`VFolderAutoMount`,kind:`LinkedField`,name:`vfolderAutoMount`,plural:!1,selections:[n,{alias:null,args:null,concreteType:`VFolder`,kind:`LinkedField`,name:`vfolder`,plural:!1,selections:[n,{args:null,kind:`FragmentSpread`,name:`VFolderNodesV2AutoMountCellFragment`}],storageKey:null}],storageKey:null}],storageKey:null}],type:`Mutation`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`VFolderAutoMountMetadataSectionDeleteMutation`,selections:[{alias:null,args:t,concreteType:`DeleteVFolderAutoMountPayload`,kind:`LinkedField`,name:`deleteVfolderAutoMount`,plural:!1,selections:[{alias:null,args:null,concreteType:`VFolderAutoMount`,kind:`LinkedField`,name:`vfolderAutoMount`,plural:!1,selections:[n,{alias:null,args:null,concreteType:`VFolder`,kind:`LinkedField`,name:`vfolder`,plural:!1,selections:[n,{alias:null,args:[{kind:`Literal`,name:`limit`,value:1}],concreteType:`VFolderAutoMountConnection`,kind:`LinkedField`,name:`vfolderAutoMounts`,plural:!1,selections:[{alias:null,args:null,concreteType:`VFolderAutoMountEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`VFolderAutoMount`,kind:`LinkedField`,name:`node`,plural:!1,selections:[n,{alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`scopeType`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`scopeId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`mountDestination`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`subpath`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`mountPermission`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:`vfolderAutoMounts(limit:1)`}],storageKey:null}],storageKey:null}],storageKey:null}]},params:{cacheID:`6b67bbeac935852df90fbf4088c27bae`,id:null,metadata:{},name:`VFolderAutoMountMetadataSectionDeleteMutation`,operationKind:`mutation`,text:`mutation VFolderAutoMountMetadataSectionDeleteMutation(
  $input: DeleteVFolderAutoMountInput!
) {
  deleteVfolderAutoMount(input: $input) {
    vfolderAutoMount {
      id
      vfolder {
        id
        ...VFolderNodesV2AutoMountCellFragment
      }
    }
  }
}

fragment VFolderAutoMountSettingModalFragment on VFolderAutoMount {
  entityId
  mountDestination
  subpath
  mountPermission
}

fragment VFolderNodesV2AutoMountCellFragment on VFolder {
  vfolderAutoMounts(limit: 1) {
    edges {
      node {
        id
        entityId
        scopeType
        scopeId
        mountDestination
        subpath
        mountPermission
        ...VFolderAutoMountSettingModalFragment
      }
    }
  }
}
`}}})();vt.hash=`be8bee9cc2b1cf5cb66c7d47ef5d1739`;var yt=(function(){var e={defaultValue:null,kind:`LocalArgument`,name:`scopeId`},t={defaultValue:null,kind:`LocalArgument`,name:`scopeType`},n=[{alias:null,args:[{fields:[{fields:[{kind:`Literal`,name:`entityType`,value:`vfolder_auto_mount`},{kind:`Variable`,name:`scopeId`,variableName:`scopeId`},{kind:`Variable`,name:`scopeType`,variableName:`scopeType`}],kind:`ObjectValue`,name:`target`}],kind:`ObjectValue`,name:`input`}],concreteType:`MyScopePermissionsPayload`,kind:`LinkedField`,name:`myScopePermissions`,plural:!1,selections:[{alias:null,args:null,concreteType:`ScopeEntityPermission`,kind:`LinkedField`,name:`item`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`permissions`,storageKey:null}],storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:[e,t],kind:`Fragment`,metadata:null,name:`VFolderAutoMountMetadataSectionPermissionQuery`,selections:n,type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[t,e],kind:`Operation`,name:`VFolderAutoMountMetadataSectionPermissionQuery`,selections:n},params:{cacheID:`66daad7b484585ae6025c4178fc5e613`,id:null,metadata:{},name:`VFolderAutoMountMetadataSectionPermissionQuery`,operationKind:`query`,text:`query VFolderAutoMountMetadataSectionPermissionQuery(
  $scopeType: String!
  $scopeId: UUID!
) {
  myScopePermissions(input: {target: {scopeType: $scopeType, scopeId: $scopeId, entityType: "vfolder_auto_mount"}}) {
    item {
      permissions
    }
  }
}
`}}})();yt.hash=`bf478fa8dce393db1d1452ae9e9a5e4f`;var bt={argumentDefinitions:[],kind:`Fragment`,metadata:null,name:`VFolderAutoMountSettingModalFragment`,selections:[{alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`mountDestination`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`subpath`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`mountPermission`,storageKey:null}],type:`VFolderAutoMount`,abstractKey:null};bt.hash=`9403e3e17e69c14494dc82a674bc5f22`;var xt=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`input`}],t=[{kind:`Variable`,name:`input`,variableName:`input`}],n={alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null};return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`VFolderAutoMountSettingModalCreateMutation`,selections:[{alias:null,args:t,concreteType:`CreateVFolderAutoMountPayload`,kind:`LinkedField`,name:`createVfolderAutoMount`,plural:!1,selections:[{alias:null,args:null,concreteType:`VFolderAutoMount`,kind:`LinkedField`,name:`vfolderAutoMount`,plural:!1,selections:[n,{alias:null,args:null,concreteType:`VFolder`,kind:`LinkedField`,name:`vfolder`,plural:!1,selections:[n,{args:null,kind:`FragmentSpread`,name:`VFolderNodesV2AutoMountCellFragment`}],storageKey:null}],storageKey:null}],storageKey:null}],type:`Mutation`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`VFolderAutoMountSettingModalCreateMutation`,selections:[{alias:null,args:t,concreteType:`CreateVFolderAutoMountPayload`,kind:`LinkedField`,name:`createVfolderAutoMount`,plural:!1,selections:[{alias:null,args:null,concreteType:`VFolderAutoMount`,kind:`LinkedField`,name:`vfolderAutoMount`,plural:!1,selections:[n,{alias:null,args:null,concreteType:`VFolder`,kind:`LinkedField`,name:`vfolder`,plural:!1,selections:[n,{alias:null,args:[{kind:`Literal`,name:`limit`,value:1}],concreteType:`VFolderAutoMountConnection`,kind:`LinkedField`,name:`vfolderAutoMounts`,plural:!1,selections:[{alias:null,args:null,concreteType:`VFolderAutoMountEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`VFolderAutoMount`,kind:`LinkedField`,name:`node`,plural:!1,selections:[n,{alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`scopeType`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`scopeId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`mountDestination`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`subpath`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`mountPermission`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:`vfolderAutoMounts(limit:1)`}],storageKey:null}],storageKey:null}],storageKey:null}]},params:{cacheID:`7aebe7590733c8cde8c6cd2bc30b08bf`,id:null,metadata:{},name:`VFolderAutoMountSettingModalCreateMutation`,operationKind:`mutation`,text:`mutation VFolderAutoMountSettingModalCreateMutation(
  $input: CreateVFolderAutoMountInput!
) {
  createVfolderAutoMount(input: $input) {
    vfolderAutoMount {
      id
      vfolder {
        id
        ...VFolderNodesV2AutoMountCellFragment
      }
    }
  }
}

fragment VFolderAutoMountSettingModalFragment on VFolderAutoMount {
  entityId
  mountDestination
  subpath
  mountPermission
}

fragment VFolderNodesV2AutoMountCellFragment on VFolder {
  vfolderAutoMounts(limit: 1) {
    edges {
      node {
        id
        entityId
        scopeType
        scopeId
        mountDestination
        subpath
        mountPermission
        ...VFolderAutoMountSettingModalFragment
      }
    }
  }
}
`}}})();xt.hash=`7f834750fb7e07a3ce36516ce0ef64f0`;var St=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`input`}],t=[{kind:`Variable`,name:`input`,variableName:`input`}],n={alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},r={alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},i={alias:null,args:null,kind:`ScalarField`,name:`mountDestination`,storageKey:null},a={alias:null,args:null,kind:`ScalarField`,name:`subpath`,storageKey:null},o={alias:null,args:null,kind:`ScalarField`,name:`mountPermission`,storageKey:null};return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`VFolderAutoMountSettingModalUpdateMutation`,selections:[{alias:null,args:t,concreteType:`UpdateVFolderAutoMountPayload`,kind:`LinkedField`,name:`updateVfolderAutoMount`,plural:!1,selections:[{alias:null,args:null,concreteType:`VFolderAutoMount`,kind:`LinkedField`,name:`vfolderAutoMount`,plural:!1,selections:[n,{args:null,kind:`FragmentSpread`,name:`VFolderAutoMountSettingModalFragment`},{alias:null,args:null,concreteType:`VFolder`,kind:`LinkedField`,name:`vfolder`,plural:!1,selections:[n,{args:null,kind:`FragmentSpread`,name:`VFolderNodesV2AutoMountCellFragment`}],storageKey:null}],storageKey:null}],storageKey:null}],type:`Mutation`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`VFolderAutoMountSettingModalUpdateMutation`,selections:[{alias:null,args:t,concreteType:`UpdateVFolderAutoMountPayload`,kind:`LinkedField`,name:`updateVfolderAutoMount`,plural:!1,selections:[{alias:null,args:null,concreteType:`VFolderAutoMount`,kind:`LinkedField`,name:`vfolderAutoMount`,plural:!1,selections:[n,r,i,a,o,{alias:null,args:null,concreteType:`VFolder`,kind:`LinkedField`,name:`vfolder`,plural:!1,selections:[n,{alias:null,args:[{kind:`Literal`,name:`limit`,value:1}],concreteType:`VFolderAutoMountConnection`,kind:`LinkedField`,name:`vfolderAutoMounts`,plural:!1,selections:[{alias:null,args:null,concreteType:`VFolderAutoMountEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`VFolderAutoMount`,kind:`LinkedField`,name:`node`,plural:!1,selections:[n,r,{alias:null,args:null,kind:`ScalarField`,name:`scopeType`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`scopeId`,storageKey:null},i,a,o],storageKey:null}],storageKey:null}],storageKey:`vfolderAutoMounts(limit:1)`}],storageKey:null}],storageKey:null}],storageKey:null}]},params:{cacheID:`77f37aca7146cbe21739ed667dcc5203`,id:null,metadata:{},name:`VFolderAutoMountSettingModalUpdateMutation`,operationKind:`mutation`,text:`mutation VFolderAutoMountSettingModalUpdateMutation(
  $input: UpdateVFolderAutoMountInput!
) {
  updateVfolderAutoMount(input: $input) {
    vfolderAutoMount {
      id
      ...VFolderAutoMountSettingModalFragment
      vfolder {
        id
        ...VFolderNodesV2AutoMountCellFragment
      }
    }
  }
}

fragment VFolderAutoMountSettingModalFragment on VFolderAutoMount {
  entityId
  mountDestination
  subpath
  mountPermission
}

fragment VFolderNodesV2AutoMountCellFragment on VFolder {
  vfolderAutoMounts(limit: 1) {
    edges {
      node {
        id
        entityId
        scopeType
        scopeId
        mountDestination
        subpath
        mountPermission
        ...VFolderAutoMountSettingModalFragment
      }
    }
  }
}
`}}})();St.hash=`6d9eb6d8e17550253255598337cd0c9c`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var Ct=({scopeType:e,scopeId:t,vfolderAutoMountFrgmt:n,vfolder:r,otherUserEmail:i,onRequestClose:a,...o})=>{"use memo";let{t:s}=me(),{message:c}=P.useApp(),{getErrorMessage:l}=te(),u=(0,Q.useRef)(null),[d,f]=(0,Q.useState)(!1),p=(0,ot.useFragment)(bt,n),m=!!p,g=h(xt),_=h(St),y=async()=>{var n;let i;try{var o;i=await((o=u.current)==null?void 0:o.validateFields())}catch{return}let d=((n=i.subpath)==null?void 0:n.trim())||`.`;f(!0);try{p?(await _({input:{id:p.entityId,mountDestination:i.mountDestination.trim(),subpath:d,mountPermission:i.mountPermission}}),c.success(s(`autoMount.AutoMountUpdated`))):(await g({input:{scope:{scopeType:e,scopeId:t},vfolderId:r.id,mountDestination:i.mountDestination.trim(),subpath:d,mountPermission:i.mountPermission}}),c.success(s(`autoMount.AutoMountAdded`))),a(!0)}catch(e){c.error(l(e))}finally{f(!1)}};return(0,$.jsxs)(S,{...o,title:s(m?`autoMount.EditAutoMount`:`autoMount.AddAutoMount`),okText:s(m?`button.Save`:`button.Add`),onOk:y,onCancel:()=>a(!1),confirmLoading:d,children:[i?(0,$.jsx)(J,{status:`warning`,title:s(`autoMount.SetOnOtherUserAutoMount`,{email:i})}):null,(0,$.jsxs)(b,{ref:u,layout:`vertical`,initialValues:{mountDestination:(p==null?void 0:p.mountDestination)??``,subpath:(p==null?void 0:p.subpath)??`.`,mountPermission:(p==null?void 0:p.mountPermission)??`READ_WRITE`},children:[(0,$.jsx)(v,{label:s(`autoMount.Folder`),children:(0,$.jsxs)(K,{gap:2,vAlign:`center`,children:[(0,$.jsx)(se,{size:`1em`}),(0,$.jsx)(T,{strong:!0,children:r.name})]})}),(0,$.jsx)(v,{name:`mountDestination`,label:s(`autoMount.MountDestination`),extra:s(`autoMount.MountDestinationDesc`),rules:[{required:!0,whitespace:!0,message:s(`autoMount.PleaseEnterMountDestination`)}],children:(0,$.jsx)(j,{"aria-label":s(`autoMount.MountDestination`),placeholder:`/home/work/data`})}),(0,$.jsx)(v,{name:`subpath`,label:s(`autoMount.Subpath`),extra:s(`autoMount.SubpathDesc`),children:(0,$.jsx)(j,{"aria-label":s(`autoMount.Subpath`),placeholder:`.`})}),(0,$.jsx)(v,{name:`mountPermission`,label:s(`autoMount.MountPermission`),rules:[{required:!0}],children:(0,$.jsx)(ve,{showSearch:!1,"aria-label":s(`autoMount.MountPermission`),options:[{value:`READ_ONLY`,label:s(`data.ReadOnly`)},{value:`READ_WRITE`,label:s(`data.ReadWrite`)},{value:`RW_DELETE`,label:s(`autoMount.ReadWriteDelete`)}]})})]})]})},wt=e=>{"use memo";
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var t,n,r;let i=(0,$e.c)(61),{vfolderFrgmt:a}=e,{t:o}=me(),{message:s}=P.useApp(),{getErrorMessage:l}=te(),[u,d]=(0,Q.useState)(!1),f=c(),p=(0,ot.useFragment)(_t,a),m=((t=p.vfolderAutoMounts)==null||(t=t.edges[0])==null?void 0:t.node)??null,g;i[0]===p.ownership?g=i[1]:(g=p.ownership??{},i[0]=p.ownership,i[1]=g);let{userId:_,projectId:v,creatorId:y,project:b}=g,x;bb0:{var S;if(((S=p.accessControl)==null?void 0:S.ownershipType)===`USER`){let e;i[2]===_?e=i[3]:(e=_?{scopeType:`USER`,scopeId:_}:null,i[2]=_,i[3]=e),x=e;break bb0}if(!v||!b){x=null;break bb0}if(b.basicInfo.type!==`PERSONAL`){let e;i[4]===v?e=i[5]:(e={scopeType:`PROJECT`,scopeId:v},i[4]=v,i[5]=e),x=e;break bb0}let e;i[6]===y?e=i[7]:(e=y?{scopeType:`USER`,scopeId:y}:null,i[6]=y,i[7]=e),x=e}let ee=x,C;i[8]!==ee||i[9]!==m?(C=m?{scopeType:m.scopeType,scopeId:m.scopeId}:ee,i[8]=ee,i[9]=m,i[10]=C):C=i[10];let w=C,E=h(vt),D;i[11]!==m||i[12]!==E||i[13]!==l||i[14]!==s||i[15]!==o?(D=async()=>{if(m)try{await E({input:{id:m.entityId}}),s.success(o(`autoMount.AutoMountRemoved`))}catch(e){let t=e;s.error(l(t))}},i[11]=m,i[12]=E,i[13]=l,i[14]=s,i[15]=o,i[16]=D):D=i[16];let O=D,k;i[17]!==m||i[18]!==O||i[19]!==o?(k=e=>m?[{key:`edit-auto-mount`,title:o(`autoMount.EditAutoMount`),icon:(0,$.jsx)(le,{}),disabled:e(`UPDATE`),onClick:()=>d(!0)},{key:`remove-auto-mount`,title:o(`autoMount.RemoveAutoMount`),icon:(0,$.jsx)(pe,{}),type:`danger`,disabled:e(`SOFT_DELETE`),popConfirm:{title:o(`autoMount.RemoveAutoMountConfirm`),description:m.mountDestination,okButtonProps:{danger:!0},okText:o(`button.Remove`),onConfirm:O}}]:[{key:`add-auto-mount`,title:o(`autoMount.AddAutoMount`),icon:(0,$.jsx)(ce,{}),disabled:e(`CREATE`),onClick:()=>d(!0)}],i[17]=m,i[18]=O,i[19]=o,i[20]=k):k=i[20];let A=k,j;i[21]===o?j=i[22]:(j=o(`autoMount.AutoMount`),i[21]=o,i[22]=j);let M;i[23]===j?M=i[24]:(M=(0,$.jsx)(T,{strong:!0,children:j}),i[23]=j,i[24]=M);let ne;i[25]!==(w==null?void 0:w.scopeType)||i[26]!==o?(ne=(w==null?void 0:w.scopeType)===`PROJECT`?o(`autoMount.FolderProjectAutoMountDesc`):o(`autoMount.FolderUserAutoMountDesc`),i[25]=w==null?void 0:w.scopeType,i[26]=o,i[27]=ne):ne=i[27];let N;i[28]===ne?N=i[29]:(N=(0,$.jsx)(be,{title:ne}),i[28]=ne,i[29]=N);let F;i[30]!==M||i[31]!==N?(F=(0,$.jsxs)(K,{gap:1,vAlign:`center`,children:[M,N]}),i[30]=M,i[31]=N,i[32]=F):F=i[32];let I=F,L;i[33]===o?L=i[34]:(L=()=>({reason:o(`autoMount.NoPermissionToSetAutoMount`)}),i[33]=o,i[34]=L);let R;i[35]!==A||i[36]!==L?(R=A(L),i[35]=A,i[36]=L,i[37]=R):R=i[37];let z;i[38]!==R||i[39]!==I?(z=(0,$.jsx)(we,{title:I,showActions:`always`,actions:R}),i[38]=R,i[39]=I,i[40]=z):z=i[40];let B=z,re;i[41]!==A||i[42]!==B||i[43]!==w||i[44]!==I?(re=w?(0,$.jsx)(Q.Suspense,{fallback:B,children:(0,$.jsx)(Tt,{scope:w,title:I,buildActions:A})}):B,i[41]=A,i[42]=B,i[43]=w,i[44]=I,i[45]=re):re=i[45];let V;i[46]!==m||i[47]!==o?(V=m?(0,$.jsxs)(ge,{columns:`single`,children:[(0,$.jsx)(he,{label:o(`autoMount.MountDestination`),children:(0,$.jsx)(T,{code:!0,children:m.mountDestination})}),(0,$.jsx)(he,{label:o(`autoMount.Subpath`),children:(0,$.jsx)(T,{code:!0,children:m.subpath})}),(0,$.jsx)(he,{label:o(`autoMount.MountPermission`),children:m.mountPermission===`READ_ONLY`?o(`data.ReadOnly`):m.mountPermission===`READ_WRITE`?o(`data.ReadWrite`):o(`autoMount.ReadWriteDelete`)})]}):(0,$.jsx)(T,{type:`secondary`,children:o(`autoMount.NotAutoMounted`)}),i[46]=m,i[47]=o,i[48]=V):V=i[48];let H;if(i[49]!==m||i[50]!==f||i[51]!==u||i[52]!==w||i[53]!==p.entityId||i[54]!==((n=p.metadata)==null?void 0:n.name)||i[55]!==((r=p.ownership)==null?void 0:r.creatorEmail)){var U,W,G,ie;H=w?(0,$.jsx)(Ct,{open:u,unmountOnClose:!0,scopeType:w.scopeType,scopeId:w.scopeId,vfolder:{id:p.entityId,name:((U=p.metadata)==null?void 0:U.name)??``},vfolderAutoMountFrgmt:m,otherUserEmail:w.scopeType===`USER`&&w.scopeId!==f.user_uuid?((W=p.ownership)==null?void 0:W.creatorEmail)??w.scopeId:null,onRequestClose:()=>d(!1)}):null,i[49]=m,i[50]=f,i[51]=u,i[52]=w,i[53]=p.entityId,i[54]=(G=p.metadata)==null?void 0:G.name,i[55]=(ie=p.ownership)==null?void 0:ie.creatorEmail,i[56]=H}else H=i[56];let q;return i[57]!==re||i[58]!==V||i[59]!==H?(q=(0,$.jsxs)(X,{gap:2,align:`stretch`,children:[re,V,H]}),i[57]=re,i[58]=V,i[59]=H,i[60]=q):q=i[60],q},Tt=e=>{"use memo";let t=(0,$e.c)(20),{scope:n,title:r,buildActions:i}=e,{t:a}=me(),o=n.scopeType===`PROJECT`?`project`:`user`,s;t[0]!==n.scopeId||t[1]!==o?(s={scopeType:o,scopeId:n.scopeId},t[0]=n.scopeId,t[1]=o,t[2]=s):s=t[2];let c;t[3]===Symbol.for(`react.memo_cache_sentinel`)?(c={fetchPolicy:`store-and-network`},t[3]=c):c=t[3];let{myScopePermissions:l}=(0,ot.useLazyLoadQuery)(yt,s,c),u;t[4]===(l==null?void 0:l.item.permissions)?u=t[5]:(u=(l==null?void 0:l.item.permissions)??[],t[4]=l==null?void 0:l.item.permissions,t[5]=u);let d=u,f,p,m,h;if(t[6]!==i||t[7]!==d||t[8]!==n.scopeType||t[9]!==a||t[10]!==r){let e=n.scopeType===`PROJECT`?a(`autoMount.NoPermissionToSetProjectAutoMount`):a(`autoMount.NoPermissionToSetAutoMount`);f=we,p=r,m=`always`,h=i(t=>ne(d,t)?void 0:{reason:e}),t[6]=i,t[7]=d,t[8]=n.scopeType,t[9]=a,t[10]=r,t[11]=f,t[12]=p,t[13]=m,t[14]=h}else f=t[11],p=t[12],m=t[13],h=t[14];let g;return t[15]!==f||t[16]!==p||t[17]!==m||t[18]!==h?(g=(0,$.jsx)(f,{title:p,showActions:m,actions:h}),t[15]=f,t[16]=p,t[17]=m,t[18]=h,t[19]=g):g=t[19],g},Et=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`vfolderId`}],t={alias:null,args:[{kind:`Variable`,name:`vfolderId`,variableName:`vfolderId`}],concreteType:`VFolderMountPoliciesPayload`,kind:`LinkedField`,name:`vfolderMountPolicies`,plural:!1,selections:[{alias:null,args:null,concreteType:`VFolderMountPolicy`,kind:`LinkedField`,name:`items`,plural:!0,selections:[{alias:null,args:null,kind:`ScalarField`,name:`userId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`permission`,storageKey:null}],storageKey:null}],storageKey:null};return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`VFolderNodeDescriptionV2MountPolicyQuery`,selections:[{kind:`CatchField`,field:t,to:`NULL`}],type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`VFolderNodeDescriptionV2MountPolicyQuery`,selections:[t]},params:{cacheID:`610955be2509cc8f7b03599e7866c583`,id:null,metadata:{},name:`VFolderNodeDescriptionV2MountPolicyQuery`,operationKind:`query`,text:`query VFolderNodeDescriptionV2MountPolicyQuery(
  $vfolderId: UUID!
) {
  vfolderMountPolicies(vfolderId: $vfolderId) {
    items {
      userId
      permission
    }
  }
}
`}}})();Et.hash=`caddb3c482e07b2f73824b6d1714c326`;var Dt=(function(){var e={alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null};return{argumentDefinitions:[],kind:`Fragment`,metadata:null,name:`VFolderNodeDescriptionV2Fragment`,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`host`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`status`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`unmanagedPath`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`permissions`,storageKey:null},{alias:null,args:[{kind:`Literal`,name:`limit`,value:100}],concreteType:`EntityLabelConnection`,kind:`LinkedField`,name:`entityLabels`,plural:!1,selections:[{args:null,kind:`FragmentSpread`,name:`BAIEntityLabelTokensFragment`},{args:null,kind:`FragmentSpread`,name:`BAIEntityLabelSettingModalFragment`}],storageKey:`entityLabels(limit:100)`},{alias:null,args:null,concreteType:`VFolderMetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[e,{alias:null,args:null,kind:`ScalarField`,name:`usageMode`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cloneable`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`createdAt`,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`VFolderAccessControlInfo`,kind:`LinkedField`,name:`accessControl`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`ownershipType`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`permission`,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`VFolderQuotaInfo`,kind:`LinkedField`,name:`quota`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`maxFiles`,storageKey:null},{alias:null,args:null,concreteType:`BinarySizeInfo`,kind:`LinkedField`,name:`maxSize`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`expr`,storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`VFolderOwnershipInfo`,kind:`LinkedField`,name:`ownership`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`userId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`projectId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`creatorId`,storageKey:null},{alias:null,args:null,concreteType:`UserV2`,kind:`LinkedField`,name:`user`,plural:!1,selections:[{alias:null,args:null,concreteType:`UserV2BasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`email`,storageKey:null}],storageKey:null}],storageKey:null},{kind:`CatchField`,field:{alias:null,args:null,concreteType:`ProjectV2`,kind:`LinkedField`,name:`project`,plural:!1,selections:[{alias:null,args:null,concreteType:`ProjectBasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:[e],storageKey:null}],storageKey:null},to:`NULL`}],storageKey:null},{args:null,kind:`FragmentSpread`,name:`useVirtualFolderNodePathV2Fragment`}],type:`VFolder`,abstractKey:null}})();Dt.hash=`e0332eee328f1527e3bdc4dfd7a6dc68`;var Ot=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`vfolderId`}],t=[{kind:`Variable`,name:`vfolderId`,variableName:`vfolderId`}],n={alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},r=[{kind:`Literal`,name:`limit`,value:100}];return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`VFolderNodeDescriptionV2LabelsRefreshQuery`,selections:[{alias:null,args:t,concreteType:`VFolder`,kind:`LinkedField`,name:`vfolderV2`,plural:!1,selections:[n,{alias:null,args:r,concreteType:`EntityLabelConnection`,kind:`LinkedField`,name:`entityLabels`,plural:!1,selections:[{args:null,kind:`FragmentSpread`,name:`BAIEntityLabelTokensFragment`},{args:null,kind:`FragmentSpread`,name:`BAIEntityLabelSettingModalFragment`}],storageKey:`entityLabels(limit:100)`}],storageKey:null}],type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`VFolderNodeDescriptionV2LabelsRefreshQuery`,selections:[{alias:null,args:t,concreteType:`VFolder`,kind:`LinkedField`,name:`vfolderV2`,plural:!1,selections:[n,{alias:null,args:r,concreteType:`EntityLabelConnection`,kind:`LinkedField`,name:`entityLabels`,plural:!1,selections:[{alias:null,args:null,concreteType:`EntityLabelEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`EntityLabel`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`key`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`value`,storageKey:null},n,{alias:null,args:null,kind:`ScalarField`,name:`fieldId`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:`entityLabels(limit:100)`}],storageKey:null}]},params:{cacheID:`e389a8c254f0441e39ce094268e4ce53`,id:null,metadata:{},name:`VFolderNodeDescriptionV2LabelsRefreshQuery`,operationKind:`query`,text:`query VFolderNodeDescriptionV2LabelsRefreshQuery(
  $vfolderId: UUID!
) {
  vfolderV2(vfolderId: $vfolderId) {
    id
    entityLabels(limit: 100) {
      ...BAIEntityLabelTokensFragment
      ...BAIEntityLabelSettingModalFragment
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
`}}})();Ot.hash=`93cbf445442c4636698ea967a8710f21`;var kt={argumentDefinitions:[],kind:`Fragment`,metadata:null,name:`useVirtualFolderNodePathV2Fragment`,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},{alias:null,args:null,concreteType:`VFolderMetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`quotaScopeId`,storageKey:null}],storageKey:null}],type:`VFolder`,abstractKey:null};kt.hash=`4a306d6a09f82bd5a1a8aadc00c32e30`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var At=e=>{var t;let n=(0,ot.useFragment)(kt,e),[r=``,i=``]=E((n==null||(t=n.metadata)==null?void 0:t.quotaScopeId)??``,`:`),a=n.entityId,o=a.slice(0,2),s=a.slice(2,4),c=a.slice(4);return{quotaScopeType:r,quotaScopeIdWithoutType:i,vfolderId:a,vfolderIdPrefix1:o,vfolderIdPrefix2:s,vfolderIdRest:c,vfolderPath:i?`${i.replaceAll(`-`,``)}/${o}/${s}/${c.replaceAll(`-`,``)}`:``}},jt=e=>{"use memo";
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.

Ticket 16 — converted to Astryx. `BAIText monospace` becomes
`Text type="code"`; the copyable segments render `BAIText code copyable`
(truncated display, full-value copy via `copyable.text`).

FR-3517: every segment carries `size="sm"` — the legacy render sized this path
down (`fontSize: '0.9em'`) so it did not outweigh sibling metadata values.
*/
let t=(0,$e.c)(39),{vfolderNodeFrgmt:n}=e,{quotaScopeType:r,quotaScopeIdWithoutType:i,vfolderId:a,vfolderIdPrefix1:o,vfolderIdPrefix2:s,vfolderIdRest:c}=At(n),l,u;t[0]===Symbol.for(`react.memo_cache_sentinel`)?(l=(0,$.jsx)(V,{type:`code`,size:`sm`,color:`secondary`,children:`(root)`}),u=(0,$.jsx)(V,{type:`code`,size:`sm`,color:`secondary`,children:`/`}),t[0]=l,t[1]=u):(l=t[0],u=t[1]);let d,f;t[2]===i?(d=t[3],f=t[4]):(d={text:i},f=B(i.replaceAll(`-`,``),{length:15}),t[2]=i,t[3]=d,t[4]=f);let p;t[5]!==d||t[6]!==f?(p=(0,$.jsx)(T,{code:!0,size:`sm`,copyable:d,children:f}),t[5]=d,t[6]=f,t[7]=p):p=t[7];let m;t[8]===r?m=t[9]:(m=y(r),t[8]=r,t[9]=m);let h;t[10]===m?h=t[11]:(h=(0,$.jsxs)(V,{type:`supporting`,children:[`Quota Scope ID (`,m,`)`]}),t[10]=m,t[11]=h);let g;t[12]!==p||t[13]!==h?(g=(0,$.jsxs)(X,{align:`start`,justify:`start`,children:[p,h]}),t[12]=p,t[13]=h,t[14]=g):g=t[14];let _;t[15]===Symbol.for(`react.memo_cache_sentinel`)?(_=(0,$.jsx)(V,{type:`code`,size:`sm`,color:`secondary`,children:`/`}),t[15]=_):_=t[15];let v;t[16]===o?v=t[17]:(v=(0,$.jsx)(V,{type:`code`,size:`sm`,children:o}),t[16]=o,t[17]=v);let b;t[18]===Symbol.for(`react.memo_cache_sentinel`)?(b=(0,$.jsx)(V,{type:`code`,size:`sm`,color:`secondary`,children:`/`}),t[18]=b):b=t[18];let x;t[19]===s?x=t[20]:(x=(0,$.jsx)(V,{type:`code`,size:`sm`,children:s}),t[19]=s,t[20]=x);let S;t[21]===Symbol.for(`react.memo_cache_sentinel`)?(S=(0,$.jsx)(V,{type:`code`,size:`sm`,color:`secondary`,children:`/`}),t[21]=S):S=t[21];let ee;t[22]===a?ee=t[23]:(ee={text:a},t[22]=a,t[23]=ee);let C;t[24]===c?C=t[25]:(C=B(c.replaceAll(`-`,``),{length:7}),t[24]=c,t[25]=C);let w;t[26]!==ee||t[27]!==C?(w=(0,$.jsx)(T,{code:!0,size:`sm`,copyable:ee,children:C}),t[26]=ee,t[27]=C,t[28]=w):w=t[28];let E;t[29]!==v||t[30]!==x||t[31]!==w?(E=(0,$.jsxs)(K,{gap:3,children:[v,b,x,S,w]}),t[29]=v,t[30]=x,t[31]=w,t[32]=E):E=t[32];let D;t[33]===Symbol.for(`react.memo_cache_sentinel`)?(D=(0,$.jsx)(V,{type:`supporting`,children:`VFolder ID`}),t[33]=D):D=t[33];let O;t[34]===E?O=t[35]:(O=(0,$.jsxs)(X,{align:`start`,justify:`start`,children:[E,D]}),t[34]=E,t[35]=O);let te;return t[36]!==O||t[37]!==g?(te=(0,$.jsxs)(K,{align:`start`,justify:`start`,wrap:`wrap`,gap:3,children:[l,u,g,_,O]}),t[36]=O,t[37]=g,t[38]=te):te=t[38],te},Mt=e(ae(),1),Nt=e=>{"use memo";
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.

Ticket 16 — converted to Astryx. antd `Descriptions bordered size="small"`
becomes `MetadataList columns="single"` (MAPPING §4: `bordered`/`size` have
no destination and are DROPPED, defaults-first). The status tag routes
through the repo-global ticket-13 lookup and copyable values use
`BAIText copyable`. The mount permission is edited from the share modal
(#10647), not here.
*/
let t=(0,$e.c)(5),{permission:n}=e,{t:r}=me(),i;t[0]!==n||t[1]!==r?(i=r(n===`READ_ONLY`?`data.ReadOnly`:n===`READ_WRITE`||n===`RW_DELETE`?`data.ReadWrite`:`data.folders.NoMountPermission`),t[0]=n,t[1]=r,t[2]=i):i=t[2];let a;return t[3]===i?a=t[4]:(a=(0,$.jsx)(T,{children:i}),t[3]=i,t[4]=a),a},Pt=e=>{"use memo";let t=(0,$e.c)(7),{vfolderId:n,defaultPermission:r}=e,[i]=Ae(),a;t[0]===n?a=t[1]:(a={vfolderId:n},t[0]=n,t[1]=a);let{vfolderMountPolicies:o}=(0,ot.useLazyLoadQuery)(Et,a),s;t[2]!==(i==null?void 0:i.uuid)||t[3]!==(o==null?void 0:o.items)?(s=z(o==null?void 0:o.items,{userId:i==null?void 0:i.uuid}),t[2]=i==null?void 0:i.uuid,t[3]=o==null?void 0:o.items,t[4]=s):s=t[4];let c=s,l=(c==null?void 0:c.permission)??r,u;return t[5]===l?u=t[6]:(u=(0,$.jsx)(Nt,{permission:l}),t[5]=l,t[6]=u),u},Ft=e=>{"use memo";var t;let n=(0,$e.c)(63),r,i;n[0]===e?(r=n[1],i=n[2]):({vfolderNodeFrgmt:i,...r}=e,n[0]=e,n[1]=r,n[2]=i);let{t:a}=me(),[o]=Ae(),s=(0,ot.useFragment)(Dt,i),{vfolderPath:c}=At(s),l=(0,ot.useRelayEnvironment)(),u=F(`vfolder`),[d,f]=(0,Q.useState)(!1),p;n[3]!==l||n[4]!==s.entityId?(p=()=>(0,ot.fetchQuery)(l,Ot,{vfolderId:s.entityId}).toPromise().catch(It),n[3]=l,n[4]=s.entityId,n[5]=p):p=n[5];let m=p,h,_,v,y;if(n[6]!==(o==null?void 0:o.uuid)||n[7]!==u||n[8]!==r||n[9]!==a||n[10]!==s||n[11]!==c){var b,x,S,ee,w,E,D;let e=a(`data.folders.Status`),t;n[16]===s.status?t=n[17]:(t=C(`vfolder`,s.status),n[16]=s.status,n[17]=t);let i;n[18]===s.status?i=n[19]:(i=R(s.status??``),n[18]=s.status,n[19]=i);let l;n[20]!==t||n[21]!==i?(l=(0,$.jsx)(q,{variant:t,label:i}),n[20]=t,n[21]=i,n[22]=l):l=n[22];let d;if(n[23]!==a||n[24]!==((b=s.accessControl)==null?void 0:b.ownershipType)){var O,te;d=(s==null||(O=s.accessControl)==null?void 0:O.ownershipType)===`USER`?(0,$.jsxs)(K,{gap:2,align:`center`,children:[(0,$.jsx)(V,{children:a(`data.User`)}),(0,$.jsx)(fe,{size:`1em`})]}):(0,$.jsxs)(K,{gap:2,align:`center`,children:[(0,$.jsx)(V,{children:a(`data.Project`)}),(0,$.jsx)(de,{size:`1em`})]}),n[23]=a,n[24]=(te=s.accessControl)==null?void 0:te.ownershipType,n[25]=d}else d=n[25];let p;if(n[26]!==(o==null?void 0:o.uuid)||n[27]!==((x=s.ownership)==null?void 0:x.creatorId)){var k,A;p=(0,$.jsx)(K,{justify:`start`,children:(s==null||(k=s.ownership)==null?void 0:k.creatorId)===(o==null?void 0:o.uuid)?(0,$.jsx)(ue,{size:`1em`}):(0,$.jsx)(Y,{size:`1em`})}),n[26]=o==null?void 0:o.uuid,n[27]=(A=s.ownership)==null?void 0:A.creatorId,n[28]=p}else p=n[28];let m;if(n[29]!==a||n[30]!==((S=s.ownership)==null||(S=S.user)==null||(S=S.basicInfo)==null?void 0:S.email)){var j,M,P;m=((j=s.ownership)==null||(j=j.user)==null||(j=j.basicInfo)==null?void 0:j.email)&&{key:`user_email`,label:a(`data.User`),children:(0,$.jsx)(T,{copyable:!0,children:((M=s.ownership)==null||(M=M.user)==null||(M=M.basicInfo)==null?void 0:M.email)??``})},n[29]=a,n[30]=(P=s.ownership)==null||(P=P.user)==null||(P=P.basicInfo)==null?void 0:P.email,n[31]=m}else m=n[31];let F;if(n[32]!==a||n[33]!==s.ownership){var I,L;F=((I=s.ownership)==null?void 0:I.projectId)&&{key:`group_name`,label:a(`data.Project`),children:((L=s.ownership.project)==null||(L=L.basicInfo)==null?void 0:L.name)??a(`data.folders.UnknownProject`)},n[32]=a,n[33]=s.ownership,n[34]=F}else F=n[34];let H;if(n[35]!==((ee=s.metadata)==null?void 0:ee.cloneable)){var z,B;H=(0,$.jsx)(K,{justify:`start`,children:(z=s.metadata)!=null&&z.cloneable?(0,$.jsx)(ue,{size:`1em`}):(0,$.jsx)(Y,{size:`1em`})}),n[35]=(B=s.metadata)==null?void 0:B.cloneable,n[36]=H}else H=n[36];let U=a(`data.UsageMode`),W;bb0:switch((w=s.metadata)==null?void 0:w.usageMode){case`GENERAL`:{let e;n[37]===a?e=n[38]:(e=a(`data.General`),n[37]=a,n[38]=e),W=e;break bb0}case`DATA`:{let e;n[39]===a?e=n[40]:(e=a(`webui.menu.Data`),n[39]=a,n[40]=e),W=e;break bb0}case`MODEL`:{let e;n[41]===a?e=n[42]:(e=a(`data.Models`),n[41]=a,n[42]=e),W=e;break bb0}default:var re;W=(re=s.metadata)==null?void 0:re.usageMode}let G;n[43]!==u||n[44]!==a||n[45]!==s.entityLabels||n[46]!==s.permissions?(G=u&&{key:`labels`,label:a(`entityLabel.Labels`),children:(0,$.jsx)(Ee,{entityLabelsFrgmt:s.entityLabels,onEdit:()=>f(!0),editDisabledReason:ne(s.permissions,`UPDATE`)?void 0:a(`entityLabel.NoPermissionToEditLabels`)})},n[43]=u,n[44]=a,n[45]=s.entityLabels,n[46]=s.permissions,n[47]=G):G=n[47];let ie=N([!(s!=null&&s.unmanagedPath)&&{key:`path`,label:(0,$.jsx)(T,{copyable:{text:c},children:a(`data.folders.Path`)}),children:(0,$.jsx)(jt,{vfolderNodeFrgmt:s})},{key:`status`,label:e,children:l},{key:`host`,label:a(`data.Host`),children:s.host},{key:`ownership_type`,label:a(`data.folders.Ownership`),children:d},((E=s.ownership)==null?void 0:E.userId)!==(o==null?void 0:o.uuid)&&{key:`mount_permission`,label:a(`data.folders.MountPermission`),children:(0,$.jsx)(Z,{fallback:null,children:(0,$.jsx)(Q.Suspense,{fallback:(0,$.jsx)(g,{variant:`input`,size:`small`}),children:(0,$.jsx)(Pt,{vfolderId:s.entityId,defaultPermission:s.accessControl.permission})})})},{key:`owner`,label:a(`data.folders.Owner`),children:p},m,F,{key:`cloneable`,label:a(`data.folders.Cloneable`),children:H},{key:`max_size`,label:a(`data.folders.MaxSize`),children:qe(s.quota.maxSize)??`∞`},{key:`max_files`,label:a(`data.folders.MaxFiles`),children:s.quota.maxFiles?s.quota.maxFiles.toLocaleString():`∞`},{key:`usage`,label:U,children:W},{key:`created_at`,label:a(`data.folders.CreatedAt`),children:(D=s.metadata)!=null&&D.createdAt?(0,Mt.default)(s.metadata.createdAt).format(`lll`):`-`},G]);h=ge,_=`single`,v=r,y=ie.map(Lt),n[6]=o==null?void 0:o.uuid,n[7]=u,n[8]=r,n[9]=a,n[10]=s,n[11]=c,n[12]=h,n[13]=_,n[14]=v,n[15]=y}else h=n[12],_=n[13],v=n[14],y=n[15];let H;n[48]!==h||n[49]!==_||n[50]!==v||n[51]!==y?(H=(0,$.jsx)(h,{columns:_,...v,children:y}),n[48]=h,n[49]=_,n[50]=v,n[51]=y,n[52]=H):H=n[52];let U;if(n[53]!==d||n[54]!==u||n[55]!==m||n[56]!==s.entityId||n[57]!==s.entityLabels||n[58]!==((t=s.metadata)==null?void 0:t.name)){var W,G;U=u&&(0,$.jsx)(Te,{open:d,entityType:`vfolder`,targets:[{entityId:s.entityId,name:((W=s.metadata)==null?void 0:W.name)??void 0}],entityLabelsFrgmt:s.entityLabels,onRequestClose:e=>{f(!1),e&&m()}}),n[53]=d,n[54]=u,n[55]=m,n[56]=s.entityId,n[57]=s.entityLabels,n[58]=(G=s.metadata)==null?void 0:G.name,n[59]=U}else U=n[59];let ie;return n[60]!==H||n[61]!==U?(ie=(0,$.jsxs)($.Fragment,{children:[H,U]}),n[60]=H,n[61]=U,n[62]=ie):ie=n[62],ie};function It(){}function Lt(e){return(0,$.jsx)(he,{label:e.label,children:e.children},e.key)}
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.

Ticket 16 — modal shell converted to BUI `BAIModal` (the unsaved-changes
dialog below was already Astryx from the app-shim migration). PILOT-DECISION:
the antd modal's JSX title ("Edit File — name (size)") splits into the
Astryx `DialogHeader`'s string `title` + `subtitle` (P2). `keyboard={false}`
is replaced by the dirty-check on `onOpenChange` — Escape now routes through
the same unsaved-changes confirmation instead of being disabled outright.
*/
var Rt=Q.lazy(()=>Be().then(e=>({default:e.Editor}))),zt=(e,t)=>{let n=e.languages.getLanguages();for(let e of n){var r;if((r=e.extensions)!=null&&r.some(e=>t.endsWith(e))){var i;let t=((i=e.mimetypes)==null?void 0:i[0])??`text/plain`;return{detectedLanguage:e.id,detectedMimeType:t}}}return{detectedLanguage:`plaintext`,detectedMimeType:`text/plain`}},Bt={"model-definition.yaml":{schemaUrl:`/resources/model-definition.schema.json`,type:`yaml`},"model-definition.yml":{schemaUrl:`/resources/model-definition.schema.json`,type:`yaml`},"service-definition.toml":{schemaUrl:`/resources/service-definition.schema.json`,type:`toml`}},Vt=({targetVFolderId:e,currentPath:t,fileInfo:n,onRequestClose:r,uploadFiles:o,...s})=>{"use memo";var c;let{t:u}=me(),{isDarkMode:d}=Me(),{message:p}=P.useApp(),m=A(),{getErrorMessage:h}=te(),{upsertNotification:_}=je(),v=i(),y=(0,Q.useRef)(null),b=(0,Q.useRef)(`text/plain`),x=(0,Q.useRef)(null),ee=(0,Q.useRef)([]),[C,w]=(0,Q.useState)(!1),[T,E]=(0,Q.useState)(!1);(0,Q.useEffect)(()=>()=>{var e;(e=x.current)==null||e.abort(),ee.current.forEach(e=>e.dispose()),ee.current=[]},[]);let D=t===`.`?n==null?void 0:n.name:`${t}/${n==null?void 0:n.name}`.replace(/^\.\//,``),{data:O,error:k,isFetching:j}=l({queryKey:[`textFileContent`,e,D],queryFn:async()=>{let t=await m.vfolder.request_download_token(D,e,!1),n=`${t.url}?token=${t.token}&archive=false`,r=await fetch(n);if(!r.ok)throw Error(`HTTP error! status: ${r.status}`);return(await r.blob()).text()},enabled:!!s.open&&!!n&&!!e,staleTime:0,gcTime:0}),ne=f({mutationFn:async()=>{var r;if(!n)return;let i=((r=y.current)==null?void 0:r.getValue())??O??``,a=new Blob([i],{type:b.current}),s=new File([a],n.name,{type:b.current});if(s.size===0){let r=[t,n.name].filter(Boolean).join(`/`),i=await m.vfolder.create_upload_session(r,s,e);if(!(await fetch(i,{method:`PATCH`,headers:{"Upload-Offset":`0`,"Content-Type":`application/offset+octet-stream`,"Tus-Resumable":`1.0.0`},body:a})).ok)throw Error(u(`explorer.UploadFailed`,{folderName:n.name}));_({key:`upload:`+e,open:!0,backgroundTask:{status:`resolved`,percent:100,onChange:{resolved:u(`explorer.SuccessfullyUploadedToFolder`)}},duration:3})}else await o([s],e,t)},onSuccess:()=>{v.invalidateQueries({queryKey:[`textFileContent`,e,D]}),r(!0)},onError:e=>{p.error(h(e))}}),N=()=>{C?E(!0):r()},F=()=>E(!1),I=(0,$.jsx)(S,{isOpen:T,onOpenChange:F,maskClosable:!1,title:u(`data.explorer.EditFileUnsavedChangesTitle`,{fileName:n==null?void 0:n.name}),footer:(0,$.jsxs)(K,{justify:`end`,gap:2,align:`center`,children:[(0,$.jsx)(G,{label:u(`button.Cancel`),variant:`secondary`,onClick:F}),(0,$.jsx)(G,{label:u(`button.DontSave`),variant:`secondary`,onClick:()=>{F(),r()}}),(0,$.jsx)(G,{label:u(`button.Save`),variant:`primary`,onClick:()=>{F(),ne.mutate()}})]}),children:u(`data.explorer.EditFileUnsavedChangesDescription`)}),L=(0,$.jsx)(g,{rows:3,style:{alignSelf:`start`,paddingInline:`var(--spacing-4)`,paddingBlock:`var(--spacing-3)`}}),R=n&&n.size>0?` (${(c=M(n.size,`auto`))==null?void 0:c.displayValue})`:``;return(0,$.jsxs)(S,{width:`100%`,maxHeight:`95vh`,title:u(`data.explorer.EditFile`),subtitle:n?`${n.name}${R}`:void 0,maskClosable:!1,okText:u(`button.Save`),cancelText:u(`button.Cancel`),confirmLoading:ne.isPending,okButtonProps:{disabled:!!k},onOk:()=>ne.mutate(),isOpen:s.open,onOpenChange:e=>{e||N()},...s,children:[(0,$.jsx)(X,{gap:5,align:`stretch`,style:{height:`calc(100vh - 220px)`},children:(0,$.jsx)(Q.Suspense,{fallback:L,children:k?(0,$.jsx)(J,{role:`alert`,status:`error`,title:u(`data.explorer.FailedToLoadFile`),description:u(`data.explorer.FailedToLoadFileDescription`)}):j?L:(0,$.jsx)(Rt,{defaultValue:O??``,defaultPath:n==null?void 0:n.name,onChange:()=>{w(!0)},beforeMount:e=>{if(n!=null&&n.name){let{detectedMimeType:t}=zt(e,n.name);b.current=t}},onMount:(e,t)=>{if(y.current=e,n!=null&&n.name){let{detectedLanguage:r}=zt(t,n.name),i=e.getModel();i&&t.editor.setModelLanguage(i,r);let o=Bt[n.name];if(o){let e=new AbortController;x.current=e,fetch(o.schemaUrl,{signal:e.signal}).then(e=>e.ok?e.json():void 0).then(async n=>{if(n&&!e.signal.aborted&&i){if(o.type===`yaml`){let{createYamlValidator:e}=await a(async()=>{let{createYamlValidator:e}=await import(`./monacoYamlValidator-Dawd4CkJ.js`);return{createYamlValidator:e}},__vite__mapDeps([0,1,2,3,4,5]),import.meta.url);ee.current.push(e(t,i,n));let{createYamlCompletionProvider:r}=await a(async()=>{let{createYamlCompletionProvider:e}=await import(`./monacoYamlCompletion-2LYqzE-8.js`);return{createYamlCompletionProvider:e}},__vite__mapDeps([6,5]),import.meta.url);ee.current.push(r(t,i,n))}else if(o.type===`toml`){let{registerTomlLanguage:e}=await a(async()=>{let{registerTomlLanguage:e}=await import(`./monacoTomlLanguage-1EMAFNUW.js`);return{registerTomlLanguage:e}},[],import.meta.url);e(t),t.editor.setModelLanguage(i,`toml`);let{createTomlValidator:r}=await a(async()=>{let{createTomlValidator:e}=await import(`./monacoTomlValidator-CPQePECJ.js`);return{createTomlValidator:e}},__vite__mapDeps([7,8,3,2,4,1]),import.meta.url),o=r(t,i,n);ee.current.push(o)}}}).catch(e=>{e instanceof DOMException&&e.name===`AbortError`||console.warn(`Schema validation setup failed:`,e)})}}},theme:d?`vs-dark`:`light`,loading:L,width:`100%`,height:`100%`,options:{fixedOverflowWidgets:!0}})})}),I]})},Ht=`95vh`,Ut=440,Wt=17,Gt=440,Kt=160,qt=e=>{"use memo";
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.

Ticket 16 — converted to Astryx.
- Modal shell: BUI `BAIModal` with the custom `headerContent` slot (the
explorer header is JSX — identicon + editable name + action buttons — and
Astryx `DialogHeader.title` is a plain string, P2) and `bodyRef` (the file
drag-and-drop container).
- antd `Splitter` becomes `useResizable` + `ResizeHandle` + `Layout` slots
(MAPPING §5: Splitter → useResizable).
- antd `Tabs` becomes the converted `BAITabs` wrapper (renders the active
panel itself). The `type={xl ? 'card' : 'line'}` visual split is intact:
QA2-A gave `BAITabs` a real card variant, so both looks exist again.
- `Grid.useBreakpoint` becomes `useBAIBreakpoint` (ADR 0020 R3).
- The `createStyles` block (`.ant-modal-title` width) is deleted — dead CSS
once the modal is no longer antd (P6).
- `BAIFileExplorer` / `ScopedAuditLog` / `BAILink` stay BUI (frontier:
tickets 25/28 own their internals).
*/
var t;let n=(0,$e.c)(9),{vfolderNodeFrgmt:r}=e,{t:i}=me(),{ownership:a}=(0,ot.useFragment)(et,r),o=a.projectId??``,s=(t=a.project)==null||(t=t.basicInfo)==null?void 0:t.name,c;n[0]===o?c=n[1]:(c=L(`GroupNode`,o),n[0]=o,n[1]=c);let l;n[2]===c?l=n[3]:(l={projectId:c},n[2]=c,n[3]=l);let{group_node:u}=(0,ot.useLazyLoadQuery)(tt,l);if((u==null?void 0:u.type)===`PERSONAL`)return null;let d;n[4]!==s||n[5]!==i?(d=s?i(`data.NotInProject`,{projectName:s}):i(`data.BelongsToDifferentProject`),n[4]=s,n[5]=i,n[6]=d):d=n[6];let f;return n[7]===d?f=n[8]:(f=(0,$.jsx)(J,{role:`status`,title:d,status:`info`}),n[7]=d,n[8]=f),f},Jt=e=>e.length===32?d(e):e,Yt=e=>{"use memo";let t=(0,$e.c)(8),n;t[0]===e?n=t[1]:(n=Jt(e),t[0]=e,t[1]=n);let r;t[2]===n?r=t[3]:(r={vfolderId:n},t[2]=n,t[3]=r);let i;t[4]===Symbol.for(`react.memo_cache_sentinel`)?(i={fetchPolicy:`store-and-network`},t[4]=i):i=t[4];let{vfolderNode:a}=(0,ot.useLazyLoadQuery)(nt,r,i),o=a.ok?a.value:null,s=!a.ok,c;return t[5]!==o||t[6]!==s?(c={vfolderNode:o,hasDetailError:s},t[5]=o,t[6]=s,t[7]=c):c=t[7],c},Xt=()=>{"use memo";let e=(0,$e.c)(6),t=We(),n=Fe(),r;e[0]!==n||e[1]!==t?(r=t?null:Re(n),e[0]=n,e[1]=t,e[2]=r):r=e[2];let i;return e[3]!==t||e[4]!==r?(i={isProjectAgnosticPage:t,pageProject:r},e[3]=t,e[4]=r,e[5]=i):i=e[5],i},Zt=e=>{"use memo";let t=(0,$e.c)(11),{vfolderNodeFrgmt:n,project:r}=e,{t:i}=me(),{isMissing:a,isMissingIncludingSFTP:o}=Pe(),s;t[0]!==a||t[1]!==i?(s=a?i(`resourceGroup.CannotCreateSessionWithoutResourceGroup`):void 0,t[0]=a,t[1]=i,t[2]=s):s=t[2];let c;t[3]!==o||t[4]!==i?(c=o?i(`resourceGroup.CannotCreateSessionWithoutResourceGroup`):void 0,t[3]=o,t[4]=i,t[5]=c):c=t[5];let l;return t[6]!==r||t[7]!==s||t[8]!==c||t[9]!==n?(l=(0,$.jsx)(gt,{vfolderNodeFrgmt:n,project:r,fileBrowserDisabledReason:s,sftpDisabledReason:c}),t[6]=r,t[7]=s,t[8]=c,t[9]=n,t[10]=l):l=t[10],l},Qt=e=>{"use memo";let t=(0,$e.c)(6),{vfolderID:n}=e,{t:r}=me(),{vfolderNode:i}=Yt(n),{isProjectAgnosticPage:a,pageProject:o}=Xt();if(!i){let e;return t[0]===Symbol.for(`react.memo_cache_sentinel`)?(e=(0,$.jsx)(`span`,{}),t[0]=e):e=t[0],e}let s;return t[1]!==a||t[2]!==o||t[3]!==r||t[4]!==i?(s=o?(0,$.jsx)(Zt,{vfolderNodeFrgmt:i,project:o}):(0,$.jsx)(gt,{vfolderNodeFrgmt:i,project:null,noProjectTooltip:a?r(`data.CannotLaunchSessionInAdminMenu`):void 0}),t[1]=a,t[2]=o,t[3]=r,t[4]=i,t[5]=s):s=t[5],s},$t=e=>{"use memo";var t,n,r;let i=(0,$e.c)(93),{vfolderID:a,bodyRef:s}=e,{t:l}=me(),{xl:u}=m(),[d,f]=I(),h=c(),_=re(),v=o(),{pageProject:y}=Xt(),b=h==null||(t=h._config)==null?void 0:t.accessKey,x=(0,Q.useRef)(null),[S,ee]=(0,Q.useState)(0),C;i[0]===Symbol.for(`react.memo_cache_sentinel`)?(C=e=>{if(!e)return;let t=()=>ee(e.offsetWidth);t();let n=new ResizeObserver(t);return n.observe(e),()=>n.disconnect()},i[0]=C):C=i[0];let w=C,T=S>0?Math.max(550,S-Ut-Wt):void 0,E;i[1]===T?E=i[2]:(E={defaultSize:`45%`,minSize:550,maxSize:T},i[1]=T,i[2]=E);let te=Se(E),A;i[3]===Symbol.for(`react.memo_cache_sentinel`)?(A={defaultSize:Gt,minSize:Kt},i[3]=A):A=i[3];let j=Se(A),M;i[4]===a?M=i[5]:(M=Jt(a),i[4]=a,i[5]=M);let N=M,{vfolderNode:P,hasDetailError:F}=Yt(a),L=!!P,R=P==null||(n=P.metadata)==null?void 0:n.name,z=(P==null?void 0:P.host)??``,B=P==null?void 0:P.unmanagedPath,V=(P==null||(r=P.ownership)==null?void 0:r.projectId)??(y==null?void 0:y.id)??null,{unitedAllowedPermissionByVolume:H}=Ge(v,V,b),{upsertNotification:U,closeNotification:W}=je(),{generateFolderPath:G}=Ne(),ie;i[6]===Symbol.for(`react.memo_cache_sentinel`)?(ie=[],i[6]=ie):ie=i[6];let[K,q]=(0,Q.useState)(ie),[Y,ae]=(0,Q.useState)(null),[oe,se]=(0,Q.useState)(`metadata`),[ce,le]=(0,ot.useQueryLoader)(Oe),ue;i[7]===Symbol.for(`react.memo_cache_sentinel`)?(ue={current:1,pageSize:10},i[7]=ue):ue=i[7];let{baiPaginationOption:de,setTablePaginationOption:fe}=Ue(ue),pe;i[8]!==le||i[9]!==fe?(pe=(e,t)=>{let n=e.limit??10;fe({pageSize:n,current:e.offset?Math.floor(e.offset/n)+1:1}),le(e,t)},i[8]=le,i[9]=fe,i[10]=pe):pe=i[10];let he=pe,ge;i[11]!==h||i[12]!==de||i[13]!==L||i[14]!==le||i[15]!==N?(ge=()=>{L&&le({scope:{entity:[{entityType:h.isManagerVersionCompatibleWith(`26.9.0`)?`vfolder`:`VFOLDER`,entityId:N}]},orderBy:[{field:`CREATED_AT`,direction:`DESC`}],limit:de.limit,offset:de.offset},{fetchPolicy:`store-and-network`})},i[11]=h,i[12]=de,i[13]=L,i[14]=le,i[15]=N,i[16]=ge):ge=i[16];let _e=ge,{uploadStatus:ve,uploadFiles:ye}=He(P==null?void 0:P.entityId,R||void 0),be;i[17]===Symbol.for(`react.memo_cache_sentinel`)?(be=()=>{var e;(e=x.current)==null||e.refetch()},i[17]=be):be=i[17],p(be,ve&&!k(ve==null?void 0:ve.pendingFiles)?5e3:null);let xe,we;i[18]!==f||i[19]!==ve?(xe=()=>{ve&&k(ve==null?void 0:ve.pendingFiles)&&f()},we=[ve,f],i[18]=f,i[19]=ve,i[20]=xe,i[21]=we):(xe=i[20],we=i[21]),(0,Q.useEffect)(xe,we);let Te=H[z],Ee;i[22]!==Te||i[23]!==(P==null?void 0:P.permissions)?(Ee=(e,t)=>ne(P==null?void 0:P.permissions,e)&&ne(Te,t),i[22]=Te,i[23]=P==null?void 0:P.permissions,i[24]=Ee):Ee=i[24];let Ae=Ee,Me;i[25]===Te?Me=i[26]:(Me=ne(Te,`download-file`),i[25]=Te,i[26]=Me);let Pe=Me,Fe;i[27]===Ae?Fe=i[28]:(Fe=Ae(`CREATE`,`upload-file`),i[27]=Ae,i[28]=Fe);let Le=Fe,Re;i[29]===Ae?Re=i[30]:(Re=Ae(`CREATE`,`create-vfolder`),i[29]=Ae,i[30]=Re);let ze=Re,Be;i[31]===Ae?Be=i[32]:(Be=Ae(`SOFT_DELETE`,`delete-vfolder`),i[31]=Ae,i[32]=Be);let We=Be,Ke;i[33]===Ae?Ke=i[34]:(Ke=Ae(`UPDATE`,`modify-vfolder`),i[33]=Ae,i[34]=Ke);let qe=Ke,Je;i[35]!==s||i[36]!==W||i[37]!==K||i[38]!==d||i[39]!==R||i[40]!==B||i[41]!==G||i[42]!==ze||i[43]!==We||i[44]!==Pe||i[45]!==qe||i[46]!==Le||i[47]!==L||i[48]!==_||i[49]!==l||i[50]!==ye||i[51]!==U||i[52]!==a||i[53]!==u?(Je=B?(0,$.jsx)(J,{role:`status`,status:`info`,title:l(`explorer.NoExplorerSupportForUnmanagedFolder`)}):L?(0,$.jsx)(De,{ref:x,targetVFolderId:a,targetVFolderName:R??`folder`,isDirectorySizeVisible:_.isDirectorySizeVisible,deletingFilePaths:K,fetchKey:d,onUpload:(e,t)=>{ye(e,a,t)},onDeleteFilesInBackground:(e,t,n)=>{q(n),U({key:`delete:${e}`,open:!0,message:(0,$.jsxs)(`span`,{children:[l(`explorer.VFolder`),`:\xA0`,(0,$.jsx)(D,{style:{fontWeight:`normal`},to:G(t),onClick:()=>{W(`delete:${e}`)},children:R})]}),backgroundTask:{status:`pending`,taskId:e,promise:null,percent:0,onChange:{pending:l(`explorer.DeletingSelectedItems`),resolved:()=>(q([]),l(`explorer.SelectedItemsDeletedSuccessfully`)),rejected:()=>(q([]),l(`explorer.SelectedItemsDeletionFailed`))}}})},enableDownload:Pe,enableDelete:We,enableCreate:ze,enableRename:qe,enableUpload:Le,enableEdit:qe&&Le,style:{paddingBottom:u?`var(--spacing-6)`:0},fileDropContainerRef:s,onClickEditFile:(e,t)=>{ae({file:e,currentPath:t})}}):null,i[35]=s,i[36]=W,i[37]=K,i[38]=d,i[39]=R,i[40]=B,i[41]=G,i[42]=ze,i[43]=We,i[44]=Pe,i[45]=qe,i[46]=Le,i[47]=L,i[48]=_,i[49]=l,i[50]=ye,i[51]=U,i[52]=a,i[53]=u,i[54]=Je):Je=i[54];let Ye=Je,Xe;i[55]===Symbol.for(`react.memo_cache_sentinel`)?(Xe={paddingBlockStart:`var(--spacing-4)`,paddingBlockEnd:`var(--spacing-3)`},i[55]=Xe):Xe=i[55];let Ze=Xe,Qe;i[56]!==oe||i[57]!==ce||i[58]!==L||i[59]!==_e||i[60]!==he||i[61]!==l||i[62]!==P||i[63]!==u?(Qe=L?(0,$.jsx)(Ve,{type:u?`card`:`line`,activeKey:oe,onChange:e=>{e===`auditLog`&&ce==null&&_e(),se(e)},items:[{key:`metadata`,label:l(`explorer.Metadata`),children:(0,$.jsxs)(X,{gap:5,align:`stretch`,style:Ze,children:[P?(0,$.jsx)(Ft,{vfolderNodeFrgmt:P}):null,P?(0,$.jsx)(Ie,{children:(0,$.jsx)(wt,{vfolderFrgmt:P})}):null]})},{key:`auditLog`,label:l(`auditLog.AuditLog`),children:(0,$.jsx)(`div`,{style:Ze,children:(0,$.jsx)(Ie,{children:ce?(0,$.jsx)(Q.Suspense,{fallback:(0,$.jsx)(g,{rows:4}),children:(0,$.jsx)(ke,{queryRef:ce,onReload:he,tableSettings:{}})}):(0,$.jsx)(g,{rows:4})})})}]}):null,i[56]=oe,i[57]=ce,i[58]=L,i[59]=_e,i[60]=he,i[61]=l,i[62]=P,i[63]=u,i[64]=Qe):Qe=i[64];let et=Qe,tt;i[65]===Symbol.for(`react.memo_cache_sentinel`)?(tt={minHeight:`100%`,"--container-padding-inline-start":`0px`,"--container-padding-inline-end":`0px`,"--container-padding-block-start":`0px`,"--container-padding-block-end":`0px`},i[65]=tt):tt=i[65];let nt;if(i[66]!==F||i[67]!==L||i[68]!==y||i[69]!==l||i[70]!==P){var rt,it;nt=L?y!==null&&y.id!==(P==null||(rt=P.ownership)==null?void 0:rt.projectId)&&P!=null&&(it=P.ownership)!=null&&it.projectId?(0,$.jsx)(Z,{fallback:null,children:(0,$.jsx)(Q.Suspense,{fallback:null,children:(0,$.jsx)(qt,{vfolderNodeFrgmt:P})})}):null:(0,$.jsx)(J,{role:`alert`,title:l(F?`explorer.FolderDetailUnavailable`:`explorer.FolderNotFoundOrNoAccess`),status:`error`}),i[66]=F,i[67]=L,i[68]=y,i[69]=l,i[70]=P,i[71]=nt}else nt=i[71];let at;i[72]!==Ye||i[73]!==te||i[74]!==L||i[75]!==j||i[76]!==l||i[77]!==et||i[78]!==u?(at=L?u?(0,$.jsxs)(`div`,{ref:w,style:{display:`flex`,flex:1,minWidth:0,gap:`var(--spacing-2)`},children:[(0,$.jsx)(`div`,{style:{flex:1,minWidth:Ut,overflow:`hidden`},children:Ye}),(0,$.jsx)(`div`,{style:{display:`flex`,alignSelf:`stretch`},children:(0,$.jsx)(Ce,{direction:`horizontal`,isReversed:!0,hasDivider:!0,pillPlacement:`center`,label:l(`explorer.Metadata`),resizable:te.props})}),(0,$.jsx)(`div`,{style:{width:te.size,flexShrink:1,minWidth:0,overflow:`hidden`},children:et})]}):(0,$.jsxs)(X,{align:`stretch`,gap:6,children:[Ye,(0,$.jsx)(Ce,{direction:`vertical`,isReversed:!0,hasDivider:!0,pillPlacement:`center`,label:l(`explorer.Metadata`),resizable:j.props}),(0,$.jsx)(`div`,{style:{height:j.size,flexShrink:0,overflow:`auto`},children:et})]}):null,i[72]=Ye,i[73]=te,i[74]=L,i[75]=j,i[76]=l,i[77]=et,i[78]=u,i[79]=at):at=i[79];let st;i[80]!==nt||i[81]!==at?(st=(0,$.jsxs)(X,{gap:6,align:`stretch`,style:tt,children:[nt,at]}),i[80]=nt,i[81]=at,i[82]=st):st=i[82];let ct=!!Y,lt=(Y==null?void 0:Y.currentPath)||`.`,ut=(Y==null?void 0:Y.file)||null,dt;i[83]===Symbol.for(`react.memo_cache_sentinel`)?(dt=e=>{if(e){var t;(t=x.current)==null||t.refetch()}ae(null)},i[83]=dt):dt=i[83];let ft;i[84]!==ct||i[85]!==lt||i[86]!==ut||i[87]!==ye||i[88]!==a?(ft=(0,$.jsx)(O,{children:(0,$.jsx)(Vt,{open:ct,targetVFolderId:a,currentPath:lt,fileInfo:ut,uploadFiles:ye,onRequestClose:dt})}),i[84]=ct,i[85]=lt,i[86]=ut,i[87]=ye,i[88]=a,i[89]=ft):ft=i[89];let pt;return i[90]!==st||i[91]!==ft?(pt=(0,$.jsxs)($.Fragment,{children:[st,ft]}),i[90]=st,i[91]=ft,i[92]=pt):pt=i[92],pt},en=e=>{"use memo";let t=(0,$e.c)(27),n,r,i;t[0]===e?(n=t[1],r=t[2],i=t[3]):({vfolderID:i,onRequestClose:r,...n}=e,t[0]=e,t[1]=n,t[2]=r,t[3]=i);let{t:a}=me(),o=(0,Q.useRef)(null),[s,c]=(0,Q.useState)(i);i&&i!==s&&c(i);let l;t[4]===Symbol.for(`react.memo_cache_sentinel`)?(l={container:{minHeight:`calc(${Ht} - var(--astryx-dialog-padding-block-start) - var(--astryx-dialog-padding-block-end))`}},t[4]=l):l=t[4];let u;t[5]===Symbol.for(`react.memo_cache_sentinel`)?(u=(0,$.jsx)(g,{variant:`input`,size:`small`,width:`min(100%, 320px)`}),t[5]=u):u=t[5];let d;t[6]===s?d=t[7]:(d=(0,$.jsx)(Q.Suspense,{fallback:u,children:s?(0,$.jsx)(Qt,{vfolderID:s}):(0,$.jsx)(`span`,{})}),t[6]=s,t[7]=d);let f;t[8]!==s||t[9]!==d?(f=(0,$.jsx)(Z,{fallback:null,children:d},s),t[8]=s,t[9]=d,t[10]=f):f=t[10];let p;t[11]===a?p=t[12]:(p=a(`button.Close`),t[11]=a,t[12]=p);let m;t[13]===r?m=t[14]:(m=e=>{e||r()},t[13]=r,t[14]=m);let h;t[15]===Symbol.for(`react.memo_cache_sentinel`)?(h=(0,$.jsx)(g,{rows:4}),t[15]=h):h=t[15];let _;t[16]===s?_=t[17]:(_=(0,$.jsx)(Q.Suspense,{fallback:h,children:s?(0,$.jsx)($t,{vfolderID:s,bodyRef:o}):(0,$.jsx)(g,{rows:4})}),t[16]=s,t[17]=_);let v;t[18]!==s||t[19]!==_?(v=(0,$.jsx)(Ie,{children:_},s),t[18]=s,t[19]=_,t[20]=v):v=t[20];let y;return t[21]!==n||t[22]!==f||t[23]!==p||t[24]!==m||t[25]!==v?(y=(0,$.jsx)(O,{children:(0,$.jsx)(S,{width:`min(90%, 1900px)`,maxHeight:Ht,styles:l,headerContent:f,closeLabel:p,bodyRef:o,maskClosable:!1,footer:null,isOpen:n.open,onOpenChange:m,...n,children:v})}),t[21]=n,t[22]=f,t[23]=p,t[24]=m,t[25]=v,t[26]=y):y=t[26],y};export{en as default};

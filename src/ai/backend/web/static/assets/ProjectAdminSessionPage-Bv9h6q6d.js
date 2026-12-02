import{a as e}from"./rolldown-runtime-BWaJ3C7D.js";import{G as t,pr as n}from"./icons-Cm6SihIr.js";import{t as r}from"./compiler-runtime-B6mv2hSz.js";import{h as i,j as a}from"./DefaultProviders-BjEaWL4q.js";import{H as o,d as s,y as ee}from"./helper-CWEq2B-F.js";import{t as c}from"./jsx-runtime-BapUIyWk.js";import{Mt as l,_t as u,gt as d,mt as te,pt as f}from"./lodash-DTqlnsfv.js";/* empty css            */import{N as p,lt as ne}from"./usePressFeedback-2iW1mmwP.js";import{t as re}from"./app-shim-BUe1BTDg.js";import{t as ie}from"./IconButton-BR_hRh5S.js";import{t as ae}from"./BAIFlex-BfQDEWcp.js";import{t as oe}from"./useTranslation-CYXq39wS.js";import{r as m}from"./hooks-Bw9Y422o.js";import{t as se}from"./react-relay-B0k9xlR3.js";import{l as h,u as ce}from"./helper-C9nxObhH.js";import{t as le}from"./BAISelect-sUvZ9Bkt.js";import{t as g}from"./BAIGraphQLPropertyFilter-DHfsOX1H.js";import{t as _}from"./BAIText-WpGROU8L.js";import{t as v}from"./BAISkeleton-B3n6wMtr.js";import{t as ue}from"./BAIModal-Br9GAXEB.js";import{t as de}from"./BAIBulkErrorModal-F3OxZv_Q.js";import{t as y}from"./CheckboxInput-CtfIeZvG.js";import{t as fe}from"./BAISelectionLabel-DWau-F_a.js";import{i as pe,n as b,r as me,t as he}from"./sessionStatusBuckets-Dod_u4Dl.js";import{c as x,o as S,u as C}from"./FolderExplorerOpener-BMrOM8wp.js";import{t as w}from"./BAINameActionCell-rpXY7VrF.js";import{t as ge}from"./BAIEntityLabelSettingModal-DNiE_0tw.js";import{i as _e}from"./BAIEntityLabelCell-BVuEQurv.js";import{t as ve}from"./BAIEntityLabelBulkEditButton-aCtDec15.js";import{t as ye}from"./BAIScopedUserSelect-DaEQ1bLD.js";import{t as T}from"./useCurrentProject-BAa25MM-.js";import{Ft as be,It as xe,St as E,fn as D,un as O}from"./index-D9lMgafb.js";import{t as Se}from"./AutoUpdateFetchKeyButton-C01KnxgK.js";import{n as Ce}from"./reactPaginationQueryOptions-XzZ4vp-4.js";var we=r(),k=(function(){var e={defaultValue:null,kind:`LocalArgument`,name:`filter`},t={defaultValue:null,kind:`LocalArgument`,name:`limit`},n={defaultValue:null,kind:`LocalArgument`,name:`offset`},r={defaultValue:null,kind:`LocalArgument`,name:`orderBy`},i={defaultValue:null,kind:`LocalArgument`,name:`projectId`},a=[{kind:`Variable`,name:`filter`,variableName:`filter`},{kind:`Variable`,name:`limit`,variableName:`limit`},{kind:`Variable`,name:`offset`,variableName:`offset`},{kind:`Variable`,name:`orderBy`,variableName:`orderBy`},{fields:[{items:[{fields:[{kind:`Variable`,name:`value`,variableName:`projectId`}],kind:`ObjectValue`,name:`project.0`}],kind:`ListValue`,name:`project`}],kind:`ObjectValue`,name:`scope`}],o={alias:null,args:null,kind:`ScalarField`,name:`count`,storageKey:null},s={alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},ee={alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},c={alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null},l=[c],u=[{alias:null,args:null,concreteType:`ResourceSlotEntry`,kind:`LinkedField`,name:`entries`,plural:!0,selections:[{alias:null,args:null,kind:`ScalarField`,name:`resourceType`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`quantity`,storageKey:null}],storageKey:null}],d={alias:null,args:null,kind:`ScalarField`,name:`key`,storageKey:null},te={alias:null,args:null,kind:`ScalarField`,name:`value`,storageKey:null},f=[d,te];return{fragment:{argumentDefinitions:[e,t,n,r,i],kind:`Fragment`,metadata:null,name:`ProjectAdminSessionPageQuery`,selections:[{alias:null,args:a,concreteType:`SessionV2Connection`,kind:`LinkedField`,name:`scopedSessionsV2`,plural:!1,selections:[o,{alias:null,args:null,concreteType:`SessionV2Edge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`SessionV2`,kind:`LinkedField`,name:`node`,plural:!1,selections:[s,ee,{alias:null,args:null,concreteType:`SessionV2MetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:l,storageKey:null},{args:null,kind:`FragmentSpread`,name:`BAISessionNodesV2Fragment`},{args:null,kind:`FragmentSpread`,name:`TerminateSessionModalForProjectAdminFragment`}],storageKey:null}],storageKey:null}],storageKey:null}],type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[i,e,r,t,n],kind:`Operation`,name:`ProjectAdminSessionPageQuery`,selections:[{alias:null,args:a,concreteType:`SessionV2Connection`,kind:`LinkedField`,name:`scopedSessionsV2`,plural:!1,selections:[o,{alias:null,args:null,concreteType:`SessionV2Edge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`SessionV2`,kind:`LinkedField`,name:`node`,plural:!1,selections:[s,ee,{alias:null,args:null,concreteType:`SessionV2MetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[c,{alias:null,args:null,kind:`ScalarField`,name:`sessionType`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`clusterMode`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`clusterSize`,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`ProjectV2`,kind:`LinkedField`,name:`project`,plural:!1,selections:[s,{alias:null,args:null,concreteType:`ProjectBasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:l,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`SessionV2LifecycleInfo`,kind:`LinkedField`,name:`lifecycle`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`status`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`createdAt`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`terminatedAt`,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`SessionV2ResourceInfo`,kind:`LinkedField`,name:`resource`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`resourceGroupName`,storageKey:null},{alias:null,args:null,concreteType:`ResourceAllocation`,kind:`LinkedField`,name:`allocation`,plural:!1,selections:[{alias:null,args:null,concreteType:`ResourceSlot`,kind:`LinkedField`,name:`requested`,plural:!1,selections:u,storageKey:null},{alias:null,args:null,concreteType:`ResourceSlot`,kind:`LinkedField`,name:`used`,plural:!1,selections:u,storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`ImageV2Connection`,kind:`LinkedField`,name:`images`,plural:!1,selections:[{alias:null,args:null,concreteType:`ImageV2Edge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`ImageV2`,kind:`LinkedField`,name:`node`,plural:!1,selections:[s,{alias:null,args:null,concreteType:`ImageV2IdentityInfo`,kind:`LinkedField`,name:`identity`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`canonicalName`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`architecture`,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`ImageV2MetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[{alias:null,args:null,concreteType:`ImageV2TagEntry`,kind:`LinkedField`,name:`tags`,plural:!0,selections:f,storageKey:null},{alias:null,args:null,concreteType:`ImageV2LabelEntry`,kind:`LinkedField`,name:`labels`,plural:!0,selections:f,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`UserV2`,kind:`LinkedField`,name:`user`,plural:!1,selections:[s,{alias:null,args:null,concreteType:`UserV2BasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`email`,storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:[{kind:`Literal`,name:`limit`,value:100}],concreteType:`EntityLabelConnection`,kind:`LinkedField`,name:`entityLabels`,plural:!1,selections:[{alias:null,args:null,concreteType:`EntityLabelEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`EntityLabel`,kind:`LinkedField`,name:`node`,plural:!1,selections:[d,te,s,{alias:null,args:null,kind:`ScalarField`,name:`fieldId`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:`entityLabels(limit:100)`},{alias:null,args:null,concreteType:`KernelV2Connection`,kind:`LinkedField`,name:`kernels`,plural:!1,selections:[{alias:null,args:null,concreteType:`KernelV2Edge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`KernelV2`,kind:`LinkedField`,name:`node`,plural:!1,selections:[s,{alias:null,args:null,concreteType:`KernelV2ResourceInfo`,kind:`LinkedField`,name:`resource`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`agentId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`containerId`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}]},params:{cacheID:`34c9d9ad1370e504253cc173852247e6`,id:null,metadata:{},name:`ProjectAdminSessionPageQuery`,operationKind:`query`,text:`query ProjectAdminSessionPageQuery(
  $projectId: UUID!
  $filter: SessionV2Filter
  $orderBy: [SessionV2OrderBy!]
  $limit: Int
  $offset: Int
) {
  scopedSessionsV2(scope: {project: [{value: $projectId}]}, filter: $filter, orderBy: $orderBy, limit: $limit, offset: $offset) {
    count
    edges {
      node {
        id
        entityId
        metadata {
          name
        }
        ...BAISessionNodesV2Fragment
        ...TerminateSessionModalForProjectAdminFragment
      }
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

fragment BAISessionClusterModeV2Fragment on SessionV2MetadataInfo {
  clusterMode
  clusterSize
}

fragment BAISessionNodesV2Fragment on SessionV2 {
  id
  entityId
  project {
    id
    basicInfo {
      name
    }
  }
  metadata {
    name
    ...BAISessionTypeTokenV2Fragment
    ...BAISessionClusterModeV2Fragment
  }
  lifecycle {
    status
    createdAt
    terminatedAt
  }
  resource {
    resourceGroupName
    allocation {
      requested {
        entries {
          resourceType
          quantity
        }
      }
      used {
        entries {
          resourceType
          quantity
        }
      }
    }
  }
  images {
    edges {
      node {
        id
        ...BAIImageNodeSimpleTagV2Fragment
      }
    }
  }
  user {
    id
    basicInfo {
      email
    }
  }
  entityLabels(limit: 100) {
    ...BAIEntityLabelTokensFragment
    ...BAIEntityLabelSettingModalFragment
  }
}

fragment BAISessionTypeTokenV2Fragment on SessionV2MetadataInfo {
  sessionType
}

fragment TerminateSessionModalForProjectAdminFragment on SessionV2 {
  id
  entityId
  metadata {
    name
  }
  kernels {
    edges {
      node {
        id
        resource {
          agentId
          containerId
        }
      }
    }
  }
}
`}}})();k.hash=`dffdafc4db1a23f3470e7b6f8aa0dcd1`;var Te=(function(){var e={alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null};return{argumentDefinitions:[],kind:`Fragment`,metadata:{plural:!0},name:`TerminateSessionModalForProjectAdminFragment`,selections:[e,{alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},{alias:null,args:null,concreteType:`SessionV2MetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`KernelV2Connection`,kind:`LinkedField`,name:`kernels`,plural:!1,selections:[{alias:null,args:null,concreteType:`KernelV2Edge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`KernelV2`,kind:`LinkedField`,name:`node`,plural:!1,selections:[e,{alias:null,args:null,concreteType:`KernelV2ResourceInfo`,kind:`LinkedField`,name:`resource`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`agentId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`containerId`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],type:`SessionV2`,abstractKey:null}})();Te.hash=`7012eaf26b1804672778ddb998dd1c1e`;var A=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`input`}],t={alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},n=[{alias:null,args:[{kind:`Variable`,name:`input`,variableName:`input`}],concreteType:`PartialBulkTerminateSessionsPayload`,kind:`LinkedField`,name:`partialBulkTerminateSessionsV2`,plural:!1,selections:[{alias:null,args:null,concreteType:`SessionTerminationInfo`,kind:`LinkedField`,name:`successes`,plural:!0,selections:[t],storageKey:null},{alias:null,args:null,concreteType:`PartialBulkFailure`,kind:`LinkedField`,name:`failed`,plural:!0,selections:[t,{alias:null,args:null,kind:`ScalarField`,name:`message`,storageKey:null}],storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`TerminateSessionModalForProjectAdminMutation`,selections:n,type:`Mutation`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`TerminateSessionModalForProjectAdminMutation`,selections:n},params:{cacheID:`813ed9b29eaf96d4b79345999ddd9b4a`,id:null,metadata:{},name:`TerminateSessionModalForProjectAdminMutation`,operationKind:`mutation`,text:`mutation TerminateSessionModalForProjectAdminMutation(
  $input: PartialBulkTerminateSessionsInput!
) {
  partialBulkTerminateSessionsV2(input: $input) {
    successes {
      id
    }
    failed {
      id
      message
    }
  }
}
`}}})();A.hash=`0c40238a78ac4d415a26d0857ec09d7f`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var j=e(n(),1),Ee=se(),M=c(),De=e=>{"use memo";var t;let n=(0,we.c)(51),r,a,o;n[0]===e?(r=n[1],a=n[2],o=n[3]):({sessionsFrgmt:o,onRequestClose:a,...r}=e,n[0]=e,n[1]=r,n[2]=a,n[3]=o);let{t:s}=oe(),{token:ee}=ne(),{message:c}=re.useApp(),ie=i(),[m,se]=(0,j.useState)(!1),[h,le]=(0,j.useState)(null),g=ce((0,Ee.useFragment)(Te,o)),[v,fe]=(0,Ee.useMutation)(A),pe;n[4]===a?pe=n[5]:(pe=(e,t)=>{se(!1),a(e,t)},n[4]=a,n[5]=pe);let b=pe,me=(e,t)=>{let n=s(`session.TerminateSessionsPartialFailureDescription`,{failed:e.length,total:g.length});c.error(n),le({failures:e,total:g.length,terminatedCount:t})},he=e=>{me(g.map(t=>{var n;return{key:t.entityId,name:((n=t.metadata)==null?void 0:n.name)??t.entityId,message:e}}),0)},x;n[6]===s?x=n[7]:(x=s(`session.SessionName`),n[6]=s,n[7]=x);let S;n[8]===x?S=n[9]:(S={key:`name`,title:x,dataIndex:`name`},n[8]=x,n[9]=S);let C;n[10]===s?C=n[11]:(C=s(`dialog.error.Error`),n[10]=s,n[11]=C);let w;n[12]===C?w=n[13]:(w={key:`message`,title:C,dataIndex:`message`},n[12]=C,n[13]=w);let ge;n[14]!==S||n[15]!==w?(ge=[S,w],n[14]=S,n[15]=w,n[16]=ge):ge=n[16];let _e=ge,ve=f(l(d(g,P)),F),ye;n[17]===s?ye=n[18]:(ye=s(`session.TerminateSession`),n[17]=s,n[18]=ye);let T;n[19]!==m||n[20]!==s?(T=s(m?`button.ForceTerminate`:`session.Terminate`),n[19]=m,n[20]=s,n[21]=T):T=n[21];let be=m?`primary`:`default`,xe;n[22]===be?xe=n[23]:(xe={type:be},n[22]=be,n[23]=xe);let E;n[24]===b?E=n[25]:(E=()=>b(!1),n[24]=b,n[25]=E);let O;n[26]===s?O=n[27]:(O=s(`userSettings.SessionTerminationDialog`),n[26]=s,n[27]=O);let Se;n[28]===O?Se=n[29]:(Se=(0,M.jsx)(p,{children:O}),n[28]=O,n[29]=Se);let Ce;n[30]===Symbol.for(`react.memo_cache_sentinel`)?(Ce=e=>se(e),n[30]=Ce):Ce=n[30];let k;n[31]===s?k=n[32]:(k=s(`button.ForceTerminate`),n[31]=s,n[32]=k);let De;n[33]!==m||n[34]!==k?(De=(0,M.jsx)(y,{value:m,onChange:Ce,children:k}),n[33]=m,n[34]=k,n[35]=De):De=n[35];let N=!!h,Ae=(h==null?void 0:h.failures.length)??0,I=(h==null?void 0:h.total)??0,L;n[36]!==s||n[37]!==Ae||n[38]!==I?(L=s(`session.TerminateSessionsPartialFailureDescription`,{failed:Ae,total:I}),n[36]=s,n[37]=Ae,n[38]=I,n[39]=L):L=n[39];let R;n[40]===(h==null?void 0:h.failures)?R=n[41]:(R=(h==null?void 0:h.failures)??[],n[40]=h==null?void 0:h.failures,n[41]=R);let z;n[42]!==h||n[43]!==b?(z=()=>{le(null),h&&h.terminatedCount>0&&b(!0,h.failures.map(Me))},n[42]=h,n[43]=b,n[44]=z):z=n[44];let Ne;return n[45]!==_e||n[46]!==N||n[47]!==L||n[48]!==R||n[49]!==z?(Ne=(0,M.jsx)(de,{open:N,alertDescription:L,columns:_e,dataSource:R,onRequestClose:z}),n[45]=_e,n[46]=N,n[47]=L,n[48]=R,n[49]=z,n[50]=Ne):Ne=n[50],(0,M.jsxs)(M.Fragment,{children:[(0,M.jsx)(ue,{centered:!0,title:ye,okText:T,okType:`danger`,okButtonProps:xe,confirmLoading:fe,onOk:()=>{g.length===0?b(!1):v({variables:{input:{ids:g.map(Oe),forced:m}},onCompleted:(e,t)=>{if(t&&t.length>0){var n;he(((n=t[0])==null?void 0:n.message)??s(`general.ErrorOccurred`));return}let{successes:r,failed:i}=e.partialBulkTerminateSessionsV2;if(i.length===0){c.success(s(`session.SessionTerminated`)),b(!0);return}let a=te(g.map(ke));me(i.map(e=>({key:e.id,name:a[e.id]??e.id,message:e.message})),r.length)},onError:e=>{he(e.message)}})},onCancel:E,...r,children:(0,M.jsxs)(ae,{className:`terminate-session-modal-admin-list`,direction:`column`,align:`stretch`,gap:`xs`,children:[Se,(0,M.jsx)(_,{mark:!0,children:g.length===1?((t=g[0])==null||(t=t.metadata)==null?void 0:t.name)??``:`${g.length} sessions`}),De,m&&(0,M.jsxs)(D,{styles:{body:{padding:ee(`--spacing-4`)}},children:[(0,M.jsx)(p,{as:`p`,display:`block`,color:`danger`,children:s(`session.ForceTerminateWarningMsg`)}),(0,M.jsxs)(`ul`,{children:[(0,M.jsx)(`li`,{children:s(`session.ForceTerminateWarningMsg2`)}),(0,M.jsx)(`li`,{children:s(`session.ForceTerminateWarningMsg3`)})]}),ie===`superadmin`&&(0,M.jsx)(D,{type:`inner`,title:s(`session.ContainerToCleanUp`),children:u(ve,je)})]})]})}),Ne]})};function N(e){return e==null?void 0:e.node}function P(e){var t;return(t=e.kernels)==null||(t=t.edges)==null?void 0:t.map(N)}function F(e){var t;return(e==null||(t=e.resource)==null?void 0:t.agentId)??`-`}function Oe(e){return e.entityId}function ke(e){var t;return[e.entityId,(t=e.metadata)==null?void 0:t.name]}function Ae(e){var t;return(0,M.jsx)(`li`,{children:(0,M.jsx)(_,{copyable:!0,children:(e==null||(t=e.resource)==null?void 0:t.containerId)??``})},e==null?void 0:e.id)}function je(e,t){return(0,M.jsxs)(j.Fragment,{children:[t,(0,M.jsx)(`ul`,{children:e.map(Ae)})]},t)}function Me(e){return e.key}
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var I=e=>{"use memo";var n,r;let i=(0,we.c)(149),{projectId:c}=e,{t:l}=oe(),u;i[0]===Symbol.for(`react.memo_cache_sentinel`)?(u=[],i[0]=u):u=i[0];let[d,te]=(0,j.useState)(u),f;i[1]===Symbol.for(`react.memo_cache_sentinel`)?(f=[],i[1]=f):f=i[1];let[p,ne]=(0,j.useState)(f),[re,se]=(0,j.useState)(!1),_=O(`session`),[v,ue]=(0,j.useState)(null),de;i[2]===Symbol.for(`react.memo_cache_sentinel`)?(de={current:1,pageSize:10},i[2]=de):de=i[2];let{baiPaginationOption:y,tablePaginationOption:T,setTablePaginationOption:E}=Ce(de),D,Te;i[3]===Symbol.for(`react.memo_cache_sentinel`)?(D={statusCategory:x(b).withDefault(`running`),order:x(pe),filter:S(R)},Te={history:`replace`},i[3]=D,i[4]=Te):(D=i[3],Te=i[4]);let[A,N]=C(D,Te),[P,F]=m(),Oe=o(),ke;i[5]===Oe?ke=i[6]:(ke=he(Oe.isManagerVersionCompatibleWith(`26.8.0`)),i[5]=Oe,i[6]=ke);let Ae=ke,[je,Me]=a(`table_column_overrides.ProjectAdminSessionPage`),I=Ae[A.statusCategory],L;i[7]===I?L=i[8]:(L={in:I},i[7]=I,i[8]=L);let Fe=L,B;i[9]===A.filter?B=i[10]:(B=A.filter??{},i[9]=A.filter,i[10]=B);let V;i[11]!==Fe||i[12]!==B?(V={...B,status:Fe},i[11]=Fe,i[12]=B,i[13]=V):V=i[13];let H;i[14]===A.order?H=i[15]:(H=s(A.order)??[{field:`CREATED_AT`,direction:`DESC`}],i[14]=A.order,i[15]=H);let Ie;i[16]!==y.limit||i[17]!==y.offset||i[18]!==c||i[19]!==V||i[20]!==H?(Ie={projectId:c,filter:V,orderBy:H,limit:y.limit,offset:y.offset},i[16]=y.limit,i[17]=y.offset,i[18]=c,i[19]=V,i[20]=H,i[21]=Ie):Ie=i[21];let Le=Ie,Re=(0,j.useDeferredValue)(Le),ze=(0,j.useDeferredValue)(P),Be=ze===`first`?`store-and-network`:`network-only`,Ve;i[22]!==ze||i[23]!==Be?(Ve={fetchKey:ze,fetchPolicy:Be},i[22]=ze,i[23]=Be,i[24]=Ve):Ve=i[24];let He=(0,Ee.useLazyLoadQuery)(k,Re,Ve),Ue;if(i[25]!==((n=He.scopedSessionsV2)==null?void 0:n.edges)){var We,Ge;Ue=ce((We=He.scopedSessionsV2)==null||(We=We.edges)==null?void 0:We.map(z)),i[25]=(Ge=He.scopedSessionsV2)==null?void 0:Ge.edges,i[26]=Ue}else Ue=i[26];let U=Ue,Ke=((r=He.scopedSessionsV2)==null?void 0:r.count)??0,qe;i[27]===Symbol.for(`react.memo_cache_sentinel`)?(qe=e=>{ne(e),se(!0)},i[27]=qe):qe=i[27];let Je=qe,W=Re!==Le||ze!==P,Ye;i[28]===Symbol.for(`react.memo_cache_sentinel`)?(Ye={flexShrink:1},i[28]=Ye):Ye=i[28];let Xe=A.statusCategory,G;i[29]!==N||i[30]!==E?(G=e=>{N({statusCategory:e}),E({current:1})},i[29]=N,i[30]=E,i[31]=G):G=i[31];let K;i[32]===l?K=i[33]:(K=l(`session.Running`),i[32]=l,i[33]=K);let q;i[34]===K?q=i[35]:(q=(0,M.jsx)(be,{value:`running`,label:K}),i[34]=K,i[35]=q);let J;i[36]===l?J=i[37]:(J=l(`session.Finished`),i[36]=l,i[37]=J);let Y;i[38]===J?Y=i[39]:(Y=(0,M.jsx)(be,{value:`finished`,label:J}),i[38]=J,i[39]=Y);let X;i[40]!==A.statusCategory||i[41]!==G||i[42]!==q||i[43]!==Y?(X=(0,M.jsxs)(xe,{value:Xe,onChange:G,children:[q,Y]}),i[40]=A.statusCategory,i[41]=G,i[42]=q,i[43]=Y,i[44]=X):X=i[44];let Ze;i[45]===Symbol.for(`react.memo_cache_sentinel`)?(Ze={key:`id`,propertyLabel:`ID`,type:`uuid`},i[45]=Ze):Ze=i[45];let Z;i[46]===l?Z=i[47]:(Z=l(`session.SessionName`),i[46]=l,i[47]=Z);let Q;i[48]===Z?Q=i[49]:(Q={key:`name`,propertyLabel:Z,type:`string`},i[48]=Z,i[49]=Q);let Qe;i[50]===l?Qe=i[51]:(Qe=l(`session.Owner`),i[50]=l,i[51]=Qe);let $e;i[52]!==c||i[53]!==l?($e=e=>{let{onAddCondition:t,value:n,isDisabled:r}=e;return(0,M.jsx)(j.Suspense,{fallback:(0,M.jsx)(le,{disabled:!0,loading:!0}),children:(0,M.jsx)(ye,{scope:{project:[{value:c}]},valuePropName:`id`,label:l(`session.Owner`),isLabelHidden:!0,value:n,isDisabled:r,onChange:(e,n)=>{var r;return t(e,Array.isArray(n)?(r=n[0])==null?void 0:r.label:n==null?void 0:n.label)}})})},i[52]=c,i[53]=l,i[54]=$e):$e=i[54];let et;i[55]!==Qe||i[56]!==$e?(et={key:`userUuid`,propertyLabel:Qe,type:`uuid`,renderInput:$e},i[55]=Qe,i[56]=$e,i[57]=et):et=i[57];let tt;i[58]!==_||i[59]!==l?(tt=_?[{key:`labels.some.key`,propertyLabel:l(`entityLabel.LabelKey`),type:`string`},{key:`labels.some.value`,propertyLabel:l(`entityLabel.LabelValue`),type:`string`}]:[],i[58]=_,i[59]=l,i[60]=tt):tt=i[60];let nt;i[61]!==Q||i[62]!==et||i[63]!==tt?(nt=[Ze,Q,et,...tt],i[61]=Q,i[62]=et,i[63]=tt,i[64]=nt):nt=i[64];let rt=A.filter??void 0,it;i[65]!==N||i[66]!==E?(it=e=>{N({filter:e??null}),E({current:1})},i[65]=N,i[66]=E,i[67]=it):it=i[67];let at;i[68]!==nt||i[69]!==rt||i[70]!==it?(at=(0,M.jsx)(g,{filterProperties:nt,value:rt,onChange:it}),i[68]=nt,i[69]=rt,i[70]=it,i[71]=at):at=i[71];let ot;i[72]!==X||i[73]!==at?(ot=(0,M.jsxs)(ae,{gap:`sm`,align:`start`,wrap:`wrap`,style:Ye,children:[X,at]}),i[72]=X,i[73]=at,i[74]=ot):ot=i[74];let st;i[75]!==d||i[76]!==l||i[77]!==F?(st=d.length>0&&(0,M.jsxs)(M.Fragment,{children:[(0,M.jsx)(fe,{count:d.length,onClearSelection:()=>te([])}),(0,M.jsx)(ve,{entityType:`session`,targets:d.map(Ne),onLabelsChanged:()=>F()}),(0,M.jsx)(ie,{label:l(`session.TerminateSession`),tooltip:l(`session.TerminateSession`),icon:(0,M.jsx)(t,{color:`var(--color-error)`}),onClick:()=>Je(d)})]}),i[75]=d,i[76]=l,i[77]=F,i[78]=st):st=i[78];let ct;i[79]===F?ct=i[80]:(ct=e=>F(e),i[79]=F,i[80]=ct);let lt;i[81]!==P||i[82]!==W||i[83]!==ct?(lt=(0,M.jsx)(Se,{settingId:`project-admin-session`,defaultAutoUpdateDelay:15e3,loading:W,value:P,onChange:ct}),i[81]=P,i[82]=W,i[83]=ct,i[84]=lt):lt=i[84];let ut;i[85]!==st||i[86]!==lt?(ut=(0,M.jsxs)(ae,{gap:`xs`,children:[st,lt]}),i[85]=st,i[86]=lt,i[87]=ut):ut=i[87];let dt;i[88]!==ot||i[89]!==ut?(dt=(0,M.jsxs)(ae,{direction:`row`,justify:`between`,wrap:`wrap`,gap:`sm`,children:[ot,ut]}),i[88]=ot,i[89]=ut,i[90]=dt):dt=i[90];let ft=_?ue:void 0,pt;i[91]!==N||i[92]!==E?(pt=e=>{N({filter:_e(e)}),E({current:1})},i[91]=N,i[92]=E,i[93]=pt):pt=i[93];let mt=A.order,ht;i[94]===N?ht=i[95]:(ht=e=>{N({order:e})},i[94]=N,i[95]=ht);let gt;if(i[96]!==d||i[97]!==U){let e;i[99]===U?e=i[100]:(e=e=>{ee(e,U,te)},i[99]=U,i[100]=e);let t;i[101]===d?t=i[102]:(t=d.map(Pe),i[101]=d,i[102]=t),gt={type:`checkbox`,preserveSelectedRowKeys:!0,getCheckboxProps(e){var t;let n=(t=e.lifecycle)==null?void 0:t.status;return{disabled:!!n&&[`TERMINATED`,`CANCELLED`,`TERMINATING`].includes(n)}},onChange:e,selectedRowKeys:t},i[96]=d,i[97]=U,i[98]=gt}else gt=i[98];let $;i[103]!==U||i[104]!==l?($=e=>e.map(e=>e.key===`name`?{...e,render:(e,n)=>{var r,i;let a=(r=n.lifecycle)==null?void 0:r.status,o=!!a&&[`TERMINATED`,`CANCELLED`,`TERMINATING`].includes(a),s=U.find(e=>e.id===n.id);return(0,M.jsx)(w,{title:((i=n.metadata)==null?void 0:i.name)??`-`,showActions:`always`,actions:h([{key:`terminate`,title:l(`session.TerminateSession`),icon:(0,M.jsx)(t,{}),type:`danger`,disabled:o||!s,onClick:()=>s&&Je([s])}])})}}:e),i[103]=U,i[104]=l,i[105]=$):$=i[105];let _t;i[106]===E?_t=i[107]:(_t=(e,t)=>{E({current:e,pageSize:t})},i[106]=E,i[107]=_t);let vt;i[108]!==_t||i[109]!==T.current||i[110]!==T.pageSize||i[111]!==Ke?(vt={current:T.current,pageSize:T.pageSize,total:Ke,onChange:_t},i[108]=_t,i[109]=T.current,i[110]=T.pageSize,i[111]=Ke,i[112]=vt):vt=i[112];let yt;i[113]===Symbol.for(`react.memo_cache_sentinel`)?(yt={environment:{hidden:!1},resourceGroup:{hidden:!1},sessionType:{hidden:!1},clusterMode:{hidden:!1},createdAt:{hidden:!1}},i[113]=yt):yt=i[113];let bt;i[114]!==je||i[115]!==Me?(bt={columnOverrides:je,defaultColumnOverrides:yt,onColumnOverridesChange:Me},i[114]=je,i[115]=Me,i[116]=bt):bt=i[116];let xt;i[117]!==W||i[118]!==A.order||i[119]!==U||i[120]!==ft||i[121]!==pt||i[122]!==ht||i[123]!==gt||i[124]!==$||i[125]!==vt||i[126]!==bt?(xt=(0,M.jsx)(me,{onEditLabels:ft,showLabelsByDefault:!0,onLabelClick:pt,sessionsFrgmt:U,loading:W,order:mt,onChangeOrder:ht,rowSelection:gt,customizeColumns:$,pagination:vt,tableSettings:bt}),i[117]=W,i[118]=A.order,i[119]=U,i[120]=ft,i[121]=pt,i[122]=ht,i[123]=gt,i[124]=$,i[125]=vt,i[126]=bt,i[127]=xt):xt=i[127];let St=!!v,Ct;if(i[128]!==v){var wt;Ct=v?[{entityId:v.entityId,name:((wt=v.metadata)==null?void 0:wt.name)??void 0}]:[],i[128]=v,i[129]=Ct}else Ct=i[129];let Tt=v==null?void 0:v.entityLabels,Et;i[130]===F?Et=i[131]:(Et=e=>{ue(null),e&&F()},i[130]=F,i[131]=Et);let Dt;i[132]!==St||i[133]!==Ct||i[134]!==Tt||i[135]!==Et?(Dt=(0,M.jsx)(ge,{open:St,entityType:`session`,targets:Ct,entityLabelsFrgmt:Tt,onRequestClose:Et}),i[132]=St,i[133]=Ct,i[134]=Tt,i[135]=Et,i[136]=Dt):Dt=i[136];let Ot;i[137]!==p||i[138]!==F?(Ot=(e,t)=>{se(!1),e&&(te(p.filter(e=>t==null?void 0:t.includes(e.entityId))),F())},i[137]=p,i[138]=F,i[139]=Ot):Ot=i[139];let kt;i[140]!==re||i[141]!==Ot||i[142]!==p?(kt=(0,M.jsx)(De,{open:re,sessionsFrgmt:p,onRequestClose:Ot}),i[140]=re,i[141]=Ot,i[142]=p,i[143]=kt):kt=i[143];let At;return i[144]!==dt||i[145]!==xt||i[146]!==Dt||i[147]!==kt?(At=(0,M.jsxs)(ae,{direction:`column`,align:`stretch`,gap:`sm`,children:[dt,xt,Dt,kt]}),i[144]=dt,i[145]=xt,i[146]=Dt,i[147]=kt,i[148]=At):At=i[148],At},L=()=>{"use memo";let e=(0,we.c)(9),{t}=oe(),n=T(),r;e[0]===t?r=e[1]:(r=t(`webui.menu.ProjectSessions`),e[0]=t,e[1]=r);let i;e[2]===Symbol.for(`react.memo_cache_sentinel`)?(i={header:{borderBottom:`none`},body:{paddingTop:0}},e[2]=i):i=e[2];let a;e[3]===Symbol.for(`react.memo_cache_sentinel`)?(a=(0,M.jsx)(v,{}),e[3]=a):a=e[3];let o;e[4]===n.id?o=e[5]:(o=(0,M.jsx)(E,{children:(0,M.jsx)(j.Suspense,{fallback:a,children:n.id?(0,M.jsx)(I,{projectId:n.id}):(0,M.jsx)(v,{})})}),e[4]=n.id,e[5]=o);let s;return e[6]!==r||e[7]!==o?(s=(0,M.jsx)(M.Fragment,{children:(0,M.jsx)(D,{variant:`borderless`,title:r,styles:i,children:o})}),e[6]=r,e[7]=o,e[8]=s):s=e[8],s};function R(e){return e}function z(e){return e==null?void 0:e.node}function Ne(e){var t;return{entityId:e.entityId,name:((t=e.metadata)==null?void 0:t.name)??void 0}}function Pe(e){return e.id}export{L as default};

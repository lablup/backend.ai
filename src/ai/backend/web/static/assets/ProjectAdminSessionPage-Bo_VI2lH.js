import{a as e}from"./rolldown-runtime-BWaJ3C7D.js";import{a as t,i as n,r}from"./framework-CVPMN6D0.js";import{c as i,o as a,u as o}from"./router-BAVgsFoR.js";import{H as s,d as ee,y as te}from"./helper-DVZEHe3d.js";import{En as c,F as l,P as u,Wn as d,X as f,lr as ne,ot as re,s as ie,st as ae,tn as p,ur as m,wr as oe,wt as se}from"./ui-Cg3KFr3t.js";import{$ as ce,et as le}from"./lodash-LTQY_IKb.js";import{Aa as ue,Ii as h,xs as g}from"./astryx-DnmuxL1V.js";import{z as de}from"./icons-B-SagFF4.js";import{t as fe}from"./i18n-tvR15jpE.js";import{t as pe}from"./relay-B3Lw2zIC.js";import{t as me}from"./BAISelect-CX3MInsH.js";import{t as _}from"./BAIGraphQLPropertyFilter-B_go_SoC.js";import{t as he}from"./BAIBulkErrorModal-IRlFG4nN.js";import{t as v}from"./CheckboxInput-DQ2LTW1K.js";import{t as ge}from"./BAISelectionLabel-DekTTcZp.js";import{i as _e,n as y,r as b,t as x}from"./sessionStatusBuckets-C2sB5oYW.js";import{n as S,t as C}from"./BAISegmentedControlItem-bJJvzY5i.js";import{t as ve}from"./BAINameActionCell-f6ZMXuis.js";import{t as ye}from"./BAIEntityLabelSettingModal-CM3mefVc.js";import{i as be}from"./BAIEntityLabelCell-DIq80DOT.js";import{t as xe}from"./BAIEntityLabelBulkEditButton-DiRyiuVY.js";import{t as Se}from"./BAIScopedUserSelect-Dzw68-3i.js";import"./app-shim-D5p9X1KG.js";import{k as Ce,p as w}from"./DefaultProviders-CzhMJg0D.js";import{D as T,at as E}from"./index-DaK1R0r2.js";import{t as we}from"./AutoUpdateFetchKeyButton--Ebw5nWT.js";import{n as Te}from"./reactPaginationQueryOptions-lEmUyH_X.js";var Ee=n(),D=(function(){var e={defaultValue:null,kind:`LocalArgument`,name:`filter`},t={defaultValue:null,kind:`LocalArgument`,name:`limit`},n={defaultValue:null,kind:`LocalArgument`,name:`offset`},r={defaultValue:null,kind:`LocalArgument`,name:`orderBy`},i={defaultValue:null,kind:`LocalArgument`,name:`projectId`},a=[{kind:`Variable`,name:`filter`,variableName:`filter`},{kind:`Variable`,name:`limit`,variableName:`limit`},{kind:`Variable`,name:`offset`,variableName:`offset`},{kind:`Variable`,name:`orderBy`,variableName:`orderBy`},{fields:[{items:[{fields:[{kind:`Variable`,name:`value`,variableName:`projectId`}],kind:`ObjectValue`,name:`project.0`}],kind:`ListValue`,name:`project`}],kind:`ObjectValue`,name:`scope`}],o={alias:null,args:null,kind:`ScalarField`,name:`count`,storageKey:null},s={alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},ee={alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},te={alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null},c=[te],l=[{alias:null,args:null,concreteType:`ResourceSlotEntry`,kind:`LinkedField`,name:`entries`,plural:!0,selections:[{alias:null,args:null,kind:`ScalarField`,name:`resourceType`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`quantity`,storageKey:null}],storageKey:null}],u={alias:null,args:null,kind:`ScalarField`,name:`key`,storageKey:null},d={alias:null,args:null,kind:`ScalarField`,name:`value`,storageKey:null},f=[u,d];return{fragment:{argumentDefinitions:[e,t,n,r,i],kind:`Fragment`,metadata:null,name:`ProjectAdminSessionPageQuery`,selections:[{alias:null,args:a,concreteType:`SessionV2Connection`,kind:`LinkedField`,name:`scopedSessionsV2`,plural:!1,selections:[o,{alias:null,args:null,concreteType:`SessionV2Edge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`SessionV2`,kind:`LinkedField`,name:`node`,plural:!1,selections:[s,ee,{alias:null,args:null,concreteType:`SessionV2MetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:c,storageKey:null},{args:null,kind:`FragmentSpread`,name:`BAISessionNodesV2Fragment`},{args:null,kind:`FragmentSpread`,name:`TerminateSessionModalForProjectAdminFragment`}],storageKey:null}],storageKey:null}],storageKey:null}],type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[i,e,r,t,n],kind:`Operation`,name:`ProjectAdminSessionPageQuery`,selections:[{alias:null,args:a,concreteType:`SessionV2Connection`,kind:`LinkedField`,name:`scopedSessionsV2`,plural:!1,selections:[o,{alias:null,args:null,concreteType:`SessionV2Edge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`SessionV2`,kind:`LinkedField`,name:`node`,plural:!1,selections:[s,ee,{alias:null,args:null,concreteType:`SessionV2MetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[te,{alias:null,args:null,kind:`ScalarField`,name:`sessionType`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`clusterMode`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`clusterSize`,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`ProjectV2`,kind:`LinkedField`,name:`project`,plural:!1,selections:[s,{alias:null,args:null,concreteType:`ProjectBasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:c,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`SessionV2LifecycleInfo`,kind:`LinkedField`,name:`lifecycle`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`status`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`createdAt`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`terminatedAt`,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`SessionV2ResourceInfo`,kind:`LinkedField`,name:`resource`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`resourceGroupName`,storageKey:null},{alias:null,args:null,concreteType:`ResourceAllocation`,kind:`LinkedField`,name:`allocation`,plural:!1,selections:[{alias:null,args:null,concreteType:`ResourceSlot`,kind:`LinkedField`,name:`requested`,plural:!1,selections:l,storageKey:null},{alias:null,args:null,concreteType:`ResourceSlot`,kind:`LinkedField`,name:`used`,plural:!1,selections:l,storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`ImageV2Connection`,kind:`LinkedField`,name:`images`,plural:!1,selections:[{alias:null,args:null,concreteType:`ImageV2Edge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`ImageV2`,kind:`LinkedField`,name:`node`,plural:!1,selections:[s,{alias:null,args:null,concreteType:`ImageV2IdentityInfo`,kind:`LinkedField`,name:`identity`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`canonicalName`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`architecture`,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`ImageV2MetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[{alias:null,args:null,concreteType:`ImageV2TagEntry`,kind:`LinkedField`,name:`tags`,plural:!0,selections:f,storageKey:null},{alias:null,args:null,concreteType:`ImageV2LabelEntry`,kind:`LinkedField`,name:`labels`,plural:!0,selections:f,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`UserV2`,kind:`LinkedField`,name:`user`,plural:!1,selections:[s,{alias:null,args:null,concreteType:`UserV2BasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`email`,storageKey:null}],storageKey:null}],storageKey:null},{alias:null,args:[{kind:`Literal`,name:`limit`,value:100}],concreteType:`EntityLabelConnection`,kind:`LinkedField`,name:`entityLabels`,plural:!1,selections:[{alias:null,args:null,concreteType:`EntityLabelEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`EntityLabel`,kind:`LinkedField`,name:`node`,plural:!1,selections:[u,d,s,{alias:null,args:null,kind:`ScalarField`,name:`fieldId`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:`entityLabels(limit:100)`},{alias:null,args:null,concreteType:`KernelV2Connection`,kind:`LinkedField`,name:`kernels`,plural:!1,selections:[{alias:null,args:null,concreteType:`KernelV2Edge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`KernelV2`,kind:`LinkedField`,name:`node`,plural:!1,selections:[s,{alias:null,args:null,concreteType:`KernelV2ResourceInfo`,kind:`LinkedField`,name:`resource`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`agentId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`containerId`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}]},params:{cacheID:`34c9d9ad1370e504253cc173852247e6`,id:null,metadata:{},name:`ProjectAdminSessionPageQuery`,operationKind:`query`,text:`query ProjectAdminSessionPageQuery(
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
`}}})();D.hash=`dffdafc4db1a23f3470e7b6f8aa0dcd1`;var O=(function(){var e={alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null};return{argumentDefinitions:[],kind:`Fragment`,metadata:{plural:!0},name:`TerminateSessionModalForProjectAdminFragment`,selections:[e,{alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},{alias:null,args:null,concreteType:`SessionV2MetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`KernelV2Connection`,kind:`LinkedField`,name:`kernels`,plural:!1,selections:[{alias:null,args:null,concreteType:`KernelV2Edge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`KernelV2`,kind:`LinkedField`,name:`node`,plural:!1,selections:[e,{alias:null,args:null,concreteType:`KernelV2ResourceInfo`,kind:`LinkedField`,name:`resource`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`agentId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`containerId`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],type:`SessionV2`,abstractKey:null}})();O.hash=`7012eaf26b1804672778ddb998dd1c1e`;var k=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`input`}],t={alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},n=[{alias:null,args:[{kind:`Variable`,name:`input`,variableName:`input`}],concreteType:`PartialBulkTerminateSessionsPayload`,kind:`LinkedField`,name:`partialBulkTerminateSessionsV2`,plural:!1,selections:[{alias:null,args:null,concreteType:`SessionTerminationInfo`,kind:`LinkedField`,name:`successes`,plural:!0,selections:[t],storageKey:null},{alias:null,args:null,concreteType:`PartialBulkFailure`,kind:`LinkedField`,name:`failed`,plural:!0,selections:[t,{alias:null,args:null,kind:`ScalarField`,name:`message`,storageKey:null}],storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`TerminateSessionModalForProjectAdminMutation`,selections:n,type:`Mutation`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`TerminateSessionModalForProjectAdminMutation`,selections:n},params:{cacheID:`813ed9b29eaf96d4b79345999ddd9b4a`,id:null,metadata:{},name:`TerminateSessionModalForProjectAdminMutation`,operationKind:`mutation`,text:`mutation TerminateSessionModalForProjectAdminMutation(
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
`}}})();k.hash=`0c40238a78ac4d415a26d0857ec09d7f`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var A=e(t(),1),De=pe(),j=r(),Oe=e=>{"use memo";var t;let n=(0,Ee.c)(51),r,i,a;n[0]===e?(r=n[1],i=n[2],a=n[3]):({sessionsFrgmt:a,onRequestClose:i,...r}=e,n[0]=e,n[1]=r,n[2]=i,n[3]=a);let{t:o}=fe(),{token:s}=g(),{message:ee}=ie.useApp(),te=w(),[l,re]=(0,A.useState)(!1),[p,se]=(0,A.useState)(null),h=ae((0,De.useFragment)(O,a)),[de,pe]=(0,De.useMutation)(k),me;n[4]===i?me=n[5]:(me=(e,t)=>{re(!1),i(e,t)},n[4]=i,n[5]=me);let _=me,ge=(e,t)=>{let n=o(`session.TerminateSessionsPartialFailureDescription`,{failed:e.length,total:h.length});ee.error(n),se({failures:e,total:h.length,terminatedCount:t})},_e=e=>{ge(h.map(t=>{var n;return{key:t.entityId,name:((n=t.metadata)==null?void 0:n.name)??t.entityId,message:e}}),0)},y;n[6]===o?y=n[7]:(y=o(`session.SessionName`),n[6]=o,n[7]=y);let b;n[8]===y?b=n[9]:(b={key:`name`,title:y,dataIndex:`name`},n[8]=y,n[9]=b);let x;n[10]===o?x=n[11]:(x=o(`dialog.error.Error`),n[10]=o,n[11]=x);let S;n[12]===x?S=n[13]:(S={key:`message`,title:x,dataIndex:`message`},n[12]=x,n[13]=S);let C;n[14]!==b||n[15]!==S?(C=[b,S],n[14]=b,n[15]=S,n[16]=C):C=n[16];let ve=C,ye=ce(oe(ne(h,ke)),N),be;n[17]===o?be=n[18]:(be=o(`session.TerminateSession`),n[17]=o,n[18]=be);let xe;n[19]!==l||n[20]!==o?(xe=o(l?`button.ForceTerminate`:`session.Terminate`),n[19]=l,n[20]=o,n[21]=xe):xe=n[21];let Se=l?`primary`:`default`,Ce;n[22]===Se?Ce=n[23]:(Ce={type:Se},n[22]=Se,n[23]=Ce);let T;n[24]===_?T=n[25]:(T=()=>_(!1),n[24]=_,n[25]=T);let E;n[26]===o?E=n[27]:(E=o(`userSettings.SessionTerminationDialog`),n[26]=o,n[27]=E);let we;n[28]===E?we=n[29]:(we=(0,j.jsx)(ue,{children:E}),n[28]=E,n[29]=we);let Te;n[30]===Symbol.for(`react.memo_cache_sentinel`)?(Te=e=>re(e),n[30]=Te):Te=n[30];let D;n[31]===o?D=n[32]:(D=o(`button.ForceTerminate`),n[31]=o,n[32]=D);let Oe;n[33]!==l||n[34]!==D?(Oe=(0,j.jsx)(v,{value:l,onChange:Te,children:D}),n[33]=l,n[34]=D,n[35]=Oe):Oe=n[35];let M=!!p,Me=(p==null?void 0:p.failures.length)??0,P=(p==null?void 0:p.total)??0,F;n[36]!==o||n[37]!==Me||n[38]!==P?(F=o(`session.TerminateSessionsPartialFailureDescription`,{failed:Me,total:P}),n[36]=o,n[37]=Me,n[38]=P,n[39]=F):F=n[39];let I;n[40]===(p==null?void 0:p.failures)?I=n[41]:(I=(p==null?void 0:p.failures)??[],n[40]=p==null?void 0:p.failures,n[41]=I);let L;n[42]!==p||n[43]!==_?(L=()=>{se(null),p&&p.terminatedCount>0&&_(!0,p.failures.map(Pe))},n[42]=p,n[43]=_,n[44]=L):L=n[44];let Fe;return n[45]!==ve||n[46]!==M||n[47]!==F||n[48]!==I||n[49]!==L?(Fe=(0,j.jsx)(he,{open:M,alertDescription:F,columns:ve,dataSource:I,onRequestClose:L}),n[45]=ve,n[46]=M,n[47]=F,n[48]=I,n[49]=L,n[50]=Fe):Fe=n[50],(0,j.jsxs)(j.Fragment,{children:[(0,j.jsx)(u,{centered:!0,title:be,okText:xe,okType:`danger`,okButtonProps:Ce,confirmLoading:pe,onOk:()=>{h.length===0?_(!1):de({variables:{input:{ids:h.map(Ae),forced:l}},onCompleted:(e,t)=>{if(t&&t.length>0){var n;_e(((n=t[0])==null?void 0:n.message)??o(`general.ErrorOccurred`));return}let{successes:r,failed:i}=e.partialBulkTerminateSessionsV2;if(i.length===0){ee.success(o(`session.SessionTerminated`)),_(!0);return}let a=le(h.map(je));ge(i.map(e=>({key:e.id,name:a[e.id]??e.id,message:e.message})),r.length)},onError:e=>{_e(e.message)}})},onCancel:T,...r,children:(0,j.jsxs)(d,{className:`terminate-session-modal-admin-list`,direction:`column`,align:`stretch`,gap:`xs`,children:[we,(0,j.jsx)(f,{mark:!0,children:h.length===1?((t=h[0])==null||(t=t.metadata)==null?void 0:t.name)??``:`${h.length} sessions`}),Oe,l&&(0,j.jsxs)(c,{styles:{body:{padding:s(`--spacing-4`)}},children:[(0,j.jsx)(ue,{as:`p`,display:`block`,color:`danger`,children:o(`session.ForceTerminateWarningMsg`)}),(0,j.jsxs)(`ul`,{children:[(0,j.jsx)(`li`,{children:o(`session.ForceTerminateWarningMsg2`)}),(0,j.jsx)(`li`,{children:o(`session.ForceTerminateWarningMsg3`)})]}),te===`superadmin`&&(0,j.jsx)(c,{type:`inner`,title:o(`session.ContainerToCleanUp`),children:m(ye,Ne)})]})]})}),Fe]})};function M(e){return e==null?void 0:e.node}function ke(e){var t;return(t=e.kernels)==null||(t=t.edges)==null?void 0:t.map(M)}function N(e){var t;return(e==null||(t=e.resource)==null?void 0:t.agentId)??`-`}function Ae(e){return e.entityId}function je(e){var t;return[e.entityId,(t=e.metadata)==null?void 0:t.name]}function Me(e){var t;return(0,j.jsx)(`li`,{children:(0,j.jsx)(f,{copyable:!0,children:(e==null||(t=e.resource)==null?void 0:t.containerId)??``})},e==null?void 0:e.id)}function Ne(e,t){return(0,j.jsxs)(A.Fragment,{children:[t,(0,j.jsx)(`ul`,{children:e.map(Me)})]},t)}function Pe(e){return e.key}
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var P=e=>{"use memo";var t,n;let r=(0,Ee.c)(149),{projectId:c}=e,{t:l}=fe(),u;r[0]===Symbol.for(`react.memo_cache_sentinel`)?(u=[],r[0]=u):u=r[0];let[f,ne]=(0,A.useState)(u),ie;r[1]===Symbol.for(`react.memo_cache_sentinel`)?(ie=[],r[1]=ie):ie=r[1];let[m,oe]=(0,A.useState)(ie),[ce,le]=(0,A.useState)(!1),ue=p(`session`),[g,pe]=(0,A.useState)(null),he;r[2]===Symbol.for(`react.memo_cache_sentinel`)?(he={current:1,pageSize:10},r[2]=he):he=r[2];let{baiPaginationOption:v,tablePaginationOption:w,setTablePaginationOption:T}=Te(he),E,O;r[3]===Symbol.for(`react.memo_cache_sentinel`)?(E={statusCategory:i(y).withDefault(`running`),order:i(_e),filter:a(I)},O={history:`replace`},r[3]=E,r[4]=O):(E=r[3],O=r[4]);let[k,M]=o(E,O),[ke,N]=se(),Ae=s(),je;r[5]===Ae?je=r[6]:(je=x(Ae.isManagerVersionCompatibleWith(`26.8.0`)),r[5]=Ae,r[6]=je);let Me=je,[Ne,Pe]=Ce(`table_column_overrides.ProjectAdminSessionPage`),P=Me[k.statusCategory],F;r[7]===P?F=r[8]:(F={in:P},r[7]=P,r[8]=F);let Le=F,R;r[9]===k.filter?R=r[10]:(R=k.filter??{},r[9]=k.filter,r[10]=R);let z;r[11]!==Le||r[12]!==R?(z={...R,status:Le},r[11]=Le,r[12]=R,r[13]=z):z=r[13];let B;r[14]===k.order?B=r[15]:(B=ee(k.order)??[{field:`CREATED_AT`,direction:`DESC`}],r[14]=k.order,r[15]=B);let Re;r[16]!==v.limit||r[17]!==v.offset||r[18]!==c||r[19]!==z||r[20]!==B?(Re={projectId:c,filter:z,orderBy:B,limit:v.limit,offset:v.offset},r[16]=v.limit,r[17]=v.offset,r[18]=c,r[19]=z,r[20]=B,r[21]=Re):Re=r[21];let ze=Re,Be=(0,A.useDeferredValue)(ze),Ve=(0,A.useDeferredValue)(ke),He=Ve===`first`?`store-and-network`:`network-only`,Ue;r[22]!==Ve||r[23]!==He?(Ue={fetchKey:Ve,fetchPolicy:He},r[22]=Ve,r[23]=He,r[24]=Ue):Ue=r[24];let We=(0,De.useLazyLoadQuery)(D,Be,Ue),Ge;if(r[25]!==((t=We.scopedSessionsV2)==null?void 0:t.edges)){var Ke,qe;Ge=ae((Ke=We.scopedSessionsV2)==null||(Ke=Ke.edges)==null?void 0:Ke.map(L)),r[25]=(qe=We.scopedSessionsV2)==null?void 0:qe.edges,r[26]=Ge}else Ge=r[26];let V=Ge,Je=((n=We.scopedSessionsV2)==null?void 0:n.count)??0,Ye;r[27]===Symbol.for(`react.memo_cache_sentinel`)?(Ye=e=>{oe(e),le(!0)},r[27]=Ye):Ye=r[27];let Xe=Ye,H=Be!==ze||Ve!==ke,Ze;r[28]===Symbol.for(`react.memo_cache_sentinel`)?(Ze={flexShrink:1},r[28]=Ze):Ze=r[28];let Qe=k.statusCategory,U;r[29]!==M||r[30]!==T?(U=e=>{M({statusCategory:e}),T({current:1})},r[29]=M,r[30]=T,r[31]=U):U=r[31];let W;r[32]===l?W=r[33]:(W=l(`session.Running`),r[32]=l,r[33]=W);let G;r[34]===W?G=r[35]:(G=(0,j.jsx)(C,{value:`running`,label:W}),r[34]=W,r[35]=G);let K;r[36]===l?K=r[37]:(K=l(`session.Finished`),r[36]=l,r[37]=K);let q;r[38]===K?q=r[39]:(q=(0,j.jsx)(C,{value:`finished`,label:K}),r[38]=K,r[39]=q);let J;r[40]!==k.statusCategory||r[41]!==U||r[42]!==G||r[43]!==q?(J=(0,j.jsxs)(S,{value:Qe,onChange:U,children:[G,q]}),r[40]=k.statusCategory,r[41]=U,r[42]=G,r[43]=q,r[44]=J):J=r[44];let $e;r[45]===Symbol.for(`react.memo_cache_sentinel`)?($e={key:`id`,propertyLabel:`ID`,type:`uuid`},r[45]=$e):$e=r[45];let Y;r[46]===l?Y=r[47]:(Y=l(`session.SessionName`),r[46]=l,r[47]=Y);let X;r[48]===Y?X=r[49]:(X={key:`name`,propertyLabel:Y,type:`string`},r[48]=Y,r[49]=X);let Z;r[50]===l?Z=r[51]:(Z=l(`session.Owner`),r[50]=l,r[51]=Z);let Q;r[52]!==c||r[53]!==l?(Q=e=>{let{onAddCondition:t,value:n,isDisabled:r}=e;return(0,j.jsx)(A.Suspense,{fallback:(0,j.jsx)(me,{disabled:!0,loading:!0}),children:(0,j.jsx)(Se,{scope:{project:[{value:c}]},valuePropName:`id`,label:l(`session.Owner`),isLabelHidden:!0,value:n,isDisabled:r,onChange:(e,n)=>{var r;return t(e,Array.isArray(n)?(r=n[0])==null?void 0:r.label:n==null?void 0:n.label)}})})},r[52]=c,r[53]=l,r[54]=Q):Q=r[54];let et;r[55]!==Z||r[56]!==Q?(et={key:`userUuid`,propertyLabel:Z,type:`uuid`,renderInput:Q},r[55]=Z,r[56]=Q,r[57]=et):et=r[57];let tt;r[58]!==ue||r[59]!==l?(tt=ue?[{key:`labels.some.key`,propertyLabel:l(`entityLabel.LabelKey`),type:`string`},{key:`labels.some.value`,propertyLabel:l(`entityLabel.LabelValue`),type:`string`}]:[],r[58]=ue,r[59]=l,r[60]=tt):tt=r[60];let nt;r[61]!==X||r[62]!==et||r[63]!==tt?(nt=[$e,X,et,...tt],r[61]=X,r[62]=et,r[63]=tt,r[64]=nt):nt=r[64];let rt=k.filter??void 0,it;r[65]!==M||r[66]!==T?(it=e=>{M({filter:e??null}),T({current:1})},r[65]=M,r[66]=T,r[67]=it):it=r[67];let at;r[68]!==nt||r[69]!==rt||r[70]!==it?(at=(0,j.jsx)(_,{filterProperties:nt,value:rt,onChange:it}),r[68]=nt,r[69]=rt,r[70]=it,r[71]=at):at=r[71];let ot;r[72]!==J||r[73]!==at?(ot=(0,j.jsxs)(d,{gap:`sm`,align:`start`,wrap:`wrap`,style:Ze,children:[J,at]}),r[72]=J,r[73]=at,r[74]=ot):ot=r[74];let st;r[75]!==f||r[76]!==l||r[77]!==N?(st=f.length>0&&(0,j.jsxs)(j.Fragment,{children:[(0,j.jsx)(ge,{count:f.length,onClearSelection:()=>ne([])}),(0,j.jsx)(xe,{entityType:`session`,targets:f.map(Fe),onLabelsChanged:()=>N()}),(0,j.jsx)(h,{label:l(`session.TerminateSession`),tooltip:l(`session.TerminateSession`),icon:(0,j.jsx)(de,{color:`var(--color-error)`}),onClick:()=>Xe(f)})]}),r[75]=f,r[76]=l,r[77]=N,r[78]=st):st=r[78];let ct;r[79]===N?ct=r[80]:(ct=e=>N(e),r[79]=N,r[80]=ct);let lt;r[81]!==ke||r[82]!==H||r[83]!==ct?(lt=(0,j.jsx)(we,{settingId:`project-admin-session`,defaultAutoUpdateDelay:15e3,loading:H,value:ke,onChange:ct}),r[81]=ke,r[82]=H,r[83]=ct,r[84]=lt):lt=r[84];let ut;r[85]!==st||r[86]!==lt?(ut=(0,j.jsxs)(d,{gap:`xs`,children:[st,lt]}),r[85]=st,r[86]=lt,r[87]=ut):ut=r[87];let dt;r[88]!==ot||r[89]!==ut?(dt=(0,j.jsxs)(d,{direction:`row`,justify:`between`,wrap:`wrap`,gap:`sm`,children:[ot,ut]}),r[88]=ot,r[89]=ut,r[90]=dt):dt=r[90];let ft=ue?pe:void 0,$;r[91]!==M||r[92]!==T?($=e=>{M({filter:be(e)}),T({current:1})},r[91]=M,r[92]=T,r[93]=$):$=r[93];let pt=k.order,mt;r[94]===M?mt=r[95]:(mt=e=>{M({order:e})},r[94]=M,r[95]=mt);let ht;if(r[96]!==f||r[97]!==V){let e;r[99]===V?e=r[100]:(e=e=>{te(e,V,ne)},r[99]=V,r[100]=e);let t;r[101]===f?t=r[102]:(t=f.map(Ie),r[101]=f,r[102]=t),ht={type:`checkbox`,preserveSelectedRowKeys:!0,getCheckboxProps(e){var t;let n=(t=e.lifecycle)==null?void 0:t.status;return{disabled:!!n&&[`TERMINATED`,`CANCELLED`,`TERMINATING`].includes(n)}},onChange:e,selectedRowKeys:t},r[96]=f,r[97]=V,r[98]=ht}else ht=r[98];let gt;r[103]!==V||r[104]!==l?(gt=e=>e.map(e=>e.key===`name`?{...e,render:(e,t)=>{var n,r;let i=(n=t.lifecycle)==null?void 0:n.status,a=!!i&&[`TERMINATED`,`CANCELLED`,`TERMINATING`].includes(i),o=V.find(e=>e.id===t.id);return(0,j.jsx)(ve,{title:((r=t.metadata)==null?void 0:r.name)??`-`,showActions:`always`,actions:re([{key:`terminate`,title:l(`session.TerminateSession`),icon:(0,j.jsx)(de,{}),type:`danger`,disabled:a||!o,onClick:()=>o&&Xe([o])}])})}}:e),r[103]=V,r[104]=l,r[105]=gt):gt=r[105];let _t;r[106]===T?_t=r[107]:(_t=(e,t)=>{T({current:e,pageSize:t})},r[106]=T,r[107]=_t);let vt;r[108]!==_t||r[109]!==w.current||r[110]!==w.pageSize||r[111]!==Je?(vt={current:w.current,pageSize:w.pageSize,total:Je,onChange:_t},r[108]=_t,r[109]=w.current,r[110]=w.pageSize,r[111]=Je,r[112]=vt):vt=r[112];let yt;r[113]===Symbol.for(`react.memo_cache_sentinel`)?(yt={environment:{hidden:!1},resourceGroup:{hidden:!1},sessionType:{hidden:!1},clusterMode:{hidden:!1},createdAt:{hidden:!1}},r[113]=yt):yt=r[113];let bt;r[114]!==Ne||r[115]!==Pe?(bt={columnOverrides:Ne,defaultColumnOverrides:yt,onColumnOverridesChange:Pe},r[114]=Ne,r[115]=Pe,r[116]=bt):bt=r[116];let xt;r[117]!==H||r[118]!==k.order||r[119]!==V||r[120]!==ft||r[121]!==$||r[122]!==mt||r[123]!==ht||r[124]!==gt||r[125]!==vt||r[126]!==bt?(xt=(0,j.jsx)(b,{onEditLabels:ft,showLabelsByDefault:!0,onLabelClick:$,sessionsFrgmt:V,loading:H,order:pt,onChangeOrder:mt,rowSelection:ht,customizeColumns:gt,pagination:vt,tableSettings:bt}),r[117]=H,r[118]=k.order,r[119]=V,r[120]=ft,r[121]=$,r[122]=mt,r[123]=ht,r[124]=gt,r[125]=vt,r[126]=bt,r[127]=xt):xt=r[127];let St=!!g,Ct;if(r[128]!==g){var wt;Ct=g?[{entityId:g.entityId,name:((wt=g.metadata)==null?void 0:wt.name)??void 0}]:[],r[128]=g,r[129]=Ct}else Ct=r[129];let Tt=g==null?void 0:g.entityLabels,Et;r[130]===N?Et=r[131]:(Et=e=>{pe(null),e&&N()},r[130]=N,r[131]=Et);let Dt;r[132]!==St||r[133]!==Ct||r[134]!==Tt||r[135]!==Et?(Dt=(0,j.jsx)(ye,{open:St,entityType:`session`,targets:Ct,entityLabelsFrgmt:Tt,onRequestClose:Et}),r[132]=St,r[133]=Ct,r[134]=Tt,r[135]=Et,r[136]=Dt):Dt=r[136];let Ot;r[137]!==m||r[138]!==N?(Ot=(e,t)=>{le(!1),e&&(ne(m.filter(e=>t==null?void 0:t.includes(e.entityId))),N())},r[137]=m,r[138]=N,r[139]=Ot):Ot=r[139];let kt;r[140]!==ce||r[141]!==Ot||r[142]!==m?(kt=(0,j.jsx)(Oe,{open:ce,sessionsFrgmt:m,onRequestClose:Ot}),r[140]=ce,r[141]=Ot,r[142]=m,r[143]=kt):kt=r[143];let At;return r[144]!==dt||r[145]!==xt||r[146]!==Dt||r[147]!==kt?(At=(0,j.jsxs)(d,{direction:`column`,align:`stretch`,gap:`sm`,children:[dt,xt,Dt,kt]}),r[144]=dt,r[145]=xt,r[146]=Dt,r[147]=kt,r[148]=At):At=r[148],At},F=()=>{"use memo";let e=(0,Ee.c)(9),{t}=fe(),n=T(),r;e[0]===t?r=e[1]:(r=t(`webui.menu.ProjectSessions`),e[0]=t,e[1]=r);let i;e[2]===Symbol.for(`react.memo_cache_sentinel`)?(i={header:{borderBottom:`none`},body:{paddingTop:0}},e[2]=i):i=e[2];let a;e[3]===Symbol.for(`react.memo_cache_sentinel`)?(a=(0,j.jsx)(l,{}),e[3]=a):a=e[3];let o;e[4]===n.id?o=e[5]:(o=(0,j.jsx)(E,{children:(0,j.jsx)(A.Suspense,{fallback:a,children:n.id?(0,j.jsx)(P,{projectId:n.id}):(0,j.jsx)(l,{})})}),e[4]=n.id,e[5]=o);let s;return e[6]!==r||e[7]!==o?(s=(0,j.jsx)(j.Fragment,{children:(0,j.jsx)(c,{variant:`borderless`,title:r,styles:i,children:o})}),e[6]=r,e[7]=o,e[8]=s):s=e[8],s};function I(e){return e}function L(e){return e==null?void 0:e.node}function Fe(e){var t;return{entityId:e.entityId,name:((t=e.metadata)==null?void 0:t.name)??void 0}}function Ie(e){return e.id}export{F as default};

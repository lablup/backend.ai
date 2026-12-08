import{a as e}from"./rolldown-runtime-BWaJ3C7D.js";import{pr as t}from"./icons-Cm6SihIr.js";import{t as n}from"./compiler-runtime-B6mv2hSz.js";import{t as r}from"./jsx-runtime-BapUIyWk.js";import{It as ee,Mt as i,_t as a,bt as te}from"./lodash-DTqlnsfv.js";import{t as ne}from"./useBAIi18n-B2qdeZuC.js";import{r as re}from"./hooks-Bw9Y422o.js";import{t as o}from"./react-relay-B0k9xlR3.js";import{t as s}from"./useControllableValue-dx0_sNt7.js";import{n as ie,t as ae}from"./usePaginatedQuery-DU0lRzcD.js";import{t as oe}from"./BAIComplexSelect-x42xCsH3.js";var se=n(),c=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`projectIds`},{defaultValue:null,kind:`LocalArgument`,name:`skipSelected`}],t=[{condition:`skipSelected`,kind:`Condition`,passingValue:!1,selections:[{alias:null,args:[{fields:[{fields:[{kind:`Variable`,name:`in`,variableName:`projectIds`}],kind:`ObjectValue`,name:`id`}],kind:`ObjectValue`,name:`filter`},{kind:`Literal`,name:`limit`,value:100}],concreteType:`ProjectV2Connection`,kind:`LinkedField`,name:`adminProjectsV2`,plural:!1,selections:[{alias:null,args:null,concreteType:`ProjectV2Edge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`ProjectV2`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},{alias:null,args:null,concreteType:`ProjectBasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}]}];return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`BAIAdminProjectSelectValueQuery`,selections:t,type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`BAIAdminProjectSelectValueQuery`,selections:t},params:{cacheID:`70891ecbabe030e69ff125083dbeb5fb`,id:null,metadata:{},name:`BAIAdminProjectSelectValueQuery`,operationKind:`query`,text:`query BAIAdminProjectSelectValueQuery(
  $projectIds: [UUID!]!
  $skipSelected: Boolean!
) {
  adminProjectsV2(filter: {id: {in: $projectIds}}, limit: 100) @skip(if: $skipSelected) {
    edges {
      node {
        id
        entityId
        basicInfo {
          name
        }
      }
    }
  }
}
`}}})();c.hash=`a8a20e02a8297224ff6315d1721dba57`;var l=(function(){var e={defaultValue:null,kind:`LocalArgument`,name:`filter`},t={defaultValue:null,kind:`LocalArgument`,name:`limit`},n={defaultValue:null,kind:`LocalArgument`,name:`offset`},r=[{alias:null,args:[{kind:`Variable`,name:`filter`,variableName:`filter`},{kind:`Variable`,name:`limit`,variableName:`limit`},{kind:`Variable`,name:`offset`,variableName:`offset`},{kind:`Literal`,name:`orderBy`,value:[{direction:`ASC`,field:`NAME`}]}],concreteType:`ProjectV2Connection`,kind:`LinkedField`,name:`adminProjectsV2`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`count`,storageKey:null},{alias:null,args:null,concreteType:`ProjectV2Edge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`ProjectV2`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},{alias:null,args:null,concreteType:`ProjectBasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:[e,t,n],kind:`Fragment`,metadata:null,name:`BAIAdminProjectSelectPaginatedQuery`,selections:r,type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[n,t,e],kind:`Operation`,name:`BAIAdminProjectSelectPaginatedQuery`,selections:r},params:{cacheID:`bd5f606eca9f7bda49cfb3391b17c896`,id:null,metadata:{},name:`BAIAdminProjectSelectPaginatedQuery`,operationKind:`query`,text:`query BAIAdminProjectSelectPaginatedQuery(
  $offset: Int!
  $limit: Int!
  $filter: ProjectV2Filter
) {
  adminProjectsV2(offset: $offset, limit: $limit, filter: $filter, orderBy: [{field: NAME, direction: ASC}]) {
    count
    edges {
      node {
        id
        entityId
        basicInfo {
          name
        }
      }
    }
  }
}
`}}})();l.hash=`4d29b458f841bf78afbcccaae9a3fa62`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.

BAIAdminProjectSelect — ticket-27 Astryx sibling of the antd
`BAIAdminProjectSelect` (Relay-paginated, id-valued select pattern B,
following the recipe used across the Astryx migration).

FRONTIER RULE (MIGRATION-SPEC §0 "번역 프런티어" / 래퍼 정책): the antd
`BAIAdminProjectSelect` is NOT touched by this file. It keeps serving every
unmigrated call site until a later ticket moves them over. This file is the
Astryx-native sibling, and its OUTER value contract is deliberately the same
plain key (`string` / `string[]`) the antd wrapper exposes — labelInValue
lives strictly between the wrapper and `BAIComplexSelect`, exactly as it
does between `BAIUserSelect`/`BAIUserSelect` and `BAISelect`.

PILOT-DECISIONs:
- P26-6 The `open ? 'network-only' : 'store-only'` fetchPolicy switch is
kept — `BAIComplexSelect.onOpenChange` re-exposes the open state that
`ComplexSelector` otherwise keeps private.
- P26-7 antd's `notFoundContent={<Skeleton.Input/>}` first-load placeholder
is dropped: the empty state is the shared "No results" text.
- This wrapper's antd original had no `optionRender`/`labelRender`, so
there is no rich-content-to-`description` migration to record here.
*/
var u=e(t(),1),ce=o(),le=r(),d=e=>{"use memo";var t;let n=(0,se.c)(51),r,o,d,f,p;n[0]===e?(r=n[1],o=n[2],d=n[3],f=n[4],p=n[5]):({filter:r,multiple:p,isLoading:o,ref:d,...f}=e,n[0]=e,n[1]=r,n[2]=o,n[3]=d,n[4]=f,n[5]=p);let m=p!==void 0&&p,{t:h}=ne(),g;n[6]===Symbol.for(`react.memo_cache_sentinel`)?(g={valuePropName:`value`,trigger:`onChange`},n[6]=g):g=n[6];let[he,_]=s(f,g),v;n[7]===Symbol.for(`react.memo_cache_sentinel`)?(v={valuePropName:`open`,trigger:`onOpenChange`,defaultValuePropName:`defaultOpen`},n[7]=v):v=n[7];let[y,b]=s(f,v),ge=(0,u.useDeferredValue)(y),[x,_e]=(0,u.useState)(``),S=ie(x),[ve,C]=(0,u.useTransition)(),[ye,w]=re(),T=(0,u.useDeferredValue)(ye),E=(0,u.useDeferredValue)(he),D;n[8]===E?D=n[9]:(D=E??[],n[8]=E,n[9]=D);let O=i(ee(D)),k=O.length>0?`store-or-network`:`store-only`,A;n[10]!==T||n[11]!==k?(A={fetchPolicy:k,fetchKey:T},n[10]=T,n[11]=k,n[12]=A):A=n[12];let{adminProjectsV2:j}=(0,ce.useLazyLoadQuery)(c,{projectIds:O,skipSelected:O.length===0},A),M;n[13]===Symbol.for(`react.memo_cache_sentinel`)?(M={limit:10},n[13]=M):M=n[13];let N;n[14]===r?N=n[15]:(N=r??{},n[14]=r,n[15]=N);let P;n[16]===S?P=n[17]:(P=S?{name:{contains:S}}:{},n[16]=S,n[17]=P);let F;n[18]!==N||n[19]!==P?(F={filter:{...N,...P}},n[18]=N,n[19]=P,n[20]=F):F=n[20];let I=ge?`network-only`:`store-only`,L;n[21]!==T||n[22]!==I?(L={fetchPolicy:I,fetchKey:T},n[21]=T,n[22]=I,n[23]=L):L=n[23];let R;n[24]===Symbol.for(`react.memo_cache_sentinel`)?(R={getTotal:ue,getItem:de,getId:fe},n[24]=R):R=n[24];let{paginationData:z,result:be,loadNext:B,isLoadingNext:V}=ae(l,M,F,L,R),H,U;n[25]===w?(H=n[26],U=n[27]):(H=()=>({refetch:()=>{C(()=>{w()})}}),U=[w,C],n[25]=w,n[26]=H,n[27]=U),(0,u.useImperativeHandle)(d,H,U);let W=pe,G;if(n[28]!==z){let e;n[30]===Symbol.for(`react.memo_cache_sentinel`)?(e=e=>{var t;let n=W(e);return n?{value:n,label:(e==null||(t=e.basicInfo)==null?void 0:t.name)??n}:null},n[30]=e):e=n[30],G=i(a(z,e)),n[28]=z,n[29]=G}else G=n[29];let K=G,q;bb0:{let e;n[31]===(j==null?void 0:j.edges)?e=n[32]:(e=e=>{var t;let n=te(j==null?void 0:j.edges,t=>W(t==null?void 0:t.node)===e);return{label:(n==null||(t=n.node)==null||(t=t.basicInfo)==null?void 0:t.name)??e,value:e}},n[31]=j==null?void 0:j.edges,n[32]=e);let t=a(O,e);if(m){q=t;break bb0}q=t[0]??null}let J=q,Y;n[33]===h?Y=n[34]:(Y=h(`comp:BAIProjectSelect.SelectProject`),n[33]=h,n[34]=Y);let X=o||!!y&&!ge||he!==E||x!==S||ve,Z=((t=be.adminProjectsV2)==null?void 0:t.count)??void 0,Q;n[35]!==m||n[36]!==_?(Q=e=>{let t=i(ee(e??[])),n=a(t,me);_(m?n:n[0],m?t:t[0])},n[35]=m,n[36]=_,n[37]=Q):Q=n[37];let $;return n[38]!==V||n[39]!==J||n[40]!==B||n[41]!==m||n[42]!==K||n[43]!==x||n[44]!==f||n[45]!==b||n[46]!==Y||n[47]!==X||n[48]!==Z||n[49]!==Q?($=(0,le.jsx)(oe,{placeholder:Y,...f,multiple:m,isLoading:X,isLoadingNext:V,total:Z,options:K,value:J,onChange:Q,searchValue:x,onSearch:_e,onOpenChange:b,endReached:B}),n[38]=V,n[39]=J,n[40]=B,n[41]=m,n[42]=K,n[43]=x,n[44]=f,n[45]=b,n[46]=Y,n[47]=X,n[48]=Z,n[49]=Q,n[50]=$):$=n[50],$};function ue(e){var t;return((t=e.adminProjectsV2)==null?void 0:t.count)??void 0}function f(e){return e==null?void 0:e.node}function de(e){var t;return(t=e.adminProjectsV2)==null||(t=t.edges)==null?void 0:t.map(f)}function fe(e){return e==null?void 0:e.entityId}function pe(e){return e==null?void 0:e.entityId}function me(e){return e.value}export{d as t};

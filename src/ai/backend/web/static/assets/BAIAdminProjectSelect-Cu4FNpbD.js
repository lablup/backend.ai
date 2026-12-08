import{a as e}from"./rolldown-runtime-BWaJ3C7D.js";import{a as t,i as n,r}from"./framework-CVPMN6D0.js";import{Sr as i,Yt as ee,cr as a,kn as te,qt as ne,wt as re,xt as ie}from"./ui-DN0-KC5t.js";import{it as ae,vt as o}from"./lodash-sjKXaic9.js";import{t as s}from"./relay-B3Lw2zIC.js";import{t as oe}from"./BAIComplexSelect-7InRgtk5.js";var se=n(),c=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`projectIds`},{defaultValue:null,kind:`LocalArgument`,name:`skipSelected`}],t=[{condition:`skipSelected`,kind:`Condition`,passingValue:!1,selections:[{alias:null,args:[{fields:[{fields:[{kind:`Variable`,name:`in`,variableName:`projectIds`}],kind:`ObjectValue`,name:`id`}],kind:`ObjectValue`,name:`filter`},{kind:`Literal`,name:`limit`,value:100}],concreteType:`ProjectV2Connection`,kind:`LinkedField`,name:`adminProjectsV2`,plural:!1,selections:[{alias:null,args:null,concreteType:`ProjectV2Edge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`ProjectV2`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},{alias:null,args:null,concreteType:`ProjectBasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}]}];return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`BAIAdminProjectSelectValueQuery`,selections:t,type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`BAIAdminProjectSelectValueQuery`,selections:t},params:{cacheID:`70891ecbabe030e69ff125083dbeb5fb`,id:null,metadata:{},name:`BAIAdminProjectSelectValueQuery`,operationKind:`query`,text:`query BAIAdminProjectSelectValueQuery(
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
var u=e(t(),1),ce=s(),le=r(),d=e=>{"use memo";var t;let n=(0,se.c)(51),r,s,d,f,p;n[0]===e?(r=n[1],s=n[2],d=n[3],f=n[4],p=n[5]):({filter:r,multiple:p,isLoading:s,ref:d,...f}=e,n[0]=e,n[1]=r,n[2]=s,n[3]=d,n[4]=f,n[5]=p);let m=p!==void 0&&p,{t:h}=te(),g;n[6]===Symbol.for(`react.memo_cache_sentinel`)?(g={valuePropName:`value`,trigger:`onChange`},n[6]=g):g=n[6];let[he,_]=ne(f,g),v;n[7]===Symbol.for(`react.memo_cache_sentinel`)?(v={valuePropName:`open`,trigger:`onOpenChange`,defaultValuePropName:`defaultOpen`},n[7]=v):v=n[7];let[y,b]=ne(f,v),x=(0,u.useDeferredValue)(y),[S,ge]=(0,u.useState)(``),C=ie(S),[_e,w]=(0,u.useTransition)(),[ve,T]=re(),E=(0,u.useDeferredValue)(ve),D=(0,u.useDeferredValue)(he),O;n[8]===D?O=n[9]:(O=D??[],n[8]=D,n[9]=O);let k=i(o(O)),A=k.length>0?`store-or-network`:`store-only`,j;n[10]!==E||n[11]!==A?(j={fetchPolicy:A,fetchKey:E},n[10]=E,n[11]=A,n[12]=j):j=n[12];let{adminProjectsV2:M}=(0,ce.useLazyLoadQuery)(c,{projectIds:k,skipSelected:k.length===0},j),N;n[13]===Symbol.for(`react.memo_cache_sentinel`)?(N={limit:10},n[13]=N):N=n[13];let P;n[14]===r?P=n[15]:(P=r??{},n[14]=r,n[15]=P);let F;n[16]===C?F=n[17]:(F=C?{name:{contains:C}}:{},n[16]=C,n[17]=F);let I;n[18]!==P||n[19]!==F?(I={filter:{...P,...F}},n[18]=P,n[19]=F,n[20]=I):I=n[20];let L=x?`network-only`:`store-only`,R;n[21]!==E||n[22]!==L?(R={fetchPolicy:L,fetchKey:E},n[21]=E,n[22]=L,n[23]=R):R=n[23];let z;n[24]===Symbol.for(`react.memo_cache_sentinel`)?(z={getTotal:ue,getItem:de,getId:fe},n[24]=z):z=n[24];let{paginationData:B,result:ye,loadNext:V,isLoadingNext:H}=ee(l,N,I,R,z),U,W;n[25]===T?(U=n[26],W=n[27]):(U=()=>({refetch:()=>{w(()=>{T()})}}),W=[T,w],n[25]=T,n[26]=U,n[27]=W),(0,u.useImperativeHandle)(d,U,W);let be=pe,G;if(n[28]!==B){let e;n[30]===Symbol.for(`react.memo_cache_sentinel`)?(e=e=>{var t;let n=be(e);return n?{value:n,label:(e==null||(t=e.basicInfo)==null?void 0:t.name)??n}:null},n[30]=e):e=n[30],G=i(a(B,e)),n[28]=B,n[29]=G}else G=n[29];let K=G,q;bb0:{let e;n[31]===(M==null?void 0:M.edges)?e=n[32]:(e=e=>{var t;let n=ae(M==null?void 0:M.edges,t=>be(t==null?void 0:t.node)===e);return{label:(n==null||(t=n.node)==null||(t=t.basicInfo)==null?void 0:t.name)??e,value:e}},n[31]=M==null?void 0:M.edges,n[32]=e);let t=a(k,e);if(m){q=t;break bb0}q=t[0]??null}let J=q,Y;n[33]===h?Y=n[34]:(Y=h(`comp:BAIProjectSelect.SelectProject`),n[33]=h,n[34]=Y);let X=s||!!y&&!x||he!==D||S!==C||_e,Z=((t=ye.adminProjectsV2)==null?void 0:t.count)??void 0,Q;n[35]!==m||n[36]!==_?(Q=e=>{let t=i(o(e??[])),n=a(t,me);_(m?n:n[0],m?t:t[0])},n[35]=m,n[36]=_,n[37]=Q):Q=n[37];let $;return n[38]!==H||n[39]!==J||n[40]!==V||n[41]!==m||n[42]!==K||n[43]!==S||n[44]!==f||n[45]!==b||n[46]!==Y||n[47]!==X||n[48]!==Z||n[49]!==Q?($=(0,le.jsx)(oe,{placeholder:Y,...f,multiple:m,isLoading:X,isLoadingNext:H,total:Z,options:K,value:J,onChange:Q,searchValue:S,onSearch:ge,onOpenChange:b,endReached:V}),n[38]=H,n[39]=J,n[40]=V,n[41]=m,n[42]=K,n[43]=S,n[44]=f,n[45]=b,n[46]=Y,n[47]=X,n[48]=Z,n[49]=Q,n[50]=$):$=n[50],$};function ue(e){var t;return((t=e.adminProjectsV2)==null?void 0:t.count)??void 0}function f(e){return e==null?void 0:e.node}function de(e){var t;return(t=e.adminProjectsV2)==null||(t=t.edges)==null?void 0:t.map(f)}function fe(e){return e==null?void 0:e.entityId}function pe(e){return e==null?void 0:e.entityId}function me(e){return e.value}export{d as t};

import{a as e}from"./rolldown-runtime-BWaJ3C7D.js";import{a as t,i as n,r}from"./framework-CVPMN6D0.js";import{Sr as i,Yt as ee,cr as a,kn as o,qt as s,wt as te,xt as ne}from"./ui-DN0-KC5t.js";import{vt as c}from"./lodash-sjKXaic9.js";import{t as re}from"./BAIComplexSelect-7InRgtk5.js";var l=n(),u=(function(){var e={defaultValue:null,kind:`LocalArgument`,name:`filter`},t={defaultValue:null,kind:`LocalArgument`,name:`limit`},n={defaultValue:null,kind:`LocalArgument`,name:`offset`},r=[{alias:null,args:[{kind:`Variable`,name:`filter`,variableName:`filter`},{kind:`Variable`,name:`limit`,variableName:`limit`},{kind:`Variable`,name:`offset`,variableName:`offset`},{kind:`Literal`,name:`orderBy`,value:[{direction:`ASC`,field:`NAME`}]}],concreteType:`KeypairResourcePolicyV2Connection`,kind:`LinkedField`,name:`adminKeypairResourcePoliciesV2`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`count`,storageKey:null},{alias:null,args:null,concreteType:`KeypairResourcePolicyV2Edge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`KeypairResourcePolicyV2`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:[e,t,n],kind:`Fragment`,metadata:null,name:`BAIAdminKeypairResourcePolicySelectPaginatedQuery`,selections:r,type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[n,t,e],kind:`Operation`,name:`BAIAdminKeypairResourcePolicySelectPaginatedQuery`,selections:r},params:{cacheID:`62c6b85e5338139551397831064650ad`,id:null,metadata:{},name:`BAIAdminKeypairResourcePolicySelectPaginatedQuery`,operationKind:`query`,text:`query BAIAdminKeypairResourcePolicySelectPaginatedQuery(
  $offset: Int!
  $limit: Int!
  $filter: KeypairResourcePolicyV2Filter
) {
  adminKeypairResourcePoliciesV2(offset: $offset, limit: $limit, filter: $filter, orderBy: [{field: NAME, direction: ASC}]) {
    count
    edges {
      node {
        id
        name
      }
    }
  }
}
`}}})();u.hash=`27b660aa6644f50776cd66941fbc99d1`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.

BAIAdminKeypairResourcePolicySelect — ticket-27 Astryx sibling of
`BAIAdminKeypairResourcePolicySelect`, built on `BAIComplexSelect`
(ticket 26).

FRONTIER RULE: the antd `BAIAdminKeypairResourcePolicySelect` is NOT
touched by this file and keeps serving every unmigrated call site until
ticket 27 moves them. The OUTER value contract stays the same plain key
(`string` / `string[]`, the policy name) the antd wrapper exposes today —
`labelInValue` lives strictly between this wrapper and `BAIComplexSelect`.

CLASS: A (name-valued) — `name` is both the identifier and the display
label.

PILOT-DECISIONs:
- No selected-value resolution query, unlike every other converted
wrapper. This mirrors the antd original exactly: KRP `name` IS the
label, so `{ label: key, value: key }` is correct for every key, not
just a fallback — adding a query here would be pure round-trip churn
with no label it could ever improve on.
- `notFoundContent={<Skeleton.Input/>}` first-load placeholder dropped
(P26-7).
- This wrapper never used `optionRender`/`labelRender`.
- Supports `multiple` (`UserFolderPermissionPanel` uses `mode="multiple"`
on the antd original today).
*/
var d=e(t(),1),f=r(),p=e=>{"use memo";var t;let n=(0,l.c)(41),r,p,m,_;n[0]===e?(r=n[1],p=n[2],m=n[3],_=n[4]):({multiple:_,isLoading:r,ref:p,...m}=e,n[0]=e,n[1]=r,n[2]=p,n[3]=m,n[4]=_);let v=_!==void 0&&_,{t:y}=o(),b;n[5]===Symbol.for(`react.memo_cache_sentinel`)?(b={valuePropName:`value`,trigger:`onChange`},n[5]=b):b=n[5];let[x,S]=s(m,b),C;n[6]===Symbol.for(`react.memo_cache_sentinel`)?(C={valuePropName:`open`,trigger:`onOpenChange`,defaultValuePropName:`defaultOpen`},n[6]=C):C=n[6];let[ce,w]=s(m,C),le=(0,d.useDeferredValue)(ce),[T,ue]=(0,d.useState)(``),E=ne(T),[D,O]=(0,d.useTransition)(),[de,k]=te(),A=(0,d.useDeferredValue)(de),j=(0,d.useDeferredValue)(x),M;n[7]===j?M=n[8]:(M=j??[],n[7]=j,n[8]=M);let fe=i(c(M)),N;n[9]===Symbol.for(`react.memo_cache_sentinel`)?(N={limit:10},n[9]=N):N=n[9];let P;n[10]===E?P=n[11]:(P=E?{name:{contains:E}}:null,n[10]=E,n[11]=P);let F;n[12]===P?F=n[13]:(F={filter:P},n[12]=P,n[13]=F);let I=le?`network-only`:`store-only`,L;n[14]!==A||n[15]!==I?(L={fetchPolicy:I,fetchKey:A},n[14]=A,n[15]=I,n[16]=L):L=n[16];let R;n[17]===Symbol.for(`react.memo_cache_sentinel`)?(R={getTotal:ie,getItem:h,getId:g},n[17]=R):R=n[17];let{paginationData:z,result:B,loadNext:V,isLoadingNext:H}=ee(u,N,F,L,R),U,W;n[18]===k?(U=n[19],W=n[20]):(U=()=>({refetch:()=>{O(()=>{k()})}}),W=[k,O],n[18]=k,n[19]=U,n[20]=W),(0,d.useImperativeHandle)(p,U,W);let G;n[21]===z?G=n[22]:(G=i(a(z,ae)),n[21]=z,n[22]=G);let K=G,q;bb0:{let e=a(fe,oe);if(v){q=e;break bb0}q=e[0]??null}let J=q,Y;n[23]===y?Y=n[24]:(Y=y(`comp:BAIAdminKeypairResourcePolicySelect.SelectKeypairResourcePolicy`),n[23]=y,n[24]=Y);let X=r||x!==j||T!==E||D,Z=((t=B.adminKeypairResourcePoliciesV2)==null?void 0:t.count)??void 0,Q;n[25]!==v||n[26]!==S?(Q=e=>{let t=a(i(c(e??[])),se);S(v?t:t[0],void 0)},n[25]=v,n[26]=S,n[27]=Q):Q=n[27];let $;return n[28]!==H||n[29]!==J||n[30]!==V||n[31]!==v||n[32]!==K||n[33]!==T||n[34]!==m||n[35]!==w||n[36]!==Y||n[37]!==X||n[38]!==Z||n[39]!==Q?($=(0,f.jsx)(re,{placeholder:Y,...m,multiple:v,isLoading:X,isLoadingNext:H,total:Z,options:K,value:J,onChange:Q,searchValue:T,onSearch:ue,onOpenChange:w,endReached:V}),n[28]=H,n[29]=J,n[30]=V,n[31]=v,n[32]=K,n[33]=T,n[34]=m,n[35]=w,n[36]=Y,n[37]=X,n[38]=Z,n[39]=Q,n[40]=$):$=n[40],$};function ie(e){var t;return((t=e.adminKeypairResourcePoliciesV2)==null?void 0:t.count)??void 0}function m(e){return e==null?void 0:e.node}function h(e){var t;return(t=e.adminKeypairResourcePoliciesV2)==null||(t=t.edges)==null?void 0:t.map(m)}function g(e){return e==null?void 0:e.name}function ae(e){return e!=null&&e.name?{value:e.name,label:e.name}:null}function oe(e){return{label:e,value:e}}function se(e){return e.value}export{p as t};

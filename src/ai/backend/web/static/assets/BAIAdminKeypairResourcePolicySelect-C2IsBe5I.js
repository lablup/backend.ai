import{a as e}from"./rolldown-runtime-BWaJ3C7D.js";import{pr as t}from"./icons-Cm6SihIr.js";import{t as n}from"./compiler-runtime-B6mv2hSz.js";import{t as r}from"./jsx-runtime-BapUIyWk.js";import{It as i,Mt as a,_t as o}from"./lodash-DTqlnsfv.js";import{t as ee}from"./useBAIi18n-B2qdeZuC.js";import{r as te}from"./hooks-Bw9Y422o.js";import{t as s}from"./useControllableValue-dx0_sNt7.js";import{n as c,t as l}from"./usePaginatedQuery-DU0lRzcD.js";import{t as ne}from"./BAIComplexSelect-x42xCsH3.js";var re=n(),u=(function(){var e={defaultValue:null,kind:`LocalArgument`,name:`filter`},t={defaultValue:null,kind:`LocalArgument`,name:`limit`},n={defaultValue:null,kind:`LocalArgument`,name:`offset`},r=[{alias:null,args:[{kind:`Variable`,name:`filter`,variableName:`filter`},{kind:`Variable`,name:`limit`,variableName:`limit`},{kind:`Variable`,name:`offset`,variableName:`offset`},{kind:`Literal`,name:`orderBy`,value:[{direction:`ASC`,field:`NAME`}]}],concreteType:`KeypairResourcePolicyV2Connection`,kind:`LinkedField`,name:`adminKeypairResourcePoliciesV2`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`count`,storageKey:null},{alias:null,args:null,concreteType:`KeypairResourcePolicyV2Edge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`KeypairResourcePolicyV2`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:[e,t,n],kind:`Fragment`,metadata:null,name:`BAIAdminKeypairResourcePolicySelectPaginatedQuery`,selections:r,type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[n,t,e],kind:`Operation`,name:`BAIAdminKeypairResourcePolicySelectPaginatedQuery`,selections:r},params:{cacheID:`62c6b85e5338139551397831064650ad`,id:null,metadata:{},name:`BAIAdminKeypairResourcePolicySelectPaginatedQuery`,operationKind:`query`,text:`query BAIAdminKeypairResourcePolicySelectPaginatedQuery(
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
var d=e(t(),1),ie=r(),f=e=>{"use memo";var t;let n=(0,re.c)(41),r,f,p,v;n[0]===e?(r=n[1],f=n[2],p=n[3],v=n[4]):({multiple:v,isLoading:r,ref:f,...p}=e,n[0]=e,n[1]=r,n[2]=f,n[3]=p,n[4]=v);let y=v!==void 0&&v,{t:b}=ee(),x;n[5]===Symbol.for(`react.memo_cache_sentinel`)?(x={valuePropName:`value`,trigger:`onChange`},n[5]=x):x=n[5];let[S,C]=s(p,x),w;n[6]===Symbol.for(`react.memo_cache_sentinel`)?(w={valuePropName:`open`,trigger:`onOpenChange`,defaultValuePropName:`defaultOpen`},n[6]=w):w=n[6];let[se,T]=s(p,w),ce=(0,d.useDeferredValue)(se),[E,le]=(0,d.useState)(``),D=c(E),[ue,O]=(0,d.useTransition)(),[de,k]=te(),A=(0,d.useDeferredValue)(de),j=(0,d.useDeferredValue)(S),M;n[7]===j?M=n[8]:(M=j??[],n[7]=j,n[8]=M);let N=a(i(M)),P;n[9]===Symbol.for(`react.memo_cache_sentinel`)?(P={limit:10},n[9]=P):P=n[9];let F;n[10]===D?F=n[11]:(F=D?{name:{contains:D}}:null,n[10]=D,n[11]=F);let I;n[12]===F?I=n[13]:(I={filter:F},n[12]=F,n[13]=I);let L=ce?`network-only`:`store-only`,R;n[14]!==A||n[15]!==L?(R={fetchPolicy:L,fetchKey:A},n[14]=A,n[15]=L,n[16]=R):R=n[16];let z;n[17]===Symbol.for(`react.memo_cache_sentinel`)?(z={getTotal:ae,getItem:oe,getId:m},n[17]=z):z=n[17];let{paginationData:B,result:fe,loadNext:V,isLoadingNext:H}=l(u,P,I,R,z),U,W;n[18]===k?(U=n[19],W=n[20]):(U=()=>({refetch:()=>{O(()=>{k()})}}),W=[k,O],n[18]=k,n[19]=U,n[20]=W),(0,d.useImperativeHandle)(f,U,W);let G;n[21]===B?G=n[22]:(G=a(o(B,h)),n[21]=B,n[22]=G);let K=G,q;bb0:{let e=o(N,g);if(y){q=e;break bb0}q=e[0]??null}let J=q,Y;n[23]===b?Y=n[24]:(Y=b(`comp:BAIAdminKeypairResourcePolicySelect.SelectKeypairResourcePolicy`),n[23]=b,n[24]=Y);let X=r||S!==j||E!==D||ue,Z=((t=fe.adminKeypairResourcePoliciesV2)==null?void 0:t.count)??void 0,Q;n[25]!==y||n[26]!==C?(Q=e=>{let t=o(a(i(e??[])),_);C(y?t:t[0],void 0)},n[25]=y,n[26]=C,n[27]=Q):Q=n[27];let $;return n[28]!==H||n[29]!==J||n[30]!==V||n[31]!==y||n[32]!==K||n[33]!==E||n[34]!==p||n[35]!==T||n[36]!==Y||n[37]!==X||n[38]!==Z||n[39]!==Q?($=(0,ie.jsx)(ne,{placeholder:Y,...p,multiple:y,isLoading:X,isLoadingNext:H,total:Z,options:K,value:J,onChange:Q,searchValue:E,onSearch:le,onOpenChange:T,endReached:V}),n[28]=H,n[29]=J,n[30]=V,n[31]=y,n[32]=K,n[33]=E,n[34]=p,n[35]=T,n[36]=Y,n[37]=X,n[38]=Z,n[39]=Q,n[40]=$):$=n[40],$};function ae(e){var t;return((t=e.adminKeypairResourcePoliciesV2)==null?void 0:t.count)??void 0}function p(e){return e==null?void 0:e.node}function oe(e){var t;return(t=e.adminKeypairResourcePoliciesV2)==null||(t=t.edges)==null?void 0:t.map(p)}function m(e){return e==null?void 0:e.name}function h(e){return e!=null&&e.name?{value:e.name,label:e.name}:null}function g(e){return{label:e,value:e}}function _(e){return e.value}export{f as t};

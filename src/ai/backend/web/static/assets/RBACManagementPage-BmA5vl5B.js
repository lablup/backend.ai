import{a as e}from"./rolldown-runtime-BWaJ3C7D.js";import{a as t,i as n,r}from"./framework-CVPMN6D0.js";import{a as i,l as a,o,s,x as c}from"./router-D2WCgla4.js";import{d as l,z as u}from"./helper-D7yU-Rze.js";import{Bn as d,Cn as f,Dt as p,En as m,Et as h,F as g,Hn as _,Kt as v,P as y,Sn as b,Sr as x,X as S,Y as C,Yt as w,Z as T,Zt as E,_ as D,bt as O,cr as k,en as A,jn as j,kn as M,m as N,nr as P,ot as F,qt as I,rr as L,s as ee,st as te,vn as R,wn as z,wt as ne,xt as re}from"./ui-DN0-KC5t.js";import{it as ie,vt as B}from"./lodash-sjKXaic9.js";import{Aa as V,Fn as ae,Ii as H,In as U,Kr as W,Li as oe,b as G,it as K,xs as se}from"./astryx-Bz8_Hhsn.js";import{b as q}from"./misc-C85qb8Vi.js";import{T as ce,V as J,_ as Y,a as X,s as le,wn as ue}from"./icons-qWF6-uW3.js";import{t as de}from"./i18n-tvR15jpE.js";import{r as Z,t as fe}from"./BAIMetadataList-DDivqXwz.js";import{t as pe}from"./relay-B3Lw2zIC.js";import{t as me}from"./Token-CevgWM47.js";import{t as he}from"./BAISelect-BGQL7HgM.js";import{n as ge}from"./BAIPropertyFilter-CN2eWAxX.js";import{t as _e}from"./BAIGraphQLPropertyFilter-F-V4i5yq.js";import{t as ve}from"./BAIId-wy5qns9I.js";import{t as ye}from"./BAIComplexSelect-7InRgtk5.js";import{t as be}from"./BAIFetchKeyButton-BT_mMz98.js";import{t as xe}from"./BAIBulkErrorModal-B528pGEG.js";import{t as Se}from"./BAIDeleteConfirmModal-BD0UBhpl.js";import{t as Ce}from"./CheckboxInput-coELvT6C.js";import{n as we,r as Te,t as Ee}from"./roleAssignment-DplE-q1D.js";import{t as De}from"./BAISelectionLabel-CIgUxYUQ.js";import{t as Oe}from"./useWebMCPTool-H6w-ZPri.js";import{t as ke}from"./BAIDoubleToken-Cjyt6_v4.js";import{t as Ae}from"./lodash-D9XatkYu.js";import{n as je,t as Me}from"./BAISegmentedControlItem-DTbPH-_x.js";import{t as Ne}from"./TextArea-vq01l0a7.js";import{t as Pe}from"./BAIDrawer-Bxw_LZy7.js";import{t as Fe}from"./BAITable-Ckj2nE4u.js";import{n as Ie,r as Le,t as Re}from"./useHiddenColumnKeysSetting-COpIJWgR.js";import{t as ze}from"./BAINameActionCell-BoqGXqK6.js";import{i as Be,n as Ve}from"./BAIEntityLabelCell-BiOhV_u-.js";import{t as He}from"./BAIEntityLabelTargetCell-D9xWjnGg.js";import{t as Ue}from"./BAIAdminResourceGroupSelect-BGW4Rv_w.js";import{t as We}from"./BAIScopedVFolderSelect-uJ59G3fe.js";import{t as Ge}from"./BAIAdminProjectSelect-Cu4FNpbD.js";import{t as Ke}from"./BAIAdminKeypairResourcePolicySelect-BgvvGSvD.js";import{t as qe}from"./BAIStorageHostSelect-BwrLu7xj.js";import"./app-shim-BJJUl0LT.js";import"./form-engine-CTctFvnP.js";import{n as Je}from"./reactPaginationQueryOptions-Dd9V6P1a.js";import{t as Ye}from"./rbacElementTypes-zZHg_Vbr.js";import{a as Xe,i as Ze,n as Qe,o as $e,r as et,s as tt}from"./webmcpPageTools-BHyKa4ya.js";import{t as nt}from"./mutationError-kBb8kekC.js";var rt=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`filter`},{defaultValue:null,kind:`LocalArgument`,name:`first`},{defaultValue:null,kind:`LocalArgument`,name:`skipSelected`}],t=[{condition:`skipSelected`,kind:`Condition`,passingValue:!1,selections:[{alias:null,args:[{kind:`Variable`,name:`filter`,variableName:`filter`},{kind:`Variable`,name:`first`,variableName:`first`}],concreteType:`SessionV2Connection`,kind:`LinkedField`,name:`adminSessionsV2`,plural:!1,selections:[{alias:null,args:null,concreteType:`SessionV2Edge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`SessionV2`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},{alias:null,args:null,concreteType:`SessionV2MetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}]}];return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`BAIAdminSessionSelectValueQuery`,selections:t,type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`BAIAdminSessionSelectValueQuery`,selections:t},params:{cacheID:`df361fc99f44b2b886d915ea3a9a6751`,id:null,metadata:{},name:`BAIAdminSessionSelectValueQuery`,operationKind:`query`,text:`query BAIAdminSessionSelectValueQuery(
  $filter: SessionV2Filter
  $first: Int!
  $skipSelected: Boolean!
) {
  adminSessionsV2(filter: $filter, first: $first) @skip(if: $skipSelected) {
    edges {
      node {
        id
        entityId
        metadata {
          name
        }
      }
    }
  }
}
`}}})();rt.hash=`e076cb4cf8eba2b4039431ecfc031e85`;var it=(function(){var e={defaultValue:null,kind:`LocalArgument`,name:`filter`},t={defaultValue:null,kind:`LocalArgument`,name:`limit`},n={defaultValue:null,kind:`LocalArgument`,name:`offset`},r=[{alias:null,args:[{kind:`Variable`,name:`filter`,variableName:`filter`},{kind:`Variable`,name:`limit`,variableName:`limit`},{kind:`Variable`,name:`offset`,variableName:`offset`}],concreteType:`SessionV2Connection`,kind:`LinkedField`,name:`adminSessionsV2`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`count`,storageKey:null},{alias:null,args:null,concreteType:`SessionV2Edge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`SessionV2`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},{alias:null,args:null,concreteType:`SessionV2MetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:[e,t,n],kind:`Fragment`,metadata:null,name:`BAIAdminSessionSelectPaginatedQuery`,selections:r,type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[n,t,e],kind:`Operation`,name:`BAIAdminSessionSelectPaginatedQuery`,selections:r},params:{cacheID:`abdfd5866d03339dcbdf3086b2346fc5`,id:null,metadata:{},name:`BAIAdminSessionSelectPaginatedQuery`,operationKind:`query`,text:`query BAIAdminSessionSelectPaginatedQuery(
  $offset: Int!
  $limit: Int!
  $filter: SessionV2Filter
) {
  adminSessionsV2(offset: $offset, limit: $limit, filter: $filter) {
    count
    edges {
      node {
        id
        entityId
        metadata {
          name
        }
      }
    }
  }
}
`}}})();it.hash=`31ef5021807ce80931a51d1eb28a78f3`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.

BAIAdminSessionSelect — ticket-27 Astryx sibling of the antd
`BAIAdminSessionSelect` (Relay-paginated, id-valued select pattern B,
following the recipe used across the Astryx migration).

FRONTIER RULE (MIGRATION-SPEC §0 "번역 프런티어" / 래퍼 정책): the antd
`BAIAdminSessionSelect` is NOT touched by this file. It keeps serving every
unmigrated call site until a later ticket moves them over. This file is the
Astryx-native sibling, and its OUTER value contract is deliberately the same
plain key (`string` / `string[]`) the antd wrapper exposes — labelInValue
lives strictly between the wrapper and `BAIComplexSelect`.

PILOT-DECISIONs:
- P26-6 The `open ? 'network-only' : 'store-only'` fetchPolicy switch is
kept — `BAIComplexSelect.onOpenChange` re-exposes the open state that
`ComplexSelector` otherwise keeps private.
- P26-7 antd's `notFoundContent={<Skeleton.Input/>}` first-load placeholder
is dropped: the empty state is the shared "No results" text.
- The antd original's explicit `onChange?: (value, option: any) => void`
override is dropped in favor of the single-argument plain-key contract
used by every other Astryx sibling (`BAIUserSelect` included) — no
call site of this new component can rely on the antd `option` argument.
- This wrapper's antd original had no `optionRender`/`labelRender`, so
there is no rich-content-to-`description` migration to record here.
*/
var at=n(),Q=e(t(),1),ot=pe(),$=r(),st=e=>{"use memo";var t;let n=(0,at.c)(46),r,i,a,o;n[0]===e?(r=n[1],i=n[2],a=n[3],o=n[4]):({multiple:o,isLoading:r,ref:i,...a}=e,n[0]=e,n[1]=r,n[2]=i,n[3]=a,n[4]=o);let s=o!==void 0&&o,{t:c}=M(),l;n[5]===Symbol.for(`react.memo_cache_sentinel`)?(l={valuePropName:`value`,trigger:`onChange`},n[5]=l):l=n[5];let[u,d]=I(a,l),f;n[6]===Symbol.for(`react.memo_cache_sentinel`)?(f={valuePropName:`open`,trigger:`onOpenChange`,defaultValuePropName:`defaultOpen`},n[6]=f):f=n[6];let[p,m]=I(a,f),h=(0,Q.useDeferredValue)(p),[g,_]=(0,Q.useState)(``),v=re(g),[y,b]=(0,Q.useTransition)(),[S,C]=ne(),T=(0,Q.useDeferredValue)(S),E=(0,Q.useDeferredValue)(u),D;n[7]===E?D=n[8]:(D=E??[],n[7]=E,n[8]=D);let O=x(B(D)),A=O.length>0?`store-or-network`:`store-only`,j;n[9]!==T||n[10]!==A?(j={fetchPolicy:A,fetchKey:T},n[9]=T,n[10]=A,n[11]=j):j=n[11];let{adminSessionsV2:N}=(0,ot.useLazyLoadQuery)(rt,{filter:O.length?{id:{in:O},status:{notIn:[`TERMINATING`,`TERMINATED`,`CANCELLED`]}}:null,first:Math.max(O.length,1),skipSelected:O.length===0},j),P,F;n[12]===Symbol.for(`react.memo_cache_sentinel`)?(P={limit:10},F={notIn:[`TERMINATING`,`TERMINATED`,`CANCELLED`]},n[12]=P,n[13]=F):(P=n[12],F=n[13]);let L;n[14]===v?L=n[15]:(L={filter:{status:F,...v?{name:{contains:v}}:{}}},n[14]=v,n[15]=L);let ee=h?`network-only`:`store-only`,te;n[16]!==T||n[17]!==ee?(te={fetchPolicy:ee,fetchKey:T},n[16]=T,n[17]=ee,n[18]=te):te=n[18];let R;n[19]===Symbol.for(`react.memo_cache_sentinel`)?(R={getTotal:ct,getItem:ut,getId:dt},n[19]=R):R=n[19];let{paginationData:z,result:V,loadNext:ae,isLoadingNext:H}=w(it,P,L,te,R),U,W;n[20]===C?(U=n[21],W=n[22]):(U=()=>({refetch:()=>{b(()=>{C()})}}),W=[C,b],n[20]=C,n[21]=U,n[22]=W),(0,Q.useImperativeHandle)(i,U,W);let oe=ft,G;if(n[23]!==z){let e;n[25]===Symbol.for(`react.memo_cache_sentinel`)?(e=e=>{var t;let n=oe(e);return n?{value:n,label:(e==null||(t=e.metadata)==null?void 0:t.name)??n}:null},n[25]=e):e=n[25],G=x(k(z,e)),n[23]=z,n[24]=G}else G=n[24];let K=G,se;bb0:{let e;n[26]===(N==null?void 0:N.edges)?e=n[27]:(e=e=>{var t;let n=ie(N==null?void 0:N.edges,t=>oe(t==null?void 0:t.node)===e);return{label:(n==null||(t=n.node)==null||(t=t.metadata)==null?void 0:t.name)??e,value:e}},n[26]=N==null?void 0:N.edges,n[27]=e);let t=k(O,e);if(s){se=t;break bb0}se=t[0]??null}let q=se,ce;n[28]===c?ce=n[29]:(ce=c(`comp:BAIAdminSessionSelect.SelectSession`),n[28]=c,n[29]=ce);let J=r||!!p&&!h||u!==E||g!==v||y,Y=((t=V.adminSessionsV2)==null?void 0:t.count)??void 0,X;n[30]!==s||n[31]!==d?(X=e=>{let t=k(x(B(e??[])),pt);d(s?t:t[0],void 0)},n[30]=s,n[31]=d,n[32]=X):X=n[32];let le;return n[33]!==H||n[34]!==q||n[35]!==ae||n[36]!==s||n[37]!==K||n[38]!==g||n[39]!==a||n[40]!==m||n[41]!==ce||n[42]!==J||n[43]!==Y||n[44]!==X?(le=(0,$.jsx)(ye,{placeholder:ce,...a,multiple:s,isLoading:J,isLoadingNext:H,total:Y,options:K,value:q,onChange:X,searchValue:g,onSearch:_,onOpenChange:m,endReached:ae}),n[33]=H,n[34]=q,n[35]=ae,n[36]=s,n[37]=K,n[38]=g,n[39]=a,n[40]=m,n[41]=ce,n[42]=J,n[43]=Y,n[44]=X,n[45]=le):le=n[45],le};function ct(e){var t;return((t=e.adminSessionsV2)==null?void 0:t.count)??void 0}function lt(e){return e==null?void 0:e.node}function ut(e){var t;return(t=e.adminSessionsV2)==null||(t=t.edges)==null?void 0:t.map(lt)}function dt(e){return e==null?void 0:e.id}function ft(e){return(e==null?void 0:e.entityId)||void 0}function pt(e){return e.value}var mt=(function(){var e={defaultValue:null,kind:`LocalArgument`,name:`first`},t={defaultValue:null,kind:`LocalArgument`,name:`selectedFilter`},n={defaultValue:null,kind:`LocalArgument`,name:`skipSelected`},r=[{condition:`skipSelected`,kind:`Condition`,passingValue:!1,selections:[{alias:null,args:[{kind:`Variable`,name:`filter`,variableName:`selectedFilter`},{kind:`Variable`,name:`first`,variableName:`first`}],concreteType:`ContainerRegistryConnection`,kind:`LinkedField`,name:`container_registry_nodes`,plural:!1,selections:[{alias:null,args:null,concreteType:`ContainerRegistryEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`ContainerRegistryNode`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`row_id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`registry_name`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`project`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}]}];return{fragment:{argumentDefinitions:[e,t,n],kind:`Fragment`,metadata:null,name:`BAIAdminContainerRegistrySelectValueQuery`,selections:r,type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[t,e,n],kind:`Operation`,name:`BAIAdminContainerRegistrySelectValueQuery`,selections:r},params:{cacheID:`6ea5ee3f947114d6ed6bc4247afe8a1a`,id:null,metadata:{},name:`BAIAdminContainerRegistrySelectValueQuery`,operationKind:`query`,text:`query BAIAdminContainerRegistrySelectValueQuery(
  $selectedFilter: String
  $first: Int!
  $skipSelected: Boolean!
) {
  container_registry_nodes(filter: $selectedFilter, first: $first) @skip(if: $skipSelected) {
    edges {
      node {
        id
        row_id
        registry_name
        project
      }
    }
  }
}
`}}})();mt.hash=`dc02ff7c779b6825f7910789b84cbcc8`;var ht=(function(){var e={defaultValue:null,kind:`LocalArgument`,name:`filter`},t={defaultValue:null,kind:`LocalArgument`,name:`limit`},n={defaultValue:null,kind:`LocalArgument`,name:`offset`},r=[{alias:null,args:[{kind:`Variable`,name:`filter`,variableName:`filter`},{kind:`Variable`,name:`first`,variableName:`limit`},{kind:`Variable`,name:`offset`,variableName:`offset`},{kind:`Literal`,name:`order`,value:`registry_name`}],concreteType:`ContainerRegistryConnection`,kind:`LinkedField`,name:`container_registry_nodes`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`count`,storageKey:null},{alias:null,args:null,concreteType:`ContainerRegistryEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`ContainerRegistryNode`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`row_id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`registry_name`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`project`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:[e,t,n],kind:`Fragment`,metadata:null,name:`BAIAdminContainerRegistrySelectPaginatedQuery`,selections:r,type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[n,t,e],kind:`Operation`,name:`BAIAdminContainerRegistrySelectPaginatedQuery`,selections:r},params:{cacheID:`d2f106f3e133116250e2b02cf3d00136`,id:null,metadata:{},name:`BAIAdminContainerRegistrySelectPaginatedQuery`,operationKind:`query`,text:`query BAIAdminContainerRegistrySelectPaginatedQuery(
  $offset: Int!
  $limit: Int!
  $filter: String
) {
  container_registry_nodes(offset: $offset, first: $limit, filter: $filter, order: "registry_name") {
    count
    edges {
      node {
        id
        row_id
        registry_name
        project
      }
    }
  }
}
`}}})();ht.hash=`75cb6520b4495f201c0a49d4996d4c6e`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.

BAIAdminContainerRegistrySelect — ticket-27 Astryx sibling of
`BAIAdminContainerRegistrySelect`, built on `BAIComplexSelect` (ticket 26).

FRONTIER RULE (MIGRATION-SPEC §0 / CONVERSION-BRIEF §2.A): the antd
`BAIAdminContainerRegistrySelect` is NOT touched by this file and keeps
serving every unmigrated call site until ticket 27 moves them. This is the
Astryx-native sibling; its OUTER value contract is deliberately the same
plain key (`string` / `string[]`) the antd wrapper exposes today —
`labelInValue` lives strictly between this wrapper and `BAIComplexSelect`.

CLASS: B (id-valued) when `valuePropName === 'id'` (default); A
(name-valued, on the `row_id` field) when `valuePropName === 'row_id'`.
Both branches echo the antd original's field selection verbatim, including
its quirk of NOT `toLocalId`-normalizing the exposed `id`-mode value (only
the filter-building step does that conversion) — preserved as-is per the
"do not change which field is the key" rule.

PILOT-DECISIONs:
- The antd original passed the raw rc-select `option` object as a second
`onChange` argument; `BAIComplexSelect.onChange` only emits the
labelInValue-derived value, so that second argument is dropped — no
consumer of this wrapper used it.
- `notFoundContent={<Skeleton.Input/>}` first-load placeholder dropped
(P26-7); the shared "No results" text is used instead.
- This wrapper never used `optionRender`/`labelRender`; the antd version
already composed a single formatted string label
(`"registry_name - project"`), which carries over unchanged.
*/
var gt=e=>{"use memo";var t;let n=(0,at.c)(56),r,i,a,o,s,c;n[0]===e?(r=n[1],i=n[2],a=n[3],o=n[4],s=n[5],c=n[6]):({filter:r,valuePropName:s,multiple:c,isLoading:i,ref:a,...o}=e,n[0]=e,n[1]=r,n[2]=i,n[3]=a,n[4]=o,n[5]=s,n[6]=c);let l=s===void 0?`id`:s,u=c!==void 0&&c,{t:d}=M(),f;n[7]===Symbol.for(`react.memo_cache_sentinel`)?(f={valuePropName:`value`,trigger:`onChange`},n[7]=f):f=n[7];let[p,m]=I(o,f),h;n[8]===Symbol.for(`react.memo_cache_sentinel`)?(h={valuePropName:`open`,trigger:`onOpenChange`,defaultValuePropName:`defaultOpen`},n[8]=h):h=n[8];let[g,_]=I(o,h),v=(0,Q.useDeferredValue)(g),[y,b]=(0,Q.useState)(``),S=re(y),[C,T]=(0,Q.useTransition)(),[E,D]=ne(),A=(0,Q.useDeferredValue)(E),j=(0,Q.useDeferredValue)(p),N;n[9]===j?N=n[10]:(N=j??[],n[9]=j,n[10]=N);let P=x(B(N)),F=P.length?`store-or-network`:`store-only`,L;n[11]!==A||n[12]!==F?(L={fetchPolicy:F,fetchKey:A},n[11]=A,n[12]=F,n[13]=L):L=n[13];let{container_registry_nodes:ee}=(0,ot.useLazyLoadQuery)(mt,{selectedFilter:ge([P.length?ge(k(P,e=>{let t=l===`id`?O(e):e;return l===`id`?`id == "${t}"`:`row_id == "${t}"`}),`|`):null,r],`&`),first:Math.max(P.length,1),skipSelected:P.length===0},L),te;n[14]===Symbol.for(`react.memo_cache_sentinel`)?(te={limit:10},n[14]=te):te=n[14];let R=S?`registry_name ilike "%${S}%"`:null,z;n[15]!==r||n[16]!==R?(z=ge([r,R]),n[15]=r,n[16]=R,n[17]=z):z=n[17];let V;n[18]===z?V=n[19]:(V={filter:z},n[18]=z,n[19]=V);let ae=v?`network-only`:`store-only`,H;n[20]!==A||n[21]!==ae?(H={fetchPolicy:ae,fetchKey:A},n[20]=A,n[21]=ae,n[22]=H):H=n[22];let U;n[23]===l?U=n[24]:(U={getTotal:_t,getItem:yt,getId:e=>e==null?void 0:e[l]},n[23]=l,n[24]=U);let{paginationData:W,result:oe,loadNext:G,isLoadingNext:K}=w(ht,te,V,H,U),se,q;n[25]===D?(se=n[26],q=n[27]):(se=()=>({refetch:()=>{T(()=>{D()})}}),q=[D,T],n[25]=D,n[26]=se,n[27]=q),(0,Q.useImperativeHandle)(a,se,q);let ce=bt,J;n[28]===l?J=n[29]:(J=e=>{if(e)return(l===`id`?e.id:e.row_id)??void 0},n[28]=l,n[29]=J);let Y=J,X;if(n[30]!==Y||n[31]!==W){let e;n[33]===Y?e=n[34]:(e=e=>{let t=Y(e);return t?{value:t,label:ce(e==null?void 0:e.registry_name,e==null?void 0:e.project)}:null},n[33]=Y,n[34]=e),X=x(k(W,e)),n[30]=Y,n[31]=W,n[32]=X}else X=n[32];let le=X,ue;bb0:{let e;n[35]!==Y||n[36]!==(ee==null?void 0:ee.edges)?(e=e=>{let t=ie(ee==null?void 0:ee.edges,t=>Y(t==null?void 0:t.node)===e);return{label:t!=null&&t.node?ce(t.node.registry_name,t.node.project):e,value:e}},n[35]=Y,n[36]=ee==null?void 0:ee.edges,n[37]=e):e=n[37];let t=k(P,e);if(u){ue=t;break bb0}ue=t[0]??null}let de=ue,Z;n[38]===d?Z=n[39]:(Z=d(`comp:BAIAdminContainerRegistrySelect.SelectContainerRegistry`),n[38]=d,n[39]=Z);let fe=i||!!g&&!v||p!==j||y!==S||C,pe=((t=oe.container_registry_nodes)==null?void 0:t.count)??void 0,me;n[40]!==u||n[41]!==m?(me=e=>{let t=k(x(B(e??[])),xt);m(u?t:t[0],void 0)},n[40]=u,n[41]=m,n[42]=me):me=n[42];let he;return n[43]!==K||n[44]!==de||n[45]!==G||n[46]!==u||n[47]!==le||n[48]!==y||n[49]!==o||n[50]!==_||n[51]!==Z||n[52]!==fe||n[53]!==pe||n[54]!==me?(he=(0,$.jsx)(ye,{placeholder:Z,...o,multiple:u,isLoading:fe,isLoadingNext:K,total:pe,options:le,value:de,onChange:me,searchValue:y,onSearch:b,onOpenChange:_,endReached:G}),n[43]=K,n[44]=de,n[45]=G,n[46]=u,n[47]=le,n[48]=y,n[49]=o,n[50]=_,n[51]=Z,n[52]=fe,n[53]=pe,n[54]=me,n[55]=he):he=n[55],he};function _t(e){var t;return((t=e.container_registry_nodes)==null?void 0:t.count)??void 0}function vt(e){return e==null?void 0:e.node}function yt(e){var t;return(t=e.container_registry_nodes)==null||(t=t.edges)==null?void 0:t.map(vt)}function bt(e,t){return t?`${e} - ${t}`:e??``}function xt(e){return e.value}var St=(function(){var e={defaultValue:null,kind:`LocalArgument`,name:`limit`},t={defaultValue:null,kind:`LocalArgument`,name:`selectedFilter`},n={defaultValue:null,kind:`LocalArgument`,name:`skipSelected`},r=[{condition:`skipSelected`,kind:`Condition`,passingValue:!1,selections:[{alias:null,args:[{kind:`Variable`,name:`filter`,variableName:`selectedFilter`},{kind:`Variable`,name:`limit`,variableName:`limit`}],concreteType:`UserV2Connection`,kind:`LinkedField`,name:`adminUsersV2`,plural:!1,selections:[{alias:null,args:null,concreteType:`UserV2Edge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`UserV2`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},{alias:null,args:null,concreteType:`UserV2BasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`email`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}]}];return{fragment:{argumentDefinitions:[e,t,n],kind:`Fragment`,metadata:null,name:`BAIAdminUserV2SelectValueQuery`,selections:r,type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[t,e,n],kind:`Operation`,name:`BAIAdminUserV2SelectValueQuery`,selections:r},params:{cacheID:`61cb5dc45fcae42e7aad0e471b20a661`,id:null,metadata:{},name:`BAIAdminUserV2SelectValueQuery`,operationKind:`query`,text:`query BAIAdminUserV2SelectValueQuery(
  $selectedFilter: UserV2Filter
  $limit: Int!
  $skipSelected: Boolean!
) {
  adminUsersV2(filter: $selectedFilter, limit: $limit) @skip(if: $skipSelected) {
    edges {
      node {
        id
        entityId
        basicInfo {
          email
        }
      }
    }
  }
}
`}}})();St.hash=`d22655746aecaf91c90c662fb52bffde`;var Ct=(function(){var e={defaultValue:null,kind:`LocalArgument`,name:`filter`},t={defaultValue:null,kind:`LocalArgument`,name:`limit`},n={defaultValue:null,kind:`LocalArgument`,name:`offset`},r={defaultValue:null,kind:`LocalArgument`,name:`orderBy`},i=[{alias:null,args:[{kind:`Variable`,name:`filter`,variableName:`filter`},{kind:`Variable`,name:`limit`,variableName:`limit`},{kind:`Variable`,name:`offset`,variableName:`offset`},{kind:`Variable`,name:`orderBy`,variableName:`orderBy`}],concreteType:`UserV2Connection`,kind:`LinkedField`,name:`adminUsersV2`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`count`,storageKey:null},{alias:null,args:null,concreteType:`UserV2Edge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`UserV2`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},{alias:null,args:null,concreteType:`UserV2BasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`username`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`email`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`fullName`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:[e,t,n,r],kind:`Fragment`,metadata:null,name:`BAIAdminUserV2SelectPaginatedQuery`,selections:i,type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[n,t,e,r],kind:`Operation`,name:`BAIAdminUserV2SelectPaginatedQuery`,selections:i},params:{cacheID:`d964e6db69be3ea4621776141153a22f`,id:null,metadata:{},name:`BAIAdminUserV2SelectPaginatedQuery`,operationKind:`query`,text:`query BAIAdminUserV2SelectPaginatedQuery(
  $offset: Int!
  $limit: Int!
  $filter: UserV2Filter
  $orderBy: [UserV2OrderBy!]
) {
  adminUsersV2(offset: $offset, limit: $limit, filter: $filter, orderBy: $orderBy) {
    count
    edges {
      node {
        id
        entityId
        basicInfo {
          username
          email
          fullName
        }
      }
    }
  }
}
`}}})();Ct.hash=`f75c9575eef21ebcd16c8f12a9b15dbe`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.

Sibling of `BAIUserSelect` on `adminUsersV2` (superadmin, managers >= 26.2.0):
same plain-key value contract, but the filter is a `UserV2Filter` object
rather than the query-filter minilang string.
*/
var wt=e=>{"use memo";var t;let n=(0,at.c)(50),r,i,a,o,s,c,l;n[0]===e?(r=n[1],i=n[2],a=n[3],o=n[4],s=n[5],c=n[6],l=n[7]):({filter:r,excludeInactive:s,valuePropName:c,multiple:l,isLoading:i,ref:a,...o}=e,n[0]=e,n[1]=r,n[2]=i,n[3]=a,n[4]=o,n[5]=s,n[6]=c,n[7]=l);let u=s!==void 0&&s,d=c===void 0?`email`:c,f=l!==void 0&&l,{t:p}=M(),m;n[8]===Symbol.for(`react.memo_cache_sentinel`)?(m={valuePropName:`value`,trigger:`onChange`},n[8]=m):m=n[8];let[h,g]=I(o,m),_;n[9]===Symbol.for(`react.memo_cache_sentinel`)?(_={valuePropName:`open`,trigger:`onOpenChange`,defaultValuePropName:`defaultOpen`},n[9]=_):_=n[9];let[v,y]=I(o,_),b=(0,Q.useDeferredValue)(v),[S,C]=(0,Q.useState)(``),T=re(S),[E,D]=(0,Q.useTransition)(),[O,A]=ne(),j=(0,Q.useDeferredValue)(O),N=R([u?{status:{equals:`ACTIVE`}}:null,r]),P=(0,Q.useDeferredValue)(h),F;n[10]===P?F=n[11]:(F=P??[],n[10]=P,n[11]=F);let L=x(B(F)),ee=d===`id`&&L.length>0,te=ee?`store-or-network`:`store-only`,z;n[12]!==j||n[13]!==te?(z={fetchPolicy:te,fetchKey:j},n[12]=j,n[13]=te,n[14]=z):z=n[14];let{adminUsersV2:ie}=(0,ot.useLazyLoadQuery)(St,{selectedFilter:ee?R([{uuid:{in:L}},N]):null,limit:Math.max(L.length,1),skipSelected:!ee},z),V;n[15]===Symbol.for(`react.memo_cache_sentinel`)?(V={limit:10},n[15]=V):V=n[15];let ae=b?`network-only`:`store-only`,H;n[16]!==j||n[17]!==ae?(H={fetchPolicy:ae,fetchKey:j},n[16]=j,n[17]=ae,n[18]=H):H=n[18];let U;n[19]===Symbol.for(`react.memo_cache_sentinel`)?(U={getTotal:Tt,getItem:Dt,getId:Ot},n[19]=U):U=n[19];let{paginationData:W,result:oe,loadNext:G,isLoadingNext:K}=w(Ct,V,{filter:R([N,T?{email:{iContains:T}}:null]),orderBy:[{field:`EMAIL`,direction:`ASC`}]},H,U),se,q;n[20]===A?(se=n[21],q=n[22]):(se=()=>({refetch:()=>{D(()=>{A()})}}),q=[A,D],n[20]=A,n[21]=se,n[22]=q),(0,Q.useImperativeHandle)(a,se,q);let ce;n[23]===d?ce=n[24]:(ce=e=>{var t;if(e)return d===`id`?e.entityId:((t=e.basicInfo)==null?void 0:t.email)??void 0},n[23]=d,n[24]=ce);let J=ce,Y;if(n[25]!==J||n[26]!==W){let e;n[28]===J?e=n[29]:(e=e=>{var t,n;let r=J(e);return r?{value:r,label:(e==null||(t=e.basicInfo)==null?void 0:t.email)??r,description:(e==null||(n=e.basicInfo)==null?void 0:n.fullName)??void 0}:null},n[28]=J,n[29]=e),Y=x(k(W,e)),n[25]=J,n[26]=W,n[27]=Y}else Y=n[27];let X=Y,le;bb0:{let e;n[30]===J?e=n[31]:(e=e=>{var t;let n=J(e==null?void 0:e.node);return n?[n,e==null||(t=e.node)==null||(t=t.basicInfo)==null?void 0:t.email]:null},n[30]=J,n[31]=e);let t=new Map(x(k(ie==null?void 0:ie.edges,e))),r=k(L,e=>({label:t.get(e)??e,value:e}));if(f){le=r;break bb0}le=r[0]??null}let ue=le,de;n[32]===p?de=n[33]:(de=p(`comp:BAIUserSelect.SelectUser`),n[32]=p,n[33]=de);let Z=i||h!==P||v!==b||S!==T||E,fe=((t=oe.adminUsersV2)==null?void 0:t.count)??void 0,pe;n[34]!==f||n[35]!==g?(pe=e=>{let t=x(B(e??[])),n=k(t,kt);g(f?n:n[0],f?t:t[0])},n[34]=f,n[35]=g,n[36]=pe):pe=n[36];let me;return n[37]!==K||n[38]!==ue||n[39]!==G||n[40]!==f||n[41]!==X||n[42]!==S||n[43]!==o||n[44]!==y||n[45]!==de||n[46]!==Z||n[47]!==fe||n[48]!==pe?(me=(0,$.jsx)(ye,{placeholder:de,...o,multiple:f,isLoading:Z,isLoadingNext:K,total:fe,options:X,value:ue,onChange:pe,searchValue:S,onSearch:C,onOpenChange:y,endReached:G}),n[37]=K,n[38]=ue,n[39]=G,n[40]=f,n[41]=X,n[42]=S,n[43]=o,n[44]=y,n[45]=de,n[46]=Z,n[47]=fe,n[48]=pe,n[49]=me):me=n[49],me};function Tt(e){var t;return((t=e.adminUsersV2)==null?void 0:t.count)??void 0}function Et(e){return e==null?void 0:e.node}function Dt(e){var t;return(t=e.adminUsersV2)==null||(t=t.edges)==null?void 0:t.map(Et)}function Ot(e){return e==null?void 0:e.id}function kt(e){return e.value}var At=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`filter`},{defaultValue:null,kind:`LocalArgument`,name:`limit`},{defaultValue:null,kind:`LocalArgument`,name:`skipSelected`}],t=[{condition:`skipSelected`,kind:`Condition`,passingValue:!1,selections:[{alias:null,args:[{kind:`Variable`,name:`filter`,variableName:`filter`},{kind:`Variable`,name:`limit`,variableName:`limit`}],concreteType:`KeyPairConnection`,kind:`LinkedField`,name:`adminKeypairsV2`,plural:!1,selections:[{alias:null,args:null,concreteType:`KeyPairV2Edge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`KeyPairV2`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`accessKey`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}]}];return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`BAIKeypairSelectValueQuery`,selections:t,type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`BAIKeypairSelectValueQuery`,selections:t},params:{cacheID:`cc2f71b3b5cbefaff83157663d4054d0`,id:null,metadata:{},name:`BAIKeypairSelectValueQuery`,operationKind:`query`,text:`query BAIKeypairSelectValueQuery(
  $filter: KeypairFilter
  $limit: Int!
  $skipSelected: Boolean!
) {
  adminKeypairsV2(filter: $filter, limit: $limit) @skip(if: $skipSelected) {
    edges {
      node {
        id
        accessKey
      }
    }
  }
}
`}}})();At.hash=`a28ac3a310ae9d17b4e6d3269a7dce33`;var jt=(function(){var e={defaultValue:null,kind:`LocalArgument`,name:`filter`},t={defaultValue:null,kind:`LocalArgument`,name:`limit`},n={defaultValue:null,kind:`LocalArgument`,name:`offset`},r=[{alias:null,args:[{kind:`Variable`,name:`filter`,variableName:`filter`},{kind:`Variable`,name:`limit`,variableName:`limit`},{kind:`Variable`,name:`offset`,variableName:`offset`},{kind:`Literal`,name:`orderBy`,value:[{direction:`DESC`,field:`CREATED_AT`}]}],concreteType:`KeyPairConnection`,kind:`LinkedField`,name:`adminKeypairsV2`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`count`,storageKey:null},{alias:null,args:null,concreteType:`KeyPairV2Edge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`KeyPairV2`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`accessKey`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`userId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`isActive`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:[e,t,n],kind:`Fragment`,metadata:null,name:`BAIKeypairSelectPaginatedQuery`,selections:r,type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[n,t,e],kind:`Operation`,name:`BAIKeypairSelectPaginatedQuery`,selections:r},params:{cacheID:`119a25ca3074b9d8ec00f49487199b38`,id:null,metadata:{},name:`BAIKeypairSelectPaginatedQuery`,operationKind:`query`,text:`query BAIKeypairSelectPaginatedQuery(
  $offset: Int!
  $limit: Int!
  $filter: KeypairFilter
) {
  adminKeypairsV2(offset: $offset, limit: $limit, filter: $filter, orderBy: [{field: CREATED_AT, direction: DESC}]) {
    count
    edges {
      node {
        id
        accessKey
        userId
        isActive
      }
    }
  }
}
`}}})();jt.hash=`87f1422a34ac905f697f1d36f2f0bc5b`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.

BAIKeypairSelect — ticket-27 Astryx sibling of `BAIKeypairSelect`,
built on `BAIComplexSelect` (ticket 26), following pattern A of the
recipe used across the Astryx migration (copy of `BAIUserSelect.tsx`,
the worked example).

FRONTIER RULE (MIGRATION-SPEC §0 "번역 프런티어" / 래퍼 정책): the antd
`BAIKeypairSelect` is NOT touched by this change. It keeps serving every
unmigrated call site until ticket 27 moves them. This file is the
Astryx-native sibling, and its OUTER value contract is deliberately the same
plain key (`string` / `string[]`) the antd wrapper exposes — labelInValue
lives strictly between this wrapper and `BAIComplexSelect`.

CLASS A (name-valued): the key is `access_key` (a display value in its own
right), matching the antd original.

PILOT-DECISIONs:
- P26-3 antd's `labelRender`/`optionRender` rendered the access key in
monospace (`<BAIText monospace>{label}</BAIText>`). `BAIComplexSelect`
requires `label` to be a plain string (it is the trigger text, the
accessible name and the live-region text), so the monospace styling is
dropped — the label prints as plain text. No information is lost, only
the font treatment.
- P26-7 antd's `notFoundContent={<Skeleton.Input/>}` first-load placeholder
is dropped (see `BAIComplexSelect` header, general policy).
*/
var Mt=e=>{"use memo";var t;let n=(0,at.c)(48),r,i,a,o,s;n[0]===e?(r=n[1],i=n[2],a=n[3],o=n[4],s=n[5]):({filter:r,multiple:s,isLoading:i,ref:a,...o}=e,n[0]=e,n[1]=r,n[2]=i,n[3]=a,n[4]=o,n[5]=s);let c=s!==void 0&&s,{t:l}=M(),u;n[6]===Symbol.for(`react.memo_cache_sentinel`)?(u={valuePropName:`value`,trigger:`onChange`},n[6]=u):u=n[6];let[d,f]=I(o,u),p;n[7]===Symbol.for(`react.memo_cache_sentinel`)?(p={valuePropName:`open`,trigger:`onOpenChange`,defaultValuePropName:`defaultOpen`},n[7]=p):p=n[7];let[m,h]=I(o,p),g=(0,Q.useDeferredValue)(m),[_,v]=(0,Q.useState)(``),y=re(_),[b,S]=(0,Q.useTransition)(),[C,T]=ne(),E=(0,Q.useDeferredValue)(C),D=(0,Q.useDeferredValue)(d),O;n[8]===D?O=n[9]:(O=D??[],n[8]=D,n[9]=O);let A=x(B(O)),j=A.length?`store-or-network`:`store-only`,N;n[10]!==E||n[11]!==j?(N={fetchPolicy:j,fetchKey:E},n[10]=E,n[11]=j,n[12]=N):N=n[12];let{adminKeypairsV2:P}=(0,ot.useLazyLoadQuery)(At,{filter:A.length?R([{accessKey:{in:A}},r]):null,limit:Math.max(A.length,1),skipSelected:A.length===0},N),F;n[13]===Symbol.for(`react.memo_cache_sentinel`)?(F={limit:10},n[13]=F):F=n[13];let L;n[14]!==y||n[15]!==r?(L=R([r,y?{accessKey:{iContains:y}}:null]),n[14]=y,n[15]=r,n[16]=L):L=n[16];let ee;n[17]===L?ee=n[18]:(ee={filter:L},n[17]=L,n[18]=ee);let te=g?`network-only`:`store-only`,z;n[19]!==E||n[20]!==te?(z={fetchPolicy:te,fetchKey:E},n[19]=E,n[20]=te,n[21]=z):z=n[21];let V;n[22]===Symbol.for(`react.memo_cache_sentinel`)?(V={getTotal:Nt,getItem:Pt,getId:Ft},n[22]=V):V=n[22];let{paginationData:ae,result:H,loadNext:U,isLoadingNext:W}=w(jt,F,ee,z,V),oe,G;n[23]===T?(oe=n[24],G=n[25]):(oe=()=>({refetch:()=>{S(()=>{T()})}}),G=[T,S],n[23]=T,n[24]=oe,n[25]=G),(0,Q.useImperativeHandle)(a,oe,G);let K;n[26]===ae?K=n[27]:(K=x(k(ae,It)),n[26]=ae,n[27]=K);let se=K,q;bb0:{let e;n[28]===(P==null?void 0:P.edges)?e=n[29]:(e=e=>{let t=ie(P==null?void 0:P.edges,t=>t.node.accessKey===e);return{label:(t==null?void 0:t.node.accessKey)??e,value:e}},n[28]=P==null?void 0:P.edges,n[29]=e);let t=k(A,e);if(c){q=t;break bb0}q=t[0]??null}let ce=q,J;n[30]===l?J=n[31]:(J=l(`comp:BAIKeypairSelect.SelectKeypair`),n[30]=l,n[31]=J);let Y=i||!!m&&!g||d!==D||_!==y||b,X=((t=H.adminKeypairsV2)==null?void 0:t.count)??void 0,le;n[32]!==c||n[33]!==f?(le=e=>{let t=k(x(B(e??[])),Lt);f(c?t:t[0],void 0)},n[32]=c,n[33]=f,n[34]=le):le=n[34];let ue;return n[35]!==W||n[36]!==ce||n[37]!==U||n[38]!==c||n[39]!==se||n[40]!==_||n[41]!==o||n[42]!==h||n[43]!==J||n[44]!==Y||n[45]!==X||n[46]!==le?(ue=(0,$.jsx)(ye,{placeholder:J,...o,multiple:c,isLoading:Y,isLoadingNext:W,total:X,options:se,value:ce,onChange:le,searchValue:_,onSearch:v,onOpenChange:h,endReached:U}),n[35]=W,n[36]=ce,n[37]=U,n[38]=c,n[39]=se,n[40]=_,n[41]=o,n[42]=h,n[43]=J,n[44]=Y,n[45]=X,n[46]=le,n[47]=ue):ue=n[47],ue};function Nt(e){var t;return((t=e.adminKeypairsV2)==null?void 0:t.count)??void 0}function Pt(e){var t;return k((t=e.adminKeypairsV2)==null?void 0:t.edges,`node`)}function Ft(e){return e==null?void 0:e.accessKey}function It(e){let t=e==null?void 0:e.accessKey;return t?{value:t,label:t}:null}function Lt(e){return e.value}var Rt=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`selectedFilter`},{defaultValue:null,kind:`LocalArgument`,name:`skipSelected`}],t=[{condition:`skipSelected`,kind:`Condition`,passingValue:!1,selections:[{alias:null,args:[{kind:`Variable`,name:`filter`,variableName:`selectedFilter`}],concreteType:`ModelDeploymentConnection`,kind:`LinkedField`,name:`adminDeployments`,plural:!1,selections:[{alias:null,args:null,concreteType:`ModelDeploymentEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`ModelDeployment`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},{alias:null,args:null,concreteType:`ModelDeploymentMetadata`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}]}];return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`BAIAdminModelServiceSelectValueQuery`,selections:t,type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`BAIAdminModelServiceSelectValueQuery`,selections:t},params:{cacheID:`bb6a81e1dbb976d0a3200cfa155c980c`,id:null,metadata:{},name:`BAIAdminModelServiceSelectValueQuery`,operationKind:`query`,text:`query BAIAdminModelServiceSelectValueQuery(
  $selectedFilter: DeploymentFilter
  $skipSelected: Boolean!
) {
  adminDeployments(filter: $selectedFilter) @skip(if: $skipSelected) {
    edges {
      node {
        id
        entityId
        metadata {
          name
        }
      }
    }
  }
}
`}}})();Rt.hash=`6056b42c1b27311be7c3481583edf8b3`;var zt=(function(){var e={defaultValue:null,kind:`LocalArgument`,name:`filter`},t={defaultValue:null,kind:`LocalArgument`,name:`limit`},n={defaultValue:null,kind:`LocalArgument`,name:`offset`},r=[{alias:null,args:[{kind:`Variable`,name:`filter`,variableName:`filter`},{kind:`Variable`,name:`limit`,variableName:`limit`},{kind:`Variable`,name:`offset`,variableName:`offset`}],concreteType:`ModelDeploymentConnection`,kind:`LinkedField`,name:`adminDeployments`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`count`,storageKey:null},{alias:null,args:null,concreteType:`ModelDeploymentEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`ModelDeployment`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},{alias:null,args:null,concreteType:`ModelDeploymentMetadata`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:[e,t,n],kind:`Fragment`,metadata:null,name:`BAIAdminModelServiceSelectPaginatedQuery`,selections:r,type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[n,t,e],kind:`Operation`,name:`BAIAdminModelServiceSelectPaginatedQuery`,selections:r},params:{cacheID:`b2fde337a41947d3425835add6f7b107`,id:null,metadata:{},name:`BAIAdminModelServiceSelectPaginatedQuery`,operationKind:`query`,text:`query BAIAdminModelServiceSelectPaginatedQuery(
  $offset: Int!
  $limit: Int!
  $filter: DeploymentFilter
) {
  adminDeployments(offset: $offset, limit: $limit, filter: $filter) {
    count
    edges {
      node {
        id
        entityId
        metadata {
          name
        }
      }
    }
  }
}
`}}})();zt.hash=`693138ba5bbab731fc1d3e75483037ed`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.

BAIAdminModelServiceSelect — ticket-27 Astryx sibling of
`BAIAdminModelServiceSelect`, built on `BAIComplexSelect` (ticket 26).

FRONTIER RULE: the antd `BAIAdminModelServiceSelect` is NOT touched by this
file and keeps serving every unmigrated call site until ticket 27 moves
them. The OUTER value contract stays the same plain key (`string` /
`string[]`, the deployment UUID) the antd wrapper exposes today —
`labelInValue` lives strictly between this wrapper and `BAIComplexSelect`.

CLASS: B (id-valued) — stored value is always the node's `entityId`.

PILOT-DECISIONs:
- `notFoundContent={<Skeleton.Input/>}` first-load placeholder dropped
(P26-7).
- This wrapper never used `optionRender`/`labelRender`.
*/
var Bt=e=>{"use memo";var t;let n=(0,at.c)(46),r,i,a,o;n[0]===e?(r=n[1],i=n[2],a=n[3],o=n[4]):({multiple:o,isLoading:r,ref:i,...a}=e,n[0]=e,n[1]=r,n[2]=i,n[3]=a,n[4]=o);let s=o!==void 0&&o,{t:c}=M(),l;n[5]===Symbol.for(`react.memo_cache_sentinel`)?(l={valuePropName:`value`,trigger:`onChange`},n[5]=l):l=n[5];let[u,d]=I(a,l),f;n[6]===Symbol.for(`react.memo_cache_sentinel`)?(f={valuePropName:`open`,trigger:`onOpenChange`,defaultValuePropName:`defaultOpen`},n[6]=f):f=n[6];let[p,m]=I(a,f),h=(0,Q.useDeferredValue)(p),[g,_]=(0,Q.useState)(``),v=re(g),[y,b]=(0,Q.useTransition)(),[S,C]=ne(),T=(0,Q.useDeferredValue)(S),E=(0,Q.useDeferredValue)(u),D;n[7]===E?D=n[8]:(D=E??[],n[7]=E,n[8]=D);let O=x(B(D)),A=O.length?`store-or-network`:`store-only`,j;n[9]!==T||n[10]!==A?(j={fetchPolicy:A,fetchKey:T},n[9]=T,n[10]=A,n[11]=j):j=n[11];let{adminDeployments:N}=(0,ot.useLazyLoadQuery)(Rt,{selectedFilter:{entityId:{in:O}},skipSelected:O.length===0},j),P;n[12]===Symbol.for(`react.memo_cache_sentinel`)?(P={limit:10},n[12]=P):P=n[12];let F;n[13]===v?F=n[14]:(F=v?{name:{contains:v}}:null,n[13]=v,n[14]=F);let L;n[15]===F?L=n[16]:(L={filter:F},n[15]=F,n[16]=L);let ee=h?`network-only`:`store-only`,te;n[17]!==T||n[18]!==ee?(te={fetchPolicy:ee,fetchKey:T},n[17]=T,n[18]=ee,n[19]=te):te=n[19];let R;n[20]===Symbol.for(`react.memo_cache_sentinel`)?(R={getTotal:Vt,getItem:Ut,getId:Wt},n[20]=R):R=n[20];let{paginationData:z,result:V,loadNext:ae,isLoadingNext:H}=w(zt,P,L,te,R),U,W;n[21]===C?(U=n[22],W=n[23]):(U=()=>({refetch:()=>{b(()=>{C()})}}),W=[C,b],n[21]=C,n[22]=U,n[23]=W),(0,Q.useImperativeHandle)(i,U,W);let oe;n[24]===z?oe=n[25]:(oe=x(k(z,Gt)),n[24]=z,n[25]=oe);let G=oe,K;bb0:{let e;n[26]===(N==null?void 0:N.edges)?e=n[27]:(e=e=>{var t,n;let r=(t=ie(N==null?void 0:N.edges,t=>{var n;return(t==null||(n=t.node)==null?void 0:n.entityId)===e}))==null?void 0:t.node;return{label:(r==null||(n=r.metadata)==null?void 0:n.name)??e,value:e}},n[26]=N==null?void 0:N.edges,n[27]=e);let t=k(O,e);if(s){K=t;break bb0}K=t[0]??null}let se=K,q;n[28]===c?q=n[29]:(q=c(`comp:BAIAdminModelServiceSelect.SelectModelService`),n[28]=c,n[29]=q);let ce=r||!!p&&!h||u!==E||g!==v||y,J=((t=V.adminDeployments)==null?void 0:t.count)??void 0,Y;n[30]!==s||n[31]!==d?(Y=e=>{let t=k(x(B(e??[])),Kt);d(s?t:t[0],void 0)},n[30]=s,n[31]=d,n[32]=Y):Y=n[32];let X;return n[33]!==H||n[34]!==se||n[35]!==ae||n[36]!==s||n[37]!==G||n[38]!==g||n[39]!==a||n[40]!==m||n[41]!==q||n[42]!==ce||n[43]!==J||n[44]!==Y?(X=(0,$.jsx)(ye,{placeholder:q,...a,multiple:s,isLoading:ce,isLoadingNext:H,total:J,options:G,value:se,onChange:Y,searchValue:g,onSearch:_,onOpenChange:m,endReached:ae}),n[33]=H,n[34]=se,n[35]=ae,n[36]=s,n[37]=G,n[38]=g,n[39]=a,n[40]=m,n[41]=q,n[42]=ce,n[43]=J,n[44]=Y,n[45]=X):X=n[45],X};function Vt(e){var t;return((t=e.adminDeployments)==null?void 0:t.count)??void 0}function Ht(e){return e==null?void 0:e.node}function Ut(e){var t;return(t=e.adminDeployments)==null||(t=t.edges)==null?void 0:t.map(Ht)}function Wt(e){return e==null?void 0:e.entityId}function Gt(e){var t;let n=e==null?void 0:e.entityId;return n?{value:n,label:(e==null||(t=e.metadata)==null?void 0:t.name)??n}:null}function Kt(e){return e.value}var qt=(function(){var e=[{alias:null,args:null,concreteType:`ScopeEntityCombination`,kind:`LinkedField`,name:`rbacScopeEntityCombinations`,plural:!0,selections:[{alias:null,args:null,kind:`ScalarField`,name:`scopeType`,storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:[],kind:`Fragment`,metadata:null,name:`RBACManagementPageScopeTypesQuery`,selections:e,type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[],kind:`Operation`,name:`RBACManagementPageScopeTypesQuery`,selections:e},params:{cacheID:`2f46f69d8487ad3ee27647361884d31e`,id:null,metadata:{},name:`RBACManagementPageScopeTypesQuery`,operationKind:`query`,text:`query RBACManagementPageScopeTypesQuery {
  rbacScopeEntityCombinations {
    scopeType
  }
}
`}}})();qt.hash=`5b4615a24047dcbda47822f035e117ce`;var Jt=(function(){var e={defaultValue:null,kind:`LocalArgument`,name:`filter`},t={defaultValue:null,kind:`LocalArgument`,name:`limit`},n={defaultValue:null,kind:`LocalArgument`,name:`offset`},r={defaultValue:null,kind:`LocalArgument`,name:`orderBy`},i=[{kind:`Variable`,name:`filter`,variableName:`filter`},{kind:`Variable`,name:`limit`,variableName:`limit`},{kind:`Variable`,name:`offset`,variableName:`offset`},{kind:`Variable`,name:`orderBy`,variableName:`orderBy`}],a={alias:null,args:null,kind:`ScalarField`,name:`count`,storageKey:null},o={alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},s={alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null},c=[s],l=[o];return{fragment:{argumentDefinitions:[e,t,n,r],kind:`Fragment`,metadata:null,name:`RBACManagementPageQuery`,selections:[{alias:null,args:i,concreteType:`RoleConnection`,kind:`LinkedField`,name:`adminRoles`,plural:!1,selections:[a,{alias:null,args:null,concreteType:`RoleEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`Role`,kind:`LinkedField`,name:`node`,plural:!1,selections:[o,{args:null,kind:`FragmentSpread`,name:`RoleNodesFragment`},{args:null,kind:`FragmentSpread`,name:`WebMCPRoleListToolsFragment`},{args:null,kind:`FragmentSpread`,name:`RoleDetailDrawerV2Fragment`}],storageKey:null}],storageKey:null}],storageKey:null}],type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[e,r,t,n],kind:`Operation`,name:`RBACManagementPageQuery`,selections:[{alias:null,args:i,concreteType:`RoleConnection`,kind:`LinkedField`,name:`adminRoles`,plural:!1,selections:[a,{alias:null,args:null,concreteType:`RoleEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`Role`,kind:`LinkedField`,name:`node`,plural:!1,selections:[o,{alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},s,{alias:null,args:null,kind:`ScalarField`,name:`description`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`source`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`status`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`autoAssign`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`createdAt`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`updatedAt`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`scopeType`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`scopeId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`rolePresetId`,storageKey:null},{alias:null,args:null,concreteType:`RolePreset`,kind:`LinkedField`,name:`rolePreset`,plural:!1,selections:[s,o],storageKey:null},{alias:null,args:null,concreteType:null,kind:`LinkedField`,name:`scope`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`__typename`,storageKey:null},{kind:`InlineFragment`,selections:[{alias:null,args:null,concreteType:`ProjectBasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:[{alias:`projectName`,args:null,kind:`ScalarField`,name:`name`,storageKey:null},s],storageKey:null}],type:`ProjectV2`,abstractKey:null},{kind:`InlineFragment`,selections:[{alias:null,args:null,concreteType:`DomainBasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:[{alias:`domainName`,args:null,kind:`ScalarField`,name:`name`,storageKey:null},s],storageKey:null}],type:`DomainV2`,abstractKey:null},{kind:`InlineFragment`,selections:[{alias:null,args:null,concreteType:`UserV2BasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:[{alias:`userEmail`,args:null,kind:`ScalarField`,name:`email`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`email`,storageKey:null}],storageKey:null}],type:`UserV2`,abstractKey:null},{kind:`InlineFragment`,selections:[{alias:null,args:null,concreteType:`VFolderMetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:c,storageKey:null}],type:`VFolder`,abstractKey:null},{kind:`InlineFragment`,selections:[{alias:null,args:null,concreteType:`SessionV2MetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[{alias:`sessionName`,args:null,kind:`ScalarField`,name:`name`,storageKey:null}],storageKey:null}],type:`SessionV2`,abstractKey:null},{kind:`InlineFragment`,selections:[{alias:null,args:null,concreteType:`ModelDeploymentMetadata`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:c,storageKey:null}],type:`ModelDeployment`,abstractKey:null},{kind:`InlineFragment`,selections:c,type:`ResourceGroup`,abstractKey:null},{kind:`InlineFragment`,selections:[{alias:null,args:null,kind:`ScalarField`,name:`registryName`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`project`,storageKey:null}],type:`ContainerRegistryV2`,abstractKey:null},{kind:`InlineFragment`,selections:l,type:`Node`,abstractKey:`__isNode`},{kind:`InlineFragment`,selections:l,type:`ArtifactRegistry`,abstractKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}]},params:{cacheID:`836c05667a83b2bbf4792fb12735e9f7`,id:null,metadata:{},name:`RBACManagementPageQuery`,operationKind:`query`,text:`query RBACManagementPageQuery(
  $filter: RoleFilter
  $orderBy: [RoleOrderBy!]
  $limit: Int
  $offset: Int
) {
  adminRoles(filter: $filter, orderBy: $orderBy, limit: $limit, offset: $offset) {
    count
    edges {
      node {
        id
        ...RoleNodesFragment
        ...WebMCPRoleListToolsFragment
        ...RoleDetailDrawerV2Fragment
      }
    }
  }
}

fragment RoleAssignmentTabFragment on Role {
  id
  entityId
  name
  source
  scopeType
  scopeId
}

fragment RoleDetailDrawerContentV2Fragment on Role {
  id
  entityId
  name
  description
  source
  status
  autoAssign
  createdAt
  updatedAt
  scopeType
  scopeId
  scope {
    __typename
    ... on DomainV2 {
      basicInfo {
        name
      }
    }
    ... on ProjectV2 {
      basicInfo {
        name
      }
    }
    ... on UserV2 {
      basicInfo {
        email
      }
    }
    ... on VFolder {
      metadata {
        name
      }
    }
    ... on SessionV2 {
      metadata {
        sessionName: name
      }
    }
    ... on ModelDeployment {
      metadata {
        name
      }
    }
    ... on ResourceGroup {
      name
    }
    ... on ContainerRegistryV2 {
      registryName
      project
    }
    ... on Node {
      __isNode: __typename
      id
    }
    ... on ArtifactRegistry {
      id
    }
  }
  rolePresetId
  ...RoleAssignmentTabFragment
  ...RolePermissionSummaryTableFragment
}

fragment RoleDetailDrawerV2Fragment on Role {
  source
  ...RoleDetailDrawerContentV2Fragment
  ...RoleFormModalFragment
  id
}

fragment RoleFormModalFragment on Role {
  id
  entityId
  name
  description
  autoAssign
}

fragment RoleNodesFragment on Role {
  id
  entityId
  name
  description
  source
  status
  autoAssign
  createdAt
  updatedAt
  scopeType
  scopeId
  rolePresetId
  rolePreset {
    name
    id
  }
  scope {
    __typename
    ... on ProjectV2 {
      basicInfo {
        projectName: name
      }
    }
    ... on DomainV2 {
      basicInfo {
        domainName: name
      }
    }
    ... on UserV2 {
      basicInfo {
        userEmail: email
      }
    }
    ... on VFolder {
      metadata {
        name
      }
    }
    ... on SessionV2 {
      metadata {
        sessionName: name
      }
    }
    ... on ModelDeployment {
      metadata {
        name
      }
    }
    ... on ResourceGroup {
      name
    }
    ... on ContainerRegistryV2 {
      registryName
      project
    }
    ... on Node {
      __isNode: __typename
      id
    }
    ... on ArtifactRegistry {
      id
    }
  }
}

fragment RolePermissionSummaryTableFragment on Role {
  id
  entityId
  source
  scopeType
}

fragment WebMCPRoleListToolsFragment on Role {
  id
  entityId
  name
  description
  source
  status
  autoAssign
  createdAt
  updatedAt
  scopeType
  scopeId
}
`}}})();Jt.hash=`8167ca05a07a38ae9010cdc5fd94404c`;var Yt=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`id`}],t=[{alias:null,args:[{kind:`Variable`,name:`id`,variableName:`id`}],concreteType:`DeleteRolePayload`,kind:`LinkedField`,name:`deleteRole`,plural:!1,selections:[{alias:null,args:null,concreteType:`Role`,kind:`LinkedField`,name:`role`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`status`,storageKey:null}],storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`RBACManagementPageDeactivateRoleMutation`,selections:t,type:`Mutation`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`RBACManagementPageDeactivateRoleMutation`,selections:t},params:{cacheID:`184839538311bd5547d7fa564a64d351`,id:null,metadata:{},name:`RBACManagementPageDeactivateRoleMutation`,operationKind:`mutation`,text:`mutation RBACManagementPageDeactivateRoleMutation(
  $id: UUID!
) {
  deleteRole(id: $id) {
    role {
      id
      status
    }
  }
}
`}}})();Yt.hash=`dd649cd15662a361893cbbc0aa025109`;var Xt=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`id`}],t=[{alias:null,args:[{kind:`Variable`,name:`id`,variableName:`id`}],concreteType:`RestoreRolePayload`,kind:`LinkedField`,name:`restoreRole`,plural:!1,selections:[{alias:null,args:null,concreteType:`Role`,kind:`LinkedField`,name:`role`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`status`,storageKey:null}],storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`RBACManagementPageActivateRoleMutation`,selections:t,type:`Mutation`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`RBACManagementPageActivateRoleMutation`,selections:t},params:{cacheID:`8563612d276a3780ec05bf25d908f39e`,id:null,metadata:{},name:`RBACManagementPageActivateRoleMutation`,operationKind:`mutation`,text:`mutation RBACManagementPageActivateRoleMutation(
  $id: UUID!
) {
  restoreRole(id: $id) {
    role {
      id
      status
    }
  }
}
`}}})();Xt.hash=`aa6c7a5ecd326f26b7aaa6dd38520b14`;var Zt=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`id`}],t=[{alias:null,args:[{kind:`Variable`,name:`id`,variableName:`id`}],concreteType:`PurgeRolePayload`,kind:`LinkedField`,name:`purgeRole`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`purgedId`,storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`RBACManagementPagePurgeRoleMutation`,selections:t,type:`Mutation`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`RBACManagementPagePurgeRoleMutation`,selections:t},params:{cacheID:`feb00ca7d5c319fd8b502834750c791b`,id:null,metadata:{},name:`RBACManagementPagePurgeRoleMutation`,operationKind:`mutation`,text:`mutation RBACManagementPagePurgeRoleMutation(
  $id: UUID!
) {
  purgeRole(id: $id) {
    purgedId
  }
}
`}}})();Zt.hash=`995e3846851bfb6fad3388c088fa6a04`;var Qt=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`id`}],t=[{kind:`Variable`,name:`id`,variableName:`id`}],n={alias:null,args:null,kind:`ScalarField`,name:`__typename`,storageKey:null},r={alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},i={alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null},a=[i],o=[r];return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`RoleDetailDrawerV2RefetchQuery`,selections:[{alias:null,args:t,concreteType:null,kind:`LinkedField`,name:`node`,plural:!1,selections:[{args:null,kind:`FragmentSpread`,name:`RoleDetailDrawerV2Fragment`}],storageKey:null}],type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`RoleDetailDrawerV2RefetchQuery`,selections:[{alias:null,args:t,concreteType:null,kind:`LinkedField`,name:`node`,plural:!1,selections:[n,r,{kind:`InlineFragment`,selections:[{alias:null,args:null,kind:`ScalarField`,name:`source`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},i,{alias:null,args:null,kind:`ScalarField`,name:`description`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`status`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`autoAssign`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`createdAt`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`updatedAt`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`scopeType`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`scopeId`,storageKey:null},{alias:null,args:null,concreteType:null,kind:`LinkedField`,name:`scope`,plural:!1,selections:[n,{kind:`InlineFragment`,selections:[{alias:null,args:null,concreteType:`DomainBasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:a,storageKey:null}],type:`DomainV2`,abstractKey:null},{kind:`InlineFragment`,selections:[{alias:null,args:null,concreteType:`ProjectBasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:a,storageKey:null}],type:`ProjectV2`,abstractKey:null},{kind:`InlineFragment`,selections:[{alias:null,args:null,concreteType:`UserV2BasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`email`,storageKey:null}],storageKey:null}],type:`UserV2`,abstractKey:null},{kind:`InlineFragment`,selections:[{alias:null,args:null,concreteType:`VFolderMetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:a,storageKey:null}],type:`VFolder`,abstractKey:null},{kind:`InlineFragment`,selections:[{alias:null,args:null,concreteType:`SessionV2MetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[{alias:`sessionName`,args:null,kind:`ScalarField`,name:`name`,storageKey:null}],storageKey:null}],type:`SessionV2`,abstractKey:null},{kind:`InlineFragment`,selections:[{alias:null,args:null,concreteType:`ModelDeploymentMetadata`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:a,storageKey:null}],type:`ModelDeployment`,abstractKey:null},{kind:`InlineFragment`,selections:a,type:`ResourceGroup`,abstractKey:null},{kind:`InlineFragment`,selections:[{alias:null,args:null,kind:`ScalarField`,name:`registryName`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`project`,storageKey:null}],type:`ContainerRegistryV2`,abstractKey:null},{kind:`InlineFragment`,selections:o,type:`Node`,abstractKey:`__isNode`},{kind:`InlineFragment`,selections:o,type:`ArtifactRegistry`,abstractKey:null}],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`rolePresetId`,storageKey:null}],type:`Role`,abstractKey:null}],storageKey:null}]},params:{cacheID:`1e0b62ce55795b8adc4bd09e0ca9d4af`,id:null,metadata:{},name:`RoleDetailDrawerV2RefetchQuery`,operationKind:`query`,text:`query RoleDetailDrawerV2RefetchQuery(
  $id: ID!
) {
  node(id: $id) {
    __typename
    ...RoleDetailDrawerV2Fragment
    id
  }
}

fragment RoleAssignmentTabFragment on Role {
  id
  entityId
  name
  source
  scopeType
  scopeId
}

fragment RoleDetailDrawerContentV2Fragment on Role {
  id
  entityId
  name
  description
  source
  status
  autoAssign
  createdAt
  updatedAt
  scopeType
  scopeId
  scope {
    __typename
    ... on DomainV2 {
      basicInfo {
        name
      }
    }
    ... on ProjectV2 {
      basicInfo {
        name
      }
    }
    ... on UserV2 {
      basicInfo {
        email
      }
    }
    ... on VFolder {
      metadata {
        name
      }
    }
    ... on SessionV2 {
      metadata {
        sessionName: name
      }
    }
    ... on ModelDeployment {
      metadata {
        name
      }
    }
    ... on ResourceGroup {
      name
    }
    ... on ContainerRegistryV2 {
      registryName
      project
    }
    ... on Node {
      __isNode: __typename
      id
    }
    ... on ArtifactRegistry {
      id
    }
  }
  rolePresetId
  ...RoleAssignmentTabFragment
  ...RolePermissionSummaryTableFragment
}

fragment RoleDetailDrawerV2Fragment on Role {
  source
  ...RoleDetailDrawerContentV2Fragment
  ...RoleFormModalFragment
  id
}

fragment RoleFormModalFragment on Role {
  id
  entityId
  name
  description
  autoAssign
}

fragment RolePermissionSummaryTableFragment on Role {
  id
  entityId
  source
  scopeType
}
`}}})();Qt.hash=`b9a311b9ce7e1a05459123018d943717`;var $t={argumentDefinitions:[],kind:`Fragment`,metadata:{refetch:{connection:null,fragmentPathInResult:[`node`],operation:Qt,identifierInfo:{identifierField:`id`,identifierQueryVariableName:`id`}}},name:`RoleDetailDrawerV2Fragment`,selections:[{alias:null,args:null,kind:`ScalarField`,name:`source`,storageKey:null},{args:null,kind:`FragmentSpread`,name:`RoleDetailDrawerContentV2Fragment`},{args:null,kind:`FragmentSpread`,name:`RoleFormModalFragment`},{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null}],type:`Role`,abstractKey:null};$t.hash=`b9a311b9ce7e1a05459123018d943717`;var en=(function(){var e={alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null},t=[e];return{argumentDefinitions:[],kind:`Fragment`,metadata:null,name:`RoleDetailDrawerContentV2Fragment`,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},e,{alias:null,args:null,kind:`ScalarField`,name:`description`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`source`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`status`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`autoAssign`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`createdAt`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`updatedAt`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`scopeType`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`scopeId`,storageKey:null},{alias:null,args:null,concreteType:null,kind:`LinkedField`,name:`scope`,plural:!1,selections:[{kind:`InlineFragment`,selections:[{alias:null,args:null,concreteType:`DomainBasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:t,storageKey:null}],type:`DomainV2`,abstractKey:null},{kind:`InlineFragment`,selections:[{alias:null,args:null,concreteType:`ProjectBasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:t,storageKey:null}],type:`ProjectV2`,abstractKey:null},{kind:`InlineFragment`,selections:[{alias:null,args:null,concreteType:`UserV2BasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`email`,storageKey:null}],storageKey:null}],type:`UserV2`,abstractKey:null},{kind:`InlineFragment`,selections:[{alias:null,args:null,concreteType:`VFolderMetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:t,storageKey:null}],type:`VFolder`,abstractKey:null},{kind:`InlineFragment`,selections:[{alias:null,args:null,concreteType:`SessionV2MetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[{alias:`sessionName`,args:null,kind:`ScalarField`,name:`name`,storageKey:null}],storageKey:null}],type:`SessionV2`,abstractKey:null},{kind:`InlineFragment`,selections:[{alias:null,args:null,concreteType:`ModelDeploymentMetadata`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:t,storageKey:null}],type:`ModelDeployment`,abstractKey:null},{kind:`InlineFragment`,selections:t,type:`ResourceGroup`,abstractKey:null},{kind:`InlineFragment`,selections:[{alias:null,args:null,kind:`ScalarField`,name:`registryName`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`project`,storageKey:null}],type:`ContainerRegistryV2`,abstractKey:null}],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`rolePresetId`,storageKey:null},{args:null,kind:`FragmentSpread`,name:`RoleAssignmentTabFragment`},{args:null,kind:`FragmentSpread`,name:`RolePermissionSummaryTableFragment`}],type:`Role`,abstractKey:null}})();en.hash=`c09b05518571bb06999e16016f24b3b0`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var tn=e=>{let t=e.scope;if(!t||!e.scopeType)return null;switch(e.scopeType.toUpperCase()){case`DOMAIN`:var n,r;return((n=t.basicInfo)==null?void 0:n.domainName)??((r=t.basicInfo)==null?void 0:r.name)??null;case`PROJECT`:var i,a;return((i=t.basicInfo)==null?void 0:i.projectName)??((a=t.basicInfo)==null?void 0:a.name)??null;case`USER`:var o,s;return((o=t.basicInfo)==null?void 0:o.email)??((s=t.basicInfo)==null?void 0:s.userEmail)??null;case`VFOLDER`:var c;return((c=t.metadata)==null?void 0:c.name)??null;case`SESSION`:var l,u;return((l=t.metadata)==null?void 0:l.sessionName)??((u=t.metadata)==null?void 0:u.name)??null;case`MODEL_DEPLOYMENT`:var d,f;return((d=t.metadata)==null?void 0:d.deploymentName)??((f=t.metadata)==null?void 0:f.name)??null;case`RESOURCE_GROUP`:return t.resourceGroupName??t.name??null;case`CONTAINER_REGISTRY`:return t.registryName?t.project?`${t.registryName} - ${t.project}`:t.registryName:null;default:return null}},nn={argumentDefinitions:[],kind:`Fragment`,metadata:null,name:`RoleAssignmentTabFragment`,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`source`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`scopeType`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`scopeId`,storageKey:null}],type:`Role`,abstractKey:null};nn.hash=`4ea15fa8598a9e61cd0da3a867c7d72f`;var rn=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`input`}],t=[{alias:null,args:[{kind:`Variable`,name:`input`,variableName:`input`}],concreteType:`BulkRevokeRolePayload`,kind:`LinkedField`,name:`partialBulkRevokeRoles`,plural:!1,selections:[{alias:null,args:null,concreteType:`RoleAssignment`,kind:`LinkedField`,name:`revoked`,plural:!0,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`BulkRevokeRoleError`,kind:`LinkedField`,name:`failed`,plural:!0,selections:[{alias:null,args:null,kind:`ScalarField`,name:`userId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`message`,storageKey:null}],storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`RoleAssignmentTabBulkRevokeMutation`,selections:t,type:`Mutation`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`RoleAssignmentTabBulkRevokeMutation`,selections:t},params:{cacheID:`80d8c27f318a9917224bd51a7dfab070`,id:null,metadata:{},name:`RoleAssignmentTabBulkRevokeMutation`,operationKind:`mutation`,text:`mutation RoleAssignmentTabBulkRevokeMutation(
  $input: BulkRevokeRoleInput!
) {
  partialBulkRevokeRoles(input: $input) {
    revoked {
      id
    }
    failed {
      userId
      message
    }
  }
}
`}}})();rn.hash=`014b843eb6fdc2deb8caa68bfd7b70c7`;var an=(function(){var e={defaultValue:null,kind:`LocalArgument`,name:`filter`},t={defaultValue:null,kind:`LocalArgument`,name:`limit`},n={defaultValue:null,kind:`LocalArgument`,name:`offset`},r={defaultValue:null,kind:`LocalArgument`,name:`orderBy`},i={alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},a=[{alias:null,args:[{kind:`Variable`,name:`filter`,variableName:`filter`},{kind:`Variable`,name:`limit`,variableName:`limit`},{kind:`Variable`,name:`offset`,variableName:`offset`},{kind:`Variable`,name:`orderBy`,variableName:`orderBy`}],concreteType:`RoleAssignmentConnection`,kind:`LinkedField`,name:`adminRoleAssignments`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`count`,storageKey:null},{alias:null,args:null,concreteType:`RoleAssignmentEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`RoleAssignment`,kind:`LinkedField`,name:`node`,plural:!1,selections:[i,{alias:null,args:null,kind:`ScalarField`,name:`userId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`grantedAt`,storageKey:null},{alias:null,args:null,concreteType:`UserV2`,kind:`LinkedField`,name:`user`,plural:!1,selections:[i,{alias:null,args:null,concreteType:`UserV2BasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`email`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`fullName`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:[e,t,n,r],kind:`Fragment`,metadata:null,name:`RoleAssignmentTabQuery`,selections:a,type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[e,r,t,n],kind:`Operation`,name:`RoleAssignmentTabQuery`,selections:a},params:{cacheID:`a9165df396132f314335c7e5de5321fb`,id:null,metadata:{},name:`RoleAssignmentTabQuery`,operationKind:`query`,text:`query RoleAssignmentTabQuery(
  $filter: RoleAssignmentFilter
  $orderBy: [RoleAssignmentOrderBy!]
  $limit: Int
  $offset: Int
) {
  adminRoleAssignments(filter: $filter, orderBy: $orderBy, limit: $limit, offset: $offset) {
    count
    edges {
      node {
        id
        userId
        grantedAt
        user {
          id
          basicInfo {
            email
            fullName
          }
        }
      }
    }
  }
}
`}}})();an.hash=`b0ba95fe44225651b4b1cdda196f6dcd`;var on=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`input`}],t={alias:null,args:null,kind:`ScalarField`,name:`userId`,storageKey:null},n=[{alias:null,args:[{kind:`Variable`,name:`input`,variableName:`input`}],concreteType:`BulkAssignRolePayload`,kind:`LinkedField`,name:`partialBulkAssignRoles`,plural:!1,selections:[{alias:null,args:null,concreteType:`RoleAssignment`,kind:`LinkedField`,name:`assigned`,plural:!0,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},t,{alias:null,args:null,kind:`ScalarField`,name:`grantedBy`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`grantedAt`,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`BulkAssignRoleError`,kind:`LinkedField`,name:`failed`,plural:!0,selections:[t,{alias:null,args:null,kind:`ScalarField`,name:`message`,storageKey:null}],storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`AssignRoleModalBulkAssignMutation`,selections:n,type:`Mutation`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`AssignRoleModalBulkAssignMutation`,selections:n},params:{cacheID:`396c28c9e72b4b47bcd73a5644af1eb9`,id:null,metadata:{},name:`AssignRoleModalBulkAssignMutation`,operationKind:`mutation`,text:`mutation AssignRoleModalBulkAssignMutation(
  $input: BulkAssignRoleInput!
) {
  partialBulkAssignRoles(input: $input) {
    assigned {
      id
      userId
      grantedBy
      grantedAt
    }
    failed {
      userId
      message
    }
  }
}
`}}})();on.hash=`cafb130273f47ea8035f1afb97fb8031`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var sn=e(Ae(),1),cn=3,ln=({roleId:e,projectId:t,onRequestClose:n,...r})=>{"use memo";let{t:i}=de(),{message:a}=ee.useApp(),{logger:o}=E(),s=(0,Q.useRef)(null),[c,l]=(0,Q.useState)([]),[u,d]=(0,Q.useState)(!1),[f,p]=(0,Q.useState)([]),[m,g]=(0,Q.useState)(!1),_=(0,Q.useRef)(new Map),v=h(on),b=e=>_.current.get(e)??e,x=e=>{let t=e.map(b),n=t.slice(0,cn).join(`, `),r=t.length-cn;a.info(i(`rbac.UsersAlreadyAssignedSkipped`,{count:t.length,names:r>0?`${n} +${r}`:n}))},S=e=>{var t,n;let r=e.map(e=>e.key);l(r),(t=s.current)==null||t.setFieldsValue({userIds:r}),(n=s.current)==null||n.setFields([{name:`userIds`,errors:[``]}]),a.error(i(`rbac.UserAssignmentsPartialFailureDescription`)),p(e)},C=async()=>{d(!0);try{let r=await v({input:{userIds:c,roleId:e,...t?{projectId:t}:{}}}),[s,l]=sn.default.partition(r.partialBulkAssignRoles.failed,Ee),u=!sn.default.isEmpty(r.partialBulkAssignRoles.assigned);if(sn.default.isEmpty(s)||x(s.map(e=>e.userId)),sn.default.isEmpty(l)){let e=!u&&!sn.default.isEmpty(s);e||a.success(i(`rbac.UsersAssigned`)),n(!e||m);return}u&&g(!0),l.forEach(e=>o.error(`Failed to assign user`,e.message)),S(l.map(e=>({key:e.userId,userLabel:b(e.userId),message:e.message})))}catch(e){o.error(`Failed to bulk assign role`,e),S(c.map(t=>({key:t,userLabel:b(t),message:nt(e)})))}finally{d(!1)}},w=[{key:`user`,title:i(`credential.UserID`),dataIndex:`userLabel`},{key:`message`,title:i(`rbac.ErrorMessage`),dataIndex:`message`}];return(0,$.jsxs)(y,{title:i(`rbac.AssignUser`),okText:i(`rbac.Assign`),maskClosable:!1,confirmLoading:u,cancelButtonProps:{disabled:u},closable:!u,keyboard:!u,onOk:()=>{var e;return(e=s.current)==null?void 0:e.validateFields().then(()=>C()).catch(e=>{o.debug(e)})},onCancel:()=>n(m),...r,children:[(0,$.jsx)(j,{ref:s,layout:`vertical`,children:(0,$.jsx)(Q.Suspense,{fallback:(0,$.jsx)(j.Item,{label:i(`credential.Users`),children:(0,$.jsx)(he,{mode:`multiple`,disabled:!0,loading:!0})}),children:(0,$.jsx)(j.Item,{name:`userIds`,label:i(`credential.Users`),rules:[{required:!0,message:i(`rbac.PleaseSelectUsers`)}],children:(0,$.jsx)(wt,{multiple:!0,valuePropName:`id`,label:i(`credential.Users`),isLabelHidden:!0,placeholder:i(`rbac.SelectUsers`),onChange:(e,t)=>{sn.default.castArray(t??[]).forEach(e=>{_.current.set(String(e.value),String(e.label??e.value))}),l(sn.default.castArray(e??[]))}})})})}),(0,$.jsx)(xe,{open:!sn.default.isEmpty(f),alertDescription:i(`rbac.UserAssignmentsPartialFailureDescription`),columns:w,dataSource:f,onRequestClose:()=>p([])})]})},un=e(q(),1),dn=e=>{"use memo";
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
let t=(0,at.c)(173),{roleNodeFrgmt:n}=e,{t:r}=de(),{token:i}=se(),{message:a}=ee.useApp(),{logger:o}=E(),[s,c]=(0,Q.useState)(!1),u;t[0]===Symbol.for(`react.memo_cache_sentinel`)?(u=[],t[0]=u):u=t[0];let[f,p]=(0,Q.useState)(u),[g,v]=(0,Q.useState)(null),y;t[1]===Symbol.for(`react.memo_cache_sentinel`)?(y=[],t[1]=y):y=t[1];let[b,S]=(0,Q.useState)(y),[C,w]=ne(),D;t[2]===Symbol.for(`react.memo_cache_sentinel`)?(D={current:1,pageSize:10,order:null,filter:null},t[2]=D):D=t[2];let[O,A]=(0,Q.useState)(D),j=(0,ot.useFragment)(nn,n),M=j.entityId,N;if(t[3]!==j.scopeId||t[4]!==j.scopeType){var F;N=((F=j.scopeType)==null?void 0:F.toUpperCase())===`PROJECT`?j.scopeId??void 0:void 0,t[3]=j.scopeId,t[4]=j.scopeType,t[5]=N}else N=t[5];let I=N,te;if(t[6]!==j.name||t[7]!==j.source||t[8]!==I){var R;te=j.source===`SYSTEM`&&!!I&&!!((R=j.name)!=null&&R.toLowerCase().includes(`admin`)),t[6]=j.name,t[7]=j.source,t[8]=I,t[9]=te}else te=t[9];let z=te,re=h(rn),ie=O.pageSize,B;t[10]===O.filter?B=t[11]:(B=O.filter??{},t[10]=O.filter,t[11]=B);let V;t[12]===M?V=t[13]:(V={equals:M},t[12]=M,t[13]=V);let ae;t[14]!==B||t[15]!==V?(ae={...B,roleId:V},t[14]=B,t[15]=V,t[16]=ae):ae=t[16];let H;t[17]===O.order?H=t[18]:(H=l(O.order),t[17]=O.order,t[18]=H);let U=O.current>1?(O.current-1)*ie:0,W;t[19]!==ie||t[20]!==U||t[21]!==ae||t[22]!==H?(W={filter:ae,orderBy:H,limit:ie,offset:U},t[19]=ie,t[20]=U,t[21]=ae,t[22]=H,t[23]=W):W=t[23];let oe=W,K=(0,Q.useDeferredValue)(oe),q=(0,Q.useDeferredValue)(C),ce=q===`first`?`store-and-network`:`network-only`,Y;t[24]!==q||t[25]!==ce?(Y={fetchKey:q,fetchPolicy:ce},t[24]=q,t[25]=ce,t[26]=Y):Y=t[26];let{adminRoleAssignments:X}=(0,ot.useLazyLoadQuery)(an,K,Y),ue;t[27]!==q||t[28]!==K||t[29]!==C||t[30]!==oe?(ue=!P(K,oe)||q!==C,t[27]=q,t[28]=K,t[29]=C,t[30]=oe,t[31]=ue):ue=t[31];let Z=ue,fe;t[32]===(X==null?void 0:X.edges)?fe=t[33]:(fe=x(k(X==null?void 0:X.edges,fn)),t[32]=X==null?void 0:X.edges,t[33]=fe);let pe=fe,me=(X==null?void 0:X.count)??0,he;t[34]===Symbol.for(`react.memo_cache_sentinel`)?(he=e=>{A(t=>({...t,filter:e??null,current:1}))},t[34]=he):he=t[34];let ge=he,ve;t[35]===w?ve=t[36]:(ve=()=>{w()},t[35]=w,t[36]=ve);let ye=ve,Ce;t[37]===pe?Ce=t[38]:(Ce=e=>{let t=e.map(e=>{let t=pe.find(t=>t.userId===e);return{userId:e,label:(t==null?void 0:t.email)||(t==null?void 0:t.fullName)||e}});v(t)},t[37]=pe,t[38]=Ce);let we=Ce,Te;t[39]===r?Te=t[40]:(Te=r(`credential.UserID`),t[39]=r,t[40]=Te);let Ee;t[41]===Te?Ee=t[42]:(Ee={key:`user`,title:Te,dataIndex:`userLabel`},t[41]=Te,t[42]=Ee);let Oe;t[43]===r?Oe=t[44]:(Oe=r(`rbac.ErrorMessage`),t[43]=r,t[44]=Oe);let ke;t[45]===Oe?ke=t[46]:(ke={key:`message`,title:Oe,dataIndex:`message`},t[45]=Oe,t[46]=ke);let Ae;t[47]!==Ee||t[48]!==ke?(Ae=[Ee,ke],t[47]=Ee,t[48]=ke,t[49]=Ae):Ae=t[49];let je=Ae,Me;t[50]!==z||t[51]!==r?(Me=z&&(0,$.jsx)(G,{role:`alert`,status:`warning`,title:r(`rbac.SystemRoleNoAssignments`)}),t[50]=z,t[51]=r,t[52]=Me):Me=t[52];let Ne;t[53]===r?Ne=t[54]:(Ne=r(`credential.UserID`),t[53]=r,t[54]=Ne);let Pe;t[55]===Ne?Pe=t[56]:(Pe={key:`email`,propertyLabel:Ne,type:`string`},t[55]=Ne,t[56]=Pe);let Ie;t[57]===r?Ie=t[58]:(Ie=r(`credential.FullName`),t[57]=r,t[58]=Ie);let Le;t[59]===Ie?Le=t[60]:(Le={key:`username`,propertyLabel:Ie,type:`string`},t[59]=Ie,t[60]=Le);let Re;t[61]!==Pe||t[62]!==Le?(Re=[Pe,Le],t[61]=Pe,t[62]=Le,t[63]=Re):Re=t[63];let Be=O.filter??void 0,Ve;t[64]!==Re||t[65]!==Be?(Ve=(0,$.jsx)(_e,{filterProperties:Re,value:Be,onChange:ge}),t[64]=Re,t[65]=Be,t[66]=Ve):Ve=t[66];let He;t[67]!==we||t[68]!==f||t[69]!==r||t[70]!==i?(He=f.length>0&&(0,$.jsxs)(_,{gap:`xs`,align:`center`,children:[(0,$.jsx)(De,{count:f.length,onClearSelection:()=>p([])}),(0,$.jsx)(d,{content:r(`rbac.RevokeUser`),children:(0,$.jsx)(m,{icon:(0,$.jsx)(le,{style:{color:i(`--color-error`)},size:`1em`}),onClick:()=>{we(f.map(String))}})})]}),t[67]=we,t[68]=f,t[69]=r,t[70]=i,t[71]=He):He=t[71];let Ue;t[72]===ye?Ue=t[73]:(Ue=()=>ye(),t[72]=ye,t[73]=Ue);let We;t[74]!==Z||t[75]!==Ue?(We=(0,$.jsx)(be,{loading:Z,value:``,onChange:Ue}),t[74]=Z,t[75]=Ue,t[76]=We):We=t[76];let Ge;t[77]!==z||t[78]!==r?(Ge=!z&&(0,$.jsx)(m,{type:`primary`,icon:(0,$.jsx)(J,{}),onClick:()=>c(!0),children:r(`rbac.AssignUser`)}),t[77]=z,t[78]=r,t[79]=Ge):Ge=t[79];let Ke;t[80]!==He||t[81]!==We||t[82]!==Ge?(Ke=(0,$.jsxs)(_,{gap:`xs`,children:[He,We,Ge]}),t[80]=He,t[81]=We,t[82]=Ge,t[83]=Ke):Ke=t[83];let qe;t[84]!==Ve||t[85]!==Ke?(qe=(0,$.jsxs)(_,{justify:`between`,align:`start`,gap:`sm`,wrap:`wrap`,children:[Ve,Ke]}),t[84]=Ve,t[85]=Ke,t[86]=qe):qe=t[86];let Je;t[87]===Symbol.for(`react.memo_cache_sentinel`)?(Je=(e,t)=>{A(n=>({...n,current:e,pageSize:t}))},t[87]=Je):Je=t[87];let Ye;t[88]!==O.current||t[89]!==O.pageSize||t[90]!==me?(Ye={pageSize:O.pageSize,current:O.current,total:me,onChange:Je},t[88]=O.current,t[89]=O.pageSize,t[90]=me,t[91]=Ye):Ye=t[91];let Xe;t[92]!==z||t[93]!==f?(Xe=z?void 0:{type:`checkbox`,selectedRowKeys:f,onChange:e=>p(e),getRowLabel:pn},t[92]=z,t[93]=f,t[94]=Xe):Xe=t[94];let Ze=O.order,Qe;t[95]===Symbol.for(`react.memo_cache_sentinel`)?(Qe=e=>{A(t=>({...t,order:e??null}))},t[95]=Qe):Qe=t[95];let $e;t[96]===r?$e=t[97]:($e=r(`credential.UserID`),t[96]=r,t[97]=$e);let et;t[98]!==we||t[99]!==z||t[100]!==r?(et=(e,t)=>(0,$.jsx)(ze,{title:t.email||`-`,showActions:`always`,actions:z?[]:[{key:`delete`,title:r(`rbac.RevokeUser`),icon:(0,$.jsx)(le,{size:`1em`}),type:`danger`,onClick:()=>we([t.userId])}]}),t[98]=we,t[99]=z,t[100]=r,t[101]=et):et=t[101];let tt;t[102]!==$e||t[103]!==et?(tt={key:`email`,dataIndex:`email`,title:$e,fixed:`left`,render:et,sorter:!0},t[102]=$e,t[103]=et,t[104]=tt):tt=t[104];let rt;t[105]===r?rt=t[106]:(rt=r(`credential.FullName`),t[105]=r,t[106]=rt);let it;t[107]===rt?it=t[108]:(it={key:`username`,dataIndex:`username`,title:rt,render:mn,sorter:!0},t[107]=rt,t[108]=it);let st;t[109]===r?st=t[110]:(st=r(`rbac.GrantedAt`),t[109]=r,t[110]=st);let ct;t[111]===st?ct=t[112]:(ct={key:`grantedAt`,dataIndex:`grantedAt`,title:st,render:hn,sorter:!0},t[111]=st,t[112]=ct);let lt;t[113]!==tt||t[114]!==it||t[115]!==ct?(lt=[tt,it,ct],t[113]=tt,t[114]=it,t[115]=ct,t[116]=lt):lt=t[116];let ut;t[117]!==pe||t[118]!==Z||t[119]!==O.order||t[120]!==Ye||t[121]!==Xe||t[122]!==lt?(ut=(0,$.jsx)(Fe,{rowKey:`userId`,dataSource:pe,loading:Z,size:`small`,pagination:Ye,rowSelection:Xe,order:Ze,onChangeOrder:Qe,columns:lt}),t[117]=pe,t[118]=Z,t[119]=O.order,t[120]=Ye,t[121]=Xe,t[122]=lt,t[123]=ut):ut=t[123];let dt;t[124]===ye?dt=t[125]:(dt=e=>{c(!1),e&&ye()},t[124]=ye,t[125]=dt);let ft;t[126]!==s||t[127]!==I||t[128]!==M||t[129]!==dt?(ft=(0,$.jsx)(T,{children:(0,$.jsx)(ln,{open:s,roleId:M,projectId:I,onRequestClose:dt})}),t[126]=s,t[127]=I,t[128]=M,t[129]=dt,t[130]=ft):ft=t[130];let pt=!!g,mt;t[131]===r?mt=t[132]:(mt=r(`rbac.RevokeUser`),t[131]=r,t[132]=mt);let ht;t[133]===r?ht=t[134]:(ht=r(`rbac.ConfirmRevokeWithName`),t[133]=r,t[134]=ht);let gt;t[135]===g?gt=t[136]:(gt=(g==null?void 0:g.map(gn))??[],t[135]=g,t[136]=gt);let _t;t[137]===r?_t=t[138]:(_t=r(`rbac.RevokeUser`),t[137]=r,t[138]=_t);let vt;t[139]!==ye||t[140]!==o||t[141]!==a||t[142]!==re||t[143]!==g||t[144]!==M||t[145]!==r?(vt=()=>{if(!g)return;let e=g,t=t=>{var n;return((n=e.find(e=>e.userId===t))==null?void 0:n.label)??t},n=e=>{p(e.map(_n)),a.error(r(`rbac.BulkRevokePartialFailure`,{count:e.length})),S(e)};return re({input:{userIds:e.map(vn),roleId:M}}).then(e=>{let{partialBulkRevokeRoles:i}=e,{revoked:s,failed:c}=i;v(null),L(s)||ye(),L(c)?(a.success(r(`rbac.UserRevoked`)),p([])):(c.forEach(e=>o.error(`Failed to revoke role`,e.message)),n(c.map(e=>({key:e.userId,userLabel:t(e.userId),message:e.message}))))}).catch(t=>{o.error(`Failed to bulk revoke role`,t),v(null),n(e.map(e=>{let{userId:n,label:r}=e;return{key:n,userLabel:r,message:nt(t)}}))})},t[139]=ye,t[140]=o,t[141]=a,t[142]=re,t[143]=g,t[144]=M,t[145]=r,t[146]=vt):vt=t[146];let yt;t[147]===Symbol.for(`react.memo_cache_sentinel`)?(yt=()=>v(null),t[147]=yt):yt=t[147];let bt;t[148]!==pt||t[149]!==mt||t[150]!==ht||t[151]!==gt||t[152]!==_t||t[153]!==vt?(bt=(0,$.jsx)(Se,{open:pt,title:mt,description:ht,items:gt,reversible:!0,okText:_t,onOk:vt,onCancel:yt}),t[148]=pt,t[149]=mt,t[150]=ht,t[151]=gt,t[152]=_t,t[153]=vt,t[154]=bt):bt=t[154];let xt;t[155]===b?xt=t[156]:(xt=L(b),t[155]=b,t[156]=xt);let St=!xt,Ct;t[157]!==b.length||t[158]!==r?(Ct=r(`rbac.BulkRevokePartialFailure`,{count:b.length}),t[157]=b.length,t[158]=r,t[159]=Ct):Ct=t[159];let wt;t[160]===Symbol.for(`react.memo_cache_sentinel`)?(wt=()=>S([]),t[160]=wt):wt=t[160];let Tt;t[161]!==b||t[162]!==je||t[163]!==St||t[164]!==Ct?(Tt=(0,$.jsx)(xe,{open:St,alertDescription:Ct,columns:je,dataSource:b,onRequestClose:wt}),t[161]=b,t[162]=je,t[163]=St,t[164]=Ct,t[165]=Tt):Tt=t[165];let Et;return t[166]!==Me||t[167]!==qe||t[168]!==ut||t[169]!==ft||t[170]!==bt||t[171]!==Tt?(Et=(0,$.jsxs)(_,{align:`stretch`,direction:`column`,gap:`sm`,children:[Me,qe,ut,ft,bt,Tt]}),t[166]=Me,t[167]=qe,t[168]=ut,t[169]=ft,t[170]=bt,t[171]=Tt,t[172]=Et):Et=t[172],Et};function fn(e){var t,n;return e!=null&&e.node?{userId:e.node.userId,email:(t=e.node.user)==null||(t=t.basicInfo)==null?void 0:t.email,fullName:(n=e.node.user)==null||(n=n.basicInfo)==null?void 0:n.fullName,grantedAt:e.node.grantedAt}:null}function pn(e){return e.email??e.userId}function mn(e,t){return t.fullName||`-`}function hn(e,t){return t.grantedAt?(0,un.default)(t.grantedAt).format(`YYYY-MM-DD HH:mm`):`-`}function gn(e){let{userId:t,label:n}=e;return{key:t,label:n}}function _n(e){return e.key}function vn(e){return e.userId}var yn={argumentDefinitions:[],kind:`Fragment`,metadata:null,name:`RolePermissionSummaryTableFragment`,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`source`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`scopeType`,storageKey:null}],type:`Role`,abstractKey:null};yn.hash=`2e57a393be624854bb12947fd7f58937`;var bn=(function(){var e={defaultValue:null,kind:`LocalArgument`,name:`permissionLimit`},t={defaultValue:null,kind:`LocalArgument`,name:`roleId`},n=[{kind:`Variable`,name:`id`,variableName:`roleId`}],r={alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},i={alias:null,args:[{kind:`Variable`,name:`limit`,variableName:`permissionLimit`}],concreteType:`PermissionConnection`,kind:`LinkedField`,name:`permissions`,plural:!1,selections:[{alias:null,args:null,concreteType:`PermissionEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`Permission`,kind:`LinkedField`,name:`node`,plural:!1,selections:[r,{alias:null,args:null,kind:`ScalarField`,name:`fieldId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`entityType`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`permission`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null};return{fragment:{argumentDefinitions:[e,t],kind:`Fragment`,metadata:null,name:`RolePermissionSummaryTableQuery`,selections:[{alias:null,args:n,concreteType:`Role`,kind:`LinkedField`,name:`adminRole`,plural:!1,selections:[i],storageKey:null}],type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[t,e],kind:`Operation`,name:`RolePermissionSummaryTableQuery`,selections:[{alias:null,args:n,concreteType:`Role`,kind:`LinkedField`,name:`adminRole`,plural:!1,selections:[i,r],storageKey:null}]},params:{cacheID:`24039a21eed2e566ddd4d7cf29d9cc94`,id:null,metadata:{},name:`RolePermissionSummaryTableQuery`,operationKind:`query`,text:`query RolePermissionSummaryTableQuery(
  $roleId: UUID!
  $permissionLimit: Int
) {
  adminRole(id: $roleId) {
    permissions(limit: $permissionLimit) {
      edges {
        node {
          id
          fieldId
          entityType
          permission
        }
      }
    }
    id
  }
}
`}}})();bn.hash=`f267a26ad9a741257ca459399fb516bb`;var xn=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`input`}],t={alias:null,args:null,kind:`ScalarField`,name:`entityType`,storageKey:null},n={alias:null,args:null,kind:`ScalarField`,name:`permission`,storageKey:null},r=[{alias:null,args:[{kind:`Variable`,name:`input`,variableName:`input`}],concreteType:`BulkAddRolePermissionsPayload`,kind:`LinkedField`,name:`partialBulkAddRolePermissions`,plural:!1,selections:[{alias:null,args:null,concreteType:`Permission`,kind:`LinkedField`,name:`items`,plural:!0,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},t,n],storageKey:null},{alias:null,args:null,concreteType:`BulkAddRolePermissionFailureInfo`,kind:`LinkedField`,name:`failed`,plural:!0,selections:[t,n,{alias:null,args:null,kind:`ScalarField`,name:`message`,storageKey:null}],storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`RolePermissionSummaryTableGrantMutation`,selections:r,type:`Mutation`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`RolePermissionSummaryTableGrantMutation`,selections:r},params:{cacheID:`eab852e9d6b4cf64e53f881c95e333b9`,id:null,metadata:{},name:`RolePermissionSummaryTableGrantMutation`,operationKind:`mutation`,text:`mutation RolePermissionSummaryTableGrantMutation(
  $input: BulkAddRolePermissionsInput!
) {
  partialBulkAddRolePermissions(input: $input) {
    items {
      id
      entityType
      permission
    }
    failed {
      entityType
      permission
      message
    }
  }
}
`}}})();xn.hash=`22bed8ec78360d9be6870557ddb70ee5`;var Sn=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`input`}],t=[{alias:null,args:[{kind:`Variable`,name:`input`,variableName:`input`}],concreteType:`BulkRemoveRolePermissionsPayload`,kind:`LinkedField`,name:`partialBulkRemoveRolePermissions`,plural:!1,selections:[{alias:null,args:null,concreteType:`Permission`,kind:`LinkedField`,name:`items`,plural:!0,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`BulkRemoveRolePermissionFailureInfo`,kind:`LinkedField`,name:`failed`,plural:!0,selections:[{alias:null,args:null,kind:`ScalarField`,name:`permissionId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`message`,storageKey:null}],storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`RolePermissionSummaryTableRevokeMutation`,selections:t,type:`Mutation`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`RolePermissionSummaryTableRevokeMutation`,selections:t},params:{cacheID:`3639e447a8ceecae4d0244806b249496`,id:null,metadata:{},name:`RolePermissionSummaryTableRevokeMutation`,operationKind:`mutation`,text:`mutation RolePermissionSummaryTableRevokeMutation(
  $input: BulkRemoveRolePermissionsInput!
) {
  partialBulkRemoveRolePermissions(input: $input) {
    items {
      id
    }
    failed {
      permissionId
      message
    }
  }
}
`}}})();Sn.hash=`4d7645cdf3a49fba65cf1d6a3c9d586c`;var Cn=(function(){var e=[{alias:null,args:null,concreteType:`ScopeEntityOperationCombination`,kind:`LinkedField`,name:`rbacPermissionMatrix`,plural:!0,selections:[{alias:null,args:null,kind:`ScalarField`,name:`scopeType`,storageKey:null},{alias:null,args:null,concreteType:`EntityActionInfo`,kind:`LinkedField`,name:`entities`,plural:!0,selections:[{alias:null,args:null,kind:`ScalarField`,name:`entityType`,storageKey:null},{alias:null,args:null,concreteType:`OperationInfo`,kind:`LinkedField`,name:`actions`,plural:!0,selections:[{alias:null,args:null,kind:`ScalarField`,name:`requiredPermission`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:[],kind:`Fragment`,metadata:null,name:`RBACPermissionGridMatrixQuery`,selections:e,type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[],kind:`Operation`,name:`RBACPermissionGridMatrixQuery`,selections:e},params:{cacheID:`9580a47725b444ee510329cd965e57b4`,id:null,metadata:{},name:`RBACPermissionGridMatrixQuery`,operationKind:`query`,text:`query RBACPermissionGridMatrixQuery {
  rbacPermissionMatrix {
    scopeType
    entities {
      entityType
      actions {
        requiredPermission
      }
    }
  }
}
`}}})();Cn.hash=`cb11ce8cccf14a2e04880fbe3b1f9a71`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var wn=[`CREATE`,`READ`,`UPDATE`,`SOFT_DELETE`,`HARD_DELETE`],Tn=300,En=[{key:`read`,titleKey:`rbac.PermissionGroupRead`,bits:[`READ`],width:100},{key:`write`,titleKey:`rbac.PermissionGroupWrite`,bits:[`CREATE`,`UPDATE`,`SOFT_DELETE`,`HARD_DELETE`]}],Dn=e=>{"use memo";var t;let n=(0,at.c)(75),{scopeType:r,toolbarStart:i,grants:a,grantsVersion:o,loading:s,fetchKey:c,readOnly:l,onRefresh:u,onSave:f}=e,{t:p}=de(),{message:h}=ee.useApp(),g,y;n[0]===Symbol.for(`react.memo_cache_sentinel`)?(g={},y={fetchPolicy:`store-and-network`},n[0]=g,n[1]=y):(g=n[0],y=n[1]);let{rbacPermissionMatrix:b}=(0,ot.useLazyLoadQuery)(Cn,g,y),x=new Map;a.forEach(e=>{let t=x.get(e.entityType);t||(t=new Map,x.set(e.entityType,t)),t.set(e.permission,e.id)});let S;n[2]===p?S=n[3]:(S=e=>p(Ye(e),{defaultValue:e}),n[2]=p,n[3]=S);let C=S,w;n[4]===p?w=n[5]:(w=e=>p(`rbac.operations.${e}`,{defaultValue:e}),n[4]=p,n[5]=w);let T=w,E=(((t=(b??[]).find(e=>e.scopeType.toUpperCase()===r.toUpperCase()))==null?void 0:t.entities)??[]).filter(On).map(e=>({entityType:e.entityType,grantable:new Set(e.actions.map(kn)),granted:x.get(e.entityType)??new Map})),D;n[6]===Symbol.for(`react.memo_cache_sentinel`)?(D={},n[6]=D):D=n[6];let O;n[7]===o?O=n[8]:(O={version:o,draft:D},n[7]=o,n[8]=O);let[k,A]=(0,Q.useState)(O),j;n[9]===Symbol.for(`react.memo_cache_sentinel`)?(j=[],n[9]=j):j=n[9];let[M,P]=(0,Q.useState)(j),F=k.draft;k.version!==o&&(F={},Object.entries(k.draft).forEach(e=>{let[t,n]=e,r=x.get(t),i=Object.fromEntries(Object.entries(n).filter(e=>{let[t,n]=e;return n!==((r==null?void 0:r.has(t))??!1)}));Object.keys(i).length>0&&(F[t]=i)}),A({version:o,draft:F}));let I=(e,t)=>{var n;return((n=F[e.entityType])==null?void 0:n[t])??e.granted.has(t)},L;n[10]===Symbol.for(`react.memo_cache_sentinel`)?(L=(e,t,n)=>A(r=>({...r,draft:{...r.draft,[e.entityType]:{...r.draft[e.entityType],[t]:n}}})),n[10]=L):L=n[10];let te=L,R=E.flatMap(e=>wn.filter(t=>e.grantable.has(t)&&I(e,t)!==e.granted.has(t)).map(t=>({row:e,bit:t,isRevoke:e.granted.has(t)}))),z=new Set(R.map(An)),ne=async()=>{let e;try{e=await f({toGrant:R.filter(jn).map(Mn),toRevoke:R.filter(Nn).map(Pn)})}catch(e){let t=e;u(),h.error(nt(t));return}P(e),u(),e.length===0?h.success(p(`rbac.PermissionsSaved`)):h.error(p(`rbac.PermissionChangesFailed`,{count:e.length}))},re;n[11]===P?re=n[12]:(re=()=>{A(Fn),P([])},n[11]=P,n[12]=re);let ie=re,[B,ae]=(0,Q.useState)(``),H;n[13]===Symbol.for(`react.memo_cache_sentinel`)?(H={wait:200},n[13]=H):H=n[13];let{run:U}=v(ae,H),G=B.trim().toLowerCase(),se=G?E.filter(e=>e.entityType.toLowerCase().includes(G)||C(e.entityType).toLowerCase().includes(G)):E,q=(e,t)=>{let n=e.grantable.has(t),r=(0,$.jsxs)(_,{gap:`xxs`,align:`center`,wrap:`nowrap`,children:[(0,$.jsx)(Te,{label:T(t),isLabelHidden:!0,size:`sm`,checked:I(e,t),disabled:!n,onChange:n=>te(e,t,n)}),(0,$.jsx)(V,{color:n?void 0:`disabled`,children:T(t)})]},t);return n?r:(0,$.jsx)(d,{content:p(`rbac.PermissionNotEditable`),children:r},t)},ce=En.map(e=>({key:e.key,title:p(e.titleKey),width:e.width,render:(t,n)=>{if(l){let t=e.bits.filter(e=>n.granted.has(e));return t.length>0?(0,$.jsx)(_,{gap:`xxs`,align:`center`,wrap:`wrap`,children:t.map(e=>(0,$.jsx)(me,{color:`default`,label:T(e)},e))}):`-`}return(0,$.jsx)(_,{gap:`md`,align:`center`,wrap:`nowrap`,children:e.bits.map(e=>q(n,e))})}})),J;n[14]===C?J=n[15]:(J=(e,t)=>(0,$.jsx)(V,{children:C(t.entityType)}),n[14]=C,n[15]=J);let Y=[{key:`entityType`,title:p(`rbac.PermissionType`),width:Tn,render:J},...ce];if(E.length===0){let e;n[16]===p?e=n[17]:(e=p(`rbac.NoPermissionsToDisplay`),n[16]=p,n[17]=e);let t;return n[18]===e?t=n[19]:(t=(0,$.jsx)(K,{title:e}),n[18]=e,n[19]=t),t}let X;n[20]===p?X=n[21]:(X=p(`rbac.FilterByPermissionType`),n[20]=p,n[21]=X);let le;n[22]===p?le=n[23]:(le=p(`rbac.FilterByPermissionType`),n[22]=p,n[23]=le);let ue;n[24]===U?ue=n[25]:(ue=e=>U(e),n[24]=U,n[25]=ue);let Z;n[26]!==B||n[27]!==X||n[28]!==le||n[29]!==ue?(Z=(0,$.jsx)(N,{"aria-label":X,defaultValue:B,hasClear:!0,startIcon:W,placeholder:le,onChange:ue,width:260}),n[26]=B,n[27]=X,n[28]=le,n[29]=ue,n[30]=Z):Z=n[30];let fe;n[31]!==Z||n[32]!==i?(fe=(0,$.jsxs)(_,{gap:`sm`,align:`center`,wrap:`wrap`,children:[i,Z]}),n[31]=Z,n[32]=i,n[33]=fe):fe=n[33];let pe;n[34]!==c||n[35]!==s||n[36]!==u?(pe=(0,$.jsx)(be,{value:c,onChange:u,loading:s}),n[34]=c,n[35]=s,n[36]=u,n[37]=pe):pe=n[37];let he;n[38]!==fe||n[39]!==pe?(he=(0,$.jsxs)(_,{justify:`between`,align:`center`,gap:`sm`,wrap:`wrap`,children:[fe,pe]}),n[38]=fe,n[39]=pe,n[40]=he):he=n[40];let ge=M.length>0,_e;n[41]===p?_e=n[42]:(_e=p(`rbac.PermissionsPartialFailureDescription`),n[41]=p,n[42]=_e);let ve;n[43]===p?ve=n[44]:(ve=p(`rbac.PermissionType`),n[43]=p,n[44]=ve);let ye;n[45]===C?ye=n[46]:(ye=(e,t)=>C(t.entityType),n[45]=C,n[46]=ye);let Se;n[47]!==ve||n[48]!==ye?(Se={key:`entityType`,title:ve,dataIndex:`entityType`,render:ye},n[47]=ve,n[48]=ye,n[49]=Se):Se=n[49];let Ce;n[50]===p?Ce=n[51]:(Ce=p(`rbac.Permissions`),n[50]=p,n[51]=Ce);let we;n[52]===T?we=n[53]:(we=(e,t)=>T(t.bit),n[52]=T,n[53]=we);let Ee;n[54]!==Ce||n[55]!==we?(Ee={key:`bit`,title:Ce,dataIndex:`bit`,render:we},n[54]=Ce,n[55]=we,n[56]=Ee):Ee=n[56];let De;n[57]===p?De=n[58]:(De=p(`rbac.ErrorMessage`),n[57]=p,n[58]=De);let Oe;n[59]===De?Oe=n[60]:(Oe={key:`message`,title:De,dataIndex:`message`},n[59]=De,n[60]=Oe);let ke;n[61]!==Se||n[62]!==Ee||n[63]!==Oe?(ke=[Se,Ee,Oe],n[61]=Se,n[62]=Ee,n[63]=Oe,n[64]=ke):ke=n[64];let Ae;n[65]===M?Ae=n[66]:(Ae=M.map(In),n[65]=M,n[66]=Ae);let je;n[67]===P?je=n[68]:(je=()=>P([]),n[67]=P,n[68]=je);let Me;return n[69]!==ge||n[70]!==_e||n[71]!==ke||n[72]!==Ae||n[73]!==je?(Me=(0,$.jsx)(xe,{open:ge,alertDescription:_e,columns:ke,dataSource:Ae,onRequestClose:je}),n[69]=ge,n[70]=_e,n[71]=ke,n[72]=Ae,n[73]=je,n[74]=Me):Me=n[74],(0,$.jsxs)(_,{direction:`column`,align:`stretch`,gap:`sm`,children:[he,(0,$.jsx)(Fe,{rowKey:`entityType`,columns:Y,dataSource:se,pagination:!1,size:`small`,loading:s,onRow:e=>({className:z.has(e.entityType)?`rbac-permission-grid__row--changed`:void 0})}),!l&&R.length>0&&(0,$.jsx)(_,{className:`rbac-permission-grid__save-bar`,direction:`column`,align:`stretch`,gap:`sm`,style:{position:`sticky`,bottom:`var(--spacing-6)`,padding:`var(--spacing-3) var(--spacing-4)`},children:(0,$.jsxs)(_,{justify:`between`,align:`center`,gap:`md`,wrap:`wrap`,children:[(0,$.jsx)(V,{children:p(`rbac.UnsavedPermissionChanges`,{count:R.length})}),(0,$.jsxs)(_,{gap:`xs`,align:`center`,children:[(0,$.jsx)(oe,{label:p(`button.Cancel`),onClick:ie}),(0,$.jsx)(m,{type:`primary`,action:ne,children:p(`button.Save`)})]})]})}),Me]})};function On(e){return e.actions.length>0}function kn(e){return e.requiredPermission}function An(e){return e.row.entityType}function jn(e){return!e.isRevoke}function Mn(e){let{row:t,bit:n}=e;return{entityType:t.entityType,bit:n}}function Nn(e){return e.isRevoke}function Pn(e){let{row:t,bit:n}=e;return{entityType:t.entityType,bit:n,id:t.granted.get(n)}}function Fn(e){return{...e,draft:{}}}function In(e){return{...e,key:`${e.entityType}-${e.bit}`}}
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var Ln=500,Rn=e=>{"use memo";var t;let n=(0,at.c)(33),{roleNodeFrgmt:r,scopeName:i,scopeId:a}=e,{t:o}=de(),{logger:s}=E(),c=(0,ot.useFragment)(yn,r),l=c.entityId,u=c.scopeType??``,[d,f]=ne(),p=(0,Q.useDeferredValue)(d),m;n[0]===l?m=n[1]:(m={roleId:l,permissionLimit:Ln},n[0]=l,n[1]=m);let g=p===`first`?`store-and-network`:`network-only`,v;n[2]!==p||n[3]!==g?(v={fetchKey:p,fetchPolicy:g},n[2]=p,n[3]=g,n[4]=v):v=n[4];let y=(0,ot.useLazyLoadQuery)(bn,m,v),b=h(xn),C=h(Sn),w;if(n[5]!==((t=y.adminRole)==null||(t=t.permissions)==null?void 0:t.edges)){var T,D;w=x((((T=y.adminRole)==null||(T=T.permissions)==null?void 0:T.edges)??[]).map(zn)).map(Bn),n[5]=(D=y.adminRole)==null||(D=D.permissions)==null?void 0:D.edges,n[6]=w}else w=n[6];let O=w,k;n[7]!==b||n[8]!==s||n[9]!==C||n[10]!==l?(k=async e=>{let{toGrant:t,toRevoke:n}=e,[r,i]=await Promise.allSettled([t.length>0?b({input:{permissions:t.map(e=>{let{entityType:t,bit:n}=e;return{roleId:l,entityType:t,permission:n}})}}):Promise.resolve(null),n.length>0?C({input:{permissionIds:n.map(Vn)}}):Promise.resolve(null)]),a=[];if(r.status===`fulfilled`){var o;(o=r.value)==null||o.partialBulkAddRolePermissions.failed.forEach(e=>{s.error(`Failed to grant permission`,e.message),a.push({entityType:e.entityType??``,bit:e.permission??``,message:e.message})})}else s.error(`Failed to grant permissions`,r.reason),t.forEach(e=>{let{entityType:t,bit:n}=e;return a.push({entityType:t,bit:n,message:nt(r.reason)})});if(i.status===`fulfilled`){var c;let e=new Map((((c=i.value)==null?void 0:c.partialBulkRemoveRolePermissions.failed)??[]).map(Hn));n.forEach(t=>{let{entityType:n,bit:r,id:i}=t,o=e.get(i);o!==void 0&&(s.error(`Failed to revoke permission`,o),a.push({entityType:n,bit:r,message:o}))})}else s.error(`Failed to revoke permissions`,i.reason),n.forEach(e=>{let{entityType:t,bit:n}=e;return a.push({entityType:t,bit:n,message:nt(i.reason)})});return a},n[7]=b,n[8]=s,n[9]=C,n[10]=l,n[11]=k):k=n[11];let A=k,j;n[12]!==a||n[13]!==i?(j=i?(0,$.jsx)(S,{strong:!0,children:i}):(0,$.jsx)(ve,{uuid:a,style:{maxWidth:160}}),n[12]=a,n[13]=i,n[14]=j):j=n[14];let M;n[15]!==u||n[16]!==o?(M=o(Ye(u),{defaultValue:u}),n[15]=u,n[16]=o,n[17]=M):M=n[17];let N;n[18]===M?N=n[19]:(N=(0,$.jsx)(me,{color:`blue`,label:M}),n[18]=M,n[19]=N);let P;n[20]!==j||n[21]!==N?(P=(0,$.jsxs)(_,{gap:`xs`,align:`center`,children:[j,N]}),n[20]=j,n[21]=N,n[22]=P):P=n[22];let F=p!==d,I=c.source===`SYSTEM`,L;return n[23]!==p||n[24]!==d||n[25]!==O||n[26]!==A||n[27]!==u||n[28]!==F||n[29]!==I||n[30]!==P||n[31]!==f?(L=(0,$.jsx)(Dn,{scopeType:u,toolbarStart:P,grants:O,grantsVersion:p,loading:F,fetchKey:d,readOnly:I,onRefresh:f,onSave:A}),n[23]=p,n[24]=d,n[25]=O,n[26]=A,n[27]=u,n[28]=F,n[29]=I,n[30]=P,n[31]=f,n[32]=L):L=n[32],L};function zn(e){return e==null?void 0:e.node}function Bn(e){return{id:e.fieldId,entityType:e.entityType,permission:e.permission}}function Vn(e){let{id:t}=e;return t}function Hn(e){return[String(e.permissionId),e.message]}
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var Un=e=>{"use memo";let t=(0,at.c)(153),{roleNodeFrgmt:n}=e,{t:r}=de(),{md:i}=p(),[a,o]=(0,Q.useState)(`permissions`),s=A(`role`),c=(0,ot.useFragment)(en,n),l;t[0]===c?l=t[1]:(l=tn(c),t[0]=c,t[1]=l);let u=l,d,m,h,v,y,x,w,T,E,O,k,j;if(t[2]!==a||t[3]!==s||t[4]!==i||t[5]!==c.autoAssign||t[6]!==c.createdAt||t[7]!==c.description||t[8]!==c.entityId||t[9]!==c.name||t[10]!==c.rolePresetId||t[11]!==c.scopeId||t[12]!==c.scopeType||t[13]!==c.source||t[14]!==c.status||t[15]!==c.updatedAt||t[16]!==u||t[17]!==r){var M;let e=(M=c.name)==null||(M=M.match(/.*(admin|member)/i))==null||(M=M[1])==null?void 0:M.toLowerCase(),n=c.rolePresetId?{id:{equals:c.rolePresetId}}:{...c.scopeType&&{scopeType:{equals:c.scopeType.toLowerCase()}},...e&&{name:{iContains:e}}};m=_,O=`column`,k=`lg`,j=`stretch`;let l;t[30]===c.name?l=t[31]:(l=(0,$.jsx)(S,{strong:!0,copyable:!0,size:`2xl`,children:c.name}),t[30]=c.name,t[31]=l);let p;t[32]===c.description?p=t[33]:(p=c.description?(0,$.jsx)(S,{type:`secondary`,children:c.description}):null,t[32]=c.description,t[33]=p),t[34]!==l||t[35]!==p?(h=(0,$.jsxs)(_,{direction:`column`,align:`start`,gap:`xxs`,children:[l,p]}),t[34]=l,t[35]=p,t[36]=h):h=t[36];let g=i?2:1,A;t[37]===r?A=t[38]:(A=r(`rbac.Source`),t[37]=r,t[38]=A);let N=c.source??void 0,P;t[39]===N?P=t[40]:(P=b(`role`,N),t[39]=N,t[40]=P);let F;t[41]!==c.source||t[42]!==r?(F=c.source===`SYSTEM`?r(`rbac.System`):r(`rbac.Custom`),t[41]=c.source,t[42]=r,t[43]=F):F=t[43];let I;t[44]!==P||t[45]!==F?(I=(0,$.jsx)(me,{color:P,label:F}),t[44]=P,t[45]=F,t[46]=I):I=t[46];let L;t[47]!==A||t[48]!==I?(L=(0,$.jsx)(Z,{label:A,children:I}),t[47]=A,t[48]=I,t[49]=L):L=t[49];let ee;t[50]===r?ee=t[51]:(ee=r(`rbac.Status`),t[50]=r,t[51]=ee);let te=c.status??void 0,R;t[52]===te?R=t[53]:(R=b(`role`,te),t[52]=te,t[53]=R);let ne;t[54]!==c.status||t[55]!==r?(ne=c.status===`ACTIVE`?r(`rbac.Active`):r(`rbac.Inactive`),t[54]=c.status,t[55]=r,t[56]=ne):ne=t[56];let re;t[57]!==R||t[58]!==ne?(re=(0,$.jsx)(me,{color:R,label:ne}),t[57]=R,t[58]=ne,t[59]=re):re=t[59];let ie;t[60]!==ee||t[61]!==re?(ie=(0,$.jsx)(Z,{label:ee,children:re}),t[60]=ee,t[61]=re,t[62]=ie):ie=t[62];let B;t[63]===r?B=t[64]:(B=r(`rbac.ScopeTypeAndId`),t[63]=r,t[64]=B);let V;t[65]!==c.scopeId||t[66]!==c.scopeType||t[67]!==u||t[68]!==r?(V=c.scopeType?(0,$.jsx)(ke,{values:[{label:r(Ye(c.scopeType),{defaultValue:c.scopeType}),color:`blue`},u?{label:u,color:`default`}:{label:c.scopeId??`-`,color:`default`,copyable:!!c.scopeId}]}):`-`,t[65]=c.scopeId,t[66]=c.scopeType,t[67]=u,t[68]=r,t[69]=V):V=t[69];let H;t[70]!==B||t[71]!==V?(H=(0,$.jsx)(Z,{label:B,children:V}),t[70]=B,t[71]=V,t[72]=H):H=t[72];let W;t[73]===r?W=t[74]:(W=r(`rbac.AutoAssign`),t[73]=r,t[74]=W);let oe=c.autoAssign?`green`:`default`,G;t[75]===oe?G=t[76]:(G=f(oe),t[75]=oe,t[76]=G);let K;t[77]!==c.autoAssign||t[78]!==r?(K=c.autoAssign?r(`general.Active`):r(`general.Inactive`),t[77]=c.autoAssign,t[78]=r,t[79]=K):K=t[79];let se;t[80]!==G||t[81]!==K?(se=(0,$.jsx)(me,{color:G,label:K}),t[80]=G,t[81]=K,t[82]=se):se=t[82];let q;t[83]!==W||t[84]!==se?(q=(0,$.jsx)(Z,{label:W,children:se}),t[83]=W,t[84]=se,t[85]=q):q=t[85];let ce;t[86]===r?ce=t[87]:(ce=r(`general.CreatedAt`),t[86]=r,t[87]=ce);let J;t[88]===c.createdAt?J=t[89]:(J=c.createdAt?(0,un.default)(c.createdAt).format(`YYYY-MM-DD HH:mm:ss`):`-`,t[88]=c.createdAt,t[89]=J);let Y;t[90]!==ce||t[91]!==J?(Y=(0,$.jsx)(Z,{label:ce,children:J}),t[90]=ce,t[91]=J,t[92]=Y):Y=t[92];let X;t[93]===r?X=t[94]:(X=r(`general.UpdatedAt`),t[93]=r,t[94]=X);let le;t[95]===c.updatedAt?le=t[96]:(le=c.updatedAt?(0,un.default)(c.updatedAt).format(`YYYY-MM-DD HH:mm:ss`):`-`,t[95]=c.updatedAt,t[96]=le);let ue;t[97]!==X||t[98]!==le?(ue=(0,$.jsx)(Z,{label:X,children:le}),t[97]=X,t[98]=le,t[99]=ue):ue=t[99];let de;t[100]!==s||t[101]!==c.entityId||t[102]!==c.name||t[103]!==r?(de=s&&(0,$.jsx)(Z,{label:r(`entityLabel.Labels`),children:(0,$.jsx)(He,{entityType:`role`,entityId:c.entityId,name:c.name??void 0})}),t[100]=s,t[101]=c.entityId,t[102]=c.name,t[103]=r,t[104]=de):de=t[104],t[105]!==g||t[106]!==L||t[107]!==ie||t[108]!==H||t[109]!==q||t[110]!==Y||t[111]!==ue||t[112]!==de?(v=(0,$.jsx)(z,{children:(0,$.jsxs)(fe,{columns:g,children:[L,ie,H,q,Y,ue,de]})}),t[105]=g,t[106]=L,t[107]=ie,t[108]=H,t[109]=q,t[110]=Y,t[111]=ue,t[112]=de,t[113]=v):v=t[113],d=_,y=`column`,x=`sm`,w=`stretch`;let pe;t[114]===r?pe=t[115]:(pe=r(`rbac.Permissions`),t[114]=r,t[115]=pe);let he;t[116]===pe?he=t[117]:(he=(0,$.jsx)(ae,{value:`permissions`,label:pe}),t[116]=pe,t[117]=he);let ge;t[118]===r?ge=t[119]:(ge=r(`rbac.RoleAssignments`),t[118]=r,t[119]=ge);let _e;t[120]===ge?_e=t[121]:(_e=(0,$.jsx)(ae,{value:`assignments`,label:ge}),t[120]=ge,t[121]=_e),t[122]!==a||t[123]!==he||t[124]!==_e?(T=(0,$.jsxs)(U,{hasDivider:!0,value:a,onChange:o,children:[he,_e]}),t[122]=a,t[123]=he,t[124]=_e,t[125]=T):T=t[125],E=a===`permissions`&&c.source===`SYSTEM`&&(0,$.jsx)(D,{type:`warning`,showIcon:!0,title:r(`rbac.SystemRolePermissionReadOnly`),action:(0,$.jsx)(C,{style:{fontSize:`var(--text-body-size)`,marginTop:`var(--spacing-1)`},to:`/admin/rbac?${new URLSearchParams({tab:`presets`,...!sn.default.isEmpty(n)&&{filter:JSON.stringify(n)}}).toString()}`,children:r(`rbac.ViewPresets`)})}),t[2]=a,t[3]=s,t[4]=i,t[5]=c.autoAssign,t[6]=c.createdAt,t[7]=c.description,t[8]=c.entityId,t[9]=c.name,t[10]=c.rolePresetId,t[11]=c.scopeId,t[12]=c.scopeType,t[13]=c.source,t[14]=c.status,t[15]=c.updatedAt,t[16]=u,t[17]=r,t[18]=d,t[19]=m,t[20]=h,t[21]=v,t[22]=y,t[23]=x,t[24]=w,t[25]=T,t[26]=E,t[27]=O,t[28]=k,t[29]=j}else d=t[18],m=t[19],h=t[20],v=t[21],y=t[22],x=t[23],w=t[24],T=t[25],E=t[26],O=t[27],k=t[28],j=t[29];let N;t[126]===Symbol.for(`react.memo_cache_sentinel`)?(N=(0,$.jsx)(g,{}),t[126]=N):N=t[126];let P;t[127]!==a||t[128]!==c||t[129]!==u?(P=a===`permissions`&&(0,$.jsx)(Rn,{roleNodeFrgmt:c,scopeName:u,scopeId:c.scopeId??``}),t[127]=a,t[128]=c,t[129]=u,t[130]=P):P=t[130];let F;t[131]!==a||t[132]!==c?(F=a===`assignments`&&(0,$.jsx)(dn,{roleNodeFrgmt:c}),t[131]=a,t[132]=c,t[133]=F):F=t[133];let I;t[134]!==P||t[135]!==F?(I=(0,$.jsxs)(Q.Suspense,{fallback:N,children:[P,F]}),t[134]=P,t[135]=F,t[136]=I):I=t[136];let L;t[137]!==d||t[138]!==I||t[139]!==y||t[140]!==x||t[141]!==w||t[142]!==T||t[143]!==E?(L=(0,$.jsxs)(d,{direction:y,gap:x,align:w,children:[T,E,I]}),t[137]=d,t[138]=I,t[139]=y,t[140]=x,t[141]=w,t[142]=T,t[143]=E,t[144]=L):L=t[144];let ee;return t[145]!==m||t[146]!==h||t[147]!==v||t[148]!==L||t[149]!==O||t[150]!==k||t[151]!==j?(ee=(0,$.jsxs)(m,{direction:O,gap:k,align:j,children:[h,v,L]}),t[145]=m,t[146]=h,t[147]=v,t[148]=L,t[149]=O,t[150]=k,t[151]=j,t[152]=ee):ee=t[152],ee},Wn=(function(){var e=[{kind:`Literal`,name:`first`,value:10}];return{fragment:{argumentDefinitions:[],kind:`Fragment`,metadata:null,name:`RoleFormModalResourceGroupQuery`,selections:[{args:null,kind:`FragmentSpread`,name:`BAIAdminResourceGroupSelect_resourceGroupsFragment`}],type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[],kind:`Operation`,name:`RoleFormModalResourceGroupQuery`,selections:[{alias:null,args:e,concreteType:`ResourceGroupConnection`,kind:`LinkedField`,name:`adminResourceGroups`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`count`,storageKey:null},{alias:null,args:null,concreteType:`ResourceGroupEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`ResourceGroup`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`__typename`,storageKey:null}],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`cursor`,storageKey:null}],storageKey:null},{alias:null,args:null,concreteType:`PageInfo`,kind:`LinkedField`,name:`pageInfo`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`endCursor`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`hasNextPage`,storageKey:null}],storageKey:null}],storageKey:`adminResourceGroups(first:10)`},{alias:null,args:e,filters:[`filter`],handle:`connection`,key:`BAIAdminResourceGroupSelect_adminResourceGroups`,kind:`LinkedHandle`,name:`adminResourceGroups`}]},params:{cacheID:`0e22023e9b74f8165a8c19ef7068433c`,id:null,metadata:{},name:`RoleFormModalResourceGroupQuery`,operationKind:`query`,text:`query RoleFormModalResourceGroupQuery {
  ...BAIAdminResourceGroupSelect_resourceGroupsFragment
}

fragment BAIAdminResourceGroupSelect_resourceGroupsFragment on Query {
  adminResourceGroups(first: 10) {
    count
    edges {
      node {
        id
        name
        __typename
      }
      cursor
    }
    pageInfo {
      endCursor
      hasNextPage
    }
  }
}
`}}})();Wn.hash=`524e2d7de23d79454b9bba980717fc7b`;var Gn=(function(){var e=[{alias:null,args:null,concreteType:`ScopeEntityOperationCombination`,kind:`LinkedField`,name:`rbacPermissionMatrix`,plural:!0,selections:[{alias:null,args:null,kind:`ScalarField`,name:`scopeType`,storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:[],kind:`Fragment`,metadata:null,name:`RoleFormModalPermissionMatrixQuery`,selections:e,type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[],kind:`Operation`,name:`RoleFormModalPermissionMatrixQuery`,selections:e},params:{cacheID:`3e49acf208c65d7a49ee93149e0d5f79`,id:null,metadata:{},name:`RoleFormModalPermissionMatrixQuery`,operationKind:`query`,text:`query RoleFormModalPermissionMatrixQuery {
  rbacPermissionMatrix {
    scopeType
  }
}
`}}})();Gn.hash=`b33c3c63cd1cb02e180b5ffe68024ae1`;var Kn={argumentDefinitions:[],kind:`Fragment`,metadata:null,name:`RoleFormModalFragment`,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`description`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`autoAssign`,storageKey:null}],type:`Role`,abstractKey:null};Kn.hash=`c2f32d0793d1b22ecd6ec265d877b5e8`;var qn=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`input`}],t=[{alias:null,args:[{kind:`Variable`,name:`input`,variableName:`input`}],concreteType:`Role`,kind:`LinkedField`,name:`adminCreateRole`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`description`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`source`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`status`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`autoAssign`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`createdAt`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`updatedAt`,storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`RoleFormModalCreateMutation`,selections:t,type:`Mutation`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`RoleFormModalCreateMutation`,selections:t},params:{cacheID:`84f42f3304d32d5014f199055fef1bf8`,id:null,metadata:{},name:`RoleFormModalCreateMutation`,operationKind:`mutation`,text:`mutation RoleFormModalCreateMutation(
  $input: CreateRoleInput!
) {
  adminCreateRole(input: $input) {
    id
    name
    description
    source
    status
    autoAssign
    createdAt
    updatedAt
  }
}
`}}})();qn.hash=`bc5c0da936725137a3a6ac2990723ae8`;var Jn=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`id`},{defaultValue:null,kind:`LocalArgument`,name:`input`}],t=[{alias:null,args:[{kind:`Variable`,name:`id`,variableName:`id`},{kind:`Variable`,name:`input`,variableName:`input`}],concreteType:`Role`,kind:`LinkedField`,name:`updateRole`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`description`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`autoAssign`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`updatedAt`,storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`RoleFormModalUpdateMutation`,selections:t,type:`Mutation`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`RoleFormModalUpdateMutation`,selections:t},params:{cacheID:`7f84e5487ae0e8ed66968136320bddbe`,id:null,metadata:{},name:`RoleFormModalUpdateMutation`,operationKind:`mutation`,text:`mutation RoleFormModalUpdateMutation(
  $id: UUID!
  $input: UpdateRoleInput!
) {
  updateRole(id: $id, input: $input) {
    id
    name
    description
    autoAssign
    updatedAt
  }
}
`}}})();Jn.hash=`c99699a92de5bb5ef733b0c5637e7f4e`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var Yn=[`DOMAIN`,`PROJECT`,`USER`,`VFOLDER`,`RESOURCE_GROUP`,`SESSION`,`MODEL_DEPLOYMENT`,`CONTAINER_REGISTRY`,`STORAGE_HOST`,`KEYPAIR`,`KEYPAIR_RESOURCE_POLICY`,`PROJECT_RESOURCE_POLICY`],Xn=e=>{"use memo";let t=(0,at.c)(5),n,r;t[0]===Symbol.for(`react.memo_cache_sentinel`)?(n={},r={fetchPolicy:`store-and-network`},t[0]=n,t[1]=r):(n=t[0],r=t[1]);let i=(0,ot.useLazyLoadQuery)(Wn,n,r),a;return t[2]!==e||t[3]!==i?(a=(0,$.jsx)(Ue,{queryRef:i,...e}),t[2]=e,t[3]=i,t[4]=a):a=t[4],a},Zn=e=>(e==null?void 0:e.toUpperCase())===`DOMAIN`,Qn=e=>{"use memo";let t=(0,at.c)(83),n,r;t[0]===e?(n=t[1],r=t[2]):({scopeType:n,...r}=e,t[0]=e,t[1]=n,t[2]=r);let{t:i}=de(),a=n==null?void 0:n.toUpperCase(),{id:o}=u(),s;t[3]===i?s=t[4]:(s=i(`rbac.ScopeId`),t[3]=i,t[4]=s);let c;t[5]!==r||t[6]!==s?(c={...r,label:s,isLabelHidden:!0},t[5]=r,t[6]=s,t[7]=c):c=t[7];let l=c,d;t[8]===i?d=t[9]:(d=i(`rbac.ScopeId`),t[8]=i,t[9]=d);let f;t[10]===Symbol.for(`react.memo_cache_sentinel`)?(f=[],t[10]=f):f=t[10];let p;t[11]!==r.placeholder||t[12]!==d?(p=(0,$.jsx)(he,{showSearch:!1,"aria-label":d,placeholder:r.placeholder,loading:!0,disabled:!0,options:f}),t[11]=r.placeholder,t[12]=d,t[13]=p):p=t[13];let m=p;if(a===`PROJECT`){let e;t[14]===l?e=t[15]:(e=(0,$.jsx)(Ge,{...l}),t[14]=l,t[15]=e);let n;return t[16]!==m||t[17]!==e?(n=(0,$.jsx)(Q.Suspense,{fallback:m,children:e}),t[16]=m,t[17]=e,t[18]=n):n=t[18],n}if(a===`USER`){let e;t[19]===l?e=t[20]:(e=(0,$.jsx)(wt,{valuePropName:`id`,...l}),t[19]=l,t[20]=e);let n;return t[21]!==m||t[22]!==e?(n=(0,$.jsx)(Q.Suspense,{fallback:m,children:e}),t[21]=m,t[22]=e,t[23]=n):n=t[23],n}if(a===`VFOLDER`){let e;t[24]===o?e=t[25]:(e={domain:[{value:o}]},t[24]=o,t[25]=e);let n;t[26]!==l||t[27]!==e?(n=(0,$.jsx)(We,{...l,scope:e}),t[26]=l,t[27]=e,t[28]=n):n=t[28];let r;return t[29]!==m||t[30]!==n?(r=(0,$.jsx)(Q.Suspense,{fallback:m,children:n}),t[29]=m,t[30]=n,t[31]=r):r=t[31],r}if(a===`SESSION`){let e;t[32]===l?e=t[33]:(e=(0,$.jsx)(st,{...l}),t[32]=l,t[33]=e);let n;return t[34]!==m||t[35]!==e?(n=(0,$.jsx)(Q.Suspense,{fallback:m,children:e}),t[34]=m,t[35]=e,t[36]=n):n=t[36],n}if(a===`MODEL_DEPLOYMENT`){let e;t[37]===l?e=t[38]:(e=(0,$.jsx)(Bt,{...l}),t[37]=l,t[38]=e);let n;return t[39]!==m||t[40]!==e?(n=(0,$.jsx)(Q.Suspense,{fallback:m,children:e}),t[39]=m,t[40]=e,t[41]=n):n=t[41],n}if(a===`CONTAINER_REGISTRY`){let e;t[42]===l?e=t[43]:(e=(0,$.jsx)(gt,{valuePropName:`row_id`,...l}),t[42]=l,t[43]=e);let n;return t[44]!==m||t[45]!==e?(n=(0,$.jsx)(Q.Suspense,{fallback:m,children:e}),t[44]=m,t[45]=e,t[46]=n):n=t[46],n}if(a===`STORAGE_HOST`){let e;t[47]===l?e=t[48]:(e=(0,$.jsx)(qe,{...l}),t[47]=l,t[48]=e);let n;return t[49]!==m||t[50]!==e?(n=(0,$.jsx)(Q.Suspense,{fallback:m,children:e}),t[49]=m,t[50]=e,t[51]=n):n=t[51],n}if(a===`KEYPAIR`){let e;t[52]===l?e=t[53]:(e=(0,$.jsx)(Mt,{...l}),t[52]=l,t[53]=e);let n;return t[54]!==m||t[55]!==e?(n=(0,$.jsx)(Q.Suspense,{fallback:m,children:e}),t[54]=m,t[55]=e,t[56]=n):n=t[56],n}if(a===`KEYPAIR_RESOURCE_POLICY`){let e;t[57]===l?e=t[58]:(e=(0,$.jsx)(Ke,{...l}),t[57]=l,t[58]=e);let n;return t[59]!==m||t[60]!==e?(n=(0,$.jsx)(Q.Suspense,{fallback:m,children:e}),t[59]=m,t[60]=e,t[61]=n):n=t[61],n}if(a===`PROJECT_RESOURCE_POLICY`){let e;t[62]!==l.isDisabled||t[63]!==l.label||t[64]!==l.onChange||t[65]!==l.placeholder||t[66]!==l.value?(e=(0,$.jsx)(we,{"aria-label":l.label,placeholder:l.placeholder,value:l.value,onChange:l.onChange,disabled:l.isDisabled}),t[62]=l.isDisabled,t[63]=l.label,t[64]=l.onChange,t[65]=l.placeholder,t[66]=l.value,t[67]=e):e=t[67];let n;return t[68]!==m||t[69]!==e?(n=(0,$.jsx)(Q.Suspense,{fallback:m,children:e}),t[68]=m,t[69]=e,t[70]=n):n=t[70],n}if(a===`RESOURCE_GROUP`){let e;t[71]===l?e=t[72]:(e=(0,$.jsx)(Xn,{...l}),t[71]=l,t[72]=e);let n;return t[73]!==m||t[74]!==e?(n=(0,$.jsx)(Q.Suspense,{fallback:m,children:e}),t[73]=m,t[74]=e,t[75]=n):n=t[75],n}let h;t[76]===i?h=t[77]:(h=i(`rbac.ScopeId`),t[76]=i,t[77]=h);let g;t[78]===Symbol.for(`react.memo_cache_sentinel`)?(g=[],t[78]=g):g=t[78];let _;return t[79]!==r.placeholder||t[80]!==r.value||t[81]!==h?(_=(0,$.jsx)(he,{showSearch:!1,"aria-label":h,placeholder:r.placeholder,value:r.value,disabled:!0,options:g}),t[79]=r.placeholder,t[80]=r.value,t[81]=h,t[82]=_):_=t[82],_},$n=e=>{"use memo";let t=(0,at.c)(88),n,r,i;t[0]===e?(n=t[1],r=t[2],i=t[3]):({roleNodeFrgmt:i,onRequestClose:r,...n}=e,t[0]=e,t[1]=n,t[2]=r,t[3]=i);let{t:a}=de(),{message:o}=ee.useApp(),{logger:s}=E(),[c]=j.useForm(),l=j.useWatch(`scopeType`,c),d=u(),f,p;t[4]===Symbol.for(`react.memo_cache_sentinel`)?(f={},p={fetchPolicy:`store-and-network`},t[4]=f,t[5]=p):(f=t[4],p=t[5]);let{rbacPermissionMatrix:m}=(0,ot.useLazyLoadQuery)(Gn,f,p),h;if(t[6]!==m||t[7]!==a){let e;t[9]===m?e=t[10]:(e=m??[],t[9]=m,t[10]=e);let n;t[11]===a?n=t[12]:(n=e=>({value:e.scopeType,label:a(Ye(e.scopeType),{defaultValue:e.scopeType})}),t[11]=a,t[12]=n),h=sn.default.uniqBy(e.filter(er),tr).map(n),t[6]=m,t[7]=a,t[8]=h}else h=t[8];let g=h,v=(0,ot.useFragment)(Kn,i??null),b=!!v,[x,S]=(0,ot.useMutation)(qn),[C,w]=(0,ot.useMutation)(Jn),T=nr,D;t[13]!==x||t[14]!==C||t[15]!==d||t[16]!==v||t[17]!==c||t[18]!==b||t[19]!==s||t[20]!==o||t[21]!==r||t[22]!==a?(D=()=>c.validateFields().then(e=>{if(b&&v){let t={};if(e.name!==v.name&&(t.name=e.name),(e.description||null)!==(v.description||null)&&(t.description=e.description||null),e.autoAssign!==v.autoAssign&&(t.autoAssign=e.autoAssign),Object.keys(t).length===0){r(!1);return}C({variables:{id:v.entityId,input:t},onCompleted:(e,t)=>{if(t&&t.length>0){var n;let e=((n=t[0])==null?void 0:n.message)||``;if(T(e)){c.setFields([{name:`name`,errors:[a(`rbac.DuplicateRoleName`)]}]);return}s.error(t[0]),o.error(e||a(`general.ErrorOccurred`))}else o.success(a(`rbac.RoleUpdated`)),r(!0)},onError:e=>{let t=(e==null?void 0:e.message)||``;T(t)?c.setFields([{name:`name`,errors:[a(`rbac.DuplicateRoleName`)]}]):(s.error(e),o.error(t||a(`general.ErrorOccurred`)))}})}else{let t=Zn(e.scopeType)?d.id:e.scopeId;x({variables:{input:{name:e.name,description:e.description||null,autoAssign:e.autoAssign,scope:{scopeType:e.scopeType,scopeId:t}}},onCompleted:(e,t)=>{if(t&&t.length>0){var n;let e=((n=t[0])==null?void 0:n.message)||``;if(T(e)){c.setFields([{name:`name`,errors:[a(`rbac.DuplicateRoleName`)]}]);return}s.error(t[0]),o.error(e||a(`general.ErrorOccurred`))}else o.success(a(`rbac.RoleCreated`)),r(!0)},onError:e=>{let t=(e==null?void 0:e.message)||``;T(t)?c.setFields([{name:`name`,errors:[a(`rbac.DuplicateRoleName`)]}]):(s.error(e),o.error(t||a(`general.ErrorOccurred`)))}})}}).catch(e=>s.error(`Validation Failed:`,e)),t[13]=x,t[14]=C,t[15]=d,t[16]=v,t[17]=c,t[18]=b,t[19]=s,t[20]=o,t[21]=r,t[22]=a,t[23]=D):D=t[23];let O=D,k;t[24]!==b||t[25]!==a?(k=a(b?`rbac.EditRole`:`rbac.CreateRole`),t[24]=b,t[25]=a,t[26]=k):k=t[26];let A;t[27]===r?A=t[28]:(A=()=>r(!1),t[27]=r,t[28]=A);let M=S||w,P=(v==null?void 0:v.name)??``,F=(v==null?void 0:v.description)??``,I=(v==null?void 0:v.autoAssign)??!1,L;t[29]!==I||t[30]!==P||t[31]!==F?(L={name:P,description:F,autoAssign:I},t[29]=I,t[30]=P,t[31]=F,t[32]=L):L=t[32];let te;t[33]===a?te=t[34]:(te=a(`rbac.RoleName`),t[33]=a,t[34]=te);let R;t[35]===a?R=t[36]:(R=a(`general.ValueRequired`,{name:a(`rbac.RoleName`)}),t[35]=a,t[36]=R);let z;t[37]===R?z=t[38]:(z=[{required:!0,message:R}],t[37]=R,t[38]=z);let ne;t[39]===a?ne=t[40]:(ne=a(`rbac.RoleName`),t[39]=a,t[40]=ne);let re;t[41]===ne?re=t[42]:(re=(0,$.jsx)(N,{"aria-label":ne,hasAutoFocus:!0}),t[41]=ne,t[42]=re);let ie;t[43]!==te||t[44]!==z||t[45]!==re?(ie=(0,$.jsx)(j.Item,{name:`name`,label:te,rules:z,children:re}),t[43]=te,t[44]=z,t[45]=re,t[46]=ie):ie=t[46];let B;t[47]===a?B=t[48]:(B=a(`rbac.RoleDescription`),t[47]=a,t[48]=B);let V;t[49]===a?V=t[50]:(V=a(`rbac.RoleDescription`),t[49]=a,t[50]=V);let ae;t[51]===V?ae=t[52]:(ae=(0,$.jsx)(Ne,{"aria-label":V,rows:1}),t[51]=V,t[52]=ae);let H;t[53]!==B||t[54]!==ae?(H=(0,$.jsx)(j.Item,{name:`description`,label:B,children:ae}),t[53]=B,t[54]=ae,t[55]=H):H=t[55];let U;t[56]===a?U=t[57]:(U=a(`rbac.AutoAssign`),t[56]=a,t[57]=U);let W;t[58]===a?W=t[59]:(W=a(`rbac.AutoAssignDescription`),t[58]=a,t[59]=W);let oe;t[60]===a?oe=t[61]:(oe=a(`general.Enable`),t[60]=a,t[61]=oe);let G;t[62]===oe?G=t[63]:(G=(0,$.jsx)(Ce,{children:oe}),t[62]=oe,t[63]=G);let K;t[64]!==U||t[65]!==W||t[66]!==G?(K=(0,$.jsx)(j.Item,{name:`autoAssign`,label:U,valuePropName:`checked`,tooltip:W,children:G}),t[64]=U,t[65]=W,t[66]=G,t[67]=K):K=t[67];let se;t[68]!==c||t[69]!==b||t[70]!==l||t[71]!==g||t[72]!==a?(se=!b&&(0,$.jsxs)(_,{direction:`row`,gap:`xs`,align:`start`,children:[(0,$.jsx)(j.Item,{name:`scopeType`,label:a(`rbac.ScopeType`),style:{flex:1},rules:[{required:!0,message:a(`general.ValueRequired`,{name:a(`rbac.ScopeType`)})}],children:(0,$.jsx)(he,{showSearch:!0,placeholder:a(`rbac.ScopeType`),options:g,onChange:()=>c.setFieldsValue({scopeId:void 0})})}),!Zn(l)&&(0,$.jsx)(j.Item,{name:`scopeId`,label:a(`rbac.ScopeId`),style:{flex:1},rules:[{required:!0,message:a(`general.ValueRequired`,{name:a(`rbac.ScopeId`)})}],children:(0,$.jsx)(Qn,{scopeType:l,placeholder:a(`rbac.ScopeId`)})})]}),t[68]=c,t[69]=b,t[70]=l,t[71]=g,t[72]=a,t[73]=se):se=t[73];let q;t[74]!==c||t[75]!==L||t[76]!==ie||t[77]!==H||t[78]!==K||t[79]!==se?(q=(0,$.jsxs)(j,{form:c,layout:`vertical`,requiredMark:`optional`,preserve:!1,initialValues:L,children:[ie,H,K,se]}),t[74]=c,t[75]=L,t[76]=ie,t[77]=H,t[78]=K,t[79]=se,t[80]=q):q=t[80];let ce;return t[81]!==n||t[82]!==O||t[83]!==q||t[84]!==k||t[85]!==A||t[86]!==M?(ce=(0,$.jsx)(y,{title:k,onOk:O,onCancel:A,confirmLoading:M,maskClosable:!1,...n,children:q}),t[81]=n,t[82]=O,t[83]=q,t[84]=k,t[85]=A,t[86]=M,t[87]=ce):ce=t[87],ce};function er(e){return Yn.includes(e.scopeType.toUpperCase())}function tr(e){return e.scopeType.toUpperCase()}function nr(e){return e.includes(`409`)||e.toLowerCase().includes(`duplicate`)||e.toLowerCase().includes(`already exists`)}
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var rr=e=>{"use memo";let t=(0,at.c)(34),n,r,i,a;t[0]===e?(n=t[1],r=t[2],i=t[3],a=t[4]):({roleFrgmt:i,open:a,onClose:r,...n}=e,t[0]=e,t[1]=n,t[2]=r,t[3]=i,t[4]=a);let o=a!==void 0&&a,{t:s}=de(),[c,l]=(0,Q.useTransition)(),[u,d]=ne(),[f,p]=(0,Q.useState)(!1),[m,h]=(0,Q.useState)(i??null);i&&i!==m&&h(i);let[v,y]=(0,ot.useRefetchableFragment)($t,i??m),b;t[5]===s?b=t[6]:(b=s(`rbac.RoleDetailInfo`),t[5]=s,t[6]=b);let x;t[7]!==(v==null?void 0:v.source)||t[8]!==s?(x=(v==null?void 0:v.source)===`CUSTOM`&&(0,$.jsx)(H,{className:`bai-action-accent`,variant:`ghost`,icon:(0,$.jsx)(Y,{"aria-hidden":!0}),label:s(`rbac.EditRole`),tooltip:s(`rbac.EditRole`),onClick:()=>p(!0)}),t[7]=v==null?void 0:v.source,t[8]=s,t[9]=x):x=t[9];let S;t[10]!==y||t[11]!==v||t[12]!==d?(S=e=>{v&&l(()=>{d(e),y({},{fetchPolicy:`network-only`})})},t[10]=y,t[11]=v,t[12]=d,t[13]=S):S=t[13];let C;t[14]!==u||t[15]!==c||t[16]!==S?(C=(0,$.jsx)(be,{loading:c,value:u,onChange:S}),t[14]=u,t[15]=c,t[16]=S,t[17]=C):C=t[17];let w;t[18]!==x||t[19]!==C?(w=(0,$.jsxs)($.Fragment,{children:[x,C]}),t[18]=x,t[19]=C,t[20]=w):w=t[20];let T;t[21]===Symbol.for(`react.memo_cache_sentinel`)?(T=(0,$.jsx)(g,{}),t[21]=T):T=t[21];let E;t[22]!==f||t[23]!==v?(E=v&&(0,$.jsxs)(_,{direction:`column`,gap:`sm`,align:`stretch`,children:[(0,$.jsx)(Un,{roleNodeFrgmt:v}),(0,$.jsx)($n,{open:f,roleNodeFrgmt:v,onRequestClose:()=>{p(!1)}})]}),t[22]=f,t[23]=v,t[24]=E):E=t[24];let D;t[25]===E?D=t[26]:(D=(0,$.jsx)(Q.Suspense,{fallback:T,children:E}),t[25]=E,t[26]=D);let O;return t[27]!==n||t[28]!==r||t[29]!==o||t[30]!==b||t[31]!==w||t[32]!==D?(O=(0,$.jsx)(Pe,{...n,open:o,onClose:r,side:`end`,size:800,title:b,extra:w,children:D}),t[27]=n,t[28]=r,t[29]=o,t[30]=b,t[31]=w,t[32]=D,t[33]=O):O=t[33],O},ir=(function(){var e={alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null},t=[e];return{argumentDefinitions:[],kind:`Fragment`,metadata:{plural:!0},name:`RoleNodesFragment`,selections:[{kind:`RequiredField`,field:{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},action:`NONE`},{alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},{kind:`RequiredField`,field:e,action:`NONE`},{alias:null,args:null,kind:`ScalarField`,name:`description`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`source`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`status`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`autoAssign`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`createdAt`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`updatedAt`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`scopeType`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`scopeId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`rolePresetId`,storageKey:null},{alias:null,args:null,concreteType:`RolePreset`,kind:`LinkedField`,name:`rolePreset`,plural:!1,selections:t,storageKey:null},{alias:null,args:null,concreteType:null,kind:`LinkedField`,name:`scope`,plural:!1,selections:[{kind:`InlineFragment`,selections:[{alias:null,args:null,concreteType:`ProjectBasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:[{alias:`projectName`,args:null,kind:`ScalarField`,name:`name`,storageKey:null}],storageKey:null}],type:`ProjectV2`,abstractKey:null},{kind:`InlineFragment`,selections:[{alias:null,args:null,concreteType:`DomainBasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:[{alias:`domainName`,args:null,kind:`ScalarField`,name:`name`,storageKey:null}],storageKey:null}],type:`DomainV2`,abstractKey:null},{kind:`InlineFragment`,selections:[{alias:null,args:null,concreteType:`UserV2BasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:[{alias:`userEmail`,args:null,kind:`ScalarField`,name:`email`,storageKey:null}],storageKey:null}],type:`UserV2`,abstractKey:null},{kind:`InlineFragment`,selections:[{alias:null,args:null,concreteType:`VFolderMetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:t,storageKey:null}],type:`VFolder`,abstractKey:null},{kind:`InlineFragment`,selections:[{alias:null,args:null,concreteType:`SessionV2MetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[{alias:`sessionName`,args:null,kind:`ScalarField`,name:`name`,storageKey:null}],storageKey:null}],type:`SessionV2`,abstractKey:null},{kind:`InlineFragment`,selections:[{alias:null,args:null,concreteType:`ModelDeploymentMetadata`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:t,storageKey:null}],type:`ModelDeployment`,abstractKey:null},{kind:`InlineFragment`,selections:t,type:`ResourceGroup`,abstractKey:null},{kind:`InlineFragment`,selections:[{alias:null,args:null,kind:`ScalarField`,name:`registryName`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`project`,storageKey:null}],type:`ContainerRegistryV2`,abstractKey:null}],storageKey:null}],type:`Role`,abstractKey:null}})();ir.hash=`3b76b8c7f183f6512ebe0e630c1a3203`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var ar=[`name`,`createdAt`,`updatedAt`],or=[...ar,...ar.map(e=>`-${e}`)],sr=e=>{"use memo";let t=(0,at.c)(49),n,r,i,a,o;t[0]===e?(n=t[1],r=t[2],i=t[3],a=t[4],o=t[5]):({rolesFrgmt:a,customizeColumns:n,onChangeOrder:r,onLabelClick:i,...o}=e,t[0]=e,t[1]=n,t[2]=r,t[3]=i,t[4]=a,t[5]=o);let{t:s}=de(),c=A(`role`),[l,u]=Re(`RoleList`),d=Le(),p=(0,ot.useFragment)(ir,a),m,h;if(t[6]!==n||t[7]!==l||t[8]!==c||t[9]!==i||t[10]!==s){let e;t[13]===s?e=t[14]:(e=(e,t)=>{let{scopeType:n,scopeId:r,scope:i}=t;if(!n)return`-`;let a=s(Ye(n),{defaultValue:n}),o=tn({scopeType:n,scope:i})??r??`-`;return(0,$.jsx)(ke,{values:[{label:a,color:`blue`},{label:o,color:`default`}]})},t[13]=s,t[14]=e);let r;t[15]===s?r=t[16]:(r=e=>(0,$.jsx)(me,{color:f(e?`green`:`default`),label:s(e?`general.Active`:`general.Inactive`)}),t[15]=s,t[16]=r);let a;t[17]===s?a=t[18]:(a=e=>(0,$.jsx)(me,{color:b(`role`,e),label:s(e===`SYSTEM`?`rbac.System`:`rbac.Custom`)}),t[17]=s,t[18]=a);let o=[{key:`name`,title:s(`rbac.RoleName`),dataIndex:`name`,sorter:!0,fixed:`left`},{key:`description`,title:s(`rbac.RoleDescription`),dataIndex:`description`,render:cr},{key:`scope`,title:s(`rbac.ScopeType`),render:e},{key:`scopeId`,title:s(`rbac.ScopeRawId`),render:lr},{key:`autoAssign`,title:s(`rbac.AutoAssign`),dataIndex:`autoAssign`,render:r},{key:`source`,title:s(`rbac.Source`),dataIndex:`source`,render:a},{key:`rolePreset`,title:s(`rbac.RolePreset`),render:ur},{key:`createdAt`,title:s(`general.CreatedAt`),dataIndex:`createdAt`,sorter:!0,render:dr},{key:`updatedAt`,title:s(`general.UpdatedAt`),dataIndex:`updatedAt`,sorter:!0,render:fr},...c?[{key:`labels`,title:s(`entityLabel.Labels`),render:(e,t)=>(0,$.jsx)(He,{entityType:`role`,entityId:t.entityId,name:t.name,onLabelClick:i})}]:[]];m=n?n(o):o;let u;t[19]===l?u=t[20]:(u=e=>!sn.default.includes(l,sn.default.toString(e==null?void 0:e.key)),t[19]=l,t[20]=u),h=sn.default.filter(m,u),t[6]=n,t[7]=l,t[8]=c,t[9]=i,t[10]=s,t[11]=m,t[12]=h}else m=t[11],h=t[12];let g=h,_,v;t[21]===o?(_=t[22],v=t[23]):({pagination:_,...v}=o,t[21]=o,t[22]=_,t[23]=v);let y;t[24]===Symbol.for(`react.memo_cache_sentinel`)?(y={x:`max-content`},t[24]=y):y=t[24];let x=p,S;t[25]!==d.triggerProps||t[26]!==_||t[27]!==s?(S=_&&{..._,extraContent:(0,$.jsx)(H,{variant:`ghost`,icon:(0,$.jsx)(ce,{size:`1em`}),label:s(`table.SettingTable`),...d.triggerProps})},t[25]=d.triggerProps,t[26]=_,t[27]=s,t[28]=S):S=t[28];let C;t[29]===r?C=t[30]:(C=e=>{r==null||r(e||null)},t[29]=r,t[30]=C);let w;t[31]!==g||t[32]!==v||t[33]!==x||t[34]!==S||t[35]!==C?(w=(0,$.jsx)(Fe,{scroll:y,rowKey:`id`,dataSource:x,columns:g,...v,pagination:S,onChangeOrder:C}),t[31]=g,t[32]=v,t[33]=x,t[34]=S,t[35]=C,t[36]=w):w=t[36];let T;t[37]!==m||t[38]!==d||t[39]!==u?(T=e=>{e!=null&&e.selectedColumnKeys&&u(sn.default.difference(m.map(pr),e==null?void 0:e.selectedColumnKeys)),d.close()},t[37]=m,t[38]=d,t[39]=u,t[40]=T):T=t[40];let E;t[41]!==m||t[42]!==d.open||t[43]!==l||t[44]!==T?(E=(0,$.jsx)(Ie,{open:d.open,onRequestClose:T,columns:m,hiddenColumnKeys:l}),t[41]=m,t[42]=d.open,t[43]=l,t[44]=T,t[45]=E):E=t[45];let D;return t[46]!==w||t[47]!==E?(D=(0,$.jsxs)($.Fragment,{children:[w,E]}),t[46]=w,t[47]=E,t[48]=D):D=t[48],D};function cr(e){return(0,$.jsx)(V,{maxLines:1,hasTruncateTooltip:!0,style:{maxWidth:200},children:e??`-`})}function lr(e,t){let{scopeId:n}=t;return n?(0,$.jsx)(ve,{uuid:n}):`-`}function ur(e,t){var n;return t.rolePresetId?(0,$.jsxs)(_,{gap:`xxs`,align:`center`,wrap:`nowrap`,children:[((n=t.rolePreset)==null?void 0:n.name)&&(0,$.jsx)(V,{children:t.rolePreset.name}),(0,$.jsxs)(_,{align:`center`,wrap:`nowrap`,children:[(0,$.jsx)(V,{children:`(`}),(0,$.jsx)(ve,{uuid:t.rolePresetId}),(0,$.jsx)(V,{children:`)`})]})]}):`-`}function dr(e){return e?(0,un.default)(e).format(`YYYY-MM-DD HH:mm`):`-`}function fr(e){return e?(0,un.default)(e).format(`YYYY-MM-DD HH:mm`):`-`}function pr(e){return sn.default.toString(e.key)}var mr=(function(){var e={defaultValue:null,kind:`LocalArgument`,name:`filter`},t={defaultValue:null,kind:`LocalArgument`,name:`limit`},n={defaultValue:null,kind:`LocalArgument`,name:`offset`},r={defaultValue:null,kind:`LocalArgument`,name:`orderBy`},i=[{kind:`Variable`,name:`filter`,variableName:`filter`},{kind:`Variable`,name:`limit`,variableName:`limit`},{kind:`Variable`,name:`offset`,variableName:`offset`},{kind:`Variable`,name:`orderBy`,variableName:`orderBy`}],a={alias:null,args:null,kind:`ScalarField`,name:`count`,storageKey:null},o={alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null};return{fragment:{argumentDefinitions:[e,t,n,r],kind:`Fragment`,metadata:null,name:`RolePresetListTabQuery`,selections:[{alias:null,args:i,concreteType:`RolePresetConnection`,kind:`LinkedField`,name:`adminRolePresets`,plural:!1,selections:[a,{alias:null,args:null,concreteType:`RolePresetEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`RolePreset`,kind:`LinkedField`,name:`node`,plural:!1,selections:[o,{args:null,kind:`FragmentSpread`,name:`RolePresetNodesFragment`},{args:null,kind:`FragmentSpread`,name:`RolePresetDetailDrawerFragment`}],storageKey:null}],storageKey:null}],storageKey:null}],type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[e,r,t,n],kind:`Operation`,name:`RolePresetListTabQuery`,selections:[{alias:null,args:i,concreteType:`RolePresetConnection`,kind:`LinkedField`,name:`adminRolePresets`,plural:!1,selections:[a,{alias:null,args:null,concreteType:`RolePresetEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`RolePreset`,kind:`LinkedField`,name:`node`,plural:!1,selections:[o,{alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`scopeType`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`autoAssign`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`createdAt`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`updatedAt`,storageKey:null},{alias:null,args:null,concreteType:`RolePermissionPresetConnection`,kind:`LinkedField`,name:`permissionPresets`,plural:!1,selections:[a],storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`deleted`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}]},params:{cacheID:`b0e6410c3e7e1c712b7bf55cccfe1ca7`,id:null,metadata:{},name:`RolePresetListTabQuery`,operationKind:`query`,text:`query RolePresetListTabQuery(
  $filter: RolePresetFilter
  $orderBy: [RolePresetOrderBy!]
  $limit: Int
  $offset: Int
) {
  adminRolePresets(filter: $filter, orderBy: $orderBy, limit: $limit, offset: $offset) {
    count
    edges {
      node {
        id
        ...RolePresetNodesFragment
        ...RolePresetDetailDrawerFragment
      }
    }
  }
}

fragment RolePresetDetailDrawerFragment on RolePreset {
  id
  entityId
  name
  scopeType
  autoAssign
  deleted
  createdAt
  updatedAt
  ...RolePresetPermissionTableFragment
}

fragment RolePresetNodesFragment on RolePreset {
  id
  entityId
  name
  scopeType
  autoAssign
  createdAt
  updatedAt
  permissionPresets {
    count
  }
}

fragment RolePresetPermissionTableFragment on RolePreset {
  id
  entityId
  scopeType
}
`}}})();mr.hash=`3aea9bd6d0a9020ea3e58f06c66338fc`;var hr=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`id`}],t=[{kind:`Variable`,name:`id`,variableName:`id`}];return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`RolePresetDetailDrawerRefetchQuery`,selections:[{alias:null,args:t,concreteType:null,kind:`LinkedField`,name:`node`,plural:!1,selections:[{args:null,kind:`FragmentSpread`,name:`RolePresetDetailDrawerFragment`}],storageKey:null}],type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`RolePresetDetailDrawerRefetchQuery`,selections:[{alias:null,args:t,concreteType:null,kind:`LinkedField`,name:`node`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`__typename`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{kind:`InlineFragment`,selections:[{alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`scopeType`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`autoAssign`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`deleted`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`createdAt`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`updatedAt`,storageKey:null}],type:`RolePreset`,abstractKey:null}],storageKey:null}]},params:{cacheID:`abe5f88e9bd2d633725c5c4bcdfa508f`,id:null,metadata:{},name:`RolePresetDetailDrawerRefetchQuery`,operationKind:`query`,text:`query RolePresetDetailDrawerRefetchQuery(
  $id: ID!
) {
  node(id: $id) {
    __typename
    ...RolePresetDetailDrawerFragment
    id
  }
}

fragment RolePresetDetailDrawerFragment on RolePreset {
  id
  entityId
  name
  scopeType
  autoAssign
  deleted
  createdAt
  updatedAt
  ...RolePresetPermissionTableFragment
}

fragment RolePresetPermissionTableFragment on RolePreset {
  id
  entityId
  scopeType
}
`}}})();hr.hash=`5b26127ba85e4f6334868c4239bf5f60`;var gr={argumentDefinitions:[],kind:`Fragment`,metadata:{refetch:{connection:null,fragmentPathInResult:[`node`],operation:hr,identifierInfo:{identifierField:`id`,identifierQueryVariableName:`id`}}},name:`RolePresetDetailDrawerFragment`,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`scopeType`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`autoAssign`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`deleted`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`createdAt`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`updatedAt`,storageKey:null},{args:null,kind:`FragmentSpread`,name:`RolePresetPermissionTableFragment`}],type:`RolePreset`,abstractKey:null};gr.hash=`5b26127ba85e4f6334868c4239bf5f60`;var _r={argumentDefinitions:[],kind:`Fragment`,metadata:null,name:`RolePresetPermissionTableFragment`,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`scopeType`,storageKey:null}],type:`RolePreset`,abstractKey:null};_r.hash=`a82e9bf4afd828668ca7f90f9e2daf54`;var vr=(function(){var e={defaultValue:null,kind:`LocalArgument`,name:`permissionLimit`},t={defaultValue:null,kind:`LocalArgument`,name:`rolePresetId`},n=[{kind:`Variable`,name:`id`,variableName:`rolePresetId`}],r={alias:`permissionCount`,args:null,concreteType:`RolePermissionPresetConnection`,kind:`LinkedField`,name:`permissionPresets`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`count`,storageKey:null}],storageKey:null},i={alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},a={alias:null,args:[{kind:`Variable`,name:`limit`,variableName:`permissionLimit`}],concreteType:`RolePermissionPresetConnection`,kind:`LinkedField`,name:`permissionPresets`,plural:!1,selections:[{alias:null,args:null,concreteType:`RolePermissionPresetEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`RolePermissionPreset`,kind:`LinkedField`,name:`node`,plural:!1,selections:[i,{alias:null,args:null,kind:`ScalarField`,name:`fieldId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`entityType`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`permission`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null};return{fragment:{argumentDefinitions:[e,t],kind:`Fragment`,metadata:null,name:`RolePresetPermissionTableQuery`,selections:[{alias:null,args:n,concreteType:`RolePreset`,kind:`LinkedField`,name:`adminRolePreset`,plural:!1,selections:[r,a],storageKey:null}],type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[t,e],kind:`Operation`,name:`RolePresetPermissionTableQuery`,selections:[{alias:null,args:n,concreteType:`RolePreset`,kind:`LinkedField`,name:`adminRolePreset`,plural:!1,selections:[r,a,i],storageKey:null}]},params:{cacheID:`3bc94467a3e336011db932b835f58c81`,id:null,metadata:{},name:`RolePresetPermissionTableQuery`,operationKind:`query`,text:`query RolePresetPermissionTableQuery(
  $rolePresetId: ID!
  $permissionLimit: Int
) {
  adminRolePreset(id: $rolePresetId) {
    permissionCount: permissionPresets {
      count
    }
    permissionPresets(limit: $permissionLimit) {
      edges {
        node {
          id
          fieldId
          entityType
          permission
        }
      }
    }
    id
  }
}
`}}})();vr.hash=`b963cec1e4a842f01dc863b73943a45b`;var yr=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`input`}],t=[{alias:null,args:[{kind:`Variable`,name:`input`,variableName:`input`}],concreteType:`AtomicBulkAddRolePresetPermissionsPayload`,kind:`LinkedField`,name:`atomicBulkAddRolePresetPermissions`,plural:!1,selections:[{alias:null,args:null,concreteType:`RolePermissionPreset`,kind:`LinkedField`,name:`items`,plural:!0,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null}],storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`RolePresetPermissionTableAddMutation`,selections:t,type:`Mutation`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`RolePresetPermissionTableAddMutation`,selections:t},params:{cacheID:`df20af7bc0e023ee9484001152772c11`,id:null,metadata:{},name:`RolePresetPermissionTableAddMutation`,operationKind:`mutation`,text:`mutation RolePresetPermissionTableAddMutation(
  $input: BulkAddRolePermissionPresetsInput!
) {
  atomicBulkAddRolePresetPermissions(input: $input) {
    items {
      id
    }
  }
}
`}}})();yr.hash=`b54158188c916d2479f3dbe2bd76a855`;var br=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`input`}],t={alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},n=[{alias:null,args:[{kind:`Variable`,name:`input`,variableName:`input`}],concreteType:`PartialBulkRolePresetPermissionsPayload`,kind:`LinkedField`,name:`partialBulkRemoveRolePresetPermissions`,plural:!1,selections:[{alias:null,args:null,concreteType:`RolePermissionPreset`,kind:`LinkedField`,name:`successes`,plural:!0,selections:[t],storageKey:null},{alias:null,args:null,concreteType:`PartialBulkFailure`,kind:`LinkedField`,name:`failed`,plural:!0,selections:[t,{alias:null,args:null,kind:`ScalarField`,name:`message`,storageKey:null}],storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`RolePresetPermissionTableRemoveMutation`,selections:n,type:`Mutation`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`RolePresetPermissionTableRemoveMutation`,selections:n},params:{cacheID:`f00878abe495bbf98a3aba1998c5441d`,id:null,metadata:{},name:`RolePresetPermissionTableRemoveMutation`,operationKind:`mutation`,text:`mutation RolePresetPermissionTableRemoveMutation(
  $input: PartialBulkRemoveRolePresetPermissionsInput!
) {
  partialBulkRemoveRolePresetPermissions(input: $input) {
    successes {
      id
    }
    failed {
      id
      message
    }
  }
}
`}}})();br.hash=`2fc727ea4bcd40501c487cd1448229d5`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var xr=500,Sr=e=>{"use memo";var t;let n=(0,at.c)(20),{rolePresetFrgmt:r}=e,{logger:i}=E(),a=(0,ot.useFragment)(_r,r),o=a.entityId,[s,c]=ne(),l=(0,Q.useDeferredValue)(s),u;n[0]===o?u=n[1]:(u={rolePresetId:o,permissionLimit:xr},n[0]=o,n[1]=u);let d=l===`first`?`store-and-network`:`network-only`,f;n[2]!==l||n[3]!==d?(f={fetchKey:l,fetchPolicy:d},n[2]=l,n[3]=d,n[4]=f):f=n[4];let p=(0,ot.useLazyLoadQuery)(vr,u,f),m=h(yr),g=h(br),_;if(n[5]!==((t=p.adminRolePreset)==null||(t=t.permissionPresets)==null?void 0:t.edges)){var v,y;_=x((((v=p.adminRolePreset)==null||(v=v.permissionPresets)==null?void 0:v.edges)??[]).map(Cr)).map(wr),n[5]=(y=p.adminRolePreset)==null||(y=y.permissionPresets)==null?void 0:y.edges,n[6]=_}else _=n[6];let b=_,S;n[7]!==m||n[8]!==i||n[9]!==g||n[10]!==o?(S=async e=>{let{toGrant:t,toRevoke:n}=e;if(t.length>0&&await m({input:{rolePresetId:o,permissions:t.map(Tr)}}).catch(e=>{throw i.error(`Failed to add preset permissions`,e),e}),n.length===0)return[];try{let e=await g({input:{ids:n.map(Er)}}),t=new Map(e.partialBulkRemoveRolePresetPermissions.failed.map(Dr));return n.flatMap(e=>{let{entityType:n,bit:r,id:a}=e,o=t.get(a);return o===void 0?[]:(i.error(`Failed to remove preset permission`,o),[{entityType:n,bit:r,message:o}])})}catch(e){let t=e;return i.error(`Failed to remove preset permissions`,t),n.map(e=>{let{entityType:n,bit:r}=e;return{entityType:n,bit:r,message:nt(t)}})}},n[7]=m,n[8]=i,n[9]=g,n[10]=o,n[11]=S):S=n[11];let C=S,w=l!==s,T;return n[12]!==l||n[13]!==s||n[14]!==b||n[15]!==a.scopeType||n[16]!==C||n[17]!==w||n[18]!==c?(T=(0,$.jsx)(Dn,{scopeType:a.scopeType,grants:b,grantsVersion:l,loading:w,fetchKey:s,onRefresh:c,onSave:C}),n[12]=l,n[13]=s,n[14]=b,n[15]=a.scopeType,n[16]=C,n[17]=w,n[18]=c,n[19]=T):T=n[19],T};function Cr(e){return e==null?void 0:e.node}function wr(e){return{id:e.fieldId,entityType:e.entityType,permission:e.permission}}function Tr(e){let{entityType:t,bit:n}=e;return{entityType:t,permission:n}}function Er(e){let{id:t}=e;return t}function Dr(e){return[String(e.id),e.message]}
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var Or=e=>{"use memo";let t=(0,at.c)(31),n,r,i,a;t[0]===e?(n=t[1],r=t[2],i=t[3],a=t[4]):({rolePresetFrgmt:i,open:a,onClose:r,...n}=e,t[0]=e,t[1]=n,t[2]=r,t[3]=i,t[4]=a);let o=a!==void 0&&a,{t:s}=de(),{md:c}=p(),[l,u]=(0,Q.useTransition)(),[d,m]=ne(),[h,v]=(0,Q.useState)(`permissions`),y=A(`role_preset`),[b,x]=(0,Q.useState)(i??null);i&&i!==b&&x(i);let[C,w]=(0,ot.useRefetchableFragment)(gr,i??b),T;t[5]===s?T=t[6]:(T=e=>s(Ye(e),{defaultValue:e}),t[5]=s,t[6]=T);let E=T,O;t[7]===s?O=t[8]:(O=s(`rbac.RolePresetDetailInfo`),t[7]=s,t[8]=O);let k;t[9]!==w||t[10]!==C||t[11]!==m?(k=e=>{C&&u(()=>{m(e),w({},{fetchPolicy:`network-only`})})},t[9]=w,t[10]=C,t[11]=m,t[12]=k):k=t[12];let j;t[13]!==d||t[14]!==l||t[15]!==k?(j=(0,$.jsx)(be,{loading:l,value:d,onChange:k}),t[13]=d,t[14]=l,t[15]=k,t[16]=j):j=t[16];let M;t[17]!==h||t[18]!==y||t[19]!==c||t[20]!==E||t[21]!==C||t[22]!==s?(M=C&&(0,$.jsxs)(_,{direction:`column`,gap:`lg`,align:`stretch`,children:[(0,$.jsx)(S,{strong:!0,copyable:!0,size:`2xl`,children:C.name}),(0,$.jsx)(z,{children:(0,$.jsxs)(fe,{columns:c?2:1,children:[(0,$.jsx)(Z,{label:s(`rbac.Status`),children:(0,$.jsx)(me,{color:f(C.deleted?`default`:`green`),label:C.deleted?s(`rbac.Deleted`):s(`rbac.Active`)})}),(0,$.jsx)(Z,{label:s(`rbac.ScopeType`),children:(0,$.jsx)(me,{color:f(`blue`),label:E(C.scopeType)})}),(0,$.jsx)(Z,{label:s(`rbac.AutoAssign`),children:(0,$.jsx)(me,{color:f(C.autoAssign?`green`:`default`),label:C.autoAssign?s(`general.Active`):s(`general.Inactive`)})}),(0,$.jsx)(Z,{label:s(`general.CreatedAt`),children:(0,un.default)(C.createdAt).format(`YYYY-MM-DD HH:mm:ss`)}),(0,$.jsx)(Z,{label:s(`general.UpdatedAt`),children:(0,un.default)(C.updatedAt).format(`YYYY-MM-DD HH:mm:ss`)}),y&&(0,$.jsx)(Z,{label:s(`entityLabel.Labels`),children:(0,$.jsx)(He,{entityType:`role_preset`,entityId:C.entityId,name:C.name})})]})}),(0,$.jsxs)(_,{direction:`column`,gap:`sm`,align:`stretch`,children:[(0,$.jsx)(U,{hasDivider:!0,value:h,onChange:v,children:(0,$.jsx)(ae,{value:`permissions`,label:s(`rbac.Permissions`)})}),(0,$.jsx)(D,{type:`warning`,showIcon:!0,title:s(`rbac.PresetPermissionSyncWarning`)}),(0,$.jsx)(Q.Suspense,{fallback:(0,$.jsx)(g,{}),children:h===`permissions`&&(0,$.jsx)(Sr,{rolePresetFrgmt:C},C.id)})]})]}),t[17]=h,t[18]=y,t[19]=c,t[20]=E,t[21]=C,t[22]=s,t[23]=M):M=t[23];let N;return t[24]!==n||t[25]!==r||t[26]!==o||t[27]!==O||t[28]!==j||t[29]!==M?(N=(0,$.jsx)(Pe,{...n,open:o,onClose:r,side:`end`,size:800,title:O,extra:j,children:M}),t[24]=n,t[25]=r,t[26]=o,t[27]=O,t[28]=j,t[29]=M,t[30]=N):N=t[30],N},kr={argumentDefinitions:[],kind:`Fragment`,metadata:{plural:!0},name:`RolePresetNodesFragment`,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`scopeType`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`autoAssign`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`createdAt`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`updatedAt`,storageKey:null},{alias:null,args:null,concreteType:`RolePermissionPresetConnection`,kind:`LinkedField`,name:`permissionPresets`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`count`,storageKey:null}],storageKey:null}],type:`RolePreset`,abstractKey:null};kr.hash=`9a0244e2c2f1d2032ce92c145496c756`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var Ar=[`name`,`scopeType`,`createdAt`,`updatedAt`],jr=[...Ar,...Ar.map(e=>`-${e}`)],Mr=e=>{"use memo";let t=(0,at.c)(47),n,r,i,a,o;t[0]===e?(n=t[1],r=t[2],i=t[3],a=t[4],o=t[5]):({rolePresetsFrgmt:a,customizeColumns:n,onChangeOrder:r,onLabelClick:i,...o}=e,t[0]=e,t[1]=n,t[2]=r,t[3]=i,t[4]=a,t[5]=o);let{t:s}=de(),c=A(`role_preset`),[l,u]=Re(`RolePresetList`),d=Le(),p=(0,ot.useFragment)(kr,a),m,h;if(t[6]!==n||t[7]!==l||t[8]!==c||t[9]!==i||t[10]!==s){let e;t[13]===s?e=t[14]:(e=e=>(0,$.jsx)(me,{color:f(`blue`),label:s(Ye(e),{defaultValue:e})}),t[13]=s,t[14]=e);let r;t[15]===s?r=t[16]:(r=e=>(0,$.jsx)(me,{color:f(e?`green`:`default`),label:s(e?`general.Active`:`general.Inactive`)}),t[15]=s,t[16]=r);let a=[{key:`name`,title:s(`rbac.PresetName`),dataIndex:`name`,sorter:!0,fixed:`left`},{key:`scopeType`,title:s(`rbac.ScopeType`),dataIndex:`scopeType`,sorter:!0,render:e},{key:`permissions`,title:s(`rbac.Permissions`),render:Nr},{key:`autoAssign`,title:s(`rbac.AutoAssign`),dataIndex:`autoAssign`,render:r},{key:`createdAt`,title:s(`general.CreatedAt`),dataIndex:`createdAt`,sorter:!0,render:Pr},{key:`updatedAt`,title:s(`general.UpdatedAt`),dataIndex:`updatedAt`,sorter:!0,render:Fr},...c?[{key:`labels`,title:s(`entityLabel.Labels`),render:(e,t)=>(0,$.jsx)(He,{entityType:`role_preset`,entityId:t.entityId,name:t.name??void 0,onLabelClick:i})}]:[]];m=n?n(a):a;let o;t[17]===l?o=t[18]:(o=e=>!sn.default.includes(l,sn.default.toString(e==null?void 0:e.key)),t[17]=l,t[18]=o),h=sn.default.filter(m,o),t[6]=n,t[7]=l,t[8]=c,t[9]=i,t[10]=s,t[11]=m,t[12]=h}else m=t[11],h=t[12];let g=h,_,v;t[19]===o?(_=t[20],v=t[21]):({pagination:_,...v}=o,t[19]=o,t[20]=_,t[21]=v);let y;t[22]===Symbol.for(`react.memo_cache_sentinel`)?(y={x:`max-content`},t[22]=y):y=t[22];let b=p,x;t[23]!==d.triggerProps||t[24]!==_||t[25]!==s?(x=_&&{..._,extraContent:(0,$.jsx)(H,{variant:`ghost`,icon:(0,$.jsx)(ce,{size:`1em`}),label:s(`table.SettingTable`),...d.triggerProps})},t[23]=d.triggerProps,t[24]=_,t[25]=s,t[26]=x):x=t[26];let S;t[27]===r?S=t[28]:(S=e=>{r==null||r(e||null)},t[27]=r,t[28]=S);let C;t[29]!==g||t[30]!==v||t[31]!==b||t[32]!==x||t[33]!==S?(C=(0,$.jsx)(Fe,{scroll:y,rowKey:`id`,dataSource:b,columns:g,...v,pagination:x,onChangeOrder:S}),t[29]=g,t[30]=v,t[31]=b,t[32]=x,t[33]=S,t[34]=C):C=t[34];let w;t[35]!==m||t[36]!==d||t[37]!==u?(w=e=>{e!=null&&e.selectedColumnKeys&&u(sn.default.difference(m.map(Ir),e==null?void 0:e.selectedColumnKeys)),d.close()},t[35]=m,t[36]=d,t[37]=u,t[38]=w):w=t[38];let T;t[39]!==m||t[40]!==d.open||t[41]!==l||t[42]!==w?(T=(0,$.jsx)(Ie,{open:d.open,onRequestClose:w,columns:m,hiddenColumnKeys:l}),t[39]=m,t[40]=d.open,t[41]=l,t[42]=w,t[43]=T):T=t[43];let E;return t[44]!==C||t[45]!==T?(E=(0,$.jsxs)($.Fragment,{children:[C,T]}),t[44]=C,t[45]=T,t[46]=E):E=t[46],E};function Nr(e,t){var n;return((n=t.permissionPresets)==null?void 0:n.count)??`-`}function Pr(e){return e?(0,un.default)(e).format(`YYYY-MM-DD HH:mm`):`-`}function Fr(e){return e?(0,un.default)(e).format(`YYYY-MM-DD HH:mm`):`-`}function Ir(e){return sn.default.toString(e.key)}
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var Lr=[`ACTIVE`,`DELETED`],Rr=()=>{"use memo";let e=(0,at.c)(112),{t}=de(),n=A(`role_preset`),r;e[0]===Symbol.for(`react.memo_cache_sentinel`)?(r={current:1,pageSize:10},e[0]=r):r=e[0];let{baiPaginationOption:c,tablePaginationOption:u,setTablePaginationOption:d}=Je(r),f,p;e[1]===Symbol.for(`react.memo_cache_sentinel`)?(f={status:s(Lr).withDefault(`ACTIVE`),order:s(jr),filter:i(zr)},p={history:`replace`},e[1]=f,e[2]=p):(f=e[1],p=e[2]);let[m,h]=a(f,p),g,v;e[3]===Symbol.for(`react.memo_cache_sentinel`)?(g={presetDetail:o},v={history:`push`},e[3]=g,e[4]=v):(g=e[3],v=e[4]);let[y,b]=a(g,v),{presetDetail:x}=y,S;e[5]!==h||e[6]!==d?(S=e=>{h({filter:e??null}),d({current:1})},e[5]=h,e[6]=d,e[7]=S):S=e[7];let C=S,[w,E]=ne(),D=m.status===`DELETED`,O;e[8]!==m.filter||e[9]!==D?(O={...m.filter,deleted:D},e[8]=m.filter,e[9]=D,e[10]=O):O=e[10];let k;e[11]===m.order?k=e[12]:(k=l(m.order),e[11]=m.order,e[12]=k);let j;e[13]!==c.limit||e[14]!==c.offset||e[15]!==O||e[16]!==k?(j={filter:O,orderBy:k,limit:c.limit,offset:c.offset},e[13]=c.limit,e[14]=c.offset,e[15]=O,e[16]=k,e[17]=j):j=e[17];let M=j,N=(0,Q.useDeferredValue)(M),P=(0,Q.useDeferredValue)(w),F=P===`first`?`store-and-network`:`network-only`,I;e[18]!==P||e[19]!==F?(I={fetchPolicy:F,fetchKey:P},e[18]=P,e[19]=F,e[20]=I):I=e[20];let{adminRolePresets:L}=(0,ot.useLazyLoadQuery)(mr,N,I),ee,te;if(e[21]!==(L==null?void 0:L.edges)||e[22]!==x){var R;ee=(L==null||(R=L.edges)==null?void 0:R.map(Br))??[];let t;e[25]===x?t=e[26]:(t=e=>e.id===x,e[25]=x,e[26]=t),te=ee.find(t),e[21]=L==null?void 0:L.edges,e[22]=x,e[23]=ee,e[24]=te}else ee=e[23],te=e[24];let z=te,re;e[27]===Symbol.for(`react.memo_cache_sentinel`)?(re={flexShrink:1},e[27]=re):re=e[27];let ie=m.status,B;e[28]!==h||e[29]!==d?(B=e=>{h({status:e}),d({current:1})},e[28]=h,e[29]=d,e[30]=B):B=e[30];let V;e[31]===t?V=e[32]:(V=t(`rbac.Active`),e[31]=t,e[32]=V);let ae;e[33]===V?ae=e[34]:(ae=(0,$.jsx)(Me,{value:`ACTIVE`,label:V}),e[33]=V,e[34]=ae);let H;e[35]===t?H=e[36]:(H=t(`rbac.Deleted`),e[35]=t,e[36]=H);let U;e[37]===H?U=e[38]:(U=(0,$.jsx)(Me,{value:`DELETED`,label:H}),e[37]=H,e[38]=U);let W;e[39]!==m.status||e[40]!==B||e[41]!==ae||e[42]!==U?(W=(0,$.jsxs)(je,{value:ie,onChange:B,children:[ae,U]}),e[39]=m.status,e[40]=B,e[41]=ae,e[42]=U,e[43]=W):W=e[43];let oe;e[44]===t?oe=e[45]:(oe=t(`general.ID`),e[44]=t,e[45]=oe);let G;e[46]===oe?G=e[47]:(G={key:`id`,propertyLabel:oe,type:`uuid`},e[46]=oe,e[47]=G);let K;e[48]===t?K=e[49]:(K=t(`rbac.PresetName`),e[48]=t,e[49]=K);let se;e[50]===K?se=e[51]:(se={key:`name`,propertyLabel:K,type:`string`},e[50]=K,e[51]=se);let q;e[52]===t?q=e[53]:(q=t(`rbac.ScopeType`),e[52]=t,e[53]=q);let ce;e[54]===t?ce=e[55]:(ce=[`global`,`domain`,`project`,`user`].map(e=>({label:t(Ye(e)),value:e})),e[54]=t,e[55]=ce);let J;e[56]!==q||e[57]!==ce?(J={key:`scopeType`,propertyLabel:q,type:`enum`,strictSelection:!0,options:ce},e[56]=q,e[57]=ce,e[58]=J):J=e[58];let Y;e[59]!==n||e[60]!==t||e[61]!==G||e[62]!==se||e[63]!==J?(Y=[G,se,J,...n?Ve({key:t(`entityLabel.LabelKey`),value:t(`entityLabel.LabelValue`)}):[]],e[59]=n,e[60]=t,e[61]=G,e[62]=se,e[63]=J,e[64]=Y):Y=e[64];let X=m.filter??void 0,le;e[65]!==C||e[66]!==Y||e[67]!==X?(le=(0,$.jsx)(_e,{filterProperties:Y,value:X,onChange:C}),e[65]=C,e[66]=Y,e[67]=X,e[68]=le):le=e[68];let ue;e[69]!==W||e[70]!==le?(ue=(0,$.jsxs)(_,{gap:`sm`,align:`start`,wrap:`wrap`,style:re,children:[W,le]}),e[69]=W,e[70]=le,e[71]=ue):ue=e[71];let Z=N!==M||P!==w,fe;e[72]===E?fe=e[73]:(fe=e=>{E(e)},e[72]=E,e[73]=fe);let pe;e[74]!==w||e[75]!==Z||e[76]!==fe?(pe=(0,$.jsx)(be,{loading:Z,value:w,onChange:fe}),e[74]=w,e[75]=Z,e[76]=fe,e[77]=pe):pe=e[77];let me;e[78]!==ue||e[79]!==pe?(me=(0,$.jsxs)(_,{justify:`between`,wrap:`wrap`,gap:`sm`,children:[ue,pe]}),e[78]=ue,e[79]=pe,e[80]=me):me=e[80];let he;e[81]===C?he=e[82]:(he=e=>C(Be(e)),e[81]=C,e[82]=he);let ge=N!==M,ve;e[83]===h?ve=e[84]:(ve=e=>{h({order:e})},e[83]=h,e[84]=ve);let ye;e[85]===b?ye=e[86]:(ye=e=>e.map(e=>e.key===`name`?{...e,render:(e,t)=>(0,$.jsx)(ze,{title:e,onTitleClick:()=>b({presetDetail:t.id})})}:e),e[85]=b,e[86]=ye);let xe=(L==null?void 0:L.count)??0,Se;e[87]===d?Se=e[88]:(Se=(e,t)=>{d({current:e,pageSize:t})},e[87]=d,e[88]=Se);let Ce;e[89]!==xe||e[90]!==Se||e[91]!==u.current||e[92]!==u.pageSize?(Ce={pageSize:u.pageSize,current:u.current,total:xe,onChange:Se},e[89]=xe,e[90]=Se,e[91]=u.current,e[92]=u.pageSize,e[93]=Ce):Ce=e[93];let we;e[94]!==m.order||e[95]!==ee||e[96]!==he||e[97]!==ge||e[98]!==ve||e[99]!==ye||e[100]!==Ce?(we=(0,$.jsx)(Mr,{onLabelClick:he,rolePresetsFrgmt:ee,loading:ge,order:m.order,onChangeOrder:ve,customizeColumns:ye,pagination:Ce}),e[94]=m.order,e[95]=ee,e[96]=he,e[97]=ge,e[98]=ve,e[99]=ye,e[100]=Ce,e[101]=we):we=e[101];let Te=!!z,Ee;e[102]===b?Ee=e[103]:(Ee=()=>b({presetDetail:null}),e[102]=b,e[103]=Ee);let De;e[104]!==z||e[105]!==Te||e[106]!==Ee?(De=(0,$.jsx)(T,{children:(0,$.jsx)(Or,{open:Te,rolePresetFrgmt:z,onClose:Ee})}),e[104]=z,e[105]=Te,e[106]=Ee,e[107]=De):De=e[107];let Oe;return e[108]!==me||e[109]!==we||e[110]!==De?(Oe=(0,$.jsxs)(_,{direction:`column`,align:`stretch`,gap:`sm`,children:[me,we,De]}),e[108]=me,e[109]=we,e[110]=De,e[111]=Oe):Oe=e[111],Oe};function zr(e){return e}function Br(e){return e.node}var Vr={argumentDefinitions:[],kind:`Fragment`,metadata:{plural:!0},name:`WebMCPRoleListToolsFragment`,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`description`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`source`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`status`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`autoAssign`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`createdAt`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`updatedAt`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`scopeType`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`scopeId`,storageKey:null}],type:`Role`,abstractKey:null};Vr.hash=`485d5f8fb4a0a450d5557a4de0a78628`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var Hr=`roleDetail`,Ur=[{key:`name`,fields:[`name`]},{key:`description`,fields:[`description`]},{key:`scope`,fields:[`scopeType`]},{key:`scopeId`,fields:[`scopeId`]},{key:`source`,fields:[`source`]},{key:`autoAssign`,fields:[`autoAssign`]},{key:`createdAt`,fields:[`createdAt`]},{key:`updatedAt`,fields:[`updatedAt`]}],Wr=e=>{"use memo";let t=(0,at.c)(32),{rolesFrgmt:n,page:r,pageSize:i,total:a,pending:o,viewParams:s,selectedRoleId:l}=e,[u]=Re(`RoleList`),{pathname:d,search:f}=c(),p=(0,ot.useFragment)(Vr,n),m,h;if(t[0]!==u||t[1]!==r||t[2]!==i||t[3]!==d||t[4]!==o||t[5]!==p||t[6]!==f||t[7]!==l||t[8]!==a){var g;let e=te(p),n;t[11]!==d||t[12]!==f?(n=e=>({id:e.entityId,name:e.name??null,description:e.description??null,scopeType:e.scopeType??null,scopeId:e.scopeId??null,source:e.source??null,status:e.status??null,autoAssign:e.autoAssign??null,createdAt:e.createdAt??null,updatedAt:e.updatedAt??null,path:Ze(d,f,Hr,e.id)}),t[11]=d,t[12]=f,t[13]=n):n=t[13];let s=k(e,n);m=tt({rows:s,columns:Ur,columnOverrides:et(u),page:r,pageSize:i,total:a,pending:o}),h=(g=ie(e,{id:l??``}))==null?void 0:g.entityId,t[0]=u,t[1]=r,t[2]=i,t[3]=d,t[4]=o,t[5]=p,t[6]=f,t[7]=l,t[8]=a,t[9]=m,t[10]=h}else m=t[9],h=t[10];let _=h,v;t[14]===m?v=t[15]:(v=()=>m,t[14]=m,t[15]=v);let y;t[16]!==r||t[17]!==i||t[18]!==d||t[19]!==o||t[20]!==s?(y=()=>$e(d,{...s,current:r,pageSize:i},o),t[16]=r,t[17]=i,t[18]=d,t[19]=o,t[20]=s,t[21]=y):y=t[21];let b;t[22]!==m||t[23]!==_||t[24]!==d||t[25]!==f||t[26]!==l?(b=()=>Qe(m.rows,_,Ze(d,f,Hr,l??``)),t[22]=m,t[23]=_,t[24]=d,t[25]=f,t[26]=l,t[27]=b):b=t[27];let x;return t[28]!==v||t[29]!==y||t[30]!==b?(x={noun:`role`,plural:`roles`,rowFields:`Row fields: id (role UUID), name, description, scopeType, scopeId, source, status, autoAssign, createdAt, updatedAt, path (pass it to bai_navigate to open the role).`,currentMeaning:`the role whose detail drawer is open`,readRows:v,readViewState:y,readCurrent:b},t[28]=v,t[29]=y,t[30]=b,t[31]=x):x=t[31],Xe(x),null},Gr=e=>{"use memo";let t=(0,at.c)(3),n=Oe(),r;return t[0]!==n||t[1]!==e?(r=n?(0,$.jsx)(Wr,{...e}):null,t[0]=n,t[1]=e,t[2]=r):r=t[2],r},Kr=[`ACTIVE`,`DELETED`],qr=[`roles`,`presets`],Jr=e=>{"use memo";
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
let t=(0,at.c)(16),{t:n}=de(),r,i;t[0]===Symbol.for(`react.memo_cache_sentinel`)?(r={},i={fetchPolicy:`store-or-network`},t[0]=r,t[1]=i):(r=t[0],i=t[1]);let{rbacScopeEntityCombinations:a}=(0,ot.useLazyLoadQuery)(qt,r,i),o;t[2]===n?o=t[3]:(o=n(`rbac.ScopeType`),t[2]=n,t[3]=o);let s;t[4]===Symbol.for(`react.memo_cache_sentinel`)?(s={width:`100%`},t[4]=s):s=t[4];let c;t[5]===a?c=t[6]:(c=a??[],t[5]=a,t[6]=c);let l;if(t[7]!==n||t[8]!==c){let e;t[10]===n?e=t[11]:(e=e=>{let{scopeType:t}=e;return{label:n(Ye(t),{defaultValue:t}),value:t}},t[10]=n,t[11]=e),l=c.map(e),t[7]=n,t[8]=c,t[9]=l}else l=t[9];let u;return t[12]!==e||t[13]!==o||t[14]!==l?(u=(0,$.jsx)(he,{showSearch:!0,label:o,isLabelHidden:!0,style:s,options:l,...e}),t[12]=e,t[13]=o,t[14]=l,t[15]=u):u=t[15],u},Yr=()=>{"use memo";var e,t,n,r;let c=(0,at.c)(195),{t:u}=de(),d=A(`role`),f;c[0]===Symbol.for(`react.memo_cache_sentinel`)?(f={current:1,pageSize:10},c[0]=f):f=c[0];let{baiPaginationOption:p,tablePaginationOption:g,setTablePaginationOption:v}=Je(f),y,b;c[1]===Symbol.for(`react.memo_cache_sentinel`)?(y={status:s(Kr).withDefault(`ACTIVE`),order:s(or),filter:i(Zr)},b={history:`replace`},c[1]=y,c[2]=b):(y=c[1],b=c[2]);let[x,S]=a(y,b),C;c[3]!==S||c[4]!==v?(C=e=>{S({filter:e??null}),v({current:1})},c[3]=S,c[4]=v,c[5]=C):C=c[5];let w=C,[D,O]=ne(),k;c[6]===x.status?k=c[7]:(k={in:[x.status]},c[6]=x.status,c[7]=k);let j;c[8]!==x.filter||c[9]!==k?(j={status:k,...x.filter},c[8]=x.filter,c[9]=k,c[10]=j):j=c[10];let M;c[11]===x.order?M=c[12]:(M=l(x.order),c[11]=x.order,c[12]=M);let N;c[13]!==p.limit||c[14]!==p.offset||c[15]!==j||c[16]!==M?(N={filter:j,orderBy:M,limit:p.limit,offset:p.offset},c[13]=p.limit,c[14]=p.offset,c[15]=j,c[16]=M,c[17]=N):N=c[17];let P=N,I=(0,Q.useDeferredValue)(P),R=(0,Q.useDeferredValue)(D),z=R===`first`?`store-and-network`:`network-only`,re;c[18]!==R||c[19]!==z?(re={fetchPolicy:z,fetchKey:R},c[18]=R,c[19]=z,c[20]=re):re=c[20];let ie=(0,ot.useLazyLoadQuery)(Jt,I,re),{message:B}=ee.useApp(),{logger:V}=E(),[ae]=(0,ot.useMutation)(Yt),[H]=(0,ot.useMutation)(Xt),U=h(Zt),[W,oe]=(0,Q.useState)(!1),[G,K]=(0,Q.useState)(null),se,q;c[21]===Symbol.for(`react.memo_cache_sentinel`)?(se={roleDetail:o},q={history:`push`},c[21]=se,c[22]=q):(se=c[21],q=c[22]);let[ce,Y]=a(se,q),{roleDetail:Z}=ce,fe;c[23]!==ae||c[24]!==V||c[25]!==B||c[26]!==u||c[27]!==O?(fe=e=>{ae({variables:{id:e.entityId},onCompleted:(e,t)=>{if(t&&t.length>0){var n;V.error(t[0]),B.error(((n=t[0])==null?void 0:n.message)||u(`general.ErrorOccurred`))}else B.success(u(`rbac.RoleDeactivated`)),O()},onError:e=>{V.error(e),B.error((e==null?void 0:e.message)||u(`general.ErrorOccurred`))}})},c[23]=ae,c[24]=V,c[25]=B,c[26]=u,c[27]=O,c[28]=fe):fe=c[28];let pe=fe,me;c[29]!==H||c[30]!==V||c[31]!==B||c[32]!==u||c[33]!==O?(me=e=>{H({variables:{id:e.entityId},onCompleted:(e,t)=>{if(t&&t.length>0){var n;V.error(t[0]),B.error(((n=t[0])==null?void 0:n.message)||u(`general.ErrorOccurred`))}else B.success(u(`rbac.RoleActivated`)),O()},onError:e=>{V.error(e),B.error((e==null?void 0:e.message)||u(`general.ErrorOccurred`))}})},c[29]=H,c[30]=V,c[31]=B,c[32]=u,c[33]=O,c[34]=me):me=c[34];let ge=me,ve;c[35]===Symbol.for(`react.memo_cache_sentinel`)?(ve=e=>{K(e)},c[35]=ve):ve=c[35];let ye=ve,xe,Ce,we,Te,Ee,De,Oe,ke,Ae;if(c[36]!==w||c[37]!==R||c[38]!==I||c[39]!==D||c[40]!==d||c[41]!==x.filter||c[42]!==x.status||c[43]!==((e=ie.adminRoles)==null?void 0:e.edges)||c[44]!==P||c[45]!==Z||c[46]!==S||c[47]!==v||c[48]!==u||c[49]!==O){var Ne,Pe;we=((Ne=ie.adminRoles)==null||(Ne=Ne.edges)==null?void 0:Ne.map(Qr))??[];let e;c[59]===Z?e=c[60]:(e=e=>(e==null?void 0:e.id)===Z,c[59]=Z,c[60]=e),Te=we.find(e),Ce=_,De=`column`,Oe=`stretch`,ke=`sm`;let t;c[61]===Symbol.for(`react.memo_cache_sentinel`)?(t={flexShrink:1},c[61]=t):t=c[61];let n=x.status,r;c[62]!==S||c[63]!==v?(r=e=>{S({status:e}),v({current:1})},c[62]=S,c[63]=v,c[64]=r):r=c[64];let i;c[65]===u?i=c[66]:(i=u(`rbac.Active`),c[65]=u,c[66]=i);let a;c[67]===i?a=c[68]:(a=(0,$.jsx)(Me,{value:`ACTIVE`,label:i}),c[67]=i,c[68]=a);let o;c[69]===u?o=c[70]:(o=u(`rbac.Inactive`),c[69]=u,c[70]=o);let s;c[71]===o?s=c[72]:(s=(0,$.jsx)(Me,{value:`DELETED`,label:o}),c[71]=o,c[72]=s);let l;c[73]!==x.status||c[74]!==r||c[75]!==a||c[76]!==s?(l=(0,$.jsxs)(je,{value:n,onChange:r,children:[a,s]}),c[73]=x.status,c[74]=r,c[75]=a,c[76]=s,c[77]=l):l=c[77];let f;if(c[78]!==d||c[79]!==u){let e;c[81]===u?e=c[82]:(e=e=>{let{onAddCondition:t,value:n,isDisabled:r}=e;return(0,$.jsx)(Q.Suspense,{fallback:(0,$.jsx)(he,{disabled:!0,loading:!0}),children:(0,$.jsx)(wt,{valuePropName:`id`,value:n,isDisabled:r,label:u(`rbac.AssignedUser`),isLabelHidden:!0,onChange:(e,n)=>{var r;return t(e,Array.isArray(n)?(r=n[0])==null?void 0:r.label:n==null?void 0:n.label)}})})},c[81]=u,c[82]=e);let t;c[83]===u?t=c[84]:(t=e=>{let{onAddCondition:t,value:n,isDisabled:r}=e;return(0,$.jsx)(Q.Suspense,{fallback:(0,$.jsx)(he,{loading:!0,disabled:!0,label:u(`rbac.ScopeType`),isLabelHidden:!0,style:{width:`100%`}}),children:(0,$.jsx)(Jr,{value:n,disabled:r,onChange:(e,n)=>t(e,n==null?void 0:n.label)})})},c[83]=u,c[84]=t),f=F([{key:`name`,propertyLabel:u(`rbac.RoleName`),type:`string`},{key:`source`,propertyLabel:u(`rbac.Source`),type:`enum`,fixedOperator:`equals`,options:[{label:u(`rbac.System`),value:`SYSTEM`},{label:u(`rbac.Custom`),value:`CUSTOM`}],strictSelection:!0},{key:`assignedUser.userId`,propertyLabel:u(`rbac.AssignedUser`),type:`uuid`,fixedOperator:`equals`,renderInput:e},{key:`mappedScope.scopeType`,propertyLabel:u(`rbac.ScopeType`),type:`enum`,fixedOperator:`equals`,renderInput:t},{key:`mappedScope.scopeId`,propertyLabel:u(`rbac.ScopeRawId`),type:`uuid`,fixedOperator:`equals`},...d?Ve({key:u(`entityLabel.LabelKey`),value:u(`entityLabel.LabelValue`)}):[]]),c[78]=d,c[79]=u,c[80]=f}else f=c[80];let p=x.filter??void 0,h;c[85]!==w||c[86]!==f||c[87]!==p?(h=(0,$.jsx)(_e,{filterProperties:f,value:p,onChange:w}),c[85]=w,c[86]=f,c[87]=p,c[88]=h):h=c[88];let g;c[89]!==l||c[90]!==h?(g=(0,$.jsxs)(_,{gap:`sm`,align:`start`,wrap:`wrap`,style:t,children:[l,h]}),c[89]=l,c[90]=h,c[91]=g):g=c[91];let y=I!==P||R!==D,b;c[92]===O?b=c[93]:(b=e=>{O(e)},c[92]=O,c[93]=b);let C;c[94]!==D||c[95]!==y||c[96]!==b?(C=(0,$.jsx)(be,{loading:y,value:D,onChange:b}),c[94]=D,c[95]=y,c[96]=b,c[97]=C):C=c[97];let T,E;c[98]===Symbol.for(`react.memo_cache_sentinel`)?(T=(0,$.jsx)(J,{}),E=()=>oe(!0),c[98]=T,c[99]=E):(T=c[98],E=c[99]);let k;c[100]===u?k=c[101]:(k=u(`rbac.CreateRole`),c[100]=u,c[101]=k);let A;c[102]===k?A=c[103]:(A=(0,$.jsx)(m,{type:`primary`,icon:T,onClick:E,children:k}),c[102]=k,c[103]=A);let j;c[104]!==C||c[105]!==A?(j=(0,$.jsxs)(_,{gap:`xs`,children:[C,A]}),c[104]=C,c[105]=A,c[106]=j):j=c[106],c[107]!==g||c[108]!==j?(Ae=(0,$.jsxs)(_,{justify:`between`,wrap:`wrap`,gap:`sm`,children:[g,j]}),c[107]=g,c[108]=j,c[109]=Ae):Ae=c[109],xe=Gr,Ee=te(we),c[36]=w,c[37]=R,c[38]=I,c[39]=D,c[40]=d,c[41]=x.filter,c[42]=x.status,c[43]=(Pe=ie.adminRoles)==null?void 0:Pe.edges,c[44]=P,c[45]=Z,c[46]=S,c[47]=v,c[48]=u,c[49]=O,c[50]=xe,c[51]=Ce,c[52]=we,c[53]=Te,c[54]=Ee,c[55]=De,c[56]=Oe,c[57]=ke,c[58]=Ae}else xe=c[50],Ce=c[51],we=c[52],Te=c[53],Ee=c[54],De=c[55],Oe=c[56],ke=c[57],Ae=c[58];let Fe=(t=ie.adminRoles)==null?void 0:t.count,Ie=I!==P,Le;c[110]===x.filter?Le=c[111]:(Le=L(x.filter)?null:JSON.stringify(x.filter),c[110]=x.filter,c[111]=Le);let Re;c[112]!==x.order||c[113]!==x.status||c[114]!==Le?(Re={status:x.status,filter:Le,order:x.order},c[112]=x.order,c[113]=x.status,c[114]=Le,c[115]=Re):Re=c[115];let He=Te==null?void 0:Te.id,Ue;c[116]!==xe||c[117]!==Ee||c[118]!==Fe||c[119]!==Ie||c[120]!==Re||c[121]!==He||c[122]!==g.current||c[123]!==g.pageSize?(Ue=(0,$.jsx)(xe,{rolesFrgmt:Ee,page:g.current,pageSize:g.pageSize,total:Fe,pending:Ie,viewParams:Re,selectedRoleId:He}),c[116]=xe,c[117]=Ee,c[118]=Fe,c[119]=Ie,c[120]=Re,c[121]=He,c[122]=g.current,c[123]=g.pageSize,c[124]=Ue):Ue=c[124];let We;c[125]===w?We=c[126]:(We=e=>w(Be(e)),c[125]=w,c[126]=We);let Ge=I!==P,Ke;c[127]===S?Ke=c[128]:(Ke=e=>{S({order:e})},c[127]=S,c[128]=Ke);let qe;if(c[129]!==((n=I.filter.status)==null||(n=n.in)==null?void 0:n[0])||c[130]!==ge||c[131]!==pe||c[132]!==Y||c[133]!==u){var Ye;qe=e=>{var t;let n=((t=I.filter.status)==null||(t=t.in)==null?void 0:t[0])===`DELETED`;return e.map(e=>e.key===`name`?{...e,render:(e,t)=>(0,$.jsx)(ze,{title:e,showActions:`always`,onTitleClick:()=>Y({roleDetail:t.id}),actions:F(n?[{key:`activate`,title:u(`rbac.Activate`),icon:(0,$.jsx)(X,{}),popConfirm:{title:u(`rbac.ActivateRole`),description:t.name,okText:u(`rbac.Activate`),cancelText:u(`button.Cancel`),onConfirm:()=>new Promise(e=>{ge(t),e()})}},{key:`purge`,title:u(`rbac.PurgeRole`),icon:(0,$.jsx)(le,{size:`1em`}),type:`danger`,onClick:()=>ye(t)}]:[{key:`deactivate`,title:u(`rbac.Deactivate`),icon:(0,$.jsx)(ue,{}),type:`danger`,popConfirm:{title:u(`rbac.DeactivateRole`),description:t.name,okText:u(`rbac.Deactivate`),cancelText:u(`button.Cancel`),okButtonProps:{danger:!0},onConfirm:()=>new Promise(e=>{pe(t),e()})}}])})}:e)},c[129]=(Ye=I.filter.status)==null||(Ye=Ye.in)==null?void 0:Ye[0],c[130]=ge,c[131]=pe,c[132]=Y,c[133]=u,c[134]=qe}else qe=c[134];let Xe=((r=ie.adminRoles)==null?void 0:r.count)??0,Ze;c[135]===v?Ze=c[136]:(Ze=(e,t)=>{v({current:e,pageSize:t})},c[135]=v,c[136]=Ze);let Qe;c[137]!==Xe||c[138]!==Ze||c[139]!==g.current||c[140]!==g.pageSize?(Qe={pageSize:g.pageSize,current:g.current,total:Xe,onChange:Ze},c[137]=Xe,c[138]=Ze,c[139]=g.current,c[140]=g.pageSize,c[141]=Qe):Qe=c[141];let $e;c[142]!==x.order||c[143]!==we||c[144]!==We||c[145]!==Ge||c[146]!==Ke||c[147]!==qe||c[148]!==Qe?($e=(0,$.jsx)(sr,{onLabelClick:We,rolesFrgmt:we,loading:Ge,order:x.order,onChangeOrder:Ke,customizeColumns:qe,pagination:Qe}),c[142]=x.order,c[143]=we,c[144]=We,c[145]=Ge,c[146]=Ke,c[147]=qe,c[148]=Qe,c[149]=$e):$e=c[149];let et;c[150]!==Ce||c[151]!==De||c[152]!==Oe||c[153]!==ke||c[154]!==Ae||c[155]!==Ue||c[156]!==$e?(et=(0,$.jsxs)(Ce,{direction:De,align:Oe,gap:ke,children:[Ae,Ue,$e]}),c[150]=Ce,c[151]=De,c[152]=Oe,c[153]=ke,c[154]=Ae,c[155]=Ue,c[156]=$e,c[157]=et):et=c[157];let tt;c[158]===O?tt=c[159]:(tt=e=>{oe(!1),e&&O()},c[158]=O,c[159]=tt);let nt;c[160]!==W||c[161]!==tt?(nt=(0,$.jsx)($n,{open:W,onRequestClose:tt}),c[160]=W,c[161]=tt,c[162]=nt):nt=c[162];let rt=!!Te,it;c[163]===Y?it=c[164]:(it=()=>Y({roleDetail:null}),c[163]=Y,c[164]=it);let st;c[165]!==Te||c[166]!==rt||c[167]!==it?(st=(0,$.jsx)(T,{children:(0,$.jsx)(rr,{open:rt,roleFrgmt:Te,onClose:it})}),c[165]=Te,c[166]=rt,c[167]=it,c[168]=st):st=c[168];let ct=!!G,lt;c[169]===G?lt=c[170]:(lt=G?[{key:G.id,label:G.name??``}]:[],c[169]=G,c[170]=lt);let ut;c[171]===u?ut=c[172]:(ut=u(`rbac.PurgeRole`),c[171]=u,c[172]=ut);let dt;c[173]===u?dt=c[174]:(dt=u(`general.Role`),c[173]=u,c[174]=dt);let ft=(G==null?void 0:G.name)??``,pt;c[175]!==V||c[176]!==B||c[177]!==U||c[178]!==G||c[179]!==u||c[180]!==O?(pt=()=>{if(G)return U({id:G.entityId}).then(()=>{B.success(u(`rbac.RolePurged`)),O(),K(null)}).catch(e=>{V.error(`Failed to purge role`,e),B.error((e==null?void 0:e.message)||u(`general.ErrorOccurred`)),K(null)})},c[175]=V,c[176]=B,c[177]=U,c[178]=G,c[179]=u,c[180]=O,c[181]=pt):pt=c[181];let mt;c[182]===Symbol.for(`react.memo_cache_sentinel`)?(mt=()=>K(null),c[182]=mt):mt=c[182];let ht;c[183]!==ct||c[184]!==lt||c[185]!==ut||c[186]!==dt||c[187]!==ft||c[188]!==pt?(ht=(0,$.jsx)(Se,{open:ct,items:lt,title:ut,target:dt,confirmText:ft,requireConfirmInput:!0,onOk:pt,onCancel:mt}),c[183]=ct,c[184]=lt,c[185]=ut,c[186]=dt,c[187]=ft,c[188]=pt,c[189]=ht):ht=c[189];let gt;return c[190]!==et||c[191]!==nt||c[192]!==st||c[193]!==ht?(gt=(0,$.jsxs)($.Fragment,{children:[et,nt,st,ht]}),c[190]=et,c[191]=nt,c[192]=st,c[193]=ht,c[194]=gt):gt=c[194],gt},Xr=()=>{"use memo";let e=(0,at.c)(23),{t}=de(),n,r;e[0]===Symbol.for(`react.memo_cache_sentinel`)?(n={tab:s(qr).withDefault(`roles`),status:o,order:o,filter:o,current:o,pageSize:o,roleDetail:o,presetDetail:o},r={history:`push`},e[0]=n,e[1]=r):(n=e[0],r=e[1]);let[i,c]=a(n,r),{tab:l}=i,u;e[2]===c?u=e[3]:(u=e=>{c({tab:e,status:null,order:null,filter:null,current:null,pageSize:null,roleDetail:null,presetDetail:null})},e[2]=c,e[3]=u);let d;e[4]===t?d=e[5]:(d=t(`rbac.Roles`),e[4]=t,e[5]=d);let f;e[6]===d?f=e[7]:(f={key:`roles`,label:d},e[6]=d,e[7]=f);let p;e[8]===t?p=e[9]:(p=t(`rbac.Presets`),e[8]=t,e[9]=p);let m;e[10]===p?m=e[11]:(m={key:`presets`,label:p},e[10]=p,e[11]=m);let h;e[12]!==f||e[13]!==m?(h=[f,m],e[12]=f,e[13]=m,e[14]=h):h=e[14];let _;e[15]===Symbol.for(`react.memo_cache_sentinel`)?(_=(0,$.jsx)(g,{rows:4}),e[15]=_):_=e[15];let v;e[16]===l?v=e[17]:(v=(0,$.jsx)(Q.Suspense,{fallback:_,children:l===`presets`?(0,$.jsx)(Rr,{}):(0,$.jsx)(Yr,{})}),e[16]=l,e[17]=v);let y;return e[18]!==v||e[19]!==u||e[20]!==h||e[21]!==l?(y=(0,$.jsx)(z,{activeTabKey:l,onTabChange:u,tabList:h,children:v}),e[18]=v,e[19]=u,e[20]=h,e[21]=l,e[22]=y):y=e[22],y};function Zr(e){return e}function Qr(e){return e==null?void 0:e.node}export{Xr as default};

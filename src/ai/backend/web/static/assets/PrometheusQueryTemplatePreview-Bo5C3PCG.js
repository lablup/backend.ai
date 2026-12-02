import{a as e}from"./rolldown-runtime-BWaJ3C7D.js";import{Ct as t,L as n,pr as r}from"./icons-Cm6SihIr.js";import{t as i}from"./compiler-runtime-B6mv2hSz.js";import{t as a}from"./jsx-runtime-BapUIyWk.js";import{$t as o,Mt as s,Ut as c,_t as l,at as u,q as d}from"./lodash-DTqlnsfv.js";/* empty css            */import{t as f}from"./BAIFlex-BfQDEWcp.js";import{t as p}from"./useTranslation-CYXq39wS.js";import{t as m}from"./useBAIi18n-B2qdeZuC.js";import{t as h}from"./BAIButton-BBp1ft4b.js";import{r as ee}from"./hooks-Bw9Y422o.js";import{t as g}from"./react-relay-B0k9xlR3.js";import{t as _}from"./useControllableValue-dx0_sNt7.js";import{n as te,t as v}from"./usePaginatedQuery-DU0lRzcD.js";import{o as y}from"./helper-C9nxObhH.js";import{t as b}from"./BAIText-WpGROU8L.js";import{t as x}from"./BAIComplexSelect-x42xCsH3.js";import{d as S}from"./FolderExplorerOpener-BMrOM8wp.js";var ne=i(),C=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`id`},{defaultValue:null,kind:`LocalArgument`,name:`skip`}],t=[{condition:`skip`,kind:`Condition`,passingValue:!1,selections:[{alias:null,args:[{kind:`Variable`,name:`id`,variableName:`id`}],concreteType:`RuntimeVariant`,kind:`LinkedField`,name:`runtimeVariant`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`readsVfolderConfigFiles`,storageKey:null}],storageKey:null}]}];return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`BAIRuntimeVariantSelectValueQuery`,selections:t,type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`BAIRuntimeVariantSelectValueQuery`,selections:t},params:{cacheID:`4214ff207cb6641360fac2aa5a5cf176`,id:null,metadata:{},name:`BAIRuntimeVariantSelectValueQuery`,operationKind:`query`,text:`query BAIRuntimeVariantSelectValueQuery(
  $id: UUID!
  $skip: Boolean!
) {
  runtimeVariant(id: $id) @skip(if: $skip) {
    id
    entityId
    name
    readsVfolderConfigFiles @since(version: "26.8.0")
  }
}
`}}})();C.hash=`8037dc81ff8034d5163dd318c6bd5325`;var w=(function(){var e={defaultValue:null,kind:`LocalArgument`,name:`filter`},t={defaultValue:null,kind:`LocalArgument`,name:`limit`},n={defaultValue:null,kind:`LocalArgument`,name:`offset`},r=[{alias:null,args:[{kind:`Variable`,name:`filter`,variableName:`filter`},{kind:`Variable`,name:`limit`,variableName:`limit`},{kind:`Variable`,name:`offset`,variableName:`offset`},{kind:`Literal`,name:`orderBy`,value:[{direction:`ASC`,field:`NAME`}]}],concreteType:`RuntimeVariantConnection`,kind:`LinkedField`,name:`runtimeVariants`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`count`,storageKey:null},{alias:null,args:null,concreteType:`RuntimeVariantEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`RuntimeVariant`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`readsVfolderConfigFiles`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:[e,t,n],kind:`Fragment`,metadata:null,name:`BAIRuntimeVariantSelectPaginatedQuery`,selections:r,type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[n,t,e],kind:`Operation`,name:`BAIRuntimeVariantSelectPaginatedQuery`,selections:r},params:{cacheID:`7e97f307f159a14a6cd7feac4967275e`,id:null,metadata:{},name:`BAIRuntimeVariantSelectPaginatedQuery`,operationKind:`query`,text:`query BAIRuntimeVariantSelectPaginatedQuery(
  $offset: Int!
  $limit: Int!
  $filter: RuntimeVariantFilter
) {
  runtimeVariants(offset: $offset, limit: $limit, filter: $filter, orderBy: [{field: NAME, direction: "ASC"}]) {
    count
    edges {
      node {
        id
        entityId
        name
        readsVfolderConfigFiles @since(version: "26.8.0")
      }
    }
  }
}
`}}})();w.hash=`2c40f4d14bfdfd9e4a20305a7c93b842`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.

BAIRuntimeVariantSelect — ticket-27 Astryx sibling of
`BAIRuntimeVariantSelect`, built on `BAIComplexSelect` (ticket 26).

FRONTIER RULE (MIGRATION-SPEC §0 "번역 프런티어" / 래퍼 정책): the antd
`BAIRuntimeVariantSelect` is NOT touched. It keeps serving every unmigrated
call site until this wrapper's last consumer is converted. This file's OUTER
value contract is deliberately the same plain key (`string | undefined`) the
antd wrapper exposes today — `labelInValue` lives strictly between this
wrapper and `BAIComplexSelect`.

Single-value only: the antd original never handled `mode="multiple"` in its
`onChange`, so this sibling keeps that same single-value assumption.

PILOT-DECISIONs: none. The antd original used no `optionRender` /
`labelRender` / `onClickVFolder`-style rich rendering, so there is nothing
beyond the standard `notFoundContent={<Skeleton.Input/>}` drop (P26-7) to
record here.
*/
var T=e(r(),1),re=g(),E=a(),D=e=>{"use memo";var t;let n=(0,ne.c)(59),r,i,a,f,p;n[0]===e?(r=n[1],i=n[2],a=n[3],f=n[4],p=n[5]):({onResolvedVariantsChange:a,onResolvedNamesChange:i,isLoading:r,ref:f,...p}=e,n[0]=e,n[1]=r,n[2]=i,n[3]=a,n[4]=f,n[5]=p);let{t:h}=m(),g;n[6]===Symbol.for(`react.memo_cache_sentinel`)?(g={valuePropName:`value`,trigger:`onChange`},n[6]=g):g=n[6];let[b,S]=_(p,g),D;n[7]===Symbol.for(`react.memo_cache_sentinel`)?(D={valuePropName:`open`,trigger:`onOpenChange`,defaultValuePropName:`defaultOpen`},n[7]=D):D=n[7];let[ae,O]=_(p,D),ue=(0,T.useDeferredValue)(ae),[k,de]=(0,T.useState)(``),A=te(k),[fe,pe]=(0,T.useTransition)(),[me,j]=ee(),M=(0,T.useDeferredValue)(me),N=(0,T.useDeferredValue)(b),P;n[8]===N?P=n[9]:(P=N?y(c(N)):``,n[8]=N,n[9]=P);let F=P,he=!F,I;n[10]!==F||n[11]!==he?(I={id:F,skip:he},n[10]=F,n[11]=he,n[12]=I):I=n[12];let ge=F?`store-or-network`:`store-only`,L;n[13]!==M||n[14]!==ge?(L={fetchPolicy:ge,fetchKey:M},n[13]=M,n[14]=ge,n[15]=L):L=n[15];let{runtimeVariant:R}=(0,re.useLazyLoadQuery)(C,I,L),z;n[16]===A?z=n[17]:(z=A?{name:{iContains:A}}:null,n[16]=A,n[17]=z);let _e=z,B;n[18]===Symbol.for(`react.memo_cache_sentinel`)?(B={limit:20},n[18]=B):B=n[18];let V;n[19]===_e?V=n[20]:(V={filter:_e},n[19]=_e,n[20]=V);let ve=ue?`network-only`:`store-only`,H;n[21]!==M||n[22]!==ve?(H={fetchPolicy:ve,fetchKey:M},n[21]=M,n[22]=ve,n[23]=H):H=n[23];let U;n[24]===Symbol.for(`react.memo_cache_sentinel`)?(U={getTotal:ie,getItem:oe,getId:se},n[24]=U):U=n[24];let{paginationData:W,result:ye,loadNext:be,isLoadingNext:xe}=v(w,B,V,H,U),G,K;n[25]===j?(G=n[26],K=n[27]):(G=()=>({refetch:()=>{pe(()=>{j()})}}),K=[j,pe],n[25]=j,n[26]=G,n[27]=K),(0,T.useImperativeHandle)(f,G,K);let q;n[28]!==i||n[29]!==a||n[30]!==W||n[31]!==R?(q=()=>{if(!a&&!i)return;let e={};R!=null&&R.entityId&&R.name&&(e[R.entityId]={name:R.name,readsVfolderConfigFiles:R.readsVfolderConfigFiles??R.name===`custom`});for(let t of W??[])t!=null&&t.entityId&&t.name&&(e[t.entityId]={name:t.name,readsVfolderConfigFiles:t.readsVfolderConfigFiles??t.name===`custom`});u(e)||(a==null||a(e),i==null||i(d(e,ce)))},n[28]=i,n[29]=a,n[30]=W,n[31]=R,n[32]=q):q=n[32];let Se=(0,T.useEffectEvent)(q),J;n[33]===Se?J=n[34]:(J=()=>{Se()},n[33]=Se,n[34]=J);let Y;n[35]!==W||n[36]!==R?(Y=[R,W],n[35]=W,n[36]=R,n[37]=Y):Y=n[37],(0,T.useEffect)(J,Y);let X;n[38]===W?X=n[39]:(X=s(l(W,le)),n[38]=W,n[39]=X);let Ce=X,Z;n[40]!==N||n[41]!==(R==null?void 0:R.name)?(Z=N?{label:(R==null?void 0:R.name)??c(N),value:c(N)}:null,n[40]=N,n[41]=R==null?void 0:R.name,n[42]=Z):Z=n[42];let we=Z,Q;n[43]===h?Q=n[44]:(Q=h(`comp:BAIRuntimeVariantSelect.SelectRuntimeVariant`),n[43]=h,n[44]=Q);let Te=r||b!==N||k!==A||fe,Ee=((t=ye.runtimeVariants)==null?void 0:t.count)??void 0,$;n[45]===S?$=n[46]:($=e=>{let t=o(e)?e[0]:e;S(t==null?void 0:t.value,t??void 0)},n[45]=S,n[46]=$);let De;return n[47]!==xe||n[48]!==we||n[49]!==be||n[50]!==Ce||n[51]!==k||n[52]!==p||n[53]!==O||n[54]!==Q||n[55]!==Te||n[56]!==Ee||n[57]!==$?(De=(0,E.jsx)(x,{placeholder:Q,...p,isLoading:Te,isLoadingNext:xe,total:Ee,options:Ce,value:we,onChange:$,searchValue:k,onSearch:de,onOpenChange:O,endReached:be}),n[47]=xe,n[48]=we,n[49]=be,n[50]=Ce,n[51]=k,n[52]=p,n[53]=O,n[54]=Q,n[55]=Te,n[56]=Ee,n[57]=$,n[58]=De):De=n[58],De};function ie(e){var t;return((t=e.runtimeVariants)==null?void 0:t.count)??void 0}function ae(e){return e==null?void 0:e.node}function oe(e){var t;return(t=e.runtimeVariants)==null||(t=t.edges)==null?void 0:t.map(ae)}function se(e){return e==null?void 0:e.id}function ce(e){return e.name}function le(e){let t=e==null?void 0:e.entityId;return t?{value:t,label:(e==null?void 0:e.name)??t}:null}var O=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`queryTemplate`}],t=[{alias:null,args:[{fields:[{kind:`Variable`,name:`queryTemplate`,variableName:`queryTemplate`}],kind:`ObjectValue`,name:`input`}],concreteType:`QueryDefinitionExecuteResult`,kind:`LinkedField`,name:`adminPreviewPrometheusQueryPreset`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`status`,storageKey:null},{alias:null,args:null,concreteType:`QueryDefinitionMetricResult`,kind:`LinkedField`,name:`result`,plural:!0,selections:[{alias:null,args:null,concreteType:`QueryDefinitionMetricResultValue`,kind:`LinkedField`,name:`values`,plural:!0,selections:[{alias:null,args:null,kind:`ScalarField`,name:`timestamp`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`value`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`PrometheusQueryTemplatePreviewQuery`,selections:t,type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`PrometheusQueryTemplatePreviewQuery`,selections:t},params:{cacheID:`0f242107d6502f88118101fae35c21f5`,id:null,metadata:{},name:`PrometheusQueryTemplatePreviewQuery`,operationKind:`query`,text:`query PrometheusQueryTemplatePreviewQuery(
  $queryTemplate: String!
) {
  adminPreviewPrometheusQueryPreset(input: {queryTemplate: $queryTemplate}) {
    status
    result {
      values {
        timestamp
        value
      }
    }
  }
}
`}}})();O.hash=`fea104d590115a6372f88fc47d4a0607`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var ue=800,k=e=>{"use memo";let n=(0,ne.c)(11),{queryTemplate:r}=e,{t:i}=p(),a;n[0]===r?a=n[1]:(a=[r],n[0]=r,n[1]=a);let o;n[2]===i?o=n[3]:(o=e=>{let{error:t}=e;return(0,E.jsx)(f,{gap:`xxs`,children:(0,E.jsx)(b,{type:`danger`,children:pe(t,i(`autoScalingRule.QueryExecutionFailed`))})})},n[2]=i,n[3]=o);let s;n[4]===Symbol.for(`react.memo_cache_sentinel`)?(s=(0,E.jsx)(t,{className:`bai-icon-spin`,size:`1em`}),n[4]=s):s=n[4];let c;n[5]===r?c=n[6]:(c=(0,E.jsx)(T.Suspense,{fallback:s,children:(0,E.jsx)(de,{queryTemplate:r})}),n[5]=r,n[6]=c);let l;return n[7]!==a||n[8]!==o||n[9]!==c?(l=(0,E.jsx)(S,{resetKeys:a,fallbackRender:o,children:c}),n[7]=a,n[8]=o,n[9]=c,n[10]=l):l=n[10],l},de=e=>{"use memo";let r=(0,ne.c)(21),{queryTemplate:i}=e,{t:a}=p(),o;r[0]===i?o=r[1]:(o=i.trim(),r[0]=i,r[1]=o);let s=o,c;r[2]===Symbol.for(`react.memo_cache_sentinel`)?(c={wait:ue},r[2]=c):c=r[2];let l=te(s,c),[u,d]=ee(),m=(0,T.useDeferredValue)(u),g;r[3]===l?g=r[4]:(g={queryTemplate:l},r[3]=l,r[4]=g);let _=l?`network-only`:`store-only`,v;r[5]!==m||r[6]!==_?(v={fetchPolicy:_,fetchKey:m},r[5]=m,r[6]=_,r[7]=v):v=r[7];let{adminPreviewPrometheusQueryPreset:y}=(0,re.useLazyLoadQuery)(O,g,v),x=!!l&&(y==null?void 0:y.status)!==`success`,S;r[8]!==(y==null?void 0:y.result)||r[9]!==x||r[10]!==a?(S=x?null:fe(y==null?void 0:y.result,a),r[8]=y==null?void 0:y.result,r[9]=x,r[10]=a,r[11]=S):S=r[11];let C=S,w;return r[12]!==m||r[13]!==u||r[14]!==l||r[15]!==x||r[16]!==a||r[17]!==s||r[18]!==d||r[19]!==C?(w=l===s?l?x?(0,E.jsx)(f,{gap:`xxs`,children:(0,E.jsx)(b,{type:`danger`,children:a(`autoScalingRule.QueryExecutionFailed`)})}):(0,E.jsxs)(f,{gap:`xxs`,children:[(0,E.jsxs)(b,{type:`secondary`,children:[a(`autoScalingRule.CurrentValue`),`:`]}),(0,E.jsx)(b,{type:`secondary`,children:C??a(`autoScalingRule.NoDataAvailable`)}),(0,E.jsx)(h,{type:`link`,size:`small`,icon:(0,E.jsx)(n,{size:`1em`}),loading:u!==m,onClick:()=>d(),title:a(`autoScalingRule.RefreshPreview`),"aria-label":a(`autoScalingRule.RefreshPreview`)})]}):null:(0,E.jsx)(t,{className:`bai-icon-spin`,size:`1em`}),r[12]=m,r[13]=u,r[14]=l,r[15]=x,r[16]=a,r[17]=s,r[18]=d,r[19]=C,r[20]=w):w=r[20],w},A=e=>{let t=parseFloat(e);return isNaN(t)?e:(Math.round(t*100)/100).toString()},fe=(e=[],t)=>{if(e.length===1){let t=e[0].values,n=t.length>0?t[t.length-1].value:null;return n==null?null:A(n)}if(e.length>1){let n=e[0].values,r=n.length>0?n[n.length-1].value:null;return r==null?null:t(`autoScalingRule.MultipleSeriesResult`,{count:e.length,value:A(r)})}return null},pe=(e,t)=>{if(!(e instanceof Error))return t;let n=e.message.indexOf(`got error(s): `);if(n===-1)return e.message||t;let r=e.message.slice(n+14),i=r.indexOf(`See the error`);return(i===-1?r:r.slice(0,i)).trim()||t};export{D as n,k as t};

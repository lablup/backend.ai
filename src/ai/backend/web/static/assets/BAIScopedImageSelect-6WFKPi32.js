import{a as e}from"./rolldown-runtime-BWaJ3C7D.js";import{a as t,i as n,r}from"./framework-CVPMN6D0.js";import{Sr as i,Yt as ee,cr as a,kn as o,qt as s,wt as c,xt as te}from"./ui-DN0-KC5t.js";import{H as ne,vt as re}from"./lodash-sjKXaic9.js";import{t as l}from"./relay-B3Lw2zIC.js";import{t as ie}from"./BAIComplexSelect-7InRgtk5.js";import{t as ae}from"./BAIImageNodeSimpleTagV2-B0JSntEv.js";var oe=n(),se=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`ids`},{defaultValue:null,kind:`LocalArgument`,name:`scope`},{defaultValue:null,kind:`LocalArgument`,name:`skipSelected`}],t=[{condition:`skipSelected`,kind:`Condition`,passingValue:!1,selections:[{alias:null,args:[{fields:[{fields:[{kind:`Variable`,name:`in`,variableName:`ids`}],kind:`ObjectValue`,name:`id`}],kind:`ObjectValue`,name:`filter`},{kind:`Literal`,name:`limit`,value:100},{kind:`Variable`,name:`scope`,variableName:`scope`}],concreteType:`ImageV2Connection`,kind:`LinkedField`,name:`scopedImagesV2`,plural:!1,selections:[{alias:null,args:null,concreteType:`ImageV2Edge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`ImageV2`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},{alias:null,args:null,concreteType:`ImageV2IdentityInfo`,kind:`LinkedField`,name:`identity`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`canonicalName`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`architecture`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}]}];return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`BAIScopedImageSelectValueQuery`,selections:t,type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`BAIScopedImageSelectValueQuery`,selections:t},params:{cacheID:`e5d920d894b54dab01c081ce017530ae`,id:null,metadata:{},name:`BAIScopedImageSelectValueQuery`,operationKind:`query`,text:`query BAIScopedImageSelectValueQuery(
  $ids: [UUID!]
  $scope: ImageSearchScope!
  $skipSelected: Boolean!
) {
  scopedImagesV2(scope: $scope, filter: {id: {in: $ids}}, limit: 100) @skip(if: $skipSelected) {
    edges {
      node {
        id
        entityId
        identity {
          canonicalName
          architecture
        }
      }
    }
  }
}
`}}})();se.hash=`b561b4e248e4232d7cbe02fa1199f2f5`;var ce=(function(){var e={defaultValue:null,kind:`LocalArgument`,name:`filter`},t={defaultValue:null,kind:`LocalArgument`,name:`limit`},n={defaultValue:null,kind:`LocalArgument`,name:`offset`},r={defaultValue:null,kind:`LocalArgument`,name:`scope`},i=[{kind:`Variable`,name:`filter`,variableName:`filter`},{kind:`Variable`,name:`limit`,variableName:`limit`},{kind:`Variable`,name:`offset`,variableName:`offset`},{kind:`Literal`,name:`orderBy`,value:[{direction:`ASC`,field:`NAME`}]},{kind:`Variable`,name:`scope`,variableName:`scope`}],ee={alias:null,args:null,kind:`ScalarField`,name:`count`,storageKey:null},a={alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},o={alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},s={alias:null,args:null,concreteType:`ImageV2IdentityInfo`,kind:`LinkedField`,name:`identity`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`canonicalName`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`architecture`,storageKey:null}],storageKey:null},c=[{alias:null,args:null,kind:`ScalarField`,name:`key`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`value`,storageKey:null}];return{fragment:{argumentDefinitions:[e,t,n,r],kind:`Fragment`,metadata:null,name:`BAIScopedImageSelectPaginatedQuery`,selections:[{alias:null,args:i,concreteType:`ImageV2Connection`,kind:`LinkedField`,name:`scopedImagesV2`,plural:!1,selections:[ee,{alias:null,args:null,concreteType:`ImageV2Edge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`ImageV2`,kind:`LinkedField`,name:`node`,plural:!1,selections:[a,o,s,{args:null,kind:`FragmentSpread`,name:`BAIImageNodeSimpleTagV2Fragment`}],storageKey:null}],storageKey:null}],storageKey:null}],type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[n,t,e,r],kind:`Operation`,name:`BAIScopedImageSelectPaginatedQuery`,selections:[{alias:null,args:i,concreteType:`ImageV2Connection`,kind:`LinkedField`,name:`scopedImagesV2`,plural:!1,selections:[ee,{alias:null,args:null,concreteType:`ImageV2Edge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`ImageV2`,kind:`LinkedField`,name:`node`,plural:!1,selections:[a,o,s,{alias:null,args:null,concreteType:`ImageV2MetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[{alias:null,args:null,concreteType:`ImageV2TagEntry`,kind:`LinkedField`,name:`tags`,plural:!0,selections:c,storageKey:null},{alias:null,args:null,concreteType:`ImageV2LabelEntry`,kind:`LinkedField`,name:`labels`,plural:!0,selections:c,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}]},params:{cacheID:`f8ee299e7abdec064da93cb5d849f2cd`,id:null,metadata:{},name:`BAIScopedImageSelectPaginatedQuery`,operationKind:`query`,text:`query BAIScopedImageSelectPaginatedQuery(
  $offset: Int!
  $limit: Int!
  $filter: ImageV2Filter
  $scope: ImageSearchScope!
) {
  scopedImagesV2(scope: $scope, offset: $offset, limit: $limit, filter: $filter, orderBy: [{field: NAME, direction: ASC}]) {
    count
    edges {
      node {
        id
        entityId
        identity {
          canonicalName
          architecture
        }
        ...BAIImageNodeSimpleTagV2Fragment
      }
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
`}}})();ce.hash=`e5ee326b12a20aacacaf3cba0ddc10a4`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.

BAIScopedImageSelect — Relay-paginated, id-valued image select over
`scopedImagesV2` (ADR 0012). The value is the image UUID; options are
labelled `"<canonicalName>@<architecture>"`, and a selected id missing from
the loaded pages falls back to the UUID as its label.
*/
var u=e(t(),1),le=l(),ue=r(),de=e=>e.trim().replace(/@[^@/:]*$/,``).trimEnd(),d=e=>{"use memo";var t,n;let r=(0,oe.c)(55),l,d,f,p,m,h;r[0]===e?(l=r[1],d=r[2],f=r[3],p=r[4],m=r[5],h=r[6]):({filter:l,scope:p,multiple:h,isLoading:d,ref:f,...m}=e,r[0]=e,r[1]=l,r[2]=d,r[3]=f,r[4]=p,r[5]=m,r[6]=h);let g=h!==void 0&&h,{t:_}=o(),v;r[7]===Symbol.for(`react.memo_cache_sentinel`)?(v={valuePropName:`value`,trigger:`onChange`},r[7]=v):v=r[7];let[ye,y]=s(m,v),b;r[8]===Symbol.for(`react.memo_cache_sentinel`)?(b={valuePropName:`open`,trigger:`onOpenChange`,defaultValuePropName:`defaultOpen`},r[8]=b):b=r[8];let[be,x]=s(m,b),xe=(0,u.useDeferredValue)(be),[S,Se]=(0,u.useState)(``),C=te(S),w;r[9]===C?w=r[10]:(w=de(C),r[9]=C,r[10]=w);let T=w,[Ce,we]=(0,u.useTransition)(),[Te,E]=c(),D=(0,u.useDeferredValue)(Te),O=(0,u.useDeferredValue)(ye),k;r[11]===O?k=r[12]:(k=O??[],r[11]=O,r[12]=k);let A=i(re(k)),j=A.length?`store-or-network`:`store-only`,M;r[13]!==D||r[14]!==j?(M={fetchPolicy:j,fetchKey:D},r[13]=D,r[14]=j,r[15]=M):M=r[15];let Ee=(0,le.useLazyLoadQuery)(se,{ids:A,scope:p,skipSelected:A.length===0},M),De=ne(i(a((t=Ee.scopedImagesV2)==null?void 0:t.edges,fe)),pe),N;r[16]===Symbol.for(`react.memo_cache_sentinel`)?(N={limit:20},r[16]=N):N=r[16];let P;r[17]===l?P=r[18]:(P=l??{},r[17]=l,r[18]=P);let F;r[19]===T?F=r[20]:(F=T?{name:{contains:T}}:{},r[19]=T,r[20]=F);let I;r[21]!==F||r[22]!==P?(I={...P,...F},r[21]=F,r[22]=P,r[23]=I):I=r[23];let L;r[24]!==p||r[25]!==I?(L={scope:p,filter:I},r[24]=p,r[25]=I,r[26]=L):L=r[26];let R=xe?`network-only`:`store-only`,z;r[27]!==D||r[28]!==R?(z={fetchPolicy:R,fetchKey:D},r[27]=D,r[28]=R,r[29]=z):z=r[29];let B;r[30]===Symbol.for(`react.memo_cache_sentinel`)?(B={getTotal:me,getItem:he,getId:ge},r[30]=B):B=r[30];let{paginationData:V,result:Oe,loadNext:H,isLoadingNext:U}=ee(ce,N,L,z,B),W,G;r[31]===E?(W=r[32],G=r[33]):(W=()=>({refetch:()=>{we(()=>{E()})}}),G=[E,we],r[31]=E,r[32]=W,r[33]=G),(0,u.useImperativeHandle)(f,W,G);let ke=_e,K;if(r[34]!==V){let e;r[36]===Symbol.for(`react.memo_cache_sentinel`)?(e=e=>{let t=e==null?void 0:e.entityId;return t?{value:t,label:ke(e==null?void 0:e.identity),labelContent:e?(0,ue.jsx)(ae,{imageFrgmt:e,copyable:!1}):void 0}:null},r[36]=e):e=r[36],K=i(a(V,e)),r[34]=V,r[35]=K}else K=r[35];let q=K,J;bb0:{let e=a(A,e=>{let t=De[e];return{label:t?ke(t.identity):e,value:e}});if(g){J=e;break bb0}J=e[0]??null}let Y=J,X;r[37]===_?X=r[38]:(X=_(`comp:BAIImageSelect.SelectImage`),r[37]=_,r[38]=X);let Z=d||ye!==O||S!==C||Ce,Ae=((n=Oe.scopedImagesV2)==null?void 0:n.count)??void 0,Q;r[39]!==g||r[40]!==y?(Q=e=>{let t=i(re(e??[])),n=a(t,ve);y(g?n:n[0],g?t:t[0])},r[39]=g,r[40]=y,r[41]=Q):Q=r[41];let $;return r[42]!==U||r[43]!==Y||r[44]!==H||r[45]!==g||r[46]!==q||r[47]!==S||r[48]!==m||r[49]!==x||r[50]!==X||r[51]!==Z||r[52]!==Ae||r[53]!==Q?($=(0,ue.jsx)(ie,{placeholder:X,...m,multiple:g,isLoading:Z,isLoadingNext:U,total:Ae,options:q,value:Y,onChange:Q,searchValue:S,onSearch:Se,onOpenChange:x,endReached:H}),r[42]=U,r[43]=Y,r[44]=H,r[45]=g,r[46]=q,r[47]=S,r[48]=m,r[49]=x,r[50]=X,r[51]=Z,r[52]=Ae,r[53]=Q,r[54]=$):$=r[54],$};function fe(e){return e==null?void 0:e.node}function pe(e){return e.entityId}function me(e){var t;return((t=e.scopedImagesV2)==null?void 0:t.count)??void 0}function f(e){return e==null?void 0:e.node}function he(e){var t;return(t=e.scopedImagesV2)==null||(t=t.edges)==null?void 0:t.map(f)}function ge(e){return e==null?void 0:e.entityId}function _e(e){return e?`${e.canonicalName}@${e.architecture}`:``}function ve(e){return e.value}export{d as t};

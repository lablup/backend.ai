import{a as e}from"./rolldown-runtime-BWaJ3C7D.js";import{pr as t}from"./icons-Cm6SihIr.js";import{t as n}from"./compiler-runtime-B6mv2hSz.js";import{t as r}from"./jsx-runtime-BapUIyWk.js";import{It as i,J as a,Mt as o,_t as s}from"./lodash-DTqlnsfv.js";import{t as c}from"./useBAIi18n-B2qdeZuC.js";import{r as l}from"./hooks-Bw9Y422o.js";import{t as u}from"./react-relay-B0k9xlR3.js";import{t as ee}from"./useControllableValue-dx0_sNt7.js";import{n as te,t as ne}from"./usePaginatedQuery-DU0lRzcD.js";import{t as re}from"./BAIComplexSelect-x42xCsH3.js";import{t as ie}from"./BAIImageNodeSimpleTagV2-WIV4l7L_.js";var ae=n(),oe=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`ids`},{defaultValue:null,kind:`LocalArgument`,name:`scope`},{defaultValue:null,kind:`LocalArgument`,name:`skipSelected`}],t=[{condition:`skipSelected`,kind:`Condition`,passingValue:!1,selections:[{alias:null,args:[{fields:[{fields:[{kind:`Variable`,name:`in`,variableName:`ids`}],kind:`ObjectValue`,name:`id`}],kind:`ObjectValue`,name:`filter`},{kind:`Literal`,name:`limit`,value:100},{kind:`Variable`,name:`scope`,variableName:`scope`}],concreteType:`ImageV2Connection`,kind:`LinkedField`,name:`scopedImagesV2`,plural:!1,selections:[{alias:null,args:null,concreteType:`ImageV2Edge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`ImageV2`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},{alias:null,args:null,concreteType:`ImageV2IdentityInfo`,kind:`LinkedField`,name:`identity`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`canonicalName`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`architecture`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}]}];return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`BAIScopedImageSelectValueQuery`,selections:t,type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`BAIScopedImageSelectValueQuery`,selections:t},params:{cacheID:`e5d920d894b54dab01c081ce017530ae`,id:null,metadata:{},name:`BAIScopedImageSelectValueQuery`,operationKind:`query`,text:`query BAIScopedImageSelectValueQuery(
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
`}}})();oe.hash=`b561b4e248e4232d7cbe02fa1199f2f5`;var se=(function(){var e={defaultValue:null,kind:`LocalArgument`,name:`filter`},t={defaultValue:null,kind:`LocalArgument`,name:`limit`},n={defaultValue:null,kind:`LocalArgument`,name:`offset`},r={defaultValue:null,kind:`LocalArgument`,name:`scope`},i=[{kind:`Variable`,name:`filter`,variableName:`filter`},{kind:`Variable`,name:`limit`,variableName:`limit`},{kind:`Variable`,name:`offset`,variableName:`offset`},{kind:`Literal`,name:`orderBy`,value:[{direction:`ASC`,field:`NAME`}]},{kind:`Variable`,name:`scope`,variableName:`scope`}],a={alias:null,args:null,kind:`ScalarField`,name:`count`,storageKey:null},o={alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},s={alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},c={alias:null,args:null,concreteType:`ImageV2IdentityInfo`,kind:`LinkedField`,name:`identity`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`canonicalName`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`architecture`,storageKey:null}],storageKey:null},l=[{alias:null,args:null,kind:`ScalarField`,name:`key`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`value`,storageKey:null}];return{fragment:{argumentDefinitions:[e,t,n,r],kind:`Fragment`,metadata:null,name:`BAIScopedImageSelectPaginatedQuery`,selections:[{alias:null,args:i,concreteType:`ImageV2Connection`,kind:`LinkedField`,name:`scopedImagesV2`,plural:!1,selections:[a,{alias:null,args:null,concreteType:`ImageV2Edge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`ImageV2`,kind:`LinkedField`,name:`node`,plural:!1,selections:[o,s,c,{args:null,kind:`FragmentSpread`,name:`BAIImageNodeSimpleTagV2Fragment`}],storageKey:null}],storageKey:null}],storageKey:null}],type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[n,t,e,r],kind:`Operation`,name:`BAIScopedImageSelectPaginatedQuery`,selections:[{alias:null,args:i,concreteType:`ImageV2Connection`,kind:`LinkedField`,name:`scopedImagesV2`,plural:!1,selections:[a,{alias:null,args:null,concreteType:`ImageV2Edge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`ImageV2`,kind:`LinkedField`,name:`node`,plural:!1,selections:[o,s,c,{alias:null,args:null,concreteType:`ImageV2MetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[{alias:null,args:null,concreteType:`ImageV2TagEntry`,kind:`LinkedField`,name:`tags`,plural:!0,selections:l,storageKey:null},{alias:null,args:null,concreteType:`ImageV2LabelEntry`,kind:`LinkedField`,name:`labels`,plural:!0,selections:l,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}]},params:{cacheID:`f8ee299e7abdec064da93cb5d849f2cd`,id:null,metadata:{},name:`BAIScopedImageSelectPaginatedQuery`,operationKind:`query`,text:`query BAIScopedImageSelectPaginatedQuery(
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
`}}})();se.hash=`e5ee326b12a20aacacaf3cba0ddc10a4`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.

BAIScopedImageSelect — Relay-paginated, id-valued image select over
`scopedImagesV2` (ADR 0012). The value is the image UUID; options are
labelled `"<canonicalName>@<architecture>"`, and a selected id missing from
the loaded pages falls back to the UUID as its label.
*/
var d=e(t(),1),ce=u(),le=r(),ue=e=>e.trim().replace(/@[^@/:]*$/,``).trimEnd(),f=e=>{"use memo";var t,n;let r=(0,ae.c)(55),u,f,p,m,h,g;r[0]===e?(u=r[1],f=r[2],p=r[3],m=r[4],h=r[5],g=r[6]):({filter:u,scope:m,multiple:g,isLoading:f,ref:p,...h}=e,r[0]=e,r[1]=u,r[2]=f,r[3]=p,r[4]=m,r[5]=h,r[6]=g);let _=g!==void 0&&g,{t:v}=c(),y;r[7]===Symbol.for(`react.memo_cache_sentinel`)?(y={valuePropName:`value`,trigger:`onChange`},r[7]=y):y=r[7];let[ve,b]=ee(h,y),x;r[8]===Symbol.for(`react.memo_cache_sentinel`)?(x={valuePropName:`open`,trigger:`onOpenChange`,defaultValuePropName:`defaultOpen`},r[8]=x):x=r[8];let[ye,S]=ee(h,x),be=(0,d.useDeferredValue)(ye),[C,xe]=(0,d.useState)(``),w=te(C),T;r[9]===w?T=r[10]:(T=ue(w),r[9]=w,r[10]=T);let E=T,[Se,Ce]=(0,d.useTransition)(),[we,D]=l(),O=(0,d.useDeferredValue)(we),k=(0,d.useDeferredValue)(ve),A;r[11]===k?A=r[12]:(A=k??[],r[11]=k,r[12]=A);let j=o(i(A)),M=j.length?`store-or-network`:`store-only`,N;r[13]!==O||r[14]!==M?(N={fetchPolicy:M,fetchKey:O},r[13]=O,r[14]=M,r[15]=N):N=r[15];let Te=(0,ce.useLazyLoadQuery)(oe,{ids:j,scope:m,skipSelected:j.length===0},N),Ee=a(o(s((t=Te.scopedImagesV2)==null?void 0:t.edges,de)),fe),P;r[16]===Symbol.for(`react.memo_cache_sentinel`)?(P={limit:20},r[16]=P):P=r[16];let F;r[17]===u?F=r[18]:(F=u??{},r[17]=u,r[18]=F);let I;r[19]===E?I=r[20]:(I=E?{name:{contains:E}}:{},r[19]=E,r[20]=I);let L;r[21]!==I||r[22]!==F?(L={...F,...I},r[21]=I,r[22]=F,r[23]=L):L=r[23];let R;r[24]!==m||r[25]!==L?(R={scope:m,filter:L},r[24]=m,r[25]=L,r[26]=R):R=r[26];let De=be?`network-only`:`store-only`,z;r[27]!==O||r[28]!==De?(z={fetchPolicy:De,fetchKey:O},r[27]=O,r[28]=De,r[29]=z):z=r[29];let B;r[30]===Symbol.for(`react.memo_cache_sentinel`)?(B={getTotal:pe,getItem:me,getId:he},r[30]=B):B=r[30];let{paginationData:V,result:Oe,loadNext:H,isLoadingNext:U}=ne(se,P,R,z,B),W,G;r[31]===D?(W=r[32],G=r[33]):(W=()=>({refetch:()=>{Ce(()=>{D()})}}),G=[D,Ce],r[31]=D,r[32]=W,r[33]=G),(0,d.useImperativeHandle)(p,W,G);let ke=ge,K;if(r[34]!==V){let e;r[36]===Symbol.for(`react.memo_cache_sentinel`)?(e=e=>{let t=e==null?void 0:e.entityId;return t?{value:t,label:ke(e==null?void 0:e.identity),labelContent:e?(0,le.jsx)(ie,{imageFrgmt:e,copyable:!1}):void 0}:null},r[36]=e):e=r[36],K=o(s(V,e)),r[34]=V,r[35]=K}else K=r[35];let q=K,J;bb0:{let e=s(j,e=>{let t=Ee[e];return{label:t?ke(t.identity):e,value:e}});if(_){J=e;break bb0}J=e[0]??null}let Y=J,X;r[37]===v?X=r[38]:(X=v(`comp:BAIImageSelect.SelectImage`),r[37]=v,r[38]=X);let Z=f||ve!==k||C!==w||Se,Ae=((n=Oe.scopedImagesV2)==null?void 0:n.count)??void 0,Q;r[39]!==_||r[40]!==b?(Q=e=>{let t=o(i(e??[])),n=s(t,_e);b(_?n:n[0],_?t:t[0])},r[39]=_,r[40]=b,r[41]=Q):Q=r[41];let $;return r[42]!==U||r[43]!==Y||r[44]!==H||r[45]!==_||r[46]!==q||r[47]!==C||r[48]!==h||r[49]!==S||r[50]!==X||r[51]!==Z||r[52]!==Ae||r[53]!==Q?($=(0,le.jsx)(re,{placeholder:X,...h,multiple:_,isLoading:Z,isLoadingNext:U,total:Ae,options:q,value:Y,onChange:Q,searchValue:C,onSearch:xe,onOpenChange:S,endReached:H}),r[42]=U,r[43]=Y,r[44]=H,r[45]=_,r[46]=q,r[47]=C,r[48]=h,r[49]=S,r[50]=X,r[51]=Z,r[52]=Ae,r[53]=Q,r[54]=$):$=r[54],$};function de(e){return e==null?void 0:e.node}function fe(e){return e.entityId}function pe(e){var t;return((t=e.scopedImagesV2)==null?void 0:t.count)??void 0}function p(e){return e==null?void 0:e.node}function me(e){var t;return(t=e.scopedImagesV2)==null||(t=t.edges)==null?void 0:t.map(p)}function he(e){return e==null?void 0:e.entityId}function ge(e){return e?`${e.canonicalName}@${e.architecture}`:``}function _e(e){return e.value}export{f as t};

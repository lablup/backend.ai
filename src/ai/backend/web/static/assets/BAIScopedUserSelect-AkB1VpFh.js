import{a as e}from"./rolldown-runtime-BWaJ3C7D.js";import{a as t,i as n,r}from"./framework-CVPMN6D0.js";import{Sr as i,Xn as a,Yt as ee,cr as o,kn as te,qt as ne,vn as s,wt as re,xt as ie}from"./ui-DN0-KC5t.js";import{it as ae,vt as oe}from"./lodash-sjKXaic9.js";import{ot as se}from"./icons-qWF6-uW3.js";import{t as c}from"./relay-B3Lw2zIC.js";import{t as ce}from"./BAIComplexSelect-7InRgtk5.js";var le=n(),ue=(function(){var e={defaultValue:null,kind:`LocalArgument`,name:`limit`},t={defaultValue:null,kind:`LocalArgument`,name:`scope`},n={defaultValue:null,kind:`LocalArgument`,name:`selectedFilter`},r={defaultValue:null,kind:`LocalArgument`,name:`skipSelected`},i=[{condition:`skipSelected`,kind:`Condition`,passingValue:!1,selections:[{alias:null,args:[{kind:`Variable`,name:`filter`,variableName:`selectedFilter`},{kind:`Variable`,name:`limit`,variableName:`limit`},{kind:`Variable`,name:`scope`,variableName:`scope`}],concreteType:`UserV2Connection`,kind:`LinkedField`,name:`scopedUsersV2`,plural:!1,selections:[{alias:null,args:null,concreteType:`UserV2Edge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`UserV2`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},{alias:null,args:null,concreteType:`UserV2BasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`email`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`fullName`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}]}];return{fragment:{argumentDefinitions:[e,t,n,r],kind:`Fragment`,metadata:null,name:`BAIScopedUserSelectValueQuery`,selections:i,type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[t,n,e,r],kind:`Operation`,name:`BAIScopedUserSelectValueQuery`,selections:i},params:{cacheID:`73f803e1b9de2f6f3006e799975668d7`,id:null,metadata:{},name:`BAIScopedUserSelectValueQuery`,operationKind:`query`,text:`query BAIScopedUserSelectValueQuery(
  $scope: UserScope!
  $selectedFilter: UserV2Filter
  $limit: Int!
  $skipSelected: Boolean!
) {
  scopedUsersV2(scope: $scope, filter: $selectedFilter, limit: $limit) @skip(if: $skipSelected) {
    edges {
      node {
        id
        entityId
        basicInfo {
          email
          fullName
        }
      }
    }
  }
}
`}}})();ue.hash=`411743b8638ae718f2aaa52604b93e2c`;var de=(function(){var e={defaultValue:null,kind:`LocalArgument`,name:`filter`},t={defaultValue:null,kind:`LocalArgument`,name:`limit`},n={defaultValue:null,kind:`LocalArgument`,name:`offset`},r={defaultValue:null,kind:`LocalArgument`,name:`orderBy`},i={defaultValue:null,kind:`LocalArgument`,name:`scope`},a=[{alias:null,args:[{kind:`Variable`,name:`filter`,variableName:`filter`},{kind:`Variable`,name:`limit`,variableName:`limit`},{kind:`Variable`,name:`offset`,variableName:`offset`},{kind:`Variable`,name:`orderBy`,variableName:`orderBy`},{kind:`Variable`,name:`scope`,variableName:`scope`}],concreteType:`UserV2Connection`,kind:`LinkedField`,name:`scopedUsersV2`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`count`,storageKey:null},{alias:null,args:null,concreteType:`UserV2Edge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`UserV2`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},{alias:null,args:null,concreteType:`UserV2BasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`email`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`fullName`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:[e,t,n,r,i],kind:`Fragment`,metadata:null,name:`BAIScopedUserSelectPaginatedQuery`,selections:a,type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[i,n,t,e,r],kind:`Operation`,name:`BAIScopedUserSelectPaginatedQuery`,selections:a},params:{cacheID:`efde6092b86268c770cd00e780dc0fef`,id:null,metadata:{},name:`BAIScopedUserSelectPaginatedQuery`,operationKind:`query`,text:`query BAIScopedUserSelectPaginatedQuery(
  $scope: UserScope!
  $offset: Int!
  $limit: Int!
  $filter: UserV2Filter
  $orderBy: [UserV2OrderBy!]
) {
  scopedUsersV2(scope: $scope, offset: $offset, limit: $limit, filter: $filter, orderBy: $orderBy) {
    count
    edges {
      node {
        id
        entityId
        basicInfo {
          email
          fullName
        }
      }
    }
  }
}
`}}})();de.hash=`9f76fb36f1f0267e95d5c7b6c2bf8a87`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.

BAIScopedUserSelect — user picker over `scopedUsersV2` (ADR 0012), built on
`BAIComplexSelect`: offset pagination with scroll-driven `loadNext`,
server-side search, and a plain-key (`string` / `string[]`) value with
label-in-value kept inside the wrapper. The caller passes the `scope`.
*/
var l=e(t(),1),fe=c(),pe=r(),me=10,he=/^[^\s@]+@[^\s@]+\.[^\s@]+$/,u=e=>{"use memo";var t;let n=(0,le.c)(53),r,c,u,d,f,p,m,h,g;n[0]===e?(r=n[1],c=n[2],u=n[3],d=n[4],f=n[5],p=n[6],m=n[7],h=n[8],g=n[9]):({scope:d,allowCustomSelect:p,filter:r,excludeInactive:m,valuePropName:h,multiple:g,isLoading:c,ref:u,...f}=e,n[0]=e,n[1]=r,n[2]=c,n[3]=u,n[4]=d,n[5]=f,n[6]=p,n[7]=m,n[8]=h,n[9]=g);let be=p!==void 0&&p,xe=m!==void 0&&m,_=h===void 0?`email`:h,v=g!==void 0&&g,{t:y}=te(),b;n[10]===Symbol.for(`react.memo_cache_sentinel`)?(b={valuePropName:`value`,trigger:`onChange`},n[10]=b):b=n[10];let[Se,x]=ne(f,b),S;n[11]===Symbol.for(`react.memo_cache_sentinel`)?(S={valuePropName:`open`,trigger:`onOpenChange`,defaultValuePropName:`defaultOpen`},n[11]=S):S=n[11];let[Ce,C]=ne(f,S),we=(0,l.useDeferredValue)(Ce),[w,Te]=(0,l.useState)(``),T=ie(w),[Ee,De]=(0,l.useTransition)(),[Oe,E]=re(),D=(0,l.useDeferredValue)(Oe),O,k;n[12]===E?(O=n[13],k=n[14]):(O=()=>({refetch:()=>{De(()=>{E()})}}),k=[E,De],n[12]=E,n[13]=O,n[14]=k),(0,l.useImperativeHandle)(u,O,k);let ke=s([xe?{status:{equals:`ACTIVE`}}:null,r]),A=(0,l.useDeferredValue)(Se),j;n[15]===A?j=n[16]:(j=A??[],n[15]=A,n[16]=j);let M=i(oe(j)),N=_===`id`&&M.length>0,P=N?`store-or-network`:`store-only`,F;n[17]!==D||n[18]!==P?(F={fetchPolicy:P,fetchKey:D},n[17]=D,n[18]=P,n[19]=F):F=n[19];let Ae=(0,fe.useLazyLoadQuery)(ue,{scope:d,selectedFilter:N?s([{uuid:{in:M}},ke]):null,limit:Math.max(M.length,1),skipSelected:!N},F),I;n[20]===Symbol.for(`react.memo_cache_sentinel`)?(I={limit:me},n[20]=I):I=n[20];let L=we?`network-only`:`store-only`,R;n[21]!==D||n[22]!==L?(R={fetchPolicy:L,fetchKey:D},n[21]=D,n[22]=L,n[23]=R):R=n[23];let z;n[24]===Symbol.for(`react.memo_cache_sentinel`)?(z={getTotal:ge,getItem:_e,getId:ve},n[24]=z):z=n[24];let{paginationData:B,result:je,loadNext:V,isLoadingNext:H}=ee(de,I,{scope:d,filter:s([ke,T?{email:{iContains:T}}:null]),orderBy:[{field:`EMAIL`,direction:`ASC`}]},R,z),U;n[25]===_?U=n[26]:(U=e=>{var t;if(e)return _===`id`?e.entityId:((t=e.basicInfo)==null?void 0:t.email)??void 0},n[25]=_,n[26]=U);let W=U,G;n[27]===W?G=n[28]:(G=e=>{var t,n;let r=W(e);return r?{value:r,label:(e==null||(t=e.basicInfo)==null?void 0:t.email)??r,description:(e==null||(n=e.basicInfo)==null?void 0:n.fullName)??void 0}:null},n[27]=W,n[28]=G);let K=i(o(B,G)),q=T.trim(),J=be&&_===`email`&&he.test(q)&&!a(K,e=>e.value.toLowerCase()===q.toLowerCase())?{value:q,label:q,description:y(`comp:BAIScopedUserSelect.InviteByEmail`),icon:(0,pe.jsx)(se,{size:`1em`})}:null,Y;bb0:{var Me;let e;n[29]===W?e=n[30]:(e=e=>{var t;let n=W(e==null?void 0:e.node);return n?[n,e==null||(t=e.node)==null||(t=t.basicInfo)==null?void 0:t.email]:null},n[29]=W,n[30]=e);let t=new Map(i(o((Me=Ae.scopedUsersV2)==null?void 0:Me.edges,e))),r=o(M,e=>({label:t.get(e)??e,value:e}));if(v){Y=r;break bb0}Y=r[0]??null}let Ne=Y,X=ce,Z;n[31]===y?Z=n[32]:(Z=y(`comp:BAIUserSelect.SelectUser`),n[31]=y,n[32]=Z);let Pe=c||!!Ce&&!we||Se!==A||w!==T||Ee,Fe=((t=je.scopedUsersV2)==null?void 0:t.count)??void 0,Ie=J?[...K,J]:K,Q;n[33]!==J||n[34]!==W||n[35]!==v||n[36]!==B||n[37]!==x?(Q=e=>{let t=i(oe(e??[])),n=o(t,ye),r=o(t,e=>{let t=ae(B,t=>W(t)===e.value);return t?{...e,userId:t.entityId}:J&&e.value===J.value?{...e,isCustom:!0}:e});x(v?n:n[0],v?r:r[0]),v||Te(``)},n[33]=J,n[34]=W,n[35]=v,n[36]=B,n[37]=x,n[38]=Q):Q=n[38];let $;return n[39]!==X||n[40]!==H||n[41]!==Ne||n[42]!==V||n[43]!==v||n[44]!==w||n[45]!==f||n[46]!==C||n[47]!==Z||n[48]!==Pe||n[49]!==Fe||n[50]!==Ie||n[51]!==Q?($=(0,pe.jsx)(X,{placeholder:Z,...f,multiple:v,isLoading:Pe,isLoadingNext:H,total:Fe,options:Ie,value:Ne,onChange:Q,searchValue:w,onSearch:Te,onOpenChange:C,endReached:V}),n[39]=X,n[40]=H,n[41]=Ne,n[42]=V,n[43]=v,n[44]=w,n[45]=f,n[46]=C,n[47]=Z,n[48]=Pe,n[49]=Fe,n[50]=Ie,n[51]=Q,n[52]=$):$=n[52],$};function ge(e){var t;return((t=e.scopedUsersV2)==null?void 0:t.count)??void 0}function _e(e){var t;return i(o((t=e.scopedUsersV2)==null?void 0:t.edges,`node`))}function ve(e){return e==null?void 0:e.id}function ye(e){return e.value}export{u as t};

import{a as e}from"./rolldown-runtime-BWaJ3C7D.js";import{a as t,i as n,r}from"./framework-CVPMN6D0.js";import{Qn as i,Xt as a,bn as o,jn as ee,qt as te,ur as s,wr as c,wt as ne,xt as re}from"./ui-Cg3KFr3t.js";import{it as ie,vt as ae}from"./lodash-LTQY_IKb.js";import{ot as oe}from"./icons-B-SagFF4.js";import{t as l}from"./relay-B3Lw2zIC.js";import{t as se}from"./BAIComplexSelect-DdBayjuj.js";var ce=n(),le=(function(){var e={defaultValue:null,kind:`LocalArgument`,name:`limit`},t={defaultValue:null,kind:`LocalArgument`,name:`scope`},n={defaultValue:null,kind:`LocalArgument`,name:`selectedFilter`},r={defaultValue:null,kind:`LocalArgument`,name:`skipSelected`},i=[{condition:`skipSelected`,kind:`Condition`,passingValue:!1,selections:[{alias:null,args:[{kind:`Variable`,name:`filter`,variableName:`selectedFilter`},{kind:`Variable`,name:`limit`,variableName:`limit`},{kind:`Variable`,name:`scope`,variableName:`scope`}],concreteType:`UserV2Connection`,kind:`LinkedField`,name:`scopedUsersV2`,plural:!1,selections:[{alias:null,args:null,concreteType:`UserV2Edge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`UserV2`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},{alias:null,args:null,concreteType:`UserV2BasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`email`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`fullName`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}]}];return{fragment:{argumentDefinitions:[e,t,n,r],kind:`Fragment`,metadata:null,name:`BAIScopedUserSelectValueQuery`,selections:i,type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[t,n,e,r],kind:`Operation`,name:`BAIScopedUserSelectValueQuery`,selections:i},params:{cacheID:`73f803e1b9de2f6f3006e799975668d7`,id:null,metadata:{},name:`BAIScopedUserSelectValueQuery`,operationKind:`query`,text:`query BAIScopedUserSelectValueQuery(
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
`}}})();le.hash=`411743b8638ae718f2aaa52604b93e2c`;var ue=(function(){var e={defaultValue:null,kind:`LocalArgument`,name:`filter`},t={defaultValue:null,kind:`LocalArgument`,name:`limit`},n={defaultValue:null,kind:`LocalArgument`,name:`offset`},r={defaultValue:null,kind:`LocalArgument`,name:`orderBy`},i={defaultValue:null,kind:`LocalArgument`,name:`scope`},a=[{alias:null,args:[{kind:`Variable`,name:`filter`,variableName:`filter`},{kind:`Variable`,name:`limit`,variableName:`limit`},{kind:`Variable`,name:`offset`,variableName:`offset`},{kind:`Variable`,name:`orderBy`,variableName:`orderBy`},{kind:`Variable`,name:`scope`,variableName:`scope`}],concreteType:`UserV2Connection`,kind:`LinkedField`,name:`scopedUsersV2`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`count`,storageKey:null},{alias:null,args:null,concreteType:`UserV2Edge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`UserV2`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},{alias:null,args:null,concreteType:`UserV2BasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`email`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`fullName`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:[e,t,n,r,i],kind:`Fragment`,metadata:null,name:`BAIScopedUserSelectPaginatedQuery`,selections:a,type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[i,n,t,e,r],kind:`Operation`,name:`BAIScopedUserSelectPaginatedQuery`,selections:a},params:{cacheID:`efde6092b86268c770cd00e780dc0fef`,id:null,metadata:{},name:`BAIScopedUserSelectPaginatedQuery`,operationKind:`query`,text:`query BAIScopedUserSelectPaginatedQuery(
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
`}}})();ue.hash=`9f76fb36f1f0267e95d5c7b6c2bf8a87`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.

BAIScopedUserSelect — user picker over `scopedUsersV2` (ADR 0012), built on
`BAIComplexSelect`: offset pagination with scroll-driven `loadNext`,
server-side search, and a plain-key (`string` / `string[]`) value with
label-in-value kept inside the wrapper. The caller passes the `scope`.
*/
var u=e(t(),1),de=l(),fe=r(),pe=10,me=/^[^\s@]+@[^\s@]+\.[^\s@]+$/,d=e=>{"use memo";var t;let n=(0,ce.c)(53),r,l,d,f,p,m,h,g,_;n[0]===e?(r=n[1],l=n[2],d=n[3],f=n[4],p=n[5],m=n[6],h=n[7],g=n[8],_=n[9]):({scope:f,allowCustomSelect:m,filter:r,excludeInactive:h,valuePropName:g,multiple:_,isLoading:l,ref:d,...p}=e,n[0]=e,n[1]=r,n[2]=l,n[3]=d,n[4]=f,n[5]=p,n[6]=m,n[7]=h,n[8]=g,n[9]=_);let ye=m!==void 0&&m,be=h!==void 0&&h,v=g===void 0?`email`:g,y=_!==void 0&&_,{t:b}=ee(),x;n[10]===Symbol.for(`react.memo_cache_sentinel`)?(x={valuePropName:`value`,trigger:`onChange`},n[10]=x):x=n[10];let[xe,Se]=te(p,x),S;n[11]===Symbol.for(`react.memo_cache_sentinel`)?(S={valuePropName:`open`,trigger:`onOpenChange`,defaultValuePropName:`defaultOpen`},n[11]=S):S=n[11];let[Ce,C]=te(p,S),we=(0,u.useDeferredValue)(Ce),[w,Te]=(0,u.useState)(``),T=re(w),[Ee,De]=(0,u.useTransition)(),[Oe,E]=ne(),D=(0,u.useDeferredValue)(Oe),O,k;n[12]===E?(O=n[13],k=n[14]):(O=()=>({refetch:()=>{De(()=>{E()})}}),k=[E,De],n[12]=E,n[13]=O,n[14]=k),(0,u.useImperativeHandle)(d,O,k);let ke=o([be?{status:{equals:`ACTIVE`}}:null,r]),A=(0,u.useDeferredValue)(xe),j;n[15]===A?j=n[16]:(j=A??[],n[15]=A,n[16]=j);let M=c(ae(j)),N=v===`id`&&M.length>0,P=N?`store-or-network`:`store-only`,F;n[17]!==D||n[18]!==P?(F={fetchPolicy:P,fetchKey:D},n[17]=D,n[18]=P,n[19]=F):F=n[19];let Ae=(0,de.useLazyLoadQuery)(le,{scope:f,selectedFilter:N?o([{uuid:{in:M}},ke]):null,limit:Math.max(M.length,1),skipSelected:!N},F),I;n[20]===Symbol.for(`react.memo_cache_sentinel`)?(I={limit:pe},n[20]=I):I=n[20];let L=we?`network-only`:`store-only`,R;n[21]!==D||n[22]!==L?(R={fetchPolicy:L,fetchKey:D},n[21]=D,n[22]=L,n[23]=R):R=n[23];let z;n[24]===Symbol.for(`react.memo_cache_sentinel`)?(z={getTotal:he,getItem:ge,getId:_e},n[24]=z):z=n[24];let{paginationData:B,result:je,loadNext:V,isLoadingNext:H}=a(ue,I,{scope:f,filter:o([ke,T?{email:{iContains:T}}:null]),orderBy:[{field:`EMAIL`,direction:`ASC`}]},R,z),U;n[25]===v?U=n[26]:(U=e=>{var t;if(e)return v===`id`?e.entityId:((t=e.basicInfo)==null?void 0:t.email)??void 0},n[25]=v,n[26]=U);let W=U,G;n[27]===W?G=n[28]:(G=e=>{var t,n;let r=W(e);return r?{value:r,label:(e==null||(t=e.basicInfo)==null?void 0:t.email)??r,description:(e==null||(n=e.basicInfo)==null?void 0:n.fullName)??void 0}:null},n[27]=W,n[28]=G);let K=c(s(B,G)),q=T.trim(),J=ye&&v===`email`&&me.test(q)&&!i(K,e=>e.value.toLowerCase()===q.toLowerCase())?{value:q,label:q,description:b(`comp:BAIScopedUserSelect.InviteByEmail`),icon:(0,fe.jsx)(oe,{size:`1em`})}:null,Me;bb0:{var Ne;let e;n[29]===W?e=n[30]:(e=e=>{var t;let n=W(e==null?void 0:e.node);return n?[n,e==null||(t=e.node)==null||(t=t.basicInfo)==null?void 0:t.email]:null},n[29]=W,n[30]=e);let t=new Map(c(s((Ne=Ae.scopedUsersV2)==null?void 0:Ne.edges,e))),r=s(M,e=>({label:t.get(e)??e,value:e}));if(y){Me=r;break bb0}Me=r[0]??null}let Pe=Me,Y=se,X;n[31]===b?X=n[32]:(X=b(`comp:BAIUserSelect.SelectUser`),n[31]=b,n[32]=X);let Fe=l||!!Ce&&!we||xe!==A||w!==T||Ee,Ie=((t=je.scopedUsersV2)==null?void 0:t.count)??void 0,Z=J?[...K,J]:K,Q;n[33]!==J||n[34]!==W||n[35]!==y||n[36]!==B||n[37]!==Se?(Q=e=>{let t=c(ae(e??[])),n=s(t,ve),r=s(t,e=>{let t=ie(B,t=>W(t)===e.value);return t?{...e,userId:t.entityId}:J&&e.value===J.value?{...e,isCustom:!0}:e});Se(y?n:n[0],y?r:r[0]),y||Te(``)},n[33]=J,n[34]=W,n[35]=y,n[36]=B,n[37]=Se,n[38]=Q):Q=n[38];let $;return n[39]!==Y||n[40]!==H||n[41]!==Pe||n[42]!==V||n[43]!==y||n[44]!==w||n[45]!==p||n[46]!==C||n[47]!==X||n[48]!==Fe||n[49]!==Ie||n[50]!==Z||n[51]!==Q?($=(0,fe.jsx)(Y,{placeholder:X,...p,multiple:y,isLoading:Fe,isLoadingNext:H,total:Ie,options:Z,value:Pe,onChange:Q,searchValue:w,onSearch:Te,onOpenChange:C,endReached:V}),n[39]=Y,n[40]=H,n[41]=Pe,n[42]=V,n[43]=y,n[44]=w,n[45]=p,n[46]=C,n[47]=X,n[48]=Fe,n[49]=Ie,n[50]=Z,n[51]=Q,n[52]=$):$=n[52],$};function he(e){var t;return((t=e.scopedUsersV2)==null?void 0:t.count)??void 0}function ge(e){var t;return c(s((t=e.scopedUsersV2)==null?void 0:t.edges,`node`))}function _e(e){return e==null?void 0:e.id}function ve(e){return e.value}export{d as t};

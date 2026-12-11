import{a as e}from"./rolldown-runtime-BWaJ3C7D.js";import{a as t,i as n,r}from"./framework-CVPMN6D0.js";import{c as i,s as a}from"./router-D2WCgla4.js";import{I as o,v as s,w as c}from"./helper-dmSoRLWa.js";import{F as l,Gr as u,Hn as d,X as f,Xn as p,Yn as m,bt as ee,cr as h,in as g,ir as te,lr as _,m as v,on as y,ot as b,rr as ne,s as re,st as ie,wn as x}from"./ui-DN0-KC5t.js";import{G as ae,ft as S,st as C}from"./lodash-sjKXaic9.js";import{Aa as oe,Ii as w,Kr as T}from"./astryx-Bz8_Hhsn.js";import{T as E,j as D,s as O}from"./icons-qWF6-uW3.js";import{t as k}from"./i18n-tvR15jpE.js";import{t as A}from"./relay-B3Lw2zIC.js";import{t as se}from"./BAIDeleteConfirmModal-BD0UBhpl.js";import{t as j}from"./BAITextHighlighter-Bbday6Kz.js";import{t as M}from"./BAITable-Ckj2nE4u.js";import{n as N,r as P,t as F}from"./useHiddenColumnKeysSetting-DVrEm3SW.js";import"./app-shim-BJJUl0LT.js";import{t as I}from"./AliasedImageTagTokens-LLXVQMcC.js";var L=n(),R=(function(){var e={alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},t={alias:null,args:null,kind:`ScalarField`,name:`humanized_name`,storageKey:null},n={alias:null,args:null,kind:`ScalarField`,name:`tag`,storageKey:null},r={alias:null,args:null,kind:`ScalarField`,name:`registry`,storageKey:null},i={alias:null,args:null,kind:`ScalarField`,name:`architecture`,storageKey:null},a={alias:null,args:null,kind:`ScalarField`,name:`digest`,storageKey:null},o=[{alias:null,args:null,kind:`ScalarField`,name:`key`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`value`,storageKey:null}],s={alias:null,args:null,concreteType:`KVPair`,kind:`LinkedField`,name:`labels`,plural:!0,selections:o,storageKey:null},c={alias:null,args:null,kind:`ScalarField`,name:`supported_accelerators`,storageKey:null},l={alias:null,args:null,kind:`ScalarField`,name:`namespace`,storageKey:null},u={alias:null,args:null,kind:`ScalarField`,name:`base_image_name`,storageKey:null},d={alias:null,args:null,concreteType:`KVPair`,kind:`LinkedField`,name:`tags`,plural:!0,selections:o,storageKey:null},f={alias:null,args:null,kind:`ScalarField`,name:`version`,storageKey:null};return{fragment:{argumentDefinitions:[],kind:`Fragment`,metadata:null,name:`CustomizedImageListQuery`,selections:[{alias:null,args:null,concreteType:`ImageNode`,kind:`LinkedField`,name:`customized_images`,plural:!0,selections:[e,t,n,r,i,a,s,c,l,u,d,f,{args:null,kind:`FragmentSpread`,name:`AliasedImageTagTokensFragment`}],storageKey:null}],type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[],kind:`Operation`,name:`CustomizedImageListQuery`,selections:[{alias:null,args:null,concreteType:`ImageNode`,kind:`LinkedField`,name:`customized_images`,plural:!0,selections:[e,t,n,r,i,a,s,c,l,u,d,f],storageKey:null}]},params:{cacheID:`689536ba855719005bf8d2310798350b`,id:null,metadata:{},name:`CustomizedImageListQuery`,operationKind:`query`,text:`query CustomizedImageListQuery {
  customized_images {
    id
    humanized_name
    tag
    registry
    architecture
    digest
    labels {
      key
      value
    }
    supported_accelerators
    namespace
    base_image_name
    tags {
      key
      value
    }
    version
    ...AliasedImageTagTokensFragment
  }
}

fragment AliasedImageTagTokensFragment on ImageNode {
  labels {
    key
    value
  }
  tags {
    key
    value
  }
}
`}}})();R.hash=`7043e7324fbc70951d3d233aa611311f`;var z=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`id`}],t=[{alias:null,args:[{kind:`Variable`,name:`id`,variableName:`id`}],concreteType:`DeleteImagePayload`,kind:`LinkedField`,name:`deleteImage`,plural:!1,selections:[{alias:null,args:null,concreteType:`ImageV2`,kind:`LinkedField`,name:`item`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null}],storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`CustomizedImageListForgetMutation`,selections:t,type:`Mutation`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`CustomizedImageListForgetMutation`,selections:t},params:{cacheID:`62d4b7aca1530b345015d358a5968139`,id:null,metadata:{},name:`CustomizedImageListForgetMutation`,operationKind:`mutation`,text:`mutation CustomizedImageListForgetMutation(
  $id: UUID!
) {
  deleteImage(id: $id) {
    item {
      id
    }
  }
}
`}}})();z.hash=`34937dbb8189c2b1f756797517d4cc7c`;var B=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`id`}],t=[{alias:null,args:[{kind:`Variable`,name:`image_id`,variableName:`id`}],concreteType:`UntagImageFromRegistry`,kind:`LinkedField`,name:`untag_image_from_registry`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`ok`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`msg`,storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`CustomizedImageListUntagMutation`,selections:t,type:`Mutation`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`CustomizedImageListUntagMutation`,selections:t},params:{cacheID:`c71657d2d82d32a7b5b91377f22a41fb`,id:null,metadata:{},name:`CustomizedImageListUntagMutation`,operationKind:`mutation`,text:`mutation CustomizedImageListUntagMutation(
  $id: String!
) {
  untag_image_from_registry(image_id: $id) {
    ok
    msg
  }
}
`}}})();B.hash=`403ccc93953ffe2c119ecfb71a1b8b32`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var V=e(t(),1),H=A(),U=r(),W=()=>{let{t:e}=k(),{message:t}=re.useApp(),{getErrorMessage:n}=g(),r=P(),[i,a]=(0,V.useTransition)(),[l,x]=y(`initial-fetch`),[A,L]=(0,V.useState)(``),[W,G]=(0,V.useState)(``),[ce,le]=(0,V.useTransition)(),[K,q]=(0,V.useState)(null),[,{tagAlias:ue}]=o(),{customized_images:J}=(0,H.useLazyLoadQuery)(R,{},{fetchPolicy:l===`initial-fetch`?`store-and-network`:`network-only`,fetchKey:l}),[de,fe]=(0,H.useMutation)(z),[Y,pe]=(0,H.useMutation)(B),X=(0,V.useMemo)(()=>m(J,e=>e==null?void 0:e.humanized_name),[J]),Z=(0,V.useMemo)(()=>X==null?void 0:X.map(e=>({namespace:e==null?void 0:e.namespace,fullName:s(e)||``,digest:(e==null?void 0:e.digest)||``,baseImageName:e==null?void 0:e.base_image_name,tags:e==null?void 0:e.tags,version:e==null?void 0:e.version})),[X]),me=(0,V.useMemo)(()=>{if(ne(A))return X;let e=RegExp(`${C(A)}`,`i`);return _(X,(t,n)=>p(t,(t,r)=>{if(r===`id`)return!1;if([`digest`,`architecture`,`registry`].includes(r))return e.test(u(t));let i=Z[n]||{},a=e.test(i.namespace||``),o=e.test(i.fullName),s=p(i.tags,t=>e.test(t.key)||e.test(t.value)),c=e.test(i.version||``),l=e.test(i.digest);return a||o||s||c||l}))},[A,Z,X]),Q=b([{title:e(`environment.FullImagePath`),key:`fullImagePath`,render:(e,t)=>(0,U.jsx)(f,{monospace:!0,ellipsis:{tooltip:!0},copyable:{text:s(t)||``},children:(0,U.jsx)(j,{keyword:A,children:s(t)||``})}),sorter:(e,t)=>c(s(e),s(t)),width:480},{title:e(`general.Control`),key:`control`,render:(t,n)=>(0,U.jsx)(d,{direction:`row`,align:`stretch`,justify:`center`,gap:`xxs`,children:(0,U.jsx)(w,{variant:`ghost`,className:`bai-name-action-cell-danger`,icon:(0,U.jsx)(O,{size:`1em`}),label:e(`button.Delete`),tooltip:e(`button.Delete`),onClick:()=>{q(n||null)}})})},{title:e(`environment.Registry`),dataIndex:`registry`,key:`registry`,sorter:(e,t)=>c(e==null?void 0:e.registry,t==null?void 0:t.registry),render:e=>(0,U.jsx)(j,{keyword:A,children:e})},{title:e(`environment.Architecture`),dataIndex:`architecture`,key:`architecture`,sorter:(e,t)=>c(e==null?void 0:e.architecture,t==null?void 0:t.architecture),render:e=>(0,U.jsx)(j,{keyword:A,children:e})},{title:e(`environment.Namespace`),key:`namespace`,dataIndex:`namespace`,sorter:(e,t)=>c(e==null?void 0:e.namespace,t==null?void 0:t.namespace),render:e=>(0,U.jsx)(j,{keyword:A,children:e})},{title:e(`environment.BaseImageName`),key:`base_image_name`,dataIndex:`base_image_name`,sorter:(e,t)=>c(e==null?void 0:e.base_image_name,t==null?void 0:t.base_image_name),render:e=>(0,U.jsx)(j,{keyword:A,children:ue(e)})},{title:e(`environment.Version`),key:`version`,dataIndex:`version`,sorter:(e,t)=>c(e==null?void 0:e.version,t==null?void 0:t.version),render:e=>(0,U.jsx)(j,{keyword:A,children:e})},{title:e(`environment.Tags`),key:`tags`,dataIndex:`tags`,render:(e,t)=>(0,U.jsx)(I,{imageFrgmt:t,highlightKeyword:A})},{title:e(`environment.Digest`),dataIndex:`digest`,key:`digest`,sorter:(e,t)=>c(e==null?void 0:e.digest,t==null?void 0:t.digest),render:e=>(0,U.jsx)(d,{style:{maxWidth:200},align:`stretch`,children:(0,U.jsx)(oe,{maxLines:1,children:(0,U.jsx)(j,{keyword:A,children:e})})})}]),[$,he]=F(`CustomizedImageList`);return(0,U.jsxs)(d,{direction:`column`,align:`stretch`,children:[(0,U.jsxs)(d,{direction:`column`,align:`stretch`,gap:`sm`,children:[(0,U.jsxs)(d,{justify:`between`,gap:`xs`,wrap:`wrap`,children:[(0,U.jsx)(v,{"aria-label":e(`environment.SearchImages`),value:W,hasClear:!0,startIcon:T,placeholder:e(`environment.SearchImages`),onChange:e=>{G(e),le(()=>L(e))},width:200}),(0,U.jsx)(w,{label:e(`button.Refresh`),tooltip:e(`button.Refresh`),icon:(0,U.jsx)(D,{size:`1em`}),isLoading:i,onClick:()=>{a(()=>x())}})]}),(0,U.jsx)(M,{scroll:{x:`max-content`},resizable:!0,loading:ce,columns:_(Q,e=>!te($,u(e==null?void 0:e.key))),dataSource:ie(me),rowKey:`id`,pagination:{extraContent:(0,U.jsx)(w,{variant:`ghost`,icon:(0,U.jsx)(E,{size:`1em`}),label:e(`table.SettingTable`),...r.triggerProps})}})]}),(0,U.jsx)(N,{open:r.open,onRequestClose:e=>{e!=null&&e.selectedColumnKeys&&he(S(Q.map(e=>u(e.key)),e==null?void 0:e.selectedColumnKeys)),r.close()},columns:Q,hiddenColumnKeys:$}),(0,U.jsx)(se,{open:K!==null,title:e(`dialog.title.DeleteSomething`,{name:s(K)??``}),target:e(`general.Image`),items:K?[{key:K.id,label:s(K)??K.id}]:[],confirmText:e(`credential.PermanentlyDelete`),requireConfirmInput:!0,inputProps:{placeholder:e(`credential.PermanentlyDelete`)},confirmLoading:fe||pe,onOk:()=>{K&&Y({variables:{id:K.id},onCompleted:(r,i)=>{if(!ae(r.untag_image_from_registry)&&!r.untag_image_from_registry.ok)t.error(r.untag_image_from_registry.msg);else if(i&&(i==null?void 0:i.length)>0){let e=h(i,e=>e.message);for(let n of e)t.error(n)}else de({variables:{id:ee(K.id)},onCompleted:(n,r)=>{if(r&&(r==null?void 0:r.length)>0){let e=h(r,e=>e.message);for(let n of e)t.error(n)}else a(()=>{x()}),t.success(e(`environment.CustomizedImageSuccessfullyDeleted`)),q(null)},onError:r=>{t.error(n(r,e(`environment.FailedToDeleteCustomizedImage`)))}})},onError:()=>{t.error(e(`environment.FailedToDeleteCustomizedImage`))}})},onCancel:()=>{q(null)}})]})},G=()=>{"use memo";
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
let e=(0,L.c)(17),{t}=k(),n;e[0]===Symbol.for(`react.memo_cache_sentinel`)?(n=a([`image`]).withDefault(`image`),e[0]=n):n=e[0];let[r,o]=i(`tab`,n),s;e[1]===o?s=e[2]:(s=e=>{e===`image`&&o(e)},e[1]=o,e[2]=s);let c;e[3]===t?c=e[4]:(c=t(`environment.Images`),e[3]=t,e[4]=c);let u;e[5]===c?u=e[6]:(u=[{key:`image`,label:c}],e[5]=c,e[6]=u);let d;e[7]===Symbol.for(`react.memo_cache_sentinel`)?(d=(0,U.jsx)(l,{rows:4}),e[7]=d):d=e[7];let f;e[8]===r?f=e[9]:(f=r===`image`&&(0,U.jsx)(W,{}),e[8]=r,e[9]=f);let p;e[10]===f?p=e[11]:(p=(0,U.jsx)(V.Suspense,{fallback:d,children:f}),e[10]=f,e[11]=p);let m;return e[12]!==r||e[13]!==s||e[14]!==u||e[15]!==p?(m=(0,U.jsx)(x,{activeTabKey:r,onTabChange:s,tabList:u,children:p}),e[12]=r,e[13]=s,e[14]=u,e[15]=p,e[16]=m):m=e[16],m};export{G as default};

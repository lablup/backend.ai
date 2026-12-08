import{a as e}from"./rolldown-runtime-BWaJ3C7D.js";import{A as t,L as n,N as r,d as i,pr as a}from"./icons-Cm6SihIr.js";import{t as o}from"./compiler-runtime-B6mv2hSz.js";import{it as s}from"./DefaultProviders-BjEaWL4q.js";import{I as c,v as l,w as u}from"./helper-CWEq2B-F.js";import{t as d}from"./jsx-runtime-BapUIyWk.js";import{$ as f,C as p,St as m,Ut as h,_t as g,at as ee,kt as _,lt as v,w as y,wt as b}from"./lodash-DTqlnsfv.js";/* empty css            */import{N as te}from"./usePressFeedback-2iW1mmwP.js";import{t as ne}from"./app-shim-BUe1BTDg.js";import{t as x}from"./IconButton-BR_hRh5S.js";import{t as S}from"./BAIFlex-BfQDEWcp.js";import{t as C}from"./useTranslation-CYXq39wS.js";import{t as w}from"./react-relay-B0k9xlR3.js";import{t as T}from"./useToggle-lMQatHNm.js";import{C as E,l as D,u as O}from"./helper-C9nxObhH.js";import{t as k}from"./BAIText-WpGROU8L.js";import{t as A}from"./BAISkeleton-B3n6wMtr.js";import{t as j}from"./BAIDeleteConfirmModal-iz381m80.js";import{t as M}from"./BAITextHighlighter-BlXdX6wc.js";import{c as N,l as P}from"./FolderExplorerOpener-BMrOM8wp.js";import{t as re}from"./BAITable-wHJx_AL9.js";import{n as ie,t as ae}from"./useHiddenColumnKeysSetting-BBjFG_cM.js";import{Dt as oe,dn as se,fn as F}from"./index-D9lMgafb.js";import{t as I}from"./AliasedImageTagTokens-mPgw2y_5.js";var L=o(),R=(function(){var e={alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},t={alias:null,args:null,kind:`ScalarField`,name:`humanized_name`,storageKey:null},n={alias:null,args:null,kind:`ScalarField`,name:`tag`,storageKey:null},r={alias:null,args:null,kind:`ScalarField`,name:`registry`,storageKey:null},i={alias:null,args:null,kind:`ScalarField`,name:`architecture`,storageKey:null},a={alias:null,args:null,kind:`ScalarField`,name:`digest`,storageKey:null},o=[{alias:null,args:null,kind:`ScalarField`,name:`key`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`value`,storageKey:null}],s={alias:null,args:null,concreteType:`KVPair`,kind:`LinkedField`,name:`labels`,plural:!0,selections:o,storageKey:null},c={alias:null,args:null,kind:`ScalarField`,name:`supported_accelerators`,storageKey:null},l={alias:null,args:null,kind:`ScalarField`,name:`namespace`,storageKey:null},u={alias:null,args:null,kind:`ScalarField`,name:`base_image_name`,storageKey:null},d={alias:null,args:null,concreteType:`KVPair`,kind:`LinkedField`,name:`tags`,plural:!0,selections:o,storageKey:null},f={alias:null,args:null,kind:`ScalarField`,name:`version`,storageKey:null};return{fragment:{argumentDefinitions:[],kind:`Fragment`,metadata:null,name:`CustomizedImageListQuery`,selections:[{alias:null,args:null,concreteType:`ImageNode`,kind:`LinkedField`,name:`customized_images`,plural:!0,selections:[e,t,n,r,i,a,s,c,l,u,d,f,{args:null,kind:`FragmentSpread`,name:`AliasedImageTagTokensFragment`}],storageKey:null}],type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[],kind:`Operation`,name:`CustomizedImageListQuery`,selections:[{alias:null,args:null,concreteType:`ImageNode`,kind:`LinkedField`,name:`customized_images`,plural:!0,selections:[e,t,n,r,i,a,s,c,l,u,d,f],storageKey:null}]},params:{cacheID:`689536ba855719005bf8d2310798350b`,id:null,metadata:{},name:`CustomizedImageListQuery`,operationKind:`query`,text:`query CustomizedImageListQuery {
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
var V=e(a(),1),H=w(),U=d(),W=()=>{let{t:e}=C(),{message:a}=ne.useApp(),{getErrorMessage:o}=se(),[d,{toggle:w}]=T(),[A,N]=(0,V.useTransition)(),[P,F]=s(`initial-fetch`),[L,W]=(0,V.useState)(``),[G,ce]=(0,V.useState)(``),[le,ue]=(0,V.useTransition)(),[K,q]=(0,V.useState)(null),[,{tagAlias:de}]=c(),{customized_images:J}=(0,H.useLazyLoadQuery)(R,{},{fetchPolicy:P===`initial-fetch`?`store-and-network`:`network-only`,fetchKey:P}),[fe,pe]=(0,H.useMutation)(z),[Y,me]=(0,H.useMutation)(B),X=(0,V.useMemo)(()=>p(J,e=>e==null?void 0:e.humanized_name),[J]),Z=(0,V.useMemo)(()=>X==null?void 0:X.map(e=>({namespace:e==null?void 0:e.namespace,fullName:l(e)||``,digest:(e==null?void 0:e.digest)||``,baseImageName:e==null?void 0:e.base_image_name,tags:e==null?void 0:e.tags,version:e==null?void 0:e.version})),[X]),he=(0,V.useMemo)(()=>{if(ee(L))return X;let e=RegExp(`${b(L)}`,`i`);return m(X,(t,n)=>y(t,(t,r)=>{if(r===`id`)return!1;if([`digest`,`architecture`,`registry`].includes(r))return e.test(h(t));let i=Z[n]||{},a=e.test(i.namespace||``),o=e.test(i.fullName),s=y(i.tags,t=>e.test(t.key)||e.test(t.value)),c=e.test(i.version||``),l=e.test(i.digest);return a||o||s||c||l}))},[L,Z,X]),Q=D([{title:e(`environment.FullImagePath`),key:`fullImagePath`,render:(e,t)=>(0,U.jsx)(k,{monospace:!0,ellipsis:{tooltip:!0},copyable:{text:l(t)||``},children:(0,U.jsx)(M,{keyword:L,children:l(t)||``})}),sorter:(e,t)=>u(l(e),l(t)),width:480},{title:e(`general.Control`),key:`control`,render:(t,n)=>(0,U.jsx)(S,{direction:`row`,align:`stretch`,justify:`center`,gap:`xxs`,children:(0,U.jsx)(x,{variant:`ghost`,className:`bai-name-action-cell-danger`,icon:(0,U.jsx)(i,{size:`1em`}),label:e(`button.Delete`),tooltip:e(`button.Delete`),onClick:()=>{q(n||null)}})})},{title:e(`environment.Registry`),dataIndex:`registry`,key:`registry`,sorter:(e,t)=>u(e==null?void 0:e.registry,t==null?void 0:t.registry),render:e=>(0,U.jsx)(M,{keyword:L,children:e})},{title:e(`environment.Architecture`),dataIndex:`architecture`,key:`architecture`,sorter:(e,t)=>u(e==null?void 0:e.architecture,t==null?void 0:t.architecture),render:e=>(0,U.jsx)(M,{keyword:L,children:e})},{title:e(`environment.Namespace`),key:`namespace`,dataIndex:`namespace`,sorter:(e,t)=>u(e==null?void 0:e.namespace,t==null?void 0:t.namespace),render:e=>(0,U.jsx)(M,{keyword:L,children:e})},{title:e(`environment.BaseImageName`),key:`base_image_name`,dataIndex:`base_image_name`,sorter:(e,t)=>u(e==null?void 0:e.base_image_name,t==null?void 0:t.base_image_name),render:e=>(0,U.jsx)(M,{keyword:L,children:de(e)})},{title:e(`environment.Version`),key:`version`,dataIndex:`version`,sorter:(e,t)=>u(e==null?void 0:e.version,t==null?void 0:t.version),render:e=>(0,U.jsx)(M,{keyword:L,children:e})},{title:e(`environment.Tags`),key:`tags`,dataIndex:`tags`,render:(e,t)=>(0,U.jsx)(I,{imageFrgmt:t,highlightKeyword:L})},{title:e(`environment.Digest`),dataIndex:`digest`,key:`digest`,sorter:(e,t)=>u(e==null?void 0:e.digest,t==null?void 0:t.digest),render:e=>(0,U.jsx)(S,{style:{maxWidth:200},align:`stretch`,children:(0,U.jsx)(te,{maxLines:1,children:(0,U.jsx)(M,{keyword:L,children:e})})})}]),[$,ge]=ae(`CustomizedImageList`);return(0,U.jsxs)(S,{direction:`column`,align:`stretch`,children:[(0,U.jsxs)(S,{direction:`column`,align:`stretch`,gap:`sm`,children:[(0,U.jsxs)(S,{justify:`between`,gap:`xs`,wrap:`wrap`,children:[(0,U.jsx)(oe,{"aria-label":e(`environment.SearchImages`),value:G,hasClear:!0,startIcon:r,placeholder:e(`environment.SearchImages`),onChange:e=>{ce(e),ue(()=>W(e))},width:200}),(0,U.jsx)(x,{label:e(`button.Refresh`),tooltip:e(`button.Refresh`),icon:(0,U.jsx)(n,{size:`1em`}),isLoading:A,onClick:()=>{N(()=>F())}})]}),(0,U.jsx)(re,{scroll:{x:`max-content`},resizable:!0,loading:le,columns:m(Q,e=>!v($,h(e==null?void 0:e.key))),dataSource:O(he),rowKey:`id`,pagination:{extraContent:(0,U.jsx)(x,{variant:`ghost`,icon:(0,U.jsx)(t,{size:`1em`}),label:e(`table.SettingTable`),onClick:()=>{w()}})}})]}),(0,U.jsx)(ie,{open:d,onRequestClose:e=>{e!=null&&e.selectedColumnKeys&&ge(_(Q.map(e=>h(e.key)),e==null?void 0:e.selectedColumnKeys)),w()},columns:Q,hiddenColumnKeys:$}),(0,U.jsx)(j,{open:K!==null,title:e(`dialog.title.DeleteSomething`,{name:l(K)??``}),target:e(`general.Image`),items:K?[{key:K.id,label:l(K)??K.id}]:[],confirmText:e(`credential.PermanentlyDelete`),requireConfirmInput:!0,inputProps:{placeholder:e(`credential.PermanentlyDelete`)},confirmLoading:pe||me,onOk:()=>{K&&Y({variables:{id:K.id},onCompleted:(t,n)=>{if(!f(t.untag_image_from_registry)&&!t.untag_image_from_registry.ok)a.error(t.untag_image_from_registry.msg);else if(n&&(n==null?void 0:n.length)>0){let e=g(n,e=>e.message);for(let t of e)a.error(t)}else fe({variables:{id:E(K.id)},onCompleted:(t,n)=>{if(n&&(n==null?void 0:n.length)>0){let e=g(n,e=>e.message);for(let t of e)a.error(t)}else N(()=>{F()}),a.success(e(`environment.CustomizedImageSuccessfullyDeleted`)),q(null)},onError:t=>{a.error(o(t,e(`environment.FailedToDeleteCustomizedImage`)))}})},onError:()=>{a.error(e(`environment.FailedToDeleteCustomizedImage`))}})},onCancel:()=>{q(null)}})]})},G=()=>{"use memo";
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
let e=(0,L.c)(17),{t}=C(),n;e[0]===Symbol.for(`react.memo_cache_sentinel`)?(n=N([`image`]).withDefault(`image`),e[0]=n):n=e[0];let[r,i]=P(`tab`,n),a;e[1]===i?a=e[2]:(a=e=>{e===`image`&&i(e)},e[1]=i,e[2]=a);let o;e[3]===t?o=e[4]:(o=t(`environment.Images`),e[3]=t,e[4]=o);let s;e[5]===o?s=e[6]:(s=[{key:`image`,label:o}],e[5]=o,e[6]=s);let c;e[7]===Symbol.for(`react.memo_cache_sentinel`)?(c=(0,U.jsx)(A,{rows:4}),e[7]=c):c=e[7];let l;e[8]===r?l=e[9]:(l=r===`image`&&(0,U.jsx)(W,{}),e[8]=r,e[9]=l);let u;e[10]===l?u=e[11]:(u=(0,U.jsx)(V.Suspense,{fallback:c,children:l}),e[10]=l,e[11]=u);let d;return e[12]!==r||e[13]!==a||e[14]!==s||e[15]!==u?(d=(0,U.jsx)(F,{activeTabKey:r,onTabChange:a,tabList:s,children:u}),e[12]=r,e[13]=a,e[14]=s,e[15]=u,e[16]=d):d=e[16],d};export{G as default};

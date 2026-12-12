import{a as e}from"./rolldown-runtime-BWaJ3C7D.js";import{a as t,r as n}from"./framework-CVPMN6D0.js";import{Ct as r,Hn as i,Kr as a,P as o,Vr as s,Y as c,cr as l,dn as u,ir as d,kn as f,nr as p,rr as m}from"./ui-DN0-KC5t.js";import{xs as h}from"./astryx-Bz8_Hhsn.js";import{cn as g,lt as _,ut as v,wn as y}from"./icons-qWF6-uW3.js";import{t as b}from"./relay-B3Lw2zIC.js";import{t as x}from"./BAISelect-BGQL7HgM.js";import{t as S}from"./BAITable-Ckj2nE4u.js";
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.

`BAIAllowedHostNamesSelect` on Astryx (to-astryx phase 3, wave 2 / W2-D).

antd `Select` + `Select.Option` children -> `BAISelect` with an `options`
array. `BAISelect` is now the Astryx-backed frontier wrapper (this file's
sibling), so this module keeps its antd-shaped surface (`mode="multiple"`,
`allowClear`, `placeholder`, `style`, `value`, `onChange`) with no direct antd
import of its own (P15).

PILOT-DECISION — **`Select.Option` children become `options`.** MAPPING §3.1
lists `OptGroup`/child-option syntax as having no destination; Astryx's
`Selector` is `options`-driven only. The two shapes were already equivalent
here (a flat list of `{value, label}` pairs where label === value), so this is
a rewrite of the call, not a change of behaviour.
*/
var C=n(),w=({...e})=>{let t=r();return(0,C.jsx)(x,{...e,options:l(t,e=>({value:e,label:e}))})},T={argumentDefinitions:[],kind:`Fragment`,metadata:null,name:`BAIAllowedVfolderHostsWithPermissionFromKeyPairResourcePolicyFragment`,selections:[{alias:null,args:null,kind:`ScalarField`,name:`allowed_vfolder_hosts`,storageKey:null}],type:`KeyPairResourcePolicy`,abstractKey:null};T.hash=`a9c58cd69e62182cd7a68a75e81c48c7`;var E={argumentDefinitions:[],kind:`Fragment`,metadata:null,name:`BAIAllowedVfolderHostsWithPermissionFromGroupFragment`,selections:[{alias:null,args:null,kind:`ScalarField`,name:`allowed_vfolder_hosts`,storageKey:null}],type:`GroupNode`,abstractKey:null};E.hash=`27383c90858e3deb78916da7a2df8518`;var D=(function(){var e=[{alias:null,args:null,concreteType:`PredefinedAtomicPermission`,kind:`LinkedField`,name:`vfolder_host_permissions`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`vfolder_host_permission_list`,storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:[],kind:`Fragment`,metadata:null,name:`BAIAllowedVfolderHostsWithPermissionQuery`,selections:e,type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[],kind:`Operation`,name:`BAIAllowedVfolderHostsWithPermissionQuery`,selections:e},params:{cacheID:`c0663cd792c7e10aaf1f1c8a7a572192`,id:null,metadata:{},name:`BAIAllowedVfolderHostsWithPermissionQuery`,operationKind:`query`,text:`query BAIAllowedVfolderHostsWithPermissionQuery {
  vfolder_host_permissions {
    vfolder_host_permission_list
  }
}
`}}})();D.hash=`50ff00f392a8e1476b30a736f2c09523`;var O=e(t(),1),k=b(),A=({allowedHostPermissionFrgmtFromKeyPair:e,allowedHostPermissionFrgmtFromGroup:t,allowedVfolderHostEntries:n})=>{let{t:r}=f(),{token:b}=h(),[x,w]=O.useState(),A=(0,k.useFragment)(T,e),j=(0,k.useFragment)(E,t),M=n?u(n):JSON.parse((A==null?void 0:A.allowed_vfolder_hosts)||(j==null?void 0:j.allowed_vfolder_hosts)||`{}`),{vfolder_host_permissions:N}=(0,k.useLazyLoadQuery)(D,{}),P=e=>{var t;return p(new Set(M[e]),new Set((N==null?void 0:N.vfolder_host_permission_list)||null))?`success`:((t=M[e])==null?void 0:t.length)>0?`warning`:`error`};return(0,C.jsxs)(C.Fragment,{children:[(0,C.jsx)(i,{gap:`xs`,wrap:`wrap`,children:l(a(M),e=>{let t=P(e);return(0,C.jsx)(c,{onClick:()=>{w(e)},type:`hover`,children:(0,C.jsxs)(i,{gap:`xxs`,align:`center`,children:[t===`error`?(0,C.jsx)(_,{size:14,"aria-hidden":`true`,focusable:!1,style:{color:b(`--color-error`)}}):(0,C.jsx)(v,{size:14,"aria-hidden":`true`,focusable:!1,style:{color:b(t===`success`?`--color-success`:`--color-warning`)}}),e]})},e)})}),(0,C.jsx)(o,{centered:!0,title:`${x} ${r(`comp:AllowedVfolderHostsWithPermission.Permission`)}`,open:!m(x),onCancel:()=>w(null),footer:null,children:(0,C.jsx)(S,{pagination:!1,size:`small`,dataSource:l(N==null?void 0:N.vfolder_host_permission_list,e=>({key:e,permission:e,isAllowed:d(s(M,x||``),e)})),columns:[{title:r(`comp:AllowedVfolderHostsWithPermission.Permission`),dataIndex:`permission`,key:`permission`},{title:r(`comp:AllowedVfolderHostsWithPermission.Allowed`),dataIndex:`isAllowed`,key:`isAllowed`,render:e=>(0,C.jsx)(i,{justify:`center`,children:e?(0,C.jsx)(g,{style:{color:b(`--preset-green-5`),fontSize:b(`--font-size-lg`)},size:`1em`}):(0,C.jsx)(y,{style:{color:b(`--preset-red-5`),fontSize:b(`--font-size-lg`)},size:`1em`})})}]})})]})};export{w as n,A as t};

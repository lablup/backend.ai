import{qt as e}from"./icons-Cm6SihIr.js";import{$ as t}from"./DefaultProviders-BjEaWL4q.js";import{t as n}from"./jsx-runtime-BapUIyWk.js";/* empty css            */import{t as r}from"./BAIFlex-BfQDEWcp.js";import{t as i}from"./react-relay-B0k9xlR3.js";import{n as a}from"./FolderExplorerOpener-BMrOM8wp.js";import{t as o}from"./BAIVFolderIdenticon-CneIYE6U.js";var s={argumentDefinitions:[],kind:`Fragment`,metadata:null,name:`FolderLink_vfolderNode`,selections:[{alias:null,args:null,kind:`ScalarField`,name:`row_id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null},{args:null,kind:`FragmentSpread`,name:`VFolderNodeIdenticonFragment`}],type:`VirtualFolderNode`,abstractKey:null};s.hash=`fcdabede98521b5a4d2b25506908e356`;var c={argumentDefinitions:[],kind:`Fragment`,metadata:null,name:`VFolderNodeIdenticonFragment`,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null}],type:`VirtualFolderNode`,abstractKey:null};c.hash=`d78fd4251748b63aa2174c9dfc1a178e`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var l=i(),u=n(),d=({vfolderNodeIdenticonFrgmt:e,style:t})=>{let n=(0,l.useFragment)(c,e);return(0,u.jsx)(o,{seed:n==null?void 0:n.id,style:t})},f=({vfolderNodeFragment:n,folderId:i,folderName:o,showIcon:c,...f})=>{
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
let{generateFolderPath:p}=a(),m=(0,l.useFragment)(s,n);return(0,u.jsxs)(r,{gap:`xs`,align:`start`,style:{minWidth:0,maxWidth:`100%`},children:[m?(0,u.jsx)(d,{vfolderNodeIdenticonFrgmt:m,style:{flexShrink:0,marginTop:`0.25em`}}):c?(0,u.jsx)(e,{style:{flexShrink:0,marginTop:`0.25em`},size:`1em`}):null,(0,u.jsx)(t,{to:p(i??(m==null?void 0:m.row_id)??``),style:{wordBreak:`break-all`,minWidth:0},...f,children:o??(m==null?void 0:m.name)??``})]})};export{f as t};

import{a as e}from"./rolldown-runtime-BWaJ3C7D.js";import{a as t,i as n}from"./framework-CVPMN6D0.js";import{G as r,W as i}from"./helper-DVZEHe3d.js";
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var a=n(),o=e(t(),1),s=`action`,c=(e,t)=>{"use memo";let n=(0,a.c)(15),c=t===void 0||t,l=i(),u=r(),d;n[0]===l.search?d=n[1]:(d=new URLSearchParams(l.search).get(s),n[0]=l.search,n[1]=d);let f=d,p;n[2]!==l.hash||n[3]!==l.search||n[4]!==l.state||n[5]!==u||n[6]!==e?(p=()=>{e();let t=new URLSearchParams(l.search);t.delete(s),u({search:t.toString(),hash:l.hash},{replace:!0,state:l.state})},n[2]=l.hash,n[3]=l.search,n[4]=l.state,n[5]=u,n[6]=e,n[7]=p):p=n[7];let m=(0,o.useEffectEvent)(p),h;n[8]!==f||n[9]!==m||n[10]!==c?(h=()=>{c&&f===`add`&&m()},n[8]=f,n[9]=m,n[10]=c,n[11]=h):h=n[11];let g;n[12]!==f||n[13]!==c?(g=[f,c],n[12]=f,n[13]=c,n[14]=g):g=n[14],(0,o.useEffect)(h,g)};export{c as n,s as t};

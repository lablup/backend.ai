import{a as e}from"./rolldown-runtime-BWaJ3C7D.js";import{a as t,i as n}from"./framework-CVPMN6D0.js";import{W as r}from"./router-BAVgsFoR.js";import{H as i}from"./helper-DVZEHe3d.js";import{t as a}from"./i18n-tvR15jpE.js";import{B as o,u as s}from"./DefaultProviders-CzhMJg0D.js";
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var c=n(),l=e(t(),1),u=`userSettingsSaveFailed`,d=()=>{"use memo";let e=(0,c.c)(10),{t}=a(),n=i(),{upsertNotification:d,clearNotification:f}=s(),p=r(o),m;e[0]!==(n==null?void 0:n.is_superadmin)||e[1]!==f||e[2]!==p||e[3]!==t||e[4]!==d?(m=()=>{p?d({key:u,type:`warning`,title:t(`userSettings.SaveFailed`),description:t(`userSettings.SaveFailedDesc`),...n!=null&&n.is_superadmin?{to:`/admin/diagnostics`,toText:t(`diagnostics.ViewDiagnostics`)}:{},open:!0,duration:0}):f(u)},e[0]=n==null?void 0:n.is_superadmin,e[1]=f,e[2]=p,e[3]=t,e[4]=d,e[5]=m):m=e[5];let h=(0,l.useEffectEvent)(m),g;e[6]===h?g=e[7]:(g=()=>{h()},e[6]=h,e[7]=g);let _;return e[8]===p?_=e[9]:(_=[p],e[8]=p,e[9]=_),(0,l.useEffect)(g,_),null};export{d as default};

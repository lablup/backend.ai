import{aQ as r,hW as a,r as n}from"./index-BWbSHtFJ.js";/**
 @license
 Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
 */const i=()=>{const e=r(a);return n.useMemo(()=>{const t=localStorage.getItem("backendaiwebui.api_endpoint");return t?t.replace(/^"+|"+$/g,""):e!=null&&e.api_endpoint?e.api_endpoint:""},[e])};export{i as u};

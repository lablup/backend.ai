import{i as e}from"./useWebUIConfig-B2nW2rV8.js";
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var t=null,n=null,r=()=>{let e=localStorage.getItem(`backendaiwebui.api_endpoint`);return e?e.replace(/^"+|"+$/g,``).trim():``},i=async()=>{var t;let{config:n}=await e(),i=n==null||(t=n.general)==null?void 0:t.apiEndpoint;return(typeof i==`string`?i.trim():``)||r()},a=()=>{if(t!==null)return t;throw n||(n=i().then(e=>e?(t=e,e):(n=null,e),e=>{throw n=null,e})),n};export{a as t};

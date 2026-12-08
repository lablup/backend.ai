import{i as e,r as t}from"./framework-CVPMN6D0.js";import{w as n}from"./helper-D7yU-Rze.js";import{cr as r}from"./ui-DN0-KC5t.js";import{t as i}from"./i18n-tvR15jpE.js";import{t as a}from"./relay-B3Lw2zIC.js";import{t as o}from"./BAISelect-BGQL7HgM.js";var s=e(),c=(function(){var e=[{alias:null,args:null,concreteType:`UserResourcePolicy`,kind:`LinkedField`,name:`user_resource_policies`,plural:!0,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`created_at`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`max_vfolder_count`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`max_session_count_per_model_session`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`max_quota_scope_size`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`max_customized_image_count`,storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:[],kind:`Fragment`,metadata:null,name:`UserResourcePolicySelectQuery`,selections:e,type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[],kind:`Operation`,name:`UserResourcePolicySelectQuery`,selections:e},params:{cacheID:`9dfe965d8dfbafbfbe865685d981fe04`,id:null,metadata:{},name:`UserResourcePolicySelectQuery`,operationKind:`query`,text:`query UserResourcePolicySelectQuery {
  user_resource_policies {
    id
    name
    created_at
    max_vfolder_count
    max_session_count_per_model_session
    max_quota_scope_size
    max_customized_image_count
  }
}
`}}})();c.hash=`ae141e3363c8ae47e2c29f16f28e53ea`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var l=a(),u=t(),d=e=>{"use memo";let t=(0,s.c)(13),{t:n}=i(),a,d;t[0]===Symbol.for(`react.memo_cache_sentinel`)?(a={},d={fetchPolicy:`store-and-network`},t[0]=a,t[1]=d):(a=t[0],d=t[1]);let{user_resource_policies:m}=(0,l.useLazyLoadQuery)(c,a,d),h;t[2]===n?h=t[3]:(h=n(`resourcePolicy.ResourcePolicy`),t[2]=n,t[3]=h);let g;t[4]===n?g=t[5]:(g=n(`credential.SelectPolicy`),t[4]=n,t[5]=g);let _;t[6]===m?_=t[7]:(_=r(m,f).sort(p),t[6]=m,t[7]=_);let v;return t[8]!==e||t[9]!==h||t[10]!==g||t[11]!==_?(v=(0,u.jsx)(o,{"aria-label":h,placeholder:g,options:_,...e}),t[8]=e,t[9]=h,t[10]=g,t[11]=_,t[12]=v):v=t[12],v};function f(e){return{value:(e==null?void 0:e.name)??``,label:(e==null?void 0:e.name)??``}}function p(e,t){return n(e==null?void 0:e.label,t==null?void 0:t.label)}export{d as t};

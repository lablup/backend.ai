import{a as e}from"./rolldown-runtime-BWaJ3C7D.js";import{a as t,i as n}from"./framework-CVPMN6D0.js";import{H as r,z as i}from"./helper-D7yU-Rze.js";import{on as a}from"./ui-DN0-KC5t.js";import{t as o}from"./relay-B3Lw2zIC.js";var s=n(),c=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`accessKey`}],t=[{alias:null,args:[{kind:`Variable`,name:`access_key`,variableName:`accessKey`}],concreteType:`KeyPair`,kind:`LinkedField`,name:`keypair`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`resource_policy`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`concurrency_used`,storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`hooksUsingRelay_KeyPairQuery`,selections:t,type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`hooksUsingRelay_KeyPairQuery`,selections:t},params:{cacheID:`1f8fc324e9907111de581f5cd2dc3640`,id:null,metadata:{},name:`hooksUsingRelay_KeyPairQuery`,operationKind:`query`,text:`query hooksUsingRelay_KeyPairQuery(
  $accessKey: String!
) {
  keypair(access_key: $accessKey) {
    id
    resource_policy
    concurrency_used
  }
}
`}}})();c.hash=`d8f5c91f0fc46a3366f57566ab688d81`;var l=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`name`}],t=[{alias:null,args:[{kind:`Variable`,name:`name`,variableName:`name`}],concreteType:`KeyPairResourcePolicy`,kind:`LinkedField`,name:`keypair_resource_policy`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`max_containers_per_session`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`max_concurrent_sessions`,storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`hooksUsingRelay_KeyPairResourcePolicyQuery`,selections:t,type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`hooksUsingRelay_KeyPairResourcePolicyQuery`,selections:t},params:{cacheID:`ad7039c1935637fe3f3841f0ea8bf347`,id:null,metadata:{},name:`hooksUsingRelay_KeyPairResourcePolicyQuery`,operationKind:`query`,text:`query hooksUsingRelay_KeyPairResourcePolicyQuery(
  $name: String!
) {
  keypair_resource_policy(name: $name) {
    max_containers_per_session
    max_concurrent_sessions
  }
}
`}}})();l.hash=`f3f7364c63aefe9b03111b584c48c103`;var u=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`id`}],t=[{kind:`Variable`,name:`id`,variableName:`id`}],n={alias:null,args:null,concreteType:`ImageV2IdentityInfo`,kind:`LinkedField`,name:`identity`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`canonicalName`,storageKey:null}],storageKey:null};return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`hooksUsingRelay_ImageCanonicalNameQuery`,selections:[{alias:null,args:t,concreteType:`ImageV2`,kind:`LinkedField`,name:`imageV2`,plural:!1,selections:[n],storageKey:null}],type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`hooksUsingRelay_ImageCanonicalNameQuery`,selections:[{alias:null,args:t,concreteType:`ImageV2`,kind:`LinkedField`,name:`imageV2`,plural:!1,selections:[n,{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null}],storageKey:null}]},params:{cacheID:`558d007b29459001f7e11ab7c77f04bf`,id:null,metadata:{},name:`hooksUsingRelay_ImageCanonicalNameQuery`,operationKind:`query`,text:`query hooksUsingRelay_ImageCanonicalNameQuery(
  $id: ID!
) {
  imageV2(id: $id) {
    identity {
      canonicalName
    }
    id
  }
}
`}}})();u.hash=`2b692ed8ddc7d228e00b9577e8585a15`;var d=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`id`},{defaultValue:null,kind:`LocalArgument`,name:`scope`}],t=[{fields:[{fields:[{kind:`Variable`,name:`equals`,variableName:`id`}],kind:`ObjectValue`,name:`id`}],kind:`ObjectValue`,name:`filter`},{kind:`Literal`,name:`limit`,value:1},{kind:`Variable`,name:`scope`,variableName:`scope`}],n={alias:null,args:null,concreteType:`ImageV2IdentityInfo`,kind:`LinkedField`,name:`identity`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`canonicalName`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`architecture`,storageKey:null}],storageKey:null};return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`hooksUsingRelay_ScopedImageReferenceQuery`,selections:[{alias:null,args:t,concreteType:`ImageV2Connection`,kind:`LinkedField`,name:`scopedImagesV2`,plural:!1,selections:[{alias:null,args:null,concreteType:`ImageV2Edge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`ImageV2`,kind:`LinkedField`,name:`node`,plural:!1,selections:[n],storageKey:null}],storageKey:null}],storageKey:null}],type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`hooksUsingRelay_ScopedImageReferenceQuery`,selections:[{alias:null,args:t,concreteType:`ImageV2Connection`,kind:`LinkedField`,name:`scopedImagesV2`,plural:!1,selections:[{alias:null,args:null,concreteType:`ImageV2Edge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`ImageV2`,kind:`LinkedField`,name:`node`,plural:!1,selections:[n,{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}]},params:{cacheID:`fab5172f99ca7cbdd0a8ce894b1dff41`,id:null,metadata:{},name:`hooksUsingRelay_ScopedImageReferenceQuery`,operationKind:`query`,text:`query hooksUsingRelay_ScopedImageReferenceQuery(
  $id: UUID!
  $scope: ImageSearchScope!
) {
  scopedImagesV2(scope: $scope, filter: {id: {equals: $id}}, limit: 1) {
    edges {
      node {
        identity {
          canonicalName
          architecture
        }
        id
      }
    }
  }
}
`}}})();d.hash=`64331ab01b07af6759f80b8c8fd0f0a4`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var f=e(t(),1),p=o(),m=(e,t={fetchPolicy:`store-and-network`})=>{let[n,r]=a(`first`),{keypair:i}=(0,p.useLazyLoadQuery)(c,{accessKey:e},{...t,fetchKey:n+t.fetchKey});return[i,{refresh:(0,f.useCallback)(()=>{r()},[r])}]},h=(e={fetchPolicy:`store-and-network`})=>{let[t,n]=a(`first`),i=r(),[o]=m(i==null?void 0:i._config.accessKey),{keypair_resource_policy:s}=(0,p.useLazyLoadQuery)(l,{name:(o==null?void 0:o.resource_policy)||``},{...e,fetchKey:t+e.fetchKey}),c=(0,f.useCallback)(()=>{n()},[n]);return[{keypairResourcePolicy:s||{},keypair:o||{},sessionLimitAndRemaining:{max:(s||{}).max_concurrent_sessions||2147483647,remaining:((s||{}).max_concurrent_sessions||2147483647)-((o||{}).concurrency_used||0)}},{refresh:c}]},g=(e,t)=>{"use memo";var n;let r=(0,s.c)(12),a;r[0]===t?a=r[1]:(a=t===void 0?{fetchPolicy:`store-or-network`}:t,r[0]=t,r[1]=a);let o=a,{id:c}=i(),l;r[2]===c?l=r[3]:(l={domain:[{value:c}]},r[2]=c,r[3]=l);let u=l,f=e??``,m;r[4]===u?m=r[5]:(m={...u,public:!0},r[4]=u,r[5]=m);let h;r[6]!==f||r[7]!==m?(h={id:f,scope:m},r[6]=f,r[7]=m,r[8]=h):h=r[8];let g;r[9]!==e||r[10]!==o?(g=e?o:{...o,fetchPolicy:`store-only`},r[9]=e,r[10]=o,r[11]=g):g=r[11];let _=(0,p.useLazyLoadQuery)(d,h,g);if(!e)return null;let v=(n=_.scopedImagesV2)==null||(n=n.edges)==null||(n=n[0])==null||(n=n.node)==null?void 0:n.identity;return v!=null&&v.canonicalName?v.architecture?`${v.canonicalName}@${v.architecture}`:v.canonicalName:e};export{g as n,h as t};

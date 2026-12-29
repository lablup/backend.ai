import{A as e}from"./router-D2WCgla4.js";import{H as t}from"./helper-D7yU-Rze.js";import{t as n}from"./relay-B3Lw2zIC.js";var r=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`accessKey`}],t={alias:null,args:[{fields:[{fields:[{kind:`Variable`,name:`equals`,variableName:`accessKey`}],kind:`ObjectValue`,name:`accessKey`}],kind:`ObjectValue`,name:`filter`},{kind:`Literal`,name:`limit`,value:1}],concreteType:`KeyPairConnection`,kind:`LinkedField`,name:`myKeypairs`,plural:!1,selections:[{alias:null,args:null,concreteType:`KeyPairV2Edge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`KeyPairV2`,kind:`LinkedField`,name:`node`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`resourcePolicy`,storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null};return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`useMergedAllowedStorageHostPermission_KeypairQuery`,selections:[{kind:`RequiredField`,field:t,action:`THROW`}],type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`useMergedAllowedStorageHostPermission_KeypairQuery`,selections:[t]},params:{cacheID:`479eed23a50856c0b03fcb0cd95ad20f`,id:null,metadata:{},name:`useMergedAllowedStorageHostPermission_KeypairQuery`,operationKind:`query`,text:`query useMergedAllowedStorageHostPermission_KeypairQuery(
  $accessKey: String!
) {
  myKeypairs(filter: {accessKey: {equals: $accessKey}}, limit: 1) {
    edges {
      node {
        id
        resourcePolicy
      }
    }
  }
}
`}}})();r.hash=`d1110585d475bb5b2a2779e581e9751b`;var i=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`domainName`},{defaultValue:null,kind:`LocalArgument`,name:`projectId`},{defaultValue:null,kind:`LocalArgument`,name:`resourcePolicyName`},{defaultValue:null,kind:`LocalArgument`,name:`skipProjectScope`}],t=[{alias:null,args:null,kind:`ScalarField`,name:`allowed_vfolder_hosts`,storageKey:null}],n=[{alias:null,args:[{kind:`Variable`,name:`name`,variableName:`domainName`}],concreteType:`Domain`,kind:`LinkedField`,name:`domain`,plural:!1,selections:t,storageKey:null},{condition:`skipProjectScope`,kind:`Condition`,passingValue:!1,selections:[{alias:null,args:[{kind:`Variable`,name:`domain_name`,variableName:`domainName`},{kind:`Variable`,name:`id`,variableName:`projectId`}],concreteType:`Group`,kind:`LinkedField`,name:`group`,plural:!1,selections:t,storageKey:null}]},{alias:null,args:[{kind:`Variable`,name:`name`,variableName:`resourcePolicyName`}],concreteType:`KeyPairResourcePolicy`,kind:`LinkedField`,name:`keypair_resource_policy`,plural:!1,selections:t,storageKey:null}];return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`useMergedAllowedStorageHostPermission_AllowedVFolderHostsQuery`,selections:n,type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`useMergedAllowedStorageHostPermission_AllowedVFolderHostsQuery`,selections:n},params:{cacheID:`d7039e705450efc38a646cd5cdc70184`,id:null,metadata:{},name:`useMergedAllowedStorageHostPermission_AllowedVFolderHostsQuery`,operationKind:`query`,text:`query useMergedAllowedStorageHostPermission_AllowedVFolderHostsQuery(
  $domainName: String
  $projectId: UUID!
  $resourcePolicyName: String
  $skipProjectScope: Boolean!
) {
  domain(name: $domainName) {
    allowed_vfolder_hosts
  }
  group(id: $projectId, domain_name: $domainName) @skip(if: $skipProjectScope) {
    allowed_vfolder_hosts
  }
  keypair_resource_policy(name: $resourcePolicyName) {
    allowed_vfolder_hosts
  }
}
`}}})();i.hash=`ad7ef1c40361740cddc3f40566121f8c`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var a=n(),o=`00000000-0000-0000-0000-000000000000`,s=(n,s,c)=>{var l,u,d,f;let p=t(),{myKeypairs:m}=(0,a.useLazyLoadQuery)(r,{accessKey:c},{fetchPolicy:`store-or-network`}),h=(l=m.edges[0])==null?void 0:l.node;if(!h)throw Error(`No keypair holds the access key ${c}.`);let g=(0,a.useLazyLoadQuery)(i,{domainName:n,projectId:s??o,resourcePolicyName:h.resourcePolicy,skipProjectScope:s===null},{fetchPolicy:`store-or-network`}),_=JSON.parse((g==null||(u=g.domain)==null?void 0:u.allowed_vfolder_hosts)||`{}`),v=JSON.parse((g==null||(d=g.group)==null?void 0:d.allowed_vfolder_hosts)||`{}`),y=JSON.parse((g==null||(f=g.keypair_resource_policy)==null?void 0:f.allowed_vfolder_hosts)||`{}`),b=e=>[...new Set([].concat(...e.filter(Boolean)))],{data:x}=e({queryKey:[`vhostInfo`],queryFn:async()=>await p.vfolder.list_hosts(),staleTime:3e5,gcTime:0});return{StorageHostPermissionByDomain:_,StorageHostPermissionByGroup:v,StorageHostPermissionByResourcePolicy:y,unitedAllowedPermissionByVolume:Object.assign({},...x.allowed.map(e=>({[e]:b([_[e],v[e],y[e]])})))}};export{s as t};

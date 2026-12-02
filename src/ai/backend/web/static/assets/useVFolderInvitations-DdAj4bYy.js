import{t as e}from"./compiler-runtime-B6mv2hSz.js";import{h as t}from"./DefaultProviders-BjEaWL4q.js";import{L as n}from"./useWebUIConfig-CaemH3-D.js";import{M as r,Tt as i}from"./helper-CWEq2B-F.js";import{L as a,St as o,_t as s,at as c,lt as l,mt as u,o as d}from"./lodash-DTqlnsfv.js";/* empty css            */import{a as f}from"./hooks-Bw9Y422o.js";import{t as p}from"./react-relay-B0k9xlR3.js";import{c as m}from"./useAppConfig-C9TQEqh-.js";import{i as h}from"./useThemeMode-BSLyZ-fQ.js";import{n as g}from"./useAccessibleProjects-BDrAnJhR.js";import{t as _}from"./utils-Dz8Wv3a_.js";var v=e(),y=(function(){var e=[{kind:`Literal`,name:`filter`,value:{status:{equals:`PENDING`}}},{kind:`Literal`,name:`limit`,value:100},{kind:`Literal`,name:`orderBy`,value:[{direction:`DESC`,field:`CREATED_AT`}]},{kind:`Literal`,name:`sides`,value:[`RECIPIENT`]}],t={alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},n={alias:null,args:null,kind:`ScalarField`,name:`status`,storageKey:null},r={alias:null,args:null,kind:`ScalarField`,name:`permissions`,storageKey:null},i={alias:null,args:null,kind:`ScalarField`,name:`targetEntityType`,storageKey:null},a={alias:null,args:null,kind:`ScalarField`,name:`targetEntityId`,storageKey:null},o={alias:null,args:null,kind:`ScalarField`,name:`createdAt`,storageKey:null},s={alias:null,args:null,concreteType:`UserV2BasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`email`,storageKey:null}],storageKey:null},c={alias:null,args:null,kind:`ScalarField`,name:`__typename`,storageKey:null},l={kind:`InlineFragment`,selections:[{alias:null,args:null,concreteType:`VFolderMetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null}],storageKey:null}],type:`VFolder`,abstractKey:null},u={alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},d=[u];return{fragment:{argumentDefinitions:[],kind:`Fragment`,metadata:null,name:`useVFolderInvitationsQuery`,selections:[{alias:null,args:e,concreteType:`EntityShareConnection`,kind:`LinkedField`,name:`myEntityShares`,plural:!1,selections:[{alias:null,args:null,concreteType:`EntityShareEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`EntityShare`,kind:`LinkedField`,name:`node`,plural:!1,selections:[t,n,r,i,a,o,{alias:null,args:null,concreteType:`UserV2`,kind:`LinkedField`,name:`sharer`,plural:!1,selections:[s],storageKey:null},{alias:null,args:null,concreteType:null,kind:`LinkedField`,name:`targetEntity`,plural:!1,selections:[c,l],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:`myEntityShares(filter:{"status":{"equals":"PENDING"}},limit:100,orderBy:[{"direction":"DESC","field":"CREATED_AT"}],sides:["RECIPIENT"])`}],type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[],kind:`Operation`,name:`useVFolderInvitationsQuery`,selections:[{alias:null,args:e,concreteType:`EntityShareConnection`,kind:`LinkedField`,name:`myEntityShares`,plural:!1,selections:[{alias:null,args:null,concreteType:`EntityShareEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`EntityShare`,kind:`LinkedField`,name:`node`,plural:!1,selections:[t,n,r,i,a,o,{alias:null,args:null,concreteType:`UserV2`,kind:`LinkedField`,name:`sharer`,plural:!1,selections:[s,u],storageKey:null},{alias:null,args:null,concreteType:null,kind:`LinkedField`,name:`targetEntity`,plural:!1,selections:[c,l,{kind:`InlineFragment`,selections:d,type:`Node`,abstractKey:`__isNode`},{kind:`InlineFragment`,selections:d,type:`ArtifactRegistry`,abstractKey:null}],storageKey:null},u],storageKey:null}],storageKey:null}],storageKey:`myEntityShares(filter:{"status":{"equals":"PENDING"}},limit:100,orderBy:[{"direction":"DESC","field":"CREATED_AT"}],sides:["RECIPIENT"])`}]},params:{cacheID:`59c30f2ab8d4319c9061ce34e21d7f28`,id:null,metadata:{},name:`useVFolderInvitationsQuery`,operationKind:`query`,text:`query useVFolderInvitationsQuery {
  myEntityShares(sides: [RECIPIENT], filter: {status: {equals: PENDING}}, orderBy: [{field: CREATED_AT, direction: "DESC"}], limit: 100) {
    edges {
      node {
        entityId
        status
        permissions
        targetEntityType
        targetEntityId
        createdAt
        sharer {
          basicInfo {
            email
          }
          id
        }
        targetEntity {
          __typename
          ... on VFolder {
            metadata {
              name
            }
          }
          ... on Node {
            __isNode: __typename
            id
          }
          ... on ArtifactRegistry {
            id
          }
        }
        id
      }
    }
  }
}
`}}})();y.hash=`cfc89c0bad7f355cdb962928b147a345`;var b=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`targets`}],t=[{alias:null,args:[{fields:[{kind:`Variable`,name:`targets`,variableName:`targets`}],kind:`ObjectValue`,name:`input`}],concreteType:`MyAtomicBulkScopePermissionsPayload`,kind:`LinkedField`,name:`myAtomicBulkScopePermissions`,plural:!1,selections:[{alias:null,args:null,concreteType:`ScopeEntityPermission`,kind:`LinkedField`,name:`items`,plural:!0,selections:[{alias:null,args:null,kind:`ScalarField`,name:`scopeId`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`permissions`,storageKey:null}],storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`useVFolderInvitationsProjectAnswerersQuery`,selections:t,type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`useVFolderInvitationsProjectAnswerersQuery`,selections:t},params:{cacheID:`f5d34b46fb6351ffa0444b8f7e41694b`,id:null,metadata:{},name:`useVFolderInvitationsProjectAnswerersQuery`,operationKind:`query`,text:`query useVFolderInvitationsProjectAnswerersQuery(
  $targets: [PermissionTarget!]!
) {
  myAtomicBulkScopePermissions(input: {targets: $targets}) {
    items {
      scopeId
      permissions
    }
  }
}
`}}})();b.hash=`0fbd5a4bc7e5a1f95a1d690bc9e8d8a4`;var x=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`projects`}],t=[{kind:`Literal`,name:`filter`,value:{status:{equals:`PENDING`}}},{kind:`Literal`,name:`limit`,value:100},{kind:`Literal`,name:`orderBy`,value:[{direction:`DESC`,field:`CREATED_AT`}]},{fields:[{kind:`Variable`,name:`recipientProject`,variableName:`projects`}],kind:`ObjectValue`,name:`scope`}],n={alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},r={alias:null,args:null,kind:`ScalarField`,name:`status`,storageKey:null},i={alias:null,args:null,kind:`ScalarField`,name:`permissions`,storageKey:null},a={alias:null,args:null,kind:`ScalarField`,name:`targetEntityType`,storageKey:null},o={alias:null,args:null,kind:`ScalarField`,name:`targetEntityId`,storageKey:null},s={alias:null,args:null,kind:`ScalarField`,name:`createdAt`,storageKey:null},c={alias:null,args:null,kind:`ScalarField`,name:`recipientEntityType`,storageKey:null},l={alias:null,args:null,kind:`ScalarField`,name:`recipientEntityId`,storageKey:null},u={alias:null,args:null,concreteType:`UserV2BasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`email`,storageKey:null}],storageKey:null},d={alias:null,args:null,kind:`ScalarField`,name:`__typename`,storageKey:null},f={kind:`InlineFragment`,selections:[{alias:null,args:null,concreteType:`VFolderMetadataInfo`,kind:`LinkedField`,name:`metadata`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null}],storageKey:null}],type:`VFolder`,abstractKey:null},p={alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},m=[p];return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`useVFolderInvitationsProjectSharesQuery`,selections:[{alias:null,args:t,concreteType:`EntityShareConnection`,kind:`LinkedField`,name:`entityShares`,plural:!1,selections:[{alias:null,args:null,concreteType:`EntityShareEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`EntityShare`,kind:`LinkedField`,name:`node`,plural:!1,selections:[n,r,i,a,o,s,c,l,{alias:null,args:null,concreteType:`UserV2`,kind:`LinkedField`,name:`sharer`,plural:!1,selections:[u],storageKey:null},{alias:null,args:null,concreteType:null,kind:`LinkedField`,name:`targetEntity`,plural:!1,selections:[d,f],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null}],type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`useVFolderInvitationsProjectSharesQuery`,selections:[{alias:null,args:t,concreteType:`EntityShareConnection`,kind:`LinkedField`,name:`entityShares`,plural:!1,selections:[{alias:null,args:null,concreteType:`EntityShareEdge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`EntityShare`,kind:`LinkedField`,name:`node`,plural:!1,selections:[n,r,i,a,o,s,c,l,{alias:null,args:null,concreteType:`UserV2`,kind:`LinkedField`,name:`sharer`,plural:!1,selections:[u,p],storageKey:null},{alias:null,args:null,concreteType:null,kind:`LinkedField`,name:`targetEntity`,plural:!1,selections:[d,f,{kind:`InlineFragment`,selections:m,type:`Node`,abstractKey:`__isNode`},{kind:`InlineFragment`,selections:m,type:`ArtifactRegistry`,abstractKey:null}],storageKey:null},p],storageKey:null}],storageKey:null}],storageKey:null}]},params:{cacheID:`fd0badb7378b9552d925ce62f4090a96`,id:null,metadata:{},name:`useVFolderInvitationsProjectSharesQuery`,operationKind:`query`,text:`query useVFolderInvitationsProjectSharesQuery(
  $projects: [UUIDScope!]!
) {
  entityShares(scope: {recipientProject: $projects}, filter: {status: {equals: PENDING}}, orderBy: [{field: CREATED_AT, direction: "DESC"}], limit: 100) {
    edges {
      node {
        entityId
        status
        permissions
        targetEntityType
        targetEntityId
        createdAt
        recipientEntityType
        recipientEntityId
        sharer {
          basicInfo {
            email
          }
          id
        }
        targetEntity {
          __typename
          ... on VFolder {
            metadata {
              name
            }
          }
          ... on Node {
            __isNode: __typename
            id
          }
          ... on ArtifactRegistry {
            id
          }
        }
        id
      }
    }
  }
}
`}}})();x.hash=`a7f613b60e5efd8bfb9cb870769f3860`;var S=(function(){var e=[{kind:`Literal`,name:`filter`,value:{isActive:!0}},{kind:`Literal`,name:`limit`,value:100}],t={alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},n={alias:null,args:null,concreteType:`ProjectBasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null}],storageKey:null},r={alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null};return{fragment:{argumentDefinitions:[],kind:`Fragment`,metadata:null,name:`useVFolderInvitationsMemberProjectsQuery`,selections:[{alias:null,args:null,concreteType:`UserV2`,kind:`LinkedField`,name:`myUserV2`,plural:!1,selections:[{alias:null,args:e,concreteType:`ProjectV2Connection`,kind:`LinkedField`,name:`projects`,plural:!1,selections:[{alias:null,args:null,concreteType:`ProjectV2Edge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`ProjectV2`,kind:`LinkedField`,name:`node`,plural:!1,selections:[t,n],storageKey:null}],storageKey:null}],storageKey:`projects(filter:{"isActive":true},limit:100)`}],storageKey:null}],type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:[],kind:`Operation`,name:`useVFolderInvitationsMemberProjectsQuery`,selections:[{alias:null,args:null,concreteType:`UserV2`,kind:`LinkedField`,name:`myUserV2`,plural:!1,selections:[{alias:null,args:e,concreteType:`ProjectV2Connection`,kind:`LinkedField`,name:`projects`,plural:!1,selections:[{alias:null,args:null,concreteType:`ProjectV2Edge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`ProjectV2`,kind:`LinkedField`,name:`node`,plural:!1,selections:[t,n,r],storageKey:null}],storageKey:null}],storageKey:`projects(filter:{"isActive":true},limit:100)`},r],storageKey:null}]},params:{cacheID:`3f6171d1dd7c94c7cd25c7a33239cbe4`,id:null,metadata:{},name:`useVFolderInvitationsMemberProjectsQuery`,operationKind:`query`,text:`query useVFolderInvitationsMemberProjectsQuery {
  myUserV2 {
    projects(filter: {isActive: true}, limit: 100) {
      edges {
        node {
          entityId
          basicInfo {
            name
          }
          id
        }
      }
    }
    id
  }
}
`}}})();S.hash=`812b0bedf1a2ebfd285bb5948330b890`;var C=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`id`}],t=[{alias:null,args:[{kind:`Variable`,name:`id`,variableName:`id`}],concreteType:`EntitySharePayload`,kind:`LinkedField`,name:`acceptEntityShare`,plural:!1,selections:[{alias:null,args:null,concreteType:`EntityShare`,kind:`LinkedField`,name:`share`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`status`,storageKey:null}],storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`useVFolderInvitationsAcceptMutation`,selections:t,type:`Mutation`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`useVFolderInvitationsAcceptMutation`,selections:t},params:{cacheID:`4a9451b7f9a52cf6f07818ba62216b2e`,id:null,metadata:{},name:`useVFolderInvitationsAcceptMutation`,operationKind:`mutation`,text:`mutation useVFolderInvitationsAcceptMutation(
  $id: UUID!
) {
  acceptEntityShare(id: $id) {
    share {
      id
      status
    }
  }
}
`}}})();C.hash=`19aeb7a0dc8935ae11ab278a3972c9e5`;var w=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`id`}],t=[{alias:null,args:[{kind:`Variable`,name:`id`,variableName:`id`}],concreteType:`EntitySharePayload`,kind:`LinkedField`,name:`rejectEntityShare`,plural:!1,selections:[{alias:null,args:null,concreteType:`EntityShare`,kind:`LinkedField`,name:`share`,plural:!1,selections:[{alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},{alias:null,args:null,kind:`ScalarField`,name:`status`,storageKey:null}],storageKey:null}],storageKey:null}];return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`useVFolderInvitationsRejectMutation`,selections:t,type:`Mutation`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`useVFolderInvitationsRejectMutation`,selections:t},params:{cacheID:`702788d6c1431143aa5967a70949afa0`,id:null,metadata:{},name:`useVFolderInvitationsRejectMutation`,operationKind:`mutation`,text:`mutation useVFolderInvitationsRejectMutation(
  $id: UUID!
) {
  rejectEntityShare(id: $id) {
    share {
      id
      status
    }
  }
}
`}}})();w.hash=`62fe2c960f93031827ca05e2f8135f88`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var T=p(),E=`vfolder`,D=`project`,O=100,k=(e,t)=>(e==null?void 0:e.toLowerCase())===t,A=(e,t)=>a(s(d(o(e,e=>e.status===`PENDING`&&k(e.targetEntityType,E)),`entityId`),e=>{var n,r;return{id:e.entityId,vfolderId:e.targetEntityId,vfolderName:((n=e.targetEntity)==null?void 0:n.__typename)===`VFolder`&&`metadata`in e.targetEntity?e.targetEntity.metadata.name:null,sharerEmail:((r=e.sharer)==null?void 0:r.basicInfo.email)??null,permissions:e.permissions,createdAt:e.createdAt,...t&&k(e.recipientEntityType,D)&&{recipientProjectName:t[e.recipientEntityId??``]??e.recipientEntityId??void 0}}}),`createdAt`,`desc`),j=y,M=b,N=x,P=S,F=async e=>{var t,n;if(c(e))return[];let r=await(0,T.fetchQuery)(m,M,{targets:s(e,e=>({scopeType:D,scopeId:e,entityType:`entity_share`}))},{fetchPolicy:`network-only`}).toPromise(),i=s(o(r==null||(t=r.myAtomicBulkScopePermissions)==null?void 0:t.items,e=>l(e.permissions,`UPDATE`)),`scopeId`);if(c(i))return[];let a=await(0,T.fetchQuery)(m,N,{projects:s(i,e=>({value:e}))},{fetchPolicy:`network-only`}).toPromise();return s(a==null||(n=a.entityShares)==null?void 0:n.edges,e=>e.node)},I=async()=>{var e;let t=await(0,T.fetchQuery)(m,j,{},{fetchPolicy:`network-only`}).toPromise();return s(t==null||(e=t.myEntityShares)==null?void 0:e.edges,e=>e.node)},L=async()=>{var e;let[t,n]=await Promise.all([I(),(0,T.fetchQuery)(m,P,{},{fetchPolicy:`network-only`}).toPromise()]),r=s(n==null||(e=n.myUserV2)==null||(e=e.projects)==null?void 0:e.edges,`node`),i=await F(s(r,`entityId`).slice(0,O)).catch(()=>[]);return A([...t,...i],u(s(r,e=>[e.entityId,e.basicInfo.name])))},R=async e=>e===`none`?[]:e===`all`?L():A(e===`personal`?await I():await F([e.slice(8)]).catch(()=>[])),z=h(e=>_(async()=>(await r,R(e)))),B=e=>{"use memo";let r=(0,v.c)(32),a=g(e==null?void 0:e.id),o=t()===`superadmin`,s=e?a?`personal`:`project:${e.id}`:o?`all`:`none`,c;r[0]===s?c=r[1]:(c=z(s),r[0]=s,r[1]=c);let[l,u]=n(c),d;r[2]!==s||r[3]!==u?(d=async()=>{u(await R(s))},r[2]=s,r[3]=u,r[4]=d):d=r[4];let p=d,m=f(C),h=f(w),_;r[5]===m?_=r[6]:(_=e=>m({id:e.inv_id}),r[5]=m,r[6]=_);let y;r[7]===p?y=r[8]:(y=()=>{p()},r[7]=p,r[8]=y);let b;r[9]!==_||r[10]!==y?(b={mutationFn:_,onSuccess:y},r[9]=_,r[10]=y,r[11]=b):b=r[11];let x=i(b),S;r[12]===h?S=r[13]:(S=e=>h({id:e.inv_id}),r[12]=h,r[13]=S);let T;r[14]===p?T=r[15]:(T=()=>{p()},r[14]=p,r[15]=T);let E;r[16]!==S||r[17]!==T?(E={mutationFn:S,onSuccess:T},r[16]=S,r[17]=T,r[18]=E):E=r[18];let D=i(E),O;r[19]===x?O=r[20]:(O=(e,t)=>x.mutateAsync({inv_id:e},{onSuccess:()=>{var n;t==null||(n=t.onSuccess)==null||n.call(t,e)},onError:e=>{var n;t==null||(n=t.onError)==null||n.call(t,e)}}),r[19]=x,r[20]=O);let k;r[21]===D?k=r[22]:(k=(e,t)=>D.mutateAsync({inv_id:e},{onSuccess:()=>{var n;t==null||(n=t.onSuccess)==null||n.call(t,e)},onError:e=>{var n;t==null||(n=t.onError)==null||n.call(t,e)}}),r[21]=D,r[22]=k);let A;r[23]!==x.isPending||r[24]!==D.isPending||r[25]!==O||r[26]!==k||r[27]!==p?(A={updateInvitations:p,acceptInvitation:O,isPendingAcceptInvitation:x.isPending,rejectInvitation:k,isPendingRejectInvitation:D.isPending},r[23]=x.isPending,r[24]=D.isPending,r[25]=O,r[26]=k,r[27]=p,r[28]=A):A=r[28];let j;return r[29]!==A||r[30]!==l?(j=[l,A],r[29]=A,r[30]=l,r[31]=j):j=r[31],j};export{B as t};

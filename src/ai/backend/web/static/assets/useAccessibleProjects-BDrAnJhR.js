import{t as e}from"./compiler-runtime-B6mv2hSz.js";import{h as t}from"./DefaultProviders-BjEaWL4q.js";import{d as n}from"./useWebUIConfig-CaemH3-D.js";import{B as r}from"./helper-CWEq2B-F.js";import{_t as i,bt as a,lt as o}from"./lodash-DTqlnsfv.js";import{t as s}from"./react-relay-B0k9xlR3.js";var c=e(),l=(function(){var e=[{defaultValue:null,kind:`LocalArgument`,name:`domain_name`},{defaultValue:null,kind:`LocalArgument`,name:`type`}],t={alias:null,args:null,kind:`ScalarField`,name:`id`,storageKey:null},n={alias:null,args:null,kind:`ScalarField`,name:`name`,storageKey:null},r={alias:null,args:null,kind:`ScalarField`,name:`type`,storageKey:null},i={alias:null,args:[{kind:`Variable`,name:`domain_name`,variableName:`domain_name`},{kind:`Literal`,name:`is_active`,value:!0},{kind:`Variable`,name:`type`,variableName:`type`}],concreteType:`Group`,kind:`LinkedField`,name:`groups`,plural:!0,selections:[t,{alias:null,args:null,kind:`ScalarField`,name:`is_active`,storageKey:null},n,{alias:null,args:null,kind:`ScalarField`,name:`resource_policy`,storageKey:null},r],storageKey:null},a={alias:null,args:[{fields:[{fields:[{kind:`Variable`,name:`equals`,variableName:`domain_name`}],kind:`ObjectValue`,name:`domainName`},{kind:`Literal`,name:`isActive`,value:!0}],kind:`ObjectValue`,name:`filter`},{kind:`Literal`,name:`limit`,value:1e3}],concreteType:`ProjectV2Connection`,kind:`LinkedField`,name:`projects`,plural:!1,selections:[{alias:null,args:null,concreteType:`ProjectV2Edge`,kind:`LinkedField`,name:`edges`,plural:!0,selections:[{alias:null,args:null,concreteType:`ProjectV2`,kind:`LinkedField`,name:`node`,plural:!1,selections:[t,{alias:null,args:null,kind:`ScalarField`,name:`entityId`,storageKey:null},{alias:null,args:null,concreteType:`ProjectBasicInfo`,kind:`LinkedField`,name:`basicInfo`,plural:!1,selections:[n,r],storageKey:null}],storageKey:null}],storageKey:null}],storageKey:null};return{fragment:{argumentDefinitions:e,kind:`Fragment`,metadata:null,name:`useAccessibleProjectsQuery`,selections:[i,{alias:null,args:null,concreteType:`UserV2`,kind:`LinkedField`,name:`myUserV2`,plural:!1,selections:[a],storageKey:null}],type:`Query`,abstractKey:null},kind:`Request`,operation:{argumentDefinitions:e,kind:`Operation`,name:`useAccessibleProjectsQuery`,selections:[i,{alias:null,args:null,concreteType:`UserV2`,kind:`LinkedField`,name:`myUserV2`,plural:!1,selections:[a,t],storageKey:null}]},params:{cacheID:`706fd94a99fad6f0e28397fcab64dac4`,id:null,metadata:{},name:`useAccessibleProjectsQuery`,operationKind:`query`,text:`query useAccessibleProjectsQuery(
  $domain_name: String
  $type: [String]
) {
  groups(domain_name: $domain_name, is_active: true, type: $type) {
    id
    is_active
    name
    resource_policy
    type
  }
  myUserV2 {
    projects(filter: {isActive: true, domainName: {equals: $domain_name}}, limit: 1000) {
      edges {
        node {
          id
          entityId
          basicInfo {
            name
            type
          }
        }
      }
    }
    id
  }
}
`}}})();l.hash=`0a8f67856e31164ddeaf54cb475aa2c9`;
/**
@license
Copyright (c) 2015-2026 Lablup Inc. All rights reserved.
*/
var u=s(),d=e=>{"use memo";var s,d;let f=(0,c.c)(21),h=n(),g=r(),_=t(),v=h.blockList??null,y=(e==null?void 0:e.domain)??g,b;f[0]!==v||f[1]!==_?(b=(_===`admin`||_===`superadmin`)&&o(v,`model-store`)?[`GENERAL`]:[`GENERAL`,`MODEL_STORE`],f[0]=v,f[1]=_,f[2]=b):b=f[2];let x;f[3]!==y||f[4]!==b?(x={domain_name:y,type:b},f[3]=y,f[4]=b,f[5]=x):x=f[5];let S=(e==null?void 0:e.fetchPolicy)??`store-or-network`,C;f[6]===S?C=f[7]:(C={fetchPolicy:S},f[6]=S,f[7]=C);let{groups:w,myUserV2:T}=(0,u.useLazyLoadQuery)(l,x,C),E;if(f[8]!==(T==null||(s=T.projects)==null?void 0:s.edges)){var D,O;E=new Set(i(T==null||(D=T.projects)==null?void 0:D.edges,p)),f[8]=T==null||(O=T.projects)==null?void 0:O.edges,f[9]=E}else E=f[9];let k=E,A;f[10]!==w||f[11]!==k?(A=w==null?void 0:w.filter(e=>!!(e!=null&&e.id)&&k.has(e.id)),f[10]=w,f[11]=k,f[12]=A):A=f[12];let j=A,M;if(f[13]!==(T==null||(d=T.projects)==null?void 0:d.edges)){var N,P,F;M=(N=a(T==null||(P=T.projects)==null?void 0:P.edges,m))==null?void 0:N.node,f[13]=T==null||(F=T.projects)==null?void 0:F.edges,f[14]=M}else M=f[14];let I=M,L;f[15]===I?L=f[16]:(L=I?{id:I.entityId,name:I.basicInfo.name}:void 0,f[15]=I,f[16]=L);let R=L,z;return f[17]!==j||f[18]!==w||f[19]!==R?(z={groups:w,accessibleProjects:j,personalProject:R},f[17]=j,f[18]=w,f[19]=R,f[20]=z):z=f[20],z},f=e=>{"use memo";let{personalProject:t}=d();return!!e&&(t==null?void 0:t.id)===e};function p(e){return e.node.entityId}function m(e){var t;return(e==null||(t=e.node)==null||(t=t.basicInfo)==null?void 0:t.type)===`PERSONAL`}export{f as n,d as t};

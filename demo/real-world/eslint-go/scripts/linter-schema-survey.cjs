// Survey of the 90 rules' meta: schema keywords, meta keys, defaultOptions. node linter-schema-survey.cjs <eslint> <rules.txt>
const path=require('path');
const fs=require('fs');
const root=process.argv[2];
const names=fs.readFileSync(process.argv[3],'utf8').split(/\s+/).filter(l=>l&&!l.startsWith('#'));
const kws={};const fmt={};
const metaKeys={};
function walk(s,where){ if(Array.isArray(s)){s.forEach(x=>walk(x,where));return;} if(!s||typeof s!=='object')return;
 for(const k of Object.keys(s)){ kws[k]=(kws[k]||new Set()).add(where);
  if(k==='properties'||k==='definitions'||k==='$defs'||k==='patternProperties'){for(const v of Object.values(s[k]))walk(v,where);} else if(k!=='enum'&&k!=='default'&&k!=='const') walk(s[k],where);} }
for(const n of names){const r=require(path.join(root,'lib/rules',n+'.js')); walk(r.meta.schema,n); for(const k of Object.keys(r.meta)) metaKeys[k]=(metaKeys[k]||0)+1; if(r.meta.defaultOptions) fmt[n]=JSON.stringify(r.meta.defaultOptions); if(r.meta.deprecated) console.log('DEPRECATED',n);}
for(const [k,v] of Object.entries(kws)) console.log(k, v.size, [...v].slice(0,6).join(','));
console.log(metaKeys);
console.log(fmt);

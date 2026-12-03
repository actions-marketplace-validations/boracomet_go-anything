"use strict";

// node gen-parser-tables.cjs <acorn/dist/acorn.js> <out identtables.go> <acorn-jsx/xhtml.js> <out xhtml.go>
// Writes linter-go/parser/identtables.go (acorn 8.19.0's identifier ranges) and xhtml.go (acorn-jsx's entities).

const fs=require("fs");
const src=fs.readFileSync(process.argv[2],"utf8");
function grabArr(name){const m=src.match(new RegExp("var "+name+" = \\[([^\\]]*)\\]"));return m[1].split(",").map(s=>+s.trim());}
function grabStr(name){const m=src.match(new RegExp("var "+name+" = (\"[^\"]*\")"));return eval(m[1]);}
const ranges=s=>{const re=new RegExp("["+s+"]");const out=[];let st=-1;for(let c=0;c<=0x10000;c++){const ok=c<0x10000&&re.test(String.fromCharCode(c));if(ok&&st<0)st=c;if(!ok&&st>=0){out.push([st,c-1]);st=-1;}}return out;};
const startChars=grabStr("nonASCIIidentifierStartChars"), chars=grabStr("nonASCIIidentifierChars");
let o="// Code generated from acorn 8.19.0's identifier tables (acorn/dist/acorn.js). DO NOT EDIT.\n\npackage parser\n\n";
const fmtR=(n,r)=>"var "+n+" = [][2]uint16{\n"+r.map(([a,b])=>`\t{0x${a.toString(16)}, 0x${b.toString(16)}},`).join("\n")+"\n}\n\n";
o+=fmtR("nonASCIIidentifierStart",ranges(startChars));
o+=fmtR("nonASCIIidentifier",ranges(startChars+chars));
o+="var astralIdentifierCodes = []int32{"+grabArr("astralIdentifierCodes").join(", ")+"}\n\n";
o+="var astralIdentifierStartCodes = []int32{"+grabArr("astralIdentifierStartCodes").join(", ")+"}\n";
fs.writeFileSync(process.argv[3],o);
// xhtml
const x=require(process.argv[4]);
let xo="// Code generated from acorn-jsx 5.3.2's xhtml.js. DO NOT EDIT.\n\npackage parser\n\nvar xhtmlEntities = map[string]string{\n";
for(const [k,v] of Object.entries(x)) xo+=`\t${JSON.stringify(k)}: ${JSON.stringify(v)},\n`;
xo+="}\n";
fs.writeFileSync(process.argv[5],xo);

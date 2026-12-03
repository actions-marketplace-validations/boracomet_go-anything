#!/usr/bin/env node
const { balance } = require("../src/money");

console.log(balance(process.argv.slice(2).map(Number)));

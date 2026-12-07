"use strict";
Object.defineProperty(exports, "__esModule", { value: true });
const score_1 = require("./score");
const values = [];
for (let i = 0; i < 2000; i++) {
    values.push(i * 0.5);
}
let sum = 0;
for (let k = 0; k < 40; k++) {
    sum += (0, score_1.scoreAll)(values);
}
console.log(sum.toFixed(3));
//# sourceMappingURL=main.js.map
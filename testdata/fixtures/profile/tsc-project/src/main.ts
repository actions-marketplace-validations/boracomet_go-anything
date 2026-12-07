import { scoreAll } from "./score";

const values: number[] = [];
for (let i = 0; i < 2000; i++) {
  values.push(i * 0.5);
}
let sum = 0;
for (let k = 0; k < 40; k++) {
  sum += scoreAll(values);
}
console.log(sum.toFixed(3));

import { bestMatch, crunch, waitFor } from "./src/textwork.js";

crunch(25_000_000);
const items = [];
for (let i = 0; i < 400000; i++) items.push(["alpha", "beta", "gamma", "delta"][i % 4]);
for (let r = 0; r < 20; r++) bestMatch("abc", items);
waitFor(0.3);
